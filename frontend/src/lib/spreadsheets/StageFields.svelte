<script module lang="ts">
  import type { ChartData } from './chart'
  import { chartCellRef } from './chartSource'

  // The opening amount is the first *numeric* observation. Keep gaps and
  // repeated labels visible so a checked subtotal always has one cell identity.
  export function subtotalRows(data: ChartData | null) {
    if (!data || data.rowSeries || data.series.length !== 1 || data.labels.length > 128) return []
    const field = data.series[0]
    const opening = field.values.findIndex(v => v !== null)
    return field.values.map((value, i) => ({
      ref: chartCellRef(data, field.column, i), label: data.labels[i], value,
      gap: field.gaps[i], opening: i === opening,
    }))
  }

  export function markSubtotal(refs: string[], ref: string, checked: boolean) {
    if (!checked) return refs.filter(value => value !== ref)
    return [...new Set([...refs, ref])].sort((a, b) => Number(a.replace(/^\D+/, '')) - Number(b.replace(/^\D+/, '')))
  }
</script>

<script lang="ts">
  import { Button, Checkbox } from '../ui'
  import { reasons } from './chart'
  import { numberText } from './formula'

  let { type, data, subtotals = $bindable() }: { type: string; data: ChartData | null; subtotals: string[] } = $props()
  const choices = $derived(type === 'waterfall' ? subtotalRows(data) : [])
  const outside = $derived(subtotals.filter(ref => !choices.some(row => row.ref === ref)))
</script>

{#if type === 'waterfall'}
  <div class="settings">
    <p>The first number is the opening amount. Each later number adds to the running total unless marked as a subtotal.</p>
    <details>
      <summary>Subtotal rows · {subtotals.length}</summary>
      <p>Choose cells that already contain the running total. Gaps stay empty.</p>
      {#if choices.length}
        <div class="choices ui-row-stack">
          {#each choices as row (row.ref)}
            {@const checked = subtotals.includes(row.ref)}
            <label>
              <Checkbox aria-label={'Subtotal at ' + row.ref} {checked}
                disabled={!checked && (row.opening || row.value === null)}
                onchange={e => subtotals = markSubtotal(subtotals, row.ref, e.currentTarget.checked)} />
              <span>{row.ref} · <bdi>{row.label}</bdi>{row.opening ? ' (opening)' : ''}</span>
              <span>{row.gap ? reasons[row.gap] : row.value === null ? '—' : numberText(row.value)}</span>
            </label>
          {/each}
        </div>
      {/if}
    </details>
    {#if choices.length && outside.length}
      <p class="warning">Outside the selected values · {outside.join(', ')}</p>
      <Button variant="ghost" size="sm" onclick={() => subtotals = subtotals.filter(ref => !outside.includes(ref))}>Remove unmatched rows</Button>
    {/if}
    {#if subtotals.length}
      <Button variant="ghost" size="sm" onclick={() => subtotals = []}>Clear subtotals</Button>
    {/if}
  </div>
{:else}
  <p>Stages keep their source order, including increases. Use nonnegative amounts. A zero is a stage, and an empty cell leaves a gap.</p>
{/if}

<style>
  .settings { display: grid; gap: 7px; min-inline-size: 0; grid-template-columns: minmax(0, 1fr); }
  p, details { margin: 0; font-size: var(--fs-12); line-height: 1.45; overflow-wrap: anywhere; }
  p { color: var(--muted); }
  summary { cursor: pointer; font-weight: 600; margin-block-end: 5px; }
  .choices { margin-block-start: 6px; max-block-size: 13rem; overflow: auto; border-radius: var(--r-control); background: var(--surface); }
  label { display: grid; grid-template-columns: auto minmax(0, 1fr) minmax(0, auto); align-items: center; gap: 6px; padding: 5px 7px; }
  label span:last-child { text-align: end; max-inline-size: 10ch; }
  label:has(:disabled) { color: var(--muted); }
  label:focus-within, label:hover { background: var(--hover); }
  .settings :global(button:focus-visible), summary:focus-visible { text-decoration: underline; }
  .warning { color: var(--warning); }
</style>
