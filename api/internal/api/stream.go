package api

import (
	"database/sql"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid media ID")
		return
	}

	var (
		filePath  string
		fileMtime sql.NullFloat64
	)
	err = s.db.QueryRowContext(r.Context(), "SELECT path, mtime FROM media WHERE id = ?", id).Scan(&filePath, &fileMtime)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "Media not found")
		return
	}
	if err != nil {
		slog.Error("stream db query failed", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}

	f, err := os.Open(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "File not found")
			return
		}
		slog.Error("failed to open media file", "path", filePath, "err", err)
		writeError(w, http.StatusInternalServerError, "Could not open media file")
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not stat media file")
		return
	}

	mtimeSec := info.ModTime().Unix()
	if fileMtime.Valid {
		mtimeSec = int64(fileMtime.Float64)
	}

	etag := fmt.Sprintf(`"%d-%d"`, id, mtimeSec)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if ct := mime.TypeByExtension(filepath.Ext(filePath)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}

	// http.ServeContent handles If-None-Match (304), Range (206), Accept-Ranges, and zero-copy sendfile.
	http.ServeContent(w, r, filepath.Base(filePath), time.Unix(mtimeSec, 0), f)
}
