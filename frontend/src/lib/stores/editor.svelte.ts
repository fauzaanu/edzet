import { errorCode, errorMessage } from '../api/errors'
import { type Draft, readDraft, writing } from '../api/writing'
import { DocumentDirection, RevisionSource, type Document, type Revision } from '../api/workspace'
import { normalizeDocumentDirection } from '../editor/direction'
import { dialectOf, mergePatch } from '../docmodel/layout'
import { preset } from '../docmodel/schema'
import { upgrade } from '../docmodel/upgrade'
import { hooks, pluginDocument } from '../plugins/core.svelte'

const modelDirection = (value: string | undefined) => normalizeDocumentDirection(value) as DocumentDirection
const documentFields = ({ title, body, direction, layout }: Document) => ({
  title, body, direction: modelDirection(direction), layout,
})

type LayoutValue = Document['layout']

/** Deep equality of two stored layouts, without building strings. */
export function sameLayout(a: unknown, b: unknown): boolean {
  if (a === b || (a == null && b == null)) return true
  if (!a || !b || typeof a !== 'object' || typeof b !== 'object') return false
  const keys = Object.keys(a)
  return keys.length === Object.keys(b).length &&
    keys.every(key => key in b && sameLayout((a as Record<string, unknown>)[key], (b as Record<string, unknown>)[key]))
}

export type PageSetupTab = 'page' | 'type' | 'styles' | 'header' | 'numbering'
type Snapshot = { body: string; layout: LayoutValue; direction: DocumentDirection }
const HISTORY_LIMIT = 100
const UPGRADE_LABEL = 'Before format upgrade'

/**
 * Whether two documents differ in a field the editor saves. It compares the
 * three fields directly and stops at the first difference, so a keystroke in a
 * long document allocates nothing.
 */
export function documentChanged(a: Document, b: Document): boolean {
  return a.title !== b.title || a.body !== b.body
    || modelDirection(a.direction) !== modelDirection(b.direction)
    || !sameLayout(a.layout, b.layout)
}

class Editor {
  draft = $state<Draft | null>(null)
  private saved = $state.raw<Draft | null>(null)
  conflict = $state(false)
  error = $state('')
  saving = $state(false)
  locked = $state(false)
  inlinePaused = $state(false)
  revisions = $state<Revision[]>([])
  revisionDocumentId: string | null = null
  /** The open Page & Styles tab, or null while the dialog is closed. */
  pageSetup = $state<PageSetupTab | null>(null)
  /** The exact page preview replaces the canvas. */
  pagesView = $state(false)
  // Block and layout actions, so each one undoes in one step.
  private past: { before: Snapshot; after: Snapshot }[] = []
  private future: { before: Snapshot; after: Snapshot }[] = []
  dirty = $derived(!!this.draft && !!this.saved && documentChanged(this.draft.document, this.saved.document))

  private timer: ReturnType<typeof setTimeout> | undefined
  private pending: Promise<boolean> | undefined

  private load(draft: Draft | null) {
    if (draft?.document.id !== this.draft?.document.id) {
      this.past = []
      this.future = []
      this.pageSetup = null
      this.pagesView = false
    }
    this.saved = draft
    this.draft = structuredClone(draft)
    this.conflict = false
    this.error = ''
  }

  async open(id: string | null) {
    if ((this.draft?.document.id ?? null) === id) return true
    if (!await this.flush()) return false
    if (id && hooks.hasAction('document:beforeOpen')) await this.beforeOpen(id)
    const draft = id ? await readDraft(id) : null
    if (!await this.flush()) return false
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

  editDocument(patch: Partial<Pick<Document, 'title' | 'body' | 'direction' | 'layout'>>) {
    if (!this.draft || this.locked) return
    Object.assign(this.draft.document, patch)
    this.schedule()
    if (('title' in patch || 'body' in patch) && hooks.hasAction('document:change')) {
      void hooks.doAction('document:change', pluginDocument(this.draft.document))
    }
  }

  private current(): Snapshot | null {
    if (!this.draft) return null
    const { body, layout, direction } = $state.snapshot(this.draft.document) as Document
    return { body, layout: layout ?? null, direction: modelDirection(direction) }
  }

  /** A formatting, block or layout action: applied, saved and undoable. */
  applyChange(change: Partial<Snapshot>): boolean {
    const before = this.current()
    if (!before || this.locked || this.inlinePaused) return false
    const after = { ...before, ...change }
    if (after.body === before.body && after.direction === before.direction && sameLayout(after.layout, before.layout)) return false
    this.past.push({ before, after })
    if (this.past.length > HISTORY_LIMIT) this.past.shift()
    this.future = []
    // An empty map removes a stored layout; null would keep it.
    this.editDocument({ ...after, layout: after.layout ?? {} })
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

  /**
   * Reverts the last block or layout action while the document still is as
   * that action left it. False means the text field's own undo should run.
   */
  undoChange(): boolean {
    return this.step(this.past, this.future, 'after', 'before')
  }

  redoChange(): boolean {
    return this.step(this.future, this.past, 'before', 'after')
  }

  private step(from: { before: Snapshot; after: Snapshot }[], to: typeof from, expect: 'before' | 'after', restore: 'before' | 'after') {
    const entry = from.at(-1)
    const now = this.current()
    if (!entry || !now || this.locked || this.inlinePaused) return false
    const wanted = entry[expect]
    if (now.body !== wanted.body || !sameLayout(now.layout ?? {}, wanted.layout ?? {})) return false
    from.pop()
    to.push(entry)
    this.editDocument({ ...entry[restore], layout: entry[restore].layout ?? {} })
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
    const external = this.external
    if (external) return external().then(saved => saved && this.flushDraft())
    return this.flushDraft()
  }

  private flushDraft(): Promise<boolean> {
    clearTimeout(this.timer)
    if (this.pending) return this.pending
    if (this.conflict) return Promise.resolve(false)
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
    if (!await this.flush() || !id || this.saved?.document.id !== id || this.inlinePaused) return false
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
    const revisions = await writing.ListRevisions(id)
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
