<script lang="ts">
  import { Button, Slider } from '../ui'
  import { reasons, type ChartData } from './chart'
  import type { RadarPlot } from './chartRadar'
  import { chartCellRef } from './chartSource'

  let { data, radar, palette, label, ondrill }: {
    data: ChartData; radar: RadarPlot; palette: readonly string[]; label: string
    ondrill?: (ref: string) => void
  } = $props()

  let requested = $state(0)
  const count = $derived(radar.spokes.length)
  const index = $derived(Math.min(requested, count - 1))
  const selected = $derived(radar.spokes[index])
  const visible = $derived(new Set(Array.from({ length: 8 }, (_, i) => Math.round(i * count / 8))))
  const segments = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
  function shorten(label: string) {
    let text = '', length = 0
    for (const { segment } of segments.segment(label)) {
      if (++length > 7) return text + '…'
      text += segment
    }
    return text
  }
  const color = (s: number) => palette[s % palette.length]
  const short = (n: number) => String(n).length > 9 ? n.toPrecision(4) : String(n)
</script>

<div class="radar" dir="ltr">
  <svg viewBox="-230 -157 460 314" role="img" aria-label={label}>
    <desc>{count} spokes clockwise in source order. Missing values leave gaps.</desc>
    {#each radar.rings as ring}
      <path d={ring.path} fill="none" stroke="currentColor" opacity={ring.value ? .19 : .55}
        stroke-width={ring.value ? 1 : 1.6}><title>{ring.value}</title></path>
    {/each}
    {#each radar.spokes as spoke, i}
      <line x2={spoke.x} y2={spoke.y} stroke={i === index ? 'var(--accent)' : 'currentColor'}
        opacity={i === index ? 1 : .16} stroke-width={i === index ? 2 : 1} />
      {#if count <= 8 || visible.has(i)}
        <text x={spoke.x * 1.09 + Math.sign(Math.round(spoke.x)) * 38} y={spoke.y * 1.1 + 4}
          text-anchor="middle" unicode-bidi="plaintext" font-weight={i === index ? 700 : 400}>
          {count > 8 ? i + 1 : shorten(spoke.label)}<title>{spoke.label}</title>
        </text>
      {/if}
    {/each}
    {#each radar.layers as layer, s}
      <g stroke={color(s)} stroke-width="2.5" stroke-linejoin="round">
        <title>{data.series[s].name}</title>
        <path d={layer.path} fill={layer.fill ? color(s) : 'none'} fill-opacity=".18"
          stroke-dasharray={s >= palette.length ? '6 3' : undefined} />
        {#each layer.markers as marker}
          <circle cx={marker.x} cy={marker.y} r="3" fill="var(--paper)" />
        {/each}
      </g>
    {/each}
  </svg>
  <p>Inner to outer · {radar.rings.map(r => short(r.value)).join(' · ')}</p>
  <Slider aria-label="Radar spoke" aria-valuetext={index + 1 + ' · ' + selected.label}
    min="0" max={count-1} value={index} oninput={e => requested = e.currentTarget.valueAsNumber} />
  <strong>{index+1} / {count} · <bdi>{selected.label}</bdi></strong>
  {#if data.categoryColumn}{@render source(data.categoryColumn)}{/if}
  <div class="values">
    {#each data.series as series, s}
      {@const gap = series.gaps[index]}
      <div>
        <span style:border-color={color(s)} class:dashed={s >= palette.length}></span>
        <bdi>{series.name}</bdi> {@render source(series.column)}
        {gap ? reasons[gap] : series.values[index]}
      </div>
    {/each}
  </div>
</div>

{#snippet source(column: string)}
  {@const ref = chartCellRef(data, column, index)}
  {#if ondrill}
    <Button variant="plain" aria-label={'Go to ' + ref} onclick={() => ondrill?.(ref)}>{ref}</Button>
  {:else}
    <small>{ref}</small>
  {/if}
{/snippet}

<style>
  .radar { font-size: var(--fs-12); font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
  svg { display: block; width: 100%; font: var(--fs-13) var(--ui-font); fill: currentColor; }
  p, small { color: var(--muted); margin: 4px 0; }
  .radar :global(input) { display: block; padding: 0; margin: 6px 0; width: 100%; accent-color: var(--accent); }
  .values { margin-block-start: 4px; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr)); gap: 4px 8px; }
  span { display: inline-block; width: 18px; /* ui-ignore accent-border -- radar chart series line legend swatch */ border-top: 3px solid; vertical-align: middle; }
  span.dashed { border-top-style: dashed; }
  .radar :global(button) { font: inherit; color: var(--accent); padding: 0 2px; min-block-size: 0; }
  .radar :global(button:hover), .radar :global(button:focus-visible) { text-decoration: underline; }
  @media print { .radar :global(input) { display: none; } }
</style>
