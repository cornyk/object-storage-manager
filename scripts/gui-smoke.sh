#!/usr/bin/env bash
# GUI smoke test: starts a test S3 server with sample data, runs the Linux build
# on a virtual display (Xvfb) and takes screenshots.
# Usage: scripts/gui-smoke.sh <output dir> [steps script]
#   The steps script runs inside the container (bash) and can use:
#   launch <theme> <lang> | shot <name> [delay] | quit | x <xdotool args>
#   Without it, one screenshot per theme (light/dark) × language is taken.
# Requires `scripts/build.sh linux` first.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$(mkdir -p "${1:?usage: gui-smoke.sh <output dir> [steps]}" && cd "$1" && pwd)"
STEPS="${2:-}"
bins=("$ROOT"/dist/osm-*-linux-amd64)
BIN="${bins[-1]}"
[ -x "$BIN" ] || { echo "no Linux build in dist/; run scripts/build.sh linux first" >&2; exit 1; }
# shellcheck source=scripts/lib-s3.sh
source "$ROOT/scripts/lib-s3.sh"
NET=osm-gui-net
start_test_s3 "$NET" osm-gui-s3
OSM_DOCKER_ARGS="--network $NET" "$ROOT/scripts/dev.sh" go run ./tools/seed "$S3_ENDPOINT" "$S3_AK" "$S3_SK"

mkdir -p "$OUT/cfg"
cat > "$OUT/cfg/config.yaml" <<YAML
# Test connections (SeaweedFS on a throw-away Docker network)
connections:
  - name: Demo SeaweedFS
    type: minio
    endpoint: $S3_ENDPOINT
    bucket: demo
    access_key_id: $S3_AK
    secret_access_key: $S3_SK
  - name: Archive
    type: minio
    endpoint: $S3_ENDPOINT
    bucket: archive-2026
    access_key_id: $S3_AK
    secret_access_key: $S3_SK
  - name: Logs only
    type: minio
    endpoint: $S3_ENDPOINT
    bucket: demo
    prefix: logs
    access_key_id: $S3_AK
    secret_access_key: $S3_SK
  - name: Broken credentials
    type: minio
    endpoint: $S3_ENDPOINT
    bucket: demo
    access_key_id: wrong
    secret_access_key: wrong
  - name: One bucket (read/write/list)
    type: minio
    endpoint: $S3_ENDPOINT
    bucket: $S3_PERM_BUCKET
    access_key_id: $S3_RW_AK
    secret_access_key: $S3_RW_SK
  - name: One bucket (no list)
    type: minio
    endpoint: $S3_ENDPOINT
    bucket: $S3_PERM_BUCKET
    access_key_id: $S3_NOLIST_AK
    secret_access_key: $S3_NOLIST_SK
YAML

if [ -n "$STEPS" ]; then cp "$STEPS" "$OUT/steps.sh"; else
cat > "$OUT/steps.sh" <<'STEPS'
for theme in light dark; do
  for lang in zh-CN zh-TW en; do
    launch "$theme" "$lang"
    x mousemove 400 318 click 1; sleep 0.3
    x mousemove 400 318 click --repeat 2 --delay 80 1
    shot "$theme-$lang" 2.5
    quit
  done
done
STEPS
fi

docker run --rm --network "$NET" -u "$(id -u):$(id -g)" -e HOME=/tmp \
  -e OSM_CONFIG=/out/cfg/config.yaml -e WEBKIT_DISABLE_COMPOSITING_MODE=1 \
  -v "$OUT":/out -v "$BIN":/app/osm:ro osm-guitest:latest bash -c '
    Xvfb :99 -screen 0 1280x800x24 >/dev/null 2>&1 &
    export DISPLAY=:99; sleep 1
    APP=
    launch() {  # launch <theme> <lang>
      printf "{\"theme\":\"%s\",\"language\":\"%s\"}" "$1" "$2" > /out/cfg/settings.json
      /app/osm >>/out/app.log 2>&1 & APP=$!
      sleep 5
    }
    quit() { kill $APP 2>/dev/null; wait $APP 2>/dev/null; APP=; }
    shot() { sleep "${2:-1.5}"; import -window root "/out/$1.png"; }
    x() { xdotool "$@"; }
    source /out/steps.sh
    [ -n "$APP" ] && quit
    true
  '
ls "$OUT"/*.png
