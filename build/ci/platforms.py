"""Select Go test runners for the Build workflow."""
import json
import os
import subprocess

RUNNERS = {
    "Windows amd64": "windows-latest",
}


def is_main_push(event_name, ref):
    return event_name == "push" and ref == "refs/heads/main"


def matrix(paths=None, *, event_name=None, ref=None):
    # GitHub Actions runs Windows Go tests only (no hosted macOS runners, and
    # Linux is community self-built via build/linux/). macOS Go tests, local
    # builds, and release uploads run locally on macOS (see AGENTS.md and
    # docs/DELIVERY.md).
    if event_name != "schedule" and paths and all(
        path.startswith(("android/", "design/")) or path in ("elyx.json", "elyx.collections.json")
        for path in paths
    ):
        return {"include": []}
    if event_name == "schedule" or is_main_push(event_name, ref):
        paths = None
    return {"include": [{"name": name, "runner": runner}
                        for name, runner in RUNNERS.items()]}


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
        return os.fsdecode(diff).rstrip("\0").split("\0")
    except subprocess.CalledProcessError:
        print("::warning::Cannot compare revisions. Running all Go tests.")
        return None


def select_matrix(env=None, get_changed_paths=changed_paths):
    env = os.environ if env is None else env
    event_name = env.get("GITHUB_EVENT_NAME")
    ref = env.get("GITHUB_REF")
    if event_name == "schedule":
        return matrix(None, event_name=event_name, ref=ref)
    return matrix(get_changed_paths(), event_name=event_name, ref=ref)


if __name__ == "__main__":
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        selected = select_matrix()
        print("run_go=" + str(bool(selected["include"])).lower(), file=output)
        print("matrix=" + json.dumps(selected), file=output)
