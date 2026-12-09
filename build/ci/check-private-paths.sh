#!/bin/sh
# Fails when any commit selected by the git rev-list arguments adds or changes a
# local-only file: FACTORY.md, or an underscore-prefixed path under agentdocs/.
#   sh build/ci/check-private-paths.sh <rev-list args...>
set -eu

# A leading quote covers names git still quotes (quotes, backslashes, newlines).
pattern='^"?((.*/)?FACTORY\.md"?$|agentdocs/(.*/)?_)'
bad=0
commits=$(git rev-list "$@")
for c in $commits; do
    files=$(git -c core.quotePath=false diff-tree --root -m --no-commit-id --name-only -r --no-renames --diff-filter=ACMRT "$c")
    found=$(printf '%s\n' "$files" | grep -E "$pattern" | sort -u || true)
    if [ -n "$found" ]; then
        echo "Local-only files in commit $(git log -1 --format='%h %s' "$c"):" >&2
        printf '%s\n' "$found" | sed 's/^/    /' >&2
        bad=1
    fi
done
if [ "$bad" = 1 ]; then
    echo "Remove these files from the commits (git rm --cached, then amend or rebase) and push again." >&2
    exit 1
fi
