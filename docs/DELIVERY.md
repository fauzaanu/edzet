# Delivery, Packaging, Self-Update, Versioning, and CI Guide

Rules for headless verification, wave coordination, macOS packaging, self-update, versioning, CI, and Git hygiene.

## Headless verification & wave coordination

- Never launch visible macOS GUI windows, native WebKit smoke-test apps, Finder windows, or `open` during automated tests/verification. UI changes must follow the headless screenshot rule in [docs/UI.md](UI.md).
- Lead owns contracts and integration: assign disjoint Go/frontend paths to parallel delegates, assign shared build/binding/contract files explicitly, include credential isolation, push rules, and no-AI-attribution in every handoff, and track async waves with a T3 watchdog (renew while active; cancel when done).
- Keep core free of per-plugin special cases (`replacesCoreSlot`, host-mounted view table for `html-design`, `html:css` priority bands). Update `packages/plugin-types/index.d.ts`, `internal/plugins/author.go` (`APIReference`), `plugin-builder` skill, plugin docs, and `frontend/src/lib/plugins/types.ts` together.
- **Post-wave checks:** `go test ./...` (headless), `npm run check --prefix frontend` (0 errors/0 warnings), `npm test --prefix frontend`, `npm run build --prefix frontend`, `make package-macos`, `codesign --verify --strict release/Edzet.app`, `cmp -s AGENTS.md GEMINI.md`.

## macOS packaging

- `make build` (default `make`): regenerates bindings, builds frontend/Go, runs `build/macos/package.sh --app-only`, and publishes signed, verified `release/Edzet.app` (leaves running instances and existing DMGs alone).
- `make package-macos`: builds disk image (`.dmg`). `make release-macos`: builds, signs, packages `.zip`/`.dmg`, merges `SHA256SUMS.txt`, and uploads macOS release assets.
- `sh build/macos/test-build.sh`: packaging smoke test (first build, replacement, DMG, failure preservation). Stage arm64, lint `Info.plist`, ad-hoc sign, pass `codesign --verify --strict`, and preserve last valid app on failure.

## Windows local build & packaging

- Native PowerShell local build (Windows PowerShell 5.1+ / `pwsh`, zero Bash/WSL/Cygwin/NSIS/CGO dependencies): `powershell -ExecutionPolicy Bypass -File build/windows/build.ps1` (or `npm run build:win --prefix electron`).
- Output layout mirrors `build/windows/package.sh` at `release\Edzet-windows-<arch>\` (`Edzet.exe` PE-stamped/verified with `build/windows/patch-pe.mjs`, `resources\app\` staged via the shared `build/windows/stage-app.mjs`, `resources\bin\edzet-core.exe` built with `CGO_ENABLED=0`, `Edzet.ico`, `README.txt`).
- Reuses `electron\node_modules\electron\dist` when version & PE32+ arch match `electron/package-lock.json` (falling back to SHA-256-verified official Electron zip download). Fast flags: `-SkipFrontend`, `-SkipGo`, `-PrebuiltCore <path>`, `-CleanDeps`, `-Test`, `-Zip`, `-Arch amd64|arm64`, `-Run` (isolated `%TEMP%\edzet-local-dev` profile via `EDZET_DATA_DIR`, `EDZET_USER_DATA`, `EDZET_VAULT_DIR`), and `-CleanProfile`. Fails cleanly if `release\Edzet-windows-<arch>\Edzet.exe` is locked by a running local test window.

## Self-update (`internal/updater`)

- Official `fauzaanu/edzet` GitHub releases only: anonymous HTTPS (redirects allowed), no configurable repo/token.
- Verify SHA-256 (`SHA256SUMS.txt` / release digest), safe unpack (traversal/symlink/size checks), and on macOS bundle ID `com.edzet.app`, version match, and `codesign --verify --strict`.
- Atomic swap with rollback on failure. Never replace dev/unpackaged builds or touch vaults, SQLite, or app data. Restart only on user click (tests never relaunch). Quiet check while `autoCheckUpdates` (default on) is set; no offline popups. MCP update tools (`edzet_get_update_status`, `edzet_check_updates`) stay read-only.

## Versioning, CI, Git hooks, and commit rules

- `internal/version/VERSION` is the sole version source (never hardcode). Bump by updating `internal/version/VERSION`, `frontend/package.json`, `frontend/package-lock.json`, `build/macos/Info.plist`, and `CHANGELOG.md` (noting schema upgrades), then run `go test ./internal/version`. Tag releases only when asked on green `main` CI.
- Commit locally; push only when asked; never `--no-verify`; **never include AI attribution** (`Co-Authored-By` or "Generated with"). Run `make hooks` once per clone (`core.hooksPath = .githooks`; pre-push rejects AI attribution, `FACTORY.md`, and `agentdocs/_*` at any depth).
- GitHub Actions runs Windows CI and releases only (no hosted macOS runners; Linux is self-built via `build/linux/` / `make package-linux`). macOS Go tests, `make build`, and `make release-macos` run locally on macOS.
- Pushes/PRs/tags run lint, frontend check/test/build, and Windows amd64 Go tests selected by `build/ci/platforms.py` (Android/design-only diffs skip Go). Nightly runs lint + Windows amd64 Go tests; `.github/workflows/stress.yml` runs timing-sensitive packages 10× nightly on Windows.
- Manual builds and `v*` tags package Windows amd64/arm64 Electron bundles (`.zip`, NSIS `-setup.exe`) + `SHA256SUMS.txt`. Put job commands in `build/ci/jobs.sh` (`.github/workflows/build.yml` = runner setup/triggers). Add new build/test inputs outside `paths:` (`cmd/`, `internal/`, `frontend/`, `electron/`, `android/`, `design/`, `elyx.json`, `elyx.collections.json`, `packages/`, `build/`, `go.mod`, `go.sum`, `Makefile`, `CHANGELOG.md`, `AGENTS.md`, `GEMINI.md`, `.githooks/`, workflows) to both push and PR lists.
