package api

import (
	"log/slog"
	"net/http"
	"strings"

	"imeji/internal/media"
)

// BuildFTSQuery converts raw user search text into a safe SQLite FTS5 prefix query.
// Each whitespace-delimited token is quoted and suffixed with '*' so punctuation such as
// '-', '.', or ':' never triggers FTS5 syntax errors.
func BuildFTSQuery(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	terms := make([]string, 0, len(fields))
	for _, f := range fields {
		escaped := strings.ReplaceAll(f, `"`, `""`)
		terms = append(terms, `"`+escaped+`"*`)
	}
	return strings.Join(terms, " ")
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, http.StatusBadRequest, "Missing search query")
		return
	}

	ftsQuery := BuildFTSQuery(q)
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT m.id, m.filename, m.type, m.user_comment
		FROM media_fts f
		JOIN media m ON m.id = f.rowid
		WHERE media_fts MATCH ?
		LIMIT 100
	`, ftsQuery)
	if err != nil {
		slog.Error("search query failed", "query", q, "err", err)
		writeError(w, http.StatusInternalServerError, "Search failed")
		return
	}
	defer rows.Close()

	results := make([]media.SearchResult, 0)
	for rows.Next() {
		var res media.SearchResult
		if err := rows.Scan(&res.ID, &res.Filename, &res.Type, &res.UserComment); err != nil {
			slog.Error("scan search result failed", "err", err)
			writeError(w, http.StatusInternalServerError, "Search failed")
			return
		}
		results = append(results, res)
	}

	writeJSON(w, http.StatusOK, results)
}
