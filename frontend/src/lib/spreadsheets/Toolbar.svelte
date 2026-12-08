<script lang="ts">
  import {
    ArrowDownWideNarrow, ArrowLeftRight, ArrowUpNarrowWide, Baseline, Bold, ChartColumn, Columns3, FileDown, Funnel, Grid3x3,
    Italic, Keyboard, ListChecks, PaintBucket, Printer, Redo2, Rows3, Search, Sigma, Snowflake, TextAlignCenter, TextAlignEnd,
    TextAlignStart, Underline, Undo2, WrapText, Highlighter,
  } from '@lucide/svelte'
  import Popover from '../components/Popover.svelte'
  import type { SheetController } from './controller.svelte'
  import { CURRENCIES, NUMBER_FORMATS, presetBorder, type BorderLine, type BorderPreset } from './format'
  import { cellRef } from './refs'

  let { ctl, onfind, onshortcuts, onprint, onexport, onrules, onchart, onsummary }: {
    ctl: SheetController
    onfind: () => void
    onshortcuts: () => void
    onprint: () => void
    onexport: (format: 'csv' | 'tsv' | 'xlsx') => void
    onrules: (kind: 'validation' | 'conditional') => void
    onchart: () => void
    onsummary: () => void
  } = $props()

  const current = $derived.by(() => {
    void ctl.revision
    return ctl.sheet?.styles?.[cellRef(ctl.selection.active)] ?? {}
  })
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

  const startAlign = $derived(ctl.rtl ? 'right' : 'left')
  const endAlign = $derived(ctl.rtl ? 'left' : 'right')
</script>

<div class="toolbar" role="toolbar" aria-label="Spreadsheet tools">
  <div class="group">
    <button type="button" class="icon ghost" title="Undo (⌘Z)" aria-label="Undo" disabled={disabled || !ctl.canUndo} onclick={() => ctl.undo()}><Undo2 size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Redo (⇧⌘Z)" aria-label="Redo" disabled={disabled || !ctl.canRedo} onclick={() => ctl.redo()}><Redo2 size={15} strokeWidth={1.75} /></button>
  </div>
  <div class="group">
    <select aria-label="Number format" title="Number format" {disabled} value={current.format || 'general'} onchange={event => setFormat(event.currentTarget.value)}>
      {#each NUMBER_FORMATS as item (item.value)}<option value={item.value}>{item.label}</option>{/each}
    </select>
    {#if current.format === 'currency'}
      <select aria-label="Currency" title="Currency" {disabled} value={CURRENCIES.includes(current.currency ?? '') ? current.currency : 'MVR'}
        onchange={event => { const currency = event.currentTarget.value; ctl.format(style => ({ ...style, currency })) }}>
        {#each CURRENCIES as currency (currency)}<option value={currency}>{currency}</option>{/each}
      </select>
    {/if}
    <button type="button" class="ghost compact" title="Fewer decimal places" aria-label="Fewer decimal places" {disabled} onclick={() => decimals(-1)}><span dir="ltr">.0</span></button>
    <button type="button" class="ghost compact" title="More decimal places" aria-label="More decimal places" {disabled} onclick={() => decimals(1)}><span dir="ltr">.00</span></button>
  </div>
  <div class="group">
    <button type="button" class="icon ghost" title="Bold (⌘B)" aria-label="Bold" aria-pressed={!!current.bold} {disabled} onclick={() => ctl.toggle('bold')}><Bold size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Italic (⌘I)" aria-label="Italic" aria-pressed={!!current.italic} {disabled} onclick={() => ctl.toggle('italic')}><Italic size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Underline (⌘U)" aria-label="Underline" aria-pressed={!!current.underline} {disabled} onclick={() => ctl.toggle('underline')}><Underline size={15} strokeWidth={1.75} /></button>
    <label class="color" title="Text colour">
      <Baseline size={15} strokeWidth={1.75} aria-hidden="true" />
      <input type="color" aria-label="Text colour" {disabled} value={current.color || '#000000'}
        onchange={event => { const color = event.currentTarget.value; ctl.format(style => ({ ...style, color })) }} />
    </label>
    <label class="color" title="Fill colour">
      <PaintBucket size={15} strokeWidth={1.75} aria-hidden="true" />
      <input type="color" aria-label="Fill colour" {disabled} value={current.fill || '#ffffff'}
        onchange={event => { const fill = event.currentTarget.value; ctl.format(style => ({ ...style, fill })) }} />
    </label>
    <button type="button" class="icon ghost" title="Clear colours" aria-label="Clear colours" {disabled}
      onclick={() => ctl.format(style => ({ ...style, color: undefined, fill: undefined }))}><Highlighter size={15} strokeWidth={1.75} /></button>
  </div>
  <div class="group">
    <button type="button" class="icon ghost" title="Align to the start" aria-label="Align to the start" aria-pressed={current.align === startAlign} {disabled} onclick={() => align(startAlign)}><TextAlignStart size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Align centre" aria-label="Align centre" aria-pressed={current.align === 'center'} {disabled} onclick={() => align('center')}><TextAlignCenter size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Align to the end" aria-label="Align to the end" aria-pressed={current.align === endAlign} {disabled} onclick={() => align(endAlign)}><TextAlignEnd size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Wrap text" aria-label="Wrap text" aria-pressed={!!current.wrap} {disabled} onclick={() => ctl.toggle('wrap')}><WrapText size={15} strokeWidth={1.75} /></button>
    <Popover label="Borders" triggerClass="icon ghost" {disabled} width="14rem">
      {#snippet trigger()}<Grid3x3 size={15} strokeWidth={1.75} />{/snippet}
      {#snippet children(close)}
        <div class="menu">
          <div class="segmented" role="radiogroup" aria-label="Line">
            {#each ['thin', 'medium', 'dashed'] as const as line (line)}
              <button type="button" class="ghost" role="radio" aria-checked={borderLine === line} onclick={() => { borderLine = line }}>{line[0].toUpperCase() + line.slice(1)}</button>
            {/each}
          </div>
          <button type="button" class="ghost" onclick={() => border('all', close)}>All borders</button>
          <button type="button" class="ghost" onclick={() => border('outer', close)}>Outer border</button>
          <button type="button" class="ghost" onclick={() => border('none', close)}>No borders</button>
        </div>
      {/snippet}
    </Popover>
  </div>
  <div class="group">
    <Popover label="Rows and columns" triggerClass="icon ghost" {disabled} width="15rem">
      {#snippet trigger()}<Rows3 size={15} strokeWidth={1.75} />{/snippet}
      {#snippet children(close)}
        <div class="menu">
          <button type="button" class="ghost" onclick={() => { close(); ctl.insert('row', false) }}>Insert rows above</button>
          <button type="button" class="ghost" onclick={() => { close(); ctl.insert('row', true) }}>Insert rows below</button>
          <button type="button" class="ghost" onclick={() => { close(); ctl.remove('row') }}>Delete rows</button>
          <hr />
          <button type="button" class="ghost" onclick={() => { close(); ctl.insert('col', false) }}>Insert columns before</button>
          <button type="button" class="ghost" onclick={() => { close(); ctl.insert('col', true) }}>Insert columns after</button>
          <button type="button" class="ghost" onclick={() => { close(); ctl.remove('col') }}>Delete columns</button>
        </div>
      {/snippet}
    </Popover>
    <Popover label="Freeze" triggerClass="icon ghost" {disabled} width="15rem">
      {#snippet trigger()}<Snowflake size={15} strokeWidth={1.75} />{/snippet}
      {#snippet children(close)}
        {@const active = ctl.selection.active}
        <div class="menu">
          <button type="button" class="ghost" onclick={() => { close(); ctl.freeze(1, ctl.sheet.freeze.cols) }}>Freeze top row</button>
          <button type="button" class="ghost" onclick={() => { close(); ctl.freeze(ctl.sheet.freeze.rows, 1) }}>Freeze first column</button>
          <button type="button" class="ghost" onclick={() => { close(); ctl.freeze(active.row, active.col) }}>Freeze before {cellRef(active)}</button>
          <button type="button" class="ghost" onclick={() => { close(); ctl.freeze(0, 0) }}>Unfreeze</button>
        </div>
      {/snippet}
    </Popover>
    <button type="button" class="icon ghost" title="Sort ascending" aria-label="Sort ascending" {disabled} onclick={() => ctl.sort(true)}><ArrowUpNarrowWide size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Sort descending" aria-label="Sort descending" {disabled} onclick={() => ctl.sort(false)}><ArrowDownWideNarrow size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Filter rows" aria-label="Filter" aria-pressed={!!ctl.filters[ctl.sheetIndex]} onclick={() => ctl.toggleFilter()}><Funnel size={15} strokeWidth={1.75} /></button>
  </div>
  <div class="group">
    <button type="button" class="icon ghost" title="Data validation" aria-label="Data validation" {disabled} onclick={() => onrules('validation')}><ListChecks size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Conditional formatting" aria-label="Conditional formatting" {disabled} onclick={() => onrules('conditional')}><Columns3 size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Insert chart" aria-label="Insert chart" {disabled} onclick={onchart}><ChartColumn size={15} strokeWidth={1.75} /></button>
    <button type="button" class="icon ghost" title="Summary by group" aria-label="Summary by group" onclick={onsummary}><Sigma size={15} strokeWidth={1.75} /></button>
  </div>
  <div class="group end">
    <button type="button" class="icon ghost" title="Find and replace (⌘F)" aria-label="Find and replace" onclick={onfind}><Search size={15} strokeWidth={1.75} /></button>
    <button type="button" class="ghost labelled" title="Right to left: column A on the right, for Dhivehi" aria-pressed={ctl.rtl} {disabled} onclick={() => ctl.setRTL(!ctl.rtl)}>
      <ArrowLeftRight size={15} strokeWidth={1.75} /><span>RTL</span>
    </button>
    <Popover label="Export" triggerClass="icon ghost" width="13rem">
      {#snippet trigger()}<FileDown size={15} strokeWidth={1.75} />{/snippet}
      {#snippet children(close)}
        <div class="menu">
          <button type="button" class="ghost" onclick={() => { close(); onexport('xlsx') }}>Excel (.xlsx)</button>
          <button type="button" class="ghost" onclick={() => { close(); onexport('csv') }}>CSV, this sheet</button>
          <button type="button" class="ghost" onclick={() => { close(); onexport('tsv') }}>TSV, this sheet</button>
          <hr />
          <button type="button" class="ghost" onclick={() => { close(); onprint() }}><Printer size={14} strokeWidth={1.75} /> Print</button>
        </div>
      {/snippet}
    </Popover>
    <button type="button" class="icon ghost" title="Keyboard shortcuts (⌘/)" aria-label="Keyboard shortcuts" onclick={onshortcuts}><Keyboard size={15} strokeWidth={1.75} /></button>
  </div>
</div>

<style>
  .toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 12px;
    min-block-size: 40px;
    min-inline-size: 0;
    padding: 5px 10px;
    border-block-end: 1px solid var(--line);
    background: var(--chrome);
  }
  /* The Masthead's control grammar: compact 28px controls, muted until hovered
     or pressed. Popover contents keep their own menu styling. */
  .toolbar :global(button:not([popover] *)) { padding: 2px 8px; border-radius: var(--r-control); color: var(--muted); font-size: var(--fs-13); }
  .toolbar :global(button.icon:not([popover] *)) { inline-size: var(--h-compact); padding: 0; }
  .toolbar :global(button:not([popover] *, :disabled):hover) { background: var(--pill); color: var(--ink); }
  .toolbar :global(button:not([popover] *):is([aria-pressed="true"], [aria-expanded="true"])) { background: var(--tree-active); color: var(--ink); }
  .toolbar :global(button:not([popover] *):disabled) { color: var(--quiet); }
  .group { display: flex; flex-wrap: wrap; align-items: center; gap: 2px; min-inline-size: 0; }
  .group.end { margin-inline-start: auto; }
  .toolbar :global(button), .toolbar select { min-block-size: var(--h-compact); }
  .toolbar select { max-inline-size: 100%; padding-inline: 6px; font-size: var(--fs-13); }
  .toolbar .compact { padding-inline: 6px; font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .toolbar .labelled { display: inline-flex; align-items: center; gap: 6px; padding-inline: 8px 10px; }
  .color {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: var(--h-compact);
    block-size: var(--h-compact);
    border-radius: var(--r-control);
    color: var(--muted);
    cursor: pointer;
  }
  .color:hover { background: var(--pill); color: var(--ink); }
  .color input { position: absolute; inset: 0; opacity: 0; cursor: pointer; inline-size: 100%; block-size: 100%; }
  .color:focus-within { box-shadow: 0 0 0 2px var(--focus-ring); }
  .menu { display: flex; flex-direction: column; gap: 2px; padding: 6px; }
  .menu button { justify-content: flex-start; display: flex; align-items: center; gap: 6px; text-align: start; padding-inline: 10px; }
  .menu hr { inline-size: 100%; border: 0; border-block-start: 1px solid var(--line); margin-block: 4px; }
  .segmented { display: flex; gap: 2px; padding: 2px; border-radius: var(--r-control); background: var(--pill); margin-block-end: 4px; }
  .segmented button { flex: 1; justify-content: center; font-size: var(--fs-12); }
  .segmented button[aria-checked="true"] { background: var(--paper); box-shadow: var(--raise-1); }
  @media print { .toolbar { display: none; } }
</style>
