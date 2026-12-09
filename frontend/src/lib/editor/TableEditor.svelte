<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { ArrowLeftToLine, ArrowUpToLine, Check, Columns3, Rows3, SquareSplitHorizontal, Trash2 } from '@lucide/svelte'
  import { addColumn, addRow, merge, parseTable, removeColumn, removeRow, serializeTable, setCell, setWidth, split, widths, type TableModel } from './tableModel'

  let { source, disabled = false, onchange, onexit }: {
    source: string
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
  async function focusCell(r: number, c: number) {
    await tick()
    const cell = root?.querySelector<HTMLInputElement>(`input[data-cell="${r}:${c}"]`)
    cell?.focus()
    cell?.select()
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
    <button type="button" class="ghost sm" {disabled} title="Add a row below" onclick={() => change(addRow(model, at.r))}><Rows3 size={14} />Row</button>
    <button type="button" class="ghost sm" {disabled} title="Add a column after" onclick={() => change(addColumn(model, at.c))}><Columns3 size={14} />Column</button>
    <button type="button" class="ghost sm icon" {disabled} aria-label="Merge with previous cell" title="Merge with previous cell"
      onclick={() => change(merge(model, at.r, at.c, '<'))}><ArrowLeftToLine size={14} /></button>
    <button type="button" class="ghost sm icon" {disabled} aria-label="Merge with cell above" title="Merge with cell above"
      onclick={() => change(merge(model, at.r, at.c, '^'))}><ArrowUpToLine size={14} /></button>
    <button type="button" class="ghost sm icon" {disabled} aria-label="Split cell" title="Split cell"
      onclick={() => change(split(model, at.r, at.c))}><SquareSplitHorizontal size={14} /></button>
    <label class="width">Width
      <input type="number" min="5" max="95" step="5" {disabled} value={sizes[at.c]}
        onchange={event => write(setWidth(model, at.c, Number(event.currentTarget.value)))} />%
    </label>
    <button type="button" class="ghost sm" {disabled} title="Delete this row" onclick={() => change(removeRow(model, at.r))}><Trash2 size={14} />Row</button>
    <button type="button" class="ghost sm" {disabled} title="Delete this column" onclick={() => change(removeColumn(model, at.c))}><Trash2 size={14} />Column</button>
    <button type="button" class="ghost sm" title="Finish editing the table (Escape)" onclick={onexit}><Check size={14} />Done</button>
  </div>
  <table>
    <colgroup>{#each sizes as size}<col style:width="{size}%" />{/each}</colgroup>
    <tbody>
      {#each model.rows as row, r}
        <tr>
          {#each row as value, c}
            <td>
              <input type="text" dir="auto" data-cell="{r}:{c}" {disabled} {value}
                aria-label="Row {r + 1}, column {c + 1}{value === '<' ? ', merged with previous' : value === '^' ? ', merged with above' : ''}"
                onfocus={() => { at = { r, c } }} onkeydown={event => keydown(event, r, c)}
                oncompositionstart={() => { composing = true }}
                oncompositionend={event => { composing = false; write(setCell(model, r, c, event.currentTarget.value)) }}
                oninput={event => { if (!composing && !(event as unknown as InputEvent).isComposing) write(setCell(model, r, c, event.currentTarget.value)) }} />
            </td>
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .table-editor { display: grid; gap: 4px; }
  .tools { display: flex; flex-wrap: wrap; align-items: center; gap: 2px; font-family: var(--ui-font, inherit); font-size: var(--fs-12); }
  .width { display: inline-flex; align-items: center; gap: 4px; padding-inline: 4px; color: var(--muted); }
  .width input { inline-size: 56px; }
  table { inline-size: 100%; border-collapse: collapse; table-layout: fixed; }
  td { border: 1px solid color-mix(in srgb, currentColor 22%, transparent); padding: 0; }
  td input { inline-size: 100%; min-inline-size: 0; border: 0; border-radius: 0; background: transparent; color: inherit; font: inherit; padding: 4px 6px; }
  /* Focus is a rule under the words, never a box around them. */
  td input:is(:focus, :focus-visible) { outline: none; box-shadow: inset 0 -2px 0 var(--focus-ring); }
</style>
