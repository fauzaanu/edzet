#!/bin/sh
# Cross-compiles native Windows desktop builds of Fusedocs from macOS, Linux
# or Windows (Git Bash). Wails uses WebView2 on Windows, so no cgo or C
# toolchain is involved. Output, per architecture:
#   release/Fusedocs-windows-<arch>/Fusedocs.exe (+ README.txt)
#   release/Fusedocs-windows-<arch>.zip
# The previous release stays in place unless the new build verifies.
set -eu

cd "$(dirname "$0")/../.."
version=${FUSEDOCS_VERSION:-0.1.0}
arches=${FUSEDOCS_WINDOWS_ARCHES:-"amd64 arm64"}
wails=${WAILS:-build/bin/wails3-v3.1.0}

if [ ! -f frontend/dist/index.html ]; then
    echo "frontend/dist is empty. Build the frontend first (make frontend)." >&2
    exit 1
fi
if [ ! -x "$wails" ]; then
    echo "Wails CLI not found at $wails. Run make $wails first." >&2
    exit 1
fi
case "$version" in
    *[!0-9.]* | "" | .* | *. | *..*)
        echo "FUSEDOCS_VERSION must be numeric, such as 0.1.0." >&2
        exit 1
        ;;
esac
version4=$(printf '%s.0.0.0' "$version" | cut -d. -f1-4)

mkdir -p release
stage=$(mktemp -d release/.fusedocs-windows.XXXXXX)
cleanup() {
    for arch in amd64 arm64; do
        [ -f "cmd/fusedocs/rsrc_windows_$arch.syso" ] && rm -f "cmd/fusedocs/rsrc_windows_$arch.syso"
    done
    find "$stage" -depth -delete
}
trap cleanup EXIT

sed -e "s/@VERSION4@/$version4/g" -e "s/@VERSION@/$version/g" build/windows/Fusedocs.exe.manifest.in >"$stage/Fusedocs.exe.manifest"
sed -e "s/@VERSION4@/$version4/g" -e "s/@VERSION@/$version/g" build/windows/info.json.in >"$stage/info.json"

archive() { # archive <zip> <dir-name> (run inside $stage)
    if command -v zip >/dev/null 2>&1; then
        (cd "$stage" && zip -qrX "$1" "$2")
    elif command -v python3 >/dev/null 2>&1; then
        (cd "$stage" && python3 -I -m zipfile -c "$1" "$2")
    else
        echo "zip or python3 is required to create $1." >&2
        exit 1
    fi
}

for arch in $arches; do
    case "$arch" in
        amd64) expect='PE32\+ executable \(GUI\) x86-64' ;;
        arm64) expect='PE32\+ executable \(GUI\) (Aarch64|ARM64)' ;;
        *)
            echo "Unsupported Windows architecture: $arch" >&2
            exit 1
            ;;
    esac
    name="Fusedocs-windows-$arch"
    out="$stage/$name"
    mkdir -p "$out"
    syso="cmd/fusedocs/rsrc_windows_$arch.syso"
    # The resource object carries the icon, DPI-aware manifest and version
    # info. Go links *_windows_<arch>.syso files automatically.
    "$wails" generate syso -arch "$arch" -icon build/windows/Fusedocs.ico \
        -manifest "$stage/Fusedocs.exe.manifest" -info "$stage/info.json" -out "$syso"
    GOOS=windows GOARCH="$arch" CGO_ENABLED=0 go build -tags production -trimpath \
        -ldflags "-H windowsgui -s -w" -o "$out/Fusedocs.exe" ./cmd/fusedocs
    rm -f "$syso"
    description=$(file -b "$out/Fusedocs.exe")
    printf '%s: %s\n' "$name/Fusedocs.exe" "$description"
    if ! printf '%s\n' "$description" | grep -Eq "$expect"; then
        echo "$name/Fusedocs.exe is not a Windows GUI $arch executable." >&2
        exit 1
    fi
    install -m 644 build/windows/README.txt "$out/README.txt"
    archive "$name.zip" "$name"
    unzip -tq "$stage/$name.zip" >/dev/null 2>&1 || python3 -I -m zipfile -t "$stage/$name.zip" >/dev/null
done

# Publish only after every architecture verified. A replaced folder moves into
# the stage first, so it is removed with the stage instead of before the swap.
for arch in $arches; do
    name="Fusedocs-windows-$arch"
    if [ -e "release/$name" ]; then
        mv "release/$name" "$stage/previous-$arch"
    fi
    mv "$stage/$name" "release/$name"
    mv -f "$stage/$name.zip" "release/$name.zip"
    printf 'Windows %s build written to release/%s.zip\n' "$arch" "$name"
done
