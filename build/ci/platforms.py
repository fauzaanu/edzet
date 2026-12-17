"""Select Go test runners for the Build workflow."""
import json
import os
import re
import subprocess

RUNNERS = {
    "Linux amd64": "ubuntu-24.04",
    "Linux arm64": "ubuntu-24.04-arm",
    "macOS arm64": "macos-15",
    "Windows amd64": "windows-latest",
}


def matrix(paths=None):
    # Missing history, scheduled runs, manual builds and tags use every runner.
    selected = {"Linux amd64"} if paths is not None else set(RUNNERS)
    for path in paths or ():
        if path == "build/ci/linux-packages.txt":
            selected.add("Linux arm64")
            continue
        if path.startswith((".github/workflows/", "build/ci/")):
            selected.update(RUNNERS)
        if re.search(r"(^|[/_.-])(darwin|macos|unix)([/_.-]|$)", path):
            selected.add("macOS arm64")
        if re.search(r"(^|[/_.-])(windows|webview2)([/_.-]|$)", path):
            selected.add("Windows amd64")
        if re.search(r"(^|[/_.-])(linux|arm64|unix)([/_.-]|$)", path):
            selected.add("Linux arm64")
    return {"include": [{"name": name, "runner": runner}
                        for name, runner in RUNNERS.items() if name in selected]}


def changed_paths():
    base = os.environ.get("BASE_SHA")
    if not base or not base.strip("0"):
        return None
    # PR checkout is the synthetic merge. A multi-commit push may need its
    # previous tip fetched separately. Include both sides of renames.
    try:
        if subprocess.call(["git", "cat-file", "-e", base]):
            subprocess.run(["git", "fetch", "--quiet", "--no-tags", "--depth=1", "origin", base],
                           check=True)
        diff = subprocess.check_output(
            ["git", "diff", "--no-renames", "--name-only", "-z", base, "HEAD", "--"])
        return os.fsdecode(diff).split("\0")
    except subprocess.CalledProcessError:
        print("::warning::Cannot compare revisions. Running all Go tests.")
        return None


if __name__ == "__main__":
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        print("matrix=" + json.dumps(matrix(changed_paths())), file=output)
