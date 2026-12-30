<script lang="ts">
  import { Button } from '../ui'
  import {
    chordRibbonGeometry,
    chordSectorGeometry,
    flowRibbonPath,
    graphDisplayLabel,
    graphNumber,
    graphSignedNumber,
    networkArrowPoints,
    networkEdgePath,
    networkEdgeWidth,
    networkNodeRadius,
    polarPoint,
    shortenGraphLabel,
    type Block,
    type Curve,
    type GraphScene,
    type Position,
    type Ribbon,
    type Sector,
  } from './chartGraph'

  let {
    scene,
    palette,
    label,
    sourceSheet,
    loading = false,
    progress = null,
    ondrill,
  }: {
    scene: GraphScene
    palette: readonly string[]
    label: string
    sourceSheet?: string
    loading?: boolean
    progress?: { loaded: number; total: number } | null
    ondrill?: (ref: string) => void
  } = $props()

  type Selection = { kind: 'node'; id: string } | { kind: 'edge'; id: string } | null
  let selected = $state<Selection>(null)
  let tableTab = $state<'nodes' | 'links'>('nodes')
  let tablePage = $state(0)
  const rowsPerPage = 25

  // Reset selection if the scene kind or selected item disappears.
  $effect(() => {
    if (!selected) return
    if (selected.kind === 'node') {
      const exists =
        scene.networkNodes?.some(n => n.id === selected!.id) ||
        scene.flowNodes?.some(n => n.id === selected!.id) ||
        scene.chordSectors?.some(n => n.id === selected!.id)
      if (!exists) selected = null
    } else {
      const exists =
        scene.networkEdges?.some(e => e.id === selected!.id) ||
        scene.flowLinks?.some(e => e.id === selected!.id) ||
        scene.chordRibbons?.some(e => e.id === selected!.id)
      if (!exists) selected = null
    }
  })

  function toggleSelection(next: Exclude<Selection, null>) {
    if (selected && selected.kind === next.kind && selected.id === next.id) {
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

  // Unified normalized node/link lists for tracing, status bar, and table.
  interface NodeRow {
    id: string
    display: string
    ref: string
    in: number
    out: number
    degree: number
    stage?: number
    difference?: number
    imbalanced?: boolean
  }
  interface LinkRow {
    id: string
    source: string
    target: string
    sourceDisplay: string
    targetDisplay: string
    weight: number
    ref: string
  }

  const externalNodeSheet = $derived.by(() => {
    const ns = scene.summary.nodeSheet?.trim()
    if (!ns) return ''
    if (sourceSheet && ns.toLowerCase() === sourceSheet.toLowerCase()) return ''
    return ns
  })

  const nodeRows = $derived.by((): NodeRow[] => {
    if (scene.kind === 'network') {
      return (scene.networkNodes ?? []).map((n: Position) => ({
        id: n.id,
        display: graphDisplayLabel(n),
        ref: n.ref ?? '',
        in: n.in,
        out: n.out,
        degree: n.degree,
      }))
    }
    if (scene.kind === 'sankey' || scene.kind === 'alluvial') {
      return (scene.flowNodes ?? []).map((b: Block) => ({
        id: b.id,
        display: graphDisplayLabel(b),
        ref: b.ref ?? '',
        in: b.in,
        out: b.out,
        degree: b.degree,
        stage: b.stage,
        difference: b.difference,
        imbalanced: b.imbalanced,
      }))
    }
    return (scene.chordSectors ?? []).map((s: Sector) => ({
      id: s.id,
      display: graphDisplayLabel(s),
      ref: s.ref ?? '',
      in: s.in,
      out: s.out,
      degree: s.degree,
    }))
  })

  const nodeById = $derived(new Map(nodeRows.map(n => [n.id, n])))

  const linkRows = $derived.by((): LinkRow[] => {
    const raw: (Curve | Ribbon)[] =
      scene.kind === 'network'
        ? (scene.networkEdges ?? [])
        : scene.kind === 'sankey' || scene.kind === 'alluvial'
          ? (scene.flowLinks ?? [])
          : (scene.chordRibbons ?? [])
    return raw.map(e => ({
      id: e.id,
      source: e.source,
      target: e.target,
      sourceDisplay: nodeById.get(e.source)?.display ?? e.source,
      targetDisplay: nodeById.get(e.target)?.display ?? e.target,
      weight: e.weight,
      ref: e.ref ?? '',
    }))
  })

  const linkById = $derived(new Map(linkRows.map(l => [l.id, l])))

  const imbalancedNodes = $derived(nodeRows.filter(n => n.imbalanced))

  // Highlight/dim sets when a node or edge is selected.
  const highlight = $derived.by(() => {
    if (!selected) return null
    const nodes = new Set<string>()
    const edges = new Set<string>()
    if (selected.kind === 'node') {
      nodes.add(selected.id)
      for (const link of linkRows) {
        if (link.source === selected.id || link.target === selected.id) {
          edges.add(link.id)
          nodes.add(link.source)
          nodes.add(link.target)
        }
      }
    } else {
      const link = linkById.get(selected.id)
      if (link) {
        edges.add(link.id)
        nodes.add(link.source)
        nodes.add(link.target)
      }
    }
    return { nodes, edges }
  })

  const isNodeActive = (id: string) => !highlight || highlight.nodes.has(id)
  const isEdgeActive = (id: string) => !highlight || highlight.edges.has(id)

  const selectedNode = $derived(selected?.kind === 'node' ? nodeById.get(selected.id) ?? null : null)
  const selectedLink = $derived(selected?.kind === 'edge' ? linkById.get(selected.id) ?? null : null)

  const linkArrow = $derived(
    scene.kind === 'sankey' || scene.kind === 'alluvial'
      ? '→'
      : scene.summary.directed
        ? '→'
        : scene.kind === 'chord'
          ? '↔'
          : '—',
  )

  const defaultCaption = $derived.by(() => {
    const s = scene.summary
    if (scene.kind === 'network') {
      const parts = [
        `Layout: ${s.layout || 'force'}`,
        `seed ${s.seed ?? 0}`,
      ]
      if ((s.layout || 'force') === 'force') parts.push(`${s.iterations || 64} iterations`)
      if (s.directed) parts.push('directed')
      if (s.isolatedCount > 0) parts.push(`${s.isolatedCount} isolated (dashed ring)`)
      return parts.join(' · ')
    }
    if (scene.kind === 'sankey' || scene.kind === 'alluvial') {
      const name = scene.kind === 'sankey' ? 'Sankey flow' : 'Alluvial paths'
      const parts = [name, `${s.stageCount ?? 0} stages`]
      if (s.imbalancedCount) parts.push(`${s.imbalancedCount} imbalanced`)
      else parts.push('balanced internal nodes')
      return parts.join(' · ')
    }
    const parts = [
      s.directed ? 'Directed chord · tips point to targets' : 'Undirected chord',
      'clockwise from top',
    ]
    if (s.isolatedCount > 0) parts.push(`${s.isolatedCount} isolated`)
    return parts.join(' · ')
  })

  // ------------------------------------------------ Network geometry
  const netOx = 122, netOy = 37, netSize = 316
  const netX = (u: number) => netOx + u * netSize
  const netY = (v: number) => netOy + v * netSize

  const networkGeometry = $derived.by(() => {
    if (scene.kind !== 'network') return null
    const nodes = scene.networkNodes ?? []
    const edges = scene.networkEdges ?? []
    const posById = new Map(nodes.map(n => [n.id, n]))
    let maxDegree = 1
    for (const n of nodes) if (n.degree > maxDegree) maxDegree = n.degree
    let maxWeight = 0
    for (const e of edges) if (e.weight > maxWeight) maxWeight = e.weight

    const labeled = new Set<string>()
    if (nodes.length <= 36) {
      for (const n of nodes) labeled.add(n.id)
    } else if (nodes.length <= 64) {
      const byDegree = nodes.slice().sort((a, b) => b.degree - a.degree)
      for (const n of byDegree.slice(0, 12)) labeled.add(n.id)
    }
    const baseEdgeOpacity = edges.length > 300 ? 0.14 : edges.length > 100 ? 0.28 : 0.48
    return { nodes, edges, posById, maxDegree, maxWeight, labeled, baseEdgeOpacity }
  })

  // ------------------------------------------------ Flow (Sankey / Alluvial) geometry
  const flowLeft = 98, flowRight = 462, flowTop = 44, flowBottom = 336, flowBarW = 14
  const flowBx = (normX: number) => flowLeft + normX * (flowRight - flowLeft - flowBarW)
  const flowBy = (normY: number) => flowTop + normY * (flowBottom - flowTop)

  const flowGeometry = $derived.by(() => {
    if (scene.kind !== 'sankey' && scene.kind !== 'alluvial') return null
    const nodes = scene.flowNodes ?? []
    const links = scene.flowLinks ?? []
    const blockById = new Map(nodes.map(b => [b.id, b]))
    const stageX = new Map<number, number>()
    let maxStage = 0
    for (const b of nodes) {
      stageX.set(b.stage, b.x)
      if (b.stage > maxStage) maxStage = b.stage
    }
    const headers: { stage: number; x: number; text: string }[] = []
    for (let st = 0; st <= maxStage; st++) {
      const nx = stageX.get(st)
      if (nx === undefined) continue
      const custom = scene.stageNames?.[st]?.trim()
      headers.push({ stage: st, x: flowBx(nx) + flowBarW / 2, text: custom || `Stage ${st + 1}` })
    }
    return { nodes, links, blockById, headers, maxStage, dense: nodes.length > 48 }
  })

  // ------------------------------------------------ Chord geometry
  const chordCx = 280, chordCy = 195, chordRO = 134, chordRI = 120, chordRIn = 117

  const chordGeometry = $derived.by(() => {
    if (scene.kind !== 'chord') return null
    const sectors = scene.chordSectors ?? []
    const ribbons = scene.chordRibbons ?? []
    const sectorIdx = new Map(sectors.map((s, i) => [s.id, i]))
    const labeled = new Set<string>()
    if (sectors.length <= 32) {
      for (const s of sectors) labeled.add(s.id)
    } else {
      const byTotal = sectors.slice().sort((a, b) => (b.in + b.out) - (a.in + a.out))
      for (const s of byTotal.slice(0, 24)) labeled.add(s.id)
    }
    return { sectors, ribbons, sectorIdx, labeled }
  })

  // ------------------------------------------------ Table pagination
  const activeRowsCount = $derived(tableTab === 'nodes' ? nodeRows.length : linkRows.length)
  const tablePages = $derived(Math.max(1, Math.ceil(activeRowsCount / rowsPerPage)))
  const safeTablePage = $derived(Math.max(0, Math.min(tablePage, tablePages - 1)))
  const visibleNodeRows = $derived(nodeRows.slice(safeTablePage * rowsPerPage, (safeTablePage + 1) * rowsPerPage))
  const visibleLinkRows = $derived(linkRows.slice(safeTablePage * rowsPerPage, (safeTablePage + 1) * rowsPerPage))

  function stageLabel(stage?: number): string {
    if (stage === undefined) return '—'
    const custom = scene.stageNames?.[stage]?.trim()
    return custom || `Stage ${stage + 1}`
  }

  function colorOf(idx: number): string {
    return palette[idx % palette.length]
  }
</script>

<div class="graph-view" dir="ltr">
  {#if loading}
    <p class="loading-banner" role="status">
      Loading graph scene{#if progress && progress.total > 0}{' · '}<span dir="ltr">{progress.loaded} / {progress.total}</span>{/if}…
    </p>
  {/if}

  {#if imbalancedNodes.length > 0}
    <div class="imbalance-banner" role="status">
      <p class="imbalance-title">
        <strong>Imbalance warning:</strong>
        {imbalancedNodes.length} internal {imbalancedNodes.length === 1 ? 'node has' : 'nodes have'} unequal incoming and outgoing totals (Δ = in − out). No synthetic balancing links were added.
      </p>
      <div class="imbalance-list">
        {#each imbalancedNodes as node (node.id)}
          <Button variant="plain" class="imbalance-chip"
            aria-pressed={selected?.kind === 'node' && selected.id === node.id}
            onclick={() => toggleSelection({ kind: 'node', id: node.id })}
          >
            <bdi>{node.display}</bdi>
            <span dir="ltr">Δ {graphSignedNumber(node.difference ?? 0)}</span>
          </Button>
        {/each}
      </div>
    </div>
  {/if}

  {#if scene.kind === 'network' && networkGeometry}
    <svg viewBox="0 0 560 390" role="img" aria-label={label} class="graph-svg">
      <desc>{scene.summary.nodeCount} nodes and {scene.summary.edgeCount} edges. {defaultCaption}</desc>
      <rect x="18" y="14" width="524" height="362" rx="8" class="net-frame" />

      <g fill="none">
        {#each networkGeometry.edges as edge (edge.id)}
          {@const src = networkGeometry.posById.get(edge.source)}
          {@const dst = networkGeometry.posById.get(edge.target)}
          {#if src && dst}
            {@const d = networkEdgePath(src, dst, edge.control1, edge.control2, netX, netY)}
            {@const active = isEdgeActive(edge.id)}
            {@const isSel = selected?.kind === 'edge' && selected.id === edge.id}
            {@const sw = networkEdgeWidth(edge.weight, networkGeometry.maxWeight, networkGeometry.edges.length)}
            {@const targetR = networkNodeRadius(dst.degree, networkGeometry.maxDegree, networkGeometry.nodes.length)}
            {@const arrow = scene.summary.directed ? networkArrowPoints(src, dst, edge.control1, edge.control2, targetR, netX, netY) : ''}
            {@const caption = `${edge.ref ? edge.ref + ' · ' : ''}${nodeById.get(edge.source)?.display ?? edge.source} ${linkArrow} ${nodeById.get(edge.target)?.display ?? edge.target} · weight ${graphNumber(edge.weight)}`}
            <g
              class="edge-mark"
              class:dimmed={!active}
              class:selected={isSel}
              role="button"
              tabindex="0"
              aria-label={caption}
              onclick={() => toggleSelection({ kind: 'edge', id: edge.id })}
              onkeydown={e => handleKey(e, { kind: 'edge', id: edge.id })}
            >
              <title>{caption}</title>
              <path {d} stroke="transparent" stroke-width="10" />
              <path
                {d}
                class="edge-stroke"
                stroke={isSel ? 'var(--accent)' : edge.weight === 0 ? 'var(--muted)' : 'var(--ink)'}
                stroke-width={isSel ? sw + 1.2 : highlight && active ? Math.max(sw, 1.5) : sw}
                stroke-opacity={isSel ? 0.95 : highlight && active ? 0.85 : active ? (edge.weight === 0 ? 0.45 : networkGeometry.baseEdgeOpacity) : 0.08}
                stroke-dasharray={edge.weight === 0 ? '4 3' : undefined}
              />
              {#if arrow}
                <polygon
                  points={arrow}
                  fill={isSel ? 'var(--accent)' : 'var(--ink)'}
                  fill-opacity={isSel ? 0.95 : active ? 0.72 : 0.14}
                />
              {/if}
            </g>
          {/if}
        {/each}
      </g>

      <g>
        {#each networkGeometry.nodes as node, i (node.id)}
          {@const cx = netX(node.x)}
          {@const cy = netY(node.y)}
          {@const r = networkNodeRadius(node.degree, networkGeometry.maxDegree, networkGeometry.nodes.length)}
          {@const color = colorOf(i)}
          {@const display = graphDisplayLabel(node)}
          {@const active = isNodeActive(node.id)}
          {@const isSel = selected?.kind === 'node' && selected.id === node.id}
          {@const showText = networkGeometry.labeled.has(node.id) || isSel || node.degree === 0}
          {@const ly = cy > netOy + netSize - 18 ? cy - r - 6 : cy + r + 13}
          {@const caption = `${node.ref ? node.ref + ' · ' : ''}${display} · in ${graphNumber(node.in)} · out ${graphNumber(node.out)} · degree ${node.degree}${node.degree === 0 ? ' · isolated' : ''}`}
          <g
            class="node-mark"
            class:dimmed={!active}
            class:selected={isSel}
            role="button"
            tabindex="0"
            aria-label={caption}
            onclick={() => toggleSelection({ kind: 'node', id: node.id })}
            onkeydown={e => handleKey(e, { kind: 'node', id: node.id })}
          >
            <title>{caption}</title>
            {#if isSel}
              <circle {cx} {cy} r={r + 4.5} fill="none" stroke="var(--accent)" stroke-width="2" />
            {/if}
            {#if node.degree === 0}
              <circle {cx} {cy} r={r + 3.2} fill="none" stroke={color} stroke-width="1.25" stroke-dasharray="3 2" />
              <circle {cx} {cy} {r} fill="var(--paper)" stroke={color} stroke-width="2" />
            {:else}
              <circle {cx} {cy} {r} fill={color} stroke="var(--paper)" stroke-width="1.6" />
            {/if}
            {#if showText}
              <text x={cx} y={ly} text-anchor="middle" class="node-label net-label" unicode-bidi="plaintext">
                <tspan unicode-bidi="isolate">{shortenGraphLabel(display, 16)}</tspan>
              </text>
            {/if}
          </g>
        {/each}
      </g>
    </svg>
  {:else if (scene.kind === 'sankey' || scene.kind === 'alluvial') && flowGeometry}
    <svg viewBox="0 0 560 360" role="img" aria-label={label} class="graph-svg">
      <desc>{scene.summary.nodeCount} nodes and {scene.summary.edgeCount} links across {scene.summary.stageCount ?? 0} stages. {defaultCaption}</desc>

      {#each flowGeometry.headers as h (h.stage)}
        <text x={h.x} y="20" text-anchor="middle" class="stage-head" unicode-bidi="plaintext">
          <tspan unicode-bidi="isolate">{shortenGraphLabel(h.text, 16)}</tspan>
        </text>
      {/each}

      <g>
        {#each flowGeometry.links as link (link.id)}
          {@const src = flowGeometry.blockById.get(link.source)}
          {@const dst = flowGeometry.blockById.get(link.target)}
          {#if src && dst}
            {@const geom = flowRibbonPath(src.x, dst.x, link.from, link.to, link.weight, flowBx, flowBy, flowBarW)}
            {@const color = colorOf(src.stage)}
            {@const active = isEdgeActive(link.id)}
            {@const isSel = selected?.kind === 'edge' && selected.id === link.id}
            {@const caption = `${link.ref ? link.ref + ' · ' : ''}${graphDisplayLabel(src)} → ${graphDisplayLabel(dst)} · weight ${graphNumber(link.weight)}`}
            <g
              class="edge-mark"
              class:dimmed={!active}
              class:selected={isSel}
              role="button"
              tabindex="0"
              aria-label={caption}
              onclick={() => toggleSelection({ kind: 'edge', id: link.id })}
              onkeydown={e => handleKey(e, { kind: 'edge', id: link.id })}
            >
              <title>{caption}</title>
              {#if geom.dashed}
                <path d={geom.d} fill="none" stroke="transparent" stroke-width="10" />
                <path
                  d={geom.d}
                  fill="none"
                  stroke={isSel ? 'var(--accent)' : 'var(--muted)'}
                  stroke-width={isSel ? 2 : 1.3}
                  stroke-dasharray="4 3"
                  stroke-opacity={active ? 0.85 : 0.15}
                />
              {:else}
                <path
                  d={geom.d}
                  fill={isSel ? 'var(--accent)' : color}
                  fill-opacity={isSel ? 0.78 : active ? 0.44 : 0.1}
                  stroke={isSel ? 'var(--accent)' : 'none'}
                  stroke-width={isSel ? 1 : 0}
                />
              {/if}
            </g>
          {/if}
        {/each}
      </g>

      <g>
        {#each flowGeometry.nodes as b (b.id)}
          {@const x = flowBx(b.x)}
          {@const y = flowBy(b.span.start)}
          {@const rawH = flowBy(b.span.end) - y}
          {@const h = Math.max(3, rawH)}
          {@const color = colorOf(b.stage)}
          {@const display = graphDisplayLabel(b)}
          {@const active = isNodeActive(b.id)}
          {@const isSel = selected?.kind === 'node' && selected.id === b.id}
          {@const showText = !flowGeometry.dense || rawH >= 12 || b.imbalanced || isSel}
          {@const anchor = b.stage === 0 ? 'end' : 'start'}
          {@const lx = b.stage === 0 ? x - 7 : x + flowBarW + 7}
          {@const caption = `${b.ref ? b.ref + ' · ' : ''}${display} · in ${graphNumber(b.in)} · out ${graphNumber(b.out)} · diff ${graphSignedNumber(b.difference)}${b.imbalanced ? ' · imbalanced' : ''}`}
          <g
            class="node-mark"
            class:dimmed={!active}
            class:selected={isSel}
            role="button"
            tabindex="0"
            aria-label={caption}
            onclick={() => toggleSelection({ kind: 'node', id: b.id })}
            onkeydown={e => handleKey(e, { kind: 'node', id: b.id })}
          >
            <title>{caption}</title>
            <rect
              {x}
              {y}
              width={flowBarW}
              height={h}
              rx="2"
              fill={color}
              stroke={isSel ? 'var(--accent)' : b.imbalanced ? 'var(--warning)' : 'var(--paper)'}
              stroke-width={isSel || b.imbalanced ? 2.2 : 1}
            />
            {#if b.imbalanced}
              {@const badgeX = x + flowBarW / 2}
              {@const badgeY = Math.max(flowTop - 2, y - 5)}
              <text x={badgeX} y={badgeY} text-anchor="middle" class="imbalance-tag">
                Δ {graphSignedNumber(b.difference)}
              </text>
            {/if}
            {#if showText}
              <text x={lx} y={y + h / 2 + 4} text-anchor={anchor} class="flow-label" unicode-bidi="plaintext">
                <tspan unicode-bidi="isolate">{shortenGraphLabel(display, 14)}</tspan>
              </text>
            {/if}
          </g>
        {/each}
      </g>
    </svg>
  {:else if scene.kind === 'chord' && chordGeometry}
    <svg viewBox="0 0 560 390" role="img" aria-label={label} class="graph-svg">
      <desc>{scene.summary.nodeCount} sectors and {scene.summary.edgeCount} ribbons. {defaultCaption}</desc>

      <g>
        {#each chordGeometry.ribbons as link (link.id)}
          {@const srcIdx = chordGeometry.sectorIdx.get(link.source) ?? 0}
          {@const color = colorOf(srcIdx)}
          {@const geom = chordRibbonGeometry(link, !!scene.summary.directed, chordCx, chordCy, chordRIn)}
          {@const active = isEdgeActive(link.id)}
          {@const isSel = selected?.kind === 'edge' && selected.id === link.id}
          {@const caption = `${link.ref ? link.ref + ' · ' : ''}${nodeById.get(link.source)?.display ?? link.source} ${linkArrow} ${nodeById.get(link.target)?.display ?? link.target} · weight ${graphNumber(link.weight)}`}
          <g
            class="edge-mark"
            class:dimmed={!active}
            class:selected={isSel}
            role="button"
            tabindex="0"
            aria-label={caption}
            onclick={() => toggleSelection({ kind: 'edge', id: link.id })}
            onkeydown={e => handleKey(e, { kind: 'edge', id: link.id })}
          >
            <title>{caption}</title>
            {#if geom.dashed}
              <path d={geom.d} fill="none" stroke="transparent" stroke-width="10" />
              <path
                d={geom.d}
                fill="none"
                stroke={isSel ? 'var(--accent)' : 'var(--muted)'}
                stroke-width={isSel ? 2 : 1.2}
                stroke-dasharray="4 3"
                stroke-opacity={active ? 0.85 : 0.14}
              />
            {:else}
              <path
                d={geom.d}
                fill={isSel ? 'var(--accent)' : color}
                fill-opacity={isSel ? 0.78 : active ? 0.44 : 0.1}
                stroke={isSel ? 'var(--accent)' : color}
                stroke-opacity={isSel ? 0.95 : active ? 0.65 : 0.12}
                stroke-width={isSel ? 1.2 : 0.6}
              />
              {#if geom.tipPoints}
                <polygon
                  points={geom.tipPoints}
                  fill={isSel ? 'var(--accent)' : color}
                  fill-opacity={isSel ? 0.95 : active ? 0.82 : 0.14}
                />
              {/if}
            {/if}
          </g>
        {/each}
      </g>

      <g>
        {#each chordGeometry.sectors as sec, i (sec.id)}
          {@const color = colorOf(i)}
          {@const geom = chordSectorGeometry(sec.arc, chordCx, chordCy, chordRO, chordRI)}
          {@const display = graphDisplayLabel(sec)}
          {@const active = isNodeActive(sec.id)}
          {@const isSel = selected?.kind === 'node' && selected.id === sec.id}
          {@const showText = chordGeometry.labeled.has(sec.id) || isSel}
          {@const [lx, ly] = polarPoint(chordCx, chordCy, chordRO + 15, geom.midAngle)}
          {@const sinMid = Math.sin(geom.midAngle)}
          {@const anchor = sinMid > 0.15 ? 'start' : sinMid < -0.15 ? 'end' : 'middle'}
          {@const caption = `${sec.ref ? sec.ref + ' · ' : ''}${display} · in ${graphNumber(sec.in)} · out ${graphNumber(sec.out)} · degree ${sec.degree}`}
          <g
            class="node-mark"
            class:dimmed={!active}
            class:selected={isSel}
            role="button"
            tabindex="0"
            aria-label={caption}
            onclick={() => toggleSelection({ kind: 'node', id: sec.id })}
            onkeydown={e => handleKey(e, { kind: 'node', id: sec.id })}
          >
            <title>{caption}</title>
            {#if geom.kind === 'full'}
              <circle
                cx={chordCx}
                cy={chordCy}
                r={(chordRO + chordRI) / 2}
                fill="none"
                stroke={isSel ? 'var(--accent)' : color}
                stroke-width={chordRO - chordRI}
              />
            {:else if geom.kind === 'arc'}
              <path
                d={geom.d}
                fill={color}
                stroke={isSel ? 'var(--accent)' : 'var(--paper)'}
                stroke-width={isSel ? 2.2 : 0.8}
              />
            {:else}
              <circle cx={geom.dotX} cy={geom.dotY} r="4" fill="var(--paper)" stroke={isSel ? 'var(--accent)' : color} stroke-width="2" />
            {/if}
            {#if showText}
              <text x={lx} y={ly + 4} text-anchor={anchor} class="node-label" unicode-bidi="plaintext">
                <tspan unicode-bidi="isolate">{shortenGraphLabel(display, 14)}</tspan>
              </text>
            {/if}
          </g>
        {/each}
      </g>
    </svg>
  {/if}

  <div class="status-bar" role="status" aria-live="polite" data-selectable>
    {#if selectedNode}
      <div class="status-main">
        <strong class="status-title"><bdi>{selectedNode.display}</bdi></strong>
        {#if selectedNode.display !== selectedNode.id && scene.kind !== 'alluvial'}
          <span class="status-meta">(<bdi>{selectedNode.id}</bdi>)</span>
        {/if}
        {#if selectedNode.stage !== undefined}
          <span class="status-meta"><bdi>{stageLabel(selectedNode.stage)}</bdi></span>
        {/if}
        <span class="status-metric">In <b dir="ltr">{graphNumber(selectedNode.in)}</b></span>
        <span class="status-metric">Out <b dir="ltr">{graphNumber(selectedNode.out)}</b></span>
        {#if selectedNode.difference !== undefined}
          <span class="status-metric" class:warn={selectedNode.imbalanced}>
            Δ <b dir="ltr">{graphSignedNumber(selectedNode.difference)}</b>{#if selectedNode.imbalanced}{' (imbalanced)'}{/if}
          </span>
        {/if}
        <span class="status-metric">Degree <b dir="ltr">{selectedNode.degree}</b>{#if selectedNode.degree === 0}{' (isolated)'}{/if}</span>
      </div>
      <div class="status-actions">
        {#if selectedNode.ref}
          {#if ondrill && !externalNodeSheet}
            <Button variant="plain" class="ref-btn" aria-label={'Go to ' + selectedNode.ref} onclick={() => ondrill?.(selectedNode.ref)}>
              Ref {selectedNode.ref}
            </Button>
          {:else}
            <span class="ref-label" dir="ltr">{externalNodeSheet ? externalNodeSheet + '!' : ''}{selectedNode.ref}</span>
          {/if}
        {/if}
        <Button variant="ghost" size="sm" onclick={() => { selected = null }}>Clear</Button>
      </div>
    {:else if selectedLink}
      <div class="status-main">
        <strong class="status-title">
          <bdi>{selectedLink.sourceDisplay}</bdi>
          <span aria-hidden="true"> {linkArrow} </span>
          <bdi>{selectedLink.targetDisplay}</bdi>
        </strong>
        <span class="status-metric">Weight <b dir="ltr">{graphNumber(selectedLink.weight)}</b></span>
      </div>
      <div class="status-actions">
        {#if selectedLink.ref}
          {#if ondrill}
            <Button variant="plain" class="ref-btn" aria-label={'Go to ' + selectedLink.ref} onclick={() => ondrill?.(selectedLink.ref)}>
              Ref {selectedLink.ref}
            </Button>
          {:else}
            <span class="ref-label" dir="ltr">{selectedLink.ref}</span>
          {/if}
        {/if}
        <Button variant="ghost" size="sm" onclick={() => { selected = null }}>Clear</Button>
      </div>
    {:else}
      <span class="status-caption">{defaultCaption} · Select a node or link to trace connections.</span>
    {/if}
  </div>

  <details class="data-table">
    <summary>Nodes &amp; links ({nodeRows.length} nodes · {linkRows.length} links)</summary>
    <div class="table-controls">
      <div class="tabs" role="group" aria-label="Graph table view">
        <Button variant="ghost" size="sm"
          aria-pressed={tableTab === 'nodes'}
          onclick={() => { tableTab = 'nodes'; tablePage = 0 }}
        >Nodes ({nodeRows.length})</Button>
        <Button variant="ghost" size="sm"
          aria-pressed={tableTab === 'links'}
          onclick={() => { tableTab = 'links'; tablePage = 0 }}
        >Links ({linkRows.length})</Button>
      </div>
      {#if tablePages > 1}
        <div class="pager">
          <Button variant="ghost" size="sm" disabled={safeTablePage === 0} onclick={() => { tablePage = safeTablePage - 1 }}>Previous</Button>
          <span dir="ltr">{safeTablePage + 1} / {tablePages}</span>
          <Button variant="ghost" size="sm" disabled={safeTablePage >= tablePages - 1} onclick={() => { tablePage = safeTablePage + 1 }}>Next</Button>
        </div>
      {/if}
    </div>

    <div class="scroll" data-selectable>
      {#if tableTab === 'nodes'}
        <table aria-label={label + ' nodes'}>
          <thead>
            <tr>
              <th scope="col">Node</th>
              {#if scene.kind === 'sankey' || scene.kind === 'alluvial'}
                <th scope="col">Stage</th>
              {/if}
              <th scope="col">In</th>
              <th scope="col">Out</th>
              {#if scene.kind === 'sankey' || scene.kind === 'alluvial'}
                <th scope="col">Δ (In − Out)</th>
              {/if}
              <th scope="col">Degree</th>
              <th scope="col">Ref</th>
            </tr>
          </thead>
          <tbody>
            {#each visibleNodeRows as row (row.id)}
              <tr class:active-row={selected?.kind === 'node' && selected.id === row.id} class:imbalanced-row={row.imbalanced}>
                <td>
                  <Button variant="plain" class="row-select"
                    onclick={() => toggleSelection({ kind: 'node', id: row.id })}
                  ><bdi>{row.display}</bdi></Button>
                </td>
                {#if scene.kind === 'sankey' || scene.kind === 'alluvial'}
                  <td><bdi>{stageLabel(row.stage)}</bdi></td>
                {/if}
                <td dir="ltr">{graphNumber(row.in)}</td>
                <td dir="ltr">{graphNumber(row.out)}</td>
                {#if scene.kind === 'sankey' || scene.kind === 'alluvial'}
                  <td dir="ltr" class:warn={row.imbalanced}>
                    {graphSignedNumber(row.difference ?? 0)}{#if row.imbalanced} · !{/if}
                  </td>
                {/if}
                <td dir="ltr">{row.degree}{#if row.degree === 0} (isolated){/if}</td>
                <td dir="ltr">
                  {#if row.ref}
                    {#if ondrill && !externalNodeSheet}
                      <Button variant="plain" class="ref-btn" aria-label={'Go to ' + row.ref} onclick={() => ondrill?.(row.ref)}>{row.ref}</Button>
                    {:else}
                      {externalNodeSheet ? externalNodeSheet + '!' : ''}{row.ref}
                    {/if}
                  {:else}
                    —
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {:else}
        <table aria-label={label + ' links'}>
          <thead>
            <tr>
              <th scope="col">Source</th>
              <th scope="col">Target</th>
              <th scope="col">Weight</th>
              <th scope="col">Ref</th>
            </tr>
          </thead>
          <tbody>
            {#each visibleLinkRows as row (row.id)}
              <tr class:active-row={selected?.kind === 'edge' && selected.id === row.id}>
                <td>
                  <Button variant="plain" class="row-select"
                    onclick={() => toggleSelection({ kind: 'edge', id: row.id })}
                  ><bdi>{row.sourceDisplay}</bdi></Button>
                </td>
                <td><bdi>{row.targetDisplay}</bdi></td>
                <td dir="ltr">{graphNumber(row.weight)}</td>
                <td dir="ltr">
                  {#if row.ref}
                    {#if ondrill}
                      <Button variant="plain" class="ref-btn" aria-label={'Go to ' + row.ref} onclick={() => ondrill?.(row.ref)}>{row.ref}</Button>
                    {:else}
                      {row.ref}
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
  .graph-view { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; font-size: var(--fs-12); font-variant-numeric: tabular-nums; min-inline-size: 0; }
  .loading-banner { margin: 0; padding: 6px 10px; border-radius: var(--r-control); background: var(--surface); color: var(--muted); }
  .imbalance-banner {
    display: grid; gap: 6px; padding: 8px 10px;
    border-radius: var(--r-control); border: 1px solid var(--warning);
    background: var(--warning-tint); color: var(--ink);
  }
  .imbalance-title { margin: 0; line-height: 1.4; color: var(--ink); }
  .imbalance-title strong { color: var(--warning); }
  .imbalance-list { display: flex; flex-wrap: wrap; gap: 6px; }
  .graph-view :global(.imbalance-chip) {
    display: inline-flex; align-items: center; gap: 5px;
    min-block-size: 24px; padding: 2px 8px;
    border: 1px solid var(--warning); border-radius: var(--r-control);
    background: var(--paper); color: var(--ink); font: inherit;
  }
  .graph-view :global(.imbalance-chip span) { color: var(--warning); font-weight: 600; }
  .graph-view :global(.imbalance-chip[aria-pressed='true']) { background: var(--selection); }
  .graph-view :global(.imbalance-chip:hover), .graph-view :global(.imbalance-chip:focus-visible) { text-decoration: underline; }

  .graph-svg { display: block; inline-size: 100%; block-size: auto; font-family: var(--ui-font); user-select: none; }
  .net-frame { fill: var(--surface); stroke: var(--line); stroke-width: 1; }
  .stage-head { fill: var(--muted); font-size: var(--fs-11); font-weight: 600; }
  .node-label { fill: var(--ink); font-size: var(--fs-badge); }
  .net-label { paint-order: stroke; stroke: var(--surface); stroke-width: 3; stroke-linejoin: round; }
  .flow-label {
    fill: var(--ink); font-size: var(--fs-badge);
    paint-order: stroke; stroke: var(--paper); stroke-width: 3; stroke-linejoin: round;
  }
  .imbalance-tag { fill: var(--warning); font-size: calc(var(--fs-10) - 0.5px); font-weight: 700; pointer-events: none; }

  .node-mark, .edge-mark { cursor: pointer; outline: none; transition: opacity 0.12s ease; }
  .node-mark.dimmed, .edge-mark.dimmed { opacity: 0.2; }
  .node-mark:focus-visible circle, .node-mark:focus-visible rect, .node-mark:focus-visible path { stroke: var(--accent); stroke-width: 2.5; }
  .edge-mark:focus-visible .edge-stroke { stroke: var(--accent); stroke-opacity: 0.95; }

  .status-bar {
    display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 10px;
    padding: 7px 10px; border-radius: var(--r-control);
    background: var(--surface); border: 1px solid var(--line); min-inline-size: 0;
  }
  .status-main { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; min-inline-size: 0; }
  .status-title { color: var(--ink); }
  .status-meta, .status-caption { color: var(--muted); }
  .status-metric { color: var(--muted); }
  .status-metric b { color: var(--ink); font-weight: 600; }
  .status-metric.warn, .status-metric.warn b, .warn { color: var(--warning); font-weight: 600; }
  .status-actions { display: flex; align-items: center; gap: 6px; margin-inline-start: auto; }
  .graph-view :global(.ref-btn) {
    padding: 1px 4px; min-block-size: 0; border: 0; background: transparent;
    color: var(--accent); font: inherit; font-family: var(--mono-font);
    text-decoration: underline; text-decoration-color: var(--line); text-underline-offset: 3px;
  }
  .graph-view :global(.ref-btn:hover), .graph-view :global(.ref-btn:focus-visible) { background: var(--selection); text-decoration-color: currentColor; }
  .ref-label { font-family: var(--mono-font); color: var(--muted); }

  .data-table { min-inline-size: 0; }
  .data-table summary { cursor: pointer; color: var(--accent); }
  .data-table summary:focus-visible, .graph-view :global(button:focus-visible) { text-decoration: underline; }
  .table-controls { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px; margin-block-start: 6px; }
  .tabs, .pager { display: flex; align-items: center; gap: 4px; color: var(--muted); }
  .tabs :global(button[aria-pressed='true']) { background: var(--surface); color: var(--accent); font-weight: 600; }
  .scroll { max-block-size: 14rem; overflow: auto; margin-block-start: 6px; }
  table { border-spacing: 0; inline-size: 100%; text-align: start; font-variant-numeric: tabular-nums; }
  th, td { text-align: start; padding: 5px 6px; border-block-end: 1px solid var(--line); }
  th { position: sticky; inset-block-start: 0; z-index: var(--z-sticky); background: var(--surface); white-space: nowrap; color: var(--muted); font-weight: 600; }
  tr.active-row td { background: var(--selection); }
  tr.imbalanced-row td { background: color-mix(in srgb, var(--warning-tint) 60%, transparent); }
  .graph-view :global(.row-select) {
    padding: 0; min-block-size: 0; border: 0; background: transparent;
    color: var(--ink); font: inherit; text-align: start;
  }
  .graph-view :global(.row-select:hover), .graph-view :global(.row-select:focus-visible) { color: var(--accent); text-decoration: underline; }

  @media (prefers-reduced-motion: reduce) {
    .node-mark, .edge-mark { transition: none; }
  }
  @media print {
    .loading-banner, .status-actions, .data-table { display: none; }
    .graph-view {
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
