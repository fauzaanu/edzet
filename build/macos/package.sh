#!/bin/sh
set -eu

if [ "$(uname -s)" != Darwin ]; then
    echo "Build the Apple Silicon app bundle on macOS." >&2
    exit 1
fi
if ! file build/bin/fusedocs | grep -Eq 'Mach-O.*arm64'; then
    echo "build/bin/fusedocs must be an Apple Silicon executable." >&2
    exit 1
fi

mkdir -p release
stage=$(mktemp -d release/.fusedocs-package.XXXXXX)
trap 'find "$stage" -depth -delete' EXIT
app="$stage/FuseDocs.app"
mkdir -p "$app/Contents/MacOS"
install -m 755 build/bin/fusedocs "$app/Contents/MacOS/fusedocs"
install -m 644 build/macos/Info.plist "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"
codesign --force --sign - "$app"
codesign --verify --strict "$app"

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
    perror("publish FuseDocs app");
    return 1;
}
C
"$stage/publish" "$app" release/FuseDocs.app
printf 'App bundle written to %s\n' release/FuseDocs.app
