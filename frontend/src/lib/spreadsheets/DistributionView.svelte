<script lang="ts">
  import { Button } from '../ui'
  import type { ChartData } from './chart'
  import type { DistributionPlot } from './chartDistribution'
  import { chartCellRef } from './chartSource'
  import { numberText } from './formula'

  let { data, dist, palette, label, pareto, ondrill }: {
    data: ChartData; dist: DistributionPlot; palette: readonly string[]; label: string
    pareto: boolean; ondrill?: (ref: string) => void
  } = $props()
  const bins = $derived(dist.profile.bins ?? [])
  const boxes = $derived(dist.profile.boxes ?? [])
  const options = $derived(data.options ?? {})
  const fields = $derived(boxes.filter(b => b.count))
  const min = $derived(fields.length ? Math.min(...fields.map(b => b.min)) : 0)
  const max = $derived(fields.length ? Math.max(...fields.map(b => b.max)) : Math.max(1, ...bins.map(b => b.count)))
  const factor = $derived(Math.max(Math.abs(min), Math.abs(max)) || 1)
  const left = 68, base = 201, height = 176
  const right = $derived(pareto ? 372 : 410)
  const count = $derived(bins.length || boxes.length)
  const band = $derived((right - left) / count)
  const center = (i: number) => left + (i + 0.5) * band
  const half = $derived(Math.min(28, band * 0.31))
  const y = (n: number) => min === max ? base - height / 2 : base - height * ((n / factor - min / factor) / (max / factor - min / factor))
  const ticks = $derived.by(() => {
    if (max === min) return [min]
    const steps = bins.length ? Math.min(max, 4) : 4
    const values = Array.from({ length: steps + 1 }, (_, i) => {
      const ratio = i / steps
      const value = ((1 - ratio) * (min / factor) + ratio * (max / factor)) * factor
      return bins.length ? Math.round(value) : value
    })
    return [...new Set(values)]
  })
  const name = (i: number) => bins[i]?.label ?? data.series[i].name
  const color = (i: number) => palette[i % palette.length]
  const points = $derived(bins.map((b, i) => center(i) + ',' + (base - height * b.cumulative)).join(' '))
  const visibleLabels = $derived(Array.from({ length: Math.min(count, 4) }, (_, i) => Math.round(i * (count - 1) / Math.max(1, Math.min(count, 4) - 1))))
  let selected = $state(0)
  let offset = $state(0)
  const members = $derived(dist.refs[selected] ?? [])
  const series = $derived(data.series[boxes.length ? selected : 0])
  const short = (n: number) => numberText(n).length > 9 ? n.toExponential(2) : numberText(n)
  const percent = (n: number) => +(n * 100).toFixed(3) + '%'
</script>

<svg viewBox="0 0 420 235" role="img" aria-label={label}>
  {#each ticks as n}
    <path d="M{left} {y(n)}H{right}" stroke="currentColor" opacity=".18" />
    <text x={left-6} y={y(n)+3} text-anchor="end">{short(n)}<title>{numberText(n)}</title></text>
  {/each}
  {#if bins.length}
    <text x={left} y="12">Count</text>
    {#each bins as bin, i}
      {@const gap = pareto ? Math.min(3, band / 5) : 0.5}
      <rect x={left+i*band+gap/2} y={y(bin.count)} width={band-gap} height={base-y(bin.count)} fill={color(0)}>
        <title>{bin.label} · {bin.count} · {percent(bin.share)}</title>
      </rect>
    {/each}
    {#if pareto}
      <text x={right} y="12" text-anchor="end">Cumulative</text>
      {#each [0, 25, 50, 75, 100] as tick}
        <text x={right+5} y={base-height*tick/100+3}>{tick}%</text>
      {/each}
      <polyline {points} stroke="var(--control-white)" stroke-width="4" fill="none" />
      <polyline {points} stroke={color(1)} stroke-width="2" fill="none" />
      {#each bins as bin, i}
        <circle cx={center(i)} cy={base-height*bin.cumulative} r={Math.min(3, band/3)} fill={color(1)} stroke="var(--control-white)">
          <title>{percent(bin.cumulative)} cumulative</title>
        </circle>
      {/each}
    {/if}
  {:else}
    {#each boxes as b, i}
      {@const x = center(i)}
      {#if b.count}
        <g stroke={color(i)} stroke-width="1.5" fill="none">
          <title>{name(i)} · {b.count} values · Median {numberText(b.median)} · {b.outliers} outliers</title>
          <path d="M{x} {y(b.high)}V{y(b.q3)} M{x} {y(b.low)}V{y(b.q1)} M{x-half/2} {y(b.high)}h{half} M{x-half/2} {y(b.low)}h{half}" />
          <rect x={x-half} y={y(b.q3)} width={2*half} height={Math.max(0, y(b.q1)-y(b.q3))} fill={color(i)} fill-opacity=".2" />
          <path d="M{x-half} {y(b.median)}h{2*half}" stroke-width="2.5" />
          {#if !options.hideOutliers}
            {#each [...new Set(dist.outliers[i].map(r => data.series[i].values[r]!))] as value}
              <circle cx={x} cy={y(value)} r="2.4"><title>Outlier · {numberText(value)}</title></circle>
            {/each}
          {/if}
        </g>
        {#if options.meanLine && boxes[i-1]?.count}
          <line x1={center(i-1)} y1={y(boxes[i-1].mean)} x2={x} y2={y(b.mean)} stroke="currentColor" stroke-dasharray="3 2" />
        {/if}
        {#if options.showMean || options.meanLine}
          <path d="M{x-3} {y(b.mean)-3}l6 6 M{x-3} {y(b.mean)+3}l6 -6" stroke="currentColor" stroke-width="1.8"><title>Mean · {numberText(b.mean)}</title></path>
        {/if}
      {/if}
    {/each}
  {/if}
  {#each visibleLabels as i}
    <text x={Math.min(right-26,Math.max(left+18,center(i)))} y="219" text-anchor="middle" unicode-bidi="plaintext">
      {name(i).length > 10 ? (bins.length ? 'Bin ' + (i+1) : boxes[i].column) : name(i)}<title>{name(i)}</title>
    </text>
  {/each}
</svg>
<p>{#if boxes.length}{dist.profile.quartiles === 'exclusive' ? 'Exclusive' : 'Inclusive'} quartiles · 1.5 × IQR whiskers{options.hideOutliers ? ' · Outliers hidden' : ''}{options.showMean || options.meanLine ? ' · × marks the mean' : ''}{:else}<bdi>{series.name}</bdi> · {bins.length} {bins.length === 1 ? 'bin' : 'bins'}{pareto ? ' · Sorted by count' : ''}{/if}</p>
<details>
  <summary>{boxes.length ? 'Box statistics' : 'Bin counts'} and source cells</summary>
  <div class="scroll">
    <table>
      <thead><tr>
        {#each boxes.length ? ['Field', 'Count', 'Missing', 'Low whisker', 'Q1', 'Median', 'Q3', 'High whisker', 'Mean', 'Outliers'] : ['Interval', 'Count', 'Share', 'Cumulative'] as heading}
          <th scope="col">{heading}</th>
        {/each}
      </tr></thead>
      <tbody>
        {#each dist.refs as refs, i}
          {@const b = boxes[i]}
          <tr>
            <th scope="row"><Button aria-pressed={selected === i} onclick={() => { selected = i; offset = 0 }}><bdi>{name(i)}</bdi></Button></th>
            <td>{refs.length}</td>
            {#if b}
              <td>{b.missing}</td>
              {#each [b.low,b.q1,b.median,b.q3,b.high,b.mean,b.outliers] as value}<td>{b.count ? numberText(value) : '—'}</td>{/each}
            {:else}
              <td>{percent(bins[i].share)}</td><td>{percent(bins[i].cumulative)}</td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  <p><bdi>{name(selected)}</bdi> · {members.length ? (offset+1) + '–' + Math.min(offset+20,members.length) + ' of ' + members.length : 'No numeric values'}</p>
  <div class="members">
    {#each members.slice(offset,offset+20) as row}
      {@const ref = chartCellRef(data,series.column,row)}
      {#if ondrill}<Button onclick={() => ondrill?.(ref)}>{ref}</Button>{:else}<span>{ref}</span>{/if}
    {/each}
  </div>
  {#if members.length > 20}
    <Button disabled={!offset} onclick={() => offset -= 20}>Previous cells</Button>
    <Button disabled={offset + 20 >= members.length} onclick={() => offset += 20}>Next cells</Button>
  {/if}
</details>

<style>
  svg { width: 100%; display: block; font: var(--fs-10) var(--ui-font); fill: currentColor; }
  p, details { font-size: var(--fs-12); margin: 5px 0; }
  summary { cursor: pointer; }
  .scroll { overflow: auto; max-height: 13rem; }
  table { border-collapse: collapse; font-variant-numeric: tabular-nums; white-space: nowrap; }
  td, th { padding: 3px 7px; text-align: end; border-block-end: 1px solid var(--line); }
  details :global(button) { color: var(--accent); padding: 3px 5px; font: inherit; }
  details :global(button[aria-pressed="true"]) { font-weight: 650; text-decoration: underline; }
  .members { display: flex; flex-wrap: wrap; gap: 3px; margin-block: 4px; }
  @media print { details { display: none; } }
</style>
