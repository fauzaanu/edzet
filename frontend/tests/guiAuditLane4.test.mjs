import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
const rootDir = fileURLToPath(new URL('..', import.meta.url))
const readSource = rel => readFileSync(new URL(`../src/lib/spreadsheets/${rel}`, import.meta.url), 'utf8')

let server, D, WB, Jobs, CtlMod

before(async () => {
  server = await createServer({
    root: rootDir,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-gui-audit-lane4', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [
      {
        name: 'stub-edzet-runtime',
        enforce: 'pre',
        resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
        load(id) { if (id === '\0edzet-runtime') return 'export class RuntimeError extends Error {}; export const Call = { ByName: async () => [], RuntimeError }; export class CancellablePromise extends Promise { cancel() {} }; export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }; export const Browser = { OpenURL: async () => undefined }; export const Clipboard = { SetText: async () => true, Text: async () => "" }; export const isDesktopRuntime = () => false' },
      },
    ],
  })
  D = await server.ssrLoadModule('/src/lib/spreadsheets/dashboard.ts')
  WB = await server.ssrLoadModule('/src/lib/spreadsheets/workbook.ts')
  Jobs = await server.ssrLoadModule('/src/lib/spreadsheets/chartJobs.ts')
  CtlMod = await server.ssrLoadModule('/src/lib/spreadsheets/controller.svelte.ts')
})

after(async () => {
  await server?.close()
})

// ---- Domain 4 #1: Saved Local GeoJSON Map Charts ----

test('Domain 4 #1: loadSavedMapScene streams paged local GeoJSON maps and immediately releases the job handle', async () => {
  const opened = []
  const pagesRead = []
  const released = []
  const progressEvents = []

  const summary = {
    kind: 'geomap',
    projection: 'mercator',
    width: 720,
    height: 420,
    assetPath: 'maps/regions.geojson',
    featureCount: 2,
    matchedCount: 2,
  }
  const bridge = {
    OpenChartJob(req) {
      opened.push(req)
      const p = Promise.resolve({
        id: req.id,
        version: req.version,
        handle: 'map-job-1',
        sheet: req.sheet,
        expiresAt: Date.now() + 120_000,
        profile: { rows: 2, map: summary },
      })
      p.cancel = () => {}
      return p
    },
    ReadChartPage() {
      throw new Error('unexpected tabular ReadChartPage')
    },
    ReadChartMapPage(req) {
      pagesRead.push(req)
      const page = req.offset === 0
        ? {
            sequence: req.sequence,
            offset: 0,
            nextOffset: 1,
            totalItems: 2,
            kind: 'geomap',
            summary,
            marks: [{ feature: 0, part: 0, kind: 'Polygon', id: 'N', name: 'North', row: 2, paths: [[{ x: 10, y: 10 }, { x: 20, y: 10 }, { x: 20, y: 20 }]] }],
          }
        : {
            sequence: req.sequence,
            offset: 1,
            nextOffset: null,
            totalItems: 2,
            summary,
            marks: [{ feature: 1, part: 0, kind: 'Polygon', id: 'S', name: 'South', row: 3, paths: [[{ x: 30, y: 30 }, { x: 40, y: 30 }, { x: 40, y: 40 }]] }],
          }
      const p = Promise.resolve(page)
      p.cancel = () => {}
      return p
    },
    ReleaseChartJob(ref) {
      released.push(ref)
      return Promise.resolve()
    },
  }

  const res = await Jobs.loadSavedMapScene(
    { id: 'doc-1', version: 4, sheet: 'Sheet1', chartId: 'chart-geo' },
    { bridge, onProgress: (loaded, total) => progressEvents.push([loaded, total]) },
  )

  assert.equal(opened.length, 1)
  assert.equal(opened[0].chartId, 'chart-geo')
  assert.equal(pagesRead.length, 2)
  assert.equal(res.scene.marks.length, 2)
  assert.equal(res.scene.summary.featureCount, 2)
  assert.deepEqual(progressEvents, [[1, 2], [2, 2]])
  // Server handle must be released immediately after paging so it never leaks or expires after 2 min.
  assert.deepEqual(released, [{ id: 'doc-1', version: 4, handle: 'map-job-1' }])
})

test('Domain 4 #1: loadSavedMapScene releases handle on paging error and ChartView never falls back to empty local asset scene', async () => {
  const released = []
  const bridge = {
    OpenChartJob(req) {
      const p = Promise.resolve({
        id: req.id,
        version: req.version,
        handle: 'map-job-err',
        sheet: req.sheet,
        expiresAt: Date.now() + 120_000,
        profile: { rows: 1, map: { kind: 'geomap', featureCount: 1, matchedCount: 0 } },
      })
      p.cancel = () => {}
      return p
    },
    ReadChartPage() { throw new Error('unused') },
    ReadChartMapPage() {
      const p = Promise.reject(new Error('missing geojson asset'))
      p.cancel = () => {}
      return p
    },
    ReleaseChartJob(ref) {
      released.push(ref)
      return Promise.resolve()
    },
  }

  await assert.rejects(
    () => Jobs.loadSavedMapScene({ id: 'doc-1', version: 1, sheet: 'Sheet1', chartId: 'c1' }, { bridge }),
    /missing geojson asset/,
  )
  assert.deepEqual(released, [{ id: 'doc-1', version: 1, handle: 'map-job-err' }])

  const chartViewSrc = readSource('ChartView.svelte')
  assert.match(chartViewSrc, /data\.map\.hasLocalAsset \? undefined : data\.map\.scene/)
  assert.match(chartViewSrc, /Loading local GeoJSON map/)

  const sheetViewSrc = readSource('SpreadsheetView.svelte')
  assert.match(sheetViewSrc, /<SavedChartView/)
})

// ---- Domain 4 #2: DashboardView stale effectiveSelection & switch isolation ----

test('Domain 4 #2: DashboardView uses live selection prop and DashboardDialog clears evaluation on switch', () => {
  const dashViewSrc = readSource('DashboardView.svelte')
  assert.doesNotMatch(dashViewSrc, /evaluation\?\.effectiveSelection \?\? selection/)
  assert.match(dashViewSrc, /const effectiveSelection = \$derived\(selection\)/)
  assert.match(dashViewSrc, /evaluation && evaluation\.dashboardId === spec\.id \? evaluation : null/)

  const dashDialogSrc = readSource('DashboardDialog.svelte')
  assert.match(dashDialogSrc, /if \(dash\.id !== lastEvaluatedDashboardId\)[\s\S]*evaluation = null/)

  // Verify rapid multi-select toggles accumulate cleanly when applied to live selection
  let sel = D.mergeSelection({}, undefined)
  sel = D.toggleSlicerValue(sel, 'c1', { kind: 'text', text: 'North' }, true)
  sel = D.toggleSlicerValue(sel, 'c1', { kind: 'text', text: 'South' }, true)
  assert.deepEqual(sel.slicers.c1, [
    { kind: 'text', text: 'North' },
    { kind: 'text', text: 'South' },
  ])
})

// ---- Domain 4 #3: Analysis Panel Typed Cross-Filter Brushing ----

test('Domain 4 #3: parseAnalysisGroupFilterValue & formatAnalysisGroup handle numeric, boolean, blank, text, and error keys', () => {
  assert.deepEqual(D.parseAnalysisGroupFilterValue('number:2024'), { kind: 'number', num: 2024 })
  assert.deepEqual(D.parseAnalysisGroupFilterValue('number:0'), { kind: 'number', num: 0 })
  assert.deepEqual(D.parseAnalysisGroupFilterValue('boolean:TRUE'), { kind: 'bool', bool: true })
  assert.deepEqual(D.parseAnalysisGroupFilterValue('boolean:FALSE'), { kind: 'bool', bool: false })
  assert.deepEqual(D.parseAnalysisGroupFilterValue('bool:true'), { kind: 'bool', bool: true })
  assert.deepEqual(D.parseAnalysisGroupFilterValue('empty:'), { kind: 'empty' })
  assert.deepEqual(D.parseAnalysisGroupFilterValue('text:North'), { kind: 'text', text: 'North' })
  assert.equal(D.parseAnalysisGroupFilterValue('error:#DIV/0!'), null)
  assert.equal(D.parseAnalysisGroupFilterValue(''), null)

  assert.equal(D.formatAnalysisGroup(['boolean:TRUE']), 'TRUE')
  assert.equal(D.formatAnalysisGroup(['boolean:FALSE', 'number:2025']), 'FALSE / 2025')
  assert.equal(D.formatAnalysisGroup(['empty:']), '(Blank)')
  assert.equal(D.formatAnalysisGroup(['error:#DIV/0!']), '#DIV/0!')

  const dashViewSrc = readSource('DashboardView.svelte')
  assert.match(dashViewSrc, /parseAnalysisGroupFilterValue\(row\.group\?\.\[0\]\)/)
})

// ---- Domain 4 #4: Linked Chart Panels Without Matching Slicers ----

test('Domain 4 #4: DashboardView consumes panel-level brushValues independently of slicer controls', () => {
  const dashViewSrc = readSource('DashboardView.svelte')
  assert.match(dashViewSrc, /if \(result\?\.brushValues\?\.length\)/)
  assert.match(dashViewSrc, /panelBrushOptions\(panel, result\)/)
})

// ---- Domain 4 #5: Make defaults disabled when only private controls changed ----

test('Domain 4 #5: canSaveSelectionAsDefaults stays false when only private controls changed', () => {
  const defaults = {
    slicers: { region: [{ kind: 'text', text: 'North' }] },
  }
  const onlyPrivateChanged = D.toggleSlicerValue(defaults, 'priv_filter', { kind: 'text', text: 'Draft' }, true)
  assert.equal(D.isSelectionModified(defaults, onlyPrivateChanged), true)
  assert.equal(D.canSaveSelectionAsDefaults(defaults, onlyPrivateChanged, ['priv_filter']), false)

  const publicAndPrivateChanged = D.toggleSlicerValue(onlyPrivateChanged, 'region', { kind: 'text', text: 'South' }, true)
  assert.equal(D.canSaveSelectionAsDefaults(defaults, publicAndPrivateChanged, ['priv_filter']), true)

  const dashDialogSrc = readSource('DashboardDialog.svelte')
  assert.match(dashDialogSrc, /canSaveSelectionAsDefaults\(activeDashboard\.defaults, effectiveSelection, privateControlIds\)/)
  assert.match(dashDialogSrc, /if \(!activeDashboard \|\| !canSaveDefaults \|\|/)

  const dashViewSrc = readSource('DashboardView.svelte')
  assert.match(dashViewSrc, /disabled=\{!allowSaveDefaults \|\| busy \|\| cycleCheck\.hasCycle\}/)
})

// ---- Domain 4 #6: Find & Replace last-match clamp & Replace All count ----

test('Domain 4 #6: patchChangedCellCount reports exact edited cells even when replacement contains query', () => {
  const wb = {
    active: 0,
    sheets: [
      {
        name: 'Sheet1',
        cells: { A1: 'foo', A2: 'foo', A3: 'foo', A4: '=CONCAT("f","oo")' },
      },
      {
        name: 'Sheet2',
        cells: { B1: 'foo' },
      },
    ],
  }
  const display = (sheet, cell) => {
    const raw = wb.sheets[sheet].cells[cell.col === 0 ? `A${cell.row + 1}` : `B${cell.row + 1}`] ?? ''
    return raw.startsWith('=') ? 'foo' : raw
  }

  // Single-sheet replaceAll where replacement ("foobar") still matches query ("foo")
  const optsSingle = { matchCase: false, allSheets: false, sheet: 0 }
  const matchesSingle = WB.findAll(wb, 'foo', optsSingle, display)
  assert.equal(matchesSingle.length, 4) // 3 literals + 1 formula
  const patchSingle = WB.replaceAll(wb, 'foo', 'foobar', optsSingle, matchesSingle)
  assert.equal(WB.patchChangedCellCount(patchSingle), 3) // formula skipped, all 3 literals counted!

  // Multi-sheet replaceAll produces a workbook patch
  const wb2 = structuredClone({
    active: 0,
    sheets: [
      { name: 'Sheet1', cells: { A1: 'foo', A2: 'foo' } },
      { name: 'Sheet2', cells: { A1: 'foo' } },
    ],
  })
  const optsAll = { matchCase: false, allSheets: true, sheet: 0 }
  const matchesAll = WB.findAll(wb2, 'foo', optsAll, (s, c) => wb2.sheets[s].cells[`A${c.row + 1}`] ?? '')
  const patchAll = WB.replaceAll(wb2, 'foo', 'foobar', optsAll, matchesAll)
  assert.equal(patchAll.kind, 'workbook')
  assert.equal(WB.patchChangedCellCount(patchAll), 3)

  const findBarSrc = readSource('FindBar.svelte')
  assert.match(findBarSrc, /patchChangedCellCount\(patch\)/)
  assert.match(findBarSrc, /index = Math\.min\(targetIdx, matches\.length - 1\)/)
})

// ---- Domain 4 #7: Sheet Filters follow sheets across reorder/delete/rename/undo/reload ----

test('Domain 4 #7: SheetController remaps filters accurately across moveSheet, deleteSheet, renameSheet, undo/redo, and replace', () => {
  const ctl = new CtlMod.SheetController(() => {})
  ctl.load({
    active: 0,
    sheets: [
      { name: 'Sheet1', cells: { A1: 'Region', A2: 'North', A3: 'South' } },
      { name: 'Sheet2', cells: { A1: 'Region', A2: 'East', A3: 'West' } },
    ],
  })

  // Turn on filter on Sheet2 (index 1) and filter to 'East' only (hiding row 2 = 'West')
  ctl.selectSheet(1)
  ctl.toggleFilter()
  ctl.setColumnFilter({ col: 0, values: ['East'] }, 0)
  assert.ok(ctl.filters[1])
  assert.equal(ctl.filters[0], undefined)
  assert.equal(ctl.hiddenRows.has(2), true)

  // Move Sheet2 before Sheet1 -> Sheet2 is now at index 0 and MUST keep its filter; Sheet1 at index 1 stays unfiltered
  ctl.moveSheet(1, 0)
  assert.equal(ctl.sheets[0].name, 'Sheet2')
  assert.ok(ctl.filters[0])
  assert.equal(ctl.filters[1], undefined)
  assert.equal(ctl.sheetIndex, 0)
  assert.equal(ctl.hiddenRows.has(2), true)

  // Undo move -> Sheet2 returns to index 1 with its filter intact
  ctl.undo()
  assert.equal(ctl.sheets[1].name, 'Sheet2')
  assert.equal(ctl.filters[0], undefined)
  assert.ok(ctl.filters[1])

  // Rename Sheet2 -> Summary -> filter stays attached at index 1
  assert.equal(ctl.renameSheet(1, 'Summary'), null)
  assert.ok(ctl.filters[1])

  // Delete Sheet1 (index 0) -> Summary shifts to index 0 with its filter intact
  ctl.deleteSheet(0)
  assert.equal(ctl.sheets.length, 1)
  assert.equal(ctl.sheets[0].name, 'Summary')
  assert.ok(ctl.filters[0])
  assert.equal(ctl.filters[1], undefined)

  // Add another sheet, then delete the filtered sheet -> new sheet must NOT inherit the deleted sheet's filter
  ctl.addSheet()
  ctl.deleteSheet(0)
  assert.equal(ctl.filters[0], undefined)
  ctl.addSheet()
  assert.equal(ctl.filters[0], undefined)
  assert.equal(ctl.filters[1], undefined)

  // Reload via replace() preserves filters by sheet name across reordered remote workbook
  ctl.selectSheet(0)
  ctl.toggleFilter()
  const filteredName = ctl.sheets[0].name
  const otherName = ctl.sheets[1].name
  ctl.replace({
    active: 0,
    sheets: [
      { name: otherName, cells: {} },
      { name: filteredName, cells: {} },
    ],
  })
  assert.equal(ctl.filters[0], undefined)
  assert.ok(ctl.filters[1])
})

// ---- Domain 4 #8: Story Step Errors & Version Reload ----

test('Domain 4 #8: DashboardDialog surfaces story step errors and reloads active story step on version change', () => {
  const dashDialogSrc = readSource('DashboardDialog.svelte')
  assert.doesNotMatch(dashDialogSrc, /catch\s*\{\s*\/\/ Keep static/)
  assert.match(dashDialogSrc, /storyStepErrors\s*=\s*\{/)
  assert.match(dashDialogSrc, /if \(activeTab === 'stories' && activeStory\?\.steps\?\.length\)/)
  assert.match(dashDialogSrc, /stepErrors=\{storyStepErrors\}/)
  assert.match(dashDialogSrc, /onretry=/)

  const storyPlayerSrc = readSource('StoryPlayer.svelte')
  assert.match(storyPlayerSrc, /currentStepError/)
  assert.match(storyPlayerSrc, /class="step-error" role="alert"/)
  assert.match(storyPlayerSrc, /<Button\b[^>]*onclick=\{\(\) => onretry\(safeIndex, currentStep\)\}>Retry<\/Button>/)
})

// ---- Domain 4 #9: Locked Filter Controls ----

test('Domain 4 #9: Filter toolbar button and grid funnel buttons are disabled when locked', () => {
  const toolbarSrc = readSource('Toolbar.svelte')
  assert.match(toolbarSrc, /aria-label="Filter"[\s\S]*?\{disabled\}[\s\S]*?ctl\.toggleFilter\(\)/)

  const gridSrc = readSource('Grid.svelte')
  assert.match(gridSrc, /<IconButton class=\{\['filter-button',[^\n]*\]\}\s+disabled=\{ctl\.locked\}/)
})

// ---- Domain 4 #10: Script Formula Error Diagnostics & Cell Tooltips ----

test('Domain 4 #10: ScriptTrustBanner renders expandable per-cell diagnostics and Grid shows cell error tooltips', () => {
  const bannerSrc = readSource('ScriptTrustBanner.svelte')
  assert.match(bannerSrc, /diagnostics\?: ScriptCellDiagnostic\[\]/)
  assert.match(bannerSrc, /onjump\?: \(sheet: string, cell: string\) => void/)
  assert.match(bannerSrc, /class="diag-toggle"/)
  assert.match(bannerSrc, /aria-expanded=\{showDiagnostics\}/)
  assert.match(bannerSrc, /class="script-diagnostics"/)
  assert.match(bannerSrc, /data-selectable/)
  // Follow docs/UI.md: never use disclosure chevron glyphs
  assert.doesNotMatch(bannerSrc, /[▸▼]/)

  const sheetViewSrc = readSource('SpreadsheetView.svelte')
  assert.match(sheetViewSrc, /diagnostics=\{scriptDiagnostics\}/)
  assert.match(sheetViewSrc, /onjump=/)
  assert.match(sheetViewSrc, /cellErrors=\{activeSheetScriptErrors\}/)

  const gridSrc = readSource('Grid.svelte')
  assert.match(gridSrc, /cellErrors\?: ReadonlyMap<string, string>/)
  assert.match(gridSrc, /title=\{cellErrorTooltip \|\| undefined\}/)
})
