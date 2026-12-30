<script lang="ts">
  import { Button } from '../ui'
  import {
    MAP_DIVERGING,
    MAX_MAP_ZOOM,
    arcArrowPoints,
    arcSegmentPaths,
    arcSelfLoopPath,
    arcStrokeWidth,
    classifyRegionMark,
    mapAttributionText,
    mapContinuousColor,
    mapDisplayLabel,
    mapDivergingColor,
    mapFitTransform,
    mapNumber,
    mapRamp,
    markLabelPosition,
    markerClusterRadius,
    regionLinePaths,
    regionPolygonPath,
    shortenMapLabel,
    tinyLocatorGeometry,
    type MapArc,
    type MapDiagnostic,
    type MapMarkerCluster,
    type MapRegionMark,
    type MapScene,
    type RegionStatus,
  } from './chartMap'

  export interface MapCameraPatch {
    zoom?: number
    centerLon?: number
    centerLat?: number
  }

  let {
    scene,
    palette,
    theme = '',
    label,
    hasValueOrCatBinding = true,
    loading = false,
    progress = null,
    ondrill,
    oncamera,
    onresetcamera,
  }: {
    scene: MapScene
    palette: readonly string[]
    theme?: string
    label: string
    hasValueOrCatBinding?: boolean
    loading?: boolean
    progress?: { loaded: number; total: number } | null
    ondrill?: (ref: string) => void
    oncamera?: (patch: MapCameraPatch) => void
    onresetcamera?: () => void
  } = $props()

  const uid = $props.id()
  const frameX = 12
  const frameY = 12
  const frameW = 720
  const frameH = 420
  const svgW = 744
  const svgH = 444

  type Selection =
    | { kind: 'mark'; key: string }
    | { kind: 'cluster'; id: string }
    | { kind: 'arc'; id: string }
    | null

  let selected = $state<Selection>(null)
  let tablePage = $state(0)
  const rowsPerPage = 25

  // Local client-side pan/zoom fallback for read-only saved sheet cards (when oncamera is not provided).
  let localZoom = $state(1)
  let localPanX = $state(0)
  let localPanY = $state(0)

  const summary = $derived(scene.summary)
  const asBasemap = $derived(scene.kind !== 'geomap')
  const diagnostics = $derived<MapDiagnostic[]>(
    scene.diagnostics.length > 0 ? scene.diagnostics : (summary.diagnostics ?? []),
  )

  const catIndex = $derived.by(() => {
    const map = new Map<string, number>()
    for (const [i, cat] of (summary.categories ?? []).entries()) map.set(cat, i)
    return map
  })

  const lo = $derived(summary.valueMin ?? 0)
  const hi = $derived(summary.valueMax ?? 0)
  const hasNumericScale = $derived(summary.valueMin != null && summary.valueMax != null)

  const fit = $derived(mapFitTransform(summary.width || 720, summary.height || 420, frameX, frameY, frameW, frameH))

  const viewBox = $derived.by(() => {
    if (oncamera || localZoom <= 1) return `0 0 ${svgW} ${svgH}`
    const vw = svgW / localZoom
    const vh = svgH / localZoom
    const cx = svgW / 2 + localPanX
    const cy = svgH / 2 + localPanY
    const x = Math.max(0, Math.min(svgW - vw, cx - vw / 2))
    const y = Math.max(0, Math.min(svgH - vh, cy - vh / 2))
    return `${x.toFixed(2)} ${y.toFixed(2)} ${vw.toFixed(2)} ${vh.toFixed(2)}`
  })

  function markKey(mk: MapRegionMark, idx: number): string {
    return `${mk.feature}:${mk.part}:${idx}`
  }

  interface RenderedMark {
    key: string
    mark: MapRegionMark
    display: string
    status: RegionStatus
    fill: string
    hatched: boolean
    stroke: string
    strokeWidth: number
    dashed: boolean
    statusNote: string
    caption: string
    polyPath: string
    linePaths: string[]
    point: { cx: number; cy: number } | null
    tinyLocator: { cx: number; cy: number; ringRadius: number; dotRadius: number } | null
    labelPos: { x: number; y: number } | null
  }

  const renderedMarks = $derived.by((): RenderedMark[] => {
    const labeled = new Set<number>()
    const placedBoxes: { x0: number; y0: number; x1: number; y1: number }[] = []
    let labelBudget = asBasemap ? 0 : 28

    // Prioritize non-tiny and matched regions when placing labels so tiny clusters
    // never crowd out primary island/region labels.
    const labelAllowed = new Set<number>()
    if (!asBasemap) {
      const order = scene.marks.map((mk, idx) => ({ mk, idx })).sort((a, b) => {
        const aScore = (a.mk.tiny ? 2 : 0) + (a.mk.row < 0 ? 1 : 0)
        const bScore = (b.mk.tiny ? 2 : 0) + (b.mk.row < 0 ? 1 : 0)
        return aScore - bScore || a.idx - b.idx
      })
      for (const { mk, idx } of order) {
        if (labelBudget <= 0 || labeled.has(mk.feature)) continue
        const pos = markLabelPosition(mk, fit.tx, fit.ty)
        if (
          !pos ||
          pos.x < frameX + 24 ||
          pos.x > frameX + frameW - 24 ||
          pos.y < frameY + 16 ||
          pos.y > frameY + frameH - 10
        ) continue
        const text = shortenMapLabel(mapDisplayLabel(mk), 18)
        const halfW = Math.max(24, text.length * 3.4 + 6)
        const box = { x0: pos.x - halfW, y0: pos.y - 12, x1: pos.x + halfW, y1: pos.y + 4 }
        const collides = placedBoxes.some(
          b => !(box.x1 < b.x0 || box.x0 > b.x1 || box.y1 < b.y0 || box.y0 > b.y1),
        )
        if (collides) continue
        placedBoxes.push(box)
        labeled.add(mk.feature)
        labelAllowed.add(idx)
        labelBudget--
      }
    }

    return scene.marks.map((mk, idx) => {
      const display = mapDisplayLabel(mk)
      const status = classifyRegionMark(mk, summary, asBasemap, hasValueOrCatBinding)
      let fill = 'var(--map-nodata)'
      let hatched = false
      let stroke = 'var(--map-stroke)'
      let strokeWidth = 0.95
      let dashed = false
      let statusNote = 'no data'

      if (status === 'basemap') {
        fill = 'var(--map-basemap)'
        stroke = 'var(--map-basemap-stroke)'
        strokeWidth = 0.85
        statusNote = 'basemap'
      } else if (status === 'unmatched') {
        fill = 'var(--map-nodata)'
        hatched = true
        stroke = 'var(--map-nodata-stroke)'
        dashed = true
        statusNote = 'unmatched'
      } else if (status === 'missing') {
        fill = 'var(--map-nodata)'
        hatched = true
        stroke = 'var(--map-nodata-stroke)'
        dashed = true
        statusNote = 'missing'
      } else if (status === 'category') {
        const ci = catIndex.get(mk.category ?? '') ?? 0
        fill = palette[ci % palette.length]
        stroke = 'var(--map-data-stroke)'
        strokeWidth = 1.05
        statusNote = mk.category || 'category'
      } else if (status === 'zero' || status === 'value') {
        const val = mk.value ?? 0
        fill = summary.scaleMode === 'diverging'
          ? mapDivergingColor(val, lo, hi)
          : mapContinuousColor(theme, val, lo, hi)
        stroke = 'var(--map-data-stroke)'
        strokeWidth = status === 'zero' ? 1.25 : 1.05
        statusNote = status === 'zero' ? '0 (zero)' : mapNumber(val)
      } else {
        fill = 'var(--map-matched)'
        stroke = 'var(--map-data-stroke)'
        statusNote = 'matched'
      }

      const captionParts = [
        mk.ref ? mk.ref : '',
        `${display} (${mk.id})`,
        statusNote,
        mk.tiny ? 'tiny polygon (<1px)' : '',
      ].filter(Boolean)
      const caption = captionParts.join(' · ')

      const polyPath = mk.kind === 'Polygon' ? regionPolygonPath(mk.paths, fit.tx, fit.ty) : ''
      const linePaths = mk.kind === 'LineString' ? regionLinePaths(mk.paths, fit.tx, fit.ty) : []
      const point =
        mk.kind === 'Point' && mk.paths?.[0]?.[0]
          ? { cx: fit.tx(mk.paths[0][0].x), cy: fit.ty(mk.paths[0][0].y) }
          : null
      const tinyLocator = mk.kind === 'Polygon' && !asBasemap ? tinyLocatorGeometry(mk, fit.tx, fit.ty) : null
      const labelPos = labelAllowed.has(idx) ? markLabelPosition(mk, fit.tx, fit.ty) : null

      return {
        key: markKey(mk, idx),
        mark: mk,
        display,
        status,
        fill,
        hatched,
        stroke,
        strokeWidth,
        dashed,
        statusNote,
        caption,
        polyPath,
        linePaths,
        point,
        tinyLocator,
        labelPos,
      }
    })
  })

  const maxClusterSize = $derived.by(() => {
    let maxS = 0
    for (const cl of scene.clusters) {
      if (cl.size != null && cl.size > maxS) maxS = cl.size
    }
    return maxS
  })

  interface RenderedCluster {
    cluster: MapMarkerCluster
    cx: number
    cy: number
    r: number
    fill: string
    caption: string
  }

  const renderedClusters = $derived.by((): RenderedCluster[] => {
    return scene.clusters.map((cl, i) => {
      const cx = fit.tx(cl.x)
      const cy = fit.ty(cl.y)
      const r = markerClusterRadius(cl, maxClusterSize)
      let fill = palette[0]
      if (cl.category && cl.category !== 'mixed') {
        fill = palette[(catIndex.get(cl.category) ?? 0) % palette.length]
      } else if (cl.hasValue && cl.value != null && hasNumericScale) {
        fill = summary.scaleMode === 'diverging'
          ? mapDivergingColor(cl.value, lo, hi)
          : mapContinuousColor(theme, cl.value, lo, hi)
      } else if (cl.category === 'mixed') {
        fill = palette[i % palette.length]
      }
      const valText = cl.hasValue && cl.value != null ? mapNumber(cl.value) : 'no value'
      const caption = `${cl.label || cl.id} · count ${cl.count} · ${valText} · (${cl.lat.toFixed(3)}, ${cl.lon.toFixed(3)})`
      return { cluster: cl, cx, cy, r, fill, caption }
    })
  })

  const maxArcWeight = $derived.by(() => {
    let maxW = 0
    for (const a of scene.arcs) if (a.weight > maxW) maxW = a.weight
    return maxW
  })

  interface RenderedArc {
    arc: MapArc
    stroke: string
    strokeWidth: number
    dashed: boolean
    arrow: string
    caption: string
    selfLoop: { d: string; ax: number; ay: number } | null
    segments: string[]
    arrowPoints: string
    startDot: { cx: number; cy: number } | null
    endDot: { cx: number; cy: number } | null
  }

  const renderedArcs = $derived.by((): RenderedArc[] => {
    return scene.arcs.map((a, i) => {
      let stroke = palette[0]
      if (a.category) stroke = palette[(catIndex.get(a.category) ?? 0) % palette.length]
      else if (scene.arcs.length <= 8) stroke = palette[i % palette.length]
      const strokeWidth = arcStrokeWidth(a.weight, maxArcWeight)
      const dashed = a.weight === 0
      const arrow = a.directed ? '→' : '—'
      const caption = [
        a.label || '',
        a.ref || '',
        `${a.from || '?'} ${arrow} ${a.to || '?'}`,
        `weight ${mapNumber(a.weight)}`,
        a.selfLink ? 'self-link' : '',
        a.datelineSplit ? 'dateline split' : '',
      ].filter(Boolean).join(' · ')

      if (a.selfLink && a.anchor) {
        return {
          arc: a,
          stroke,
          strokeWidth,
          dashed,
          arrow,
          caption,
          selfLoop: arcSelfLoopPath(a.anchor, fit.tx, fit.ty),
          segments: [],
          arrowPoints: '',
          startDot: null,
          endDot: null,
        }
      }

      const segments = arcSegmentPaths(a.segments, fit.tx, fit.ty)
      const lastSeg = a.segments?.length ? a.segments[a.segments.length - 1] : null
      const firstSeg = a.segments?.length ? a.segments[0] : null
      const arrowPoints = a.directed ? arcArrowPoints(lastSeg, fit.tx, fit.ty, strokeWidth) : ''
      const startDot = firstSeg?.length ? { cx: fit.tx(firstSeg[0].x), cy: fit.ty(firstSeg[0].y) } : null
      const endDot = lastSeg?.length
        ? { cx: fit.tx(lastSeg[lastSeg.length - 1].x), cy: fit.ty(lastSeg[lastSeg.length - 1].y) }
        : null

      return {
        arc: a,
        stroke,
        strokeWidth,
        dashed,
        arrow,
        caption,
        selfLoop: null,
        segments,
        arrowPoints,
        startDot,
        endDot,
      }
    })
  })

  // Keep selection valid if scene changes
  $effect(() => {
    const sel = selected
    if (!sel) return
    if (sel.kind === 'mark') {
      if (!renderedMarks.some(m => m.key === sel.key)) selected = null
    } else if (sel.kind === 'cluster') {
      if (!scene.clusters.some(c => c.id === sel.id)) selected = null
    } else if (!scene.arcs.some(a => a.id === sel.id)) {
      selected = null
    }
  })

  const selectedMark = $derived.by(() => {
    const sel = selected
    return sel?.kind === 'mark' ? renderedMarks.find(m => m.key === sel.key) ?? null : null
  })
  const selectedCluster = $derived.by(() => {
    const sel = selected
    return sel?.kind === 'cluster' ? scene.clusters.find(c => c.id === sel.id) ?? null : null
  })
  const selectedArc = $derived.by(() => {
    const sel = selected
    return sel?.kind === 'arc' ? scene.arcs.find(a => a.id === sel.id) ?? null : null
  })

  function toggleSelection(next: Exclude<Selection, null>) {
    if (
      selected &&
      selected.kind === next.kind &&
      ((next.kind === 'mark' && selected.kind === 'mark' && selected.key === next.key) ||
        (next.kind !== 'mark' && selected.kind !== 'mark' && selected.id === next.id))
    ) {
      selected = null
    } else {
      selected = next
    }
  }

  function handleKey(event: KeyboardEvent, next: Exclude<Selection, null>) {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      toggleSelection(next)
    } else if (event.key === 'Escape' && selected) {
      event.preventDefault()
      selected = null
    }
  }

  // Camera navigation handlers
  function wrapLon(lon: number): number {
    let x = lon
    while (x > 180) x -= 360
    while (x < -180) x += 360
    return Math.round(x * 1000) / 1000
  }

  function adjustZoom(delta: number) {
    if (oncamera) {
      const nextZoom = Math.max(0, Math.min(MAX_MAP_ZOOM, Math.round(((summary.zoom ?? 0) + delta) * 10) / 10))
      oncamera({ zoom: nextZoom })
      return
    }
    const next = Math.max(1, Math.min(8, Math.round((localZoom * (delta > 0 ? 1.5 : 1 / 1.5)) * 100) / 100))
    localZoom = next
    if (next <= 1) {
      localPanX = 0
      localPanY = 0
    }
  }

  function panCamera(dx: number, dy: number) {
    if (oncamera) {
      const stepDeg = 60 / Math.pow(2, summary.zoom ?? 0)
      const nextLon = wrapLon((summary.centerLon ?? 0) + dx * stepDeg)
      const nextLat = Math.max(-85, Math.min(85, Math.round(((summary.centerLat ?? 0) + dy * stepDeg * 0.7) * 1000) / 1000))
      oncamera({ centerLon: nextLon, centerLat: nextLat })
      return
    }
    if (localZoom <= 1) localZoom = 1.5
    const panStep = svgW / (localZoom * 5)
    localPanX = Math.max(-svgW / 2, Math.min(svgW / 2, localPanX + dx * panStep))
    localPanY = Math.max(-svgH / 2, Math.min(svgH / 2, localPanY - dy * panStep))
  }

  function resetCameraView() {
    if (onresetcamera) {
      onresetcamera()
    } else if (oncamera) {
      oncamera({ zoom: 0, centerLon: 0, centerLat: 0 })
    }
    localZoom = 1
    localPanX = 0
    localPanY = 0
  }

  // Diagnostic grouping & copy
  const diagLabels: Record<string, string> = {
    'duplicate-feature': 'Duplicate feature ID',
    'duplicate-row': 'Duplicate workbook key',
    'unmatched-feature': 'Unmatched map feature',
    'unmatched-row': 'Unmatched workbook row',
    'missing-row': 'Blank workbook key',
  }

  const diagSummaryParts = $derived.by(() => {
    const parts: string[] = []
    if (summary.duplicateCount) parts.push(`${summary.duplicateCount} duplicate`)
    if (summary.unmatchedRowCount) parts.push(`${summary.unmatchedRowCount} unmatched row`)
    if (summary.unmatchedFeatureCount) parts.push(`${summary.unmatchedFeatureCount} unmatched feature`)
    if (summary.missingRowCount) parts.push(`${summary.missingRowCount} missing key`)
    return parts
  })

  // Table pagination
  const tableRowsCount = $derived(
    scene.kind === 'geomap' ? renderedMarks.length : scene.kind === 'markermap' ? scene.clusters.length : scene.arcs.length,
  )
  const tablePages = $derived(Math.max(1, Math.ceil(tableRowsCount / rowsPerPage)))
  const safeTablePage = $derived(Math.max(0, Math.min(tablePage, tablePages - 1)))
  const visibleMarks = $derived(renderedMarks.slice(safeTablePage * rowsPerPage, (safeTablePage + 1) * rowsPerPage))
  const visibleClusters = $derived(scene.clusters.slice(safeTablePage * rowsPerPage, (safeTablePage + 1) * rowsPerPage))
  const visibleArcs = $derived(scene.arcs.slice(safeTablePage * rowsPerPage, (safeTablePage + 1) * rowsPerPage))

  const rampSwatches = $derived(summary.scaleMode === 'diverging' ? MAP_DIVERGING : mapRamp(theme))
  const showClusterLabels = $derived(scene.clusters.length <= 28)
  const attributionLine = $derived(mapAttributionText(summary))
</script>

<div class="map-view" dir="ltr">
  {#if loading}
    <div class="loading-banner" role="status" aria-live="polite">
      <div class="loading-row">
        <span>
          Streaming offline map scene{#if progress && progress.total > 0}{' · '}<span dir="ltr">{progress.loaded} / {progress.total}</span>{/if}…
        </span>
        {#if progress && progress.total > 0}
          <span class="loading-pct" dir="ltr">{Math.min(100, Math.round((progress.loaded / progress.total) * 100))}%</span>
        {/if}
      </div>
      {#if progress && progress.total > 0}
        <div class="progress-track" aria-hidden="true">
          <div class="progress-fill" style:inline-size={`${Math.min(100, Math.round((progress.loaded / progress.total) * 100))}%`}></div>
        </div>
      {/if}
    </div>
  {/if}

  {#if diagnostics.length > 0}
    <div class="diag-banner" role="status">
      <div class="diag-head">
        <strong>Join diagnostics ({summary.diagnosticCount ?? diagnostics.length}):</strong>
        <span>{diagSummaryParts.join(' · ') || `${diagnostics.length} join notices`} — exact keys only; duplicates and blanks are excluded rather than guessed.</span>
      </div>
      <details class="diag-details">
        <summary>Inspect all {diagnostics.length} join {diagnostics.length === 1 ? 'diagnostic' : 'diagnostics'}</summary>
        <div class="scroll diag-scroll" data-selectable>
          <table aria-label={label + ' join diagnostics'}>
            <thead>
              <tr>
                <th scope="col">Issue</th>
                <th scope="col">Key</th>
                <th scope="col">Indices</th>
                <th scope="col">Refs</th>
              </tr>
            </thead>
            <tbody>
              {#each diagnostics as diag, di (di)}
                <tr>
                  <td><span class="diag-code">{diagLabels[diag.code] ?? diag.code}</span> <span class="mono-muted" dir="ltr">({diag.code})</span></td>
                  <td>{#if diag.id}<bdi>{diag.id}</bdi>{:else}<span class="mono-muted">—</span>{/if}</td>
                  <td dir="ltr">{diag.indices?.length ? diag.indices.slice(0, 12).join(', ') + (diag.indices.length > 12 ? ` (+${diag.indices.length - 12})` : '') : '—'}</td>
                  <td dir="ltr">
                    {#if diag.refs?.length}
                      <span class="ref-list">
                        {#each diag.refs as ref, ri (ri)}
                          {#if ondrill}
                            <Button variant="plain" class="ref-btn" aria-label={'Go to ' + ref} onclick={() => ondrill?.(ref)}>{ref}</Button>
                          {:else}
                            <span class="ref-label">{ref}</span>
                          {/if}
                        {/each}
                      </span>
                    {:else}
                      —
                    {/if}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  {/if}

  <div class="camera-bar" role="toolbar" aria-label="Map camera controls">
    <div class="cam-group">
      <Button variant="ghost" size="sm" aria-label="Zoom out" title="Zoom out" disabled={oncamera ? (summary.zoom ?? 0) <= 0 : localZoom <= 1} onclick={() => adjustZoom(-1)}>−</Button>
      <span class="cam-readout" dir="ltr">
        Zoom {(oncamera ? summary.zoom : summary.zoom + Math.log2(localZoom)).toFixed(1)}
      </span>
      <Button variant="ghost" size="sm" aria-label="Zoom in" title="Zoom in" disabled={oncamera ? (summary.zoom ?? 0) >= MAX_MAP_ZOOM : localZoom >= 8} onclick={() => adjustZoom(1)}>+</Button>
    </div>
    <div class="cam-group" aria-label="Pan controls">
      <Button variant="ghost" size="sm" aria-label="Pan west" title="Pan west" onclick={() => panCamera(-1, 0)}>←</Button>
      <Button variant="ghost" size="sm" aria-label="Pan north" title="Pan north" onclick={() => panCamera(0, 1)}>↑</Button>
      <Button variant="ghost" size="sm" aria-label="Pan south" title="Pan south" onclick={() => panCamera(0, -1)}>↓</Button>
      <Button variant="ghost" size="sm" aria-label="Pan east" title="Pan east" onclick={() => panCamera(1, 0)}>→</Button>
    </div>
    <Button variant="ghost" size="sm" title="Reset camera" onclick={resetCameraView}>Reset</Button>
    <span class="cam-meta" dir="ltr">
      {summary.projection || 'equirectangular'} · {summary.centerLon.toFixed(1)}°, {summary.centerLat.toFixed(1)}°
    </span>
  </div>

  <svg {viewBox} role="img" aria-label={label} class="map-svg">
    <desc>{label}. {attributionLine}</desc>
    <defs>
      <clipPath id="{uid}-clip">
        <rect x={frameX} y={frameY} width={frameW} height={frameH} rx="6" />
      </clipPath>
      <pattern id="{uid}-nodata" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
        <rect width="7" height="7" class="nodata-bg" />
        <line x1="0" y1="0" x2="0" y2="7" class="nodata-hatch" stroke-width="1.6" />
      </pattern>
    </defs>

    <rect x={frameX} y={frameY} width={frameW} height={frameH} rx="6" class="ocean-frame" />

    <g clip-path="url(#{uid}-clip)">
      {#each [1, 2, 3, 4, 5] as i (i)}
        <line
          x1={frameX + (frameW * i) / 6}
          y1={frameY}
          x2={frameX + (frameW * i) / 6}
          y2={frameY + frameH}
          class="graticule"
        />
      {/each}
      {#each [1, 2, 3] as i (i)}
        <line
          x1={frameX}
          y1={frameY + (frameH * i) / 4}
          x2={frameX + frameW}
          y2={frameY + (frameH * i) / 4}
          class="graticule"
        />
      {/each}

      <!-- Region polygons / basemap -->
      <g>
        {#each renderedMarks as item (item.key)}
          {@const isSel = selected?.kind === 'mark' && selected.key === item.key}
          {#if asBasemap}
            {#if item.polyPath}
              <path
                d={item.polyPath}
                fill={item.fill}
                fill-rule="evenodd"
                stroke={item.stroke}
                stroke-width={item.strokeWidth}
                pointer-events="none"
              />
            {/if}
          {:else}
            <g
              class="map-mark"
              class:selected={isSel}
              role="button"
              tabindex="0"
              aria-label={item.caption}
              onclick={() => toggleSelection({ kind: 'mark', key: item.key })}
              onkeydown={e => handleKey(e, { kind: 'mark', key: item.key })}
            >
              <title>{item.caption}</title>
              {#if item.polyPath}
                <path
                  d={item.polyPath}
                  fill={item.hatched ? `url(#${uid}-nodata)` : item.fill}
                  fill-rule="evenodd"
                  stroke={isSel ? 'var(--accent)' : item.stroke}
                  stroke-width={isSel ? 2.2 : item.strokeWidth}
                  stroke-dasharray={item.dashed && !isSel ? '3 2' : undefined}
                />
              {/if}
              {#if item.tinyLocator}
                <circle
                  cx={item.tinyLocator.cx}
                  cy={item.tinyLocator.cy}
                  r={item.tinyLocator.ringRadius + 3}
                  fill="transparent"
                />
                <circle
                  cx={item.tinyLocator.cx}
                  cy={item.tinyLocator.cy}
                  r={isSel ? item.tinyLocator.ringRadius + 1.5 : item.tinyLocator.ringRadius}
                  fill="none"
                  stroke={isSel ? 'var(--accent)' : 'var(--map-locator)'}
                  stroke-width={isSel ? 2 : 1.4}
                  stroke-dasharray="2.5 2"
                />
                <circle
                  cx={item.tinyLocator.cx}
                  cy={item.tinyLocator.cy}
                  r={item.tinyLocator.dotRadius}
                  fill={item.hatched ? 'var(--map-nodata-stroke)' : item.fill}
                  stroke="var(--map-data-stroke)"
                  stroke-width="0.95"
                />
              {/if}
              {#each item.linePaths as lp, li (li)}
                <path d={lp} fill="none" stroke="transparent" stroke-width="8" />
                <path
                  d={lp}
                  fill="none"
                  stroke={isSel ? 'var(--accent)' : item.stroke}
                  stroke-width={isSel ? 2.5 : 1.8}
                  stroke-dasharray={item.dashed ? '3 2' : undefined}
                />
              {/each}
              {#if item.point}
                <circle
                  cx={item.point.cx}
                  cy={item.point.cy}
                  r={isSel ? 5.5 : 4}
                  fill={item.fill}
                  stroke={isSel ? 'var(--accent)' : item.stroke}
                  stroke-width={isSel ? 2 : 1.1}
                />
              {/if}
              {#if item.labelPos}
                <text
                  x={item.labelPos.x}
                  y={item.labelPos.y}
                  text-anchor="middle"
                  class="region-label"
                  unicode-bidi="plaintext"
                >
                  <tspan unicode-bidi="isolate">{shortenMapLabel(item.display, 18)}</tspan>
                </text>
              {/if}
            </g>
          {/if}
        {/each}
      </g>

      <!-- Arcs -->
      {#if scene.kind === 'arcmap'}
        <g fill="none">
          {#each renderedArcs as item (item.arc.id)}
            {@const isSel = selected?.kind === 'arc' && selected.id === item.arc.id}
            {@const color = isSel ? 'var(--accent)' : item.stroke}
            <g
              class="map-mark"
              class:selected={isSel}
              role="button"
              tabindex="0"
              aria-label={item.caption}
              onclick={() => toggleSelection({ kind: 'arc', id: item.arc.id })}
              onkeydown={e => handleKey(e, { kind: 'arc', id: item.arc.id })}
            >
              <title>{item.caption}</title>
              {#if item.selfLoop}
                <path d={item.selfLoop.d} stroke="transparent" stroke-width="10" />
                <path
                  d={item.selfLoop.d}
                  stroke={color}
                  stroke-width={isSel ? item.strokeWidth + 1.1 : item.strokeWidth}
                  stroke-opacity={isSel ? 1 : 0.88}
                  stroke-dasharray={item.dashed ? '4 3' : undefined}
                />
                <circle cx={item.selfLoop.ax} cy={item.selfLoop.ay} r="3.4" fill={color} stroke="var(--paper)" stroke-width="1.2" />
              {:else}
                {#each item.segments as d, si (si)}
                  <path {d} stroke="transparent" stroke-width="10" />
                  <path
                    {d}
                    stroke={color}
                    stroke-width={isSel ? item.strokeWidth + 1.1 : item.strokeWidth}
                    stroke-opacity={isSel ? 1 : 0.84}
                    stroke-linecap="round"
                    stroke-dasharray={item.dashed ? '4 3' : undefined}
                  />
                {/each}
                {#if item.arrowPoints}
                  <polygon points={item.arrowPoints} fill={color} fill-opacity={isSel ? 1 : 0.92} />
                {/if}
                {#if item.startDot}
                  <circle cx={item.startDot.cx} cy={item.startDot.cy} r="3" fill="var(--paper)" stroke={color} stroke-width="1.5" />
                {/if}
                {#if item.endDot}
                  <circle cx={item.endDot.cx} cy={item.endDot.cy} r="3.4" fill={color} stroke="var(--paper)" stroke-width="1" />
                {/if}
              {/if}
            </g>
          {/each}
        </g>
      {/if}

      <!-- Marker clusters -->
      {#if scene.kind === 'markermap'}
        <g>
          {#each renderedClusters as item (item.cluster.id)}
            {@const isSel = selected?.kind === 'cluster' && selected.id === item.cluster.id}
            <g
              class="map-mark"
              class:selected={isSel}
              role="button"
              tabindex="0"
              aria-label={item.caption}
              onclick={() => toggleSelection({ kind: 'cluster', id: item.cluster.id })}
              onkeydown={e => handleKey(e, { kind: 'cluster', id: item.cluster.id })}
            >
              <title>{item.caption}</title>
              {#if isSel}
                <circle cx={item.cx} cy={item.cy} r={item.r + 5.5} fill="none" stroke="var(--accent)" stroke-width="2" />
              {/if}
              {#if item.cluster.count > 1}
                <circle cx={item.cx} cy={item.cy} r={item.r + 4} fill={item.fill} fill-opacity="0.22" />
                <circle cx={item.cx} cy={item.cy} r={item.r} fill={item.fill} stroke="var(--paper)" stroke-width="1.6" />
                <text x={item.cx} y={item.cy + 3.8} text-anchor="middle" class="cluster-count">{item.cluster.count}</text>
              {:else}
                <circle cx={item.cx} cy={item.cy} r={item.r} fill={item.fill} stroke="var(--paper)" stroke-width="1.4" />
              {/if}
              {#if showClusterLabels || isSel}
                <text
                  x={item.cx}
                  y={item.cy + item.r + 12}
                  text-anchor="middle"
                  class="region-label"
                  unicode-bidi="plaintext"
                >
                  <tspan unicode-bidi="isolate">{shortenMapLabel(item.cluster.label || item.cluster.id, 16)}</tspan>
                </text>
              {/if}
            </g>
          {/each}
        </g>
      {/if}
    </g>
  </svg>

  <!-- Scale legend strip -->
  <div class="legend-strip" aria-label="Map legend">
    {#if summary.scaleMode === 'categorical' && summary.categories?.length}
      <div class="legend-cats">
        {#each summary.categories.slice(0, 8) as cat, i (cat)}
          <span class="legend-item">
            <span class="swatch" style:background={palette[i % palette.length]}></span>
            <bdi>{cat}</bdi>
          </span>
        {/each}
      </div>
    {:else if hasNumericScale}
      <div class="legend-ramp">
        <span dir="ltr">{mapNumber(lo)}</span>
        <span class="ramp-bar" aria-hidden="true">
          {#each rampSwatches as hex (hex)}
            <span style:background={hex}></span>
          {/each}
        </span>
        <span dir="ltr">{mapNumber(hi)}</span>
      </div>
    {/if}

    <div class="legend-keys">
      {#if scene.kind === 'geomap'}
        {#if (summary.zeroValueCount ?? 0) > 0}
          <span class="legend-item">
            <span
              class="swatch solid-zero"
              style:background={summary.scaleMode === 'diverging' ? mapDivergingColor(0, lo, hi) : mapContinuousColor(theme, 0, lo, hi)}
            ></span>
            <span>Zero (0)</span>
          </span>
        {/if}
        <span class="legend-item">
          <span class="swatch missing-swatch"></span>
          <span>Missing / unmatched</span>
        </span>
        {#if (summary.tinyPolygonCount ?? 0) > 0}
          <span class="legend-item">
            <span class="tiny-swatch" aria-hidden="true"></span>
            <span>Tiny (&lt;1px) locator ({summary.tinyPolygonCount})</span>
          </span>
        {/if}
      {:else if scene.kind === 'markermap'}
        <span class="legend-meta" dir="ltr">{summary.markerCount ?? 0} markers · {summary.markerClusterCount ?? 0} clusters</span>
      {:else if scene.kind === 'arcmap'}
        <span class="legend-meta" dir="ltr">
          {summary.arcCount ?? 0} arcs{#if summary.datelineSplitCount}{' · '}{summary.datelineSplitCount} dateline-split{/if}{#if summary.selfLinkCount}{' · '}{summary.selfLinkCount} self-link{/if}
        </span>
      {/if}
    </div>
  </div>

  <!-- Interactive selection / cluster expansion bar -->
  <div class="status-bar" role="status" aria-live="polite" data-selectable>
    {#if selectedMark}
      <div class="status-main">
        <strong class="status-title"><bdi>{selectedMark.display}</bdi></strong>
        <span class="status-meta">ID <b dir="ltr">{selectedMark.mark.id}</b></span>
        {#if selectedMark.status === 'zero'}
          <span class="badge zero">Value <b dir="ltr">0</b> (true zero)</span>
        {:else if selectedMark.status === 'value' && selectedMark.mark.value != null}
          <span class="status-metric">Value <b dir="ltr">{mapNumber(selectedMark.mark.value)}</b></span>
        {:else if selectedMark.status === 'category' && selectedMark.mark.category}
          <span class="status-metric">Category <b><bdi>{selectedMark.mark.category}</bdi></b></span>
        {:else if selectedMark.status === 'missing'}
          <span class="badge missing">Missing value</span>
        {:else if selectedMark.status === 'unmatched'}
          <span class="badge missing">Unmatched feature</span>
        {/if}
        {#if selectedMark.mark.tiny}
          <span class="badge tiny">Tiny (&lt;1px) locator</span>
        {/if}
      </div>
      <div class="status-actions">
        {#if selectedMark.mark.ref}
          {#if ondrill}
            <Button variant="plain" class="ref-btn" aria-label={'Go to ' + selectedMark.mark.ref} onclick={() => ondrill?.(selectedMark.mark.ref!)}>
              Ref {selectedMark.mark.ref}
            </Button>
          {:else}
            <span class="ref-label" dir="ltr">{selectedMark.mark.ref}</span>
          {/if}
        {/if}
        <Button variant="ghost" size="sm" onclick={() => { selected = null }}>Clear</Button>
      </div>
    {:else if selectedCluster}
      <div class="cluster-detail">
        <div class="status-row">
          <div class="status-main">
            <strong class="status-title"><bdi>{selectedCluster.label || selectedCluster.id}</bdi></strong>
            <span class="status-metric">Count <b dir="ltr">{selectedCluster.count}</b></span>
            {#if selectedCluster.hasValue && selectedCluster.value != null}
              <span class="status-metric">Value <b dir="ltr">{mapNumber(selectedCluster.value)}</b></span>
            {/if}
            {#if selectedCluster.category}
              <span class="status-metric">Category <b><bdi>{selectedCluster.category}</bdi></b></span>
            {/if}
            <span class="status-meta" dir="ltr">({selectedCluster.lat.toFixed(4)}°, {selectedCluster.lon.toFixed(4)}°)</span>
          </div>
          <div class="status-actions">
            <Button variant="ghost" size="sm" onclick={() => { selected = null }}>Clear</Button>
          </div>
        </div>
        {#if selectedCluster.refs?.length}
          <div class="cluster-members" aria-label="Cluster members">
            <span class="members-label">{selectedCluster.count > 1 ? `Cluster members (${selectedCluster.refs.length} of ${selectedCluster.count}):` : 'Source cell:'}</span>
            <span class="ref-list">
              {#each selectedCluster.refs as ref, ri (ri)}
                {#if ondrill}
                  <Button variant="plain" class="ref-btn" aria-label={'Go to ' + ref} onclick={() => ondrill?.(ref)}>{ref}</Button>
                {:else}
                  <span class="ref-label" dir="ltr">{ref}</span>
                {/if}
              {/each}
            </span>
          </div>
        {/if}
      </div>
    {:else if selectedArc}
      <div class="status-main">
        <strong class="status-title">
          <bdi>{selectedArc.from || '?'}</bdi>
          <span aria-hidden="true"> {selectedArc.directed ? '→' : '—'} </span>
          <bdi>{selectedArc.to || '?'}</bdi>
        </strong>
        {#if selectedArc.label}
          <span class="status-meta"><bdi>{selectedArc.label}</bdi></span>
        {/if}
        <span class="status-metric">Weight <b dir="ltr">{mapNumber(selectedArc.weight)}</b></span>
        {#if selectedArc.datelineSplit}
          <span class="badge info">Dateline split (±180°)</span>
        {/if}
        {#if selectedArc.selfLink}
          <span class="badge info">Self-link loop</span>
        {/if}
      </div>
      <div class="status-actions">
        {#if selectedArc.ref}
          {#if ondrill}
            <Button variant="plain" class="ref-btn" aria-label={'Go to ' + selectedArc.ref} onclick={() => ondrill?.(selectedArc.ref!)}>
              Ref {selectedArc.ref}
            </Button>
          {:else}
            <span class="ref-label" dir="ltr">{selectedArc.ref}</span>
          {/if}
        {/if}
        <Button variant="ghost" size="sm" onclick={() => { selected = null }}>Clear</Button>
      </div>
    {:else}
      <span class="status-caption">
        {#if scene.kind === 'geomap'}
          Select a region or tiny-island locator to inspect values and source cell.
        {:else if scene.kind === 'markermap'}
          Select a marker or cluster to expand member cells.
        {:else}
          Select an arc or self-link to inspect endpoints, weight and source cell.
        {/if}
      </span>
    {/if}
  </div>

  <!-- Mandatory visible attribution & dataset version footer -->
  <footer class="attribution-footer" data-selectable>
    <span><strong>Attribution:</strong> <bdi>{summary.attribution || summary.source || 'Offline map dataset'}</bdi></span>
    <span dir="ltr">Dataset v{summary.datasetVersion || '1'}</span>
    {#if summary.assetHash}
      <span class="hash" dir="ltr" title={summary.assetHash}>SHA-256 {summary.assetHash.slice(0, 12)}…</span>
    {/if}
  </footer>

  <!-- Keyboard-accessible map data table -->
  <details class="data-table">
    <summary>
      {#if scene.kind === 'geomap'}
        Regions ({renderedMarks.length})
      {:else if scene.kind === 'markermap'}
        Markers &amp; clusters ({scene.clusters.length})
      {:else}
        Arcs ({scene.arcs.length})
      {/if}
    </summary>
    {#if tablePages > 1}
      <div class="table-controls">
        <div class="pager">
          <Button variant="ghost" size="sm" disabled={safeTablePage === 0} onclick={() => { tablePage = safeTablePage - 1 }}>Previous</Button>
          <span dir="ltr">{safeTablePage + 1} / {tablePages}</span>
          <Button variant="ghost" size="sm" disabled={safeTablePage >= tablePages - 1} onclick={() => { tablePage = safeTablePage + 1 }}>Next</Button>
        </div>
      </div>
    {/if}
    <div class="scroll" data-selectable>
      {#if scene.kind === 'geomap'}
        <table aria-label={label + ' regions'}>
          <thead>
            <tr>
              <th scope="col">Region</th>
              <th scope="col">ID</th>
              <th scope="col">Value / Status</th>
              <th scope="col">Geometry</th>
              <th scope="col">Ref</th>
            </tr>
          </thead>
          <tbody>
            {#each visibleMarks as item (item.key)}
              <tr class:active-row={selected?.kind === 'mark' && selected.key === item.key}>
                <td>
                  <Button variant="plain" class="row-select" onclick={() => toggleSelection({ kind: 'mark', key: item.key })}>
                    <bdi>{item.display}</bdi>
                  </Button>
                </td>
                <td dir="ltr">{item.mark.id}</td>
                <td>
                  {#if item.status === 'zero'}
                    <span dir="ltr">0</span> (zero)
                  {:else if item.status === 'value' && item.mark.value != null}
                    <span dir="ltr">{mapNumber(item.mark.value)}</span>
                  {:else if item.status === 'category'}
                    <bdi>{item.mark.category}</bdi>
                  {:else}
                    <span class="muted">{item.statusNote}</span>
                  {/if}
                </td>
                <td>{item.mark.tiny ? 'Tiny (<1px)' : item.mark.kind}</td>
                <td dir="ltr">
                  {#if item.mark.ref}
                    {#if ondrill}
                      <Button variant="plain" class="ref-btn" aria-label={'Go to ' + item.mark.ref} onclick={() => ondrill?.(item.mark.ref!)}>{item.mark.ref}</Button>
                    {:else}
                      {item.mark.ref}
                    {/if}
                  {:else}
                    —
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {:else if scene.kind === 'markermap'}
        <table aria-label={label + ' markers'}>
          <thead>
            <tr>
              <th scope="col">Label</th>
              <th scope="col">Count</th>
              <th scope="col">Value</th>
              <th scope="col">Coordinates</th>
              <th scope="col">Refs</th>
            </tr>
          </thead>
          <tbody>
            {#each visibleClusters as cl (cl.id)}
              <tr class:active-row={selected?.kind === 'cluster' && selected.id === cl.id}>
                <td>
                  <Button variant="plain" class="row-select" onclick={() => toggleSelection({ kind: 'cluster', id: cl.id })}>
                    <bdi>{cl.label || cl.id}</bdi>
                  </Button>
                </td>
                <td dir="ltr">{cl.count}</td>
                <td dir="ltr">{cl.hasValue && cl.value != null ? mapNumber(cl.value) : '—'}</td>
                <td dir="ltr">{cl.lat.toFixed(3)}°, {cl.lon.toFixed(3)}°</td>
                <td dir="ltr">
                  {#if cl.refs?.length}
                    <span class="ref-list">
                      {#each cl.refs.slice(0, 6) as ref, ri (ri)}
                        {#if ondrill}
                          <Button variant="plain" class="ref-btn" aria-label={'Go to ' + ref} onclick={() => ondrill?.(ref)}>{ref}</Button>
                        {:else}
                          {ref}
                        {/if}
                      {/each}
                      {#if cl.refs.length > 6}<span class="muted">+{cl.refs.length - 6}</span>{/if}
                    </span>
                  {:else}
                    —
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {:else}
        <table aria-label={label + ' arcs'}>
          <thead>
            <tr>
              <th scope="col">Origin</th>
              <th scope="col">Destination</th>
              <th scope="col">Weight</th>
              <th scope="col">Flags</th>
              <th scope="col">Ref</th>
            </tr>
          </thead>
          <tbody>
            {#each visibleArcs as a (a.id)}
              <tr class:active-row={selected?.kind === 'arc' && selected.id === a.id}>
                <td>
                  <Button variant="plain" class="row-select" onclick={() => toggleSelection({ kind: 'arc', id: a.id })}>
                    <bdi>{a.from || '?'}</bdi>
                  </Button>
                </td>
                <td><bdi>{a.to || '?'}</bdi></td>
                <td dir="ltr">{mapNumber(a.weight)}</td>
                <td>
                  {[a.datelineSplit ? 'Dateline split' : '', a.selfLink ? 'Self-link' : '', a.directed ? 'Directed' : ''].filter(Boolean).join(', ') || '—'}
                </td>
                <td dir="ltr">
                  {#if a.ref}
                    {#if ondrill}
                      <Button variant="plain" class="ref-btn" aria-label={'Go to ' + a.ref} onclick={() => ondrill?.(a.ref!)}>{a.ref}</Button>
                    {:else}
                      {a.ref}
                    {/if}
                  {:else}
                    —
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
    </div>
  </details>
</div>

<style>
  .map-view {
    /* ui-ignore color -- Water fill separates land from the map background */
    --map-ocean: light-dark(#eef4fa, #18212b);
    /* ui-ignore color -- Water outline preserves the map boundary */
    --map-ocean-stroke: light-dark(#cbd6e2, #324152);
    /* ui-ignore color -- Graticule contrast against water */
    --map-grid: light-dark(#dce6f0, #253344);
    /* ui-ignore color -- Unmatched basemap land fill */
    --map-basemap: light-dark(#e7edf4, #28323e);
    /* ui-ignore color -- Basemap boundaries remain distinct from data strokes */
    --map-basemap-stroke: light-dark(#bcc8d6, #3e4d5e);
    /* ui-ignore color -- Regions lacking observations use a neutral fill */
    --map-nodata: light-dark(#e6ecf2, #2b323b);
    /* ui-ignore color -- Hatching distinguishes missing data from low values */
    --map-nodata-hatch: light-dark(#c5d0dc, #46515e);
    /* ui-ignore color -- Outline for missing observations */
    --map-nodata-stroke: light-dark(#8b99a8, #6c7a89);
    /* ui-ignore color -- Region boundaries contrast with the choropleth scale */
    --map-data-stroke: light-dark(#334155, #0f172a);
    /* ui-ignore color -- Matched regions need a separate categorical fill */
    --map-matched: light-dark(#cde2f5, #2b4c70);
    /* ui-ignore color -- Locator marks must contrast with the map palette */
    --map-locator: light-dark(#c2410c, #fb923c);
    /* ui-ignore color -- Geographic outlines separate adjacent features */
    --map-stroke: light-dark(#8d9ead, #5d6e80);

    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
    min-inline-size: 0;
  }

  .loading-banner {
    display: grid; gap: 5px; padding: 7px 10px;
    border-radius: var(--r-control); background: var(--surface); color: var(--muted);
  }
  .loading-row { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
  .loading-pct { font-weight: 600; color: var(--ink); }
  .progress-track { block-size: 4px; border-radius: var(--r-mark); background: var(--line); overflow: hidden; }
  .progress-fill { block-size: 100%; background: var(--accent-solid); transition: inline-size 120ms ease; }

  .diag-banner {
    display: grid; gap: 6px; padding: 8px 10px;
    border-radius: var(--r-control); border: 1px solid var(--warning);
    background: var(--warning-tint); color: var(--ink);
  }
  .diag-head { line-height: 1.45; }
  .diag-head strong { color: var(--warning); }
  .diag-details summary { cursor: pointer; font-weight: 600; color: var(--accent); }
  .diag-details summary:focus-visible { text-decoration: underline; }
  .diag-scroll { max-block-size: 14rem; margin-block-start: 6px; background: var(--paper); border-radius: var(--r-chip); border: 1px solid var(--line); }
  .diag-code { font-weight: 600; color: var(--ink); }
  .mono-muted { font-family: var(--mono-font); font-size: var(--fs-11); color: var(--muted); }

  .camera-bar {
    display: flex; flex-wrap: wrap; align-items: center; gap: 6px;
    padding: 4px 6px; border-radius: var(--r-control);
    background: var(--surface); border: 1px solid var(--line);
  }
  .cam-group { display: inline-flex; align-items: center; gap: 2px; }
  .cam-readout { padding-inline: 5px; font-weight: 600; color: var(--ink); white-space: nowrap; }
  .cam-meta { margin-inline-start: auto; color: var(--muted); font-size: var(--fs-11); white-space: nowrap; }

  .map-svg { display: block; inline-size: 100%; block-size: auto; font-family: var(--ui-font); user-select: none; }
  .ocean-frame { fill: var(--map-ocean); stroke: var(--map-ocean-stroke); stroke-width: 1; }
  .graticule { stroke: var(--map-grid); stroke-width: 0.75; stroke-dasharray: 3 3; }
  .nodata-bg { fill: var(--map-nodata); }
  .nodata-hatch { stroke: var(--map-nodata-hatch); }

  .map-mark { cursor: pointer; outline: none; }
  .map-mark:hover path, .map-mark:hover circle { filter: brightness(0.95); }
  .map-mark:focus-visible path, .map-mark:focus-visible circle { stroke: var(--accent); stroke-width: 2.3; }

  .region-label {
    fill: var(--ink);
    font-size: var(--fs-badge);
    font-weight: 600;
    paint-order: stroke;
    stroke: var(--paper);
    stroke-width: 3.6;
    stroke-linejoin: round;
    pointer-events: none;
  }
  .cluster-count { color-scheme: light; fill: var(--on-accent); font-size: var(--fs-badge); font-weight: 700; pointer-events: none; }

  .legend-strip {
    display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between;
    gap: 6px 14px; padding: 4px 2px; color: var(--muted); font-size: var(--fs-11);
  }
  .legend-cats, .legend-keys { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 12px; }
  .legend-ramp { display: inline-flex; align-items: center; gap: 6px; color: var(--ink); font-weight: 500; }
  .ramp-bar { display: inline-flex; border: 1px solid var(--bezel); border-radius: var(--r-link); overflow: hidden; }
  .ramp-bar span { inline-size: 20px; block-size: 10px; }
  .legend-item { display: inline-flex; align-items: center; gap: 5px; color: var(--ink); }
  .legend-meta { color: var(--muted); }
  .swatch { flex: none; inline-size: 11px; block-size: 11px; border-radius: var(--r-mark); border: 1px solid var(--bezel); }
  .solid-zero { border-color: var(--map-data-stroke); }
  .missing-swatch {
    background: repeating-linear-gradient(
      45deg,
      var(--map-nodata),
      var(--map-nodata) 3px,
      var(--map-nodata-hatch) 3px,
      var(--map-nodata-hatch) 5px
    );
    border: 1px dashed var(--map-nodata-stroke);
  }
  .tiny-swatch {
    flex: none; inline-size: 12px; block-size: 12px; border-radius: var(--r-full);
    border: 1.5px dashed var(--map-locator);
    background: radial-gradient(circle, var(--ink) 26%, transparent 28%);
  }

  .status-bar {
    display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 10px;
    padding: 7px 10px; border-radius: var(--r-control);
    background: var(--surface); border: 1px solid var(--line); min-inline-size: 0;
  }
  .cluster-detail { display: grid; gap: 6px; inline-size: 100%; min-inline-size: 0; }
  .status-row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 10px; }
  .status-main { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; min-inline-size: 0; }
  .status-title { color: var(--ink); }
  .status-meta, .status-caption, .muted { color: var(--muted); }
  .status-metric { color: var(--muted); }
  .status-metric b { color: var(--ink); font-weight: 600; }
  .status-actions { display: flex; align-items: center; gap: 6px; margin-inline-start: auto; }

  .badge {
    display: inline-flex; align-items: center; gap: 4px;
    padding: 1px 6px; border-radius: var(--r-chip);
    font-size: var(--fs-11); font-weight: 600;
  }
  .badge.zero { background: var(--selection); color: var(--accent); }
  .badge.missing { background: var(--pill); color: var(--muted); }
  .badge.tiny { background: var(--warning-tint); color: var(--warning); }
  .badge.info { background: var(--accent-tint); color: var(--accent); }

  .cluster-members {
    display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px;
    padding-block-start: 6px; border-block-start: 1px solid var(--line);
  }
  .members-label { color: var(--muted); font-weight: 500; }
  .ref-list { display: inline-flex; flex-wrap: wrap; gap: 4px 6px; }
  .map-view :global(.ref-btn) {
    padding: 1px 4px; min-block-size: 0; border: 0; background: transparent;
    color: var(--accent); font: inherit; font-family: var(--mono-font);
    text-decoration: underline; text-decoration-color: var(--line); text-underline-offset: 3px;
  }
  .map-view :global(.ref-btn:hover), .map-view :global(.ref-btn:focus-visible) { background: var(--selection); text-decoration-color: currentColor; }
  .ref-label { font-family: var(--mono-font); color: var(--muted); }

  .attribution-footer {
    display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px;
    padding: 5px 8px; border-radius: var(--r-chip);
    background: var(--surface); color: var(--muted); font-size: var(--fs-11); line-height: 1.4;
  }
  .attribution-footer strong { color: var(--ink); font-weight: 600; }
  .hash { font-family: var(--mono-font); font-size: var(--fs-11); }

  .data-table { min-inline-size: 0; }
  .data-table summary { cursor: pointer; color: var(--accent); }
  .data-table summary:focus-visible, .map-view :global(button:focus-visible) { text-decoration: underline; }
  .table-controls { display: flex; justify-content: flex-end; margin-block-start: 6px; }
  .pager { display: flex; align-items: center; gap: 4px; color: var(--muted); }
  .scroll { max-block-size: 14rem; overflow: auto; margin-block-start: 6px; }
  table { border-spacing: 0; inline-size: 100%; text-align: start; font-variant-numeric: tabular-nums; }
  th, td { text-align: start; padding: 5px 6px; border-block-end: 1px solid var(--line); }
  th { position: sticky; inset-block-start: 0; z-index: var(--z-sticky); background: var(--surface); white-space: nowrap; color: var(--muted); font-weight: 600; }
  tr.active-row td { background: var(--selection); }
  .map-view :global(.row-select) {
    padding: 0; min-block-size: 0; border: 0; background: transparent;
    color: var(--ink); font: inherit; text-align: start;
  }
  .map-view :global(.row-select:hover), .map-view :global(.row-select:focus-visible) { color: var(--accent); text-decoration: underline; }

  @media (prefers-reduced-motion: reduce) {
    .progress-fill { transition: none; }
  }
  @media print {
    .loading-banner, .camera-bar, .status-actions, .data-table { display: none; }
    .map-view {
      color-scheme: light; color: var(--ink); print-color-adjust: exact;
    }
  }
</style>
