import unittest

from platforms import RUNNERS, matrix, select_matrix


class PlatformSelection(unittest.TestCase):
    def test_paths(self):
        linux = "Linux amd64"
        arm = "Linux arm64"
        mac = "macOS arm64"
        win = "Windows amd64"
        cases = [
            (["frontend/src/App.svelte", "internal/app/app.go"], {linux}),
            (["internal/browser/cef/bridge_darwin.m"], {linux, mac}),
            (["build/macos/package.sh"], {linux, mac}),
            (["internal/browser/cef/cdp_windows_test.go"], {linux, win}),
            (["build/ci/linux-packages.txt"], {linux, arm}),
            (["internal/app/owner_unix.go"], {linux, arm, mac}),
            (["build/windows/installer.nsi", "cmd/edzet/desktop_linux.go"], {linux, arm, win}),
            ([".github/workflows/build.yml"], set(RUNNERS)),
            (["build/ci/jobs.sh"], set(RUNNERS)),
            (None, set(RUNNERS)),
        ]
        for paths, expected in cases:
            with self.subTest(paths=paths):
                self.assertEqual({job["name"] for job in matrix(paths)["include"]}, expected)

    def test_main_push_always_runs_all_runners(self):
        # Even for generic or frontend-only changes, pushes to main run every OS.
        result = matrix(
            ["frontend/src/App.svelte"],
            event_name="push",
            ref="refs/heads/main",
        )
        self.assertEqual({job["name"] for job in result["include"]}, set(RUNNERS))

    def test_select_matrix_env_rules(self):
        linux = "Linux amd64"
        win = "Windows amd64"
        mac = "macOS arm64"

        def fail_if_called():
            raise AssertionError("changed_paths should not be called on main pushes")

        # Main push selects all 4 runners without needing a git diff.
        main_res = select_matrix(
            env={"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main"},
            get_changed_paths=fail_if_called,
        )
        self.assertEqual({job["name"] for job in main_res["include"]}, set(RUNNERS))

        # Pull requests keep fast path-based selection.
        pr_generic = select_matrix(
            env={"GITHUB_EVENT_NAME": "pull_request", "GITHUB_REF": "refs/pull/42/merge"},
            get_changed_paths=lambda: ["internal/app/app.go"],
        )
        self.assertEqual({job["name"] for job in pr_generic["include"]}, {linux})

        pr_win_mac = select_matrix(
            env={"GITHUB_EVENT_NAME": "pull_request", "GITHUB_REF": "refs/pull/42/merge"},
            get_changed_paths=lambda: ["internal/export/pdf_darwin.go", "build/windows/package.sh"],
        )
        self.assertEqual({job["name"] for job in pr_win_mac["include"]}, {linux, mac, win})

        # Pushes to non-main branches still use path selection when paths are known.
        feature_push = select_matrix(
            env={"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/feat/test"},
            get_changed_paths=lambda: ["internal/app/app.go"],
        )
        self.assertEqual({job["name"] for job in feature_push["include"]}, {linux})

        # Tag pushes, scheduled runs, and manual dispatches (None paths) select all runners.
        for env in (
            {"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/tags/v0.4.43"},
            {"GITHUB_EVENT_NAME": "schedule", "GITHUB_REF": "refs/heads/main"},
            {"GITHUB_EVENT_NAME": "workflow_dispatch", "GITHUB_REF": "refs/heads/main"},
        ):
            with self.subTest(env=env):
                res = select_matrix(env=env, get_changed_paths=lambda: None)
                self.assertEqual({job["name"] for job in res["include"]}, set(RUNNERS))


if __name__ == "__main__":
    unittest.main()
