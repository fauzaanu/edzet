<script lang="ts">
  import { Button, Checkbox, ColorInput, Input, SegmentedControl, Select, Textarea } from '../ui'
  import {
    ChartColumn, Copy, Eye, EyeOff, FileDown, Folder, FolderOpen, FolderPlus, Image as ImageIcon, LayoutTemplate, ListOrdered, List, MonitorPlay,
    Play, Plus, Presentation, Printer, Redo2, Shapes, Sparkles, Table, TextAlignCenter, TextAlignEnd, TextAlignStart,
    Trash, Type, Undo2, VectorSquare, Video, X, ListIndentIncrease, ListIndentDecrease, Layers, ArrowUp, ArrowDown, Timer,
  } from '@lucide/svelte'
  import { onDestroy, onMount, tick, untrack } from 'svelte'
  import { sendToCanvas } from '../canvas/sendToCanvas.svelte'
  import type { Document } from '../api/workspace'
  import { errorMessage } from '../api/errors'
  import { exportPPTX, importMediaFile, listDeckDesigns, listMedia, pickMedia, printSlides, saveSlidesPDF } from '../api/presentations'
  import Modal from '../components/Modal.svelte'
  import Popover from '../components/Popover.svelte'
  import ToolbarTabs from '../components/ToolbarTabs.svelte'
  import type { ToolbarTab } from '../components/toolbarTabs'
  import InlineSlip, { type SlipReview, type SlipTarget } from '../editor/InlineSlip.svelte'
  import { isActionsShortcut } from '../editor/inlineActions'
  import { encodeMediaPath, mediaKind, type MediaKind } from '../media'
  import { contextMenu } from '../stores/contextMenu.svelte'
  import { editor as documentEditor } from '../stores/editor.svelte'
  import { hooks } from '../plugins/core.svelte'
  import { editorBridge, type PluginDeckDesign, type PluginDeckDesignCatalog, type PluginDeckDesignPatch } from '../plugins/editorBridge'
  import { presence, type PresenceMode } from '../stores/presence.svelte'
  import { slideIndex } from '../ai/itemFocus'
  import { settings } from '../stores/settings.svelte'
  import {
    LAYOUT_LABELS, customizeTheme, dimensions, effectiveBackground, elementRange, indentLine, mapLines, newId, parse, resolveColor, resolveSlideVariant, resolveTheme, setSize, slideTitle, toggleList,
    type Chart, type LayoutDef, type Slide, type SlideElement, type Style, type Theme, type Transition,
  } from './deck'
  import { DeckEditor, type DeckView } from './editor.svelte'
  import { editorCommand } from './keys'
  import { formatDuration } from './presenter'
  import PresentMode, { type ShowView } from './PresentMode.svelte'
  import SlideCanvas from './SlideCanvas.svelte'
  import SlideView from './SlideView.svelte'
  import DesignPanel from './DesignPanel.svelte'
  import DesignCheckPopover from './DesignCheckPopover.svelte'
  import { builtInLayouts, isV2Archetype } from './layout'
  import { buildPrintLayout, type PrintMode } from './render'

  let { document: doc, disabled = false, standalone = false, onsavebody, onflush, onsetup, onexported, onreview, mediaVersion = 0 }: {
    document: Document
    disabled?: boolean
    /** When true, runs inside a docked/detached panel without mutating the main editor singleton. */
    standalone?: boolean
    onsavebody?: (body: string) => void
    onflush?: () => Promise<boolean>
    /** Opens the conflict review for this presentation. */
    onreview?: () => void
    /** Changes when vault media changes so slide images reload. */
    mediaVersion?: number
    onsetup: () => void
    onexported: (file: { path: string; filename: string }) => void
  } = $props()

  const deckEditor = new DeckEditor(body => {
    if (standalone) onsavebody?.(body)
    else documentEditor.editDocument({ body })
  })
  // Load the stored deck, and reload it when the body changes from outside (AI, MCP, restore).
  $effect(() => {
    const id = doc.id, body = doc.body
    untrack(() => deckEditor.load(id, body))
  })
  const deck = $derived(deckEditor.deck)
  const aiRuns = $derived(presence.locking(doc.id))
  const locked = $derived(disabled || (!standalone && documentEditor.inlinePaused) || aiRuns.length > 0)

  async function flushDeck(): Promise<boolean> {
    canvas?.finish()
    deckEditor.flush()
    if (standalone) return onflush ? await onflush() : true
    return await documentEditor.flush()
  }

  // Every slide edit goes through the document editor's autosave; a flush
  // (before a chat turn, an export or a switch) also ends typing on the canvas
  // and flushes any debounced deck serialization synchronously.
  onMount(() => standalone ? () => {} : documentEditor.attach(async () => {
    canvas?.finish()
    deckEditor.flush()
    return true
  }))
  onDestroy(() => { deckEditor.dispose() })

  // Plugins read and change the open deck through this bridge (api.slides).
  // It honours the same lock as the toolbar, so an AI run keeps the deck.
  onMount(() => {
    if (standalone) return () => {}
    const base = deckEditor.bridge(() => locked)
    return editorBridge.attachSlides({
      ...base,
      getDesign(): PluginDeckDesign | null {
        if (!deckEditor.documentId) return null
        const s = deckEditor.deck.settings
        return {
          design: s.design,
          size: s.size,
          theme: JSON.parse(JSON.stringify(s.theme)),
          sections: s.sections ? JSON.parse(JSON.stringify(s.sections)) : undefined,
          layouts: s.layouts ? JSON.parse(JSON.stringify(s.layouts)) : undefined,
        }
      },
      async setDesign(patch: PluginDeckDesignPatch) {
        if (locked || !deckEditor.documentId) return
        if (patch.themeId) {
          const catalog = await listDeckDesigns('')
          const found = catalog.themes.find(t => t.id === patch.themeId || t.name === patch.themeId)
          if (found) deckEditor.applyTheme(found.theme)
        }
        if (patch.theme || patch.sections || patch.layouts) {
          deckEditor.commit(d => {
            d.settings.design = 2
            if (patch.theme) {
              d.settings.theme = { ...d.settings.theme, ...JSON.parse(JSON.stringify(patch.theme)) }
            }
            if (patch.sections) {
              d.settings.sections = JSON.parse(JSON.stringify(patch.sections))
            }
            if (patch.layouts) {
              d.settings.layouts = { ...(d.settings.layouts ?? {}), ...JSON.parse(JSON.stringify(patch.layouts)) }
            }
          })
        }
      },
      async listDesigns(search?: string): Promise<PluginDeckDesignCatalog> {
        const reg = await listDeckDesigns(search ?? '')
        return {
          themes: reg.themes.map(t => ({
            id: t.id,
            source: t.source,
            sourceLabel: t.sourceLabel,
            name: t.name,
            description: t.description,
            background: t.theme.background,
            text: t.theme.text,
            accent: t.theme.accent,
            accent2: t.theme.accent2,
            colors: t.theme.colors,
            roles: t.theme.roles,
            variants: t.theme.variants,
            type: t.theme.type as PluginDeckDesignCatalog['themes'][number]['type'],
            motif: t.theme.motif as PluginDeckDesignCatalog['themes'][number]['motif'],
          })),
          layouts: reg.layouts.map(l => ({
            id: l.id,
            source: l.source,
            sourceLabel: l.sourceLabel,
            name: l.name,
            description: l.description,
            slots: Object.entries(l.layout.slots ?? {}).map(([name, spec]) => ({
              name,
              kind: spec.type,
              optional: !spec.required,
            })),
            regions: (l.layout.regions ?? []).map(r => ({
              slot: r.slot,
              start: r.x,
              top: r.y,
              width: r.w,
              height: r.h,
              align: r.align,
            })),
          })),
          starters: reg.starters.map(s => ({
            id: s.id,
            source: s.source,
            sourceLabel: s.sourceLabel,
            name: s.name,
            description: s.description,
            theme: s.theme,
            size: s.size,
            slides: s.slides ?? [],
          })),
          warnings: reg.warnings,
        }
      },
    })
  })

  // slide:change and selection:change, for plugins that follow the slide in view.
  let announced = ''
  $effect(() => {
    const index = deckEditor.current
    const slide = deckEditor.slide
    const element = deckEditor.selected
    if (!slide) return
    untrack(() => {
      const key = doc.id + ':' + slide.id + ':' + index
      if (key !== announced && hooks.hasAction('slide:change')) {
        void hooks.doAction('slide:change', { documentId: doc.id, index, slideId: slide.id })
      }
      announced = key
      if (hooks.hasAction('selection:change')) {
        void hooks.doAction('selection:change', { documentId: doc.id, mode: 'presentations', selection: null,
          slide: { index, id: slide.id }, elementId: element })
      }
    })
  })

  // AI presence: the slides an AI run reads or writes glow, and the view
  // follows the slide it last wrote while the run is live.
  const aiGlow = $derived(presence.glow(doc.id))
  const aiItems = $derived(presence.items(doc.id))
  const slideGlow = $derived.by(() => {
    const map = new Map<number, PresenceMode>()
    for (const { mode, item } of aiItems) {
      const index = slideIndex(item, deck.slides)
      if (index !== null && map.get(index) !== 'write') map.set(index, mode)
    }
    return map
  })
  const canvasGlow = $derived(slideGlow.get(deckEditor.current) ?? (aiItems.length ? null : aiGlow.page))
  const aiFocus = $derived(presence.focus(doc.id))
  $effect(() => {
    const focus = aiFocus
    if (!presence.followEnabled && !focus?.manual) return
    const slides = deck.slides
    if (!focus) return
    const index = slideIndex(focus.item, slides)
    untrack(() => { if (index !== null && (index !== deckEditor.current || deckEditor.master)) deckEditor.go(index) })
  })
  const size = $derived(dimensions(deck.settings.size))
  const resolvedTheme = $derived(resolveTheme(deck.settings.theme))
  const slideBg = (slide: Slide) => resolveSlideVariant(deck, slide, resolvedTheme).surface

  // Pre-group slides by section in O(N + S) instead of filtering per section in the template.
  const sectionedSlides = $derived.by(() => {
    const sections = deck.settings.sections ?? []
    if (!sections.length) return null
    const bySection = new Map<string, { slide: Slide; index: number }[]>()
    for (const sec of sections) bySection.set(sec.id, [])
    const ungrouped: { slide: Slide; index: number }[] = []
    deck.slides.forEach((slide, index) => {
      const bucket = slide.section ? bySection.get(slide.section) : undefined
      if (bucket) bucket.push({ slide, index })
      else ungrouped.push({ slide, index })
    })
    return { sections, bySection, ungrouped }
  })

  // Content boxes exclude padding and scrollbars, even when a sidebar resizes.
  let stageBox = $state<DOMRectReadOnly>()
  const canvasWidth = $derived(stageBox ? Math.min(stageBox.width, stageBox.height * size[0] / size[1], 1400) : 0)
  let stripBox = $state<DOMRectReadOnly>()
  const numberGutter = 28
  const thumbnailWidth = $derived(Math.max(0, (stripBox?.width ?? 0) - numberGutter))
  const thumbnailHeight = $derived(thumbnailWidth > 0 ? thumbnailWidth * size[1] / size[0] : 0)
  let sorterEl = $state<HTMLOListElement>()
  let sorterBox = $state<DOMRectReadOnly>()
  const sorterWidth = $derived.by(() => {
    const inner = sorterBox?.width ?? 0
    if (inner <= 0) return 0
    const gap = 8
    const minTrack = Math.min(220, inner)
    const cols = Math.max(1, Math.floor((inner + gap) / (minTrack + gap)))
    const cardWidth = (inner - gap * (cols - 1)) / cols
    return Math.max(0, Math.floor(cardWidth - 16))
  })
  const sorterHeight = $derived(sorterWidth > 0 ? sorterWidth * size[1] / size[0] : 0)

  // Windowed thumbnail rendering: ONE IntersectionObserver per container mounts
  // full <SlideView> trees only for visible + overscan slides and lightweight
  // aspect-ratio placeholders for off-screen slides.
  function createVisibilityTracker() {
    let visible = $state.raw<Set<number>>(new Set())
    let root: HTMLElement | null = null
    let observer: IntersectionObserver | null = null
    const nodes = new Map<Element, number>()

    function connect(el: HTMLElement | null) {
      if (root === el) return
      observer?.disconnect()
      observer = null
      root = el
      visible = new Set()
      if (!el || typeof IntersectionObserver === 'undefined') return
      observer = new IntersectionObserver(entries => {
        let changed = false
        const next = new Set(visible)
        for (const entry of entries) {
          const idx = nodes.get(entry.target)
          if (idx === undefined) continue
          if (entry.isIntersecting) {
            if (!next.has(idx)) { next.add(idx); changed = true }
          } else if (next.delete(idx)) {
            changed = true
          }
        }
        if (changed) visible = next
      }, { root: el, rootMargin: '400px 0px' })
      for (const node of nodes.keys()) observer.observe(node)
    }

    function observe(node: HTMLElement, index: number) {
      nodes.set(node, index)
      observer?.observe(node)
      return {
        update(nextIndex: number) {
          nodes.set(node, nextIndex)
        },
        destroy() {
          observer?.unobserve(node)
          nodes.delete(node)
        },
      }
    }

    function isVisible(index: number, activeIndex: number): boolean {
      if (index === activeIndex) return true
      if (visible.size === 0) return index < 12
      return visible.has(index)
    }

    function destroy() {
      observer?.disconnect()
      observer = null
      root = null
      nodes.clear()
    }

    return { connect, observe, isVisible, destroy }
  }

  const filmstripVis = createVisibilityTracker()
  const sorterVis = createVisibilityTracker()
  onDestroy(() => {
    filmstripVis.destroy()
    sorterVis.destroy()
  })

  let canvas = $state<ReturnType<typeof SlideCanvas>>()
  let textField: HTMLTextAreaElement | null = null
  let notice = $state('')
  let noticeFailed = $state(false)
  let noticeTimer: ReturnType<typeof setTimeout> | undefined
  onDestroy(() => clearTimeout(noticeTimer))

  function report(message: string, failed = false) {
    clearTimeout(noticeTimer)
    notice = message
    noticeFailed = failed
    if (message) noticeTimer = setTimeout(() => { notice = '' }, failed ? 9000 : 4000)
  }

  // ---------- slide commands ----------

  // Home, Insert (in the slide editor only) and Design tabs; Undo, Redo, the view switch, Present and Export stay on every tab.
  const toolbarTabs = $derived<ToolbarTab[]>([
    { id: 'home', label: 'Home', title: 'New, duplicate and delete slides' },
    ...(deckEditor.view === 'edit' ? [{ id: 'insert', label: 'Insert', title: 'Text, images, shapes, tables, charts and media' }] : []),
    { id: 'design', label: 'Design', title: 'Theme, layout masters and transitions' },
  ])
  const views: { id: DeckView; label: string; title: string }[] = [
    { id: 'edit', label: 'Slides', title: 'Edit slides' },
    { id: 'sorter', label: 'Sorter', title: 'Slide sorter: reorder with drag and drop' },
    { id: 'source', label: 'Source', title: 'Markdown source of the deck' },
  ]

  function run(command: ReturnType<typeof editorCommand>) {
    switch (command) {
      case 'new-slide': deckEditor.addSlide(deckEditor.slide?.layout === 'title' ? 'title-content' : deckEditor.slide?.layout ?? 'title-content'); break
      case 'duplicate-slide': deckEditor.duplicate(); break
      case 'delete-slide': deleteSlide(); break
      case 'previous-slide': deckEditor.go(deckEditor.current - 1); break
      case 'next-slide': deckEditor.go(deckEditor.current + 1); break
      case 'first-slide': deckEditor.go(0); break
      case 'last-slide': deckEditor.go(deck.slides.length - 1); break
      case 'undo': deckEditor.undo(); break
      case 'redo': deckEditor.redo(); break
      case 'present': present('show', 0); break
      case 'present-current': present('show', deckEditor.current); break
    }
  }

  function deleteSlide(index = deckEditor.current) {
    if (deck.slides.length <= 1) {
      report('A deck keeps at least one slide.', true)
      return
    }
    deckEditor.remove(index)
  }

  const typingTarget = (target: EventTarget | null) =>
    target instanceof HTMLElement && !!target.closest('input, textarea, select, [contenteditable="true"]')

  function keydown(event: KeyboardEvent) {
    if (show || locked) return
    const typing = typingTarget(event.target)
    if (isActionsShortcut(event) && !slip) {
      event.preventDefault()
      openSlip()
      return
    }
    const el = deckEditor.element
    if (!typing && el && !event.metaKey && !event.ctrlKey && !event.altKey) {
      const nudge = event.shiftKey ? 10 : 1
      const moves: Record<string, [number, number]> = { ArrowLeft: [-nudge, 0], ArrowRight: [nudge, 0], ArrowUp: [0, -nudge], ArrowDown: [0, nudge] }
      if (moves[event.key]) {
        event.preventDefault()
        const current = canvasElement()
        if (current) deckEditor.updateElement(el.id, { x: current.x + moves[event.key][0], y: current.y + moves[event.key][1], w: current.w, h: current.h }, 'nudge')
        return
      }
      if (event.key === 'Delete' || event.key === 'Backspace') {
        event.preventDefault()
        deckEditor.removeElement(el.id)
        return
      }
      if (event.key === 'Escape') {
        deckEditor.selected = null
        return
      }
      if (event.key === 'Enter') {
        event.preventDefault()
        void canvas?.edit(el.id)
        return
      }
    }
    if (deckEditor.view === 'source' && !(event.metaKey || event.ctrlKey)) return
    const command = editorCommand(event, typing)
    // Inside a text field, undo and redo belong to the field.
    if (!command || (typing && (command === 'undo' || command === 'redo'))) return
    event.preventDefault()
    run(command)
  }

  /** The selected element as drawn, with inherited geometry resolved. */
  function canvasElement() {
    const slide = deckEditor.slide
    if (!slide || deckEditor.master) return deckEditor.element as (SlideElement & { x: number; y: number; w: number; h: number }) | undefined
    return deckEditor.resolve(slide).find(el => el.id === deckEditor.selected && !el.master)
  }

  // ---------- inserting elements ----------

  function place(w: number, h: number) {
    const [width, height] = size
    return { x: Math.round((width - w) / 2), y: Math.round((height - h) / 2), w, h }
  }

  function insert(element: Partial<SlideElement> & { type: string }, w = 480, h = 160) {
    if (locked || !deckEditor.slide && !deckEditor.master) return
    deckEditor.addElement({ id: newId(), ...place(w, h), ...element })
  }

  const insertText = () => { insert({ type: 'text', text: 'Text', style: { fontSize: 28 } }); void tick().then(() => { if (deckEditor.selected) void canvas?.edit(deckEditor.selected) }) }
  const insertShape = (shape: string) => insert({ type: 'shape', shape, text: '', style: { fill: deck.settings.theme.accent } }, 300, 180)
  const insertLine = () => insert({ type: 'line', style: { stroke: deck.settings.theme.text, strokeWidth: 3 } }, 480, 0)
  let tableRows = $state(3)
  let tableColumns = $state(3)
  function insertTable() {
    const rows = Math.max(1, Math.min(30, tableRows)), columns = Math.max(1, Math.min(12, tableColumns))
    const table = Array.from({ length: rows }, (_, r) => Array.from({ length: columns }, (_, c) => r === 0 ? `Heading ${c + 1}` : ''))
    insert({ type: 'table', table, style: { fontSize: 20 } }, Math.min(size[0] - 80, columns * 200), Math.min(size[1] - 80, rows * 56))
  }
  const insertChart = () => {
    insert({ type: 'chart', chart: { type: 'bar', title: '', labels: ['Q1', 'Q2', 'Q3', 'Q4'], series: [{ name: 'Series 1', values: [4, 6, 3, 7] }] } }, 640, 400)
    void tick().then(openChartEditor)
  }

  async function insertMediaPath(src: string, kind: MediaKind, at?: { x: number; y: number }) {
    const [w, h] = kind === 'audio' ? [420, 70] : kind === 'video' ? [640, 360] : [480, 320]
    const box = at ? { x: Math.round(at.x - w / 2), y: Math.round(at.y - h / 2), w, h } : place(w, h)
    deckEditor.addElement({ id: newId(), type: kind, src, ...box })
  }

  let mediaItems = $state<Record<MediaKind, { path: string; name: string }[]>>({ image: [], video: [], audio: [] })
  let mediaLoading = $state<Record<MediaKind, boolean>>({ image: false, video: false, audio: false })
  let mediaLoaded = $state<Record<MediaKind, boolean>>({ image: false, video: false, audio: false })
  async function loadMedia(kind: MediaKind) {
    mediaLoading[kind] = true
    try {
      mediaItems[kind] = (await listMedia(kind)).map(item => ({ path: item.path, name: item.name }))
      mediaLoaded[kind] = true
    } catch (cause) {
      report(errorMessage(cause), true)
    } finally {
      mediaLoading[kind] = false
    }
  }

  async function pickAndInsert(kind: MediaKind, close: () => void) {
    close()
    try {
      const src = await pickMedia(kind)
      if (src) await insertMediaPath(src, kind)
    } catch (cause) {
      report(errorMessage(cause), true)
    }
  }

  async function importFiles(files: File[], at?: { x: number; y: number }) {
    for (const file of files) {
      const kind = mediaKind(file.name) ?? (file.type.startsWith('image/') ? 'image' : undefined)
      if (!kind) continue
      try {
        const named = file.name ? file : new File([file], 'pasted.' + (file.type.split('/')[1] || 'png'), { type: file.type })
        await insertMediaPath(await importMediaFile(named), kind, at)
      } catch (cause) {
        report(errorMessage(cause), true)
      }
    }
  }

  function dropOnCanvas(event: DragEvent) {
    const files = Array.from(event.dataTransfer?.files ?? [])
    if (!files.length || locked) return
    event.preventDefault()
    event.stopPropagation()
    const rect = (event.currentTarget as HTMLElement).querySelector('.canvas-frame')?.getBoundingClientRect()
    const scale = canvasWidth / size[0]
    const at = rect ? { x: (event.clientX - rect.left) / scale, y: (event.clientY - rect.top) / scale } : undefined
    void importFiles(files, at)
  }

  function paste(event: ClipboardEvent) {
    if (locked || typingTarget(event.target)) return
    const files = Array.from(event.clipboardData?.files ?? [])
    if (!files.length) return
    event.preventDefault()
    void importFiles(files)
  }

  // ---------- formatting ----------

  const selected = $derived(deckEditor.element)
  const shown = $derived(canvasElement())
  const style = $derived<Style>(shown?.style ?? {})

  function setStyle(patch: Partial<Style>, key = '') {
    const el = deckEditor.element
    if (!el) return
    deckEditor.updateElement(el.id, { style: { ...(el.style ?? {}), ...patch } }, key)
  }

  /** Applies a line edit to the selection while typing, or to the whole box. */
  function editLines(map: (line: string) => string) {
    const el = deckEditor.element
    if (!el) return
    const text = el.type === 'table' ? '' : el.text ?? ''
    const field = textField
    const start = field ? field.selectionStart : 0
    const end = field ? field.selectionEnd : text.length
    const result = mapLines(text, start, end, map)
    deckEditor.updateElement(el.id, { text: result.text })
    if (field) void tick().then(() => { field.focus(); field.setSelectionRange(result.start, result.end) })
  }

  /** Bold or italic: wraps the typed selection, or sets the whole box. */
  function emphasis(kind: 'bold' | 'italic') {
    const el = deckEditor.element
    const field = textField
    if (el && field && field.selectionStart !== field.selectionEnd) {
      const marker = kind === 'bold' ? '**' : '*'
      const text = el.text ?? ''
      const [start, end] = [field.selectionStart, field.selectionEnd]
      const next = text.slice(0, start) + marker + text.slice(start, end) + marker + text.slice(end)
      deckEditor.updateElement(el.id, { text: next })
      void tick().then(() => { field.focus(); field.setSelectionRange(start + marker.length, end + marker.length) })
      return
    }
    setStyle({ [kind]: !style[kind] })
  }

  function tableEdit(change: 'add-row' | 'remove-row' | 'add-column' | 'remove-column') {
    const el = deckEditor.element
    if (!el?.table) return
    const table = el.table.map(row => [...row])
    const columns = Math.max(1, ...table.map(row => row.length))
    if (change === 'add-row') table.push(Array(columns).fill(''))
    if (change === 'remove-row' && table.length > 1) table.pop()
    if (change === 'add-column') table.forEach(row => { while (row.length < columns) row.push(''); row.push('') })
    if (change === 'remove-column' && columns > 1) table.forEach(row => { row.length = Math.min(row.length, columns - 1) })
    deckEditor.updateElement(el.id, { table })
  }

  // ---------- chart data ----------

  let chartDraft = $state<Chart | null>(null)
  let chartElement = ''
  function openChartEditor() {
    const el = deckEditor.element
    if (el?.type !== 'chart') return
    chartElement = el.id
    chartDraft = JSON.parse(JSON.stringify(el.chart ?? { type: 'bar', labels: [], series: [] }))
  }
  function saveChart() {
    if (!chartDraft) return
    const chart: Chart = {
      ...chartDraft,
      labels: chartDraft.labels.map(label => label.trim()),
      series: chartDraft.series.map(s => ({ name: s.name, values: chartDraft!.labels.map((_, i) => Number(s.values[i]) || 0) })),
    }
    deckEditor.updateElement(chartElement, { chart })
    chartDraft = null
  }

  // ---------- theme, masters and transitions ----------

  let themeDraft = $state<{ theme: Theme; size: string; transition: Transition; presetApplied: boolean } | null>(null)
  function openTheme() {
    const rt = resolveTheme(deck.settings.theme)
    const copy: Theme = JSON.parse(JSON.stringify(deck.settings.theme))
    copy.background = rt.roles.surface
    copy.text = rt.roles.onSurface
    copy.accent = rt.roles.primary
    copy.accent2 = rt.roles.secondary
    if (!copy.headingFont && rt.type.heading.latin) copy.headingFont = rt.type.heading.latin
    if (!copy.bodyFont && rt.type.body.latin) copy.bodyFont = rt.type.body.latin
    themeDraft = {
      theme: copy,
      size: deck.settings.size,
      transition: JSON.parse(JSON.stringify(deck.settings.transition)),
      presetApplied: false,
    }
  }
  function saveTheme() {
    const draft = themeDraft
    if (!draft) return
    deckEditor.commit(d => {
      d.settings.theme = customizeTheme(d.settings.theme, draft.theme, { preset: draft.presetApplied })
      d.settings.transition = draft.transition
      setSize(d, draft.size)
    })
    themeDraft = null
  }

  const themePresets: Theme[] = [
    { name: 'Edzet', background: '#ffffff', text: '#1f2328', accent: '#0f766e', accent2: '#b45309' },
    { name: 'Lagoon', background: '#f0fdfa', text: '#134e4a', accent: '#0d9488', accent2: '#0369a1' },
    { name: 'Night', background: '#111827', text: '#f9fafb', accent: '#38bdf8', accent2: '#f59e0b' },
    { name: 'Coral', background: '#fff7ed', text: '#431407', accent: '#ea580c', accent2: '#be123c' },
  ]

  function slideTransition(patch: Partial<Transition> | null) {
    const index = deckEditor.current
    deckEditor.commit(d => {
      const slide = d.slides[index]
      if (!slide) return
      if (patch === null) delete slide.transition
      else slide.transition = { ...(slide.transition ?? { type: d.settings.transition.type, advance: d.settings.transition.advance }), ...patch }
    })
  }

  function setLayout(layout: string, layoutDef?: LayoutDef) {
    const index = deckEditor.current
    if (layoutDef && !(layout in (deck.settings.layouts ?? {}))) {
      deckEditor.commit(d => {
        d.settings.design = 2
        d.settings.layouts = { ...(d.settings.layouts ?? {}), [layout]: JSON.parse(JSON.stringify(layoutDef)) }
        const slide = d.slides[index]
        if (slide) {
          slide.layout = layout
          if (!slide.slots) slide.slots = {}
        }
      }, '', { slideId: deck.slides[index]?.id })
      return
    }
    if (isV2Archetype(layout, deck.settings.layouts)) {
      deckEditor.setSlideLayout(layout, index)
      return
    }
    deckEditor.commit(d => {
      const slide = d.slides[index]
      const master = d.settings.masters[layout]
      if (!slide || !master) return
      slide.layout = layout
      for (const el of master.elements) {
        if (el.placeholder && !slide.elements.some(item => item.placeholder === el.placeholder)) {
          slide.elements.push({ id: el.placeholder, type: 'text', placeholder: el.placeholder })
        }
      }
    })
  }

  // ---------- sections in slide rail ----------

  let collapsedSections = $state<Record<string, boolean>>({})
  let renamingSectionId = $state<string | null>(null)
  let renamingSectionTitle = $state('')

  function addSection() {
    if (locked) return
    const num = (deck.settings.sections?.length ?? 0) + 1
    const id = deckEditor.addSection(`Section ${num}`)
    if (deckEditor.slide && !deckEditor.slide.section) {
      deckEditor.setSlideSection(id, deckEditor.current)
    }
  }

  function startRenameSection(id: string, title: string) {
    if (locked) return
    renamingSectionId = id
    renamingSectionTitle = title
  }

  function commitRenameSection(id: string) {
    if (renamingSectionId !== id) return
    deckEditor.renameSection(id, renamingSectionTitle)
    renamingSectionId = null
  }

  function toggleSection(id: string) {
    collapsedSections = { ...collapsedSections, [id]: !collapsedSections[id] }
  }

  function sectionVariantLabel(variant?: string) {
    if (!variant || variant === 'default') return 'Light'
    return variant.charAt(0).toUpperCase() + variant.slice(1)
  }

  function cycleSectionVariant(id: string, current?: string) {
    if (locked) return
    const order = ['default', 'dark', 'accent']
    const idx = order.indexOf(current || 'default')
    const next = order[(idx + 1) % order.length]
    deckEditor.setSectionVariant(id, next === 'default' ? undefined : next)
  }

  const masterUsers = $derived(deckEditor.master ? deck.slides.filter(slide => slide.layout === deckEditor.master).length : 0)

  // ---------- presenting ----------

  let show = $state<{ view: ShowView; start: number } | null>(null)
  function present(view: ShowView, start: number) {
    if (!deck.slides.length) return
    void flushDeck()
    deckEditor.selected = null
    show = { view, start }
  }
  function endShow(index: number, rehearsed?: number) {
    show = null
    deckEditor.go(index)
    if (rehearsed !== undefined) report(`Rehearsal time ${formatDuration(rehearsed)}.`)
  }

  // ---------- export and print ----------

  let printMode = $state<PrintMode>('slides')
  let perPage = $state(3)
  let noteLines = $state(true)
  let slideNumbers = $state(true)
  let thumbnails = $state(true)
  let exporting = $state(false)

  async function exportDeck(kind: 'pptx' | 'pdf' | 'print', close: () => void) {
    if (exporting) return
    close()
    exporting = true
    try {
      if (!await flushDeck()) {
        report((!standalone && documentEditor.error) || 'Resolve the save problem before exporting.', true)
        return
      }
      if (kind === 'pptx') {
        const result = await exportPPTX(doc.id)
        if (!result.cancelled && result.path) onexported({ path: result.path, filename: result.filename })
        return
      }
      const markup = await buildPrintLayout(deck, doc.title || 'Presentation', {
        mode: printMode, perPage, noteLines, slideNumbers, thumbnails, writingFont: settings.fontStack,
      })
      if (kind === 'print') {
        if (await printSlides(markup)) report('Sent to the printer.')
      } else {
        const result = await saveSlidesPDF(doc.title || 'Presentation', markup)
        if (!result.cancelled && result.path) onexported({ path: result.path, filename: result.filename })
      }
    } catch (cause) {
      report(errorMessage(cause), true)
    } finally {
      exporting = false
    }
  }

  // ---------- sorter and filmstrip ----------

  let dragFrom = $state<number | null>(null)
  let dropAt = $state<number | null>(null)
  function slideDragStart(event: DragEvent, index: number) {
    if (locked || !event.dataTransfer) return
    const slide = deck.slides[index]
    const payload = slide
      ? JSON.stringify({
          index,
          docId: doc.id,
          slideId: slide.id,
          slideTitle: slideTitle(slide) || '',
          title: doc.title || 'Presentation',
        })
      : String(index)
    event.dataTransfer.setData('application/x-edzet-slide', payload)
    event.dataTransfer.effectAllowed = 'copyMove'
    dragFrom = index
  }
  function slideDragOver(event: DragEvent, index: number) {
    if (dragFrom === null) return
    event.preventDefault()
    event.stopPropagation()
    dropAt = index
  }
  function slideDrop(event: DragEvent, index: number) {
    if (dragFrom === null) return
    event.preventDefault()
    event.stopPropagation()
    deckEditor.move(dragFrom, index)
    dragFrom = dropAt = null
  }

  function slideMenu(event: MouseEvent, index: number) {
    deckEditor.go(index)
    const sections = deck.settings.sections ?? []
    const slide = deck.slides[index]
    const sectionItems = sections.length
      ? [
          'divider' as const,
          ...sections.map(sec => ({
            label: slide?.section === sec.id ? `Section: ${sec.title} ✓` : `Move to ${sec.title}`,
            icon: Folder,
            disabled: locked,
            run: () => deckEditor.setSlideSection(sec.id, index),
          })),
          ...(slide?.section
            ? [{ label: 'Remove from section', icon: X, disabled: locked, run: () => deckEditor.setSlideSection(undefined, index) }]
            : []),
        ]
      : []
    contextMenu.open(event, [
      { label: 'New slide', icon: Plus, shortcut: '⌘M', disabled: locked, run: () => deckEditor.addSlide() },
      { label: 'Duplicate', icon: Copy, shortcut: '⌘D', disabled: locked, run: () => deckEditor.duplicate(index) },
      { label: slide?.hidden ? 'Show in slide show' : 'Hide in slide show', icon: slide?.hidden ? Eye : EyeOff,
        disabled: locked, run: () => { deckEditor.commit(d => { const s = d.slides[index]; if (s) s.hidden = !s.hidden || undefined }) } },
      { label: 'Present from here', icon: Play, run: () => present('show', index) },
      ...(slide ? [{
        label: 'Add slide to canvas…',
        icon: VectorSquare,
        run: () => sendToCanvas.open([{
          cardKind: 'presentation',
          docId: doc.id,
          title: slideTitle(slide) || doc.title || `Slide ${index + 1}`,
          target: {
            mode: 'slide',
            slideId: slide.id,
            slideTitle: slideTitle(slide) || undefined,
          },
        }]),
      }] : []),
      ...sectionItems,
      'divider',
      { label: 'Delete', icon: Trash, danger: true, disabled: locked || deck.slides.length <= 1, run: () => deleteSlide(index) },
    ])
  }

  let filmstrip = $state<HTMLOListElement>()
  $effect(() => {
    const el = deckEditor.view === 'edit' ? (filmstrip ?? null) : null
    untrack(() => filmstripVis.connect(el))
  })
  $effect(() => {
    const el = deckEditor.view === 'sorter' ? (sorterEl ?? null) : null
    untrack(() => sorterVis.connect(el))
  })
  $effect(() => {
    const index = deckEditor.current
    void tick().then(() => filmstrip?.querySelector<HTMLElement>(`[data-index="${index}"]`)?.scrollIntoView({ block: 'nearest' }))
  })

  // ---------- source view ----------

  let sourceDraft = $state('')
  let sourceError = $state('')
  $effect(() => {
    if (deckEditor.view === 'source') {
      const body = doc.body
      untrack(() => { sourceDraft = body; sourceError = '' })
    }
  })
  function applySource() {
    try {
      const parsed = parse(sourceDraft)
      deckEditor.commit(d => { d.settings = parsed.settings; d.slides = parsed.slides })
      sourceError = ''
      report('Source applied.')
    } catch (cause) {
      sourceError = errorMessage(cause)
    }
  }

  // ---------- inline AI on slide text ----------

  let slip = $state.raw<SlipTarget | null>(null)
  let slipReview = $state<SlipReview | null>(null)
  let slipBusy = $state(false)
  let slipElement = ''

  async function openSlip(initial?: string) {
    if (standalone) return
    const el = deckEditor.element
    const slide = deckEditor.slide
    if (!el || !slide || deckEditor.master || el.type !== 'text' && el.type !== 'shape') {
      report('Select a text box to use AI on its text.', true)
      return
    }
    if (!await documentEditor.flush()) return
    const body = documentEditor.draft?.document.body ?? ''
    const range = elementRange(body, slide.id, el.id, deck)
    if (!range) {
      report('This text cannot be edited by AI in place. Simplify its lines starting with --- or <!-- first.', true)
      return
    }
    const field = textField
    const caret = range.end
    let scope = { start: range.start, end: range.end, text: range.text }
    let kind: SlipTarget['kind'] = range.text.trim() ? 'paragraph' : 'line'
    if (field && field.selectionStart !== field.selectionEnd) {
      kind = 'selection'
      scope = { start: range.start + field.selectionStart, end: range.start + field.selectionEnd, text: range.text.slice(field.selectionStart, field.selectionEnd) }
    }
    slipElement = el.id
    slip = { source: body, kind, scope, caret: kind === 'line' ? range.start : caret, inBlock: false, initial }
  }

  async function closeSlip() {
    slip = null
    slipReview = null
    slipBusy = false
    await tick()
    if (documentEditor.inlinePaused && !slip) documentEditor.resumeAfterInline()
    if (slipElement) deckEditor.selected = slipElement
  }

  $effect(() => {
    if (!disabled) return
    untrack(() => {
      if (slip && !slipBusy) void closeSlip()
    })
  })
</script>

<!-- svelte-ignore a11y_no_static_element_interactions (Keyboard shortcuts supplement the toolbar buttons.) -->
<div class="deck-workspace" lang="en" dir="ltr" onkeydown={keydown} onpaste={paste}>
  <ToolbarTabs label="Presentation tools" storageKey="slides" tabs={toolbarTabs} class="deck-toolbar">
    {#snippet lead()}
      <Button variant="ghost" class="icon" title="Undo (⌘Z)" aria-label="Undo" disabled={locked || !deckEditor.canUndo} onclick={() => deckEditor.undo()}><Undo2 size={15} strokeWidth={1.75} /></Button>
      <Button variant="ghost" class="icon" title="Redo (⇧⌘Z)" aria-label="Redo" disabled={locked || !deckEditor.canRedo} onclick={() => deckEditor.redo()}><Redo2 size={15} strokeWidth={1.75} /></Button>
      <span class="tt-sep" aria-hidden="true"></span>
    {/snippet}
    {#snippet trail()}
      <div class="deck-views">
        <SegmentedControl label="Deck view" options={views} value={deckEditor.view}
          onchange={view => { deckEditor.view = view; if (view !== 'edit') deckEditor.master = null }} />
      </div>
      <DesignCheckPopover
        {deck}
        revision={deckEditor.revision}
        globalRevision={deckEditor.globalRevision}
        slideVersion={deckEditor.slideVersion}
        disabled={locked}
        onselect={idx => { deckEditor.view = 'edit'; deckEditor.go(idx) }}
      />
      <Popover label="Present" title="Present (⌘Enter)" triggerClass="primary labelled" disabled={!deck.slides.length} width="15rem">
        {#snippet trigger()}<Play size={15} strokeWidth={1.75} /><span class="tt-label">Present</span>{/snippet}
        {#snippet children(close)}
          <div class="menu" role="menu">
            <Button variant="ghost" role="menuitem" onclick={() => { close(); present('show', 0) }}><Presentation size={14} strokeWidth={1.75} />From start</Button>
            <Button variant="ghost" role="menuitem" onclick={() => { close(); present('show', deckEditor.current) }}><Play size={14} strokeWidth={1.75} />From this slide</Button>
            <Button variant="ghost" role="menuitem" onclick={() => { close(); present('presenter', deckEditor.current) }}><MonitorPlay size={14} strokeWidth={1.75} />Presenter view</Button>
            <Button variant="ghost" role="menuitem" onclick={() => { close(); present('rehearse', 0) }}><Timer size={14} strokeWidth={1.75} />Rehearse</Button>
          </div>
        {/snippet}
      </Popover>
      <Popover label="Export" title="PowerPoint, PDF and print" triggerClass="secondary labelled" disabled={exporting} width="18rem">
        {#snippet trigger()}<FileDown size={15} strokeWidth={1.75} /><span class="tt-label">Export</span>{/snippet}
        {#snippet children(close)}
          <div class="form">
            <Button variant="ghost" class="wide" onclick={() => void exportDeck('pptx', close)}><FileDown size={14} strokeWidth={1.75} />PowerPoint (.pptx)</Button>
            <hr />
            <label>Print layout
              <Select bind:value={printMode}>
                <option value="slides">Slides</option><option value="handouts">Handouts</option><option value="notes">Notes pages</option>
              </Select>
            </label>
            <label>Slides per page
              <Select disabled={printMode !== 'handouts'} bind:value={perPage}>{#each [1, 2, 3, 4, 6] as n (n)}<option value={n}>{n}</option>{/each}</Select>
            </label>
            <label class="check"><Checkbox disabled={printMode !== 'handouts'} bind:checked={noteLines} />Lines for notes</label>
            <label class="check"><Checkbox disabled={printMode !== 'handouts'} bind:checked={thumbnails} />Slide thumbnails</label>
            <label class="check"><Checkbox bind:checked={slideNumbers} />Slide numbers</label>
            <div class="row">
              <Button onclick={() => void exportDeck('pdf', close)}><FileDown size={14} strokeWidth={1.75} />Save PDF</Button>
              <Button onclick={() => void exportDeck('print', close)}><Printer size={14} strokeWidth={1.75} />Print</Button>
            </div>
          </div>
        {/snippet}
      </Popover>
    {/snippet}
    {#snippet children(tab)}
      {#if tab === 'home'}
        <Popover label="New slide" title="New slide from a layout (⌘M)" triggerClass="ghost labelled" disabled={locked} width="14rem">
          {#snippet trigger()}<Plus size={15} strokeWidth={1.75} /><span class="tt-label">New slide</span>{/snippet}
          {#snippet children(close)}
            <div class="menu" role="menu">
              {#each deck.settings ? Object.keys(deck.settings.masters) : [] as layout (layout)}
                <Button variant="ghost" role="menuitem" onclick={() => { close(); deckEditor.addSlide(layout) }}>
                  <LayoutTemplate size={14} strokeWidth={1.75} />{deck.settings.masters[layout].name || LAYOUT_LABELS[layout] || layout}
                </Button>
              {/each}
            </div>
          {/snippet}
        </Popover>
        <Button variant="ghost" class="icon" title="Duplicate slide (⌘D)" aria-label="Duplicate slide" disabled={locked} onclick={() => deckEditor.duplicate()}><Copy size={15} strokeWidth={1.75} /></Button>
        <Button variant="ghost" class="icon" title="Delete slide" aria-label="Delete slide" disabled={locked || deck.slides.length <= 1} onclick={() => deleteSlide()}><Trash size={15} strokeWidth={1.75} /></Button>
      {:else if tab === 'insert'}
      <Button variant="ghost" class="labelled" title="Text box" aria-label="Insert text box" disabled={locked} onclick={insertText}><Type size={15} strokeWidth={1.75} /><span class="tt-label">Text</span></Button>
      <Popover label="Insert image" title="Image from vault assets" triggerClass="ghost labelled" disabled={locked} width="17rem">
        {#snippet trigger()}<ImageIcon size={15} strokeWidth={1.75} /><span class="tt-label">Image</span>{/snippet}
        {#snippet children(close)}{@render mediaMenu('image', close)}{/snippet}
      </Popover>
      <Popover label="Insert shape" title="Shape" triggerClass="ghost labelled" disabled={locked} width="12rem">
        {#snippet trigger()}<Shapes size={15} strokeWidth={1.75} /><span class="tt-label">Shape</span>{/snippet}
        {#snippet children(close)}
          <div class="menu" role="menu">
            <Button variant="ghost" role="menuitem" onclick={() => { close(); insertShape('rect') }}>Rectangle</Button>
            <Button variant="ghost" role="menuitem" onclick={() => { close(); insertShape('roundRect') }}>Rounded rectangle</Button>
            <Button variant="ghost" role="menuitem" onclick={() => { close(); insertShape('ellipse') }}>Ellipse</Button>
            <Button variant="ghost" role="menuitem" onclick={() => { close(); insertLine() }}>Line</Button>
          </div>
        {/snippet}
      </Popover>
      <Popover label="Insert table" title="Table" triggerClass="ghost labelled" disabled={locked} width="13rem">
        {#snippet trigger()}<Table size={15} strokeWidth={1.75} /><span class="tt-label">Table</span>{/snippet}
        {#snippet children(close)}
          <form class="table-form" onsubmit={event => { event.preventDefault(); close(); insertTable() }}>
            <label>Rows <Input type="number" min="1" max="30" bind:value={tableRows} /></label>
            <label>Columns <Input type="number" min="1" max="12" bind:value={tableColumns} /></label>
            <Button variant="primary" type="submit">Insert</Button>
          </form>
        {/snippet}
      </Popover>
      <Button variant="ghost" class="labelled" title="Chart" aria-label="Insert chart" disabled={locked} onclick={insertChart}><ChartColumn size={15} strokeWidth={1.75} /><span class="tt-label">Chart</span></Button>
      <Popover label="Insert audio or video" title="Audio or video" triggerClass="ghost labelled" disabled={locked} width="17rem">
        {#snippet trigger()}<Video size={15} strokeWidth={1.75} /><span class="tt-label">Media</span>{/snippet}
        {#snippet children(close)}
          <div class="menu">
            <p class="menu-heading">Video</p>
            {@render mediaMenu('video', close)}
            <p class="menu-heading">Audio</p>
            {@render mediaMenu('audio', close)}
          </div>
        {/snippet}
      </Popover>
      {:else}
      <DesignPanel editor={deckEditor} disabled={locked} onreport={report} onopentheme={openTheme} onlayout={setLayout} />
      <Popover label="Masters" title="Edit a layout master: changes apply to every slide using it" triggerClass={deckEditor.master ? 'secondary labelled' : 'ghost labelled'} disabled={locked} width="15rem">
        {#snippet trigger()}<Layers size={15} strokeWidth={1.75} /><span class="tt-label">Masters</span>{/snippet}
        {#snippet children(close)}
          <div class="menu" role="menu">
            {#each Object.keys(deck.settings.masters) as layout (layout)}
              <Button variant="ghost" role="menuitemradio" aria-checked={deckEditor.master === layout}
                onclick={() => { close(); deckEditor.view = 'edit'; deckEditor.master = layout; deckEditor.selected = null }}>
                {deck.settings.masters[layout].name || LAYOUT_LABELS[layout] || layout}
              </Button>
            {/each}
          </div>
        {/snippet}
      </Popover>
      {#if deckEditor.slide && !deckEditor.master}
        {@const own = deckEditor.slide.transition}
        <Popover label="Transition" title="Transition and advance timing for this slide" triggerClass="ghost labelled" disabled={locked} width="16rem">
          {#snippet trigger()}<Timer size={15} strokeWidth={1.75} /><span class="tt-label">Transition</span>{/snippet}
          {#snippet children()}
            <div class="form">
              <label>Layout
                <Select value={deckEditor.slide?.layout} onchange={event => setLayout(event.currentTarget.value)}>
                  <optgroup label="Classic">
                    {#each Object.keys(deck.settings.masters) as layout (layout)}
                      <option value={layout}>{deck.settings.masters[layout].name || LAYOUT_LABELS[layout] || layout}</option>
                    {/each}
                  </optgroup>
                  <optgroup label="Archetypes">
                    {#each builtInLayouts() as def (def.id)}
                      <option value={def.id}>{def.name}</option>
                    {/each}
                  </optgroup>
                  {#if Object.keys(deck.settings.layouts ?? {}).length > 0}
                    <optgroup label="Custom">
                      {#each Object.entries(deck.settings.layouts ?? {}) as [id, def] (id)}
                        <option value={id}>{def.name || id}</option>
                      {/each}
                    </optgroup>
                  {/if}
                </Select>
              </label>
              <label>Transition
                <Select value={own ? own.type : 'deck'} onchange={event => event.currentTarget.value === 'deck' ? slideTransition(null) : slideTransition({ type: event.currentTarget.value })}>
                  <option value="deck">Deck default ({deck.settings.transition.type})</option>
                  <option value="none">None</option><option value="fade">Fade</option><option value="slide">Slide</option>
                </Select>
              </label>
              <label>Advance
                <Select value={(own ?? deck.settings.transition).advance ?? 'click'} onchange={event => slideTransition({ advance: event.currentTarget.value })}>
                  <option value="click">On click</option><option value="delay">After delay</option><option value="media">After media finishes</option>
                </Select>
              </label>
              {#if (own ?? deck.settings.transition).advance === 'delay'}
                <label>Delay seconds
                  <Input type="number" min="1" max="600" value={(own ?? deck.settings.transition).delaySeconds ?? 5}
                    onchange={event => slideTransition({ delaySeconds: Math.max(1, Number(event.currentTarget.value) || 5) })} />
                </label>
              {/if}
            </div>
          {/snippet}
        </Popover>
      {/if}
      {/if}
    {/snippet}
  </ToolbarTabs>

  {#if deckEditor.master}
    {@const background = effectiveBackground(deck.settings.masters[deckEditor.master]?.background)}
    <div class="master-banner" role="status">
      <Layers size={14} strokeWidth={1.75} />
      <span>Editing master <strong>{deck.settings.masters[deckEditor.master]?.name || deckEditor.master}</strong>. Changes apply to {masterUsers} {masterUsers === 1 ? 'slide' : 'slides'}.</span>
      <label class="inline">Background
        <ColorInput value={resolveColor(deck.settings.theme, resolvedTheme.roles, background?.color, resolvedTheme.roles.surface)}
          onchange={event => { const name = deckEditor.master!; const value = event.currentTarget.value; deckEditor.commit(d => { d.settings.masters[name].background = value }) }} />
      </label>
      <Button variant="ghost" size="sm" onclick={() => { deckEditor.master = null; deckEditor.selected = null }}><X size={13} strokeWidth={1.75} />Done</Button>
    </div>
  {/if}

  {#if deckEditor.view === 'edit' && selected && !locked}
    {@render formatBar()}
  {/if}

  {#if !standalone && documentEditor.conflict}
    <div class="deck-notice deck-conflict" role="alert">
      <p dir="auto">This presentation changed outside this view. Live updates are paused until you review.</p>
      <Button onclick={() => onreview?.()} title="Compare your edits with the saved presentation">Review</Button>
    </div>
  {/if}
  {#if notice || deckEditor.error}
    <p class="deck-notice" class:error={noticeFailed || !!deckEditor.error} role={noticeFailed || deckEditor.error ? 'alert' : 'status'} dir="auto">{deckEditor.error || notice}</p>
  {/if}

  <div class="deck-body">
    {#if deckEditor.view === 'edit'}
      <aside class="filmstrip-pane" aria-label="Slides">
        <div class="filmstrip-head">
          <span class="filmstrip-count">{deck.slides.length} {deck.slides.length === 1 ? 'slide' : 'slides'}</span>
          <Button variant="ghost" size="sm" aria-label="Add section" title="Add a deck section" disabled={locked} onclick={addSection}>
            <FolderPlus size={13} strokeWidth={1.75} /><span>Section</span>
          </Button>
        </div>
        <ol class="filmstrip" bind:this={filmstrip} bind:contentRect={stripBox} style:--number-gutter={numberGutter + 'px'}
          style:--thumb-block-size={thumbnailHeight > 0 ? Math.round(thumbnailHeight + 10) + 'px' : undefined}
          role="listbox" aria-label="Slides" tabindex="0"
          aria-activedescendant={deck.slides[deckEditor.current] ? `slide-${deck.slides[deckEditor.current].id}` : undefined}>
          {#if sectionedSlides}
            {#each sectionedSlides.sections as sec (sec.id)}
              {@const collapsed = !!collapsedSections[sec.id]}
              {@const secSlides = sectionedSlides.bySection.get(sec.id) ?? []}
              <li class="section-group" role="presentation">
                <div class="section-header">
                  <Button variant="ghost" size="xs" class="icon" aria-label={collapsed ? `Expand ${sec.title}` : `Collapse ${sec.title}`}
                    title={collapsed ? 'Expand section' : 'Collapse section'} onclick={() => toggleSection(sec.id)}>
                    {#if collapsed}<Folder size={13} strokeWidth={1.75} />{:else}<FolderOpen size={13} strokeWidth={1.75} />{/if}
                  </Button>
                  {#if renamingSectionId === sec.id}
                    <Input class="section-rename" dir="auto" aria-label="Section title" bind:value={renamingSectionTitle}
                      onblur={() => commitRenameSection(sec.id)}
                      onkeydown={e => {
                        if (e.isComposing || e.keyCode === 229) return
                        if (e.key === 'Enter') { e.preventDefault(); commitRenameSection(sec.id) }
                        else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); renamingSectionId = null }
                      }} />
                  {:else}
                    <Button variant="plain" class="section-title" dir="auto" title={sec.title + ' · Double-click to rename section'}
                      ondblclick={() => startRenameSection(sec.id, sec.title)}>{sec.title}</Button>
                  {/if}
                  <Button variant="plain" class="section-variant" title="Cycle section default variant" disabled={locked}
                    onclick={() => cycleSectionVariant(sec.id, sec.variant)}>{sectionVariantLabel(sec.variant)}</Button>
                  <Button variant="ghost" size="xs" class="icon danger" aria-label={`Delete ${sec.title}`} title="Delete section" disabled={locked}
                    onclick={() => deckEditor.removeSection(sec.id)}><Trash size={12} strokeWidth={1.75} /></Button>
                </div>
                {#if !collapsed}
                  <ol class="section-slides">
                    {#each secSlides as { slide, index } (slide.id)}
                      {@render thumbnail(slide, index)}
                    {/each}
                  </ol>
                {/if}
              </li>
            {/each}
            {#if sectionedSlides.ungrouped.length}
              <li class="section-group" role="presentation">
                <div class="ungrouped-label">Ungrouped</div>
                <ol class="section-slides">
                  {#each sectionedSlides.ungrouped as { slide, index } (slide.id)}
                    {@render thumbnail(slide, index)}
                  {/each}
                </ol>
              </li>
            {/if}
          {:else}
            {#each deck.slides as slide, index (slide.id)}
              {@render thumbnail(slide, index)}
            {/each}
          {/if}
        </ol>
      </aside>
      <section class="stage-column">
        <div class="stage" bind:contentRect={stageBox} role="presentation"
          ondragover={event => { if (event.dataTransfer?.types.includes('Files') && !locked) { event.preventDefault(); event.stopPropagation() } }}
          ondrop={dropOnCanvas}>
          {#if canvasWidth > 0 && (deckEditor.slide || deckEditor.master)}
            <div class="canvas-frame" class:ai-frame={aiRuns.length > 0 || !!canvasGlow} data-ai={canvasGlow ?? 'work'} aria-busy={aiRuns.length > 0}>
              <SlideCanvas bind:this={canvas} editor={deckEditor} width={canvasWidth} disabled={locked} {mediaVersion}
                ontextarea={field => { textField = field }} />
            </div>
          {/if}
        </div>
        {#if !standalone && slip && documentEditor.draft}
          <div class="slip-host">
            <InlineSlip documentId={doc.id} target={slip} body={documentEditor.draft.document.body} blocks={[]} allowMergeField={false}
              bind:review={slipReview} bind:busy={slipBusy} {onsetup}
              onclose={() => closeSlip()} onblock={() => undefined} onreopen={instruction => { closeSlip(); void openSlip(instruction) }} />
          </div>
        {:else if deckEditor.slide && !deckEditor.master}
          <label class="notes">
            <span class="notes-label">Speaker notes <span class="private">· Only you see these</span></span>
            <Textarea dir="auto" rows={4} placeholder="Notes for this slide" disabled={locked} value={deckEditor.slide.notes}
              oninput={event => deckEditor.setNotes(event.currentTarget.value)} />
          </label>
        {/if}
      </section>
    {:else if deckEditor.view === 'sorter'}
      <ol class="sorter" bind:this={sorterEl} bind:contentRect={sorterBox}
        style:--sorter-block-size={sorterHeight > 0 ? Math.round(sorterHeight + 44) + 'px' : undefined}
        role="listbox" aria-label="Slide sorter">
        {#each deck.slides as slide, index (slide.id)}
          <li role="option" aria-selected={index === deckEditor.current} class:hidden-slide={slide.hidden}
            class:ai-frame={slideGlow.has(index)} data-ai={slideGlow.get(index)}
            class:drop-target={dropAt === index && dragFrom !== index}
            use:sorterVis.observe={index}
            draggable={!locked} ondragstart={event => slideDragStart(event, index)} ondragover={event => slideDragOver(event, index)}
            ondrop={event => slideDrop(event, index)} ondragend={() => { dragFrom = dropAt = null }}
            onclick={() => deckEditor.go(index)} onkeydown={event => { if (event.key === 'Enter') { deckEditor.go(index); deckEditor.view = 'edit' } }} ondblclick={() => { deckEditor.go(index); deckEditor.view = 'edit' }}
            oncontextmenu={event => slideMenu(event, index)}>
            <div class="sorter-preview">
              {#if sorterWidth > 0}
                {#if sorterVis.isVisible(index, deckEditor.current)}
                  <SlideView {deck} {slide} width={sorterWidth} {mediaVersion} {resolvedTheme} label={slideTitle(slide) || `Slide ${index + 1}`} />
                {:else}
                  <div class="slide-placeholder" role="img" aria-label={slideTitle(slide) || `Slide ${index + 1}`}
                    style:inline-size={sorterWidth + 'px'} style:block-size={sorterHeight + 'px'} style:background={slideBg(slide)}></div>
                {/if}
              {/if}
            </div>
            <span class="caption"><span class="number">{index + 1}</span><bdi dir="auto">{slideTitle(slide)}</bdi>{#if slide.hidden}<EyeOff size={12} aria-label="Hidden" />{/if}</span>
          </li>
        {/each}
      </ol>
    {:else}
      <section class="source">
        <p class="source-help">Portable Markdown: the deck line holds theme, size and masters (stored as <code>deck</code> frontmatter in the file), <code>---</code> separates slides, and <code>&lt;!-- notes --&gt;</code> holds speaker notes.</p>
        <Textarea class="source-text" dir="ltr" spellcheck="false" bind:value={sourceDraft} disabled={locked} aria-label="Deck source" />
        {#if sourceError}<p class="error" role="alert">{sourceError}</p>{/if}
        <div class="row">
          <Button variant="primary" disabled={locked || sourceDraft === doc.body} onclick={applySource}>Apply</Button>
          <Button variant="ghost" disabled={sourceDraft === doc.body} onclick={() => { sourceDraft = doc.body; sourceError = '' }}>Revert</Button>
        </div>
      </section>
    {/if}
  </div>
</div>

{#snippet thumbnail(slide: Slide, index: number)}
  <li id={`slide-${slide.id}`} role="option" aria-selected={index === deckEditor.current && !deckEditor.master} data-index={index}
    class:hidden-slide={slide.hidden} class:drop-target={dropAt === index && dragFrom !== index}
    class:ai-frame={slideGlow.has(index)} data-ai={slideGlow.get(index)}
    use:filmstripVis.observe={index}
    draggable={!locked} ondragstart={event => slideDragStart(event, index)} ondragover={event => slideDragOver(event, index)}
    ondrop={event => slideDrop(event, index)} ondragend={() => { dragFrom = dropAt = null }}
    onclick={() => deckEditor.go(index)} onkeydown={event => { if (event.key === 'Enter') deckEditor.go(index) }} oncontextmenu={event => slideMenu(event, index)}>
    <span class="number">{index + 1}</span>
    {#if thumbnailWidth > 0}
      {#if filmstripVis.isVisible(index, deckEditor.current)}
        <SlideView {deck} {slide} width={thumbnailWidth} {mediaVersion} {resolvedTheme} label={slideTitle(slide) || `Slide ${index + 1}`} />
      {:else}
        <div class="slide-placeholder" role="img" aria-label={slideTitle(slide) || `Slide ${index + 1}`}
          style:inline-size={thumbnailWidth + 'px'} style:block-size={thumbnailHeight + 'px'} style:background={slideBg(slide)}></div>
      {/if}
    {/if}
  </li>
{/snippet}

{#snippet mediaMenu(kind: MediaKind, close: () => void)}
  <div class="media-menu">
    <Button variant="ghost" class="wide" onclick={() => void pickAndInsert(kind, close)}><Plus size={14} strokeWidth={1.75} />Import {kind}</Button>
    <Button variant="ghost" class="wide" onclick={() => void loadMedia(kind)}>Vault {kind === 'audio' ? 'audio' : kind + 's'}</Button>
    {#if mediaLoading[kind]}
      <p class="muted" role="status">Loading</p>
    {:else if mediaLoaded[kind] && mediaItems[kind].length === 0}
      <p class="muted" role="status">No vault {kind === 'audio' ? 'audio' : kind + 's'} found.</p>
    {/if}
    {#each mediaItems[kind] as item (item.path)}
      <Button variant="ghost" class="wide asset" title={item.path}
        onclick={() => { close(); void insertMediaPath(encodeMediaPath(item.path), kind) }}><bdi dir="auto">{item.name}</bdi></Button>
    {/each}
  </div>
{/snippet}

{#snippet formatBar()}
  {@const el = selected!}
  <!-- svelte-ignore a11y_interactive_supports_focus (Preserve canvas textarea focus and selection when clicking format buttons.) -->
  <div class="format-bar" role="toolbar" aria-label="Format"
    onmousedown={event => { if ((event.target as HTMLElement).closest('button')) event.preventDefault() }}>
    {#if el.type === 'text' || el.type === 'shape' || el.type === 'table'}
      <Input class="font" list="deck-fonts" placeholder="Font" title="Font family (empty uses the theme)" value={el.style?.fontFamily ?? ''}
        onchange={event => setStyle({ fontFamily: event.currentTarget.value.trim() || undefined })} />
      <datalist id="deck-fonts">
        <option value="MV Faseyha"></option><option value="Faruma"></option><option value="Noto Sans Thaana"></option>
        <option value="Georgia"></option><option value="Helvetica"></option><option value="system-ui"></option>
      </datalist>
      <Input class="size" type="number" min="8" max="200" title="Font size" aria-label="Font size" value={style.fontSize ?? 24}
        onchange={event => setStyle({ fontSize: Math.max(8, Math.min(200, Number(event.currentTarget.value) || 24)) })} />
      <Button variant="ghost" class="icon glyph" aria-pressed={!!style.bold} title="Bold (or wrap the selected text)" aria-label="Bold" onclick={() => emphasis('bold')}><strong>B</strong></Button>
      <Button variant="ghost" class="icon glyph" aria-pressed={!!style.italic} title="Italic (or wrap the selected text)" aria-label="Italic" onclick={() => emphasis('italic')}><em>I</em></Button>
      <span class="format-sep" aria-hidden="true"></span>
      <Button variant="ghost" class="icon" aria-pressed={!style.align || style.align === 'start'} title="Align to start" aria-label="Align to start" onclick={() => setStyle({ align: 'start' })}><TextAlignStart size={15} strokeWidth={1.75} /></Button>
      <Button variant="ghost" class="icon" aria-pressed={style.align === 'center'} title="Center" aria-label="Center" onclick={() => setStyle({ align: 'center' })}><TextAlignCenter size={15} strokeWidth={1.75} /></Button>
      <Button variant="ghost" class="icon" aria-pressed={style.align === 'end'} title="Align to end" aria-label="Align to end" onclick={() => setStyle({ align: 'end' })}><TextAlignEnd size={15} strokeWidth={1.75} /></Button>
      {#if el.type !== 'table'}
        <Button variant="ghost" class="icon" title="Bulleted list" aria-label="Bulleted list" onclick={() => editLines(line => toggleList(line, 'bullet'))}><List size={15} strokeWidth={1.75} /></Button>
        <Button variant="ghost" class="icon" title="Numbered list" aria-label="Numbered list" onclick={() => editLines(line => toggleList(line, 'number'))}><ListOrdered size={15} strokeWidth={1.75} /></Button>
        <Button variant="ghost" class="icon" title="Indent" aria-label="Indent" onclick={() => editLines(line => indentLine(line, 1))}><ListIndentIncrease size={15} strokeWidth={1.75} /></Button>
        <Button variant="ghost" class="icon" title="Outdent" aria-label="Outdent" onclick={() => editLines(line => indentLine(line, -1))}><ListIndentDecrease size={15} strokeWidth={1.75} /></Button>
      {/if}
      <span class="format-sep" aria-hidden="true"></span>
      <label class="swatch" title="Text colour"><span class="sr-only">Text colour</span>
        <ColorInput value={style.color || deck.settings.theme.text} onchange={event => setStyle({ color: event.currentTarget.value })} /></label>
    {/if}
    {#if el.type === 'shape' || el.type === 'text' || el.type === 'line' || el.type === 'table'}
      {#if el.type !== 'line' && el.type !== 'table'}
        <label class="swatch" title="Fill"><span class="sr-only">Fill</span>
          <ColorInput value={style.fill || (el.type === 'shape' ? deck.settings.theme.accent : '#ffffff')} onchange={event => setStyle({ fill: event.currentTarget.value })} /></label>
      {/if}
      <label class="swatch" title={el.type === 'line' ? 'Line colour' : 'Outline'}><span class="sr-only">Outline</span>
        <ColorInput value={style.stroke || deck.settings.theme.text} onchange={event => setStyle({ stroke: event.currentTarget.value, strokeWidth: style.strokeWidth || 2 })} /></label>
      {#if el.type !== 'table'}
        <Input class="size" type="number" min="0" max="40" title="Outline width" aria-label="Outline width" value={style.strokeWidth ?? 0}
          onchange={event => setStyle({ strokeWidth: Math.max(0, Math.min(40, Number(event.currentTarget.value) || 0)) })} />
      {/if}
    {/if}
    {#if el.type === 'shape'}
      <Select value={el.shape ?? 'rect'} aria-label="Shape" onchange={event => deckEditor.updateElement(el.id, { shape: event.currentTarget.value })}>
        <option value="rect">Rectangle</option><option value="roundRect">Rounded</option><option value="ellipse">Ellipse</option>
      </Select>
    {/if}
    {#if el.type === 'table'}
      <Button variant="ghost" size="sm" onclick={() => tableEdit('add-row')}>+ Row</Button>
      <Button variant="ghost" size="sm" onclick={() => tableEdit('remove-row')}>− Row</Button>
      <Button variant="ghost" size="sm" onclick={() => tableEdit('add-column')}>+ Column</Button>
      <Button variant="ghost" size="sm" onclick={() => tableEdit('remove-column')}>− Column</Button>
      <Button variant="ghost" size="sm" onclick={() => void canvas?.edit(el.id)}>Edit cells</Button>
    {/if}
    {#if el.type === 'chart'}
      <Button variant="ghost" size="sm" onclick={openChartEditor}><ChartColumn size={14} strokeWidth={1.75} />Edit data</Button>
    {/if}
    {#if el.type === 'image' || el.type === 'audio' || el.type === 'video'}
      <Input class="alt" placeholder="Description" dir="auto" title="Alternative text" value={el.alt ?? ''}
        onchange={event => deckEditor.updateElement(el.id, { alt: event.currentTarget.value.trim() || undefined })} />
    {/if}
    <span class="format-sep end" aria-hidden="true"></span>
    {#if (el.type === 'text' || el.type === 'shape') && !deckEditor.master}
      <Button variant="ghost" class="labelled" aria-label="AI" title="Draft, rewrite or translate this text with AI (⌘K)" onclick={() => void openSlip()}><Sparkles size={15} strokeWidth={1.75} /><span class="tt-label">AI</span></Button>
    {/if}
    <Button variant="ghost" class="icon" title="Bring forward" aria-label="Bring forward" onclick={() => deckEditor.reorderElement(el.id, 1)}><ArrowUp size={15} strokeWidth={1.75} /></Button>
    <Button variant="ghost" class="icon" title="Send backward" aria-label="Send backward" onclick={() => deckEditor.reorderElement(el.id, -1)}><ArrowDown size={15} strokeWidth={1.75} /></Button>
    <Button variant="ghost" class="icon danger" title="Delete element (Delete)" aria-label="Delete element" onclick={() => deckEditor.removeElement(el.id)}><Trash size={15} strokeWidth={1.75} /></Button>
  </div>
{/snippet}

{#if themeDraft}
  <Modal title="Theme" onclose={() => { themeDraft = null }} footer={themeFooter}>
    <div class="theme-form">
      <div class="presets" role="group" aria-label="Theme presets">
        {#each themePresets as preset (preset.name)}
          <Button class="preset" title={preset.name} onclick={() => {
            if (!themeDraft) return
            themeDraft.theme = customizeTheme(themeDraft.theme, { ...themeDraft.theme, ...preset }, { preset: true })
            themeDraft.presetApplied = true
          }}
            style="background: {preset.background}; color: {preset.text}">
            <span style:background={preset.accent}></span>{preset.name}
          </Button>
        {/each}
      </div>
      <div class="grid">
        <label>Background <ColorInput bind:value={themeDraft.theme.background} /></label>
        <label>Text <ColorInput bind:value={themeDraft.theme.text} /></label>
        <label>Accent <ColorInput bind:value={themeDraft.theme.accent} /></label>
        <label>Second accent <ColorInput value={themeDraft.theme.accent2 || '#b45309'} oninput={event => { if (themeDraft) themeDraft.theme.accent2 = event.currentTarget.value }} /></label>
        <label>Heading font <Input list="deck-fonts-theme" placeholder="Edzet typography" value={themeDraft.theme.headingFont ?? ''} oninput={event => { if (themeDraft) themeDraft.theme.headingFont = event.currentTarget.value }} /></label>
        <label>Body font <Input list="deck-fonts-theme" placeholder="Edzet typography" value={themeDraft.theme.bodyFont ?? ''} oninput={event => { if (themeDraft) themeDraft.theme.bodyFont = event.currentTarget.value }} /></label>
        <datalist id="deck-fonts-theme"><option value="MV Faseyha"></option><option value="Faruma"></option><option value="Noto Sans Thaana"></option><option value="Georgia"></option><option value="Helvetica"></option></datalist>
        <label>Slide size
          <Select bind:value={themeDraft.size}><option value="16:9">Widescreen 16:9</option><option value="4:3">Standard 4:3</option></Select>
        </label>
        <label>Transition
          <Select bind:value={themeDraft.transition.type}><option value="none">None</option><option value="fade">Fade</option><option value="slide">Slide</option></Select>
        </label>
        <label>Advance
          <Select bind:value={themeDraft.transition.advance}><option value="click">On click</option><option value="delay">After delay</option><option value="media">After media finishes</option></Select>
        </label>
        {#if themeDraft.transition.advance === 'delay'}
          <label>Delay seconds <Input type="number" min="1" max="600" value={themeDraft.transition.delaySeconds ?? 5}
            oninput={event => { if (themeDraft) themeDraft.transition.delaySeconds = Math.max(1, Number(event.currentTarget.value) || 5) }} /></label>
        {/if}
      </div>
      <p class="muted">Empty fonts use your Edzet writing and system fonts. Theme changes apply to every slide.</p>
    </div>
  </Modal>
{/if}

{#snippet themeFooter()}
  <Button onclick={() => { themeDraft = null }}>Cancel</Button>
  <Button variant="primary" onclick={saveTheme}>Apply</Button>
{/snippet}

{#if chartDraft}
  <Modal title="Chart data" onclose={() => { chartDraft = null }} footer={chartFooter}>
    <div class="chart-form">
      <div class="row">
        <label>Type
          <Select bind:value={chartDraft.type}><option value="bar">Bar</option><option value="line">Line</option><option value="pie">Pie</option></Select>
        </label>
        <label class="grow">Title <Input dir="auto" bind:value={chartDraft.title} /></label>
      </div>
      <div class="data-grid" style:grid-template-columns={`8rem repeat(${chartDraft.series.length}, minmax(5rem, 1fr)) auto`}>
        <span></span>
        {#each chartDraft.series as series, s (s)}
          <Input dir="auto" aria-label={`Series ${s + 1} name`} bind:value={series.name} />
        {/each}
        <Button variant="ghost" size="sm" onclick={() => chartDraft?.series.push({ name: `Series ${chartDraft.series.length + 1}`, values: chartDraft.labels.map(() => 0) })}>+ Series</Button>
        {#each chartDraft.labels as _, i (i)}
          <Input dir="auto" aria-label={`Label ${i + 1}`} bind:value={chartDraft.labels[i]} />
          {#each chartDraft.series as series, s (s)}
            <Input type="number" step="any" aria-label={`${series.name} ${chartDraft.labels[i]}`} bind:value={series.values[i]} />
          {/each}
          <Button variant="ghost" size="sm" aria-label={`Remove row ${i + 1}`} onclick={() => { chartDraft?.labels.splice(i, 1); chartDraft?.series.forEach(series => series.values.splice(i, 1)) }}>Remove</Button>
        {/each}
      </div>
      <div class="row">
        <Button variant="ghost" size="sm" onclick={() => { chartDraft?.labels.push(`Item ${chartDraft.labels.length + 1}`); chartDraft?.series.forEach(series => series.values.push(0)) }}>+ Row</Button>
        {#if chartDraft.series.length > 1}
          <Button variant="ghost" size="sm" onclick={() => chartDraft?.series.pop()}>− Series</Button>
        {/if}
      </div>
    </div>
  </Modal>
{/if}

{#snippet chartFooter()}
  <Button onclick={() => { chartDraft = null }}>Cancel</Button>
  <Button variant="primary" onclick={saveChart}>Apply</Button>
{/snippet}

{#if show}
  <PresentMode {deck} documentId={doc.id} source={deckEditor.source} start={show.start} view={show.view} onexit={endShow} />
{/if}

<style>
  .deck-workspace { flex: 1; min-block-size: 0; min-inline-size: 0; container-type: inline-size; container-name: deck; display: flex; flex-direction: column; background: var(--frame); }
  /* The tabbed toolbar (ToolbarTabs) owns the chrome and the control grammar; the format bar is one row that scrolls, never wraps. */
  .format-bar {
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    flex: none;
    gap: 2px;
    min-block-size: 37px;
    padding: 4px 8px;
    overflow-x: auto;
    overscroll-behavior-inline: contain;
    scrollbar-width: thin;
    border-block-end: 1px solid var(--line);
    background: var(--paper);
  }
  .format-bar > :global(*) { flex: none; }
  .format-sep { inline-size: 1px; block-size: 18px; margin-inline: 4px; background: var(--bezel); }
  .format-sep.end { margin-inline-start: auto; }
  .format-sep:first-child { display: none; }
  /* The Masthead's control grammar: compact 28px controls, muted until hovered
     or pressed. Popover contents keep their own menu styling. */
  .format-bar :global(button:not([popover] *)) {
    min-block-size: var(--h-compact);
    padding: 2px 8px;
    border-radius: var(--r-control);
    font-size: var(--fs-13);
  }
  .format-bar :global(button.icon:not([popover] *)) { inline-size: var(--h-compact); padding: 0; }
  .format-bar :global(button.ghost:not([popover] *, .danger)) { color: var(--muted); }
  .format-bar :global(button.ghost:not([popover] *, :disabled):hover) { background: var(--pill); color: var(--ink); }
  .format-bar :global(button.ghost:not([popover] *):is([aria-pressed='true'], [aria-expanded='true'])) { background: var(--tree-active); color: var(--ink); }
  .format-bar :global(button.ghost:not([popover] *):disabled) { color: var(--quiet); }
  :global(.deck-toolbar) :global(button.secondary:not([popover] *)) { background: var(--surface); color: var(--ink); }
  :global(.deck-toolbar) :global(button.secondary:not([popover] *, :disabled):is(:hover, [aria-expanded='true'])) { background: color-mix(in srgb, var(--ink) 8%, var(--surface)); }
  .format-bar :global(:is(input, select)) { min-block-size: 0; block-size: var(--h-compact); padding-block: 2px; font-size: var(--fs-13); font-variant-numeric: tabular-nums; }
  .format-bar :global(input:is(.font, .size, .alt)) { padding-inline: 6px; border-radius: var(--r-chip); }
  .format-bar :global(button.labelled) { display: inline-flex; align-items: center; gap: 6px; padding-inline: 8px 10px; }
  .format-bar :global(.glyph) { font-family: Georgia, serif; font-size: var(--fs-15); }
  .deck-views { flex: none; margin-inline-end: 3px; --ui-choice-bg: var(--pill); --ui-choice-selected: var(--paper); }
  .deck-views :global(.ui-choices) { flex-wrap: nowrap; gap: 2px; }
  .deck-views :global(.ui-choices > button) { padding-inline: 8px; white-space: nowrap; }
  .menu, .media-menu, .form { display: flex; flex-direction: column; gap: var(--ui-row-gap); padding: 4px; }
  .menu :global(button), .form :global(.wide), .media-menu :global(.wide) { flex: none; display: flex; align-items: center; gap: 8px; justify-content: flex-start; inline-size: 100%; text-align: start; }
  .menu-heading { margin: 6px 8px 2px; color: var(--muted); font-size: var(--fs-12); }
  .media-menu :global(.asset) { font-size: var(--fs-13); }
  .form { gap: 8px; padding: 8px; }
  .form label, .table-form label, .grid label, .chart-form label { display: flex; flex-direction: column; gap: 4px; font-size: var(--fs-13); color: var(--muted); }
  .form label.check { flex-direction: row; align-items: center; gap: 8px; color: var(--ink); }
  .form hr { inline-size: 100%; border: 0; border-block-start: 1px solid var(--line); margin: 2px 0; }
  .row { display: flex; gap: 8px; align-items: end; flex-wrap: wrap; }
  .row :global(button) { display: inline-flex; align-items: center; gap: 6px; }
  .table-form { display: grid; gap: 8px; padding: 10px; }
  .master-banner {
    display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; min-inline-size: 0; padding: 6px 14px;
    background: var(--accent-tint); color: var(--accent); font-size: var(--fs-13);
  }
  .master-banner span { flex: 1 1 12rem; min-inline-size: 0; }
  .master-banner .inline { display: inline-flex; align-items: center; gap: 6px; color: var(--ink); }
  .master-banner :global(button) { display: inline-flex; align-items: center; gap: 4px; }
  .deck-notice { margin: 0; padding: 6px 14px; font-size: var(--fs-13); background: var(--paper); border-block-end: 1px solid var(--line); }
  .deck-notice.error { color: var(--danger); }
  .deck-conflict { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; min-inline-size: 0; color: var(--danger); }
  .deck-conflict p { margin: 0; flex: 1 1 14rem; min-inline-size: 0; }
  .format-bar :global(input.font) { inline-size: clamp(90px, 15cqi, 140px); max-inline-size: 100%; min-inline-size: 0; }
  .format-bar :global(input.size) { inline-size: 54px; margin-inline-end: 3px; }
  .format-bar :global(input.alt) { inline-size: 14rem; max-inline-size: 100%; min-inline-size: 0; }
  .format-bar :global(select) { inline-size: auto; }
  .swatch { position: relative; display: inline-grid; place-items: center; inline-size: var(--h-compact); block-size: var(--h-compact); border-radius: var(--r-control); }
  .swatch:hover { background: var(--pill); }
  .format-bar .swatch :global(input) { inline-size: 18px; block-size: 18px; padding: 0; border: 0; border-radius: var(--r-paper); background: none; cursor: pointer; box-shadow: var(--raise-1); }
  .swatch :global(input::-webkit-color-swatch-wrapper) { padding: 0; }
  .swatch :global(input::-webkit-color-swatch) { border: none; border-radius: var(--r-paper); }
  .swatch:focus-within { background: var(--selection); }
  .sr-only { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .format-bar :global(button.danger), .section-header :global(button.danger) { color: var(--danger); }
  .deck-body { flex: 1; min-block-size: 0; min-inline-size: 0; display: flex; }
  .filmstrip-pane {
    flex: none;
    inline-size: clamp(152px, 23cqi, 194px);
    min-inline-size: 0;
    min-block-size: 0;
    border-inline-end: 1px solid var(--line);
    background: var(--chrome);
    display: flex;
    flex-direction: column;
  }
  .filmstrip-head { flex: none; display: flex; align-items: center; justify-content: space-between; gap: 2px; padding-block: 4px; padding-inline: 10px 6px; border-block-end: 1px solid var(--line); }
  .filmstrip-head :global(button.sm) { flex: none; gap: 4px; padding-inline: 5px; font-size: var(--fs-12); }
  .filmstrip-count { white-space: nowrap; flex: none; font-size: var(--fs-12); color: var(--muted); font-variant-numeric: tabular-nums; }
  .filmstrip, .section-slides { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-tight); }
  .filmstrip {
    flex: 1;
    min-block-size: 0;
    padding-block: 9px 19px;
    padding-inline: 5px 12px;
    scroll-padding-block: 10px;
    overflow-y: auto;
    overscroll-behavior: contain;
    outline: none;
  }
  .filmstrip li, .sorter li { flex: none; position: relative; display: flex; min-inline-size: 0; }
  .section-group { flex-direction: column; gap: var(--ui-row-gap); margin-block: 5px; }
  .section-header { display: flex; align-items: center; gap: 1px; margin-inline-end: -6px; padding-block-end: 5px; border-block-end: 1px solid var(--line); }
  .section-header :global(.section-title) {
    flex: 1; display: block; min-inline-size: 0; min-block-size: 24px; padding: 2px 0;
    border: 0; background: transparent; text-align: start; white-space: normal; overflow-wrap: anywhere;
    font-size: var(--fs-12); font-weight: 600; color: var(--ink);
  }
  .section-header :global(.section-rename) { flex: 1; min-inline-size: 0; min-block-size: 24px; padding: 1px 4px; font-size: var(--fs-12); }
  .section-header :global(.section-variant) {
    flex: none; max-inline-size: 42%; min-block-size: 21px; padding: 1px 5px; border: 1px solid var(--line); border-radius: var(--r-chip);
    background: var(--surface); color: var(--muted); font-size: var(--fs-11); white-space: normal; overflow-wrap: anywhere;
  }
  .section-header :global(.section-variant:hover) { color: var(--ink); border-color: var(--field-line); }
  .ungrouped-label { font-size: var(--fs-12); font-weight: 600; color: var(--muted); padding: 2px 5px; }
  .section-header :global(button.xs) { flex: none; min-block-size: 22px; block-size: 22px; inline-size: 22px; padding: 0; }
  li[role="option"] { align-items: flex-start; cursor: pointer; border-radius: var(--r-chip); content-visibility: auto; contain: layout style; contain-intrinsic-block-size: auto var(--thumb-block-size, 96px); }
  .filmstrip li[role="option"] { margin-inline-end: -6px; padding-inline-end: 6px; padding-block: 5px; }
  .sorter li[role="option"] { contain-intrinsic-block-size: auto var(--sorter-block-size, 170px); }
  li[role="option"]:hover { background: var(--hover); }
  li[aria-selected="true"] { background: var(--accent-tint); }
  li[role="option"] :global(.slide-view), li[role="option"] .slide-placeholder { border-radius: var(--r-link); box-shadow: var(--raise-1); flex: none; }
  li[role="option"]:hover :global(.slide-view), li[role="option"]:hover .slide-placeholder { box-shadow: var(--raise-2); }
  li[aria-selected="true"] :global(.slide-view),
  li[aria-selected="true"]:hover :global(.slide-view),
  li[aria-selected="true"] .slide-placeholder { box-shadow: var(--raise-1); }
  .filmstrip:focus-visible li[aria-selected="true"] { background: var(--selection); }
  .number { flex: none; color: var(--muted); font-size: var(--fs-12); text-align: end; font-variant-numeric: tabular-nums; }
  .filmstrip .number { inline-size: var(--number-gutter); padding-inline-end: 7px; }
  li[aria-selected="true"] .number { color: var(--accent); }
  .hidden-slide :global(.slide-view), .hidden-slide .slide-placeholder { opacity: .45; }
  .drop-target::before { content: ''; position: absolute; inset-inline: 0; inset-block-start: 0; block-size: 2px; border-radius: calc(var(--r-mark) / 2); background: var(--accent); z-index: var(--z-dock); pointer-events: none; }
  .stage-column { flex: 1; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column; }

  .canvas-frame { position: relative; display: grid; place-items: center; }
  .canvas-frame.ai-frame::after, li.ai-frame::after { inset: -3px; border-radius: var(--r-chip); }
  .filmstrip li.ai-frame::after { inset-block: 2px; inset-inline: calc(var(--number-gutter) - 3px) 3px; }
  .stage {
    flex: 1; min-inline-size: 0; min-block-size: 0;
    display: grid; place-items: center; overflow: hidden;
    padding: 18px; background: var(--frame);
  }
  .notes { display: flex; flex-direction: column; padding: 0 12px 10px; border-block-start: 1px solid var(--bezel); background: var(--chrome); }
  .notes-label { display: flex; align-items: baseline; gap: 5px; padding: 7px 2px; font-size: var(--fs-12); color: var(--ink); font-weight: 600; }
  .private { font-weight: 400; color: var(--muted); }
  .notes :global(textarea) {
    resize: vertical; min-block-size: 3.5rem; max-block-size: 42vh;
    padding: 8px 12px; border-radius: var(--r-chip); border-color: var(--line);
    background: var(--surface); box-shadow: var(--ui-pill-shadow);
    font-family: var(--writing-font); font-size: var(--fs-15); line-height: 1.6;
  }
  .notes :global(textarea:focus) { background: var(--paper); border-color: var(--field-line); }
  .notes :global(textarea:dir(rtl)) { line-height: 1.8; letter-spacing: 0; }
  .slip-host { padding: 8px 16px 12px; border-block-start: 1px solid var(--line); background: var(--paper); max-block-size: 50%; overflow: auto; }
  .sorter {
    flex: 1; min-inline-size: 0; list-style: none; margin: 0; padding: 12px;
    display: grid; grid-template-columns: repeat(auto-fill, minmax(min(220px, 100%), 1fr));
    grid-auto-rows: max-content; gap: 8px; align-content: start; overflow: auto;
  }
  .sorter li { flex-direction: column; gap: 8px; padding: 8px; }
  .sorter-preview { inline-size: 100%; }
  .caption { display: flex; align-items: center; gap: 8px; font-size: var(--fs-13); color: var(--ink); max-inline-size: 100%; }
  .caption bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .source { flex: 1; display: flex; flex-direction: column; gap: 12px; padding: 14px 16px; min-block-size: 0; min-inline-size: 0; background: var(--chrome); }
  .source-help { margin: 0; color: var(--muted); font-size: var(--fs-13); }
  .source-help code { color: var(--ink); font-family: var(--mono-font); background: var(--pill); padding: 1px 4px; border-radius: var(--r-link); }
  .source :global(.source-text) {
    flex: 1; min-block-size: 0; resize: none; padding: 14px; border-color: var(--bezel);
    background: var(--paper); font-family: var(--mono-font); font-size: var(--fs-13); line-height: 1.65; white-space: pre;
  }
  .source :global(.source-text:focus) { border-color: var(--field-line); }
  .source .row { justify-content: flex-end; }
  .theme-form { display: flex; flex-direction: column; gap: 14px; }
  .presets { display: flex; gap: 8px; flex-wrap: wrap; }
  .presets :global(.preset) { display: inline-flex; align-items: center; gap: 8px; padding-inline: 12px; border: 1px solid var(--bezel); }
  .presets :global(.preset span) { inline-size: 12px; block-size: 12px; border-radius: var(--r-link); }
  .grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
  .grid :global(input[type='color']) { inline-size: 100%; block-size: var(--h-control); padding: 2px; }
  .chart-form { display: flex; flex-direction: column; gap: 12px; }
  .chart-form .grow { flex: 1; }
  .data-grid { display: grid; gap: 4px; align-items: center; overflow-x: auto; }
  .muted { color: var(--muted); font-size: var(--fs-13); }
  .error { color: var(--danger); }
  @container deck (max-width: 815px) {
    .deck-workspace :global(.tt-row:has(.design-controls) button.labelled:not([popover] *)) { font-size: var(--fs-12); padding-inline: 5px; gap: 4px; }
    .format-bar { gap: 1px; padding-inline: 5px; }
    .format-bar :global(input.font) { inline-size: clamp(84px, 100cqi - 598px, 132px); }
    .format-bar :global(input.size) { inline-size: 50px; }
    .format-bar .swatch { inline-size: 24px; }
    .format-bar .format-sep:not(.end) { margin-inline: 3px; }
    .format-bar .tt-label { display: none; }
    .format-bar :global(button.labelled) { padding-inline: 6px; }
  }
  @container deck (max-width: 760px) {
    .deck-views :global(.ui-choices > button) { font-size: var(--fs-12); padding-inline: 6px; }
  }
  @container deck (max-width: 680px) {
    .deck-workspace :global(.tt-row:has(.design-controls) .tt-label) { display: none; }
  }
  @container deck (max-width: 560px) {
    .stage { padding: 10px; }
  }
  @container deck (max-width: 515px) {
    .deck-views :global(.ui-choices > button) { padding-inline: 3px; }
  }
  @container deck (max-width: 440px) {
    .filmstrip-pane { inline-size: 124px; }
    .filmstrip-head :global(button span), .private { display: none; }
    .section-header { flex-wrap: wrap; }
    .section-header :global(.section-title), .section-header :global(.section-rename) { flex-basis: calc(100% - 26px); }
    .section-header :global(.section-variant) { margin-inline-start: auto; max-inline-size: 70%; }
  }
</style>
