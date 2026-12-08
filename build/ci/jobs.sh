#!/bin/sh
# Runs one job of .github/workflows/build.yml. Runner setup (checkout, Go,
# Node, apt packages, artifacts) stays in the workflow. Windows is not part of
# CI; its packaging targets stay in the Makefile.
#
#   frontend        npm ci, svelte-check, node tests, vite build
#   macos           headless Go tests and the Apple Silicon app bundle
#   linux           Go tests and the cgo GTK3 package for EDZET_LINUX_ARCHES
#   release         on a v* tag: SHA256SUMS.txt and the GitHub release, from
#                   the packages in release/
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
linux)
    go test ./internal/...
    EDZET_LINUX_BACKEND=cgo-gtk3 sh build/linux/package.sh
    ;;
release)
    tag=${GITHUB_REF_NAME:?release runs on a tag}
    if [ "$tag" != "v$(cat internal/version/VERSION)" ]; then
        echo "Tag $tag does not match internal/version/VERSION." >&2
        exit 1
    fi
    # The in-app updater downloads these names and checks these sums.
    (cd release && sha256sum Edzet-macos-arm64.zip Edzet-linux-amd64.tar.gz Edzet-linux-arm64.tar.gz >SHA256SUMS.txt)
    # A hyphenated tag is a prerelease, which stable builds must not be offered.
    prerelease=
    case "$tag" in *-*) prerelease=--prerelease ;; esac
    # Drafted first, so the release is only public once every file is on it.
    gh release create "$tag" --verify-tag --draft ${prerelease:+"$prerelease"} --title "Edzet ${tag#v}" --generate-notes \
        release/Edzet-macos-arm64.zip release/Edzet-linux-amd64.tar.gz release/Edzet-linux-arm64.tar.gz release/SHA256SUMS.txt
    gh release edit "$tag" --draft=false
    ;;
*)
    echo "usage: $0 frontend|macos|linux|release" >&2
    exit 2
    ;;
esac
