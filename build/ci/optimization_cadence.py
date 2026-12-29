"""Optimization cadence tracker and release gate for Edzet CI.

After every CADENCE (5) published stable releases since BASELINE_TAG (v0.5.0),
opens a GitHub issue labeled `neon` for a whole-project optimization pass.
While any optimization pass issue remains open, `gate` blocks new releases.
"""
from __future__ import annotations

import argparse
from datetime import datetime
import json
import os
import re
import subprocess
import sys
from typing import Callable

BASELINE_TAG = "v0.5.0"
CADENCE = 5
LABEL = "neon"
TITLE_PREFIX = "[Optimization Pass]"
MARKER = "<!-- edzet-optimization-pass -->"

_SEMVER_RE = re.compile(r"^v?(\d+)\.(\d+)\.(\d+)$")


def milestone_marker(count: int) -> str:
    return f"<!-- edzet-optimization-milestone: {count} -->"


def parse_iso_timestamp(value: str | None) -> datetime | None:
    if not value:
        return None
    try:
        return datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None


def parse_semver(tag: str | None) -> tuple[int, int, int] | None:
    if not tag:
        return None
    match = _SEMVER_RE.match(tag.strip())
    if not match:
        return None
    return (int(match.group(1)), int(match.group(2)), int(match.group(3)))


def parse_paginated_json(raw: str) -> list[dict]:
    text = raw.strip()
    if not text:
        return []
    data = json.loads(text)
    if not isinstance(data, list):
        return []
    items: list[dict] = []
    for entry in data:
        if isinstance(entry, list):
            items.extend(entry)
        elif isinstance(entry, dict):
            items.append(entry)
    return items


def is_optimization_issue(issue: dict) -> bool:
    if "pull_request" in issue:
        return False
    body = issue.get("body") or ""
    title = issue.get("title") or ""
    return MARKER in body or title.startswith(TITLE_PREFIX)


def filter_open_optimization_issues(issues: list[dict]) -> list[dict]:
    return [
        issue
        for issue in issues
        if issue.get("state", "open") == "open" and is_optimization_issue(issue)
    ]


def has_milestone_issue(issues: list[dict], count: int) -> bool:
    marker = milestone_marker(count)
    return any(
        "pull_request" not in issue and marker in (issue.get("body") or "")
        for issue in issues
    )


def count_releases_since_baseline(
    releases: list[dict], baseline_tag: str = BASELINE_TAG
) -> tuple[int, list[dict]]:
    published = [
        rel
        for rel in releases
        if not rel.get("draft", False) and not rel.get("prerelease", False)
    ]

    baseline = next(
        (rel for rel in published if rel.get("tag_name") == baseline_tag),
        None,
    )
    baseline_dt = parse_iso_timestamp(baseline.get("published_at")) if baseline else None

    if baseline_dt is not None:
        newer: list[tuple[datetime, dict]] = []
        for rel in published:
            if rel.get("tag_name") == baseline_tag:
                continue
            rel_dt = parse_iso_timestamp(rel.get("published_at"))
            if rel_dt is not None and rel_dt > baseline_dt:
                newer.append((rel_dt, rel))
        newer.sort(key=lambda pair: pair[0])
        ordered = [rel for _, rel in newer]
        return len(ordered), ordered

    # Safe semver fallback if the baseline release is absent or lacks published_at.
    baseline_ver = parse_semver(baseline_tag)
    if baseline_ver is None:
        return 0, []
    newer_ver: list[tuple[tuple[int, int, int], dict]] = []
    for rel in published:
        rel_ver = parse_semver(rel.get("tag_name"))
        if rel_ver is not None and rel_ver > baseline_ver:
            newer_ver.append((rel_ver, rel))
    newer_ver.sort(key=lambda pair: pair[0])
    ordered = [rel for _, rel in newer_ver]
    return len(ordered), ordered


def build_issue_title(count: int, latest_tag: str | None = None) -> str:
    suffix = f" ({latest_tag})" if latest_tag else ""
    return f"{TITLE_PREFIX} Whole-project optimization pass — release #{count} since {BASELINE_TAG}{suffix}"


def build_issue_body(count: int, latest_tag: str | None = None) -> str:
    trigger_line = (
        f"Triggered automatically after **{count} published releases** since `{BASELINE_TAG}`"
        + (f" (latest: `{latest_tag}`)." if latest_tag else ".")
    )
    return "\n".join(
        [
            MARKER,
            milestone_marker(count),
            "",
            "> **Release gate active:** New `v*` tag releases are blocked by `optimization-gate` in `.github/workflows/build.yml` until this issue is closed.",
            "",
            trigger_line,
            "",
            "## Whole-Project Optimization Pass Checklist",
            "",
            "### Go Backend & SQLite",
            "- [ ] Audit SQLite queries, indexes, WAL checkpointing, and transaction boundaries for hot paths",
            "- [ ] Profile Go CPU and memory allocations (`pprof`) on representative vaults and documents",
            "- [ ] Review background goroutines, timers, and file watchers for unnecessary wakeups or leaks",
            "",
            "### Frontend (Svelte 5 & Electron/Chromium)",
            "- [ ] Audit Svelte 5 reactive state (`$state`, `$derived`, `$effect`) for redundant re-renders",
            "- [ ] Check Electron/Chromium rendering, layout/reflow, scrolling, and large-document editor performance",
            "- [ ] Inspect Vite bundle size, chunk splitting, and unused dependencies",
            "",
            "### AI Runtime, MCP & Plugins",
            "- [ ] Measure AI chat streaming throughput, prompt assembly overhead, and token/context footprint",
            "- [ ] Review MCP Tool Search overhead and sub-agent / plugin IPC latency",
            "",
            "### Startup, Footprint & Build/Test Speed",
            "- [ ] Measure cold/warm app startup time and binary/bundle footprint across platforms",
            "- [ ] Review cross-platform CI build and test runtimes for regressions or bottlenecks",
            "",
            "### Verification & Evidence",
            "- [ ] Record before/after benchmarks or profiling evidence in this issue",
            "- [ ] Confirm regression tests and headless UI checks pass before closing",
            "",
        ]
    )


def _run_gh(args: list[str]) -> str:
    proc = subprocess.run(
        ["gh", *args],
        check=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    return proc.stdout


def gh_api_paginated(
    endpoint: str, runner: Callable[[list[str]], str] = _run_gh
) -> list[dict]:
    raw = runner(["api", "--paginate", "--slurp", endpoint])
    return parse_paginated_json(raw)


def run_gate(
    repo: str,
    runner: Callable[[list[str]], str] = _run_gh,
    out=None,
    err=None,
) -> int:
    out = sys.stdout if out is None else out
    err = sys.stderr if err is None else err
    endpoint = f"repos/{repo}/issues?state=open&labels={LABEL}&per_page=100"
    issues = gh_api_paginated(endpoint, runner=runner)
    blocking = filter_open_optimization_issues(issues)
    if blocking:
        print(
            "Release blocked: open optimization pass issue(s) must be closed before publishing a new release:",
            file=err,
        )
        for issue in blocking:
            number = issue.get("number", "?")
            title = issue.get("title", "")
            url = issue.get("html_url", "")
            print(f"  - #{number} {title} ({url})", file=err)
        return 1

    print(
        f"Optimization gate passed: no open optimization pass issues in {repo}.",
        file=out,
    )
    return 0


def run_check_and_open(
    repo: str,
    runner: Callable[[list[str]], str] = _run_gh,
    out=None,
) -> int:
    out = sys.stdout if out is None else out
    releases = gh_api_paginated(f"repos/{repo}/releases?per_page=100", runner=runner)
    count, newer = count_releases_since_baseline(releases, baseline_tag=BASELINE_TAG)
    milestone = (count // CADENCE) * CADENCE

    if milestone < CADENCE:
        print(
            f"{count} release(s) since {BASELINE_TAG}; next optimization pass after release #{CADENCE}.",
            file=out,
        )
        return 0

    issues = gh_api_paginated(
        f"repos/{repo}/issues?state=all&labels={LABEL}&per_page=100",
        runner=runner,
    )

    if has_milestone_issue(issues, milestone):
        print(
            f"Optimization pass issue for milestone #{milestone} already exists; skipping.",
            file=out,
        )
        return 0

    open_opt = filter_open_optimization_issues(issues)
    if open_opt:
        nums = ", ".join(f"#{issue.get('number', '?')}" for issue in open_opt)
        print(
            f"An optimization pass issue is already open ({nums}); skipping creation.",
            file=out,
        )
        return 0

    latest_tag = newer[-1].get("tag_name") if newer else None
    title = build_issue_title(milestone, latest_tag=latest_tag)
    body = build_issue_body(milestone, latest_tag=latest_tag)
    created = runner(
        [
            "issue",
            "create",
            "--repo",
            repo,
            "--label",
            LABEL,
            "--title",
            title,
            "--body",
            body,
        ]
    ).strip()
    print(
        f"Created optimization pass issue for milestone #{milestone} (at release #{count}): {created}",
        file=out,
    )
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="Optimization cadence tracker and release gate."
    )
    parser.add_argument(
        "command",
        choices=["gate", "check-and-open"],
        help="Subcommand to execute.",
    )
    parser.add_argument(
        "--repo",
        default=os.environ.get("GITHUB_REPOSITORY", ""),
        help="GitHub repository in owner/name format (defaults to GITHUB_REPOSITORY).",
    )
    args = parser.parse_args(argv)

    if not args.repo:
        print("Error: GITHUB_REPOSITORY or --repo is required.", file=sys.stderr)
        return 2

    if args.command == "gate":
        return run_gate(args.repo)
    return run_check_and_open(args.repo)


if __name__ == "__main__":
    raise SystemExit(main())
