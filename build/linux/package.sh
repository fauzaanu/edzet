#!/bin/sh
# Builds pure-Go (CGO_ENABLED=0) Linux edzet-core releases of Edzet:
#   release/Edzet-linux-<arch>/  (edzet-core, edzet.desktop, edzet.png,
#                                 install.sh, README)
#   release/Edzet-linux-<arch>.tar.gz
#   release/Edzet-linux-<arch>.deb (when dpkg-deb is installed)
#
# Cross-compiles from any host with no cgo or native UI headers required.
# The previous release stays in place unless the new build verifies.
set -eu

cd "$(dirname "$0")/../.."
version=$(cat internal/version/VERSION)
arches=${EDZET_LINUX_ARCHES:-"amd64 arm64"}

if [ ! -f frontend/dist/index.html ]; then
    echo "frontend/dist is empty. Build the frontend first (make frontend)." >&2
    exit 1
fi

have_dpkg_deb=0
if command -v dpkg-deb >/dev/null 2>&1; then
    have_dpkg_deb=1
elif [ "${EDZET_LINUX_REQUIRE_DEB:-0}" = 1 ]; then
    echo "dpkg-deb is required to build Debian packages." >&2
    exit 1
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
    GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -tags production -trimpath \
        -ldflags "-s -w" -o "$out/edzet-core" ./cmd/edzet
    description=$(file -b "$out/edzet-core")
    printf '%s: %s\n' "$name/edzet-core" "$description"
    if ! printf '%s\n' "$description" | grep -Eq "$expect"; then
        echo "$name/edzet-core is not a Linux $arch executable." >&2
        exit 1
    fi
    install -m 644 build/linux/edzet.desktop "$out/edzet.desktop"
    install -m 644 build/linux/edzet.png "$out/edzet.png"
    install -m 755 build/linux/install.sh "$out/install.sh"
    EDZET_README_VERSION=$version EDZET_README_ARCH=$arch awk '
        { gsub(/@VERSION@/, ENVIRON["EDZET_README_VERSION"]); gsub(/@ARCH@/, ENVIRON["EDZET_README_ARCH"]); print }' \
        build/linux/README.in >"$out/README"
    if command -v desktop-file-validate >/dev/null 2>&1; then
        desktop-file-validate "$out/edzet.desktop"
    fi
    (cd "$stage" && COPYFILE_DISABLE=1 tar -czf "$name.tar.gz" "$name")
    tar -tzf "$stage/$name.tar.gz" >/dev/null
    if [ "$have_dpkg_deb" = 1 ]; then
        deb_root="$stage/deb-$arch"
        mkdir -p "$deb_root/DEBIAN" "$deb_root/usr/bin" \
            "$deb_root/usr/share/applications" \
            "$deb_root/usr/share/icons/hicolor/512x512/apps"
        install -m 755 "$out/edzet-core" "$deb_root/usr/bin/edzet-core"
        install -m 644 build/linux/edzet.desktop "$deb_root/usr/share/applications/edzet.desktop"
        install -m 644 build/linux/edzet.png "$deb_root/usr/share/icons/hicolor/512x512/apps/edzet.png"
        cat >"$deb_root/DEBIAN/control" <<EOF
Package: edzet
Version: $version
Section: editors
Priority: optional
Architecture: $arch
Maintainer: Fauzaan Gasim <fauzaan@edzet.com>
Homepage: https://edzet.com
Description: AI-first document studio for Dhivehi (Thaana) and English
 Edzet is an offline-capable Markdown document studio focused on
 Dhivehi (Thaana) and English writing.
EOF
        chmod 644 "$deb_root/DEBIAN/control"
        dpkg-deb --root-owner-group --build "$deb_root" "$stage/$name.deb" >/dev/null
        dpkg-deb --info "$stage/$name.deb" >/dev/null
        dpkg-deb --contents "$stage/$name.deb" >/dev/null
    fi
done

for arch in $arches; do
    name="Edzet-linux-$arch"
    if [ -e "release/$name" ]; then
        mv "release/$name" "$stage/previous-$arch"
    fi
    mv "$stage/$name" "release/$name"
    mv -f "$stage/$name.tar.gz" "release/$name.tar.gz"
    printf 'Linux %s build written to release/%s.tar.gz\n' "$arch" "$name"
    if [ "$have_dpkg_deb" = 1 ]; then
        mv -f "$stage/$name.deb" "release/$name.deb"
        printf 'Linux %s package written to release/%s.deb\n' "$arch" "$name"
    fi
done
