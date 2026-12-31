# Delivery, Packaging, Self-Update, Versioning, and CI Guide

Rules for headless verification, wave coordination, macOS packaging, self-update, versioning, CI, and Git hygiene.

## Headless verification policy

- Never launch visible macOS GUI windows, native WebKit smoke-test apps, Finder windows, or `open` during automated tests or verification. Keep all checks strictly headless.
- UI changes must follow the mandatory headless screenshot rule in [docs/UI.md](UI.md).

## Wave ownership, contracts, and watchdogs

- Lead owns contracts and integration: assign disjoint Go/frontend paths to parallel delegates, assign shared build/binding/contract files explicitly, and include credential isolation, push rules, and no-AI-attribution in every handoff.
- Track async waves with a scheduled T3 watchdog (renew while active; retire once verified). Verify integration before advancing.
- Keep core free of per-plugin special cases (`replacesCoreSlot`, host-mounted view table for `html-design`, `html:css` priority bands). Update `packages/plugin-types/index.d.ts`, `internal/plugins/author.go` (`APIReference`), `plugin-builder` skill, plugin docs, and `frontend/src/lib/plugins/types.ts` together.

## Post-wave verification checks

Run after each delegate wave (keep Phase 0 to setup/planning):
- `go test ./...` (headless)
- Frontend: `npm run check` (0 errors, 0 warnings), `npm test`, `npm run build`
- `make package-macos` and `codesign --verify --strict release/Edzet.app`
- `cmp -s AGENTS.md GEMINI.md`

## macOS packaging

- Local builds: `make build` (default `make`) from repo root regenerates bindings, builds frontend/Go, runs `build/macos/package.sh --app-only`, and publishes signed, verified `release/Edzet.app` (leave running instances alone).
- Disk image: `make package-macos` (`make build` leaves existing DMGs untouched).
- Release upload: `make release-macos` builds, signs, packages `.zip` and `.dmg`, merges `SHA256SUMS.txt`, and uploads macOS assets to the GitHub release.
- Packaging smoke test (first build, replacement, DMG, failure preservation): `sh build/macos/test-build.sh`.
- Stage arm64, lint `Info.plist`, ad-hoc sign, pass `codesign --verify --strict` before publishing, and preserve the last valid app on failure.

## Self-update (`internal/updater`)

- Official `fauzaanu/edzet` GitHub releases only: anonymous HTTPS (redirects included), no configurable repo/token.
- Verify SHA-256 (`SHA256SUMS.txt` / release digest), safe unpack (traversal/symlink/size checks), and on macOS bundle ID `com.edzet.app`, release version match, and `codesign --verify --strict`.
- Atomic swap beside installed app with rollback on failure. Never replace dev/unpackaged builds or touch vaults, SQLite, or app data. Restart only on user click (tests never relaunch).
- Quiet check after start while `autoCheckUpdates` (default on) is set; no offline popups. MCP update tools remain read-only (`edzet_get_update_status`, `edzet_check_updates`).

## Versioning and releases

- `internal/version/VERSION` is the sole version source; never hardcode versions.
- Bump: edit `internal/version/VERSION`, mirror in `frontend/package.json`, `frontend/package-lock.json`, `build/macos/Info.plist`, add a `CHANGELOG.md` entry (noting schema upgrades), and run `go test ./internal/version`.
- Tag releases only when asked, on a green `main` CI commit.

## CI, Git hooks, and commit rules

- Commit locally; push only when asked; never use `--no-verify`.
- **Never credit an AI in commits** (no `Co-Authored-By` or "Generated with"). Run `make hooks` once per clone (`core.hooksPath = .githooks`); pre-push rejects AI attribution and private files (`FACTORY.md`, `agentdocs/_*` at any depth).
- Use GitHub Actions for CI rather than running full CI locally before push.
- GitHub Actions runs Windows CI and releases only (no hosted macOS runners; Linux is community self-built via `build/linux/`). macOS Go tests, local builds (`make build`), and macOS release uploads (`make release-macos`) run locally on macOS.
- Pushes/PRs/tags run lint, frontend check/test/build, and Windows amd64 Go tests selected by `build/ci/platforms.py`. Android- and design-only diffs skip the Go test matrix.
- Nightly (`schedule`) runs lint + Windows amd64 Go tests in its own concurrency group. `.github/workflows/stress.yml` runs timing-sensitive packages 10× nightly on Windows.
- Manual builds and `v*` tags package Windows amd64/arm64 Electron bundles (`.zip` and NSIS `-setup.exe`); `v*` tags publish those Windows assets + `SHA256SUMS.txt`, and `make release-macos` builds, signs, and uploads the Apple Silicon `.zip`, `.dmg`, and merged `SHA256SUMS.txt` locally. Linux packaging scripts stay in `build/linux/` (`make package-linux`) for open-source self-builders.
- Put job commands in `build/ci/jobs.sh` (`.github/workflows/build.yml` = runner setup/triggers). Pushes/PRs filter on `paths:` (`cmd/`, `internal/`, `frontend/`, `electron/`, `android/`, `design/`, `elyx.json`, `elyx.collections.json`, `packages/`, `build/`, `go.mod`, `go.sum`, `Makefile`, `CHANGELOG.md`, `AGENTS.md`, `GEMINI.md`, `.githooks/`, workflows) — add new build/test inputs outside those paths to both lists.
