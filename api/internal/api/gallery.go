package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"imeji/internal/media"
)

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func isSafePathSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." {
		return false
	}
	return !strings.ContainsAny(seg, `/\`)
}

func (s *Server) handleGallery(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 {
		limit = 20
	}
	if limit > 500 {
		limit = 500
	}
	offset := (page - 1) * limit

	sortParam := q.Get("sort")
	if !q.Has("sort") {
		sortParam = "random"
	}
	searchQuery := strings.TrimSpace(q.Get("q"))
	group := q.Get("group")
	subgroup := q.Get("subgroup")

	var (
		joinSQL    string
		conditions []string
		params     []any
	)

	if searchQuery != "" {
		joinSQL = "JOIN media_fts f ON media.id = f.rowid"
		conditions = append(conditions, "media_fts MATCH ?")
		params = append(params, BuildFTSQuery(searchQuery))
	}

	if group != "" {
		if !isSafePathSegment(group) {
			writeError(w, http.StatusBadRequest, "Invalid group parameter")
			return
		}
		conditions = append(conditions, "media.group_tag = ?")
		params = append(params, group)

		if subgroup != "" {
			if !isSafePathSegment(subgroup) {
				writeError(w, http.StatusBadRequest, "Invalid subgroup parameter")
				return
			}
			prefix := filepath.Join(s.cfg.GalleryPath, group, subgroup) + string(os.PathSeparator)
			conditions = append(conditions, `media.path LIKE ? ESCAPE '\'`)
			params = append(params, escapeLike(prefix)+"%")
		}
	}

	whereSQL := ""
	if len(conditions) > 0 {
		whereSQL = "WHERE " + strings.Join(conditions, " AND ")
	}

	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM media %s %s", joinSQL, whereSQL)
	var totalItems int
	if err := s.db.QueryRowContext(r.Context(), countSQL, params...).Scan(&totalItems); err != nil {
		slog.Error("gallery count query failed", "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}

	totalPages := 1
	if limit > 0 {
		totalPages = (totalItems + limit - 1) / limit
	}

	innerOrder, outerOrder := buildSortClauses(sortParam, searchQuery)

	// Late Row Lookup: paginate & sort IDs first so large EXIF blobs are only read for the final page.
	querySQL := fmt.Sprintf(`
		SELECT %s FROM media m
		JOIN (
			SELECT media.id FROM media %s %s
			%s
			LIMIT ? OFFSET ?
		) AS t ON m.id = t.id
		%s
	`, media.MediaSelectColumnsM, joinSQL, whereSQL, innerOrder, outerOrder)

	queryParams := make([]any, 0, len(params)+2)
	queryParams = append(queryParams, params...)
	queryParams = append(queryParams, limit, offset)

	rows, err := s.db.QueryContext(r.Context(), querySQL, queryParams...)
	if err != nil {
		slog.Error("gallery query failed", "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}
	defer rows.Close()

	items := make([]media.Item, 0, limit)
	for rows.Next() {
		item, err := media.ScanItem(rows)
		if err != nil {
			slog.Error("gallery row scan failed", "err", err)
			writeError(w, http.StatusInternalServerError, "Database error")
			return
		}
		items = append(items, item)
	}

	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	writeJSON(w, http.StatusOK, media.GalleryResponse{
		TotalItems: totalItems,
		Page:       page,
		TotalPages: totalPages,
		Items:      items,
	})
}

func buildSortClauses(sortParam, searchQuery string) (innerOrder, outerOrder string) {
	switch sortParam {
	case "random":
		return "ORDER BY RANDOM()", ""
	case "date_desc":
		return "ORDER BY media.mtime DESC", "ORDER BY m.mtime DESC"
	case "date_asc":
		return "ORDER BY media.mtime ASC", "ORDER BY m.mtime ASC"
	case "file_asc":
		return "ORDER BY media.filename ASC", "ORDER BY m.filename ASC"
	case "file_desc":
		return "ORDER BY media.filename DESC", "ORDER BY m.filename DESC"
	default:
		if sortParam == "" && searchQuery == "" {
			return "ORDER BY media.mtime DESC", "ORDER BY m.mtime DESC"
		}
		return "", ""
	}
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT group_tag, COUNT(*) AS count
		FROM media
		WHERE group_tag IS NOT NULL AND group_tag != ''
		GROUP BY group_tag
		ORDER BY group_tag ASC
	`)
	if err != nil {
		slog.Error("groups query failed", "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}
	defer rows.Close()

	groups := make([]media.GroupCount, 0)
	for rows.Next() {
		var g media.GroupCount
		if err := rows.Scan(&g.GroupTag, &g.Count); err != nil {
			slog.Error("scan group failed", "err", err)
			writeError(w, http.StatusInternalServerError, "Database error")
			return
		}
		groups = append(groups, g)
	}

	writeJSON(w, http.StatusOK, groups)
}

func (s *Server) handleSubgroups(w http.ResponseWriter, r *http.Request) {
	group := r.URL.Query().Get("group")
	if group == "" {
		writeError(w, http.StatusBadRequest, "Missing 'group' parameter")
		return
	}
	if !isSafePathSegment(group) {
		writeError(w, http.StatusBadRequest, "Invalid 'group' parameter")
		return
	}

	sep := string(os.PathSeparator)
	prefix := filepath.Join(s.cfg.GalleryPath, group) + sep
	likePattern := escapeLike(prefix) + "%" + escapeLike(sep) + "%"

	rows, err := s.db.QueryContext(r.Context(), `
		SELECT DISTINCT
			substr(path, length(?) + 1, instr(substr(path, length(?) + 1), ?) - 1) AS subgroup
		FROM media
		WHERE group_tag = ? AND path LIKE ? ESCAPE '\'
		ORDER BY subgroup ASC
	`, prefix, prefix, sep, group, likePattern)
	if err != nil {
		slog.Error("subgroups query failed", "group", group, "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}
	defer rows.Close()

	subgroups := make([]string, 0)
	for rows.Next() {
		var sub string
		if err := rows.Scan(&sub); err != nil {
			slog.Error("scan subgroup failed", "err", err)
			writeError(w, http.StatusInternalServerError, "Database error")
			return
		}
		if sub != "" {
			subgroups = append(subgroups, sub)
		}
	}

	writeJSON(w, http.StatusOK, subgroups)
}
