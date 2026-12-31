#!/bin/sh
# Packages full Electron desktop builds of Edzet for Linux (amd64 and arm64):
#   release/Edzet-linux-<arch>/
#     edzet, Electron runtime (*.so*, *.pak, locales/, ...),
#     resources/app/ (package.json, dist/, production node_modules/),
#     resources/bin/edzet-core, edzet.desktop, edzet.png, install.sh, README
#   release/Edzet-linux-<arch>.tar.gz
#   release/Edzet-linux-<arch>.deb (when dpkg-deb is installed)
#
# Cross-compiles Go core with CGO_ENABLED=0 from any host.
# The previous release stays in place unless the new build verifies.
set -eu

cd "$(dirname "$0")/../.."
version=$(cat internal/version/VERSION)
version=$(printf '%s' "$version" | tr -d '\r\n')
arches=${EDZET_LINUX_ARCHES:-"amd64 arm64"}

if [ ! -f frontend/dist/index.html ]; then
    echo "frontend/dist is empty. Build the frontend first (make frontend)." >&2
    exit 1
fi
if [ ! -f electron/dist/main.js ]; then
    echo "electron/dist/main.js is missing. Build the Electron app first (npm run build --prefix electron)." >&2
    exit 1
fi
if [ ! -f electron/package.json ]; then
    echo "electron/package.json is missing." >&2
    exit 1
fi
if [ ! -d electron/node_modules ]; then
    echo "electron/node_modules is missing. Run 'npm ci --ignore-scripts --prefix electron' first." >&2
    exit 1
fi
if ! command -v node >/dev/null 2>&1; then
    echo "node is required to stage Electron production dependencies." >&2
    exit 1
fi
if ! command -v curl >/dev/null 2>&1; then
    echo "curl is required to download official Electron releases." >&2
    exit 1
fi

resolve_electron_version() {
    node - <<'NODE'
const fs = require('fs');
let ver = '';
if (fs.existsSync('electron/package-lock.json')) {
  const lock = JSON.parse(fs.readFileSync('electron/package-lock.json', 'utf8'));
  ver =
    (lock.packages &&
      lock.packages['node_modules/electron'] &&
      lock.packages['node_modules/electron'].version) ||
    '';
}
if (!ver && fs.existsSync('electron/package.json')) {
  const pkg = JSON.parse(fs.readFileSync('electron/package.json', 'utf8'));
  ver =
    (pkg.devDependencies && pkg.devDependencies.electron) ||
    (pkg.dependencies && pkg.dependencies.electron) ||
    '';
  ver = ver.replace(/^[~^=v]+/, '');
}
if (!/^[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.]+)?$/.test(ver)) {
  console.error(`Unable to resolve Electron version from electron/package.json (got "${ver}")`);
  process.exit(1);
}
process.stdout.write(ver);
NODE
}

electron_version=$(resolve_electron_version)
printf 'Packaging Linux Edzet %s with Electron %s\n' "$version" "$electron_version"

have_dpkg_deb=0
if command -v dpkg-deb >/dev/null 2>&1; then
    have_dpkg_deb=1
elif [ "${EDZET_LINUX_REQUIRE_DEB:-0}" = 1 ]; then
    echo "dpkg-deb is required to build Debian packages." >&2
    exit 1
fi

mkdir -p release
stage=$(mktemp -d release/.edzet-linux.XXXXXX)
trap 'chmod -R u+w "$stage" 2>/dev/null || true; rm -rf "$stage"' EXIT

cache_dir=${EDZET_ELECTRON_CACHE:-"${HOME:-$stage}/.cache/edzet-electron"}
mkdir -p "$cache_dir"

sha256_of() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print tolower($1)}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print tolower($1)}'
    elif command -v python3 >/dev/null 2>&1; then
        python3 - "$1" <<'PY'
import hashlib, sys
h = hashlib.sha256()
with open(sys.argv[1], "rb") as f:
    for chunk in iter(lambda: f.read(1 << 20), b""):
        h.update(chunk)
print(h.hexdigest())
PY
    else
        node - "$1" <<'NODE'
const crypto = require('crypto');
const fs = require('fs');
const hash = crypto.createHash('sha256');
hash.update(fs.readFileSync(process.argv[2]));
process.stdout.write(hash.digest('hex') + '\n');
NODE
    fi
}

expected_electron_sha256() { # expected_electron_sha256 <shasums-file> <zip-name>
    awk -v target="$2" '
        {
            name = $2
            sub(/^\*/, "", name)
            if (name == target) {
                print tolower($1)
                found = 1
                exit
            }
        }
        END { if (!found) exit 1 }
    ' "$1"
}

fetch_electron_zip() { # fetch_electron_zip <electron-arch>
    zip_name="electron-v${electron_version}-linux-${1}.zip"
    sums_cache="$cache_dir/SHASUMS256-v${electron_version}.txt"
    zip_cache="$cache_dir/$zip_name"
    base_url="https://github.com/electron/electron/releases/download/v${electron_version}"

    if [ ! -s "$sums_cache" ]; then
        curl -fsSL --retry 3 --retry-delay 2 -o "$stage/SHASUMS256.txt.tmp" "$base_url/SHASUMS256.txt"
        mv -f "$stage/SHASUMS256.txt.tmp" "$sums_cache"
    fi

    want_sha=$(expected_electron_sha256 "$sums_cache" "$zip_name" || true)
    if [ -z "$want_sha" ]; then
        curl -fsSL --retry 3 --retry-delay 2 -o "$stage/SHASUMS256.txt.tmp" "$base_url/SHASUMS256.txt"
        mv -f "$stage/SHASUMS256.txt.tmp" "$sums_cache"
        want_sha=$(expected_electron_sha256 "$sums_cache" "$zip_name")
    fi

    if [ -s "$zip_cache" ]; then
        got_sha=$(sha256_of "$zip_cache")
        if [ "$got_sha" != "$want_sha" ]; then
            echo "Cached $zip_name failed SHA256 check; re-downloading..." >&2
            rm -f "$zip_cache"
        fi
    fi

    if [ ! -s "$zip_cache" ]; then
        printf 'Downloading %s...\n' "$zip_name" >&2
        curl -fsSL --retry 3 --retry-delay 2 -o "$stage/$zip_name.tmp" "$base_url/$zip_name"
        got_sha=$(sha256_of "$stage/$zip_name.tmp")
        if [ "$got_sha" != "$want_sha" ]; then
            echo "SHA256 mismatch for $zip_name: got $got_sha, expected $want_sha" >&2
            exit 1
        fi
        mv -f "$stage/$zip_name.tmp" "$zip_cache"
    fi

    printf '%s\n' "$zip_cache"
}

unpack_zip() { # unpack_zip <zip-path> <dest-dir>
    mkdir -p "$2"
    if command -v unzip >/dev/null 2>&1; then
        unzip -qo "$1" -d "$2"
    elif command -v python3 >/dev/null 2>&1 && python3 -I -c 'import zipfile' >/dev/null 2>&1; then
        python3 -I -m zipfile -e "$1" "$2"
    else
        echo "unzip or python3 is required to unpack $1." >&2
        exit 1
    fi
}

stage_electron_app() { # stage_electron_app <app-res-dir>
    mkdir -p "$1"
    install -m 644 electron/package.json "$1/package.json"
    cp -R electron/dist "$1/dist"

    node - "electron" "$1/node_modules" <<'NODE'
const fs = require('fs');
const path = require('path');

const electronRoot = path.resolve(process.argv[2]);
const destModules = path.resolve(process.argv[3]);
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
  fs.cpSync(srcDir, dstDir, { recursive: true, dereference: true });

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
}

for arch in $arches; do
    case "$arch" in
        amd64)
            electron_arch="x64"
            expect='ELF 64-bit LSB .*x86-64'
            ;;
        arm64)
            electron_arch="arm64"
            expect='ELF 64-bit LSB .*(aarch64|ARM aarch64)'
            ;;
        *)
            echo "Unsupported Linux architecture: $arch" >&2
            exit 1
            ;;
    esac
    name="Edzet-linux-$arch"
    out="$stage/$name"

    electron_zip=$(fetch_electron_zip "$electron_arch")
    unpack_zip "$electron_zip" "$out"

    if [ ! -f "$out/electron" ]; then
        echo "Electron archive did not contain electron binary for $arch." >&2
        exit 1
    fi
    mv "$out/electron" "$out/edzet"
    chmod 755 "$out/edzet"
    if [ -f "$out/chrome_crashpad_handler" ]; then
        chmod 755 "$out/chrome_crashpad_handler"
    fi
    if [ -f "$out/chrome-sandbox" ]; then
        chmod 755 "$out/chrome-sandbox"
    fi
    rm -f "$out/resources/default_app.asar"

    shell_desc=$(file -b "$out/edzet")
    printf '%s: %s\n' "$name/edzet" "$shell_desc"
    if ! printf '%s\n' "$shell_desc" | grep -Eq "$expect"; then
        echo "$name/edzet is not a Linux $arch executable." >&2
        exit 1
    fi

    stage_electron_app "$out/resources/app"

    mkdir -p "$out/resources/bin"
    GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -tags production -trimpath \
        -ldflags "-s -w" -o "$out/resources/bin/edzet-core" ./cmd/edzet
    chmod 755 "$out/resources/bin/edzet-core"
    core_desc=$(file -b "$out/resources/bin/edzet-core")
    printf '%s: %s\n' "$name/resources/bin/edzet-core" "$core_desc"
    if ! printf '%s\n' "$core_desc" | grep -Eq "$expect"; then
        echo "$name/resources/bin/edzet-core is not a Linux $arch executable." >&2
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

    # Verify packaged Electron layout before archiving.
    test -x "$out/edzet"
    test -x "$out/resources/bin/edzet-core"
    test -s "$out/resources/app/package.json"
    test -s "$out/resources/app/dist/main.js"
    test ! -e "$out/resources/default_app.asar"
    test ! -e "$out/electron"

    (cd "$stage" && COPYFILE_DISABLE=1 tar -czf "$name.tar.gz" "$name")
    tar -tzf "$stage/$name.tar.gz" >/dev/null
    if [ "$have_dpkg_deb" = 1 ]; then
        deb_root="$stage/deb-$arch"
        mkdir -p "$deb_root/DEBIAN" "$deb_root/opt/edzet" "$deb_root/usr/bin" \
            "$deb_root/usr/share/applications" \
            "$deb_root/usr/share/icons/hicolor/512x512/apps"
        cp -Rp "$out/." "$deb_root/opt/edzet/"
        rm -f "$deb_root/opt/edzet/install.sh" "$deb_root/opt/edzet/edzet.desktop"
        if [ -f "$deb_root/opt/edzet/chrome-sandbox" ]; then
            chmod 4755 "$deb_root/opt/edzet/chrome-sandbox"
        fi
        ln -s /opt/edzet/edzet "$deb_root/usr/bin/edzet"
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
Description: Offline-first AI workspace for open Markdown files
 Edzet is an offline-first AI workspace for open Markdown files, including
 documents, spreadsheets, slides, HTML designs, canvases, and a built-in
 browser, with full multilingual and RTL support.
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
