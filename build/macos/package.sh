#!/bin/sh
set -eu

# CI and make package-macos also need the disk image.
case "$#:${1-}" in
    0:) dmg=yes ;;
    1:--app-only) dmg=no ;;
    *) echo "usage: $0 [--app-only]" >&2; exit 2 ;;
esac

if [ "$(uname -s)" != Darwin ]; then
    echo "Build the Apple Silicon app bundle on macOS." >&2
    exit 1
fi
if ! file build/bin/edzet | grep -Eq 'Mach-O.*arm64'; then
    echo "build/bin/edzet must be an Apple Silicon executable." >&2
    exit 1
fi

mkdir -p release
stage=$(mktemp -d release/.edzet-package.XXXXXX)
trap 'find "$stage" -depth -delete' EXIT
app="$stage/Edzet.app"
mkdir -p "$app/Contents/MacOS"
install -m 755 build/bin/edzet "$app/Contents/MacOS/edzet"
install -m 644 build/macos/Info.plist "$app/Contents/Info.plist"
mkdir -p "$app/Contents/Resources"
install -m 644 build/macos/AppIcon.icns "$app/Contents/Resources/AppIcon.icns"
version=$(cat internal/version/VERSION)
plutil -replace CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"
if ! file "$app/Contents/Resources/AppIcon.icns" | grep -q 'Mac OS X icon'; then
    echo "build/macos/AppIcon.icns is not a valid icon file." >&2
    exit 1
fi
if [ -n "${EDZET_CODESIGN_IDENTITY:-}" ]; then
    CODESIGN_ID="$EDZET_CODESIGN_IDENTITY"
elif security find-identity -p codesigning "$HOME/Library/Keychains/login.keychain-db" 2>/dev/null | grep -q '"Edzet Local Dev"'; then
    CODESIGN_ID="Edzet Local Dev"
else
    CODESIGN_ID="-"
fi
codesign --force --sign "$CODESIGN_ID" "$app"
codesign --verify --strict "$app"

if [ "$dmg" = yes ]; then
    dmg_stage="$stage/dmg"
    mkdir -p "$dmg_stage"
    ditto "$app" "$dmg_stage/Edzet.app"
    ln -s /Applications "$dmg_stage/Applications"
    dmg_ok=no
    for attempt in 1 2 3 4 5; do
        rm -f "$stage/Edzet-macos-arm64.dmg"
        if hdiutil create -volname "Edzet" -srcfolder "$dmg_stage" -ov -format UDZO "$stage/Edzet-macos-arm64.dmg"; then
            dmg_ok=yes
            break
        fi
        echo "hdiutil create attempt $attempt failed; retrying..." >&2
        sleep "$attempt"
    done
    if [ "$dmg_ok" != yes ]; then
        echo "hdiutil create failed after 5 attempts." >&2
        exit 1
    fi
    hdiutil verify -quiet "$stage/Edzet-macos-arm64.dmg"
fi

# Both bundles are on the same volume. Swap them in a single filesystem
# operation so a failed publication leaves the previous app at its path.
clang -Wall -Wextra -Werror -x c -o "$stage/publish" - <<'C'
#include <errno.h>
#include <stdio.h>

int main(int argc, char **argv) {
    if (argc != 3) {
        return 1;
    }
    if (renamex_np(argv[1], argv[2], RENAME_EXCL) == 0) {
        return 0;
    }
    if (errno == EEXIST && renamex_np(argv[1], argv[2], RENAME_SWAP) == 0) {
        return 0;
    }
    perror("publish Edzet app");
    return 1;
}
C
"$stage/publish" "$app" release/Edzet.app
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$PWD/release/Edzet.app" >/dev/null 2>&1 || true
if [ "$dmg" = yes ]; then
    mv -f "$stage/Edzet-macos-arm64.dmg" release/Edzet-macos-arm64.dmg
    printf 'Disk image written to %s\n' release/Edzet-macos-arm64.dmg
fi
printf 'Edzet %s is ready at %s/release/Edzet.app\n' "$version" "$PWD"
