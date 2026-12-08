---
name: plugin-builder
description: Build and run Edzet Plugins 2.0 extensions and AI tools.
---

## MCP workflow
- Inspect: `edzet_list_plugins`, `edzet_get_plugin` (state, load error), `edzet_read_plugin_file` (live examples).
- Author: `edzet_create_plugin` (`id`, `name`, `entryCode` → `index.js`; optional `description`, `version`, `stylesCss` → `styles.css`, `permissions`, `enable` defaulting true), then `edzet_update_plugin_file` (other manifest fields, fixes), `edzet_reload_plugins`.
- Run: `edzet_list_plugin_tools`, `edzet_call_plugin_tool`.
- Unconfirmed AI-created plugins start disabled with `pendingReview: true` until the user enables them in Plugins Studio.

## `edzet-plugin.json`
- `apiVersion: 1`, `minEdzetVersion`, `id`, `name`, `version`, `description`, `author`, `icon` (Lucide), `entry`, `styles[]`, `permissions[]`, `dependencies[]` (plugin ids)
- `kind`: `extension` | `theme`; `isolation`: `host` | `sandbox`
- `settingsSchema[]`: `{key,label,type,description,default,min,max,placeholder,options:[{label,value}]}`; types `string|boolean|number|select|color|multiline`
- `documentKinds[]`: `{id,label,icon,defaultTemplate,frontmatterDefaults,preferredView}`
- `theme`: `{label,tokens,lightTokens,darkTokens,fonts}`
- `headlessTools[]` (work in `edzet mcp` without the app): `{name,description,handler,inputSchema}`; handlers `template`, `word_count`, `reading_stats`, `json_transform`, `frontmatter_read`

## Permissions (calls without them throw)
- `editor:read`: `editor.get*`, `document.getMeta/getAllMeta`
- `editor:write`: `setContent`, `replaceSelection`, `insertAtCursor`, `replaceRange`, `openDocument`, `scrollTo*`, `setDecorations`, `registerInputRule`, `document.setMeta/deleteMeta`
- `workspace:read`: `list*` (except media), `getDocument`, `searchDocuments`
- `workspace:write`: `create*`, `updateDocument`, `deleteDocument`, `duplicateDocument`, `moveDocument`, `renameFolder`, `applyTemplate`, `registerDocumentKind`
- `media:read` / `media:write`: `listMedia`, `mediaUrl` / `importMedia`, `deleteMedia`
- `ai:tools`: `ai.register*`
- `ai:hooks`: `ai:*` hooks
- `ui:css`: `ui.injectCSS`, `styles`, theme tokens
- `ui:chrome`: `ui.register*`, modals, `notify`, `commands.*`, `registerBlockRenderer`, `io.*`
- `storage`: `storage.*`, `settings.*`
- `network`: external HTTP

Non-AI hooks, `ctx.insert` and `ctx.replace` need none. `deactivate()` may use only `storage`/`settings`.

## Module
One ES module, no build or npm imports: `export function activate(api)`, optional `export function deactivate()`. `sandbox`: single file, async API, no DOM APIs (panels, views, modals, status items, badges, block renderers) or `markdown:*` hooks.

## `api`
- `plugin`: `{id,name,version,permissions}`
- `document` (frontmatter `meta.<plugin id>`): `getMeta(key,{documentId?})`, `getAllMeta()`, `setMeta(key,value)`, `deleteMeta(key)`
- `editor`: `getContent()`, `setContent(text)`, `getSelection()`→`{start,end,text}`, `getSelections()`, `getBlocks()`/`getActiveBlock()`→`{index,type,start,end,text}`, `getStats()`→`{words,characters,charactersNoSpaces,paragraphs,sentences,readingMinutes}`, `replaceSelection(text)`, `insertAtCursor(text)`, `replaceRange(start,end,text)`, `getActiveDocument()`, `openDocument(id)`, `scrollToOffset(n)`, `scrollToHeading(text)`, `setDecorations(group,[{start,end,className,message,severity,fixes}])`, `clearDecorations(group?)`, `registerInputRule({id,match:RegExp,replace(match)})`, `registerBlockRenderer({id,language,render(source,ctx)})`→sanitized HTML
- `commands`: `registerSlashCommand({id,name,description,run(ctx)})` (`ctx.insert/editor/document`), `registerCommand({id,name,description,category,shortcut:'Mod+Shift+K',when,run})`
- `ui` (`when({document,kind,selection})`):
  - `registerMastheadButton({id,label,title,icon,when,active,popover:[{label,icon,run}]|fn,onClick})`
  - `registerPanel({id,title,defaultSide,defaultVisible,render(el)})`→`{show,hide,toggle,dispose}`
  - `registerDocumentView({id,label,icon,mode:'replace'|'split',when,render(el,doc),onUpdate(doc)})`→`{open,close,dispose}`
  - `registerSelectionAction({id,label,title,run(selection,ctx)})`
  - `registerExportFormat({id,label,ext,color,run(doc)})`: return string, `Uint8Array`, `ArrayBuffer`, `Blob` or `{content,filename}` (binary ≤16 MiB); nothing cancels
  - `registerStatusItem({id,align:'left'|'right',priority,text,tooltip,icon,when,onClick})`→`{update({text,tooltip,icon}),dispose}`
  - `registerContextMenuItem({id,target:'canvas'|'document'|'folder'|'more',label,icon,when,run(ctx)})`
  - `registerSidebarBadge({id,forDocument(doc),forFolder(folder)})`→`{text?,icon?,title?}`
  - `openModal({title,size,render(el,close)})`, `confirm({title,message,confirmLabel,danger})`, `showQuickPick(items,{title,placeholder})`, `injectCSS(css)`, `notify(message)`
- `ai`:
  - `registerTool({name,description,inputSchema,execute(args)})`: snake_case name, JSON result
  - `registerInlineAction({id,label,hint,icon,scope:'selection'|'line'|'both',supportsRegister,prompt,systemHint,run(ctx),onApply(result,ctx),when})`: `prompt` (AI) or `run` (local; null skips review)
  - `registerChatCommand({id,name,description,run(args,{document})})`
  - `registerContextProvider({id,label,description,provide({document,query})})`
  - `registerMessageAction({id,label,icon,when,run({role,text})})`
- `io`: `registerImporter({id,label,extensions:['.ext'],import({name,data,text})})`→`{title,body,kind,meta}`; `registerPublisher({id,label,icon,publish(doc,{signal,progress(message,fraction)})})`→`{url?,message?}`
- `storage` (one JSON object): `get()`, `set(obj)`, `patch(obj)`, `delete(key)`, `reset()`; option `{scope:'global'|'vault'}`
- `settings`: `get(key)` (async), `getAll()`, `set(key,value,{scope})`, `onChange(fn)`
- `workspace`: `listDocuments`, `getDocument`, `createDocument({title,body,folderId,kind})`, `updateDocument(id,{title,body})`, `deleteDocument`, `duplicateDocument`, `moveDocument(id,folderId)`, `listFolders`, `createFolder(name)`, `renameFolder`, `searchDocuments(query,{folderId,limit})`, `listRevisions`, `createRevision(id,label)`, `listMedia`, `importMedia(filename,bytes|Blob)`, `mediaUrl(path)`, `deleteMedia(path,{force})`, `listTemplates`, `applyTemplate(id,{folderId,title})`, `listDocumentKinds`, `registerDocumentKind(spec)`
- `hooks`: `addAction(name,fn,priority?)`, `addFilter(name,fn,priority?)`, `doAction`, `applyFilters`, `applyFiltersSync`

## Hooks (lower `priority` first, default 10)
- App: `app:ready`, `vault:open`, `vault:close`, `theme:change`
- Document: `document:beforeOpen`, `document:open`, `document:change`, `document:close`, `document:create`, `document:delete`, `document:beforeSave` (filter `{title,body}`), `document:afterSave`
- Editor: `selection:change`, `editor:paste`, `editor:drop` (filters; `handled: true` takes over)
- Render: `markdown:beforeRender`, `markdown:afterRender` (sync filters), `html:css` (needs `html-design` on)
- Export: `export:before` (filter `{documentId,format,title,content,htmlCss}`; `false`/`{cancel:true}` cancels), `export:after` (`{documentId,format,path,filename}`; plugin format = `<plugin id>:export:<format id>`)
- Media: `media:beforeImport` (filter `{filename,data}`; `false`/`null`/`{reject:true}` skips), `media:afterImport` (`{filename,path}`)
- AI: `ai:prompt`, `ai:response`, `ai:runStart`, `ai:toolCall`, `ai:chatResponse`, `ai:runEnd`

## Rules
- Plugin ids: lowercase, digits, hyphens. `documentKinds` ids: `^[a-z][a-z0-9_-]{0,47}$`.
- Labels ≤3 words. No coloured status dots.
- English LTR chrome; `dir="auto"` on user content.
- `createElement`/`textContent`, never untrusted `innerHTML`.
- CSS vars: `--ink`, `--muted`, `--accent`, `--bezel`, `--surface`, `--pill`, `--line`.
- `render` returns cleanup.
- Declare only needed permissions; tell the user what was added and to review/enable it in Plugins Studio.
