# shellcheck shell=bash disable=SC2154
# Edge-case walkthrough for scripts/gui-smoke.sh: image preview, paging, a narrow
# window, broken and missing config files.
# Usage: scripts/gui-smoke.sh <out> scripts/gui-steps/edge-cases.sh

clickc() { x mousemove "$1" "$2"; sleep 0.3; x click 1; }
dblc()   { x mousemove "$1" "$2"; sleep 0.3; x click --repeat 2 --delay 80 1; }
open_archive() {
  clickc 131 112; sleep 1      # connection "Demo SeaweedFS"
  clickc 160 176; sleep 2      # bucket "archive-2026"
}

launch light en
open_archive
shot edge-archive 1
dblc 420 233                   # photo.png → image preview
shot edge-image 2
x search --name "Object Storage Manager" windowsize 860 520
shot edge-narrow 2
x search --name "Object Storage Manager" windowsize 1200 780
x key Escape
dblc 420 157                   # many/ → 1005 objects, paged
sleep 2
x mousemove 600 400
for _ in $(seq 60); do x click 5; done   # scroll to the bottom
shot edge-paging 1
quit

# Broken config file.
cp /out/cfg/config.yaml /out/cfg/config.yaml.bak
printf 'connections:\n  - name: typo\n    type: minio\n    endpoint: http://x\n    acess_key_id: k\n    secret_access_key: s\n' > /out/cfg/config.yaml
launch dark zh-CN
shot edge-config-error 1
quit

# First start: no config file yet → a template is created.
rm /out/cfg/config.yaml
launch light zh-TW
shot edge-first-run 1
quit
cp /out/cfg/config.yaml /out/edge-template.yaml
mv /out/cfg/config.yaml.bak /out/cfg/config.yaml
