package db

import (
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// Open opens a SQLite database with WAL mode, busy timeout, and tuned pragmas.
func Open(dbPath string, maxOpenConns int) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create db directory: %w", err)
	}

	dsn := fmt.Sprintf(
		"file:%s?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=10000&_cache_size=-10000&_txlock=immediate",
		dbPath,
	)

	database, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	if maxOpenConns > 0 {
		database.SetMaxOpenConns(maxOpenConns)
		database.SetMaxIdleConns(maxOpenConns)
	}
	database.SetConnMaxLifetime(30 * time.Minute)

	if err := database.Ping(); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	return database, nil
}

// InitSchema initializes all tables, FTS5 virtual tables, triggers, migrations, and indexes.
func InitSchema(database *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS media (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		filename TEXT NOT NULL,
		path TEXT NOT NULL,
		size INTEGER,
		mtime REAL,
		liked INTEGER DEFAULT 0,
		user_comment TEXT,
		type TEXT,
		width INTEGER,
		height INTEGER,
		exif TEXT,
		group_tag TEXT,
		subgroup TEXT,
		original_path TEXT
	);

	CREATE VIRTUAL TABLE IF NOT EXISTS media_fts
	USING fts5(filename, user_comment, exif, content='media', content_rowid='id');

	CREATE TRIGGER IF NOT EXISTS media_ai AFTER INSERT ON media BEGIN
		INSERT INTO media_fts(rowid, filename, user_comment, exif)
		VALUES (new.id, new.filename, new.user_comment, new.exif);
	END;

	CREATE TRIGGER IF NOT EXISTS media_ad AFTER DELETE ON media BEGIN
		INSERT INTO media_fts(media_fts, rowid, filename, user_comment, exif)
		VALUES('delete', old.id, old.filename, old.user_comment, old.exif);
	END;

	CREATE TRIGGER IF NOT EXISTS media_au AFTER UPDATE ON media BEGIN
		INSERT INTO media_fts(media_fts, rowid, filename, user_comment, exif)
		VALUES('delete', old.id, old.filename, old.user_comment, old.exif);
		INSERT INTO media_fts(rowid, filename, user_comment, exif)
		VALUES (new.id, new.filename, new.user_comment, new.exif);
	END;

	CREATE TABLE IF NOT EXISTS video_dimensions_cache (
		path TEXT PRIMARY KEY,
		file_size INTEGER NOT NULL,
		file_mtime REAL NOT NULL,
		width INTEGER NOT NULL,
		height INTEGER NOT NULL,
		cached_at INTEGER DEFAULT (strftime('%s', 'now'))
	);
	`

	if _, err := database.Exec(schema); err != nil {
		return fmt.Errorf("init schema: %w", err)
	}

	if err := migrateSubgroupColumn(database); err != nil {
		return fmt.Errorf("migrate subgroup column: %w", err)
	}

	indexes := `
	CREATE INDEX IF NOT EXISTS idx_media_group_tag ON media (group_tag);
	CREATE INDEX IF NOT EXISTS idx_media_path ON media (path);
	CREATE INDEX IF NOT EXISTS idx_media_mtime ON media (mtime);
	CREATE INDEX IF NOT EXISTS idx_media_filename ON media (filename);
	CREATE INDEX IF NOT EXISTS idx_media_group_mtime ON media (group_tag, mtime DESC);
	CREATE INDEX IF NOT EXISTS idx_media_group_path ON media (group_tag, path);
	CREATE INDEX IF NOT EXISTS idx_media_group_subgroup ON media (group_tag, subgroup);
	CREATE INDEX IF NOT EXISTS idx_media_group_subgroup_mtime ON media (group_tag, subgroup, mtime DESC);
	CREATE INDEX IF NOT EXISTS idx_media_id_type ON media (id, type);
	`
	if _, err := database.Exec(indexes); err != nil {
		return fmt.Errorf("create indexes: %w", err)
	}

	return nil
}

func migrateSubgroupColumn(database *sql.DB) error {
	rows, err := database.Query("PRAGMA table_info(media)")
	if err != nil {
		return err
	}
	hasSubgroup := false
	for rows.Next() {
		var (
			cid        int
			name       string
			colType    string
			notNull    int
			dfltValue  sql.NullString
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &primaryKey); err != nil {
			_ = rows.Close()
			return err
		}
		if strings.EqualFold(name, "subgroup") {
			hasSubgroup = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	if hasSubgroup {
		return nil
	}

	slog.Info("migrating database: adding subgroup column to media table")
	if _, err := database.Exec("ALTER TABLE media ADD COLUMN subgroup TEXT"); err != nil {
		return err
	}

	// Backfill subgroup from existing (path, group_tag) rows
	mRows, err := database.Query("SELECT id, path, group_tag FROM media WHERE group_tag IS NOT NULL AND group_tag != ''")
	if err != nil {
		return err
	}
	defer mRows.Close()

	type backfill struct {
		id       int64
		subgroup string
	}
	var updates []backfill
	sep := string(os.PathSeparator)

	for mRows.Next() {
		var id int64
		var p, grp string
		if err := mRows.Scan(&id, &p, &grp); err != nil {
			return err
		}
		marker := sep + grp + sep
		idx := strings.Index(p, marker)
		if idx < 0 {
			continue
		}
		rest := p[idx+len(marker):]
		slash := strings.Index(rest, sep)
		if slash > 0 {
			updates = append(updates, backfill{id: id, subgroup: rest[:slash]})
		}
	}
	if err := mRows.Err(); err != nil {
		return err
	}
	_ = mRows.Close()

	if len(updates) > 0 {
		tx, err := database.Begin()
		if err != nil {
			return err
		}
		stmt, err := tx.Prepare("UPDATE media SET subgroup = ? WHERE id = ?")
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		for _, u := range updates {
			if _, err := stmt.Exec(u.subgroup, u.id); err != nil {
				_ = stmt.Close()
				_ = tx.Rollback()
				return err
			}
		}
		_ = stmt.Close()
		if err := tx.Commit(); err != nil {
			return err
		}
		slog.Info("backfilled subgroup values for existing media", "updated", len(updates))
	}

	return nil
}

// ResetData clears media tables and rebuilds the FTS index safely without unlinking the open DB file.
func ResetData(database *sql.DB) error {
	stmts := []string{
		`DELETE FROM media;`,
		`DELETE FROM video_dimensions_cache;`,
		`DELETE FROM sqlite_sequence WHERE name='media';`,
		`INSERT INTO media_fts(media_fts) VALUES('rebuild');`,
		`VACUUM;`,
	}
	for _, stmt := range stmts {
		if _, err := database.Exec(stmt); err != nil {
			return fmt.Errorf("reset db (%s): %w", stmt, err)
		}
	}
	return nil
}
