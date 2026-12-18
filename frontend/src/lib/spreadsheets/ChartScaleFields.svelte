<script lang="ts">
  import type { ChartScale } from './chartScale'

  let { scale = $bindable(), line }: { scale: ChartScale; line: boolean } = $props()
  const log = $derived(line && scale.logBase != null && scale.logBase !== 0)
</script>

<details>
  <summary>Value axis{log ? ' · Logarithmic' : ''}</summary>
  {#if line}
    <div class="pair">
      <label>Scale
        <select aria-label="Scale" value={log ? 'log' : 'linear'} onchange={e => scale.logBase = e.currentTarget.value === 'log' ? 10 : undefined}>
          <option value="linear">Linear</option>
          <option value="log">Logarithmic</option>
        </select>
      </label>
      {#if log}
        <label>Log base
          <input type="number" min="2" max="1000" step="any" value={scale.logBase}
            oninput={e => scale.logBase = e.currentTarget.valueAsNumber || NaN} required />
        </label>
      {/if}
    </div>
  {/if}
  <div class="pair">
    <label>Minimum <input type="number" step="any" placeholder="Auto" bind:value={scale.min} /></label>
    <label>Maximum <input type="number" step="any" placeholder="Auto" bind:value={scale.max} /></label>
  </div>
  {#if line}
    <label>Axis crossing <input type="number" step="any" placeholder="Auto" bind:value={scale.crossing} /></label>
  {/if}
  <div class="pair">
    <label>Tick format
      <select aria-label="Tick format" value={scale.format || (scale.decimals != null ? 'number' : '')} onchange={e => {
        scale.format = e.currentTarget.value || undefined
        if (!scale.format) scale.decimals = undefined
      }}>
        <option value="">General</option>
        <option value="number">Number</option>
        <option value="percent">Percent</option>
        <option value="currency">MVR</option>
        <option value="scientific">Scientific</option>
      </select>
    </label>
    {#if scale.format || scale.decimals != null}
      <label>Decimals <input type="number" min="0" max="6" placeholder="2" bind:value={scale.decimals} /></label>
    {/if}
  </div>
  <div class="options">
    <label><input type="checkbox" checked={scale.grid !== 'off'} onchange={e => scale.grid = e.currentTarget.checked ? undefined : 'off'} /> Gridlines</label>
    <button type="button" class="ghost sm" onclick={() => scale = {}}>Reset axis</button>
  </div>
</details>

<style>
  details { min-inline-size: 0; font-size: var(--fs-12); }
  summary { cursor: pointer; font-weight: 600; color: var(--ink); }
  label { display: grid; gap: 4px; min-inline-size: 0; margin-block-start: 9px; color: var(--muted); }
  input[type="number"], select { min-inline-size: 0; inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .options, .options label { display: flex; align-items: center; justify-content: space-between; gap: 5px; }
  .options { margin-block-start: 8px; }
  .options label { margin: 0; }
</style>
