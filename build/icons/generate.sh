#!/bin/sh
# Regenerates every platform icon from build/icons/fusedocs.svg on macOS.
# Rendering is offscreen (AppKit SVG into a bitmap); no window is opened.
# Outputs are committed so platform builds do not need these tools.
set -eu

if [ "$(uname -s)" != Darwin ]; then
    echo "Icon generation uses AppKit's SVG renderer and iconutil; run it on macOS." >&2
    exit 1
fi
command -v magick >/dev/null || { echo "ImageMagick (magick) is required to assemble Fusedocs.ico." >&2; exit 1; }

cd "$(dirname "$0")/../.."
svg=build/icons/fusedocs.svg
work=$(mktemp -d "${TMPDIR:-/tmp}/fusedocs-icons.XXXXXX")
trap 'find "$work" -depth -delete' EXIT

swiftc -O -o "$work/render" build/icons/render.swift
render() { "$work/render" "$1" "$2" "$3"; }

# macOS uses the full 1024 canvas, whose margin follows the Big Sur icon grid.
render "$svg" build/icons/fusedocs-1024.png 1024
iconset="$work/AppIcon.iconset"
mkdir -p "$iconset"
for size in 16 32 64 128 256 512; do
    render "$svg" "$iconset/icon_${size}x${size}.png" "$size"
    render "$svg" "$iconset/icon_${size}x${size}@2x.png" $((size * 2))
done
iconutil -c icns -o build/macos/AppIcon.icns "$iconset"

# Windows and Linux icons fill more of their square, so crop to the tile.
tight="$work/fusedocs-tight.svg"
sed 's/viewBox="0 0 1024 1024"/viewBox="84 84 856 856"/' "$svg" >"$tight"
set --
for size in 256 128 64 48 32 24 16; do
    render "$tight" "$work/ico-$size.png" "$size"
    set -- "$@" "$work/ico-$size.png"
done
magick "$@" build/windows/Fusedocs.ico
render "$tight" build/linux/fusedocs.png 512
render "$tight" cmd/fusedocs/appicon.png 256

file build/icons/fusedocs-1024.png build/macos/AppIcon.icns build/windows/Fusedocs.ico build/linux/fusedocs.png cmd/fusedocs/appicon.png
