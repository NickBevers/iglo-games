#!/bin/sh
set -eu

if [ "$#" -ne 3 ]; then
    echo "Usage: build.sh SOURCE_ARCHIVE PATCH OUTPUT" >&2
    exit 2
fi
src=$(realpath "$1")
patch_file=$(realpath "$2")
out=$(realpath -m "$3")
parent=$(dirname "$out")
mkdir -p "$parent"
before=$(sha256sum "$src" | cut -d' ' -f1)
test "$before" = "245ef18c8fa8fbd9fbb5eb25cf43e17c6aace2f95c1ed99873cbd794012bb232"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar --extract --gzip --file "$src" --directory "$work" --strip-components=1
cd "$work"
patch -p1 < "$patch_file"
# Match the launched profile's GL, PulseAudio and udev drivers. Use the
# libraries from the same Ubuntu release as the deployed ES-DE image.
./configure --disable-qt --disable-sdl --enable-sdl2 --enable-opengl --enable-x11 \
    --enable-wayland --enable-udev --enable-pulse --enable-command \
    --disable-ffmpeg --disable-discord
make -j"${IGLO_RETROARCH_BUILD_JOBS:-2}"
./retroarch --features | grep -Fx "Iglo checkpoint stdin v1"
install -m 0755 retroarch "$out"
