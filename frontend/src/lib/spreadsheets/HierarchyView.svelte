<script lang="ts">
  import { Button } from '../ui'
  import { AlertTriangle, CheckCircle2, ChevronRight, FolderTree, RotateCcw } from '@lucide/svelte'
  import {
    buildHierarchyBreadcrumbs,
    duplicateLabelCounts,
    hierarchyNumber,
    hierarchyPercent,
    shortenHierarchyLabel,
    sunburstSectors,
    treemapRects,
    type HierarchyNode,
    type HierarchyPlot,
    type HierarchyScene,
  } from './chartHierarchy'

  let {
    scene,
    palette,
    label,
    allNodes = [],
    loading = false,
    progress = null,
    ondrill,
    ondrillroot,
  }: {
    scene: HierarchyScene
    palette: readonly string[]
    label: string
    allNodes?: NonNullable<HierarchyPlot['allNodes']>
    loading?: boolean
    progress?: { loaded: number; total: number } | null
    ondrill?: (ref: string) => void
    ondrillroot?: (rootId: string) => void
  } = $props()

  let selectedId = $state<string | null>(null)
  let tablePage = $state(0)
  const rowsPerPage = 25

  // Keep selection only if the node still exists in the current scene.
  $effect(() => {
    if (selectedId && !scene.nodes.some(n => n.id === selectedId)) {
      selectedId = null
    }
  })

  // Clamp table page when scene node count shrinks.
  $effect(() => {
    const maxPage = Math.max(0, Math.ceil(scene.nodes.length / rowsPerPage) - 1)
    if (tablePage > maxPage) tablePage = maxPage
  })

  const labelLookup = $derived.by(() => {
    const map = new Map<string, string>()
    for (const n of allNodes) map.set(n.id, n.label)
    for (const n of scene.nodes) map.set(n.id, n.label)
    return map
  })

  const dupLabels = $derived(duplicateLabelCounts(scene.nodes))
  const selectedNode = $derived(selectedId ? scene.nodes.find(n => n.id === selectedId) ?? null : null)

  const breadcrumbs = $derived(buildHierarchyBreadcrumbs(scene.summary.drillPath, labelLookup))

  // Leaf total check verifies bottom-up parent reconciliation.
  const leafTotal = $derived.by(() => {
    let sum = 0
    for (const n of scene.nodes) {
      if (n.leaf) sum += n.value
    }
    return sum
  })
  const reconciled = $derived(
    Math.abs(leafTotal - scene.summary.totalValue) <=
      1e-9 * Math.max(1, Math.abs(leafTotal), Math.abs(scene.summary.totalValue)),
  )

  // Treemap geometry
  const tmWidth = 640
  const tmHeight = 340
  const tmBox = { x: 8, y: 8, width: 624, height: 324 }
  const tmItems = $derived(scene.kind === 'treemap' ? treemapRects(scene.nodes, tmBox) : [])

  // Sunburst geometry
  const sbWidth = 640
  const sbHeight = 360
  const sbCx = 320
  const sbCy = 180
  const sbMaxR = 164
  const sbCenterR = 0.172 * sbMaxR
  const sbItems = $derived(scene.kind === 'sunburst' ? sunburstSectors(scene.nodes, sbCx, sbCy, sbMaxR) : [])

  const totalPages = $derived(Math.max(1, Math.ceil(scene.nodes.length / rowsPerPage)))
  const visibleNodes = $derived(scene.nodes.slice(tablePage * rowsPerPage, (tablePage + 1) * rowsPerPage))

  function colorOf(index: number): string {
    return palette[index % palette.length]
  }

  function isDuplicateLabel(node: HierarchyNode): boolean {
    return (dupLabels.get(node.label) ?? 0) > 1
  }

  function nodeCaption(node: HierarchyNode): string {
    const dupSuffix = isDuplicateLabel(node) ? ` [${node.id}]` : ''
    const pathText = (node.path ?? [node.id]).join(' / ')
    return `${node.ref} · ${node.label}${dupSuffix} · ${hierarchyNumber(node.value)} (${hierarchyPercent(node.share)}) · path ${pathText}`
  }

  function toggleSelect(id: string) {
    selectedId = selectedId === id ? null : id
  }

  function handleNodeKey(event: KeyboardEvent, node: HierarchyNode) {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      toggleSelect(node.id)
    } else if (event.key === 'Escape' && selectedId) {
      event.preventDefault()
      selectedId = null
    }
  }

  function drillUp() {
    if (!ondrillroot || breadcrumbs.length === 0) return
    if (breadcrumbs.length <= 1) ondrillroot('')
    else ondrillroot(breadcrumbs[breadcrumbs.length - 2].id)
  }

  const activeRootLabel = $derived.by(() => {
    if (breadcrumbs.length > 0) return breadcrumbs[breadcrumbs.length - 1].label
    return 'All roots'
  })
</script>

<div class="hierarchy-view" lang="en" dir="ltr">
  {#if loading}
    <div class="status-bar" role="status">
      <span>Loading hierarchy scene{progress && progress.total > 0 ? ` · ${progress.loaded} of ${progress.total} nodes` : ''}…</span>
    </div>
  {/if}

  <div class="toolbar-row">
    <nav class="breadcrumbs" aria-label="Hierarchy drill path">
      <FolderTree size={14} strokeWidth={1.75} aria-hidden="true" />
      {#if ondrillroot}
        <Button variant="plain" class={['crumb', breadcrumbs.length === 0 && 'current']}
          aria-current={breadcrumbs.length === 0 ? 'location' : undefined}
          onclick={() => ondrillroot?.('')}
        >All roots</Button>
      {:else}
        <span class="crumb static" class:current={breadcrumbs.length === 0}>All roots</span>
      {/if}
      {#each breadcrumbs as crumb (crumb.id)}
        <ChevronRight size={13} strokeWidth={1.75} class="sep" aria-hidden="true" />
        {#if ondrillroot && !crumb.current}
          <Button variant="plain" class="crumb"
            title={`Drill to ${crumb.label} (${crumb.id})`}
            onclick={() => ondrillroot?.(crumb.id)}
          >
            <bdi>{crumb.label}</bdi>
            {#if crumb.label !== crumb.id}<span class="crumb-id" dir="ltr">{crumb.id}</span>{/if}
          </Button>
        {:else}
          <span
            class="crumb static"
            class:current={crumb.current}
            aria-current={crumb.current ? 'location' : undefined}
            title={`${crumb.label} (${crumb.id})`}
          >
            <bdi>{crumb.label}</bdi>
            {#if crumb.label !== crumb.id}<span class="crumb-id" dir="ltr">{crumb.id}</span>{/if}
          </span>
        {/if}
      {/each}
    </nav>

    <div class="reconcile-meta">
      <span
        class="pill"
        class:ok={reconciled}
        class:warn={!reconciled}
        title={reconciled ? 'All parent values match bottom-up sums of their child nodes' : 'Parent values do not reconcile with bottom-up child sums'}
      >
        {#if reconciled}
          <CheckCircle2 size={12} strokeWidth={1.75} aria-hidden="true" />
          <span>Reconciled · <span dir="ltr">{hierarchyNumber(scene.summary.totalValue)}</span></span>
        {:else}
          <AlertTriangle size={12} strokeWidth={1.75} aria-hidden="true" />
          <span>Unreconciled · <span dir="ltr">{hierarchyNumber(scene.summary.totalValue)}</span></span>
        {/if}
      </span>
      <span class="pill">Sort: {scene.summary.sort || 'source'}</span>
      {#if scene.summary.pathMode}<span class="pill">Path mode</span>{/if}
      {#if scene.summary.zeroCount}<span class="pill" dir="ltr">{scene.summary.zeroCount} zero</span>{/if}
    </div>
  </div>

  <div class="stage" dir="ltr">
    {#if scene.kind === 'treemap'}
      <svg
        viewBox={`0 0 ${tmWidth} ${tmHeight}`}
        role="img"
        aria-label={label}
      >
        <desc>{scene.summary.nodeCount} nodes, {scene.summary.leafCount} leaves, total {hierarchyNumber(scene.summary.totalValue)}</desc>
        <rect
          x={tmBox.x}
          y={tmBox.y}
          width={tmBox.width}
          height={tmBox.height}
          rx="6"
          class="canvas-frame"
        />
        {#each tmItems as item (item.node.id)}
          {@const isSelected = selectedId === item.node.id}
          {@const color = colorOf(item.colorIndex)}
          {@const dup = isDuplicateLabel(item.node)}
          <g
            class="mark"
            class:selected={isSelected}
            class:leaf={item.node.leaf}
            role="button"
            tabindex="0"
            aria-label={nodeCaption(item.node)}
            aria-pressed={isSelected}
            onclick={() => toggleSelect(item.node.id)}
            ondblclick={() => { if (!item.node.leaf && ondrillroot) ondrillroot(item.node.id) }}
            onkeydown={e => handleNodeKey(e, item.node)}
          >
            <rect
              x={item.x}
              y={item.y}
              width={item.w}
              height={item.h}
              fill={color}
              fill-opacity={item.fillOpacity}
              stroke={isSelected ? 'var(--ink)' : item.node.leaf ? 'var(--paper)' : color}
              stroke-width={isSelected ? 2.4 : item.node.leaf ? 1.2 : 1.4}
            >
              <title>{nodeCaption(item.node)}</title>
            </rect>
            {#if item.showLabel}
              <text
                x={item.x + 6}
                y={item.y + 15}
                class="tile-label"
                unicode-bidi="plaintext"
              >
                <tspan unicode-bidi="isolate">{shortenHierarchyLabel(dup ? `${item.node.label} (${item.node.id})` : item.node.label, item.maxChars)}</tspan>
              </text>
              {#if item.showValue}
                <text x={item.x + 6} y={item.y + 29} class="tile-value">
                  {hierarchyNumber(item.node.value)} ({hierarchyPercent(item.node.share)})
                </text>
              {/if}
            {/if}
          </g>
        {/each}
      </svg>
    {:else}
      <svg
        viewBox={`0 0 ${sbWidth} ${sbHeight}`}
        role="img"
        aria-label={label}
      >
        <desc>{scene.summary.nodeCount} nodes, {scene.summary.leafCount} leaves, total {hierarchyNumber(scene.summary.totalValue)}</desc>
        {#each sbItems as item (item.node.id)}
          {@const isSelected = selectedId === item.node.id}
          {@const color = colorOf(item.colorIndex)}
          {@const dup = isDuplicateLabel(item.node)}
          <g
            class="mark"
            class:selected={isSelected}
            class:leaf={item.node.leaf}
            role="button"
            tabindex="0"
            aria-label={nodeCaption(item.node)}
            aria-pressed={isSelected}
            onclick={() => toggleSelect(item.node.id)}
            ondblclick={() => { if (!item.node.leaf && ondrillroot) ondrillroot(item.node.id) }}
            onkeydown={e => handleNodeKey(e, item.node)}
          >
            <path
              d={item.path}
              fill={color}
              fill-rule={item.isFullRing ? 'evenodd' : undefined}
              fill-opacity={item.fillOpacity}
              stroke={isSelected ? 'var(--ink)' : 'var(--paper)'}
              stroke-width={isSelected ? 2.2 : 1.2}
            >
              <title>{nodeCaption(item.node)}</title>
            </path>
            {#if item.showLabel}
              <text
                x={item.labelX}
                y={item.labelY + 3.5}
                text-anchor="middle"
                class="sector-label"
                unicode-bidi="plaintext"
              >
                <tspan unicode-bidi="isolate">{shortenHierarchyLabel(dup ? `${item.node.label} (${item.node.id})` : item.node.label, item.maxChars)}</tspan>
              </text>
            {/if}
          </g>
        {/each}

        {#if ondrillroot && breadcrumbs.length > 0}
          <g
            class="center-hub clickable"
            role="button"
            tabindex="0"
            aria-label={`Drill up from ${activeRootLabel}`}
            onclick={drillUp}
            onkeydown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); drillUp() } }}
          >
            <circle cx={sbCx} cy={sbCy} r={sbCenterR} class="hub-circle" />
            <text x={sbCx} y={sbCy - 2} text-anchor="middle" class="hub-value">{hierarchyNumber(scene.summary.totalValue)}</text>
            <text x={sbCx} y={sbCy + 11} text-anchor="middle" class="hub-sub">Up</text>
          </g>
        {:else}
          <g class="center-hub">
            <circle cx={sbCx} cy={sbCy} r={sbCenterR} class="hub-circle" />
            <text x={sbCx} y={sbCy + 4} text-anchor="middle" class="hub-value">{hierarchyNumber(scene.summary.totalValue)}</text>
          </g>
        {/if}
      </svg>
    {/if}
  </div>

  {#if selectedNode}
    <div class="inspector" role="region" aria-label="Selected node details">
      <div class="inspector-main">
        <strong class="inspector-title">
          <bdi>{selectedNode.label}</bdi>
          <span class="id-chip" dir="ltr">ID: {selectedNode.id}</span>
        </strong>
        <div class="inspector-facts">
          <span>Value: <strong dir="ltr">{hierarchyNumber(selectedNode.value)}</strong> (<span dir="ltr">{hierarchyPercent(selectedNode.share)}</span>)</span>
          <span>Depth: <span dir="ltr">{selectedNode.depth}</span></span>
          <span>{selectedNode.leaf ? 'Leaf' : 'Branch'}{selectedNode.synthetic ? ' · Synthetic' : ''}</span>
          <span class="path-fact">Path: <bdi>{(selectedNode.path ?? [selectedNode.id]).join(' / ')}</bdi></span>
        </div>
      </div>
      <div class="inspector-actions">
        {#if ondrillroot && !selectedNode.leaf && scene.summary.rootId !== selectedNode.id}
          <Button variant="ghost" size="sm" onclick={() => ondrillroot?.(selectedNode.id)}>Drill into branch</Button>
        {/if}
        {#if ondrillroot && scene.summary.rootId}
          <Button variant="ghost" size="sm" onclick={() => ondrillroot?.('')}>
            <RotateCcw size={12} strokeWidth={1.75} aria-hidden="true" />
            All roots
          </Button>
        {/if}
        {#if ondrill && selectedNode.ref}
          <Button variant="ghost" size="sm" onclick={() => ondrill?.(selectedNode.ref)}>Go to {selectedNode.ref}</Button>
        {/if}
      </div>
    </div>
  {/if}

  <details class="nodes-section" open>
    <summary>Nodes ({scene.nodes.length})</summary>
    {#if totalPages > 1}
      <div class="pager">
        <span>Showing {tablePage * rowsPerPage + 1}–{Math.min(scene.nodes.length, (tablePage + 1) * rowsPerPage)} of {scene.nodes.length}</span>
        <Button variant="ghost" size="sm" disabled={tablePage === 0} onclick={() => { tablePage = Math.max(0, tablePage - 1) }}>Previous</Button>
        <Button variant="ghost" size="sm" disabled={tablePage >= totalPages - 1} onclick={() => { tablePage = Math.min(totalPages - 1, tablePage + 1) }}>Next</Button>
      </div>
    {/if}
    <div class="scroll" data-selectable>
      <table aria-label="Hierarchy nodes">
        <thead>
          <tr>
            <th scope="col">Label</th>
            <th scope="col">ID</th>
            <th scope="col">Parent</th>
            <th scope="col" class="num">Depth</th>
            <th scope="col" class="num">Value</th>
            <th scope="col" class="num">Share</th>
            <th scope="col">Ref</th>
          </tr>
        </thead>
        <tbody>
          {#each visibleNodes as node (node.id)}
            {@const isSelected = selectedId === node.id}
            {@const dup = isDuplicateLabel(node)}
            <tr class:selected={isSelected}>
              <th scope="row">
                <Button variant="plain" class="row-btn"
                  aria-pressed={isSelected}
                  onclick={() => toggleSelect(node.id)}
                >
                  <bdi>{node.label}</bdi>
                  {#if dup}<span class="dup-tag" dir="ltr">#{node.id}</span>{/if}
                  {#if !node.leaf}<span class="kind-tag">Branch</span>{/if}
                </Button>
              </th>
              <td dir="ltr" class="mono">{node.id}</td>
              <td dir="ltr" class="mono">{node.parentId || '—'}</td>
              <td dir="ltr" class="num">{node.depth}</td>
              <td dir="ltr" class="num">{hierarchyNumber(node.value)}</td>
              <td dir="ltr" class="num">{hierarchyPercent(node.share)}</td>
              <td dir="ltr">
                {#if ondrill && node.ref}
                  <Button variant="plain" class="ref-link"
                    aria-label={`Go to ${node.ref} for ${node.label}`}
                    onclick={() => ondrill?.(node.ref)}
                  >{node.ref}</Button>
                {:else}
                  {node.ref || '—'}
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </details>
</div>

<style>
  .hierarchy-view { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; min-inline-size: 0; font-size: var(--fs-12); }
  .status-bar { padding: 6px 10px; border-radius: var(--r-control); background: var(--surface); border: 1px solid var(--line); color: var(--muted); }
  .toolbar-row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; min-inline-size: 0; }
  .breadcrumbs { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; color: var(--muted); min-inline-size: 0; }
  .breadcrumbs :global(.sep) { flex: none; color: var(--quiet); }
  .hierarchy-view :global(.crumb) { display: inline-flex; align-items: center; gap: 4px; min-block-size: 24px; padding: 2px 7px; border-radius: var(--r-chip); background: transparent; border: 0; color: var(--accent); font-size: var(--fs-12); font-weight: 500; cursor: pointer; }
  .crumb.static { color: var(--muted); cursor: default; }
  .hierarchy-view :global(.crumb.current) { background: var(--surface); color: var(--ink); font-weight: 600; }
  .hierarchy-view :global(.crumb:not(.static):hover), .hierarchy-view :global(.crumb:not(.static):focus-visible) { background: var(--selection); text-decoration: underline; }
  .crumb-id { font-family: var(--mono-font); font-size: var(--fs-11); color: var(--quiet); }
  .reconcile-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .pill { display: inline-flex; align-items: center; gap: 4px; padding: 2px 8px; border-radius: var(--r-chip); background: var(--surface); color: var(--muted); font-size: var(--fs-11); font-weight: 500; white-space: nowrap; }
  .pill.ok { background: var(--success-tint); color: var(--success); }
  .pill.warn { background: var(--warning-tint); color: var(--warning); }

  .stage { border: 1px solid var(--line); border-radius: var(--r-control); background: var(--paper); padding: 6px; overflow: hidden; }
  svg { display: block; inline-size: 100%; block-size: auto; }
  .canvas-frame { fill: var(--surface); stroke: var(--line); }
  .mark { cursor: pointer; }
  .mark:hover rect, .mark:hover path { filter: brightness(1.06); }
  .mark:focus-visible { outline: none; }
  .mark:focus-visible rect, .mark:focus-visible path { stroke: var(--accent); stroke-width: 2.5; }
  .tile-label { fill: var(--control-white); font-size: var(--fs-11); font-weight: 600; pointer-events: none; font-family: var(--ui-font); }
  .tile-value { fill: var(--control-white); fill-opacity: 0.92; font-size: var(--fs-10); pointer-events: none; font-family: var(--ui-font); font-variant-numeric: tabular-nums; }
  .sector-label { fill: var(--control-white); font-size: var(--fs-10); font-weight: 600; pointer-events: none; font-family: var(--ui-font); }
  .hub-circle { fill: var(--paper); stroke: var(--line); stroke-width: 1.2; }
  .hub-value { fill: var(--ink); font-size: var(--fs-12); font-weight: 600; font-family: var(--ui-font); font-variant-numeric: tabular-nums; }
  .hub-sub { fill: var(--accent); font-size: var(--fs-10); font-weight: 600; font-family: var(--ui-font); }
  .center-hub.clickable { cursor: pointer; }
  .center-hub.clickable:hover .hub-circle, .center-hub.clickable:focus-visible .hub-circle { fill: var(--selection); stroke: var(--accent); }
  .center-hub:focus-visible { outline: none; }

  .inspector { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 12px; padding: 8px 10px; border-radius: var(--r-control); background: var(--surface); border: 1px solid var(--line); }
  .inspector-main { display: grid; gap: 4px; min-inline-size: 0; flex: 1 1 14rem; }
  .inspector-title { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: var(--fs-13); color: var(--ink); }
  .id-chip { display: inline-block; padding: 1px 6px; border-radius: var(--r-chip); background: var(--pill); color: var(--muted); font-family: var(--mono-font); font-size: var(--fs-11); font-weight: 500; }
  .inspector-facts { display: flex; flex-wrap: wrap; gap: 4px 12px; color: var(--muted); font-size: var(--fs-12); }
  .path-fact { overflow-wrap: anywhere; }
  .inspector-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .inspector-actions :global(button:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }

  .nodes-section { min-inline-size: 0; }
  summary { cursor: pointer; color: var(--accent); font-weight: 600; margin-block-end: 6px; }
  summary:focus-visible { text-decoration: underline; }
  .pager { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-block-end: 6px; color: var(--muted); }
  .pager span { margin-inline-end: auto; }
  .scroll { max-block-size: 16rem; overflow: auto; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--paper); }
  table { inline-size: 100%; border-spacing: 0; font-variant-numeric: tabular-nums; font-size: var(--fs-12); }
  th, td { padding: 5px 7px; text-align: start; border-block-end: 1px solid var(--line); }
  thead th { position: sticky; inset-block-start: 0; z-index: var(--z-sticky); background: var(--chrome); color: var(--muted); font-weight: 600; white-space: nowrap; }
  th.num, td.num { text-align: end; white-space: nowrap; }
  td.mono { font-family: var(--mono-font); font-size: var(--fs-11); color: var(--muted); white-space: nowrap; }
  tbody tr:hover { background: var(--hover); }
  tbody tr.selected { background: var(--selection); }
  .hierarchy-view :global(.row-btn) { display: inline-flex; flex-wrap: wrap; align-items: center; justify-content: start; gap: 5px; padding: 1px 4px; min-block-size: 22px; background: transparent; border: 0; color: var(--ink); font: inherit; font-weight: 500; text-align: start; white-space: normal; cursor: pointer; border-radius: var(--r-chip); }
  .hierarchy-view :global(.row-btn:hover), .hierarchy-view :global(.row-btn:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }
  .dup-tag { font-family: var(--mono-font); font-size: var(--fs-11); color: var(--accent); background: var(--accent-tint); padding: 0 5px; border-radius: var(--r-chip); }
  .kind-tag { font-size: var(--fs-11); color: var(--muted); background: var(--pill); padding: 0 5px; border-radius: var(--r-chip); font-weight: 500; }
  .hierarchy-view :global(.ref-link) { padding: 1px 4px; min-block-size: 22px; background: transparent; border: 0; color: var(--accent); font-family: var(--mono-font); font-size: var(--fs-11); text-decoration: underline; text-underline-offset: 2px; cursor: pointer; border-radius: var(--r-chip); }
  .hierarchy-view :global(.ref-link:hover), .hierarchy-view :global(.ref-link:focus-visible) { background: var(--selection); }
</style>
