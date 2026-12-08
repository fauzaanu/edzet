#!/bin/sh
# Runs one job of .github/workflows/build.yml. Runner setup (checkout, Go,
# Node, apt packages, artifacts) stays in the workflow.
#
#   resolve-version resolves tag/version/should_release for GITHUB_OUTPUT
#   stamp-version   stamps EDZET_RELEASE_VERSION into workspace version files
#   frontend        npm ci, svelte-check, node tests, vite build
#   macos           headless Go tests, Apple Silicon app bundle, .zip and .dmg
#   linux           Go tests and the cgo GTK3 .tar.gz + .deb for EDZET_LINUX_ARCHES
#   windows         Go tests and Windows amd64/arm64 .zip + NSIS -setup.exe
#   release         creates tag if needed, SHA256SUMS.txt and the GitHub release
set -eu

cd "$(dirname "$0")/../.."
job=${1:-}

stamp_version() {
    target=${1:-${EDZET_RELEASE_VERSION:-}}
    if [ -z "$target" ]; then
        return 0
    fi
    current=$(tr -d '\r\n' < internal/version/VERSION)
    if [ "$target" = "$current" ]; then
        return 0
    fi
    printf '%s\n' "$target" > internal/version/VERSION
    # Mirror version in Info.plist, package.json, package-lock.json and CHANGELOG.md
    # so go test ./internal/version, binaries, and installers match the release tag.
    sed -e "s|<string>$current</string>|<string>$target</string>|g" build/macos/Info.plist > build/macos/Info.plist.tmp
    mv build/macos/Info.plist.tmp build/macos/Info.plist
    sed -e "s|\"version\": \"$current\"|\"version\": \"$target\"|g" frontend/package.json > frontend/package.json.tmp
    mv frontend/package.json.tmp frontend/package.json
    awk -v cur="\"version\": \"$current\"" -v tgt="\"version\": \"$target\"" '
        NR <= 15 && index($0, cur) { sub(cur, tgt) }
        { print }
    ' frontend/package-lock.json > frontend/package-lock.json.tmp
    mv frontend/package-lock.json.tmp frontend/package-lock.json
    if ! grep -Eq "^## $target(\\b|\$)" CHANGELOG.md; then
        printf '# Changelog\n\n## %s\n\nAutomated release from main.\n\n' "$target" > CHANGELOG.md.tmp
        tail -n +2 CHANGELOG.md >> CHANGELOG.md.tmp
        mv CHANGELOG.md.tmp CHANGELOG.md
    fi
}

case "$job" in
resolve-version)
    base_version=$(tr -d '\r\n' < internal/version/VERSION)
    ref=${GITHUB_REF:-}
    ref_name=${GITHUB_REF_NAME:-}
    should_release=false
    version=$base_version
    tag="v$base_version"

    case "$ref" in
        refs/tags/v*)
            tag=$ref_name
            version=${tag#v}
            if [ "$version" != "$base_version" ]; then
                echo "Tag $tag does not match internal/version/VERSION ($base_version)." >&2
                exit 1
            fi
            should_release=true
            ;;
        refs/heads/main)
            should_release=true
            major_minor=${base_version%.*}
            base_patch=${base_version##*.}
            max_released=-1
            releases=$(gh release list --limit 100 --json tagName --jq '.[].tagName' 2>/dev/null || true)
            tags=$(git tag -l "v${major_minor}.*" 2>/dev/null || true)
            for rel_tag in $releases $tags; do
                case "$rel_tag" in
                    "v${major_minor}."*)
                        p=${rel_tag#"v${major_minor}."}
                        case "$p" in
                            ''|*[!0-9]*) ;;
                            *)
                                if [ "$p" -gt "$max_released" ]; then
                                    max_released=$p
                                fi
                                ;;
                        esac
                        ;;
                esac
            done
            if [ "$max_released" -ge "$base_patch" ]; then
                next_patch=$((max_released + 1))
                version="${major_minor}.${next_patch}"
                tag="v${version}"
            fi
            ;;
    esac

    printf 'Resolved release version=%s tag=%s should_release=%s\n' "$version" "$tag" "$should_release"
    if [ -n "${GITHUB_OUTPUT:-}" ]; then
        {
            printf 'version=%s\n' "$version"
            printf 'tag=%s\n' "$tag"
            printf 'should_release=%s\n' "$should_release"
        } >> "$GITHUB_OUTPUT"
    fi
    ;;
stamp-version)
    stamp_version "${2:-${EDZET_RELEASE_VERSION:-}}"
    ;;
frontend)
    stamp_version
    npm ci --prefix frontend
    npm run check --prefix frontend
    npm test --prefix frontend
    # Uses the committed Wails bindings in frontend/bindings.
    npm run build --prefix frontend
    ;;
macos)
    stamp_version
    # These tests drive native WebKit and PDFKit sessions that need a
    # logged-in desktop; the remaining suite runs headless.
    go test -skip 'TestNativePDF|TestPDFRoundTrip|TestVaultMediaExport|TestRunScopedReadAttachment|TestPublicationDesignExports/(pdf|html_pdf)' ./...
    GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=15.0 go build -tags production -trimpath \
        -ldflags "-extldflags=-mmacosx-version-min=15.0" -o build/bin/edzet ./cmd/edzet
    sh build/macos/package.sh
    rm -f release/Edzet-macos-arm64.zip
    ditto -c -k --keepParent release/Edzet.app release/Edzet-macos-arm64.zip
    test -s release/Edzet-macos-arm64.zip
    test -s release/Edzet-macos-arm64.dmg
    ;;
linux)
    stamp_version
    go test ./internal/...
    EDZET_LINUX_BACKEND=cgo-gtk3 EDZET_LINUX_REQUIRE_DEB=1 sh build/linux/package.sh
    for arch in ${EDZET_LINUX_ARCHES:-$(go env GOHOSTARCH)}; do
        test -s "release/Edzet-linux-$arch.tar.gz"
        test -s "release/Edzet-linux-$arch.deb"
    done
    ;;
windows)
    stamp_version
    CGO_ENABLED=0 go test ./internal/...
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
    tag=${EDZET_RELEASE_TAG:-${GITHUB_REF_NAME:?release runs on a tag or main}}
    version=${tag#v}
    stamp_version "$version"
    if [ "$tag" != "v$(tr -d '\r\n' < internal/version/VERSION)" ]; then
        echo "Tag $tag does not match internal/version/VERSION." >&2
        exit 1
    fi
    if ! git ls-remote --exit-code --tags origin "refs/tags/$tag" >/dev/null 2>&1; then
        git config user.name "github-actions[bot]"
        git config user.email "41898282+github-actions[bot]@users.noreply.github.com"
        git tag -a "$tag" -m "Release $tag" "${GITHUB_SHA:-HEAD}"
        git push origin "refs/tags/$tag"
    fi
    # The in-app updater downloads the platform archives (.zip / .tar.gz) and
    # checks SHA256SUMS.txt; end-user installers (.dmg, .deb, -setup.exe) are
    # hashed and published alongside them.
    set -- \
        Edzet-macos-arm64.zip \
        Edzet-macos-arm64.dmg \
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
    (cd release && sha256sum "$@" >SHA256SUMS.txt)
    # A hyphenated tag is a prerelease, which stable builds must not be offered.
    prerelease=
    case "$tag" in *-*) prerelease=--prerelease ;; esac
    repo_flag=
    if [ -n "${GITHUB_REPOSITORY:-}" ]; then
        repo_flag="--repo=$GITHUB_REPOSITORY"
    fi
    # Drafted first, so the release is only public once every file is on it.
    (
        cd release
        gh release create "$tag" ${repo_flag:+"$repo_flag"} --verify-tag --draft ${prerelease:+"$prerelease"} \
            --title "Edzet ${tag#v}" --generate-notes "$@" SHA256SUMS.txt
    )
    gh release edit "$tag" ${repo_flag:+"$repo_flag"} --draft=false
    ;;
*)
    echo "usage: $0 resolve-version|stamp-version|frontend|macos|linux|windows|release" >&2
    exit 2
    ;;
esac
