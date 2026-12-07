#!/bin/sh
# Runs one job of .github/workflows/build.yml. GitHub Actions and the local
# pre-push gate (build/ci/local.sh) both call this script, so the commands
# they run cannot drift. Runner setup (checkout, Go, Node, apt packages,
# artifacts) stays in the workflow and in build/ci/local.sh.
#
#   frontend        npm ci, svelte-check, node tests, vite build
#   macos           headless Go tests and the Apple Silicon app bundle
#   windows         Windows amd64/arm64 packages, cross-compiled
#   windows-native  go vet and the GUI build for the host's Windows target
#   linux           Go tests and the cgo GTK3 package for EDZET_LINUX_ARCHES
set -eu

cd "$(dirname "$0")/../.."
job=${1:-}

case "$job" in
frontend)
    npm ci --prefix frontend
    npm run check --prefix frontend
    npm test --prefix frontend
    # Uses the committed Wails bindings in frontend/bindings.
    npm run build --prefix frontend
    ;;
macos)
    # These tests drive native WebKit and PDFKit sessions that need a
    # logged-in desktop; the remaining suite runs headless.
    go test -skip 'TestNativePDF|TestPDFRoundTrip|TestVaultMediaExport|TestRunScopedReadAttachment|TestPublicationDesignExports/(pdf|html_pdf)' ./...
    GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=15.0 go build -tags production -trimpath \
        -ldflags "-extldflags=-mmacosx-version-min=15.0" -o build/bin/edzet ./cmd/edzet
    sh build/macos/package.sh
    rm -f release/Edzet-macos-arm64.zip
    ditto -c -k --keepParent release/Edzet.app release/Edzet-macos-arm64.zip
    ;;
windows)
    make build/bin/wails3-v3.1.0
    sh build/windows/package.sh
    ;;
windows-native)
    go vet ./...
    go build -tags production -ldflags "-H windowsgui" -o Edzet.exe ./cmd/edzet
    ;;
linux)
    go test ./internal/...
    EDZET_LINUX_BACKEND=cgo-gtk3 sh build/linux/package.sh
    ;;
*)
    echo "usage: $0 frontend|macos|windows|windows-native|linux" >&2
    exit 2
    ;;
esac
