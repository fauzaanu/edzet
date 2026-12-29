#!/bin/sh
# Installs Edzet for the current user under ~/.local without root.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
prefix=${PREFIX:-"$HOME/.local"}
data=${XDG_DATA_HOME:-"$HOME/.local/share"}
install -Dm755 "$here/edzet-core" "$prefix/bin/edzet-core"
install -Dm644 "$here/edzet.png" "$data/icons/hicolor/512x512/apps/edzet.png"
sed "s|^Exec=edzet-core$|Exec=$prefix/bin/edzet-core|" "$here/edzet.desktop" >"$here/.edzet.desktop.tmp"
install -Dm644 "$here/.edzet.desktop.tmp" "$data/applications/edzet.desktop"
rm -f "$here/.edzet.desktop.tmp"
if command -v update-desktop-database >/dev/null 2>&1; then
    update-desktop-database "$data/applications" >/dev/null 2>&1 || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
    gtk-update-icon-cache -qt "$data/icons/hicolor" >/dev/null 2>&1 || true
fi
echo "Installed Edzet to $prefix/bin/edzet-core"
