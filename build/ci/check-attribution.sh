#!/bin/sh
# Fails when any commit selected by the git rev-list arguments credits an AI
# tool in its message (Co-Authored-By trailers or "Generated with" lines).
#   sh build/ci/check-attribution.sh <rev-list args...>
set -eu

pattern='^[[:space:]]*(co-authored-by:.*(claude|anthropic|openai|codex|chatgpt|gpt-|copilot|gemini|antigravity|cursor|aider|devin|noreply@anthropic)|.*generated (with|by) .*(claude|codex|chatgpt|copilot|gemini|cursor|aider|devin))'
bad=0
for c in $(git rev-list "$@"); do
    if git log -1 --format=%B "$c" | grep -Eiq "$pattern"; then
        echo "AI attribution in commit $(git log -1 --format='%h %s' "$c"):" >&2
        git log -1 --format=%B "$c" | grep -Ei "$pattern" | sed 's/^/    /' >&2
        bad=1
    fi
done
if [ "$bad" = 1 ]; then
    echo "Remove the AI attribution lines (git commit --amend or a message-only rewrite) and push again." >&2
    exit 1
fi
