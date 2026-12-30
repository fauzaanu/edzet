import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, W, parseRange
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chart-structure', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  W = await server.ssrLoadModule('/src/lib/spreadsheets/workbook.ts')
  parseRange = (await server.ssrLoadModule('/src/lib/spreadsheets/refs.ts')).parseRange
})
after(async () => { await server?.close() })

const point = column => ({ column, category: 'މާލެ', color: '#146B8C' })
function book(type, range = 'A1:C4', points = [point('B')]) {
  const data = W.newSheet('Data', true)
  data.cells = { A1: 'Place', A2: 'East', A3: 'މާލެ', A4: 'West', B2: '6', B3: '4', B4: '8', C3: '1' }
  data.charts.push({ id: 'places', type, range, theme: 'ocean', points })
  return { active: 0, sheets: [data] }
}
const chart = wb => wb.sheets[0].charts[0]

test('point category survives sorting, row insertion, removal and reopen without rebinding to a row', () => {
  for (const type of ['column', 'horizontal', 'pie', 'doughnut']) {
    const wb = book(type)
    W.sortRange(wb, 0, parseRange('A1:C4'), 1, true, cell => ({ kind: 'number', num: Number(wb.sheets[0].cells['B' + (cell.row + 1)]) }), true)
    assert.equal(wb.sheets[0].cells.A2, 'މާލެ')
    W.shiftCells(wb, 0, 'row', 1, 2)
    assert.equal(wb.sheets[0].cells.A4, 'މާލެ')
    assert.equal(chart(wb).range, 'A1:C6')
    assert.deepEqual(chart(wb).points, [point('B')])
    W.shiftCells(wb, 0, 'row', 3, -1)
    assert.equal(wb.sheets[0].cells.A4, 'East')
    assert.deepEqual(chart(JSON.parse(JSON.stringify(wb))).points, [point('B')])
  }
})

test('point styles shift independently of series styles and drop only the deleted value', () => {
  for (const type of ['column', 'horizontal']) {
    const wb = book(type, 'A1:C4', [point('B'), point('C')])
    W.shiftCells(wb, 0, 'col', 1, 2)
    assert.deepEqual(chart(wb).points, [point('D'), point('E')])
    assert.equal(wb.sheets[0].cells.D3, '4')
    assert.equal(wb.sheets[0].cells.E3, '1')
    W.shiftCells(wb, 0, 'col', 3, -1)
    assert.deepEqual(chart(wb).points, [point('D')])
    assert.equal(wb.sheets[0].cells.D3, '1')
    assert.equal(chart(wb).theme, 'ocean')
  }
})

test('styled rings skip inserted weights, rejoin adjacent spans and reject a deleted dependency', () => {
  for (const type of ['pie', 'doughnut']) {
    const wb = book(type)
    W.shiftCells(wb, 0, 'col', 1, 2)
    assert.equal(chart(wb).range, 'A1:A4,D1:E4')
    assert.deepEqual(chart(wb).points, [point('D')])
    W.shiftCells(wb, 0, 'col', 1, -2)
    assert.equal(chart(wb).range, 'A1:C4')
    assert.deepEqual(chart(wb).points, [point('B')])
    W.shiftCells(wb, 0, 'col', 1, -1)
    assert.equal(chart(wb).range, '#REF!')
  }
})

test('a deleted category never promotes another field to a color key and undo restores the original chart', () => {
  for (const type of ['column', 'horizontal', 'pie', 'doughnut']) {
    const wb = book(type)
    const edit = W.structural(wb, draft => W.shiftCells(draft, 0, 'col', 0, -1))
    assert.equal(chart(edit.wb).range, '#REF!')
    const restored = W.applyPatch(edit.wb, edit.patch, false)
    assert.deepEqual(restored, wb)
    assert.equal(chart(W.applyPatch(restored, edit.patch, true)).range, '#REF!')
    const single = book(type, 'A1:B4')
    W.shiftCells(single, 0, 'col', 1, -1)
    assert.equal(chart(single).range, '#REF!')
  }
})

test('disjoint spans shift across Z, keep matching series styles and survive a JSON round trip', () => {
  const wb = book('column', 'A1:A4,Z1:AA4', [point('Z'), point('AA')])
  wb.sheets[0].charts.push({
    id: 'secondary', type: 'combo', range: chart(wb).range,
    series: [{ column: 'AA', color: '#112233' }],
  })
  W.shiftCells(wb, 0, 'col', 24, 1)
  assert.equal(chart(wb).range, 'A1:A4,AA1:AB4')
  assert.deepEqual(chart(wb).points, [point('AA'), point('AB')])
  assert.deepEqual(wb.sheets[0].charts[1].series, [{ column: 'AB', color: '#112233' }])
  const copy = JSON.parse(JSON.stringify(wb))
  W.shiftCells(copy, 0, 'col', 1, -25)
  assert.equal(chart(copy).range, 'A1:C4')
  assert.deepEqual(chart(copy).points, [point('B'), point('C')])
  assert.equal(copy.sheets[0].charts[1].series[0].column, 'C')
})

function linkedBook() {
  const wb = book('column')
  const dashboard = W.newSheet('Dashboard')
  dashboard.charts = [
    { id: 'remote', type: 'column', sourceSheet: 'DATA', range: 'A1:A4,C1:D4', points: [point('D')] },
    { id: 'local', type: 'line', range: 'B1:C4' },
  ]
  const report = W.newSheet('Report')
  report.charts = [
    { id: 'xy', type: 'bubble', sourceSheet: 'Data', range: 'A1:C4' },
    { id: 'summary', type: 'combo', sourceSheet: 'Dashboard', range: 'A1:C4', series: [{ column: 'C', mark: 'line' }] },
  ]
  wb.sheets.push(dashboard, report)
  return wb
}

test('structural edits follow the source across owners, including disjoint spans, styles and XY roles', () => {
  const wb = linkedBook()
  const [data, dashboard, report] = wb.sheets
  W.shiftCells(wb, 1, 'col', 0, 1)
  assert.equal(dashboard.charts[0].range, 'A1:A4,C1:D4')
  assert.deepEqual(dashboard.charts[0].points, [point('D')])
  assert.equal(dashboard.charts[1].range, 'C1:D4')
  assert.equal(report.charts[1].range, 'B1:D4')
  assert.equal(report.charts[1].series[0].column, 'D')
  W.shiftCells(wb, 0, 'row', 2, 1)
  W.shiftCells(wb, 0, 'col', 1, 1)
  assert.equal(data.charts[0].range, 'A1:D5')
  assert.equal(dashboard.charts[0].range, 'A1:A5,D1:E5')
  assert.deepEqual(dashboard.charts[0].points, [point('E')])
  assert.equal(dashboard.charts[1].range, 'C1:D4')
  assert.equal(report.charts[0].range, 'A1:D5')
  assert.deepEqual(report.charts[0].series, [{ xColumn: 'A', column: 'C', sizeColumn: 'D' }])
  W.shiftCells(wb, 0, 'col', 3, -1)
  assert.equal(report.charts[0].range, '#REF!')
  assert.equal(dashboard.charts[0].range, 'A1:A5,D1:D5')
  assert.deepEqual(dashboard.charts[0].points, [point('D')])
})

test('renames, tab moves and cloning preserve explicit links and keep implicit sources local', () => {
  const original = linkedBook()
  const wb = W.cloneWorkbook(original)
  const [data, dashboard, report] = wb.sheets
  // An explicit self-reference is still bound to Data when copied.
  const named = { ...data.charts[0], id: 'explicit', sourceSheet: 'Data' }
  W.saveChart(data, named, false)
  W.saveChart(report, structuredClone(named), false)
  W.saveChart(report, structuredClone(data.charts[0]), false)
  W.renameSheet(wb, 0, "މާލެ 2026's data")
  assert.equal(data.charts[0].sourceSheet, undefined)
  assert.equal(data.charts[1].sourceSheet, data.name)
  assert.equal(dashboard.charts[0].sourceSheet, data.name)
  assert.equal(report.charts[0].sourceSheet, data.name)
  assert.equal(report.charts[2].sourceSheet, data.name)
  assert.equal(report.charts[3].sourceSheet, undefined)
  assert.equal(original.sheets[1].charts[0].sourceSheet, 'DATA')
  W.moveSheet(wb, 0, 2)
  W.shiftCells(wb, 2, 'col', 0, 1)
  assert.equal(report.charts[2].range, 'B1:D4')
  assert.equal(report.charts[3].range, 'A1:C4')
  assert.equal(report.charts[1].sourceSheet, 'Dashboard')
  W.shiftCells(wb, 1, 'row', 0, 1)
  assert.equal(report.charts[2].range, 'B1:D4')
  assert.equal(report.charts[3].range, 'A2:C5')
})

test('deletion severs links through undo, redo, reopening and same-name recreation', () => {
  const wb = linkedBook()
  assert.equal(W.deleteSheet(wb, wb.sheets.length), false)
  const { wb: removed, patch } = W.structural(wb, draft => W.deleteSheet(draft, 0))
  const restored = W.applyPatch(removed, patch, false)
  assert.deepEqual(restored, wb)
  const copy = JSON.parse(JSON.stringify(W.applyPatch(restored, patch, true)))
  const [dashboard, report] = copy.sheets
  for (const linked of [dashboard.charts[0], report.charts[0]]) {
    assert.equal(linked.range, '#REF!')
    assert.equal(linked.sourceSheet, undefined)
  }
  assert.deepEqual(dashboard.charts[0].points, [point('D')])
  assert.deepEqual(dashboard.charts[1], wb.sheets[1].charts[1])
  assert.deepEqual(report.charts[1], wb.sheets[2].charts[1])
  const replacement = W.addSheet(copy, 'Data')
  W.shiftCells(copy, replacement, 'col', 0, 1)
  W.renameSheet(copy, replacement, 'Unrelated')
  W.shiftCells(copy, 0, 'row', 0, 1)
  assert.equal(dashboard.charts[0].range, '#REF!')
  assert.equal(report.charts[0].range, '#REF!')
  assert.equal(dashboard.charts[0].sourceSheet, undefined)
  assert.equal(dashboard.charts[1].range, 'B2:C5')
})

test('row-oriented sheets shift ranges by physical axis and preserve observations after deleting fixed headers', () => {
  const wb = linkedBook()
  const dashboard = wb.sheets[1]
  dashboard.charts[0] = {
    id: 'remote', type: 'line', sourceSheet: 'Data', range: 'C7:H9', headers: 'first', orientation: 'rows', spacing: 'elapsed',
  }
  const read = () => dashboard.charts[0]
  W.shiftCells(wb, 1, 'row', 0, 2)
  assert.equal(read().range, 'C7:H9')
  W.shiftCells(wb, 0, 'row', 0, 2)
  assert.equal(read().range, 'C9:H11')
  W.shiftCells(wb, 0, 'col', 4, 1)
  assert.equal(read().range, 'C9:I11')
  W.shiftCells(wb, 0, 'col', 2, -1)
  assert.equal(read().range, 'C9:H11')
  assert.equal(read().headers, 'none')
  W.shiftCells(wb, 0, 'row', 9, -1)
  assert.equal(read().range, 'C9:H10')
  W.shiftCells(wb, 0, 'row', 9, -1)
  assert.equal(read().range, '#REF!')
})

test('deleting a label row or the only value row leaves a repairable row chart', () => {
  for (const type of ['column', 'horizontal', 'line', 'area', 'step', 'pie', 'doughnut']) {
    const wb = book(type, 'C7:H9', [])
    chart(wb).orientation = 'rows'
    for (const [at, count] of [[6, -1], [7, -2]]) {
      const edit = W.structural(wb, draft => W.shiftCells(draft, 0, 'row', at, count))
      assert.equal(chart(edit.wb).range, '#REF!', type)
      assert.deepEqual(W.applyPatch(edit.wb, edit.patch, false), wb)
    }
    chart(wb).range = 'C7:H7'
    W.shiftCells(wb, 0, 'row', 6, 1)
    assert.equal(chart(wb).range, 'C8:H8')
    W.shiftCells(wb, 0, 'row', 7, -1)
    assert.equal(chart(wb).range, '#REF!')
  }
})

test('ring weights stay bound without point colors and row rings reject unrepresentable gaps', () => {
  for (const type of ['pie', 'doughnut']) {
    for (const count of [-1, 1]) {
      const wb = book(type, 'C7:H9', [])
      chart(wb).orientation = 'rows'
      W.shiftCells(wb, 0, 'row', 7, count)
      assert.equal(chart(wb).range, '#REF!')
    }
    const wb = book(type, 'B2:D6', [])
    W.shiftCells(wb, 0, 'col', 2, 1)
    assert.equal(chart(wb).range, 'B2:B6,D2:E6')
    W.shiftCells(wb, 0, 'col', 3, -1)
    assert.equal(chart(wb).range, '#REF!')
    chart(wb).range = 'B2:B6'
    W.shiftCells(wb, 0, 'col', 0, 1)
    assert.equal(chart(wb).range, 'C2:C6')
  }
})

test('stacked and elapsed charts never promote replacement labels after structural deletion', () => {
  for (const options of [{ stacking: 'stacked' }, { stacking: 'percent' }, { spacing: 'elapsed' }]) {
    const wb = book('line', 'B2:D6', [])
    Object.assign(chart(wb), options)
    W.shiftCells(wb, 0, 'col', 1, -1)
    assert.equal(chart(wb).range, '#REF!')
  }
})

test('saved analysis fields follow structural edits and never inherit a deleted field’s replacement', () => {
  const wb = book('column')
  const sheet = wb.sheets[0]
  sheet.analyses = [{ id: 'sales', range: 'A1:C4', headers: 'first', groups: ['A'], columns: ['B'], values: ['C'],
    dateBins: { B: 'year' }, calculations: [{ name: 'net', left: 'C', right: 'B', op: 'subtract' }] }]
  W.shiftCells(wb, 0, 'col', 1, 2)
  const [recipe] = sheet.analyses
  assert.equal(recipe.range, 'A1:E4')
  assert.deepEqual(recipe.values, ['E'])
  assert.deepEqual(recipe.columns, ['D'])
  assert.deepEqual(recipe.dateBins, { D: 'year' })
  assert.deepEqual(recipe.calculations[0], { name: 'net', left: 'E', right: 'D', op: 'subtract' })
  W.shiftCells(wb, 0, 'row', 0, -1)
  assert.equal(sheet.analyses[0].headers, 'none')
  W.shiftCells(wb, 0, 'col', 3, -1)
  assert.equal(sheet.analyses[0].range, '#REF!')
  assert.deepEqual(sheet.analyses[0].columns, ['D'])
})

test('subtotal references track inserted fields, source sorts and deleted records across tabs', () => {
  const wb = book('waterfall','A1:B4',[])
  const src = wb.sheets[0]
  const owner = W.newSheet('Report',false)
  wb.sheets.push(owner)
  owner.charts = [{ ...src.charts.pop(), sourceSheet: src.name, subtotals: ['B3'], headers: 'first' }]
  const current = () => owner.charts[0]
  W.sortRange(wb,0,parseRange('A1:B4'),1,true,cell=>({kind:'number',num:Number(src.cells['B'+(cell.row+1)])}),true)
  assert.deepEqual(current().subtotals,['B2'])
  W.shiftCells(wb,0,'col',1,1)
  assert.equal(current().range,'A1:A4,C1:C4')
  assert.deepEqual(current().subtotals,['C2'])
  W.shiftCells(wb,0,'row',1,1)
  assert.deepEqual(current().subtotals,['C3'])
  W.shiftCells(wb,0,'row',2,-1)
  assert.deepEqual(current().subtotals,[])
  W.shiftCells(wb,0,'col',2,-1)
  assert.equal(current().range,'#REF!')
})

test('stock roles retain identity across inserted columns and fail closed when a mapped field disappears', () => {
  const wb = book('stock','A1:F5',[])
  const market = { volume: 'B', low: 'C', close: 'D', high: 'E', open: 'F', candles: true }
  Object.assign(chart(wb), { market, headers: 'first' })
  W.shiftCells(wb,0,'col',3,2)
  assert.deepEqual(chart(wb).market,{ ...market, close:'F', high:'G', open:'H' })
  assert.equal(chart(wb).range,'A1:C5,F1:H5')
  W.shiftCells(wb,0,'row',0,-1)
  assert.equal(chart(wb).range,'A1:C4,F1:H4')
  assert.equal(chart(wb).headers,'none')
  W.shiftCells(wb,0,'col',1,-1)
  assert.equal(chart(wb).range,'#REF!')
})

test('model factors, interactions and offsets move with predictor columns', () => {
  const wb = book('column')
  const sheet = wb.sheets[0]
  sheet.analyses = [{ id: 'rate', method: 'model', range: 'A1:D6', values: ['A','B','C'],
    model: { family: 'poisson', factors: { C: 'Base' }, interactions: [{ left: 'B', right: 'C' }], offset: 'D' } }]
  W.shiftCells(wb,0,'col',2,2)
  assert.deepEqual(sheet.analyses[0].model,{ family: 'poisson', factors: { E: 'Base' }, interactions: [{ left: 'B', right: 'E' }], offset: 'F' })
  W.shiftCells(wb,0,'col',5,-1)
  assert.equal(sheet.analyses[0].range,'#REF!')
})

test('graph chart roles, alluvial stages and same-sheet node tables track column and row edits', () => {
  const wb = book('network', 'A1:C5', [])
  chart(wb).headers = 'first'
  chart(wb).graph = {
    source: 'A', target: 'B', weight: 'C',
    nodeRange: 'E1:F4', nodeId: 'E', nodeLabel: 'F',
    layout: 'force', seed: 7, directed: true,
  }
  wb.sheets[0].charts.push({
    id: 'alluvial-1', type: 'alluvial', range: 'A1:D5', headers: 'first',
    graph: { stages: ['A', 'B', 'C'], weight: 'D' },
  })
  // Insert 2 columns at B -> B->D, C->E, D->F, E1:F4->G1:H4
  W.shiftCells(wb, 0, 'col', 1, 2)
  assert.equal(chart(wb).range, 'A1:E5')
  assert.deepEqual(chart(wb).graph, {
    source: 'A', target: 'D', weight: 'E',
    nodeRange: 'G1:H4', nodeId: 'G', nodeLabel: 'H',
    layout: 'force', seed: 7, directed: true,
  })
  assert.equal(wb.sheets[0].charts[1].range, 'A1:F5')
  assert.deepEqual(wb.sheets[0].charts[1].graph, { stages: ['A', 'D', 'E'], weight: 'F' })

  // Deleting an unused inserted column (col B) shifts roles back cleanly
  W.shiftCells(wb, 0, 'col', 1, -1)
  assert.equal(chart(wb).range, 'A1:D5')
  assert.equal(chart(wb).graph.target, 'C')
  assert.equal(chart(wb).graph.weight, 'D')
  assert.equal(chart(wb).graph.nodeRange, 'F1:G4')
  assert.equal(chart(wb).graph.nodeId, 'F')
  assert.equal(chart(wb).graph.nodeLabel, 'G')
  assert.deepEqual(wb.sheets[0].charts[1].graph, { stages: ['A', 'C', 'D'], weight: 'E' })

  // Deleting the fixed header row switches headers to none
  W.shiftCells(wb, 0, 'row', 0, -1)
  assert.equal(chart(wb).headers, 'none')
  assert.equal(wb.sheets[0].charts[1].headers, 'none')

  // Deleting a required bound column (target C) breaks network & alluvial stage 2, undo restores
  const edit = W.structural(wb, draft => W.shiftCells(draft, 0, 'col', 2, -1))
  assert.equal(chart(edit.wb).range, '#REF!')
  assert.equal(edit.wb.sheets[0].charts[1].range, '#REF!')
  assert.deepEqual(W.applyPatch(edit.wb, edit.patch, false), wb)
})

test('graph nodeSheet follows cross-sheet shifts, renames and fails closed on sheet deletion', () => {
  const edges = W.newSheet('Edges')
  const nodes = W.newSheet('Nodes')
  const dash = W.newSheet('Dashboard')
  dash.charts = [{
    id: 'sankey-cross',
    type: 'sankey',
    sourceSheet: 'Edges',
    range: 'A1:C5',
    graph: { source: 'A', target: 'B', weight: 'C', nodeSheet: 'Nodes', nodeRange: 'B1:C6', nodeId: 'B', nodeLabel: 'C' },
  }]
  const wb = { active: 2, sheets: [edges, nodes, dash] }
  const read = () => wb.sheets.find(s => s.name === 'Dashboard').charts[0]

  // Shift columns on Nodes -> moves only nodeRange/nodeId/nodeLabel
  W.shiftCells(wb, 1, 'col', 0, 1)
  assert.equal(read().range, 'A1:C5')
  assert.equal(read().graph.nodeRange, 'C1:D6')
  assert.equal(read().graph.nodeId, 'C')
  assert.equal(read().graph.nodeLabel, 'D')

  // Rename Nodes and Edges -> updates both nodeSheet and sourceSheet
  W.renameSheet(wb, 1, 'Entities')
  W.renameSheet(wb, 0, 'Flows')
  assert.equal(read().sourceSheet, 'Flows')
  assert.equal(read().graph.nodeSheet, 'Entities')

  // Deleting the bound nodeLabel column (D = col 3) on Entities breaks the chart
  const colDel = W.structural(wb, draft => W.shiftCells(draft, 1, 'col', 3, -1))
  assert.equal(colDel.wb.sheets[2].charts[0].range, '#REF!')
  assert.deepEqual(W.applyPatch(colDel.wb, colDel.patch, false), wb)

  // Deleting Entities sheet severs nodeSheet permanently even if recreated
  const del = W.structural(wb, draft => W.deleteSheet(draft, 1))
  assert.equal(del.wb.sheets[1].charts[0].range, '#REF!')
  assert.equal(del.wb.sheets[1].charts[0].graph.nodeSheet, undefined)
  const recreated = W.addSheet(del.wb, 'Entities')
  W.shiftCells(del.wb, recreated, 'col', 0, 1)
  assert.equal(del.wb.sheets[1].charts[0].range, '#REF!')
  assert.deepEqual(W.applyPatch(del.wb, del.patch, false), wb)
})

test('map chart role bindings follow column/row edits and fail closed to #REF! when a bound column disappears', () => {
  const wb = book('geomap', 'A1:D5', [])
  chart(wb).headers = 'first'
  chart(wb).map = {
    preset: 'edzet-islands-v1',
    key: 'A',
    value: 'B',
    category: 'C',
    label: 'D',
    zoom: 5,
    centerLon: 73.2,
    centerLat: 3.2,
  }
  wb.sheets[0].charts.push(
    {
      id: 'markers-1',
      type: 'markermap',
      range: 'A1:E5',
      headers: 'first',
      map: { preset: 'edzet-islands-v1', lat: 'A', lon: 'B', value: 'C', size: 'D', label: 'E', clusterRadius: 14 },
    },
    {
      id: 'arcs-keys',
      type: 'arcmap',
      range: 'A1:C5',
      headers: 'first',
      map: { preset: 'edzet-regions-v1', fromKey: 'A', toKey: 'B', weight: 'C', directed: true },
    },
    {
      id: 'arcs-coords',
      type: 'arcmap',
      range: 'A1:E5',
      headers: 'first',
      map: { fromLat: 'A', fromLon: 'B', toLat: 'C', toLon: 'D', weight: 'E', directed: true },
    },
  )

  // Insert 2 columns at B -> B..E shift to D..G
  W.shiftCells(wb, 0, 'col', 1, 2)
  assert.equal(chart(wb).range, 'A1:F5')
  assert.deepEqual(chart(wb).map, {
    preset: 'edzet-islands-v1',
    key: 'A',
    value: 'D',
    category: 'E',
    label: 'F',
    zoom: 5,
    centerLon: 73.2,
    centerLat: 3.2,
  })
  assert.deepEqual(wb.sheets[0].charts[1].map, {
    preset: 'edzet-islands-v1',
    lat: 'A',
    lon: 'D',
    value: 'E',
    size: 'F',
    label: 'G',
    clusterRadius: 14,
  })
  assert.deepEqual(wb.sheets[0].charts[2].map, {
    preset: 'edzet-regions-v1',
    fromKey: 'A',
    toKey: 'D',
    weight: 'E',
    directed: true,
  })
  assert.deepEqual(wb.sheets[0].charts[3].map, {
    fromLat: 'A',
    fromLon: 'D',
    toLat: 'E',
    toLon: 'F',
    weight: 'G',
    directed: true,
  })

  // Delete an unused inserted column (col B = index 1) -> roles shift back cleanly
  W.shiftCells(wb, 0, 'col', 1, -1)
  assert.equal(chart(wb).range, 'A1:E5')
  assert.equal(chart(wb).map.value, 'C')
  assert.equal(wb.sheets[0].charts[1].map.lon, 'C')
  assert.equal(wb.sheets[0].charts[2].map.toKey, 'C')
  assert.equal(wb.sheets[0].charts[3].map.fromLon, 'C')

  // Deleting fixed header row updates headers to none
  W.shiftCells(wb, 0, 'row', 0, -1)
  assert.equal(chart(wb).headers, 'none')
  assert.equal(wb.sheets[0].charts[1].headers, 'none')

  // Deleting bound column A (key / lat / fromKey / fromLat) fails closed to #REF! and undo restores
  const edit = W.structural(wb, draft => W.shiftCells(draft, 0, 'col', 0, -1))
  for (const ch of edit.wb.sheets[0].charts) {
    assert.equal(ch.range, '#REF!', ch.id)
  }
  assert.deepEqual(W.applyPatch(edit.wb, edit.patch, false), wb)
})

test('hierarchy chart role bindings and hypothesis pairId follow column/row edits and fail closed to #REF!', () => {
  const wb = book('treemap', 'A1:D6', [])
  chart(wb).headers = 'first'
  chart(wb).hierarchy = {
    id: 'A',
    parent: 'B',
    value: 'C',
    label: 'D',
    sort: 'descending',
    rootId: 'root-1',
  }
  wb.sheets[0].charts.push({
    id: 'sunburst-path',
    type: 'sunburst',
    range: 'A1:C6',
    headers: 'first',
    hierarchy: { id: 'A', pathSep: '/', value: 'B', label: 'C', sort: 'source' },
  })
  wb.sheets[0].analyses = [{
    id: 'paired-1',
    schema: 1,
    method: 'hypothesis',
    range: 'A1:D6',
    headers: 'first',
    groups: ['B'],
    values: ['C'],
    inference: { test: 'paired_t', alternative: 'two.sided', adjust: 'none', alpha: 0.05, pairId: 'A' },
  }]

  // Insert 2 columns at B -> B->D, C->E, D->F; A stays A
  W.shiftCells(wb, 0, 'col', 1, 2)
  assert.equal(chart(wb).range, 'A1:F6')
  assert.deepEqual(chart(wb).hierarchy, {
    id: 'A', parent: 'D', value: 'E', label: 'F', sort: 'descending', rootId: 'root-1',
  })
  assert.equal(wb.sheets[0].charts[1].range, 'A1:E6')
  assert.deepEqual(wb.sheets[0].charts[1].hierarchy, {
    id: 'A', pathSep: '/', value: 'D', label: 'E', sort: 'source',
  })
  assert.equal(wb.sheets[0].analyses[0].range, 'A1:F6')
  assert.deepEqual(wb.sheets[0].analyses[0].groups, ['D'])
  assert.deepEqual(wb.sheets[0].analyses[0].values, ['E'])
  assert.equal(wb.sheets[0].analyses[0].inference.pairId, 'A')

  // Deleting fixed header row flips headers to none
  W.shiftCells(wb, 0, 'row', 0, -1)
  assert.equal(chart(wb).headers, 'none')
  assert.equal(wb.sheets[0].charts[1].headers, 'none')
  assert.equal(wb.sheets[0].analyses[0].headers, 'none')

  // Deleting bound column A (id / pairId) fails closed to #REF! and undo restores cleanly
  const edit = W.structural(wb, draft => W.shiftCells(draft, 0, 'col', 0, -1))
  assert.equal(edit.wb.sheets[0].charts[0].range, '#REF!')
  assert.equal(edit.wb.sheets[0].charts[1].range, '#REF!')
  assert.equal(edit.wb.sheets[0].analyses[0].range, '#REF!')
  assert.deepEqual(W.applyPatch(edit.wb, edit.patch, false), wb)
})

test('specialist analysis bindings (multivariate.groupFold, survival time/event, mixed.group) shift on column edits and fail closed on delete', () => {
  const wb = book('column', 'A1:E10', [])
  const sheet = wb.sheets[0]
  sheet.analyses = [
    {
      id: 'cls-1', schema: 1, method: 'multivariate', range: 'A1:E10', headers: 'first',
      values: ['A', 'B', 'C'],
      multivariate: { task: 'classify', folds: 5, seed: 1, groupFold: 'D' },
    },
    {
      id: 'km-1', schema: 1, method: 'survival', range: 'A1:E10', headers: 'first',
      groups: ['C'], values: [],
      survival: { task: 'kaplan_meier', time: 'A', event: 'B', alpha: 0.05 },
    },
    {
      id: 'cox-1', schema: 1, method: 'survival', range: 'A1:E10', headers: 'first',
      values: ['C', 'D'],
      survival: { task: 'cox', time: 'A', event: 'B', ties: 'efron', alpha: 0.05 },
    },
    {
      id: 'lmm-1', schema: 1, method: 'mixed', range: 'A1:E10', headers: 'first',
      groups: ['B'], values: ['C', 'D'],
      mixed: { estimator: 'reml', group: 'B', alpha: 0.05 },
    },
  ]

  // Insert 2 columns at B (index 1) -> A stays A; B->D, C->E, D->F, E->G
  W.shiftCells(wb, 0, 'col', 1, 2)
  assert.equal(sheet.analyses[0].range, 'A1:G10')
  assert.deepEqual(sheet.analyses[0].values, ['A', 'D', 'E'])
  assert.equal(sheet.analyses[0].multivariate.groupFold, 'F')

  assert.equal(sheet.analyses[1].range, 'A1:G10')
  assert.deepEqual(sheet.analyses[1].groups, ['E'])
  assert.equal(sheet.analyses[1].survival.time, 'A')
  assert.equal(sheet.analyses[1].survival.event, 'D')

  assert.equal(sheet.analyses[2].range, 'A1:G10')
  assert.deepEqual(sheet.analyses[2].values, ['E', 'F'])
  assert.equal(sheet.analyses[2].survival.time, 'A')
  assert.equal(sheet.analyses[2].survival.event, 'D')

  assert.equal(sheet.analyses[3].range, 'A1:G10')
  assert.deepEqual(sheet.analyses[3].groups, ['D'])
  assert.deepEqual(sheet.analyses[3].values, ['E', 'F'])
  assert.equal(sheet.analyses[3].mixed.group, 'D')

  // Deleting an unused inserted column (B = index 1) shifts all roles back by 1
  W.shiftCells(wb, 0, 'col', 1, -1)
  assert.equal(sheet.analyses[0].multivariate.groupFold, 'E')
  assert.equal(sheet.analyses[1].survival.event, 'C')
  assert.equal(sheet.analyses[2].survival.event, 'C')
  assert.equal(sheet.analyses[3].mixed.group, 'C')

  // Deleting bound column E (index 4: groupFold / cox covariate / lmm predictor) fails closed on affected specs and preserves unaffected KM
  const delE = W.structural(wb, draft => W.shiftCells(draft, 0, 'col', 4, -1))
  assert.equal(delE.wb.sheets[0].analyses[0].range, '#REF!')
  assert.equal(delE.wb.sheets[0].analyses[1].range, 'A1:E10') // KM uses A, C, D only
  assert.equal(delE.wb.sheets[0].analyses[2].range, '#REF!')
  assert.equal(delE.wb.sheets[0].analyses[3].range, '#REF!')
  assert.deepEqual(W.applyPatch(delE.wb, delE.patch, false), wb)

  // Deleting bound column C (index 2: survival.event & mixed.group) fails closed on KM, Cox, and LMM
  const delC = W.structural(wb, draft => W.shiftCells(draft, 0, 'col', 2, -1))
  assert.equal(delC.wb.sheets[0].analyses[1].range, '#REF!')
  assert.equal(delC.wb.sheets[0].analyses[2].range, '#REF!')
  assert.equal(delC.wb.sheets[0].analyses[3].range, '#REF!')
  assert.deepEqual(W.applyPatch(delC.wb, delC.patch, false), wb)
})
