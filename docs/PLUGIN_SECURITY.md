# Edzet Plugin Security

This document describes the trust model of Edzet Plugins 3.0, the controls Edzet enforces, and what those controls do not cover.

---

## 1. Trust model: trust on enable

Edzet follows Obsidian's model. There is one plugin runtime: an ES module loaded in the Edzet webview from `/edzet-plugins/<id>/`. A plugin is trusted from the moment you enable it, and not before.

- Third-party (GitHub), local-folder, vault-local (`<vaultRoot>/.edzet/plugins/`) and AI-built plugins start **disabled**.
- Enabling one opens a trust dialog (`PluginTrustModal.svelte`) that states what the plugin can do once enabled (outbound network, access to the open vault, its own storage), what Edzet blocks, its declared permissions and its files.
- `isolation: "sandbox"` is **retired**. The manifest field is ignored with a deprecation warning. The iframe sandbox could not offer panels, views or synchronous render hooks, and it suggested a boundary that review-before-enable already had to provide.

Because plugins share the webview with Edzet's own frontend, the permission checks in the JavaScript API are disclosure and defence in depth. The boundaries that hold against hostile JavaScript are the ones enforced in Go, listed below.

---

## 2. Values Edzet does not breach

| # | Value | Where it is enforced |
| --- | --- | --- |
| 1 | **The Files sidebar is strictly Docs, Slides and Sheets.** No plugin adds other file types to it. | Sidebar lists only Edzet's own kinds; `documentKinds` are Document subtypes; plugin files live in `api.data`. |
| 2 | **Wails Core Capability Gate.** Bound Go services answer only Edzet's own frontend. | `internal/desktop/capability.go`: one capability per process, handed to the frontend bundle once per native window before any plugin code is fetched, required on every Wails runtime call. It is held in a module closure (`frontend/src/lib/core/capability.ts`), never on `window`, in `localStorage` or in `activate(api)`. |
| 3 | **Safe Mode.** A broken plugin cannot lock you out. | `internal/plugins/crashguard.go`: after two unhealthy starts, or on request, Edzet starts with third-party plugins paused. Every plugin has an instant off toggle. |
| 4 | **Outbound-only, rate-limited `api.net`.** | `internal/plugins/net.go`: HTTP, SSE and WebSocket relayed by Go, per-plugin token bucket, concurrency, response, stream and upload caps, connect and idle timeouts, redirect limit. Edzet's own loopback ports (the MCP server included) and unsafe addresses are refused at dial time. Plugins cannot listen on a port. |
| 5 | **OS Keychain `api.secrets`.** | `internal/plugins/secrets*.go`: macOS Keychain, Windows Credential Manager, the Linux desktop keyring. Per plugin; values are redacted from logs, toasts, errors and AI tool results; deleted on uninstall. |
| 6 | **`os.Root`-confined `api.data`.** | `internal/plugins/data.go`: `<appData>/plugins-data/<pluginId>/` and `<vaultRoot>/.edzet/plugins/<pluginId>/`, opened through `os.Root`. Symlinks, `..`, absolute and host paths are refused. Per-plugin quotas (4 GiB global, 512 MiB per vault, 10,000 entries, 16 levels). The session token alone picks the folder, so no path reaches another plugin's data. |
| 7 | **PKCE `api.oauth`.** | `internal/plugins/oauth.go`: OAuth 2.0 with PKCE S256 in the system browser. Go owns the one-request loopback listener and the `edzet://oauth/<pluginId>` callback. `https` authorization endpoints only; opening the browser is rate limited. |
| 8 | **Read-only `api.index`; no SQL.** | The vault index is built and served by Go. Plugins never run SQL, change the schema or write database files. Document changes go through Edzet's domain services, so WAL, revisions and conflict checks hold. |
| 9 | **Tracked `api.jobs`.** | `frontend/src/lib/plugins/jobs.ts`: 5-second minimum interval, 8 schedules, 3 running jobs, 30 minutes each. Everything stops when the plugin stops. |
| 10 | **Additive UI with clean teardown.** Dynamic workspace tabs, Document-subtype `documentKinds`, custom Settings pages, the interactive editor surface and Slides/Sheets parity. | Tabs sit after Docs, Slides and Sheets. Core chrome is marked `data-edzet-core-chrome` and stylesheets that target it are dropped. Editor writes are refused while an AI run holds the edit lock; suggesters and keymaps stay out of IME composition and Edzet's own chords. Disabling, reloading or removing a plugin removes all of its tabs, panels, views, settings pages, styles, hooks, listeners and jobs. |
| 11 | **No sandbox mode, no OS process execution, no auto-invoking Edzet Chat.** | No plugin API spawns a process or a shell. `StartChat`, `StartInline`, plugin install/enable/uninstall and core settings are behind the Core Capability Gate. Plugins register tools, context providers and user-triggered actions; they do not start runs or steer the AI CLIs. |

---

## 3. Controls

1. **Sessions (`internal/plugins/session.go`).** An enabled plugin gets a random session token bound to its id, permissions and the open vault. Every plugin-facing Go call (`data`, `net`, secrets, OAuth, index, settings) resolves the token in Go and checks the permission again there. Disabling, reloading or removing the plugin revokes the token and cancels its requests, downloads and sockets in flight.
2. **Permissions (`internal/plugins/manifest.go`, `frontend/src/lib/plugins/permissions.ts`).** Fourteen capabilities: `editor:read`, `editor:write`, `workspace:read`, `workspace:write`, `media:read`, `media:write`, `ai:tools`, `ai:hooks`, `ai:provider`, `voice:provider`, `ui:css`, `ui:chrome`, `storage`, `network`. Unknown ones are rejected at load. `network` and `storage` are enforced in Go as well as in the API object.
3. **Liveness.** Each plugin has its own API instance. After unload every call throws; during `deactivate()` only `storage` and `settings` work.
4. **Downloads.** `api.net.downloadToData` streams from Go straight to a temporary file in the plugin's folder, checks the optional SHA-256 and renames it into place only when it matches. A failed, aborted or revoked download leaves nothing.
5. **Assets (`internal/plugins/assets.go`, `author.go`).** Plugin files are read and served through `os.Root` with symlink, traversal and hidden-file rejection and an extension allow-list. Responses set `X-Content-Type-Options: nosniff` and `Cache-Control: no-store`.
6. **HTML sanitizing, twice.** HTML from block processors, block renderers and `markdown:afterRender` is sanitized in the frontend by `sanitizePluginHTML` (`frontend/src/lib/plugins/sanitize.ts`). Rendered HTML and `html:head` tags sent to the exporter are sanitized again in Go by `export.SanitizeHTML` (`internal/export/sanitize.go`).
7. **CSS.** `injectCSS` drops `@import`, script URLs and expressions, can scope rules with `@scope`, and drops stylesheets that target Edzet's chrome.
8. **Content Security Policy (`frontend/index.html`).** `connect-src` allows `https:` and `wss:` for outbound requests; `script-src` allows `'wasm-unsafe-eval'` for local WASM and no remote scripts; `worker-src` allows `'self'` and `blob:`; `frame-src` keeps external embeds out; `object-src 'none'`.
9. **Headless WASM tools (`internal/plugins/wasm_runner.go`).** A `wasm` headless tool runs in Go's WebAssembly runtime with a memory cap, a time limit and no imports beyond Edzet's own host module: no files, network or processes.
10. **MCP tools.** A plugin tool obeys the same confinement as the plugin: a tool call cannot reach host paths or another plugin's data.
11. **AI providers (`internal/plugins/providers.go`, `internal/ai/plugin_provider.go`).** Go calls a provider only for a run the writer started, or for its status, models and quota. Go owns the run's tool grant (read-only for inline runs), refuses tools outside it, ends silent runs, bounds the answer and redacts the plugin's secrets from errors and activity. Providers are dropped when the plugin is turned off and under Safe Mode (third-party), and the `openrouter` id belongs only to the bundled plugin.
12. **OpenRouter & OpenRouter Voice keys.** A key saved by an earlier version in `<appData>/openrouter.key` moves to the bundled `openrouter` plugin's secure storage at start. The file is read only if it is a private regular file, and deleted only after the stored key reads back identical. The bundled `openrouter-voice` plugin stores its own separate API key in its own per-plugin `api.secrets` namespace. Both plugins send keys over plain `https:` only, never follow redirects (`followRedirects: false`), redact keys from errors, and read their base URL from global settings only so an opened vault can never redirect credentials or audio.
13. **Voice input providers (`frontend/src/lib/plugins/voiceBridge.ts`, `frontend/src/lib/voice/`).** Edzet's host owns `MediaStream` and `AudioContext`. A voice provider plugin receives microphone audio only during an explicit user-triggered dictation session when it is the selected active provider, and never listens in the background. Every `MediaStreamTrack` is stopped synchronously in `finally` on user stop, cancel (`Esc`), silence or 5-minute safety ceiling, window unload, plugin disable/reload, or Safe Mode. Remote STT plugins (such as `openrouter-voice`) keep keys in isolated `api.secrets`, make zero network calls at startup, and send audio through Go-confined `api.net` only while actively dictating; local WASM/ONNX providers (such as `whisper-voice`) keep models in `os.Root`-confined `api.data` verified by SHA-256. Dictation inserts text only into the Chat composer (with transcript recovery in Chat if the original chat changes, locks or closes) and never auto-submits chat turns or invokes AI runs.

---

## 4. What the controls do not cover

| Area | Limitation |
| --- | --- |
| Shared webview | An enabled plugin runs in the same JavaScript realm as Edzet. It can read the DOM, including the open document, and call anything the page can call that is not behind the Core Capability Gate or a Go session check. Enable only plugins you trust. |
| Webview networking | The CSP lets page scripts make `https:` and `wss:` requests directly. `api.net`'s rate limits apply to requests made through `api.net`. |
| Logical edits | A plugin with `editor:write` or `workspace:write` can make unwanted edits to documents in the open vault. SQLite integrity and revision history are kept. |
| AI providers | A provider plugin receives everything a run sends it: the system prompt, the conversation, attachments and whatever its tool calls read. Enable only providers you trust. |
| Voice providers | A selected voice provider plugin receives microphone audio during dictation sessions you start with it. Enable only voice providers you trust. |
| Model steering | Text a plugin writes into a document can steer an AI run that later reads it. This is the same trust the owner accepted for document text generally. |
| `@scope` | Scoped stylesheets need a webview with CSS `@scope` (WebKit 17.4 and later). On an older webview a scoped stylesheet does not apply. |

---

## 5. Storage and SQLite

Plugins never modify the SQLite schema or run SQL.

- **Registry and settings**: `<appData>/plugins.json`, with per-vault overrides in `<vaultRoot>/.edzet/plugins-state.json`.
- **Plugin files**: `<appData>/plugins-data/<pluginId>/` and `<vaultRoot>/.edzet/plugins/<pluginId>/`.
- **Secrets**: the operating system's secure storage only.
- **Per-document metadata**: `.edzet` frontmatter under `meta.<pluginId>`. Plugin templates are merged read-only in memory.
- **Uninstall order**: `plugins.json` is saved first, then secrets and global data are deleted, then managed files. No install, uninstall or reinstall sequence can corrupt SQLite.
- **Saved designs**: `html_css` stays in SQLite and in document frontmatter whether HTML Design is on or off.

### Edge cases that do not corrupt data

1. **Reused plugin id**: a different plugin installed under an uninstalled plugin's `id` inherits leftover `meta.<id>` frontmatter keys, entries in `<vaultRoot>/.edzet/plugins-state.json` that were not reset, and vault-scoped data in `<vaultRoot>/.edzet/plugins/<id>/`.
2. **Logical content writes**: see the table above.
