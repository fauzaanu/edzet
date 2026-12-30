<script lang="ts">
  import { Button, Select } from '../ui'
  type ChartFormat = 'svg' | 'png' | 'pdf'
  let { disabled, save }: { disabled: boolean; save: (format: ChartFormat) => Promise<void> } = $props()
  let format = $state<ChartFormat>('svg')
  let busy = $state(false)
  async function download() {
    if (disabled || busy) return
    busy = true
    try {
      await save(format)
    } finally {
      busy = false
    }
  }
</script>

<div class="chart-export">
  <Select aria-label="Chart export format" bind:value={format} disabled={disabled || busy}>
    <option value="svg">SVG</option>
    <option value="png">PNG 2×</option>
    <option value="pdf">PDF</option>
  </Select>
  <Button variant="ghost" size="sm" disabled={disabled || busy} onclick={download}
    aria-label={busy ? 'Exporting chart' : 'Export ' + format.toUpperCase()}>{busy ? 'Saving' : 'Export'}</Button>
</div>

<style>
  .chart-export { display: inline-flex; align-items: center; gap: 3px; }
  .chart-export :global(select) { font: inherit; font-size: var(--fs-12); padding-block: 2px; min-block-size: 25px; border-color: var(--bezel); }
  .chart-export :global(button:focus-visible) { text-decoration: underline; }
</style>
