# Edzet Plugins 3.0

An Edzet plugin is a folder with a manifest (`edzet-plugin.json`) and a JavaScript ES module, plus optional CSS, WASM, templates and Agent Skills. Edzet loads the module, calls `activate(api)` and hands it one `EdzetPluginAPI`: hooks, editor and Slides/Sheets access, workspace tabs, panels, document views, settings pages, AI tools, outbound networking, its own files on disk, secrets, OAuth sign-in, the vault index and background jobs.

> **Trust on enable.** Edzet follows Obsidian's model: every plugin runs in one host runtime, inside the Edzet webview, and you decide whether to trust it when you enable it. Third-party, local and AI-built plugins start disabled, and enabling one shows what it can do and what Edzet blocks. Confinement is enforced in Go, not in the webview. See [PLUGIN_SECURITY.md](PLUGIN_SECURITY.md).

---

## Values Edzet does not breach

Every plugin API keeps these. A plugin cannot opt out of any of them.

1. **The Files sidebar is strictly Docs, Slides and Sheets.** Plugins never add other file types to it. A plugin's own artifacts (models, boards, datasets) live in `api.data` and show in the plugin's own tab, panel or view.
2. **Wails Core Capability Gate.** The Wails bridge answers only Edzet's own frontend bundle. Plugin code cannot call bound Go services directly, so it cannot start chat or inline AI runs, install or enable plugins, or change core settings.
3. **Safe Mode.** A crash guard starts Edzet with third-party plugins paused after two unhealthy starts, and you can ask for Safe Mode yourself. Every plugin also has an instant off toggle.
4. **Outbound-only, rate-limited `api.net`.** Plugins make outbound HTTP, SSE and WebSocket requests through Go. They cannot listen on a port or accept inbound requests. Go enforces request rate, concurrency, response size and timeouts per plugin.
5. **OS Keychain `api.secrets`.** Secrets live in the operating system's secure storage, per plugin, and are stripped from logs, toasts and AI tool results. They never go into `plugins.json` or vault files.
6. **`os.Root`-confined `api.data`.** Each plugin has its own folders: `<appData>/plugins-data/<pluginId>/` (global) and `<vaultRoot>/.edzet/plugins/<pluginId>/` (per vault). Symlinks, `..` and host paths are refused in Go. No plugin can read another plugin's files or secrets.
7. **PKCE `api.oauth`.** OAuth 2.0 sign-in opens in the system browser. Go owns the one-request loopback listener and the `edzet://` callback; the plugin never binds a port.
8. **Read-only `api.index`.** Links, backlinks, tags, tasks and frontmatter come from Edzet's index. Plugins never run SQL or touch the SQLite files; every document change goes through Edzet's domain services.
9. **Tracked `api.jobs`.** Schedules and long tasks are capped and stopped by Edzet when the plugin is disabled, reloaded or removed.
10. **Additive UI only.** Dynamic workspace tabs sit after Docs, Slides and Sheets, never in place of them. `documentKinds` are Document subtypes: still portable `.edzet` Markdown files. Custom Settings pages, the interactive editor surface (suggesters, hover cards, margin marks, folds, inline widgets, keymaps, live blocks) and Slides/Sheets parity all yield to typing, IME composition and the AI edit lock, and all are removed completely on teardown.
11. **No sandbox mode, no process execution, no AI control.** `isolation: "sandbox"` is retired: the field is ignored with a deprecation warning. Plugins cannot spawn OS processes or shell commands, and cannot auto-invoke Edzet Chat, inline AI runs or the AI CLIs. They can register tools, context providers and user-triggered actions, and call their own external APIs through `api.net`.

---

## Bundled plugins (17)

Edzet ships **17 bundled plugins**. **12 are enabled by default**: 8 own the 8 default Agent Skills (including `slide-design`, which ships declarative deck themes, layouts, starters and the `presentation-designer` skill), one adds the OpenRouter AI provider, one adds OpenRouter Voice cloud dictation, one adds offline Whisper Voice dictation, and one adds the embedded Edzet Browser; **5 are opt-in starters**. Bundled plugins cannot be removed or edited in place. Read their files in Plugins Studio or with `edzet_read_plugin_file`: they are working examples of the public API and use nothing else.

| Plugin | ID | Default | Adds |
| --- | --- | --- | --- |
| Browser | `browser` | Enabled | Embedded Chromium browser in a workspace tab or side pane, with isolated profiles (`default`, named persistent profiles, and ephemeral `incognito`), zoom, find-in-page, Take Control / Hand Back, a `Settings → Browser` page, and the 11 plugin-gated `edzet_browser_*` MCP tools. Downloads its Chromium runtime on demand. Turning it off tears down active tabs and hides the browser MCP tools without deleting the installed runtime or user profiles. |
| HTML Design | `html-design` | Enabled | The HTML view and CSS editor (a document view that Edzet host-mounts its designer into), the masthead HTML toggle, the Design inline action, designed PDF export, the saved design as the base of HTML exports, the `edzet_get_document_design` / `edzet_update_document_design` MCP tools and the `document-designer` skill. Turning it off hides all of these and keeps every saved `html_css`. |
| Slide Design | `slide-design` | Enabled | Declarative presentation design packs (`decks/themes/*.json`, `decks/layouts/*.json`, `decks/starters/*.json`) and the `presentation-designer` Agent Skill (`metadata: { edzet-default-for: "presentation" }`). Turning it off removes the pack themes, layouts, starters and skill while keeping core presentations and the `core:edzet` fallback theme working. |
| Moodboard Designer | `moodboard-designer` | Enabled | The `moodboard-designer` Agent Skill for editable Canvas mood boards. It needs no plugin permissions. |
| Writing Styles | `writing-styles` | Enabled | The `writing-styles` Agent Skill: registers and tones. |
| Dhivehi & Thaana | `dhivehi-thaana` | Enabled | The `dhivehi-thaana` Agent Skill. |
| Plugin Builder | `plugin-builder` | Enabled | The `plugin-builder` Agent Skill for writing plugins with AI. |
| Workspace Organizer | `workspace-organizer` | Enabled | The `workspace-organizer` Agent Skill. |
| Writing Assistant | `writing-assistant` | Enabled | The `writing-assistant` Agent Skill. |
| OpenRouter | `openrouter` | Enabled | The OpenRouter AI provider for chat, inline actions and images, with its model list, quota and settings page (API key in secure storage, base URL, optional site URL and app title, Test and Refresh models). Turning it off removes the provider and keeps the saved key. |
| OpenRouter Voice | `openrouter-voice` | Enabled | Cloud speech-to-text through OpenRouter's audio-capable multimodal LLMs (default `google/gemini-3.8-flash`, supporting Dhivehi in Thaana script and multilingual speech) and dedicated speech-to-text models via `api.voice.registerProvider`, with its own isolated Keychain API key, global-only HTTPS base URL, and settings page. Zero network calls happen at startup; audio is sent only while dictating with OpenRouter Voice selected. |
| Whisper Voice | `whisper-voice` | Enabled | Offline speech-to-text powered by OpenAI Whisper ONNX models (`tiny`, `tiny.en`, `base`, `small`) running locally in WebAssembly via `api.voice.registerProvider`, plus its own settings page for model and language management. Turning it off removes the provider and hides host dictation controls when no other voice provider is enabled. |
| Reading Time & Stats | `reading-stats` | Opt-in | A status item that replaces Edzet's own counts (`replacesCoreSlot: 'document-stats'`), a Stats panel, `/stats` and `/reading-time`, and the `reading_stats` AI tool. |
| Callouts & Admonitions | `callouts` | Opt-in | Callout cards for `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]` and `[!CAUTION]` blockquotes on the canvas, in chat, in the HTML view and in HTML and PDF exports, plus `/callout`, `/tip` and `/warning`. |
| Table of Contents | `toc-generator` | Opt-in | `/toc` and the `generate_toc` AI tool. |
| Editorial Theme | `editorial-theme` | Opt-in | A theme pack: a serif reading style for the canvas and matching publication CSS at the theme priority (`html:css`, priority 5). |
| Read Aloud | `read-aloud` | Opt-in | Reads the open document or the selection aloud with Kokoro-82M v1.0, running on this computer in WebAssembly: a status item, a player panel (voice, speed, play, pause, stop, previous and next sentence), the `Read Document`, `Read Selection`, `Pause / Resume` and `Stop Read Aloud` commands, a mark on the sentence being read and its own settings page. Kokoro v1.0 reads English; Dhivehi (Thaana) is skipped with a notice. |

### Browser downloads its engine on demand

Browser ships no Chromium binary in the Edzet installer. Opening **Settings → Browser** (or choosing Install in the Browser view) downloads a pinned, platform-specific Chromium Embedded Framework (CEF) runtime archive from official Edzet releases, verifies its SHA-256 checksum, and installs it atomically into `<appData>/browser-runtime/`. Persistent browser profiles live under `<appData>/browser-profiles/` (never inside a vault), while the `incognito` profile is strictly ephemeral. MCP calls never download the engine automatically.

### Read Aloud and Whisper Voice download their engines on demand

Neither Read Aloud nor Whisper Voice bundles model weights.

- **Read Aloud** asks before its first read, then downloads the 8-bit Kokoro-82M v1.0 ONNX model, ONNX Runtime Web (one thread, so no `SharedArrayBuffer`), an English phonemizer and the chosen voice, about 104 MB, with `api.net.downloadToData` inside `api.jobs.run`. Every file is pinned to an exact upstream version by SHA-256, lands in `<appData>/plugins-data/read-aloud/` (`api.data`, global scope) and is checked again before it is used. After that, reading works offline. The settings page shows what is installed and can download, verify or delete it. Synthesis runs in a web worker of the Edzet webview, not an OS process, and playback uses the Web Audio API.
- **Whisper Voice** asks before its first dictation, then downloads ONNX Runtime Web (single-threaded WASM SIMD, no `SharedArrayBuffer`), the shared tokenizer and the chosen quantized Whisper ONNX encoder and merged decoder (about 58 MB for `tiny`, with `tiny.en`, `base` and `small` also selectable) via `api.net.downloadToData` inside `api.jobs.run`. Every file is pinned by commit SHA and SHA-256 in `<appData>/plugins-data/whisper-voice/` (`api.data`, global scope) and re-verified before loading into an isolated web worker. Standard Whisper models cover 99 languages (not Dhivehi `dv`); use the bundled **OpenRouter Voice** (`openrouter-voice`) plugin (e.g. `google/gemini-3.8-flash`) or third-party `voice:provider` plugins for Dhivehi (Thaana) or cloud ASR engines.

---

## Plugins Studio

**Plugins** in the top bar opens Plugins Studio:

- Installed, built-in and plugin-tool lists, and the theme pack selector.
- A trust dialog before a third-party, local or AI-built plugin is enabled: what it can do (outbound network, open-vault access, its own storage), what Edzet blocks, its permissions and its files.
- An inspector per plugin: hooks, views, tabs, commands, panels, AI tools, jobs, data usage, activation time and a diagnostics log.
- A file viewer, and an editor for managed (`custom`, `local`) plugins with save and reload.
- Settings generated from `settingsSchema`, plus any settings page the plugin draws itself.
- A tool and command test runner.
- Update preview and ref pinning for GitHub plugins.
- Safe Mode status and exit.

---

## Folder and manifest (`edzet-plugin.json`)

```text
my-plugin/
  edzet-plugin.json
  index.js
  styles.css               (optional)
  *.wasm                   (optional)
  skills/<name>/SKILL.md   (optional)
  decks/{themes,layouts,starters}/*.json (optional)
  templates/*.json|*.md    (optional)
```

Assets are served from `/edzet-plugins/<id>/`. Manifests named `fusedocs-plugin.json` are still read when `edzet-plugin.json` is absent, and `/fusedocs-plugins/` still resolves. Unknown top-level keys show as warnings in Plugins Studio.

```json
{
  "apiVersion": 1,
  "minEdzetVersion": "0.1.0",
  "id": "my-plugin",
  "name": "My Plugin",
  "version": "1.0.0",
  "description": "Adds a tab, a command and a tool.",
  "author": "Your Name",
  "icon": "Sparkles",
  "kind": "extension",
  "entry": "index.js",
  "styles": ["styles.css"],
  "permissions": ["editor:read", "ui:chrome", "storage"],
  "dependencies": [],
  "settingsSchema": [
    { "key": "greeting", "label": "Greeting", "type": "string", "default": "Hello" }
  ],
  "documentKinds": [],
  "headlessTools": []
}
```

| Field | Required | Rules |
| --- | --- | --- |
| `apiVersion` | No | `1`. Plugins 3.0 APIs are additive, so `apiVersion: 1` plugins keep working. |
| `minEdzetVersion` | No | The lowest Edzet version that may enable the plugin. |
| `id` | Yes | `^[a-z0-9][a-z0-9_-]{0,63}$`. |
| `name` | Yes | 1 to 80 characters on one line. |
| `version`, `description`, `author` | No | `version` defaults to `0.0.0`. |
| `icon` | No | A `@lucide/svelte` icon name. |
| `kind` | No | `extension` (default) or `theme`. |
| `entry` | No | A `.js` or `.mjs` file in the plugin folder. Defaults to `index.js` when present. |
| `styles` | No | Up to 16 `.css` files loaded while enabled. |
| `permissions` | No | Capabilities from the table below. Unknown ones are rejected. |
| `dependencies` | No | Plugin ids that must be enabled first. |
| `settingsSchema` | No | Typed fields: `string`, `boolean`, `number`, `select`, `color`, `multiline`, `secret`. A `secret` field is stored with `api.secrets`. |
| `documentKinds` | No | Document subtypes: `{ id, label, icon?, defaultTemplate?, frontmatterDefaults?, preferredView? }`. |
| `theme` | No | `{ label?, tokens?, lightTokens?, darkTokens?, fonts? }`. |
| `decks` | No | `{ themes?, layouts?, starters? }` for declarative JSON-only slide design packs (`decks/{themes,layouts,starters}/*.json`). Namespaced as `plugin:<id>:<stem>`, zero extra permissions, no CSS, code or remote URLs. |
| `headlessTools` | No | Tools that also run in standalone `edzet mcp` with no window open, including `wasm` handlers. |
| `isolation` | No | **Retired.** Ignored with a deprecation warning; every plugin runs in the host runtime. |

---

## Permissions (14)

Every call checks that the plugin is still loaded and that its manifest declares the permission. Go checks `storage`, `network` and `workspace:read` again on every request, by the plugin's session.

| Permission | Grants |
| --- | --- |
| `editor:read` | `editor.getActiveDocument`, `getContent`, `getSelection(s)`, `getBlocks`, `getActiveBlock`, `getStats`; `document.getMeta`, `getAllMeta`; `slides.getActiveSlide`, `getSlides`, `getDesign`; `sheets.getWorkbookSummary`, `getActiveSheet`, `getSelectionRange`, `readRange` |
| `editor:write` | `editor.setContent`, `replaceSelection`, `insertAtCursor`, `replaceRange`, `openDocument`, `scrollTo*`, `setDecorations`, `clearDecorations`, `registerInputRule`, `registerSuggester`, `registerKeymap`; `document.setMeta`, `deleteMeta`; `slides.insertSlide`, `updateSlide`, `setDesign`; `sheets.setCellValues` |
| `workspace:read` | `workspace.listDocuments`, `getDocument`, `listFolders`, `searchDocuments`, `listRevisions`, `listTemplates`, `listDocumentKinds`; `index.query`, `getDocument`, `listFolders`; `links.*`; `tags.*`; `tasks.list` |
| `workspace:write` | `workspace.createDocument`, `updateDocument`, `deleteDocument`, `duplicateDocument`, `moveDocument`, `createFolder`, `renameFolder`, `createRevision`, `applyTemplate`, `registerDocumentKind` |
| `media:read` | `workspace.listMedia`, `mediaUrl`; `index.listMedia` |
| `media:write` | `workspace.importMedia`, `deleteMedia` |
| `ai:tools` | `ai.registerTool`, `registerInlineAction`, `registerChatCommand`, `registerContextProvider`, `registerMessageAction` |
| `ai:hooks` | Registering any `ai:*` hook |
| `ai:provider` | `ai.registerProvider`: an AI provider in the model picker, which receives the prompts, documents and attachments of every run the writer starts with it |
| `voice:provider` | `voice.registerProvider`: a voice input provider, which receives microphone audio only while you are actively dictating with it selected |
| `ui:css` | `ui.injectCSS`, manifest `styles`, theme tokens |
| `ui:chrome` | `ui.register*` (masthead buttons, panels, document views, workspace tabs, pages, settings tabs, selection actions, export formats, status items, context menu items, sidebar badges), `activateTab`, `openModal`, `confirm`, `showQuickPick`, `notify`; `commands.*`; `editor.registerBlockRenderer`, `registerBlockProcessor`, `registerHoverProvider`, `registerGutterProvider`, `registerFoldProvider`, `registerInlineWidget`; `io.*`; `search.registerProvider` |
| `storage` | `storage.*`, `settings.*`, `secrets.*`, `data.*` |
| `network` | `net.request`, `net.stream`, `net.connectWebSocket`, `net.downloadToData` (also needs `storage`), `oauth.authorize` |

`api.jobs`, `api.voice.getState()` and non-AI hooks need no permission. `context.insert` in a slash command and `context.replace` in a selection action need none either, since the user invoked them.

---

## `EdzetPluginAPI`

Install `@edzet/plugin-types` (`packages/plugin-types/`) for TypeScript and JSDoc autocomplete. It is generated from `frontend/src/lib/plugins/types.ts`, which is the exact reference.

- **`api.plugin`**: `{ id, name, version, permissions }`.
- **`api.hooks`**: `addAction`, `addFilter`, `doAction`, `applyFilters`, `applyFiltersSync`.
- **`api.document`**: `getMeta`, `getAllMeta`, `setMeta`, `deleteMeta`: frontmatter under `meta.<plugin-id>`.
- **`api.editor`**: reading and writing the open document (listed under Permissions), `setDecorations`, `registerInputRule`, and the interactive surface:
  - `registerBlockProcessor(language, processor)` draws a fenced block as live DOM, with `renderStatic` for exports. `registerBlockRenderer` is deprecated.
  - `registerSuggester`, `registerHoverProvider`, `registerGutterProvider`, `registerFoldProvider`, `registerInlineWidget`, `registerKeymap`.
  - Writes return `false` while the document is locked by an AI run. Suggesters and keymaps stay out of IME composition, and Edzet's own chords (`Mod+S`, `Mod+K`, `Mod+P`, `Mod+\`) never reach a plugin keymap.
- **`api.slides`**: `getActiveSlide`, `getSlides`, `insertSlide`, `updateSlide` (`PluginSlide` and `SlidePatch` include `layout`, `variant`, `section`, `slots`), `getDesign` (`editor:read`), `setDesign` (`editor:write`: `themeId`, `theme`, `sections`, `layouts`), and `listDesigns(search?)` (read-only merged catalog of core, plugin, user and vault deck themes, layouts and starters).
- **`api.sheets`**: `getWorkbookSummary`, `getActiveSheet`, `getSelectionRange`, `readRange`, `setCellValues` (up to 20,000 cells a call).
- **`api.commands`**: `registerSlashCommand`, `registerCommand` (command palette, optional `shortcut`, `category`, `when`).
- **`api.ui`**:
  - `registerWorkspaceTab` (a tab after Docs, Slides and Sheets), `registerPage` (a full page without a tab), `activateTab`.
  - `registerSettingsTab`: a settings page the plugin draws itself, with its settings and secrets in the context.
  - `registerMastheadButton`, `registerPanel` (a right-side panel shares the one full-height right sidebar with Chat: its `icon`, or the plugin's manifest icon, sits on the far-right rail, `show()` switches the sidebar to it, `hide()` closes it while it shows, and `defaultVisible` never takes the sidebar from Chat; left panels dock beside Files), `registerDocumentView` (`replace` or `split`; `modes` offers it in Slides or Sheets), `registerSelectionAction`, `registerExportFormat`, `registerContextMenuItem`, `registerSidebarBadge`.
  - `registerCreditBalance({ id, label, read })` adds an independent row to sidebar Usage with `ui:chrome`. Any plugin can register one without adding a model or requesting `ai:provider`. The host calls `read()` on registration and manual refresh. Return `{ balance: { amount: 12.50, currency: 'USD' } }`, `{ permissionsUnavailable: true }` for insufficient privileges, or `{ unavailable: 'Service offline' }` for other failures. Use major currency units and a three-letter ISO currency code for money. For other balances, return `{ balance: { amount: 1250, unit: 'credits' } }`. The display unit can be any short label (up to 32 characters). Keep the ID stable for visibility preferences. Call the returned disposer to remove the row. AI providers can use their own `quota()` instead to avoid duplicate rows.
  - `registerStatusItem`: left or right, sorted by priority, `modes` for Slides and Sheets. `replacesCoreSlot: 'document-stats'` stands in for Edzet's own word and reading-time counts while the item shows.
  - `openModal`, `confirm`, `showQuickPick`, `notify`, `openExternal(url)` (http and https only).
  - `injectCSS(css, { scope? })`: `scope: true` limits the rules to what the plugin renders, a selector limits them to that selector. CSS is cleaned, and a stylesheet that restyles Edzet's own chrome is dropped.
- **`api.ai`**: `registerTool` (exposed through MCP as `edzet_plugin_<id>__<name>`, in hybrid and full mode, with progress), `registerInlineAction`, `registerChatCommand`, `registerContextProvider`, `registerMessageAction`. All of these run only when the user or the model calls them. A plugin cannot start a chat or inline run.
  - `registerProvider(definition)` (`ai:provider`, plus `network` for a remote service; 4 per plugin) adds an AI provider: `id`, `name`, `description`, `icon` or `iconSvg` (`monochrome`), `settingsTab`, `defaultModel`, `status()`, `listModels()`, optional `quota()`, `run(request, ctx)` and optional `generateImage(request, ctx)`. Edzet builds the request (system prompt, prompt, history, attachments, the run's tools) and the plugin streams the answer with `ctx.emitText` and `ctx.emitThinking`, calls Edzet tools with `ctx.callTool` under the run's own grant, calls `ctx.heartbeat()` during long waits and stops on `ctx.signal`. Tool results contain `ok`, `text` and optional `images` containing PNG or JPEG data URLs. Forward screenshots to vision models as image parts and keep image data out of activity text. Its harness id is `p.<plugin-id>.<provider-id>`; `openrouter` is reserved for the bundled plugin, which is a working example.
  - An AI provider can return `{ balance: { amount: 12.34, currency: "USD" } }` from `quota()` to show remaining credit in Usage. Use a finite amount with either a three-letter ISO 4217 currency code for money in major units or a `unit` label such as `minutes`, `points`, or `credits`. Zero and negative balances are valid. Include `windows` alongside the balance for separate percentage limits. Return `{ permissionsUnavailable: true }` if the credentials lack balance access, or `{ unavailable: "Service temporarily unavailable" }` for other failures. Keep credentials and raw responses out of these fields.
- **`api.voice`**:
  - `registerProvider(definition)` (`voice:provider`, plus `network` for remote APIs/downloads and `storage` for keys/models; up to 4 per plugin) adds a speech-to-text provider to Edzet dictation: `id`, `name`, `description`, `icon` or `iconSvg` (`monochrome`), `settingsTab`, `local` (`Offline` tag), `defaultModel`, `languages`, `status()`, optional `listModels()`, optional `prepare(ctx)`, and `transcribe(audio, options, ctx)` and/or streaming `startSession(options, ctx)`. Edzet's host owns microphone capture, 16 kHz mono PCM resampling, lazy 16-bit WAV encoding (`audio.toWav()`), dictation UI in the Chat composer (`Mod+Shift+M`), and insertion into the Chat draft. Voice hooks report `chat` as the target.
  - `getState()` (no permission) returns read-only `{ active, phase, providerKey }`.
- **`api.io`**: `registerImporter`, `registerPublisher`.
- **`api.storage`**: one JSON object per scope: `get`, `set`, `patch`, `delete`, `reset`, with `{ scope: 'global' | 'vault' }`.
- **`api.settings`**: `get`, `getAll`, `set`, `onChange`: the `settingsSchema` values with defaults filled in.
- **`api.data`**: the plugin's own files: `readText`, `readBytes` (with `offset` and `length`), `writeText`, `writeBytes`, `readStream`, `writeStream` (with `expectedSha256`), `stat`, `list`, `mkdir`, `delete`, `rename`, `usage`. Scope `global` (default, 4 GiB) or `vault` (512 MiB); 10,000 entries and 16 folder levels per scope.
- **`api.secrets`**: `get`, `set`, `delete`, `has`, `keys`.
- **`api.net`**: `request` (buffered, up to 32 MiB), `stream` (SSE and large bodies), `connectWebSocket` (with headers), `downloadToData` (straight to disk, with `expectedSha256` and progress). Defaults per plugin: 120 requests a minute with a burst of 30, 6 at a time, 4 WebSockets.
- **`api.oauth`**: `authorize({ authUrl, clientId, scopes?, redirect?, tokenUrl?, extraParams? })`: PKCE S256, five minutes to finish.
- **`api.workspace`**: documents, folders, revisions, templates, media and document kinds of the open vault.
- **`api.index`**, **`api.links`**, **`api.tags`**, **`api.tasks`**: the read-only vault index: `index.query`, `getDocument`, `listFolders`, `listMedia`; `links.getOutgoing`, `getBacklinks`, `getUnresolved`, `getGraph`; `tags.list`, `documentsByTag`; `tasks.list`.
- **`api.search`**: `registerProvider` adds matches to the command palette.
- **`api.jobs`**: `every(intervalMs, fn)` (5 seconds at least, 8 schedules), `once(at, fn)`, `run(task, opts)` (3 at a time, 30 minutes each, with progress). Use these in place of `setInterval` and `setTimeout`.

---

## Hooks (44)

Lower priority runs first; the default is `10`, and equal priorities run in registration order. A name Edzet does not fire logs a warning and still works between plugins.

| Hook | Kind | Value or payload |
| --- | --- | --- |
| `app:ready` | Action | Once, when the shell has started. |
| `vault:open`, `vault:close` | Action | The vault being opened or left. |
| `vault:change` | Action | Every typed change of one `workspace:changed` event. |
| `mode:change` | Action | The top-bar tab that opened. |
| `document:beforeOpen` | Filter | `{ id, ... }` before a document opens. |
| `document:open`, `document:change`, `document:close` | Action | The open `PluginDocument`. |
| `document:create`, `document:delete` | Action | The document, or `{ id }`. |
| `document:beforeSave` | Filter | `{ title, body }`. |
| `document:afterSave` | Action | The saved document. |
| `document:update`, `document:rename`, `document:move`, `document:metaChange` | Action | A change to any document of the open vault, open or not (AI, MCP and on-disk edits included). |
| `folder:change`, `media:change` | Action | A folder or media change. |
| `slide:change`, `sheet:change` | Action | The open presentation or spreadsheet changed. |
| `selection:change` | Action | The selection, or `null`. |
| `editor:paste`, `editor:drop` | Filter | The payload before it is inserted. |
| `markdown:beforeRender` | Sync filter | Markdown before rendering. |
| `markdown:afterRender` | Sync filter | Rendered HTML, sanitized before display and export. |
| `html:css` | Filter | Publication CSS, with `{ documentId, purpose, format? }`. |
| `html:head` | Filter | Extra `<head>` tags for HTML and PDF exports. Scripts and event handlers are stripped; `<meta>` and canonical `<link>` are kept. |
| `export:before` | Filter | `{ documentId, format, title, content, htmlCss }`. `false` or `{ cancel: true }` cancels. |
| `export:after` | Action | `{ documentId, format, path, filename }`. |
| `media:beforeImport` | Filter | `{ filename, data }`. |
| `media:afterImport` | Action | `{ filename, path }`. |
| `theme:change` | Action | `{ mode, themeId }`. |
| `ai:prompt`, `ai:response`, `ai:reviewWarnings` | Filter | Need `ai:hooks`. |
| `ai:runStart`, `ai:toolCall`, `ai:chatResponse`, `ai:runEnd` | Action | Need `ai:hooks`. |
| `voice:start` | Action | `{ providerKey, pluginId, providerId, model, language, target }` when dictation starts. |
| `voice:stop` | Action | `{ providerKey, pluginId, providerId, durationMs, reason }` when recording stops (`user`, `silence`, `maxDuration`, `cancel`, `error`). |
| `voice:beforeInsert` | Filter | `{ text, language, providerKey, pluginId, providerId, target }`. Return transformed text/payload, or `false` / `null` / `{ cancel: true }` to suppress insertion. |
| `voice:transcript` | Action | `{ text, language, providerKey, pluginId, providerId, target, inserted }` after transcription and insertion attempt. |

### `html:css` priority bands

Each filter puts its CSS in front of what it receives, so a lower priority ends up deeper in the cascade and the document's saved design always comes last.

| Priority | Use |
| --- | --- |
| `0`–`4` | Base resets |
| `5` | Theme packs (`editorial-theme`) |
| `10` | The default: ordinary plugin styles (`callouts`) |
| `20`+ | Final overrides |

`html:css` applies to the HTML view and to HTML and PDF exports while HTML Design is enabled. `html:head` applies to every HTML and PDF export.

---

## Exports

- `registerExportFormat` handlers return a string, `Uint8Array`, `ArrayBuffer`, `Blob` or `{ content, filename? }`. Binary output is saved through the native file dialog, up to 16 MiB.
- HTML and PDF exports from the masthead and from the sidebar run one pipeline: `markdown:beforeRender`, block processors (`renderStatic`), `markdown:afterRender`, sanitize, `html:css`, `html:head`. The Go exporter sanitizes the rendered HTML again with `export.SanitizeHTML` (`internal/export/sanitize.go`). What a plugin renders looks the same on the canvas, in the HTML view and in the exported file.
- Markdown and DOCX exports run `markdown:beforeRender` only.

---

## Theme packs, content packs, vault plugins and headless tools

- **Theme packs** (`kind: "theme"`) declare `theme` tokens and `styles`. One is active at a time; the others' stylesheets and `html:css` filters are off.
- **Content packs**: any enabled plugin can ship `templates/`, `decks/{themes,layouts,starters}/*.json` (declarative JSON-only slide design packs with zero extra permissions, no CSS/code/remote URLs, namespaced as `plugin:<id>:<stem>`), and `skills/<name>/SKILL.md` (which may declare frontmatter `metadata: { edzet-default-for: "presentation" }` — or any document kind / plugin `documentKind` — to enable the skill by default for chats on that kind).
- **Vault plugins** live in `<vaultRoot>/.edzet/plugins/` and start disabled. Any plugin can have a per-vault on/off override and vault-scoped storage.
- **Headless tools** declared in the manifest run in standalone `edzet mcp` with no window: `template`, `word_count`, `reading_stats`, `json_transform`, `frontmatter_read`, the index handlers (`index_query`, `link_graph`, `task_list`), `data_read` and `wasm` (a WebAssembly module from the plugin folder, run in Go with memory and time caps and no host imports beyond Edzet's own).

---

## Compatibility

- `.edzet`, `.fuse` and `.dives` documents, `html_css`, `style_id` and `meta.<pluginId>` keys are never rewritten by the plugin system.
- `fusedocs-plugin.json`, `/fusedocs-plugins/` and `<vault>/.fusedocs/skills/` keep working.
- Existing `apiVersion: 1` plugins load unchanged.

---

## TypeScript and the starter kit (`@edzet/plugin-types`)

`packages/plugin-types/` holds the standalone definitions (`index.d.ts`) and a zero-build starter plugin (`starter/`). Regenerate after changing `frontend/src/lib/plugins/types.ts`:

```bash
npm run generate --prefix packages/plugin-types
node packages/plugin-types/scripts/sync.mjs --check
```
