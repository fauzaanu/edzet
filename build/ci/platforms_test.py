import unittest

from platforms import RUNNERS, matrix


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


if __name__ == "__main__":
    unittest.main()
