<script lang="ts">
  import { Button, Input } from '../ui'
  import { renderRichDocument, type RichContext } from '../markdown'
  import { RenderedCanvas } from './renderedCanvas'
  import { tick, untrack } from 'svelte'
  import { ArrowLeftToLine, ArrowUpToLine, Check, Columns3, Rows3, SquareSplitHorizontal, Trash2 } from '@lucide/svelte'
  import { addColumn, addRow, merge, parseTable, removeColumn, removeRow, serializeTable, setCell, setWidth, split, widths, type TableModel } from './tableModel'

  let { source, context, disabled = false, onchange, onexit }: {
    source: string
    context: RichContext
    disabled?: boolean
    onchange: (source: string) => void
    onexit: () => void
  } = $props()

  let model = $state.raw<TableModel>(untrack(() => parseTable(source) ?? { attrs: null, rows: [['']], align: ['---'] }))
  let at = $state({ r: 0, c: 0 })
  let composing = false
  let root = $state<HTMLDivElement>()
  const sizes = $derived(widths(model))

  function write(next: TableModel) {
    if (disabled) return
    model = next
    onchange(serializeTable(next))
  }
  function cellEditor(node: HTMLDivElement, cell: { r: number; c: number; value: string }) {
    const canvas = new RenderedCanvas(node, text => text && text !== '<' && text !== '^'
      ? renderRichDocument(text, context) : '')
    canvas.paint(cell.value)
    function commit() {
      if (composing || disabled) return
      canvas.commitInput()
      if (cell.value !== canvas.value) write(setCell(model, cell.r, cell.c, canvas.value))
    }
    node.addEventListener('input', commit)
    node.addEventListener('compositionend', commit)
    return {
      update(next: typeof cell) {
        cell = next
        if (canvas.value !== cell.value) canvas.paint(cell.value)
      },
      destroy() {
        node.removeEventListener('input', commit)
        node.removeEventListener('compositionend', commit)
      },
    }
  }

  async function focusCell(r: number, c: number) {
    await tick()
    const cell = root?.querySelector<HTMLElement>(`[data-cell="${r}:${c}"]`)
    cell?.focus()
    if (cell) window.getSelection()?.selectAllChildren(cell)
  }
  $effect(() => { untrack(() => void focusCell(0, 0)) })

  function keydown(event: KeyboardEvent, r: number, c: number) {
    if (event.isComposing || composing) return
    if (event.key === 'Escape') {
      event.preventDefault()
      onexit()
    } else if (event.key === 'Tab') {
      const columns = model.align.length
      const next = r * columns + c + (event.shiftKey ? -1 : 1)
      if (next < 0) return
      event.preventDefault()
      if (next >= model.rows.length * columns) write(addRow(model))
      void focusCell(Math.floor(next / columns), next % columns)
    } else if (event.key === 'Enter') {
      event.preventDefault()
      if (r === model.rows.length - 1) write(addRow(model))
      void focusCell(r + 1, c)
    }
  }
  function change(next: TableModel) {
    write(next)
    void focusCell(Math.min(at.r, next.rows.length - 1), Math.min(at.c, next.align.length - 1))
  }
</script>

<div class="table-editor" bind:this={root}>
  <div class="tools" role="toolbar" aria-label="Table" dir="ltr" lang="en">
    <div class="group">
      <Button variant="ghost" size="sm" {disabled} title="Add a row below" aria-label="Add row" onclick={() => change(addRow(model, at.r))}><Rows3 size={14} />Row</Button>
      <Button variant="ghost" size="sm" {disabled} title="Add a column after" aria-label="Add column after" onclick={() => change(addColumn(model, at.c))}><Columns3 size={14} />Column</Button>
    </div>
    <div class="group">
      <Button variant="ghost" size="sm" class="icon previous" disabled={disabled || !at.c} aria-label="Merge with previous cell" title="Merge with previous cell"
        onclick={() => change(merge(model, at.r, at.c, '<'))}><ArrowLeftToLine size={14} /></Button>
      <Button variant="ghost" size="sm" class="icon" disabled={disabled || !at.r} aria-label="Merge with cell above" title="Merge with cell above"
        onclick={() => change(merge(model, at.r, at.c, '^'))}><ArrowUpToLine size={14} /></Button>
      <Button variant="ghost" size="sm" class="icon" disabled={disabled || !['<', '^'].includes(model.rows[at.r]?.[at.c] ?? '')} aria-label="Split cell" title="Split cell"
        onclick={() => change(split(model, at.r, at.c))}><SquareSplitHorizontal size={14} /></Button>
    </div>
    <label class="width">Width
      <Input type="number" min="5" max="95" step="5" aria-label="Column width in percent" {disabled} value={sizes[at.c]}
        onchange={event => {
          const raw = event.currentTarget.value.trim()
          const parsed = raw === '' ? Number.NaN : Number(raw)
          if (!Number.isFinite(parsed)) {
            event.currentTarget.value = String(sizes[at.c])
            return
          }
          write(setWidth(model, at.c, parsed))
        }} />%
    </label>
    <div class="group remove">
      <Button variant="ghost" size="sm" disabled={disabled || !at.r} aria-label="Delete row" title="Delete this row" onclick={() => change(removeRow(model, at.r))}><Trash2 size={14} />Row</Button>
      <Button variant="ghost" size="sm" disabled={disabled || model.align.length === 1} aria-label="Delete column" title="Delete this column" onclick={() => change(removeColumn(model, at.c))}><Trash2 size={14} />Column</Button>
    </div>
    <Button variant="ghost" size="sm" class="done" title="Finish editing the table (Escape)" onclick={onexit}><Check size={14} />Done</Button>
  </div>
  <div class="cells">
    <table style:min-inline-size="{model.align.length * 72}px">
      <colgroup>{#each sizes as size}<col style:width="{size}%" />{/each}</colgroup>
      <tbody>
        {#each model.rows as row, r}
          <tr>
            {#each row as value, c}
              <td>
                <div role="textbox" tabindex="0" dir="auto" data-cell="{r}:{c}" use:cellEditor={{ r, c, value }}
                  contenteditable={disabled ? 'false' : 'plaintext-only'} spellcheck="false"
                  aria-label="Row {r + 1}, column {c + 1}{value === '<' ? ', merged with previous' : value === '^' ? ', merged with above' : ''}"
                  onfocus={() => { at = { r, c } }} onkeydown={event => keydown(event, r, c)}
                  oncompositionstart={() => { composing = true }} oncompositionend={() => { composing = false }}></div>
              </td>
            {/each}
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>

<style>
  .table-editor { min-inline-size: 0; margin-inline: 8px; container: table-editor / inline-size; }
  .tools {
    display: flex; flex-wrap: wrap; align-items: center; gap: 4px 2px;
    margin-block-end: 6px; padding: 4px; border-radius: var(--r-control);
    background: var(--chrome); box-shadow: var(--ui-switch-shadow);
    font: var(--fs-12)/1.35 var(--ui-font); color: var(--muted); user-select: none;
  }
  .group { display: inline-flex; align-items: center; gap: 1px; }
  .group + .group, .remove { padding-inline-start: 4px; border-inline-start: 1px solid var(--line); }
  .tools :global(button.sm) { padding-inline: 4px; gap: 3px; font-size: var(--fs-12); }
  .tools :global(button.icon) { inline-size: 24px; padding: 0; }
  .tools :global(button:hover:enabled) { color: var(--ink); }
  .tools :global(button:disabled) { opacity: .55; }
  .tools .remove :global(button:hover:enabled) { color: var(--danger); background: var(--danger-tint); }
  .tools :global(.done) { margin-inline-start: auto; color: var(--accent); background: var(--accent-tint); }
  .table-editor:dir(rtl) :global(.previous svg) { transform: scaleX(-1); }
  .width { display: inline-flex; align-items: center; gap: 3px; padding-inline: 0; color: var(--muted); }
  .width :global(input) {
    inline-size: 56px; min-block-size: var(--h-compact); padding: 2px 5px;
    border-radius: var(--r-chip); font: inherit; font-variant-numeric: tabular-nums; color: var(--ink);
  }
  @container table-editor (max-width: 520px) {
    .tools { display: grid; grid-template-columns: auto 1fr auto; }
    .remove { grid-column: 1 / 3; padding-inline-start: 0; border: 0; }
    .width { justify-self: end; }
  }
  @container table-editor (max-width: 332px) {
    .tools { display: flex; }
  }
  :global(.paged) .cells { color-scheme: light; }
  .cells { overflow-x: auto; scrollbar-width: thin; }
  table { inline-size: 100%; border-collapse: collapse; table-layout: fixed; }
  td { border: 1px solid var(--field-line); padding: 0; }
  tr:first-child td { background: var(--hover); font-weight: 600; border-block-end-color: color-mix(in srgb, currentColor 28%, transparent); }
  td:hover { background: var(--hover); }
  tr td:focus-within { background: var(--accent-tint); background-image: linear-gradient(var(--accent-solid), var(--accent-solid)); background-repeat: no-repeat; background-position: bottom; background-size: 100% 2px; }
  td [data-cell] :global(p) { margin: 0; font: inherit; }
  td [data-cell] {
    overflow-wrap: anywhere; min-block-size: 1.8em; white-space: pre-wrap;
    display: block; inline-size: 100%; min-inline-size: 0; padding: 4px 8px;
    border: 0; border-radius: 0; background: transparent; color: inherit; font: inherit;
  }
  td [data-cell]:is(:focus, :focus-visible) { outline: none; box-shadow: none; }
</style>
