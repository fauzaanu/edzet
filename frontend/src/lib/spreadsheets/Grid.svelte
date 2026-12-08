<script lang="ts">
  import { Funnel } from '@lucide/svelte'
  import { tick } from 'svelte'
  import type { SheetController } from './controller.svelte'
  import { alignCss, styleCss, validationFor } from './format'
  import { isFormula } from './formula'
  import { Axis, DEFAULT_COL_WIDTH, DEFAULT_ROW_HEIGHT, HEADER_HEIGHT, HEADER_WIDTH, cellBox, gridExtent } from './layout'
  import { MAX_COLUMNS, MAX_ROWS, cellRef, columnName, rangeContains, type Cell } from './refs'
  import { at, isWholeColumns, isWholeRows, moveSelection, selectAll, selectColumns, selectRows } from './selection'
  import { columnValues, parseTSV } from './workbook'

  let { ctl, onfind, onshortcuts, onprint }: {
    ctl: SheetController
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
  let filterMenu = $state<{ col: number; values: string[]; checked: Set<string>; contains: string } | null>(null)

  const sheet = $derived(ctl.sheet)
  const rtl = $derived(ctl.rtl)
  const frozen = $derived(sheet?.freeze ?? { rows: 0, cols: 0 })
  const extent = $derived(gridExtent(ctl.used, ctl.selection.active))
  const cols = $derived.by(() => {
    const sizes = { ...(sheet?.cols ?? {}) }
    if (resizing?.axis === 'col') sizes[columnName(resizing.index)] = resizing.current
    return new Axis(sizes, DEFAULT_COL_WIDTH, extent.cols, false)
  })
  const rows = $derived.by(() => {
    const sizes: Record<string, number | undefined> = { ...(sheet?.rows ?? {}) }
    for (const row of ctl.hiddenRows) sizes[String(row + 1)] = 0
    if (resizing?.axis === 'row') sizes[String(resizing.index + 1)] = resizing.current
    return new Axis(sizes, DEFAULT_ROW_HEIGHT, extent.rows, true)
  })
  const frozenWidth = $derived(cols.offset(frozen.cols))
  const frozenHeight = $derived(rows.offset(frozen.rows))
  const mainWidth = $derived(Math.max(0, viewWidth - HEADER_WIDTH - frozenWidth))
  const mainHeight = $derived(Math.max(0, viewHeight - HEADER_HEIGHT - frozenHeight))
  const totalWidth = $derived(HEADER_WIDTH + cols.offset(extent.cols))
  const totalHeight = $derived(HEADER_HEIGHT + rows.offset(extent.rows))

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
  const listRule = $derived(sheet ? validationFor(sheet, active) : undefined)
  const wholeCols = $derived(isWholeColumns(range))
  const wholeRows = $derived(isWholeRows(range))

  /** Pane-local positions: frozen panes do not scroll. */
  const x = (col: number) => cols.offset(col) - (col >= frozen.cols ? frozenWidth + scroll.x : 0)
  const y = (row: number) => rows.offset(row) - (row >= frozen.rows ? frozenHeight + scroll.y : 0)

  function onscroll() {
    if (!scroller) return
    scroll = { x: Math.abs(scroller.scrollLeft), y: scroller.scrollTop }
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
    if (cell.row >= frozen.rows) {
      const start = rows.offset(cell.row) - frozenHeight
      const end = start + rows.size(cell.row)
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

  const filled = (cell: Cell) => !!ctl.raw(cell)

  function keydown(event: KeyboardEvent) {
    if (event.isComposing || event.keyCode === 229) return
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
      return
    }
    ctl.editing.value = input.value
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
    const target = document.elementFromPoint(event.clientX, event.clientY)
    const element = target instanceof Element ? target.closest<HTMLElement>('[data-row]') : null
    if (!element) return null
    const row = Number(element.dataset.row)
    const col = Number(element.dataset.col)
    return { row: row < 0 ? -1 : row, col: col < 0 ? -1 : col }
  }

  function pointerdown(event: PointerEvent) {
    if (event.button !== 0 || !(event.target instanceof Element)) return
    if (event.target.closest('.resize, .filter-button, .filter-menu, .list-pick, textarea')) return
    const cell = cellFrom(event)
    if (!cell) return
    if (ctl.editing && !ctl.commitEdit()) return
    event.preventDefault()
    focus()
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
    ;(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId)
  }

  function pointermove(event: PointerEvent) {
    if (resizing) {
      const delta = (resizing.axis === 'col' ? event.clientX : event.clientY) - resizing.start
      resizing.current = Math.max(16, resizing.size + (resizing.axis === 'col' && rtl ? -delta : delta))
      return
    }
    if (!dragging) return
    const cell = cellFrom(event)
    if (!cell) return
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

  function pointerup() {
    dragging = false
    if (resizing) {
      const { axis, index, current, size } = resizing
      resizing = null
      if (current !== size) ctl.resize(axis, index, current)
    }
  }

  function startResize(event: PointerEvent, axis: 'row' | 'col', index: number) {
    event.preventDefault()
    event.stopPropagation()
    if (ctl.locked) return
    const size = axis === 'col' ? cols.size(index) : rows.size(index)
    resizing = { axis, index, start: axis === 'col' ? event.clientX : event.clientY, size, current: size }
    scroller?.setPointerCapture(event.pointerId)
  }

  function autoFit(axis: 'row' | 'col', index: number) {
    ctl.resize(axis, index, axis === 'col' ? DEFAULT_COL_WIDTH : DEFAULT_ROW_HEIGHT)
  }

  function dblclick(event: MouseEvent) {
    if (!(event.target instanceof Element) || event.target.closest('.resize, .filter-button, .filter-menu, .list-pick')) return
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
    if (!filter) return
    const values = columnValues(filter.range, col, cell => ctl.display(cell))
    const current = filter.columns.find(c => c.col === col)
    filterMenu = { col, values, checked: new Set(current?.values ?? values), contains: current?.contains ?? '' }
  }

  function applyFilter() {
    if (!filterMenu) return
    const { col, values, checked, contains } = filterMenu
    const all = checked.size === values.length
    ctl.setColumnFilter(all && !contains ? null : { col, values: all ? undefined : [...checked], contains: contains || undefined }, col)
    filterMenu = null
    focus()
  }

  const selected = (cell: Cell) => rangeContains(range, cell)
  const inputDir = $derived(editing && isFormula(editing.value) ? 'ltr' : 'auto')
</script>

{#snippet cellView(row: number, col: number)}
  {@const ref = cellRef({ row, col })}
  {@const raw = sheet?.cells?.[ref]}
  {@const value = raw ? ctl.value({ row, col }) : null}
  {@const style = raw || sheet?.styles?.[ref] ? ctl.style({ row, col }) : undefined}
  {@const isActive = row === active.row && col === active.col}
  <div class="cell" class:selected={selected({ row, col })} class:active={isActive} class:wrap={style?.wrap}
    class:error={value?.kind === 'error'} data-row={row} data-col={col} role="gridcell" aria-selected={selected({ row, col })}
    style:inset-inline-start={x(col) + 'px'} style:top={y(row) + 'px'} style:inline-size={cols.size(col) + 'px'} style:block-size={rows.size(row) + 'px'}
    style:text-align={value ? alignCss(style, value) : undefined} style={styleCss(style, rtl)}>
    {#if value}
      {#if value.kind === 'number'}<span dir="ltr">{ctl.display({ row, col })}</span>
      {:else}<span dir="auto">{ctl.display({ row, col })}</span>{/if}
    {/if}
    {#if filter && row === filter.range.start.row && col >= filter.range.start.col && col <= filter.range.end.col}
      <button type="button" class="filter-button ghost" class:on={filter.columns.some(c => c.col === col)}
        aria-label={'Filter column ' + columnName(col)} title="Filter" onclick={() => openFilter(col)}>
        <Funnel size={11} strokeWidth={2} aria-hidden="true" />
      </button>
    {/if}
  </div>
{/snippet}

{#snippet pane(name: string, rowList: number[], colList: number[], inline: number, block: number, width: number, height: number)}
  <div class="pane {name}" role="rowgroup" style:inset-inline-start={inline + 'px'} style:top={block + 'px'} style:inline-size={width + 'px'} style:block-size={height + 'px'}>
    {#each rowList as row (row)}
      {#each colList as col (col)}
        {@render cellView(row, col)}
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
          ondblclick={() => autoFit('col', col)}></div>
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
        <div class="resize" title="Drag to resize; double-click for the default height" onpointerdown={event => startResize(event, 'row', row)}
          ondblclick={() => autoFit('row', row)}></div>
      </div>
    {/each}
  </div>
{/snippet}

<div class="grid" dir={rtl ? 'rtl' : 'ltr'} class:locked={ctl.locked} bind:clientWidth={viewWidth} bind:clientHeight={viewHeight}>
  <div class="scroller" bind:this={scroller} {onscroll} role="grid" tabindex="-1" aria-label={(sheet?.name ?? 'Sheet') + ' grid'}
    aria-rowcount={extent.rows} aria-colcount={extent.cols} aria-multiselectable="true"
    onpointerdown={pointerdown} onpointermove={pointermove} onpointerup={pointerup} onpointercancel={pointerup} ondblclick={dblclick}>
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

        <textarea bind:this={input} class="cell-input" class:open={!!editing} dir={inputDir} spellcheck="false" autocomplete="off"
          aria-label={'Cell ' + cellRef(active) + (editing ? ', editing' : '')} readonly={ctl.locked}
          value={editing?.value ?? ''} {oninput} onkeydown={keydown} oncompositionstart={compositionstart}
          oncopy={copy} oncut={cut} onpaste={paste}
          style:inset-inline-start={box.inline + 'px'} style:top={box.block + 'px'}
          style:min-inline-size={box.width + 'px'} style:min-block-size={box.height + 'px'}></textarea>

        {#if listRule?.type === 'list' && !editing && !ctl.locked}
          <select class="list-pick" aria-label={'Choose a value for ' + cellRef(active)} title="Choose a value"
            style:inset-inline-start={box.inline + box.width - 22 + 'px'} style:top={box.block + 'px'} style:block-size={box.height + 'px'}
            value="" onchange={event => { ctl.setInput(active, event.currentTarget.value); focus() }}>
            <option value="" disabled>Choose</option>
            {#each listRule.values ?? [] as option (option)}<option value={option}>{option}</option>{/each}
          </select>
        {/if}
      </div>
    </div>
  </div>

  {#if filterMenu}
    {@const menu = filterMenu}
    <div class="filter-menu" role="dialog" aria-label={'Filter column ' + columnName(menu.col)}>
      <input type="search" placeholder="Contains" dir="auto" bind:value={menu.contains} aria-label="Show rows that contain" />
      <div class="filter-actions">
        <button type="button" class="ghost sm" onclick={() => { menu.checked = new Set(menu.values) }}>All</button>
        <button type="button" class="ghost sm" onclick={() => { menu.checked = new Set() }}>None</button>
      </div>
      <ul>
        {#each menu.values as value (value)}
          <li><label><input type="checkbox" checked={menu.checked.has(value)} onchange={event => {
            const next = new Set(menu.checked)
            if (event.currentTarget.checked) next.add(value)
            else next.delete(value)
            menu.checked = next
          }} /><span dir="auto">{value || '(Blank)'}</span></label></li>
        {/each}
      </ul>
      <div class="filter-actions">
        <button type="button" onclick={() => { filterMenu = null; focus() }}>Cancel</button>
        <button type="button" class="primary" onclick={applyFilter}>Apply</button>
      </div>
    </div>
  {/if}
</div>

<style>
  .grid {
    --sheet-line: color-mix(in srgb, var(--line) 75%, transparent);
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
  .pane { position: absolute; overflow: hidden; }
  .cell {
    position: absolute;
    box-sizing: border-box;
    display: flex;
    align-items: center;
    padding-inline: 6px;
    border-inline-end: 1px solid var(--sheet-line);
    border-block-end: 1px solid var(--sheet-line);
    overflow: hidden;
    white-space: pre;
    text-overflow: ellipsis;
    line-height: 1.35;
    font-variant-numeric: tabular-nums;
    letter-spacing: 0;
    user-select: none;
  }
  .cell > span { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; text-align: inherit; }
  .cell.wrap { align-items: flex-start; padding-block: 3px; }
  .cell.wrap > span { white-space: pre-wrap; overflow-wrap: anywhere; }
  .cell.error { color: var(--danger); }
  .cell.selected { background-image: linear-gradient(var(--selection), var(--selection)); }
  .cell.active { box-shadow: inset 0 0 0 2px var(--accent); background-image: none; }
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
  .header.selected { background: color-mix(in srgb, var(--chrome) 70%, var(--accent)); color: var(--ink); }
  .header.whole { background: var(--accent); color: var(--on-accent); }
  .corner-header { position: absolute; inset-inline-start: 0; top: 0; background: var(--chrome); border-inline-end: 1px solid var(--line); border-block-end: 1px solid var(--line); }
  .resize { position: absolute; z-index: 1; }
  .header.col .resize { inset-block: 0; inset-inline-end: -3px; inline-size: 6px; cursor: col-resize; }
  .header.row .resize { inset-inline: 0; bottom: -3px; block-size: 6px; cursor: row-resize; }
  .freeze-line { position: absolute; background: color-mix(in srgb, var(--muted) 60%, transparent); pointer-events: none; }
  .freeze-line.rows { inset-inline: 0; block-size: 2px; margin-top: -1px; }
  .freeze-line.cols { inset-block: 0; inline-size: 2px; margin-inline-start: -1px; }
  .cell-input {
    position: absolute;
    z-index: 2;
    box-sizing: border-box;
    min-block-size: 0;
    max-inline-size: 60%;
    margin: 0;
    padding: 3px 6px;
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
    outline: none;
  }
  .cell-input.open { opacity: 1; pointer-events: auto; box-shadow: inset 0 0 0 2px var(--accent), var(--raise-1); }
  .list-pick {
    position: absolute;
    z-index: 2;
    inline-size: 22px;
    min-block-size: 0;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--muted);
    cursor: pointer;
  }
  .filter-button {
    flex: none;
    inline-size: 18px;
    min-block-size: 18px;
    padding: 0;
    margin-inline-start: 4px;
    color: var(--muted);
  }
  .filter-button.on { color: var(--accent); background: var(--selection); }
  .filter-menu {
    position: absolute;
    z-index: 5;
    top: 36px;
    inset-inline-start: 60px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    inline-size: 15rem;
    max-block-size: 60%;
    padding: 10px;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    font-family: var(--ui-font);
  }
  .filter-menu ul { flex: 1; min-block-size: 0; overflow: auto; margin: 0; padding: 0; list-style: none; }
  .filter-menu label { display: flex; gap: 8px; align-items: center; padding-block: 3px; }
  .filter-actions { display: flex; gap: 6px; justify-content: flex-end; }
  .locked .cell { cursor: default; }
  @media print { .grid { display: none; } }
</style>
