package api

import (
	"encoding/json"
	"net/http"
	"os"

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
		"scanning":      s.scanner.IsRunning(),
		"progress":      status.Progress,
		"total":         status.Total,
	})
}

func (s *Server) handleTriggerScan(w http.ResponseWriter, r *http.Request) {
	if !s.scanner.StartAsync(s.cfg.InitialScanMaxMedia) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "running",
			"message": "A library scan is already in progress.",
		})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":  "started",
		"message": "Background library scan started.",
	})
}

func (s *Server) handleCacheCleanup(w http.ResponseWriter, r *http.Request) {
	if !s.scanner.StartCacheCleanupAsync(s.cfg.InitialScanMaxMedia) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "running",
			"message": "A library scan or cleanup is already in progress.",
		})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":  "started",
		"message": "Library cache cleanup and background re-scan started.",
	})
}
