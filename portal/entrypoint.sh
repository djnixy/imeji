#!/bin/sh
set -e

CONFIG_FILE=/usr/share/nginx/html/config.js

if [ -n "${API_HOST:-}" ]; then
  API_HOST=$(printf '%s' "${API_HOST}" | sed 's:/*$::')
  export API_HOST
fi

BATCH_SIZE="${GALLERY_BATCH_SIZE:-${VITE_GALLERY_BATCH_SIZE:-}}"
PRELOAD_COUNT="${RANDOM_PRELOAD_COUNT:-${VITE_RANDOM_PRELOAD_COUNT:-}}"
ZOOM_LEVEL="${ZOOM_LEVEL:-${VITE_ZOOM_LEVEL:-}}"

cat <<EOF > "${CONFIG_FILE}"
window.env = {
  GALLERY_BATCH_SIZE: "${BATCH_SIZE}",
  RANDOM_PRELOAD_COUNT: "${PRELOAD_COUNT}",
  ZOOM_LEVEL: "${ZOOM_LEVEL}"
};
EOF

exec /docker-entrypoint.sh "$@"
