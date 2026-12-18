package api

import (
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"imeji/internal/media"
)

func (s *Server) handleRandomFiles(w http.ResponseWriter, r *http.Request) {
	count, err := strconv.Atoi(r.URL.Query().Get("count"))
	if err != nil || count < 1 {
		count = 1
	}
	if count > 200 {
		count = 200
	}

	query := fmt.Sprintf(`
		SELECT %s FROM media m
		JOIN (SELECT id FROM media ORDER BY RANDOM() LIMIT ?) AS t ON m.id = t.id
	`, media.MediaSelectColumnsM)

	rows, err := s.db.QueryContext(r.Context(), query, count)
	if err != nil {
		slog.Error("random files query failed", "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}
	defer rows.Close()

	items := make([]media.Item, 0, count)
	for rows.Next() {
		item, err := media.ScanItem(rows)
		if err != nil {
			slog.Error("scan random item failed", "err", err)
			writeError(w, http.StatusInternalServerError, "Database error")
			return
		}
		items = append(items, item)
	}

	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleRandomSingle(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	var row *sql.Row
	if q != "" {
		query := fmt.Sprintf(`
			SELECT %s
			FROM media m
			JOIN (
				SELECT rowid
				FROM media_fts
				WHERE media_fts MATCH ?
				ORDER BY RANDOM()
				LIMIT 1
			) AS t ON m.id = t.rowid
		`, media.MediaSelectColumnsM)
		row = s.db.QueryRowContext(r.Context(), query, BuildFTSQuery(q))
	} else {
		query := fmt.Sprintf(`
			SELECT %s
			FROM media m
			JOIN (SELECT id FROM media ORDER BY RANDOM() LIMIT 1) AS t ON m.id = t.id
		`, media.MediaSelectColumnsM)
		row = s.db.QueryRowContext(r.Context(), query)
	}

	item, err := media.ScanItem(row)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "No media found matching that query.")
		return
	}
	if err != nil {
		slog.Error("random-single query failed", "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}

	// Preserve original response shape: a 1-element JSON array.
	writeJSON(w, http.StatusOK, []media.Item{item})
}
