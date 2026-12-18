package api

import (
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"imeji/internal/media"
)

func (s *Server) handleToggleLike(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid media ID")
		return
	}

	var (
		curPath  string
		liked    int
		origPath sql.NullString
	)
	err = s.db.QueryRowContext(r.Context(), "SELECT path, COALESCE(liked, 0), original_path FROM media WHERE id = ?", id).
		Scan(&curPath, &liked, &origPath)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "Media not found")
		return
	}
	if err != nil {
		slog.Error("toggle_like db query failed", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}

	isLiked := liked != 0
	if isLiked {
		// Unlike -> move back to original_path
		if !origPath.Valid || origPath.String == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"status":  "error",
				"message": "Cannot unlike: original path unknown",
			})
			return
		}
		target := origPath.String
		if _, err := os.Stat(filepath.Dir(target)); os.IsNotExist(err) {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"status":  "error",
				"message": "Cannot unlike: original directory missing",
			})
			return
		}
		if err := media.MoveFile(curPath, target); err != nil {
			slog.Error("failed to move unliked file", "src", curPath, "dst", target, "err", err)
			writeError(w, http.StatusInternalServerError, "Failed to restore file")
			return
		}
		if _, err := s.db.ExecContext(r.Context(), "UPDATE media SET path = ?, liked = 0, original_path = NULL WHERE id = ?", target, id); err != nil {
			slog.Error("failed to update unliked db record", "id", id, "err", err)
			writeError(w, http.StatusInternalServerError, "Database error")
			return
		}
	} else {
		// Like -> move to liked directory and store original_path
		target := filepath.Join(s.cfg.LikedPath, filepath.Base(curPath))
		if _, err := os.Stat(target); err == nil {
			// Avoid silently overwriting an existing file with the same name
			ext := filepath.Ext(target)
			base := strings.TrimSuffix(filepath.Base(target), ext)
			target = filepath.Join(s.cfg.LikedPath, fmt.Sprintf("%s_%d%s", base, id, ext))
		}
		if err := media.MoveFile(curPath, target); err != nil {
			slog.Error("failed to move liked file", "src", curPath, "dst", target, "err", err)
			writeError(w, http.StatusInternalServerError, "Failed to move file to liked folder")
			return
		}
		if _, err := s.db.ExecContext(r.Context(), "UPDATE media SET path = ?, liked = 1, original_path = ? WHERE id = ?", target, curPath, id); err != nil {
			slog.Error("failed to update liked db record", "id", id, "err", err)
			writeError(w, http.StatusInternalServerError, "Database error")
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"liked":  !isLiked,
	})
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid media ID")
		return
	}

	var filePath string
	err = s.db.QueryRowContext(r.Context(), "SELECT path FROM media WHERE id = ?", id).Scan(&filePath)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "Media not found")
		return
	}
	if err != nil {
		slog.Error("delete db query failed", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Database error")
		return
	}

	ts := time.Now().UnixMilli()
	filename := filepath.Base(filePath)
	ext := filepath.Ext(filename)
	name := strings.TrimSuffix(filename, ext)
	uniqueFilename := fmt.Sprintf("%s_%d%s", name, ts, ext)
	dstPath := filepath.Join(s.cfg.RecycleBinPath, uniqueFilename)

	if err := media.MoveFile(filePath, dstPath); err != nil {
		if os.IsNotExist(err) {
			_, _ = s.db.ExecContext(r.Context(), "DELETE FROM media WHERE id = ?", id)
			s.thumbs.Delete(id)
			writeJSON(w, http.StatusOK, map[string]string{
				"status":  "warning",
				"message": "File not found, but DB record was cleaned up.",
			})
			return
		}
		slog.Error("failed to move media to recycle bin", "id", id, "src", filePath, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"status":  "error",
			"message": "An internal error occurred while deleting the media.",
		})
		return
	}

	// Handle optional secondary mount file
	if s.cfg.SecondaryMountPath != "" {
		secSrc := filepath.Join(s.cfg.SecondaryMountPath, filename)
		if _, statErr := os.Stat(secSrc); statErr == nil {
			secDst := filepath.Join(s.cfg.RecycleBinPath, "secondary", uniqueFilename)
			if moveErr := media.MoveFile(secSrc, secDst); moveErr != nil {
				slog.Error("failed to move secondary file", "src", secSrc, "err", moveErr)
			} else {
				slog.Info("moved secondary file to recycle bin", "dst", secDst)
			}
		}
	}

	if _, err := s.db.ExecContext(r.Context(), "DELETE FROM media WHERE id = ?", id); err != nil {
		slog.Error("failed to delete db row after file move", "id", id, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"status":  "error",
			"message": "An internal error occurred while deleting the media.",
		})
		return
	}
	s.thumbs.Delete(id)

	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"message": "File moved to recycle bin",
	})
}
