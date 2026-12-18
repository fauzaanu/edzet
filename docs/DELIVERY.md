# Delivery, Packaging, Self-Update, Versioning, and CI Guide

Rules for headless verification, multi-agent wave coordination, macOS packaging, self-update, versioning, CI, and Git hygiene.

## Headless verification policy

- Never launch visible macOS GUI windows, native WebKit smoke-test apps, Finder windows, or `open` commands during automated tests or verification so agents never steal focus or interrupt the user's desktop. Keep all automated verification strictly headless.
- For UI changes, follow the mandatory headless visual screenshot verification rule in [docs/UI.md](UI.md).

## Wave ownership, contracts, and watchdogs

- The lead owns contracts and integration. Assign disjoint Go and frontend paths to parallel delegates and put shared build, binding, and contract files under explicit ownership. Include credential isolation, the push rule, and the no-AI-attribution rule in every handoff.
- The lead coordinates asynchronous waves with a scheduled T3 watchdog for checks that require waiting. The watchdog tracks the wave, delegates, and completion condition. Schedule a follow-up if work is still active and retire the watchdog after the wave is verified. The lead checks integration and records verification before advancing.
- Keep core free of per-plugin special cases: bundled plugins get behaviour through generic contracts (`replacesCoreSlot` for status items, the host-mounted view table for `html-design`, `html:css` priority bands), and `packages/plugin-types/index.d.ts`, `internal/plugins/author.go` `APIReference`, the `plugin-builder` skill, and the plugin docs change together with `frontend/src/lib/plugins/types.ts`.

## Post-wave verification checks

Run the post-wave checks after each delegate wave and inspect the results from all owners before advancing (keep Phase 0 limited to setup and planning):
- `go test ./...` (strictly headless)
- Frontend: `npm run check` (zero errors and warnings), `npm test`, `npm run build`
- `make package-macos`
- `codesign --verify --strict release/Edzet.app`
- `cmp -s AGENTS.md GEMINI.md`

## macOS packaging

- For local macOS builds, run `make build` (also the default for `make`) from the repository root. It regenerates bindings, builds the frontend and Go executable, and runs `build/macos/package.sh --app-only`. A successful build prints the path to the ready-to-launch `release/Edzet.app`. Leave any running instance alone. The next launch from that path uses the new build.
- Use `make package-macos` for the app plus a verified disk image. Local builds leave existing disk images unchanged.
- Run `sh build/macos/test-build.sh` to exercise first publication, replacement, disk image creation and failed-build preservation in a temporary directory.
- Stage the Apple Silicon app, lint `Info.plist`, ad-hoc sign it, strictly verify it with `codesign --verify --strict`, and publish locally to `release/Edzet.app` only after verification. Preserve the last valid app if a packaging attempt fails.

## Self-update (`internal/updater`)

- Update only from the official GitHub releases of `fauzaanu/edzet` (`internal/updater`): anonymous HTTPS to GitHub's release hosts, redirects included, with no configurable repository and no token.
- Install only an asset whose SHA-256 matches the release digest and/or `SHA256SUMS.txt`, unpacked with traversal, link, and size checks; on macOS also require bundle ID `com.edzet.app`, the release's version, and `codesign --verify --strict`.
- Swap atomically beside the installed app and roll back on any failure. Never replace a development or unpackaged build, and never touch vaults, the database, or app data. Restart only when the user clicks; automated tests never relaunch anything.
- Check quietly shortly after start while `autoCheckUpdates` (default on) is set; offline failures show no popup. Keep MCP update tools read-only (`edzet_get_update_status`, `edzet_check_updates`): installing stays with the user.

## Versioning and releases

- `internal/version/VERSION` is the one source of the release version; read it, never hardcode a version.
- To bump: edit `internal/version/VERSION`, mirror it in `frontend/package.json` and its lockfile and `build/macos/Info.plist`, add a `CHANGELOG.md` entry (noting any schema upgrade), and run `go test ./internal/version`.
- Tag releases only when the user asks, and only on a commit whose `main` CI run is green.

## CI, Git hooks, and commit rules

- Review and commit completed work locally. Push to a Git remote only when the user asks, and never with `--no-verify`.
- **Never credit an AI in commits**: no `Co-Authored-By` trailers or "Generated with" lines for Claude, Codex, Gemini, or any other AI tool. The pre-push hook rejects such commits.
- Do not run local CI before pushing: GitHub Actions is the check. Enable the pre-push hook once per clone with `make hooks` (`core.hooksPath` = `.githooks`); it only rejects commits with AI attribution or private local files (`FACTORY.md` and `agentdocs/_*` at any depth).
- Routine main pushes and pull requests run lint, frontend checks/tests/build, and Linux amd64 Go tests. The lint job uses `build/ci/platforms.py` to add Go tests for platform-specific paths. Use platform names in filenames or directories. Unix files add macOS and Linux arm64. Shared CI changes and unavailable comparison history select every runner.
- Nightly Build runs lint and all four Go test targets, with race detection and shuffled order on both Linux architectures. Its concurrency group is separate from pushes.
- Manual Build runs and `v*` tags run all tests and package macOS (arm64), Linux (amd64, arm64), and Windows (amd64, arm64). Only a tag push publishes the packages and `SHA256SUMS.txt` after all checks pass. Use a manual build to verify installer changes before tagging.
- `build/ci/jobs.sh` holds every workflow job's commands, so change CI there and keep `.github/workflows/build.yml` limited to runner setup and triggers.
- Pushes and pull requests run CI only for files in its `paths:` allow-list (`cmd/`, `internal/`, `frontend/`, `packages/`, `build/`, `go.mod`, `go.sum`, `Makefile`, `CHANGELOG.md`, `AGENTS.md`, `GEMINI.md`, `.githooks/`, and the workflows; tag pushes and manual runs always build), so add any new build or test input outside those paths to both lists.
- `.github/workflows/stress.yml` runs the timing-sensitive packages raced ten times each night.
