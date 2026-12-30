<script lang="ts">
  import { Button, Checkbox, Input, Select } from '../ui'
  import type { ChartScale } from './chartScale'

  let { scale = $bindable(), line }: { scale: ChartScale; line: boolean } = $props()
  const log = $derived(line && scale.logBase != null && scale.logBase !== 0)
</script>

<details>
  <summary>Value axis{log ? ' · Logarithmic' : ''}</summary>
  {#if line}
    <div class="pair">
      <label>Scale
        <Select aria-label="Scale" value={log ? 'log' : 'linear'} onchange={e => scale.logBase = e.currentTarget.value === 'log' ? 10 : undefined}>
          <option value="linear">Linear</option>
          <option value="log">Logarithmic</option>
        </Select>
      </label>
      {#if log}
        <label>Log base
          <Input type="number" min="2" max="1000" step="any" value={scale.logBase}
            oninput={e => scale.logBase = e.currentTarget.valueAsNumber || NaN} required />
        </label>
      {/if}
    </div>
  {/if}
  <div class="pair">
    <label>Minimum <Input type="number" step="any" placeholder="Auto" bind:value={scale.min} /></label>
    <label>Maximum <Input type="number" step="any" placeholder="Auto" bind:value={scale.max} /></label>
  </div>
  {#if line}
    <label>Axis crossing <Input type="number" step="any" placeholder="Auto" bind:value={scale.crossing} /></label>
  {/if}
  <div class="pair">
    <label>Tick format
      <Select aria-label="Tick format" value={scale.format || (scale.decimals != null ? 'number' : '')} onchange={e => {
        scale.format = e.currentTarget.value || undefined
        if (!scale.format) scale.decimals = undefined
      }}>
        <option value="">General</option>
        <option value="number">Number</option>
        <option value="percent">Percent</option>
        <option value="currency">MVR</option>
        <option value="scientific">Scientific</option>
      </Select>
    </label>
    {#if scale.format || scale.decimals != null}
      <label>Decimals <Input type="number" min="0" max="6" placeholder="2" bind:value={scale.decimals} /></label>
    {/if}
  </div>
  <div class="options">
    <label><Checkbox checked={scale.grid !== 'off'} onchange={e => scale.grid = e.currentTarget.checked ? undefined : 'off'} /> Gridlines</label>
    <Button variant="ghost" size="sm" onclick={() => scale = {}}>Reset axis</Button>
  </div>
</details>

<style>
  details { min-inline-size: 0; font-size: var(--fs-12); }
  summary { cursor: pointer; font-weight: 600; color: var(--ink); }
  label { display: grid; gap: 4px; min-inline-size: 0; margin-block-start: 9px; color: var(--muted); }
  label :global(input[type="number"]), label :global(select) { min-inline-size: 0; inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .options, .options label { display: flex; align-items: center; justify-content: space-between; gap: 5px; }
  .options { margin-block-start: 8px; }
  .options label { margin: 0; }
</style>
