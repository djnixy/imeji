# Imeji (Single-Binary Go Port)

All-in-one Go rewrite of the Imeji media gallery API, background scanner, real-time folder watcher, and thumbnail generator in a single binary and container (no auth required).

## Quick Start (Docker Compose)

1. Open `docker-compose.yml` and change `/path/to/gallery` to your media folder.
2. Start the container:

```bash
docker compose up -d --build
```

The API listens on port `5000`, while scanning, folder watching, and background thumbnail generation run automatically inside the same container.

## Building Locally

Requires Go 1.23+, `gcc`, and `ffmpeg`/`ffprobe` in `PATH`.

```bash
make tidy
make build
./bin/imeji
```

Optional CLI flags:
- `./bin/imeji --no-scanner` — run only the HTTP API.
- `./bin/imeji --scan-once` — run a single scan and exit.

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
| `WATCHDOG_POLLING` | `0` | Set to `1` for polling watcher (NFS/SMB network mounts) |
| `WATCHDOG_POLL_INTERVAL` | `5` | Polling interval in seconds when `WATCHDOG_POLLING=1` |
| `SECONDARY_MOUNT_PATH` | *(unset)* | Optional secondary mount for mirrored delete |
| `CORS_ALLOWED_ORIGIN` | `*` | Value for `Access-Control-Allow-Origin` header |
