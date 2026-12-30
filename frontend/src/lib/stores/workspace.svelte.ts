import type { ImportSource } from '../../../bindings/edzet/internal/app'
import { t } from '../i18n.svelte'
import { errorMessage } from '../api/errors'
import { onPluginsChanged } from '../api/plugins'
import { library, listTree, onWorkspaceChanged, workspace, type Document, type Folder, type FolderCard, type OpenFolder, type Template, type WorkspaceChangedEvent } from '../api/workspace'
import { writing } from '../api/writing'
import { fileEditors, type PluginVaultFile } from '../plugins/fileEditors.svelte'
import { hooks, pluginDocument } from '../plugins/core.svelte'
import { dispatchVaultDeltas } from '../plugins/hooks'
import { batchScope, createChangeBatcher, fullScope, isEmptyScope, isFullScope, mergeBatches, mergeVersions, replaceFolderDocuments, unionScope, type ChangeBatch, type RefreshScope } from './changeBatch'
import { BROWSER_WORKSPACE_MODE, isBrowserKind, modeForDocumentKind, projectFile, rememberOpened } from '../modeOpen'
import { browserStore } from './browser.svelte'
import { editor } from './editor.svelte'
import { kindInMode, modeForKind, workspaceMode } from './mode.svelte'
import { settings } from './settings.svelte'

/** What a refresh was told changed: one event, or a burst merged into one. */
type Change = Pick<WorkspaceChangedEvent, 'documentIds' | 'versions'>

class Workspace {
  folder = $state.raw<OpenFolder>()
  recentFolders = $state.raw<string[]>([])
  /** Opened folders in the order they were added; only the active card is the open vault. */
  cards = $state.raw<FolderCard[]>([])
  folders = $state.raw<Folder[]>([])
  documents = $state.raw<Document[]>([])
  private sources = $state.raw<ImportSource[]>([])
  private imported = $state<Record<string, string>>({})
  importSources = $derived.by(() => {
    const ids = new Set(this.documents.map(doc => doc.id))
    return this.sources.filter(source => !ids.has(this.imported[source.key]))
  })
  templates = $state.raw<Template[]>([])
  project = $derived(this.folder?.workspace)
  projectId = $derived(this.project?.id ?? null)
  document = $derived(editor.draft?.document)
  loading = $state(true)
  switching = $state(false)
  error = $state('')
  importError = $state('')
  importNoticeId = $state('')
  /** Counts vault media changes, so open views can reload images. */
  mediaRevision = $state(0)
  private refreshId = 0
  private templatesProjectId: string | null = null
  private templatesRequest = 0
  private sourcesRequest = 0
  /** The vault plugins were last told about, so switching away can say it closed. */
  private openVault: { path: string; name: string; projectId: string } | null = null
  /** What the refresh in flight reloads. A refresh that replaces it reloads that too. */
  private inFlight: { scope: RefreshScope; documentIds: string[]; versions: Record<string, number> } | null = null
  /** Active cancellable RPC handles for the current refresh so superseded loads free HTTP/1.1 slots immediately. */
  private inFlightHandles = new Set<{ cancel?: () => void }>()
  /** Single-flight state for coalescing rapid workspace:changed bursts without cancel-restart livelocks. */
  private applyingChanges = false
  private queuedChanges: ChangeBatch | null = null
  /** Queued user selectDocument target when clicking another file while a document switch is in flight. */
  private selectingDocument = false
  private queuedSelect: { id: string | null; waiters: Array<() => void> } | null = null
  /** The latest full refresh: when it started and whether it was applied. */
  private fullRefresh: { started: number; applied: Promise<boolean> } | null = null

  private cancelInFlightRequests() {
    for (const handle of this.inFlightHandles) {
      try { handle.cancel?.() } catch { /* Ignore cancel failures. */ }
    }
    this.inFlightHandles.clear()
  }

  private trackRequest<T>(request: number, promise: Promise<T>): Promise<T> {
    const handle = promise as Promise<T> & { cancel?: () => void }
    if (request === this.refreshId && typeof handle?.cancel === 'function') {
      this.inFlightHandles.add(handle)
      void promise.then(
        () => { this.inFlightHandles.delete(handle) },
        () => { this.inFlightHandles.delete(handle) },
      )
    }
    return promise
  }

  connect() {
    // A burst of events, or a mutation and its own event, becomes one refresh.
    const batcher = createChangeBatcher(batch => void this.applyChanges(batch))
    const disconnect = onWorkspaceChanged(change => {
      // Straight from the event, before batching: plugins hear of every typed
      // change, also to documents that are not open or not listed yet.
      dispatchVaultDeltas(hooks, change)
      batcher.push(change)
    })
    const disconnectPlugins = onPluginsChanged(() => {
      this.invalidateTemplates()
      if (this.projectId) void this.ensureTemplates(this.projectId, true)
    })
    // Boot loads only the shell and file tree on the critical path; templates load
    // on demand when Templates opens, and import sources scan asynchronously after.
    void this.refresh(undefined, { shell: true, tree: 'full', library: false }, true)
    void settings.load()
    return () => {
      batcher.cancel()
      this.queuedChanges = null
      this.cancelInFlightRequests()
      disconnect()
      disconnectPlugins()
    }
  }

  bumpMediaRevision() {
    this.mediaRevision++
  }

  private cardsRequest = 0

  private async refreshFolderCards() {
    const request = ++this.cardsRequest
    const refresh = this.refreshId
    try {
      const cards = await workspace.ListFolderCards()
      if (request === this.cardsRequest && refresh === this.refreshId) this.cards = cards ?? []
    } catch (cause) {
      if (request === this.cardsRequest && refresh === this.refreshId) this.error = errorMessage(cause)
    }
  }

  private async applyChanges(batch: ChangeBatch) {
    if (batch.projectIds.length && !batch.projectIds.includes(this.projectId ?? '')) {
      await this.refreshFolderCards()
      return
    }
    if (batch.operations.includes('import_media') || batch.operations.includes('delete_media')) this.bumpMediaRevision()
    // The open document reloads at once, without waiting for the sidebar lists.
    const active = this.document
    if (active && (batch.documentIds.includes(active.id) || batch.versions[active.id] !== undefined)) {
      void editor.reconcile(active.id, batch.versions[active.id], active.projectId)
        .catch(cause => { this.error = errorMessage(cause) })
    }
    if (batch.operations.includes('update_settings') || batch.entityIds.some(id => settings.has(id))) {
      void settings.load()
    }
    const scope = batchScope(batch)
    // Pure media/no-op events touch neither shell, tree, nor templates; never
    // cancel or restart an in-flight refresh for them.
    if (this.folder && isEmptyScope(scope)) {
      await this.refreshRevisions(batch)
      return
    }
    // Coalesce follow-up workspace:changed bursts while a background refresh is
    // already running, instead of cancelling and restarting every 60ms.
    if (this.applyingChanges) {
      this.queuedChanges = mergeBatches(this.queuedChanges, batch)
      return
    }
    this.applyingChanges = true
    let current: ChangeBatch | null = batch
    try {
      while (current) {
        if (current.projectIds.length && !current.projectIds.includes(this.projectId ?? '')) {
          await this.refreshFolderCards()
        } else {
          const currentScope = batchScope(current)
          // A full refresh that started after the last event arrived already holds
          // everything these events announce, so it is not loaded a second time.
          const covering = this.fullRefresh
          if (covering && covering.started >= current.receivedAt && await covering.applied) {
            await this.refreshRevisions(current)
          } else if (this.folder && isEmptyScope(currentScope)) {
            await this.refreshRevisions(current)
          } else {
            // Defer non-critical import-source disk scans when a vault is already open.
            await this.refresh(current, currentScope, !!this.folder)
          }
        }
        current = this.queuedChanges
        this.queuedChanges = null
      }
    } finally {
      this.applyingChanges = false
    }
  }

  /** Invalidates the cached templates list so the next open or refresh reloads from Go. */
  invalidateTemplates() {
    this.templatesProjectId = null
    this.templatesRequest++
  }

  /** Loads templates on demand for the active project when the Templates UI opens. */
  async ensureTemplates(projectId = this.projectId, force = false) {
    if (!projectId || (!force && this.templatesProjectId === projectId)) return
    const request = ++this.templatesRequest
    try {
      const list = await library.ListTemplates(projectId)
      if (request === this.templatesRequest && this.projectId === projectId) {
        this.templates = list ?? []
        this.templatesProjectId = projectId
      }
    } catch {
      // Keep current list on transient error; the next open retries.
    }
  }

  private applyImportSources(sources: ImportSource[]) {
    this.sources = sources
    const imported: Record<string, string> = {}
    for (const { key } of this.sources) {
      let id = this.imported[key]
      try { id ||= localStorage.getItem('edzet.import.' + key) ?? '' } catch { /* Session only. */ }
      if (id) imported[key] = id
    }
    this.imported = imported
  }

  private async refreshImportSources(projectId: string, refreshId: number) {
    const req = ++this.sourcesRequest
    const sources = await workspace.ListImportSources(projectId).catch(() => [])
    if (req !== this.sourcesRequest || refreshId !== this.refreshId || this.projectId !== projectId) return
    this.applyImportSources(sources ?? [])
  }

  /**
   * Reloads the workspace. Called with no arguments it reloads everything;
   * a change event reloads only what its operations can have touched.
   */
  refresh(change?: Change, scope: RefreshScope = fullScope, deferExtras = false): Promise<boolean> {
    // Abort any superseded refresh RPCs immediately so they release HTTP/1.1 slots.
    this.cancelInFlightRequests()
    // The newest refresh replaces one in flight, so it also loads what that one would have.
    const documentIds = [...new Set([...(change?.documentIds ?? []), ...(this.inFlight?.documentIds ?? [])])]
    const versions = mergeVersions(this.inFlight?.versions, change?.versions)
    if (this.inFlight) scope = unionScope(scope, this.inFlight.scope)
    if (!this.folder && !deferExtras) scope = fullScope
    this.inFlight = { scope, documentIds, versions }
    // Taken before load starts reading: only earlier events are surely covered.
    const started = performance.now()
    const applied = this.load(++this.refreshId, scope, { documentIds, versions }, deferExtras)
    if (isFullScope(scope)) this.fullRefresh = { started, applied }
    return applied
  }

  private async load(request: number, scope: RefreshScope, change: Change, deferExtras = false): Promise<boolean> {
    const documentIds = change.documentIds ?? []
    try {
      let folder = this.folder
      let recent: string[] | null = null, cards: FolderCard[] | null = null
      if (scope.shell || !folder) {
        [folder, recent, cards] = await Promise.all([
          this.trackRequest(request, workspace.GetOpenFolder()),
          this.trackRequest(request, workspace.ListRecentFolders()),
          this.trackRequest(request, workspace.ListFolderCards()),
        ])
      }
      if (!folder.path) {
        if (request !== this.refreshId) return false
        this.inFlight = null
        this.folder = undefined
        this.cards = cards ?? []
        this.recentFolders = recent ?? []
        this.documents = []
        this.folders = []
        this.templates = []
        this.templatesProjectId = null
        this.templatesRequest++
        this.sources = []
        this.sourcesRequest++
        this.imported = {}
        this.error = ''
        const closed = this.openVault
        this.openVault = null
        if (closed) void hooks.doAction('vault:close', closed)
        return true
      }
      const projectId = folder.workspace.id
      const [tree, templates, sources] = await Promise.all([
        scope.tree === 'full' ? this.trackRequest(request, listTree(projectId))
          : scope.tree === 'documents' ? this.changedLists(request, projectId, documentIds)
          : null,
        scope.library ? this.trackRequest(request, library.ListTemplates(projectId)) : null,
        scope.tree === 'full' && !deferExtras
          ? this.trackRequest(request, workspace.ListImportSources(projectId)).catch(() => [])
          : null,
      ])
      if (request !== this.refreshId) return false
      this.inFlight = null
      // Compared before the folder is replaced: a newly opened folder has no earlier list.
      const switched = !!(this.folder && this.folder.path !== folder.path)
      const openedFromEmpty = !this.folder && !!folder.path
      const previous = this.folder?.path === folder.path && this.projectId === projectId ? this.documents : null
      if (scope.shell || openedFromEmpty) {
        this.folder = folder
        this.recentFolders = recent ?? []
        this.cards = cards ?? []
      }
      this.error = ''
      if (scope.tree === 'full' && !deferExtras) {
        this.sourcesRequest++
        this.applyImportSources(sources ?? [])
      }
      if (switched || openedFromEmpty) {
        if (browserStore.activeFile && browserStore.activeFile.projectId !== projectId) {
          browserStore.clearActiveFile()
        }
        if (editor.draft && editor.draft.document.projectId !== projectId) {
          await editor.open(null)
          if (request !== this.refreshId) return false
        }
      }
      if (tree) {
        this.folders = tree.folders
        this.documents = tree.documents
        if (switched || (openedFromEmpty && !deferExtras)) {
          if (switched && !scope.library) {
            this.templates = []
            this.templatesProjectId = null
            this.templatesRequest++
          }
          const browser = workspaceMode.tabs.some(tab => tab.id === BROWSER_WORKSPACE_MODE)
          const file = projectFile(folder.path, tree.documents, browser)
          const mode = modeForDocumentKind(file?.kind)
          if (file) rememberOpened(folder.path, mode, file.id)
          workspaceMode.set(mode)
          if (switched && file && !isBrowserKind(file.kind) && editor.draft?.document.id !== file.id) {
            await editor.open(file.id)
            if (request !== this.refreshId) return false
          }
        }
        this.announce(previous, tree.documents)
      }
      if (scope.library) {
        this.templatesRequest++
        this.templates = templates ?? []
        this.templatesProjectId = projectId
      }
      if (deferExtras && scope.tree === 'full') {
        this.loading = false
        void this.refreshImportSources(projectId, request)
      }
      const activeBrowser = browserStore.activeFile
      if (tree && activeBrowser && activeBrowser.projectId === projectId) {
        const visibleBrowser = this.documents.find(item => item.id === activeBrowser.id)
        if (visibleBrowser) {
          const nextBrowserVersion = Math.max(visibleBrowser.version, change.versions?.[activeBrowser.id] ?? 0)
          if (nextBrowserVersion > activeBrowser.version) {
            await browserStore.reconcileActiveFile(nextBrowserVersion, projectId)
          }
        }
      }
      const active = this.document
      if (!tree || !active || active.projectId !== projectId) return true
      const visible = this.documents.find(item => item.id === active.id)
      const listedVersion = visible ? Math.max(visible.version, change.versions?.[active.id] ?? 0) : undefined
      if (listedVersion === undefined || listedVersion > active.version || change.documentIds?.includes(active.id)) {
        await editor.reconcile(active.id, listedVersion, projectId)
      }
      // Even when superseded by now: the newer refresh no longer knows these documents.
      await this.refreshRevisions(change)
      return true
    } catch (cause) {
      if (request === this.refreshId) {
        this.inFlight = null
        this.error = errorMessage(cause)
      }
      return false
    } finally {
      if (request === this.refreshId) this.loading = false
    }
  }

  /**
   * Reloads only the document lists that hold the changed documents: one call
   * per folder touched, usually one. A document the sidebar does not know yet
   * reloads the whole tree.
   */
  private async changedLists(request: number, projectId: string, documentIds: string[]) {
    const keys = new Set<string | null>()
    for (const id of documentIds) {
      const known = this.documents.find(item => item.id === id)
      if (!known || known.projectId !== projectId) return this.trackRequest(request, listTree(projectId))
      keys.add(known.folderId ?? null)
    }
    if (!keys.size || this.projectId !== projectId) return this.trackRequest(request, listTree(projectId))
    const fetched = new Map<string | null, Document[]>()
    await Promise.all([...keys].map(async key => {
      fetched.set(key, await this.trackRequest(request, writing.ListDocuments(projectId, key)) ?? [])
    }))
    // A changed document missing from its list has moved or gone: reload the tree.
    const found = new Set([...fetched.values()].flat().map(item => item.id))
    if (documentIds.some(id => !found.has(id))) return this.trackRequest(request, listTree(projectId))
    return { folders: this.folders, documents: replaceFolderDocuments(this.documents, this.folders.map(item => item.id), fetched) }
  }

  private async refreshRevisions(change?: Change) {
    const active = this.document
    if (active && change?.documentIds?.includes(active.id) && editor.revisionDocumentId === active.id) await editor.listRevisions()
  }

  /** Fires vault:open for a newly opened folder, or document:create and document:delete for changes in it. */
  private announce(previous: Document[] | null, current: Document[]) {
    if (!previous) {
      const folder = this.folder
      if (folder) {
        const next = { path: folder.path, name: folder.name, projectId: folder.workspace.id }
        const closed = this.openVault
        this.openVault = next
        if (closed && closed.path !== next.path) void hooks.doAction('vault:close', closed)
        void hooks.doAction('vault:open', next)
      }
      return
    }
    if (!hooks.hasAction('document:create') && !hooks.hasAction('document:delete')) return
    const before = new Map(previous.map(item => [item.id, item]))
    for (const item of current) {
      if (!before.delete(item.id)) void hooks.doAction('document:create', pluginDocument(item))
    }
    for (const item of before.values()) void hooks.doAction('document:delete', pluginDocument(item))
  }

  async openFolder(path = '') {
    if (this.switching || (path && path === this.folder?.path)) return
    this.switching = true
    this.importError = ''
    const previous = this.folder?.path
    try {
      if (!await editor.flush()) return
      const browser = browserStore.activeFile
      if (browser) {
        await browserStore.flushActiveFileSave()
        const browserError = browserStore.fileErrors[browser.id]
        if (browserError) {
          this.error = browserError
          return
        }
      }
      const opened = await workspace.OpenFolder(path)
      if (!opened || opened.path === previous) return
      await editor.open(null)
      await this.refresh()
    } catch (cause) {
      this.error = errorMessage(cause)
    } finally {
      this.switching = false
    }
  }

  /** Remove a project from the work area without deleting its files or opening another project. */
  async removeCard(path: string) {
    if (this.switching) return
    const closing = path === this.folder?.path
    this.switching = true
    try {
      if (closing) {
        if (!await editor.flush()) return
        const browser = browserStore.activeFile
        if (browser) {
          await browserStore.flushActiveFileSave()
          const error = browserStore.fileErrors[browser.id]
          if (error) {
            this.error = error
            return
          }
        }
      }
      await workspace.RemoveFolderCard(path)
      if (closing) {
        await editor.open(null)
        browserStore.clearActiveFile()
        workspaceMode.set('documents')
        this.importError = ''
      }
      await this.refresh()
    } catch (cause) {
      this.error = errorMessage(cause)
    } finally {
      this.switching = false
    }
  }

  async refreshFolder() {
    try {
      await this.refresh(await workspace.RefreshVault())
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async importProjectFile(source: ImportSource) {
    const project = this.projectId
    if (!project || this.switching) return
    this.switching = true
    try {
      if (!await editor.flush()) return
      const id = await workspace.ImportProjectFile(project, source.key)
      this.importNoticeId = id
      this.imported[source.key] = id
      try { localStorage.setItem('edzet.import.' + source.key, id) } catch { /* Session only. */ }
      await this.refresh()
      if (this.projectId === project) return id
    } finally {
      this.switching = false
    }
  }

  async importDocuments(files?: File[], folderId = '') {
    if (this.switching || !this.folder) return false
    this.switching = true
    this.importError = ''
    let imported: Document | null = null
    try {
      if (!await editor.flush()) return false
      if (!files) {
        imported = await workspace.ImportDocument(folderId, '')
      } else {
        for (const file of files) {
          try {
            // Bound FileReader memory. The backend checks format availability and per-format limits.
            if (file.size > 64 * 1024 * 1024) throw new Error(t('importFileTooLarge'))
            const encoded = await new Promise<string>((resolve, reject) => {
              const reader = new FileReader()
              reader.onload = () => resolve(String(reader.result).split(',', 2)[1])
              reader.onerror = () => reject(new Error(t('importReadFailed')))
              reader.onabort = () => reject(new Error(t('importReadFailed')))
              reader.readAsDataURL(file)
            })
            imported = await workspace.ImportDocumentBytes(folderId, file.name, encoded)
          } catch (cause) {
            this.importError = file.name + ' · ' + errorMessage(cause)
          }
        }
      }
      if (!imported || !await editor.open(imported.id)) return false
      this.importNoticeId = imported.id
      workspaceMode.set(modeForKind(imported.kind))
      await this.refresh()
      return true
    } catch (cause) {
      this.importError = errorMessage(cause)
      return false
    } finally {
      this.switching = false
    }
  }

  async selectPluginFile(file: PluginVaultFile) {
    if (this.switching) return
    this.switching = true
    try {
      const current = fileEditors.active
      if (current?.file.path !== file.path || current.project !== this.projectId ||
          current.file.pluginId !== file.pluginId || current.file.formatId !== file.formatId) {
        if (current) {
          // Keep the native close guard armed across a change of file editors.
          if (!await current.save() || fileEditors.active !== current || current.dirty) return
        } else {
          if (!await editor.open(null)) return
          await workspace.SetPluginFileOpen(true)
        }
        fileEditors.select(file)
      }
      workspaceMode.set('documents')
    } catch (cause) {
      this.error = errorMessage(cause)
    } finally { this.switching = false }
  }

  async selectDocument(id: string | null, accept?: (document: Document) => boolean) {
    if (this.switching) {
      // Preserve a rapid user navigation click while another document open is
      // still in flight, without overlapping editor.open or crossing folder switches.
      if (!accept && this.selectingDocument) {
        return new Promise<void>(resolve => {
          if (this.queuedSelect) {
            this.queuedSelect.id = id
            this.queuedSelect.waiters.push(resolve)
          } else {
            this.queuedSelect = { id, waiters: [resolve] }
          }
        })
      }
      return
    }
    this.switching = true
    this.selectingDocument = true
    let targetId: string | null = id
    let targetAccept = accept
    let currentWaiters: Array<() => void> = []
    try {
      while (true) {
        try {
          // editor.open reads the document itself; the sidebar has not changed.
          const opened = await editor.open(targetId, targetAccept)
          const activeDoc = editor.draft?.document
          if (targetId && activeDoc && (opened || editor.conflict)) {
            const kind = activeDoc.kind
            if (kind && !isBrowserKind(kind) && !kindInMode(kind, workspaceMode.current)) {
              workspaceMode.set(modeForKind(kind))
            }
          }
        } catch (cause) {
          this.error = errorMessage(cause)
        } finally {
          for (const done of currentWaiters) done()
          currentWaiters = []
        }
        const next = this.queuedSelect
        if (!next) break
        this.queuedSelect = null
        targetId = next.id
        targetAccept = undefined
        currentWaiters = next.waiters
      }
    } finally {
      const leftover = this.queuedSelect
      this.queuedSelect = null
      if (leftover) for (const done of leftover.waiters) done()
      this.selectingDocument = false
      this.switching = false
    }
  }
}

export const studio = new Workspace()
