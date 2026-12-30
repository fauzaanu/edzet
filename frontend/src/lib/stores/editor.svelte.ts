import { fileEditors } from '../plugins/fileEditors.svelte'
import { errorCode, errorMessage } from '../api/errors'
import { type Draft, readDraft, writing } from '../api/writing'
import { DocumentDirection, DocumentKind, RevisionSource, type Document, type RevisionSummary } from '../api/workspace'
import { normalizeDocumentDirection } from '../editor/direction'
import { loadTab, saveTab } from '../components/toolbarTabs'
import { DocHistory, sameLayout, type DocEditMeta, type DocUndoState } from '../editor/history'
import { dialectOf, mergePatch } from '../docmodel/layout'
import { preset } from '../docmodel/schema'
import { upgrade } from '../docmodel/upgrade'
import { hooks, pluginDocument } from '../plugins/core.svelte'

export { sameLayout, type DocEditMeta, type DocUndoState }

const modelDirection = (value: string | undefined) => normalizeDocumentDirection(value) as DocumentDirection
const documentFields = ({ title, body, direction, layout }: Document) => ({
  title, body, direction: modelDirection(direction), layout,
})

type LayoutValue = Document['layout']

export type PageSetupTab = 'page' | 'type' | 'styles' | 'header' | 'numbering'
type Snapshot = { title: string; body: string; layout: LayoutValue; direction: DocumentDirection }

export interface CaretSnapshot {
  activeBlock?: number | null
  caretStart?: number | null
  caretEnd?: number | null
}

export interface RestoreCaret extends CaretSnapshot {
  seq: number
}

const HISTORY_LIMIT = 100
const TYPING_COALESCE_MS = 800
const UPGRADE_LABEL = 'Before format upgrade'

/**
 * Whether two documents differ in a field the editor saves. It compares the
 * four fields directly and stops at the first difference, so a keystroke in a
 * long document allocates nothing.
 */
export function documentChanged(a: Document, b: Document): boolean {
  return a.title !== b.title || a.body !== b.body
    || modelDirection(a.direction) !== modelDirection(b.direction)
    || !sameLayout(a.layout, b.layout)
}

function normalizeLayoutValue(layout: LayoutValue): Record<string, unknown> | null {
  if (!layout || typeof layout !== 'object') return null
  return Object.keys(layout).length ? layout : null
}

class Editor {
  draft = $state<Draft | null>(null)
  private saved = $state.raw<Draft | null>(null)
  conflict = $state(false)
  error = $state('')
  saving = $state(false)
  locked = $state(false)
  inlinePaused = $state(false)
  revisions = $state.raw<RevisionSummary[]>([])
  revisionDocumentId: string | null = null
  /** The open Page & Styles tab, or null while the dialog is closed. */
  pageSetup = $state<PageSetupTab | null>(null)
  view = $state<'reading' | 'editing' | 'source'>('editing')
  get pagesView() { return this.view === 'reading' }
  // This local viewing preference is independent of the draft and its print layout.
  pageMode = $state(loadTab('document-surface', ['canvas', 'page']) === 'page')
  togglePageMode() {
    this.pageMode = !this.pageMode
    saveTab('document-surface', this.pageMode ? 'page' : 'canvas')
  }

  /** Reactive Docs undo/redo availability. */
  canUndo = $state(false)
  canRedo = $state(false)
  /** Caret/block target emitted on Docs undo/redo so ThaanaEditor restores focus. */
  lastRestore = $state.raw<RestoreCaret | null>(null)

  private docHistory = new DocHistory(HISTORY_LIMIT, TYPING_COALESCE_MS)
  private restoreSeq = 0
  private caretReader: (() => CaretSnapshot | null) | null = null
  private layoutRef: LayoutValue = undefined
  private layoutSnap: Record<string, unknown> | null = null
  dirty = $derived(!!this.draft && !!this.saved && documentChanged(this.draft.document, this.saved.document))

  private timer: ReturnType<typeof setTimeout> | undefined
  private pending: Promise<boolean> | undefined

  private isTextDocument(doc: Document | undefined = this.draft?.document): boolean {
    if (!doc) return false
    return doc.kind !== DocumentKind.DocumentPresentation
      && doc.kind !== DocumentKind.DocumentSpreadsheet
      && doc.kind !== DocumentKind.DocumentDesign
      && doc.kind !== DocumentKind.DocumentCanvas
  }

  private syncUndo() {
    this.canUndo = this.docHistory.canUndo
    this.canRedo = this.docHistory.canRedo
  }

  private load(draft: Draft | null) {
    if (draft?.document.id !== this.draft?.document.id) {
      this.pageSetup = null
      this.view = 'editing'
    }
    // Always clear Docs undo/redo stack on document switch AND on external
    // same-document reloads (AI edits, MCP edits, or version restores).
    this.docHistory.clear()
    this.lastRestore = null
    this.syncUndo()
    this.saved = draft
    this.draft = structuredClone(draft)
    this.layoutRef = undefined
    this.layoutSnap = null
    this.conflict = false
    this.error = ''
  }

  async open(id: string | null, accept?: (document: Document) => boolean) {
    if (!fileEditors.active && (this.draft?.document.id ?? null) === id) return true
    if (!await this.flush()) return false
    if (id && hooks.hasAction('document:beforeOpen')) await this.beforeOpen(id)
    const draft = id ? await readDraft(id) : null
    if (!await this.flush()) return false
    // A remote request can expire or lose its project during either save or the read.
    if (accept && (!draft || !accept(draft.document))) return false
    fileEditors.close()
    const previous = this.draft?.document
    this.load(draft)
    this.revisions = []
    this.revisionDocumentId = null
    if (draft) void hooks.doAction('document:open', pluginDocument(draft.document))
    else if (previous) void hooks.doAction('document:close', pluginDocument(previous))
    return true
  }

  /** A slow plugin may delay opening a document, but never block it. */
  private async beforeOpen(id: string) {
    let timer: ReturnType<typeof setTimeout> | undefined
    await Promise.race([
      hooks.doAction('document:beforeOpen', { id }),
      new Promise<void>(resolve => { timer = setTimeout(resolve, 2000) }),
    ])
    clearTimeout(timer)
  }

  /** Registers a callback so undo/redo can snapshot the live Docs caret position. */
  attachCaretReader(reader: () => CaretSnapshot | null) {
    this.caretReader = reader
    return () => { if (this.caretReader === reader) this.caretReader = null }
  }

  /**
   * Synchronizes a version saved directly by an external view (such as
   * SpreadsheetView) so subsequent snapshot/restore calls use the latest version.
   */
  syncExternalVersion(id: string, version: number, body?: string) {
    if (!Number.isFinite(version) || version <= 0) return
    if (this.saved?.document.id === id && version > this.saved.document.version) {
      this.saved = { ...this.saved, document: { ...this.saved.document, version, body: body ?? this.saved.document.body } }
    }
    if (this.draft?.document.id === id && version > this.draft.document.version) {
      this.draft.document.version = version
      if (body !== undefined) this.draft.document.body = body
    }
  }

  private snapshotLayout(layout: LayoutValue): Record<string, unknown> | null {
    if (layout === this.layoutRef) return this.layoutSnap
    this.layoutRef = layout
    const plain = layout && typeof layout === 'object' ? ($state.snapshot(layout) as LayoutValue) : null
    this.layoutSnap = normalizeLayoutValue(plain)
    return this.layoutSnap
  }

  private currentDocState(caret?: CaretSnapshot | null): DocUndoState | null {
    if (!this.draft) return null
    const doc = this.draft.document
    return {
      title: doc.title,
      body: doc.body,
      layout: this.snapshotLayout(doc.layout),
      direction: modelDirection(doc.direction),
      activeBlock: caret?.activeBlock ?? null,
      caretStart: caret?.caretStart ?? null,
      caretEnd: caret?.caretEnd ?? null,
    }
  }

  editDocument(patch: Partial<Pick<Document, 'title' | 'body' | 'direction' | 'layout'>>, meta?: DocEditMeta) {
    if (!this.draft || this.locked) return
    if (this.isTextDocument() && meta?.recordHistory !== false) {
      const liveCaret = meta?.beforeCaretStart != null && meta?.beforeCaretEnd != null && meta?.activeBlock !== undefined
        ? null
        : this.caretReader?.()
      const before = this.currentDocState({
        activeBlock: meta?.activeBlock ?? liveCaret?.activeBlock ?? null,
        caretStart: meta?.beforeCaretStart ?? liveCaret?.caretStart ?? null,
        caretEnd: meta?.beforeCaretEnd ?? liveCaret?.caretEnd ?? null,
      })
      if (before) {
        const after: DocUndoState = {
          title: 'title' in patch && patch.title !== undefined ? patch.title : before.title,
          body: 'body' in patch && patch.body !== undefined ? patch.body : before.body,
          direction: 'direction' in patch && patch.direction !== undefined ? modelDirection(patch.direction) : before.direction,
          layout: 'layout' in patch ? normalizeLayoutValue(patch.layout) : before.layout,
          activeBlock: meta?.activeBlock ?? before.activeBlock ?? null,
          caretStart: meta?.caretStart ?? before.caretStart ?? null,
          caretEnd: meta?.caretEnd ?? before.caretEnd ?? null,
        }
        if (this.docHistory.record(before, after, { key: meta?.key, boundary: meta?.boundary, bodyEdit: meta?.bodyEdit })) {
          this.syncUndo()
        }
      }
    }
    if ('layout' in patch) {
      this.layoutRef = undefined
      this.layoutSnap = null
    }
    Object.assign(this.draft.document, patch)
    this.schedule()
    if (('title' in patch || 'body' in patch) && hooks.hasAction('document:change')) {
      void hooks.doAction('document:change', pluginDocument(this.draft.document))
    }
  }

  private current(): Snapshot | null {
    if (!this.draft) return null
    const { title, body, layout, direction } = $state.snapshot(this.draft.document) as Document
    return { title, body, layout: normalizeLayoutValue(layout), direction: modelDirection(direction) }
  }

  /** A formatting, block, title, or layout action: applied, saved and undoable. */
  applyChange(change: Partial<Snapshot>, meta?: DocEditMeta): boolean {
    const before = this.current()
    if (!before || this.locked || this.inlinePaused) return false
    const after = { ...before, ...change }
    const afterLayout = normalizeLayoutValue(after.layout)
    if (after.title === before.title && after.body === before.body
        && after.direction === before.direction && sameLayout(afterLayout, before.layout)) return false
    // An empty map removes a stored layout; null would keep it.
    this.editDocument({ ...after, layout: afterLayout ?? {} }, { ...meta, key: '' })
    return true
  }

  /** Merges a patch over edzet_layout, upgrading a classic body to dialect 2 first. */
  patchLayout(patch: Record<string, unknown>, direction?: string): boolean {
    const now = this.current()
    if (!now) return false
    const classic = dialectOf(now.layout) !== 2
    const layout = mergePatch(now.layout ?? {}, classic ? { dialect: 2, ...patch } : patch) as LayoutValue
    return this.applyChange({
      layout, ...(classic && { body: upgrade(now.body).body }),
      ...(direction && { direction: modelDirection(direction) }),
    })
  }

  applyPreset(name: string): boolean {
    const found = preset(name)
    return !!found && this.patchLayout(found.layout, found.direction || undefined)
  }

  /** Undoes the last Docs edit and emits caret restoration metadata. */
  undo(): boolean {
    return this.stepDocHistory('undo')
  }

  /** Redoes the last undone Docs edit and emits caret restoration metadata. */
  redo(): boolean {
    return this.stepDocHistory('redo')
  }

  /** Backward-compatible aliases for callers of the older layout-only undo API. */
  undoChange(): boolean { return this.undo() }
  redoChange(): boolean { return this.redo() }

  private stepDocHistory(direction: 'undo' | 'redo'): boolean {
    if (!this.draft || this.locked || this.inlinePaused || !this.isTextDocument()) return false
    const current = this.currentDocState(this.caretReader?.())
    if (!current) return false
    const target = direction === 'undo' ? this.docHistory.undo(current) : this.docHistory.redo(current)
    if (!target) return false
    this.lastRestore = {
      seq: ++this.restoreSeq,
      activeBlock: target.activeBlock ?? null,
      caretStart: target.caretStart ?? null,
      caretEnd: target.caretEnd ?? null,
    }
    this.editDocument({
      title: target.title,
      body: target.body,
      direction: target.direction,
      layout: target.layout ?? {},
    }, { recordHistory: false })
    this.syncUndo()
    return true
  }

  /** Lets plugins transform the title and body on their way to storage. */
  private async beforeSave(document: Document): Promise<Document> {
    if (!hooks.hasFilter('document:beforeSave')) return document
    const { title, body } = document
    const filtered: unknown = await hooks.applyFilters('document:beforeSave', { title, body }, pluginDocument(document))
    const next = filtered as { title?: unknown; body?: unknown } | null
    return {
      ...document,
      title: typeof next?.title === 'string' ? next.title : title,
      body: typeof next?.body === 'string' ? next.body : body,
    }
  }

  private schedule() {
    clearTimeout(this.timer)
    if (!this.conflict && !this.inlinePaused) this.timer = setTimeout(() => void this.flush(), 550)
  }

  /**
   * A view that edits the open document itself, such as the spreadsheet grid,
   * attaches its own save here so every flush (chat, export, switching
   * documents or vaults) saves its pending edits first. Returns a detach.
   */
  attach(save: () => Promise<boolean>) {
    this.external = save
    return () => { if (this.external === save) this.external = null }
  }

  private external: (() => Promise<boolean>) | null = null

  flush(): Promise<boolean> {
    if (fileEditors.active) return fileEditors.active.save()
    const external = this.external
    if (external) return external().then(saved => saved && this.flushDraft())
    return this.flushDraft()
  }

  private flushDraft(): Promise<boolean> {
    clearTimeout(this.timer)
    if (this.pending) return this.pending
    if (this.conflict) return Promise.resolve(!this.dirty)
    if (this.inlinePaused) return Promise.resolve(!this.dirty)
    if (!this.dirty) return Promise.resolve(true)
    return this.run(async () => {
      while (this.dirty && this.draft && this.saved) {
        const next = $state.snapshot(this.draft) as Draft
        const base = this.saved
        // The classic text is kept as a revision before its first rich save.
        if (dialectOf(next.document.layout) === 2 && dialectOf(base.document.layout) !== 2 && base.document.body.trim()) {
          await writing.CreateSnapshot({ id: base.document.id, version: base.document.version, label: UPGRADE_LABEL, source: RevisionSource.RevisionUser })
        }
        const document = await writing.UpdateDocument(await this.beforeSave(next.document), base.document.version)
        this.accept({ ...base, document }, next)
        void hooks.doAction('document:afterSave', pluginDocument(document))
      }
    })
  }

  private accept(base: Draft, submitted: Draft) {
    this.saved = base
    if (this.draft) {
      const live = documentFields(this.draft.document)
      const sent = documentFields(submitted.document)
      this.layoutRef = undefined
      this.layoutSnap = null
      this.draft.document = { ...base.document,
        title: live.title === sent.title ? base.document.title : live.title,
        body: live.body === sent.body ? base.document.body : live.body,
        direction: live.direction === sent.direction ? base.document.direction : live.direction,
        layout: sameLayout(live.layout, sent.layout) ? base.document.layout : live.layout,
      }
    }
    return base
  }

  private run(action: () => Promise<void>) {
    this.saving = true
    this.error = ''
    this.pending = action().then(() => true, cause => {
      this.error = errorMessage(cause)
      const code = errorCode(cause)
      if (code === 'conflict' || code === 'not_found') this.conflict = true
      return false
    }).finally(() => {
      this.saving = false
      this.pending = undefined
      if (this.dirty && !this.error) this.schedule()
    })
    return this.pending
  }

  /**
   * Brings the open document up to the saved one, never over unsaved edits.
   * Calls may overlap: one whose base was replaced while it read (an earlier
   * reload, a save, or another document) reads again instead of giving up, so
   * a newer version is never dropped.
   */
  async reconcile(id: string, listedVersion?: number, projectId?: string): Promise<void> {
    while (this.draft?.document.id === id) {
      await this.pending
      const base = this.saved
      if (!base || base.document.id !== id) return
      if (listedVersion !== undefined && listedVersion <= base.document.version) return
      const saved = await this.review()
      if (base !== this.saved || this.pending) continue
      const remote = projectId && saved?.document.projectId !== projectId ? null : saved
      if (remote && remote.document.version <= base.document.version) return
      // During an inline run, a newer version with the same saved text (the run's own
      // snapshot, or an event the app caused itself) is adopted as the base, not a conflict.
      if (remote && this.inlinePaused && !this.conflict && !documentChanged(remote.document, base.document)) {
        this.accept(remote, base)
        return
      }
      if (this.dirty || this.conflict || this.inlinePaused) this.conflict = true
      else this.load(remote)
      return
    }
  }

  async review() {
    const id = this.draft?.document.id
    if (!id) return null
    try {
      return await readDraft(id)
    } catch (cause) {
      if (errorCode(cause) === 'not_found') return null
      throw cause
    }
  }

  resolve(remote: Draft | null, keepEdits: boolean) {
    if (remote && remote.document.id !== this.draft?.document.id) return
    if (!keepEdits) {
      this.load(remote)
      return
    }
    if (!remote || !this.draft || !this.saved) return
    const local = $state.snapshot(this.draft) as Draft
    const base = this.saved
    this.load(remote)
    const current = documentFields(local.document)
    const previous = documentFields(base.document)
    this.editDocument({
      ...(current.title !== previous.title && { title: current.title }),
      ...(current.body !== previous.body && { body: current.body }),
      ...(current.direction !== previous.direction && { direction: current.direction }),
      ...(!sameLayout(current.layout, previous.layout) && { layout: current.layout ?? {} }),
    })
  }

  async mutate(action: (document: Document) => Promise<Document | void>, refresh = false) {
    const id = this.draft?.document.id
    if (!await this.flush() || !id || this.saved?.document.id !== id || this.conflict || this.inlinePaused) return false
    return this.mutateSaved(action, refresh)
  }

  async pauseForInline(documentId: string) {
    if (!await this.flush() || this.draft?.document.id !== documentId ||
        this.pending || this.locked || this.conflict || this.inlinePaused) return false
    this.inlinePaused = true
    return true
  }

  applyInline(action: (document: Document) => Promise<Document>) {
    if (!this.inlinePaused || this.conflict) return Promise.resolve(false)
    return this.mutateSaved(action, false)
  }

  resumeAfterInline() {
    this.inlinePaused = false
    if (this.dirty) this.schedule()
  }

  private async mutateSaved(action: (document: Document) => Promise<Document | void>, refresh: boolean) {
    const base = this.saved
    if (!base || this.pending || this.locked) return false
    this.locked = true
    try {
      return await this.run(async () => {
        const result = await action(base.document)
        if (refresh && result) this.load(await readDraft(result.id))
        else if (result) this.accept({ ...base, document: result }, base)
      })
    } finally {
      this.locked = false
    }
  }

  async listRevisions() {
    const id = this.draft?.document.id
    if (!id) return
    this.revisionDocumentId = id
    const revisions = await writing.ListRevisionSummaries(id)
    if (this.draft?.document.id === id) this.revisions = revisions ?? []
  }

  async snapshot(label: string) {
    const saved = await this.mutate(async ({ id, version }) => {
      await writing.CreateSnapshot({ id, version, label, source: RevisionSource.RevisionUser })
    })
    if (saved) await this.listRevisions()
    return saved
  }

  async restore(revisionId: string) {
    const restored = await this.mutate(({ id, version }) => writing.RestoreRevision({ id, version, revisionId }), true)
    if (restored) await this.listRevisions()
    return restored
  }
}

export const editor = new Editor()
