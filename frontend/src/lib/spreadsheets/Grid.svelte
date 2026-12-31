<script module lang="ts">
  import type { Style } from './workbook'

  // styleCss accepts hex and named colours. Normalize numeric RGB without
  // passing arbitrary workbook text through to an inline CSS declaration.
  function normalizeColor(value: string | undefined) {
    if (value && /^#[\da-f]{3}$/i.test(value)) return '#' + value.slice(1).replace(/./g, '$&$&')
    const rgb = value?.match(/^rgb\(\s*(\d{1,3})(?:\s*,\s*|\s+)(\d{1,3})(?:\s*,\s*|\s+)(\d{1,3})\s*\)$/i)
    return rgb ? '#' + rgb.slice(1).map(v => Math.min(255, Number(v)).toString(16).padStart(2, '0')).join('') : value
  }

  export function displayStyle(style?: Style) {
    if (!style?.fill && !style?.color) return style
    const fill = normalizeColor(style.fill)
    const color = normalizeColor(style.color)
    if (color || !fill || !/^#[\da-f]{6}$/i.test(fill)) return { ...style, fill, color }
    const hex = fill.slice(1)
    const [r, g, b] = [0, 2, 4].map(i => {
      const v = parseInt(hex.slice(i, i + 2), 16) / 255
      return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
    })
    // Relative luminance where the two ink colours have equal contrast.
    const luminance = 0.2126 * r + 0.7152 * g + 0.0722 * b
    return { ...style, fill, color: luminance > 0.19 ? '#181b20' : '#f2f4f8' }
  }
</script>

<script lang="ts">
  import { Button, Checkbox, IconButton, Input, Select, Textarea } from '../ui'
  import { Funnel } from '@lucide/svelte'
  import { tick } from 'svelte'
  import { SvelteMap } from 'svelte/reactivity'
  import type { SheetController } from './controller.svelte'
  import { alignCss, formatValue, styleCss, validationFor, wrapsText } from './format'
  import { isFormula } from './formula'
  import Sparkline from './Sparkline.svelte'
  import { Axis, DEFAULT_COL_WIDTH, DEFAULT_ROW_HEIGHT, HEADER_HEIGHT, HEADER_WIDTH, autoRowHeights, cellAtPoint, cellBox, inlineOffset } from './layout'
  import { MAX_COLUMNS, MAX_ROWS, cellRef, columnName, rangeContains, type Cell } from './refs'
  import { at, isWholeColumns, isWholeRows, moveSelection, selectAll, selectColumns, selectRows } from './selection'
  import { columnValues, fill, parseTSV, sheetsOf } from './workbook'

  let { ctl, cellErrors, onfind, onshortcuts, onprint }: {
    ctl: SheetController
    cellErrors?: ReadonlyMap<string, string>
    onfind: () => void
    onshortcuts: () => void
    onprint: () => void
  } = $props()

  let scroller = $state<HTMLDivElement>()
  let input = $state<HTMLTextAreaElement>()
  let viewWidth = $state(800)
  let viewHeight = $state(500)
  let scroll = $state({ x: 0, y: 0 })
  let resizing = $state<{ axis: 'row' | 'col'; index: number; start: number; size: number; current: number } | null>(null)
  let dragging = false
  let filling = false
  let dragRect: DOMRect | null = null
  let activePointerId: number | null = null
  let fillEnd = $state<Cell | null>(null)
  let filterField = $state<HTMLInputElement>()
  let filterMenuEl = $state<HTMLDivElement>()
  let filterMenu = $state<{ sheet: number; col: number; values: string[]; checked: Set<string>; contains: string } | null>(null)
  const supportsFieldSizing = typeof CSS !== 'undefined' && typeof CSS.supports === 'function' && CSS.supports('field-sizing', 'content')

  const sheet = $derived(ctl.sheet)
  const rtl = $derived(ctl.rtl)
  const frozen = $derived.by(() => {
    void ctl.layoutRevision
    return sheetsOf(ctl.wb)[ctl.activeSheet]?.freeze ?? { rows: 0, cols: 0 }
  })
  const extentRows = $derived(Math.min(MAX_ROWS, Math.max(200, ctl.used.rows + 100, ctl.selection.active.row + 50)))
  const extentCols = $derived(Math.min(MAX_COLUMNS, Math.max(26, ctl.used.cols + 8, ctl.selection.active.col + 8)))
  const cols = $derived.by(() => {
    void ctl.layoutRevision
    const s = sheetsOf(ctl.wb)[ctl.activeSheet]
    const sizes = { ...(s?.cols ?? {}) }
    if (resizing?.axis === 'col') sizes[columnName(resizing.index)] = resizing.current
    return new Axis(sizes, DEFAULT_COL_WIDTH, extentCols, false)
  })
  const CELL_PADDING = 3
  // Measure the browser's actual line breaks (including loaded fonts, RTL,
  // formatted results and filter buttons). Keep tall cells when virtualized
  // out of view so scrolling doesn't collapse rows we've already measured.
  // A live reload replaces the sheet object. Retain offscreen measurements
  // across those reloads so the scroll position stays anchored.
  const sheetName = $derived(sheet?.name)
  const measured = $derived.by(() => {
    void sheetName
    return new SvelteMap<string, number>()
  })
  let observer: ResizeObserver | undefined
  function measureText(entries: ResizeObserverEntry[]) {
    const wasVisible = box.block >= HEADER_HEIGHT + frozenHeight && box.block + box.height <= viewHeight
    for (const entry of entries) {
      const cell = entry.target.parentElement
      const ref = cell?.dataset.ref
      if (!cell || !ref) continue
      const borders = cell.offsetHeight - cell.clientHeight
      const height = entry.contentRect.height + 2 * CELL_PADDING + borders
      if (height > DEFAULT_ROW_HEIGHT) measured.set(ref, height)
      else measured.delete(ref)
    }
    // A live update can push the followed cell below the viewport after
    // reveal() has run. Only follow it if it was already fully in view.
    if (wasVisible && !resizing && box.block + box.height > viewHeight) {
      void tick().then(() => revealRow(active.row))
    }
  }
  function trackHeight(node: HTMLElement, ref: string, wrap: boolean) {
    // Reobserve reused spans when switching sheets, even at the same size.
    const heights = measured
    const text = wrap && node.querySelector('.cell-text')
    if (!text) {
      heights.delete(ref)
      return
    }
    observer ??= new ResizeObserver(measureText)
    observer.observe(text)
    return () => observer?.unobserve(text)
  }
  const autoHeights = $derived(autoRowHeights(measured))
  const rows = $derived.by(() => {
    void ctl.layoutRevision
    const s = sheetsOf(ctl.wb)[ctl.activeSheet]
    const sizes: Record<string, number | undefined> = { ...autoHeights, ...s?.rows }
    for (const row of ctl.hiddenRows) sizes[String(row + 1)] = 0
    if (resizing?.axis === 'row') sizes[String(resizing.index + 1)] = resizing.current
    return new Axis(sizes, DEFAULT_ROW_HEIGHT, extentRows, true)
  })
  const frozenWidth = $derived(cols.offset(frozen.cols))
  const frozenHeight = $derived(rows.offset(frozen.rows))
  const mainWidth = $derived(Math.max(0, viewWidth - HEADER_WIDTH - frozenWidth))
  const mainHeight = $derived(Math.max(0, viewHeight - HEADER_HEIGHT - frozenHeight))
  const totalWidth = $derived(HEADER_WIDTH + cols.offset(extentCols))
  const totalHeight = $derived(HEADER_HEIGHT + rows.offset(extentRows))

  const range = $derived(ctl.range)
  const active = $derived(ctl.selection.active)
  const visible = (list: number[]) => list.filter(row => rows.size(row) > 0)
  const span = (start: number, end: number) => Array.from({ length: Math.max(0, end - start + 1) }, (_, i) => start + i)
  const frozenRows = $derived(visible(span(0, frozen.rows - 1)))
  const frozenCols = $derived(span(0, frozen.cols - 1))
  const mainRows = $derived.by(() => {
    const w = rows.window(frozenHeight + scroll.y, mainHeight)
    return visible(span(Math.max(frozen.rows, w.start), w.end))
  })
  const mainCols = $derived.by(() => {
    const w = cols.window(frozenWidth + scroll.x, mainWidth)
    return span(Math.max(frozen.cols, w.start), w.end)
  })
  const filter = $derived(ctl.filters[ctl.sheetIndex])
  const editing = $derived(ctl.editing && ctl.editing.sheet === ctl.sheetIndex ? ctl.editing : null)
  const box = $derived(cellBox(cols, rows, active, scroll, frozen))
  let listChoice = $state('')
  async function chooseValue(value: string) {
    ctl.setInput(active, value)
    focus()
    await tick()
    listChoice = ''
  }
  const listRule = $derived(sheet ? validationFor(sheet, active) : undefined)
  const wholeCols = $derived(isWholeColumns(range))
  const wholeRows = $derived(isWholeRows(range))

  /** Pane-local positions: frozen panes do not scroll. */
  const x = (col: number) => cols.offset(col) - (col >= frozen.cols ? frozenWidth + scroll.x : 0)
  const y = (row: number) => rows.offset(row) - (row >= frozen.rows ? frozenHeight + scroll.y : 0)

  function onscroll() {
    if (!scroller) return
    const nx = Math.abs(scroller.scrollLeft)
    const ny = scroller.scrollTop
    if (nx === scroll.x && ny === scroll.y) return
    scroll = { x: nx, y: ny }
  }

  // Keep the scroll position valid when the direction flips.
  $effect(() => {
    void rtl
    if (scroller) scroller.scrollLeft = 0
    scroll = { x: 0, y: scroller?.scrollTop ?? 0 }
  })

  export function focus() {
    input?.focus({ preventScroll: true })
  }

  /** Scrolls the grid so a cell shows. */
  function reveal(cell: Cell) {
    if (!scroller) return
    if (cell.col >= frozen.cols) {
      const start = cols.offset(cell.col) - frozenWidth
      const end = start + cols.size(cell.col)
      let next = scroll.x
      if (start < next) next = start
      else if (end > next + mainWidth) next = end - mainWidth
      if (next !== scroll.x) scroller.scrollLeft = rtl ? -next : next
    }
    revealRow(cell.row)
  }

  function revealRow(row: number) {
    if (!scroller) return
    if (row >= frozen.rows) {
      const start = rows.offset(row) - frozenHeight
      const end = start + rows.size(row)
      let next = scroll.y
      if (start < next) next = start
      else if (end > next + mainHeight) next = end - mainHeight
      if (next !== scroll.y) scroller.scrollTop = next
    }
    onscroll()
  }

  $effect(() => {
    const cell = ctl.selection.active
    void tick().then(() => reveal(cell))
  })

  function sizeInput() {
    if (!input || supportsFieldSizing) return
    if (!editing) {
      input.style.inlineSize = ''
      input.style.blockSize = ''
      return
    }
    const maxInline = wrapEditor ? box.width : Math.max(box.width, Math.floor(viewWidth * 0.6))
    input.style.inlineSize = box.width + 'px'
    input.style.blockSize = box.height + 'px'
    const nextWidth = Math.min(maxInline, Math.max(box.width, input.scrollWidth))
    input.style.inlineSize = nextWidth + 'px'
    const nextHeight = Math.max(box.height, input.scrollHeight)
    input.style.blockSize = nextHeight + 'px'
  }

  $effect(() => {
    if (supportsFieldSizing) return
    void editing?.value
    void box.width
    void box.height
    void viewWidth
    void tick().then(sizeInput)
  })

  $effect(() => {
    const currentSheet = ctl.sheetIndex
    const locked = ctl.locked
    const activeFilter = filter
    if (filterMenu && (locked || !activeFilter || filterMenu.sheet !== currentSheet || filterMenu.col < activeFilter.range.start.col || filterMenu.col > activeFilter.range.end.col)) {
      filterMenu = null
    }
  })

  $effect(() => {
    if (!filterMenu) return
    document.addEventListener('pointerdown', dismissFilter, true)
    document.addEventListener('focusin', dismissFilter, true)
    return () => {
      document.removeEventListener('pointerdown', dismissFilter, true)
      document.removeEventListener('focusin', dismissFilter, true)
    }
  })

  const filled = (cell: Cell) => !!ctl.raw(cell)

  function keydown(event: KeyboardEvent) {
    if (event.isComposing || event.keyCode === 229) return
    if (filling && event.key !== 'Escape') {
      event.preventDefault()
      return
    }
    const mod = event.metaKey || event.ctrlKey
    const key = event.key
    if (editing) {
      editingKey(event, mod)
      return
    }
    const lower = key.toLowerCase()
    if (mod && !event.altKey) {
      const handled = (() => {
        switch (lower) {
          case 'z': if (event.shiftKey) ctl.redo(); else ctl.undo(); return true
          case 'y': ctl.redo(); return true
          case 'a': ctl.selection = selectAll(); return true
          case 'b': ctl.toggle('bold'); return true
          case 'i': ctl.toggle('italic'); return true
          case 'u': ctl.toggle('underline'); return true
          case 'd': ctl.fill('down'); return true
          case 'r': ctl.fill('right'); return true
          case 'f': onfind(); return true
          case 'h': onfind(); return true
          case '/': onshortcuts(); return true
          case 'p': onprint(); return true
          case ' ': ctl.selection = selectColumns(ctl.selection); return true
        }
        return false
      })()
      if (handled) {
        event.preventDefault()
        return
      }
    }
    if (key === ' ' && event.shiftKey && !mod) {
      event.preventDefault()
      ctl.selection = selectRows(ctl.selection)
      return
    }
    if (key === 'F2') {
      event.preventDefault()
      ctl.startEdit(null, 'edit')
      return
    }
    if (key === 'Delete' || key === 'Backspace') {
      event.preventDefault()
      ctl.clear()
      return
    }
    if (key === 'Escape') {
      clearPointerState()
      ctl.notice = ''
      filterMenu = null
      return
    }
    const next = moveSelection(ctl.selection, { key, shift: event.shiftKey, mod }, {
      rtl, filled, used: ctl.used, hidden: row => ctl.hiddenRows.has(row),
    })
    if (next) {
      event.preventDefault()
      ctl.selection = next
    }
  }

  function editingKey(event: KeyboardEvent, mod: boolean) {
    const key = event.key
    if (key === 'Escape') {
      event.preventDefault()
      ctl.cancelEdit()
      return
    }
    if (key === 'Enter' && event.altKey) {
      event.preventDefault()
      insertText('\n')
      return
    }
    if (key === 'Enter' || key === 'Tab') {
      event.preventDefault()
      if (key === 'Enter' && mod) {
        ctl.commitEdit(true)
        return
      }
      if (!ctl.commitEdit()) return
      const next = moveSelection(ctl.selection, { key, shift: event.shiftKey, mod: false }, { rtl, filled, used: ctl.used })
      if (next) ctl.selection = next
      return
    }
    if (editing?.mode === 'enter' && key.startsWith('Arrow') && !event.shiftKey) {
      event.preventDefault()
      if (!ctl.commitEdit()) return
      const next = moveSelection(ctl.selection, { key, shift: false, mod: false }, { rtl, filled, used: ctl.used })
      if (next) ctl.selection = next
    }
  }

  function insertText(text: string) {
    if (!input || !ctl.editing) return
    const start = input.selectionStart
    const end = input.selectionEnd
    ctl.editing.value = input.value.slice(0, start) + text + input.value.slice(end)
    void tick().then(() => input?.setSelectionRange(start + text.length, start + text.length))
  }

  function oninput() {
    if (!input) return
    if (!ctl.editing) {
      if (ctl.locked) {
        input.value = ''
        return
      }
      ctl.startEdit(input.value, 'enter')
      sizeInput()
      return
    }
    ctl.editing.value = input.value
    sizeInput()
  }

  function compositionstart() {
    if (!ctl.editing && !ctl.locked) ctl.startEdit('', 'enter')
  }

  function copy(event: ClipboardEvent) {
    if (editing || !event.clipboardData) return
    event.preventDefault()
    event.clipboardData.setData('text/plain', ctl.copy())
  }

  function cut(event: ClipboardEvent) {
    if (editing || !event.clipboardData) return
    event.preventDefault()
    if (ctl.locked) return
    event.clipboardData.setData('text/plain', ctl.cut())
  }

  function paste(event: ClipboardEvent) {
    if (editing || !event.clipboardData) return
    event.preventDefault()
    const text = event.clipboardData.getData('text/plain')
    if (text) ctl.paste(parseTSV(text), text)
  }

  // ------------------------------------------------------------- pointer

  function cellFrom(event: PointerEvent | MouseEvent): Cell | null {
    const rect = dragRect ?? scroller?.getBoundingClientRect()
    if (!rect) return null
    const inline = inlineOffset(event.clientX, rect.left, rect.width, rtl)
    const block = event.clientY - rect.top
    return cellAtPoint(cols, rows, inline, block, scroll, frozen, frozenWidth, frozenHeight)
  }

  function clearPointerState() {
    if (activePointerId !== null && scroller?.hasPointerCapture?.(activePointerId)) {
      try { scroller.releasePointerCapture(activePointerId) } catch {}
    }
    dragging = false
    filling = false
    resizing = null
    dragRect = null
    fillEnd = null
    activePointerId = null
  }

  function lostpointercapture(event: PointerEvent) {
    if (activePointerId === null || event.pointerId !== activePointerId) return
    clearPointerState()
  }

  function pointerdown(event: PointerEvent) {
    if (event.button !== 0 || activePointerId !== null || !(event.target instanceof Element)) return
    if (event.target.closest('.resize, .filter-button, .filter-menu, .list-pick, textarea')) return
    dragRect = scroller?.getBoundingClientRect() ?? null
    const cell = cellFrom(event)
    if (!cell) {
      dragRect = null
      return
    }
    if (ctl.editing && !ctl.commitEdit()) {
      dragRect = null
      return
    }
    event.preventDefault()
    focus()
    if (event.target.closest('.fill-handle')) {
      filling = true
      activePointerId = event.pointerId
      scroller?.setPointerCapture(event.pointerId)
      return
    }
    if (cell.row < 0 && cell.col < 0) ctl.selection = selectAll()
    else if (cell.row < 0) {
      ctl.selection = event.shiftKey
        ? { anchor: { row: 0, col: ctl.selection.anchor.col }, active: { row: MAX_ROWS - 1, col: cell.col } }
        : { anchor: { row: 0, col: cell.col }, active: { row: MAX_ROWS - 1, col: cell.col } }
    } else if (cell.col < 0) {
      ctl.selection = event.shiftKey
        ? { anchor: { row: ctl.selection.anchor.row, col: 0 }, active: { row: cell.row, col: MAX_COLUMNS - 1 } }
        : { anchor: { row: cell.row, col: 0 }, active: { row: cell.row, col: MAX_COLUMNS - 1 } }
    } else {
      ctl.selection = event.shiftKey ? { anchor: ctl.selection.anchor, active: cell } : at(cell)
    }
    dragging = true
    activePointerId = event.pointerId
    ;(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId)
  }

  function pointermove(event: PointerEvent) {
    if (activePointerId === null || event.pointerId !== activePointerId) return
    if (resizing) {
      const delta = (resizing.axis === 'col' ? event.clientX : event.clientY) - resizing.start
      resizing.current = Math.max(16, resizing.size + (resizing.axis === 'col' && rtl ? -delta : delta))
      return
    }
    if (!dragging && !filling) return
    const cell = cellFrom(event)
    if (!cell || (filling && (cell.row < 0 || cell.col < 0))) {
      fillEnd = null
      return
    }
    if (filling) {
      const { row, col } = range.end
      fillEnd = cell.row > row ? { row: cell.row, col } : cell.col > col ? { row, col: cell.col } : null
      return
    }
    const anchor = ctl.selection.anchor
    const whole = { rows: isWholeRows(ctl.range), cols: isWholeColumns(ctl.range) }
    const next = {
      row: whole.cols ? MAX_ROWS - 1 : Math.max(0, cell.row),
      col: whole.rows ? MAX_COLUMNS - 1 : Math.max(0, cell.col),
    }
    if (whole.cols) next.col = Math.max(0, cell.col)
    if (whole.rows) next.row = Math.max(0, cell.row)
    if (next.row !== ctl.selection.active.row || next.col !== ctl.selection.active.col) {
      ctl.selection = { anchor, active: whole.cols ? { row: MAX_ROWS - 1, col: next.col } : whole.rows ? { row: next.row, col: MAX_COLUMNS - 1 } : next }
    }
  }

  function pointerup(event: PointerEvent) {
    if (activePointerId === null || event.pointerId !== activePointerId) return
    const shouldCommit = event.type === 'pointerup'
    const wasFilling = filling
    const activeFillEnd = fillEnd
    const activeResize = resizing
    const startRange = range
    clearPointerState()
    if (wasFilling && activeFillEnd && shouldCommit && !ctl.locked) {
      // Extend only the outer row or column, preserving the original selection.
      const down = activeFillEnd.row > startRange.end.row
      const start = down ? { ...startRange.start, row: startRange.end.row } : { ...startRange.start, col: startRange.end.col }
      ctl.commit(fill(ctl.wb, ctl.sheetIndex, { start, end: activeFillEnd }, down ? 'down' : 'right'))
      ctl.selection = { anchor: startRange.start, active: activeFillEnd }
    }
    if (activeResize && shouldCommit && activeResize.current !== activeResize.size) {
      ctl.resize(activeResize.axis, activeResize.index, activeResize.current)
    }
  }

  function startResize(event: PointerEvent, axis: 'row' | 'col', index: number) {
    event.preventDefault()
    event.stopPropagation()
    if (ctl.locked || activePointerId !== null) return
    const size = axis === 'col' ? cols.size(index) : rows.size(index)
    resizing = { axis, index, start: axis === 'col' ? event.clientX : event.clientY, size, current: size }
    activePointerId = event.pointerId
    scroller?.setPointerCapture(event.pointerId)
  }

  function dblclick(event: MouseEvent) {
    if (!(event.target instanceof Element) || event.target.closest('.resize, .filter-button, .filter-menu, .list-pick, .fill-handle')) return
    const cell = cellFrom(event)
    if (!cell || cell.row < 0 || cell.col < 0) return
    ctl.startEdit(null, 'edit')
    void tick().then(() => {
      input?.focus({ preventScroll: true })
      const end = input?.value.length ?? 0
      input?.setSelectionRange(end, end)
    })
  }

  // --------------------------------------------------------------- filter

  function openFilter(col: number) {
    if (!filter || ctl.locked) return
    if (filterMenu?.col === col && filterMenu.sheet === ctl.sheetIndex) {
      filterMenu = null
      focus()
      return
    }
    const values = columnValues(filter.range, col, cell => ctl.display(cell))
    const current = filter.columns.find(c => c.col === col)
    filterMenu = { sheet: ctl.sheetIndex, col, values, checked: new Set(current?.values ?? values), contains: current?.contains ?? '' }
    void tick().then(() => filterField?.focus())
  }

  function isInsideFilter(event: Event): boolean {
    const path = event.composedPath()
    if (filterMenuEl && path.includes(filterMenuEl)) return true
    return path.some(node => node instanceof Element && (node.classList.contains('filter-menu') || node.classList.contains('filter-button')))
  }

  function dismissFilter(event: Event) {
    if (filterMenu && !isInsideFilter(event)) filterMenu = null
  }

  function applyFilter() {
    if (!filterMenu) return
    const { col, values, checked, contains } = filterMenu
    const all = checked.size === values.length
    ctl.setColumnFilter(all && !contains ? null : { col, values: all ? undefined : [...checked], contains: contains || undefined }, col)
    filterMenu = null
    focus()
  }

  const editStyle = $derived(editing ? displayStyle(ctl.style(active)) : undefined)
  const wrapEditor = $derived(!!editing && wrapsText(editStyle) && !isFormula(editing.value))
  const preview = $derived(fillEnd ? { start: range.start, end: fillEnd } : range)
  const selected = (cell: Cell) => rangeContains(preview, cell)
  const inputDir = $derived(editing && isFormula(editing.value) ? 'ltr' : 'auto')
</script>

{#snippet cellView(row: number, col: number, rowTop: number, rowHeight: number)}
  {@const ref = cellRef({ row, col })}
  <!-- Reading through the controller tracks revisions to the same sheet object. -->
  {@const raw = ctl.sheet.cells?.[ref]}
  {@const evalVal = raw || ctl.evaluator.hasSpillCandidates(ctl.sheetIndex) ? ctl.value({ row, col }) : null}
  {@const value = evalVal && evalVal.kind !== 'empty' ? evalVal : null}
  {@const baseStyle = ctl.sheet.styles?.[ref]}
  {@const style = value || baseStyle ? displayStyle(ctl.style({ row, col }, value ?? undefined)) : undefined}
  {@const wrap = wrapsText(style)}
  {@const isActive = row === active.row && col === active.col}
  {@const inRange = selected({ row, col })}
  {@const cellErrorTooltip = cellErrors?.get(ref)}
  <div class="cell" class:selected={inRange} class:active={isActive} class:wrap
    data-ref={ref} {@attach node => trackHeight(node, ref, wrap && !!value)}
    class:error={value?.kind === 'error'} data-row={row} data-col={col} role="gridcell" aria-selected={inRange}
    title={cellErrorTooltip || undefined}
    style:inset-inline-start={x(col) + 'px'} style:top={rowTop + 'px'} style:inline-size={cols.size(col) + 'px'} style:block-size={rowHeight + 'px'}
    style:text-align={value ? alignCss(style, value) : undefined} style={styleCss(style, rtl)}>
    {#if inRange && !editing && !ctl.locked && !wholeRows && !wholeCols && row === range.end.row && col === range.end.col}
      <span class="fill-handle" title="Drag to fill from the last row or column" aria-hidden="true"></span>
    {/if}
    {#if value}
      {#if value.kind === 'text' && value.sparkline}<Sparkline data={value.sparkline} summary={value.text} />
      {:else}<span class="cell-text" dir={value.kind === 'number' ? 'ltr' : 'auto'}>{formatValue(value, baseStyle)}</span>{/if}
    {/if}
    {#if filter && row === filter.range.start.row && col >= filter.range.start.col && col <= filter.range.end.col}
      <IconButton class={['filter-button', filter.columns.some(c => c.col === col) && 'on']}
        disabled={ctl.locked}
        label={'Filter column ' + columnName(col)} aria-expanded={filterMenu?.col === col} title={ctl.locked ? 'Filtering is disabled while locked' : 'Filter'} onclick={() => openFilter(col)}>
        <Funnel size={11} strokeWidth={2} aria-hidden="true" />
      </IconButton>
    {/if}
  </div>
{/snippet}

{#snippet pane(name: string, rowList: number[], colList: number[], inline: number, block: number, width: number, height: number)}
  <div class="pane {name}" role="rowgroup" style:inset-inline-start={inline + 'px'} style:top={block + 'px'} style:inline-size={width + 'px'} style:block-size={height + 'px'}>
    {#each rowList as row (row)}
      {@const rowTop = y(row)}
      {@const rowHeight = rows.size(row)}
      {#each colList as col (col)}
        {@render cellView(row, col, rowTop, rowHeight)}
      {/each}
    {/each}
  </div>
{/snippet}

{#snippet colHeaders(colList: number[], inline: number, width: number)}
  <div class="pane col-headers" style:inset-inline-start={inline + 'px'} style:top="0" style:inline-size={width + 'px'} style:block-size={HEADER_HEIGHT + 'px'}>
    {#each colList as col (col)}
      <div class="header col" class:selected={col >= range.start.col && col <= range.end.col} class:whole={wholeCols && col >= range.start.col && col <= range.end.col}
        data-row="-1" data-col={col} role="columnheader" style:inset-inline-start={x(col) + 'px'} style:inline-size={cols.size(col) + 'px'}>
        <span dir="ltr">{columnName(col)}</span>
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="resize" title="Drag to resize; double-click for the default width" onpointerdown={event => startResize(event, 'col', col)}
          ondblclick={() => ctl.resize('col', col)}></div>
      </div>
    {/each}
  </div>
{/snippet}

{#snippet rowHeaders(rowList: number[], block: number, height: number)}
  <div class="pane row-headers" style:inset-inline-start="0" style:top={block + 'px'} style:inline-size={HEADER_WIDTH + 'px'} style:block-size={height + 'px'}>
    {#each rowList as row (row)}
      <div class="header row" class:selected={row >= range.start.row && row <= range.end.row} class:whole={wholeRows && row >= range.start.row && row <= range.end.row}
        data-row={row} data-col="-1" role="rowheader" style:top={y(row) + 'px'} style:block-size={rows.size(row) + 'px'}>
        <span dir="ltr">{row + 1}</span>
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="resize" title="Drag to resize; double-click for automatic height" onpointerdown={event => startResize(event, 'row', row)}
          ondblclick={() => ctl.resize('row', row)}></div>
      </div>
    {/each}
  </div>
{/snippet}

<svelte:window onblur={clearPointerState} />

<div class="grid" style:--cell-padding={CELL_PADDING + 'px'} dir={rtl ? 'rtl' : 'ltr'} class:locked={ctl.locked}>
  <div class="scroller" bind:this={scroller} bind:clientWidth={viewWidth} bind:clientHeight={viewHeight} {onscroll} role="grid" tabindex="-1" aria-label={(sheet?.name ?? 'Sheet') + ' grid'}
    aria-rowcount={extentRows} aria-colcount={extentCols} aria-multiselectable="true"
    onpointerdown={pointerdown} onpointermove={pointermove} onpointerup={pointerup} onpointercancel={pointerup} onlostpointercapture={lostpointercapture} ondblclick={dblclick}>
    <div class="sizer" style:inline-size={totalWidth + 'px'} style:block-size={totalHeight + 'px'}>
      <div class="viewport" style:inline-size={viewWidth + 'px'} style:block-size={viewHeight + 'px'}>
        {@render pane('main', mainRows, mainCols, HEADER_WIDTH + frozenWidth, HEADER_HEIGHT + frozenHeight, mainWidth, mainHeight)}
        {#if frozen.rows}{@render pane('top', frozenRows, mainCols, HEADER_WIDTH + frozenWidth, HEADER_HEIGHT, mainWidth, frozenHeight)}{/if}
        {#if frozen.cols}{@render pane('start', mainRows, frozenCols, HEADER_WIDTH, HEADER_HEIGHT + frozenHeight, frozenWidth, mainHeight)}{/if}
        {#if frozen.rows && frozen.cols}{@render pane('corner', frozenRows, frozenCols, HEADER_WIDTH, HEADER_HEIGHT, frozenWidth, frozenHeight)}{/if}
        {@render colHeaders(mainCols, HEADER_WIDTH + frozenWidth, mainWidth)}
        {#if frozen.cols}{@render colHeaders(frozenCols, HEADER_WIDTH, frozenWidth)}{/if}
        {@render rowHeaders(mainRows, HEADER_HEIGHT + frozenHeight, mainHeight)}
        {#if frozen.rows}{@render rowHeaders(frozenRows, HEADER_HEIGHT, frozenHeight)}{/if}
        <div class="corner-header" data-row="-1" data-col="-1" title="Select all" style:inline-size={HEADER_WIDTH + 'px'} style:block-size={HEADER_HEIGHT + 'px'}></div>
        {#if frozen.rows}<div class="freeze-line rows" style:top={HEADER_HEIGHT + frozenHeight + 'px'}></div>{/if}
        {#if frozen.cols}<div class="freeze-line cols" style:inset-inline-start={HEADER_WIDTH + frozenWidth + 'px'}></div>{/if}

        <!-- The sheet anchors the editor independently of the typed text direction. -->
        <div class="editor-anchor" class:wrapped={wrapEditor} style:inset-inline-start={box.inline + 'px'} style:inset-block-start={box.block + 'px'}
          style:--cell-width={box.width + 'px'} style:--cell-height={box.height + 'px'}>
          <Textarea class={['cell-input', !!editing && 'open']} bind:ref={input} dir={inputDir} spellcheck="false" autocomplete="off"
            aria-label={'Cell ' + cellRef(active) + (editing ? ', editing' : '')} readonly={ctl.locked}
            value={editing?.value ?? ''} {oninput} onkeydown={keydown} oncompositionstart={compositionstart}
            oncopy={copy} oncut={cut} onpaste={paste}
            style={styleCss({ fill: editStyle?.fill, color: editStyle?.color }, rtl)} />
        </div>

        {#if listRule?.type === 'list' && !editing && !ctl.locked && box.width > 0}
          {@const pickWidth = Math.min(22, box.width)}
          <Select class="list-pick"
            style="inset-inline-start: {box.inline + Math.max(0, box.width - pickWidth)}px; inline-size: {pickWidth}px; inset-block-start: {box.block}px; block-size: {box.height}px"
            aria-label={'Choose a value for ' + cellRef(active)} title="Choose a value"
            bind:value={listChoice} onchange={event => chooseValue(event.currentTarget.value)}>
            <option value="" disabled>Choose</option>
            {#each listRule.values ?? [] as option (option)}<option value={option}>{option}</option>{/each}
          </Select>
        {/if}
      </div>
    </div>
  </div>

  {#if filterMenu}
    {@const menu = filterMenu}
    {@const anchor = cellBox(cols, rows, { row: filter?.range.start.row ?? 0, col: menu.col }, scroll, frozen)}
    <div bind:this={filterMenuEl} class="filter-menu" role="dialog" tabindex="-1" dir="ltr" aria-label={'Filter column ' + columnName(menu.col)}
      style:--anchor={(rtl ? viewWidth - anchor.inline - anchor.width : anchor.inline + anchor.width) + 'px'}
      style:--below={anchor.block + anchor.height + 4 + 'px'}
      onkeydown={event => { if (event.key === 'Escape' && !event.isComposing) { event.preventDefault(); filterMenu = null; focus() } }}>
      <strong>Filter column {columnName(menu.col)}</strong>
      <Input bind:ref={filterField} type="search" placeholder="Contains" dir="auto" bind:value={menu.contains} aria-label="Show rows that contain" />
      <div class="filter-actions">
        <Button variant="ghost" size="sm" onclick={() => { menu.checked = new Set(menu.values) }}>All</Button>
        <Button variant="ghost" size="sm" onclick={() => { menu.checked = new Set() }}>None</Button>
      </div>
      <ul class="ui-row-stack">
        {#each menu.values as value (value)}
          <li><label><Checkbox checked={menu.checked.has(value)} onchange={event => {
            const next = new Set(menu.checked)
            if (event.currentTarget.checked) next.add(value)
            else next.delete(value)
            menu.checked = next
          }} /><span dir="auto">{value || '(Blank)'}</span></label></li>
        {/each}
      </ul>
      <div class="filter-actions">
        <Button onclick={() => { filterMenu = null; focus() }}>Cancel</Button>
        <Button variant="primary" onclick={applyFilter}>Apply</Button>
      </div>
    </div>
  {/if}
</div>

<style>
  .grid {
    --sheet-line: color-mix(in srgb, var(--line) 82%, transparent);
    --sheet-border-strong: var(--ink);
    position: relative;
    flex: 1;
    min-block-size: 0;
    min-inline-size: 0;
    background: var(--paper);
    font-family: var(--writing-font, var(--ui-font));
    font-size: var(--fs-13);
  }
  .scroller { position: absolute; inset: 0; overflow: auto; outline: none; overscroll-behavior: contain; }
  .viewport { position: sticky; inset-inline-start: 0; top: 0; overflow: hidden; }
  /* Only the scroller may move. Focusing a clipped cell must not scroll
     one pane away from its frozen headers. */
  .pane { position: absolute; overflow: clip; }
  .cell {
    position: absolute;
    box-sizing: border-box;
    display: flex;
    align-items: center;
    padding-inline: 6px;
    border-inline-end: 1px solid var(--sheet-line);
    border-block-end: 1px solid var(--sheet-line);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    line-height: 1.35;
    font-variant-numeric: tabular-nums;
    letter-spacing: 0;
    user-select: none;
  }
  .cell-text { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; text-align: inherit; }
  .cell.wrap { align-items: safe center; padding-block: var(--cell-padding); }
  .cell.wrap .cell-text { white-space: pre-wrap; overflow-wrap: anywhere; }
  .cell.error { color: var(--danger); }
  .cell.selected:not(.active)::before { content: ''; position: absolute; inset: 0; background: var(--selection); pointer-events: none; }
  .cell.active { outline: 2px solid var(--accent-solid); outline-offset: -2px; }
  .fill-handle {
    position: absolute;
    inset-inline-end: 0;
    inset-block-end: 0;
    inline-size: 7px;
    block-size: 7px;
    border: 1px solid var(--paper);
    background: var(--accent-solid);
    cursor: crosshair;
    z-index: var(--z-sticky);
  }
  .header {
    position: absolute;
    box-sizing: border-box;
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--chrome);
    color: var(--muted);
    font-family: var(--ui-font);
    font-size: var(--fs-11);
    border-inline-end: 1px solid var(--line);
    border-block-end: 1px solid var(--line);
    user-select: none;
  }
  .header.col { top: 0; block-size: 100%; }
  .header.row { inset-inline-start: 0; inline-size: 100%; }
  .header:hover, .corner-header:hover { background: var(--surface); color: var(--ink); }
  .header.selected { background: color-mix(in srgb, var(--chrome) 84%, var(--accent-solid)); color: var(--ink); }
  .header.whole { background: var(--accent); color: var(--on-accent); }
  .corner-header { position: absolute; inset-inline-start: 0; top: 0; background: var(--chrome); border-inline-end: 1px solid var(--line); border-block-end: 1px solid var(--line); }
  .corner-header::after {
    content: '';
    position: absolute;
    inset-inline-end: 5px;
    inset-block-end: 5px;
    /* ui-ignore accent-border -- spreadsheet select-all corner triangle */
    border-inline-start: 10px solid transparent;
    /* ui-ignore accent-border -- spreadsheet select-all corner triangle */
    border-block-end: 10px solid var(--quiet);
  }
  .corner-header:hover::after { border-block-end-color: var(--accent); }
  .resize { position: absolute; z-index: var(--z-sticky); }
  .header.col .resize { inset-block: 0; inset-inline-end: -3px; inline-size: 6px; cursor: col-resize; }
  .header.row .resize { inset-inline: 0; bottom: -3px; block-size: 6px; cursor: row-resize; }
  .freeze-line { position: absolute; background: color-mix(in srgb, var(--muted) 60%, transparent); pointer-events: none; }
  .freeze-line.rows { inset-inline: 0; block-size: 2px; margin-top: -1px; }
  .freeze-line.cols { inset-block: 0; inline-size: 2px; margin-inline-start: -1px; }
  .editor-anchor {
    position: absolute;
    inline-size: 60%;
    pointer-events: none;
  }
  .editor-anchor :global(.cell-input) {
    position: absolute;
    z-index: var(--z-dock);
    box-sizing: border-box;
    min-inline-size: var(--cell-width);
    min-block-size: var(--cell-height);
    max-inline-size: 100%;
    margin: 0;
    padding: var(--cell-padding) 6px;
    border: 0;
    border-radius: 0;
    resize: none;
    overflow: hidden;
    opacity: 0;
    pointer-events: none;
    background: var(--paper);
    color: var(--ink);
    font: inherit;
    line-height: 1.35;
    font-variant-numeric: tabular-nums;
    letter-spacing: 0;
    white-space: pre-wrap;
    field-sizing: content;
    transition: none;
    outline: none;
  }
  .editor-anchor.wrapped :global(.cell-input) {
    max-inline-size: var(--cell-width);
    padding-inline-end: 7px;
    overflow-wrap: anywhere;
  }
  .editor-anchor :global(.cell-input.open) { opacity: 1; pointer-events: auto; outline: 2px solid var(--accent-solid); outline-offset: -2px; box-shadow: var(--raise-1); }
  @supports not (field-sizing: content) {
    .editor-anchor :global(.cell-input) { overflow: auto; }
  }
  .viewport :global(.list-pick) {
    position: absolute;
    z-index: var(--z-dock);
    inline-size: 22px;
    min-block-size: 0;
    padding: 0;
    border: 0;
    background-color: transparent;
    background-position: calc(50% - 2px) center, calc(50% + 2px) center;
    text-indent: 100%;
    color: var(--muted);
    cursor: pointer;
  }
  .viewport :global(.list-pick option) { text-indent: 0; }
  .cell :global(.filter-button) {
    flex: none;
    inline-size: 18px;
    min-block-size: 18px;
    padding: 0;
    margin-inline-start: 4px;
    color: var(--muted);
    background: var(--chrome);
    border: 1px solid var(--bezel);
    border-radius: var(--r-option);
  }
  .cell :global(.filter-button:disabled) { opacity: 0.45; cursor: default; }
  .cell :global(.filter-button:is(.on, :hover:not(:disabled), [aria-expanded="true"])) { color: var(--on-accent); background: var(--accent-solid); }
  .filter-menu {
    --width: min(17rem, 100% - 16px);
    position: absolute;
    z-index: var(--z-rail);
    top: clamp(8px, var(--below), 100% - min(23rem, 80%) - 8px);
    inset-inline-start: clamp(8px, var(--anchor) - var(--width) / 2, 100% - var(--width) - 8px);
    display: flex;
    flex-direction: column;
    gap: 6px;
    inline-size: var(--width);
    max-block-size: min(23rem, 80%);
    padding: 12px;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    font: var(--fs-13) var(--ui-font);
    font-variant-numeric: tabular-nums;
  }
  .filter-menu :global(input[type="search"]) { border-color: var(--bezel); }
  .filter-menu ul { min-block-size: 0; overflow: auto; margin: 0; padding: 4px 0; list-style: none; border-block: 1px solid var(--line); }
  .filter-menu li { flex: none; }
  .filter-menu label { display: flex; gap: 7px; align-items: center; min-block-size: 27px; padding-inline: 4px; border-radius: var(--r-chip); }
  .filter-menu label:hover { background: var(--hover); }
  .filter-menu span { overflow-wrap: anywhere; }
  .filter-actions { display: flex; gap: 6px; justify-content: flex-start; }
  .filter-actions:last-child { justify-content: flex-end; padding-block-start: 4px; }
  .locked .cell { cursor: default; }
  @media print { .grid { display: none; } }
</style>
