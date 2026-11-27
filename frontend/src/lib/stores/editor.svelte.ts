import { errorCode, errorMessage } from '../api/errors'
import { type Draft, readDraft, writing } from '../api/writing'
import { RevisionSource, SectionKind, type Document, type LetterMetadata, type Revision, type Section, type StoryOutline } from '../api/workspace'

const changed = (a: unknown, b: unknown) => JSON.stringify(a) !== JSON.stringify(b)
const documentFields = ({ title, body, styleId }: Document) => ({ title, body, styleId })
const sectionFields = ({ title, body }: Section) => ({ title, body })

class Editor {
  draft = $state<Draft | null>(null)
  private saved = $state.raw<Draft | null>(null)
  conflict = $state(false)
  error = $state('')
  saving = $state(false)
  locked = $state(false)
  revisions = $state<Revision[]>([])
  revisionDocumentId: string | null = null
  sectionId = $state<string | null>(null)
  section = $derived(this.draft?.sections.find(item => item.id === this.sectionId))
  dirty = $derived.by(() => {
    if (!this.draft || !this.saved) return false
    return changed(documentFields(this.draft.document), documentFields(this.saved.document))
      || changed(this.draft.letter, this.saved.letter)
      || changed(this.draft.outline, this.saved.outline)
      || changed(this.draft.sections.map(sectionFields), this.saved.sections.map(sectionFields))
  })

  private timer: ReturnType<typeof setTimeout> | undefined
  private pending: Promise<boolean> | undefined
  private generation = 0

  private load(draft: Draft | null) {
    const sameDocument = draft?.document.id === this.draft?.document.id
    const sectionId = sameDocument ? this.sectionId : null
    this.saved = draft
    this.draft = structuredClone(draft)
    this.sectionId = draft?.sections.some(section => section.id === sectionId) ? sectionId : null
    this.conflict = false
    this.error = ''
    this.generation++
  }

  async open(id: string | null) {
    if ((this.draft?.document.id ?? null) === id) return true
    if (!await this.flush()) return false
    const draft = id ? await readDraft(id) : null
    if (!await this.flush()) return false
    this.load(draft)
    this.revisions = []
    this.revisionDocumentId = null
    return true
  }

  editDocument(patch: Partial<Pick<Document, 'title' | 'body' | 'styleId'>>) {
    if (!this.draft || this.locked) return
    Object.assign(this.draft.document, patch)
    this.schedule()
  }

  editLetter(patch: Partial<LetterMetadata>) {
    if (!this.draft?.letter || this.locked) return
    Object.assign(this.draft.letter, patch)
    this.schedule()
  }

  editOutline(patch: Partial<StoryOutline>) {
    if (!this.draft?.outline || this.locked) return
    Object.assign(this.draft.outline, patch)
    this.schedule()
  }

  editSection(patch: Partial<Pick<Section, 'title' | 'body'>>) {
    if (!this.section || this.locked) return
    Object.assign(this.section, patch)
    this.schedule()
  }

  private schedule() {
    clearTimeout(this.timer)
    if (!this.conflict) this.timer = setTimeout(() => void this.flush(), 550)
  }

  flush(): Promise<boolean> {
    clearTimeout(this.timer)
    if (this.pending) return this.pending
    if (this.conflict) return Promise.resolve(false)
    if (!this.dirty) return Promise.resolve(true)
    return this.run(async () => {
      while (this.dirty && this.draft && this.saved) {
        const next = $state.snapshot(this.draft) as Draft
        let base = this.saved
        if (changed(documentFields(next.document), documentFields(base.document))) {
          const document = await writing.UpdateDocument(next.document, base.document.version)
          base = this.accept({ ...base, document }, next)
        }
        if (next.letter && changed(next.letter, base.letter)) {
          const document = await writing.UpdateLetter(next.letter, base.document.version)
          base = this.accept({ ...base, document, letter: next.letter }, base)
        }
        if (next.outline && changed(next.outline, base.outline)) {
          const document = await writing.UpdateOutline(next.outline, base.document.version)
          base = this.accept({ ...base, document, outline: next.outline }, base)
        }
        for (const section of next.sections) {
          const previous = base.sections.find(item => item.id === section.id)
          if (!previous || !changed(sectionFields(section), sectionFields(previous))) continue
          const document = await writing.UpdateSection(section, base.document.version)
          base = this.accept({
            ...base, document,
            sections: base.sections.map(item => item.id === section.id ? section : item),
          }, base)
        }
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
        styleId: live.styleId === sent.styleId ? base.document.styleId : live.styleId,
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

  async reconcile(id: string, listedVersion?: number) {
    if (this.draft?.document.id !== id) return
    await this.pending
    const base = this.saved
    const generation = this.generation
    if (!base || base.document.id !== id) return
    if (listedVersion !== undefined && listedVersion <= base.document.version) return
    const remote = await this.review()
    if (generation !== this.generation) return
    if (base !== this.saved || this.pending) {
      await this.reconcile(id, listedVersion)
      return
    }
    if (remote && remote.document.version <= base.document.version) return
    if (this.dirty || this.conflict) this.conflict = true
    else this.load(remote)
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
    if (local.sections.some(section => {
      const original = base.sections.find(item => item.id === section.id)
      return original && changed(sectionFields(original), sectionFields(section))
        && !remote.sections.some(item => item.id === section.id)
    })) {
      throw new Error('An edited chapter was deleted. Copy your text before reloading.')
    }
    this.load(remote)
    const patch = <T extends object>(current: T, original: T): Partial<T> =>
      Object.fromEntries(Object.entries(current).filter(([key, value]) => value !== original[key as keyof T])) as Partial<T>

    this.editDocument(patch(documentFields(local.document), documentFields(base.document)))
    if (local.letter && base.letter) this.editLetter(patch(local.letter, base.letter))
    if (local.outline && base.outline) this.editOutline(patch(local.outline, base.outline))
    for (const section of local.sections) {
      const target = this.draft?.sections.find(item => item.id === section.id)
      const original = base.sections.find(item => item.id === section.id)
      if (target && original) Object.assign(target, patch(sectionFields(section), sectionFields(original)))
    }
    this.schedule()
  }

  async mutate(action: (document: Document) => Promise<Document | void>, refresh = false) {
    if (!await this.flush() || !this.saved || this.pending) return false
    const base = this.saved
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

  async addSection(title: string, kind = SectionKind.SectionChapter) {
    let id = ''
    const added = await this.mutate(async document => {
      const { section, document: updated } = await writing.CreateSection({
        id: '', documentId: document.id, kind, title, body: '', createdAt: '', updatedAt: '',
        deletedAt: null, position: Math.max(-1, ...(this.draft?.sections.map(item => item.position) ?? [])) + 1,
      }, document.version)
      id = section.id
      return updated
    }, true)
    if (added) this.sectionId = id
    return added
  }

  async listRevisions() {
    const id = this.draft?.document.id
    if (!id) return
    this.revisionDocumentId = id
    const revisions = await writing.ListRevisions(id)
    if (this.draft?.document.id === id) this.revisions = revisions ?? []
  }

  async snapshot(label: string) {
    await this.mutate(async ({ id, version }) => {
      await writing.CreateSnapshot({ id, version, label, source: RevisionSource.RevisionUser })
    })
    await this.listRevisions()
  }

  async restore(revisionId: string) {
    const restored = await this.mutate(({ id, version }) => writing.RestoreRevision({ id, version, revisionId }), true)
    await this.listRevisions()
    return restored
  }
}

export const editor = new Editor()
