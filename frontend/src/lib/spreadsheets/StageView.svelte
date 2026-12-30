<script lang="ts">
  import { Button } from '../ui'
  import { reasons, type ChartData } from './chart'
  import type { Stage } from './chartStages'

  let { data, stages, palette, label, funnel, ondrill }: {
    data: ChartData; stages: Stage[]; palette: readonly string[]; label: string
    funnel: boolean; ondrill?: (ref: string) => void
  } = $props()

  // Normalize before subtracting so a range spanning both float extremes is drawable.
  const low = $derived(Math.min(0, ...stages.map(s => s.end)))
  const high = $derived(Math.max(0, ...stages.map(s => s.end)))
  const factor = $derived(Math.max(-low, high) || 1)
  const x = (n: number) => low === high ? 50 : 100 * (n / factor - low / factor) / (high / factor - low / factor)
  const short = (n: number) => String(n).length > 9 ? n.toExponential(2) : String(n)
  const rows = $derived(stages.map((stage, i) => {
    const { ref, base, end, kind, value } = stage
    const width = funnel ? 100 * (end / factor) : Math.abs(x(end) - x(base))
    const left = funnel ? (100 - width) / 2 : Math.min(x(base), x(end))
    const color = palette[kind === 'gain' ? 2 : kind === 'loss' ? 3 : 0]
    const name = data.labels[i] || ref
    const gap = data.series[0].gaps[i]
    const reason = gap ? reasons[gap] : stage.gap
    const detail = reason ?? (funnel ? String(value) : kind + ' ' + value + ' · Running total ' + end)
    return { ref, name, left, width, color, reason, title: name + ' · ' + ref + ' · ' + detail,
      amount: value == null ? '—' : (kind === 'gain' ? '+' : '') + short(value) }
  }))
</script>

<div class="stages" role="group" aria-label={label} dir="ltr">
  {#each stages as stage, i (stage.ref)}
    {@const row = rows[i]}
    <div class="stage" title={row.title}>
      <div class="source">
        <bdi>{row.name}</bdi>
        {#if ondrill}
          <Button variant="plain" aria-label={'Go to ' + row.ref} onclick={() => ondrill?.(row.ref)}>{row.ref}</Button>
        {:else}
          <small>{row.ref}</small>
        {/if}
      </div>
      <svg viewBox="0 0 100 40" preserveAspectRatio="none" aria-hidden="true">
        <path d="M{funnel ? 50 : x(0)} 0v40" opacity=".28" />
        {#if !funnel && i > 0}
          <path d="M{x(stages[i-1].end)} 0V9" stroke-dasharray="2 2" />
        {/if}
        {#if stage.kind === 'gap'}
          <path d="M0 20H100" stroke-dasharray="3 4" opacity=".5" />
        {:else if row.width}
          <rect x={row.left} y="9" width={row.width} height="22" fill={row.color} />
        {:else}
          <path d="M{row.left} 9V31" stroke={row.color} stroke-width="2" />
        {/if}
        {#if !funnel && i < stages.length-1}
          <path d="M{x(stage.end)} 31V40" stroke-dasharray="2 2" />
        {/if}
      </svg>
      <div class="amount">
        <strong>{row.amount}</strong>
        {#if row.reason}<small>{row.reason}</small>{:else if !funnel}<small>{stage.kind}</small>{/if}
      </div>
    </div>
  {/each}
</div>
{#if !funnel && stages.length}
  <div class="total" dir="ltr">Ending total <strong data-selectable>{stages[stages.length - 1].end}</strong></div>
{/if}

<style>
  .stages, .total { font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .stages { max-block-size: 20rem; overflow: auto; }
  .stage { display: grid; grid-template-columns: minmax(0, 27%) minmax(0, 1fr) minmax(0, 6.4em); align-items: center; gap: 8px; min-block-size: 40px; }
  .source, .amount { display: grid; grid-template-columns: minmax(0, 1fr); line-height: 1.35; }
  .amount { text-align: end; }
  bdi { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  small, .stages :global(button) { font: inherit; font-size: var(--fs-11); color: var(--muted); }
  .stages :global(button) { padding: 0; min-block-size: 0; justify-self: start; color: var(--accent); }
  .stages :global(button:hover), .stages :global(button:focus-visible) { text-decoration: underline; }
  svg { width: 100%; height: 40px; overflow: visible; }
  path { vector-effect: non-scaling-stroke; }
  path:not([stroke]) { stroke: currentColor; }
  .total { border-block-start: 1px solid var(--line); padding-block-start: 6px; display: flex; flex-wrap: wrap; justify-content: space-between; gap: 4px 8px; }
  @media print { .stages { max-block-size: none; overflow: visible; } .stage { break-inside: avoid; } }
</style>
