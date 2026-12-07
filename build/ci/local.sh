#!/bin/sh
# Local CI gate: runs every job of .github/workflows/build.yml against one
# commit, on this Apple Silicon Mac, before it is pushed.
#
#   sh build/ci/local.sh [commit]   (default HEAD; also: make ci)
#
# The commit's tree is exported with git archive into
# <git-dir>/edzet-ci/work, so uncommitted and untracked files never reach the
# gate. Each job then runs the commit's own build/ci/jobs.sh:
#   frontend        node:22 container (GitHub: ubuntu-24.04, Node 22)
#   macos           this Mac, natively (GitHub: macos-15)
#   windows         ubuntu:24.04 container, cross-compiled (GitHub: ubuntu-24.04)
#   windows-native  this Mac, cross-compiled for windows/amd64 with cgo off
#                   (GitHub: windows-latest, native)
#   linux arm64     ubuntu:24.04 arm64 container (GitHub: ubuntu-24.04-arm)
#   linux amd64     ubuntu:24.04 amd64 container under emulation
#                   (GitHub: ubuntu-24.04)
# A tree that already passed is not rebuilt: CI depends only on the tree, so
# a message-only rewrite of a passed commit passes too.
# Set EDZET_CI_FORCE=1 to rerun a passed tree.
set -eu

commit=$(git rev-parse --verify "${1:-HEAD}^{commit}")
tree=$(git rev-parse "$commit^{tree}")
top=$(git rev-parse --show-toplevel)
state=$(cd "$top" && cd "$(git rev-parse --git-common-dir)" && pwd)/edzet-ci
work="$state/work"
logs="$state/logs"
mkdir -p "$state/passed" "$logs"

short=$(git rev-parse --short "$commit")
if [ -f "$state/passed/$tree" ] && [ -z "${EDZET_CI_FORCE:-}" ]; then
    echo "local CI: tree of $short already passed ($(cat "$state/passed/$tree"))."
    exit 0
fi
if ! docker info >/dev/null 2>&1; then
    echo "local CI: Docker is not running. Start Docker Desktop and push again." >&2
    exit 1
fi

echo "local CI: testing $short (tree $tree) in $work"
rm -rf "$work"
mkdir -p "$work"
git archive "$commit" | tar -x -C "$work"
rm -f "$logs"/*.log

go_version=$(sed -n 's/^go \([0-9.]*\)$/\1/p' "$work/go.mod")
image_id=$(cat "$work/build/ci/linux.Dockerfile" "$work/build/ci/linux-packages.txt" | shasum | cut -c1-12)

image() { # image <amd64|arm64> -> prints the tag, building it once
    tag="edzet-ci-linux:$go_version-$image_id-$1"
    if ! docker image inspect "$tag" >/dev/null 2>&1; then
        docker build --platform "linux/$1" --build-arg "GO_VERSION=$go_version" \
            -t "$tag" -f "$work/build/ci/linux.Dockerfile" "$work/build/ci" >"$logs/image-$1.log" 2>&1 || {
            tail -40 "$logs/image-$1.log" >&2
            return 1
        }
    fi
    echo "$tag"
}

in_linux() { # in_linux <arch> <command...>
    arch=$1
    shift
    docker run --rm --platform "linux/$arch" \
        -v "$work:/src" -w /src \
        -v "edzet-ci-gomod-$arch:/root/go/pkg/mod" -v "edzet-ci-gobuild-$arch:/root/.cache/go-build" \
        -e EDZET_LINUX_ARCHES="$arch" \
        "$(image "$arch")" "$@" </dev/null
}

run() { # run <name> <command...>: logs to $logs/<name>.log
    name=$1
    shift
    start=$(date +%s)
    if "$@" >"$logs/$name.log" 2>&1; then
        echo "  pass  $name ($(($(date +%s) - start))s)"
    else
        echo "  FAIL  $name ($(($(date +%s) - start))s), last lines of $logs/$name.log:" >&2
        tail -60 "$logs/$name.log" | sed 's/^/        /' >&2
        return 1
    fi
}

run frontend docker run --rm -v "$work:/src" -w /src -v edzet-ci-npm:/root/.npm \
    node:22-bookworm sh build/ci/jobs.sh frontend </dev/null

# Two lanes in parallel: native macOS jobs and Linux containers.
(
    cd "$work"
    run macos sh build/ci/jobs.sh macos
    run windows-native env GOOS=windows GOARCH=amd64 sh build/ci/jobs.sh windows-native
) &
mac_lane=$!
linux_status=0
run windows in_linux amd64 sh build/ci/jobs.sh windows || linux_status=1
run linux-arm64 in_linux arm64 sh build/ci/jobs.sh linux || linux_status=1
run linux-amd64 in_linux amd64 sh build/ci/jobs.sh linux || linux_status=1
mac_status=0
wait "$mac_lane" || mac_status=1

if [ "$linux_status" != 0 ] || [ "$mac_status" != 0 ]; then
    echo "local CI: FAILED for $short. Logs: $logs" >&2
    exit 1
fi
date -u +"$short %Y-%m-%dT%H:%M:%SZ" >"$state/passed/$tree"
rm -rf "$work"
echo "local CI: all jobs passed for $short."
