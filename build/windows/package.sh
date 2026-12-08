#!/bin/sh
# Cross-compiles native Windows desktop builds of Edzet from macOS, Linux
# or Windows (Git Bash). Wails uses WebView2 on Windows, so no cgo or C
# toolchain is involved. Output, per architecture:
#   release/Edzet-windows-<arch>/Edzet.exe (+ README.txt)
#   release/Edzet-windows-<arch>.zip
#   release/Edzet-windows-<arch>-setup.exe (when makensis is installed)
# The previous release stays in place unless the new build verifies.
set -eu

cd "$(dirname "$0")/../.."
version=${EDZET_VERSION:-$(cat internal/version/VERSION)}
version=$(printf '%s' "$version" | tr -d '\r\n')
arches=${EDZET_WINDOWS_ARCHES:-"amd64 arm64"}
wails=${WAILS:-build/bin/wails3-v3.1.0}

if [ ! -f frontend/dist/index.html ]; then
    echo "frontend/dist is empty. Build the frontend first (make frontend)." >&2
    exit 1
fi
if [ ! -x "$wails" ]; then
    echo "Wails CLI not found at $wails. Run make $wails first." >&2
    exit 1
fi
num_version=${version%%-*}
case "$num_version" in
    *[!0-9.]* | "" | .* | *. | *..*)
        echo "EDZET_VERSION must start with a numeric version, such as 0.1.0." >&2
        exit 1
        ;;
esac
version4=$(printf '%s.0.0.0' "$num_version" | cut -d. -f1-4)

mkdir -p release
stage=$(mktemp -d release/.edzet-windows.XXXXXX)
cleanup() {
    for arch in amd64 arm64; do
        [ -f "cmd/edzet/rsrc_windows_$arch.syso" ] && rm -f "cmd/edzet/rsrc_windows_$arch.syso"
    done
    [ -n "$stage" ] && rm -rf "$stage"
}
trap cleanup EXIT

sed -e "s/@VERSION4@/$version4/g" -e "s/@VERSION@/$version/g" build/windows/Edzet.exe.manifest.in >"$stage/Edzet.exe.manifest"
sed -e "s/@VERSION4@/$version4/g" -e "s/@VERSION@/$version/g" build/windows/info.json.in >"$stage/info.json"

winpath() {
    if command -v cygpath >/dev/null 2>&1; then
        cygpath -wa "$1"
    else
        case "$1" in
            /*) printf '%s\n' "$1" ;;
            *) printf '%s/%s\n' "$(pwd)" "$1" ;;
        esac
    fi
}

makensis_bin=""
if command -v makensis >/dev/null 2>&1; then
    makensis_bin=$(command -v makensis)
elif [ -x "/c/Program Files (x86)/NSIS/makensis.exe" ]; then
    makensis_bin="/c/Program Files (x86)/NSIS/makensis.exe"
elif [ -x "/c/Program Files/NSIS/makensis.exe" ]; then
    makensis_bin="/c/Program Files/NSIS/makensis.exe"
elif [ "${EDZET_WINDOWS_REQUIRE_INSTALLER:-0}" = 1 ]; then
    echo "makensis (NSIS) is required to build Windows installers." >&2
    exit 1
fi

archive() { # archive <zip> <dir-name> (run inside $stage)
    if command -v zip >/dev/null 2>&1; then
        (cd "$stage" && zip -qrX "$1" "$2")
    elif command -v python3 >/dev/null 2>&1 && python3 -I -c 'import zipfile' >/dev/null 2>&1; then
        (cd "$stage" && python3 -I -m zipfile -c "$1" "$2")
    elif command -v python >/dev/null 2>&1 && python -I -c 'import zipfile' >/dev/null 2>&1; then
        (cd "$stage" && python -I -m zipfile -c "$1" "$2")
    elif command -v powershell.exe >/dev/null 2>&1; then
        (cd "$stage" && powershell.exe -NoProfile -Command "Compress-Archive -Path '$2' -DestinationPath '$1' -Force")
    else
        echo "zip, python3, python or powershell.exe is required to create $1." >&2
        exit 1
    fi
}

verify_zip() { # verify_zip <zip-path>
    if command -v unzip >/dev/null 2>&1; then
        unzip -tq "$1" >/dev/null
    elif command -v python3 >/dev/null 2>&1 && python3 -I -c 'import zipfile' >/dev/null 2>&1; then
        python3 -I -m zipfile -t "$1" >/dev/null
    elif command -v python >/dev/null 2>&1 && python -I -c 'import zipfile' >/dev/null 2>&1; then
        python -I -m zipfile -t "$1" >/dev/null
    else
        test -s "$1"
    fi
}

for arch in $arches; do
    case "$arch" in
        amd64) expect='PE32\+ executable.*\(GUI\).*(x86-64|AMD64)' ;;
        arm64) expect='PE32\+ executable.*\(GUI\).*(Aarch64|ARM64)' ;;
        *)
            echo "Unsupported Windows architecture: $arch" >&2
            exit 1
            ;;
    esac
    name="Edzet-windows-$arch"
    out="$stage/$name"
    mkdir -p "$out"
    syso="cmd/edzet/rsrc_windows_$arch.syso"
    # The resource object carries the icon, DPI-aware manifest and version
    # info. Go links *_windows_<arch>.syso files automatically.
    "$wails" generate syso -arch "$arch" -icon build/windows/Edzet.ico \
        -manifest "$stage/Edzet.exe.manifest" -info "$stage/info.json" -out "$syso"
    GOOS=windows GOARCH="$arch" CGO_ENABLED=0 go build -tags production -trimpath \
        -ldflags "-H windowsgui -s -w" -o "$out/Edzet.exe" ./cmd/edzet
    rm -f "$syso"
    description=$(file -b "$out/Edzet.exe")
    printf '%s: %s\n' "$name/Edzet.exe" "$description"
    if ! printf '%s\n' "$description" | grep -Eqi "$expect"; then
        echo "$name/Edzet.exe is not a Windows GUI $arch executable." >&2
        exit 1
    fi
    install -m 644 build/windows/README.txt "$out/README.txt"
    archive "$name.zip" "$name"
    verify_zip "$stage/$name.zip"
    if [ -n "$makensis_bin" ]; then
        MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL="*" "$makensis_bin" -V2 \
            -DVERSION="$version" \
            -DVERSION4="$version4" \
            -DARCH="$arch" \
            -DSRCDIR="$(winpath "$out")" \
            -DICON="$(winpath "build/windows/Edzet.ico")" \
            -DOUTFILE="$(winpath "$stage/$name-setup.exe")" \
            "$(winpath "build/windows/installer.nsi")"
        if [ ! -s "$stage/$name-setup.exe" ]; then
            echo "NSIS installer was not created for $arch." >&2
            exit 1
        fi
    fi
done

# Publish only after every architecture verified. A replaced folder moves into
# the stage first, so it is removed with the stage instead of before the swap.
for arch in $arches; do
    name="Edzet-windows-$arch"
    if [ -e "release/$name" ]; then
        mv "release/$name" "$stage/previous-$arch"
    fi
    mv "$stage/$name" "release/$name"
    mv -f "$stage/$name.zip" "release/$name.zip"
    printf 'Windows %s build written to release/%s.zip\n' "$arch" "$name"
    if [ -n "$makensis_bin" ]; then
        mv -f "$stage/$name-setup.exe" "release/$name-setup.exe"
        printf 'Windows %s installer written to release/%s-setup.exe\n' "$arch" "$name"
    fi
done
