#!/bin/sh
# Builds Linux desktop releases of Edzet:
#   release/Edzet-linux-<arch>/  (edzet, edzet.desktop, edzet.png,
#                                    install.sh, README)
#   release/Edzet-linux-<arch>.tar.gz
#
# EDZET_LINUX_BACKEND picks how Wails reaches GTK and WebKitGTK:
#   purego-gtk3  CGO-free, loads GTK 3 + WebKit2GTK 4.1 at runtime. Cross-
#                compiles from any host (default off Linux).
#   cgo-gtk3     links GTK 3 + WebKit2GTK 4.1 with cgo. Needs libgtk-3-dev and
#                libwebkit2gtk-4.1-dev and a native-arch host (default on Linux
#                when those development packages are present).
#   purego, cgo  the same for GTK 4 + WebKitGTK 6.0 (libgtk-4-dev and
#                libwebkitgtk-6.0-dev for cgo).
# The previous release stays in place unless the new build verifies.
set -eu

cd "$(dirname "$0")/../.."
version=$(cat internal/version/VERSION)
host_os=$(uname -s)
host_arch=$(go env GOHOSTARCH)
arches=${EDZET_LINUX_ARCHES:-}
backend=${EDZET_LINUX_BACKEND:-auto}

if [ ! -f frontend/dist/index.html ]; then
    echo "frontend/dist is empty. Build the frontend first (make frontend)." >&2
    exit 1
fi
if [ "$backend" = auto ]; then
    if [ "$host_os" = Linux ] && command -v pkg-config >/dev/null 2>&1 &&
        pkg-config --exists gtk+-3.0 webkit2gtk-4.1; then
        backend=cgo-gtk3
    else
        backend=purego-gtk3
    fi
fi
case "$backend" in
    purego-gtk3) tags=production,purego,gtk3 cgo=0 ;;
    purego) tags=production,purego cgo=0 ;;
    cgo-gtk3) tags=production,gtk3 cgo=1 ;;
    cgo) tags=production cgo=1 ;;
    *)
        echo "Unknown EDZET_LINUX_BACKEND: $backend" >&2
        exit 1
        ;;
esac
case "$backend" in
    *gtk3)
        runtime='- Debian/Ubuntu: libgtk-3-0 libwebkit2gtk-4.1-0
- Fedora: gtk3 webkit2gtk4.1
- Arch: gtk3 webkit2gtk-4.1'
        ;;
    *)
        runtime='- Debian 12+/Ubuntu 24.04+: libgtk-4-1 libwebkitgtk-6.0-4
- Fedora: gtk4 webkitgtk6.0
- Arch: gtk4 webkitgtk-6.0'
        ;;
esac
if [ "$cgo" = 1 ]; then
    if [ "$host_os" != Linux ]; then
        echo "The $backend backend links GTK with cgo and must build on Linux." >&2
        echo "Use EDZET_LINUX_BACKEND=purego-gtk3 to cross-compile from $host_os." >&2
        exit 1
    fi
    arches=${arches:-$host_arch}
    for arch in $arches; do
        if [ "$arch" != "$host_arch" ] && [ -z "${CC:-}" ]; then
            echo "Building $arch with cgo on a $host_arch host needs a cross C compiler in CC." >&2
            exit 1
        fi
    done
    note="$backend (linked with cgo)"
else
    arches=${arches:-"amd64 arm64"}
    note="$backend (CGO-free; GTK and WebKitGTK load at runtime)"
fi

mkdir -p release
stage=$(mktemp -d release/.edzet-linux.XXXXXX)
trap 'find "$stage" -depth -delete' EXIT

for arch in $arches; do
    case "$arch" in
        amd64) expect='ELF 64-bit LSB .*x86-64' ;;
        arm64) expect='ELF 64-bit LSB .*(aarch64|ARM aarch64)' ;;
        *)
            echo "Unsupported Linux architecture: $arch" >&2
            exit 1
            ;;
    esac
    name="Edzet-linux-$arch"
    out="$stage/$name"
    mkdir -p "$out"
    GOOS=linux GOARCH="$arch" CGO_ENABLED="$cgo" go build -tags "$tags" -trimpath \
        -ldflags "-s -w" -o "$out/edzet" ./cmd/edzet
    description=$(file -b "$out/edzet")
    printf '%s: %s\n' "$name/edzet" "$description"
    if ! printf '%s\n' "$description" | grep -Eq "$expect"; then
        echo "$name/edzet is not a Linux $arch executable." >&2
        exit 1
    fi
    install -m 644 build/linux/edzet.desktop "$out/edzet.desktop"
    install -m 644 build/linux/edzet.png "$out/edzet.png"
    install -m 755 build/linux/install.sh "$out/install.sh"
    EDZET_README_VERSION=$version EDZET_README_ARCH=$arch EDZET_README_NOTE=$note EDZET_README_RUNTIME=$runtime awk '
        { gsub(/@VERSION@/, ENVIRON["EDZET_README_VERSION"]); gsub(/@ARCH@/, ENVIRON["EDZET_README_ARCH"]); gsub(/@BACKEND_NOTE@/, ENVIRON["EDZET_README_NOTE"]) }
        /^@RUNTIME@$/ { print ENVIRON["EDZET_README_RUNTIME"]; next }
        { print }' build/linux/README.in >"$out/README"
    if command -v desktop-file-validate >/dev/null 2>&1; then
        desktop-file-validate "$out/edzet.desktop"
    fi
    (cd "$stage" && COPYFILE_DISABLE=1 tar -czf "$name.tar.gz" "$name")
    tar -tzf "$stage/$name.tar.gz" >/dev/null
done

for arch in $arches; do
    name="Edzet-linux-$arch"
    if [ -e "release/$name" ]; then
        mv "release/$name" "$stage/previous-$arch"
    fi
    mv "$stage/$name" "release/$name"
    mv -f "$stage/$name.tar.gz" "release/$name.tar.gz"
    printf 'Linux %s build written to release/%s.tar.gz\n' "$arch" "$name"
done
