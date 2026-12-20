package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port                 string
	DataDir              string
	LogDir               string
	ThumbDir             string
	DBPath               string
	GalleryPath          string
	LikedPath            string
	RecycleBinPath       string
	SecondaryMountPath   string
	InitialScanFlagPath  string
	ScanStatusPath       string
	InitialScanMaxMedia  int
	ScanInterval         time.Duration
	EnableScanner        bool
	ScanWorkers          int
	ThumbWorkers         int
	WatchdogPolling      bool
	WatchdogPollInterval time.Duration
	CORSAllowedOrigin    string
}

func Load() *Config {
	dataDir := getEnv("DATA_DIR", "/app/data")
	galleryPath := getEnv("GALLERY_PATH", "/mnt/gallery")

	scanIntervalSec := getEnvInt("SCAN_INTERVAL", 21600)
	pollIntervalSec := getEnvInt("WATCHDOG_POLL_INTERVAL", 5)

	return &Config{
		Port:                 getEnv("PORT", "5000"),
		DataDir:              dataDir,
		LogDir:               filepath.Join(dataDir, "logs"),
		ThumbDir:             getEnv("THUMB_DIR", filepath.Join(dataDir, "thumbs")),
		DBPath:               getEnv("DB_PATH", filepath.Join(dataDir, "app.db")),
		GalleryPath:          galleryPath,
		LikedPath:            filepath.Join(galleryPath, "liked"),
		RecycleBinPath:       filepath.Join(galleryPath, "recyclebin"),
		SecondaryMountPath:   os.Getenv("SECONDARY_MOUNT_PATH"),
		InitialScanFlagPath:  filepath.Join(dataDir, ".initial_scan_complete"),
		ScanStatusPath:       filepath.Join(dataDir, "scan_status.json"),
		InitialScanMaxMedia:  getEnvInt("INITIAL_SCAN_MAX_MEDIA", 5000),
		ScanInterval:         time.Duration(scanIntervalSec) * time.Second,
		EnableScanner:        getEnvBool("ENABLE_SCANNER", true),
		ScanWorkers:          getEnvInt("SCAN_WORKERS", 0),
		ThumbWorkers:         getEnvInt("THUMB_WORKERS", 0),
		WatchdogPolling:      getEnvBool("WATCHDOG_POLLING", false),
		WatchdogPollInterval: time.Duration(pollIntervalSec) * time.Second,
		CORSAllowedOrigin:    getEnv("CORS_ALLOWED_ORIGIN", "*"),
	}
}

func (c *Config) EnsureDirs() error {
	for _, dir := range []string{c.DataDir, c.LogDir, c.ThumbDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
