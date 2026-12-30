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

  const BROWSER_NODE_LINE = /^[-*]\s+\[[^\]]+\]\s+(.*)$/
  const BROWSER_ACTIVE_MARKER = '*(active)*'

  function isMarkdownLink(input: string): boolean {
    if (!input.startsWith('[')) return false
    let i = 1
    let closed = false
    while (i < input.length) {
      if (input[i] === '\\' && i + 1 < input.length) { i += 2; continue }
      if (input[i] === ']') { closed = true; i++; break }
      i++
    }
    if (!closed || i >= input.length || input[i] !== '(') return false
    i++
    if (i < input.length && input[i] === '<') {
      i++
      let angleClosed = false
      while (i < input.length) {
        if (input[i] === '\\' && i + 1 < input.length) { i += 2; continue }
        if (input[i] === '>') { angleClosed = true; i++; break }
        i++
      }
      return angleClosed && i < input.length && input[i] === ')' && input.slice(i + 1).trim() === ''
    }
    let depth = 1
    while (i < input.length) {
      if (input[i] === '\\' && i + 1 < input.length) { i += 2; continue }
      if (input[i] === '(') depth++
      else if (input[i] === ')') {
        depth--
        if (depth === 0) { i++; break }
      }
      i++
    }
    return depth === 0 && input.slice(i).trim() === ''
  }

  /** Lightweight browser trail node counter matching parseBrowserDocument(body).nodes.length without importing trail.ts. */
  export function countBrowserTrailNodes(body: string): number {
    if (!body) return 0
    let inTrail = false
    let count = 0
    let start = 0
    while (start <= body.length) {
      let end = body.indexOf('\n', start)
      if (end < 0) end = body.length
      const line = body.slice(start, end).trim()
      start = end + 1
      if (!line) continue
      if (line.startsWith('## ')) {
        inTrail = line.slice(3).trim().toLowerCase() === 'trail'
        continue
      }
      if (!inTrail) continue
      const match = BROWSER_NODE_LINE.exec(line)
      if (!match) continue
      let rest = match[1].trim()
      if (rest.endsWith(BROWSER_ACTIVE_MARKER)) rest = rest.slice(0, -BROWSER_ACTIVE_MARKER.length).trim()
      if (isMarkdownLink(rest)) count++
    }
    return count
  }

  const browserPageCache = new Map<string, { version: number; length: number; count: number }>()
  function cachedBrowserPages(id: string, version: number, body: string): number {
    const hit = browserPageCache.get(id)
    if (hit && hit.version === version && hit.length === body.length) return hit.count
    const count = countBrowserTrailNodes(body)
    if (browserPageCache.size > 500) browserPageCache.clear()
    browserPageCache.set(id, { version, length: body.length, count })
    return count
  }
</script>

<script lang="ts">
  import { Button, FileInput, IconButton, Input, Select } from '../ui'
  import { t } from '../i18n.svelte'
  import { settings } from '../stores/settings.svelte'
  import { accentPalette } from '../accent'
  import { ArrowLeftRight, Archive, ArchiveRestore, ChevronDown, ChevronRight, Pin, PinOff, ArrowDown, ArrowUp, Check, CircleAlert, Copy, Ellipsis, ExternalLink, File, FileArchive, FileMusic, Film, Folder as FolderIcon, Image, SlidersHorizontal, FileCode, FileDown, FilePlus, FileText, FileOutput, FileUp,
    FolderInput, FolderMinus, FolderOpen, FolderPlus, Globe, Hash, LayoutTemplate, MessageSquare, Files, Pencil, Plus, Presentation, RefreshCw, Search, Sheet, Table, Trash2, VectorSquare, PenTool, X } from '@lucide/svelte'
  import { Events } from '../core/runtime'
  import { errorMessage } from '../api/errors'
  import { browserFeature } from '../browser/feature.svelte'
  import { documentFormats } from '../export/formats'
  import { exportDocumentUnified } from '../export/pipeline'
  import { browserStore } from '../stores/browser.svelte'
  import { presence } from '../stores/presence.svelte'
  import { projects, projectBadge, projectFiles, loadFocus, saveFocus } from './projectFocus'
  import { BROWSER_WORKSPACE_MODE, type WorkspaceMode } from '../modeOpen'
  import { kindInMode, modeForKind, workspaceMode } from '../stores/mode.svelte'
  import { isBrowserKind, kindBadge, kindName, newItemLabels, liveFileCounts, projectSummary } from '../modeOpen'
  import { createItem, type ItemType, type PresentationCreateOptions } from '../api/createItem'
  import { lazy } from '../lazy.svelte'
  import type { DeckStarterChoice } from './StarterDeckPopover.svelte'
  import { DocumentKind, ExportFormat, deleteVaultAsset, library, listAllFolderFiles, listFolderAssets, openVaultFile, record, revealVaultFile, workspace, type Document, type Folder, type FolderCard, type FolderEntry, type ProjectCounts, type VaultAsset, type VaultAssetKind } from '../api/workspace'
  import {
    assetExtBadge,
    externalFolderEntries,
    filterAssets,
    formatAssetSize,
    getFolderViewMode,
    loadFolderViewModes,
    nextFolderViewMode,
    saveFolderViewModes,
    setFolderViewMode,
    type FolderViewMode,
  } from './folderViewMode'
  import { hooks, pluginDocument } from '../plugins/core.svelte'
  import { plugins, type ContextMenuEntry, type ExportFormatEntry, type DocumentKindInfo, type ImporterEntry } from '../plugins/runtime.svelte'
  import { fileEditors, type FileEditorEntry, type PluginVaultFile } from '../plugins/fileEditors.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { contextMenu, type MenuAction, type MenuEntry } from '../stores/contextMenu.svelte'
  import { onChatChanged } from '../api/chat'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { sidebarChecks } from '../remoteSidebar'
  import { tick, untrack, onDestroy, onMount } from 'svelte'
  import { matchesShortcut, modKey, type MenuItem } from './ContextMenu.svelte'
  import { deleteAnchor, type DeleteAnchor } from './deleteAnchor'
  import Modal from './Modal.svelte'
  import Popover from './Popover.svelte'
  import AIIndicator from '../ai/AIIndicator.svelte'
  import FileReview from './FileReview.svelte'
  import { exportCustom } from '../api/exports'
  import { exportJSONCanvasFile } from '../canvas/api'
  import { canvasStatus } from '../canvas/canvasStatus.svelte'
  import FileSaveStatus from './FileSaveStatus.svelte'
  import FileListPane from './FileListPane.svelte'
  import SidebarUsage from './SidebarUsage.svelte'
  import type { ImportSource } from '../../../bindings/edzet/internal/app'
  import { fileViewOptions, loadFileView, saveFileView } from './fileView'
  import { itemCurrent } from '../studioView'
  import { sendToCanvas, type SendToCanvasItem } from '../canvas/sendToCanvas.svelte'

  let { onreview, onmode, onimport, ontemplates, onexported, onexportcanvas, onselectitem, onselectbrowser, oncreatebrowser, viewActive = false }: {
    onreview: () => void
    onmode: (mode: WorkspaceMode) => void
    onimport: () => void
    /** Open the document templates dialog for the active project. */
    ontemplates?: () => void
    /** A row was picked, the open item's own row included: the studio view steps aside for it. */
    onselectitem?: () => void
    /** A `kind: 'browser'` file was clicked while the Browser plugin is enabled. */
    onselectbrowser?: (id: string) => void | Promise<void>
    /** Create a new `kind: 'browser'` workspace file in `folderId` and open it in Browser space. */
    oncreatebrowser?: (folderId: string | null) => void | Promise<void>
    /** A studio view fills the canvas: no row is the current one. */
    viewActive?: boolean
    onexported?: (file: { path: string; filename: string }) => void
    /** Triggered when exporting the currently open canvas board so its export modal can open. */
    onexportcanvas?: (id: string) => void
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
  let ownsMenu = false
  function closeTreeMenu() {
    if (!ownsMenu && !menuTarget) return
    ownsMenu = false
    menuTarget = null
    contextMenu.close(false)
  }
  const needle = $derived(query.trim().toLocaleLowerCase())
  const matches = (text: string) => !needle || text.toLocaleLowerCase().includes(needle)
  // Content matches come from SearchDocuments; titles still match locally.
  let contentHits = $state.raw<Map<string, { snippet: string; objectId?: string }>>(new Map())
  let searchRequest = 0
  const titleOf = (item: Document) => item.title || t('untitled')
  const folderNames = $derived(new Map(studio.folders.map(folder => [folder.id, folder.name])))
  const folderName = (id: string | null) => id ? folderNames.get(id) ?? '' : ''
  const focus = $state(loadFocus())
  let now = $state(Date.now())
  let settled = $state(false)
  let managingFolders = $state(false)
  const path = $derived(studio.folder?.path ?? '')
  const groups = $derived(projects(studio.cards, focus, now))
  const visible = $derived(settled ? groups.settled.filter(card => matches(nameOf(card))) : groups.active)
  let folderModes = $state<Record<string, FolderViewMode>>(loadFolderViewModes())
  const activeFolderMode = $derived<FolderViewMode>(getFolderViewMode(folderModes, path))
  const split = $derived((!needle || activeFolderMode === 'assets') && !settled && !!visible[0]?.active)
  const pins = $derived(new Set(focus[path]?.files ?? []))
  const workingProjects = $derived(presence.workingProjects())
  const running = $derived(presence.workingFiles(studio.projectId))
  const files = $derived(projectFiles(studio.documents, pins, running))
  const tabs = $derived(workspaceMode.tabs.filter(tab => tab.id !== BROWSER_WORKSPACE_MODE))
  let review = $state.raw<{ file: Document; checks: boolean }>()
  // Reuse checks the user already ran, only for the same saved revision.
  let checked = $state<Record<string, { version: number; count: number }>>({})

  let folderAssets = $state.raw<VaultAsset[]>([])
  let folderEntries = $state.raw<FolderEntry[]>([])
  let assetsRevision = $state(0)
  let assetsRequest = 0
  let allFilesRequest = 0
  let deleteAssetTarget = $state.raw<VaultAsset>()
  let deletingAsset = $state(false)

  const icons = { doc: FileText, ppt: Presentation, sheet: Sheet, web: Globe, canvas: VectorSquare, design: PenTool }
  const assetIcons: Record<VaultAssetKind, typeof File> = {
    image: Image,
    pdf: FileText,
    audio: FileMusic,
    video: Film,
    archive: FileArchive,
    data: Table,
    file: File,
  }
  const assetIconFor = (kind: string) => assetIcons[(kind as VaultAssetKind) in assetIcons ? (kind as VaultAssetKind) : 'file']

  async function refreshFolderAssets(expectedPath = path) {
    if (!expectedPath) {
      folderAssets = []
      return
    }
    const req = ++assetsRequest
    try {
      const items = await listFolderAssets()
      if (req === assetsRequest && path === expectedPath) folderAssets = items ?? []
    } catch {
      if (req === assetsRequest && path === expectedPath) folderAssets = []
    }
  }

  async function refreshFolderAllFiles(expectedPath = path) {
    if (!expectedPath) {
      folderEntries = []
      return
    }
    const req = ++allFilesRequest
    try {
      const items = await listAllFolderFiles()
      if (req === allFilesRequest && path === expectedPath) folderEntries = items ?? []
    } catch {
      if (req === allFilesRequest && path === expectedPath) folderEntries = []
    }
  }

  function selectFolderMode(folderPath: string, nextMode: FolderViewMode) {
    if (!folderPath) return
    closeTreeMenu()
    folderModes = setFolderViewMode(folderModes, folderPath, nextMode)
    saveFolderViewModes(folderModes)
    if (nextMode === 'assets') void refreshFolderAssets(folderPath)
    else if (nextMode === 'all') void refreshFolderAllFiles(folderPath)
  }

  function onFolderTabKeydown(event: KeyboardEvent, folderPath: string, currentMode: FolderViewMode) {
    let nextMode: FolderViewMode | null = null
    if (event.key === 'ArrowRight') nextMode = nextFolderViewMode(currentMode, 1)
    else if (event.key === 'ArrowLeft') nextMode = nextFolderViewMode(currentMode, -1)
    else if (event.key === 'Home') nextMode = 'edzet'
    else if (event.key === 'End') nextMode = 'all'
    if (!nextMode) return
    event.preventDefault()
    selectFolderMode(folderPath, nextMode)
    const tablist = (event.currentTarget as HTMLElement | null)?.closest('[role="tablist"]')
    const targetMode = nextMode
    void tick().then(() => {
      tablist?.querySelector<HTMLElement>(`[role="tab"][data-mode="${targetMode}"]`)?.focus()
    })
  }

  async function runVaultFileAction(fn: () => Promise<void>) {
    error = ''
    try {
      await fn()
    } catch (cause) {
      error = errorMessage(cause)
    }
  }

  async function copyText(text: string) {
    try {
      await navigator.clipboard?.writeText(text)
    } catch {
      /* Clipboard may be unavailable in restricted contexts. */
    }
  }

  async function confirmDeleteAsset() {
    const asset = deleteAssetTarget
    if (!asset || deletingAsset) return
    deletingAsset = true
    error = ''
    try {
      await deleteVaultAsset(asset.path)
      deleteAssetTarget = undefined
      await refreshFolderAssets(path)
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      deletingAsset = false
    }
  }

  const summaryTypes = [
    ['files', Files, 'file'], ['documents', FileText, 'document'], ['presentations', Presentation, 'presentation'],
    ['spreadsheets', Sheet, 'spreadsheet'], ['canvases', VectorSquare, 'canvas'], ['designs', PenTool, 'design'], ['browsers', Globe, 'browser'], ['chats', MessageSquare, 'chat'],
  ] as const
  const liveCounts = $derived(liveFileCounts(studio.documents))
  let counts = $state.raw<Record<string, ProjectCounts | undefined>>({})
  let chatRevision = $state(0)
  // Inactive cards already have a file total from the directory listing.
  const summaryId = $derived(settled ? undefined : groups.active.find(card => card.active && !card.missing)?.projectId)

  $effect(() => {
    if (!view.summary || !summaryId) return
    void studio.cards
    void chatRevision
    const request = workspace.ProjectCounts([summaryId])
    let current = true
    void request.then(rows => { if (current) counts = rows ?? {} })
      .catch(() => { if (current) counts = {} })
    return () => { current = false }
  })

  onDestroy(closeTreeMenu)
  onMount(() => sidebarChecks(() => checked))
  onMount(() => {
    const stop = onChatChanged(event => {
      if (event.relation === 'chat' && ['created', 'deleted', 'updated'].includes(event.operation)) chatRevision++
    })
    let stopBrowser: (() => void) | undefined
    try {
      stopBrowser = Events.On('browser:changed', event => {
        if (event?.data?.operation === 'download_completed') assetsRevision++
      })
    } catch { /* Event runtime may be unavailable in isolated component tests. */ }
    const timer = setInterval(() => { now = Date.now() }, 300000)
    return () => { stop(); stopBrowser?.(); clearInterval(timer) }
  })

  $effect(() => {
    const currentPath = path
    void studio.mediaRevision
    void assetsRevision
    if (!currentPath) {
      folderAssets = []
      return
    }
    void untrack(() => refreshFolderAssets(currentPath))
  })

  $effect(() => {
    const currentPath = path
    void studio.documents
    void studio.mediaRevision
    void assetsRevision
    if (!currentPath) {
      folderEntries = []
      return
    }
    void untrack(() => refreshFolderAllFiles(currentPath))
  })

  function update(project: string, patch: Partial<typeof focus[string]>) {
    focus[project] = { ...(focus[project] ?? { pinned: false, files: [], last: 0 }), ...patch }
    saveFocus(focus)
  }

  $effect(() => {
    const current = path
    untrack(() => {
      closeTreeMenu()
      queuedSelectId = ''
      queuedFolderPath = ''
      folderAssets = []
      folderEntries = []
      deleteAssetTarget = undefined
      if (current) update(current, { last: Date.now() })
      managingFolders = settled = false
      query = ''
      void tick().then(() => treeRoot?.scrollTo(0, 0))
    })
  })

  function toggleSettled() {
    closeTreeMenu()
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
    return [...contentHits].flatMap(([id, hit]) => {
      const item = byId.get(id)
      return item && !matches(titleOf(item)) ? [{ item, snippet: excerpt(hit.snippet, needle), objectId: hit.objectId }] : []
    })
  })
  const sources = $derived(studio.importSources.filter(item => !needle || matches(item.name)))
  const customFiles = $derived(fileEditors.files.filter(file => matches(file.name)))
  const writableFormats = $derived(fileEditors.entries.filter(entry => entry.writable))
  const filteredAssets = $derived(filterAssets(folderAssets, query))
  const knownFolderPaths = $derived.by(() => {
    const set = new Set<string>()
    for (const file of fileEditors.files) set.add(file.path.toLocaleLowerCase())
    for (const source of studio.importSources) {
      const rel = source.folder ? source.folder + '/' + source.name : source.name
      set.add(rel.toLocaleLowerCase())
    }
    return set
  })
  const externalFiles = $derived(externalFolderEntries(folderEntries, knownFolderPaths, ''))
  const filteredExternalFiles = $derived(externalFolderEntries(folderEntries, knownFolderPaths, query))
  const edzetFileCount = $derived(studio.documents.length + fileEditors.files.length + studio.importSources.length)
  const allFileCount = $derived(edzetFileCount + externalFiles.length)
  const resultCount = $derived(
    activeFolderMode === 'assets'
      ? filteredAssets.length
      : titleResults.length + textResults.length + sources.length + customFiles.length
        + (activeFolderMode === 'all' ? filteredExternalFiles.length : 0),
  )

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
        if (request === searchRequest) {
          contentHits = new Map(
            (found ?? [])
              .filter(hit => hit.bodyMatch)
              .map(hit => [hit.id, { snippet: hit.snippet, objectId: hit.layerId ?? hit.objectId }]),
          )
        }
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
    : workspaceMode.core === 'spreadsheets' ? 'spreadsheet'
    : workspaceMode.core === 'designs' ? 'design' : workspaceMode.core === 'canvases' ? 'canvas' : 'document')
  // Document subtypes that plugins add. Each is still a Markdown document: it lists as `doc` and opens in Docs.
  const subtypes = $derived(plugins.documentKindList)
  const subtypeById = $derived(new Map(subtypes.map(info => [info.spec.id, info])))
  const kindTitle = (document: Document) => {
    const subtype = kindBadge(document.kind) === 'doc' ? subtypeById.get(document.kind) : undefined
    return subtype ? kindName(document.kind) + ' (' + subtype.spec.label + ')' : kindName(document.kind)
  }
  const badgeCache = new Map<string, ReturnType<typeof projectBadge>>()
  const cachedProjectBadge = (cardPath: string, name: string) => {
    const key = cardPath + '\0' + name
    let badge = badgeCache.get(key)
    if (!badge) {
      if (badgeCache.size > 200) badgeCache.clear()
      badge = projectBadge(cardPath, name)
      badgeCache.set(key, badge)
    }
    return badge
  }
  const inkCache = new Map<string, string>()
  const cachedAccentInk = (color: string) => {
    let ink = inkCache.get(color)
    if (!ink) {
      if (inkCache.size > 64) inkCache.clear()
      ink = accentPalette(color).ink
      inkCache.set(color, ink)
    }
    return ink
  }
  const starterDeckPopover = lazy(() => import('./StarterDeckPopover.svelte'))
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
  let starterLoadError = $state('')
  function loadStarterDeckPopover() {
    starterLoadError = ''
    void starterDeckPopover.load().catch(cause => {
      starterLoadError = errorMessage(cause)
      error = starterLoadError
    })
  }
  $effect(() => {
    if (starterCardId) loadStarterDeckPopover()
  })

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
        const { createFromStarter } = await import('../api/presentations')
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

  let fileRename = $state.raw<PluginVaultFile>()
  let fileDialog = $state.raw<{ file: PluginVaultFile; action: 'Move' | 'Delete' }>()
  const parentPath = (file: PluginVaultFile) => file.path.slice(0, -file.name.length)
  // A folder containing only plugin files has no Markdown index entry.
  const fileFolders = $derived([...new Set([
    ...studio.folders.map(folder => folder.name),
    ...fileEditors.files.map(file => parentPath(file).slice(0, -1)).filter(Boolean),
  ])].filter(name => !name.startsWith('.') && name.toLowerCase() !== 'assets'))
  const stem = (file: PluginVaultFile) => file.name.slice(0, -file.extension.length)

  async function pickFile(file: PluginVaultFile) {
    onselectitem?.()
    managingFolders = false
    await studio.selectPluginFile(file)
  }

  async function renameFile(file: PluginVaultFile) {
    fileRename = file
    await tick()
    renameInput?.focus()
    renameInput?.select()
  }

  async function createFile(entry: FileEditorEntry, folder = '') {
    const extension = entry.spec.defaultExtension ?? entry.spec.extensions[0]
    const parent = folder ? folder + '/' : ''
    query = ''
    let created: PluginVaultFile | undefined
    await run(async () => {
      const names = fileEditors.files.filter(file => parentPath(file) === parent && file.extension.toLowerCase() === extension).map(stem)
      const file = await entry.create(parent + uniqueName(t('untitled'), names) + extension)
      await fileEditors.refresh()
      await pickFile(file)
      created = file
    })
    if (created) await renameFile(created)
  }

  async function changeFile(file: PluginVaultFile, to?: string) {
    await run(async () => {
      const entry = fileEditors.find(file)
      if (!entry?.writable) throw new Error('Enable the file editor to change this file.')
      const current = fileEditors.active?.file.path === file.path && fileEditors.active.project === studio.projectId ? fileEditors.active : null
      const source = current?.file ?? file
      if (to) {
        const moved = await entry.move(source, to)
        if (current && fileEditors.active === current && !current.dirty) fileEditors.select(moved)
      } else {
        await entry.remove(source)
        if (current && fileEditors.active === current && !current.dirty) fileEditors.close()
      }
      fileDialog = undefined
      await fileEditors.refresh()
    })
  }

  const fileStem = (name: string, ext: string) => (ext && name.toLowerCase().endsWith(ext.toLowerCase()) && name.length > ext.length)
    ? name.slice(0, -ext.length) : name

  function assetMenu(event: MouseEvent, asset: VaultAsset) {
    error = ''
    openMenu(event, 'asset:' + asset.path, [
      { label: 'Open with default app', icon: ExternalLink, run: () => runVaultFileAction(() => openVaultFile(asset.path)) },
      { label: 'Reveal in Finder', icon: FolderOpen, run: () => runVaultFileAction(() => revealVaultFile(asset.path)) },
      { label: 'Copy path', icon: Copy, run: () => copyText(asset.path) },
      'divider',
      { label: t('delete'), icon: Trash2, danger: true, run: () => { error = ''; deleteAssetTarget = asset } },
    ])
  }

  function externalFileMenu(event: MouseEvent, entry: FolderEntry) {
    error = ''
    openMenu(event, 'ext:' + entry.path, [
      { label: 'Reveal in Finder', icon: FolderOpen, run: () => runVaultFileAction(() => revealVaultFile(entry.path)) },
      { label: 'Open with default app', icon: ExternalLink, run: () => runVaultFileAction(() => openVaultFile(entry.path)) },
      { label: 'Copy name', icon: Copy, run: () => copyText(entry.name) },
    ])
  }

  function fileMenu(event: MouseEvent, file: PluginVaultFile) {
    error = ''
    const disabled = busy || studio.switching || !fileEditors.find(file)?.writable
    openMenu(event, file.path, [
      { label: 'Open', icon: FolderOpen, run: () => pickFile(file) },
      { label: t('rename'), icon: Pencil, disabled, run: () => renameFile(file) },
      { label: 'Move to…', icon: FolderInput, disabled, run: () => {
        destination = parentPath(file)
        fileDialog = { file, action: 'Move' }
      } },
      'divider',
      { label: t('delete'), icon: Trash2, danger: true, disabled, run: () => { fileDialog = { file, action: 'Delete' } } },
    ])
  }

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
    if (fileRename) {
      const file = fileRename
      fileRename = undefined
      const name = value.trim()
      if (!cancel && name && name !== stem(file)) {
        if (/[\\/:]/.test(name)) error = 'Use a file name without path separators.'
        else void changeFile(file, parentPath(file) + name + file.extension)
      }
      return
    }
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
      } else if (item.row.id === browserStore.activeFile?.id) {
        await browserStore.flushActiveFileSave()
        const browserError = browserStore.fileErrors[item.row.id]
        if (browserError) {
          error = browserError
          return false
        }
        const latest = await writing.GetDocument(item.row.id)
        const updated = await writing.UpdateDocument({ ...latest, title: label }, latest.version)
        browserStore.syncActiveFileMeta(updated)
      } else await writing.UpdateDocument({ ...item.row, title: label }, item.row.version)
    })
  }

  const activeDocumentId = $derived(
    browserFeature.workspaceTabOpen ? browserStore.activeFile?.id : editor.draft?.document.id,
  )

  const activeFile = $derived(studio.documents.find(item => item.id === activeDocumentId))
  let importing = $state('')

  async function importSource(source: ImportSource) {
    if (importing || studio.switching || busy || !studio.projectId) return
    importing = source.key
    error = ''
    try {
      const id = await studio.importProjectFile(source)
      if (id) {
        query = ''
        await select(id)
      }
    } catch (cause) {
      error = source.name + ' · ' + errorMessage(cause)
    } finally {
      importing = ''
    }
  }

  const currentFiles = $derived(files.remaining.filter(item => item.id === activeDocumentId))
  const focused = $derived(view.focus && !renaming && (currentFiles.length + files.pinned.length + files.working.length > 0))

  let queuedSelectId = $state('')
  let queuedFolderPath = $state('')

  function requestSelect(id: string) {
    if (studio.switching) {
      queuedSelectId = id
      queuedFolderPath = ''
      onselectitem?.()
      return
    }
    queuedSelectId = ''
    queuedFolderPath = ''
    void select(id)
  }

  $effect(() => {
    if (studio.switching) return
    if (queuedFolderPath) {
      const nextPath = queuedFolderPath
      queuedFolderPath = ''
      untrack(() => {
        const card = studio.cards.find(item => item.path === nextPath && !item.missing)
        if (card) void switchTo(card)
      })
      return
    }
    if (queuedSelectId) {
      const nextId = queuedSelectId
      queuedSelectId = ''
      untrack(() => void select(nextId))
    }
  })

  async function select(id: string) {
    if (studio.switching) return
    onselectitem?.()
    managingFolders = false
    const listed = studio.documents.find(item => item.id === id)
    if (listed && isBrowserKind(listed.kind) && browserFeature.enabled && onselectbrowser) {
      await onselectbrowser(id)
      return
    }
    await studio.selectDocument(id)
    if (queuedSelectId || queuedFolderPath) return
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
    } else if (studio.documents.some(item => item.id === id)) {
      if (editor.conflict) onreview()
      else if (editor.error) error = editor.error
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
      } else if (item.row.id === browserStore.activeFile?.id) {
        await browserStore.flushActiveFileSave()
        const browserError = browserStore.fileErrors[item.row.id]
        if (browserError) {
          error = browserError
          return false
        }
        const latest = await writing.GetDocument(item.row.id)
        const moved = await moveDocument(latest)
        browserStore.syncActiveFileMeta(moved)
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
      if (!document || !running.has(document.id)) askDelete(row, deleteAnchor(event, current))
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
    const opened = contextMenu.open(event, entries as MenuEntry[], () => {
      ownsMenu = false
      if (menuTarget === id) menuTarget = null
    }, () => browserStore.viewportMounted ? browserStore.lastBounds : null)
    if (opened) {
      ownsMenu = true
      menuTarget = id
    }
  }

  async function exportOffice(file: Document) {
    error = ''
    try {
      if (editor.draft?.document.id === file.id && !await editor.flush()) {
        error = editor.error || t('resolveBeforeExport')
        return
      }
      const result = file.kind === 'presentation'
        ? await (await import('../api/presentations')).exportPPTX(file.id)
        : await (await import('../spreadsheets/api')).exportSpreadsheet(file.id, 'xlsx', '').then(book => exportCustom(book.filename, book.dataBase64))
      if (!result.cancelled && result.path) onexported?.({ path: result.path, filename: result.filename })
    } catch (cause) {
      error = errorMessage(cause)
    }
  }

  async function exportCanvas(file: Document) {
    error = ''
    try {
      if (editor.draft?.document.id === file.id) {
        if (!await editor.flush()) {
          error = editor.error || t('resolveBeforeExport')
          return
        }
        if (onexportcanvas) {
          onexportcanvas(file.id)
          return
        }
      }
      const result = await exportJSONCanvasFile(file.id, true)
      if (!result.cancelled && result.path) onexported?.({ path: result.path, filename: result.filename })
    } catch (cause) {
      error = errorMessage(cause)
    }
  }

  function exportOptions(document: Document): MenuItem[] {
    const badge = kindBadge(document.kind)
    if (badge === 'sheet') return [{ label: 'Excel', icon: Sheet, run: () => exportOffice(document) }]
    if (badge === 'canvas') return [{ label: 'Export JSON Canvas (.canvas)', icon: VectorSquare, run: () => exportCanvas(document) }]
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
    const browser = isBrowserKind(document.kind)
    const canvas = document.kind === 'canvas'
    const actions: MenuItem[] = browser || canvas || document.kind === 'design' ? [] : [
      { label: 'Save as template', icon: LayoutTemplate, disabled: busy, run: () => askTemplate(document) },
    ]
    if (['doc', 'ppt'].includes(kindBadge(document.kind))) {
      actions.push({ label: kindBadge(document.kind) === 'ppt' ? 'Design checks' : 'Document checks', icon: CircleAlert,
        run: () => { review = { file: document, checks: true } } })
    }
    if (!browser && document.kind !== 'design') actions.push({ label: t('export'), icon: FileDown, run: () => {}, submenu: exportOptions(document) })
    if (!canvas) {
      const cardKind = document.kind === 'design' ? 'design' :
        document.kind === 'presentation'
          ? 'presentation'
          : document.kind === 'spreadsheet'
            ? 'spreadsheet'
            : browser
              ? 'browser'
              : 'document'
      actions.unshift({
        label: 'Add to Canvas…',
        icon: VectorSquare,
        disabled: busy,
        run: () => sendToCanvas.open([{
          cardKind,
          docId: document.id,
          title: titleOf(document),
          target: cardKind === 'presentation'
            ? { mode: 'cover' }
            : cardKind === 'document'
              ? { mode: 'start' }
              : cardKind === 'browser'
                ? { browserDocId: document.id }
                : undefined,
        }]),
      })
    }
    openMenu(event, document.id, [
      { label: pins.has(document.id) ? 'Unpin file' : 'Pin file', icon: pins.has(document.id) ? PinOff : Pin, run: () => pinFile(document.id) },
      { label: t('rename'), icon: Pencil, shortcut: 'F2', disabled: busy, run: () => beginRename(item) },
      { label: 'Duplicate', icon: Copy, shortcut: modKey('D'), disabled: busy, run: () => duplicate(document) },
      { label: 'Move to…', icon: FolderInput, disabled: busy, run: () => open('manage', item, document.folderId ?? '') },
      'divider',
      ...actions,
      { label: 'Linked chats', icon: MessageSquare, run: () => { review = { file: document, checks: false } } },
      ...pluginMenu('document', { document }),
      'divider',
      { label: t('delete'), icon: Trash2, shortcut: '⌫', danger: true, disabled: busy || running.has(document.id), run: anchor => askDelete(item, anchor) },
    ])
  }

  function folderMenu(event: MouseEvent, folder: Folder) {
    const item: Target = { type: 'folder', row: folder }
    const folderDocs = studio.documents.filter(d => d.folderId === folder.id && d.kind !== 'canvas')
    openMenu(event, folder.id, [
      { label: newLabel, icon: FilePlus, disabled: busy, run: () => createInTree(modeItem, folder.id) },
      ...subtypeRows(folder.id),
      ...writableFormats.map(entry => ({ label: 'New ' + entry.spec.label, disabled: busy,
        icon: resolvePluginIcon(entry.spec.icon, 'File') as MenuAction['icon'], run: () => createFile(entry, folder.name) })),
      ...(folderDocs.length > 0 ? [{
        label: 'Add folder to Canvas…',
        icon: VectorSquare,
        disabled: busy,
        run: () => {
          const items: SendToCanvasItem[] = folderDocs.map(d => {
            const cardKind = d.kind === 'design' ? 'design' :
              d.kind === 'presentation'
                ? 'presentation'
                : d.kind === 'spreadsheet'
                  ? 'spreadsheet'
                  : isBrowserKind(d.kind)
                    ? 'browser'
                    : 'document'
            return {
              cardKind,
              docId: d.id,
              title: titleOf(d),
              target: cardKind === 'presentation'
                ? { mode: 'cover' }
                : cardKind === 'document'
                  ? { mode: 'start' }
                  : cardKind === 'browser'
                    ? { browserDocId: d.id }
                    : undefined,
            }
          })
          sendToCanvas.open(items, { frameTitle: folder.name })
        },
      }] : []),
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
    const opened = contextMenu.open(event, [
      { label: newLabel, icon: FilePlus, disabled: !ready, run: () => createInTree(modeItem) },
      ...subtypeRows(null, ready),
      { label: t('newFolder'), icon: FolderPlus, disabled: !ready, run: () => createInTree('folder') },
      { label: t('importDocument') + '…', icon: FileUp, disabled: !ready, run: onimport },
      ...importerRows(),
      'divider',
      { label: t('refreshFolder'), icon: RefreshCw, disabled: !studio.folder || studio.switching, run: () => studio.refreshFolder() },
      { label: t('addFolder') + '…', icon: FolderOpen, disabled: studio.switching, run: () => studio.openFolder() },
    ] satisfies MenuEntry[], () => { ownsMenu = false })
    if (opened) ownsMenu = true
  }

  const nameOf = (card: FolderCard) => card.name || card.path
  /** The active card counts the live tree; the others report their last directory listing. */
  const countOf = (card: FolderCard) => card.active ? studio.documents.length + fileEditors.files.length : card.documents
  const countLabel = (count: number) => count === 1 ? '1 file' : count + ' files'

  function switchTo(card: FolderCard) {
    if (card.active || card.missing) return
    if (studio.switching) {
      queuedFolderPath = card.path
      queuedSelectId = ''
      return
    }
    queuedFolderPath = ''
    queuedSelectId = ''
    query = ''
    void studio.openFolder(card.path).then(() => {
      if (studio.folder?.path !== card.path && editor.conflict) onreview()
    })
  }

  /** Only create after the chosen project opened successfully. */
  async function inCard(card: FolderCard, action: () => unknown) {
    if (studio.switching || card.missing || busy) return
    if (card.path !== path) await studio.openFolder(card.path)
    if (studio.switching || card.path !== path || !studio.project) return
    await tick()
    if (studio.switching || card.path !== path) return
    await action()
  }

  async function showFolders() {
    managingFolders = true
    await tick()
    treeRoot?.querySelector<HTMLElement>('[data-folder]')?.focus()
  }

  function cardMenu(event: MouseEvent, card: FolderCard) {
    const pinned = focus[card.path]?.pinned
    const pin: MenuEntry = { label: pinned ? 'Unpin project' : 'Pin project', icon: pinned ? PinOff : Pin,
      disabled: card.missing, run: () => update(card.path, { pinned: !pinned, last: Date.now() }) }
    const archive: MenuEntry = settled
      ? { label: 'Restore project', icon: ArchiveRestore, run: () => update(card.path, { last: Date.now() }) }
      : { label: 'Settle project', icon: Archive, run: () => update(card.path, { last: 0, pinned: false }) }
    const removal: MenuEntry = { label: t('removeFromSidebar'), icon: FolderMinus, disabled: studio.switching,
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
      { label: 'Manage folders', icon: FolderOpen, disabled: !ready || !studio.folders.length, run: showFolders },
      { label: t('refreshFolder'), icon: RefreshCw, disabled: studio.switching, run: () => studio.refreshFolder() },
      'divider',
      pin,
      removal,
    ])
  }

</script>

{#snippet inlineRename(value: string)}
  <Input class="ft-rename" bind:ref={renameInput} {value} dir="auto" aria-label={renameLabel}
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
  <Button variant="plain" class="ft-action" disabled={busy} title="More actions" aria-label={'More actions · ' + label}
    aria-haspopup="menu" {onclick}><Ellipsis size={15} strokeWidth={1.75} /></Button>
{/snippet}

{#snippet badges(list: { key: string; text?: string; icon?: string; title?: string }[])}
  {#each list as badge (badge.key)}
    {@const Icon = badge.icon ? resolvePluginIcon(badge.icon) : null}
    <span class="plugin-badge" title={badge.title || badge.text}>
      {#if Icon}<Icon size={11} strokeWidth={1.75} aria-hidden="true" />{/if}{#if badge.text}<span dir="auto">{badge.text}</span>{/if}
    </span>
  {/each}
{/snippet}

{#snippet fileCard(document: Document, search = false, snippet?: string, focusObjectId?: string)}
  {@const title = titleOf(document)}
  {@const folder = folderName(document.folderId)}
  {@const active = itemCurrent(viewActive, activeDocumentId, document.id)}
  {@const working = running.get(document.id)}
  {@const badge = kindBadge(document.kind)}
  {@const kindLabel = kindTitle(document)}
  {@const Icon = icons[badge]}
  {@const pages = badge !== 'web' ? null : browserStore.activeFile?.id === document.id
    ? browserStore.activeFile.nodes.length : cachedBrowserPages(document.id, document.version, document.body ?? '')}
  <li class="ft-row file-card" class:result={search} class:live={!!working} class:current={active}
    class:menu-open={menuTarget === document.id} data-import-folder={document.folderId}
    oncontextmenu={event => documentMenu(event, document)}>
    {#if renaming?.row.id === document.id}
      {@render inlineRename(document.title)}
    {:else}
      <Button variant="plain" class="ft-item" data-document={document.id} draggable="true"
        ondragstart={event => {
          if (!event.dataTransfer) return
          event.dataTransfer.setData('application/x-edzet-document', JSON.stringify({ id: document.id, kind: document.kind, title }))
          event.dataTransfer.effectAllowed = 'link'
          event.stopPropagation()
        }}
        title={(folder ? folder + ' / ' + title : title) + ' · ' + kindLabel}
        aria-current={active ? 'page' : undefined} onclick={() => {
          if (focusObjectId && document.kind === 'design') presence.revealItem(document.projectId, document.id, { layerId: focusObjectId })
          if (focusObjectId && document.kind === 'canvas') {
            canvasStatus.requestFocusObject(document.id, focusObjectId)
          }
          requestSelect(document.id)
        }}
        ondblclick={() => void beginRename({ type: 'document', row: document })}>
        <span class="type-icon" data-kind={badge} title={kindLabel}>
          <Icon size={15} strokeWidth={1.75} aria-hidden="true" />
          <span class="sr-only">{kindLabel}</span>
        </span>
        <bdi class="ft-label" dir="auto" lang={/\p{Script=Thaana}/u.test(title) ? 'dv' : undefined}>{#if search && !snippet}{@render marked(title)}{:else}{title}{/if}</bdi>
        {@render badges(documentBadges(document))}
        {#if pages !== null}
          <span class="tab-count" title={pages === 1 ? '1 tab' : pages + ' tabs'}>{pages}</span>
        {/if}
      </Button>
    {/if}
    {#if snippet}<span class="result-snippet" dir="auto">{@render marked(snippet)}</span>{/if}
    {#if working}
      <AIIndicator run={working} documentId={document.id} inner noun={kindName(document.kind).toLowerCase()} />
    {/if}
  </li>
{/snippet}

{#snippet customRows(onlyCurrent = false)}
  {#each customFiles as file (file.path)}
    {@const active = !viewActive && !workspaceMode.pluginTab && fileEditors.active?.file.path === file.path && fileEditors.active.project === studio.projectId}
    {@const entry = fileEditors.find(file)}
    {@const spec = entry?.spec ?? plugins.list.find(p => p.id === file.pluginId)?.fileFormats?.find(f => f.id === file.formatId)}
    {@const Icon = resolvePluginIcon(spec?.icon, 'File')}
    {#if !onlyCurrent || active || fileRename?.path === file.path}
      <li class="ft-row file-card" class:current={active} class:menu-open={menuTarget === file.path}
        oncontextmenu={event => fileMenu(event, file)}>
        {#if fileRename?.path === file.path}
          {@render inlineRename(stem(file))}
        {:else}
          <Button variant="plain" class="ft-item" title={file.path + ' · ' + (spec?.label ?? file.formatId) + ' · ' + file.pluginId}
            aria-current={active ? 'page' : undefined} onclick={() => void pickFile(file)}
            ondblclick={() => { if (entry?.writable) void renameFile(file) }}>
            <span class="type-icon"><Icon size={15} strokeWidth={1.75} aria-hidden="true" /></span>
            <bdi class="ft-label" dir="auto">{@render marked(stem(file))}</bdi>
            <span class="file-ext">{file.extension}</span>
          </Button>
        {/if}
      </li>
    {/if}
  {/each}
{/snippet}

{#snippet importRows()}
  {#each sources as source (source.key)}
    {@const dot = source.name.lastIndexOf('.')}
    {@const ext = dot > 0 ? source.name.slice(dot) : ''}
    {@const stem = dot > 0 ? source.name.slice(0, dot) : source.name}
    {@const spreadsheet = /^(xlsx?|ods|csv|tsv)$/i.test(ext.slice(1))}
    {@const SourceIcon = spreadsheet ? Sheet : /^\.(pptx?|odp)$/i.test(ext) ? Presentation : FileText}
    <li class="ft-row file-card source" title={(source.folder ? source.folder + ' / ' : '') + source.name}>
      {#if /^\.docx?$/i.test(ext)}
        <svg width="16" height="18" viewBox="0 0 16 18" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" aria-hidden="true">
          <path d="M2 1h8l4 4v12H2zM10 1v4h4M4.5 8l1.6 6L8 9l1.9 5 1.6-6" />
        </svg>
      {:else}
        <SourceIcon size={16} aria-hidden="true" />
      {/if}
      <span class="source-name"><bdi class="ft-label" dir="auto">{stem}</bdi>{#if ext}<span>{ext}</span>{/if}</span>
      <Button variant="plain" class="import-action" aria-label={'Import ' + source.name} disabled={busy || !!importing || studio.switching}
        onclick={() => void importSource(source)}>{importing === source.key ? 'Importing…' : 'Import'}</Button>
    </li>
  {/each}
{/snippet}

{#snippet assetRows()}
  {#if filteredAssets.length}
    <ul class="ft-branch" role="presentation">
      {#each filteredAssets as asset (asset.path)}
        {@const Icon = assetIconFor(asset.kind)}
        {@const extChip = assetExtBadge(asset.ext, asset.name)}
        {@const sizeLabel = formatAssetSize(asset.sizeBytes)}
        {@const displayName = fileStem(asset.name, asset.ext)}
        <li class="ft-row file-card asset-row" class:menu-open={menuTarget === 'asset:' + asset.path}
          oncontextmenu={event => assetMenu(event, asset)}>
          <Button variant="plain" class="ft-item"
            title={asset.path + ' · ' + extChip + ' · ' + sizeLabel}
            aria-haspopup="menu"
            onclick={event => assetMenu(event, asset)}
            ondblclick={() => void runVaultFileAction(() => openVaultFile(asset.path))}>
            <span class="type-icon asset-icon" data-asset-kind={asset.kind}>
              <Icon size={15} strokeWidth={1.75} aria-hidden="true" />
            </span>
            <bdi class="ft-label" dir="auto" lang={/\p{Script=Thaana}/u.test(displayName) ? 'dv' : undefined}>
              {#if needle}{@render marked(displayName)}{:else}{displayName}{/if}
            </bdi>
            <span class="asset-meta">
              <span class="ext-chip">{extChip}</span>
              <span class="asset-size">{sizeLabel}</span>
            </span>
          </Button>
        </li>
      {/each}
    </ul>
  {:else if needle}
    <p class="ft-empty">No matching assets</p>
  {:else}
    <div class="ft-empty-state">
      <p class="ft-empty">No assets yet</p>
      <p class="ft-empty-hint">Images and browser downloads appear here.</p>
    </div>
  {/if}
{/snippet}

{#snippet externalFileRows(items: FolderEntry[], search = false)}
  {#each items as entry (entry.path)}
    {@const Icon = assetIconFor(entry.kind)}
    {@const extChip = assetExtBadge(entry.ext, entry.name)}
    {@const displayName = fileStem(entry.name, entry.ext)}
    <li class="ft-row file-card external-row" class:menu-open={menuTarget === 'ext:' + entry.path}
      oncontextmenu={event => externalFileMenu(event, entry)}>
      <Button variant="plain" class="ft-item"
        title={(entry.dir ? entry.dir + ' / ' : '') + entry.name + ' · Not opened in Edzet — click or right-click to reveal or open externally'}
        aria-haspopup="menu"
        onclick={event => externalFileMenu(event, entry)}>
        <span class="type-icon external-icon">
          <Icon size={15} strokeWidth={1.65} aria-hidden="true" />
        </span>
        <bdi class="ft-label" dir="auto" lang={/\p{Script=Thaana}/u.test(displayName) ? 'dv' : undefined}>
          {#if search}{@render marked(displayName)}{:else}{displayName}{/if}
        </bdi>
        <span class="ext-chip">{extChip}</span>
      </Button>
    </li>
  {/each}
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
        <Button variant="plain" class="ft-action" aria-label="Close folders" onclick={() => { managingFolders = false }}><X size={14} /></Button>
      </li>
      {#each studio.folders as folder (folder.id)}
        <li data-import-folder={folder.id}>
          <div class="ft-row folder" class:menu-open={menuTarget === folder.id}
            oncontextmenu={event => folderMenu(event, folder)} role="presentation">
            {#if renaming?.row.id === folder.id}
              {@render inlineRename(folder.name)}
            {:else}
              <Button variant="plain" class="ft-item" data-folder={folder.id} title={folder.name} aria-haspopup="menu"
                onclick={event => folderMenu(event, folder)}
                ondblclick={() => void beginRename({ type: 'folder', row: folder })}>
                <FolderOpen size={14} strokeWidth={1.75} aria-hidden="true" />
                <bdi class="ft-label" dir="auto">{folder.name}</bdi>
                {@render badges(folderBadges(folder))}
              </Button>
              <span class="ft-actions">
                <Button variant="plain" class="ft-action" disabled={busy} title={t('documentInFolder')} aria-label={t('documentInFolder') + ' · ' + folder.name}
                  onclick={() => void createInTree(modeItem, folder.id)}><Plus size={15} strokeWidth={1.75} /></Button>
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
      {@render customRows(true)}
      <li><Button variant="plain" class="show-all" onclick={() => { view.focus = false; saveFileView(view) }}>
        <ChevronDown size={14} />Show all files
      </Button></li>
    {:else}
      {@render documents(files.remaining)}
      {@render customRows()}
      {@render importRows()}
    {/if}

  </ul>
{/snippet}

{#snippet cards(items: FolderCard[])}
  <ul class="cards" aria-label={t('files')}>
    {#each items as card (card.path)}
      {@const name = nameOf(card)}
      {@const color = card.active ? settings.appearance.activeProjectColor : settings.appearance.inactiveProjectColor}
      {@const switchLabel = card.active || card.missing ? '' : 'Switch to '}
      {@const count = countOf(card)}
      {@const workers = card.active ? 0 : workingProjects.get(card.projectId ?? '') ?? 0}
      {@const activity = workers ? ' · ' + workers + (workers === 1 ? ' agent working' : ' agents working') : ''}
      {@const summary = projectSummary(count, counts[card.projectId ?? ''], card.active ? liveCounts : undefined)}
      {@const details = summaryTypes.flatMap(([key, Icon, label]) => {
        const value = key === 'files' && card.active ? fileEditors.files.length : summary[key]
        const name = key === 'files' && card.active ? 'plugin file' : label
        return value ? [{ key, Icon, value, title: value + ' ' + name + (value === 1 ? '' : 's') }] : []
      })}
      {@const description = card.missing ? t('folderMissing') : card.active && view.summary && details.length
        ? details.map(item => item.title).join(', ') : countLabel(count)}
      <li class="card" class:working={workers > 0} class:active={card.active} class:custom={!!color}
        style:--project-bg={color || null} style:--project-ink={color ? cachedAccentInk(color) : null}
        class:missing={card.missing} class:menu-open={menuTarget === 'card:' + card.path}
        oncontextmenu={event => {
          if (event.target instanceof Element && event.target.closest('.ft-row')) return
          event.stopPropagation()
          cardMenu(event, card)
        }}>
        <div class="card-head">
          {#snippet projectName()}
            <span>
              <bdi class="card-name" dir="auto">{name}</bdi>
              {#if card.missing}
                <span class="project-summary">{t('folderMissing')}</span>
              {:else if card.active && view.summary && details.length}
                <span class="project-summary" aria-hidden="true">
                  {#each details as { key, Icon, value, title } (key)}
                    <span class:chats={key === 'chats'} {title}><Icon size={15} strokeWidth={1.65} />{value}</span>
                  {/each}
                </span>
              {/if}
            </span>
          {/snippet}
          {#if card.active}
            <div class="card-title" role="heading" aria-level="2" aria-current="location"
              title={card.path + ' · ' + description} aria-label={name + ' · ' + description}>
              <span class="monogram" aria-hidden="true" dir="auto">{cachedProjectBadge(card.path, name).initials}</span>
              {@render projectName()}
            </div>
            <div class="card-side">
              <div class="card-actions">
                <Popover label={'Add to ' + name} title="New document, presentation, spreadsheet, canvas, design, folder or import" triggerClass="ghost card-new" width={starterCardId === card.path ? '16.5rem' : '14rem'}
                  disabled={studio.switching || card.missing || busy}
                  onclose={() => { if (starterCardId === card.path) starterCardId = null }}>
                  {#snippet trigger()}Add{/snippet}
                  {#snippet children(close)}
                    {#if starterCardId === card.path}
                      {#if starterDeckPopover.component}
                        <starterDeckPopover.component
                          onback={() => { starterCardId = null }}
                          onselect={(starter: DeckStarterChoice) => {
                            starterCardId = null
                            close()
                            void inCard(card, () => createStarterDeck(starter))
                          }}
                        />
                      {:else if starterLoadError}
                        <div class="ft-menu">
                          <p class="error" role="alert">{starterLoadError}</p>
                          <Button variant="plain" class="ft-menu-row" onclick={loadStarterDeckPopover}>Retry</Button>
                          <Button variant="plain" class="ft-menu-row" onclick={() => { starterCardId = null }}>Back</Button>
                        </div>
                      {:else}
                        <div class="ft-menu">
                          <p class="muted" role="status">Loading starter decks…</p>
                        </div>
                      {/if}
                    {:else}
                      <div class="ft-menu">
                        <Button variant="plain" class="ft-menu-row" onclick={() => { close(); void inCard(card, () => createInTree('document')) }}>
                          <FilePlus size={15} strokeWidth={1.75} /><span>Document</span>
                        </Button>
                        {#if ontemplates}
                          <Button variant="plain" class="ft-menu-row subtype" title="Start a new document from a template"
                            onclick={() => { close(); void inCard(card, () => { ontemplates() }) }}>
                            <LayoutTemplate size={14} strokeWidth={1.75} /><span>From template</span>
                          </Button>
                        {/if}
                        <!-- Document subtypes from plugins: Markdown documents with a template and defaults, never another file type. -->
                        {#each subtypes as subtype (subtype.spec.id)}
                          {@const SubtypeIcon = resolvePluginIcon(subtype.spec.icon, 'FileText')}
                          <Button variant="plain" class="ft-menu-row subtype" title={'New document: ' + subtype.spec.label}
                            onclick={() => { close(); void inCard(card, () => createOfKind(subtype)) }}>
                            <SubtypeIcon size={14} strokeWidth={1.75} /><span dir="auto">{subtype.spec.label}</span>
                          </Button>
                        {/each}
                        <Button variant="plain" class="ft-menu-row" onclick={() => { close(); void inCard(card, () => createInTree('presentation')) }}>
                          <Presentation size={15} strokeWidth={1.75} /><span>Presentation</span>
                        </Button>
                        <Button variant="plain" class="ft-menu-row subtype" title="Choose a starter deck for the new presentation"
                          onclick={() => { starterCardId = card.path }}>
                          <Presentation size={14} strokeWidth={1.75} /><span>From starter</span>
                        </Button>
                        <Button variant="plain" class="ft-menu-row" onclick={() => { close(); void inCard(card, () => createInTree('spreadsheet')) }}>
                          <Sheet size={15} strokeWidth={1.75} /><span>Spreadsheet</span>
                        </Button>
                        <Button variant="plain" class="ft-menu-row" onclick={() => { close(); void inCard(card, () => createInTree('canvas')) }}>
                          <VectorSquare size={15} strokeWidth={1.75} /><span>Canvas</span>
                        </Button>
                        <Button variant="plain" class="ft-menu-row" onclick={() => { close(); void inCard(card, () => createInTree('design')) }}>
                          <PenTool size={15} strokeWidth={1.75} /><span>Design</span>
                        </Button>
                        {#each writableFormats as entry (entry.key)}
                          {@const FormatIcon = resolvePluginIcon(entry.spec.icon, 'File')}
                          <Button variant="plain" class="ft-menu-row" title={entry.spec.label + ' · ' + entry.spec.extensions.join(', ')}
                            onclick={() => { close(); void inCard(card, () => createFile(entry)) }}>
                            <FormatIcon size={15} strokeWidth={1.75} /><span class="ft-label" dir="auto">{entry.spec.label}</span>
                          </Button>
                        {/each}
                        {#if browserFeature.enabled}
                          <Button variant="plain" class="ft-menu-row" onclick={() => { close(); void inCard(card, () => createBrowserInTree(null)) }}>
                            <Globe size={15} strokeWidth={1.75} /><span>Browser</span>
                          </Button>
                        {/if}
                        <Button variant="plain" class="ft-menu-row" onclick={() => { close(); void inCard(card, () => createInTree('folder')) }}>
                          <FolderPlus size={15} strokeWidth={1.75} /><span>Folder</span>
                        </Button>
                        <hr />
                        <Button variant="plain" class="ft-menu-row" title={t('importDocument')} onclick={() => { close(); void inCard(card, onimport) }}>
                          <FileUp size={15} strokeWidth={1.75} /><span>Import</span>
                        </Button>
                        {#each plugins.importers as importer (importer.key)}
                          <Button variant="plain" class="ft-menu-row" title={importer.label + ' (' + importer.extensions.join(', ') + ')'}
                            onclick={() => { close(); void inCard(card, () => pickWithImporter(importer)) }}>
                            <FileUp size={15} strokeWidth={1.75} /><span dir="auto">{importer.label}</span>
                          </Button>
                        {/each}
                      </div>
                    {/if}
                  {/snippet}
                </Popover>
              </div>
            </div>
          {:else}
            <Button variant="plain" class="ft-item card-title" title={switchLabel + card.path + ' · ' + description + activity}
              aria-label={switchLabel + name + ' · ' + description + activity}
              disabled={card.missing} aria-disabled={studio.switching || card.missing}
              onclick={() => switchTo(card)}>
              <ArrowLeftRight size={16} strokeWidth={1.75} aria-hidden="true" />
              {@render projectName()}
              {#if workers}
                <span class="working-label">Working{workers > 1 ? ' ×' + workers : ''}{#if view.summary}<span class="tab-count" title={countLabel(count)}>{count}</span>{/if}</span>
              {:else if view.summary && !card.missing}
                <span class="tab-count" title={countLabel(count)}>{count}</span>
              {/if}
            </Button>
          {/if}
        </div>
        {#if card.active && studio.project}
          {@const folderTabItems = [
            { id: 'edzet' as const, label: 'Edzet', count: edzetFileCount, tooltip: `Edzet files (${edzetFileCount})` },
            { id: 'assets' as const, label: 'Assets', count: folderAssets.length, tooltip: `Assets & downloads (${folderAssets.length})` },
            { id: 'all' as const, label: 'All', count: allFileCount, tooltip: `All files in folder (${allFileCount})` },
          ]}
          <div class="folder-tabs" role="tablist" aria-label={name + ' view'}>
            {#each folderTabItems as tab (tab.id)}
              {@const selected = activeFolderMode === tab.id}
              <Button variant="plain" class={['folder-tab', { active: selected }]}
                role="tab"
                data-mode={tab.id}
                aria-selected={selected}
                tabindex={selected ? 0 : -1}
                title={tab.tooltip}
                onclick={() => selectFolderMode(card.path, tab.id)}
                onkeydown={event => onFolderTabKeydown(event, card.path, tab.id)}
              >
                <span class="folder-tab-label">{tab.label}</span>
                {#if tab.count > 0}
                  <span class="folder-tab-count">{tab.count}</span>
                {/if}
              </Button>
            {/each}
          </div>
          <FileListPane label={name + (activeFolderMode === 'assets' ? ' assets' : activeFolderMode === 'all' ? ' all files' : ' files')}>
            {#if activeFolderMode === 'assets'}
              {@render assetRows()}
            {:else if activeFolderMode === 'all'}
              {@render tree()}
              {#if externalFiles.length}
                {#if studio.documents.length || sources.length || customFiles.length}
                  <div class="all-section-divider" aria-hidden="true"></div>
                {/if}
                <ul class="ft-branch external-branch" role="presentation">
                  {@render externalFileRows(externalFiles)}
                </ul>
              {/if}
              {#if !studio.documents.length && !sources.length && !customFiles.length && !externalFiles.length}
                <p class="ft-empty">This folder is empty</p>
              {/if}
            {:else}
              {@render tree()}
              {#if !studio.documents.length && !sources.length && !customFiles.length}<p class="ft-empty">No files yet</p>{/if}
            {/if}
          </FileListPane>
        {/if}
      </li>
    {/each}
  </ul>
{/snippet}

{#snippet results()}
  <p class="result-count" role="status">{resultCount === 1 ? '1 result' : resultCount + ' results'}</p>
  {#if titleResults.length || customFiles.length}
    <p class="result-group" id="ft-group-titles">Titles</p>
    <ul class="ft-branch" aria-labelledby="ft-group-titles">
      {#each titleResults as document (document.id)}{@render fileCard(document, true)}{/each}
      {@render customRows()}
    </ul>
  {/if}
  {#if textResults.length}
    <p class="result-group" id="ft-group-text">In text</p>
    <ul class="ft-branch" aria-labelledby="ft-group-text">
      {#each textResults as hit (hit.item.id)}{@render fileCard(hit.item, true, hit.snippet, hit.objectId)}{/each}
    </ul>
  {/if}
  {#if sources.length}
    <p class="result-group">Available to import</p>
    <ul class="ft-branch">{@render importRows()}</ul>
  {/if}
  {#if activeFolderMode === 'all' && filteredExternalFiles.length}
    <p class="result-group">Other files</p>
    <ul class="ft-branch">{@render externalFileRows(filteredExternalFiles, true)}</ul>
  {/if}
  {#if !resultCount}
    <p class="ft-empty">No matches for “<bdi>{query.trim()}</bdi>”</p>
  {/if}
{/snippet}

<div class="document-tree" class:compact={view.compact}>
  <FileInput class="importer-input" multiple hidden bind:ref={importerInput}
    onchange={event => void importPicked(event.currentTarget.files)} />
  <div class="ft-header">
    <div class="ft-toolbar">
      <label class="ft-search">
        <Search size={14} strokeWidth={1.75} aria-hidden="true" />
        <Input bind:ref={filterInput} bind:value={query} type="search" dir="auto" placeholder={settled ? 'Search settled projects' : 'Search files'} aria-label={settled ? 'Search settled projects' : 'Search file names and text'}
          autocomplete="off" spellcheck="false"
          onkeydown={event => {
            if (event.isComposing) return
            if (event.key === 'Escape' && query) { event.preventDefault(); event.stopPropagation(); clearSearch() }
            if (event.key === 'ArrowDown') { event.preventDefault(); treeRoot?.querySelector<HTMLElement>('.ft-item:not(:disabled)')?.focus() }
            if (event.key === 'Enter' && needle) { event.preventDefault(); treeRoot?.querySelector<HTMLElement>('.ft-item:not(:disabled)')?.click() }
          }} />
        {#if query}
          <Button variant="plain" class="ft-clear" aria-label="Clear search" title="Clear search" onclick={() => clearSearch()}><X size={13} strokeWidth={2} /></Button>
        {/if}
      </label>
      <Popover label="Files view" triggerClass="ghost sm icon view-options" width="12rem">
        {#snippet trigger()}<SlidersHorizontal size={15} strokeWidth={1.75} aria-hidden="true" />{/snippet}
        {#snippet children(close)}
          <div class="ft-menu">
            {#each tabs as tab (tab.id)}
              {@const TabIcon = resolvePluginIcon(tab.icon)}
              <Button variant="plain" class="ft-menu-row" title={tab.title} onclick={() => { close(); onmode(tab.id) }}>
                <span dir="auto">{tab.label}</span><TabIcon size={15} />
              </Button>
            {/each}
            {#if tabs.length}<hr />{/if}
            {#each options as option (option)}
              <Button variant="plain" class="ft-menu-row" aria-pressed={view[option]}
                onclick={() => { view[option] = !view[option]; saveFileView(view) }}>
                <span>{fileViewOptions[option]}</span>
                {#if view[option]}<Check size={15} strokeWidth={2} aria-hidden="true" />{/if}
              </Button>
            {/each}
          </div>
        {/snippet}
      </Popover>
    </div>
  </div>

  {#if activeFile}
    <FileSaveStatus browser={isBrowserKind(activeFile.kind)} sheet={activeFile.kind === 'spreadsheet'} canvas={activeFile.kind === 'canvas' ? canvasStatus : undefined} {onreview} errorsOnly />
  {/if}
  {#if error && !action && !fileDialog && !deleteAssetTarget}<p role="alert" class="error ft-error">{error}</p>{/if}

  <!-- svelte-ignore a11y_no_static_element_interactions (Arrow-key navigation is delegated from the row buttons.) -->
  <div class="tree-scroll" class:searching={!!needle} class:split bind:this={treeRoot}
    style:--switchers={Math.min(2, Math.max(0, visible.length - 1))}
    onkeydown={navigate} oncontextmenu={spaceMenu}>
    {#if settled}
      <p class="result-group">Settled projects</p>
      {@render cards(visible)}
      {#if !visible.length}<p class="ft-empty">{needle ? 'No matching projects' : 'No settled projects'}</p>{/if}
    {:else if !studio.cards.length}
      <p class="ft-empty">{needle ? 'No open projects to search' : 'No open projects'}</p>
    {:else if needle && activeFolderMode !== 'assets'}
      {@render results()}
    {:else if !visible.length}
      <p class="ft-empty">All projects are settled</p>
    {:else if split}
      {@render cards(visible.slice(0, 1))}
      {#if visible.length > 1}{@render cards(visible.slice(1))}{/if}
    {:else}
      {@render cards(visible)}
    {/if}
  </div>
  {#if settled || groups.settled.length}
    <Button variant="plain" class="settled" aria-pressed={settled} onclick={toggleSettled}>
      {#if settled}<ArchiveRestore size={15} />Back to projects{:else}<Archive size={15} />Settled <span>{groups.settled.length}</span><ChevronRight size={14} />{/if}
    </Button>
  {/if}
  <SidebarUsage />
</div>

{#if review && review.file.projectId === studio.projectId}
  <FileReview file={review.file} checks={review.checks}
    oncount={(file, count) => checked[file.id] = { version: file.version, count }} onclose={() => review = undefined} />
{/if}

{#if deleteAssetTarget}
  {@const asset = deleteAssetTarget}
  <Modal title="Delete asset" onclose={() => { if (!deletingAsset) deleteAssetTarget = undefined }}>
    <p><bdi dir="auto">{asset.name}</bdi> · {t('confirmDelete')}</p>
    <p class="asset-delete-path" dir="ltr">{asset.path}</p>
    <div class="toolbar">
      <Button disabled={deletingAsset} onclick={() => { deleteAssetTarget = undefined }}>{t('cancel')}</Button>
      <Button variant="danger" disabled={deletingAsset} onclick={() => void confirmDeleteAsset()}>
        <Trash2 size={15} strokeWidth={1.75} /> {t('delete')}
      </Button>
    </div>
    {#if error}<p role="alert" class="error">{error}</p>{/if}
  </Modal>
{/if}

{#if fileDialog}
  {@const file = fileDialog.file}
  <Modal title={fileDialog.action + ' file'} onclose={() => { if (!busy) fileDialog = undefined }}>
    <p class="manage-target"><bdi>{file.path.slice(0, -file.extension.length)}</bdi>{file.extension}</p>
    {#if fileDialog.action === 'Move'}
      <label>{t('destinationFolder')}
        <Select dir="auto" bind:value={destination}>
          <option value="">{t('workspaceRoot')}</option>
          {#each fileFolders as folder (folder)}
            <option value={folder + '/'}>{folder}</option>
          {/each}
        </Select>
      </label>
    {:else}
      <p>{t('confirmDelete')}</p>
    {/if}
    <div class="toolbar">
      <Button disabled={busy} onclick={() => { fileDialog = undefined }}>{t('cancel')}</Button>
      {#if fileDialog.action === 'Move'}
        <Button variant="primary" disabled={busy || destination === parentPath(file)}
          onclick={() => void changeFile(file, destination + file.name)}>{t('move')}</Button>
      {:else}
        <Button variant="danger" disabled={busy} onclick={() => void changeFile(file)}>{t('delete')}</Button>
      {/if}
    </div>
    {#if error}<p role="alert" class="error">{error}</p>{/if}
  </Modal>
{/if}

{#if action}
  <Modal deleteFrom={action === 'delete' ? deleteFrom : undefined}
    title={action === 'manage' && target ? manageTitles[target.type] : actionTitles[action]} onclose={() => { if (!busy) action = null }}>
    {#if action === 'manage' && target}
      {@const item = target}
      <p class="manage-target" dir="auto">{targetName}</p>
      {#if item.type === 'document'}
        <label>{t('destinationFolder')}
          <Select dir="auto" bind:value={destination}>
            <option value="">{t('workspaceRoot')}</option>
            {#each studio.folders as folder (folder.id)}
              <option value={folder.id}>{folder.name}</option>
            {/each}
          </Select>
        </label>
      {/if}
      <div class="toolbar">
        {#if item.type === 'document'}
          <Button variant="primary" disabled={busy || (destination || null) === item.row.folderId}
            onclick={() => void move()}>{t('move')}</Button>
        {/if}
        <IconButton variant="secondary" title={t('moveUp')} label={t('moveUp')} disabled={busy || orderIndex <= 0} onclick={() => void reorder(-1)}><ArrowUp size={15} strokeWidth={1.75} /></IconButton>
        <IconButton variant="secondary" title={t('moveDown')} label={t('moveDown')} disabled={busy || orderIndex < 0 || orderIndex >= orderLength - 1} onclick={() => void reorder(1)}><ArrowDown size={15} strokeWidth={1.75} /></IconButton>
      </div>
    {:else if action === 'template' && target}
      <form class="form" onsubmit={event => void saveTemplate(event)}>
        <label>{t('name')} <Input dir="auto" required bind:value={templateName} /></label>
        <p class="setting-hint">Use saved templates from Add → From template or Document tools.</p>
        <div class="toolbar">
          <Button disabled={busy} onclick={() => { action = null }}>{t('cancel')}</Button>
          <Button variant="primary" type="submit" disabled={busy || !templateName.trim()}><LayoutTemplate size={15} strokeWidth={1.75} /> {t('save')}</Button>
        </div>
      </form>
    {:else if action === 'delete'}
      <p><bdi>{targetName}</bdi>{target?.type !== 'document' ? ' ' + t('andContents') : ''} · {t('confirmDelete')}</p>
      <div class="toolbar">
        <Button disabled={busy} onclick={() => { action = null }}>{t('cancel')}</Button>
        <Button variant="danger" disabled={busy} onclick={() => void remove()}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</Button>
      </div>
    {/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
  </Modal>
{/if}

<style>
  .document-tree.compact { --file-height: 24px; }
  .document-tree {
    --file-surface: light-dark(var(--paper), color-mix(in srgb, var(--paper) 89%, var(--ink)));
    --file-height: 32px;
    display: flex;
    flex-direction: column;
    flex: 1;
    min-inline-size: 0;
    min-block-size: 0;
  }

  /* Add folder lives in the dock header. Each New menu targets its own project. */
  .ft-header { flex: none; padding: 9px 8px 12px; }
  .ft-toolbar { display: flex; align-items: center; gap: 4px; }
  .ft-toolbar :global(.view-options) { color: var(--muted); }
  .ft-toolbar :global(.view-options[aria-expanded="true"]) { background: var(--hover); color: var(--ink); }
  .ft-toolbar .ft-menu :global(.ft-menu-row) { justify-content: space-between; }
  .ft-toolbar .ft-menu :global(.ft-menu-row svg) { color: var(--accent); }
  .card-head :global(.card-new) {
    min-block-size: 26px;
    gap: 3px;
    border: 1px solid color-mix(in srgb, var(--ink) 8%, transparent);
    font-weight: 550;
    padding: 0 7px;
    border-radius: var(--r-control);
    background: var(--file-surface);
    color: var(--ink);
    font-size: var(--fs-13);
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
    border-radius: var(--r-chip);
    background: var(--hover);
    color: var(--quiet);
    cursor: text;
    transition: border-color 120ms var(--ease), background-color 120ms var(--ease);
  }
  .ft-search:hover { border-color: var(--field-line); }
  .ft-search:focus-within { background: var(--paper); color: var(--muted); }
  @media (prefers-reduced-motion: reduce) {
    .ft-search { transition: none; }
  }
  .ft-search :global(input) {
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
  .ft-search :global(input::placeholder) { color: var(--muted); font-weight: 400; }
  .ft-search :global(input::-webkit-search-cancel-button) { appearance: none; }
  .ft-search :global(input:is(:focus-visible, :hover)) { outline: none; box-shadow: none; border-color: transparent; }
  .ft-search :global(.ft-clear), .document-tree :global(.ft-action) { display: grid; place-items: center; }
  .ft-search :global(.ft-clear) {
    flex: none;
    inline-size: 22px;
    min-block-size: 22px;
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
  }
  .ft-search :global(.ft-clear:hover:not(:disabled)) { color: var(--ink); }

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
  .ft-menu :global(.ft-menu-row) {
    display: flex;
    align-items: center;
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
  .ft-menu :global(.ft-menu-row svg) { color: var(--muted); }
  .ft-menu :global(.ft-menu-row.subtype) { padding-inline-start: 26px; color: var(--muted); }
  .ft-menu :global(.ft-menu-row:is(:hover, :focus-visible):not(:disabled)) { outline: none; background: var(--hover); }

  /* Keep file tools accessible on short windows. */
  .tree-scroll {
    container-type: inline-size;
    flex: 1 1 auto;
    min-block-size: 76px;
    overflow: auto;
    padding-block-end: 12px;
    scroll-padding-block: 4px 12px;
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
    border-radius: calc(var(--r-modal) + 3px);
    margin-block-end: 11px;
  }
  .card.working {
    border-color: transparent;
    background: linear-gradient(var(--project-bg), var(--project-bg)) padding-box, var(--ai-rim) border-box;
  }
  .working-label { display: inline-flex; gap: 8px; align-items: center; color: var(--muted); font-size: var(--fs-12); font-weight: 500; }
  .card.active { --project-bg: var(--active-project); }
  .card.custom :global(.card-title) {
    --ink: var(--project-ink);
    --muted: var(--project-ink);
    --paper: var(--project-bg);
  }
  /* The active card sizes to its files. Leave room for the switcher below it. */
  .tree-scroll.split {
    display: flex;
    flex-direction: column;
    padding-block-end: 0;
    container: project-stack / size;
  }
  .split > .cards:first-child {
    display: flex;
    flex-direction: column;
    flex: 0 1 auto;
    min-block-size: 0;
    max-block-size: max(0px, 100% - var(--switchers) * 59px);
  }
  /* Reserve one complete switcher on short panels instead of cutting through the next label. */
  @container project-stack (max-height: 330px) {
    .split > .cards:first-child { max-block-size: max(0px, 100% - min(var(--switchers), 1) * 59px); }
  }
  @container project-stack (max-height: 227px) {
    .split > .cards:first-child { max-block-size: max(0px, 100% - min(var(--switchers), 1) * 48px); }
    .split .card.active { margin-block-end: 6px; }
    .split .card.active .card-head { padding-block: 5px; min-block-size: 60px; }
  }
  .split > .cards + .cards { overflow: auto; flex: 1 1 auto; min-block-size: 48px; }
  .card.active {
    --file-panel: color-mix(in srgb, var(--paper) 90%, var(--project-bg));
    display: flex;
    flex-direction: column;
    flex: 0 1 auto;
    min-block-size: 0;
  }
  .card.active .card-head { flex: none; padding-block-end: 9px; min-block-size: 66px; }
  .card.active .ft-branch { --project-bg: var(--file-panel); }
  .card.active .file-card.current { --row-bg: color-mix(in srgb, var(--accent-solid) 10%, var(--file-panel)); }

  /* Per-folder 3-way segmented control: Edzet | Assets | All */
  .folder-tabs {
    flex: none;
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 2px;
    margin: 0 8px 6px;
    padding: 2px;
    border-radius: var(--r-title);
    background: light-dark(
      color-mix(in srgb, var(--ink) 6%, var(--project-bg)),
      color-mix(in srgb, var(--shade) 22%, var(--project-bg))
    );
    border: 1px solid color-mix(in srgb, var(--ink) 8%, transparent);
    container-type: inline-size;
  }
  .folder-tabs :global(.folder-tab) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    min-inline-size: 0;
    block-size: 24px;
    min-block-size: 24px;
    padding: 0 6px;
    border: 0;
    border-radius: var(--r-small);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    line-height: 1;
    white-space: nowrap;
    cursor: pointer;
    transition: background-color 120ms var(--ease), color 120ms var(--ease), box-shadow 120ms var(--ease);
  }
  .folder-tabs :global(.folder-tab:hover:not(.active)) {
    color: var(--ink);
    background: color-mix(in srgb, var(--ink) 5%, transparent);
  }
  .folder-tabs :global(.folder-tab:focus-visible) {
    outline: none;
    box-shadow: none;
    color: var(--accent);
    background: var(--selection);
  }
  .folder-tabs :global(.folder-tab.active) {
    background: light-dark(
      var(--paper),
      color-mix(in srgb, var(--ink) 14%, var(--project-bg))
    );
    color: var(--ink);
    font-weight: 600;
    box-shadow: var(--ui-choice-shadow);
  }
  .folder-tab-label {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .folder-tab-count {
    flex: none;
    font-size: var(--fs-badge);
    font-weight: 500;
    color: var(--quiet);
    font-variant-numeric: tabular-nums;
  }
  .folder-tabs :global(.folder-tab.active .folder-tab-count) { color: var(--muted); }
  @container (max-width: 215px) {
    .folder-tabs :global(.folder-tab) { padding: 0 4px; font-size: var(--fs-11-5); }
    .folder-tab-count { display: none; }
  }
  @media (prefers-reduced-motion: reduce) {
    .folder-tabs :global(.folder-tab) { transition: none; }
  }

  /* Assets & external folder rows */
  .asset-row .asset-icon { color: var(--muted); }
  .asset-meta {
    flex: none;
    margin-inline-start: auto;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    white-space: nowrap;
  }
  .asset-size {
    font-size: var(--fs-11);
    color: var(--quiet);
    font-variant-numeric: tabular-nums;
    font-weight: 450;
  }
  .ext-chip {
    flex: none;
    padding: 1px 5px;
    border-radius: var(--r-option);
    background: color-mix(in srgb, var(--ink) 7%, transparent);
    color: var(--muted);
    font-size: var(--fs-10);
    font-weight: 600;
    line-height: 15px;
    letter-spacing: 0.02em;
    text-transform: uppercase;
  }
  .external-row :global(.ft-item) {
    color: var(--muted);
    font-weight: 450;
  }
  .external-row .external-icon { color: var(--quiet); }
  .external-row .ext-chip { margin-inline-start: auto; }
  .external-row:hover :global(.ft-item) { color: var(--ink); }
  .all-section-divider {
    block-size: 1px;
    margin: 7px 6px;
    background: var(--line);
  }
  .ft-empty-state { padding: 10px 8px; }
  .ft-empty-state .ft-empty { padding: 0; color: var(--muted); font-weight: 500; }
  .ft-empty-hint {
    margin: 3px 0 0;
    color: var(--quiet);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .asset-delete-path {
    margin: 4px 0 0;
    color: var(--muted);
    font-family: var(--mono-font);
    font-size: var(--fs-12);
    word-break: break-all;
  }
  @container (max-width: 215px) {
    .asset-meta .ext-chip { display: none; }
  }
  .card:has(:global(button.card-title:hover)), .card.menu-open { border-color: color-mix(in srgb, var(--ink) 19%, transparent); }
  .card-head {
    background: var(--project-bg);
    border-radius: calc(var(--r-modal) + 2px);
    padding: 13px 14px;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 9px;
    min-block-size: 75px;
  }
  .card-head :global(.card-title) {
    display: grid;
    background: transparent;
    text-align: start;
    align-items: center;
    flex: 1;
    min-inline-size: 0;
    grid-template-columns: 38px minmax(0, 1fr);
    gap: 13px;
    padding: 0;
    color: var(--ink);
    border-radius: var(--r-small);
  }
  .card-head :global(.card-title > span) { min-inline-size: 0; }
  .card-head :global(.card-title:focus-visible) { background: color-mix(in srgb, var(--ink) 9%, transparent); }
  .monogram {
    display: grid;
    place-items: center;
    inline-size: 100%;
    aspect-ratio: 1;
    border-radius: var(--r-control);
    background: color-mix(in srgb, var(--ink) 9%, transparent);
    font-weight: 650;
    font-size: var(--fs-13);
  }
  .card-name {
    display: block;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-size: var(--fs-18);
    line-height: 25px;
    font-weight: 610;
    letter-spacing: -.45px;
    text-align: start;
  }
  .card-name:dir(rtl) { letter-spacing: normal; }
  .project-summary {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 3px 14px;
    margin-top: 6px;
    color: color-mix(in srgb, var(--ink) 72%, var(--paper));
    font-size: var(--fs-13);
    line-height: 18px;
    font-weight: 400;
    font-variant-numeric: tabular-nums;
  }
  .project-summary > span { display: inline-flex; align-items: center; gap: 4px; }
  .project-summary > span + .chats {
    border-inline-start: 1px solid color-mix(in srgb, var(--ink) 13%, transparent);
    padding-inline-start: 12px;
  }
  .card-side { display: grid; justify-items: end; gap: 4px; }
  .card-actions { display: flex; align-items: center; gap: 5px; }
  @container (max-width: 392px) {
    .card-head { padding: 12px 11px; gap: 5px; min-block-size: 71px; }
    .card-head :global(.card-title) { grid-template-columns: 36px minmax(0, 1fr); gap: 9px; }
    .card-name { font-size: var(--fs-15); }
    .project-summary { column-gap: 9px; line-height: 16px; }
    .project-summary > span + .chats { padding-inline-start: 8px; }
    .card-actions { gap: 2px; }
  }
  @container (max-width: 330px) {
    .project-summary { column-gap: 5px; font-size: var(--fs-11); }
    .project-summary > span { gap: 2px; }
    .project-summary :global(svg) { width: 13px; }
    .project-summary > span + .chats { padding-inline-start: 4px; }
  }
  @container (max-width: 270px) {
    .card-head { padding-inline: 7px; }
    .card-head :global(.card-title) { grid-template-columns: 32px minmax(0, 1fr); gap: 6px; }
    .monogram { font-size: var(--fs-12); }
    .project-summary { column-gap: 3px; font-size: var(--fs-10); }
    .project-summary > span { gap: 1px; }
    .project-summary :global(svg) { width: 11px; }
  }
  .card:not(.active) .card-head {
    display: block;
    min-block-size: 0;
    padding: 0;
  }
  .card:not(.active) :global(.card-title) {
    grid-template-columns: 16px minmax(0, 1fr) auto;
    inline-size: 100%;
    min-block-size: 46px;
    padding: 7px 14px;
    gap: 10px;
    border-radius: inherit;
  }
  .card:not(.active) .card-name { font-size: var(--fs-14); letter-spacing: normal; }
  .card:not(.active) :global(.card-title svg) { opacity: .75; }
  .card.active .ft-row { margin-inline: 0; }
  .card.active .ft-empty { padding-inline: 8px; }

  .ft-row {
    --row-bg: transparent;
    position: relative;
    display: flex;
    align-items: center;
    min-block-size: var(--file-height);
    margin: 0 6px;
    border-radius: var(--r-title);
    color: var(--ink);
    background: var(--row-bg);
  }
  .ft-row:is(:hover, .menu-open) { --row-bg: var(--hover); }
  .ft-row.menu-open { box-shadow: var(--ui-switch-shadow); }
  .ft-row:has(:global(.ft-item:focus-visible)) { --row-bg: var(--selection); color: var(--accent); }
  .ft-row :global(.ft-item) {
    display: inline-flex;
    white-space: nowrap;
    align-items: center;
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
  .document-tree :global(.ft-item:focus-visible) { outline: none; }
  .ft-label { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .folder-tools { display: flex; align-items: center; justify-content: space-between; padding-inline: 10px 3px; color: var(--muted); font-size: var(--fs-12); }
  .ft-row.folder:is(:hover, :focus-within, .menu-open) :global(.ft-item) { padding-inline-end: 48px; }
  .ft-row.folder :global(.ft-item) { gap: 6px; color: var(--muted); font-size: var(--fs-12); font-weight: 500; }
  .current :global(.ft-item) { font-weight: 600; }

  /* Hover actions fade in over the label end, on the row's own tint. */
  .ft-actions { display: flex; align-items: center; gap: 0; padding-inline-end: 3px; }
  .document-tree :global(.ft-action) {
    flex: none;
    inline-size: 22px;
    min-block-size: 22px;
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
  }
  .document-tree :global(.ft-action:hover:not(:disabled)) { background: var(--tree-active); color: var(--ink); }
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

  .pin-label, .document-tree :global(.settled) { color: var(--muted); font-size: var(--fs-12); font-weight: 400; }
  .document-tree :global(.show-all), .document-tree :global(.settled) { display: inline-flex; align-items: center; border-radius: var(--r-control); }
  .document-tree :global(.show-all) { min-block-size: var(--h-control); background: transparent; color: var(--muted); font-size: var(--fs-12); gap: 6px; padding-inline: 9px; }
  .document-tree :global(.show-all:hover) { background: var(--hover); color: var(--ink); }
  .pin-label { display: flex; align-items: center; gap: 5px; padding: 5px 10px; }
  .group-gap { block-size: 7px; }
  .document-tree :global(.settled) { flex: none; padding: 0 15px; min-block-size: 38px; gap: 8px; justify-content: start; background: transparent; font-size: var(--fs-13); }
  .document-tree :global(.settled span) { margin-inline-start: auto; flex: none; font-variant-numeric: tabular-nums; }
  .document-tree :global(.settled[aria-pressed="true"]) { background: var(--selection); color: var(--accent); }
  .document-tree :global(.settled:hover) { background: var(--hover); color: var(--ink); }
  .ft-row.file-card {
    isolation: isolate;
    flex-wrap: wrap;
    transition: background .2s;
  }
  .file-card + .file-card { margin-block-start: 8px; }
  .ft-row.file-card.current { --row-bg: color-mix(in srgb, var(--ink) 11%, var(--paper)); }
  .type-icon { display: flex; }
  .file-card :global(.ft-item) { gap: 9px; font-weight: 500; }
  .file-card.current :global(.ft-item) { font-weight: 650; }
  .file-card :global(svg) { flex: none; }
  .file-card [lang="dv"] { font-size: var(--fs-16); }
  .tab-count {
    margin-inline-start: auto;
    padding: 0 5px;
    min-inline-size: 22px;
    border-radius: var(--r-chip);
    background: color-mix(in srgb, var(--ink) 10%, transparent);
    font-size: var(--fs-11);
    font-weight: 600;
    line-height: 18px;
    font-variant-numeric: tabular-nums;
    text-align: center;
  }
  .file-ext {
    flex: none;
    margin-inline-start: auto;
    max-inline-size: 45%;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--fs-11);
    color: var(--muted);
  }
  .ft-row.source {
    --source-color: var(--accent);
    background: color-mix(in srgb, var(--source-color) 6%, transparent);
    padding-inline: 10px 7px;
    gap: 8px;
    flex-wrap: nowrap;
    font-size: var(--fs-13);
  }
  .source :global(svg) { color: var(--source-color); }
  .source-name { display: flex; min-inline-size: 0; flex: 1; }
  .source-name span { flex: none; white-space: nowrap; color: var(--muted); }
  .document-tree :global(.import-action) {
    flex: none;
    white-space: nowrap;
    color: var(--source-color);
    background: color-mix(in srgb, currentColor 12%, transparent);
    font-size: var(--fs-12);
    font-weight: 600;
    padding: 0 9px;
    min-block-size: 23px;
    border-radius: var(--r-small);
  }
  .document-tree :global(.import-action:hover:enabled) { background: color-mix(in srgb, currentColor 22%, transparent); }

  .document-tree :global(.ft-rename) {
    flex: 1;
    min-inline-size: 0;
    min-block-size: var(--file-height);
    margin-inline-start: 5px;
    padding: 0 8px;
    border: 1px solid var(--field-line);
    border-radius: var(--r-chip);
    background: var(--paper);
    font-size: var(--fs-13);
  }

  /* Search results: a flat, scannable list grouped by where the match is. */
  .result-count { padding: 2px 14px 6px; color: var(--quiet); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .result-group { padding: 8px 14px 4px; color: var(--quiet); font-size: var(--fs-12); font-weight: 500; }
  .result-snippet {
    flex-basis: 100%;
    padding: 0 10px 6px;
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
    border-radius: var(--r-link);
    background: color-mix(in srgb, var(--accent-solid) 18%, transparent);
    color: var(--ink);
  }
  .ft-empty { padding: 8px 14px; color: var(--quiet); font-size: var(--fs-13); }
  .ft-error { flex: none; padding: 6px 14px; font-size: var(--fs-13); }
  .manage-target { font-weight: 600; }

</style>
