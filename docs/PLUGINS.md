# Edzet Plugins 3.0

A plugin folder contains `edzet-plugin.json` and an ES module entry (default `index.js`) exporting `activate(api)`. Plugins 3.0 stays additive on `apiVersion: 1`. Illustrated walkthrough: `https://edzet.com/plugins.html`.

## Trust on enable

GitHub, local-folder, vault-local, and AI-built plugins start disabled; review files and [permissions](#permissions-18) before enabling. Enabled plugins share Edzet's webview (CSP allows direct `https:`/`wss:`); `network` governs `api.net`; native Python/R run with OS permissions.

- **Go enforcement:** The Core Capability Gate protects internal services (AI runs, plugin enable/install, core settings). Go validates per-enable sessions, grants, and active vault; disabling revokes the session. Safe Mode pauses third-party plugins on demand or after 2 unhealthy starts.
- **Boundaries:** Files sidebar lists core formats + declared `fileFormats`. Private data lives in `os.Root`-confined `api.data`, credentials in OS Keychain (`api.secrets`), isolated SQLite in `api.db`, read-only vault queries in `api.index`, rate-limited HTTP/SSE/WS in `api.net`, and PKCE S256 in `api.oauth`. Unload tears down UI, styles, hooks, listeners, and tracked `api.jobs`. No public shell or auto-chat API.

See [Plugin security](PLUGIN_SECURITY.md) for enforcement paths and limitations.

## Bundled plugins (21)

Edzet ships **21 bundled plugins** (**12 default-on**: 8 default-skill plugins + `openrouter`, `openrouter-voice`, `whisper-voice`, `browser`; **9 opt-in**). Bundled plugins are read-only API examples (inspect in Plugins Studio or `edzet_read_plugin_file`).

| ID | Default | Adds |
| --- | --- | --- |
| `browser` | On | Embedded browser (`default`, named persistent, ephemeral `incognito`), zoom/find, Take Control/Hand Back, Settings, 17 `edzet_browser_*` MCP tools. Keeps runtime/profiles when off. |
| `html-design` | On | HTML view/CSS editor, masthead toggle, Design inline action, designed HTML/PDF export base, `edzet_{get,update}_document_design`, `document-designer` skill. Keeps `html_css` when off. |
| `slide-design` | On | Declarative `decks/{themes,layouts,starters}/*.json` packs + `presentation-designer` skill (`edzet-default-for: "presentation"`). Preserves core decks/`core:edzet` when off. |
| `academic-research` | On | `academic-research` skill for citations, bibliographies, and academic writing (0 permissions). |
| `design-studio` | On | `design-studio` skill for single-artboard graphics (0 permissions). |
| `moodboard-designer` | On | `moodboard-designer` skill for Canvas moodboards (0 permissions). |
| `plugin-builder` | On | `plugin-builder` skill for AI plugin authoring. |
| `workspace-organizer` | On | `workspace-organizer` skill. |
| `writing-assistant` | On | `writing-assistant` skill. |
| `openrouter` | On | OpenRouter AI provider (chat, inline, images), model list, quota, settings page (Keychain key, base URL, site URL/title). Keeps key when off. |
| `openrouter-voice` | On | Cloud STT via OpenRouter audio LLMs (default `google/gemini-3.8-flash`, Dhivehi Thaana + multilingual) & STT models; isolated Keychain key, global HTTPS base URL, 0 startup calls. |
| `whisper-voice` | On | Offline WASM Whisper ONNX STT (`tiny`, `tiny.en`, `base`, `small`) + settings page. |
| `dhivehi-thaana` | Opt-in | Dhivehi & Thaana writing skill, Dhivehi Dictionary sidebar panel (`plugin:dhivehi-thaana:dictionary`), `Open Dhivehi Dictionary` command, and Radheef/dictionary MCP tools (`edzet_lookup_dhivehi`, `edzet_search_dhivehi_dictionary`, `edzet_check_dhivehi`). |
| `writing-styles` | Opt-in | `writing-styles` skill (registers & tones, including Dhivehi registers). |
| `data-notebook` | Opt-in | Full-canvas `.edzet-nb` editor (v1 JSON source+outputs, no auto-run on open, `Clear Outputs` keeps DB), vault SQLite workbench (CSV/JSON import <= 4 MiB / 100 cols / 10k rows; SQL fetch <= 2k rows, 50/page), offline Go charts + optional managed Python (`input.{cells,prev,table}` → `table`/`kpis`/`svg`/`json`), `notebook_sql_query` & `notebook_analyze_go` (also headless MCP), `data-notebook` skill. |
| `reading-stats` | Opt-in | Status item (`replacesCoreSlot: 'document-stats'`), Stats panel, `/stats`, `/reading-time`, `reading_stats` tool. |
| `callouts` | Opt-in | `[!NOTE]`/`[!TIP]`/`[!IMPORTANT]`/`[!WARNING]`/`[!CAUTION]` cards (canvas, chat, HTML, exports); `/callout`, `/tip`, `/warning`. |
| `toc-generator` | Opt-in | `/toc` and `generate_toc` tool. |
| `editorial-theme` | Opt-in | Serif canvas style + publication CSS (`html:css` priority `5`). |
| `read-aloud` | Opt-in | Offline WASM Kokoro-82M v1.0 TTS (status item, player panel, commands, sentence mark, settings); English only (skips Thaana). |
| `recorder` | Opt-in | macOS screen recorder: Retina 60 fps, dual audio, event markers, auto-trim, vertical auto-follow export, Studio tab, sidebar panel, `edzet_recorder_*` MCP tools. |

### On-demand runtimes (Browser, Read Aloud, Whisper Voice)

None bundle binaries/weights in the installer; all verify pinned **SHA-256** checksums:
- **Browser:** **Settings → Browser** installs pinned CEF atomically into `<appData>/browser-runtime/`. Persistent profiles live in `<appData>/browser-profiles/` (never in vaults); `incognito` is ephemeral; MCP never auto-downloads.
- **Read Aloud:** Downloads 8-bit Kokoro-82M v1.0 ONNX, single-threaded ONNX Runtime Web (no `SharedArrayBuffer`), English phonemizer, and voice (~104 MB) via `downloadToData`/`jobs.run` into `<appData>/plugins-data/read-aloud/` (web worker + Web Audio).
- **Whisper Voice:** Downloads single-threaded WASM SIMD ONNX Runtime Web, tokenizer, and quantized Whisper (~58 MB `tiny`; also `tiny.en`/`base`/`small`) into `<appData>/plugins-data/whisper-voice/` (web worker; 99 languages, no Dhivehi `dv` — use `openrouter-voice` or third-party `voice:provider`).

## Plugins Studio & skills

**Plugins** inspects installed/bundled plugins (files, permissions, hooks, UI, jobs, disk, activation time, diagnostics), tests commands/tools, reloads local code, previews/pins GitHub updates, and opens Review & Enable. Plugins may also ship `skills/<name>/SKILL.md` (hidden when disabled; standalone skills live in **Settings → Skills**, see [AI runtime](AI_RUNTIME.md)).

## Folder and manifest (`edzet-plugin.json`)

Assets serve from `/edzet-plugins/<id>/`. Optional files: `styles.css`, `*.wasm`, `*.go`, `*.py`, `*.R`, `skills/<name>/SKILL.md`, `decks/{themes,layouts,starters}/*.json`, `templates/*.{json,md}`. Unknown top-level keys warn in Plugins Studio.

| Field | Req | Rules |
| --- | --- | --- |
| `id` | Yes | `^[a-z0-9][a-z0-9_-]{0,63}$`. |
| `name` | Yes | 1–80 chars, single line. |
| `apiVersion` / `minEdzetVersion` | No | `apiVersion: 1`; minimum Edzet version to enable. |
| `version`, `description`, `author`, `icon` | No | `version` defaults `0.0.0`; `icon` is a `@lucide/svelte` name. |
| `kind`, `entry`, `styles` | No | `extension` (default) or `theme`; `.js`/`.mjs` (default `index.js`); <= 16 `.css` files. |
| `permissions`, `dependencies` | No | Capabilities below (unknowns fail load); plugin IDs that must enable first. |
| `settingsSchema` | No | Typed fields: `string`, `boolean`, `number`, `select`, `color`, `multiline`, `secret` (`api.secrets`). |
| `documentKinds` | No | Markdown subtypes: `{ id, label, icon?, defaultTemplate?, frontmatterDefaults?, preferredView? }`. |
| `fileFormats` | No | Standalone vault files: `{ id, label, extensions, defaultExtension?, icon?, binary?, description? }`. |
| `theme` | No | `{ label?, tokens?, lightTokens?, darkTokens?, fonts? }`. |
| `decks` | No | `{ themes?, layouts?, starters? }` JSON-only slide packs (`plugin:<id>:<stem>`, 0 permissions, no CSS/code/remote URLs). |
| `headlessTools` | No | Tools runnable in standalone `edzet mcp` without a window (incl. `go`, `wasm`). |
| `isolation` | No | **Retired** (ignored with deprecation warning). |

## Permissions (18)

Every call checks liveness and manifest permissions; Go re-checks database, runtime, storage, network, and vault access per session.

| Permission | Grants |
| --- | --- |
| `editor:read` | `editor.{getActiveDocument,getContent,getSelection(s),getBlocks,getActiveBlock,getStats}`, `document.get*`, `slides.get*`, `sheets.{get*,readRange}` |
| `editor:write` | `editor.{setContent,replaceSelection,insertAtCursor,replaceRange,openDocument,scrollTo*,set/clearDecorations,registerInputRule/Suggester/Keymap}`, `document.{set,delete}Meta`, `slides.{insertSlide,updateSlide,setDesign}`, `sheets.setCellValues` |
| `workspace:read` | `workspace.{listDocuments,getDocument,listFolders,searchDocuments,listRevisions,listTemplates,listDocumentKinds}`, `index.{query,getDocument,listFolders}`, `links.*`, `tags.*`, `tasks.list`, scoped file reads |
| `workspace:write` | `workspace.{create/update/delete/duplicate/moveDocument,create/renameFolder,createRevision,applyTemplate,registerDocumentKind}`, file creation/writes |
| `media:read` / `media:write` | `workspace.{listMedia,mediaUrl}`, `index.listMedia` / `workspace.{importMedia,deleteMedia}` |
| `ai:tools` / `ai:hooks` | `ai.register{Tool,InlineAction,ChatCommand,ContextProvider,MessageAction}` / any `ai:*` hook |
| `ai:provider` / `voice:provider` | `ai.registerProvider` / `voice.registerProvider` |
| `ui:css` | `ui.injectCSS`, manifest `styles`, theme tokens |
| `ui:chrome` | All `ui.register*`, `activateTab`, `openModal`, `confirm`, `showQuickPick`, `notify`; `commands.*`; `editor.registerFileFormatEditor` (+ `workspace:read`), `editor.register{BlockRenderer,BlockProcessor,HoverProvider,GutterProvider,FoldProvider,InlineWidget}`; `io.*`; `search.registerProvider` |
| `database` | `db.{query,exec,transaction,migrate,info,close}` in plugin's isolated SQLite databases |
| `runtime:go` / `runtime:python` / `runtime:r` | `runtime.runGo` (+ headless `go` tools) / `runPython` (managed) / `runR` (managed) |
| `storage` / `network` | `{storage,settings,secrets,data}.*` / `net.{request,stream,connectWebSocket}`, `net.downloadToData` (+ `storage`), `oauth.authorize` |

No permission needed: `api.jobs`, `api.voice.getState()`, non-AI hooks, slash `context.insert`, selection `context.replace`.

## `EdzetPluginAPI`

Exact TypeScript types: `frontend/src/lib/plugins/types.ts` (`@edzet/plugin-types`).

- **`api.plugin` / `hooks` / `document`:** `{ id, name, version, permissions }`; `addAction`, `addFilter`, `doAction`, `applyFilters`, `applyFiltersSync`; `document.{getMeta,getAllMeta,setMeta,deleteMeta}` (`meta.<plugin-id>` frontmatter).
- **`api.editor`:** Read/write + `registerBlockProcessor(lang, proc)` (live DOM + `renderStatic` for exports; `registerBlockRenderer` deprecated), `registerSuggester`, `registerHoverProvider`, `registerGutterProvider`, `registerFoldProvider`, `registerInlineWidget`, `registerKeymap`. Writes return `false` under AI edit lock; suggesters/keymaps avoid IME; core chords (`Mod+S`, `Mod+K`, `Mod+P`, `Mod+\`) never reach plugin keymaps.
- **`api.slides` / `api.sheets` / `api.commands`:** Slides `getActiveSlide`, `getSlides`, `insertSlide`, `updateSlide`, `getDesign`, `setDesign`, `listDesigns(search?)`. Sheets `getWorkbookSummary`, `getActiveSheet`, `getSelectionRange`, `readRange`, `setCellValues` (<= 20,000 cells/call). Commands `registerSlashCommand`, `registerCommand` (`shortcut?`, `category?`, `when?`).
- **`api.ui`:**
  - Views/panels: `registerWorkspaceTab` (after Docs/Slides/Sheets), `registerPage`, `activateTab`, `registerSettingsTab`, `registerMastheadButton`, `registerDocumentView` (`replace`/`split`; `modes`), `registerPanel` (right panels share the single right sidebar with Chat—rail icon, `show`/`hide`/`toggle`, dynamic `update({ title?, tooltip?, icon?, badgeText?, tone?, active? })`, `defaultVisible` never steals Chat; left panels dock beside Files).
  - Chrome/dialogs: `registerSelectionAction`, `registerExportFormat`, `registerContextMenuItem`, `registerSidebarBadge`, `registerStatusItem` (`modes`, `replacesCoreSlot: 'document-stats'`), `registerActivityIndicator` (`label`, `tooltip`, `icon`, `tone`: `'default'|'accent'|'danger'`, `visible`, `active`, `onClick`, <= 3 `actions`, `update()`/`dispose()`), `openModal`, `confirm`, `showQuickPick`, `notify`, `openExternal(url)` (`http`/`https`), `injectCSS(css, { scope? })` (sanitized; drops core-chrome rules).
  - `registerCreditBalance({ id, label, read })` (`ui:chrome`): Usage row without `ai:provider`; return `{ balance: { amount, currency } }` (ISO 4217) or `{ balance: { amount, unit } }` (<= 32 chars), `{ permissionsUnavailable: true }`, or `{ unavailable: string }`.
- **`api.ai`:** `registerTool` (MCP `edzet_plugin_<id>__<name>`, hybrid/full, progress), `registerInlineAction`, `registerChatCommand`, `registerContextProvider`, `registerMessageAction` (user/model-triggered only).
  - `registerProvider(def)` (`ai:provider`, + `network` if remote; <= 4/plugin; harness `p.<plugin-id>.<provider-id>`, `openrouter` reserved): `id`, `name`, `description`, `icon`/`iconSvg`, `settingsTab`, `defaultModel`, `status()`, `listModels()`, `quota?()`, `run(req, ctx)`, `generateImage?(req, ctx)`. Stream via `ctx.emitText`/`emitThinking`; invoke granted tools via `ctx.callTool` (`ok`, `text`, optional PNG/JPEG data-URL `images` forwarded to vision models, excluded from activity text); call `ctx.heartbeat()`; honor `ctx.signal`. `quota()` returns `{ balance: { amount, currency | unit }, windows? }`, `{ permissionsUnavailable: true }`, or `{ unavailable: string }` without raw credentials/responses.
  - Image models advertise `supportsImageOutput` (or `image`), `imageEdit`, `supportsImageConfig`. `request.imageOptions`: `aspectRatio`, `imageSize` (1K/2K/4K/8K), `quality`, `background`, `count` (1–4), `seed`, `editMode`. Return `{ mime, data }` (+ optional `images`, `text`; base64 PNG/JPEG/WebP); honor abort between requests.
- **`api.voice`:** `registerProvider(def)` (`voice:provider`, <= 4/plugin): `id`, `name`, `description`, `icon`/`iconSvg`, `settingsTab`, `local`, `defaultModel`, `languages`, `status()`, `listModels?()`, `prepare?(ctx)`, `transcribe(audio, opts, ctx)` / `startSession(opts, ctx)`. Host owns mic, 16 kHz mono PCM, lazy WAV (`audio.toWav()`), Chat composer UI (`Mod+Shift+M`), and insertion (`target: 'chat'`). `getState()` returns `{ active, phase, providerKey }`.
- **`api.io` / `storage` / `settings` / `secrets` / `data`:** `io.{registerImporter,registerPublisher}`; `storage.{get,set,patch,delete,reset}` (`global`|`vault`); `settings.{get,getAll,set,onChange}`; `secrets.{get,set,delete,has,keys}`; `data.{readText,readBytes,writeText,writeBytes,readStream,writeStream(expectedSha256),stat,list,mkdir,delete,rename,usage}` (`global` 4 GiB, `vault` 512 MiB, 10k entries, 16 levels/scope).
- **`api.net` & `api.oauth`:** `net.{request(<=32 MiB),stream,connectWebSocket,downloadToData(expectedSha256,progress)}` (120 req/min, burst 30, 6 concurrent, 4 WS); `oauth.authorize({ authUrl, clientId, scopes?, redirect?, tokenUrl?, extraParams? })` (PKCE S256, 5 min).
- **`api.workspace` / `index` / `links` / `tags` / `tasks` / `search` / `jobs`:** Vault CRUD + read-only index (`index.*`, `links.{getOutgoing,getBacklinks,getUnresolved,getGraph}`, `tags.{list,documentsByTag}`, `tasks.list`) + `search.registerProvider` + `jobs.{every(>=5s,<=8),once,run(<=3,30m)}`.

## Plugin databases (`api.db`)

Requires `database` (independent of `storage`). Go chooses paths and isolates from core DB and other plugins. Default DB: `name: "main"`, `scope: "global"` (`scope: "vault"` travels with open vault).

- Methods: `query(sql, params?, opts?)` → `{ columns, rows, truncated }` (alias duplicate columns; paginate with explicit order/limit); `exec(sql, params?, opts?)` → `{ rowsAffected, lastInsertRowId }` (single statement + positional `?`, never interpolate; blocks ATTACH/extensions/tx-control/VACUUM/config pragmas); `transaction(statements, opts?)` → `{ results }` (atomic rollback); `migrate(migrations, opts?)` (increasing `version`, optional `name`, string/string[] `sql`, tracks `_edzet_migrations` internally) → `{ applied, schemaVersion }`; `info(opts?)` → `{ name, scope, sizeBytes, tables, schemaVersion }`; `close(opts?)`. Uninstall deletes global DBs, retains vault DBs.
- Options & limits: `{ scope?: 'global'|'vault', name?, timeoutMs?, maxRows? }`; `name` matches `^[a-z0-9][a-z0-9_-]{0,31}$` (no reserved device names); <= 4 DBs/scope/plugin; <= 512 MiB global / 128 MiB vault; SQL <= 512 KiB; <= 1,000 statements/batch; <= 10,000 rows & 8 MiB JSON/query; timeout default 5 s, max 30 s.

## Script runtimes & headless Go tools

Any `runtime:go|python|r` enables `api.runtime.status()` returning `{ go, python, r }` entries with `{ ready, installed, builtin, libraries }` (Python IDs normalized lowercase hyphenated; R preserves case). Only users install runtimes/packages in **Settings → Runtimes**. Go runs the built-in sandboxed subset; managed Python/R run with OS permissions.

- `runGo` / `runPython` / `runR` accept `{ code?, file?, input?, args?, timeoutMs? }` (inline code or relative `.go`/`.py`/`.R`; pass untrusted data via JSON `input`/`args`, never interpolate). Returns `{ ok, lang, runtimeMs, value?, matrix?, stdout?, error? }` (always check `ok`). Limits: 3 concurrent/plugin, 512 KiB source, 4 MiB input+args, 4 MiB output, default 5 s / max 30 s; unload cancels active runs.
- **Headless Go tools:** Manifest `headlessTools` entry `{ name, description, handler: "go", file: "tools/<name>.go", inputSchema }` with `permissions: ["runtime:go"]` runs in standalone `edzet mcp` without a window (arguments passed as `input`, JSON output <= 512 KiB).

## Standalone vault files (`fileFormats`)

Use `documentKinds` for Markdown subtypes; declare up to 32 `fileFormats` for custom byte-owned formats and bind them via `api.editor.registerFileFormatEditor(formatId, { createInitialContent?, mount(container, ctx) })`.

- **Manifest rules:** `id` `^[a-z][a-z0-9_-]{0,47}$`, single-line `label` (1–60 chars), optional Lucide `icon`, `description` (<= 240 chars), 1–8 `extensions` (<= 48 chars each, normalized lowercase with leading `.`, compound suffixes allowed; core/import/export/media/DB suffixes reserved). First registration owns suffix; overlapping claims fail together with diagnostics in Plugins Studio. `defaultExtension` defaults to first extension; `binary: true` for arbitrary bytes; 16 MiB cap.
- **Permissions & handle:** `ui:chrome` + `workspace:read` to register/open; add `workspace:write` for Add menu/save/rename/move/delete. `createInitialContent({ path, name, extension, formatId, binary })` returns string/`Uint8Array` (or empty). `ctx.file` exposes metadata + live `revision`, `readBytes()`, `readText()`, `writeBytes(bytes, expectedRevision?)`, `writeText(text, expectedRevision?)` → `{ revision, size, modTime }`, and `onExternalChange(cb)` (scoped strictly to mounted path).
- **Lifecycle:** Call `ctx.setDirty(true)` on edits. `Cmd/Ctrl+S`, `ctx.requestSave()`, navigation, and close invoke `serialize()` or `save()`; failed saves block navigation (retry/overwrite/reload/recovery copy). Release listeners/timers on `ctx.signal` abort and `dispose()`. Unloading retains recoverable unsaved bytes; uninstall leaves vault files on disk (keep private state in `api.data`).

## Hooks (44)

Lower priority runs first (default `10`; ties in registration order). Unknown names warn and still fire between plugins.

| Hook | Kind | Payload / behavior |
| --- | --- | --- |
| `app:ready`, `mode:change` | Action | Shell ready (once); top-bar tab switched. |
| `vault:open`, `vault:close`, `vault:change` | Action | Vault open/close, or typed changes of `workspace:changed`. |
| `document:beforeOpen` | Filter | `{ id, ... }` before opening. |
| `document:open`, `document:change`, `document:close`, `document:create`, `document:delete` | Action | `PluginDocument` (or `{ id }` on delete). |
| `document:beforeSave` / `document:afterSave` | Filter / Action | `{ title, body }` / saved document. |
| `document:update`, `document:rename`, `document:move`, `document:metaChange` | Action | Any open-vault doc change (AI, MCP, on-disk). |
| `folder:change`, `media:change`, `slide:change`, `sheet:change`, `selection:change` | Action | Folder/media/slide/sheet changes; selection or `null`. |
| `editor:paste`, `editor:drop` | Filter | Payload before insertion. |
| `markdown:beforeRender`, `markdown:afterRender` | Sync filter | Pre-render Markdown; post-render HTML (sanitized before display/export). |
| `html:css` | Filter | Publication CSS `{ documentId, purpose, format? }` (when HTML Design enabled; HTML view + HTML/PDF export). |
| `html:head` | Filter | Extra `<head>` tags for all HTML/PDF exports (scripts/handlers stripped; `<meta>` & canonical `<link>` kept). |
| `export:before` / `export:after` | Filter / Action | `{ documentId, format, title, content, htmlCss }` (`false`/`{ cancel: true }` cancels) / `{ documentId, format, path, filename }`. |
| `media:beforeImport` / `media:afterImport` | Filter / Action | `{ filename, data }` / `{ filename, path }`. |
| `theme:change` | Action | `{ mode, themeId }`. |
| `ai:prompt`, `ai:response`, `ai:reviewWarnings` | Filter | Require `ai:hooks`. |
| `ai:runStart`, `ai:toolCall`, `ai:chatResponse`, `ai:runEnd` | Action | Require `ai:hooks`. |
| `voice:start`, `voice:stop` | Action | `{ providerKey, pluginId, providerId, model, language, target }`; stop adds `durationMs`, `reason` (`user`/`silence`/`maxDuration`/`cancel`/`error`). |
| `voice:beforeInsert` / `voice:transcript` | Filter / Action | `{ text, language, providerKey, pluginId, providerId, target }` (`false`/`null`/`{ cancel: true }` suppresses); action adds `inserted`. |

**`html:css` priority bands** (filters prepend so saved doc design wins): `0`–`4` resets, `5` theme packs (`editorial-theme`), `10` default (`callouts`), `20`+ overrides.

## Exports, packs, vault plugins & `@edzet/plugin-types`

- **Exports:** `registerExportFormat` returns string, `Uint8Array`, `ArrayBuffer`, `Blob`, or `{ content, filename? }` (binary <= 16 MiB). HTML/PDF pipeline: `markdown:beforeRender` → block processors (`renderStatic`) → `markdown:afterRender` → frontend sanitize → `html:css` → `html:head` → Go `export.SanitizeHTML` (`internal/export/sanitize.go`). Markdown/DOCX run `markdown:beforeRender` only.
- **Theme/content packs:** `kind: "theme"` activates one theme pack at a time. Any enabled plugin may ship `templates/`, `decks/{themes,layouts,starters}/*.json`, and `skills/<name>/SKILL.md` (`metadata.edzet-default-for`).
- **Vault plugins & headless tools:** `<vaultRoot>/.edzet/plugins/` start disabled; per-vault enable overrides & storage work for any plugin. Headless `edzet mcp` handlers: `template`, `word_count`, `reading_stats`, `json_transform`, `frontmatter_read`, `index_query`, `link_graph`, `task_list`, `data_read`, `go`, `wasm` (memory/time caps, Edzet-only host imports).
- **Compatibility & types:** Preserves `html_css`, `style_id`, `meta.<pluginId>`, earlier manifest/asset/skill paths, and `apiVersion: 1`. After editing `frontend/src/lib/plugins/types.ts`, run:

```bash
npm run generate --prefix packages/plugin-types && node packages/plugin-types/scripts/sync.mjs --check
```
