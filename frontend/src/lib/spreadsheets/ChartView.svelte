<script lang="ts">
  import { Button, Input } from '../ui'
  import { circular, chartSummary, pieSlices, reasons, type ChartData, type ChartType } from './chart'
  import type { ChartLayer, ChartPlot } from './chartLayers'
  import { pageSize, type ChartReview } from './chartReview.svelte'
  import { lazy } from '../lazy.svelte'
  import type { MapScene } from './chartMap'
  import type { MapCameraPatch } from './MapView.svelte'
  import StageView from './StageView.svelte'
  import XYPlot from './XYPlot.svelte'
  import { chartCellRef, observationID } from './chartSource'
  import { scalePosition } from './chartScale'
  import { dateTicks, dateX, markerVisible } from './chartElapsed'
  import { numberText, serialDate } from './formula'

  const radarView = lazy(() => import('./RadarView.svelte'))
  const marketView = lazy(() => import('./MarketView.svelte'))
  const graphView = lazy(() => import('./GraphView.svelte'))
  const hierarchyView = lazy(() => import('./HierarchyView.svelte'))
  const mapView = lazy(() => import('./MapView.svelte'))
  const distributionView = lazy(() => import('./DistributionView.svelte'))

  let {
    data,
    review,
    mapScene,
    mapLoading = false,
    mapProgress = null,
    mapError = '',
    onmapretry,
    ondrill,
    onmapcamera,
    onmapresetcamera,
    onhierarchyroot,
    type,
    title = '',
    description = '',
    theme = '',
    plot,
    primaryTitle,
    secondaryTitle,
  }: {
    ondrill?: (ref: string) => void; onmapcamera?: (patch: MapCameraPatch) => void; onmapresetcamera?: () => void
    onhierarchyroot?: (rootId: string) => void; onmapretry?: () => void
    review?: ChartReview; mapScene?: MapScene; mapLoading?: boolean; mapProgress?: { loaded: number; total: number } | null; mapError?: string
    plot: ChartPlot; primaryTitle?: string; secondaryTitle?: string
    data: ChartData; type: ChartType; title?: string; description?: string; theme?: string
  } = $props()

  const resolvedMapScene = $derived(
    data.map
      ? (mapScene ?? review?.mapScene ?? (data.map.hasLocalAsset ? undefined : data.map.scene))
      : undefined,
  )
  const resolvedMapLoading = $derived(
    Boolean(
      mapLoading ||
      review?.mapLoading ||
      (data.map?.hasLocalAsset && review && !review.problem && !review.mapScene && review.busy),
    ),
  )
  const resolvedMapProgress = $derived(mapProgress ?? review?.mapProgress ?? null)
  const resolvedMapError = $derived(mapError || (data.map?.hasLocalAsset ? review?.problem : '') || '')

  const resolvedTheme = $derived(
    theme || (plot.palette[0] === '#006b83' ? 'ocean' : plot.palette[0] === '#b8402a' ? 'ember' : ''),
  )

  const width = 420
  const height = 240
  const horizontal = $derived(type === 'horizontal')
  const round = $derived(circular(type))
  const scale = $derived(review?.profile?.scale ?? plot.scale)
  const tickWidth = $derived(Math.max(0, ...((scale?.labels ?? []).map(t => t.length * 7))))
  const left = $derived(horizontal ? 78 : Math.max(64, tickWidth + 10))
  const bottom = 208
  const right = $derived(width - (plot.hasSecondary ? 64 : horizontal ? Math.max(32, tickWidth / 2 + 2) : 14))
  const count = $derived(Math.max(1, data.labels.length))
  const origin = $derived(horizontal ? 14 : left)
  const band = $derived((horizontal ? bottom - origin : right - left) / count)
  const dateLeft = $derived(Math.max(left + 2, 66))
  const dateRight = width - 40
  const category = (i: number) => data.elapsed ? dateX(data.elapsed, i, dateLeft, dateRight) : origin + band * (i + 0.5)
  const dense = $derived(data.labels.length * data.series.length > 500)
  const widthRatio = $derived(type === 'combo' ? 0.75 : 0.8)
  const barW = $derived(band * widthRatio / Math.max(1, plot.columns))
  const center = (layer: ChartLayer, i: number) => layer.slot === -1 ? category(i) : origin + band * (i + (1 - widthRatio) / 2) + barW * (layer.slot + 0.5)
  function position(v: number, secondary: boolean) {
    // Normalize first so a large positive and negative pair cannot overflow the span.
    const { min, max } = secondary ? plot.secondary : plot.primary
    const unit = Math.max(Math.abs(min), Math.abs(max))
    const ratio = scale ? scalePosition(scale, v) : (v / unit - min / unit) / (max / unit - min / unit)
    return horizontal ? left + ratio * (right - left) : bottom - ratio * 194
  }
  const axisTicks = $derived.by(() => {
    let last = -Infinity
    return (scale?.ticks ?? []).map((tick, i) => {
      const label = scale?.labels?.[i] ?? ''
      const pos = position(tick, false)
      const visible = Math.abs(pos - last) >= (horizontal ? tickWidth + 6 : 15)
      if (visible) last = pos
      return { pos, label, visible }
    })
  })
  const slices = $derived(round ? pieSlices(data, width / 2, height / 2, 108, type === 'doughnut' ? 60 : 0) : [])
  function sliceColor(i: number) {
    return plot.colors.get(data.series[0]?.column)?.get(slices[i].label) ?? plot.palette[i % plot.palette.length]
  }
  const legend = $derived(round ? slices.map(slice => slice.label + ' · ' + numberText(slice.value)) : plot.layers.map(layer => {
    if (type !== 'combo') return layer.name
    const info = [layer.name, plot.mixed && layer.mark === 'area' ? 'stacked area' : layer.mark, layer.secondary ? 'right' : 'left']
    if (layer.error > 0 && !layer.problem) info.push('±' + numberText(layer.error))
    if (layer.fit) info.push('linear trend (n = ' + layer.fit.count + ')')
    return info.join(' · ')
  }))
  const summary = $derived(plot.xy?.summary ?? chartSummary(data, type, resolvedMapScene?.summary ?? review?.profile?.map ?? undefined, review?.hierarchyScene?.summary ?? review?.profile?.hierarchy ?? undefined) + (plot.mode === 'percent'
    ? ' · Positive and negative values each use their own total per category. Zeros remain zero.'
    : plot.mixed ? ' · Only areas stack. Each axis has separate positive and negative totals.'
    : plot.mode === 'stacked' ? ' · Positive and negative values stack separately.' : ''))
  function bandLabel(layer: ChartLayer, i: number) {
    if (!plot.mixed || !layer.base || layer.values[i] == null || plot.problem) return ''
    return numberText(layer.base[i]) + ' → ' + numberText(layer.values[i])
  }
  const short = (n: number) => plot.mode === 'percent' ? n + '%' : String(n).length > 8 ? n.toExponential(2) : String(n)
  const ticks = $derived(data.elapsed ? dateTicks(data.elapsed, dateLeft, dateRight) : Array.from({ length: Math.min(count, 5) }, (_, i) => Math.round(i * (count - 1) / Math.max(1, Math.min(count, 5) - 1))))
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

  // Trace each band forward along its top and backward along its own
  // baseline. Closing at every gap prevents bridging missing observations.
  function marks(layer: ChartLayer) {
    const { values, secondary, mark, base } = layer
    const path: string[] = []
    const fill: string[] = []
    const custom: { path: string; color: string; label: string }[] = []
    const colors = plot.colors.get(layer.column)
    const markers: string[] = []
    const stepped = mark === 'step'
    const area = stepped || mark === 'area'
    const baseline = (i: number) => position(base?.[i] ?? 0, secondary)
    let first = 0
    values.forEach((v, i) => {
      if (v === null) return
      const cx = center(layer, i)
      const cy = position(v, secondary)
      if (layer.slot >= 0) {
        // At subpixel widths an isolated maximum can disappear entirely.
        const w = Math.max(1.5, barW)
        const from = baseline(i)
        const bar = horizontal
          ? `M${from},${cx - w / 2}H${cy}v${w}H${from}Z`
          : `M${cx - w / 2},${from}V${cy}h${w}V${from}Z`
        const color = colors?.get(data.labels[i])
        if (color) custom.push({ path: bar, color, label: data.labels[i] })
        else path.push(bar)
        return
      }
      // Large series keep their markers in one stroked path instead of a DOM node per point.
      if (dense && type === 'line' && markerVisible(values, i, data.hideMarkers)) markers.push(`M${cx},${cy}h0`)
      const start = values[i - 1] == null
      const end = values[i + 1] == null
      if (start) first = i
      const point = start ? `M${cx},${cy}` : stepped ? `H${cx}V${cy}` : `L${cx},${cy}`
      path.push(point)
      if (area) fill.push(point)
      if (!end) return
      if (area) {
        fill.push(`V${baseline(i)}`)
        for (let j = i - 1; j >= first; j--) {
          const x = center(layer, j)
          fill.push(stepped ? `V${baseline(j)}H${x}` : `L${x},${baseline(j)}`)
        }
        fill.push('Z')
      }
      if (start) path.push('h0')
    })
    return { custom, path: path.join(''), fill: fill.join(''), markers: markers.join('') }
  }

  function errorBars(layer: ChartLayer) {
    const path: string[] = []
    const cap = Math.min(4, (layer.mark === 'column' ? barW : band) / 3)
    layer.values.forEach((v, i) => {
      if (v === null || !Number.isFinite(v + layer.error) || !Number.isFinite(v - layer.error)) return
      const cx = center(layer, i)
      const top = position(v + layer.error, layer.secondary)
      const base = position(v - layer.error, layer.secondary)
      path.push(`M${cx},${top}V${base}M${cx - cap},${top}h${2 * cap}M${cx - cap},${base}h${2 * cap}`)
    })
    return path.join('')
  }

  let expanded = $state(false)
  let requestedPage = $state(0)
  const profile = $derived(review?.profile)
  const pages = $derived(Math.ceil(data.labels.length / pageSize))
  const page = $derived(review ? review.offset / pageSize : Math.max(0, Math.min(requestedPage, pages - 1)))
  function goTo(index: number) {
    requestedPage = Math.max(0, Math.min(index, pages - 1))
    if (review && !review.busy) void review.read(requestedPage * pageSize)
  }
  const start = $derived(page * pageSize)

  $effect(() => {
    if (data.problem || plot.problem) return
    if (data.radar) void radarView.load()
    else if (data.market) void marketView.load()
    else if (data.graph && (review?.graphScene || data.graph.scene)) void graphView.load()
    else if (data.map && resolvedMapScene) void mapView.load()
    else if (data.hierarchy && (review?.hierarchyScene || data.hierarchy.scene)) void hierarchyView.load()
    else if (data.distribution) void distributionView.load()
  })
</script>

<figure class="chart">
  {#if title}<figcaption dir="auto">{title}</figcaption>{/if}
  {#if data.sourceSheet}<p>Source sheet · <bdi>{data.sourceSheet}</bdi></p>{/if}
  {#if data.effectiveRange}<p data-selectable>Automatic range · <bdi dir="ltr">{data.effectiveRange}</bdi></p>{/if}
  {#if data.legacyReview}<p class="review">{data.legacyReview}</p>{/if}
  {#if data.problem || plot.problem}
    <p class="review" role="alert">{data.problem || plot.problem}</p>
  {:else if data.radar}
    {#if radarView.component}
      {@const RadarView = radarView.component}
      <RadarView {data} radar={data.radar} palette={plot.palette} label={description || title || 'Radar chart'} {ondrill} />
    {:else}
      <p role="status">Loading radar chart…</p>
    {/if}
  {:else if data.market}
    {#if marketView.component}
      {@const MarketView = marketView.component}
      <MarketView {data} market={data.market} palette={plot.palette} label={description || title || 'Stock chart'} {ondrill} />
    {:else}
      <p role="status">Loading stock chart…</p>
    {/if}
  {:else if data.graph && (review?.graphScene || data.graph.scene)}
    {#if graphView.component}
      {@const GraphView = graphView.component}
      <GraphView
        scene={(review?.graphScene ?? data.graph.scene)!}
        palette={plot.palette}
        label={description || title || type + ' chart'}
        sourceSheet={data.sheetName}
        loading={!!review?.graphLoading}
        progress={review?.graphProgress}
        {ondrill}
      />
    {:else}
      <p role="status">Loading graph chart…</p>
    {/if}
  {:else if data.map}
    {#if resolvedMapError && !resolvedMapScene}
      <div class="map-status" role="alert">
        <p class="review">{resolvedMapError}</p>
        {#if onmapretry}
          <Button variant="ghost" size="sm" onclick={onmapretry}>Retry</Button>
        {/if}
      </div>
    {:else if resolvedMapScene}
      {#if mapView.component}
        {@const MapView = mapView.component}
        <MapView
          scene={resolvedMapScene}
          palette={plot.palette}
          theme={resolvedTheme}
          label={description || title || type + ' chart'}
          hasValueOrCatBinding={!!(data.map.options?.value || data.map.options?.category)}
          loading={resolvedMapLoading}
          progress={resolvedMapProgress}
          {ondrill}
          oncamera={onmapcamera}
          onresetcamera={onmapresetcamera}
        />
      {:else}
        <p role="status">Loading map chart…</p>
      {/if}
    {:else if resolvedMapLoading}
      <p role="status">
        {resolvedMapProgress && resolvedMapProgress.total > 0
          ? `Loading local GeoJSON map (${resolvedMapProgress.loaded}/${resolvedMapProgress.total})…`
          : 'Loading local GeoJSON map…'}
      </p>
    {:else}
      <div class="map-status" role="alert">
        <p class="review">Local GeoJSON map preview unavailable.</p>
        {#if onmapretry}
          <Button variant="ghost" size="sm" onclick={onmapretry}>Retry</Button>
        {/if}
      </div>
    {/if}
  {:else if data.hierarchy && (review?.hierarchyScene || data.hierarchy.scene)}
    {#if hierarchyView.component}
      {@const HierarchyView = hierarchyView.component}
      <HierarchyView
        scene={(review?.hierarchyScene ?? data.hierarchy.scene)!}
        palette={plot.palette}
        label={description || title || type + ' chart'}
        allNodes={data.hierarchy.allNodes}
        loading={!!review?.hierarchyLoading}
        progress={review?.hierarchyProgress}
        {ondrill}
        ondrillroot={onhierarchyroot}
      />
    {:else}
      <p role="status">Loading hierarchy chart…</p>
    {/if}
  {:else if data.stages}
    <StageView {data} stages={data.stages} palette={plot.palette} label={description || title || type + ' chart'} funnel={type === 'funnel'} {ondrill} />
  {:else if data.distribution}
    {#if distributionView.component}
      {@const DistributionView = distributionView.component}
      {#key data.distribution}
        <DistributionView {data} dist={data.distribution} palette={plot.palette} pareto={type === 'pareto'} label={description || title || type + ' chart'} {ondrill} />
      {/key}
    {:else}
      <p role="status">Loading distribution chart…</p>
    {/if}
  {:else if plot.xy}
    <XYPlot plot={plot.xy} label={description || title || type + ' chart'} {primaryTitle} {secondaryTitle} />
  {:else}
    {#if type === 'combo'}
      <div class="axis-titles">
        <span>{#if plot.hasPrimary}Left · <bdi>{primaryTitle || 'Primary'}</bdi>{/if}</span>
        {#if plot.hasSecondary}<span>Right · <bdi>{secondaryTitle || 'Secondary'}</bdi></span>{/if}
      </div>
    {/if}
    <svg viewBox="0 0 {width} {height}" role="img" aria-label={description || title || type + ' chart'}>
      <desc>{summary}</desc>
      {#if round}
        {#each slices as slice, i (i)}
          {#if slice.value > 0}
            <path d={slice.path} fill-rule="evenodd" fill={sliceColor(i)} stroke="var(--paper)" stroke-width={slices.length < 50 ? 1.5 : 0}><title>{slice.label} · {slice.value}</title></path>
          {/if}
        {/each}
      {:else}
        {#if scale}
          {#each axisTicks as tick, i (i)}
            {#if scale.grid}
              <path d={horizontal ? 'M' + tick.pos + ',14V' + bottom : 'M' + left + ',' + tick.pos + 'H' + right} stroke="var(--line)" />
            {/if}
            {#if tick.visible}
              <text x={horizontal ? tick.pos : left - 6} y={horizontal ? 228 : tick.pos + 4}
                text-anchor={horizontal ? 'middle' : 'end'}>{tick.label}</text>
            {/if}
          {/each}
          {@const crossing = position(scale.crossing, false)}
          <path d={horizontal ? 'M' + crossing + ',14V' + bottom : 'M' + left + ',' + crossing + 'H' + right} stroke="var(--muted)" />
        {:else if horizontal}
          {#each plot.primary.ticks as t, i (i)}
            <line x1={position(t, false)} x2={position(t, false)} y1="14" y2={bottom} stroke={t ? 'var(--line)' : 'var(--muted)'} />
            <text x={position(t, false)} y="228" text-anchor="middle">{short(t)}</text>
          {/each}
        {:else if plot.hasPrimary}
          {#each plot.primary.ticks as t, i (i)}
            <line x1={left} x2={right} y1={position(t, false)} y2={position(t, false)} stroke={t ? 'var(--line)' : 'var(--muted)'} />
            <text x={left - 6} y={position(t, false) + 4} text-anchor="end">{short(t)}</text>
          {/each}
        {/if}
        {#if plot.hasSecondary}
          {#each plot.secondary.ticks as t, i (i)}
            <line x1={plot.hasPrimary ? right - 5 : left} x2={right} y1={position(t, true)} y2={position(t, true)} stroke={plot.hasPrimary || !t ? 'var(--muted)' : 'var(--line)'} />
            <text x={right + 6} y={position(t, true) + 4}>{short(t)}</text>
          {/each}
        {/if}
        {#each ticks as i (i)}
          {@const label = data.labels[i]}
          <text x={horizontal ? left - 7 : Math.min(width - 30, category(i))} y={horizontal ? category(i) + 4 : 228}
            text-anchor={horizontal ? 'end' : 'middle'} unicode-bidi="plaintext">{data.elapsed ? serialDate(data.elapsed[i]) : shorten(label)}<title>{label}</title></text>
        {/each}
        {#each plot.paint as layer (layer.column)}
          {@const source = data.series.find(field => field.column === layer.column)!}
          {@const shape = marks(layer)}
          {#if shape.fill}
            <path d={shape.fill} fill={layer.color} fill-opacity={plot.mixed ? 0.24 : layer.base ? 0.72 : 0.32} />
          {/if}
          <path d={shape.path} fill={layer.slot >= 0 ? layer.color : 'none'}
            stroke={layer.slot >= 0 ? 'none' : layer.color} stroke-width="2" stroke-linejoin="round" stroke-linecap="round"><title>{layer.name}</title></path>
          {#each shape.custom as mark (mark.label)}
            <path d={mark.path} fill={mark.color}><title>{layer.name} · {mark.label}</title></path>
          {/each}
          {#if shape.markers}
            <path d={shape.markers} stroke={layer.color} stroke-width="5" stroke-linecap="round" fill="none" />
          {:else if !dense}
            {#each layer.values as v, i (i)}
              {#if v !== null && markerVisible(layer.values, i, data.hideMarkers)}
                <circle cx={horizontal ? position(v, false) : center(layer, i)} cy={horizontal ? center(layer, i) : position(v, layer.secondary)}
                  r={layer.slot >= 0 ? 3 : 2.5} fill={layer.slot >= 0 ? 'transparent' : layer.color}>
                  <title>{layer.name} · {data.labels[i]} · {source.values[i]}{plot.mixed && layer.base ? ' · ' + bandLabel(layer, i) : ''}{layer.shares ? ' · ' + numberText(layer.shares[i]) + '%' : ''}</title>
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
            <line x1={center(layer, layer.fit.start)} y1={position(layer.fit.first, layer.secondary)} x2={center(layer, layer.fit.end)} y2={position(layer.fit.last, layer.secondary)}
              stroke={layer.color} stroke-dasharray="5 4" stroke-width="2"><title>{layer.name} · Linear trend</title></line>
          {/if}
        {/each}
      {/if}
    </svg>
    <ul class="key" class:mixed={plot.mixed}>
      {#each legend as text, s (s)}<li><span style:background={round ? sliceColor(s) : plot.layers[s].color}></span><bdi>{text}</bdi></li>{/each}
    </ul>
    {#if type === 'combo'}
      {#if plot.hasPrimary && plot.hasSecondary}<p class="review">Two scales. Compare values against the axis named in the legend.</p>{/if}
      {#each plot.layers as layer (layer.column)}
        {#if layer.problem}<p class="review" role="alert"><bdi>{layer.name}</bdi> · {layer.problem}</p>{/if}
      {/each}
    {/if}
  {/if}
  {#if plot.suspended}<p class="review">{plot.suspended} point colors suspended due to missing or duplicate category labels.</p>{/if}
  {#if data.series.length}
    <p data-selectable>{summary}</p>
    {#if scale}
      <p>{scale.logBase ? 'Logarithmic axis · Base ' + numberText(scale.logBase) : 'Linear axis'} · Crossing {numberText(scale.crossing)}{scale.min > 0 || scale.max < 0 ? ' · Zero is outside the axis.' : ''}</p>
    {/if}
    {#if profile}
      <details>
        <summary>Preview details</summary>
        <p data-selectable>{profile.summary}</p>
        {#each profile.warnings ?? [] as message, index (index)}<p>{message}</p>{/each}
        {#each profile.diagnostics ?? [] as issue, index (index)}
          <p><bdi>{issue.ref}</bdi> · {reasons[issue.reason as keyof typeof reasons] ?? issue.reason}{issue.error ? ' · ' + issue.error : ''}</p>
        {/each}
        <p data-selectable>Source fingerprint · <bdi>{profile.fingerprint}</bdi></p>
      </details>
    {/if}
    {#if !data.problem && !plot.problem && plot.columns && barW < 1.5}<p>{horizontal ? 'Bars' : 'Columns'} overlap at this scale. See source data for exact values.</p>{/if}
    {#if data.filtered}<p class="review">Temporary sheet filters do not change chart data.</p>{/if}
    {#if !data.graph && !data.map && !data.hierarchy && data.labels.length && (!review || profile)}
      <details bind:open={expanded}>
        <summary>Source data</summary>
        {#if expanded}
          {#if pages > 1}
            <div class="pager">
              <Button variant="ghost" size="sm" disabled={!page || review?.busy} onclick={() => goTo(page - 1)}>Previous</Button>
              <label>Page <Input type="number" min="1" max={pages} value={page + 1} disabled={review?.busy}
                onchange={event => goTo(Math.trunc(event.currentTarget.valueAsNumber || 1) - 1)} /> of {pages}</label>
              <Button variant="ghost" size="sm" disabled={page >= pages - 1 || review?.busy} onclick={() => goTo(page + 1)}>Next</Button>
            </div>
          {/if}
          {#if plot.mixed && !plot.problem}<p>Area cells show the raw value, then the stack base → total.</p>{/if}
          {#if ondrill}<p>Select a value to go to its source cell.</p>{/if}
          <div class="scroll" data-selectable>
            <table aria-label={(title || 'Chart source data') + (data.sheetName ? ' · ' + data.sheetName : '')}>
              <thead><tr><th scope="col">{data.rowSeries ? 'Column' : 'Row'}</th>{#if !plot.xy}<th scope="col">Label</th>{/if}
                {#each data.series as series, s (series.column)}
                  <th scope="col">{data.rowSeries ? 'Row ' : ''}{series.column} · <bdi>{series.name}</bdi>{plot.mixed ? (plot.layers[s].secondary ? ' · right' : ' · left') : ''}</th>
                {/each}
                {#if plot.xy}<th scope="col">Excluded observations</th>{/if}
              </tr></thead>
              <tbody>
                {#each (review ? review.rows.map(r => r.label) : data.labels.slice(start, start + pageSize)) as label, i (i)}
                  {@const row = start + i}
                  <tr><th scope="row">{observationID(data, row)}</th>{#if !plot.xy}<td><bdi>{label}</bdi></td>{/if}
                    {#each data.series as series, s (series.column)}
                      {@const reason = series.gaps[row]}
                      {@const shares = plot.layers[s].shares}
                      {@const ref = chartCellRef(data, series.column, row)}
                      {@const text = reason ? reasons[reason] : numberText(review?.rows[i].values.get(series.column) ?? series.values[row]!)}
                      <td class:gap={reason} title={ref}>
                        {#if ondrill}
                          <Button variant="plain" class="cell-link" aria-label={text + ' · Go to ' + ref} onclick={() => ondrill?.(ref)}>{text}</Button>
                        {:else}
                          {text}
                        {/if}
                        {#if !reason && plot.mixed && plot.layers[s].base && !plot.problem}
                          <span class="band" dir="ltr">{bandLabel(plot.layers[s], row)}</span>
                        {/if}
                        {#if !reason && shares && !plot.problem}<span class="share"> ({numberText(shares[row])}%)</span>{/if}
                      </td>
                    {/each}
                    {#if plot.xy}
                      <td>{plot.xy.layers.flatMap(layer => layer.gaps[row] ? ['Y ' + layer.y.column + ' · ' + layer.gaps[row]] : []).join(', ') || '—'}</td>
                    {/if}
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
  text { fill: var(--muted); font-size: var(--fs-11); font-family: var(--ui-font); }
  .axis-titles { display: flex; justify-content: space-between; gap: 12px; font-weight: 600; }
  .axis-titles span + span { text-align: end; }
  .key { display: flex; flex-wrap: wrap; gap: 4px 12px; margin: 0; padding: 0; list-style: none; max-block-size: 7rem; overflow: auto; }
  @media screen { .key.mixed { max-block-size: 14rem; } }
  .key li { display: inline-flex; align-items: center; gap: 5px; }
  .key span { flex: none; inline-size: 10px; block-size: 10px; border-radius: var(--r-mark); }
  .map-status { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .map-status p { margin: 0; flex: 1 1 auto; min-inline-size: 0; }
  p { margin: 0; color: var(--muted); line-height: 1.5; }
  .review { color: var(--warning); }
  summary { cursor: pointer; color: var(--accent); }
  summary:focus-visible, .chart :global(button:focus-visible) { text-decoration: underline; }
  .scroll { max-block-size: 15rem; overflow: auto; margin-block-start: 6px; }
  table { border-spacing: 0; inline-size: 100%; text-align: start; font-variant-numeric: tabular-nums; }
  th, td { text-align: start; padding: 5px; border-block-end: 1px solid var(--line); }
  th { position: sticky; background: var(--surface); white-space: nowrap; }
  thead th { inset-block-start: 0; z-index: var(--z-sticky); }
  tbody th { inset-inline-start: 0; }
  td { min-inline-size: 5rem; }
  .band { display: block; white-space: nowrap; color: var(--muted); }
  .share { white-space: nowrap; color: var(--muted); }
  .chart :global(.cell-link) { padding: 0; min-block-size: 0; background: transparent; color: inherit; border: 0; box-shadow: none; font: inherit; text-align: inherit; text-decoration: underline; text-decoration-color: var(--line); text-underline-offset: 3px; }
  .chart :global(.cell-link:focus) { background-color: var(--selection); color: var(--accent); text-decoration-color: currentColor; }
  .chart :global(.cell-link:hover), .chart :global(.cell-link:focus-visible) { color: var(--accent); text-decoration-color: currentColor; }
  .gap { color: var(--muted); font-style: italic; }
  .pager { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
  .pager label { display: flex; align-items: center; gap: 4px; }
  .pager :global(input) { inline-size: 5em; padding: 2px; }
  @media print {
    details { display: none; }
    .key { max-block-size: none; overflow: visible; }
    .chart {
      color-scheme: light;
      --ink: var(--shade);
      --paper: var(--control-white);
      --muted: color-mix(in srgb, var(--ink) 80%, var(--paper));
      --line: color-mix(in srgb, var(--ink) 20%, var(--paper));
      background: var(--paper);
      color: var(--ink);
      print-color-adjust: exact;
    }
  }
</style>
