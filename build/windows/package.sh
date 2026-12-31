#!/bin/sh
# Packages full Electron desktop builds of Edzet for Windows (amd64 and arm64)
# from macOS, Linux, or Windows (Git Bash). No cgo or C toolchain is involved.
# Output, per architecture:
#   release/Edzet-windows-<arch>/
#     Edzet.exe, Electron runtime (*.dll, *.pak, locales/, ...),
#     resources/app/ (package.json, dist/, production node_modules/),
#     resources/bin/edzet-core.exe, Edzet.ico, README.txt
#   release/Edzet-windows-<arch>.zip
#   release/Edzet-windows-<arch>-setup.exe (when makensis is installed)
# The previous release stays in place unless the new build verifies.
set -eu

cd "$(dirname "$0")/../.."
version=${EDZET_VERSION:-$(cat internal/version/VERSION)}
version=$(printf '%s' "$version" | tr -d '\r\n')
arches=${EDZET_WINDOWS_ARCHES:-"amd64 arm64"}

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
if [ ! -d electron/node_modules/resedit ]; then
    echo "electron/node_modules/resedit is missing. Run 'npm ci --ignore-scripts --prefix electron' first." >&2
    exit 1
fi
if [ ! -f build/windows/patch-pe.mjs ]; then
    echo "build/windows/patch-pe.mjs is missing." >&2
    exit 1
fi
if [ ! -f build/windows/Edzet.ico ]; then
    echo "build/windows/Edzet.ico is missing." >&2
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

num_version=${version%%-*}
case "$num_version" in
    *[!0-9.]* | "" | .* | *. | *..*)
        echo "EDZET_VERSION must start with a numeric version, such as 0.1.0." >&2
        exit 1
        ;;
esac
version4=$(printf '%s.0.0.0' "$num_version" | cut -d. -f1-4)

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
printf 'Packaging Windows Edzet %s with Electron %s\n' "$version" "$electron_version"

mkdir -p release
stage=$(mktemp -d release/.edzet-windows.XXXXXX)
cleanup() {
    [ -n "$stage" ] && rm -rf "$stage"
}
trap cleanup EXIT

cache_dir=${EDZET_ELECTRON_CACHE:-"${HOME:-$stage}/.cache/edzet-electron"}
mkdir -p "$cache_dir"

winpath() {
    if command -v cygpath >/dev/null 2>&1; then
        cygpath -wa "$1"
    else
        case "$1" in
            /*) printf '%s\n' "$1" ;;
            *) printf '%s/%s\n' "$(pwd)" "$1" ;;
        esac
    fi
}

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
    zip_name="electron-v${electron_version}-win32-${1}.zip"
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
    elif command -v python >/dev/null 2>&1 && python -I -c 'import zipfile' >/dev/null 2>&1; then
        python -I -m zipfile -e "$1" "$2"
    elif command -v powershell.exe >/dev/null 2>&1; then
        powershell.exe -NoProfile -Command "Expand-Archive -LiteralPath '$(winpath "$1")' -DestinationPath '$(winpath "$2")' -Force"
    else
        echo "unzip, python3, python, or powershell.exe is required to unpack $1." >&2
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

const forbidden = new Set(['electron', 'typescript', 'resedit', 'pe-library']);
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

makensis_bin=""
if command -v makensis >/dev/null 2>&1; then
    makensis_bin=$(command -v makensis)
elif [ -x "/c/Program Files (x86)/NSIS/makensis.exe" ]; then
    makensis_bin="/c/Program Files (x86)/NSIS/makensis.exe"
elif [ -x "/c/Program Files/NSIS/makensis.exe" ]; then
    makensis_bin="/c/Program Files/NSIS/makensis.exe"
elif [ "${EDZET_WINDOWS_REQUIRE_INSTALLER:-0}" = 1 ]; then
    echo "makensis (NSIS) is required to build Windows installers." >&2
    exit 1
fi

archive() { # archive <zip> <dir-name> (run inside $stage)
    if command -v zip >/dev/null 2>&1; then
        (cd "$stage" && zip -qrX "$1" "$2")
    elif command -v 7z >/dev/null 2>&1; then
        (cd "$stage" && 7z a -tzip -bso0 -bsp0 "$1" "$2")
    elif command -v python3 >/dev/null 2>&1 && python3 -I -c 'import zipfile' >/dev/null 2>&1; then
        (cd "$stage" && python3 -I -m zipfile -c "$1" "$2")
    elif command -v python >/dev/null 2>&1 && python -I -c 'import zipfile' >/dev/null 2>&1; then
        (cd "$stage" && python -I -m zipfile -c "$1" "$2")
    elif command -v powershell.exe >/dev/null 2>&1; then
        (cd "$stage" && powershell.exe -NoProfile -Command "Compress-Archive -Path '$2' -DestinationPath '$1' -Force")
    else
        echo "zip, 7z, python3, python or powershell.exe is required to create $1." >&2
        exit 1
    fi
}

verify_zip() { # verify_zip <zip-path>
    if command -v unzip >/dev/null 2>&1; then
        unzip -tq "$1" >/dev/null
    elif command -v python3 >/dev/null 2>&1 && python3 -I -c 'import zipfile' >/dev/null 2>&1; then
        python3 -I -m zipfile -t "$1" >/dev/null
    elif command -v python >/dev/null 2>&1 && python -I -c 'import zipfile' >/dev/null 2>&1; then
        python -I -m zipfile -t "$1" >/dev/null
    elif command -v 7z >/dev/null 2>&1; then
        7z t -bso0 -bsp0 "$1" >/dev/null
    else
        test -s "$1"
    fi
}

for arch in $arches; do
    case "$arch" in
        amd64)
            electron_arch="x64"
            expect='PE32\+ executable.*(x86-64|AMD64)'
            ;;
        arm64)
            electron_arch="arm64"
            expect='PE32\+ executable.*(Aarch64|ARM64)'
            ;;
        *)
            echo "Unsupported Windows architecture: $arch" >&2
            exit 1
            ;;
    esac
    name="Edzet-windows-$arch"
    out="$stage/$name"

    electron_zip=$(fetch_electron_zip "$electron_arch")
    unpack_zip "$electron_zip" "$out"

    if [ ! -f "$out/electron.exe" ]; then
        echo "Electron archive did not contain electron.exe for $arch." >&2
        exit 1
    fi
    mv "$out/electron.exe" "$out/Edzet.exe"
    rm -f "$out/resources/default_app.asar"

    node build/windows/patch-pe.mjs \
        --exe "$out/Edzet.exe" \
        --icon "build/windows/Edzet.ico" \
        --version "$version" \
        --version4 "$version4"

    shell_desc=$(file -b "$out/Edzet.exe")
    printf '%s: %s\n' "$name/Edzet.exe" "$shell_desc"
    if ! printf '%s\n' "$shell_desc" | grep -Eqi "$expect"; then
        echo "$name/Edzet.exe is not a Windows $arch executable." >&2
        exit 1
    fi

    node build/windows/patch-pe.mjs --verify \
        --exe "$out/Edzet.exe" \
        --expect-icon "build/windows/Edzet.ico" \
        --expect-version "$version" \
        --expect-version4 "$version4" \
        --expect-product "Edzet" \
        --expect-original-filename "Edzet.exe"

    stage_electron_app "$out/resources/app"

    mkdir -p "$out/resources/bin"
    GOOS=windows GOARCH="$arch" CGO_ENABLED=0 go build -tags production -trimpath \
        -ldflags "-s -w" -o "$out/resources/bin/edzet-core.exe" ./cmd/edzet
    core_desc=$(file -b "$out/resources/bin/edzet-core.exe")
    printf '%s: %s\n' "$name/resources/bin/edzet-core.exe" "$core_desc"
    if ! printf '%s\n' "$core_desc" | grep -Eqi "$expect"; then
        echo "$name/resources/bin/edzet-core.exe is not a Windows $arch executable." >&2
        exit 1
    fi

    install -m 644 build/windows/Edzet.ico "$out/Edzet.ico"
    install -m 644 build/windows/README.txt "$out/README.txt"

    # Verify packaged Electron layout before archiving.
    test -s "$out/Edzet.exe"
    test -s "$out/resources/bin/edzet-core.exe"
    test -s "$out/resources/app/package.json"
    test -s "$out/resources/app/dist/main.js"
    test ! -e "$out/resources/default_app.asar"
    test ! -e "$out/electron.exe"

    archive "$name.zip" "$name"
    verify_zip "$stage/$name.zip"
    if [ -n "$makensis_bin" ]; then
        MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL="*" "$makensis_bin" -V2 \
            -DVERSION="$version" \
            -DVERSION4="$version4" \
            -DARCH="$arch" \
            -DSRCDIR="$(winpath "$out")" \
            -DICON="$(winpath "build/windows/Edzet.ico")" \
            -DOUTFILE="$(winpath "$stage/$name-setup.exe")" \
            "$(winpath "build/windows/installer.nsi")"
        if [ ! -s "$stage/$name-setup.exe" ]; then
            echo "NSIS installer was not created for $arch." >&2
            exit 1
        fi
    fi
done

# Publish only after every architecture verified. A replaced folder moves into
# the stage first, so it is removed with the stage instead of before the swap.
for arch in $arches; do
    name="Edzet-windows-$arch"
    if [ -e "release/$name" ]; then
        mv "release/$name" "$stage/previous-$arch"
    fi
    mv "$stage/$name" "release/$name"
    mv -f "$stage/$name.zip" "release/$name.zip"
    printf 'Windows %s build written to release/%s.zip\n' "$arch" "$name"
    if [ -n "$makensis_bin" ]; then
        mv -f "$stage/$name-setup.exe" "release/$name-setup.exe"
        printf 'Windows %s installer written to release/%s-setup.exe\n' "$arch" "$name"
    fi
done
