<script lang="ts">
  import { Button, ColorInput, Input, Select } from '../ui'
  import type { ChartData } from './chart'
  import { categoryCounts, chartPalette, type ChartPoint } from './chartStyle'

  let { data, fields, points = $bindable(), theme = $bindable(), round }: {
    data: ChartData; fields: ChartData['series']; points: ChartPoint[]; theme: string; round: boolean
  } = $props()

  let column = $state('')
  let row = $state(0)
  const field = $derived(fields.find(f => f.column === column) ?? fields[0])
  const counts = $derived(categoryCounts(data.labels))
  const category = $derived(data.labels[row] ?? '')
  const active = $derived(points.find(p => p.column === field?.column && p.category === category))
  const palette = $derived(chartPalette(theme))
  const ordinal = $derived(round ? field?.values.slice(0, row).filter(v => v !== null).length ?? 0 : fields.indexOf(field))
  function setColor(color?: string) {
    const rest = points.filter(p => p !== active)
    points = color ? [...rest, { column: field.column, category, color }] : rest
  }
</script>

<details>
  <summary>Colors{points.length ? ' · ' + points.length + ' custom' : ''}</summary>
  <label>Palette
    <Select aria-label="Palette" bind:value={theme}>
      <option value="">Automatic</option>
      <option value="classic">Classic</option>
      <option value="ocean">Ocean</option>
      <option value="ember">Ember</option>
    </Select>
  </label>
  <div class="swatches" aria-hidden="true">{#each palette as color (color)}<span style:background={color}></span>{/each}</div>
  {#if field && data.labels.length}
    {#if fields.length > 1}
      <label>Value column
        <Select aria-label="Value column" value={field.column} onchange={e => column = e.currentTarget.value}>
          {#each fields as f (f.column)}<option value={f.column}>{f.column} · {f.name}</option>{/each}
        </Select>
      </label>
    {/if}
    <label>Source row
      <Input aria-label="Source row" type="number" min={data.firstRow} max={data.firstRow + data.labels.length - 1} value={row + data.firstRow}
        onchange={e => row = Math.max(0, Math.min(data.labels.length - 1, Math.trunc(e.currentTarget.valueAsNumber || 1) - data.firstRow))} />
    </label>
    {#if !category.trim() || counts.get(category) !== 1 || new TextEncoder().encode(category).length > 512}
      <p>Choose a row with a short, unique category label.</p>
    {:else if field.values[row] == null}
      <p>This row has no plotted value.</p>
    {:else}
      <label><bdi>{category}</bdi>{active ? 'Custom color' : 'Palette color'}
        <ColorInput aria-label="Point color" value={active?.color ?? palette[ordinal % palette.length]}
          disabled={!active && points.length >= 256} oninput={e => setColor(e.currentTarget.value)} />
      </label>
      <Button disabled={!active} onclick={() => setColor()}>Use palette color</Button>
    {/if}
  {/if}
  <Button disabled={!points.length} onclick={() => points = []}>Reset all point colors</Button>
</details>

<style>
  details { min-inline-size: 0; font-size: var(--fs-12); }
  summary { cursor: pointer; font-weight: 600; color: var(--ink); }
  label { display: grid; gap: 5px; margin-block-start: 10px; color: var(--muted); }
  bdi { color: var(--ink); overflow-wrap: anywhere; }
  details :global(input), details :global(select) { min-inline-size: 0; inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); }
  details :global(input[type="color"]) { cursor: pointer; padding: 3px; }
  .swatches { display: flex; gap: 3px; margin-block-start: 6px; }
  span { flex: 1; height: 10px; border-radius: var(--r-mark); }
  p { color: var(--muted); }
  details :global(button) { margin-block-start: 6px; font-size: inherit; }
</style>
