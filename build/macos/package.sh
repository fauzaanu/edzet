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

core_bin="build/bin/edzet-core"
blood_bin="build/bin/edzet-blood"
app_name="Edzet Blood"
bundle_id="com.edzet.blood"
dmg_name="Edzet-Blood-macos-arm64.dmg"

if ! file "$core_bin" | grep -Eq 'Mach-O.*arm64'; then
    echo "$core_bin must be an Apple Silicon executable." >&2
    exit 1
fi
if ! file "$blood_bin" | grep -Eq 'Mach-O.*arm64'; then
    echo "$blood_bin must be an Apple Silicon executable. Run 'make blood' first." >&2
    exit 1
fi
if ! file build/macos/AppIcon.icns | grep -q 'Mac OS X icon'; then
    echo "build/macos/AppIcon.icns is not a valid icon file." >&2
    exit 1
fi

version=$(tr -d '[:space:]' < internal/version/VERSION)
if [ -z "$version" ]; then
    echo "internal/version/VERSION is empty." >&2
    exit 1
fi

mkdir -p release
stage=$(mktemp -d release/.edzet-blood-package.XXXXXX)
trap 'chmod -R u+w "$stage" 2>/dev/null || true; rm -rf "$stage"' EXIT

app="$stage/$app_name.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources/bin"

install -m 755 "$blood_bin" "$app/Contents/MacOS/$app_name"
install -m 755 "$core_bin" "$app/Contents/Resources/bin/edzet-core"
install -m 644 build/macos/AppIcon.icns "$app/Contents/Resources/AppIcon.icns"

# Stamp version and Edzet Blood metadata into Info.plist.
python3 - "build/macos/Info.plist" "$app/Contents/Info.plist" "$version" "$app_name" "$bundle_id" <<'PY'
import plistlib
import sys

src_path, dst_path, version, app_name, bundle_id = sys.argv[1:6]

with open(src_path, "rb") as f:
    plist = plistlib.load(f)

plist["CFBundleDisplayName"] = app_name
plist["CFBundleName"] = app_name
plist["CFBundleIdentifier"] = bundle_id
plist["CFBundleExecutable"] = app_name
plist["CFBundleIconFile"] = "AppIcon"
plist["CFBundleShortVersionString"] = version
plist["CFBundleVersion"] = version

with open(dst_path, "wb") as f:
    plistlib.dump(plist, f, fmt=plistlib.FMT_XML, sort_keys=True)
PY
plutil -lint "$app/Contents/Info.plist"

# Strip extended attributes, sign edzet-core first, then sign and verify the bundle.
xattr -cr "$app"
if [ -n "${EDZET_CODESIGN_IDENTITY:-}" ]; then
    CODESIGN_ID="$EDZET_CODESIGN_IDENTITY"
elif security find-identity -p codesigning "$HOME/Library/Keychains/login.keychain-db" 2>/dev/null | grep -q '"Edzet Local Dev"'; then
    CODESIGN_ID="Edzet Local Dev"
else
    CODESIGN_ID="-"
fi
codesign --force --sign "$CODESIGN_ID" "$app/Contents/Resources/bin/edzet-core"
codesign --force --deep --sign "$CODESIGN_ID" "$app"
codesign --verify --deep --strict "$app"

if [ "$dmg" = yes ]; then
    dmg_stage="$stage/dmg"
    mkdir -p "$dmg_stage"
    ditto "$app" "$dmg_stage/$app_name.app"
    ln -s /Applications "$dmg_stage/Applications"
    dmg_ok=no
    for attempt in 1 2 3 4 5; do
        rm -f "$stage/$dmg_name"
        if hdiutil create -volname "$app_name" -srcfolder "$dmg_stage" -ov -format UDZO "$stage/$dmg_name"; then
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
    hdiutil verify -quiet "$stage/$dmg_name"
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
    perror("publish Edzet Blood app");
    return 1;
}
C
"$stage/publish" "$app" "release/$app_name.app"

# Register with LaunchServices so macOS picks up the red AppIcon and URL schemes.
lsregister="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
if [ -x "$lsregister" ] && [ "${EDZET_SKIP_LSREGISTER:-0}" != "1" ]; then
    "$lsregister" -f "$PWD/release/$app_name.app" >/dev/null 2>&1 || true
fi

if [ "$dmg" = yes ]; then
    mv -f "$stage/$dmg_name" "release/$dmg_name"
    printf 'Disk image written to %s\n' "release/$dmg_name"
fi
printf '%s %s is ready at %s/release/%s.app\n' "$app_name" "$version" "$PWD" "$app_name"
