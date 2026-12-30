#!/bin/sh
# The pinned ES-DE image uses Dolphin 2609 and Xwayland 24.1.14.
# Checked with their command line help on 2026-12-21. Let Xwayland
# choose the local display and announce when it is ready.
set -eu
umask 077
export QT_QPA_PLATFORM=xcb
number=$(mktemp /tmp/iglo-xdisplay.XXXXXXXX)
Xwayland -nolisten tcp -fullscreen -displayfd 3 3>"$number" &
server=$!
for i in $(seq 1 100); do
    kill -0 "$server" || exit 1
    if IFS= read -r display < "$number"; then
        case "$display" in
            ""|*[!0-9]*) exit 1 ;;
        esac
        export DISPLAY=":$display"
        exec /Applications/dolphin-emu.AppImage "$@"
    fi
    sleep .05
done
exit 1
