# Edzet Plugins 2.0

An Edzet plugin is a folder with a manifest (`edzet-plugin.json`) and a JavaScript ES module (or CSS/pack assets). Edzet loads the module, calls `activate(api)`, and provides a permission-gated, lifecycle-enforced `EdzetPluginAPI` for hooks, editor commands, custom document views, dock panels, status bar items, inline AI actions, chat commands, context providers, importers, publishers, theme packs, and MCP AI tools.

> **Trust & review:** Host plugins (`isolation: "host"`) run inside the Edzet webview with access to the declared capabilities. Newly installed GitHub, AI-built, and vault-local (`.edzet/plugins/`) plugins start **disabled with pending review** so you can inspect their manifest, permissions, and source files before enabling them. See [PLUGIN_SECURITY.md](PLUGIN_SECURITY.md) for the full security and isolation model.

---

## Bundled Plugins (9)

Edzet ships **9 bundled plugins** inside the application. **5 are enabled by default** (owning the 5 default Agent Skills), and **4 are opt-in starters**. Bundled plugins cannot be deleted or edited in place, but their files can be read via Plugins Studio or `edzet_read_plugin_file`.

| Plugin | ID | Default | Adds |
| --- | --- | --- | --- |
| HTML Design | `html-design` | Enabled | HTML view & CSS editor, masthead HTML toggle, Design with AI inline action, designed PDF export (`html_pdf`), saved design base for HTML exports, `edzet_get_document_design` / `edzet_update_document_design` MCP tools, and the `document-designer` skill. Disabling hides all of these while keeping saved `html_css` intact. |
| Dhivehi & Thaana | `dhivehi-thaana` | Enabled | Bundled `dhivehi-thaana` Agent Skill for Dhivehi/Thaana writing guidance and registers. |
| Plugin Builder | `plugin-builder` | Enabled | Bundled `plugin-builder` Agent Skill for authoring Plugins 2.0 extensions with AI. |
| Workspace Organizer | `workspace-organizer` | Enabled | Bundled `workspace-organizer` Agent Skill for organizing folders, templates, and documents. |
| Writing Assistant | `writing-assistant` | Enabled | Bundled `writing-assistant` Agent Skill for drafting, editing, and structural assistance. |
| Reading Time & Stats | `reading-stats` | Opt-in | Status bar word/reading-time item (unifying with the built-in status bar), Stats dock panel, `/stats` and `/reading-time`, and the `reading_stats` AI tool. |
| Callouts & Admonitions | `callouts` | Opt-in | Styled callout cards for `[!NOTE]`, `[!TIP]`, `[!WARNING]`, `[!IMPORTANT]`, and `[!CAUTION]` blockquotes, plus `/callout`, `/tip`, and `/warning`. |
| Table of Contents | `toc-generator` | Opt-in | `/toc` slash command and the `generate_toc` AI tool to list or insert a heading-based table of contents. |
| Editorial Theme | `editorial-theme` | Opt-in | Theme pack (`kind: "theme"`) adding a serif reading style for the canvas and matching publication CSS (applied only when `html-design` is enabled). |

---

## Plugins Studio 2.0

Press **Plugins** in the masthead to open Plugins Studio:

- **Installed / Built-in Starters / Plugin Tools** views, plus **Theme Pack** selector.
- **Review-before-Enable**: newly installed GitHub, AI-authored, or vault-local plugins show a pending-review banner with permission badges and a file viewer before you confirm and enable them.
- **Plugin Inspector**: displays active hooks, views, commands, panels, AI tools, permissions, activation duration, and a live per-plugin diagnostics log ring buffer (up to 100 entries).
- **In-app File Viewer & Editor**: inspect any plugin's files; edit managed (`custom` / `local`) plugin files in-app with Save & Reload.
- **Auto-generated Settings UI**: renders controls from `settingsSchema` (global or vault scope) with **Reset Plugin Data**.
- **Interactive Tool & Command Test Runner**: pre-fills JSON arguments from `inputSchema`, runs the tool, and shows output, errors, and timing.
- **Safe Update Preview & Ref Pinning**: preview incoming commits and changed files before applying a GitHub update, and pin/unpin a branch, tag, or commit SHA.
- **Full Reload**: reloads backend manifests, packs, and frontend ES modules cleanly.

---

## Plugin Folder & Manifest (`edzet-plugin.json`)

```text
my-plugin/
  edzet-plugin.json
  index.js
  styles.css          (optional)
  skills/<name>/SKILL.md   (optional)
  templates/*.json|*.md    (optional)
  styles/*.json            (optional)
```

Legacy manifests named `fusedocs-plugin.json` are still read when `edzet-plugin.json` is absent. Unknown top-level manifest keys are surfaced as non-fatal `warnings` in Plugins Studio rather than silently ignored.

```json
{
  "apiVersion": 1,
  "minEdzetVersion": "0.1.0",
  "id": "my-plugin",
  "name": "My Plugin",
  "version": "1.0.0",
  "description": "Adds custom views, commands, and tools.",
  "author": "Your Name",
  "icon": "Sparkles",
  "kind": "extension",
  "isolation": "host",
  "entry": "index.js",
  "styles": ["styles.css"],
  "permissions": ["editor:read", "ui:chrome", "storage"],
  "dependencies": [],
  "settingsSchema": [
    {
      "key": "greeting",
      "label": "Greeting",
      "type": "string",
      "default": "Hello"
    }
  ],
  "documentKinds": [],
  "theme": null,
  "headlessTools": []
}
```

| Field | Required | Rules & Description |
| --- | --- | --- |
| `apiVersion` | No | Defaults to `1` (currently supported: `1`). |
| `minEdzetVersion` | No | Minimum SemVer of Edzet required to enable the plugin. |
| `id` | Yes | Matches `^[a-z0-9][a-z0-9_-]{0,63}$`. |
| `name` | Yes | 1–80 single-line characters. |
| `version` | No | Defaults to `0.0.0`. |
| `description` | No | Up to 500 characters. |
| `author` | No | Up to 120 characters. |
| `icon` | No | Curated `@lucide/svelte` icon name (e.g. `Palette`, `Gauge`, `Sparkles`). |
| `kind` | No | `"extension"` (default) or `"theme"`. |
| `isolation` | No | `"host"` (default) or `"sandbox"`. |
| `entry` | No | Relative `.js` or `.mjs` file inside the plugin folder (defaults to `index.js` when present). |
| `styles` | No | Up to 16 relative `.css` files loaded while enabled. |
| `permissions` | No | Array of canonical capability strings (see below). Unknown permissions are rejected. |
| `dependencies` | No | Array of required plugin IDs checked on enable. |
| `settingsSchema` | No | Array of typed fields (`string`, `boolean`, `number`, `select`, `color`, `multiline`) rendered in Plugins Studio. |
| `documentKinds` | No | Array of `{ id, label, icon?, defaultTemplate?, frontmatterDefaults?, preferredView? }` custom document kinds. |
| `theme` | No | Theme pack spec: `{ label?, tokens?, lightTokens?, darkTokens?, fonts? }`. |
| `headlessTools` | No | Declarative tools (`{ name, description, inputSchema?, handler, template? }`) runnable in standalone `edzet mcp` without a webview. |

---

## Permissions Taxonomy (12 Capabilities)

Every API method enforces both **liveness** (throws after unload; during `deactivate()` only `storage` and `settings` remain available) and **permission** checks against the manifest's `permissions` array:

| Permission | Grants |
| --- | --- |
| `editor:read` | `editor.getActiveDocument`, `getContent`, `getSelection`, `getSelections`, `getBlocks`, `getActiveBlock`, `getStats`, `document.getMeta`, `getAllMeta` |
| `editor:write` | `editor.setContent`, `replaceSelection`, `insertAtCursor`, `replaceRange`, `openDocument`, `scrollToOffset`, `scrollToHeading`, `setDecorations`, `clearDecorations`, `registerInputRule`, `document.setMeta`, `deleteMeta` |
| `workspace:read` | `workspace.listDocuments`, `getDocument`, `listFolders`, `searchDocuments`, `listRevisions`, `listStyles`, `listTemplates`, `listDocumentKinds` |
| `workspace:write` | `workspace.createDocument`, `updateDocument`, `deleteDocument`, `duplicateDocument`, `moveDocument`, `createFolder`, `renameFolder`, `createRevision`, `applyTemplate`, `registerDocumentKind` |
| `media:read` | `workspace.listMedia`, `mediaUrl` |
| `media:write` | `workspace.importMedia`, `deleteMedia` |
| `ai:tools` | `ai.registerTool`, `registerInlineAction`, `registerChatCommand`, `registerContextProvider`, `registerMessageAction` |
| `ai:hooks` | Registering `ai:prompt`, `ai:response`, `ai:runStart`, `ai:toolCall`, `ai:chatResponse`, `ai:runEnd` hooks |
| `ui:css` | `ui.injectCSS`, manifest `styles`, theme tokens |
| `ui:chrome` | `ui.registerMastheadButton`, `registerPanel`, `registerDocumentView`, `registerSelectionAction`, `registerExportFormat`, `registerStatusItem`, `registerContextMenuItem`, `registerSidebarBadge`, `openModal`, `confirm`, `showQuickPick`, `notify`, `commands.*`, `editor.registerBlockRenderer`, `io.registerImporter`, `io.registerPublisher` |
| `storage` | `storage.*`, `settings.*` |
| `network` | Declared for external HTTP/publishing (e.g. `io.registerPublisher`); highlighted prominently during review |

Non-AI hooks require no extra permission. User-triggered `context.insert` (slash commands) and `context.replace` (selection actions) require no permission because the user explicitly invoked them.

---

## `EdzetPluginAPI` Reference

Install `@edzet/plugin-types` (`packages/plugin-types/`) for complete TypeScript / JSDoc autocomplete.

- **`api.plugin`**: `{ id, name, version, permissions }`
- **`api.document`**: `getMeta(key, opts?)`, `getAllMeta(opts?)`, `setMeta(key, value, opts?)`, `deleteMeta(key, opts?)` — reads/writes namespaced YAML frontmatter under `meta.<plugin-id>` without touching reserved core keys.
- **`api.editor`**: `getContent()`, `setContent(text)`, `getSelection()`, `getSelections()`, `getBlocks()`, `getActiveBlock()`, `getStats()`, `replaceSelection(text)`, `insertAtCursor(text)`, `replaceRange(start, end, text)`, `getActiveDocument()`, `openDocument(id)`, `scrollToOffset(offset)`, `scrollToHeading(heading)`, `setDecorations(group, decorations)`, `clearDecorations(group?)`, `registerInputRule(rule)`, `registerBlockRenderer(renderer)` (HTML output is sanitized before display and export).
- **`api.commands`**: `registerSlashCommand(cmd)`, `registerCommand(cmd)` (global Command Palette entry with optional `shortcut`, `category`, `when`, and user-customizable keybindings with conflict detection).
- **`api.ui`**: `registerMastheadButton(btn)` (supports `icon`, `when`, `active`, `popover`), `registerPanel(panel)`, `registerDocumentView(view)` (`replace` or `split` mode with `onUpdate`), `registerSelectionAction(action)`, `registerExportFormat(format)`, `registerStatusItem(item)` (left/right aligned, priority-sorted, no colored dots), `registerContextMenuItem(item)` (`canvas`, `document`, `folder`, `more`), `registerSidebarBadge(badge)`, `openModal(modal)`, `confirm(options)`, `showQuickPick(items, options?)`, `injectCSS(css)`, `notify(message)`.
- **`api.ai`**: `registerTool(tool)` (JSON Schema validated, exposed in MCP Search Mode and `--full` mode as `edzet_plugin_<id>__<name>`), `registerInlineAction(action)` (integrates into `InlineSlip` with register dial, Thinking, Stop, Review/Diff, Apply), `registerChatCommand(cmd)` (`/` commands in chat), `registerContextProvider(provider)` (`@context` providers in chat), `registerMessageAction(action)`.
- **`api.io`**: `registerImporter(importer)` (creates documents with kind and frontmatter metadata), `registerPublisher(publisher)` (with `AbortSignal` and progress reporting).
- **`api.storage`**: `get(opts?)`, `set(data, opts?)`, `patch(patch, opts?)`, `delete(key, opts?)`, `reset(opts?)` — supports `{ scope: 'global' | 'vault' }`.
- **`api.settings`**: `get(key)`, `getAll()`, `set(key, value, opts?)`, `onChange(listener)` — merges `settingsSchema` defaults with global and vault-scoped overrides.
- **`api.workspace`**: `listDocuments()`, `getDocument(id)`, `createDocument(input)`, `updateDocument(id, patch)`, `deleteDocument(id)`, `duplicateDocument(id)`, `moveDocument(id, folderId)`, `listFolders()`, `createFolder(name)`, `renameFolder(id, name)`, `searchDocuments(query, opts?)`, `listRevisions(docId)`, `createRevision(docId, label)`, `listMedia()`, `importMedia(filename, data)`, `mediaUrl(path)`, `deleteMedia(path, opts?)`, `listStyles()`, `listTemplates()`, `applyTemplate(templateId, opts?)`, `listDocumentKinds()`, `registerDocumentKind(kind)`.
- **`api.hooks`**: `addAction(name, fn, priority?)`, `addFilter(name, fn, priority?)`, `doAction(name, ...args)`, `applyFilters(name, value, ...args)`, `applyFiltersSync(name, value, ...args)`.

---

## Complete Hooks Reference (28 Hooks)

Default priority is `10` (lower numbers run first; equal priorities run in registration order). Registering an unknown hook name logs a diagnostic warning.

| Hook | Kind | Payload / Filtered Value |
| --- | --- | --- |
| `app:ready` | Action | Fired once when the app shell finishes starting. |
| `vault:open` | Action | Fired when a vault folder is opened. |
| `vault:close` | Action | Fired before switching away from or closing a vault. |
| `document:beforeOpen` | Filter | `{ id, ... }` before a document opens. |
| `document:open` | Action | `PluginDocument` when a document becomes active. |
| `document:change` | Action | `PluginDocument` when the open document body changes. |
| `document:close` | Action | `PluginDocument` when leaving a document. |
| `document:create` | Action | `PluginDocument` after a document is created. |
| `document:delete` | Action | `{ id }` after a document is deleted. |
| `document:beforeSave` | Filter | `{ title, body }` before saving to disk/SQLite. |
| `document:afterSave` | Action | `PluginDocument` after a save completes. |
| `selection:change` | Action | `EditorSelection \| null` when the editor caret/selection moves. |
| `editor:paste` | Filter | Pasted text/payload before insertion. |
| `editor:drop` | Filter | Dropped payload before insertion. |
| `markdown:beforeRender` | Sync Filter | Markdown string before rendering to HTML. |
| `markdown:afterRender` | Sync Filter | Rendered HTML string (sanitized via `sanitizePluginHTML` before display/export). |
| `html:css` | Filter | Publication CSS string + `{ documentId, purpose, format? }`. |
| `export:before` | Filter | `{ documentId, format, ext }` before running an export. |
| `export:after` | Action | `{ documentId, format, path }` after export completes. Built-in formats use `markdown`, `html`, `docx`, `pdf`, `html_pdf`; plugin formats use the composite key `<pluginId>:export:<formatId>`. |
| `media:beforeImport` | Filter | `{ filename, data }` before saving a media asset. |
| `media:afterImport` | Action | `{ filename, path }` after saving a media asset. |
| `theme:change` | Action | `{ mode, themeId }` when light/dark appearance or active theme pack changes. |
| `ai:prompt` | Filter | Prompt text before sending to an AI harness (requires `ai:hooks`). |
| `ai:response` | Filter | Final AI response text (requires `ai:hooks`). |
| `ai:runStart` | Action | Run start metadata (requires `ai:hooks`). |
| `ai:toolCall` | Action | Tool call metadata (requires `ai:hooks`). |
| `ai:chatResponse` | Action | Chat response event (requires `ai:hooks`). |
| `ai:runEnd` | Action | Run completion metadata (requires `ai:hooks`). |

---

## Binary Exports & Export Rendering Parity

- **Binary exports**: `registerExportFormat` handlers may return `string | Uint8Array | ArrayBuffer | Blob` (or `{ content, filename? }`). Binary outputs are saved via `SaveCustomExportBytes` through the native file dialog (up to 16 MiB, with safe extension validation).
- **Unified HTML/PDF rendering parity**: When exporting to HTML or PDF, Edzet passes sanitized pre-rendered HTML from the frontend Markdown + plugin block renderer pipeline (`RenderedHTML`) to the Go exporter, which sanitizes it again via `export.SanitizeHTML`. Custom block renderers and `markdown:*` filters render identically in the editor, HTML view, and exported HTML/PDF.

---

## Theme Packs, Content Packs, Vault Plugins & Headless Tools

- **Theme packs (`kind: "theme"`)**: Declare `theme` tokens (`tokens`, `lightTokens`, `darkTokens`, `fonts`) and/or `styles`. Only one theme pack is active at a time; inactive theme stylesheets are disabled (`media="not all"`) and their `html:css` filters are skipped.
- **Bundled content packs**: Any enabled plugin can ship `templates/*.json` (or `.md`), `styles/*.json`, and `skills/<name>/SKILL.md` alongside its code.
- **Per-vault plugins & scoped storage**: Place vault-specific plugins in `<vaultRoot>/.edzet/plugins/`. They start disabled with `PendingReview: true`. Any plugin can also have a per-vault enable/disable override (`SetVaultPluginEnabled`) and vault-scoped storage (`{ scope: 'vault' }`).
- **Headless tools**: Plugins declaring `headlessTools` in `edzet-plugin.json` can execute those tools even in standalone `edzet mcp` stdio mode when no desktop webview is running.

---

## TypeScript & Starter Kit (`@edzet/plugin-types`)

Use `packages/plugin-types/` for standalone TypeScript definitions (`index.d.ts`) and a zero-build starter plugin (`starter/`). Keep `index.d.ts` in sync with `frontend/src/lib/plugins/types.ts` via:

```bash
node packages/plugin-types/scripts/sync.mjs --check
```
