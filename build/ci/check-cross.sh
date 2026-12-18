#!/bin/sh
# Fast local cross-platform compile & static preflight.
#   sh build/ci/check-cross.sh                # static guard + windows/amd64 & linux/arm64 test compile
#   sh build/ci/check-cross.sh --static-only  # static guard only (used by build/ci/jobs.sh lint)
set -eu

cd "$(dirname "$0")/../.."

mode=all
case "${1:-}" in
    "") ;;
    --static-only) mode=static ;;
    *)
        echo "usage: $0 [--static-only]" >&2
        exit 2
        ;;
esac

check_static_guards() {
    python3 - <<'PY'
import os
import re
import sys

ROOTS = ("cmd", "internal")
NON_WINDOWS_SUFFIXES = ("_unix_test.go", "_darwin_test.go", "_linux_test.go")
PERM_RE = re.compile(r"\.Mode\(\)\.Perm\(\)")
GUARD_RE = re.compile(r'runtime\.GOOS\s*(?:!=\s*"windows"|==\s*"(?:darwin|linux)")')
WIN_IF_RE = re.compile(r'\bif\b[^;\n]*runtime\.GOOS\s*==\s*"windows"')
SKIP_OR_RETURN_RE = re.compile(r'\breturn\b|\.(?:Skip|Skipf|SkipNow)\s*\(')


def builds_on_windows(source):
    """Evaluate //go:build lines to see whether a file compiles on windows."""
    for raw_line in source.splitlines():
        line = raw_line.strip()
        if line.startswith("package "):
            break
        if not line.startswith("//go:build "):
            continue
        expr = line[len("//go:build "):].strip()
        # Evaluate boolean expression assuming GOOS=windows, GOARCH=amd64.
        tokens = re.findall(r"\|\||&&|!|\(|\)|[A-Za-z0-9_.-]+", expr)
        py_parts = []
        for tok in tokens:
            if tok == "&&":
                py_parts.append("and")
            elif tok == "||":
                py_parts.append("or")
            elif tok == "!":
                py_parts.append("not")
            elif tok in ("(", ")"):
                py_parts.append(tok)
            elif tok in ("darwin", "linux", "unix", "freebsd", "openbsd", "netbsd", "dragonfly", "solaris", "aix", "ios", "android"):
                py_parts.append("False")
            elif tok in ("windows", "amd64", "arm64", "cgo", "gc"):
                py_parts.append("True")
            else:
                # Unknown tag: conservatively assume it could match on Windows.
                py_parts.append("True")
        try:
            if not eval(" ".join(py_parts), {"__builtins__": {}}, {}):
                return False
        except Exception:
            pass
    return True


def strip_comments(source):
    """Remove Go // and /* */ comments while preserving string literals and line numbers."""
    out = []
    i = 0
    n = len(source)
    in_dq = False
    in_raw = False
    in_char = False
    while i < n:
        ch = source[i]
        nxt = source[i + 1] if i + 1 < n else ""
        if in_dq:
            out.append(ch)
            if ch == "\\" and i + 1 < n:
                out.append(nxt)
                i += 2
                continue
            if ch == '"':
                in_dq = False
            i += 1
            continue
        if in_raw:
            out.append(ch)
            if ch == "`":
                in_raw = False
            i += 1
            continue
        if in_char:
            out.append(ch)
            if ch == "\\" and i + 1 < n:
                out.append(nxt)
                i += 2
                continue
            if ch == "'":
                in_char = False
            i += 1
            continue
        if ch == '"':
            in_dq = True
            out.append(ch)
            i += 1
        elif ch == "`":
            in_raw = True
            out.append(ch)
            i += 1
        elif ch == "'":
            in_char = True
            out.append(ch)
            i += 1
        elif ch == "/" and nxt == "/":
            while i < n and source[i] != "\n":
                i += 1
        elif ch == "/" and nxt == "*":
            i += 2
            while i < n:
                if source[i] == "*" and i + 1 < n and source[i + 1] == "/":
                    i += 2
                    break
                if source[i] == "\n":
                    out.append("\n")
                i += 1
        else:
            out.append(ch)
            i += 1
    return "".join(out)


def strip_strings_for_braces(line):
    """Replace quoted string/rune contents so braces inside strings do not skew depth."""
    out = []
    i = 0
    n = len(line)
    while i < n:
        ch = line[i]
        if ch in ('"', "'"):
            q = ch
            i += 1
            while i < n:
                if line[i] == "\\" and i + 1 < n:
                    i += 2
                    continue
                if line[i] == q:
                    i += 1
                    break
                i += 1
            out.append('""')
        elif ch == "`":
            i += 1
            while i < n and line[i] != "`":
                i += 1
            i += 1
            out.append('""')
        else:
            out.append(ch)
            i += 1
    return "".join(out)


violations = []

for root in ROOTS:
    if not os.path.isdir(root):
        continue
    for dirpath, _, filenames in os.walk(root):
        rel_dir = dirpath.replace(os.sep, "/")
        if rel_dir == "internal/testutil" or rel_dir.startswith("internal/testutil/"):
            continue
        for name in sorted(filenames):
            if not name.endswith("_test.go"):
                continue
            if name.endswith(NON_WINDOWS_SUFFIXES):
                continue
            path = f"{rel_dir}/{name}"
            with open(path, encoding="utf-8") as fh:
                raw = fh.read()
            if ".Mode().Perm()" not in raw:
                continue
            if not builds_on_windows(raw):
                continue

            cleaned = strip_comments(raw)
            # Each entry: {"guarded": bool, "win_if": bool, "win_skipped": bool}
            scopes = [{"guarded": False, "win_if": False, "win_skipped": False}]
            for lineno, line in enumerate(cleaned.splitlines(), 1):
                if PERM_RE.search(line):
                    line_guarded = bool(GUARD_RE.search(line))
                    scope_guarded = any(s["guarded"] or s["win_skipped"] for s in scopes)
                    if not (line_guarded or scope_guarded):
                        violations.append(
                            f"{path}:{lineno}: unguarded .Mode().Perm() in cross-platform test; "
                            f'use testutil.AssertPrivateFileMode(t, path, want) or guard with runtime.GOOS != "windows"'
                        )

                if scopes[-1]["win_if"] and SKIP_OR_RETURN_RE.search(line) and len(scopes) >= 2:
                    scopes[-2]["win_skipped"] = True

                brace_line = strip_strings_for_braces(line)
                line_is_guard = bool(GUARD_RE.search(line))
                line_is_win_if = bool(WIN_IF_RE.search(line))
                opened_in_line = 0
                for ch in brace_line:
                    if ch == "{":
                        opened_in_line += 1
                        scopes.append({
                            "guarded": line_is_guard and opened_in_line == 1,
                            "win_if": line_is_win_if and opened_in_line == 1,
                            "win_skipped": False,
                        })
                    elif ch == "}":
                        if len(scopes) > 1:
                            scopes.pop()

if violations:
    print("Cross-platform test permission guard failed:", file=sys.stderr)
    for item in violations:
        print("  " + item, file=sys.stderr)
    sys.exit(1)

print("check-cross: POSIX file-mode test guard OK")
PY
}

check_static_guards

if [ "$mode" = static ]; then
    exit 0
fi

echo "== cross-compile: windows/amd64 (CGO_ENABLED=0)"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -exec=true -run='^$' ./internal/...

echo "== cross-compile: linux/arm64 (CGO_ENABLED=0)"
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -exec=true -run='^$' ./internal/...

echo "check-cross: all checks passed"
