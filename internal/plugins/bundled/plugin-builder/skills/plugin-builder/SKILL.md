---
name: plugin-builder
description: Build, inspect, update, and run Edzet Plugins 2.0 extensions (manifest, permissions, hooks, UI, document views, inline actions, importers, exporters, settings) and plugin-exposed AI tools via MCP.
---

# Edzet Plugin Builder

Edzet plugins extend the desktop app and expose live AI tools. Use the `plugins` MCP category to inspect, operate and author them.

## MCP workflow
1. Inspect plugins with `edzet_list_plugins` and `edzet_get_plugin` (state, permissions, `pendingReview`, load error).
2. Read the bundled plugins as working examples with `edzet_read_plugin_file` (for example `id: "reading-stats"`, `path: "index.js"`).
3. Create a plugin with `edzet_create_plugin`: `id`, `name`, `entryCode` (saved as `index.js`, must export `activate(api)`), optional `description`, `version` (defaults to `1.0.0`), `stylesCss` (saved as `styles.css` and listed in the manifest `styles`), `permissions` (canonical permission strings) and `enable` (defaults to true). To declare `settingsSchema` or other manifest fields, rewrite `edzet-plugin.json` with `edzet_update_plugin_file` afterwards.
4. An AI-authored plugin the user has not confirmed starts **disabled with `pendingReview: true`**. The user reviews its files and permissions in Plugins Studio and enables it. Tell the user this.
5. Check `edzet_get_plugin` for a load error, fix files with `edzet_update_plugin_file`, and run `edzet_reload_plugins` if needed.
6. Find live tools with `edzet_list_plugin_tools` (or `edzet_search_tools`, category `plugins`) and run them with `edzet_call_plugin_tool` or `edzet_call_tool`.

## Bundled plugins (9)
Enabled by default (5): `html-design`, `dhivehi-thaana`, `plugin-builder`, `workspace-organizer`, `writing-assistant`.
Off until the user enables them (4): `callouts`, `editorial-theme` (a `kind: "theme"` pack), `reading-stats`, `toc-generator`.
`html-design` dogfoods the generic API: its HTML view is `registerDocumentView` and its Design slip action is `registerInlineAction`. While it is off, the HTML view, Design action, designed PDF and all publication CSS (including `editorial-theme`'s `html:css`) are gone; saved designs stay in the document.

## Manifest (`edzet-plugin.json`)
```json
{
  "apiVersion": 1,
  "minEdzetVersion": "0.1.0",
  "id": "word-goal",
  "name": "Word Goal",
  "version": "1.0.0",
  "description": "What it adds.",
  "author": "You",
  "icon": "Gauge",
  "kind": "extension",
  "isolation": "host",
  "entry": "index.js",
  "styles": ["styles.css"],
  "permissions": ["editor:read", "ui:chrome", "storage"],
  "dependencies": [],
  "settingsSchema": [{ "key": "goal", "label": "Daily goal", "type": "number", "default": 500, "min": 1 }],
  "documentKinds": [{ "id": "letter", "label": "Letter", "icon": "PenLine", "defaultTemplate": "", "frontmatterDefaults": {}, "preferredView": "" }],
  "theme": { "label": "Editorial", "tokens": {}, "lightTokens": {}, "darkTokens": {}, "fonts": {} },
  "headlessTools": [{ "name": "count_words", "description": "Count words.", "handler": "word_count", "inputSchema": {} }]
}
```
- `apiVersion` defaults to 1 (the only supported value). A newer `minEdzetVersion` refuses to load.
- `icon` is a Lucide icon name. `kind`: `extension` (default) or `theme`; only one theme pack is active at a time. `isolation`: `host` (default) or `sandbox`.
- `dependencies` lists plugin ids that must be enabled first.
- `settingsSchema` field types: `string`, `boolean`, `number`, `select` (`options: [{label, value}]`), `color`, `multiline`; optional `description`, `default`, `min`, `max`, `placeholder`. Plugins Studio renders the form.
- `documentKinds` ids are slugs (`^[a-z][a-z0-9_-]{0,47}$`).
- `headlessTools` run in standalone `edzet mcp` without the desktop app. Handlers: `template`, `word_count`, `reading_stats`, `json_transform`, `frontmatter_read`.
- Unknown keys become warnings, not errors.

## Permissions (12, review before enable)
Declare only what the plugin uses. Unknown permission strings are rejected. A call without its permission throws.

| Permission | Grants |
| --- | --- |
| `editor:read` | `editor.getActiveDocument`, `getContent`, `getSelection(s)`, `getBlocks`, `getActiveBlock`, `getStats`, `document.getMeta`/`getAllMeta` |
| `editor:write` | `editor.setContent`, `replaceSelection`, `insertAtCursor`, `replaceRange`, `openDocument`, `scrollToOffset`, `scrollToHeading`, `setDecorations`, `registerInputRule`, `document.setMeta`/`deleteMeta` |
| `workspace:read` | `workspace.listDocuments`, `getDocument`, `listFolders`, `searchDocuments`, `listRevisions`, `listStyles`, `listTemplates`, `listDocumentKinds` |
| `workspace:write` | `workspace.createDocument`, `updateDocument`, `deleteDocument`, `duplicateDocument`, `moveDocument`, `createFolder`, `renameFolder`, `createRevision`, `applyTemplate`, `registerDocumentKind` |
| `media:read` | `workspace.listMedia`, `mediaUrl` |
| `media:write` | `workspace.importMedia`, `deleteMedia` |
| `ai:tools` | `ai.registerTool`, `registerInlineAction`, `registerChatCommand`, `registerContextProvider`, `registerMessageAction` |
| `ai:hooks` | hooks named `ai:*` |
| `ui:css` | `ui.injectCSS`, manifest `styles`, theme tokens |
| `ui:chrome` | every `ui.register*`, `openModal`, `confirm`, `showQuickPick`, `notify`, `commands.*`, `editor.registerBlockRenderer`, `io.registerImporter`, `io.registerPublisher` |
| `storage` | `storage.*` and `settings.*` |
| `network` | external HTTP, such as publishers (shown prominently in review) |

Non-AI hooks need no permission. `context.insert` (slash commands) and `context.replace` (selection actions) need none because the user ran the action. During `deactivate()` only `storage` and `settings` work; every call after unload throws.

## Module
A plugin is one ES module with no build step and no npm imports:
```js
export function activate(api) { /* register features; everything registered is removed on unload */ }
export function deactivate() { /* optional */ }
```
Sandboxed plugins (`isolation: "sandbox"`) must be a single file; their API calls are async and DOM-based APIs (panels, views, modals, status items, badges, block renderers) and `markdown:*` hooks are unavailable.

## `api` reference
- `api.plugin`: `{ id, name, version, permissions }`
- `api.document`: `getMeta(key, {documentId?})`, `getAllMeta()`, `setMeta(key, value)`, `deleteMeta(key)` — stored under `meta.<plugin id>` in the document frontmatter.
- `api.editor`: `getContent()`, `setContent(text)`, `getSelection()` `{start,end,text}`, `getSelections()`, `getBlocks()` / `getActiveBlock()` `{index,type,start,end,text}`, `getStats()` `{words, characters, charactersNoSpaces, paragraphs, sentences, readingMinutes}` (Edzet's own counter; never reimplement it), `replaceSelection(text)`, `insertAtCursor(text)`, `replaceRange(start, end, text)`, `getActiveDocument()`, `openDocument(id)`, `scrollToOffset(n)`, `scrollToHeading(text)`, `setDecorations(group, [{start, end, className, message, severity, fixes}])`, `clearDecorations(group?)`, `registerInputRule({id, match: RegExp, replace(match)})`, `registerBlockRenderer({id, language, render(source, ctx) -> html})` (output is sanitized).
- `api.commands`: `registerSlashCommand({id, name, description, run(ctx)})` (`ctx.insert`, `ctx.editor`, `ctx.document`); `registerCommand({id, name, description, category, shortcut: 'Mod+Shift+K', when, run})` for the Command Palette and keybindings.
- `api.ui`:
  - `registerMastheadButton({id, label, title, icon, when, active, popover: [{label, icon, run}] | fn, onClick})`
  - `registerPanel({id, title, defaultSide, defaultVisible, render(container) -> cleanup})` → `{show, hide, toggle, dispose}`
  - `registerDocumentView({id, label, icon, mode: 'replace' | 'split', when, render(container, doc) -> cleanup, onUpdate(doc)})` → `{open, close, dispose}`; its masthead button and switching come for free.
  - `registerSelectionAction({id, label, title, run(selection, ctx)})` (`ctx.replace`)
  - `registerExportFormat({id, label, ext, color, run(doc)})` — return a string, `Uint8Array`, `ArrayBuffer`, `Blob`, or `{content, filename}` (binary up to 16 MiB); return nothing to cancel.
  - `registerStatusItem({id, align: 'left' | 'right', priority, text, tooltip, icon, when, onClick})` → `{update({text, tooltip, icon}), dispose}`
  - `registerContextMenuItem({id, target: 'canvas' | 'document' | 'folder' | 'more', label, icon, when, run(ctx)})`
  - `registerSidebarBadge({id, forDocument(doc), forFolder(folder)})` returning `{text?, icon?, title?}` (text or icon, never coloured dots)
  - `openModal({title, size, render(container, close)})`, `confirm({title, message, confirmLabel, danger})`, `showQuickPick(items, {title, placeholder})`
  - `injectCSS(css)`, `notify(message)`
  - `when(ctx)` receives `{document, kind, selection}`.
- `api.ai`: `registerTool({name: snake_case, description, inputSchema, execute(args)})` (arguments are validated against `inputSchema`; returns JSON); `registerInlineAction({id, label, hint, icon, scope: 'selection' | 'line' | 'both', supportsRegister, prompt, systemHint, run(ctx), onApply(result, ctx), when})` (give `prompt` for an AI run or `run` for a local result; `run` returning null finishes without a review); `registerChatCommand({id, name, description, run(args, {document})})`; `registerContextProvider({id, label, description, provide({document, query})})`; `registerMessageAction({id, label, icon, when, run({role, text})})`.
- `api.io`: `registerImporter({id, label, extensions: ['.ext'], import({name, data, text}) -> {title, body, kind, meta}})`; `registerPublisher({id, label, icon, publish(doc, {signal, progress(message, fraction)}) -> {url?, message?}})`.
- `api.storage` (one JSON object per plugin): `get()`, `set(obj)`, `patch(obj)`, `delete(key)`, `reset()`; each takes `{scope: 'global' | 'vault'}`.
- `api.settings` (typed by `settingsSchema`, defaults filled): `get(key)` (async), `getAll()`, `set(key, value, {scope})`, `onChange(values => …)`.
- `api.workspace`: `listDocuments`, `getDocument`, `createDocument({title, body, folderId, kind})`, `updateDocument(id, {title, body})`, `deleteDocument`, `duplicateDocument`, `moveDocument(id, folderId)`, `listFolders`, `createFolder(name)`, `renameFolder`, `searchDocuments(query, {folderId, limit})`, `listRevisions`, `createRevision(id, label)`, `listMedia`, `importMedia(filename, Uint8Array | ArrayBuffer | Blob)`, `mediaUrl(path)`, `deleteMedia(path, {force})`, `listStyles`, `listTemplates`, `applyTemplate(id, {folderId, title})`, `listDocumentKinds`, `registerDocumentKind(spec)`.
- `api.hooks`: `addAction(name, fn, priority?)`, `addFilter(name, fn, priority?)`, `doAction`, `applyFilters`, `applyFiltersSync`.

## Hooks (28)
Callbacks run in ascending `priority` (default 10; lower runs first, ties in registration order). A throwing callback is reported and skipped. Names Edzet does not fire are logged as likely typos.
- App and vault: `app:ready`, `vault:open`, `vault:close`, `theme:change`
- Documents: `document:beforeOpen`, `document:open`, `document:change`, `document:close`, `document:create`, `document:delete`, `document:beforeSave` (filter `{title, body}`), `document:afterSave`
- Editor: `selection:change`, `editor:paste`, `editor:drop` (filters; set `handled: true` to take over)
- Rendering: `markdown:beforeRender` (sync Markdown filter), `markdown:afterRender` (sync HTML filter, sanitized), `html:css` (publication CSS filter; only while `html-design` is on)
- Export: `export:before` (filter `{documentId, format, title, content, htmlCss}`; return `false` or `{cancel: true}` to cancel), `export:after` (`{documentId, format, path, filename}`; plugin formats use the composite key `<plugin id>:export:<format id>`)
- Media: `media:beforeImport` (filter; rename or transform with `{filename, data}`, skip with `false`, `null` or `{reject: true}`), `media:afterImport` (`{filename, path}`)
- AI (need `ai:hooks`): `ai:prompt`, `ai:response`, `ai:runStart`, `ai:toolCall`, `ai:chatResponse`, `ai:runEnd`

## Authoring rules
- IDs use lowercase letters, digits and hyphens.
- Labels have at most three words; put longer text in `title` or `tooltip`.
- Never use coloured dots as status; use text, dimming or a Lucide icon.
- Keep UI chrome English and LTR; give document text, titles and user content `dir="auto"`.
- Build DOM with `document.createElement` and `textContent`, not `innerHTML` with untrusted content.
- Style with Edzet CSS variables: `var(--ink)`, `var(--muted)`, `var(--accent)`, `var(--bezel)`, `var(--surface)`, `var(--pill)`, `var(--line)`.
- Return cleanup functions from `render`; everything registered through `api` is removed on disable.
- Tell the user what the plugin adds, which permissions it asks for, and that they review and enable it in Plugins Studio.
