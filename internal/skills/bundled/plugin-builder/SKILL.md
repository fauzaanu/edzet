---
name: plugin-builder
description: Build, inspect, update, and run FuseDocs Plugins 2.0 extensions, hooks, UI panels, and plugin-exposed AI tools via MCP.
---

# FuseDocs Plugin Builder

FuseDocs plugins extend the desktop app and expose live AI tools. Use the `plugins` MCP category to inspect, operate, and author plugins.

## MCP Workflow
1. Inspect existing plugins with `fusedocs_list_plugins` and `fusedocs_get_plugin`.
2. Read built-in starter plugins as working examples via `fusedocs_read_plugin_file` (for example `id: "reading-stats"`, `path: "index.js"`).
3. Create a custom plugin with `fusedocs_create_plugin` (`id`, `name`, `description`, `entryCode`, optional `stylesCss`). It installs and loads live in the open desktop app unless `enable: false`.
4. Check `fusedocs_get_plugin` for any load error, refine files with `fusedocs_update_plugin_file`, and trigger `fusedocs_reload_plugins` if needed.
5. Discover live plugin tools via `fusedocs_list_plugin_tools` (or `fusedocs_search_tools` in category `plugins`) and run them with `fusedocs_call_plugin_tool` (or directly via `fusedocs_call_tool`).

## Plugins 2.0 ES Module API
A plugin is a self-contained ES module with no build step and no npm imports:

```js
export function activate(api) { /* register features */ }
export function deactivate() { /* optional cleanup */ }
```

- `api.plugin`: `{ id, name, version }`
- `api.editor`: `getContent()`, `setContent(text)`, `getSelection() -> { start, end, text } | null`, `replaceSelection(text)`, `insertAtCursor(text)`, `getActiveDocument() -> { id, title, body, kind } | null`
- `api.commands.registerSlashCommand({ id, name, description, run(ctx) })` (`ctx.insert(text)`, `ctx.editor`, `ctx.document`)
- `api.ui.registerPanel({ id, title, defaultSide: 'left' | 'right', render(container) { /* return optional cleanup fn */ } }) -> { show, hide, toggle }`
- `api.ui.registerMastheadButton({ id, label, title, onClick() })`
- `api.ui.registerSelectionAction({ id, label, run(selection, ctx) })` (`ctx.replace(text)`)
- `api.ui.registerExportFormat({ id, label, ext, run(document) -> string })`
- `api.ui.injectCSS(css)`, `api.ui.notify(message)`
- `api.ai.registerTool({ name, description, inputSchema, execute(args) })` — `name` is `snake_case`, `inputSchema` is a JSON Schema object, and `execute` returns a JSON value.
- `api.hooks.addAction(name, fn)` — `app:ready`, `document:open`, `document:close`, `document:change`, `document:afterSave`, `document:create`, `document:delete`, `export:after`. Document hooks receive `{ id, title, body, kind }`.
- `api.hooks.addFilter(name, fn)` — `document:beforeSave` (`{ title, body }`), `markdown:beforeRender` (sync Markdown), `markdown:afterRender` (sync HTML), `html:css` (publication CSS), `ai:prompt`, `ai:response`.
- `api.storage`: `get()` and `set(object)` persist one JSON object per plugin.
- `api.workspace`: `listDocuments()`, `getDocument(id)`, `createDocument({ title, body })`, `updateDocument(id, { title, body })`, `listFolders()`.

## Authoring Rules
- IDs use lowercase letters, digits, and hyphens.
- Button labels have at most three words.
- Build panel DOM safely with `document.createElement` and `textContent` (avoid raw `innerHTML` with untrusted content).
- Style with FuseDocs CSS variables: `var(--ink)`, `var(--muted)`, `var(--accent)`, `var(--bezel)`, `var(--surface)`, `var(--pill)`.
- Tell the user what the new plugin adds and how to use it.
