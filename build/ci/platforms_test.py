import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(__file__))

from platforms import RUNNERS, matrix, select_matrix  # noqa: E402


class PlatformSelection(unittest.TestCase):
    def test_paths(self):
        linux = "Linux amd64"
        arm = "Linux arm64"
        win = "Windows amd64"
        cases = [
            (["frontend/src/App.svelte", "internal/app/app.go"], {linux}),
            (["internal/export/pdf_darwin.go"], {linux}),
            (["build/macos/package.sh"], {linux}),
            (["internal/app/shell_windows_test.go"], {linux, win}),
            (["build/ci/linux-packages.txt"], {linux, arm}),
            (["internal/app/owner_unix.go"], {linux, arm}),
            (["build/windows/installer.nsi", "cmd/edzet/desktop_linux.go"], {linux, arm, win}),
            (["electron/src/main.ts"], set(RUNNERS)),
            ([".github/workflows/build.yml"], set(RUNNERS)),
            (["build/ci/jobs.sh"], set(RUNNERS)),
            (None, set(RUNNERS)),
        ]
        for paths, expected in cases:
            with self.subTest(paths=paths):
                self.assertEqual({job["name"] for job in matrix(paths)["include"]}, expected)

    def test_android_and_design_only_skip_go(self):
        paths = ["android/app/ChatScreen.kt", "android/app/colors.xml", "design/tokens/colors.elyx",
                 "elyx.json", "elyx.collections.json"]
        for event in ["pull_request", "push"]:
            for changed in [[path] for path in paths] + [paths]:
                with self.subTest(event=event, changed=changed):
                    result = select_matrix(
                        {"GITHUB_EVENT_NAME": event, "GITHUB_REF": "refs/heads/main"},
                        lambda: changed,
                    )
                    self.assertEqual(result, {"include": []})
        self.assertEqual(matrix(paths + ["frontend/package.json"]), matrix(["frontend/package.json"]))
        self.assertEqual(matrix(paths, event_name="schedule"), matrix(None))

    def test_main_push_runs_non_macos_runners(self):
        # Pushes to main run Linux amd64/arm64 + Windows amd64 (macOS tests run locally).
        result = matrix(
            ["frontend/src/App.svelte"],
            event_name="push",
            ref="refs/heads/main",
        )
        self.assertEqual({job["name"] for job in result["include"]}, set(RUNNERS))

    def test_macos_never_selected(self):
        self.assertNotIn("macOS arm64", RUNNERS)
        events = (
            ({"GITHUB_EVENT_NAME": "pull_request", "GITHUB_REF": "refs/pull/42/merge"}, ["build/macos/package.sh"]),
            ({"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main"}, None),
            ({"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/tags/v0.6.1"}, None),
            ({"GITHUB_EVENT_NAME": "workflow_dispatch", "GITHUB_REF": "refs/heads/main"}, None),
            ({"GITHUB_EVENT_NAME": "schedule", "GITHUB_REF": "refs/heads/main"}, None),
        )
        for env, paths in events:
            with self.subTest(env=env):
                res = select_matrix(env=env, get_changed_paths=lambda p=paths: p)
                names = {job["name"] for job in res["include"]}
                self.assertNotIn("macOS arm64", names)

    def test_select_matrix_env_rules(self):
        linux = "Linux amd64"
        win = "Windows amd64"

        def fail_if_called():
            raise AssertionError("changed_paths should not be called on schedules")

        # Main push selects Linux amd64/arm64 + Windows amd64 for a mixed change.
        main_res = select_matrix(
            env={"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main"},
            get_changed_paths=lambda: ["android/app/colors.xml", "frontend/package.json"],
        )
        self.assertEqual({job["name"] for job in main_res["include"]}, set(RUNNERS))

        # Nightly schedule selects Linux amd64/arm64 + Windows amd64 (no hosted macOS runners).
        nightly_res = select_matrix(
            env={"GITHUB_EVENT_NAME": "schedule", "GITHUB_REF": "refs/heads/main"},
            get_changed_paths=fail_if_called,
        )
        self.assertEqual({job["name"] for job in nightly_res["include"]}, set(RUNNERS))

        # Pull requests keep fast path-based selection (never blocking on hosted macOS runners).
        pr_generic = select_matrix(
            env={"GITHUB_EVENT_NAME": "pull_request", "GITHUB_REF": "refs/pull/42/merge"},
            get_changed_paths=lambda: ["internal/app/app.go"],
        )
        self.assertEqual({job["name"] for job in pr_generic["include"]}, {linux})

        pr_win_mac = select_matrix(
            env={"GITHUB_EVENT_NAME": "pull_request", "GITHUB_REF": "refs/pull/42/merge"},
            get_changed_paths=lambda: ["internal/export/pdf_darwin.go", "build/windows/package.sh"],
        )
        self.assertEqual({job["name"] for job in pr_win_mac["include"]}, {linux, win})

        # Pushes to non-main branches still use path selection when paths are known.
        feature_push = select_matrix(
            env={"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/feat/test"},
            get_changed_paths=lambda: ["internal/app/app.go"],
        )
        self.assertEqual({job["name"] for job in feature_push["include"]}, {linux})

        # Tag pushes and manual dispatches run Linux amd64/arm64 + Windows amd64 (macOS packaging runs separately).
        for env in (
            {"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/tags/v0.6.1"},
            {"GITHUB_EVENT_NAME": "workflow_dispatch", "GITHUB_REF": "refs/heads/main"},
        ):
            with self.subTest(env=env):
                res = select_matrix(env=env, get_changed_paths=lambda: None)
                self.assertEqual({job["name"] for job in res["include"]}, set(RUNNERS))


if __name__ == "__main__":
    unittest.main()
