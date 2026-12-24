import * as api from '../../../bindings/edzet/internal/desktop/designservice'
import type { DesignDocument, DesignImageOutput } from '../../../bindings/edzet/internal/app/models'
import { workspace } from '../api/workspace'
import { readMediaBase64 } from '../media'
import { errorMessage } from '../api/errors'
import { isFocusInChat } from '../ai/chatFocus'
import { editor } from '../stores/editor.svelte'
import { ancestors, newLayer, uid } from './shapes'
import type { Layer, Scene, Op, Kind, Finding, Effects } from './types'

export class DesignEditor {
  constructor(readonly id: string) {}
  scene = $state.raw<Scene>()
  version = $state(0)
  selected = $state.raw<string[]>([])
  current = $derived(this.scene?.layers.find((l) => l.id === this.selected.at(-1)))
  readOnly = $state(false)
  busy = $state(false)
  error = $state('')
  safe = $state(false)
  layers = $state(true)
  splitLayer = $state('')
  exporting = $state(false)
  effectPreview = $state.raw<{ id: string; effects: Effects }>()
  editing = $state('')
  zoom = $state(1)
  pan = $state({ x: 0, y: 0 })
  history = $state.raw<Op[][]>([])
  future = $state.raw<Op[][]>([])
  findings = $state.raw<Finding[] | null>(null)
  private clipboard: Layer[] = []
  private tail: Promise<void> = Promise.resolve()
  private queued = 0
  private wanted = ''
  private flushing = false
  private pendingReload = false
  get locked() {
    return this.readOnly || !this.scene
  }
  private install(doc: DesignDocument) {
    this.scene = doc.scene
    this.version = doc.version
    this.selected = this.selected.filter((id) => this.scene?.layers.some((l) => l.id === id))
    this.findings = null
    editor.syncExternalVersion(
      this.id,
      doc.version,
      '```edzet-design\n' + JSON.stringify(doc.scene, null, 2) + '\n```\n',
    )
    if (this.wanted) this.focusLayer(this.wanted)
  }
  focusLayer(id: string) {
    this.wanted = id
    if (this.scene?.layers.some((l) => l.id === id)) {
      this.selected = [id]
      this.fit()
      this.wanted = ''
      return true
    }
    return false
  }
  fit() {
    this.zoom = 1
    this.pan = { x: 0, y: 0 }
  }
  async flush() {
    this.flushing = true
    try {
      const active = document.activeElement
      if (
        active instanceof HTMLElement &&
        !isFocusInChat(active) &&
        (active instanceof HTMLTextAreaElement ||
          active instanceof HTMLInputElement ||
          active instanceof HTMLSelectElement) &&
        active.closest('.design, .inspector')
      ) {
        active.blur()
      }
    } finally {
      this.flushing = false
    }
    const pending = this.busy
    await this.tail
    return !pending || !this.error
  }
  async load() {
    if (this.editing) {
      this.pendingReload = true
      return
    }
    try {
      const doc = await api.GetDesign(this.id)
      if (doc.version > this.version && !this.busy && !this.editing) {
        this.install(doc)
        this.history = []
        this.future = []
        this.error = ''
        this.pendingReload = false
      }
    } catch (e) {
      this.error = errorMessage(e)
    }
  }
  finishEditing() {
    if (this.pendingReload && !this.editing && !this.busy) {
      this.pendingReload = false
      void this.load()
    }
  }
  private enqueue(
    call: () => PromiseLike<DesignDocument>,
    mode: 'undo' | 'redo' | 'edit' = 'edit',
    selection?: string[],
  ) {
    if (!this.scene || (this.readOnly && !this.flushing)) return
    this.busy = true
    this.queued++
    this.tail = this.tail
      .then(async () => {
        const doc = await call()
        this.install(doc)
        if (selection) this.selected = selection
        if (mode === 'undo') {
          this.history = this.history.slice(0, -1)
          this.future = [...this.future, doc.inverse ?? []]
        } else {
          this.history = [...this.history.slice(-39), doc.inverse ?? []]
          this.future = mode === 'redo' ? this.future.slice(0, -1) : []
        }
        this.error = ''
      })
      .catch((e) => {
        this.error = errorMessage(e)
      })
      .finally(() => {
        this.busy = --this.queued > 0
      })
    return this.tail
  }
  async applyImage(version: number, id: string, output: DesignImageOutput) {
    if (this.locked || this.busy || this.version !== version || this.current?.id !== id)
      throw new Error('The design changed. Generate a fresh preview.')
    await this.enqueue(() => api.ApplyDesignImages(this.id, id, version, output))
    if (this.error) throw new Error(this.error)
    if (output.mode !== 'replace' && this.scene) {
      const index = this.scene.layers.findIndex((l) => l.id === id)
      if (index >= 0 && this.scene.layers[index + 1]) this.selected = [this.scene.layers[index + 1].id]
    }
  }
  // Merge at execution time so rapid changes don't overwrite pending sliders.
  patchEffects(id: string, patch: Partial<Effects>) {
    return this.enqueue(() => {
      const effects = { ...this.scene?.layers.find((l) => l.id === id)?.effects, ...patch }
      return api.ApplyDesignOps(this.id, this.version, [{ op: 'update_layer', id, patch: { effects } }])
    })
  }
  async maskEdit(version: number, call: () => PromiseLike<DesignDocument>) {
    if (this.locked || this.busy || this.version !== version)
      throw new Error('The design changed. Reopen the mask controls and try again.')
    await this.enqueue(call)
    if (this.error) throw new Error(this.error)
  }
  run(ops: Op[], selection?: string[]) {
    if (ops.length) return this.enqueue(() => api.ApplyDesignOps(this.id, this.version, ops), 'edit', selection)
  }
  undo(redo = false) {
    const ops = (redo ? this.future : this.history).at(-1)
    if (ops && !this.busy)
      return this.enqueue(() => api.ApplyDesignOps(this.id, this.version, ops), redo ? 'redo' : 'undo')
  }
  resize(preset: string, w = 0, h = 0) {
    this.fit()
    return this.enqueue(() => api.ResizeDesign(this.id, this.version, preset, w, h))
  }
  async lint() {
    try {
      const v = this.version
      const findings = await api.LintDesign(this.id)
      if (v === this.version) this.findings = findings ?? []
    } catch (e) {
      this.error = errorMessage(e)
    }
  }
  context(ids: string[]) {
    return this.enqueue(() => api.SetDesignContextDocs(this.id, this.version, ids))
  }
  select(id: string, multi = false) {
    this.selected = !id
      ? []
      : multi
        ? this.selected.includes(id)
          ? this.selected.filter((x) => x !== id)
          : [...this.selected, id]
        : [id]
  }
  patch(patch: Record<string, unknown>, id = this.current?.id) {
    if (id) return this.run([{ op: 'update_layer', id, patch }])
  }
  art(patch: Record<string, unknown>) {
    return this.run([{ op: 'update_artboard', patch }])
  }
  add(kind: Kind, props: Partial<Layer> = {}) {
    if (this.locked || !this.scene) return
    const layer = { ...newLayer(kind, this.scene.artboard), ...props }
    return this.run([{ op: 'add_layer', layer }], [layer.id])
  }
  async upload(file: File) {
    if (this.locked || !file.type.startsWith('image/')) return
    try {
      const src = await workspace.ImportMediaBytes(file.name || 'paste.png', await readMediaBase64(file))
      await this.add('image', { src, name: file.name })
    } catch (e) {
      this.error = errorMessage(e)
    }
  }
  movable() {
    const layers = this.scene?.layers ?? []
    return layers.filter(
      (l) =>
        this.selected.includes(l.id) &&
        !l.locked &&
        !ancestors(l, layers).some((p) => p.locked || this.selected.includes(p.id)),
    )
  }
  move(dx: number, dy: number) {
    return this.run(
      this.movable().map((l) => ({ op: 'update_layer', id: l.id, patch: { x: l.x + dx, y: l.y + dy } })),
    )
  }
  delete() {
    const ids = this.movable().map((l) => l.id)
    if (ids.length) return this.run([{ op: 'delete_layers', ids }], [])
  }
  group() {
    const ids = this.movable().map((l) => l.id)
    if (ids.length === 1 && this.selected.length === 1 && this.current?.kind === 'group')
      return this.run([{ op: 'ungroup_layer', id: this.current.id }], [])
    if (ids.length < 2) return
    const id = uid()
    return this.run([{ op: 'group_layers', id, ids }], [id])
  }
  copy() {
    const layers = this.scene?.layers ?? []
    this.clipboard = layers.filter(
      (l) => this.selected.includes(l.id) || ancestors(l, layers).some((p) => this.selected.includes(p.id)),
    )
  }
  paste() {
    const ids = new Map(this.clipboard.map((l) => [l.id, uid()]))
    return this.run(
      this.clipboard.map((l) => ({
        op: 'add_layer',
        layer: {
          ...l,
          id: ids.get(l.id),
          parentId: ids.get(l.parentId || ''),
          x: l.x + 24,
          y: l.y + 24,
          locked: false,
        },
      })),
      this.clipboard.filter((l) => !ids.has(l.parentId || '')).map((l) => ids.get(l.id)!),
    )
  }
}
