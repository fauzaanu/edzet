<script lang="ts">
  import { Button, Checkbox, ColorInput, Select } from '../ui'
  import { CHART_COLORS, type ChartData } from './chart'
  import { patchSeries, type ChartSeries } from './chartLayers'
  import { defaultXY, type XYType } from './chartXY'

  let { data, type, series, change, palette = CHART_COLORS }: {
    palette?: string[]
    data: ChartData; type: XYType; series?: ChartSeries[]; change: (next: ChartSeries[]) => void
  } = $props()
  let selection = $state('')
  const columns = $derived(data.series.map(s => s.column))
  const bindings = $derived(series?.length ? series : defaultXY(columns, type))
  const y = $derived(columns.includes(selection) ? selection : bindings[0]?.column || columns[1])
  const index = $derived(bindings.findIndex(s => s.column === y))
  const active = $derived(bindings[index])
  const other = $derived(columns.filter(col => col !== y))

  function patch(update: Partial<ChartSeries>) {
    change(patchSeries(bindings, y, update))
  }

  function toggle() {
    if (active) change(bindings.filter(s => s.column !== y))
    else patch({ xColumn: other[0], sizeColumn: type === 'bubble' ? other[1] : undefined })
  }
</script>

{#if columns.length >= (type === 'bubble' ? 3 : 2)}
  <div class="bindings">
    <label>Y series
      <Select aria-label="Y series" value={y} onchange={e => { selection = e.currentTarget.value }}>
        {#each data.series as field (field.column)}
          <option value={field.column}>{field.column} · {field.name}{bindings.some(s => s.column === field.column) ? '' : ' (unused as Y)'}</option>
        {/each}
      </Select>
    </label>
    <div class="row">
      <Button variant="ghost" size="sm" disabled={!!active && bindings.length === 1} onclick={toggle}>{active ? 'Remove series' : 'Add series'}</Button>
      <Button variant="ghost" size="sm" disabled={!series?.length} onclick={() => { selection = ''; change([]) }}>Reset bindings</Button>
    </div>
    {#if active}
      <div class="pair">
        <label>X column
          <Select aria-label="X column" value={active.xColumn} onchange={e => patch({ xColumn: e.currentTarget.value })}>
            {#each data.series.filter(s => s.column !== y) as field (field.column)}
              <option value={field.column}>{field.column} · {field.name}</option>
            {/each}
          </Select>
        </label>
        {#if type === 'bubble'}
          <label>Size column
            <Select aria-label="Size column" value={active.sizeColumn} onchange={e => patch({ sizeColumn: e.currentTarget.value })}>
              {#each data.series.filter(s => s.column !== y) as field (field.column)}
                <option value={field.column}>{field.column} · {field.name}</option>
              {/each}
            </Select>
          </label>
        {/if}
      </div>
      <div class="pair">
        <label>Path
          <Select aria-label="Path" value={active.mark || 'points'} onchange={e => patch({ mark: e.currentTarget.value, hideMarkers: e.currentTarget.value === 'points' ? undefined : active.hideMarkers })}>
            <option value="points">Points</option>
            <option value="straight">Straight</option>
            <option value="smooth">Smooth</option>
          </Select>
        </label>
        <label>Color
          <ColorInput value={active.color || palette[index % palette.length]} oninput={e => patch({ color: e.currentTarget.value })} />
        </label>
      </div>
      {#if type === 'scatter' && (active.mark === 'smooth' || active.mark === 'straight')}
        <label class="markers"><Checkbox checked={!active.hideMarkers} onchange={e => patch({ hideMarkers: !e.currentTarget.checked })} /> Show markers on lines</label>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .bindings { min-inline-size: 0; display: grid; gap: 8px; padding-block-start: 9px; border-block-start: 1px solid var(--line); }
  .row { display: flex; justify-content: space-between; flex-wrap: wrap; gap: 4px; }
  .pair { display: flex; gap: 8px; }
  label { flex: 1; min-inline-size: 0; display: grid; gap: 4px; color: var(--muted); font-size: var(--fs-12); font-weight: 500; }
  label :global(select), label :global(input[type="color"]) { min-inline-size: 0; inline-size: 100%; min-block-size: var(--h-control); }
  label :global(input[type="color"]) { padding: 3px; cursor: pointer; }
  .markers { display: flex; gap: 6px; align-items: center; }
  .bindings :global(button:focus-visible) { text-decoration: underline; }
</style>
