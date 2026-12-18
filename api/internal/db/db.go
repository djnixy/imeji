package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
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

// InitSchema initializes all tables, FTS5 virtual tables, triggers, and indexes.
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

	CREATE INDEX IF NOT EXISTS idx_media_group_tag ON media (group_tag);
	CREATE INDEX IF NOT EXISTS idx_media_path ON media (path);
	CREATE INDEX IF NOT EXISTS idx_media_mtime ON media (mtime);
	CREATE INDEX IF NOT EXISTS idx_media_filename ON media (filename);
	CREATE INDEX IF NOT EXISTS idx_media_group_mtime ON media (group_tag, mtime DESC);
	CREATE INDEX IF NOT EXISTS idx_media_group_path ON media (group_tag, path);
	CREATE INDEX IF NOT EXISTS idx_media_id_type ON media (id, type);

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
