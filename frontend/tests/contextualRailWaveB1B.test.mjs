// Headless regression tests for Wave B1-B:
// - Benchmark removed from frontend
// - Standalone Usage & Controls panels (dockable/stackable/detachable)
// - Unified Contextual Left Tool Rail for Document, Canvas, and Browser modes
// - Zero floating Popovers in Masthead, zero SidebarUsage in DocumentTree, zero CanvasToolbar in CanvasWorkspace
// - Browser viewportPreset ('desktop' | 'tablet' | 'mobile') + BrowserViewport device framing
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

const storage = new Map()
globalThis.localStorage ??= {
  getItem: key => storage.get(key) ?? null,
  setItem: (key, value) => storage.set(key, String(value)),
  removeItem: key => storage.delete(key),
}

let server, render, layout, canvasRail, plugins, workspaceMode, BROWSER_TAB_MODE, browserStoreMod, Masthead, BrowserViewport, UsagePanel

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-wave-b1b', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    plugins: [],
  })
  ;({ render } = await server.ssrLoadModule('svelte/server'))
  ;({ layout } = await server.ssrLoadModule('/src/lib/stores/layout.svelte.ts'))
  ;({ canvasRail } = await server.ssrLoadModule('/src/lib/canvas/canvasRail.svelte.ts'))
  ;({ plugins } = await server.ssrLoadModule('/src/lib/plugins/runtime.svelte.ts'))
  ;({ workspaceMode } = await server.ssrLoadModule('/src/lib/stores/mode.svelte.ts'))
  ;({ BROWSER_TAB_MODE } = await server.ssrLoadModule('/src/lib/browser/feature.svelte.ts'))
  browserStoreMod = await server.ssrLoadModule('/src/lib/stores/browser.svelte.ts')
  ;({ default: Masthead } = await server.ssrLoadModule('/src/lib/components/Masthead.svelte'))
  ;({ default: BrowserViewport } = await server.ssrLoadModule('/src/lib/browser/BrowserViewport.svelte'))
  ;({ default: UsagePanel } = await server.ssrLoadModule('/src/lib/components/UsagePanel.svelte'))
})

after(() => server?.close())

beforeEach(() => {
  layout.show('files', true)
  layout.close('usage')
  layout.close('controls')
  layout.selectTool(null)
  plugins.list = []
  workspaceMode.set('documents')
  browserStoreMod.browserStore.activeFile = null
  browserStoreMod.browserStore.sidePaneOpen = false
})

test('zero floating Popover in Masthead, zero SidebarUsage in DocumentTree, zero CanvasToolbar in CanvasWorkspace, zero Benchmark in shell', () => {
  const masthead = read('../src/lib/components/Masthead.svelte')
  const tree = read('../src/lib/components/DocumentTree.svelte')
  const canvasWs = read('../src/lib/canvas/CanvasWorkspace.svelte')
  const app = read('../src/App.svelte')
  const palette = read('../src/lib/components/CommandPalette.svelte')
  const studioView = read('../src/lib/studioView.ts')

  assert.doesNotMatch(masthead, /<Popover\b|from '\.\/Popover\.svelte'|MoreOptions/)
  assert.doesNotMatch(tree, /SidebarUsage/)
  assert.doesNotMatch(canvasWs, /CanvasToolbar/)
  assert.doesNotMatch(app, /BenchmarkView|benchmarkView|ontogglebenchmark|onopenbenchmark|toggleStudio\('benchmark'\)/)
  assert.doesNotMatch(palette, /onopenbenchmark|core:benchmark|dv-bench/)
  assert.doesNotMatch(studioView, /benchmark/)
})

test('UsagePanel renders standalone full-panel layout with refresh action and no collapsed footer toggle', () => {
  const { body } = render(UsagePanel)
  assert.match(body, /data-usage-panel/)
  assert.match(body, /Refresh · Usage/)
  assert.doesNotMatch(body, /usage-trigger|sidebar-usage/)
})

test('Contextual Left Tool Rail switches cleanly across Document, Canvas, and Browser modes', () => {
  const baseProps = {
    toolWidth: 44,
    active: true,
    canvas: false,
    studioView: null,
    studioViewTitle: '',
    onopen: () => {},
    onreview: () => {},
    onexported: () => {},
  }

  // 1. Document mode
  const docHtml = render(Masthead, { props: baseProps }).body
  assert.match(docHtml, /data-rail-context="document"/)
  assert.match(docHtml, /data-tool="export"/)
  assert.doesNotMatch(docHtml, /controls-toggle|files-toggle|usage-rail-toggle/)
  assert.doesNotMatch(docHtml, /data-canvas-tool=/)
  assert.doesNotMatch(docHtml, /data-browser-tool=/)

  // 2. Canvas mode (with canvasRail mounted)
  const token = Symbol('test-canvas')
  canvasRail.mount(token, {
    selectTool: () => {},
    openInsert: () => {},
    undo: () => {},
    redo: () => {},
    setBackground: () => {},
    toggleInspector: () => {},
    toggleObjectList: () => {},
    openExport: () => {},
    setPenColor: () => {},
    setPenWidth: () => {},
    setNoteColor: () => {},
    setShapeKind: () => {},
    setShapePalette: () => {},
    setConnectorRouting: () => {},
    setConnectorEndArrow: () => {},
    setTextStyle: () => {},
    toggleLock: () => {},
    duplicate: () => {},
    reorder: () => {},
    attachFrame: () => {},
    groupFrame: () => {},
    deleteSelection: () => {},
    inspectCard: () => {},
    openCard: () => {},
    toggleImageRatio: () => {},
    toggleAnimateConnectors: () => {},
    autoFlow: () => {},
    insertImage: () => {},
    uploadImage: () => {},
  })
  try {
    const canvasHtml = render(Masthead, { props: { ...baseProps, active: false, canvas: true } }).body
    assert.match(canvasHtml, /data-rail-context="canvas"/)
    for (const tool of ['select', 'hand', 'pen', 'eraser', 'text', 'note', 'shape', 'connector', 'frame', 'insert']) {
      assert.match(canvasHtml, new RegExp(`data-canvas-tool="${tool}"`), `Canvas rail includes ${tool}`)
    }
    assert.match(canvasHtml, /data-tool="canvas-options"/)
    assert.match(canvasHtml, /aria-label="Canvas objects"/)
    assert.doesNotMatch(canvasHtml, /controls-toggle|files-toggle|usage-rail-toggle/)
  } finally {
    canvasRail.unmount(token)
  }

  // 3. Browser mode
  plugins.list = [{ id: 'browser', name: 'Browser', enabled: true }]
  const unregisterBrowserTab = workspaceMode.registerTab({
    id: BROWSER_TAB_MODE,
    pluginId: 'browser',
    label: 'Browser',
    title: 'Browser',
    icon: 'Globe',
    slot: true,
    openOnLoad: false,
  })
  try {
    workspaceMode.set(BROWSER_TAB_MODE)
    browserStoreMod.browserStore.activeFile = {
      id: 'b-1',
      projectId: 'p-1',
      title: 'Research',
      meta: { version: 1, activeNodeId: 'n-1' },
      nodes: [{ id: 'n-1', url: 'https://example.com', title: 'Example' }],
      annotations: [],
    }
    const browserHtml = render(Masthead, { props: { ...baseProps, active: false, canvas: false } }).body
    assert.match(browserHtml, /data-rail-context="browser"/)
    for (const tool of ['pages', 'notes', 'viewport', 'clip', 'add-to-canvas', 'find', 'extensions']) {
      assert.match(browserHtml, new RegExp(`data-browser-tool="${tool}"`), `Browser rail includes ${tool}`)
    }
    assert.doesNotMatch(browserHtml, /data-browser-tool="adblock"/, 'Browser rail must not include removed native adblock button')
    assert.doesNotMatch(browserHtml, /controls-toggle|files-toggle|usage-rail-toggle/)
  } finally {
    unregisterBrowserTab()
  }
})

test('browserStore.setViewportPreset updates preset state, notifies Electron bridge, and frames BrowserViewport', async () => {
  const electronCalls = []
  const prevElectron = globalThis.__edzetElectron
  globalThis.__edzetElectron = {
    setBrowserViewportPreset(preset) {
      electronCalls.push(preset)
    },
  }
  const apiCalls = []
  const fakeApi = {
    async setViewport(tabId, preset) { apiCalls.push([tabId, preset]) },
    onStatusChange: () => () => {},
    onTabsChange: () => () => {},
    onTabUpdate: () => () => {},
    onFindResult: () => () => {},
    onSettingsChange: () => () => {},
    onAnnotationEvent: () => () => {},
  }
  try {
    const store = new browserStoreMod.BrowserStore(fakeApi)
    store.tabs = [{
      id: 'tab-1',
      title: 'Example',
      url: 'https://example.com',
      loading: false,
      canGoBack: false,
      canGoForward: false,
      zoomFactor: 1,
      muted: false,
      audible: false,
      appearance: 'system',
      viewportPreset: 'responsive',
      crashed: false,
    }]
    store.activeTabId = 'tab-1'

    assert.equal(store.viewportPreset, 'desktop')

    await store.setViewportPreset('tablet')
    assert.equal(store.viewportPreset, 'tablet')
    assert.equal(electronCalls.at(-1), 'tablet')
    assert.deepEqual(apiCalls.at(-1), ['tab-1', 'tablet'])
    const tabletHtml = render(BrowserViewport, { props: { store } }).body
    assert.match(tabletHtml, /data-viewport-preset="tablet"/)
    assert.match(tabletHtml, /--preset-width:768px|--preset-width: 768px/)

    await store.setViewportPreset('mobile')
    assert.equal(store.viewportPreset, 'mobile')
    assert.equal(electronCalls.at(-1), 'mobile')
    assert.deepEqual(apiCalls.at(-1), ['tab-1', 'mobile'])
    const mobileHtml = render(BrowserViewport, { props: { store } }).body
    assert.match(mobileHtml, /data-viewport-preset="mobile"/)
    assert.match(mobileHtml, /--preset-width:390px|--preset-width: 390px/)

    await store.setViewportPreset('desktop')
    assert.equal(store.viewportPreset, 'desktop')
    assert.equal(electronCalls.at(-1), 'desktop')
    assert.deepEqual(apiCalls.at(-1), ['tab-1', 'responsive'])
    const desktopHtml = render(BrowserViewport, { props: { store } }).body
    assert.match(desktopHtml, /data-viewport-preset="responsive"/)
    assert.doesNotMatch(desktopHtml, /emulation-bar/)
  } finally {
    globalThis.__edzetElectron = prevElectron
  }
})
