# Edzet Plugin Security

Trust model, Go-enforced controls, and explicit limitations of Edzet Plugins 3.0.

## 1. Trust model: trust on enable

Edzet follows Obsidian's model: plugins run as ES modules in the Edzet webview from `/edzet-plugins/<id>/` and are trusted once enabled.

- Third-party (GitHub), local-folder, vault-local (`<vaultRoot>/.edzet/plugins/`), and AI-built plugins start **disabled**.
- Enabling shows `PluginTrustModal.svelte` (capabilities: outbound network, open-vault access, plugin storage, isolated SQLite and language-specific script execution, what Edzet blocks; permissions; files).
- `isolation: "sandbox"` is **retired** (ignored with a deprecation warning).

JS API permission checks are disclosure and defence in depth; boundaries against hostile JS are enforced in **Go**.

## 2. Values Edzet does not breach

| # | Invariant | Enforcement |
| --- | --- | --- |
| 1 | **Files lists core formats and explicitly declared plugin formats.** | Go validates suffixes and assigns exclusive editor bindings. `documentKinds` remain Markdown subtypes. Private plugin artifacts live in `api.data`. |
| 2 | **Wails Core Capability Gate.** Bound Go services answer only Edzet's frontend. | `internal/desktop/capability.go`: per-process token injected once per native window before plugin fetch, held in a module closure (`frontend/src/lib/core/capability.ts`), never on `window`, `localStorage`, or `activate(api)`. |
| 3 | **Safe Mode.** Broken plugins cannot lock you out. | `internal/plugins/crashguard.go`: pauses third-party plugins after 2 unhealthy starts or on demand; instant off toggle per plugin. |
| 4 | **Outbound-only, rate-limited `api.net`.** | `internal/plugins/net.go`: Go-relayed HTTP/SSE/WebSocket with per-plugin token bucket, concurrency, size, timeout, and redirect caps; refuses Edzet loopback ports (incl. MCP) and unsafe dial targets; no inbound listeners. |
| 5 | **OS Keychain `api.secrets`.** | `internal/plugins/secrets*.go`: macOS Keychain, Windows Credential Manager, Linux keyring. Per-plugin; redacted from logs, toasts, errors, and AI tool results; deleted on uninstall. |
| 6 | **`os.Root`-confined `api.data`.** | `internal/plugins/data.go`: `<appData>/plugins-data/<pluginId>/` (4 GiB) & `<vaultRoot>/.edzet/plugins/<pluginId>/` (512 MiB), 10,000 entries, 16 levels. `os.Root` blocks symlinks, `..`, host paths; session token isolates plugins. |
| 7 | **PKCE `api.oauth`.** | `internal/plugins/oauth.go`: OAuth 2.0 PKCE S256 in system browser; Go owns single-request loopback listener & `edzet://oauth/<pluginId>` callback; `https:` auth endpoints only; browser launch rate-limited. |
| 8 | **Read-only `api.index`, isolated `api.db`.** | Go serves the index without access to core SQL. Plugin databases are separate and document edits go through domain services (preserving WAL, revisions, conflict checks). |
| 9 | **Tracked `api.jobs`.** | `frontend/src/lib/plugins/jobs.ts`: ≥ 5 s interval, 8 schedules, 3 concurrent, 30 min max; stopped on unload. |
| 10 | **Additive UI with clean teardown.** | Tabs sit after Docs/Slides/Sheets; `data-edzet-core-chrome` blocks restyling; writes fail under AI lock; suggesters/keymaps avoid IME & core chords; unload removes all UI, styles, hooks, listeners, jobs. |
| 11 | **No shell or auto-AI API.** | Native Python and R require separate trust (section 6). `StartChat`, `StartInline`, plugin install/enable/uninstall, and core settings sit behind the Core Capability Gate. |

## 3. Controls

1. **Sessions (`internal/plugins/session.go`):** Enable issues a random token bound to plugin ID, permissions, and active vault. Every plugin-facing Go endpoint validates the token and re-checks permissions; disable/reload/uninstall revokes it and cancels in-flight requests, downloads, and sockets.
2. **Permissions (`internal/plugins/manifest.go`, `frontend/src/lib/plugins/permissions.ts`):** 18 declared capabilities (`editor:read|write`, `workspace:read|write`, `media:read|write`, `ai:tools|hooks|provider`, `voice:provider`, `ui:css|chrome`, `storage`, `network`, `database`, `runtime:go|python|r`). Unknown names fail load. Database, runtime, storage, network and vault access are re-checked in Go.
3. **Liveness:** Unloaded APIs throw on every call; during `deactivate()`, only `storage` and `settings` work.
4. **Downloads:** `downloadToData` streams to a temp file inside the plugin's `os.Root`, verifies optional SHA-256, and renames atomically on match (failures leave nothing).
5. **Assets (`internal/plugins/assets.go`, `author.go`):** Served via `os.Root` (no symlinks, traversal, or hidden files; extension allow-list) with `X-Content-Type-Options: nosniff` and `Cache-Control: no-store`.
6. **Double HTML sanitization:** Frontend `sanitizePluginHTML` (`frontend/src/lib/plugins/sanitize.ts`) sanitizes block processors/renderers and `markdown:afterRender`; Go `export.SanitizeHTML` (`internal/export/sanitize.go`) re-sanitizes exported HTML and `html:head`.
7. **CSS:** `injectCSS` strips `@import`, script URLs, and expressions, supports `@scope`, and drops rules targeting core chrome.
8. **CSP (`frontend/index.html`):** `connect-src` allows `https:`/`wss:`; `script-src` allows `'wasm-unsafe-eval'` (no remote scripts); `worker-src` `'self'` & `blob:`; `frame-src` blocks external embeds; `object-src 'none'`.
9. **Headless WASM (`internal/plugins/wasm_runner.go`):** Memory/time caps and Edzet-only host imports (no FS, net, or process access).
10. **MCP tools:** Enforce the same plugin confinement (no host paths or cross-plugin data).
11. **AI providers (`internal/plugins/providers.go`, `internal/ai/plugin_provider.go`):** Run only for user-started turns (or status/models/quota). Go enforces tool grants (read-only for inline runs), stops silent runs, bounds output, redacts secrets, drops providers on disable/Safe Mode (third-party), and reserves `openrouter` for the bundled plugin.
12. **OpenRouter & OpenRouter Voice keys:** Legacy `<appData>/openrouter.key` migrates on startup into `openrouter`'s Keychain (private regular file only; deleted after read-back match). `openrouter-voice` stores a separate Keychain key. Both require `https:`, `followRedirects: false`, error redaction, and global-only base URLs so vaults cannot redirect keys or audio.
13. **Voice providers (`frontend/src/lib/plugins/voiceBridge.ts`, `frontend/src/lib/voice/`):** Host owns `MediaStream`/`AudioContext`. Providers receive mic audio only during active user dictation when selected (no background listening); tracks stop synchronously in `finally` on stop, `Esc`, silence, 5-min ceiling, unload, disable/reload, or Safe Mode. Remote STT makes zero startup calls and uses `api.net` only while dictating; local WASM verifies SHA-256 models in `api.data`. Transcripts enter Chat composer only (with recovery if locked/closed) and never auto-submit.

### Standalone file boundaries

`internal/plugins/file_formats.go` binds each declared format to a live session with `ui:chrome` and `workspace:read`. Registration claims all extensions together. The core Files listing may show metadata for installed but disabled editors. That listing confers no content access. The host gives a mounted editor a handle to one vault-relative path. `internal/desktop/plugin_files.go` verifies the core capability, session and format ownership on every operation. Creation, saves, renames, moves and deletion also require `workspace:write`. A vault switch revokes sessions for format plugins.

`internal/app/plugin_files.go` serializes access with vault switches. `internal/vault/plugin_files.go` uses the active `os.Root` and checks each path component. Only regular files in the root or a visible direct folder qualify. Absolute paths, traversal, symlinks, hard links, registered child vaults, hidden files, `assets/`, Edzet internals, database suffixes and core formats are excluded. A 16 MiB cap applies before base64 encoding. Text writes must be valid UTF-8.

These files bypass Markdown, frontmatter, document indexing and SQLite revisions. Saves sync a sibling temporary file, verify the expected SHA-256 revision against disk and rename it into place. Creates never replace existing names. Conflict recovery requires an explicit user choice. Unloading revokes access and retains unsaved work in the window for recovery. Plugin data cleanup never deletes these vault files.

## 4. What the controls do not cover

| Area | Limitation |
| --- | --- |
| Shared webview | Enabled plugins share Edzet's JS realm and DOM for anything outside the Core Capability Gate or Go session checks. |
| Webview networking | CSP allows page scripts direct `https:`/`wss:` requests; `api.net` rate limits apply only to `api.net`. |
| Logical edits | `editor:write` / `workspace:write` can make unwanted vault edits (SQLite integrity & revisions remain intact). |
| AI / Voice providers | Receive run prompts/docs/attachments/tool reads (AI) or active dictation audio (Voice). Enable only trusted providers. |
| Model steering | Document text written by a plugin can influence later AI runs reading it. |
| `@scope` | Requires WebKit ≥ 17.4; older webviews ignore scoped styles. |

## 5. Storage and SQLite

Edzet keeps registry and settings in `<appData>/plugins.json`, vault overrides in `<vaultRoot>/.edzet/plugins-state.json`, secrets in OS storage, and document metadata in `meta.<id>` frontmatter. The read-only vault index has no SQL interface. Edzet never hands the core `edzet.db` handle or its path to the plugin database API.

The separate `database` grant gives `api.db` access to four named SQLite files per plugin in each scope. Global files live at `<appData>/plugins-data/<id>/db/<name>.sqlite` (512 MiB each). Vault files require an open vault and live at `<vaultRoot>/.edzet/plugins/<id>/db/<name>.sqlite` (128 MiB each). The top-level `db/` directory is reserved and excluded from `api.data`. The host validates slugs, descends real directories through `os.Root`, rejects links and non-regular database and journal files, and constructs the SQLite URI itself.

Each connection uses WAL, a 5-second busy timeout, foreign keys, untrusted schemas, a file-size check and a page-count ceiling. A single-statement lexer handles comments, quoted strings, and positional parameters. SQLite's authorizer also refuses attachments, detachment, extension loading, unsafe pragmas and virtual table creation. Explicit transaction control and vacuum are unavailable. The read-only pragma list covers `table_info`, `table_xinfo`, `table_list`, `index_list`, `index_info`, `index_xinfo`, `foreign_key_list`, `user_version`, `page_count` and `page_size`. Queries have a 5-second default deadline, 30-second maximum, 512 KiB SQL limit, and a result limit of 10,000 rows or 8 MiB.

Revocation synchronously closes the plugin's handles. Changing or closing the vault closes its handles. Uninstall saves the registry, revokes sessions, then deletes secrets, global data and managed files. Vault data, vault settings, and document metadata survive uninstall and may be inherited on reinstall under the same ID.

## 6. Script execution

The desktop checks its core capability before handing the session to Go. Inventory requires any runtime permission and omits installation paths. A run requires the permission for that exact language. Linked plugins and updates requesting new database or runtime grants require review. For vault-local packages, a vault-supplied enable flag alone cannot grant these capabilities. Edzet keeps reviewed permissions in the local registry.

The host accepts one inline source string or one package-relative language-specific file. File reads reject hidden paths, traversal, links and non-regular files. Limits are 512 KiB of source, 4 MiB of JSON input and arguments, 4 MiB of output, three simultaneous runs per plugin and 5 seconds by default (30 seconds maximum). The caller and session can both cancel a run.

- `runtime:go` runs the built-in spreadsheet interpreter with step and recursion limits. No Go binary, imports, OS execution, network or filesystem access is available. The headless `go` handler uses a short-lived session and the same checks for its packaged script.
- `runtime:python` and `runtime:r` delegate to the workspace runtime manager. Edzet uses only managed installations under `<appData>/runtimes`, with Python `-I`, R `--vanilla`, temporary working directories and stripped environments. The plugin API cannot install runtimes or packages or select executables. The core desktop service requires explicit user approval for each custom PyPI or CRAN request. Installed packages are shared with trusted Sheets scripts.
- **Trust boundary**. Environment isolation does not provide an OS sandbox. Native Python and R code can independently exercise the user's file, network and process permissions. The checks on `api.db`, `api.data` and `api.net` govern those APIs. They cannot restrict direct OS calls from native scripts. Review scripts and grant these permissions only to trusted plugins.
