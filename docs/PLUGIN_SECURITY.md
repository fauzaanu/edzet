# Edzet Plugin Security & Isolation Architecture

This document audits the trust boundaries, implemented defense-in-depth controls, and honest residual limitations of Edzet Plugins 2.0.

---

## 1. Threat Model & Execution Modes

Edzet supports two plugin isolation modes declared in `edzet-plugin.json`:

| Mode | Execution Environment | Capabilities | Trust Assumption |
| --- | --- | --- | --- |
| `isolation: "host"` (default) | ES module loaded in the main Wails v3 webview from `/edzet-plugins/<id>/` | Full `EdzetPluginAPI`, including DOM panels, custom document views, modals, block renderers, and synchronous `markdown:*` hooks | **Trusted after user review** (same origin as the Edzet frontend) |
| `isolation: "sandbox"` | Opaque-origin `<iframe sandbox="allow-scripts">` with `connect-src 'none'` communicating over a `MessageChannel` JSON-RPC bridge | Async subset of `EdzetPluginAPI` (`SANDBOX_METHODS`); no direct DOM access or synchronous render hooks | **Reduced privilege / isolated execution** |

### Same-Origin Wails v3 Binding Reachability (`isolation: "host"`)

Because Wails v3 serves the frontend and `/edzet-plugins/<id>/` assets from the same webview origin, an enabled `isolation: "host"` plugin executes in the same JavaScript realm as the Edzet UI. That means:
- The permission system and liveness checks prevent accidental or buggy misuse of `EdzetPluginAPI`, and provide clear user-facing capability disclosure.
- However, a **malicious** `isolation: "host"` plugin could theoretically access same-origin globals or Wails IPC endpoints directly.
- Therefore, **review-before-enable** is the primary security gate for `isolation: "host"` plugins, and untrusted code should use `isolation: "sandbox"` or not be enabled.

---

## 2. Implemented Defense-in-Depth Controls

1. **12-Capability Permission Taxonomy (`internal/plugins/manifest.go`, `frontend/src/lib/plugins/permissions.ts`)**:
   - Every plugin must declare canonical permissions (`editor:read`, `editor:write`, `workspace:read`, `workspace:write`, `media:read`, `media:write`, `ai:tools`, `ai:hooks`, `ui:css`, `ui:chrome`, `storage`, `network`).
   - Unknown permission strings are rejected at manifest load time.
   - Every `EdzetPluginAPI` method and `ai:*` hook checks the caller's declared permissions before executing (enforced in both the host runtime and `SandboxPluginHost`).
2. **Per-Plugin Liveness Enforcement**:
   - Every plugin receives its own API instance (no shared mutable editor object).
   - Once a plugin is unloaded or disabled, all API calls throw immediately; during `deactivate()`, only `storage` and `settings` remain available so plugins can flush state.
3. **Review-Before-Enable (`PendingReview`)**:
   - Newly installed GitHub plugins (`InstallFromGitHub`), unconfirmed AI-authored plugins (`Create`), and vault-local plugins (`<vaultRoot>/.edzet/plugins/`) start with `Enabled: false` and `PendingReview: true`.
   - Users can inspect the manifest, permission badges, and every source file in Plugins Studio (`ReadPluginFile`) before explicitly confirming and enabling the plugin.
4. **Filesystem Confinement (`os.Root`) & Asset Headers**:
   - All plugin reads, writes, and asset serving (`internal/plugins/author.go`, `assets.go`) are confined via Go `os.Root` with symlink, traversal (`..`), and hidden-file rejection and an allowlist of file extensions.
   - `/edzet-plugins/<id>/` responses set `X-Content-Type-Options: nosniff` and `Cache-Control: no-store`.
5. **Dual HTML Sanitization**:
   - Plugin-produced HTML (`registerBlockRenderer` and `markdown:afterRender`) is sanitized in the frontend via `sanitizePluginHTML` (`frontend/src/lib/plugins/sanitize.ts`).
   - Pre-rendered HTML passed to the Go exporter (`RenderedHTML`) is sanitized a second time server-side via `export.SanitizeHTML` (`internal/export/html.go`).
6. **Webview Content Security Policy (`frontend/index.html`)**:
   - Restricts `default-src`, `script-src`, `style-src`, `img-src`, `media-src`, `font-src`, `connect-src`, `worker-src`, `frame-src`, `object-src 'none'`, `base-uri 'self'`, and `form-action 'self'` to the Wails asset server, local dev server, and `blob:`/`data:` where required.
7. **Sandboxed Plugin Runner (`frontend/src/lib/plugins/sandbox.ts`)**:
   - Runs `isolation: "sandbox"` plugins inside a hidden `<iframe sandbox="allow-scripts">` (opaque origin, no `allow-same-origin`).
   - Applies its own strict CSP: `default-src 'none'; script-src 'unsafe-inline' blob:; connect-src 'none'; base-uri 'none'; form-action 'none'`.
   - Communicates exclusively over a private `MessageChannel` using JSON-serializable values and opaque callback/disposer IDs, stripping prototype-pollution keys (`__proto__`, `constructor`, `prototype`) on decode and re-verifying `SANDBOX_METHODS` and `METHOD_PERMISSIONS` on every call.

---

## 3. Honest Residual Boundaries

| Area | Residual Limitation |
| --- | --- |
| `isolation: "host"` | Shares the webview JS realm with Edzet; permission checks are defense-in-depth and UX disclosure, not a cryptographic sandbox against hostile JS. |
| `isolation: "sandbox"` entry format | Entry must be a single self-contained file (relative ES `import` statements do not resolve inside a `blob:` module). |
| `isolation: "sandbox"` API surface | All calls are async. DOM-based APIs (panels, custom document views, modals, status items, sidebar badges, block renderers) and synchronous `markdown:*` hooks are unavailable. |
| WebKit native message handlers | `sandboxDocument()` attempts to shadow `webkit`, `chrome`, `_wails`, `wails`, and `go` on `window` before running guest code. Depending on the host webview engine, native handler hiding is best-effort. |
| Iframe self-navigation | Without `allow-top-navigation`, the sandboxed iframe cannot navigate the main Edzet window, but it can still navigate itself (which terminates its `MessageChannel` session). |
| Webview CSP compatibility | Because a `srcdoc` iframe inherits the parent document's CSP, `frontend/index.html` must allow `'unsafe-inline'` and `blob:` in `script-src` for the sandbox bootstrap to load. |

---

## 4. Storage & SQLite Isolation

Plugins never modify the SQLite schema or execute raw SQL:

- **Registry and settings**: Global plugin registry state and settings are stored in `<appData>/plugins.json`, with optional per-vault overrides/settings in `<vaultRoot>/.edzet/plugins-state.json`.
- **Per-document metadata and bundled assets**: Document-level plugin metadata is stored in `.edzet` YAML frontmatter under `meta.<pluginId>`, and plugin-bundled templates and styles are merged read-only in memory.
- **Safe uninstall ordering**: Uninstalling persists `<appData>/plugins.json` before removing managed plugin files and clears global settings, so install/uninstall/reinstall sequences cannot corrupt SQLite.

### Non-Corrupting Install/Uninstall Edge Cases

1. **Reused plugin ID**: Installing a different plugin that reuses an uninstalled plugin's `id` inherits any leftover `meta.<id>` frontmatter keys in existing `.edzet` files and any un-reset entries in `<vaultRoot>/.edzet/plugins-state.json`.
2. **Logical content writes**: A plugin granted `editor:write` or `workspace:write` can still make unwanted logical edits to document or workspace content (while preserving SQLite integrity and revision history), which is why declared permissions and review-before-enable remain mandatory.
