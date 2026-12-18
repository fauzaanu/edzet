<script lang="ts">
  import { CHART_COLORS, axis, chartSummary, pieSlices, reasons, type ChartData, type ChartType } from './chart'
  import { numberText } from './formula'

  let { data, type, title = '', description = '', filtered = false }: {
    data: ChartData; type: ChartType; title?: string; description?: string; filtered?: boolean
  } = $props()

  const width = 420
  const height = 240
  const left = 64
  const bottom = 208
  const plotW = width - left - 14
  const scale = $derived(axis(data.series.flatMap(s => s.values.filter(v => v !== null))))
  // Normalize first so a large positive and negative pair cannot overflow the span.
  const unit = $derived(Math.max(Math.abs(scale.min), Math.abs(scale.max)))
  const y = (v: number) => bottom - (v / unit - scale.min / unit) / (scale.max / unit - scale.min / unit) * 194
  const count = $derived(Math.max(1, data.labels.length))
  const band = $derived(plotW / count)
  const x = (i: number) => left + band * (i + 0.5)
  const barW = $derived(band * 0.8 / Math.max(1, data.series.length))
  const slices = $derived(type === 'pie' ? pieSlices(data, width / 2, height / 2, 108) : [])
  const legend = $derived(type === 'pie' ? slices.map(slice => slice.label + ' · ' + numberText(slice.value)) : data.series.map(s => s.name))
  const summary = $derived(chartSummary(data, type))
  const short = (n: number) => String(n).length > 8 ? n.toExponential(2) : String(n)
  const ticks = $derived(Array.from({ length: Math.min(count, 5) }, (_, i) => Math.round(i * (count - 1) / Math.max(1, Math.min(count, 5) - 1))))
  const segmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
  function shorten(label: string) {
    let text = ''
    let count = 0
    for (const { segment } of segmenter.segment(label)) {
      if (++count > 7) return text + '…'
      text += segment
    }
    return text
  }

  // One path per series keeps dense charts out of the DOM node limit. A move
  // starts each independent line segment, including isolated observations.
  function marks(values: (number | null)[], s: number) {
    const path: string[] = []
    const zero = y(0)
    values.forEach((v, i) => {
      if (v === null) return
      if (type === 'column') {
        // At subpixel widths an isolated maximum can disappear entirely.
        const w = Math.max(1.5, barW)
        const center = left + band * (i + 0.1) + barW * (s + 0.5)
        path.push(`M${center - w / 2},${zero}V${y(v)}h${w}V${zero}Z`)
      } else {
        const start = values[i - 1] == null
        path.push(`${start ? 'M' : 'L'}${x(i)},${y(v)}`)
        if (start && values[i + 1] == null) path.push('h0')
      }
    })
    return path.join('')
  }

  let expanded = $state(false)
  let requestedPage = $state(0)
  const pageSize = 20
  const pages = $derived(Math.ceil(data.labels.length / pageSize))
  const page = $derived(Math.max(0, Math.min(requestedPage, pages - 1)))
  const start = $derived(page * pageSize)
</script>

<figure class="chart">
  {#if title}<figcaption dir="auto">{title}</figcaption>{/if}
  {#if data.legacyReview}<p class="review">{data.legacyReview}</p>{/if}
  {#if data.problem}
    <p class="review" role="alert">{data.problem}</p>
  {:else}
    <svg viewBox="0 0 {width} {height}" role="img" aria-label={description || title || type + ' chart'}>
      <desc>{summary}</desc>
      {#if type === 'pie'}
        {#each slices as slice, i (i)}
          {#if slice.value > 0}
            <path d={slice.path} fill={CHART_COLORS[i % CHART_COLORS.length]} stroke="var(--paper)" stroke-width={slices.length < 50 ? 1.5 : 0}><title>{slice.label} · {slice.value}</title></path>
          {/if}
        {/each}
      {:else}
        {#each scale.ticks as t, i (i)}
          <line x1={left} x2={width - 14} y1={y(t)} y2={y(t)} stroke={t ? 'var(--line)' : 'var(--muted)'} />
          <text x={left - 6} y={y(t) + 4} text-anchor="end">{short(t)}</text>
        {/each}
        {#each ticks as i (i)}
          {@const label = data.labels[i]}
          <text x={Math.min(width - 30, x(i))} y="228" text-anchor="middle" unicode-bidi="plaintext">{shorten(label)}<title>{label}</title></text>
        {/each}
        {#each data.series as series, s (s)}
          {@const colour = CHART_COLORS[s % CHART_COLORS.length]}
          <path d={marks(series.values, s)} fill={type === 'column' ? colour : 'none'}
            stroke={type === 'line' ? colour : 'none'} stroke-width="2" stroke-linejoin="round" stroke-linecap="round"><title>{series.name}</title></path>
          {#if data.labels.length * data.series.length <= 500}
            {#each series.values as v, i (i)}
              {#if v !== null}
                <circle cx={type === 'line' ? x(i) : left + band * (i + 0.1) + barW * (s + 0.5)}
                  cy={y(v)} r={type === 'line' ? 2.5 : 3} fill={type === 'line' ? colour : 'transparent'}>
                  <title>{series.name} · {data.labels[i]} · {v}</title>
                </circle>
              {/if}
            {/each}
          {/if}
        {/each}
      {/if}
    </svg>
    <ul class="key">
      {#each legend as text, s (s)}<li><span style:background={CHART_COLORS[s % CHART_COLORS.length]}></span><bdi>{text}</bdi></li>{/each}
    </ul>
  {/if}
  {#if data.series.length}
    <p data-selectable>{summary}</p>
    {#if !data.problem && type === 'column' && barW < 1.5}<p>Columns overlap at this scale. See source data for exact values.</p>{/if}
    {#if filtered}<p class="review">Temporary sheet filters do not change chart data.</p>{/if}
    {#if data.labels.length}
      <details bind:open={expanded}>
        <summary>Source data</summary>
        {#if expanded}
          {#if pages > 1}
            <div class="pager">
              <button type="button" class="ghost sm" disabled={!page} onclick={() => { requestedPage = page - 1 }}>Previous</button>
              <label>Page <input type="number" min="1" max={pages} value={page + 1}
                onchange={event => { requestedPage = Math.trunc(event.currentTarget.valueAsNumber || 1) - 1 }} /> of {pages}</label>
              <button type="button" class="ghost sm" disabled={page >= pages - 1} onclick={() => { requestedPage = page + 1 }}>Next</button>
            </div>
          {/if}
          <div class="scroll" data-selectable>
            <table aria-label={title || 'Chart source data'}>
              <thead><tr><th scope="col">Row</th><th scope="col">Label</th>
                {#each data.series as series (series.column)}<th scope="col">{series.column} · <bdi>{series.name}</bdi></th>{/each}
              </tr></thead>
              <tbody>
                {#each data.labels.slice(start, start + pageSize) as label, i (i)}
                  {@const row = start + i}
                  <tr><th scope="row">{data.firstRow + row}</th><td><bdi>{label}</bdi></td>
                    {#each data.series as series (series.column)}
                      {@const reason = series.gaps[row]}
                      <td class:gap={reason}>{reason ? reasons[reason] : numberText(series.values[row]!)}</td>
                    {/each}
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </details>
    {/if}
  {/if}
</figure>

<style>
  .chart { margin: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; overflow-wrap: anywhere; font-size: var(--fs-12); }
  figcaption { font-weight: 600; font-size: var(--fs-13); }
  svg { inline-size: 100%; block-size: auto; }
  text { fill: var(--muted); font-size: 11px; font-family: var(--ui-font); }
  .key { display: flex; flex-wrap: wrap; gap: 4px 12px; margin: 0; padding: 0; list-style: none; max-block-size: 7rem; overflow: auto; }
  .key li { display: inline-flex; align-items: center; gap: 5px; }
  .key span { flex: none; inline-size: 10px; block-size: 10px; border-radius: 2px; }
  p { margin: 0; color: var(--muted); line-height: 1.5; }
  .review { color: var(--warning); }
  summary { cursor: pointer; color: var(--accent); }
  summary:focus-visible, button:focus-visible { text-decoration: underline; }
  .scroll { max-block-size: 15rem; overflow: auto; margin-block-start: 6px; }
  table { border-spacing: 0; inline-size: 100%; text-align: start; font-variant-numeric: tabular-nums; }
  th, td { text-align: start; padding: 5px; border-block-end: 1px solid var(--line); }
  th { position: sticky; background: var(--surface); white-space: nowrap; }
  thead th { inset-block-start: 0; z-index: 1; }
  tbody th { inset-inline-start: 0; }
  td { min-inline-size: 5rem; }
  .gap { color: var(--muted); font-style: italic; }
  .pager { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
  .pager label { display: flex; align-items: center; gap: 4px; }
  .pager input { inline-size: 5em; padding: 2px; }
  @media print {
    details { display: none; }
    .key { max-block-size: none; overflow: visible; }
    .chart { color: black; --paper: white; --muted: #333; --line: #ccc; --warning: #733800; print-color-adjust: exact; }
  }
</style>
