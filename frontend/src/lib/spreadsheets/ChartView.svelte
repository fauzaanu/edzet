<script lang="ts">
  import { CHART_COLORS, chartSummary, pieSlices, reasons, type ChartData, type ChartType } from './chart'
  import type { ChartLayer, ChartPlot } from './chartLayers'
  import { numberText } from './formula'

  let { data, type, title = '', description = '', filtered = false, plot, primaryTitle, secondaryTitle }: {
    plot: ChartPlot; primaryTitle?: string; secondaryTitle?: string
    data: ChartData; type: ChartType; title?: string; description?: string; filtered?: boolean
  } = $props()

  const width = 420
  const height = 240
  const left = 64
  const bottom = 208
  const right = $derived(width - (plot.hasSecondary ? 64 : 14))
  const plotW = $derived(right - left)
  const count = $derived(Math.max(1, data.labels.length))
  const band = $derived(plotW / count)
  const x = (i: number) => left + band * (i + 0.5)
  const widthRatio = $derived(type === 'combo' ? 0.75 : 0.8)
  const barW = $derived(band * widthRatio / Math.max(1, plot.columns))
  const center = (layer: ChartLayer, i: number) => layer.slot === -1 ? x(i) : left + band * (i + (1 - widthRatio) / 2) + barW * (layer.slot + 0.5)
  function y(v: number, secondary: boolean) {
    // Normalize first so a large positive and negative pair cannot overflow the span.
    const { min, max } = secondary ? plot.secondary : plot.primary
    const unit = Math.max(Math.abs(min), Math.abs(max))
    return bottom - (v / unit - min / unit) / (max / unit - min / unit) * 194
  }
  const slices = $derived(type === 'pie' ? pieSlices(data, width / 2, height / 2, 108) : [])
  const legend = $derived(type === 'pie' ? slices.map(slice => slice.label + ' · ' + numberText(slice.value)) : plot.layers.map(layer => {
    if (type !== 'combo') return layer.name
    const info = [layer.name, layer.mark, layer.secondary ? 'right' : 'left']
    if (layer.error > 0 && !layer.problem) info.push('±' + numberText(layer.error))
    if (layer.fit) info.push('linear trend (n = ' + layer.fit.count + ')')
    return info.join(' · ')
  }))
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
  function marks(layer: ChartLayer) {
    const { values, secondary, mark } = layer
    const path: string[] = []
    const zero = y(0, secondary)
    values.forEach((v, i) => {
      if (v === null) return
      const cx = center(layer, i)
      const cy = y(v, secondary)
      if (mark === 'column') {
        // At subpixel widths an isolated maximum can disappear entirely.
        const w = Math.max(1.5, barW)
        path.push(`M${cx - w / 2},${zero}V${cy}h${w}V${zero}Z`)
      } else {
        const start = values[i - 1] == null
        const end = values[i + 1] == null
        if (mark === 'area' && start) path.push(`M${cx},${zero}`)
        path.push(`${start && mark !== 'area' ? 'M' : 'L'}${cx},${cy}`)
        if (mark === 'area' && end) path.push(`V${zero}Z`)
        else if (start && end) path.push('h0')
      }
    })
    return path.join('')
  }

  function errorBars(layer: ChartLayer) {
    const path: string[] = []
    const cap = Math.min(4, (layer.mark === 'column' ? barW : band) / 3)
    layer.values.forEach((v, i) => {
      if (v === null || !Number.isFinite(v + layer.error) || !Number.isFinite(v - layer.error)) return
      const cx = center(layer, i)
      const top = y(v + layer.error, layer.secondary)
      const base = y(v - layer.error, layer.secondary)
      path.push(`M${cx},${top}V${base}M${cx - cap},${top}h${2 * cap}M${cx - cap},${base}h${2 * cap}`)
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
    {#if type === 'combo'}
      <div class="axis-titles">
        <span>{#if plot.hasPrimary}Left · <bdi>{primaryTitle || 'Primary'}</bdi>{/if}</span>
        {#if plot.hasSecondary}<span>Right · <bdi>{secondaryTitle || 'Secondary'}</bdi></span>{/if}
      </div>
    {/if}
    <svg viewBox="0 0 {width} {height}" role="img" aria-label={description || title || type + ' chart'}>
      <desc>{summary}</desc>
      {#if type === 'pie'}
        {#each slices as slice, i (i)}
          {#if slice.value > 0}
            <path d={slice.path} fill={CHART_COLORS[i % CHART_COLORS.length]} stroke="var(--paper)" stroke-width={slices.length < 50 ? 1.5 : 0}><title>{slice.label} · {slice.value}</title></path>
          {/if}
        {/each}
      {:else}
        {#if plot.hasPrimary}
          {#each plot.primary.ticks as t, i (i)}
            <line x1={left} x2={right} y1={y(t, false)} y2={y(t, false)} stroke={t ? 'var(--line)' : 'var(--muted)'} />
            <text x={left - 6} y={y(t, false) + 4} text-anchor="end">{short(t)}</text>
          {/each}
        {/if}
        {#if plot.hasSecondary}
          {#each plot.secondary.ticks as t, i (i)}
            <line x1={plot.hasPrimary ? right - 5 : left} x2={right} y1={y(t, true)} y2={y(t, true)} stroke={plot.hasPrimary || !t ? 'var(--muted)' : 'var(--line)'} />
            <text x={right + 6} y={y(t, true) + 4}>{short(t)}</text>
          {/each}
        {/if}
        {#each ticks as i (i)}
          {@const label = data.labels[i]}
          <text x={Math.min(width - 30, x(i))} y="228" text-anchor="middle" unicode-bidi="plaintext">{shorten(label)}<title>{label}</title></text>
        {/each}
        {#each plot.paint as layer (layer.column)}
          <path d={marks(layer)} fill={layer.mark === 'line' ? 'none' : layer.color} fill-opacity={layer.mark === 'area' ? 0.32 : 1}
            stroke={layer.mark === 'column' ? 'none' : layer.color} stroke-width="2" stroke-linejoin="round" stroke-linecap="round"><title>{layer.name}</title></path>
          {#if data.labels.length * data.series.length <= 500}
            {#each layer.values as v, i (i)}
              {#if v !== null}
                <circle cx={center(layer, i)} cy={y(v, layer.secondary)} r={layer.mark === 'column' ? 3 : 2.5} fill={layer.mark === 'column' ? 'transparent' : layer.color}>
                  <title>{layer.name} · {data.labels[i]} · {v}</title>
                </circle>
              {/if}
            {/each}
          {/if}
        {/each}
        {#each plot.layers as layer (layer.column)}
          {#if layer.error > 0 && !layer.problem}
            <path d={errorBars(layer)} fill="none" stroke="var(--ink)" stroke-width="1.25"><title>{layer.name} ±{layer.error}</title></path>
          {/if}
          {#if layer.fit}
            <line x1={center(layer, layer.fit.start)} y1={y(layer.fit.first, layer.secondary)} x2={center(layer, layer.fit.end)} y2={y(layer.fit.last, layer.secondary)}
              stroke={layer.color} stroke-dasharray="5 4" stroke-width="2"><title>{layer.name} · Linear trend</title></line>
          {/if}
        {/each}
      {/if}
    </svg>
    <ul class="key">
      {#each legend as text, s (s)}<li><span style:background={type === 'pie' ? CHART_COLORS[s % CHART_COLORS.length] : plot.layers[s].color}></span><bdi>{text}</bdi></li>{/each}
    </ul>
    {#if type === 'combo'}
      {#if plot.hasPrimary && plot.hasSecondary}<p class="review">Two scales. Compare values against the axis named in the legend.</p>{/if}
      {#each plot.layers as layer (layer.column)}
        {#if layer.problem}<p class="review" role="alert"><bdi>{layer.name}</bdi> · {layer.problem}</p>{/if}
      {/each}
    {/if}
  {/if}
  {#if data.series.length}
    <p data-selectable>{summary}</p>
    {#if !data.problem && plot.columns && barW < 1.5}<p>Columns overlap at this scale. See source data for exact values.</p>{/if}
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
  .axis-titles { display: flex; justify-content: space-between; gap: 12px; font-weight: 600; }
  .axis-titles span + span { text-align: end; }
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
    .chart { color: black; --ink: black; --paper: white; --muted: #333; --line: #ccc; --warning: #733800; print-color-adjust: exact; }
  }
</style>
