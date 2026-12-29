"""Unit tests for build/ci/optimization_cadence.py."""
from __future__ import annotations

import io
import json
import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(__file__))

import optimization_cadence as oc  # noqa: E402


def _make_release(
    tag: str,
    published_at: str,
    *,
    draft: bool = False,
    prerelease: bool = False,
) -> dict:
    return {
        "tag_name": tag,
        "published_at": published_at,
        "draft": draft,
        "prerelease": prerelease,
    }


def _make_releases_since_baseline(count: int) -> list[dict]:
    releases = [
        _make_release("v0.4.0", "2026-01-01T00:00:00Z"),
        _make_release("v0.5.0", "2026-02-01T00:00:00Z"),
    ]
    for i in range(1, count + 1):
        releases.append(
            _make_release(f"v0.{5 + i}.0", f"2026-03-{i:02d}T00:00:00Z")
        )
    return releases


class OptimizationCadenceTest(unittest.TestCase):
    def test_count_releases_excludes_baseline_earlier_draft_and_prerelease(self):
        releases = [
            _make_release("v0.3.0", "2026-01-01T00:00:00Z"),
            _make_release("v0.5.0", "2026-02-01T00:00:00Z"),
            _make_release("v0.6.0-rc.1", "2026-02-10T00:00:00Z", prerelease=True),
            _make_release("v0.6.0", "2026-02-15T00:00:00Z"),
            _make_release("v0.7.0", "2026-02-20T00:00:00Z", draft=True),
            _make_release("v0.8.0", "2026-02-25T00:00:00Z"),
        ]
        count, ordered = oc.count_releases_since_baseline(releases)
        self.assertEqual(count, 2)
        self.assertEqual([r["tag_name"] for r in ordered], ["v0.6.0", "v0.8.0"])

    def test_count_releases_semver_fallback_when_baseline_missing(self):
        releases = [
            _make_release("v0.4.9", "2026-01-01T00:00:00Z"),
            _make_release("v0.6.0", "2026-02-15T00:00:00Z"),
            _make_release("v0.7.0", "2026-02-25T00:00:00Z"),
        ]
        count, ordered = oc.count_releases_since_baseline(releases)
        self.assertEqual(count, 2)
        self.assertEqual([r["tag_name"] for r in ordered], ["v0.6.0", "v0.7.0"])

    def test_gate_ignores_unrelated_neon_issues_and_prs(self):
        issues = [
            {
                "number": 118,
                "state": "open",
                "title": "Unrelated neon feature",
                "body": "Just a regular neon issue.",
                "html_url": "https://github.com/org/repo/issues/118",
            },
            {
                "number": 200,
                "state": "open",
                "title": "[Optimization Pass] PR should be ignored",
                "body": oc.MARKER,
                "pull_request": {"url": "https://api.github.com/repos/org/repo/pulls/200"},
                "html_url": "https://github.com/org/repo/pull/200",
            },
        ]

        def runner(args):
            self.assertEqual(args[:3], ["api", "--paginate", "--slurp"])
            return json.dumps([issues])

        out, err = io.StringIO(), io.StringIO()
        code = oc.run_gate("org/repo", runner=runner, out=out, err=err)
        self.assertEqual(code, 0)
        self.assertIn("Optimization gate passed", out.getvalue())
        self.assertEqual(err.getvalue(), "")

    def test_gate_blocks_when_optimization_issue_is_open(self):
        issues = [
            {
                "number": 118,
                "state": "open",
                "title": "Unrelated neon issue",
                "body": "Nothing to do with optimization pass.",
                "html_url": "https://github.com/org/repo/issues/118",
            },
            {
                "number": 250,
                "state": "open",
                "title": "[Optimization Pass] Whole-project optimization pass — release #5 since v0.5.0 (v0.10.0)",
                "body": f"{oc.MARKER}\n{oc.milestone_marker(5)}\nChecklist...",
                "html_url": "https://github.com/org/repo/issues/250",
            },
        ]

        def runner(_args):
            return json.dumps([issues])

        out, err = io.StringIO(), io.StringIO()
        code = oc.run_gate("org/repo", runner=runner, out=out, err=err)
        self.assertEqual(code, 1)
        self.assertIn("#250", err.getvalue())
        self.assertIn("https://github.com/org/repo/issues/250", err.getvalue())
        self.assertNotIn("#118", err.getvalue())

    def test_gate_passes_when_optimization_issue_is_closed(self):
        issues = [
            {
                "number": 250,
                "state": "closed",
                "title": "[Optimization Pass] Whole-project optimization pass",
                "body": oc.MARKER,
                "html_url": "https://github.com/org/repo/issues/250",
            },
        ]

        def runner(_args):
            return json.dumps([issues])

        out, err = io.StringIO(), io.StringIO()
        code = oc.run_gate("org/repo", runner=runner, out=out, err=err)
        self.assertEqual(code, 0)
        self.assertIn("Optimization gate passed", out.getvalue())

    def test_check_and_open_skips_non_multiple_of_five(self):
        calls = []

        def runner(args):
            calls.append(args)
            return json.dumps([_make_releases_since_baseline(4)])

        out = io.StringIO()
        code = oc.run_check_and_open("org/repo", runner=runner, out=out)
        self.assertEqual(code, 0)
        self.assertIn("4 release(s) since v0.5.0; next optimization pass after release #5", out.getvalue())
        self.assertEqual(len(calls), 1)

    def test_check_and_open_creates_issue_on_5th_and_10th_release(self):
        for milestone in (5, 10):
            with self.subTest(milestone=milestone):
                created_calls = []

                def runner(args):
                    if args[0] == "api" and "/releases" in args[-1]:
                        return json.dumps([_make_releases_since_baseline(milestone)])
                    if args[0] == "api" and "/issues" in args[-1]:
                        return json.dumps(
                            [
                                [
                                    {
                                        "number": 118,
                                        "state": "open",
                                        "title": "Unrelated neon issue",
                                        "body": "not an optimization pass",
                                    }
                                ]
                            ]
                        )
                    if args[:2] == ["issue", "create"]:
                        created_calls.append(args)
                        return "https://github.com/org/repo/issues/300\n"
                    raise AssertionError(f"Unexpected gh args: {args}")

                out = io.StringIO()
                code = oc.run_check_and_open("org/repo", runner=runner, out=out)
                self.assertEqual(code, 0)
                self.assertEqual(len(created_calls), 1)
                cmd = created_calls[0]
                self.assertIn("--label", cmd)
                self.assertEqual(cmd[cmd.index("--label") + 1], "neon")
                title = cmd[cmd.index("--title") + 1]
                body = cmd[cmd.index("--body") + 1]
                self.assertTrue(title.startswith(oc.TITLE_PREFIX))
                self.assertIn(oc.MARKER, body)
                self.assertIn(oc.milestone_marker(milestone), body)
                self.assertIn("optimization-gate", body)
                self.assertIn("Frontend (Svelte 5 & Electron/Chromium)", body)

    def test_check_and_open_idempotent_when_milestone_already_exists_even_if_closed(self):
        created_calls = []

        def runner(args):
            if args[0] == "api" and "/releases" in args[-1]:
                return json.dumps([_make_releases_since_baseline(5)])
            if args[0] == "api" and "/issues" in args[-1]:
                return json.dumps(
                    [
                        [
                            {
                                "number": 250,
                                "state": "closed",
                                "title": "[Optimization Pass] release #5",
                                "body": f"{oc.MARKER}\n{oc.milestone_marker(5)}",
                            }
                        ]
                    ]
                )
            if args[:2] == ["issue", "create"]:
                created_calls.append(args)
                return ""
            raise AssertionError(f"Unexpected gh args: {args}")

        out = io.StringIO()
        code = oc.run_check_and_open("org/repo", runner=runner, out=out)
        self.assertEqual(code, 0)
        self.assertEqual(created_calls, [])
        self.assertIn("already exists", out.getvalue())

    def test_check_and_open_skips_when_earlier_optimization_issue_still_open(self):
        created_calls = []

        def runner(args):
            if args[0] == "api" and "/releases" in args[-1]:
                return json.dumps([_make_releases_since_baseline(10)])
            if args[0] == "api" and "/issues" in args[-1]:
                return json.dumps(
                    [
                        [
                            {
                                "number": 250,
                                "state": "open",
                                "title": "[Optimization Pass] release #5",
                                "body": f"{oc.MARKER}\n{oc.milestone_marker(5)}",
                            }
                        ]
                    ]
                )
            if args[:2] == ["issue", "create"]:
                created_calls.append(args)
                return ""
            raise AssertionError(f"Unexpected gh args: {args}")

        out = io.StringIO()
        code = oc.run_check_and_open("org/repo", runner=runner, out=out)
        self.assertEqual(code, 0)
        self.assertEqual(created_calls, [])
        self.assertIn("already open (#250)", out.getvalue())

    def test_check_and_open_recovers_missed_milestone_at_release_6(self):
        created_calls = []

        def runner(args):
            if args[0] == "api" and "/releases" in args[-1]:
                return json.dumps([_make_releases_since_baseline(6)])
            if args[0] == "api" and "/issues" in args[-1]:
                return json.dumps([[]])
            if args[:2] == ["issue", "create"]:
                created_calls.append(args)
                return "https://github.com/org/repo/issues/301\n"
            raise AssertionError(f"Unexpected gh args: {args}")

        out = io.StringIO()
        code = oc.run_check_and_open("org/repo", runner=runner, out=out)
        self.assertEqual(code, 0)
        self.assertEqual(len(created_calls), 1)
        cmd = created_calls[0]
        self.assertEqual(cmd[cmd.index("--label") + 1], "neon")
        title = cmd[cmd.index("--title") + 1]
        body = cmd[cmd.index("--body") + 1]
        self.assertIn("release #5", title)
        self.assertIn(oc.MARKER, body)
        self.assertIn(oc.milestone_marker(5), body)

    def test_check_and_open_noop_at_release_6_when_milestone_5_exists(self):
        for state in ("open", "closed"):
            with self.subTest(state=state):
                created_calls = []

                def runner(args):
                    if args[0] == "api" and "/releases" in args[-1]:
                        return json.dumps([_make_releases_since_baseline(6)])
                    if args[0] == "api" and "/issues" in args[-1]:
                        return json.dumps(
                            [
                                [
                                    {
                                        "number": 250,
                                        "state": state,
                                        "title": "[Optimization Pass] release #5",
                                        "body": f"{oc.MARKER}\n{oc.milestone_marker(5)}",
                                    }
                                ]
                            ]
                        )
                    if args[:2] == ["issue", "create"]:
                        created_calls.append(args)
                        return ""
                    raise AssertionError(f"Unexpected gh args: {args}")

                out = io.StringIO()
                code = oc.run_check_and_open("org/repo", runner=runner, out=out)
                self.assertEqual(code, 0)
                self.assertEqual(created_calls, [])
                self.assertIn("milestone #5 already exists", out.getvalue())


if __name__ == "__main__":
    unittest.main()
