# FuseDocs plugins

A FuseDocs plugin is a folder with a manifest and a JavaScript ES module. FuseDocs loads the module, calls its `activate(api)` function, and the plugin uses `api` to hook into the app: actions and filters in the WordPress style, slash commands, masthead buttons, dock panels, selection actions, export formats, CSS and storage.

Plugins run inside the FuseDocs window with access to your documents. Install only plugins you trust.

## Install a plugin

Open **More (⋯) → Plugins**.

- **Install** takes a GitHub repository as `owner/repo`, `https://github.com/owner/repo` or `https://github.com/owner/repo.git`, plus an optional branch or tag. FuseDocs clones it with `git clone --depth 1` into `~/Library/Application Support/FuseDocs/plugins/<id>/`. **Update** fetches the repository again and swaps the new copy in only if its manifest is valid.
- **Add Local Folder…** links a folder on your Mac. FuseDocs reads it in place and never copies, changes or deletes it. Edit your files and press **Reload**.
- **Reload All** reloads every enabled plugin from disk.
- **Remove** deletes the downloaded copy of a GitHub plugin. For a local plugin it only removes the link and leaves your folder alone.

GitHub installs need `git` on this Mac and use your own git sign-in for private repositories.

## Plugin folder

```text
word-tools/
  fusedocs-plugin.json
  index.js
  style.css        (optional)
```

### `fusedocs-plugin.json`

```json
{
  "id": "word-tools",
  "name": "Word Tools",
  "version": "1.0.0",
  "description": "Word count, uppercase and a plain text export.",
  "author": "Your Name",
  "entry": "index.js",
  "styles": ["style.css"],
  "permissions": ["editor", "workspace:read"]
}
```

| Field | Required | Rules |
| --- | --- | --- |
| `id` | Yes | Must match `^[a-z0-9][a-z0-9_-]{0,63}$`. It names the install folder and cannot change later. |
| `name` | Yes | 1 to 80 characters on one line. |
| `version` | No | A short version string such as `1.2.0`. Defaults to `0.0.0`. |
| `description` | No | Up to 500 characters. |
| `author` | No | Up to 120 characters. |
| `entry` | No | A `.js` or `.mjs` file inside the plugin folder. Defaults to `index.js`. |
| `styles` | No | Up to 16 `.css` files inside the plugin folder. FuseDocs loads them while the plugin is enabled. |
| `permissions` | No | Up to 32 identifiers such as `workspace:read`. They describe what the plugin uses. FuseDocs records them and does not enforce them yet. |

Paths are relative, use `/`, and must stay inside the plugin folder: no `..`, no absolute paths, no hidden files or folders, and no symlinks that point outside the folder.

### Files a plugin can load

FuseDocs serves an enabled plugin's files at `/fusedocs-plugins/<id>/<path>`. It serves only `.js`, `.mjs`, `.css`, `.json`, `.png`, `.jpg`, `.jpeg`, `.gif` and `.webp`, and never a hidden file. Build that URL from your module's own location:

```js
const words = await fetch(new URL('./data/words.json', import.meta.url)).then(response => response.json())
```

Reload imports your entry file again. Modules that the entry imports with a static `import` stay cached until FuseDocs restarts, so keep a plugin in one file, bundle it, or import the other files with the entry's version token:

```js
const { helper } = await import(new URL('./helper.js' + new URL(import.meta.url).search, import.meta.url).href)
```

## Lifecycle

The entry module exports `activate` and, if it needs cleanup of its own, `deactivate`. They can be named exports or the properties of the default export. Both may be async.

```js
export function activate(api) { /* register hooks and UI */ }
export function deactivate() { /* stop timers, close connections */ }
```

- `activate(api)` runs when FuseDocs starts with the plugin enabled, and when you enable, update or reload it. It must finish within 10 seconds.
- `deactivate()` runs when you disable, update, reload or remove the plugin. `api` still works inside it, so a plugin can save its state.
- After `deactivate()`, FuseDocs removes everything the plugin registered: actions and filters, slash commands, masthead buttons, panels, selection actions, export formats, injected CSS, stylesheets and toasts. You do not have to undo those yourself.
- An error in `activate` marks the plugin as failed and shows the message in the Plugins dialog. An error in a hook or a command is caught, shown for that plugin, and does not stop FuseDocs or other plugins.

## Hooks

Hooks follow WordPress. An **action** tells you something happened. A **filter** hands you a value and uses what you return.

```js
api.hooks.addAction(name, callback, priority)
api.hooks.addFilter(name, callback, priority)
await api.hooks.doAction(name, ...args)
const value = await api.hooks.applyFilters(name, value, ...args)
```

- `priority` defaults to `10`. Lower numbers run first. Callbacks with the same priority run in the order they were added.
- `addAction` and `addFilter` return a function that removes the callback.
- Callbacks may be async unless the table says sync. Async callbacks run one at a time.
- A filter that returns `undefined`, or throws, leaves the value unchanged.
- `doAction` and `applyFilters` let a plugin fire hooks of its own for other plugins. Prefix those names with your plugin id.

A `document` argument is `{ id, projectId, folderId, kind, title, body, version, createdAt, updatedAt }`.

### Actions

| Action | Arguments | Fires when |
| --- | --- | --- |
| `app:ready` | `{ plugins }` | The enabled plugins have finished activating at startup. `plugins` lists their ids. |
| `vault:open` | `{ path, name, projectId }` | A folder is opened, and once at startup for the folder that is already open. |
| `document:open` | `document` | A document opens in the editor. |
| `document:change` | `document` | The title or body is edited. It fires on every keystroke, so keep it fast. |
| `document:afterSave` | `document` | The editor saved the document. |
| `document:create` | `document` | A document appears in the open folder, whether from the app, AI, MCP or the disk. |
| `document:delete` | `document` | A document leaves the open folder. You get its last known content. |
| `export:after` | `{ documentId, format, path, filename }` | An export was saved. `format` is a built-in format or a plugin format key. |

### Filters

| Filter | Value | Extra arguments | Notes |
| --- | --- | --- | --- |
| `document:beforeSave` | `{ title, body }` | `document` | Return `{ title, body }` to change what is saved. Keep the change idempotent: the editor shows the saved text, and a changed body ends the block being edited. |
| `markdown:beforeRender` | Markdown string | `{ direction, document }` | **Sync.** The canvas renders one block at a time, so the value is one block there and a whole message in chat. `document` is true on the canvas. |
| `markdown:afterRender` | HTML string | `{ direction, document, source }` | **Sync.** Return the HTML to show. |
| `html:css` | CSS string | `{ documentId, purpose, format }` | The publication CSS for the HTML view (`purpose: 'preview'`) and for HTML and designed PDF exports (`purpose: 'export'`). The result goes through the same CSS sanitizer as a saved design and is not saved to the document. |
| `ai:prompt` | Prompt string | `{ kind, action, harness, model, documentId }` | `kind` is `chat` or `inline`. Return the prompt to send. |
| `ai:response` | Generated text | `{ action, harness, model, documentId, instruction }` | Runs on finished inline AI output before the review, so the user confirms what your filter returned. |

## API reference

### `api.plugin`

`{ id, name, version }` from the manifest.

### `api.editor`

| Method | Returns | Description |
| --- | --- | --- |
| `getContent()` | `string` | The Markdown body of the open document, or `''`. |
| `setContent(text)` | `boolean` | Replaces the body. Returns `false` if no document is open or editing is paused, for example during an AI review. |
| `getSelection()` | `{ start, end, text }` or `null` | The selection as offsets into `getContent()`. `start` equals `end` for a caret. FuseDocs remembers the last selection when focus moves to your panel. |
| `replaceSelection(text)` | `boolean` | Replaces the selected text. |
| `insertAtCursor(text)` | `boolean` | Inserts after the selection or caret. Without one, it appends a new paragraph. |
| `getActiveDocument()` | `document` or `null` | The open document. |
| `openDocument(id)` | `Promise<boolean>` | Opens a document in the editor. |

### `api.commands`

`registerSlashCommand({ id, name, description, run(context) })` adds a command to the `/` palette. `id` is what the user types after the slash: lowercase letters, digits and hyphens, and not a built-in command. `context` is `{ editor, document, insert(text) }`. FuseDocs removes the typed `/id` before it calls `run`, and `insert` writes at that spot.

### `api.ui`

| Method | Description |
| --- | --- |
| `registerMastheadButton({ id, label, title, onClick })` | Adds a button to the masthead. `label` is at most three words. |
| `registerPanel({ id, title, defaultSide, defaultVisible, render(container) })` | Adds a dockable, resizable panel. `render` fills `container` and may return a cleanup function. Returns `{ show(), hide(), toggle(), dispose() }`. The user moves, resizes and closes the panel like any other, and reopens it from **More (⋯)**. Its placement is remembered. |
| `registerSelectionAction({ id, label, title, run(selection, context) })` | Adds a button to the bubble that appears over selected text. `context` is `{ editor, document, replace(text) }`. |
| `registerExportFormat({ id, label, ext, color, run(document) })` | Adds a format to the Export menu. `run` returns a `string`, `Uint8Array`, `ArrayBuffer` or `Blob`, or `{ content, filename }`, up to 16 MiB. FuseDocs asks the user where to save it. Return nothing to cancel. |
| `injectCSS(css)` | Adds a `<style data-plugin-id="…">` tag. Use the FuseDocs CSS variables such as `--ink`, `--muted`, `--accent`, `--glass`, `--bezel` and `--pill` so your UI follows the theme. |
| `notify(message)` | Shows a toast. |

Every `register…` method and `injectCSS` returns a function that removes what it added. `id` values are lowercase letters, digits, hyphens and underscores, and must be unique within your plugin.

### `api.storage`

One JSON object per plugin, up to 256 KiB, saved in the FuseDocs data folder. It is removed when the plugin is removed.

```js
const settings = await api.storage.get()   // {} the first time
await api.storage.set({ ...settings, count: 3 })
```

### `api.workspace`

| Method | Description |
| --- | --- |
| `listDocuments()` | The documents in the open folder. |
| `getDocument(id)` | One document with its body. |
| `createDocument({ title, body, folderId })` | Creates a note. |
| `updateDocument(id, { title, body })` | Updates a document. The open document is edited through the editor, so the canvas stays in step. |
| `listFolders()` | The folders as `{ id, name, parentId }`. |

## Starter plugin

Save these two files in a folder, then choose **Add Local Folder…** and pick it.

`fusedocs-plugin.json`

```json
{
  "id": "word-tools",
  "name": "Word Tools",
  "version": "1.0.0",
  "description": "Word count, uppercase and a plain text export.",
  "author": "Your Name"
}
```

`index.js`

```js
const countWords = text => (text.trim().match(/\S+/g) ?? []).length

export async function activate(api) {
  const settings = await api.storage.get()
  let saves = settings.saves ?? 0

  // A dock panel with a live word count.
  let label = null
  const refresh = () => {
    if (label) label.textContent = countWords(api.editor.getContent()) + ' words · ' + saves + ' saves'
  }
  const panel = api.ui.registerPanel({
    id: 'count',
    title: 'Word Count',
    defaultSide: 'right',
    render(container) {
      label = document.createElement('p')
      label.className = 'word-tools-count'
      container.append(label)
      refresh()
      return () => { label = null }
    },
  })

  // Actions: react to what happens in the app.
  api.hooks.addAction('document:open', refresh)
  api.hooks.addAction('document:change', refresh)
  api.hooks.addAction('document:afterSave', async () => {
    saves++
    refresh()
    await api.storage.set({ saves })
  })

  // Filters: change values on their way through the app.
  api.hooks.addFilter('document:beforeSave', ({ title, body }) => ({ title: title.trim() || 'Untitled', body }))
  api.hooks.addFilter('markdown:afterRender', html => html.replaceAll('(c)', '©'))
  api.hooks.addFilter('html:css', css => css + '\nh1 { letter-spacing: 0.02em; }')
  api.hooks.addFilter('ai:prompt', prompt => prompt + '\nKeep sentences short.', 20)

  // UI: a slash command, a selection action, a masthead button and an export format.
  api.commands.registerSlashCommand({
    id: 'today',
    name: 'Insert Date',
    description: "Insert today's date",
    run: context => context.insert(new Date().toISOString().slice(0, 10)),
  })
  api.ui.registerSelectionAction({
    id: 'upper',
    label: 'Uppercase',
    title: 'Make the selection uppercase',
    run: (selection, context) => context.replace(selection.text.toUpperCase()),
  })
  api.ui.registerMastheadButton({
    id: 'count',
    label: 'Words',
    title: 'Show or hide the word count',
    onClick: () => panel.toggle(),
  })
  api.ui.registerExportFormat({
    id: 'text',
    label: 'Plain Text',
    ext: 'txt',
    color: '#0f766e',
    run: document => document.title + '\n\n' + document.body,
  })

  api.ui.injectCSS('.word-tools-count { margin: 0; color: var(--muted); font-variant-numeric: tabular-nums; }')
  api.ui.notify('Word Tools is ready')
}

export function deactivate() {
  // FuseDocs removes the hooks, UI and CSS registered above. Stop your own timers here.
}
```

## MCP

Agents can see and switch installed plugins through the FuseDocs MCP server: `fusedocs_list_plugins`, `fusedocs_enable_plugin` and `fusedocs_disable_plugin`. Installing and removing plugins stays in the Plugins dialog.
