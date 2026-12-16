<script module lang="ts">
  /** Removes Markdown syntax from a search snippet so it reads as plain prose. */
  export function plainSnippet(text: string) {
    return text
      .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
      .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
      .replace(/\[!(?:NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]/gi, '')
      .replace(/(^|\s)#{1,6}(?=\s)/g, '$1')
      .replace(/(^|\s)>+(?=\s)/g, '$1')
      .replace(/^\s*(?:[-*+]|\d+[.)])\s+(?:\[[ xX]\]\s+)?/, '')
      .replace(/(^|\s)(?:[-*+]\s+)?\[[ xX]\](?=\s)/g, '$1')
      .replace(/(^|\s)\|?\s*:?-{3,}:?\s*(?:\|\s*:?-{3,}:?\s*)*\|?(?=\s|$)/g, '$1')
      .replace(/\s*\|\s*/g, ' ')
      .replace(/\*\*|__|~~|`+/g, '')
      .replace(/(^|[^\p{L}\p{N}*])[*_](?=\S)([^*_]*?\S)[*_](?![\p{L}\p{N}*])/gu, '$1$2')
      .replace(/\s+/g, ' ')
      .trim()
  }

  /** Centers a snippet on the first match, about 40 characters either side. */
  export function excerpt(raw: string, needle: string, radius = 40) {
    const leading = raw.startsWith('…')
    const trailing = raw.endsWith('…')
    const text = plainSnippet(raw.replace(/^…|…$/g, ''))
    const at = needle ? text.toLowerCase().indexOf(needle.toLowerCase()) : -1
    if (at < 0) return (leading ? '…' : '') + text + (trailing ? '…' : '')
    let start = Math.max(0, at - radius)
    let end = Math.min(text.length, at + needle.length + radius)
    if (start > 0) {
      const space = text.indexOf(' ', start)
      if (space >= 0 && space < at) start = space + 1
    }
    if (end < text.length) {
      const space = text.lastIndexOf(' ', end)
      if (space > at + needle.length) end = space
    }
    return (start > 0 || leading ? '…' : '') + text.slice(start, end) + (end < text.length || trailing ? '…' : '')
  }

  /** Splits text into plain and matching parts for <mark> highlighting. */
  export function highlight(text: string, needle: string) {
    const parts: { text: string; hit: boolean }[] = []
    const lower = text.toLowerCase()
    const target = needle.toLowerCase()
    let from = 0
    if (target) {
      for (let at = lower.indexOf(target); at >= 0; at = lower.indexOf(target, from)) {
        if (at > from) parts.push({ text: text.slice(from, at), hit: false })
        parts.push({ text: text.slice(at, at + target.length), hit: true })
        from = at + target.length
      }
    }
    if (from < text.length) parts.push({ text: text.slice(from), hit: false })
    return parts
  }
</script>

<script lang="ts">
  import { t } from '../i18n.svelte'
  import { ArrowDown, ArrowUp, Copy, Ellipsis, FileCode, FileDown, FilePlus, FileText, FileType, FileUp,
    FolderInput, FolderMinus, FolderOpen, FolderPlus, Gauge, Globe, Hash, LayoutTemplate, Pencil, Plus, Presentation, RefreshCw, Search, Sheet, Trash2, X } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { browserFeature } from '../browser/feature.svelte'
  import { exportDocumentUnified } from '../export/pipeline'
  import { browserStore } from '../stores/browser.svelte'
  import { kindInMode, modeForKind, workspaceMode } from '../stores/mode.svelte'
  import { isBrowserKind, kindBadge, kindName, newItemLabels } from '../modeOpen'
  import { createItem, type ItemType, type PresentationCreateOptions } from '../api/createItem'
  import { createFromStarter } from '../api/presentations'
  import StarterDeckPopover, { type DeckStarterChoice } from './StarterDeckPopover.svelte'
  import { DocumentKind, ExportFormat, library, record, workspace, type Document, type Folder, type FolderCard } from '../api/workspace'
  import { hooks, pluginDocument } from '../plugins/core.svelte'
  import { plugins, type ContextMenuEntry, type DocumentKindInfo, type ImporterEntry } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { contextMenu, type MenuAction, type MenuEntry } from '../stores/contextMenu.svelte'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { tick } from 'svelte'
  import { matchesShortcut, modKey, type MenuItem } from './ContextMenu.svelte'
  import Modal from './Modal.svelte'
  import Popover from './Popover.svelte'
  import SidebarUsage from './SidebarUsage.svelte'
  import { itemCurrent } from '../studioView'

  let { onimport, onexported, onopenbenchmark, onselectitem, onselectbrowser, oncreatebrowser, viewActive = false, benchmarkOpen = false }: {
    onimport: () => void
    /** Toggles the Benchmark studio view. */
    onopenbenchmark?: () => void
    /** A row was picked, the open item's own row included: the studio view steps aside for it. */
    onselectitem?: () => void
    /** A `kind: 'browser'` file was clicked while the Browser plugin is enabled. */
    onselectbrowser?: (id: string) => void | Promise<void>
    /** Create a new `kind: 'browser'` workspace file in `folderId` and open it in Browser space. */
    oncreatebrowser?: (folderId: string | null) => void | Promise<void>
    /** A studio view fills the canvas: no row is the current one. */
    viewActive?: boolean
    benchmarkOpen?: boolean
    onexported?: (file: { path: string; filename: string }) => void
  } = $props()

  type Target = { type: 'folder'; row: Folder } | { type: 'document'; row: Document }
  type Action = 'manage' | 'delete' | 'template'
  let action = $state<Action | null>(null)
  let target = $state<Target | null>(null)
  let renaming = $state<Target | null>(null)
  let renameInput = $state<HTMLInputElement>()
  const renameLabel = $derived(t('rename'))
  let destination = $state('')
  let busy = $state(false)
  let error = $state('')
  let query = $state('')
  let filterInput = $state<HTMLInputElement>()
  let treeRoot = $state<HTMLElement>()
  let templateName = $state('')
  /** The row whose context menu is open, so it stays visibly targeted. */
  let menuTarget = $state<string | null>(null)
  const needle = $derived(query.trim().toLocaleLowerCase())
  const matches = (text: string) => !needle || text.toLocaleLowerCase().includes(needle)
  // Content matches come from SearchDocuments; titles still match locally.
  let contentHits = $state.raw<Map<string, string>>(new Map())
  let searchRequest = 0
  const titleOf = (item: Document) => item.title || t('untitled')
  const folderName = (id: string | null) => id ? studio.folders.find(folder => folder.id === id)?.name ?? '' : ''
  const childDocuments = (parent: string | null) => studio.documents.filter(item => item.folderId === parent)

  /** Search results are flat: title matches first, then documents that match only in their text. */
  const titleResults = $derived(needle ? studio.documents.filter(item => matches(titleOf(item))) : [])
  const textResults = $derived.by(() => {
    if (!needle) return []
    const byId = new Map(studio.documents.map(item => [item.id, item]))
    return [...contentHits].flatMap(([id, snippet]) => {
      const item = byId.get(id)
      return item && !matches(titleOf(item)) ? [{ item, snippet: excerpt(snippet, needle) }] : []
    })
  })
  const resultCount = $derived(titleResults.length + textResults.length)

  $effect(() => {
    const text = query.trim()
    const projectId = studio.projectId
    void studio.documents
    const request = ++searchRequest
    if (text.length < 2 || !projectId) {
      contentHits = new Map()
      return
    }
    const timer = setTimeout(async () => {
      try {
        const found = await writing.SearchDocuments(text, null, 100)
        if (request === searchRequest) contentHits = new Map((found ?? []).filter(hit => hit.bodyMatch).map(hit => [hit.id, hit.snippet]))
      } catch {
        if (request === searchRequest) contentHits = new Map()
      }
    }, 180)
    return () => clearTimeout(timer)
  })

  const actionTitles = $derived({
    manage: t('manage'),
    delete: t('deleteItem'),
    template: 'Save as template',
  })

  const manageTitles = $derived({
    folder: t('manageFolder'),
    document: t('manageDocument'),
  })

  function open(next: Action, item: Target | null = null, parent = '') {
    target = item
    destination = parent
    error = ''
    action = next
  }

  // Context menus and the per-folder plus offer the current mode's item; the card plus names every kind.
  // A plugin tab holds no files, so under one the sidebar still offers the core mode beneath it.
  const newLabel = $derived(newItemLabels[workspaceMode.core])
  const modeItem = $derived<ItemType>(workspaceMode.core === 'presentations' ? 'presentation'
    : workspaceMode.core === 'spreadsheets' ? 'spreadsheet' : 'document')
  // Document subtypes that plugins add. Each is still a Markdown document: it lists as `doc` and opens in Docs.
  const subtypes = $derived(plugins.documentKindList)
  const kindTitle = (document: Document) => {
    const subtype = kindBadge(document.kind) === 'doc' ? subtypes.find(info => info.spec.id === document.kind) : undefined
    return subtype ? kindName(document.kind) + ' (' + subtype.spec.label + ')' : kindName(document.kind)
  }
  const atEnd = (items: { position: number }[]) => Math.max(-1, ...items.map(item => item.position)) + 1

  async function run(operation: () => Promise<boolean | void>) {
    if (busy) return
    busy = true
    error = ''
    try {
      if (!await editor.flush()) {
        error = editor.error || t('resolveFirst')
        return
      }
      if (await operation() === false) return
      await studio.refresh()
      action = null
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  function uniqueName(base: string, names: string[]) {
    const taken = new Set(names)
    let candidate = base
    for (let index = 2; taken.has(candidate); index++) candidate = `${base} ${index}`
    return candidate
  }

  let starterCardId = $state<string | null>(null)

  /** Creates exactly the item named, whatever the current mode is. */
  async function createInTree(type: 'folder' | ItemType, parent: string | null = null, presentation?: PresentationCreateOptions) {
    const projectId = studio.projectId
    if (!projectId) return
    query = ''
    const result: { item?: NonNullable<typeof renaming> } = {}
    await run(async () => {
      if (projectId !== studio.projectId) return false
      if (type === 'folder') {
        const siblings = studio.folders.filter(item => item.parentId === parent)
        const row = await workspace.CreateFolder({ ...record(), projectId, parentId: parent,
          name: uniqueName(t('untitledFolder'), siblings.map(item => item.name)), position: atEnd(siblings) })
        result.item = { type, row }
      } else {
        const created = await createItem(type, projectId, parent, studio.documents.filter(item => item.folderId === parent), t('untitled'), presentation)
        // The grid takes focus when it loads, so a new spreadsheet skips the inline rename.
        if (created.row) result.item = { type: 'document', row: created.row }
        else await studio.refresh()
        await studio.selectDocument(created.id)
      }
    })
    const item = result.item
    if (!item || studio.projectId !== projectId) return
    await beginRename(item)
  }

  /** Creates a presentation from a registry starter when available, falling back to local starter creation. */
  async function createStarterDeck(starter: DeckStarterChoice) {
    const projectId = studio.projectId
    if (!projectId) return
    if (!starter.registryStarterId) {
      await createInTree('presentation', null, { base: starter.title, body: starter.body })
      return
    }
    query = ''
    let created: Document | null = null
    let fellBack = false
    await run(async () => {
      if (projectId !== studio.projectId) return false
      try {
        const siblings = studio.documents.filter(item => item.folderId === null)
        const title = uniqueName(starter.title, siblings.map(item => item.title))
        const row = await createFromStarter(projectId, title, starter.registryStarterId, '')
        if (row?.id) {
          created = row
          await studio.refresh()
          await studio.selectDocument(row.id)
          return
        }
      } catch {
        // Offline or test environment: fall back to local starter creation.
      }
      fellBack = true
      return false
    })
    if (fellBack) {
      await createInTree('presentation', null, { base: starter.title, body: starter.body })
      return
    }
    if (created && studio.projectId === projectId) {
      await beginRename({ type: 'document', row: created })
    }
  }

  /** Creates a document of a plugin's subtype, with that kind's template and frontmatter defaults. */
  async function createOfKind(info: DocumentKindInfo, parent: string | null = null) {
    const projectId = studio.projectId
    if (!projectId) return
    query = ''
    const result: { row?: Document } = {}
    await run(async () => {
      if (projectId !== studio.projectId) return false
      const siblings = studio.documents.filter(item => item.folderId === parent)
      result.row = await plugins.createDocumentOfKind(info.spec.id, { projectId, folderId: parent,
        title: uniqueName(t('untitled'), siblings.map(item => item.title)), position: atEnd(siblings) })
      await studio.selectDocument(result.row.id)
    })
    if (result.row && studio.projectId === projectId) await beginRename({ type: 'document', row: result.row })
  }

  /** Context menu rows for the subtypes, offered where a new document is. */
  const subtypeRows = (parent: string | null = null, ready = !busy): MenuItem[] => modeItem !== 'document' ? []
    : subtypes.map(info => ({ label: 'New ' + info.spec.label, icon: resolvePluginIcon(info.spec.icon, 'FileText') as MenuAction['icon'],
      disabled: !ready, run: () => createOfKind(info, parent) }))

  async function beginRename(item: NonNullable<typeof renaming>) {
    if (busy) return
    renaming = item
    error = ''
    await tick()
    renameInput?.focus()
    renameInput?.select()
  }

  function finishRename(value: string, cancel = false) {
    const item = renaming
    if (!item) return
    renaming = null
    const label = value.trim()
    if (cancel || !label || label === (item.type === 'folder' ? item.row.name : item.row.title)) return
    void run(async () => {
      if (item.type === 'folder') await workspace.UpdateFolder({ ...item.row, name: label }, item.row.version)
      else if (item.row.id === editor.draft?.document.id) {
        if (!await editor.mutate(row => writing.UpdateDocument({ ...row, title: label }, row.version))) {
          error = editor.error
          return false
        }
      } else await writing.UpdateDocument({ ...item.row, title: label }, item.row.version)
    })
  }

  const activeDocumentId = $derived(
    browserFeature.workspaceTabOpen ? browserStore.activeFile?.id : editor.draft?.document.id,
  )

  async function select(id: string) {
    if (studio.switching) return
    onselectitem?.()
    const listed = studio.documents.find(item => item.id === id)
    if (listed && isBrowserKind(listed.kind) && browserFeature.enabled && onselectbrowser) {
      await onselectbrowser(id)
      return
    }
    await studio.selectDocument(id)
    const activeDoc = editor.draft?.document
    if (activeDoc && activeDoc.id === id) {
      const targetKind = activeDoc.kind || listed?.kind
      if (
        targetKind &&
        (!isBrowserKind(targetKind) || !browserFeature.enabled) &&
        !kindInMode(targetKind, workspaceMode.current)
      ) {
        workspaceMode.set(modeForKind(targetKind))
      }
    }
  }

  async function createBrowserInTree(parent: string | null = null) {
    const projectId = studio.projectId
    if (!projectId || !browserFeature.enabled) return
    query = ''
    if (oncreatebrowser) {
      await oncreatebrowser(parent)
      return
    }
    const siblings = studio.documents.filter(item => item.folderId === parent)
    const title = uniqueName('Untitled browser', siblings.map(item => item.title))
    await browserStore.createBrowserFile({ projectId, folderId: parent, title })
    await studio.refresh()
  }

  async function move() {
    if (!target || !studio.projectId) return
    const projectId = studio.projectId
    const item = target
    const parentId = destination || null
    await run(async () => {
      if (item.type !== 'document') return false
      const active = editor.draft?.document.id === item.row.id
      const moveDocument = async (document: Document) => {
        const siblings = await writing.ListDocuments(projectId, parentId)
        return writing.MoveDocument({ id: document.id, version: document.version, projectId,
          folderId: parentId, position: atEnd(siblings ?? []) })
      }
      if (active) {
        const moved = await editor.mutate(moveDocument)
        if (!moved) {
          error = editor.error || t('resolveFirst')
          return false
        }
      } else await moveDocument(item.row)
    })
  }

  function siblings(item: Target) {
    if (item.type === 'folder') return studio.folders.filter(folder => folder.parentId === item.row.parentId)
    if (item.type === 'document') return studio.documents.filter(document => document.folderId === item.row.folderId)
    return []
  }

  async function reorder(offset: number) {
    if (!target || !studio.projectId) return
    const item = target
    const parentId = item.type === 'folder' ? item.row.parentId : item.row.folderId
    const projectId = studio.projectId
    await run(async () => {
      const list = siblings(item).map(row => ({
        id: row.id,
        version: editor.draft?.document.id === row.id ? editor.draft.document.version : row.version,
      }))
      const index = list.findIndex(row => row.id === item.row.id)
      const destinationIndex = index + offset
      if (index < 0 || destinationIndex < 0 || destinationIndex >= list.length) return
      const [entry] = list.splice(index, 1)
      list.splice(destinationIndex, 0, entry)
      const order = { projectId, parentId, items: list }
      if (item.type === 'folder') await workspace.ReorderFolders(order)
      else await writing.ReorderDocuments(order)
    })
  }

  async function remove() {
    if (!target) return
    const item = target
    await run(async () => {
      const { id, version } = item.row
      if (item.type === 'folder') await workspace.DeleteFolder(id, version)
      else if (editor.draft?.document.id === id) {
        if (!await editor.mutate(async document => { await writing.DeleteDocument(id, document.version) })) {
          error = editor.error
          return false
        }
      } else await writing.DeleteDocument(id, version)
    })
  }

  async function duplicate(document: Document) {
    await run(async () => { await writing.DuplicateDocument(document.id) })
  }

  function askTemplate(document: Document) {
    templateName = document.title || t('untitled')
    open('template', { type: 'document', row: document })
  }

  /** Saves the document's current text and design as a reusable template. */
  async function saveTemplate(event: SubmitEvent) {
    event.preventDefault()
    if (!target || target.type !== 'document') return
    const id = target.row.id
    const name = templateName.trim()
    if (!name) return
    await run(async () => {
      const source = editor.draft?.document.id === id ? editor.draft.document : await writing.GetDocument(id)
      const kind = [DocumentKind.DocumentEssay, DocumentKind.DocumentArticle].includes(source.kind) ? source.kind : DocumentKind.DocumentNote
      await library.CreateTemplate({ ...record(), projectId: source.projectId, name, kind,
        content: { kind, title: source.title, body: source.body, htmlCss: source.htmlCss ?? null, direction: source.direction, sections: [] } })
    })
  }

  let orderIndex = $derived(target ? siblings(target).findIndex(item => item.id === target?.row.id) : -1)
  let orderLength = $derived(target ? siblings(target).length : 0)
  let targetName = $derived(target?.type === 'document' ? target.row.title : target?.row.name)

  function clearSearch(refocus = true) {
    query = ''
    if (refocus) filterInput?.focus()
  }

  /** Moves focus between visible rows with the arrow keys and runs row shortcuts. */
  function navigate(event: KeyboardEvent) {
    const current = event.target
    if (!(current instanceof HTMLElement) || !current.matches('.ft-item') || !treeRoot) return
    const items = [...treeRoot.querySelectorAll<HTMLElement>('.ft-item')]
    const index = items.indexOf(current)
    const folder = current.dataset.folder
    const document = current.dataset.document ? studio.documents.find(item => item.id === current.dataset.document) : undefined
    const row: Target | undefined = folder
      ? (studio.folders.find(item => item.id === folder) ? { type: 'folder', row: studio.folders.find(item => item.id === folder)! } : undefined)
      : document ? { type: 'document', row: document } : undefined
    let next: number | undefined
    if (event.key === 'ArrowDown') next = index + 1
    else if (event.key === 'ArrowUp') {
      if (index === 0 && needle) {
        event.preventDefault()
        filterInput?.focus()
        return
      }
      next = index - 1
    }
    else if (event.key === 'Home') next = 0
    else if (event.key === 'End') next = items.length - 1
    else if (row && !busy && matchesShortcut(event, 'F2')) {
      event.preventDefault()
      void beginRename(row)
      return
    } else if (row && !busy && matchesShortcut(event, '⌫')) {
      event.preventDefault()
      open('delete', row)
      return
    } else if (document && !busy && matchesShortcut(event, modKey('D'))) {
      event.preventDefault()
      void duplicate(document)
      return
    } else if (event.key === 'Escape' && needle) {
      event.preventDefault()
      clearSearch()
      return
    }
    if (next === undefined) return
    event.preventDefault()
    items[Math.max(0, Math.min(next, items.length - 1))]?.focus()
  }

  /** Exports a row through the pipeline the top bar's Export menu uses, so plugins shape both alike. */
  async function exportFrom(document: Document, format: ExportFormat) {
    error = ''
    try {
      const outcome = await exportDocumentUnified(document, format)
      if (outcome.status === 'unsaved') error = editor.error || t('resolveBeforeExport')
      else if (outcome.status === 'saved') onexported?.({ path: outcome.path, filename: outcome.filename })
    } catch (cause) {
      error = errorMessage(cause)
    }
  }

  /** Plugin context menu items for a row, run with that row as context. */
  function pluginMenu(target: 'document' | 'folder', context: { document?: Document; folder?: Folder }): MenuItem[] {
    const full = {
      document: context.document ? pluginDocument(context.document) : undefined,
      folder: context.folder ? { id: context.folder.id, name: context.folder.name } : undefined,
    }
    const ctx = target === 'document' ? { document: full.document } : { folder: full.folder }
    const items = plugins.contextMenuFor(target, ctx)
    if (!items.length) return []
    return ['divider', ...items.map((entry: ContextMenuEntry) => ({
      label: entry.label, icon: entry.icon ? resolvePluginIcon(entry.icon) as MenuAction['icon'] : undefined,
      run: () => plugins.runContextMenuItem(entry, ctx),
    }))]
  }

  const documentBadges = (document: Document) => plugins.sidebarBadges.length ? plugins.badgesFor('document', pluginDocument(document)) : []
  const folderBadges = (folder: Folder) => plugins.sidebarBadges.length ? plugins.badgesFor('folder', { id: folder.id, name: folder.name }) : []

  // Plugin importers read a picked file in the browser and create the document themselves.
  let importerInput = $state<HTMLInputElement>()
  let pendingImporter: { entry: ImporterEntry; folderId: string } | null = null
  function pickWithImporter(entry: ImporterEntry, folderId = '') {
    pendingImporter = { entry, folderId }
    if (!importerInput) return
    importerInput.accept = entry.extensions.join(',')
    importerInput.value = ''
    importerInput.click()
  }

  async function importPicked(files: FileList | null) {
    const job = pendingImporter
    pendingImporter = null
    if (!job || !files?.length) return
    busy = true
    error = ''
    try {
      for (const file of files) {
        const lower = file.name.toLowerCase()
        const entry = plugins.importers.find(item => item.extensions.some(ext => lower.endsWith(ext.toLowerCase()))) ?? job.entry
        await plugins.runImporter(entry, { name: file.name, data: new Uint8Array(await file.arrayBuffer()) }, job.folderId)
      }
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  const importerRows = (folderId = ''): MenuItem[] => plugins.importers.map(entry => ({
    label: entry.label, icon: FileUp, disabled: busy || studio.switching, run: () => pickWithImporter(entry, folderId),
  }))

  /** Opens a row menu and keeps that row marked until the menu closes. */
  function openMenu(event: MouseEvent, id: string, entries: MenuItem[]) {
    menuTarget = id
    contextMenu.open(event, entries as MenuEntry[], () => { if (menuTarget === id) menuTarget = null })
    if (!contextMenu.current) menuTarget = null
  }

  function documentMenu(event: MouseEvent, document: Document) {
    const item: Target = { type: 'document', row: document }
    openMenu(event, document.id, [
      { label: 'Open', icon: FileText, shortcut: '↩', disabled: studio.switching, run: () => select(document.id) },
      { label: t('rename'), icon: Pencil, shortcut: 'F2', disabled: busy, run: () => beginRename(item) },
      { label: 'Duplicate', icon: Copy, shortcut: modKey('D'), disabled: busy, run: () => duplicate(document) },
      { label: 'Save as template', icon: LayoutTemplate, disabled: busy, run: () => askTemplate(document) },
      { label: 'Move to…', icon: FolderInput, disabled: busy, run: () => open('manage', item, document.folderId ?? '') },
      'divider',
      { label: t('export'), icon: FileDown, run: () => {}, submenu: [
        { label: 'Markdown', icon: Hash, run: () => exportFrom(document, ExportFormat.ExportMarkdown) },
        { label: 'Word', icon: FileType, run: () => exportFrom(document, ExportFormat.ExportDOCX) },
        { label: 'PDF', icon: FileText, run: () => exportFrom(document, ExportFormat.ExportPDF) },
        { label: 'HTML', icon: FileCode, run: () => exportFrom(document, ExportFormat.ExportHTML) },
      ] },
      'divider',
      ...pluginMenu('document', { document }),
      'divider',
      { label: t('delete'), icon: Trash2, shortcut: '⌫', danger: true, disabled: busy, run: () => open('delete', item) },
    ])
  }

  function folderMenu(event: MouseEvent, folder: Folder) {
    const item: Target = { type: 'folder', row: folder }
    openMenu(event, folder.id, [
      { label: newLabel, icon: FilePlus, disabled: busy, run: () => createInTree(modeItem, folder.id) },
      ...subtypeRows(folder.id),
      { label: t('rename'), icon: Pencil, shortcut: 'F2', disabled: busy, run: () => beginRename(item) },
      { label: 'Reorder…', icon: ArrowDown, disabled: busy, run: () => open('manage', item, folder.parentId ?? '') },
      ...importerRows(folder.id),
      ...pluginMenu('folder', { folder }),
      'divider',
      { label: t('delete'), icon: Trash2, shortcut: '⌫', danger: true, disabled: busy, run: () => open('delete', item) },
    ])
  }

  function spaceMenu(event: MouseEvent) {
    if (event.target instanceof Element && event.target.closest('.ft-row')) return
    const ready = !!studio.project && !busy && !studio.switching
    contextMenu.open(event, [
      { label: newLabel, icon: FilePlus, disabled: !ready, run: () => createInTree(modeItem) },
      ...subtypeRows(null, ready),
      { label: t('newFolder'), icon: FolderPlus, disabled: !ready, run: () => createInTree('folder') },
      { label: t('importDocument') + '…', icon: FileUp, disabled: !ready, run: onimport },
      ...importerRows(),
      'divider',
      { label: t('refreshFolder'), icon: RefreshCw, disabled: !studio.folder || studio.switching, run: () => studio.refreshFolder() },
      { label: t('addFolder') + '…', icon: FolderOpen, disabled: studio.switching, run: () => studio.openFolder() },
    ] satisfies MenuEntry[])
  }

  const nameOf = (card: FolderCard) => card.name || card.path
  /** The active card counts the live tree; the others report their last directory listing. */
  const countOf = (card: FolderCard) => card.active ? studio.documents.length : card.documents
  const countLabel = (count: number) => count === 1 ? '1 file' : count + ' files'

  function switchTo(card: FolderCard) {
    if (card.active || studio.switching) return
    query = ''
    void studio.openFolder(card.path)
  }

  /** Runs a create action in a card's folder, switching to that folder first (which saves unsaved edits). */
  async function inCard(card: FolderCard, action: () => unknown) {
    if (!card.active) {
      if (studio.switching || card.missing) return
      query = ''
      await studio.openFolder(card.path)
      if (!studio.cards.find(item => item.path === card.path)?.active) return
    }
    await action()
  }

  function cardMenu(event: MouseEvent, card: FolderCard) {
    const only = studio.cards.length < 2
    const removal: MenuEntry = { label: t('removeFromSidebar'), icon: FolderMinus, disabled: only || studio.switching,
      run: () => studio.removeCard(card.path) }
    if (!card.active) {
      openMenu(event, 'card:' + card.path, [
        { label: t('switchFolder'), icon: FolderOpen, disabled: studio.switching || card.missing, run: () => switchTo(card) },
        'divider',
        removal,
      ])
      return
    }
    const ready = !!studio.project && !busy && !studio.switching
    openMenu(event, 'card:' + card.path, [
      { label: newLabel, icon: FilePlus, disabled: !ready, run: () => createInTree(modeItem) },
      ...subtypeRows(null, ready),
      { label: t('newFolder'), icon: FolderPlus, disabled: !ready, run: () => createInTree('folder') },
      { label: t('importDocument') + '…', icon: FileUp, disabled: !ready, run: onimport },
      { label: t('refreshFolder'), icon: RefreshCw, disabled: studio.switching, run: () => studio.refreshFolder() },
      'divider',
      removal,
    ])
  }

</script>

{#snippet inlineRename(value: string)}
  <input class="ft-rename" bind:this={renameInput} {value} dir="auto" aria-label={renameLabel}
    onblur={event => finishRename(event.currentTarget.value)}
    onkeydown={event => {
      if (event.isComposing || (event.key !== 'Enter' && event.key !== 'Escape')) return
      event.preventDefault()
      event.stopPropagation()
      const row = event.currentTarget.closest('.ft-row')
      finishRename(event.currentTarget.value, event.key === 'Escape')
      void tick().then(() => row?.querySelector<HTMLElement>('.ft-item')?.focus())
    }} />
{/snippet}

{#snippet marked(text: string)}{#each highlight(text, needle) as part, index (index)}{#if part.hit}<mark>{part.text}</mark>{:else}{part.text}{/if}{/each}{/snippet}

{#snippet moreButton(label: string, onclick: (event: MouseEvent) => void)}
  <button class="ft-action" type="button" disabled={busy} title="More actions" aria-label={'More actions · ' + label}
    aria-haspopup="menu" {onclick}><Ellipsis size={15} strokeWidth={1.75} /></button>
{/snippet}

{#snippet badges(list: { key: string; text?: string; icon?: string; title?: string }[])}
  {#each list as badge (badge.key)}
    {@const Icon = badge.icon ? resolvePluginIcon(badge.icon) : null}
    <span class="plugin-badge" title={badge.title || badge.text}>
      {#if Icon}<Icon size={11} strokeWidth={1.75} aria-hidden="true" />{/if}{#if badge.text}<span dir="auto">{badge.text}</span>{/if}
    </span>
  {/each}
{/snippet}

<!-- The kind of a file, as a trailing text micro-badge. The row's title already names it. -->
{#snippet kind(document: Document)}
  <span class="kind-badge" data-kind={kindBadge(document.kind)} title={kindTitle(document)} aria-hidden="true">{kindBadge(document.kind)}</span>
{/snippet}

{#snippet documents(parent: string | null, depth: number)}
  {#each childDocuments(parent) as document (document.id)}
    {@const title = titleOf(document)}
    {@const active = itemCurrent(viewActive, activeDocumentId, document.id)}
    <li class="ft-row" class:current={active} class:menu-open={menuTarget === document.id} style:--depth={depth}
      oncontextmenu={event => documentMenu(event, document)}>
      {#if renaming?.row.id === document.id}
        {@render inlineRename(document.title)}
      {:else}
        <button class="ft-item" type="button" data-document={document.id} title={title + ' · ' + kindTitle(document)}
          aria-current={active ? 'page' : undefined}
          onclick={() => void select(document.id)}
          ondblclick={() => void beginRename({ type: 'document', row: document })}>
          <bdi class="ft-label" dir="auto">{title}</bdi>
          {@render badges(documentBadges(document))}
          {@render kind(document)}
        </button>
        <span class="ft-actions">{@render moreButton(title, event => documentMenu(event, document))}</span>
      {/if}
    </li>
  {/each}
{/snippet}

{#snippet tree()}
  <ul class="ft-branch" role="presentation">
    {#each studio.folders as folder (folder.id)}
      <li data-import-folder={folder.id}>
        <div class="ft-row folder" class:menu-open={menuTarget === folder.id} style:--depth={0}
          oncontextmenu={event => folderMenu(event, folder)} role="presentation">
          {#if renaming?.row.id === folder.id}
            {@render inlineRename(folder.name)}
          {:else}
            <button class="ft-item" type="button" data-folder={folder.id} title={folder.name} aria-haspopup="menu"
              onclick={event => folderMenu(event, folder)}
              ondblclick={() => void beginRename({ type: 'folder', row: folder })}>
              <bdi class="ft-label" dir="auto">{folder.name}</bdi>
              {@render badges(folderBadges(folder))}
            </button>
            <span class="ft-actions">
              <button class="ft-action" type="button" disabled={busy} title={t('documentInFolder')} aria-label={t('documentInFolder') + ' · ' + folder.name}
                onclick={() => void createInTree(modeItem, folder.id)}><Plus size={15} strokeWidth={1.75} /></button>
              {@render moreButton(folder.name, event => folderMenu(event, folder))}
            </span>
          {/if}
        </div>
        <ul class="ft-branch" role="presentation">{@render documents(folder.id, 1)}</ul>
      </li>
    {/each}
    {@render documents(null, 0)}
  </ul>
{/snippet}

{#snippet cards()}
  <ul class="cards" aria-label={t('files')}>
    {#each studio.cards as card (card.path)}
      {@const name = nameOf(card)}
      {@const count = countOf(card)}
      <li class="card" class:active={card.active} class:missing={card.missing} class:menu-open={menuTarget === 'card:' + card.path}
        oncontextmenu={event => {
          if (event.target instanceof Element && event.target.closest('.ft-row')) return
          event.stopPropagation()
          cardMenu(event, card)
        }}>
        <div class="card-head">
          {#if card.active}
            <span class="card-title" title={card.path} aria-current="location">
              <bdi class="card-name" dir="auto">{name}</bdi>
            </span>
          {:else}
            <button class="ft-item card-title" type="button" title={card.path} disabled={studio.switching || card.missing}
              aria-label={name + ' · ' + (card.missing ? t('folderMissing') : countLabel(count)) + ' · ' + t('switchFolder')}
              onclick={() => switchTo(card)}>
              <bdi class="card-name" dir="auto">{name}</bdi>
            </button>
          {/if}
          <!-- One fixed slot before +: the count badge and More actions swap in place, so + never moves. -->
          <span class="card-slot" class:missing={card.missing}>
            <span class="card-count" class:active={card.active} aria-hidden={!card.active}>{card.missing ? t('folderMissing') : count}</span>
            <span class="card-actions">{@render moreButton(name, event => cardMenu(event, card))}</span>
          </span>
          <Popover label={'New in ' + name} title="New document, presentation, spreadsheet, folder or import" triggerClass="ghost icon card-new" width={starterCardId === card.path ? '16.5rem' : '14rem'}
            disabled={studio.switching || card.missing || busy}
            onclose={() => { if (starterCardId === card.path) starterCardId = null }}>
            {#snippet trigger()}<Plus size={15} strokeWidth={1.75} aria-hidden="true" />{/snippet}
            {#snippet children(close)}
              {#if starterCardId === card.path}
                <StarterDeckPopover
                  onback={() => { starterCardId = null }}
                  onselect={(starter: DeckStarterChoice) => {
                    starterCardId = null
                    close()
                    void inCard(card, () => createStarterDeck(starter))
                  }}
                />
              {:else}
                <div class="ft-menu">
                  <button class="ft-menu-row" type="button" onclick={() => { close(); void inCard(card, () => createInTree('document')) }}>
                    <FilePlus size={15} strokeWidth={1.75} /><span>Document</span>
                  </button>
                  <!-- Document subtypes from plugins: Markdown documents with a template and defaults, never another file type. -->
                  {#each subtypes as subtype (subtype.spec.id)}
                    {@const SubtypeIcon = resolvePluginIcon(subtype.spec.icon, 'FileText')}
                    <button class="ft-menu-row subtype" type="button" title={'New document: ' + subtype.spec.label}
                      onclick={() => { close(); void inCard(card, () => createOfKind(subtype)) }}>
                      <SubtypeIcon size={14} strokeWidth={1.75} /><span dir="auto">{subtype.spec.label}</span>
                    </button>
                  {/each}
                  <button class="ft-menu-row" type="button" onclick={() => { close(); void inCard(card, () => createInTree('presentation')) }}>
                    <Presentation size={15} strokeWidth={1.75} /><span>Presentation</span>
                  </button>
                  <button class="ft-menu-row subtype" type="button" title="Choose a starter deck for the new presentation"
                    onclick={() => { starterCardId = card.path }}>
                    <Presentation size={14} strokeWidth={1.75} /><span>From starter</span>
                  </button>
                  <button class="ft-menu-row" type="button" onclick={() => { close(); void inCard(card, () => createInTree('spreadsheet')) }}>
                    <Sheet size={15} strokeWidth={1.75} /><span>Spreadsheet</span>
                  </button>
                  {#if browserFeature.enabled}
                    <button class="ft-menu-row" type="button" onclick={() => { close(); void inCard(card, () => createBrowserInTree(null)) }}>
                      <Globe size={15} strokeWidth={1.75} /><span>Browser</span>
                    </button>
                  {/if}
                  <button class="ft-menu-row" type="button" onclick={() => { close(); void inCard(card, () => createInTree('folder')) }}>
                    <FolderPlus size={15} strokeWidth={1.75} /><span>Folder</span>
                  </button>
                  <hr />
                  <button class="ft-menu-row" type="button" title={t('importDocument')} onclick={() => { close(); void inCard(card, onimport) }}>
                    <FileUp size={15} strokeWidth={1.75} /><span>Import</span>
                  </button>
                  {#each plugins.importers as importer (importer.key)}
                    <button class="ft-menu-row" type="button" title={importer.label + ' (' + importer.extensions.join(', ') + ')'}
                      onclick={() => { close(); void inCard(card, () => pickWithImporter(importer)) }}>
                      <FileUp size={15} strokeWidth={1.75} /><span dir="auto">{importer.label}</span>
                    </button>
                  {/each}
                </div>
              {/if}
            {/snippet}
          </Popover>
        </div>
        {#if card.active && studio.project}
          <div class="card-body">
            {@render tree()}
            {#if !studio.documents.length && !studio.folders.length}<p class="ft-empty">No documents yet</p>{/if}
          </div>
        {/if}
      </li>
    {/each}
  </ul>
{/snippet}

{#snippet result(document: Document, snippet: string | undefined)}
  {@const title = titleOf(document)}
  {@const folder = folderName(document.folderId)}
  {@const active = itemCurrent(viewActive, activeDocumentId, document.id)}
  <li class="ft-row result" class:current={active} class:menu-open={menuTarget === document.id} class:two-line={!!snippet}
    oncontextmenu={event => documentMenu(event, document)}>
    <button class="ft-item" type="button" data-document={document.id} title={(folder ? folder + ' / ' + title : title) + ' · ' + kindTitle(document)}
      aria-current={active ? 'page' : undefined} onclick={() => void select(document.id)}>
      <span class="result-text">
        <span class="result-head">
          <bdi class="ft-label" dir="auto">{#if snippet}{title}{:else}{@render marked(title)}{/if}</bdi>
          {#if folder}<bdi class="result-folder" dir="auto">{folder}</bdi>{/if}
        </span>
        {#if snippet}<span class="result-snippet" dir="auto">{@render marked(snippet)}</span>{/if}
      </span>
      {@render kind(document)}
    </button>
  </li>
{/snippet}

{#snippet results()}
  <p class="result-count" role="status">{resultCount === 1 ? '1 result' : resultCount + ' results'}</p>
  {#if titleResults.length}
    <p class="result-group" id="ft-group-titles">Titles</p>
    <ul class="ft-branch" aria-labelledby="ft-group-titles">
      {#each titleResults as document (document.id)}{@render result(document, undefined)}{/each}
    </ul>
  {/if}
  {#if textResults.length}
    <p class="result-group" id="ft-group-text">In text</p>
    <ul class="ft-branch" aria-labelledby="ft-group-text">
      {#each textResults as hit (hit.item.id)}{@render result(hit.item, hit.snippet)}{/each}
    </ul>
  {/if}
  {#if !resultCount}
    <p class="ft-empty">No matches for “<bdi>{query.trim()}</bdi>”</p>
  {/if}
{/snippet}

<div class="document-tree">
  <input class="importer-input" type="file" multiple hidden bind:this={importerInput}
    onchange={event => void importPicked(event.currentTarget.files)} />
  <div class="ft-header">
    <div class="ft-toolbar">
      <label class="ft-search">
        <Search size={14} strokeWidth={1.75} aria-hidden="true" />
        <input bind:this={filterInput} bind:value={query} type="search" dir="auto" placeholder="Search" aria-label="Search file names and text"
          autocomplete="off" spellcheck="false"
          onkeydown={event => {
            if (event.isComposing) return
            if (event.key === 'Escape' && query) { event.preventDefault(); event.stopPropagation(); clearSearch() }
            if (event.key === 'ArrowDown') { event.preventDefault(); treeRoot?.querySelector<HTMLElement>('.ft-item')?.focus() }
            if (event.key === 'Enter') { event.preventDefault(); treeRoot?.querySelector<HTMLElement>('.ft-item')?.click() }
          }} />
        {#if query}
          <button class="ft-clear" type="button" aria-label="Clear search" title="Clear search" onclick={() => clearSearch()}><X size={13} strokeWidth={2} /></button>
        {/if}
      </label>
    </div>
  </div>

  <!-- svelte-ignore a11y_no_static_element_interactions (Arrow-key navigation is delegated from the row buttons.) -->
  <div class="tree-scroll" class:searching={!!needle} bind:this={treeRoot} onkeydown={navigate} oncontextmenu={spaceMenu}>
    {#if studio.project}
      {#if needle}{@render results()}{:else}{@render cards()}{/if}
    {/if}
    {#if error && !action}<p role="alert" class="error ft-error">{error}</p>{/if}
  </div>
  {#if onopenbenchmark}
    <div class="ft-footer">
      <button id="benchmark-toggle" type="button" class="ghost sm ft-bench" aria-pressed={benchmarkOpen} title={t('benchmarkOpenTitle')} onclick={() => onopenbenchmark?.()}>
        <Gauge size={14} strokeWidth={1.75} aria-hidden="true" />{t('benchmark')}
      </button>
    </div>
  {/if}
  <SidebarUsage />
</div>

{#if action}
  <Modal title={action === 'manage' && target ? manageTitles[target.type] : actionTitles[action]} onclose={() => { if (!busy) action = null }}>
    {#if action === 'manage' && target}
      {@const item = target}
      <p class="manage-target" dir="auto">{targetName}</p>
      {#if item.type === 'document'}
        <label>{t('destinationFolder')}
          <select dir="auto" bind:value={destination}>
            <option value="">{t('workspaceRoot')}</option>
            {#each studio.folders as folder (folder.id)}
              <option value={folder.id}>{folder.name}</option>
            {/each}
          </select>
        </label>
      {/if}
      <div class="toolbar">
        {#if item.type === 'document'}
          <button class="primary" disabled={busy || (destination || null) === item.row.folderId}
            onclick={() => void move()}>{t('move')}</button>
        {/if}
        <button class="icon" title={t('moveUp')} aria-label={t('moveUp')} disabled={busy || orderIndex <= 0} onclick={() => void reorder(-1)}><ArrowUp size={15} strokeWidth={1.75} /></button>
        <button class="icon" title={t('moveDown')} aria-label={t('moveDown')} disabled={busy || orderIndex < 0 || orderIndex >= orderLength - 1} onclick={() => void reorder(1)}><ArrowDown size={15} strokeWidth={1.75} /></button>
      </div>
    {:else if action === 'template' && target}
      <form class="form" onsubmit={event => void saveTemplate(event)}>
        <label>{t('name')} <input dir="auto" required bind:value={templateName} /></label>
        <p class="setting-hint">Saved templates appear in Templates.</p>
        <div class="toolbar">
          <button type="button" disabled={busy} onclick={() => { action = null }}>{t('cancel')}</button>
          <button class="primary" disabled={busy || !templateName.trim()}><LayoutTemplate size={15} strokeWidth={1.75} /> {t('save')}</button>
        </div>
      </form>
    {:else if action === 'delete'}
      <p><bdi>{targetName}</bdi>{target?.type !== 'document' ? ' ' + t('andContents') : ''} · {t('confirmDelete')}</p>
      <div class="toolbar">
        <button disabled={busy} onclick={() => { action = null }}>{t('cancel')}</button>
        <button class="danger" disabled={busy} onclick={() => void remove()}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</button>
      </div>
    {/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
  </Modal>
{/if}

<style>
  .document-tree {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-block-size: 0;
  }

  /* One compact search row; Add folder lives in the dock header and New on each folder card. */
  .ft-header { flex: none; padding: 0 8px 8px; }
  .ft-toolbar { display: flex; align-items: center; gap: 4px; }
  .card-head :global(.card-new) {
    flex: none;
    inline-size: var(--h-compact);
    min-block-size: var(--h-compact);
    border-radius: var(--r-chip);
    color: var(--muted);
  }
  .card-head :global(.card-new:is(:hover, [aria-expanded="true"]):enabled) {
    background: var(--accent-tint);
    color: var(--accent);
  }
  .ft-search {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 6px;
    block-size: var(--h-compact);
    padding-inline: 8px 3px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--quiet);
    cursor: text;
    transition: border-color 120ms var(--ease), background-color 120ms var(--ease);
  }
  .ft-search:hover { border-color: var(--field-line); }
  .ft-search:focus-within { border-color: color-mix(in srgb, var(--focus-ring) 60%, var(--field-line)); background: var(--paper); color: var(--muted); }
  @media (prefers-reduced-motion: reduce) {
    .ft-search { transition: none; }
  }
  .ft-search input {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
  }
  .ft-search input::-webkit-search-cancel-button { appearance: none; }
  .ft-search input:is(:focus-visible, :hover) { outline: none; box-shadow: none; border-color: transparent; }
  .ft-clear {
    flex: none;
    inline-size: 22px;
    min-block-size: 22px;
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
  }
  .ft-clear:hover:not(:disabled) { color: var(--ink); }

  /* Popovers from this header sit on the elevated surface. */
  .ft-header :global([popover]), .card-head :global([popover]) {
    padding: 6px;
    background: var(--elevated);
    backdrop-filter: none;
    border: 0;
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
  }
  .ft-menu { display: grid; gap: 0; }
  .ft-menu hr { margin: 6px 8px; border: 0; border-block-start: 1px solid var(--line); }
  .ft-menu-row {
    display: flex;
    justify-content: start;
    gap: 8px;
    inline-size: 100%;
    min-inline-size: 0;
    min-block-size: var(--h-compact);
    padding: 0 8px;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 400;
  }
  .ft-menu-row :global(svg) { color: var(--muted); }
  .ft-menu-row.subtype { padding-inline-start: 26px; color: var(--muted); }
  .ft-menu-row:is(:hover, :focus-visible):not(:disabled) { outline: none; background: light-dark(rgb(16 24 40 / 6%), rgb(255 255 255 / 8%)); }

  .ft-footer { flex: none; padding: 5px 8px; border-block-start: 1px solid var(--line); }
  .ft-footer .ft-bench { inline-size: 100%; justify-content: flex-start; gap: 8px; padding-inline: 6px; color: var(--muted); }
  .ft-bench:hover:not(:disabled) { color: var(--ink); }
  /* Open: the same selected look as the current file row, in words and icon only. */
  .ft-bench[aria-pressed='true'] { background: var(--selection); color: var(--accent); font-weight: 500; }
  /* The tree keeps at least 160px; the usage footer yields first. */
  .tree-scroll {
    flex: 1 1 auto;
    min-block-size: 160px;
    overflow: auto;
    padding-block-end: 12px;
    scroll-padding-block: 4px 12px;
    margin-block-end: 6px;
    scrollbar-width: thin;
    scrollbar-color: var(--field-line) transparent;
  }

  .ft-branch li, .ft-row, .card { flex: none; }
  .ft-branch { position: relative; list-style: none; margin: 0; padding: 0; }

  /*
   * Folder cards: every opened folder is a card. Only the active card lists its
   * files; the others stay collapsed with a file count at the side.
   */
  .cards {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-auto-rows: max-content;
    align-content: start;
    gap: 8px;
    list-style: none;
    margin: 0;
    padding: 0 8px;
  }
  .card {
    border: 1px solid var(--bezel);
    border-radius: 10px;
    background: var(--paper);
  }
  .card:not(.active) { background: var(--surface); border-color: var(--line); }
  .card.active { padding-block-end: 4px; box-shadow: 0 1px 2px light-dark(rgb(16 24 40 / 5%), rgb(0 0 0 / 24%)); }
  .card.active .card-head { border-block-end: 1px solid var(--line); }
  .card.menu-open { box-shadow: inset 0 0 0 1px var(--focus-ring); }
  .card-head { position: relative; display: flex; align-items: center; min-block-size: 36px; padding-inline-end: 4px; }
  .card-title {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    min-block-size: 32px;
    padding-block: 0;
    border: 0;
    border-radius: var(--r-card);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 600;
    text-align: start;
    justify-content: flex-start;
  }
  .card-head .card-title { padding-inline: 10px 0; }
  button.card-title { font-weight: 500; color: var(--muted); }
  button.card-title:hover:not(:disabled) { background: transparent; color: var(--ink); }
  button.card-title:focus-visible { outline: none; box-shadow: inset 0 0 0 2px var(--focus-ring); }
  .card:not(.active):hover { background: var(--pill); border-color: var(--bezel); }
  .card-name { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  /* The count and More actions share one fixed-width cell before +, stacked in the same grid area.
     Hover swaps their visibility only, so neither + nor the title ever shifts. */
  .card-slot {
    flex: none;
    display: grid;
    place-items: center;
    inline-size: 28px;
    min-block-size: 28px;
    margin-inline-end: 2px;
  }
  .card-slot.missing { inline-size: auto; }
  .card-slot > * { grid-area: 1 / 1; }
  /* A crisp rounded-square count badge: neutral on the inactive cards, accent on the active one. */
  .card-count {
    display: inline-grid;
    place-items: center;
    box-sizing: border-box;
    min-inline-size: 22px;
    block-size: 19px;
    padding-inline: 5px;
    border-radius: 5px;
    background: var(--pill);
    box-shadow: inset 0 0 0 1px var(--hover);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 600;
    line-height: 1;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .card-count.active { background: var(--accent-tint); color: var(--accent); }
  .card.missing .card-count { background: transparent; color: var(--quiet); font-weight: 500; }
  .card.missing .card-name { opacity: .6; }
  .card-actions { display: flex; }
  .card-actions :global(.ft-action) { inline-size: 24px; min-block-size: 24px; }
  /* Without hover, More actions stays and the count steps back to its accessible label. */
  .card-count { visibility: hidden; }
  @media (hover: hover) {
    .card-count { visibility: visible; }
    .card-actions { visibility: hidden; }
    .card:is(:hover, .menu-open, :focus-within) .card-actions { visibility: visible; }
    .card:is(:hover, .menu-open, :focus-within) .card-count { visibility: hidden; }
  }
  .card-body { padding-block-start: 4px; }
  .card-body .ft-row { margin-inline: 4px; }
  .card-body .ft-empty { padding-inline: 10px; }

  /*
   * Every row pill shares one inset (6px each side), so hover and active line up
   * exactly. Depth indents the content inside the pill, never the pill itself.
   */
  .ft-row {
    --row-bg: transparent;
    position: relative;
    display: flex;
    align-items: center;
    min-block-size: var(--h-compact);
    margin: 0 6px 1px;
    border-radius: var(--r-control);
    color: var(--ink);
    background: var(--row-bg);
  }
  .ft-row:is(:hover, .menu-open) { --row-bg: var(--hover); }
  .ft-row.menu-open { box-shadow: inset 0 0 0 1px var(--focus-ring); }
  .ft-row.current { --row-bg: var(--selection); }
  .ft-row:has(.ft-item:focus-visible) { box-shadow: inset 0 0 0 2px var(--focus-ring); }
  .ft-item {
    flex: 1;
    min-inline-size: 0;
    min-block-size: var(--h-compact);
    justify-content: flex-start;
    gap: 4px;
    padding-block: 0;
    padding-inline: calc(6px + var(--depth, 0) * 12px) 6px;
    border: 0;
    border-radius: inherit;
    background: transparent;
    color: inherit;
    font-size: var(--fs-13);
    font-weight: 400;
    text-align: start;
  }
  .ft-item:hover:not(:disabled) { background: transparent; }
  .ft-item:focus-visible { outline: none; }
  .ft-label { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  /* The file's kind: a tonal micro-badge on the trailing edge, so it
     lines up down the edge whichever way a Dhivehi or English title runs. */
  .kind-badge {
    flex: none;
    margin-inline-start: auto;
    direction: ltr;
    unicode-bidi: isolate;
    min-inline-size: 34px;
    padding-inline: 3px;
    border: 1px solid var(--hover);
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font: 600 10px/16px var(--ui-font);
    letter-spacing: .025em;
    text-align: center;
    text-transform: uppercase;
  }
  .kind-badge[data-kind='web'] {
    border-color: color-mix(in srgb, var(--accent) 24%, var(--hover));
    background: color-mix(in srgb, var(--accent-tint) 60%, var(--surface));
    color: var(--accent);
  }
  .current .kind-badge { border-color: var(--accent-tint); background: var(--accent-tint); color: var(--accent); }
  .result .kind-badge { align-self: start; }
  @media print { .kind-badge { display: none; } }
  /* Subfolders are quiet labels; their files sit slightly indented below. */
  .ft-row.folder .ft-item { color: var(--muted); font-size: var(--fs-12); font-weight: 500; }
  .current .ft-item { font-weight: 500; }

  /* Hover actions fade in over the label end, on the row's own tint. */
  .ft-actions { display: flex; align-items: center; gap: 0; padding-inline-end: 3px; }
  .ft-action {
    flex: none;
    inline-size: 22px;
    min-block-size: 22px;
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
  }
  .ft-action:hover:not(:disabled) { background: light-dark(rgb(16 24 40 / 7%), rgb(255 255 255 / 9%)); color: var(--ink); }
  @media (hover: hover) {
    .ft-actions {
      position: absolute;
      inset-block: 0;
      inset-inline-end: 0;
      padding-inline-start: 20px;
      border-radius: 0 var(--r-control) var(--r-control) 0;
      /* Match the row tint over the card, fading only at the label edge. */
      background: linear-gradient(var(--row-bg), var(--row-bg)), var(--paper);
      mask-image: linear-gradient(to right, transparent, black 16px);
      visibility: hidden;
    }
    .ft-row:is(:hover, .menu-open, :focus-within) .ft-actions { visibility: visible; }
    .card-body .ft-row:is(:hover, .menu-open, :focus-within) .kind-badge { visibility: hidden; }
  }

  .ft-rename {
    flex: 1;
    min-inline-size: 0;
    min-block-size: var(--h-compact);
    margin-inline-start: calc(var(--depth, 0) * 12px);
    padding: 0 8px;
    border: 1px solid var(--focus-ring);
    border-radius: var(--r-control);
    background: var(--paper);
    font-size: var(--fs-13);
  }

  /* Search results: a flat, scannable list grouped by where the match is. */
  .result-count { padding: 2px 14px 6px; color: var(--quiet); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .result-group { padding: 8px 14px 4px; color: var(--quiet); font-size: var(--fs-12); font-weight: 500; }
  .result .ft-item { align-items: start; gap: 8px; padding-block: 5px; }
  /* Result titles wrap instead of truncating, so the highlighted match stays visible. */
  .result .ft-label {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    white-space: normal;
    line-height: 1.35;
  }
  .result-text { display: grid; gap: 2px; min-inline-size: 0; flex: 1; }
  .result-head { display: flex; align-items: baseline; gap: 6px; min-inline-size: 0; }
  .result-folder { flex: none; max-inline-size: 40%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--quiet); font-size: var(--fs-12); }
  .result-snippet {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
    white-space: normal;
  }
  mark {
    padding: 0 1px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--accent-solid) 18%, transparent);
    color: var(--ink);
  }
  .ft-empty { padding: 8px 14px; color: var(--quiet); font-size: var(--fs-13); }
  .ft-error { padding: 6px 14px; font-size: var(--fs-13); }
  .manage-target { font-weight: 600; }

</style>
