package api

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"

	"imeji/internal/thumbnails"
)

func (s *Server) handleThumbnail(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid media ID")
		return
	}

	var (
		srcPath   string
		mediaType sql.NullString
	)
	err = s.db.QueryRowContext(r.Context(), "SELECT path, type FROM media WHERE id = ?", id).Scan(&srcPath, &mediaType)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "Media not found")
		return
	}
	if err != nil {
		slog.Error("thumbnail db query failed", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}

	ftype := "video"
	if mediaType.Valid && mediaType.String != "" {
		ftype = mediaType.String
	}

	// 1. Happy path: serve cached thumbnail immediately
	dst, mimeType := s.thumbs.ThumbPathAndMime(id, srcPath, ftype)
	if info, statErr := os.Stat(dst); statErr == nil && !info.IsDir() {
		serveThumbFile(w, r, dst, mimeType)
		return
	}

	// 2. Verify original file exists on disk
	if _, statErr := os.Stat(srcPath); os.IsNotExist(statErr) {
		writeError(w, http.StatusNotFound, "Source media file not found")
		return
	}

	// 3. On-demand generation with singleflight + 1s fast-fail semaphore
	dst, mimeType, err = s.thumbs.EnsureOnDemand(r.Context(), id, srcPath, ftype)
	if errors.Is(err, thumbnails.ErrBusy) {
		slog.Warn("thumbnail generator busy; serving placeholder", "id", id)
		w.Header().Set("Content-Type", "image/webp")
		w.Header().Set("Cache-Control", "public, max-age=60")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(s.thumbs.BusyPlaceholder())
		return
	}
	if err != nil {
		slog.Error("thumbnail generation failed", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Failed to generate thumbnail")
		return
	}

	serveThumbFile(w, r, dst, mimeType)
}

func serveThumbFile(w http.ResponseWriter, r *http.Request, dst, mimeType string) {
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, dst)
}
