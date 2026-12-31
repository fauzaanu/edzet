---
name: plugin-builder
description: Build and run Edzet Plugins 3.0 extensions and AI tools.
---

## MCP workflow
- Inspect: `edzet_list_plugins`, `edzet_get_plugin` (state, load error), `edzet_read_plugin_file` (live examples).
- Author: `edzet_create_plugin` (`id`, `name`, `entryCode` → `index.js`; optional `description`, `version`, `stylesCss` → `styles.css`, `permissions`, `enable` defaulting true), then `edzet_update_plugin_file` (other manifest fields, fixes), `edzet_reload_plugins`.
- Run: `edzet_list_plugin_tools`, `edzet_call_plugin_tool`.
- Trust on enable: an AI-created plugin the user has not confirmed starts disabled with `pendingReview: true`. Tell the user what it does and to review and enable it in Plugins Studio.

## Examples: the 15 bundled plugins
Read them with `edzet_read_plugin_file` (`path: "index.js"`). They use only the public API.
- `html-design`: document view (`registerDocumentView`), inline action, `document-designer` skill.
- `slide-design`: declarative deck design packs (`decks/themes/*.json`, `decks/layouts/*.json`, `decks/starters/*.json`) and the `presentation-designer` skill (`metadata: { edzet-default-for: "presentation" }`).
- `reading-stats`: status item with `replacesCoreSlot`, panel, slash commands, AI tool, settings.
- `callouts`: `markdown:afterRender`, scoped `injectCSS`, `html:css` for exports.
- `editorial-theme`: theme pack, `html:css` at priority 5.
- `toc-generator`: slash command and AI tool.
- `openrouter`: AI provider (`ai.registerProvider`), `api.net.stream` SSE, `api.secrets`, settings page.
- `openrouter-voice`: cloud voice provider (`voice.registerProvider`), dual-catalog discovery (`/models` audio LLMs + `/audio/transcriptions/models` STT), chunked base64 WAV, `api.secrets`, global-only HTTPS settings page.
- `whisper-voice`: voice provider (`voice.registerProvider`), `api.net.downloadToData` inside `api.jobs.run`, web worker ONNX WASM inference, settings page.
- `read-aloud`: `api.net.downloadToData` inside `api.jobs.run`, web worker, panel, commands, settings page.
- `dhivehi-thaana`: opt-in Dhivehi Dictionary sidebar panel (`registerPanel`), command, `dhivehi-thaana` skill, and gated Radheef/dictionary MCP tools.
- Skill-only: `moodboard-designer`, `writing-styles` (opt-in), `plugin-builder`, `workspace-organizer`, `writing-assistant` (empty `activate`, `skills/<name>/SKILL.md`).

## Avoid these operations
- Claiming core extensions or accessing arbitrary paths. Keep private artifacts in `api.data`.
- Host file paths, symlinks, `..`, another plugin's data or secrets, SQL against Edzet's core database.
- Listening on a port or accepting inbound requests. Network is outbound only and rate limited.
- Spawning processes or shell commands.
- Starting Edzet Chat or inline AI runs, or steering the AI CLIs. Register tools and user-triggered actions instead.
- Hiding or restyling Edzet's own chrome. `isolation: "sandbox"` is retired and ignored.

## `edzet-plugin.json`
- `apiVersion: 1`, `minEdzetVersion`, `id`, `name`, `version`, `description`, `author`, `icon` (Lucide), `entry`, `styles[]`, `permissions[]`, `dependencies[]` (plugin ids)
- `kind`: `extension` | `theme`
- `settingsSchema[]`: `{key,label,type,description,default,min,max,placeholder,options:[{label,value}]}`; types `string|boolean|number|select|color|multiline|secret` (`secret` is stored with `api.secrets`)
- `documentKinds[]` (Document subtypes, still `.edzet` Markdown): `{id,label,icon,defaultTemplate,frontmatterDefaults,preferredView}`
- `fileFormats[]` (standalone vault files, 16 MiB max) accepts `{id,label,extensions,defaultExtension?,binary?,icon?,description?}`. Bind with `api.editor.registerFileFormatEditor(id, {createInitialContent?, mount(container,ctx)})` using `ui:chrome`, `workspace:read` and `workspace:write` for creation and saving. Use `ctx.file.readText()` or `readBytes()`, mark edits with `ctx.setDirty(true)` and return `{serialize, reload?, dispose?}`. Honor `ctx.signal`. Edzet checks disk revisions and writes raw bytes.
- `theme`: `{label,tokens,lightTokens,darkTokens,fonts}`
- `decks`: `{themes?,layouts?,starters?}` — declarative JSON-only slide design packs (`decks/themes/*.json`, `decks/layouts/*.json`, `decks/starters/*.json`). Auto-discovered from `decks/{themes,layouts,starters}/`, namespaced as `plugin:<id>:<stem>`, zero extra permissions, no CSS, code or remote URLs.
- `skills/<name>/SKILL.md`: Agent Skills shipped by the plugin. Optional frontmatter `metadata: { edzet-default-for: "presentation" }` (works for any document kind or plugin `documentKind`) turns the skill on by default for chats on that kind.
- `headlessTools[]` (work in `edzet mcp` without the app): `{name,description,handler,inputSchema}`; handlers `template`, `word_count`, `reading_stats`, `json_transform`, `frontmatter_read`, `index_query`, `link_graph`, `task_list`, `data_read`, `wasm` (with `wasmModule`), `go` (with `file: "tools/total.go"` and `runtime:go`, tool arguments bound to `input`, return a JSON value)

## Permissions (calls without them throw)
- `editor:read`: `editor.get*`, `document.getMeta/getAllMeta`, `slides.get*` (including `getDesign`), `sheets.get*/readRange`
- `editor:write`: `setContent`, `replaceSelection`, `insertAtCursor`, `replaceRange`, `openDocument`, `scrollTo*`, `setDecorations`, `registerInputRule`, `registerSuggester`, `registerKeymap`, `document.setMeta/deleteMeta`, `slides.insertSlide/updateSlide/setDesign`, `sheets.setCellValues`
- `workspace:read`: `workspace.list*` (except media), `getDocument`, `searchDocuments`, `index.*`, `links.*`, `tags.*`, `tasks.*`
- `workspace:write`: `create*`, `updateDocument`, `deleteDocument`, `duplicateDocument`, `moveDocument`, `renameFolder`, `applyTemplate`, `registerDocumentKind`
- `media:read` / `media:write`: `listMedia`, `mediaUrl`, `index.listMedia` / `importMedia`, `deleteMedia`
- `ai:tools`: `ai.register*` except `registerProvider`
- `ai:hooks`: `ai:*` hooks
- `ai:provider`: `ai.registerProvider`
- `voice:provider`: `voice.registerProvider` (receives mic audio only during user-started dictation when selected)
- `ui:css`: `ui.injectCSS`, `styles`, theme tokens
- `ui:chrome`: `ui.register*`, `activateTab`, modals, `notify`, `commands.*`, `registerBlockProcessor`, hover, gutter, fold and inline-widget providers, `io.*`, `search.registerProvider`
- `storage`: `storage.*`, `settings.*`, `secrets.*`, `data.*`
- `database` grants `api.db` for this plugin's SQLite databases. Keep `db/` reserved.
- `runtime:go` grants `api.runtime.runGo` and headless Go tools.
- `runtime:python` and `runtime:r` grant `api.runtime.runPython` and `api.runtime.runR` respectively. Request only the language you use.
- `network`: `net.*`, `oauth.authorize` (`net.downloadToData` also needs `storage`)

`jobs.*`, `voice.getState()`, non-AI hooks, `ctx.insert` and `ctx.replace` need none. `deactivate()` may use only `storage`/`settings`.

## Databases and scripts

- Use `await api.db.migrate([{version:1, sql:'CREATE TABLE notes(id TEXT PRIMARY KEY, body TEXT)'}], opts)` with increasing versions. Each migration accepts an optional name and one SQL string or an array. Use one statement per string. Bind values via `await api.db.exec('INSERT INTO notes VALUES (?, ?)', [id, body], opts)`. Never build SQL from input.
- `api.db.query(sql, params, opts)` returns `{columns, rows, truncated}`. Paginate at 10,000 rows or 8 MiB. `api.db.transaction([{sql, params}], opts)` commits atomically. Inspect with `api.db.info(opts)`, release with `api.db.close(opts)`. Options default to `{scope:'global', name:'main'}`. Use `scope:'vault'` for data that travels with the active vault. Four databases per scope, 512 MiB each globally or 128 MiB in a vault. No attachments or configuration changes.
- Any runtime grant enables `await api.runtime.status()`. Check `go`, `python` or `r` for `ready` and installed `libraries`. Installed IDs include user-approved PyPI and CRAN packages. Direct users to Settings → Runtimes for missing interpreters or libraries. Go runs expressions or statements in the built-in sandbox. Edzet manages Python and R installations, but scripts retain OS permissions. Only run trusted code.
- Try `await api.runtime.runGo({code:'sum(input["values"]) + args[0]', input:{values:[1,2]}, args:[3]})`. Supply inline `code` or a packaged relative `file` ending in `.go`, `.py` or `.R`. Pass data via JSON `input` and `args`. Check `ok` and handle `error` before using `value`, `matrix` or `stdout`. Limit source to 512 KiB and input and output to 4 MiB each. Three concurrent scripts per plugin. Both APIs accept `timeoutMs` (5,000 default, 30,000 maximum).

## Module
One ES module, no build or npm imports: `export function activate(api)`, optional `export function deactivate()`. WASM and workers load from the plugin's own folder (`/edzet-plugins/<id>/`).

## `api`
- `plugin`: `{id,name,version,permissions}`
- `document` (frontmatter `meta.<plugin id>`): `getMeta(key,{documentId?})`, `getAllMeta()`, `setMeta(key,value)`, `deleteMeta(key)`
- `editor`: `getContent()`, `setContent(text)`, `getSelection()`→`{start,end,text}`, `getSelections()`, `getBlocks()`/`getActiveBlock()`→`{index,type,start,end,text}`, `getStats(text?)`→`{words,characters,charactersNoSpaces,paragraphs,sentences,readingMinutes}`, `replaceSelection(text)`, `insertAtCursor(text)`, `replaceRange(start,end,text)`, `getActiveDocument()`, `openDocument(id)`, `scrollToOffset(n)`, `scrollToHeading(text)`, `setDecorations(group,[{start,end,className,message,severity,fixes}])`, `clearDecorations(group?)`, `registerInputRule({id,match:RegExp,replace(match)})`
  - Writes return `false` while an AI run locks the document.
  - Surface: `registerBlockProcessor(language,{render(source,el,ctx),renderStatic(source,ctx)})` (live fenced blocks; `renderStatic` is the export HTML), `registerSuggester`, `registerHoverProvider`, `registerGutterProvider`, `registerFoldProvider`, `registerInlineWidget`, `registerKeymap`. `registerBlockRenderer` is deprecated.
- `slides`: `getActiveSlide()`, `getSlides()`, `insertSlide({layout,variant,section,slots,title,body,notes},position?)`, `updateSlide(indexOrId,{layout,variant,section,slots,title,body,notes,hidden,text})`, `getDesign()`, `setDesign({themeId,theme,sections,layouts})`, `listDesigns(search?)` (read-only merged catalog)
- `sheets`: `getWorkbookSummary()`, `getActiveSheet()`, `getSelectionRange()`, `readRange('A1:C9',{sheet,values})`, `setCellValues('A1',rows,{sheet})`
- `commands`: `registerSlashCommand({id,name,description,run(ctx)})` (`ctx.insert/editor/document`), `registerCommand({id,name,description,category,shortcut:'Mod+Shift+K',when,run})`
- `ui` (`when({document,kind,selection})`; `modes:['documents','presentations','spreadsheets']` where offered):
  - `registerWorkspaceTab({id,label,title,icon,openOnLoad,render(el,{vaultName,signal})})`→`{activate,dispose}`: a tab after Docs, Slides and Sheets
  - `registerPage({id,title,icon,render})`→`{open,close,dispose}`, `activateTab(id)`
  - `registerSettingsTab({id,title,icon,render(el,{getSettings,setSetting,getSecret,setSecret,deleteSecret,signal})})`
  - `registerMastheadButton({id,label,title,icon,when,active,popover:[{label,icon,run}]|fn,onClick})`
  - `registerPanel({id,title,icon,defaultSide,defaultVisible,render(el)})`→`{show,hide,toggle,dispose}` (right panels replace Chat in the one right sidebar, picked from the far-right rail; `show()` switches the sidebar to the panel; `icon` defaults to the manifest icon)
  - `registerDocumentView({id,label,icon,mode:'replace'|'split',modes,when,render(el,doc),onUpdate(doc)})`→`{open,close,dispose}`
  - `registerSelectionAction({id,label,title,run(selection,ctx)})`
  - `registerExportFormat({id,label,ext,color,run(doc)})`: return string, `Uint8Array`, `ArrayBuffer`, `Blob` or `{content,filename}` (binary ≤16 MiB); nothing cancels
  - `registerCreditBalance({id,label,read})`→disposer adds a standalone Usage row with ui:chrome. Return `{balance:{amount:12.50,currency:'USD'}}`, `{balance:{amount:1250,unit:'credits'}}` or `{permissionsUnavailable:true}` from read on registration and refresh. AI providers should report credit through quota() instead.
  - `registerStatusItem({id,align:'left'|'right',priority,text,tooltip,icon,modes,when,onClick,replacesCoreSlot:'document-stats'})`→`{update({text,tooltip,icon}),dispose}`
  - `registerContextMenuItem({id,target:'canvas'|'document'|'folder'|'more',label,icon,when,run(ctx)})`
  - `registerSidebarBadge({id,forDocument(doc),forFolder(folder)})`→`{text?,icon?,title?}`
  - `openModal({title,size,render(el,close)})`, `confirm({title,message,confirmLabel,danger})`, `showQuickPick(items,{title,placeholder})`, `notify(message)`, `openExternal(httpsUrl)`
  - `injectCSS(css,{scope})`: `scope:true` for what the plugin renders, or a selector
- `ai`:
  - `registerTool({name,description,inputSchema,execute(args,{progress,signal})})`: snake_case name, JSON result; call `progress` in long runs
  - `registerInlineAction({id,label,hint,icon,scope:'selection'|'line'|'both',supportsRegister,prompt,systemHint,run(ctx),onApply(result,ctx),when})`: `prompt` (AI) or `run` (local; null skips review)
  - `registerChatCommand({id,name,description,run(args,{document})})`
  - `registerContextProvider({id,label,description,provide({document,query})})`
  - `registerMessageAction({id,label,icon,when,run({role,text})})`
  - `registerProvider({id,name,description,icon,iconSvg,monochrome,settingsTab,defaultModel,status(),listModels(),quota?(),run(request,ctx),generateImage?(request,ctx)})`: an AI provider (add `network` for a remote service; 4 per plugin). `request`: `{mode:'chat'|'inline'|'image',model,effort,system,prompt,history,attachments,tools,readOnly}`; `ctx`: `{signal,emitText,emitThinking,callTool(name,args),heartbeat()}`; `callTool` returns `{ok, text, images?}` with PNG or JPEG data URLs for image results such as screenshots. Send these as image parts to vision models. Throw an `Error` to fail the run; `generateImage` returns `{mime,data,images?,text?}` (base64, first image also in the optional variants list). Advertise `image`, `imageEdit` and `supportsImageConfig` accurately. Honor `request.imageOptions` (aspectRatio, imageSize (1K, 2K, 4K or 8K where supported), quality, background, count 1–4, seed, editMode) where supported
  - AI provider `quota()` can return `{balance:{amount:12.34,currency:"USD"}}` for Usage alongside optional `windows`. Report money in major units with an ISO 4217 currency code, or use `unit` instead of `currency` for credits, minutes and other units. Use `{permissionsUnavailable:true}` when credentials lack balance access and `{unavailable:"…"}` for other failures.
- `voice`:
  - `registerProvider({id,name,description,icon,iconSvg,monochrome,settingsTab,local,defaultModel,languages,status(),listModels?(),prepare?(ctx),transcribe?(audio,options,ctx),startSession?(options,ctx)})`: a speech-to-text provider (`voice:provider`, plus `network`/`storage` as needed; up to 4 per plugin). Host owns microphone capture, 16 kHz mono PCM resampling, `audio.toWav()` 16-bit WAV helper, UI and target text insertion. Remote batch STT: send `audio.toWav()` via `api.net.request({multipart:[...]})` with key from `api.secrets`. Streaming STT: implement `startSession` using `api.net.connectWebSocket` + `ctx.emitInterim`/`ctx.emitFinal`. Local WASM/ONNX STT: set `local:true`, download models with `api.net.downloadToData` inside `api.jobs.run` and run in a Web Worker.
  - `getState()`→`{active,phase,providerKey}` (no permission)
- `io`: `registerImporter({id,label,extensions:['.ext'],import({name,data,text})})`→`{title,body,kind,meta}`; `registerPublisher({id,label,icon,publish(doc,{signal,progress(message,fraction)})})`→`{url?,message?}`
- `net` (outbound only; 120 requests/min, 6 at a time):
  - `request({url,method,headers,body|json|multipart,timeoutMs,responseType:'text'|'json'|'bytes',signal})`→`{status,ok,headers,text,json?,bytes?}` (≤32 MiB)
  - `stream(opts)`: async iterable of bytes, for SSE and large bodies
  - `connectWebSocket({url,protocols,headers,signal})`
  - `downloadToData({url,path,scope,expectedSha256,onProgress,signal})`: straight to disk
- `data` (the plugin's own folder; `{scope:'global'|'vault'}`, global by default, 4 GiB / 512 MiB): `readText`, `readBytes(path,{offset,length})`, `writeText`, `writeBytes`, `readStream`, `writeStream(path,{expectedSha256})`, `stat`, `list(dir,{recursive})`, `mkdir`, `delete(path,{recursive})`, `rename`, `usage`
- `secrets` (OS secure storage, per plugin): `get`, `set`, `delete`, `has`, `keys`
- `oauth`: `authorize({authUrl,clientId,scopes,redirect:'loopback'|'edzet',tokenUrl,extraParams})`→`{code,codeVerifier,redirectUri}` or `{token}`: PKCE in the system browser
- `storage` (one JSON object): `get()`, `set(obj)`, `patch(obj)`, `delete(key)`, `reset()`; option `{scope:'global'|'vault'}`
- `settings`: `get(key)` (async), `getAll()`, `set(key,value,{scope})`, `onChange(fn)`
- `workspace`: `listDocuments`, `getDocument`, `createDocument({title,body,folderId,kind})`, `updateDocument(id,{title,body})`, `deleteDocument`, `duplicateDocument`, `moveDocument(id,folderId)`, `listFolders`, `createFolder(name)`, `renameFolder`, `searchDocuments(query,{folderId,kind,meta,limit})`, `listRevisions`, `createRevision(id,label)`, `listMedia`, `importMedia(filename,bytes|Blob)`, `mediaUrl(path)`, `deleteMedia(path,{force})`, `listTemplates`, `applyTemplate(id,{folderId,title})`, `listDocumentKinds`, `registerDocumentKind(spec)`
- `index` (read-only): `query(filter)`, `getDocument(id)`, `listFolders()`, `listMedia()`; `links`: `getOutgoing(id)`, `getBacklinks(id)`, `getUnresolved()`, `getGraph()`; `tags`: `list()`, `documentsByTag(tag)`; `tasks`: `list({documentId,folderId,completed})`
- `search`: `registerProvider({id,label,icon,query(text,{limit,signal})})`
- `jobs` (stopped with the plugin; use in place of `setInterval`/`setTimeout`): `every(ms≥5000,fn({signal}),{id,immediate})`, `once(at,fn)`, `run(task({signal,progress}),{label,signal,maxDurationMs})` (3 at a time, ≤30 min)
- `hooks`: `addAction(name,fn,priority?)`, `addFilter(name,fn,priority?)`, `doAction`, `applyFilters`, `applyFiltersSync`

## Hooks (lower `priority` first, default 10)
- App: `app:ready`, `vault:open`, `vault:close`, `vault:change`, `mode:change`, `theme:change`
- Document: `document:beforeOpen`, `document:open`, `document:change`, `document:close`, `document:create`, `document:delete`, `document:beforeSave` (filter `{title,body}`), `document:afterSave`
- Vault changes, for any document, open or not: `document:update`, `document:rename`, `document:move`, `document:metaChange`, `folder:change`, `media:change`
- Slides and Sheets: `slide:change`, `sheet:change`
- Editor: `selection:change`, `editor:paste`, `editor:drop` (filters; `handled: true` takes over)
- Render: `markdown:beforeRender`, `markdown:afterRender` (sync filters), `html:css` (needs `html-design` on; put your CSS in front of the value; priority `5` theme packs, `10` default, `20+` final overrides), `html:head` (export `<head>` tags, sanitized)
- Export: `export:before` (filter `{documentId,format,title,content,htmlCss}`; `false`/`{cancel:true}` cancels), `export:after` (`{documentId,format,path,filename}`; plugin format = `<plugin id>:export:<format id>`)
- Media: `media:beforeImport` (filter `{filename,data}`; `false`/`null`/`{reject:true}` skips), `media:afterImport` (`{filename,path}`)
- AI: `ai:prompt`, `ai:response`, `ai:runStart`, `ai:toolCall`, `ai:chatResponse`, `ai:runEnd`
- Voice: `voice:start`, `voice:stop`, `voice:beforeInsert` (filter `{text,language,providerKey,pluginId,providerId,target}`; return modified payload/string, or `false`/`null`/`{cancel:true}` to cancel), `voice:transcript`

## Rules
- Plugin ids: lowercase, digits, hyphens. `documentKinds` ids: `^[a-z][a-z0-9_-]{0,47}$`.
- Labels ≤3 words. No coloured status dots.
- English LTR chrome; `dir="auto"` on user content.
- `createElement`/`textContent`, never untrusted `innerHTML`.
- CSS vars: `--ink`, `--muted`, `--accent`, `--bezel`, `--surface`, `--pill`, `--line`.
- `render` returns cleanup.
- API keys go in `api.secrets` (or a `secret` settings field), never in `storage`, documents or logs.
- Declare only needed permissions; tell the user what was added and to review/enable it in Plugins Studio.
