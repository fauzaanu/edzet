<script lang="ts">
  import { Button, ColorInput, IconButton, SegmentedControl, Select } from '../ui'
  import {
    ArrowDownWideNarrow, ArrowLeftRight, ArrowUpNarrowWide, Baseline, Bold, ChartColumn, Columns3, FileDown, Funnel, Grid3x3,
    Italic, Keyboard, LayoutDashboard, ListChecks, PaintBucket, Printer, Redo2, Rows3, Search, Sigma, TableProperties, Snowflake, Terminal, TextAlignCenter, TextAlignEnd,
    TextAlignStart, Underline, Undo2, VectorSquare, WrapText, Highlighter,
  } from '@lucide/svelte'
  import Popover from '../components/Popover.svelte'
  import ToolbarTabs from '../components/ToolbarTabs.svelte'
  import type { ToolbarTab } from '../components/toolbarTabs'
  import type { SheetController } from './controller.svelte'
  import { CURRENCIES, NUMBER_FORMATS, presetBorder, wrapsText, type BorderLine, type BorderPreset } from './format'
  import { displayStyle } from './Grid.svelte'
  import { cellRef } from './refs'

  let { ctl, onfind, onshortcuts, onprint, onexport, onrules, onchart, onsummary, onanalysis, ondashboard, onruntimes, onsendtocanvas }: {
    ctl: SheetController
    onfind: () => void
    onshortcuts: () => void
    onprint: () => void
    onexport: (format: 'csv' | 'tsv' | 'xlsx') => void
    onrules: (kind: 'validation' | 'conditional') => void
    onchart: () => void
    onsummary: () => void
    onanalysis: () => void
    ondashboard: () => void
    onruntimes?: () => void
    onsendtocanvas?: () => void
  } = $props()

  const current = $derived.by(() => {
    void ctl.revision
    return ctl.sheet?.styles?.[cellRef(ctl.selection.active)] ?? {}
  })
  const activeStyle = $derived(displayStyle(ctl.style(ctl.selection.active)))
  const disabled = $derived(ctl.locked)
  let borderLine = $state<BorderLine>('thin')

  function setFormat(format: string) {
    ctl.format(style => ({ ...style, format: format === 'general' ? undefined : format, currency: format === 'currency' ? style.currency || 'MVR' : undefined }))
  }

  function decimals(delta: number) {
    ctl.format(style => {
      const next = Math.max(0, Math.min(10, (style.decimals ?? 2) + delta))
      return { ...style, decimals: next, format: style.format || 'number' }
    })
  }

  function align(value: 'left' | 'center' | 'right') {
    ctl.format(style => ({ ...style, align: style.align === value ? undefined : value }))
  }

  function border(preset: BorderPreset, close: () => void) {
    ctl.format((style, cell, range) => {
      const next = presetBorder(preset, borderLine, cell, range)
      if (preset === 'outer') {
        if (!next) return style
        return { ...style, border: { ...(style.border ?? {}), ...next } }
      }
      return { ...style, border: next ?? undefined }
    })
    close()
  }

  const TABS: ToolbarTab[] = [
    { id: 'home', label: 'Home', title: 'Number format, text style, colours, alignment and borders' },
    { id: 'insert', label: 'Insert', title: 'Rows, columns, charts and summaries' },
    { id: 'data', label: 'Data', title: 'Analyze, sort, filter, validate and format data' },
    { id: 'view', label: 'View', title: 'Freeze, direction, export and shortcuts' },
  ]

  const startAlign = $derived(ctl.rtl ? 'right' : 'left')
  const endAlign = $derived(ctl.rtl ? 'left' : 'right')
</script>

<!-- Home, Insert, Data and View tabs over one row of controls that never wraps; Undo and Redo stay in reach on every tab. -->
<ToolbarTabs label="Spreadsheet tools" storageKey="sheets" tabs={TABS} class="sheet-toolbar">
  {#snippet lead()}
    <IconButton title="Undo (⌘Z)" label="Undo" disabled={disabled || !ctl.canUndo} onclick={() => ctl.undo()}><Undo2 size={15} strokeWidth={1.75} /></IconButton>
    <IconButton title="Redo (⇧⌘Z)" label="Redo" disabled={disabled || !ctl.canRedo} onclick={() => ctl.redo()}><Redo2 size={15} strokeWidth={1.75} /></IconButton>
    <span class="tt-sep" aria-hidden="true"></span>
  {/snippet}
  {#snippet trail()}
    {#if onruntimes}
      <Button variant="ghost" class="labelled" title="Sheets script runtimes (=GO, =PYTHON, =R)" aria-label="Script runtimes" onclick={onruntimes}>
        <Terminal size={15} strokeWidth={1.75} /><span class="tt-label">Runtimes</span>
      </Button>
    {/if}
    <IconButton title="Find and replace (⌘F)" label="Find and replace" onclick={onfind}><Search size={15} strokeWidth={1.75} /></IconButton>
  {/snippet}
  {#snippet children(tab)}
    {#if tab === 'home'}
      <Select class="number-format" aria-label="Number format" title="Number format" {disabled} value={current.format || 'general'} onchange={event => setFormat(event.currentTarget.value)}>
        {#each NUMBER_FORMATS as item (item.value)}<option value={item.value}>{item.label}</option>{/each}
      </Select>
      {#if current.format === 'currency'}
        <Select aria-label="Currency" title="Currency" {disabled} value={CURRENCIES.includes(current.currency ?? '') ? current.currency : 'MVR'}
          onchange={event => { const currency = event.currentTarget.value; ctl.format(style => ({ ...style, currency })) }}>
          {#each CURRENCIES as currency (currency)}<option value={currency}>{currency}</option>{/each}
        </Select>
      {/if}
      <Button variant="ghost" class="compact" title="Fewer decimal places" aria-label="Fewer decimal places" {disabled} onclick={() => decimals(-1)}><span dir="ltr">.0</span></Button>
      <Button variant="ghost" class="compact" title="More decimal places" aria-label="More decimal places" {disabled} onclick={() => decimals(1)}><span dir="ltr">.00</span></Button>
      <span class="tt-sep" aria-hidden="true"></span>
      <IconButton title="Bold (⌘B)" label="Bold" aria-pressed={!!current.bold} {disabled} onclick={() => ctl.toggle('bold')}><Bold size={15} strokeWidth={1.75} /></IconButton>
      <IconButton title="Italic (⌘I)" label="Italic" aria-pressed={!!current.italic} {disabled} onclick={() => ctl.toggle('italic')}><Italic size={15} strokeWidth={1.75} /></IconButton>
      <IconButton title="Underline (⌘U)" label="Underline" aria-pressed={!!current.underline} {disabled} onclick={() => ctl.toggle('underline')}><Underline size={15} strokeWidth={1.75} /></IconButton>
      <label class="color" style:--swatch={activeStyle?.color || 'var(--ink)'} title="Text colour">
        <Baseline size={15} strokeWidth={1.75} aria-hidden="true" />
        <ColorInput aria-label="Text colour" {disabled} value={activeStyle?.color || '#000000'}
          onchange={event => { const color = event.currentTarget.value; ctl.format(style => ({ ...style, color })) }} />
      </label>
      <label class="color" style:--swatch={activeStyle?.fill || 'var(--paper)'} title="Fill colour">
        <PaintBucket size={15} strokeWidth={1.75} aria-hidden="true" />
        <ColorInput aria-label="Fill colour" {disabled} value={activeStyle?.fill || '#ffffff'}
          onchange={event => { const fill = event.currentTarget.value; ctl.format(style => ({ ...style, fill })) }} />
      </label>
      <IconButton title="Clear colours" label="Clear colours" {disabled}
        onclick={() => ctl.format(style => ({ ...style, color: undefined, fill: undefined }))}><Highlighter size={15} strokeWidth={1.75} /></IconButton>
      <span class="tt-sep" aria-hidden="true"></span>
      <IconButton title="Align to the start" label="Align to the start" aria-pressed={current.align === startAlign} {disabled} onclick={() => align(startAlign)}><TextAlignStart size={15} strokeWidth={1.75} /></IconButton>
      <IconButton title="Align centre" label="Align centre" aria-pressed={current.align === 'center'} {disabled} onclick={() => align('center')}><TextAlignCenter size={15} strokeWidth={1.75} /></IconButton>
      <IconButton title="Align to the end" label="Align to the end" aria-pressed={current.align === endAlign} {disabled} onclick={() => align(endAlign)}><TextAlignEnd size={15} strokeWidth={1.75} /></IconButton>
      <IconButton title="Wrap text" label="Wrap text" aria-pressed={wrapsText(activeStyle)} {disabled} onclick={() => ctl.toggle('wrap')}><WrapText size={15} strokeWidth={1.75} /></IconButton>
      <Popover label="Borders" title="Borders" triggerClass="icon ghost" {disabled} width="16rem">
        {#snippet trigger()}<Grid3x3 size={15} strokeWidth={1.75} />{/snippet}
        {#snippet children(close)}
          <div class="menu">
            <SegmentedControl label="Line" value={borderLine}
              options={[{ id: 'thin', label: 'Thin' }, { id: 'medium', label: 'Medium' }, { id: 'dashed', label: 'Dashed' }] as const}
              onchange={line => { borderLine = line }} />
            <Button variant="plain" class="popover-row" onclick={() => border('all', close)}>All borders</Button>
            <Button variant="plain" class="popover-row" onclick={() => border('outer', close)}>Outer border</Button>
            <Button variant="plain" class="popover-row" onclick={() => border('none', close)}>No borders</Button>
          </div>
        {/snippet}
      </Popover>
    {:else if tab === 'insert'}
      <Popover label="Rows and columns" title="Insert or delete rows and columns" triggerClass="ghost labelled" {disabled} width="15rem">
        {#snippet trigger()}<Rows3 size={15} strokeWidth={1.75} /><span class="tt-label">Rows</span>{/snippet}
        {#snippet children(close)}
          <div class="menu">
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.insert('row', false) }}>Insert rows above</Button>
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.insert('row', true) }}>Insert rows below</Button>
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.remove('row') }}>Delete rows</Button>
            <hr class="popover-divider" />
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.insert('col', false) }}>Insert columns before</Button>
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.insert('col', true) }}>Insert columns after</Button>
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.remove('col') }}>Delete columns</Button>
          </div>
        {/snippet}
      </Popover>
      <Button variant="ghost" class="labelled" title="Insert chart" aria-label="Insert chart" {disabled} onclick={onchart}><ChartColumn size={15} strokeWidth={1.75} /><span class="tt-label">Chart</span></Button>
      <Button variant="ghost" class="labelled" title="Summary by group" aria-label="Summary by group" onclick={onsummary}><Sigma size={15} strokeWidth={1.75} /><span class="tt-label">Summary</span></Button>
      {#if onsendtocanvas}
        <Button variant="ghost" class="labelled" title="Send current sheet selection to a Canvas board" aria-label="Send to canvas" onclick={onsendtocanvas}><VectorSquare size={15} strokeWidth={1.75} /><span class="tt-label">To canvas</span></Button>
      {/if}
    {:else if tab === 'data'}
      <Button variant="ghost" class="labelled" title="Analyze data" aria-label="Analyze data" {disabled} onclick={onanalysis}><TableProperties size={15} strokeWidth={1.75} /><span class="tt-label">Analyze</span></Button>
      <Button variant="ghost" class="labelled" title="Interactive dashboards and stories" aria-label="Dashboards" onclick={ondashboard}><LayoutDashboard size={15} strokeWidth={1.75} /><span class="tt-label">Dashboards</span></Button>
      <span class="tt-sep" aria-hidden="true"></span>
      <Button variant="ghost" class="labelled" title="Sort ascending" aria-label="Sort ascending" {disabled} onclick={() => ctl.sort(true)}><ArrowUpNarrowWide size={15} strokeWidth={1.75} /><span class="tt-label">Sort A–Z</span></Button>
      <Button variant="ghost" class="labelled" title="Sort descending" aria-label="Sort descending" {disabled} onclick={() => ctl.sort(false)}><ArrowDownWideNarrow size={15} strokeWidth={1.75} /><span class="tt-label">Sort Z–A</span></Button>
      <Button variant="ghost" class="labelled" title="Filter rows" aria-label="Filter" aria-pressed={!!ctl.filters[ctl.sheetIndex]} {disabled} onclick={() => ctl.toggleFilter()}><Funnel size={15} strokeWidth={1.75} /><span class="tt-label">Filter</span></Button>
      <span class="tt-sep" aria-hidden="true"></span>
      <Button variant="ghost" class="labelled" title="Data validation" aria-label="Data validation" {disabled} onclick={() => onrules('validation')}><ListChecks size={15} strokeWidth={1.75} /><span class="tt-label">Validation</span></Button>
      <Button variant="ghost" class="labelled" title="Conditional formatting" aria-label="Conditional formatting" {disabled} onclick={() => onrules('conditional')}><Columns3 size={15} strokeWidth={1.75} /><span class="tt-label">Conditional</span></Button>
    {:else}
      <Popover label="Freeze" title="Freeze rows or columns" triggerClass="ghost labelled" {disabled} width="15rem">
        {#snippet trigger()}<Snowflake size={15} strokeWidth={1.75} /><span class="tt-label">Freeze</span>{/snippet}
        {#snippet children(close)}
          {@const active = ctl.selection.active}
          <div class="menu">
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.freeze(1, ctl.sheet.freeze.cols) }}>Freeze top row</Button>
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.freeze(ctl.sheet.freeze.rows, 1) }}>Freeze first column</Button>
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.freeze(active.row, active.col) }}>Freeze before {cellRef(active)}</Button>
            <hr class="popover-divider" />
            <Button variant="plain" class="popover-row" onclick={() => { close(); ctl.freeze(0, 0) }}>Unfreeze</Button>
          </div>
        {/snippet}
      </Popover>
      <Button variant="ghost" class="labelled" title="Right to left (column A on the right)" aria-pressed={ctl.rtl} {disabled} onclick={() => ctl.setRTL(!ctl.rtl)}>
        <ArrowLeftRight size={15} strokeWidth={1.75} /><span>RTL</span>
      </Button>
      <span class="tt-sep" aria-hidden="true"></span>
      <Popover label="Export" title="Excel, CSV, TSV or print" triggerClass="ghost labelled" width="13rem">
        {#snippet trigger()}<FileDown size={15} strokeWidth={1.75} /><span class="tt-label">Export</span>{/snippet}
        {#snippet children(close)}
          <div class="menu">
            <Button variant="plain" class="popover-row" onclick={() => { close(); onexport('xlsx') }}>Excel (.xlsx)</Button>
            <Button variant="plain" class="popover-row" onclick={() => { close(); onexport('csv') }}>CSV, this sheet</Button>
            <Button variant="plain" class="popover-row" onclick={() => { close(); onexport('tsv') }}>TSV, this sheet</Button>
            <hr class="popover-divider" />
            <Button variant="plain" class="popover-row" onclick={() => { close(); onprint() }}><Printer size={14} strokeWidth={1.75} /> Print</Button>
          </div>
        {/snippet}
      </Popover>
      <Button variant="ghost" class="labelled" title="Keyboard shortcuts (⌘/)" aria-label="Keyboard shortcuts" onclick={onshortcuts}><Keyboard size={15} strokeWidth={1.75} /><span class="tt-label">Shortcuts</span></Button>
    {/if}
  {/snippet}
</ToolbarTabs>

<style>
  /* Toolbar chrome, tabs and the shared control grammar live in ToolbarTabs. */
  :global(.sheet-toolbar select) {
    flex: none;
    block-size: var(--h-compact);
    min-block-size: 0;
    padding-block: 0;
    border-color: var(--bezel);
    background-color: var(--chrome);
    border-radius: var(--r-small);
    font-size: var(--fs-13);
  }
  /* The number format keeps room for its chevron, so the label never runs under it. */
  :global(.sheet-toolbar select) { padding-inline: 8px 26px; background-position: right 13px center, right 9px center; }
  :global(.sheet-toolbar .number-format) { min-inline-size: 7.5rem; }
  :global(.sheet-toolbar .compact) span { font: 500 var(--fs-12) var(--mono-font); font-variant-numeric: tabular-nums; letter-spacing: -.04em; }
  .color {
    position: relative;
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: var(--h-compact);
    block-size: var(--h-compact);
    padding-block-end: 4px;
    border-radius: var(--r-control);
    color: var(--muted);
    cursor: pointer;
  }
  .color::after {
    content: '';
    position: absolute;
    inset-block-end: 3px;
    inline-size: 17px;
    block-size: 3px;
    border-radius: var(--r-mark);
    background-color: var(--swatch);
    box-shadow: var(--raise-edge);
  }
  .color:has(:global(:disabled)) { opacity: .55; cursor: default; }
  .color:hover:not(:has(:global(:disabled))) { background: var(--pill); color: var(--ink); }
  .color :global(input) { position: absolute; inset: 0; opacity: 0; cursor: inherit; inline-size: 100%; block-size: 100%; }
  .color:focus-within { background-color: var(--selection); }
  .menu { display: flex; flex-direction: column; gap: var(--ui-row-gap); font-variant-numeric: tabular-nums; }
  .menu :global(.ui-choices) { inline-size: 100%; margin-block-end: 4px; }
  .menu :global(.ui-choices > button) { flex: 1; padding-inline: 5px; font-size: var(--fs-12); }
</style>
