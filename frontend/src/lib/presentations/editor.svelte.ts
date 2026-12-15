import { History } from './history'
import {
  deleteSlide, describeSlide, duplicateSlide, insertSlide, moveSlide, newId, newSlide, normalize, parse, patchSlide, resolved, serialize, syncThemeV1,
  type BackgroundValue, type Deck, type LayoutDef, type ResolvedElement, type Section, type Slide, type SlideElement, type Theme,
} from './deck'
import { isV2Archetype, resolveLayout } from './layout'
import type { PluginSlide, SlideInput, SlidePatch, SlidesBridge } from '../plugins/editorBridge'

export type DeckView = 'edit' | 'sorter' | 'source'

/**
 * The open deck: its parsed model, the slide and element in focus, and undo
 * history. Every edit serializes the deck and hands the body to `save`,
 * which goes through the document editor's revision-checked autosave.
 */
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
  private history: History<string>
  private body = ''

  constructor(private save: (body: string) => void, now?: () => number) {
    this.history = new History<string>(100, 800, now)
  }

  get slide(): Slide | undefined { return this.deck.slides[this.current] }

  get element(): SlideElement | undefined {
    const elements = this.master ? this.deck.settings.masters[this.master]?.elements : this.slide?.elements
    return elements?.find(el => el.id === this.selected)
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
    if (switched) {
      this.current = 0
      this.selected = null
      this.master = null
      this.view = 'edit'
    }
    this.current = Math.max(0, Math.min(this.current, this.deck.slides.length - 1))
    if (this.selected && !this.element) this.selected = null
    this.sync()
  }

  /** The stored body of the deck as last loaded or saved. */
  get source() { return this.body }

  /** Applies an edit, records it for undo and saves the deck. */
  commit(edit: (deck: Deck) => void, key = '') {
    const before = this.body
    try {
      edit(this.deck)
      normalize(this.deck)
    } catch (cause) {
      this.error = cause instanceof Error ? cause.message : String(cause)
      this.deck = parse(before)
      return false
    }
    const body = serialize(this.deck)
    if (body === before) return false
    this.history.record(before, key)
    this.body = body
    this.error = ''
    this.sync()
    this.save(body)
    return true
  }

  undo() { this.restore(this.history.undo(this.body)) }
  redo() { this.restore(this.history.redo(this.body)) }

  private restore(body: string | undefined) {
    if (body === undefined) return
    this.deck = parse(body)
    this.body = body
    this.current = Math.max(0, Math.min(this.current, this.deck.slides.length - 1))
    if (this.selected && !this.element) this.selected = null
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

  /** Updates fields of an element on the current slide or master being edited. */
  updateElement(id: string, patch: Partial<SlideElement>, key = '') {
    const master = this.master
    const index = this.current
    this.commit(deck => {
      const elements = master ? deck.settings.masters[master]?.elements : deck.slides[index]?.elements
      const el = elements?.find(item => item.id === id)
      if (el) Object.assign(el, patch)
    }, key ? `${key}:${id}` : '')
  }

  addElement(element: SlideElement) {
    const master = this.master
    const index = this.current
    if (this.commit(deck => {
      const elements = master ? deck.settings.masters[master]?.elements : deck.slides[index]?.elements
      elements?.push(element)
    })) this.selected = element.id
  }

  removeElement(id: string) {
    const master = this.master
    const index = this.current
    this.commit(deck => {
      const elements = master ? deck.settings.masters[master]?.elements : deck.slides[index]?.elements
      const at = elements?.findIndex(item => item.id === id) ?? -1
      if (elements && at >= 0) elements.splice(at, 1)
    })
    if (this.selected === id) this.selected = null
  }

  /** Moves an element up or down the drawing order. */
  reorderElement(id: string, direction: 1 | -1) {
    const index = this.current
    const master = this.master
    this.commit(deck => {
      const elements = master ? deck.settings.masters[master]?.elements : deck.slides[index]?.elements
      const at = elements?.findIndex(item => item.id === id) ?? -1
      const to = at + direction
      if (elements && at >= 0 && to >= 0 && to < elements.length) elements.splice(to, 0, ...elements.splice(at, 1))
    })
  }

  setNotes(notes: string) {
    const index = this.current
    this.commit(deck => { if (deck.slides[index]) deck.slides[index].notes = notes }, `notes:${index}`)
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
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      if (variant && variant !== 'default') slide.variant = variant
      else delete slide.variant
    })
  }

  /** Assigns or clears the section ID on a slide. */
  setSlideSection(sectionId: string | undefined, index = this.current) {
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      if (sectionId) slide.section = sectionId
      else delete slide.section
    })
  }

  /** Changes a slide's layout (legacy master or v2 archetype). */
  setSlideLayout(layout: string, index = this.current) {
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      slide.layout = layout
      if (isV2Archetype(layout, deck.settings.layouts) && !slide.slots) {
        slide.slots = {}
      }
    })
  }

  /** Replaces or merges slots on a declarative v2 slide. */
  setSlideSlots(slots: Record<string, unknown>, index = this.current, merge = true) {
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      slide.slots = merge ? { ...(slide.slots ?? {}), ...slots } : { ...slots }
    }, `slots:${index}`)
  }

  /** Sets or clears a slide's background (solid, gradient, image+scrim, or hex/role string). */
  setSlideBackground(background: BackgroundValue | undefined, index = this.current) {
    this.commit(deck => {
      const slide = deck.slides[index]
      if (!slide) return
      if (background) slide.background = JSON.parse(JSON.stringify(background))
      else delete slide.background
    })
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
