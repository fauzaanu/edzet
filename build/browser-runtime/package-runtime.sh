#!/usr/bin/env bash
set -euo pipefail

# Reproducibly package an Edzet Browser CEF Chrome-runtime archive and update
# SHA256SUMS.txt for publishing to fauzaanu/edzet releases.
#
# Supported platforms:
#   macos-arm64    -> Edzet-browser-runtime-macos-arm64.tar.gz
#   windows-amd64  -> Edzet-browser-runtime-windows-amd64.zip
#   linux-amd64    -> Edzet-browser-runtime-linux-amd64.tar.gz
#   linux-arm64    -> Edzet-browser-runtime-linux-arm64.tar.gz

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
REPO_ROOT=$(cd "${SCRIPT_DIR}/../.." && pwd)

usage() {
    cat <<'EOF'
Usage: package-runtime.sh --platform <platform> --source-dir <dir> [options]

Required:
  --platform <name>       One of: macos-arm64, windows-amd64, linux-amd64, linux-arm64
  --source-dir <dir>      Directory containing the staged CEF Chrome-runtime payload
                          (on macos-arm64, may point directly to "Chromium Embedded Framework.framework"
                           or to a parent directory containing it)

Options:
  --out-dir <dir>         Output directory for archive and SHA256SUMS.txt (default: release/browser-runtime)
  --sign-identity <id>    macOS codesign identity (default: EDZET_CODESIGN_IDENTITY or "-" for ad-hoc signing)
  --skip-sign             Skip macOS codesign (e.g. when cross-packaging on non-macOS)
  --epoch <unix-seconds>  Fixed timestamp for reproducible archives (default: SOURCE_DATE_EPOCH or 1735689600)
  -h, --help              Show this help message
EOF
}

PLATFORM=""
SOURCE_DIR=""
OUT_DIR="release/browser-runtime"
SIGN_IDENTITY="${EDZET_CODESIGN_IDENTITY:--}"
SKIP_SIGN=0
EPOCH="${SOURCE_DATE_EPOCH:-1735689600}"

while [ "$#" -gt 0 ]; do
    case "$1" in
        --platform)
            PLATFORM="${2:?missing value for --platform}"
            shift 2
            ;;
        --source-dir)
            SOURCE_DIR="${2:?missing value for --source-dir}"
            shift 2
            ;;
        --out-dir)
            OUT_DIR="${2:?missing value for --out-dir}"
            shift 2
            ;;
        --sign-identity)
            SIGN_IDENTITY="${2:?missing value for --sign-identity}"
            shift 2
            ;;
        --skip-sign)
            SKIP_SIGN=1
            shift
            ;;
        --epoch)
            EPOCH="${2:?missing value for --epoch}"
            shift 2
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            echo "Unknown option: $1" >&2
            usage >&2
            exit 1
            ;;
    esac
done

if [ -z "$PLATFORM" ] || [ -z "$SOURCE_DIR" ]; then
    usage >&2
    exit 1
fi

if [ ! -d "$SOURCE_DIR" ]; then
    echo "Source directory does not exist: $SOURCE_DIR" >&2
    exit 1
fi

ARCHIVE_EXT="tar.gz"
case "$PLATFORM" in
    macos-arm64)
        REQUIRED_BINARY="Chromium Embedded Framework.framework/Chromium Embedded Framework"
        REQUIRED_HELPER="Edzet Helper.app/Contents/MacOS/Edzet Helper"
        ARCHIVE_EXT="tar.gz"
        ;;
    windows-amd64)
        REQUIRED_BINARY="libcef.dll"
        REQUIRED_HELPER="edzet-browser-helper.exe"
        ARCHIVE_EXT="zip"
        ;;
    linux-amd64|linux-arm64)
        REQUIRED_BINARY="libcef.so"
        REQUIRED_HELPER="edzet-browser-helper"
        ARCHIVE_EXT="tar.gz"
        ;;
    *)
        echo "Unsupported platform: $PLATFORM" >&2
        exit 1
        ;;
esac

ARCHIVE_NAME="Edzet-browser-runtime-${PLATFORM}.${ARCHIVE_EXT}"

mkdir -p "$OUT_DIR"
OUT_DIR_ABS=$(cd "$OUT_DIR" && pwd)
STAGE=$(mktemp -d "${OUT_DIR_ABS}/.stage-${PLATFORM}.XXXXXX")
trap 'rm -rf "$STAGE"' EXIT

PAYLOAD="${STAGE}/payload"
mkdir -p "$PAYLOAD"

# Copy payload while preserving symlinks (needed for macOS .framework layout)
# and stripping macOS Finder/AppleDouble metadata.
if [ "$PLATFORM" = "macos-arm64" ] && [ "$(basename "$SOURCE_DIR")" = "Chromium Embedded Framework.framework" ]; then
    mkdir -p "${PAYLOAD}/Chromium Embedded Framework.framework"
    COPYFILE_DISABLE=1 cp -a "${SOURCE_DIR}/." "${PAYLOAD}/Chromium Embedded Framework.framework/"
else
    COPYFILE_DISABLE=1 cp -a "${SOURCE_DIR}/." "$PAYLOAD/"
fi
find "$PAYLOAD" \( -name '.DS_Store' -o -name '._*' -o -name '__MACOSX' \) -exec rm -rf {} +

# Build the 5 macOS arm64 helper .app bundles from helper_darwin.c if not already staged.
build_macos_helpers() {
    local helper_src="${SCRIPT_DIR}/helper_darwin.c"
    local cef_headers="${REPO_ROOT}/internal/browser/cef/cefheaders"
    if [ ! -f "$helper_src" ]; then
        echo "Missing macOS helper source: $helper_src" >&2
        exit 1
    fi
    if [ ! -d "$cef_headers" ]; then
        echo "Missing CEF C API headers directory: $cef_headers" >&2
        exit 1
    fi

    local helper_bin="${STAGE}/edzet-helper-arm64"
    clang -arch arm64 -mmacosx-version-min=15.0 -O2 -Wall -Wextra -Werror \
        -I"$cef_headers" \
        "$helper_src" \
        -o "$helper_bin"

    local edzet_version="1.0.0"
    if [ -f "${REPO_ROOT}/internal/version/VERSION" ]; then
        edzet_version=$(tr -d '[:space:]' < "${REPO_ROOT}/internal/version/VERSION")
    fi

    # Because the 5 helper .app bundles live outside Edzet.app/Contents/Frameworks/
    # (in <appData>/browser-runtime/<ver>/), Chromium's OuterBundle() resolves to
    # each helper .app itself. Every helper must share Edzet.app's exact
    # CFBundleIdentifier ("com.edzet.app") so MachPortRendezvousClientMac looks up
    # com.edzet.app.MachPortRendezvousServer.<pid> matching the main browser process.
    local specs=(
        "Edzet Helper|com.edzet.app"
        "Edzet Helper (GPU)|com.edzet.app"
        "Edzet Helper (Renderer)|com.edzet.app"
        "Edzet Helper (Plugin)|com.edzet.app"
        "Edzet Helper (Alerts)|com.edzet.app"
    )

    local spec name bundle_id app_dir macos_dir plist_path
    for spec in "${specs[@]}"; do
        name="${spec%%|*}"
        bundle_id="${spec##*|}"
        app_dir="${PAYLOAD}/${name}.app"
        macos_dir="${app_dir}/Contents/MacOS"
        plist_path="${app_dir}/Contents/Info.plist"

        rm -rf "$app_dir"
        mkdir -p "$macos_dir"
        cp "$helper_bin" "${macos_dir}/${name}"
        chmod 0755 "${macos_dir}/${name}"

        cat > "$plist_path" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>en</string>
	<key>CFBundleDisplayName</key>
	<string>${name}</string>
	<key>CFBundleExecutable</key>
	<string>${name}</string>
	<key>CFBundleIdentifier</key>
	<string>${bundle_id}</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>${name}</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>${edzet_version}</string>
	<key>CFBundleSignature</key>
	<string>????</string>
	<key>CFBundleVersion</key>
	<string>${edzet_version}</string>
	<key>LSBackgroundOnly</key>
	<true/>
	<key>LSUIElement</key>
	<true/>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>NSSupportsAutomaticGraphicsSwitching</key>
	<true/>
</dict>
</plist>
PLIST
        if command -v plutil >/dev/null 2>&1; then
            plutil -lint "$plist_path" >/dev/null
        fi
    done
}

if [ "$PLATFORM" = "macos-arm64" ] && [ ! -f "${PAYLOAD}/${REQUIRED_HELPER}" ]; then
    if [ "$(uname -s)" != "Darwin" ]; then
        echo "Building macOS CEF helper bundles requires macOS." >&2
        exit 1
    fi
    build_macos_helpers
fi

if [ ! -f "${PAYLOAD}/${REQUIRED_BINARY}" ]; then
    echo "Missing required CEF binary: ${REQUIRED_BINARY}" >&2
    exit 1
fi
if [ ! -f "${PAYLOAD}/${REQUIRED_HELPER}" ]; then
    echo "Missing required browser helper: ${REQUIRED_HELPER}" >&2
    exit 1
fi

# Ensure Unix helper executable bit is set.
if [ "$PLATFORM" != "windows-amd64" ]; then
    chmod +x "${PAYLOAD}/${REQUIRED_HELPER}"
fi

# Sign macOS framework and helper app bundles when running on macOS.
if [ "$PLATFORM" = "macos-arm64" ] && [ "$SKIP_SIGN" -eq 0 ]; then
    if [ "$(uname -s)" != "Darwin" ]; then
        echo "macOS signing requires macOS (or pass --skip-sign)." >&2
        exit 1
    fi
    CODESIGN_FLAGS=(--force --sign "$SIGN_IDENTITY")
    if [ "$SIGN_IDENTITY" != "-" ]; then
        CODESIGN_FLAGS+=(--options runtime --timestamp)
    fi

    # Sign nested framework dylibs first, then the framework bundle itself.
    if [ -d "${PAYLOAD}/Chromium Embedded Framework.framework/Libraries" ]; then
        for dylib in "${PAYLOAD}/Chromium Embedded Framework.framework/Libraries"/*.dylib; do
            if [ -f "$dylib" ]; then
                codesign "${CODESIGN_FLAGS[@]}" "$dylib"
            fi
        done
    fi
    codesign "${CODESIGN_FLAGS[@]}" "${PAYLOAD}/Chromium Embedded Framework.framework"

    # Sign all 5 macOS helper bundles and strictly verify each one.
    for helper in \
        "Edzet Helper.app" \
        "Edzet Helper (GPU).app" \
        "Edzet Helper (Renderer).app" \
        "Edzet Helper (Plugin).app" \
        "Edzet Helper (Alerts).app"; do
        if [ -d "${PAYLOAD}/${helper}" ]; then
            codesign "${CODESIGN_FLAGS[@]}" "${PAYLOAD}/${helper}"
        fi
    done

    codesign --verify --strict "${PAYLOAD}/Chromium Embedded Framework.framework"
    for helper in \
        "Edzet Helper.app" \
        "Edzet Helper (GPU).app" \
        "Edzet Helper (Renderer).app" \
        "Edzet Helper (Plugin).app" \
        "Edzet Helper (Alerts).app"; do
        if [ -d "${PAYLOAD}/${helper}" ]; then
            codesign --verify --strict "${PAYLOAD}/${helper}"
        fi
    done
fi

# Normalize mtimes for reproducible archives.
normalize_mtime() {
    local target="$1"
    local ts="$2"
    if date -u -r "$ts" "+%Y%m%d%H%M.%S" >/dev/null 2>&1; then
        # BSD / macOS date
        local stamp
        stamp=$(date -u -r "$ts" "+%Y%m%d%H%M.%S")
        find "$target" -exec touch -h -t "$stamp" {} +
    else
        # GNU date
        local stamp
        stamp=$(date -u -d "@$ts" "+%Y%m%d%H%M.%S")
        find "$target" -exec touch -h -t "$stamp" {} +
    fi
}

normalize_mtime "$PAYLOAD" "$EPOCH"

OUT_ARCHIVE="${OUT_DIR_ABS}/${ARCHIVE_NAME}"
TMP_ARCHIVE="${STAGE}/${ARCHIVE_NAME}"

if [ "$ARCHIVE_EXT" = "tar.gz" ]; then
    FILE_LIST="${STAGE}/files.txt"
    (cd "$PAYLOAD" && LC_ALL=C find . -mindepth 1 | sed 's|^\./||' | LC_ALL=C sort) > "$FILE_LIST"
    (
        cd "$PAYLOAD"
        COPYFILE_DISABLE=1 TZ=UTC tar --no-recursion -cf - -T "$FILE_LIST" | gzip -n -9 > "$TMP_ARCHIVE"
    )
else
    FILE_LIST="${STAGE}/files.txt"
    (cd "$PAYLOAD" && LC_ALL=C find . -mindepth 1 | sed 's|^\./||' | LC_ALL=C sort) > "$FILE_LIST"
    (
        cd "$PAYLOAD"
        TZ=UTC zip -q -X -9 -@ "$TMP_ARCHIVE" < "$FILE_LIST"
    )
fi

mv -f "$TMP_ARCHIVE" "$OUT_ARCHIVE"

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    else
        shasum -a 256 "$1" | awk '{print $1}'
    fi
}

size_bytes() {
    if stat -f%z "$1" >/dev/null 2>&1; then
        stat -f%z "$1"
    else
        stat -c%s "$1"
    fi
}

DIGEST=$(sha256_file "$OUT_ARCHIVE")
SIZE=$(size_bytes "$OUT_ARCHIVE")

SUMS_FILE="${OUT_DIR_ABS}/SHA256SUMS.txt"
TMP_SUMS="${STAGE}/SHA256SUMS.txt"
if [ -f "$SUMS_FILE" ]; then
    grep -v "  ${ARCHIVE_NAME}$" "$SUMS_FILE" > "$TMP_SUMS" || true
else
    : > "$TMP_SUMS"
fi
printf '%s  %s\n' "$DIGEST" "$ARCHIVE_NAME" >> "$TMP_SUMS"
LC_ALL=C sort -k2,2 "$TMP_SUMS" > "$SUMS_FILE"

printf 'Packaged: %s\n' "$OUT_ARCHIVE"
printf 'Size:     %s bytes\n' "$SIZE"
printf 'SHA-256:  %s\n' "$DIGEST"
printf 'Checksums updated: %s\n' "$SUMS_FILE"
