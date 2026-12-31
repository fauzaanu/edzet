#!/bin/sh
# Installs the Edzet Electron bundle for the current user under ~/.local without root.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
prefix=${PREFIX:-"$HOME/.local"}
data=${XDG_DATA_HOME:-"$HOME/.local/share"}
dest="$prefix/lib/edzet"

if [ ! -x "$here/edzet" ]; then
    echo "Expected Edzet executable at $here/edzet." >&2
    exit 1
fi

mkdir -p "$prefix/bin" "$prefix/lib" "$data/applications" "$data/icons/hicolor/512x512/apps"
stage=$(mktemp -d "$prefix/lib/.edzet-install.XXXXXX")
desktop_tmp=""
trap 'rm -rf "$stage" "$desktop_tmp"' EXIT

cp -Rp "$here/." "$stage/"
rm -f "$stage/install.sh" "$stage/edzet.desktop"
chmod 755 "$stage/edzet"
if [ -f "$stage/resources/bin/edzet-core" ]; then
    chmod 755 "$stage/resources/bin/edzet-core"
fi
if [ -f "$stage/chrome_crashpad_handler" ]; then
    chmod 755 "$stage/chrome_crashpad_handler"
fi
if [ -f "$stage/chrome-sandbox" ]; then
    chmod 755 "$stage/chrome-sandbox"
fi

if [ -e "$dest" ]; then
    rm -rf "$dest"
fi
mv "$stage" "$dest"
ln -sf "$dest/edzet" "$prefix/bin/edzet"

install -m 644 "$here/edzet.png" "$data/icons/hicolor/512x512/apps/edzet.png"
desktop_tmp=$(mktemp)
sed "s|^Exec=.*$|Exec=$prefix/bin/edzet %U|" "$here/edzet.desktop" >"$desktop_tmp"
install -m 644 "$desktop_tmp" "$data/applications/edzet.desktop"
rm -f "$desktop_tmp"

if command -v update-desktop-database >/dev/null 2>&1; then
    update-desktop-database "$data/applications" >/dev/null 2>&1 || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
    gtk-update-icon-cache -qt "$data/icons/hicolor" >/dev/null 2>&1 || true
fi
echo "Installed Edzet to $dest (launcher: $prefix/bin/edzet)"
