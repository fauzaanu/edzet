#!/bin/sh
# Exercise the real Makefile, Blood bundle packaging, signing, and atomic swap without touching the local app.
set -eu

export EDZET_CODESIGN_IDENTITY=-
export EDZET_SKIP_LSREGISTER=1

root=$(cd "$(dirname "$0")/../.." && pwd)
stage=$(mktemp -d "${TMPDIR:-/tmp}/edzet-blood-build-test.XXXXXX")
trap 'rm -rf "$stage"' EXIT
cd "$stage"
mkdir -p build/bin build/macos internal/version
cp "$root/Makefile" .
cp "$root/build/macos/Info.plist" "$root/build/macos/AppIcon.icns" "$root/build/macos/package.sh" build/macos/
cp "$root/internal/version/VERSION" internal/version/

# Substitute tiny arm64 Mach-O binaries for edzet-core and edzet-blood. Never launch them.
compile() {
    printf 'int main(void) { return %s; }\n' "$1" |
        clang -arch arm64 -x c -o "$2" -
}
app="release/Edzet Blood.app"
core="$app/Contents/Resources/bin/edzet-core"
exe="$app/Contents/MacOS/Edzet Blood"

compile 0 build/bin/edzet-core
compile 0 build/bin/edzet-blood
make -o macos-binary -o blood build
codesign --verify --deep --strict "$app"
test -x "$exe"
test -x "$core"
test -f "$app/Contents/Resources/AppIcon.icns"
test -f "$app/Contents/Info.plist"

cp "$core" first
compile 1 build/bin/edzet-core
make -o macos-binary -o blood build
codesign --verify --deep --strict "$app"
test -x "$core"
if cmp -s first "$core"; then
    echo 'Rebuilding left the old edzet-core executable in place' >&2
    exit 1
fi
test ! -e release/Edzet-Blood-macos-arm64.dmg

make -o macos-binary -o blood package-macos
hdiutil verify -quiet release/Edzet-Blood-macos-arm64.dmg
cp "$core" previous
compile 2 build/bin/edzet-core
printf 'invalid icon' > build/macos/AppIcon.icns
if make -o macos-binary -o blood build >failed.log 2>&1; then
    echo 'An invalid bundle was accepted' >&2
    exit 1
fi
grep -q 'not a valid icon' failed.log
cmp previous "$core"
codesign --verify --deep --strict "$app"
echo 'Local build, replacement, disk image and failed-build preservation passed.'
