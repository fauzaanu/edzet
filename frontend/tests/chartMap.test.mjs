import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server, M, Jobs, ChartMod, MapFields, parseRange

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chart-map', import.meta.url)),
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
  M = await server.ssrLoadModule('/src/lib/spreadsheets/chartMap.ts')
  Jobs = await server.ssrLoadModule('/src/lib/spreadsheets/chartJobs.ts')
  ChartMod = await server.ssrLoadModule('/src/lib/spreadsheets/chart.ts')
  MapFields = await server.ssrLoadModule('/src/lib/spreadsheets/MapFields.svelte')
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

test('isMapChart recognizes geomap, markermap and arcmap only', () => {
  for (const kind of ['geomap', 'markermap', 'arcmap']) {
    assert.equal(M.isMapChart(kind), true)
  }
  for (const kind of ['column', 'line', 'network', 'sankey', 'chord', '']) {
    assert.equal(M.isMapChart(kind), false)
  }
})

test('defaultMapOptions, normalizeMapOptions and mapDraft enforce per-family contracts', () => {
  assert.deepEqual(M.defaultMapOptions('geomap', ['A', 'B']), {
    preset: 'edzet-islands-v1',
    key: 'A',
    value: 'B',
    projection: 'equirectangular',
    scaleMode: 'continuous',
  })

  // geomap strips marker/arc options
  assert.deepEqual(
    M.normalizeMapOptions('geomap', {
      preset: 'edzet-islands-v1',
      key: 'A',
      value: 'B',
      lat: 'C',
      lon: 'D',
      fromKey: 'A',
      toKey: 'B',
      directed: true,
      clusterRadius: 16,
      zoom: 5,
      centerLon: 73.2,
      centerLat: 3.2,
    }),
    {
      preset: 'edzet-islands-v1',
      key: 'A',
      value: 'B',
      zoom: 5,
      centerLon: 73.2,
      centerLat: 3.2,
    },
  )

  // markermap keeps clusterRadius & size, strips arc options
  assert.deepEqual(
    M.normalizeMapOptions('markermap', {
      preset: 'edzet-regions-v1',
      lat: 'A',
      lon: 'B',
      size: 'C',
      clusterRadius: 18,
      fromKey: 'A',
      directed: true,
    }),
    {
      preset: 'edzet-regions-v1',
      lat: 'A',
      lon: 'B',
      size: 'C',
      clusterRadius: 18,
    },
  )

  // arcmap keeps directed & weight, strips marker/geomap options
  assert.deepEqual(
    M.normalizeMapOptions('arcmap', {
      preset: 'edzet-regions-v1',
      fromKey: 'A',
      toKey: 'B',
      weight: 'C',
      directed: true,
      key: 'A',
      clusterRadius: 10,
    }),
    {
      preset: 'edzet-regions-v1',
      fromKey: 'A',
      toKey: 'B',
      weight: 'C',
      directed: true,
    },
  )

  // mapDraft preserves camera & preset across map families
  const cols = [
    { column: 'A', name: 'ID' },
    { column: 'B', name: 'Val' },
    { column: 'C', name: 'Weight' },
  ]
  const geo = MapFields.mapDraft('geomap', { preset: 'edzet-regions-v1', zoom: 3, centerLon: 20, key: 'A', value: 'B' }, cols)
  assert.equal(geo.preset, 'edzet-regions-v1')
  assert.equal(geo.zoom, 3)
  const arc = MapFields.mapDraft('arcmap', geo, cols)
  assert.equal(arc.preset, 'edzet-regions-v1')
  assert.equal(arc.zoom, 3)
  assert.equal(arc.fromKey, 'A')
  assert.equal(arc.toKey, 'B')
})

test('validateMapAssetPath and mapProblem validate offline paths, camera bounds, projections and role bindings', () => {
  // Asset path traversal & safety checks
  assert.equal(M.validateMapAssetPath('maps/islands.geojson'), '')
  assert.equal(M.validateMapAssetPath('data/world.json'), '')
  assert.match(M.validateMapAssetPath('../secret.geojson'), /\.\./)
  assert.match(M.validateMapAssetPath('/etc/passwd.geojson'), /project-relative/)
  assert.match(M.validateMapAssetPath('https://example.com/a.geojson'), /project-relative/)
  assert.match(M.validateMapAssetPath('C:\\maps\\a.geojson'), /project-relative/)
  assert.match(M.validateMapAssetPath('maps/a.txt'), /\.geojson or \.json/)

  const cols = ['A', 'B', 'C', 'D', 'E']
  assert.equal(M.mapProblem('geomap', 'A1:E10', { preset: 'edzet-islands-v1', key: 'A', value: 'B', projection: 'mercator', zoom: 8, centerLon: 73.2, centerLat: 4.1, tolerance: 0.5, scaleMode: 'diverging' }), '')
  assert.match(M.mapProblem('geomap', cols, { preset: 'edzet-islands-v1', assetPath: 'maps/a.geojson', key: 'A' }), /not both/)
  assert.match(M.mapProblem('geomap', cols, { preset: 'unknown-v9', key: 'A' }), /Unknown offline map preset/)
  assert.match(M.mapProblem('geomap', cols, { preset: 'edzet-islands-v1', key: 'A', zoom: 23 }), /0 and 22/)
  assert.match(M.mapProblem('geomap', cols, { preset: 'edzet-islands-v1', key: 'A', centerLon: 181 }), /-180 and 180/)
  assert.match(M.mapProblem('geomap', cols, { preset: 'edzet-islands-v1', key: 'A', centerLat: -91 }), /-90 and 90/)
  assert.match(M.mapProblem('geomap', cols, { preset: 'edzet-islands-v1', key: 'A', tolerance: 9 }), /0 and 8/)
  assert.match(M.mapProblem('geomap', cols, { preset: 'edzet-islands-v1', key: 'A', projection: 'robinson' }), /equirectangular or mercator/)
  assert.match(M.mapProblem('geomap', cols, { preset: 'edzet-islands-v1', key: 'A', scaleMode: 'quantile' }), /continuous, diverging or categorical/)
  assert.match(M.mapProblem('geomap', cols, { preset: 'edzet-islands-v1', key: 'A', value: 'A' }), /both key and value/)
  assert.match(M.mapProblem('geomap', cols, { preset: 'edzet-islands-v1', key: 'A', assetHash: 'abc' }), /64-character/)

  // markermap XOR coords vs key & clusterRadius
  assert.equal(M.mapProblem('markermap', cols, { lat: 'A', lon: 'B', value: 'C', clusterRadius: 16 }), '')
  assert.equal(M.mapProblem('markermap', cols, { preset: 'edzet-islands-v1', key: 'A', size: 'B' }), '')
  assert.match(M.mapProblem('markermap', cols, { lat: 'A', lon: 'B', key: 'C' }), /either Lat and Lon/)
  assert.match(M.mapProblem('markermap', cols, { key: 'A' }), /require an offline preset/)
  assert.match(M.mapProblem('markermap', cols, { lat: 'A', lon: 'B', clusterRadius: 200 }), /0 and 128/)

  // arcmap XOR coords vs keys
  assert.equal(M.mapProblem('arcmap', cols, { fromLat: 'A', fromLon: 'B', toLat: 'C', toLon: 'D', weight: 'E', directed: true }), '')
  assert.equal(M.mapProblem('arcmap', cols, { preset: 'edzet-regions-v1', fromKey: 'A', toKey: 'B', weight: 'C' }), '')
  assert.match(M.mapProblem('arcmap', cols, { fromKey: 'A', toKey: 'B' }), /require an offline preset/)
  assert.match(M.mapProblem('arcmap', cols, { preset: 'edzet-regions-v1', fromKey: 'A', toKey: 'A' }), /both from key and to key/)
})

test('loadMapScene reassembles chunked multi-ring polygons, streams diagnostics and rejects invalid pages', async () => {
  const summary = {
    kind: 'geomap',
    projection: 'equirectangular',
    width: 720,
    height: 420,
    centerLon: 73.2,
    centerLat: 3.5,
    zoom: 6,
    tolerance: 0,
    scaleMode: 'continuous',
    preset: 'edzet-islands-v1',
    datasetVersion: '1',
    attribution: 'Edzet synthetic island archipelago fixture v1',
    featureCount: 2,
    matchedCount: 1,
    unmatchedRowCount: 1,
    diagnosticCount: 1,
    diagnostics: [{ code: 'unmatched-row', id: '999', indices: [1], refs: ['A3'] }],
  }

  // Ring 0 split across 2 point chunks + Ring 1 (lagoon hole) in 3rd chunk + 1 normal mark + 1 diagnostic = 5 paged items
  const pages = [
    {
      sequence: 1,
      offset: 0,
      nextOffset: 2,
      totalItems: 5,
      summary,
      marks: [
        {
          feature: 0, part: 0, kind: 'Polygon', id: '001', name: 'ރަށް A', row: 0, ref: 'A2', hasValue: true, value: 42,
          paths: [[{ x: 10, y: 10 }, { x: 80, y: 10 }]],
          pathOffset: 0, pointOffset: 0, pointTotal: 4, continued: true,
        },
        {
          feature: 0, part: 0, kind: 'Polygon', id: '001', name: 'ރަށް A', row: 0, ref: 'A2', hasValue: true, value: 42,
          paths: [[{ x: 80, y: 60 }, { x: 10, y: 60 }]],
          pathOffset: 0, pointOffset: 2, pointTotal: 4, continued: true,
        },
      ],
    },
    {
      sequence: 2,
      offset: 2,
      nextOffset: 4,
      totalItems: 5,
      summary: { ...summary, diagnostics: undefined },
      marks: [
        {
          feature: 0, part: 0, kind: 'Polygon', id: '001', name: 'ރަށް A', row: 0, ref: 'A2', hasValue: true, value: 42,
          paths: [[{ x: 30, y: 25 }, { x: 50, y: 25 }, { x: 50, y: 40 }, { x: 30, y: 25 }]],
          pathOffset: 1, pointOffset: 0, pointTotal: 4, continued: false,
        },
        {
          feature: 1, part: 0, kind: 'Polygon', id: '006', name: 'Tiny Reef ކުޑަ', row: -1, tiny: true,
          locator: { x: 200, y: 150 },
          paths: [[{ x: 200, y: 150 }, { x: 200.4, y: 150 }, { x: 200.4, y: 150.4 }, { x: 200, y: 150 }]],
        },
      ],
    },
    {
      sequence: 3,
      offset: 4,
      totalItems: 5,
      summary: { ...summary, diagnostics: undefined },
      diagnostics: [{ code: 'unmatched-row', id: '999', indices: [1], refs: ['A3'] }],
    },
  ]

  const progress = []
  const scene = await M.loadMapScene(
    async (offset, seq) => {
      const p = pages.find(item => item.offset === offset)
      assert.equal(seq, p.sequence)
      return p
    },
    { onProgress: (loaded, total) => progress.push([loaded, total]) },
  )

  assert.equal(scene.kind, 'geomap')
  assert.equal(scene.marks.length, 2)
  assert.equal(scene.marks[0].paths.length, 2) // outer ring + inner lagoon hole
  assert.equal(scene.marks[0].paths[0].length, 4) // 2 + 2 reassembled points
  assert.equal(scene.marks[0].paths[1].length, 4) // hole ring
  assert.equal(scene.marks[0].continued, undefined)
  assert.equal(scene.marks[1].tiny, true)
  assert.equal(scene.diagnostics.length, 1)
  assert.equal(scene.diagnostics[0].id, '999')
  assert.deepEqual(progress, [[2, 5], [4, 5], [5, 5]])

  // Reject stale sequence
  await assert.rejects(
    M.loadMapScene(async () => ({ ...pages[0], sequence: 99 })),
    /Stale map scene page sequence/,
  )
  // Reject stalled offset (0 items when offset < totalItems)
  await assert.rejects(
    M.loadMapScene(async (_off, seq) => ({ sequence: seq, offset: 0, nextOffset: 0, totalItems: 3, summary })),
    /stalled/,
  )
  // Reject incomplete chunked polygon at EOF
  await assert.rejects(
    M.loadMapScene(async (_off, seq) => ({
      sequence: seq, offset: 0, totalItems: 1, summary,
      marks: [pages[0].marks[0]],
    })),
    /incomplete chunked polygon/,
  )

  // Clean abort mid-paging
  const ac = new AbortController()
  let calls = 0
  const aborted = await M.loadMapScene(
    async (offset, seq) => {
      calls++
      if (offset === 0) {
        ac.abort()
        return { ...pages[0], sequence: seq }
      }
      throw new Error('should not fetch next page after abort')
    },
    { signal: ac.signal },
  )
  assert.equal(aborted, undefined)
  assert.equal(calls, 1)
})

test('ChartJobClient.mapScene streams ReadChartMapPage and cancels cleanly on close', async () => {
  const opens = []
  const mapPages = []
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
    ReadChartMapPage(req) { mapPages.push(deferred(req)); return mapPages.at(-1).promise },
    async ReleaseChartJob(req) { releases.push(req) },
  })

  const summary = {
    kind: 'markermap', projection: 'equirectangular', width: 720, height: 420,
    centerLon: 73, centerLat: 4, zoom: 5, tolerance: 0, featureCount: 0, matchedCount: 2,
    markerCount: 2, markerClusterCount: 1, datasetVersion: '1', attribution: 'Workbook WGS84 coordinates',
  }
  const openP = client.open({
    id: 'doc', version: 2, sheet: 'Islands',
    spec: { id: 'm1', type: 'markermap', range: 'A1:C4', map: { lat: 'A', lon: 'B', label: 'C' } },
  })
  opens[0].resolve({ id: 'doc', version: 2, handle: 'mh1', sheet: 'Islands', expiresAt: Date.now() + 60000, profile: { rows: 2, map: summary } })
  await openP

  const sceneP = client.mapScene()
  assert.equal(mapPages.length, 1)
  assert.deepEqual(mapPages[0].request, { id: 'doc', version: 2, handle: 'mh1', sequence: 1, offset: 0 })
  mapPages[0].resolve({
    sequence: 1, offset: 0, totalItems: 1, summary,
    clusters: [{ id: 'c0', x: 360, y: 210, lon: 73.5, lat: 4.17, count: 2, label: 'Malé (+1)', refs: ['A2', 'A3'] }],
  })
  const scene = await sceneP
  assert.equal(scene.clusters.length, 1)
  assert.deepEqual(scene.clusters[0].refs, ['A2', 'A3'])

  // Close cancels in-flight ReadChartMapPage
  const inflight = client.mapScene()
  assert.equal(mapPages.length, 2)
  await client.close()
  assert.equal(mapPages[1].cancelled, 1)
  mapPages[1].reject(new Error('cancelled'))
  assert.equal(await inflight, undefined)
  assert.deepEqual(releases, [{ id: 'doc', version: 2, handle: 'mh1' }])
})

test('SVG geometry builders, zero vs missing classification, tiny locators, antimeridian split and self-link loops', () => {
  const idFn = x => x

  // Even-odd polygon path with outer ring + inner lagoon hole
  const d = M.regionPolygonPath(
    [
      [{ x: 0, y: 0 }, { x: 100, y: 0 }, { x: 100, y: 100 }, { x: 0, y: 100 }, { x: 0, y: 0 }],
      [{ x: 30, y: 30 }, { x: 60, y: 30 }, { x: 60, y: 60 }, { x: 30, y: 60 }, { x: 30, y: 30 }],
    ],
    idFn,
    idFn,
  )
  assert.equal(d.split('Z').length - 1, 2) // two closed subpaths for evenodd fill

  // Tiny locator geometry
  const tinyMark = { feature: 0, part: 0, kind: 'Polygon', id: '006', row: 0, tiny: true, locator: { x: 120, y: 80 }, paths: [] }
  const loc = M.tinyLocatorGeometry(tinyMark, idFn, idFn)
  assert.deepEqual(loc, { cx: 120, cy: 80, ringRadius: 6.5, dotRadius: 2.8 })
  assert.equal(M.tinyLocatorGeometry({ ...tinyMark, tiny: false }, idFn, idFn), null)

  // True zero vs missing vs unmatched classification
  const baseSummary = { kind: 'geomap', projection: 'equirectangular', width: 720, height: 420, centerLon: 0, centerLat: 0, zoom: 0, tolerance: 0, scaleMode: 'continuous', featureCount: 3, matchedCount: 2 }
  assert.equal(M.classifyRegionMark({ feature: 0, part: 0, kind: 'Polygon', id: '001', row: 0, hasValue: true, value: 0, paths: [] }, baseSummary, false, true), 'zero')
  assert.equal(M.classifyRegionMark({ feature: 1, part: 0, kind: 'Polygon', id: '002', row: 1, hasValue: false, paths: [] }, baseSummary, false, true), 'missing')
  assert.equal(M.classifyRegionMark({ feature: 2, part: 0, kind: 'Polygon', id: '003', row: -1, hasValue: false, paths: [] }, baseSummary, false, true), 'unmatched')
  assert.equal(M.classifyRegionMark({ feature: 0, part: 0, kind: 'Polygon', id: '001', row: 0, hasValue: true, value: 50, paths: [] }, baseSummary, false, true), 'value')

  // Antimeridian arc splitting (Tokyo 139.7E -> Honolulu -157.8W crosses +/-180)
  const subs = M.buildLocalArcSubPolylines(139.7, 35.7, -157.8, 21.3, 'equirectangular', 0)
  assert.equal(subs.length, 2)
  assert.ok(subs[0][subs[0].length - 1].x > 179) // exits eastern seam
  assert.ok(subs[1][0].x < -179) // enters western seam

  // Directed arrowhead & self-link loop geometry
  const arrow = M.arcArrowPoints([{ x: 10, y: 10 }, { x: 100, y: 10 }], idFn, idFn, 2)
  assert.equal(arrow.split(' ').length, 3)
  const loop = M.arcSelfLoopPath({ x: 50, y: 60 }, idFn, idFn)
  assert.ok(loop.d.startsWith('M50.000 60.000 C'))
})

test('local offline preview builds geomap (zero vs missing + diagnostics + tiny islands), markermap clusters and antimeridian arcs', () => {
  // 1. Geomap on edzet-islands-v1 at low zoom (zoom=1)
  const geoCells = {
    A1: 'IslandID', B1: 'Score',
    A2: '001', B2: 100,
    A3: '003', B3: 0, // true zero
    A4: '004', B4: '', // missing value (blank)
    A5: '006', B5: 25, // tiny island (<1px at zoom 1)
    A6: '005', B6: 10,
    A7: '005', B7: 12, // duplicate key
    A8: '999', B8: 5, // unmatched row
  }
  const lowZoom = ChartMod.chartData(
    parseRange('A1:B8'),
    gridReader(geoCells),
    'auto',
    'geomap',
    false,
    () => false,
    { map: { preset: 'edzet-islands-v1', key: 'A', value: 'B', zoom: 1, centerLon: 73.2, centerLat: 3.0 } },
  )
  assert.equal(lowZoom.problem, '')
  const ls = lowZoom.map.scene
  assert.equal(ls.summary.featureCount, 8)
  assert.equal(ls.summary.matchedCount, 4) // 001, 003, 004, 006 (005 excluded as duplicate!)
  assert.equal(ls.summary.zeroValueCount, 1)
  assert.equal(ls.summary.missingValueCount, 1)
  assert.equal(ls.summary.duplicateCount, 2)
  assert.equal(ls.summary.unmatchedRowCount, 1)
  assert.ok(ls.summary.tinyPolygonCount >= 1)
  assert.ok(ls.diagnostics.some(d => d.code === 'duplicate-row' && d.id === '005'))
  assert.ok(ls.diagnostics.some(d => d.code === 'unmatched-row' && d.id === '999'))

  // High zoom (zoom=10) around Tiny Reef 006 resolves tiny flag to full outline
  const highZoom = ChartMod.chartData(
    parseRange('A1:B8'),
    gridReader(geoCells),
    'auto',
    'geomap',
    false,
    () => false,
    { map: { preset: 'edzet-islands-v1', key: 'A', value: 'B', zoom: 10, centerLon: 73.3, centerLat: 2.0 } },
  )
  const reefHigh = highZoom.map.scene.marks.find(m => m.id === '006')
  assert.ok(reefHigh)
  assert.equal(!!reefHigh.tiny, false)

  // 2. Markermap with overlapping coordinates clustering
  const markerCells = {
    A1: 'Lat', B1: 'Lon', C1: 'Val', D1: 'Name',
    A2: 4.175, B2: 73.509, C2: 12, D2: 'މާލެ Port',
    A3: 4.176, B3: 73.510, C3: 8, D3: 'މާލެ Jetty',
    A4: -0.64, B4: 73.15, C4: 5, D4: 'އައްޑޫ Hub',
  }
  const mPlot = ChartMod.chartData(
    parseRange('A1:D4'),
    gridReader(markerCells),
    'auto',
    'markermap',
    false,
    () => false,
    { map: { preset: 'edzet-islands-v1', lat: 'A', lon: 'B', value: 'C', label: 'D', zoom: 4, centerLon: 73.2, centerLat: 2.0, clusterRadius: 16 } },
  )
  assert.equal(mPlot.problem, '')
  assert.equal(mPlot.map.scene.summary.markerCount, 3)
  assert.equal(mPlot.map.scene.summary.markerClusterCount, 2)
  const bigCluster = mPlot.map.scene.clusters.find(c => c.count === 2)
  assert.ok(bigCluster)
  assert.deepEqual(bigCluster.refs, ['A2', 'A3'])

  // 3. Arcmap across dateline + self-link
  const arcCells = {
    A1: 'FLat', B1: 'FLon', C1: 'TLat', D1: 'TLon', E1: 'W',
    A2: 35.7, B2: 139.7, C2: 21.3, D2: -157.8, E2: 40, // crosses antimeridian
    A3: 4.17, B3: 73.5, C3: 4.17, D3: 73.5, E3: 15, // self-link
  }
  const aPlot = ChartMod.chartData(
    parseRange('A1:E3'),
    gridReader(arcCells),
    'auto',
    'arcmap',
    false,
    () => false,
    { map: { preset: 'edzet-regions-v1', fromLat: 'A', fromLon: 'B', toLat: 'C', toLon: 'D', weight: 'E', directed: true } },
  )
  assert.equal(aPlot.problem, '')
  assert.equal(aPlot.map.scene.summary.arcCount, 2)
  assert.equal(aPlot.map.scene.summary.datelineSplitCount, 1)
  assert.equal(aPlot.map.scene.summary.selfLinkCount, 1)
  const splitArc = aPlot.map.scene.arcs.find(a => a.datelineSplit)
  assert.equal(splitArc.segments.length, 2)
  const selfArc = aPlot.map.scene.arcs.find(a => a.selfLink)
  assert.ok(selfArc.anchor)
})
