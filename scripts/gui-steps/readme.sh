# shellcheck shell=bash disable=SC2154
# Steps for scripts/gui-smoke.sh that produce the README screenshots.
# Coordinates assume the default 1200×780 window on a 1280×800 screen.
# Usage: scripts/gui-smoke.sh <out> scripts/gui-steps/readme.sh

clickc() { x mousemove "$1" "$2"; sleep 0.3; x click 1; }
dblc()   { x mousemove "$1" "$2"; sleep 0.3; x click --repeat 2 --delay 80 1; }

open_demo() {
  clickc 131 112; sleep 1      # connection "Demo SeaweedFS"
  clickc 160 146; sleep 2      # bucket "demo"
}

for theme in light dark; do
  for lang in zh-CN en; do
    launch "$theme" "$lang"
    open_demo
    dblc 420 347                 # README.md → preview
    shot "browse-$theme-$lang" 2
    quit
  done
done

# Delete confirmation and the task panel.
launch light zh-CN
open_demo
clickc 310 347                   # tick "README.md"
x key Delete
shot delete-modal 1
x key Return
shot task-done 3
quit

# Configuration error state and broken credentials.
launch dark zh-TW
clickc 131 142; sleep 3          # "Broken credentials"
shot broken-credentials 1
quit
