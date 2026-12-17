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
  import { Archive, ArchiveRestore, ChevronDown, ChevronRight, Pin, PinOff, ArrowDown, ArrowUp, Check, Clock, CircleAlert, Download, Copy, Ellipsis, Folder as FolderIcon, SlidersHorizontal, FileCode, FileDown, FilePlus, FileText, FileOutput, FileUp,
    FolderInput, FolderMinus, FolderOpen, FolderPlus, Globe, Hash, LayoutTemplate, MessageSquare, Files, Pencil, Plus, Presentation, RefreshCw, Search, Sheet, Trash2, X } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { browserFeature } from '../browser/feature.svelte'
  import { documentFormats } from '../export/formats'
  import { exportDocumentUnified } from '../export/pipeline'
  import { browserStore } from '../stores/browser.svelte'
  import { presence } from '../stores/presence.svelte'
  import { projects, projectBadge, projectAge, projectFiles, elapsed, savedAge, tabIcons, loadFocus, saveFocus } from './projectFocus'
  import { BROWSER_WORKSPACE_MODE, type WorkspaceMode } from '../modeOpen'
  import { kindInMode, modeForKind, workspaceMode } from '../stores/mode.svelte'
  import { isBrowserKind, kindBadge, kindName, newItemLabels, liveFileCounts, projectSummary } from '../modeOpen'
  import { createItem, type ItemType, type PresentationCreateOptions } from '../api/createItem'
  import { createFromStarter } from '../api/presentations'
  import StarterDeckPopover, { type DeckStarterChoice } from './StarterDeckPopover.svelte'
  import { DocumentKind, ExportFormat, library, record, workspace, type Document, type Folder, type FolderCard, type ProjectCounts } from '../api/workspace'
  import { hooks, pluginDocument } from '../plugins/core.svelte'
  import { plugins, type ContextMenuEntry, type ExportFormatEntry, type DocumentKindInfo, type ImporterEntry } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { contextMenu, type MenuAction, type MenuEntry } from '../stores/contextMenu.svelte'
  import { onChatChanged } from '../api/chat'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { tick, untrack, onMount, type Snippet } from 'svelte'
  import { matchesShortcut, modKey, type MenuItem } from './ContextMenu.svelte'
  import { deleteAnchor, type DeleteAnchor } from './deleteAnchor'
  import Modal from './Modal.svelte'
  import Popover from './Popover.svelte'
  import AIIndicator from '../ai/AIIndicator.svelte'
  import FileReview from './FileReview.svelte'
  import ProviderIcon from './ProviderIcon.svelte'
  import { exportCustom } from '../api/exports'
  import { exportSpreadsheet } from '../spreadsheets/api'
  import { exportPPTX } from '../api/presentations'
  import FileSaveStatus from './FileSaveStatus.svelte'
  import SidebarUsage from './SidebarUsage.svelte'
  import { fileLanguage, fileMetric } from './fileMetrics'
  import { fileViewOptions, loadFileView, saveFileView } from './fileView'
  import { itemCurrent } from '../studioView'

  let { onreview, onmode, onimport, onexported, footer, onselectitem, onselectbrowser, oncreatebrowser, viewActive = false }: {
    onreview: () => void
    onmode: (mode: WorkspaceMode) => void
    onimport: () => void
    footer: Snippet
    /** A row was picked, the open item's own row included: the studio view steps aside for it. */
    onselectitem?: () => void
    /** A `kind: 'browser'` file was clicked while the Browser plugin is enabled. */
    onselectbrowser?: (id: string) => void | Promise<void>
    /** Create a new `kind: 'browser'` workspace file in `folderId` and open it in Browser space. */
    oncreatebrowser?: (folderId: string | null) => void | Promise<void>
    /** A studio view fills the canvas: no row is the current one. */
    viewActive?: boolean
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
  const view = $state(loadFileView())
  const options = Object.keys(fileViewOptions) as (keyof typeof fileViewOptions)[]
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
  const folderNames = $derived(new Map(studio.folders.map(folder => [folder.id, folder.name])))
  const folderName = (id: string | null) => id ? folderNames.get(id) ?? '' : ''
  const focus = $state(loadFocus())
  let now = $state(Date.now())
  let saveClock = $state(Date.now())
  let settled = $state(false)
  let collapsed = $state(false)
  let managingFolders = $state(false)
  const path = $derived(studio.folder?.path ?? '')
  const groups = $derived(projects(studio.cards, focus, now))
  const visible = $derived(settled ? groups.settled.filter(card => matches(nameOf(card))) : groups.active)
  const pins = $derived(new Set(focus[path]?.files ?? []))
  const running = $derived(presence.workingFiles(studio.projectId))
  const projectStarts = $derived.by(() => {
    const starts = new Map<string, number>()
    for (const run of Object.values(presence.runs)) {
      const id = run.scope.projectId
      if (id && run.live && run.startedAt < (starts.get(id) ?? Infinity)) starts.set(id, run.startedAt)
    }
    return starts
  })
  const files = $derived(projectFiles(studio.documents, pins, running))
  const tabs = $derived(workspaceMode.tabs.filter(tab => tab.id !== BROWSER_WORKSPACE_MODE))
  let review = $state.raw<{ file: Document; checks: boolean }>()
  let linkedChats = $state.raw<{ project: string; counts: Record<string, number | undefined> }>()
  // Reuse checks the user already ran, only for the same saved revision.
  let checked = $state<Record<string, { version: number; count: number }>>({})

  $effect(() => {
    const project = studio.projectId
    void chatRevision
    if (!project) return
    let current = true
    void workspace.FileChatCounts(project).then(rows => {
      if (current) linkedChats = { project, counts: rows ?? {} }
    }).catch(() => { /* Shortcuts still open the full linked chat list. */ })
    return () => { current = false }
  })
  const icons = { doc: FileText, ppt: Presentation, sheet: Sheet, web: Globe }

  const summaryTypes = [
    ['files', Files, 'file'], ['documents', FileText, 'document'], ['presentations', Presentation, 'presentation'],
    ['spreadsheets', Sheet, 'spreadsheet'], ['browsers', Globe, 'browser'], ['chats', MessageSquare, 'chat'],
  ] as const
  const liveCounts = $derived(liveFileCounts(studio.documents))
  let counts = $state.raw<Record<string, ProjectCounts | undefined>>({})
  let chatRevision = $state(0)
  const summaryIds = $derived((settled ? groups.settled : groups.active)
    .flatMap(card => card.projectId && !card.missing ? [card.projectId] : []).join(','))

  $effect(() => {
    if (!view.summary || !summaryIds) return
    // Fetch one section per refresh, even when it contains many projects.
    // Stable project IDs keep the elapsed-time clock from causing extra reads.
    void studio.cards
    void chatRevision
    const request = workspace.ProjectCounts(summaryIds.split(','))
    let current = true
    void request.then(rows => { if (current) counts = rows ?? {} })
      .catch(() => { if (current) counts = {} })
    return () => { current = false }
  })

  onMount(() => {
    const stop = onChatChanged(event => {
      if (event.relation === 'chat' && ['created', 'deleted', 'updated'].includes(event.operation)) chatRevision++
    })
    const timer = setInterval(() => {
      saveClock = Date.now()
      if (saveClock - now >= 30000) now = saveClock
    }, 1000)
    return () => { stop(); clearInterval(timer) }
  })

  function update(project: string, patch: Partial<typeof focus[string]>) {
    focus[project] = { ...(focus[project] ?? { pinned: false, files: [], last: 0 }), ...patch }
    saveFocus(focus)
  }

  $effect(() => {
    if (!path) return
    untrack(() => {
      update(path, { last: Date.now() })
      managingFolders = collapsed = settled = false
      query = ''
      void tick().then(revealProject)
    })
  })

  // A long file list may have collapsed above the newly opened project.
  // Keep the scroll position unless the header or its first file is offscreen.
  function revealProject() {
    const card = treeRoot?.querySelector<HTMLElement>('.card.active')
    if (!treeRoot || !card) return
    const viewport = treeRoot.getBoundingClientRect()
    const top = card.getBoundingClientRect().top
    const first = card.querySelector('.file-card, .ft-empty') ?? card
    const bottom = first.getBoundingClientRect().bottom
    if (top < viewport.top) treeRoot.scrollTop -= viewport.top - top
    else if (bottom > viewport.bottom) treeRoot.scrollTop += Math.min(top - viewport.top, bottom - viewport.bottom)
  }

  function toggleSettled() {
    settled = !settled
    query = ''
    treeRoot?.scrollTo(0, 0)
  }

  function pinFile(id: string) {
    const files = [...pins]
    update(path, { files: pins.has(id) ? files.filter(file => file !== id) : [...files, id] })
  }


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
    if (settled || text.length < 2 || !projectId) {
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

  let deleteFrom = $state.raw<DeleteAnchor>()
  function askDelete(item: Target, anchor?: DeleteAnchor) {
    deleteFrom = anchor
    open('delete', item)
  }

  function open(next: Action, item: Target | null = null, parent = '') {
    target = item
    destination = parent
    error = ''
    action = next
  }

  // Folder menus offer the current mode's item. New file offers every kind.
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
      const inactiveDelete = action === 'delete' && target?.type === 'document' && target.row.id !== editor.draft?.document.id
      if (!inactiveDelete && !await editor.flush()) {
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
    collapsed = false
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
    collapsed = false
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
    managingFolders = item.type === 'folder'
    query = ''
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

  const activeFile = $derived(studio.documents.find(item => item.id === activeDocumentId))
  const activeListed = $derived(needle
    ? titleResults.some(item => item.id === activeDocumentId) || textResults.some(hit => hit.item.id === activeDocumentId)
    : !collapsed)
  const currentFiles = $derived(files.remaining.filter(item => item.id === activeDocumentId))
  const focused = $derived(view.focus && !renaming && (currentFiles.length + files.pinned.length + files.working.length > 0))

  async function select(id: string) {
    if (studio.switching) return
    onselectitem?.()
    managingFolders = false
    collapsed = false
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
      if (item.type === 'document' && (item.row.projectId !== studio.projectId || running.has(id))) {
        error = 'This file is no longer available or is in use.'
        return false
      }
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
    const items = [...treeRoot.querySelectorAll<HTMLElement>('.ft-item:not(:disabled)')]
    const index = items.indexOf(current)
    const folder = current.dataset.folder
    const document = current.dataset.document ? studio.documents.find(item => item.id === current.dataset.document) : undefined
    const row: Target | undefined = folder
      ? (studio.folders.find(item => item.id === folder) ? { type: 'folder', row: studio.folders.find(item => item.id === folder)! } : undefined)
      : document ? { type: 'document', row: document } : undefined
    let next: number | undefined
    if (event.key === 'ArrowDown') next = index + 1
    else if (event.key === 'ArrowUp') {
      if (index === 0) {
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
      askDelete(row, deleteAnchor(event, current))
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
  async function exportFrom(document: Document, format: ExportFormat | ExportFormatEntry) {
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
    contextMenu.open(event, entries as MenuEntry[], () => { if (menuTarget === id) menuTarget = null },
      () => browserStore.viewportMounted ? browserStore.lastBounds : null)
    if (!contextMenu.current) menuTarget = null
  }

  async function exportOffice(file: Document) {
    error = ''
    try {
      if (editor.draft?.document.id === file.id && !await editor.flush()) {
        error = editor.error || t('resolveBeforeExport')
        return
      }
      const result = file.kind === 'presentation' ? await exportPPTX(file.id)
        : await exportSpreadsheet(file.id, 'xlsx', '').then(book => exportCustom(book.filename, book.dataBase64))
      if (!result.cancelled && result.path) onexported?.({ path: result.path, filename: result.filename })
    } catch (cause) {
      error = errorMessage(cause)
    }
  }

  function exportOptions(document: Document): MenuItem[] {
    const badge = kindBadge(document.kind)
    if (badge === 'sheet') return [{ label: 'Excel', icon: Sheet, run: () => exportOffice(document) }]
    if (badge === 'doc') return [
      ...documentFormats().map(format => ({
        label: t(format.name), icon: format.icon, run: () => exportFrom(document, format.id),
      })),
      ...plugins.exportFormats.map(format => ({
        label: format.label, icon: FileOutput, run: () => exportFrom(document, format),
      })),
    ]
    const options: MenuItem[] = [
      { label: 'Markdown', icon: Hash, run: () => exportFrom(document, ExportFormat.ExportMarkdown) },
      { label: 'HTML', icon: FileCode, run: () => exportFrom(document, ExportFormat.ExportHTML) },
    ]
    if (badge === 'ppt') options.unshift({ label: 'PowerPoint', icon: Presentation, run: () => exportOffice(document) })
    return options
  }

  function documentMenu(event: MouseEvent, document: Document) {
    const item: Target = { type: 'document', row: document }
    openMenu(event, document.id, [
      { label: 'Open', icon: FileText, shortcut: '↩', disabled: studio.switching, run: () => select(document.id) },
      { label: pins.has(document.id) ? 'Unpin file' : 'Pin file', icon: pins.has(document.id) ? PinOff : Pin, run: () => pinFile(document.id) },
      { label: t('rename'), icon: Pencil, shortcut: 'F2', disabled: busy, run: () => beginRename(item) },
      { label: 'Duplicate', icon: Copy, shortcut: modKey('D'), disabled: busy, run: () => duplicate(document) },
      { label: 'Save as template', icon: LayoutTemplate, disabled: busy, run: () => askTemplate(document) },
      { label: 'Move to…', icon: FolderInput, disabled: busy, run: () => open('manage', item, document.folderId ?? '') },
      'divider',
      { label: t('export'), icon: FileDown, run: () => {}, submenu: exportOptions(document) },
      'divider',
      ...pluginMenu('document', { document }),
      'divider',
      { label: t('delete'), icon: Trash2, shortcut: '⌫', danger: true, disabled: busy, run: anchor => askDelete(item, anchor) },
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
      { label: t('delete'), icon: Trash2, shortcut: '⌫', danger: true, disabled: busy, run: anchor => askDelete(item, anchor) },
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

  /** Only create after the chosen project opened successfully. */
  async function inCard(card: FolderCard, action: () => unknown) {
    if (studio.switching || card.missing || busy) return
    if (card.path !== path) await studio.openFolder(card.path)
    if (studio.switching || card.path !== path || !studio.project) return
    collapsed = false
    await tick()
    if (studio.switching || card.path !== path) return
    await action()
  }

  async function showFolders() {
    collapsed = false
    managingFolders = true
    await tick()
    treeRoot?.querySelector<HTMLElement>('[data-folder]')?.focus()
  }

  function cardMenu(event: MouseEvent, card: FolderCard) {
    const only = studio.cards.length < 2
    const pinned = focus[card.path]?.pinned
    const pin: MenuEntry = { label: pinned ? 'Unpin project' : 'Pin project', icon: pinned ? PinOff : Pin,
      disabled: card.missing, run: () => update(card.path, { pinned: !pinned, last: Date.now() }) }
    const archive: MenuEntry = settled
      ? { label: 'Restore project', icon: ArchiveRestore, run: () => update(card.path, { last: Date.now() }) }
      : { label: 'Settle project', icon: Archive, run: () => update(card.path, { last: 0, pinned: false }) }
    const removal: MenuEntry = { label: t('removeFromSidebar'), icon: FolderMinus, disabled: only || studio.switching,
      run: () => studio.removeCard(card.path) }
    if (!card.active) {
      openMenu(event, 'card:' + card.path, [
        { label: t('switchFolder'), icon: FolderOpen, disabled: studio.switching || card.missing, run: () => switchTo(card) },
        pin, archive,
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
      { label: 'Manage folders', icon: FolderOpen, disabled: !ready || !studio.folders.length, run: showFolders },
      { label: t('importDocument') + '…', icon: FileUp, disabled: !ready, run: onimport },
      { label: t('refreshFolder'), icon: RefreshCw, disabled: studio.switching, run: () => studio.refreshFolder() },
      'divider',
      pin,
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
      void tick().then(() => row?.querySelector<HTMLElement>('.ft-item:not(:disabled)')?.focus())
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

{#snippet fileCard(document: Document, search = false, snippet?: string)}
  {@const title = titleOf(document)}
  {@const folder = folderName(document.folderId)}
  {@const active = itemCurrent(viewActive, activeDocumentId, document.id)}
  {@const working = running.get(document.id)}
  {@const badge = kindBadge(document.kind)}
  {@const Icon = icons[badge]}
  {@const live = badge === 'web' ? browserStore.activeFile : editor.draft?.document}
  {@const savedAt = live?.id === document.id && Date.parse(live.updatedAt) > Date.parse(document.updatedAt) ? live.updatedAt : document.updatedAt}
  {@const favicons = badge === 'web' ? tabIcons(browserStore.tabs, document.projectId, document.id) : []}
  {@const body = active && badge === 'doc' && editor.draft?.document.id === document.id ? editor.draft.document.body : document.body}
  {@const pages = badge === 'web' && browserStore.activeFile?.id === document.id ? browserStore.activeFile.nodes.length : undefined}
  {@const metric = view.details ? fileMetric(document.kind, body ?? '', pages) : ''}
  {@const language = fileLanguage(badge === 'web' ? '' : body ?? '', document.title)}
  {@const chats = linkedChats?.project === document.projectId ? linkedChats.counts[document.id] : 0}
  {@const issues = checked[document.id]?.version === document.version ? checked[document.id]?.count : 0}
  <li class="ft-row file-card" class:result={search} class:live={!!working} class:current={active}
    class:menu-open={menuTarget === document.id} data-import-folder={document.folderId}
    oncontextmenu={event => documentMenu(event, document)}>
    {#if renaming?.row.id === document.id}
      {@render inlineRename(document.title)}
    {:else}
      <div class="title-line">
        <button class="ft-item" type="button" data-document={document.id} title={(folder ? folder + ' / ' + title : title) + ' · ' + kindTitle(document)}
          aria-current={active ? 'page' : undefined} onclick={() => void select(document.id)}
          ondblclick={() => void beginRename({ type: 'document', row: document })}>
          <span class="file-name">
            <bdi class="ft-label" dir="auto" lang={/\p{Script=Thaana}/u.test(title) ? 'dv' : undefined}>{#if search && !snippet}{@render marked(title)}{:else}{title}{/if}</bdi>
            {@render badges(documentBadges(document))}
          </span>
        </button>
        <span class="indicators">
          {#if working}
            <span class="working" title={'Working · ' + working.harness}>
              <ProviderIcon provider={working.harness} size={13} /><span>Working</span>
              <time>{elapsed(saveClock, working.startedAt)}</time>
            </span>
          {:else}
            {#if chats}<span title="Linked chats"><MessageSquare size={14} />{chats}</span>{/if}
            {#if issues}<span title="Checks"><CircleAlert size={14} />{issues}</span>{/if}
            {#if favicons.length}
              <span class="favicons">{#each favicons as icon}
                <img alt="" width="13" height="13" src={icon} referrerpolicy="no-referrer" onerror={event => event.currentTarget.setAttribute('hidden', '')} />
              {/each}</span>
            {/if}
          {/if}
        </span>
        <span class="quick">
          <button class="ft-action" title="Linked chats" aria-label={'Linked chats · ' + title} aria-haspopup="dialog"
            onclick={() => review = { file: document, checks: false }}><MessageSquare size={16} /></button>
          {#if badge === 'ppt' || badge === 'doc'}
            <button class="ft-action" title={badge === 'ppt' ? 'Design checks' : 'Document checks'} aria-label={'Checks · ' + title} aria-haspopup="dialog"
              onclick={() => review = { file: document, checks: true }}><CircleAlert size={16} /></button>
          {/if}
          <button class="ft-action" title="Export" aria-label={'Export · ' + title} aria-haspopup="menu"
            onclick={event => openMenu(event, document.id, exportOptions(document))}><Download size={16} /></button>
          {#if !working}
            <button class="ft-action" title="Delete" aria-label={'Delete · ' + title} aria-haspopup="dialog" disabled={busy}
              onclick={event => askDelete({ type: 'document', row: document }, deleteAnchor(event, event.currentTarget))}><Trash2 size={16} /></button>
          {/if}
          {@render moreButton(title, event => documentMenu(event, document))}
        </span>
      </div>
    {/if}
    <div class="file-info file-context">
      <span class="type-icon" data-kind={kindBadge(document.kind)} title={kindTitle(document)}>
        <Icon size={16} strokeWidth={1.65} aria-hidden="true" />
        <span class="sr-only">{kindTitle(document)}</span>
      </span>
      {#if metric}<span class="metric">{metric}</span>{/if}
      {#if language}<span class="language" title={language === 'dv' ? 'Dhivehi' : 'English'}>{language.toUpperCase()}</span>{/if}
      {#if folder}
        <span class="folder-badge" title={folder}>
          <FolderIcon size={11} strokeWidth={1.75} aria-hidden="true" /><bdi dir="auto">{folder}</bdi>
        </span>
      {/if}
      <FileSaveStatus fileId={document.id} browser={badge === 'web'} sheet={badge === 'sheet'} {onreview}
        {savedAt} age={savedAge(saveClock, savedAt)} />
    </div>
    {#if snippet}<span class="result-snippet" dir="auto">{@render marked(snippet)}</span>{/if}
    {#if working}
      <AIIndicator run={working} documentId={document.id} inner noun={kindName(document.kind).toLowerCase()} />
    {/if}
  </li>
{/snippet}

{#snippet documents(items: Document[])}
  {#each items as document (document.id)}
    {@render fileCard(document)}
  {/each}
{/snippet}

{#snippet tree()}
  <ul class="ft-branch" role="presentation">
    {#if managingFolders && studio.folders.length}
      <li class="folder-tools">
        Folders
        <button class="ft-action" type="button" aria-label="Close folders" onclick={() => { managingFolders = false }}><X size={14} /></button>
      </li>
      {#each studio.folders as folder (folder.id)}
        <li data-import-folder={folder.id}>
          <div class="ft-row folder" class:menu-open={menuTarget === folder.id}
            oncontextmenu={event => folderMenu(event, folder)} role="presentation">
            {#if renaming?.row.id === folder.id}
              {@render inlineRename(folder.name)}
            {:else}
              <button class="ft-item" type="button" data-folder={folder.id} title={folder.name} aria-haspopup="menu"
                onclick={event => folderMenu(event, folder)}
                ondblclick={() => void beginRename({ type: 'folder', row: folder })}>
                <FolderOpen size={14} strokeWidth={1.75} aria-hidden="true" />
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
        </li>
      {/each}
      <li class="group-gap" aria-hidden="true"></li>
    {/if}
    {#if files.pinned.length}
      <li class="pin-label"><Pin size={12} />Pinned</li>
      {@render documents(files.pinned)}
      <li class="group-gap" aria-hidden="true"></li>
    {/if}
    {@render documents(files.working)}
    {#if focused}
      {@render documents(currentFiles)}
      <li><button class="show-all" type="button" onclick={() => { view.focus = false; saveFileView(view) }}>
        <ChevronDown size={14} />Show all files
      </button></li>
    {:else}
      {@render documents(files.remaining)}
    {/if}

  </ul>
{/snippet}

{#snippet cards()}
  <ul class="cards" aria-label={t('files')}>
    {#each visible as card (card.path)}
      {@const expanded = card.active && !collapsed}
      {@const name = nameOf(card)}
      {@const badge = projectBadge(card.path, name)}
      {@const started = projectStarts.get(card.projectId ?? '')}
      {@const age = projectAge(now, focus[card.path]?.last)}
      {@const count = countOf(card)}
      {@const summary = projectSummary(count, counts[card.projectId ?? ''], card.active ? liveCounts : undefined)}
      {@const details = summaryTypes.flatMap(([key, Icon, label]) => {
        const value = summary[key]
        return value ? [{ key, Icon, value, title: value + ' ' + label + (value === 1 ? '' : 's') }] : []
      })}
      {@const description = card.missing ? t('folderMissing') : view.summary && details.length
        ? details.map(item => item.title).join(', ') : countLabel(count)}
      <li class="card" class:active={card.active} class:missing={card.missing} class:menu-open={menuTarget === 'card:' + card.path}
        oncontextmenu={event => {
          if (event.target instanceof Element && event.target.closest('.ft-row')) return
          event.stopPropagation()
          cardMenu(event, card)
        }}>
        <div class="card-head">
          <button class="ft-item card-title" type="button" title={card.path + ' · ' + description}
            aria-current={card.active ? 'location' : undefined} aria-expanded={expanded}
            aria-label={name + ' · ' + description}
            disabled={card.missing} aria-disabled={studio.switching || card.missing}
            onclick={() => {
              if (studio.switching) return
              if (card.active) collapsed = !collapsed
              else switchTo(card)
            }}>
            <span class="monogram" aria-hidden="true" style:color={badge.tone}>
              <svg viewBox="0 0 48 48">
                <path fill="currentColor" d="M1 11Q1 5 8 5H18Q21 5 24 9L26 10H40Q47 10 47 17V36Q47 44 39 44H9Q1 44 1 36Z" />
                <rect x="5" y="13" width="38" height="22" rx="4" fill="white" opacity=".9" />
                <rect y="16" width="48" height="29" rx="7" fill="currentColor" />
                <rect y="16" width="48" height="29" rx="7" fill="white" opacity=".29" />
              </svg>
              <b dir="auto" style:color={badge.label}>{badge.initials}</b>
            </span>
            <span>
              <bdi class="card-name" dir="auto">{name}</bdi>
              {#if card.missing}
                <span class="project-summary">{t('folderMissing')}</span>
              {:else if view.summary && details.length}
                <span class="project-summary" aria-hidden="true">
                  {#each details as { key, Icon, value, title } (key)}
                    <span class:chats={key === 'chats'} {title}><Icon size={15} strokeWidth={1.65} />{value}</span>
                  {/each}
                </span>
              {/if}
            </span>
          </button>
          <div class="card-side">
            <div class="card-actions">
              {#if focus[card.path]?.pinned}
                <button class="ft-action unpin" type="button" aria-label={'Unpin ' + name} title="Unpin project"
                  onclick={() => update(card.path, { pinned: false, last: Date.now() })}><Pin size={13} /></button>
              {/if}
              {@render moreButton(name, event => cardMenu(event, card))}
              <Popover label={'New file in ' + name} title="New document, presentation, spreadsheet, folder or import" triggerClass="ghost card-new" width={starterCardId === card.path ? '16.5rem' : '14rem'}
                disabled={studio.switching || card.missing || busy}
                onclose={() => { if (starterCardId === card.path) starterCardId = null }}>
                {#snippet trigger()}<Plus size={14} /><span class="new-label">New</span>{/snippet}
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
            {#if started}
              <span class="project-age live" title="Working"><span class="working-label">Working</span>{elapsed(saveClock, started)}</span>
            {:else if age}
              <span class="project-age" title="Last opened"><Clock size={13} strokeWidth={1.65} />{age}</span>
            {/if}
          </div>
        </div>
        {#if expanded && studio.project}
          <div class="card-body">
            {@render tree()}
            {#if !studio.documents.length}<p class="ft-empty">No files yet</p>{/if}
          </div>
        {/if}
      </li>
    {/each}
  </ul>
{/snippet}

{#snippet results()}
  <p class="result-count" role="status">{resultCount === 1 ? '1 result' : resultCount + ' results'}</p>
  {#if titleResults.length}
    <p class="result-group" id="ft-group-titles">Titles</p>
    <ul class="ft-branch" aria-labelledby="ft-group-titles">
      {#each titleResults as document (document.id)}{@render fileCard(document, true)}{/each}
    </ul>
  {/if}
  {#if textResults.length}
    <p class="result-group" id="ft-group-text">In text</p>
    <ul class="ft-branch" aria-labelledby="ft-group-text">
      {#each textResults as hit (hit.item.id)}{@render fileCard(hit.item, true, hit.snippet)}{/each}
    </ul>
  {/if}
  {#if !resultCount}
    <p class="ft-empty">No matches for “<bdi>{query.trim()}</bdi>”</p>
  {/if}
{/snippet}

<div class="document-tree" class:compact={view.compact}>
  <input class="importer-input" type="file" multiple hidden bind:this={importerInput}
    onchange={event => void importPicked(event.currentTarget.files)} />
  <div class="ft-header">
    <div class="ft-toolbar">
      <label class="ft-search">
        <Search size={14} strokeWidth={1.75} aria-hidden="true" />
        <input bind:this={filterInput} bind:value={query} type="search" dir="auto" placeholder={settled ? 'Search settled projects' : 'Search files'} aria-label={settled ? 'Search settled projects' : 'Search file names and text'}
          autocomplete="off" spellcheck="false"
          onkeydown={event => {
            if (event.isComposing) return
            if (event.key === 'Escape' && query) { event.preventDefault(); event.stopPropagation(); clearSearch() }
            if (event.key === 'ArrowDown') { event.preventDefault(); treeRoot?.querySelector<HTMLElement>('.ft-item:not(:disabled)')?.focus() }
            if (event.key === 'Enter' && needle) { event.preventDefault(); treeRoot?.querySelector<HTMLElement>('.ft-item:not(:disabled)')?.click() }
          }} />
        {#if query}
          <button class="ft-clear" type="button" aria-label="Clear search" title="Clear search" onclick={() => clearSearch()}><X size={13} strokeWidth={2} /></button>
        {/if}
      </label>
      <Popover label="Files view" triggerClass="ghost sm icon view-options" width="12rem">
        {#snippet trigger()}<SlidersHorizontal size={15} strokeWidth={1.75} aria-hidden="true" />{/snippet}
        {#snippet children(close)}
          <div class="ft-menu">
            {#each tabs as tab (tab.id)}
              {@const TabIcon = resolvePluginIcon(tab.icon)}
              <button class="ft-menu-row" type="button" title={tab.title} onclick={() => { close(); onmode(tab.id) }}>
                <span dir="auto">{tab.label}</span><TabIcon size={15} />
              </button>
            {/each}
            {#if tabs.length}<hr />{/if}
            {#each options as option (option)}
              <button class="ft-menu-row" type="button" aria-pressed={view[option]}
                onclick={() => { view[option] = !view[option]; saveFileView(view) }}>
                <span>{fileViewOptions[option]}</span>
                {#if view[option]}<Check size={15} strokeWidth={2} aria-hidden="true" />{/if}
              </button>
            {/each}
          </div>
        {/snippet}
      </Popover>
    </div>
  </div>

  {#if !viewActive && activeFile && (settled || !activeListed)}
    <FileSaveStatus browser={isBrowserKind(activeFile.kind)} sheet={activeFile.kind === 'spreadsheet'} {onreview} errorsOnly />
  {/if}

  <!-- svelte-ignore a11y_no_static_element_interactions (Arrow-key navigation is delegated from the row buttons.) -->
  <div class="tree-scroll" class:searching={!!needle} bind:this={treeRoot} onkeydown={navigate} oncontextmenu={spaceMenu}>
    {#if studio.project}
      {#if settled}
        <p class="result-group">Settled projects</p>
        {@render cards()}
        {#if !visible.length}<p class="ft-empty">{needle ? 'No matching projects' : 'No settled projects'}</p>{/if}
      {:else if needle}{@render results()}{:else}{@render cards()}{/if}
    {/if}
    {#if error && !action}<p role="alert" class="error ft-error">{error}</p>{/if}
  </div>
  {#if settled || groups.settled.length}
    <button type="button" class="settled" aria-pressed={settled} onclick={toggleSettled}>
      {#if settled}<ArchiveRestore size={15} />Back to projects{:else}<Archive size={15} />Settled <span>{groups.settled.length}</span><ChevronRight size={14} />{/if}
    </button>
  {/if}
  <SidebarUsage />
  {@render footer()}
</div>

{#if review && review.file.projectId === studio.projectId}
  <FileReview file={review.file} checks={review.checks}
    oncount={(file, count) => checked[file.id] = { version: file.version, count }} onclose={() => review = undefined} />
{/if}

{#if action}
  <Modal deleteFrom={action === 'delete' ? deleteFrom : undefined}
    title={action === 'manage' && target ? manageTitles[target.type] : actionTitles[action]} onclose={() => { if (!busy) action = null }}>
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
  .document-tree.compact { --file-height: 24px; }
  .document-tree {
    --file-surface: light-dark(var(--paper), color-mix(in srgb, var(--paper) 89%, var(--ink)));
    --file-muted: color-mix(in srgb, var(--ink) 66%, var(--paper));
    --file-height: 29px;
    display: flex;
    flex-direction: column;
    flex: 1;
    min-block-size: 0;
  }

  /* Add folder lives in the dock header. Each New menu targets its own project. */
  .ft-header { flex: none; padding: 9px 8px 6px; }
  .ft-toolbar { display: flex; align-items: center; gap: 4px; }
  .ft-toolbar :global(.view-options) { color: var(--muted); }
  .ft-toolbar :global(.view-options[aria-expanded="true"]) { background: var(--hover); color: var(--ink); }
  .ft-toolbar .ft-menu-row { justify-content: space-between; }
  .ft-toolbar .ft-menu-row :global(svg) { color: var(--accent); }
  .card-head :global(.card-new) {
    min-block-size: 26px;
    gap: 3px;
    border: 1px solid color-mix(in srgb, var(--ink) 8%, transparent);
    font-weight: 550;
    padding: 0 7px;
    border-radius: 8px;
    background: var(--file-surface);
    color: var(--ink);
    font-size: 13px;
  }
  .card-head :global(.card-new:is(:hover, [aria-expanded="true"]):enabled) {
    background: var(--pressed);
  }
  .ft-search {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 6px;
    block-size: var(--h-compact);
    padding-inline: 8px 3px;
    border: 1px solid transparent;
    border-radius: 6px;
    background: var(--hover);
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
  .ft-search input::placeholder { color: var(--muted); font-weight: 400; }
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

  /* Keep file tools accessible on short windows. */
  .tree-scroll {
    container-type: inline-size;
    flex: 1 1 auto;
    min-block-size: 76px;
    overflow: auto;
    padding-block-end: 12px;
    scroll-padding-block: 77px 12px;
    margin-block-end: 6px;
    scrollbar-width: thin;
    scrollbar-color: var(--field-line) transparent;
  }

  .ft-branch li, .ft-row, .card { flex: none; }
  .ft-branch { position: relative; list-style: none; margin: 0; padding: 0; }

  .cards { list-style: none; margin: 0; padding: 0 6px; }
  .card {
    --project-bg: color-mix(in srgb, var(--ink) 3.5%, var(--paper));
    background: var(--project-bg);
    border: 1px solid color-mix(in srgb, var(--ink) 8%, transparent);
    border-radius: 17px;
    margin-block-end: 11px;
  }
  .card:has(.card-title:hover), .card.menu-open { border-color: color-mix(in srgb, var(--ink) 19%, transparent); }
  .card-head {
    position: sticky;
    inset-block-start: 0;
    z-index: 1;
    background: var(--project-bg);
    border-radius: 16px;
    padding: 13px 14px;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 9px;
    min-block-size: 75px;
  }
  .card-head .card-title {
    display: grid;
    grid-template-columns: 48px minmax(0, 1fr);
    gap: 13px;
    padding: 0;
    color: var(--ink);
    border-radius: 7px;
  }
  button.card-title:focus-visible { outline: 2px solid var(--muted); outline-offset: 2px; }
  .monogram { display: grid; place-items: center; position: relative; height: 49px; transition: transform .2s; }
  .monogram svg { position: absolute; inset: 0; width: 100%; height: 100%; stroke: none; }
  .monogram b { margin-top: 8px; z-index: 1; font-size: 14px; }
  .card-title:hover .monogram { transform: translateY(-2px); }
  .card-title[aria-expanded=true] .monogram { transform: rotate(-5deg); }
  @media (prefers-reduced-motion: reduce) { .monogram { transition: none; } }
  .card-name {
    display: block;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-size: 18px;
    line-height: 25px;
    font-weight: 610;
    letter-spacing: -.45px;
    text-align: left;
  }
  .card-name:dir(rtl) { letter-spacing: normal; }
  .project-summary {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 3px 14px;
    margin-top: 6px;
    color: color-mix(in srgb, var(--ink) 72%, var(--paper));
    font-size: 13px;
    line-height: 18px;
    font-weight: 400;
    font-variant-numeric: tabular-nums;
  }
  .project-summary > span { display: inline-flex; align-items: center; gap: 4px; }
  .project-summary > span + .chats {
    border-left: 1px solid color-mix(in srgb, var(--ink) 13%, transparent);
    padding-left: 12px;
  }
  .card-side { display: grid; justify-items: end; gap: 4px; }
  .card-actions { display: flex; align-items: center; gap: 5px; }
  .card-head .card-actions .unpin {
    position: absolute;
    left: 7px;
    top: 5px;
    inline-size: 19px;
    min-block-size: 19px;
    border-radius: 50%;
    background: var(--file-surface);
  }
  .project-age {
    display: flex;
    align-items: center;
    gap: 5px;
    color: color-mix(in srgb, var(--ink) 63%, var(--paper));
    padding-right: 4px;
    font-size: 12px;
    line-height: 19px;
  }
  .project-age.live { color: light-dark(#007054, #86eaca); }
  .project-age.live::before {
    content: '';
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: #18bd88;
    box-shadow: 0 0 0 3px #19c88019;
    margin-right: 3px;
  }
  @container (max-width: 392px) {
    .new-label { display: none; }
    .card-head { padding: 12px 11px; gap: 5px; min-block-size: 71px; }
    .card-head .card-title { grid-template-columns: 39px minmax(0, 1fr); gap: 9px; }
    .monogram { height: 44px; }
    .card-name { font-size: 17px; }
    .project-summary { column-gap: 9px; line-height: 16px; }
    .project-summary > span + .chats { padding-left: 8px; }
    .card-actions { gap: 2px; }
    .card-head :global(.card-new) { padding-inline: 5px; }
    .project-age { font-size: 11px; }
  }
  @container (max-width: 330px) {
    .project-summary { column-gap: 5px; font-size: 11px; }
    .project-summary > span { gap: 2px; }
    .project-summary :global(svg) { width: 13px; }
    .project-summary > span + .chats { padding-left: 4px; }
  }
  @container (max-width: 270px) {
    .card-head { padding-inline: 7px; }
    .card-head .card-title { grid-template-columns: 32px minmax(0, 1fr); gap: 6px; }
    .monogram b { font-size: 12px; }
    .project-age { padding-right: 0; }
    .project-age .working-label { display: none; }
    .project-summary { column-gap: 3px; font-size: 10px; }
    .project-summary > span { gap: 1px; }
    .project-summary :global(svg) { width: 11px; }
  }
  .card-body { padding: 0 9px 9px; container-type: inline-size; }
  .card-body .ft-row { margin-inline: 0; }
  .card-body .ft-empty { padding-inline: 14px; }

  .ft-row {
    --row-bg: transparent;
    position: relative;
    display: flex;
    align-items: center;
    min-block-size: var(--file-height);
    margin: 0 6px;
    border-radius: 9px;
    color: var(--ink);
    background: var(--row-bg);
  }
  .ft-row:is(:hover, .menu-open) { --row-bg: var(--hover); }
  .ft-row.menu-open { box-shadow: inset 0 0 0 1px var(--line); }
  .ft-row:has(.ft-item:focus-visible) { box-shadow: inset 0 0 0 2px var(--muted); }
  .ft-item {
    flex: 1;
    min-inline-size: 0;
    min-block-size: var(--file-height);
    justify-content: flex-start;
    gap: 4px;
    padding-block: 0;
    padding-inline: 10px 10px;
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
  .folder-tools { display: flex; align-items: center; justify-content: space-between; padding-inline: 10px 3px; color: var(--muted); font-size: var(--fs-12); }
  .ft-row.folder:is(:hover, :focus-within, .menu-open) .ft-item { padding-inline-end: 48px; }
  .ft-row.folder .ft-item { gap: 6px; color: var(--muted); font-size: var(--fs-12); font-weight: 500; }
  .current .ft-item { font-weight: 600; }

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
      /* Match the row tint over the card, fading only at the label edge. */
      background: linear-gradient(var(--row-bg), var(--row-bg)), var(--project-bg);
      border-radius: inherit;
      mask-image: linear-gradient(to right, transparent, black 16px);
      visibility: hidden;
    }
    .ft-row:is(:hover, .menu-open, :focus-within) .ft-actions { visibility: visible; }

  }

  .pin-label, .file-info, .settled { color: var(--muted); font-size: var(--fs-12); font-weight: 400; }
  .show-all { background: transparent; color: var(--muted); font-size: var(--fs-12); gap: 6px; padding-inline: 9px; }
  .show-all:hover { background: var(--hover); color: var(--ink); }
  .pin-label { display: flex; align-items: center; gap: 5px; padding: 5px 10px; }
  .group-gap { block-size: 7px; }
  .settled { flex: none; padding: 0 15px; min-block-size: 38px; gap: 8px; justify-content: start; background: transparent; font-size: var(--fs-13); }
  .settled span { margin-inline-start: auto; flex: none; font-variant-numeric: tabular-nums; }
  .settled:hover { background: var(--hover); color: var(--ink); }
  .ft-row.file-card {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 5px;
    padding: 10px 12px;
    border-radius: 10px;
    isolation: isolate;
    transition: background .2s;
  }
  .file-card + .file-card { margin-block-start: 7px; }
  .file-card:not(.current, .live, :hover, :focus-within, .menu-open) +
  .file-card:not(.current, .live, :hover, :focus-within, .menu-open)::before {
    content: '';
    position: absolute;
    inset: -4px 12px auto;
    block-size: 1px;
    background: color-mix(in srgb, var(--ink) 7%, transparent);
  }
  .file-card:is(:hover, .menu-open) { --row-bg: color-mix(in srgb, var(--file-surface) 60%, transparent); }
  .ft-row.file-card.current {
    --row-bg: var(--file-surface);
    box-shadow: 0 1px 4px #0000000a, 0 0 0 1px #88888816;
  }
  .ft-row.file-card.live { box-shadow: none; }
  .ft-row.file-card:has(.ft-item:focus-visible) { box-shadow: none; outline: 2px solid var(--muted); outline-offset: 1px; }
  .title-line, .file-name, .file-info, .indicators, .indicators > span, .quick {
    display: flex;
    align-items: center;
    min-inline-size: 0;
  }
  .title-line { gap: 8px; block-size: 31px; }
  .file-card .ft-item { min-block-size: 0; padding: 0; }
  /* Stretch the file's hit target beneath the independent action buttons. */
  .file-card .ft-item::after { content: ''; position: absolute; inset: 0; }
  .file-name { gap: 5px; font-size: 18px; line-height: 31px; font-weight: 480; letter-spacing: -.35px; }
  .file-name [lang="dv"] { font-size: 19px; letter-spacing: normal; }
  .current .file-name { font-weight: 620; }
  .file-info, .indicators { font-size: 12px; color: var(--file-muted); white-space: nowrap; }
  .file-info { gap: 9px; block-size: 21px; }
  .type-icon { display: flex; color: light-dark(#6654bf, #bbadff); }
  .type-icon[data-kind="ppt"] { color: light-dark(#a14820, #f8b58e); }
  .type-icon[data-kind="sheet"] { color: light-dark(#635446, #d7ccc8); }
  .type-icon[data-kind="web"] { color: light-dark(#08768e, #6ad9ec); }
  .language {
    font-size: 10px;
    font-weight: 600;
    letter-spacing: .55px;
    line-height: 15px;
    border: 1px solid color-mix(in srgb, var(--ink) 14%, transparent);
    padding-inline: 5px;
    border-radius: 5px;
  }
  .metric { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; }
  .file-info > :global(time), .file-info :global(.save-status), .file-info :global(.save-failed) {
    margin-inline-start: auto;
    font-variant-numeric: tabular-nums;
  }
  .file-info :global(.save-failed) { position: relative; padding-inline: 4px; }
  .indicators { flex: none; gap: 10px; }
  .indicators > span { gap: 5px; }
  .working { font-weight: 550; color: light-dark(#006849, #83f5cb); font-variant-numeric: tabular-nums; }
  .quick { position: relative; display: none; }
  .quick .ft-action, .card-actions .ft-action {
    inline-size: 26px;
    min-block-size: 26px;
    color: color-mix(in srgb, var(--ink) 82%, var(--paper));
    border-radius: 7px;
  }
  .quick :global(svg) { stroke-width: 1.95; }
  .quick .ft-action:is(:hover, :focus-visible) { color: var(--ink); background: color-mix(in srgb, var(--ink) 10%, transparent); }
  .quick .ft-action[title="Delete"]:is(:hover, :focus-visible) { color: light-dark(#bc3030, #ff9999); }
  .file-card:is(:hover, :focus-within, .menu-open) .quick { display: flex; }
  .file-card:is(:hover, :focus-within, .menu-open) .indicators { display: none; }
  @container (max-width: 360px) {
    .ft-row.file-card { padding-inline: 10px; }
    .file-name { font-size: 17px; }
    .quick .ft-action { inline-size: 21px; }
    .title-line { gap: 4px; }
    .working span { display: none; }
  }
  @container (max-width: 260px) {
    .file-info { font-size: 11px; gap: 4px; }
    .file-info .folder-badge { max-inline-size: 28%; }
    .ft-row.file-card { padding-inline: 6px; }
    .file-info:has(:global(.save-status, .save-failed)) .language { display: none; }
    .indicators:has(.favicons) > span:not(.favicons) { display: none; }
  }
  .compact .file-card { padding-block: 4px; gap: 0; }
  .compact .title-line { block-size: 26px; }
  .compact .file-name { font-size: 14px; line-height: 26px; }
  .compact .file-name [lang="dv"] { font-size: 16px; }

  .ft-rename {
    flex: 1;
    min-inline-size: 0;
    min-block-size: var(--file-height);
    margin-inline-start: 5px;
    padding: 0 8px;
    border: 1px solid var(--focus-ring);
    border-radius: 6px;
    background: var(--paper);
    font-size: var(--fs-13);
  }

  /* Search results: a flat, scannable list grouped by where the match is. */
  .result-count { padding: 2px 14px 6px; color: var(--quiet); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .result-group { padding: 8px 14px 4px; color: var(--quiet); font-size: var(--fs-12); font-weight: 500; }
  .folder-badge {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    min-inline-size: 0;
    max-inline-size: 100%;
    padding: 0 5px;
    border-radius: 5px;
    background: var(--hover);
    color: var(--muted);
    font-size: 11px;
    font-weight: 500;
    line-height: 18px;
  }
  .folder-badge :global(svg) { flex: none; }
  .folder-badge bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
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
