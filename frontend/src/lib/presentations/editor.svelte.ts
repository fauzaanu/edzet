import { History } from './history'
import {
  deleteSlide, describeSlide, duplicateSlide, insertSlide, moveSlide, newId, newSlide, normalize, parse, patchSlide, resolved, serialize, syncThemeV1,
  type BackgroundValue, type Deck, type LayoutDef, type ResolvedElement, type Section, type Slide, type SlideElement, type Theme,
} from './deck'
import { isV2Archetype, lookupLayout, resolveLayout } from './layout'
import type { PluginSlide, SlideInput, SlidePatch, SlidesBridge } from '../plugins/editorBridge'

export type DeckView = 'edit' | 'sorter' | 'source'

/**
 * The open deck: its parsed model, the slide and element in focus, and undo
 * history. Every edit serializes the deck and hands the body to `save`,
 * which goes through the document editor's revision-checked autosave.
 */
export interface CommitOptions {
  /** Skip full-deck normalize() when mutating an existing valid slide/element property. */
  skipNormalize?: boolean
  /** Slide ID affected by this edit, for incremental per-slide check caching. */
  slideId?: string
  /** Coalesce full-deck serialize() + save() on a short debounce for rapid typing edits. */
  deferSerialize?: boolean
}

export class DeckEditor {
  documentId = $state<string | null>(null)
  deck = $state<Deck>({ settings: parse('').settings, slides: [] })
  current = $state(0)
  selected = $state<string | null>(null)
  view = $state<DeckView>('edit')
  /** The master being edited in place of the slide, if any. */
  master = $state<string | null>(null)
  error = $state('')
  canUndo = $state(false)
  canRedo = $state(false)
  /** Monotonic revision bumped on every committed edit or load. */
  revision = $state(0)
  /** Monotonic revision bumped when deck-wide settings (theme, masters, sections, size) or slide list change. */
  globalRevision = $state(0)
  private history: History<string>
  private body = ''
  private dirtyBody = false
  private serializeTimer: ReturnType<typeof setTimeout> | undefined
  private slideVersions = new Map<string, number>()

  constructor(private save: (body: string) => void, now?: () => number) {
    this.history = new History<string>(100, 800, now)
  }

  slideVersion = (slideId: string): number => this.slideVersions.get(slideId) ?? 0

  private bumpRevision(slideId?: string) {
    if (slideId) {
      this.slideVersions.set(slideId, (this.slideVersions.get(slideId) ?? 0) + 1)
    } else {
      this.globalRevision++
    }
    this.revision++
  }

  private scheduleSerialize() {
    if (this.serializeTimer !== undefined) clearTimeout(this.serializeTimer)
    const timer = setTimeout(() => {
      this.serializeTimer = undefined
      this.flush()
    }, 150)
    if (typeof timer === 'object' && timer && 'unref' in timer) {
      ;(timer as { unref?: () => void }).unref?.()
    }
    this.serializeTimer = timer
  }

  /** Synchronously serializes any pending debounced edit and hands it to `save`. */
  flush(): string {
    if (this.serializeTimer !== undefined) {
      clearTimeout(this.serializeTimer)
      this.serializeTimer = undefined
    }
    if (!this.dirtyBody) return this.body
    this.dirtyBody = false
    const body = serialize(this.deck)
    if (body !== this.body) {
      this.body = body
      this.save(body)
    }
    return this.body
  }

  /** Flushes pending edits and cancels timers when unmounting. */
  dispose() {
    this.flush()
  }

  get slide(): Slide | undefined { return this.deck.slides[this.current] }

  get element(): SlideElement | undefined {
    if (this.master) {
      return this.deck.settings.masters[this.master]?.elements.find(el => el.id === this.selected)
    }
    const slide = this.slide
    if (!slide || !this.selected) return undefined
    const explicit = slide.elements.find(el => el.id === this.selected)
    if (explicit) return explicit
    return this.resolve(slide).find(el => el.id === this.selected && !el.master)
  }

  /** The elements to draw for a slide, with master placeholders or v2 layout slots resolved. */
  resolve(slide: Slide): ResolvedElement[] {
    const hasSlots = !!(slide.slots && Object.keys(slide.slots).length)
    if (hasSlots || isV2Archetype(slide.layout, this.deck.settings.layouts)) {
      return resolveLayout(this.deck, slide, this.deck.settings.layouts)
    }
    return resolved(this.deck, slide)
  }

  /**
   * Loads a stored body. The deck's own last save is ignored so typing never
   * reloads under the cursor; anything else (an AI or MCP edit, a restore)
   * replaces the deck and keeps the slide position.
   */
  load(documentId: string, body: string) {
    if (documentId === this.documentId && body === this.body) return
    if (this.serializeTimer !== undefined) {
      clearTimeout(this.serializeTimer)
      this.serializeTimer = undefined
    }
    this.dirtyBody = false
    const switched = documentId !== this.documentId
    try {
      this.deck = parse(body)
      this.error = ''
    } catch (cause) {
      this.error = cause instanceof Error ? cause.message : String(cause)
      return
    }
    this.body = body
    this.documentId = documentId
    // Clear undo history on document switch AND on external same-document reloads
    // (AI edits, MCP edits, or version restores) so Cmd+Z never jumps over them.
    this.history.clear()
    this.slideVersions.clear()
    if (switched) {
      this.current = 0
      this.selected = null
      this.master = null
      this.view = 'edit'
    }
    this.current = Math.max(0, Math.min(this.current, this.deck.slides.length - 1))
    if (this.selected && !this.element) this.selected = null
    this.globalRevision++
    this.revision++
    this.sync()
  }

  /** The stored body of the deck, flushing any pending debounced serialization. */
  get source() { return this.flush() }

  /** Applies an edit, records it for undo and saves the deck. */
  commit(edit: (deck: Deck) => void, key = '', options?: CommitOptions) {
    if (options?.deferSerialize && key !== '') {
      const merges = this.history.willMerge(key)
      const before = merges ? this.body : this.flush()
      try {
        edit(this.deck)
        if (!options.skipNormalize) normalize(this.deck)
      } catch (cause) {
        this.error = cause instanceof Error ? cause.message : String(cause)
        this.deck = parse(before)
        this.dirtyBody = false
        this.globalRevision++
        this.revision++
        return false
      }
      this.history.record(before, key)
      this.dirtyBody = true
      this.error = ''
      this.bumpRevision(options.slideId)
      this.sync()
      this.scheduleSerialize()
      return true
    }

    const before = this.flush()
    try {
      edit(this.deck)
      if (!options?.skipNormalize) normalize(this.deck)
    } catch (cause) {
      this.error = cause instanceof Error ? cause.message : String(cause)
      this.deck = parse(before)
      this.globalRevision++
      this.revision++
      return false
    }
    const body = serialize(this.deck)
    if (body === before) return false
    this.history.record(before, key)
    this.body = body
    this.error = ''
    this.bumpRevision(options?.slideId)
    this.sync()
    this.save(body)
    return true
  }

  undo() { this.restore(this.history.undo(this.flush())) }
  redo() { this.restore(this.history.redo(this.flush())) }

  private restore(body: string | undefined) {
    if (body === undefined) return
    if (this.serializeTimer !== undefined) {
      clearTimeout(this.serializeTimer)
      this.serializeTimer = undefined
    }
    this.dirtyBody = false
    this.deck = parse(body)
    this.body = body
    this.slideVersions.clear()
    this.current = Math.max(0, Math.min(this.current, this.deck.slides.length - 1))
    if (this.selected && !this.element) this.selected = null
    this.globalRevision++
    this.revision++
    this.sync()
    this.save(body)
  }

  private sync() {
    this.canUndo = this.history.canUndo
    this.canRedo = this.history.canRedo
  }

  /**
   * What plugins read and change of the open deck. Changes are ordinary
   * edits: one undo step each, saved through the same autosave, and refused
   * while `locked` says the deck is held (an AI run, a conflict, a switch).
   */
  bridge(locked: () => boolean): SlidesBridge {
    const editor = this
    const describe = (index: number): PluginSlide | null => {
      const slide = editor.deck.slides[index]
      return slide ? describeSlide(slide, index) : null
    }
    const find = (ref: number | string) => typeof ref === 'number' ? (editor.deck.slides[ref] ? ref : -1)
      : editor.deck.slides.findIndex(slide => slide.id === ref)
    return {
      get documentId() { return editor.documentId ?? '' },
      getActiveSlide: () => describe(editor.current),
      getSlides: () => editor.deck.slides.map((slide, index) => describeSlide(slide, index)),
      insertSlide(input: SlideInput, position?: number) {
        if (locked() || !editor.documentId) return null
        let index = -1
        const done = editor.commit(deck => {
          const slide = newSlide(deck, typeof input.layout === 'string' ? input.layout : 'title-content')
          patchSlide(slide, { title: input.title, body: input.body, notes: input.notes })
          index = insertSlide(deck, slide, position === undefined ? editor.current + 1 : position)
        })
        if (!done) return null
        editor.go(index)
        return describe(index)
      },
      updateSlide(ref: number | string, patch: SlidePatch) {
        if (locked() || !editor.documentId) return false
        const index = find(ref)
        if (index < 0) return false
        return editor.commit(deck => patchSlide(deck.slides[index], patch))
      },
    }
  }

  go(index: number) {
    if (!this.deck.slides.length) return
    const next = Math.max(0, Math.min(index, this.deck.slides.length - 1))
    if (next !== this.current) this.selected = null
    this.current = next
    this.master = null
  }

  addSlide(layout = 'title-content') {
    let index = -1
    if (this.commit(deck => { index = insertSlide(deck, newSlide(deck, layout), this.current + 1) })) this.go(index)
  }

  duplicate(index = this.current) {
    let copy = -1
    if (this.commit(deck => { copy = duplicateSlide(deck, index) })) this.go(copy)
  }

  remove(index = this.current) {
    if (!this.deck.slides[index]) return
    this.commit(deck => deleteSlide(deck, index))
    this.current = Math.max(0, Math.min(index, this.deck.slides.length - 1))
    this.selected = null
  }

  move(from: number, to: number) {
    let target = from
    if (this.commit(deck => { target = moveSlide(deck, from, to) })) this.current = target
  }

  private isDeclarativeSlide(deck: Deck, slide: Slide): boolean {
    return Boolean((slide.slots && Object.keys(slide.slots).length) || isV2Archetype(slide.layout, deck.settings.layouts))
  }

  private cloneResolvedAsElement(el: ResolvedElement, pinned = true): SlideElement {
    const copy: SlideElement & { master?: boolean } = JSON.parse(JSON.stringify(el))
    delete copy.master
    if (pinned) copy.pinned = true
    return copy
  }

  private materializeSlide(deck: Deck, slide: Slide): SlideElement[] {
    const resolvedEls = resolveLayout(deck, slide, deck.settings.layouts)
      .filter(el => !el.master)
      .map(el => this.cloneResolvedAsElement(el, false))
    slide.elements = resolvedEls
    delete slide.slots
    slide.layout = 'blank'
    return slide.elements
  }

  private materializeDirectSlot(deck: Deck, slide: Slide, id: string): SlideElement | undefined {
    const found = resolveLayout(deck, slide, deck.settings.layouts).find(el => el.id === id && !el.master)
    if (!found) return undefined
    const copy = this.cloneResolvedAsElement(found, true)
    slide.elements.push(copy)
    if (slide.slots) {
      const nextSlots = { ...slide.slots }
      delete nextSlots[id]
      if (Object.keys(nextSlots).length) slide.slots = nextSlots
      else delete slide.slots
    }
    return copy
  }

  private tryPatchSlotContent(deck: Deck, slide: Slide, id: string, patch: Partial<SlideElement>): boolean {
    const def = lookupLayout(slide.layout, deck.settings.layouts)
    const keys = Object.keys(patch)
    if (!keys.length) return true

    // Pure text edit (non-empty: clearing to "" materializes so inline editing doesn't lose the box).
    if (keys.length === 1 && keys[0] === 'text' && typeof patch.text === 'string' && patch.text.length > 0) {
      if (def?.id === 'agenda' && id === 'items') {
        const lines = patch.text
          .split('\n')
          .map(line => line.replace(/^\s*\d+\.\s*/, '').trim())
          .filter(Boolean)
        if (!lines.length) return false
        const nextSlots: Record<string, unknown> = { ...(slide.slots ?? {}), items: lines }
        delete nextSlots.sections
        slide.slots = nextSlots
        return true
      }
      if (def?.slots[id]?.type === 'text' || (slide.slots && typeof slide.slots[id] === 'string')) {
        slide.slots = { ...(slide.slots ?? {}), [id]: patch.text }
        return true
      }
      const cardMatch = /^card-(\d+)-(title|body)$/.exec(id)
      if (cardMatch && Array.isArray(slide.slots?.cards)) {
        const idx = Number(cardMatch[1]) - 1
        const field = cardMatch[2]
        if (idx >= 0 && idx < slide.slots.cards.length) {
          const cards = JSON.parse(JSON.stringify(slide.slots.cards)) as unknown[]
          const existing = cards[idx]
          const cardObj: Record<string, unknown> = existing && typeof existing === 'object'
            ? (existing as Record<string, unknown>)
            : { title: typeof existing === 'string' ? existing : '' }
          cardObj[field] = patch.text
          cards[idx] = cardObj
          slide.slots = { ...slide.slots, cards }
          return true
        }
      }
      const stepMatch = /^step-(\d+)-(date|title|detail)$/.exec(id)
      if (stepMatch && Array.isArray(slide.slots?.steps)) {
        const idx = Number(stepMatch[1]) - 1
        const field = stepMatch[2]
        if (idx >= 0 && idx < slide.slots.steps.length) {
          const steps = JSON.parse(JSON.stringify(slide.slots.steps)) as unknown[]
          const existing = steps[idx]
          const stepObj: Record<string, unknown> = existing && typeof existing === 'object'
            ? (existing as Record<string, unknown>)
            : { title: typeof existing === 'string' ? existing : '' }
          stepObj[field] = patch.text
          steps[idx] = stepObj
          slide.slots = { ...slide.slots, steps }
          return true
        }
      }
      return false
    }

    // Pure table edit on a table slot.
    if (keys.length === 1 && keys[0] === 'table' && Array.isArray(patch.table) && def?.slots[id]?.type === 'table') {
      slide.slots = { ...(slide.slots ?? {}), [id]: patch.table }
      return true
    }

    // Pure chart edit on a chart slot.
    if (keys.length === 1 && keys[0] === 'chart' && patch.chart && def?.slots[id]?.type === 'chart') {
      slide.slots = { ...(slide.slots ?? {}), [id]: patch.chart }
      return true
    }

    // Pure image alt/src edit on an image slot.
    if (keys.every(k => k === 'alt' || k === 'src') && def?.slots[id]?.type === 'image') {
      const prev = slide.slots?.[id]
      const prevSrc = typeof prev === 'string'
        ? prev
        : (prev && typeof prev === 'object' && typeof (prev as Record<string, unknown>).src === 'string'
          ? (prev as Record<string, unknown>).src as string
          : '')
      const prevAlt = prev && typeof prev === 'object' && typeof (prev as Record<string, unknown>).alt === 'string'
        ? (prev as Record<string, unknown>).alt as string
        : ''
      const nextSrc = patch.src !== undefined ? patch.src : prevSrc
      const nextAlt = patch.alt !== undefined ? (patch.alt ?? '') : prevAlt
      slide.slots = { ...(slide.slots ?? {}), [id]: nextAlt ? { src: nextSrc, alt: nextAlt } : nextSrc }
      return true
    }

    return false
  }

  private canMaterializeSingleSlot(deck: Deck, slide: Slide, id: string): boolean {
    const def = lookupLayout(slide.layout, deck.settings.layouts)
    if (!def || !(id in def.slots)) return false
    const spec = def.slots[id]
    if (!['text', 'image', 'table', 'chart'].includes(spec.type)) return false
    if (def.id === 'agenda' && id === 'items') return false
    if (spec.type === 'image' && def.id !== 'cover') return false
    return Boolean(slide.slots && id in slide.slots)
  }

  /** Updates fields of an element on the current slide or master being edited. */
  updateElement(id: string, patch: Partial<SlideElement>, key = '') {
    const master = this.master
    const index = this.current
    const slideId = !master ? this.deck.slides[index]?.id : undefined
    const deferSerialize = key !== '' && key !== 'geometry'
    this.commit(deck => {
      if (master) {
        const el = deck.settings.masters[master]?.elements.find(item => item.id === id)
        if (el) Object.assign(el, patch)
        return
      }
      const slide = deck.slides[index]
      if (!slide) return
      const existing = slide.elements.find(item => item.id === id)
      if (existing) {
        Object.assign(existing, patch)
        return
      }
      if (!this.isDeclarativeSlide(deck, slide)) return
      if (this.tryPatchSlotContent(deck, slide, id, patch)) return
      if (this.canMaterializeSingleSlot(deck, slide, id)) {
        const materialized = this.materializeDirectSlot(deck, slide, id)
        if (materialized) Object.assign(materialized, patch)
        return
      }
      const elements = this.materializeSlide(deck, slide)
      const target = elements.find(item => item.id === id)
      if (target) Object.assign(target, patch)
    }, key ? `${key}:${id}` : '', { skipNormalize: true, slideId, deferSerialize })
  }

  addElement(element: SlideElement) {
    const master = this.master
    const index = this.current
    const slide = !master ? this.deck.slides[index] : undefined
    const slideId = slide?.id
    const toAdd: SlideElement = slide && this.isDeclarativeSlide(this.deck, slide)
      ? { ...element, pinned: true }
      : element
    if (this.commit(deck => {
      const elements = master ? deck.settings.masters[master]?.elements : deck.slides[index]?.elements
      elements?.push(toAdd)
    }, '', { slideId })) this.selected = toAdd.id
  }

  removeElement(id: string) {
    const master = this.master
    const index = this.current
    const slideId = !master ? this.deck.slides[index]?.id : undefined
    this.commit(deck => {
      if (master) {
        const elements = deck.settings.masters[master]?.elements
        const at = elements?.findIndex(item => item.id === id) ?? -1
        if (elements && at >= 0) elements.splice(at, 1)
        return
      }
      const slide = deck.slides[index]
      if (!slide) return
      const at = slide.elements.findIndex(item => item.id === id)
      if (at >= 0) {
        slide.elements.splice(at, 1)
        return
      }
      if (!this.isDeclarativeSlide(deck, slide)) return
      if (this.canMaterializeSingleSlot(deck, slide, id)) {
        const nextSlots = { ...(slide.slots ?? {}) }
        delete nextSlots[id]
        if (Object.keys(nextSlots).length) slide.slots = nextSlots
        else delete slide.slots
        return
      }
      const elements = this.materializeSlide(deck, slide)
      const idx = elements.findIndex(item => item.id === id)
      if (idx >= 0) elements.splice(idx, 1)
    }, '', { skipNormalize: true, slideId })
    if (this.selected === id) this.selected = null
  }

  /** Moves an element up or down the drawing order. */
  reorderElement(id: string, direction: 1 | -1) {
    const index = this.current
    const master = this.master
    const slideId = !master ? this.deck.slides[index]?.id : undefined
    this.commit(deck => {
      if (master) {
        const elements = deck.settings.masters[master]?.elements
        const at = elements?.findIndex(item => item.id === id) ?? -1
        const to = at + direction
        if (elements && at >= 0 && to >= 0 && to < elements.length) elements.splice(to, 0, ...elements.splice(at, 1))
        return
      }
      const slide = deck.slides[index]
      if (!slide) return
      const elements = this.isDeclarativeSlide(deck, slide)
        ? this.materializeSlide(deck, slide)
        : slide.elements
      const at = elements.findIndex(item => item.id === id)
      const to = at + direction
      if (at >= 0 && to >= 0 && to < elements.length) elements.splice(to, 0, ...elements.splice(at, 1))
    }, '', { skipNormalize: true, slideId })
  }

  setNotes(notes: string) {
    const index = this.current
    const slideId = this.deck.slides[index]?.id
    this.commit(deck => { if (deck.slides[index]) deck.slides[index].notes = notes }, `notes:${index}`, {
      skipNormalize: true,
      slideId,
      deferSerialize: true,
    })
  }

  /** Applies a Theme v2 / design pack, sets design: 2, and syncs v1 keys. */
  applyTheme(theme: Theme, layouts?: Record<string, LayoutDef>) {
    this.commit(deck => {
      const next: Theme = JSON.parse(JSON.stringify(theme))
      if (next.roles) syncThemeV1(next)
      deck.settings.design = 2
      deck.settings.theme = next
      if (layouts && Object.keys(layouts).length) {
        deck.settings.layouts = { ...(deck.settings.layouts ?? {}), ...JSON.parse(JSON.stringify(layouts)) }
      }
    })
  }

  /** Sets or clears the theme variant on a slide. */
  setSlideVariant(variant: string | undefined, index = this.current) {
    const slideId = this.deck.slides[index]?.id
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      if (variant && variant !== 'default') slide.variant = variant
      else delete slide.variant
    }, '', { skipNormalize: true, slideId })
  }

  /** Assigns or clears the section ID on a slide. */
  setSlideSection(sectionId: string | undefined, index = this.current) {
    const slideId = this.deck.slides[index]?.id
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      if (sectionId) slide.section = sectionId
      else delete slide.section
    }, '', { skipNormalize: true, slideId })
  }

  /** Changes a slide's layout (legacy master or v2 archetype). */
  setSlideLayout(layout: string, index = this.current) {
    const slideId = this.deck.slides[index]?.id
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      slide.layout = layout
      if (isV2Archetype(layout, deck.settings.layouts) && !slide.slots) {
        slide.slots = {}
      }
    }, '', { slideId })
  }

  /** Replaces or merges slots on a declarative v2 slide. */
  setSlideSlots(slots: Record<string, unknown>, index = this.current, merge = true) {
    const slideId = this.deck.slides[index]?.id
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      slide.slots = merge ? { ...(slide.slots ?? {}), ...slots } : { ...slots }
    }, `slots:${index}`, { skipNormalize: true, slideId, deferSerialize: true })
  }

  /** Sets or clears a slide's background (solid, gradient, image+scrim, or hex/role string). */
  setSlideBackground(background: BackgroundValue | undefined, index = this.current) {
    const slideId = this.deck.slides[index]?.id
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      if (background) slide.background = JSON.parse(JSON.stringify(background))
      else delete slide.background
    }, '', { skipNormalize: true, slideId })
  }

  /** Adds a new deck section and returns its ID. */
  addSection(title: string, variant?: string): string {
    const id = `sec-${newId()}`
    this.commit(deck => {
      deck.settings.sections ??= []
      const sec: Section = { id, title: title.trim() || 'Untitled Section', ...(variant && variant !== 'default' ? { variant } : {}) }
      deck.settings.sections.push(sec)
    })
    return id
  }

  /** Renames a deck section. */
  renameSection(sectionId: string, title: string) {
    this.commit(deck => {
      const sec = deck.settings.sections?.find(s => s.id === sectionId)
      if (sec) sec.title = title.trim() || sec.title
    }, `section-rename:${sectionId}`)
  }

  /** Sets or clears a section's theme variant. */
  setSectionVariant(sectionId: string, variant: string | undefined) {
    this.commit(deck => {
      const sec = deck.settings.sections?.find(s => s.id === sectionId)
      if (!sec) return
      if (variant && variant !== 'default') sec.variant = variant
      else delete sec.variant
    })
  }

  /** Reorders a section from index `from` to index `to`. */
  reorderSection(from: number, to: number) {
    this.commit(deck => {
      const list = deck.settings.sections
      if (!list || !list[from]) return
      const target = Math.max(0, Math.min(list.length - 1, to))
      const [item] = list.splice(from, 1)
      list.splice(target, 0, item)
    })
  }

  /** Removes a section and clears references to it from slides. */
  removeSection(sectionId: string) {
    this.commit(deck => {
      if (!deck.settings.sections) return
      deck.settings.sections = deck.settings.sections.filter(s => s.id !== sectionId)
      for (const slide of deck.slides) {
        if (slide.section === sectionId) delete slide.section
      }
    })
  }
}
