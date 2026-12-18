<script lang="ts">
  import { CHART_COLORS, axis, pieSlices, type ChartData, type ChartType } from './chart'

  let { data, type, title = '' }: { data: ChartData; type: ChartType; title?: string } = $props()

  const width = 420
  const height = 240
  const pad = { start: 44, end: 12, top: 12, bottom: 34 }
  const plotW = width - pad.start - pad.end
  const plotH = height - pad.top - pad.bottom
  const values = $derived(data.series.flatMap(s => s.values))
  const scale = $derived(axis(values.length ? values : [0]))
  const yOf = (v: number) => pad.top + plotH - ((v - scale.min) / (scale.max - scale.min)) * plotH
  const count = $derived(Math.max(1, data.labels.length))
  const band = $derived(plotW / count)
  const barW = $derived(Math.max(1, (band * 0.75) / Math.max(1, data.series.length)))
  const slices = $derived(type === 'pie' ? pieSlices(data, 120, height / 2, 96) : [])
  const short = (n: number) => Math.abs(n) >= 1e6 ? (n / 1e6).toPrecision(3) + 'M' : Math.abs(n) >= 1e3 ? (n / 1e3).toPrecision(3) + 'k' : String(n)
  const labelEvery = $derived(Math.ceil(count / 12))
  const segmenter = typeof Intl !== 'undefined' && 'Segmenter' in Intl
    ? new Intl.Segmenter(undefined, { granularity: 'grapheme' })
    : null
  function truncateGraphemes(text: string, max: number): string {
    if (!text) return ''
    const graphemes = segmenter
      ? Array.from(segmenter.segment(text), s => s.segment)
      : Array.from(text)
    if (graphemes.length <= max) return text
    return graphemes.slice(0, Math.max(1, max - 1)).join('') + '…'
  }
</script>

<figure class="chart">
  {#if title}<figcaption dir="auto">{title}</figcaption>{/if}
  <svg viewBox="0 0 {width} {height}" role="img" aria-label={(title || type + ' chart') + ': ' + data.series.map(s => s.name).join(', ')} style="direction: ltr">
    {#if type === 'pie'}
      {#each slices as slice, i (i)}
        <path d={slice.path} fill={CHART_COLORS[i % CHART_COLORS.length]} stroke="var(--paper)" stroke-width="1.5"><title>{slice.label}: {slice.value}</title></path>
      {/each}
      {#each slices.slice(0, 10) as slice, i (i)}
        <rect x="236" y={20 + i * 20} width="10" height="10" rx="2" fill={CHART_COLORS[i % CHART_COLORS.length]} />
        <text x="252" y={29 + i * 20} class="legend">{truncateGraphemes(slice.label, 22)}</text>
      {/each}
    {:else}
      {#each scale.ticks as t (t)}
        <line x1={pad.start} x2={width - pad.end} y1={yOf(t)} y2={yOf(t)} class="grid-line" />
        <text x={pad.start - 6} y={yOf(t) + 4} text-anchor="end" class="tick">{short(t)}</text>
      {/each}
      {#each data.labels as label, i (i)}
        {#if i % labelEvery === 0}
          <text x={pad.start + band * i + band / 2} y={height - pad.bottom + 16} text-anchor="middle" class="tick">{truncateGraphemes(label, 10)}</text>
        {/if}
      {/each}
      {#each data.series as series, s (s)}
        {@const colour = CHART_COLORS[s % CHART_COLORS.length]}
        {#if type === 'bar'}
          {#each series.values as v, i (i)}
            <rect x={pad.start + band * i + band * 0.125 + barW * s} y={Math.min(yOf(v), yOf(0))} width={barW} height={Math.abs(yOf(v) - yOf(0))} fill={colour} rx="1.5">
              <title>{series.name} · {data.labels[i]}: {v}</title>
            </rect>
          {/each}
        {:else}
          <polyline fill="none" stroke={colour} stroke-width="2" stroke-linejoin="round"
            points={series.values.map((v, i) => `${pad.start + band * i + band / 2},${yOf(v)}`).join(' ')} />
          {#each series.values as v, i (i)}
            <circle cx={pad.start + band * i + band / 2} cy={yOf(v)} r="2.5" fill={colour}><title>{series.name} · {data.labels[i]}: {v}</title></circle>
          {/each}
        {/if}
      {/each}
      <line x1={pad.start} x2={width - pad.end} y1={yOf(0)} y2={yOf(0)} class="zero" />
    {/if}
  </svg>
  {#if type !== 'pie' && data.series.length > 1}
    <ul class="key">
      {#each data.series as series, s (s)}<li><span style:background={CHART_COLORS[s % CHART_COLORS.length]}></span><bdi>{series.name}</bdi></li>{/each}
    </ul>
  {/if}
</figure>

<style>
  .chart { margin: 0; display: grid; gap: 4px; }
  figcaption { font-weight: 600; font-size: var(--fs-13); }
  svg { inline-size: 100%; block-size: auto; }
  .grid-line { stroke: var(--line); stroke-width: 1; }
  .zero { stroke: var(--muted); stroke-width: 1; }
  .tick, .legend { fill: var(--muted); font-size: 10px; font-family: var(--ui-font); }
  .legend { fill: var(--ink); }
  .key { display: flex; flex-wrap: wrap; gap: 4px 12px; margin: 0; padding: 0; list-style: none; font-size: var(--fs-12); }
  .key li { display: inline-flex; align-items: center; gap: 5px; }
  .key span { inline-size: 10px; block-size: 10px; border-radius: 2px; }
</style>
