#!/bin/sh
# Exercise the real Makefile, signing and atomic swap without touching the local app.
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
stage=$(mktemp -d "${TMPDIR:-/tmp}/edzet-build-test.XXXXXX")
trap 'rm -rf "$stage"' EXIT
cd "$stage"
mkdir -p build/bin build/macos internal/version
cp "$root/Makefile" .
cp "$root/build/macos/Info.plist" "$root/build/macos/AppIcon.icns" "$root/build/macos/package.sh" build/macos/
cp "$root/internal/version/VERSION" internal/version/

# Substitute a tiny Mach-O for the Go compile. Never launch it.
compile() {
    printf 'int main(void) { return %s; }\n' "$1" |
        clang -arch arm64 -x c -o build/bin/edzet -
}
app=release/Edzet.app
exe=$app/Contents/MacOS/edzet
compile 0
make -o macos-binary build
codesign --verify --strict "$app"
cp "$exe" first
compile 1
make -o macos-binary
codesign --verify --strict "$app"
test -x "$exe"
if cmp -s first "$exe"; then
    echo 'Rebuilding left the old executable in place' >&2
    exit 1
fi
test ! -e release/Edzet-macos-arm64.dmg

make -o macos-binary package-macos
hdiutil verify -quiet release/Edzet-macos-arm64.dmg
cp "$exe" previous
compile 2
printf 'invalid icon' > build/macos/AppIcon.icns
if make -o macos-binary build >failed.log 2>&1; then
    echo 'An invalid bundle was accepted' >&2
    exit 1
fi
grep -q 'not a valid icon' failed.log
cmp previous "$exe"
codesign --verify --strict "$app"
echo 'Local build, replacement, disk image and failed-build preservation passed.'
