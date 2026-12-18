package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"

	"imeji/internal/db"
	"imeji/internal/scanner"
)

func (s *Server) handleScanStatus(w http.ResponseWriter, r *http.Request) {
	_, flagErr := os.Stat(s.cfg.InitialScanFlagPath)
	isComplete := flagErr == nil

	status := scanner.Status{Progress: 0, Total: 0}
	if b, err := os.ReadFile(s.cfg.ScanStatusPath); err == nil {
		_ = json.Unmarshal(b, &status)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"scan_complete": isComplete,
		"progress":      status.Progress,
		"total":         status.Total,
	})
}

func (s *Server) handleTriggerScan(w http.ResponseWriter, r *http.Request) {
	if err := s.scanner.Scan(r.Context(), s.cfg.InitialScanMaxMedia); err != nil {
		slog.Error("triggered scan failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"status":  "error",
			"message": "An error occurred during the library scan.",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"message": "Scan completed",
	})
}

func (s *Server) handleCacheCleanup(w http.ResponseWriter, r *http.Request) {
	_ = os.Remove(s.cfg.InitialScanFlagPath)

	if err := db.ResetData(s.db); err != nil {
		slog.Error("cache cleanup db reset failed", "err", err)
		writeError(w, http.StatusInternalServerError, "An error occurred while cleaning the cache and restarting the scan.")
		return
	}

	if err := s.scanner.Scan(r.Context(), s.cfg.InitialScanMaxMedia); err != nil {
		slog.Error("cache cleanup rescan failed", "err", err)
		writeError(w, http.StatusInternalServerError, "An error occurred while cleaning the cache and restarting the scan.")
		return
	}

	if err := os.WriteFile(s.cfg.InitialScanFlagPath, []byte("done"), 0o644); err != nil {
		slog.Warn("failed to recreate initial scan flag", "err", err)
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "Library re-scan triggered successfully.",
	})
}
