#!/bin/bash
# ES-DE b718b0a0, reviewed 2026-12-21. Keep the compositor command fixed.
source /opt/gow/launch-comp.sh || exit 1
export SWAY_STOP_ON_APP_EXIT=yes
launcher /opt/iglo/run-gba
