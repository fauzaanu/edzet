#!/bin/sh
# Exercise the real Makefile, Electron bundling, signing, and atomic swap without touching the local app.
set -eu

export EDZET_CODESIGN_IDENTITY=-

root=$(cd "$(dirname "$0")/../.." && pwd)
stage=$(mktemp -d "${TMPDIR:-/tmp}/edzet-build-test.XXXXXX")
trap 'rm -rf "$stage"' EXIT
cd "$stage"
mkdir -p build/bin build/macos internal/version electron/dist
cp "$root/Makefile" .
cp "$root/build/macos/Info.plist" "$root/build/macos/AppIcon.icns" "$root/build/macos/package.sh" build/macos/
cp "$root/internal/version/VERSION" internal/version/
cp "$root/electron/package.json" electron/
cp -R "$root/electron/dist/." electron/dist/
ln -s "$root/electron/node_modules" electron/node_modules

# Substitute a tiny arm64 Mach-O for edzet-core. Never launch it.
compile() {
    printf 'int main(void) { return %s; }\n' "$1" |
        clang -arch arm64 -x c -o build/bin/edzet-core -
}
app="release/Edzet Electron.app"
core="$app/Contents/Resources/bin/edzet-core"
exe="$app/Contents/MacOS/Edzet Electron"

compile 0
make -o macos-binary -o electron build
codesign --verify --deep --strict "$app"
test -x "$exe"
test -x "$core"
test -f "$app/Contents/Resources/app/package.json"
test -f "$app/Contents/Resources/app/dist/main.js"
test -d "$app/Contents/Resources/app/node_modules/ws"
test ! -e "$app/Contents/Resources/app/node_modules/electron"
test ! -e "$app/Contents/Resources/app/node_modules/typescript"
test ! -e "$app/Contents/Resources/default_app.asar"
test ! -e "$app/Contents/Resources/electron.icns"

cp "$core" first
compile 1
make -o macos-binary -o electron build
codesign --verify --deep --strict "$app"
test -x "$core"
if cmp -s first "$core"; then
    echo 'Rebuilding left the old edzet-core executable in place' >&2
    exit 1
fi
test ! -e release/Edzet-Electron-macos-arm64.dmg

make -o macos-binary -o electron package-macos
hdiutil verify -quiet release/Edzet-Electron-macos-arm64.dmg
cp "$core" previous
compile 2
printf 'invalid icon' > build/macos/AppIcon.icns
if make -o macos-binary -o electron build >failed.log 2>&1; then
    echo 'An invalid bundle was accepted' >&2
    exit 1
fi
grep -q 'not a valid icon' failed.log
cmp previous "$core"
codesign --verify --deep --strict "$app"
echo 'Local build, replacement, disk image and failed-build preservation passed.'
