#!/bin/sh
# Runs one job of .github/workflows/build.yml. Runner setup (checkout, Go,
# Node, apt packages, artifacts) stays in the workflow.
#
#   frontend        AGENTS.md/GEMINI.md and plugin-types drift checks, npm ci,
#                   svelte-check, node tests, vite build
#   matrix          select Go test runners from the changed paths
#   lint            actionlint on the workflows, shellcheck on the build scripts
#   test            headless Go tests of ./internal/... for the host platform,
#                   with the race detector and shuffled order on nightly Linux runs
#   stress          nightly: the timing-sensitive packages, raced, ten times
#   macos           Apple Silicon app bundle, .zip and .dmg
#   publish-macos   local Apple Silicon package and upload to the GitHub release
#   linux           the cgo GTK3 .tar.gz + .deb for EDZET_LINUX_ARCHES
#   windows         Windows amd64/arm64 .zip + NSIS -setup.exe
#   release         on a v* tag: SHA256SUMS.txt and the GitHub release, from
#                   the packages in release/
#   optimization-gate     on a v* tag: block release if an optimization pass issue is open
#   optimization-cadence  after a release: open an optimization pass issue every 5 releases
set -eu

cd "$(dirname "$0")/../.."
job=${1:-}

# Pinned tools, run straight from the module cache: nothing to install.
gotestsum_version=v1.13.0
actionlint_version=v1.7.7

# gotest runs go test through gotestsum, which prints one line per package and
# every failed test again at the end, with its output.
gotest() {
    go run "gotest.tools/gotestsum@$gotestsum_version" --format pkgname-and-test-fails -- "$@"
}

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$@"
    else
        shasum -a 256 "$@"
    fi
}

case "$job" in
matrix)
    python3 build/ci/platforms.py
    ;;
lint)
    python3 -B build/ci/platforms_test.py
    python3 -B -m unittest build/ci/test_optimization_cadence.py
    sh build/ci/check-cross.sh --static-only
    go run "github.com/rhysd/actionlint/cmd/actionlint@$actionlint_version"
    shellcheck build/ci/*.sh build/icons/*.sh build/linux/*.sh build/macos/*.sh build/windows/*.sh .githooks/pre-push
    ;;
test)
    case "$(uname -s)" in
        Darwin)
            gotest ./internal/...
            ;;
        Linux)
            # Use the runner's packaged Chrome with its installed sandbox.
            # Browser discovery would pick the unpacked Chromium snapshot first.
            if [ "$(uname -m)" = x86_64 ] && [ "${GITHUB_ACTIONS:-}" = true ]; then
                EDZET_PDF_BROWSER=/usr/bin/google-chrome
                export EDZET_PDF_BROWSER
                "$EDZET_PDF_BROWSER" --version
            fi
            if [ "${GITHUB_EVENT_NAME:-}" = schedule ]; then
                gotest -race -shuffle=on ./internal/...
            else
                gotest ./internal/...
            fi
            ;;
        *)
            CGO_ENABLED=0 gotest ./internal/...
            ;;
    esac
    ;;
stress)
    gotest -race -shuffle=on -count=10 -timeout 45m \
        ./internal/plugins/... ./internal/ai/... ./internal/mcp/... ./internal/desktop/...
    ;;
frontend)
    # Drift checks first: they need no install and fail fast.
    if ! cmp -s AGENTS.md GEMINI.md; then
        echo "AGENTS.md and GEMINI.md differ. Keep them identical." >&2
        exit 1
    fi
    node packages/plugin-types/scripts/sync.mjs --check
    npm ci --prefix frontend
    npm run check --prefix frontend
    npm test --prefix frontend
    # Uses the committed Wails bindings in frontend/bindings.
    npm run build --prefix frontend
    ;;
macos)
    # The Go tests run in the test job.
    GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=15.0 go build -tags production -trimpath \
        -ldflags "-extldflags=-mmacosx-version-min=15.0" -o build/bin/edzet ./cmd/edzet
    sh build/macos/package.sh
    rm -f release/Edzet-macos-arm64.zip
    ditto -c -k --keepParent release/Edzet.app release/Edzet-macos-arm64.zip
    test -s release/Edzet-macos-arm64.zip
    test -s release/Edzet-macos-arm64.dmg
    ;;
linux)
    EDZET_LINUX_BACKEND=cgo-gtk3 EDZET_LINUX_REQUIRE_DEB=1 sh build/linux/package.sh
    for arch in ${EDZET_LINUX_ARCHES:-$(go env GOHOSTARCH)}; do
        test -s "release/Edzet-linux-$arch.tar.gz"
        test -s "release/Edzet-linux-$arch.deb"
    done
    ;;
windows)
    wails_version=v3.1.0
    wails_bin="build/bin/wails3-$wails_version"
    case "$(uname -s)" in
        MINGW* | MSYS* | CYGWIN*) wails_bin="$wails_bin.exe" ;;
    esac
    if [ ! -x "$wails_bin" ]; then
        mkdir -p build/bin
        gobin="$(pwd)/build/bin"
        if command -v cygpath >/dev/null 2>&1; then
            gobin=$(cygpath -w "$gobin")
        fi
        CGO_ENABLED=0 GOBIN="$gobin" go install "github.com/wailsapp/wails/v3/cmd/wails3@$wails_version"
        if [ -f build/bin/wails3.exe ]; then
            mv build/bin/wails3.exe "$wails_bin"
        else
            mv build/bin/wails3 "$wails_bin"
        fi
    fi
    if ! command -v makensis >/dev/null 2>&1 \
        && [ ! -x "/c/Program Files (x86)/NSIS/makensis.exe" ] \
        && [ ! -x "/c/Program Files/NSIS/makensis.exe" ]; then
        if command -v choco >/dev/null 2>&1; then
            choco install nsis -y --no-progress
        fi
    fi
    EDZET_WINDOWS_REQUIRE_INSTALLER=1 WAILS="$wails_bin" sh build/windows/package.sh
    for arch in ${EDZET_WINDOWS_ARCHES:-amd64 arm64}; do
        test -s "release/Edzet-windows-$arch.zip"
        test -s "release/Edzet-windows-$arch-setup.exe"
    done
    ;;
release)
    tag=${GITHUB_REF_NAME:?release runs on a v* tag}
    case "$tag" in
        v*) ;;
        *)
            echo "Release runs only on a v* tag (got $tag)." >&2
            exit 1
            ;;
    esac
    if [ "$tag" != "v$(tr -d '\r\n' < internal/version/VERSION)" ]; then
        echo "Tag $tag does not match internal/version/VERSION." >&2
        exit 1
    fi
    # The in-app updater downloads the platform archives (.zip / .tar.gz) and
    # checks SHA256SUMS.txt; end-user installers (.dmg, .deb, -setup.exe) are
    # hashed and published alongside them.
    set -- \
        Edzet-linux-amd64.tar.gz \
        Edzet-linux-amd64.deb \
        Edzet-linux-arm64.tar.gz \
        Edzet-linux-arm64.deb \
        Edzet-windows-amd64.zip \
        Edzet-windows-amd64-setup.exe \
        Edzet-windows-arm64.zip \
        Edzet-windows-arm64-setup.exe
    for asset in "$@"; do
        if [ ! -s "release/$asset" ]; then
            echo "Missing release asset: release/$asset" >&2
            exit 1
        fi
    done
    for optional_asset in Edzet-macos-arm64.zip Edzet-macos-arm64.dmg; do
        if [ -s "release/$optional_asset" ]; then
            set -- "$@" "$optional_asset"
        fi
    done
    (cd release && sha256_file "$@" >SHA256SUMS.txt)
    # A hyphenated tag is a prerelease, which stable builds must not be offered.
    prerelease=
    case "$tag" in *-*) prerelease=--prerelease ;; esac
    repo_flag=
    if [ -n "${GITHUB_REPOSITORY:-}" ]; then
        repo_flag="--repo=$GITHUB_REPOSITORY"
    fi
    # Extract curated notes for this version from CHANGELOG.md when present;
    # --generate-notes appends the GitHub PR list and Full Changelog link.
    notes_file=$(mktemp)
    trap 'rm -f "$notes_file"' EXIT
    awk -v ver="${tag#v}" '
        $0 ~ "^## " ver "([[:space:]]|$)" { in_section = 1; next }
        in_section && /^## / { exit }
        in_section { print }
    ' CHANGELOG.md | sed '/./,$!d' >"$notes_file"
    # Drafted first, so the release is only public once every file is on it.
    (
        cd release
        if [ -s "$notes_file" ]; then
            gh release create "$tag" ${repo_flag:+"$repo_flag"} --verify-tag --draft ${prerelease:+"$prerelease"} \
                --title "Edzet ${tag#v}" --notes-file "$notes_file" --generate-notes "$@" SHA256SUMS.txt
        else
            gh release create "$tag" ${repo_flag:+"$repo_flag"} --verify-tag --draft ${prerelease:+"$prerelease"} \
                --title "Edzet ${tag#v}" --generate-notes "$@" SHA256SUMS.txt
        fi
    )
    gh release edit "$tag" ${repo_flag:+"$repo_flag"} --draft=false
    ;;
publish-macos)
    tag=${EDZET_TAG:-"v$(tr -d '\r\n' < internal/version/VERSION)"}
    case "$tag" in
        v*) ;;
        *)
            echo "publish-macos requires a v* tag (got $tag)." >&2
            exit 1
            ;;
    esac
    sh build/macos/package.sh
    codesign --verify --strict release/Edzet.app
    rm -f release/Edzet-macos-arm64.zip
    ditto -c -k --keepParent release/Edzet.app release/Edzet-macos-arm64.zip
    test -s release/Edzet-macos-arm64.zip
    test -s release/Edzet-macos-arm64.dmg
    repo_flag=
    if [ -n "${GITHUB_REPOSITORY:-}" ]; then
        repo_flag="--repo=$GITHUB_REPOSITORY"
    fi
    tmp_dir=$(mktemp -d)
    trap 'rm -rf "$tmp_dir"' EXIT
    sums_file="$tmp_dir/SHA256SUMS.txt"
    if gh release download "$tag" ${repo_flag:+"$repo_flag"} -p SHA256SUMS.txt -D "$tmp_dir" 2>/dev/null; then
        grep -Ev '  Edzet-macos-arm64\.(zip|dmg)$' "$sums_file" >"$tmp_dir/SHA256SUMS.filtered" || true
        mv "$tmp_dir/SHA256SUMS.filtered" "$sums_file"
    else
        : >"$sums_file"
    fi
    (cd release && sha256_file Edzet-macos-arm64.zip Edzet-macos-arm64.dmg) >>"$sums_file"
    cp "$sums_file" release/SHA256SUMS.txt
    gh release upload "$tag" ${repo_flag:+"$repo_flag"} --clobber \
        release/Edzet-macos-arm64.zip \
        release/Edzet-macos-arm64.dmg \
        release/SHA256SUMS.txt
    ;;
optimization-gate)
    python3 -B build/ci/optimization_cadence.py gate
    ;;
optimization-cadence)
    python3 -B build/ci/optimization_cadence.py check-and-open
    ;;
*)
    echo "usage: $0 matrix|lint|test|stress|frontend|macos|publish-macos|linux|windows|release|optimization-gate|optimization-cadence" >&2
    exit 2
    ;;
esac
