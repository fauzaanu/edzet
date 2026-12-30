<script lang="ts">
  import { numberText } from './formula'
  import { sparklinePaths, type Sparkline } from './sparkline'

  let { data, summary }: { data: Sparkline; summary: string } = $props()
  const paths = $derived(sparklinePaths(data))
  const label = $derived(summary + ' · ' + data.values.map(v => v === null ? 'gap' : numberText(v)).join(', '))
</script>

<svg class="sparkline" role="img" aria-label={label} viewBox="0 0 120 22" preserveAspectRatio="none">
  <title>{label}</title>
  {#if paths.axis}<path d={paths.axis} stroke="currentColor" stroke-opacity="0.35" />{/if}
  {#if paths.line}
    <path d={paths.line} fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" />
    <path d={paths.points} stroke="currentColor" stroke-width="3.5" stroke-linecap="round" />
  {:else}
    <g stroke={data.kind === 'bar' ? 'var(--paper)' : 'none'} stroke-width="0.75">
      <path d={paths.gains} fill="currentColor" />
      <path d={paths.losses} fill="var(--danger)" />
    </g>
    {#if paths.zero}<path d={paths.zero} stroke="currentColor" stroke-width="3" stroke-linecap="round" />{/if}
  {/if}
</svg>

<style>
  .sparkline { display: block; inline-size: 100%; min-inline-size: 0; block-size: min(22px, 100%); direction: ltr; overflow: hidden; }
  path { vector-effect: non-scaling-stroke; }
  @media print {
    .sparkline { inline-size: 72pt; max-inline-size: 100%; block-size: 15pt; color-scheme: light; color: var(--ink); --danger: var(--muted); }
  }
</style>
