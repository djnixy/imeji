# Imeji API v5 (Single-Binary Go Port)

All-in-one Go rewrite of the Imeji media gallery API, background scanner, real-time folder watcher, and `libvips` streaming thumbnail generator in a single binary and container (no auth required).

## What's New in v5

- **Low-RAM `libvips` thumbnails (`vipsthumbnail`):** Streams large AI images in small slices instead of loading entire images into RAM, with automatic fallback to Go's built-in image decoder.
- **Background manual scans (`202 Accepted`):** `POST /api/scan` and `POST /api/cache/cleanup` return immediately and run in the background while `GET /api/scan/status` reports progress.
- **Indexed `subgroup` column:** Automatic migration and backfill of subfolder names with composite indexes `(group_tag, subgroup, mtime DESC)` for instant nested-folder browsing at tens of thousands of files.

## Quick Start (Docker Compose)

1. Open `docker-compose.yml` and change `/path/to/gallery` to your media folder.
2. Build and start the container:

```bash
docker compose up -d --build
```

The API listens on port `5000`, while scanning, folder watching, and background thumbnail generation run automatically inside the same container.

## Environment Variables

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `5000` | HTTP server port |
| `DATA_DIR` | `/app/data` | Base directory for DB, logs, thumbs, status files |
| `DB_PATH` | `/app/data/app.db` | SQLite database path |
| `THUMB_DIR` | `/app/data/thumbs` | Cached thumbnails directory |
| `GALLERY_PATH` | `/mnt/gallery` | Root media library path |
| `ENABLE_SCANNER` | `true` | Run background scanner, watcher & thumbnail precomputer |
| `SCAN_INTERVAL` | `21600` | Periodic full safety scan interval in seconds (6h) |
| `INITIAL_SCAN_MAX_MEDIA` | `5000` | Max files processed during initial/manual scan |
| `SCAN_WORKERS` | `0` (auto) | Number of workers for metadata scanning (set `1` or `2` for lower RAM/CPU) |
| `THUMB_WORKERS` | `0` (auto) | Number of workers for thumbnail generation (set `1` or `2` for lower RAM) |
| `WATCHDOG_POLLING` | `0` | Set to `1` for polling watcher (NFS/SMB network mounts) |
| `WATCHDOG_POLL_INTERVAL` | `5` | Polling interval in seconds when `WATCHDOG_POLLING=1` |
| `GOMEMLIMIT` | *(Go runtime)* | Soft memory ceiling (e.g., `400MiB`) |
| `GOGC` | `100` | Garbage collection aggressiveness (e.g., `50` cleans up twice as often) |
| `SECONDARY_MOUNT_PATH` | *(unset)* | Optional secondary mount for mirrored delete |
| `CORS_ALLOWED_ORIGIN` | `*` | Value for `Access-Control-Allow-Origin` header |
