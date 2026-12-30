import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, H, J, C, parseRange
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chart-hierarchy', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  H = await server.ssrLoadModule('/src/lib/spreadsheets/chartHierarchy.ts')
  J = await server.ssrLoadModule('/src/lib/spreadsheets/chartJobs.ts')
  C = await server.ssrLoadModule('/src/lib/spreadsheets/chart.ts')
  parseRange = (await server.ssrLoadModule('/src/lib/spreadsheets/refs.ts')).parseRange
})
after(async () => { await server?.close() })

function gridValue(table) {
  return (row, col) => {
    const raw = table[row]?.[col]
    if (raw === undefined || raw === '') return { kind: 'empty' }
    if (typeof raw === 'number') return { kind: 'number', num: raw }
    if (typeof raw === 'boolean') return { kind: 'bool', bool: raw }
    if (typeof raw === 'string' && raw.startsWith('#')) return { kind: 'error', text: raw }
    return { kind: 'text', text: String(raw) }
  }
}

test('hierarchy options normalize and validate all backend constraints', () => {
  assert.equal(H.isHierarchyChart('treemap'), true)
  assert.equal(H.isHierarchyChart('sunburst'), true)
  assert.equal(H.isHierarchyChart('pie'), false)

  assert.deepEqual(H.defaultHierarchyOptions(['A', 'B', 'C', 'D']), {
    id: 'A', parent: 'B', value: 'C', label: 'D', sort: 'source',
  })
  assert.deepEqual(H.defaultHierarchyOptions(['A', 'B']), {
    id: 'A', value: 'B', sort: 'source',
  })

  const cols = ['A', 'B', 'C', 'D']
  assert.equal(H.hierarchyProblem({ id: 'A', parent: 'B', value: 'C', label: 'D', sort: 'descending' }, cols), '')
  assert.equal(H.hierarchyProblem({ id: 'A', pathSep: '/', value: 'C' }, cols), '')
  assert.match(H.hierarchyProblem({ id: '', value: 'C' }, cols), /Node ID/)
  assert.match(H.hierarchyProblem({ id: 'A', value: '' }, cols), /Value/)
  assert.match(H.hierarchyProblem({ id: 'A', parent: 'B', pathSep: '/', value: 'C' }, cols), /Clear the Parent/)
  assert.match(H.hierarchyProblem({ id: 'A', parent: 'A', value: 'C' }, cols), /overlaps/)
  assert.match(H.hierarchyProblem({ id: 'A', value: 'E' }, cols, 'A1:D10'), /must be an uppercase column/)
  assert.match(H.hierarchyProblem({ id: 'A', value: 'C', sort: 'random' }, cols), /source, descending or ascending/)
  assert.match(H.hierarchyProblem({ id: 'A', value: 'C', pathSep: '/'.repeat(17) }, cols), /16 UTF-8 bytes/)
  assert.match(H.hierarchyProblem({ id: 'A', value: 'C', rootId: 'x'.repeat(257) }, cols), /256 UTF-8 bytes/)
})

test('local treemap & sunburst mirror Go reconciliation, repeated labels, zero values, and exact geometry', () => {
  const table = [
    ['ID', 'Parent', 'Value', 'Label'],
    ['root', '', 100, 'All Budget'],
    ['eng', 'root', '', 'Engineering'],
    ['eng-1', 'eng', 40, 'Core'],
    ['eng-2', 'eng', 20, 'މާލެ Platform'],
    ['ops', 'root', 40, 'Operations'],
    ['ops-1', 'ops', 40, 'Core'], // Repeated display name "Core" with distinct ID!
    ['ops-0', 'ops', 0, 'Archive'], // Zero-value leaf preserved!
  ]
  const range = parseRange('A1:D8')
  const opts = { id: 'A', parent: 'B', value: 'C', label: 'D', sort: 'descending' }

  const tm = H.buildLocalHierarchyPlot(range, gridValue(table), 'auto', 'treemap', opts)
  assert.equal(tm.problem, '')
  assert.equal(tm.header, true)
  assert.equal(tm.scene.summary.nodeCount, 7)
  assert.equal(tm.scene.summary.leafCount, 4)
  assert.equal(tm.scene.summary.totalValue, 100)
  assert.equal(tm.scene.summary.zeroCount, 1)

  // Verify repeated display labels are kept distinct by ID and flagged by duplicateLabelCounts.
  const dups = H.duplicateLabelCounts(tm.scene.nodes)
  assert.equal(dups.get('Core'), 2)
  assert.equal(dups.get('މާލެ Platform'), 1)

  // Verify exact area proportionality for every positive node in treemap.
  for (const n of tm.scene.nodes) {
    if (n.value > 0) {
      assert.ok(Math.abs(n.w * n.h - n.value / 100) <= 1e-12, `area conservation failed for ${n.id}`)
    } else {
      assert.equal(n.w * n.h, 0)
    }
  }
  const rects = H.treemapRects(tm.scene.nodes, { x: 0, y: 0, width: 600, height: 300 })
  assert.ok(rects.length > 0)

  // Verify sunburst angular span proportionality and path builder (including full 2pi root ring).
  const sb = H.buildLocalHierarchyPlot(range, gridValue(table), 'auto', 'sunburst', opts)
  assert.equal(sb.problem, '')
  for (const n of sb.scene.nodes) {
    const span = n.endAngle - n.startAngle
    assert.ok(Math.abs(span - 2 * Math.PI * (n.value / 100)) <= 1e-12, `angular conservation failed for ${n.id}`)
  }
  const sectors = H.sunburstSectors(sb.scene.nodes, 320, 180, 160)
  assert.ok(sectors.some(s => s.isFullRing && s.node.id === 'root'))
  assert.ok(sectors.every(s => s.path.length > 0))
})

test('drill-down breadcrumbs stay invariant across sort orders and path mode builds synthetic ancestors', () => {
  const table = [
    ['Path', 'Value', 'Label'],
    ['Asia/Maldives/މާލެ', 60, 'މާލެ'],
    ['Asia/Maldives/Addu', 25, 'Addu'],
    ['Asia/India/Kochi', 15, 'Kochi'],
  ]
  const range = parseRange('A1:C4')
  const bySource = H.buildLocalHierarchyPlot(range, gridValue(table), 'first', 'treemap', {
    id: 'A', pathSep: '/', value: 'B', label: 'C', sort: 'source', rootId: 'Asia/Maldives',
  })
  const byAsc = H.buildLocalHierarchyPlot(range, gridValue(table), 'first', 'treemap', {
    id: 'A', pathSep: '/', value: 'B', label: 'C', sort: 'ascending', rootId: 'Asia/Maldives',
  })
  const byDesc = H.buildLocalHierarchyPlot(range, gridValue(table), 'first', 'treemap', {
    id: 'A', pathSep: '/', value: 'B', label: 'C', sort: 'descending', rootId: 'Asia/Maldives',
  })

  assert.equal(bySource.problem, '')
  assert.equal(bySource.scene.summary.pathMode, true)
  assert.deepEqual(bySource.scene.summary.drillPath, ['Asia', 'Asia/Maldives'])
  assert.deepEqual(byAsc.scene.summary.drillPath, bySource.scene.summary.drillPath)
  assert.deepEqual(byDesc.scene.summary.drillPath, bySource.scene.summary.drillPath)

  // Child order changes with sort, while stable breadcrumb IDs stay identical.
  assert.deepEqual(byAsc.scene.nodes.filter(n => n.leaf).map(n => n.id), ['Asia/Maldives/Addu', 'Asia/Maldives/މާލެ'])
  assert.deepEqual(byDesc.scene.nodes.filter(n => n.leaf).map(n => n.id), ['Asia/Maldives/މާލެ', 'Asia/Maldives/Addu'])

  const lookup = new Map(bySource.allNodes.map(n => [n.id, n.label]))
  const crumbs = H.buildHierarchyBreadcrumbs(byDesc.scene.summary.drillPath, lookup)
  assert.deepEqual(crumbs, [
    { id: 'Asia', label: 'Asia', current: false },
    { id: 'Asia/Maldives', label: 'Maldives', current: true },
  ])
})

test('local hierarchy rejects parent mismatch, cycles, missing parents, duplicate IDs, and negatives', () => {
  const range = parseRange('A1:C4')
  const opts = { id: 'A', parent: 'B', value: 'C' }

  // Parent mismatch
  const mismatch = H.buildLocalHierarchyPlot(range, gridValue([
    ['ID', 'Parent', 'Val'],
    ['r', '', 50],
    ['a', 'r', 20],
    ['b', 'r', 10],
  ]), 'first', 'treemap', opts)
  assert.match(mismatch.problem, /does not match sum of children/)

  // Self-loop cycle
  const selfLoop = H.buildLocalHierarchyPlot(range, gridValue([
    ['ID', 'Parent', 'Val'],
    ['a', 'a', 10],
    ['b', '', 20],
    ['c', '', 30],
  ]), 'first', 'treemap', opts)
  assert.match(selfLoop.problem, /cycle detected/)

  // Multi-node cycle
  const multiCycle = H.buildLocalHierarchyPlot(range, gridValue([
    ['ID', 'Parent', 'Val'],
    ['a', 'b', 10],
    ['b', 'a', 20],
    ['c', '', 30],
  ]), 'first', 'treemap', opts)
  assert.match(multiCycle.problem, /cycle detected/)

  // Missing parent
  const missingParent = H.buildLocalHierarchyPlot(range, gridValue([
    ['ID', 'Parent', 'Val'],
    ['a', 'ghost', 10],
    ['b', '', 20],
    ['c', '', 30],
  ]), 'first', 'treemap', opts)
  assert.match(missingParent.problem, /missing parent/)

  // Duplicate ID
  const dup = H.buildLocalHierarchyPlot(range, gridValue([
    ['ID', 'Parent', 'Val'],
    ['a', '', 10],
    ['a', '', 20],
    ['c', '', 30],
  ]), 'first', 'treemap', opts)
  assert.match(dup.problem, /Duplicate hierarchy node ID/)

  // Negative value
  const neg = H.buildLocalHierarchyPlot(range, gridValue([
    ['ID', 'Parent', 'Val'],
    ['a', '', -5],
    ['b', '', 10],
    ['c', '', 20],
  ]), 'first', 'treemap', opts)
  assert.match(neg.problem, /nonnegative/)
})

test('ChartJobClient and loadHierarchyScene stitch multi-page hierarchy scenes and reject malformed pages', async () => {
  const summary = {
    kind: 'sunburst', nodeCount: 3, leafCount: 2, rootCount: 1, maxDepth: 1, totalValue: 10, sort: 'source',
  }
  const nodes = [
    { id: 'r', label: 'Root', ref: 'A2', depth: 0, value: 10, share: 1, leaf: false, path: ['r'], startAngle: 0, endAngle: Math.PI * 2, innerR: 0.18, outerR: 0.59 },
    { id: 'a', parentId: 'r', label: 'A', ref: 'A3', depth: 1, value: 6, share: 0.6, leaf: true, path: ['r', 'a'], startAngle: 0, endAngle: Math.PI * 1.2, innerR: 0.59, outerR: 1 },
    { id: 'b', parentId: 'r', label: 'B', ref: 'A4', depth: 1, value: 4, share: 0.4, leaf: true, path: ['r', 'b'], startAngle: Math.PI * 1.2, endAngle: Math.PI * 2, innerR: 0.59, outerR: 1 },
  ]
  const cancellable = value => Object.assign(Promise.resolve(value), { cancel() {} })
  const bridge = {
    OpenChartJob: req => cancellable({
      id: req.id, version: req.version, sheet: req.sheet, handle: 'h1', expiresAt: Date.now() + 60_000,
      profile: { range: 'A1:C4', fingerprint: 'fp', summary: 'ok', rows: 3, series: 3, header: true, cells: 12, included: 2, excluded: {}, fields: [], hierarchy: summary },
    }),
    ReadChartPage: () => cancellable(null),
    ReleaseChartJob: () => cancellable(undefined),
    ReadChartHierarchyPage: req => {
      if (req.offset === 0) {
        return cancellable({ sequence: req.sequence, offset: 0, nextOffset: 2, totalItems: 3, summary, nodes: nodes.slice(0, 2) })
      }
      return cancellable({ sequence: req.sequence, offset: 2, nextOffset: null, totalItems: 3, summary, nodes: nodes.slice(2) })
    },
  }
  const client = new J.ChartJobClient(bridge)
  await client.open({ id: 'doc1', version: 1, sheet: 'Sheet1', chartId: 'c1' })
  const progress = []
  const scene = await client.hierarchyScene({ onProgress: (loaded, total) => progress.push([loaded, total]) })
  assert.equal(scene.kind, 'sunburst')
  assert.equal(scene.nodes.length, 3)
  assert.deepEqual(progress, [[2, 3], [3, 3]])

  // Sequence mismatch rejected
  await assert.rejects(() => H.loadHierarchyScene(async (offset) => ({
    sequence: 99, offset, nextOffset: null, totalItems: 1, summary, nodes: [nodes[0]],
  })), /sequence mismatch/)

  // Summary via chart.ts chartData & chartSummary
  const data = C.chartData(parseRange('A1:C4'), gridValue([
    ['ID', 'Parent', 'Value'],
    ['r', '', 10],
    ['a', 'r', 6],
    ['b', 'r', 4],
  ]), 'first', 'treemap', false, undefined, { hierarchy: { id: 'A', parent: 'B', value: 'C', sort: 'source' } })
  assert.equal(data.problem, '')
  assert.match(C.chartSummary(data, 'treemap'), /3 nodes · 2 leaves · Total 10/)
})
