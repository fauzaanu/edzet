import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(__file__))

from platforms import RUNNERS, matrix, select_matrix  # noqa: E402


class PlatformSelection(unittest.TestCase):
    def test_paths(self):
        win = "Windows amd64"
        cases = [
            (["frontend/src/App.svelte", "internal/app/app.go"], {win}),
            (["internal/export/pdf_darwin.go"], {win}),
            (["build/macos/package.sh"], {win}),
            (["internal/app/shell_windows_test.go"], {win}),
            (["build/ci/linux-packages.txt"], {win}),
            (["internal/app/owner_unix.go"], {win}),
            (["build/windows/installer.nsi", "cmd/edzet/desktop_linux.go"], {win}),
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

    def test_main_push_runs_windows_runner(self):
        # Pushes to main run Windows amd64 (macOS tests run locally; Linux is community self-built).
        result = matrix(
            ["frontend/src/App.svelte"],
            event_name="push",
            ref="refs/heads/main",
        )
        self.assertEqual({job["name"] for job in result["include"]}, set(RUNNERS))

    def test_macos_and_linux_never_selected(self):
        self.assertEqual(RUNNERS, {"Windows amd64": "windows-latest"})
        for forbidden in ("macOS arm64", "Linux amd64", "Linux arm64"):
            self.assertNotIn(forbidden, RUNNERS)
        events = (
            ({"GITHUB_EVENT_NAME": "pull_request", "GITHUB_REF": "refs/pull/42/merge"}, ["build/macos/package.sh"]),
            ({"GITHUB_EVENT_NAME": "pull_request", "GITHUB_REF": "refs/pull/42/merge"}, ["build/linux/package.sh"]),
            ({"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main"}, None),
            ({"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/tags/v0.7.1"}, None),
            ({"GITHUB_EVENT_NAME": "workflow_dispatch", "GITHUB_REF": "refs/heads/main"}, None),
            ({"GITHUB_EVENT_NAME": "schedule", "GITHUB_REF": "refs/heads/main"}, None),
        )
        for env, paths in events:
            with self.subTest(env=env, paths=paths):
                res = select_matrix(env=env, get_changed_paths=lambda p=paths: p)
                names = {job["name"] for job in res["include"]}
                self.assertEqual(names, {"Windows amd64"})

    def test_select_matrix_env_rules(self):
        win = "Windows amd64"

        def fail_if_called():
            raise AssertionError("changed_paths should not be called on schedules")

        # Main push selects Windows amd64 for a mixed change.
        main_res = select_matrix(
            env={"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main"},
            get_changed_paths=lambda: ["android/app/colors.xml", "frontend/package.json"],
        )
        self.assertEqual({job["name"] for job in main_res["include"]}, {win})

        # Nightly schedule selects Windows amd64 (no hosted macOS or Linux Go test runners).
        nightly_res = select_matrix(
            env={"GITHUB_EVENT_NAME": "schedule", "GITHUB_REF": "refs/heads/main"},
            get_changed_paths=fail_if_called,
        )
        self.assertEqual({job["name"] for job in nightly_res["include"]}, {win})

        # Pull requests run Windows amd64 unless Android/design-only.
        pr_generic = select_matrix(
            env={"GITHUB_EVENT_NAME": "pull_request", "GITHUB_REF": "refs/pull/42/merge"},
            get_changed_paths=lambda: ["internal/app/app.go"],
        )
        self.assertEqual({job["name"] for job in pr_generic["include"]}, {win})

        pr_win_mac = select_matrix(
            env={"GITHUB_EVENT_NAME": "pull_request", "GITHUB_REF": "refs/pull/42/merge"},
            get_changed_paths=lambda: ["internal/export/pdf_darwin.go", "build/windows/package.sh"],
        )
        self.assertEqual({job["name"] for job in pr_win_mac["include"]}, {win})

        # Pushes to non-main branches run Windows amd64 for Go/frontend changes.
        feature_push = select_matrix(
            env={"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/feat/test"},
            get_changed_paths=lambda: ["internal/app/app.go"],
        )
        self.assertEqual({job["name"] for job in feature_push["include"]}, {win})

        # Tag pushes and manual dispatches run Windows amd64 (macOS packaging runs locally).
        for env in (
            {"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/tags/v0.7.1"},
            {"GITHUB_EVENT_NAME": "workflow_dispatch", "GITHUB_REF": "refs/heads/main"},
        ):
            with self.subTest(env=env):
                res = select_matrix(env=env, get_changed_paths=lambda: None)
                self.assertEqual({job["name"] for job in res["include"]}, {win})


if __name__ == "__main__":
    unittest.main()
