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
electron_app="electron/node_modules/electron/dist/Electron.app"
app_name="Edzet Electron"
bundle_id="com.edzet.electron"
dmg_name="Edzet-Electron-macos-arm64.dmg"

if ! file "$core_bin" | grep -Eq 'Mach-O.*arm64'; then
    echo "$core_bin must be an Apple Silicon executable." >&2
    exit 1
fi
if [ ! -f electron/dist/main.js ]; then
    echo "electron/dist/main.js is missing. Run 'make electron' first." >&2
    exit 1
fi
if [ ! -f electron/package.json ]; then
    echo "electron/package.json is missing." >&2
    exit 1
fi
if [ ! -d "$electron_app" ]; then
    echo "$electron_app is missing. Run 'npm ci --prefix electron' first." >&2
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
stage=$(mktemp -d release/.edzet-electron-package.XXXXXX)
trap 'chmod -R u+w "$stage" 2>/dev/null || true; rm -rf "$stage"' EXIT

app="$stage/$app_name.app"
ditto "$electron_app" "$app"

# Rename the main Electron binary and its nested Helper bundles to match
# CFBundleExecutable / CFBundleName so Chromium resolves helper processes cleanly.
mv "$app/Contents/MacOS/Electron" "$app/Contents/MacOS/$app_name"

for suffix in "" " (GPU)" " (Plugin)" " (Renderer)"; do
    old_helper="$app/Contents/Frameworks/Electron Helper${suffix}.app"
    if [ -d "$old_helper" ]; then
        new_helper_name="${app_name} Helper${suffix}"
        new_helper="$app/Contents/Frameworks/${new_helper_name}.app"
        mv "$old_helper" "$new_helper"
        mv "$new_helper/Contents/MacOS/Electron Helper${suffix}" "$new_helper/Contents/MacOS/${new_helper_name}"
        plutil -replace CFBundleName -string "$new_helper_name" "$new_helper/Contents/Info.plist"
        plutil -replace CFBundleDisplayName -string "$new_helper_name" "$new_helper/Contents/Info.plist"
        plutil -replace CFBundleExecutable -string "$new_helper_name" "$new_helper/Contents/Info.plist"
        plutil -replace CFBundleIdentifier -string "${bundle_id}.helper" "$new_helper/Contents/Info.plist"
        plutil -lint "$new_helper/Contents/Info.plist" >/dev/null
    fi
done

# Replace Electron's default placeholder app and icon with Edzet Electron's assets.
rm -f "$app/Contents/Resources/default_app.asar" "$app/Contents/Resources/electron.icns"
install -m 644 build/macos/AppIcon.icns "$app/Contents/Resources/AppIcon.icns"

# Stage compiled Electron application and production runtime dependencies only.
app_res="$app/Contents/Resources/app"
mkdir -p "$app_res"
install -m 644 electron/package.json "$app_res/package.json"
ditto electron/dist "$app_res/dist"

node - "$PWD/electron" "$app_res/node_modules" <<'NODE'
const { execFileSync } = require('child_process');
const fs = require('fs');
const path = require('path');

const electronRoot = process.argv[2];
const destModules = process.argv[3];
const srcModules = path.join(electronRoot, 'node_modules');
const pkg = JSON.parse(fs.readFileSync(path.join(electronRoot, 'package.json'), 'utf8'));

const forbidden = new Set(['electron', 'typescript']);
const queue = Object.keys(pkg.dependencies || {}).map((name) => ({ name, optional: false }));
const visited = new Set();

while (queue.length > 0) {
  const { name, optional } = queue.shift();
  if (visited.has(name)) continue;
  if (forbidden.has(name) || name.startsWith('@types/')) {
    throw new Error(`Refusing to bundle dev-only dependency: ${name}`);
  }
  const srcDir = path.join(srcModules, ...name.split('/'));
  if (!fs.existsSync(srcDir)) {
    if (optional) continue;
    throw new Error(`Missing production dependency in electron/node_modules: ${name}`);
  }
  visited.add(name);
  const dstDir = path.join(destModules, ...name.split('/'));
  fs.mkdirSync(path.dirname(dstDir), { recursive: true });
  execFileSync('ditto', [srcDir, dstDir]);

  const depPkgPath = path.join(srcDir, 'package.json');
  if (fs.existsSync(depPkgPath)) {
    const depPkg = JSON.parse(fs.readFileSync(depPkgPath, 'utf8'));
    for (const child of Object.keys(depPkg.dependencies || {})) {
      queue.push({ name: child, optional: false });
    }
    for (const child of Object.keys(depPkg.optionalDependencies || {})) {
      queue.push({ name: child, optional: true });
    }
  }
}
NODE

# Install the Go core binary inside Contents/Resources/bin/edzet-core.
mkdir -p "$app/Contents/Resources/bin"
install -m 755 "$core_bin" "$app/Contents/Resources/bin/edzet-core"

# Merge Electron's base Info.plist with Edzet Electron metadata and version.
python3 - "$app/Contents/Info.plist" "build/macos/Info.plist" "$version" "$app_name" "$bundle_id" <<'PY'
import plistlib
import sys

base_path, overlay_path, version, app_name, bundle_id = sys.argv[1:6]

with open(base_path, "rb") as f:
    merged = plistlib.load(f)

# default_app.asar was removed in favor of Resources/app/.
merged.pop("ElectronAsarIntegrity", None)

with open(overlay_path, "rb") as f:
    overlay = plistlib.load(f)

merged.update(overlay)
merged["CFBundleDisplayName"] = app_name
merged["CFBundleName"] = app_name
merged["CFBundleIdentifier"] = bundle_id
merged["CFBundleExecutable"] = app_name
merged["CFBundleIconFile"] = "AppIcon"
merged["CFBundleShortVersionString"] = version
merged["CFBundleVersion"] = version

with open(base_path, "wb") as f:
    plistlib.dump(merged, f, fmt=plistlib.FMT_XML, sort_keys=True)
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
    perror("publish Edzet Electron app");
    return 1;
}
C
"$stage/publish" "$app" "release/$app_name.app"
if [ "$dmg" = yes ]; then
    mv -f "$stage/$dmg_name" "release/$dmg_name"
    printf 'Disk image written to %s\n' "release/$dmg_name"
fi
printf '%s %s is ready at %s/release/%s.app\n' "$app_name" "$version" "$PWD" "$app_name"
