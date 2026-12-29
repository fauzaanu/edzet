import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server, G, Jobs, ChartMod, GraphFields, parseRange

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chart-graph', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [
      {
        name: 'stub-edzet-runtime',
        enforce: 'pre',
        resolveId(id) {
          if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime'
        },
        load(id) {
          if (id === '\0edzet-runtime') {
            return 'export class RuntimeError extends Error {}; export const Call = { ByName: async () => [], RuntimeError }; export class CancellablePromise extends Promise { cancel() {} }; export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }; export const Browser = { OpenURL: async () => undefined }; export const Clipboard = { SetText: async () => true, Text: async () => "" }; export const isDesktopRuntime = () => false'
          }
        },
      },
      svelte(),
    ],
  })
  G = await server.ssrLoadModule('/src/lib/spreadsheets/chartGraph.ts')
  Jobs = await server.ssrLoadModule('/src/lib/spreadsheets/chartJobs.ts')
  ChartMod = await server.ssrLoadModule('/src/lib/spreadsheets/chart.ts')
  GraphFields = await server.ssrLoadModule('/src/lib/spreadsheets/GraphFields.svelte')
  parseRange = (await server.ssrLoadModule('/src/lib/spreadsheets/refs.ts')).parseRange
})

after(async () => {
  await server?.close()
})

function gridReader(cells) {
  return (row, col) => {
    const colLetters = (c => {
      let s = ''
      for (let n = c + 1; n > 0; n = Math.floor((n - 1) / 26)) {
        s = String.fromCharCode(65 + ((n - 1) % 26)) + s
      }
      return s
    })(col)
    const ref = colLetters + (row + 1)
    const raw = cells[ref]
    if (raw === undefined || raw === '') return { kind: 'empty' }
    if (typeof raw === 'number') return { kind: 'number', num: raw }
    if (typeof raw === 'boolean') return { kind: 'bool', bool: raw }
    if (typeof raw === 'string' && raw.startsWith('#')) return { kind: 'error', text: raw }
    return { kind: 'text', text: String(raw) }
  }
}

test('isGraphChart recognizes exactly network, sankey, alluvial and chord', () => {
  for (const kind of ['network', 'sankey', 'alluvial', 'chord']) {
    assert.equal(G.isGraphChart(kind), true)
  }
  for (const kind of ['column', 'line', 'pie', 'radar', 'stock', 'histogram', '']) {
    assert.equal(G.isGraphChart(kind), false)
  }
})

test('defaultGraphOptions and normalizeGraphOptions enforce per-family contracts', () => {
  assert.deepEqual(G.defaultGraphOptions('network', ['A', 'B', 'C']), {
    source: 'A',
    target: 'B',
    weight: 'C',
    layout: 'force',
  })
  assert.deepEqual(G.defaultGraphOptions('alluvial', ['A', 'B', 'C', 'D']), {
    stages: ['A', 'B', 'C'],
    weight: 'D',
  })

  // Strips disallowed fields for alluvial
  assert.deepEqual(
    G.normalizeGraphOptions('alluvial', {
      source: 'A',
      target: 'B',
      stages: ['A', 'B', ''],
      weight: 'C',
      nodeRange: 'E1:F4',
      layout: 'force',
      seed: 9,
      iterations: 50,
      directed: true,
    }),
    { stages: ['A', 'B'], weight: 'C' },
  )

  // Radial/packed network strips iterations; empty nodeRange strips nodeSheet/nodeId/nodeLabel
  assert.deepEqual(
    G.normalizeGraphOptions('network', {
      source: 'A',
      target: 'B',
      layout: 'radial',
      seed: 42,
      iterations: 100,
      directed: true,
      nodeRange: '',
      nodeSheet: 'Nodes',
      nodeId: 'A',
      nodeLabel: 'B',
    }),
    { source: 'A', target: 'B', layout: 'radial', seed: 42, directed: true },
  )

  // Sankey strips directed/layout/seed/iterations, keeps nodeRange fields
  assert.deepEqual(
    G.normalizeGraphOptions('sankey', {
      source: 'A',
      target: 'B',
      weight: 'C',
      layout: 'force',
      seed: 1,
      iterations: 20,
      directed: true,
      nodeRange: 'E1:F5',
      nodeSheet: 'Meta',
      nodeId: 'E',
      nodeLabel: 'F',
    }),
    {
      source: 'A',
      target: 'B',
      weight: 'C',
      nodeRange: 'E1:F5',
      nodeSheet: 'Meta',
      nodeId: 'E',
      nodeLabel: 'F',
    },
  )

  // Chord keeps directed and strips layout/seed/iterations
  assert.deepEqual(
    G.normalizeGraphOptions('chord', {
      source: 'A',
      target: 'B',
      weight: 'C',
      layout: 'packed',
      directed: true,
    }),
    { source: 'A', target: 'B', weight: 'C', directed: true },
  )
})

test('graphProblem validates roles, overlaps, iterations, seed, stages and nodeRange', () => {
  const cols = ['A', 'B', 'C', 'D']
  assert.equal(G.graphProblem('network', { source: 'A', target: 'B', layout: 'force', iterations: 64, seed: 7 }, cols), '')
  assert.equal(G.graphProblem('network', { source: 'A', target: 'B', layout: 'radial', iterations: 0 }, cols), '')
  assert.match(G.graphProblem('network', { source: 'A', target: 'B', layout: 'radial', iterations: 10 }, cols), /radial or packed/)
  assert.match(G.graphProblem('network', { source: 'A', target: 'B', layout: 'force', iterations: 201 }, cols), /200/)
  assert.match(G.graphProblem('network', { source: 'A', target: 'B', seed: -1 }, cols), /Seed/)
  assert.match(G.graphProblem('network', { source: 'A', target: 'A' }, cols), /both source and target/)
  assert.match(G.graphProblem('network', { source: 'a', target: 'B' }, cols), /uppercase/)
  assert.match(G.graphProblem('network', { source: 'A', target: 'E' }, cols), /inside the selected range/)

  assert.match(G.graphProblem('sankey', { source: 'A', target: 'B' }, cols), /require a weight/)
  assert.match(G.graphProblem('sankey', { source: 'A', target: 'B', weight: 'C', directed: true }, cols), /network and chord/)
  assert.equal(G.graphProblem('chord', { source: 'A', target: 'B', weight: 'C', directed: true }, cols), '')

  assert.equal(G.graphProblem('alluvial', { stages: ['A', 'B', 'C'], weight: 'D' }, cols), '')
  assert.match(G.graphProblem('alluvial', { stages: ['A'], weight: 'D' }, cols), /2 to 64/)
  assert.match(G.graphProblem('alluvial', { stages: ['A', 'B'], weight: 'B' }, cols), /both stage 2 and weight/)
  assert.match(G.graphProblem('alluvial', { stages: ['A', 'B'], weight: 'C', nodeRange: 'E1:F3' }, cols), /not supported/)

  // Node table rules
  assert.equal(
    G.graphProblem('network', { source: 'A', target: 'B', nodeRange: 'E1:F5', nodeSheet: 'Nodes', nodeId: 'E', nodeLabel: 'F' }, cols, ['Edges', 'Nodes']),
    '',
  )
  assert.match(G.graphProblem('network', { source: 'A', target: 'B', nodeSheet: 'Nodes' }, cols), /require a node range/)
  assert.match(G.graphProblem('network', { source: 'A', target: 'B', nodeRange: 'E1:E5,G1:G5' }, cols), /contiguous/)
  assert.match(G.graphProblem('network', { source: 'A', target: 'B', nodeRange: 'E1:F5', nodeId: 'E', nodeLabel: 'E' }, cols), /distinct/)
  assert.match(G.graphProblem('network', { source: 'A', target: 'B', nodeRange: 'E1:F5', nodeSheet: 'Missing' }, cols, ['Edges']), /No sheet named/)
})

test('loadGraphScene merges multi-page network, flow and chord scenes and reports progress', async () => {
  const summary = {
    kind: 'network',
    nodeCount: 3,
    edgeCount: 2,
    totalWeight: 15,
    isolatedCount: 1,
    layout: 'force',
    seed: 7,
    iterations: 64,
    directed: true,
  }
  const pages = [
    {
      sequence: 1,
      offset: 0,
      nextOffset: 2,
      totalItems: 5,
      summary,
      networkNodes: [
        { id: 'A', label: 'Alpha', ref: 'E2', in: 0, out: 10, degree: 1, x: 0.2, y: 0.3 },
        { id: 'B', label: 'Beta', ref: 'E3', in: 10, out: 5, degree: 2, x: 0.6, y: 0.5 },
      ],
    },
    {
      sequence: 2,
      offset: 2,
      nextOffset: 4,
      totalItems: 5,
      summary,
      networkNodes: [
        { id: 'C', label: 'Isolated', ref: 'E4', in: 0, out: 0, degree: 0, x: 0.85, y: 0.2 },
      ],
      networkEdges: [
        { id: 'row:2', source: 'A', target: 'B', weight: 10, ref: 'A2', control1: { x: 0.3, y: 0.35 }, control2: { x: 0.5, y: 0.45 } },
      ],
    },
    {
      sequence: 3,
      offset: 4,
      totalItems: 5,
      summary,
      networkEdges: [
        { id: 'row:3', source: 'B', target: 'A', weight: 5, ref: 'A3', control1: { x: 0.5, y: 0.55 }, control2: { x: 0.3, y: 0.4 } },
      ],
    },
  ]

  const progress = []
  const scene = await G.loadGraphScene(
    async (offset, sequence) => {
      const page = pages.find(p => p.offset === offset)
      assert.equal(sequence, page.sequence)
      return page
    },
    { onProgress: (loaded, total) => progress.push([loaded, total]) },
  )
  assert.equal(scene.kind, 'network')
  assert.equal(scene.networkNodes.length, 3)
  assert.equal(scene.networkEdges.length, 2)
  assert.equal(scene.summary.isolatedCount, 1)
  assert.deepEqual(progress, [[2, 5], [4, 5], [5, 5]])

  // Multi-page alluvial with stageNames
  const flowSummary = { kind: 'alluvial', nodeCount: 2, edgeCount: 1, totalWeight: 12, isolatedCount: 0, stageCount: 2 }
  const flowScene = await G.loadGraphScene(async (offset, seq) => {
    if (offset === 0) {
      return {
        sequence: seq,
        offset: 0,
        nextOffset: 2,
        totalItems: 3,
        summary: flowSummary,
        stageNames: ['Source Stage', 'Outcome'],
        flowNodes: [
          { id: '00:X', label: 'X', ref: 'A2', in: 0, out: 12, degree: 1, stage: 0, x: 0, span: { start: 0, end: 1 }, difference: -12, imbalanced: false },
          { id: '01:Y', label: 'Y', ref: 'B2', in: 12, out: 0, degree: 1, stage: 1, x: 1, span: { start: 0, end: 1 }, difference: 12, imbalanced: false },
        ],
      }
    }
    return {
      sequence: seq,
      offset: 2,
      totalItems: 3,
      summary: flowSummary,
      stageNames: ['Source Stage', 'Outcome'],
      flowLinks: [
        { id: 'r2:00', source: '00:X', target: '01:Y', weight: 12, ref: 'A2', from: { start: 0, end: 1 }, to: { start: 0, end: 1 } },
      ],
    }
  })
  assert.deepEqual(flowScene.stageNames, ['Source Stage', 'Outcome'])
  assert.equal(flowScene.flowNodes.length, 2)
  assert.equal(flowScene.flowLinks.length, 1)
})

test('loadGraphScene rejects stale sequence, stalled offset, overflow and cancels cleanly on abort', async () => {
  const baseSummary = { kind: 'chord', nodeCount: 2, edgeCount: 1, totalWeight: 10, isolatedCount: 0, directed: true }
  const sectorA = { id: 'A', label: 'A', ref: 'A2', in: 0, out: 10, degree: 1, arc: { start: 0, end: 3 } }
  const sectorB = { id: 'B', label: 'B', ref: 'B2', in: 10, out: 0, degree: 1, arc: { start: 3.1, end: 6.1 } }

  // Stale sequence
  await assert.rejects(
    G.loadGraphScene(async () => ({
      sequence: 99, offset: 0, nextOffset: 1, totalItems: 3, summary: baseSummary, chordSectors: [sectorA],
    })),
    /Stale graph scene page sequence/,
  )

  // Stalled offset (empty page while offset < totalItems)
  await assert.rejects(
    G.loadGraphScene(async (_offset, seq) => ({
      sequence: seq, offset: 0, nextOffset: 0, totalItems: 3, summary: baseSummary, chordSectors: [],
    })),
    /stalled/,
  )

  // Non-monotonic nextOffset
  await assert.rejects(
    G.loadGraphScene(async (_offset, seq) => ({
      sequence: seq, offset: 0, nextOffset: 2, totalItems: 3, summary: baseSummary, chordSectors: [sectorA],
    })),
    /Invalid next graph scene page offset/,
  )

  // Overflow totalItems
  await assert.rejects(
    G.loadGraphScene(async (_offset, seq) => ({
      sequence: seq, offset: 0, totalItems: 1, summary: baseSummary, chordSectors: [sectorA, sectorB],
    })),
    /Invalid graph scene bounds/,
  )

  // Abort mid-paging cancels cleanly and resolves to undefined
  const ac = new AbortController()
  let calls = 0
  const aborted = await G.loadGraphScene(
    async (offset, seq) => {
      calls++
      if (offset === 0) {
        ac.abort()
        return { sequence: seq, offset: 0, nextOffset: 1, totalItems: 3, summary: baseSummary, chordSectors: [sectorA] }
      }
      throw new Error('should not fetch second page after abort')
    },
    { signal: ac.signal },
  )
  assert.equal(aborted, undefined)
  assert.equal(calls, 1)
})

test('ChartJobClient.graphScene pages through ReadChartGraphPage and cancels on close or superseded open', async () => {
  const opens = []
  const graphPages = []
  const releases = []
  function deferred(request) {
    const entry = { request, cancelled: 0 }
    entry.promise = new Promise((resolve, reject) => Object.assign(entry, { resolve, reject }))
    entry.promise.cancel = () => { entry.cancelled++ }
    return entry
  }

  const client = new Jobs.ChartJobClient({
    OpenChartJob(req) { opens.push(deferred(req)); return opens.at(-1).promise },
    ReadChartPage() { throw new Error('unused') },
    ReadChartGraphPage(req) { graphPages.push(deferred(req)); return graphPages.at(-1).promise },
    async ReleaseChartJob(req) { releases.push(req) },
  })

  const input = { id: 'doc', version: 3, sheet: 'Graph', spec: { id: 'g1', type: 'chord', range: 'A1:C4', graph: { source: 'A', target: 'B', weight: 'C' } } }
  const openP = client.open(input)
  const summary = { kind: 'chord', nodeCount: 2, edgeCount: 1, totalWeight: 8, isolatedCount: 0, directed: false }
  opens[0].resolve({
    id: 'doc', version: 3, handle: 'h1', sheet: 'Graph', expiresAt: Date.now() + 60000,
    profile: { rows: 3, graph: summary },
  })
  await openP

  const sceneP = client.graphScene()
  assert.equal(graphPages.length, 1)
  assert.deepEqual(graphPages[0].request, { id: 'doc', version: 3, handle: 'h1', sequence: 1, offset: 0 })
  graphPages[0].resolve({
    sequence: 1, offset: 0, nextOffset: 2, totalItems: 3, summary,
    chordSectors: [
      { id: 'A', ref: 'A2', in: 0, out: 8, degree: 1, arc: { start: 0, end: 3.1 } },
      { id: 'B', ref: 'B2', in: 8, out: 0, degree: 1, arc: { start: 3.13, end: 6.23 } },
    ],
  })
  await new Promise(r => setTimeout(r, 0))
  assert.equal(graphPages.length, 2)
  assert.deepEqual(graphPages[1].request, { id: 'doc', version: 3, handle: 'h1', sequence: 2, offset: 2 })
  graphPages[1].resolve({
    sequence: 2, offset: 2, totalItems: 3, summary,
    chordRibbons: [
      { id: 'row:2', source: 'A', target: 'B', weight: 8, ref: 'A2', from: { start: 0, end: 3.1 }, to: { start: 3.13, end: 6.23 } },
    ],
  })
  const scene = await sceneP
  assert.equal(scene.chordSectors.length, 2)
  assert.equal(scene.chordRibbons.length, 1)

  // Close cancels in-flight graph page and releases handle
  const inflight = client.graphScene()
  assert.equal(graphPages.length, 3)
  await client.close()
  assert.equal(graphPages[2].cancelled, 1)
  graphPages[2].reject(new Error('cancelled'))
  assert.equal(await inflight, undefined)
  assert.deepEqual(releases, [{ id: 'doc', version: 3, handle: 'h1' }])
})

test('local preview builds sankey with imbalance disclosure, network with isolated node, alluvial with repeated labels and chord with self-loop', () => {
  // 1. Sankey with parallel links, zero-weight link, and explicit 3-unit imbalance (no synthetic links!)
  const sankeyCells = {
    A1: 'From', B1: 'To', C1: 'Amount',
    A2: 'Budget', B2: 'Hub', C2: 10,
    A3: 'Hub', B3: 'Ops', C3: 4,
    A4: 'Hub', B4: 'Ops', C4: 3,
    A5: 'Hub', B5: 'Archive', C5: 0,
  }
  const sankeyData = ChartMod.chartData(
    parseRange('A1:C5'),
    gridReader(sankeyCells),
    'auto',
    'sankey',
    false,
    () => false,
    { graph: { source: 'A', target: 'B', weight: 'C' } },
  )
  assert.equal(sankeyData.problem, '')
  assert.equal(sankeyData.graph.scene.summary.imbalancedCount, 1)
  assert.equal(sankeyData.graph.scene.flowLinks.length, 4) // no synthetic links added
  const hub = sankeyData.graph.scene.flowNodes.find(n => n.id === 'Hub')
  assert.equal(hub.in, 10)
  assert.equal(hub.out, 7)
  assert.equal(hub.difference, 3)
  assert.equal(hub.imbalanced, true)
  const zeroRibbon = G.flowRibbonPath(0, 1, { start: 0, end: 0 }, { start: 0, end: 0 }, 0, x => x * 100, y => y * 100, 12)
  assert.equal(zeroRibbon.dashed, true)

  // 2. Network with explicit NodeRange containing an isolated node + directed arrow geometry
  const netCells = {
    A1: 'Src', B1: 'Dst', C1: 'W', E1: 'ID', F1: 'Name',
    A2: 'n1', B2: 'n2', C2: 5, E2: 'n1', F2: 'މާލެ',
    A3: 'n2', B3: 'n1', C3: 2, E3: 'n2', F3: 'އައްޑޫ',
    E4: 'n3', F4: 'Isolated Island',
  }
  const netData = ChartMod.chartData(
    parseRange('A1:C3'),
    gridReader(netCells),
    'auto',
    'network',
    false,
    () => false,
    { graph: { source: 'A', target: 'B', weight: 'C', nodeRange: 'E1:F4', nodeId: 'E', nodeLabel: 'F', layout: 'force', seed: 7, directed: true } },
  )
  assert.equal(netData.problem, '')
  assert.equal(netData.graph.scene.summary.nodeCount, 3)
  assert.equal(netData.graph.scene.summary.isolatedCount, 1)
  const iso = netData.graph.scene.networkNodes.find(n => n.id === 'n3')
  assert.equal(iso.degree, 0)
  assert.equal(iso.label, 'Isolated Island')
  const edge0 = netData.graph.scene.networkEdges[0]
  const src0 = netData.graph.scene.networkNodes.find(n => n.id === edge0.source)
  const dst0 = netData.graph.scene.networkNodes.find(n => n.id === edge0.target)
  const arrowPts = G.networkArrowPoints(src0, dst0, edge0.control1, edge0.control2, 8, u => u * 300, v => v * 300)
  assert.equal(arrowPts.split(' ').length, 3)

  // 3. Alluvial with repeated labels across stages + Thaana labels
  const alluvialCells = {
    A1: 'Q1', B1: 'Q2', C1: 'Count',
    A2: 'މާލެ', B2: 'މާލެ', C2: 14,
    A3: 'މާލެ', B3: 'ހުޅުމާލެ', C3: 6,
  }
  const alluvialData = ChartMod.chartData(
    parseRange('A1:C3'),
    gridReader(alluvialCells),
    'auto',
    'alluvial',
    false,
    () => false,
    { graph: { stages: ['A', 'B'], weight: 'C' } },
  )
  assert.equal(alluvialData.problem, '')
  assert.deepEqual(alluvialData.graph.scene.stageNames, ['Q1', 'Q2'])
  assert.equal(alluvialData.graph.scene.flowNodes.length, 3) // 00:މާލެ, 01:މާލެ, 01:ހުޅުމާލެ

  // 4. Chord directed asymmetric + self-loop geometry
  const chordCells = {
    A1: 'From', B1: 'To', C1: 'Flow',
    A2: 'North', B2: 'South', C2: 12,
    A3: 'South', B3: 'North', C3: 4,
    A4: 'North', B4: 'North', C4: 3,
  }
  const chordData = ChartMod.chartData(
    parseRange('A1:C4'),
    gridReader(chordCells),
    'auto',
    'chord',
    false,
    () => false,
    { graph: { source: 'A', target: 'B', weight: 'C', directed: true } },
  )
  assert.equal(chordData.problem, '')
  assert.equal(chordData.graph.scene.chordRibbons.length, 3)
  const selfLoop = chordData.graph.scene.chordRibbons.find(r => r.source === 'North' && r.target === 'North')
  const loopGeom = G.chordRibbonGeometry(selfLoop, true, 280, 195, 117)
  assert.equal(loopGeom.dashed, false)
  assert.ok(loopGeom.d.includes('C'))
  assert.equal(loopGeom.tipPoints.split(' ').length, 3)
})

test('graphDraft preserves bindings across compatible graph types and initializes alluvial stages', () => {
  const cols = [{ column: 'A', name: 'Src' }, { column: 'B', name: 'Dst' }, { column: 'C', name: 'W' }]
  const net = GraphFields.graphDraft('network', null, cols)
  assert.deepEqual(net, { source: 'A', target: 'B', weight: 'C', layout: 'force' })
  const chord = GraphFields.graphDraft('chord', { ...net, directed: true, seed: 5 }, cols)
  assert.deepEqual(chord, { source: 'A', target: 'B', weight: 'C', directed: true })
  const alluvial = GraphFields.graphDraft('alluvial', chord, cols)
  assert.deepEqual(alluvial, { stages: ['A', 'B'], weight: 'C' })
})
