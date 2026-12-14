# shellcheck shell=bash disable=SC2154
# Steps for scripts/gui-smoke.sh that produce the README screenshots.
# Coordinates assume the default 1200×780 window on a 1280×800 screen.
# Usage: scripts/gui-smoke.sh <out> scripts/gui-steps/readme.sh

clickc() { x mousemove "$1" "$2"; sleep 0.3; x click 1; }
dblc()   { x mousemove "$1" "$2"; sleep 0.3; x click --repeat 2 --delay 80 1; }

open_demo() {
  clickc 150 126; sleep 2      # connection "Demo SeaweedFS" (bucket demo)
}
edit_demo() {                  # hover the connection, click its edit button
  x mousemove 150 126; sleep 0.5
  clickc 258 126; sleep 1.5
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

# Connection editor (stored secrets are never shown).
for lang in zh-CN en; do
  launch light "$lang"
  open_demo
  edit_demo
  x mousemove 640 700
  shot "conn-editor-$lang" 0.5
  quit
done

# Broken credentials.
launch dark zh-TW
clickc 150 264; sleep 3          # "Broken credentials"
shot broken-credentials 1
quit
