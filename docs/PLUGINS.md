# Edzet Plugins 3.0

Start with a folder containing `edzet-plugin.json` and a JavaScript ES module, usually `index.js`. Edzet calls `activate(api)` when it loads your enabled plugin. Plugins 3.0 keeps `apiVersion: 1`. The [illustrated developer guide](https://edzet.com/plugins.html) walks through a first command and a field journal editor.

| Goal | API | Permissions |
| --- | --- | --- |
| [Edit a custom vault file](#standalone-vault-files) | Declare `fileFormats` and call `api.editor.registerFileFormatEditor` for a full-canvas editor. | `ui:chrome` and `workspace:read`, plus `workspace:write` to create or save |
| [Index records privately](#plugin-databases) | Use `api.db` for SQLite migrations, queries and transactions. | `database` |
| [Run a calculation](#script-runtimes) | Call `api.runtime.runGo`, `runPython` or `runR`. | Request only the corresponding `runtime:go`, `runtime:python` or `runtime:r` |
| [Run a tool without the desktop](#headless-go-tools) | Package a Go script in `headlessTools` with `handler: "go"`. | `runtime:go` |

## Trust on enable

GitHub, local-folder, vault-local and AI-built plugins start disabled. Review their files and [requested permissions](#permissions-18) before enabling them. Plugins share Edzet’s webview and can read visible content and make direct HTTPS and secure WebSocket requests. The `network` permission governs Edzet’s network API. Native Python and R scripts run with your operating system permissions.

- **Go services.** The Wails Core Capability Gate protects Edzet’s internal services, including starting AI runs and enabling plugins. Go checks plugin sessions, grants and the active vault. Disabling a plugin revokes its session. Safe Mode pauses third-party plugins on demand or after two unhealthy starts.
- **Files and secrets.** The Files sidebar lists core formats and declared plugin formats. Keep private artifacts in `api.data`, confined by `os.Root` to the plugin’s global or vault storage. Use `api.secrets` for credentials in the OS Keychain or equivalent system store. Use the read-only `api.index` for vault queries.
- **Connections.** `api.net` provides outbound, rate-limited HTTP, SSE and WebSocket connections. `api.oauth` uses PKCE S256 in the system browser. Go handles the callback.
- **Workspace.** Plugins add UI alongside core views. Editor integrations respect composition and AI edit locks. Edzet removes registrations and stops tracked `api.jobs` on unload. The public API provides no shell or automatic chat invocation.

See [Plugin security](PLUGIN_SECURITY.md) for enforcement paths and limitations.

## Bundled plugins (20)

Edzet ships **20 bundled plugins**. The **13 enabled by default** include the nine plugins that provide default Agent Skills, `openrouter`, `openrouter-voice`, `whisper-voice` and `browser`. Seven more are opt-in starters. Bundled plugins are read-only reference examples of the public API (inspect via Plugins Studio or `edzet_read_plugin_file`).

| Plugin | ID | Default | Adds |
| --- | --- | --- | --- |
| Browser | `browser` | Enabled | Embedded browser tab/pane (`default`, named persistent, ephemeral `incognito` profiles), zoom, find, Take Control/Hand Back, `Settings → Browser`, `edzet_browser_*` MCP tools. Disabling keeps runtime & profiles. |
| Data Notebook | `data-notebook` | Opt-in | Full-canvas `.edzet-nb` editor, vault SQLite workbench and CSV/JSON imports, offline Go charts, optional managed Python, `notebook_analyze_go` and `notebook_sql_query` tools, `data-notebook` skill. |
| HTML Design | `html-design` | Enabled | HTML view & CSS editor, masthead toggle, Design inline action, designed HTML/PDF export base, `edzet_get_document_design`/`edzet_update_document_design` MCP tools, `document-designer` skill. Disabling keeps `html_css`. |
| Slide Design | `slide-design` | Enabled | Declarative `decks/{themes,layouts,starters}/*.json` packs & `presentation-designer` skill (`edzet-default-for: "presentation"`). Disabling preserves core decks & `core:edzet`. |
| Design Studio | `design-studio` | Enabled | `design-studio` skill for editable single-artboard graphics (0 permissions). |
| Moodboard Designer | `moodboard-designer` | Enabled | `moodboard-designer` skill for editable Canvas mood boards (0 permissions). |
| Writing Styles | `writing-styles` | Enabled | `writing-styles` skill (registers & tones). |
| Dhivehi & Thaana | `dhivehi-thaana` | Enabled | `dhivehi-thaana` skill. |
| Plugin Builder | `plugin-builder` | Enabled | `plugin-builder` skill for AI plugin authoring. |
| Workspace Organizer | `workspace-organizer` | Enabled | `workspace-organizer` skill. |
| Writing Assistant | `writing-assistant` | Enabled | `writing-assistant` skill. |
| OpenRouter | `openrouter` | Enabled | OpenRouter AI provider (chat, inline, images), model list, quota, settings page (Keychain key, base URL, site URL/title, Test/Refresh). Disabling keeps key. |
| OpenRouter Voice | `openrouter-voice` | Enabled | Cloud STT via OpenRouter audio LLMs (default `google/gemini-3.8-flash`, Dhivehi Thaana + multilingual) & STT models (`api.voice.registerProvider`); isolated Keychain key, global HTTPS base URL, 0 startup calls. |
| Whisper Voice | `whisper-voice` | Enabled | Offline WASM Whisper ONNX STT (`tiny`, `tiny.en`, `base`, `small`) via `api.voice.registerProvider` + settings page. |
| Reading Time & Stats | `reading-stats` | Opt-in | Status item (`replacesCoreSlot: 'document-stats'`), Stats panel, `/stats`, `/reading-time`, `reading_stats` tool. |
| Callouts & Admonitions | `callouts` | Opt-in | `[!NOTE]`/`[!TIP]`/`[!IMPORTANT]`/`[!WARNING]`/`[!CAUTION]` cards (canvas, chat, HTML view, HTML/PDF exports); `/callout`, `/tip`, `/warning`. |
| Table of Contents | `toc-generator` | Opt-in | `/toc` and `generate_toc` tool. |
| Editorial Theme | `editorial-theme` | Opt-in | Serif canvas style + publication CSS (`html:css` priority `5`). |
| Read Aloud | `read-aloud` | Opt-in | Offline WASM Kokoro-82M v1.0 TTS: status item, player panel, commands (`Read Document`, `Read Selection`, `Pause / Resume`, `Stop Read Aloud`), sentence mark, settings page. English only (skips Thaana). |
| Screen Recorder | `recorder` | Opt-in | macOS screen recorder for Edzet demos: Retina 60 fps capture, dual audio tracks, event markers, auto-trim, vertical auto-follow export, Studio tab, sidebar panel, and `edzet_recorder_*` MCP tools. |

### Data Notebook

Choose **Files → Add → Data Notebook** and **Run All** to try the four-cell quarterly review. Opening a notebook displays saved results without executing code. **Shift+Enter** runs one cell. **Cmd/Ctrl+S** saves source and outputs together as version 1 JSON. Use **Clear Outputs** before sharing a notebook containing private data. This leaves the database intact.

- **SQLite Schema** lists tables, column types and row counts for Data Notebook's vault-scoped database. **Import CSV/JSON** creates a table named after the file, preserving existing tables. Use a CSV with unique headers or a JSON array of flat objects, up to 4 MiB, 100 columns and 10,000 rows. **Add query** inserts an editable SELECT. SQL cells support a batch of statements with a final query. The editor fetches up to 2,000 rows and displays 50 at a time. Sorting changes the view only.
- Go and Python cells receive earlier outputs in `input.cells`, the previous output in `input.prev` and the most recent successful table in `input.table`. Return JSON, text, or an object with `table`, `kpis`, static `svg` or `json`. The starter passes ordered rows to the packaged helpers. Go reports sample statistics and charts the first 12 numeric rows. Python projects the next period from mean growth, using only the standard library.
- Go and SQLite work offline immediately. Install Python in **Settings → Runtimes** when needed. Review code before running a notebook. Custom Python requires confirmation because native scripts can access files, processes and the network with your OS permissions. The plugin requests no network capability.
- AI Chat can query the same isolated database using `notebook_sql_query` with one SQL statement and a `params` array for positional placeholders. The `notebook_analyze_go` tool accepts ordered `rows`, a numeric `column` and a `label` column, or a parsed `notebook` for a cell inventory. It also works in standalone `edzet mcp` without opening an editor.

### On-demand runtimes (Browser, Read Aloud, Whisper Voice)

None bundle binaries/weights in the installer; all verify pinned **SHA-256** checksums before use:
- **Browser:** **Settings → Browser** (or Browser view) installs a pinned CEF archive atomically into `<appData>/browser-runtime/`. Persistent profiles live in `<appData>/browser-profiles/` (never in vaults); `incognito` is ephemeral; MCP never auto-downloads.
- **Read Aloud:** Prompts before first read; downloads 8-bit Kokoro-82M v1.0 ONNX, single-threaded ONNX Runtime Web (no `SharedArrayBuffer`), English phonemizer, and voice (~104 MB) via `downloadToData`/`jobs.run` into `<appData>/plugins-data/read-aloud/` (web worker + Web Audio).
- **Whisper Voice:** Prompts before first dictation; downloads single-threaded WASM SIMD ONNX Runtime Web, tokenizer, and quantized Whisper encoder/decoder (~58 MB `tiny`; also `tiny.en`/`base`/`small`) into `<appData>/plugins-data/whisper-voice/` (web worker). Covers 99 languages (no Dhivehi `dv`; use `openrouter-voice` or third-party `voice:provider`).

## Plugins Studio

Open **Plugins** to inspect installed plugins, bundled examples and tools. [Plugins Studio](../site/public/img/ui/plugins.png) shows each plugin’s files, permissions, hooks, UI, jobs, disk usage, activation time and diagnostics. Test a command or tool, edit and reload local code, preview a GitHub update or pin a ref. Use [Review & Enable](../site/public/img/ui/trust.png) to inspect access before granting trust.

### Standalone skills and plugin skills

For reusable instructions, open full-screen **Settings → Skills** and use [Skill Writer](../site/public/img/ui/writer.png) or choose **Export → Save as Skill** in a Markdown document. [Discover Skills](../site/public/img/ui/skills.png) offers ten offline Work Essentials and live skills.sh search. Review instructions and companion files before installing. Standalone skills are editable across projects and need no plugin manifest.

A plugin can also ship `skills/<name>/SKILL.md`. Disabling the plugin hides its skills. For example, `design-studio` guides single-artboard social graphics and `moodboard-designer` guides Canvas moodboards. Both request zero permissions. The Design and Canvas editors remain available when those skills are disabled. See [AI runtime](AI_RUNTIME.md) for skill precedence and discovery.

## Folder and manifest (`edzet-plugin.json`)

A package contains `edzet-plugin.json` and `index.js`. Optional files include `styles.css`, `*.wasm`, `*.go`, `*.py`, `*.R`, `skills/<name>/SKILL.md`, `decks/{themes,layouts,starters}/*.json`, `templates/*.{json,md}`. Edzet serves plugin assets from `/edzet-plugins/<id>/`. Unknown top-level keys warn in Plugins Studio.

| Field | Req | Rules |
| --- | --- | --- |
| `id` | Yes | `^[a-z0-9][a-z0-9_-]{0,63}$`. |
| `name` | Yes | 1–80 chars, single line. |
| `apiVersion` / `minEdzetVersion` | No | `apiVersion: 1` (Plugins 3.0 is additive); minimum Edzet version to enable. |
| `version`, `description`, `author`, `icon` | No | `version` defaults to `0.0.0`; `icon` is a `@lucide/svelte` name. |
| `kind`, `entry`, `styles` | No | `extension` (default) or `theme`; `.js`/`.mjs` (default `index.js`); ≤ 16 `.css` files. |
| `permissions`, `dependencies` | No | Capabilities below (unknowns fail load); plugin IDs that must enable first. |
| `settingsSchema` | No | Typed fields: `string`, `boolean`, `number`, `select`, `color`, `multiline`, `secret` (uses `api.secrets`). |
| `documentKinds` | No | Document subtypes: `{ id, label, icon?, defaultTemplate?, frontmatterDefaults?, preferredView? }`. |
| `fileFormats` | No | Standalone vault files with `id`, `label`, `extensions`, optional `defaultExtension`, `icon`, `binary` and `description`. See below. |
| `theme` | No | `{ label?, tokens?, lightTokens?, darkTokens?, fonts? }`. |
| `decks` | No | `{ themes?, layouts?, starters? }` JSON-only slide packs (`plugin:<id>:<stem>`, 0 extra permissions, no CSS/code/remote URLs). |
| `headlessTools` | No | Tools runnable in standalone `edzet mcp` without a window (incl. `wasm`). |
| `isolation` | No | **Retired** (ignored with deprecation warning). |

## Permissions (18)

Every call verifies plugin liveness and manifest permissions; Go re-checks database, runtime, storage, network and vault access per session.

| Permission | Grants |
| --- | --- |
| `editor:read` | `editor.{getActiveDocument,getContent,getSelection(s),getBlocks,getActiveBlock,getStats}`, `document.get*`, `slides.get*`, `sheets.{get*,readRange}` |
| `editor:write` | `editor.{setContent,replaceSelection,insertAtCursor,replaceRange,openDocument,scrollTo*,set/clearDecorations,registerInputRule/Suggester/Keymap}`, `document.{set,delete}Meta`, `slides.{insertSlide,updateSlide,setDesign}`, `sheets.setCellValues` |
| `workspace:read` | `workspace.{listDocuments,getDocument,listFolders,searchDocuments,listRevisions,listTemplates,listDocumentKinds}`, `index.{query,getDocument,listFolders}`, `links.*`, `tags.*`, `tasks.list`, scoped file reads |
| `workspace:write` | `workspace.{create/update/delete/duplicate/moveDocument,create/renameFolder,createRevision,applyTemplate,registerDocumentKind}`, file creation and writes |
| `media:read` / `media:write` | `workspace.{listMedia,mediaUrl}`, `index.listMedia` / `workspace.{importMedia,deleteMedia}` |
| `ai:tools` / `ai:hooks` | `ai.register{Tool,InlineAction,ChatCommand,ContextProvider,MessageAction}` / any `ai:*` hook |
| `ai:provider` / `voice:provider` | `ai.registerProvider` / `voice.registerProvider` |
| `ui:css` | `ui.injectCSS`, manifest `styles`, theme tokens |
| `ui:chrome` | All `ui.register*`, `activateTab`, `openModal`, `confirm`, `showQuickPick`, `notify`; `commands.*`; `editor.registerFileFormatEditor` (also needs `workspace:read`), `editor.register{BlockRenderer,BlockProcessor,HoverProvider,GutterProvider,FoldProvider,InlineWidget}`; `io.*`; `search.registerProvider` |
| `database` | `db.{query,exec,transaction,migrate,info,close}` in the plugin’s own isolated SQLite databases |
| `runtime:go` | `runtime.runGo` and packaged headless `go` tools |
| `runtime:python` | `runtime.runPython` using Edzet-managed Python |
| `runtime:r` | `runtime.runR` using Edzet-managed R |
| `storage` / `network` | `{storage,settings,secrets,data}.*` / `net.{request,stream,connectWebSocket}`, `net.downloadToData` (+ `storage`), `oauth.authorize` |

No permission needed: `api.jobs`, `api.voice.getState()`, non-AI hooks, slash `context.insert`, selection `context.replace`.

## `EdzetPluginAPI`

Exact TypeScript definitions: `frontend/src/lib/plugins/types.ts` (published as `@edzet/plugin-types`).

- **`api.plugin` / `hooks` / `document`:** `{ id, name, version, permissions }`; `addAction`, `addFilter`, `doAction`, `applyFilters`, `applyFiltersSync`; `document.{getMeta,getAllMeta,setMeta,deleteMeta}` (`meta.<plugin-id>` frontmatter).
- **`api.editor`:** Read/write + interactive surface (`registerBlockProcessor(lang, proc)` with live DOM & `renderStatic` for exports—`registerBlockRenderer` deprecated; `registerSuggester`, `registerHoverProvider`, `registerGutterProvider`, `registerFoldProvider`, `registerInlineWidget`, `registerKeymap`). Writes return `false` under AI edit lock; suggesters/keymaps avoid IME; core chords (`Mod+S`, `Mod+K`, `Mod+P`, `Mod+\`) never reach plugin keymaps.
- **`api.slides` / `api.sheets` / `api.commands`:** Slides `getActiveSlide`, `getSlides`, `insertSlide`, `updateSlide` (`layout`, `variant`, `section`, `slots`), `getDesign`, `setDesign` (`themeId`, `theme`, `sections`, `layouts`), `listDesigns(search?)` (read-only merged catalog). Sheets `getWorkbookSummary`, `getActiveSheet`, `getSelectionRange`, `readRange`, `setCellValues` (≤ 20,000 cells/call). Commands `registerSlashCommand`, `registerCommand` (`shortcut?`, `category?`, `when?`).
- **`api.ui`:**
  - Views/panels: `registerWorkspaceTab` (after Docs/Slides/Sheets), `registerPage`, `activateTab`, `registerSettingsTab` (settings+secrets), `registerMastheadButton`, `registerDocumentView` (`replace`/`split`; `modes` for Slides/Sheets), `registerPanel` (right panels share the single right sidebar with Chat—rail icon, `show()`/`hide()`/`toggle()`, dynamic `update({ title?, tooltip?, icon?, badgeText?, tone?, active? })`, `defaultVisible` never steals Chat's sidebar; left panels dock beside Files).
  - Chrome/dialogs: `registerSelectionAction`, `registerExportFormat`, `registerContextMenuItem`, `registerSidebarBadge`, `registerStatusItem` (left/right, priority, `modes`, `replacesCoreSlot: 'document-stats'`), `registerActivityIndicator` (live pill in the top workspace bar beside working agents with `label`, `tooltip`, `icon`, `tone`: `'default' | 'accent' | 'danger'`, `visible`, `active`, `onClick`, up to 3 inline `actions`, and handle `update()`/`dispose()`), `openModal`, `confirm`, `showQuickPick`, `notify`, `openExternal(url)` (`http`/`https`), `injectCSS(css, { scope? })` (sanitized; drops core-chrome rules).
  - `registerCreditBalance({ id, label, read })` (`ui:chrome`): independent Usage row without `ai:provider`, read on register/refresh; return `{ balance: { amount, currency } }` (major units, 3-letter ISO 4217) or `{ balance: { amount, unit } }` (≤ 32 chars), `{ permissionsUnavailable: true }`, or `{ unavailable: string }`. Keep `id` stable; returns disposer (AI providers use `quota()` instead).
- **`api.ai`:** `registerTool` (MCP `edzet_plugin_<id>__<name>`, hybrid/full, progress), `registerInlineAction`, `registerChatCommand`, `registerContextProvider`, `registerMessageAction` (user/model-triggered only).
  - `registerProvider(def)` (`ai:provider`, + `network` if remote; ≤ 4/plugin; harness `p.<plugin-id>.<provider-id>`, `openrouter` reserved): `id`, `name`, `description`, `icon`/`iconSvg` (`monochrome`), `settingsTab`, `defaultModel`, `status()`, `listModels()`, `quota?()`, `run(req, ctx)`, `generateImage?(req, ctx)`. Stream via `ctx.emitText`/`emitThinking`; invoke granted tools via `ctx.callTool` (results: `ok`, `text`, optional PNG/JPEG data-URL `images`—forward to vision models, exclude from activity text); call `ctx.heartbeat()`; honor `ctx.signal`. `quota()` returns `{ balance: { amount, currency | unit }, windows? }` (0/negative valid), `{ permissionsUnavailable: true }`, or `{ unavailable: string }` without raw credentials/responses.
  - Image models can advertise `supportsImageOutput` (or `image`), `imageEdit` for image input and output, and `supportsImageConfig`. Optional `request.imageOptions` carries `aspectRatio`, `imageSize` (1K, 2K, 4K or 8K where supported), `quality`, `background`, `count` (1–4), `seed` and `editMode`. Return `{mime,data}` for the first image and optionally `images` with all variants including the first and `text` for model notes. Use base64 PNG, JPEG or WebP. Honor the abort signal between requests.
- **`api.voice`:** `registerProvider(def)` (`voice:provider`, ≤ 4/plugin): `id`, `name`, `description`, `icon`/`iconSvg`, `settingsTab`, `local` (`Offline` tag), `defaultModel`, `languages`, `status()`, `listModels?()`, `prepare?(ctx)`, `transcribe(audio, opts, ctx)` and/or `startSession(opts, ctx)`. Host owns mic, 16 kHz mono PCM, lazy 16-bit WAV (`audio.toWav()`), Chat composer UI (`Mod+Shift+M`), and insertion (`target: 'chat'`). `getState()` returns `{ active, phase, providerKey }`.
- **`api.io` / `storage` / `settings` / `secrets` / `data`:** `io.{registerImporter,registerPublisher}`; `storage.{get,set,patch,delete,reset}` (`scope: 'global'|'vault'`); `settings.{get,getAll,set,onChange}`; `secrets.{get,set,delete,has,keys}`; `data.{readText,readBytes(offset,length),writeText,writeBytes,readStream,writeStream(expectedSha256),stat,list,mkdir,delete,rename,usage}` (`global` 4 GiB, `vault` 512 MiB, 10,000 entries, 16 levels/scope).
- **`api.net` & `api.oauth`:** `net.{request(≤32 MiB),stream,connectWebSocket,downloadToData(expectedSha256,progress)}` (defaults/plugin: 120 req/min, burst 30, 6 concurrent, 4 WebSockets); `oauth.authorize({ authUrl, clientId, scopes?, redirect?, tokenUrl?, extraParams? })` (PKCE S256, 5 min).
- **`api.workspace` / `index` / `links` / `tags` / `tasks` / `search` / `jobs`:** Vault CRUD + read-only index (`index.{query,getDocument,listFolders,listMedia}`, `links.{getOutgoing,getBacklinks,getUnresolved,getGraph}`, `tags.{list,documentsByTag}`, `tasks.list`) + `search.registerProvider` + `jobs.{every(≥5s,≤8),once,run(≤3,30m)}` (prefer over `setInterval`/`setTimeout`).

## Plugin databases

Declare `database` for `api.db`. Go chooses each SQLite path and blocks attachments. The API cannot access Edzet’s core database or another plugin’s files. The `storage` permission is independent.

The default database is `main` in global scope. Use vault scope for data that should travel with an open vault, such as a lookup table for a custom file editor.

```js
const opts = { scope: 'vault', name: 'catalog' }
await api.db.migrate([{
  version: 1, name: 'Create catalog',
  sql: [
    'CREATE TABLE items(id TEXT PRIMARY KEY, title TEXT NOT NULL)',
    'CREATE INDEX items_title ON items(title)'
  ]
}], opts)
await api.db.transaction([
  { sql: 'INSERT OR REPLACE INTO items VALUES (?, ?)', params: ['a', 'First'] },
  { sql: 'INSERT OR REPLACE INTO items VALUES (?, ?)', params: ['b', 'Second'] }
], opts)
const { rows, truncated } = await api.db.query(
  'SELECT id, title FROM items WHERE title LIKE ? ORDER BY title', ['F%'], opts)
```

- `query(sql, params?, opts?)` returns `{ columns, rows, truncated }`. Rows are objects keyed by column name. Give duplicate columns distinct aliases. Page through large results with an explicit order and limit.
- `exec(sql, params?, opts?)` returns `{ rowsAffected, lastInsertRowId }`. Use one SQL statement per string and bind values with positional `?` parameters. Never interpolate input. Database attachment, extensions, transaction control, vacuum and configuration changes are blocked.
- `transaction(statements, opts?)` returns `{ results }` in statement order and rolls back the entire batch on failure. `migrate(migrations, opts?)` accepts positive increasing `version` numbers, optional `name`, and `sql` as one string or an array. It atomically applies versions above the current one and returns `{ applied, schemaVersion }`. Leave the internal `_edzet_migrations` table alone.
- `info(opts?)` returns `{ name, scope, sizeBytes, tables, schemaVersion }` with logical size including committed WAL pages and the latest migration version, initially zero. `close(opts?)` releases the handle. The next call reopens it. Uninstall removes global databases and retains vault databases.
- Options are `{ scope?: 'global' | 'vault', name?, timeoutMs?, maxRows? }`. Names match `^[a-z0-9][a-z0-9_-]{0,31}$` excluding reserved device names. Each scope allows four databases per plugin, each up to 512 MiB globally or 128 MiB in a vault. SQL strings have a 512 KiB limit. Batches allow up to 1,000 statements. Queries return at most 10,000 rows and 8 MiB of JSON. Operations default to 5 seconds, capped at 30 seconds.

## Script runtimes

Declare only the languages you use. Any one of `runtime:go`, `runtime:python`, or `runtime:r` enables `api.runtime.status()`. It returns `go`, `python`, and `r` entries with `ready`, `installed`, `builtin`, and `libraries` (installed IDs). This inventory includes built-in packages, curated libraries, and user-approved PyPI and CRAN packages (Python IDs are lowercase with runs of dots, underscores, or hyphens normalized to one hyphen; R IDs preserve case). Only the user can install missing runtimes or approve packages in [Settings → Runtimes](../site/public/img/ui/runtimes.png); plugins have no installation API. Go runs a built-in sandboxed subset without host imports. Managed Python and R have separate installations and environments, but their scripts can access files, the network, and processes as the current user.

```js
const result = await api.runtime.runGo({
  code: 'println("Calculating"); return sum(input["values"]) * args[0]',
  input: { values: [2, 4, 6] }, args: [2]
})
if (!result.ok) throw new Error(result.error)
// result.value is 24. result.stdout contains the printed line.
```

For a managed runtime, choose the matching implementation and pass data separately from code. Both versions below return the sum of the input values.

```js
const input = { values: [2, 4, 6] }
const result = await api.runtime.runPython({ code: 'sum(input["values"])', input })
if (!result.ok) throw new Error(result.error)
```

```js
const input = { values: [2, 4, 6] }
const result = await api.runtime.runR({ code: 'sum(unlist(input$values))', input })
if (!result.ok) throw new Error(result.error)
```

- `runGo`, `runPython`, and `runR` take `{ code?, file?, input?, args?, timeoutMs? }`. Provide either inline code or a relative package file (`.go`, `.py`, `.R`). Use JSON data in `input` and an array in `args`. Keep source fixed and pass untrusted data as input. Go accepts expressions and statement bodies in the built-in subset. Python and R use the last expression. For example, use `input["values"][0] + args[0]` in Python or `input$values[[1]] + args[[1]]` in R.
- Results contain `ok`, `lang`, `runtimeMs` and, where applicable, `value`, `matrix`, `stdout`, or `error`. Check `ok` even after the promise resolves. Missing permissions, invalid requests and concurrency violations reject the call.
- Each plugin can run three scripts at a time. Source is limited to 512 KiB, input and arguments together to 4 MiB, and output to 4 MiB. The timeout defaults to 5 seconds with a maximum of 30. Unloading cancels running scripts.

### Headless Go tools

To run a calculation from standalone `edzet mcp` without opening a window, merge these fields into the manifest. Preserve other permissions the plugin uses.

```json
{
  "permissions": ["runtime:go"],
  "headlessTools": [{
    "name": "total",
    "description": "Sum values",
    "handler": "go",
    "file": "tools/total.go",
    "inputSchema": {
      "type": "object",
      "properties": { "values": { "type": "array", "items": { "type": "number" } } },
      "required": ["values"]
    }
  }]
}
```

Save `sum(input["values"])` in `tools/total.go`. Edzet passes tool arguments as `input` to the Go sandbox and returns the value as JSON (512 KiB limit).

## Standalone vault files

Choose `documentKinds` with `preferredView` for Markdown subtypes. For a format that owns every byte, declare up to 32 `fileFormats` in `edzet-plugin.json`. This example opens plain UTF-8 task lists.

```json
{
  "id": "checklists",
  "name": "Checklists",
  "permissions": ["ui:chrome", "workspace:read", "workspace:write"],
  "fileFormats": [
    { "id": "tasks", "label": "Checklist", "extensions": [".todo"], "icon": "ListChecks" }
  ]
}
```

Register the editor in `index.js`. The plugin controls input and scrolling in the central canvas. Files and Chat remain available.

```js
export function activate(api) {
  api.editor.registerFileFormatEditor('tasks', {
    createInitialContent: () => '',
    async mount(container, ctx) {
      const field = document.createElement('textarea')
      field.style.cssText = 'width:100%;height:100%;resize:none'
      field.dir = 'auto'
      field.value = await ctx.file.readText()
      ctx.signal.throwIfAborted()
      container.append(field)
      field.addEventListener('input', () => ctx.setDirty(true), { signal: ctx.signal })
      return {
        serialize: () => field.value,
        reload(bytes) { field.value = new TextDecoder().decode(bytes) },
        dispose() { field.remove() }
      }
    }
  })
}
```

- Give each format a unique `^[a-z][a-z0-9_-]{0,47}$` ID and a single-line label of 1–60 characters. A Lucide icon and a plain description of up to 240 characters are optional. Use 1–8 extensions of up to 48 characters each. Edzet adds the leading dot and lowercases them. Compound suffixes such as `.canvas.json` work. Core, import, export, media and database suffixes are reserved. The first registration owns the suffix. Overlapping claims are rejected together and diagnosed in Plugins Studio. Disable the owner and reload the other plugin to transfer ownership.
- `ui:chrome` and `workspace:read` allow registration and opening. Add `workspace:write` for the Add menu, saving, rename, move and delete. `defaultExtension` must be listed and defaults to the first extension. Creation passes `{ path, name, extension, formatId, binary }` to `createInitialContent` and writes exactly the returned string or `Uint8Array`, or zero bytes when omitted. Existing names retain their extension and case. Set `binary: true` for arbitrary bytes. The file limit is 16 MiB.
- `ctx.file` exposes the same metadata plus a live `revision`. `readBytes()` and `readText()` read the mounted snapshot. `writeBytes(bytes, expectedRevision?)` and `writeText(text, expectedRevision?)` default to its revision and return `{ revision, size, modTime }`. No method accepts another path. `onExternalChange(callback)` reports observed disk revisions (empty if removed) and returns a disposer.
- Call `ctx.setDirty(true)` on each edit. Cmd/Ctrl+S, `ctx.requestSave()`, navigation and close use `serialize()` or, alternatively, a `save()` that awaits a handle write. A newer edit keeps the draft dirty. Failed saves block navigation. Retry, explicitly overwrite a conflict, reload from disk or save a recovery copy through the native dialog. Reload calls `reload(bytes, revision)` or remounts the editor.
- Release timers and listeners on abort and in `dispose()`. The registration returns a disposer. Unloading removes bindings. Edzet keeps recoverable unsaved bytes in memory and retains the editor if serialization fails. A disabled or failed editor shows metadata and a link to Plugins Studio. Uninstalling leaves vault files on disk. They are discoverable again when a matching manifest is installed. Keep private plugin state in `api.data`.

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
| `html:css` | Filter | Publication CSS `{ documentId, purpose, format? }` (when HTML Design is enabled; HTML view + HTML/PDF export). |
| `html:head` | Filter | Extra `<head>` tags for all HTML/PDF exports (scripts/handlers stripped; `<meta>` & canonical `<link>` kept). |
| `export:before` / `export:after` | Filter / Action | `{ documentId, format, title, content, htmlCss }` (`false`/`{ cancel: true }` cancels) / `{ documentId, format, path, filename }`. |
| `media:beforeImport` / `media:afterImport` | Filter / Action | `{ filename, data }` / `{ filename, path }`. |
| `theme:change` | Action | `{ mode, themeId }`. |
| `ai:prompt`, `ai:response`, `ai:reviewWarnings` | Filter | Require `ai:hooks`. |
| `ai:runStart`, `ai:toolCall`, `ai:chatResponse`, `ai:runEnd` | Action | Require `ai:hooks`. |
| `voice:start`, `voice:stop` | Action | `{ providerKey, pluginId, providerId, model, language, target }`; stop adds `durationMs`, `reason` (`user`/`silence`/`maxDuration`/`cancel`/`error`). |
| `voice:beforeInsert` / `voice:transcript` | Filter / Action | `{ text, language, providerKey, pluginId, providerId, target }` (`false`/`null`/`{ cancel: true }` suppresses); action adds `inserted`. |

**`html:css` priority bands** (filters prepend so lower numbers sit deeper and saved doc design wins): `0`–`4` resets, `5` theme packs (`editorial-theme`), `10` default (`callouts`), `20`+ overrides.

## Exports

- `registerExportFormat` returns string, `Uint8Array`, `ArrayBuffer`, `Blob`, or `{ content, filename? }` (binary via native dialog, ≤ 16 MiB).
- HTML & PDF export pipeline: `markdown:beforeRender` → block processors (`renderStatic`) → `markdown:afterRender` → frontend sanitize → `html:css` → `html:head` → Go `export.SanitizeHTML` (`internal/export/sanitize.go`). Markdown/DOCX run `markdown:beforeRender` only.

## Theme packs, content packs, vault plugins and headless tools

- **Theme packs** (`kind: "theme"`): declare `theme` tokens + `styles`; only one active at a time (others' styles & `html:css` off).
- **Content packs:** Any enabled plugin may ship `templates/`, `decks/{themes,layouts,starters}/*.json` (JSON-only slide packs, `plugin:<id>:<stem>`, 0 permissions, no CSS/code/remote URLs), and `skills/<name>/SKILL.md` (optional `metadata: { edzet-default-for: "<kind>" }` to auto-enable for chats on that kind).
- **Vault plugins:** `<vaultRoot>/.edzet/plugins/`, start disabled; per-vault enable overrides & vault storage supported for any plugin.
- **Headless tools:** Standalone `edzet mcp` without a window: `template`, `word_count`, `reading_stats`, `json_transform`, `frontmatter_read`, `index_query`, `link_graph`, `task_list`, `data_read`, `go` (packaged Go scripts with `runtime:go`), and `wasm` (Go-hosted WASM with memory/time caps, Edzet-only host imports).

## Compatibility & `@edzet/plugin-types`

- Edzet preserves existing documents and their `html_css`, `style_id` and `meta.<pluginId>` fields. Older manifest names, asset paths, vault skill folders and `apiVersion: 1` remain supported.
- `packages/plugin-types/` provides `index.d.ts` + zero-build `starter/`. After editing `frontend/src/lib/plugins/types.ts`, run:

```bash
npm run generate --prefix packages/plugin-types && node packages/plugin-types/scripts/sync.mjs --check
```
