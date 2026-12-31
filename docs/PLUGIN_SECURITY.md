# Edzet Plugin Security

Trust model, Go-enforced controls, and explicit limitations of Edzet Plugins 3.0.

## 1. Trust model: trust on enable

Plugins run as ES modules in the Edzet webview from `/edzet-plugins/<id>/` and are trusted once enabled (Obsidian model):
- Third-party (GitHub), local-folder, vault-local (`<vaultRoot>/.edzet/plugins/`), and AI-built plugins start **disabled**.
- Enabling shows `PluginTrustModal.svelte` (outbound network, open-vault access, storage, isolated SQLite, language-specific script execution, blocked APIs, permissions, files).
- `isolation: "sandbox"` is **retired** (ignored with deprecation warning).
- JS permission checks are disclosure and defense in depth; hostile-JS boundaries are enforced in **Go**.

## 2. Values Edzet does not breach

| # | Invariant | Enforcement |
| --- | --- | --- |
| 1 | **Files lists core + declared `fileFormats` only.** | Go validates suffixes and exclusive editor bindings; `documentKinds` stay Markdown subtypes; private artifacts live in `api.data`. |
| 2 | **Wails Core Capability Gate.** | `internal/desktop/capability.go`: per-process token injected once per window before plugin fetch, held in module closure (`frontend/src/lib/core/capability.ts`), never on `window`, `localStorage`, or `activate(api)`. |
| 3 | **Safe Mode.** | `internal/plugins/crashguard.go`: pauses third-party plugins after 2 unhealthy starts or on demand; instant per-plugin off toggle. |
| 4 | **Outbound-only, rate-limited `api.net`.** | `internal/plugins/net.go`: Go-relayed HTTP/SSE/WS with per-plugin token bucket, concurrency, size, timeout, and redirect caps; blocks Edzet loopback ports (incl. MCP) and unsafe dial targets; no inbound listeners. |
| 5 | **OS Keychain `api.secrets`.** | `internal/plugins/secrets*.go`: macOS Keychain, Windows Credential Manager, Linux keyring; per-plugin; redacted from logs/toasts/errors/AI tool results; deleted on uninstall. |
| 6 | **`os.Root`-confined `api.data`.** | `internal/plugins/data.go`: `<appData>/plugins-data/<pluginId>/` (4 GiB) & `<vaultRoot>/.edzet/plugins/<pluginId>/` (512 MiB), 10,000 entries, 16 levels; `os.Root` blocks symlinks, `..`, host paths; session-isolated. |
| 7 | **PKCE `api.oauth`.** | `internal/plugins/oauth.go`: OAuth 2.0 PKCE S256 in system browser; Go owns single-request loopback listener & `edzet://oauth/<pluginId>` callback; `https:` auth endpoints only; rate-limited launch. |
| 8 | **Read-only `api.index`, isolated `api.db`.** | Go serves index without core SQL access. Plugin DBs are isolated; doc edits go through domain services (WAL, revisions, conflict checks). |
| 9 | **Tracked `api.jobs`.** | `frontend/src/lib/plugins/jobs.ts`: >= 5 s interval, 8 schedules, 3 concurrent, 30 min max; stopped on unload. |
| 10 | **Additive UI with clean teardown.** | Tabs sit after Docs/Slides/Sheets; `data-edzet-core-chrome` blocks restyling; writes fail under AI lock; suggesters/keymaps avoid IME & core chords; unload strips UI, styles, hooks, listeners, jobs. |
| 11 | **No shell or auto-AI API.** | Native Python/R require separate trust (section 6). `StartChat`, `StartInline`, plugin lifecycle, and core settings sit behind the Core Capability Gate. |

## 3. Controls

1. **Sessions (`internal/plugins/session.go`):** Enable issues a random token bound to plugin ID, permissions, and active vault. Every plugin-facing Go endpoint validates the token and re-checks grants; disable/reload/uninstall revokes it and cancels in-flight requests, downloads, and sockets.
2. **Permissions (`internal/plugins/manifest.go`, `frontend/src/lib/plugins/permissions.ts`):** 18 declared capabilities (see `docs/PLUGINS.md`); unknown names fail load; Go re-checks DB, runtime, storage, network, and vault access.
3. **Liveness:** Unloaded APIs throw on every call; during `deactivate()`, only `storage` and `settings` work.
4. **Downloads:** `downloadToData` streams to a temp file inside `os.Root`, verifies optional SHA-256, and renames atomically (failures leave nothing).
5. **Assets (`internal/plugins/assets.go`, `author.go`):** Served via `os.Root` (no symlinks, traversal, hidden files; extension allow-list) with `X-Content-Type-Options: nosniff` and `Cache-Control: no-store`.
6. **Double HTML sanitization:** Frontend `sanitizePluginHTML` (`frontend/src/lib/plugins/sanitize.ts`) sanitizes block processors/renderers and `markdown:afterRender`; Go `export.SanitizeHTML` (`internal/export/sanitize.go`) re-sanitizes exported HTML and `html:head`.
7. **CSS:** `injectCSS` strips `@import`, script URLs, and expressions, supports `@scope`, and drops rules targeting core chrome.
8. **CSP (`frontend/index.html`):** `connect-src` allows `https:`/`wss:`; `script-src` allows `'wasm-unsafe-eval'` (no remote scripts); `worker-src` `'self'` & `blob:`; `frame-src` blocks external embeds; `object-src 'none'`.
9. **Headless WASM (`internal/plugins/wasm_runner.go`):** Memory/time caps and Edzet-only host imports (no FS, net, or process access).
10. **MCP tools:** Enforce the same plugin confinement (no host paths or cross-plugin data).
11. **AI providers (`internal/plugins/providers.go`, `internal/ai/plugin_provider.go`):** Run only for user-started turns (or status/models/quota). Go enforces tool grants (read-only for inline), stops silent runs, bounds output, redacts secrets, drops providers on disable/Safe Mode, and reserves `openrouter`.
12. **OpenRouter & OpenRouter Voice keys:** Legacy `<appData>/openrouter.key` migrates on startup into `openrouter`'s Keychain (private regular file only; deleted after read-back match). `openrouter-voice` uses a separate Keychain key. Both require `https:`, `followRedirects: false`, error redaction, and global-only base URLs so vaults cannot redirect keys or audio.
13. **Voice providers (`frontend/src/lib/plugins/voiceBridge.ts`, `frontend/src/lib/voice/`):** Host owns `MediaStream`/`AudioContext`. Providers receive mic audio only during active user dictation (no background listening); tracks stop synchronously in `finally` on stop, `Esc`, silence, 5-min ceiling, unload, disable/reload, or Safe Mode. Remote STT makes zero startup calls and uses `api.net` only while dictating; local WASM verifies SHA-256 models in `api.data`. Transcripts enter Chat composer only (never auto-submit).

### Standalone file boundaries

`internal/plugins/file_formats.go` binds each declared format to a live session (`ui:chrome` + `workspace:read`); registration claims all extensions together. Disabled editors may appear in Files metadata with zero content access. `internal/desktop/plugin_files.go` verifies core capability, session, and format ownership on every call (`workspace:write` required for create/save/rename/move/delete); vault switches revoke format sessions.

`internal/app/plugin_files.go` serializes access with vault switches. `internal/vault/plugin_files.go` uses active `os.Root` and checks every path component: only regular files in vault root or a visible direct folder qualify (rejecting absolute paths, traversal, symlinks, hard links, child vaults, hidden files, `assets/`, Edzet internals, DB suffixes, and core formats). Cap: 16 MiB before base64; text writes require valid UTF-8. Saves sync a sibling temp file, verify expected SHA-256 revision against disk, and rename atomically; creates never overwrite; unload retains unsaved bytes in memory; plugin cleanup never deletes vault files.

## 4. What the controls do not cover

| Area | Limitation |
| --- | --- |
| Shared webview | Enabled plugins share Edzet's JS realm and DOM outside the Core Capability Gate and Go session checks. |
| Webview networking | CSP allows direct `https:`/`wss:` requests; `api.net` rate limits apply only to `api.net`. |
| Logical edits | `editor:write` / `workspace:write` can make unwanted vault edits (SQLite integrity & revisions remain intact). |
| AI / Voice providers | Receive run prompts/docs/attachments/tool reads (AI) or active dictation audio (Voice); enable trusted providers only. |
| Model steering | Document text written by a plugin can influence later AI runs reading it. |
| `@scope` | Requires WebKit >= 17.4; older webviews ignore scoped styles. |

## 5. Storage and SQLite

Registry/settings live in `<appData>/plugins.json`, vault overrides in `<vaultRoot>/.edzet/plugins-state.json`, secrets in OS storage, doc metadata in `meta.<id>` frontmatter. Core `edzet.db` is never exposed to plugins.

`database` grants <= 4 named SQLite files/plugin/scope: `<appData>/plugins-data/<id>/db/<name>.sqlite` (512 MiB each) and `<vaultRoot>/.edzet/plugins/<id>/db/<name>.sqlite` (128 MiB each, requires open vault). Top-level `db/` is excluded from `api.data`. Host validates slugs, walks real dirs via `os.Root`, rejects links and non-regular DB/journal files, and builds the SQLite URI itself.

Connections enforce WAL, 5 s busy timeout, foreign keys, untrusted schemas, file-size & page-count ceilings, single-statement lexing with positional params, and SQLite authorizer blocking ATTACH/DETACH, extensions, unsafe pragmas, virtual tables, manual tx control, and VACUUM. Allowed read-only pragmas: `table_info`, `table_xinfo`, `table_list`, `index_list`, `index_info`, `index_xinfo`, `foreign_key_list`, `user_version`, `page_count`, `page_size`. Caps: 5 s default / 30 s max timeout, 512 KiB SQL, 10,000 rows / 8 MiB result. Revocation and vault close/switch synchronously close handles. Uninstall deletes secrets, global data, and global DBs; vault data/settings/metadata persist.

## 6. Script execution

Desktop verifies core capability before handing session to Go. `status()` requires any runtime grant and omits install paths; runs require the exact language grant. Updates/linked plugins adding DB or runtime grants require review; vault-supplied enable flags alone cannot grant them (reviewed permissions stay in local registry).

Accepts one inline source string or package-relative file (rejects hidden paths, traversal, links, non-regular files). Caps: 512 KiB source, 4 MiB input+args, 4 MiB output, 3 concurrent runs/plugin, 5 s default / 30 s max timeout; caller and session can cancel.
- **`runtime:go`:** Built-in spreadsheet interpreter with step/recursion limits (no Go binary, imports, OS exec, net, or FS). Headless `go` tools use a short-lived session with the same checks.
- **`runtime:python` / `runtime:r`:** Delegated to workspace runtime manager under `<appData>/runtimes` (`python -I`, `R --vanilla`, temp cwd, stripped env). Plugins cannot install runtimes/packages or pick executables; user approves custom PyPI/CRAN packages explicitly (shared with trusted Sheets scripts).
- **Trust boundary:** Managed environments are NOT an OS sandbox — native Python/R can exercise the user's file, network, and process permissions directly outside `api.db`/`api.data`/`api.net`. Grant only to trusted plugins.
