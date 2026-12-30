#!/bin/bash
set -e
source /opt/gow/launch-comp.sh
export SWAY_STOP_ON_APP_EXIT=yes
launcher /opt/iglo/run-gba
