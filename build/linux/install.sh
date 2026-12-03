#!/bin/sh
# Installs FuseDocs for the current user under ~/.local without root.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
prefix=${PREFIX:-"$HOME/.local"}
data=${XDG_DATA_HOME:-"$HOME/.local/share"}
install -Dm755 "$here/fusedocs" "$prefix/bin/fusedocs"
install -Dm644 "$here/fusedocs.png" "$data/icons/hicolor/512x512/apps/fusedocs.png"
sed "s|^Exec=fusedocs$|Exec=$prefix/bin/fusedocs|" "$here/fusedocs.desktop" >"$here/.fusedocs.desktop.tmp"
install -Dm644 "$here/.fusedocs.desktop.tmp" "$data/applications/fusedocs.desktop"
rm -f "$here/.fusedocs.desktop.tmp"
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$data/applications" >/dev/null 2>&1 || true
command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -qt "$data/icons/hicolor" >/dev/null 2>&1 || true
echo "Installed FuseDocs to $prefix/bin/fusedocs"
