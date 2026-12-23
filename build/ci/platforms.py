"""Select Go test runners for the Build workflow."""
import json
import os
import re
import subprocess

RUNNERS = {
    "Linux amd64": "ubuntu-24.04",
    "Linux arm64": "ubuntu-24.04-arm",
    "Windows amd64": "windows-latest",
}

NIGHTLY_RUNNERS = {
    "Linux amd64": "ubuntu-24.04",
    "Linux arm64": "ubuntu-24.04-arm",
    "macOS arm64": "macos-15",
    "Windows amd64": "windows-latest",
}


def is_main_push(event_name, ref):
    return event_name == "push" and ref == "refs/heads/main"


def matrix(paths=None, *, event_name=None, ref=None):
    # Nightly scheduled runs include macOS arm64 so it never blocks PRs, main
    # pushes, or v* tag releases when hosted macOS runner capacity is tight.
    # macOS Go tests run locally before pushing (see AGENTS.md / docs/DELIVERY.md).
    if event_name == "schedule":
        return {"include": [{"name": name, "runner": runner}
                            for name, runner in NIGHTLY_RUNNERS.items()]}
    if is_main_push(event_name, ref):
        paths = None
    selected = {"Linux amd64"} if paths is not None else set(RUNNERS)
    for path in paths or ():
        if path == "build/ci/linux-packages.txt":
            selected.add("Linux arm64")
            continue
        if path.startswith((".github/workflows/", "build/ci/")):
            selected.update(RUNNERS)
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


def select_matrix(env=None, get_changed_paths=changed_paths):
    env = os.environ if env is None else env
    event_name = env.get("GITHUB_EVENT_NAME")
    ref = env.get("GITHUB_REF")
    if event_name == "schedule" or is_main_push(event_name, ref):
        return matrix(None, event_name=event_name, ref=ref)
    return matrix(get_changed_paths(), event_name=event_name, ref=ref)


if __name__ == "__main__":
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        print("matrix=" + json.dumps(select_matrix()), file=output)
