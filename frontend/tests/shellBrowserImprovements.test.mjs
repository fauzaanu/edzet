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

let server
let render
let layout
let plugins
let workspaceMode
let BROWSER_TAB_MODE
let browserStoreMod
let browserExtensionsMod
let Masthead
let BrowserBubbles
let BrowserExtensionPopupPane
let BrowserToolbar
let BrowserViewport

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-shell-browser-improvements', import.meta.url)),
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
  ;({ plugins } = await server.ssrLoadModule('/src/lib/plugins/runtime.svelte.ts'))
  ;({ workspaceMode } = await server.ssrLoadModule('/src/lib/stores/mode.svelte.ts'))
  ;({ BROWSER_TAB_MODE } = await server.ssrLoadModule('/src/lib/browser/feature.svelte.ts'))
  browserStoreMod = await server.ssrLoadModule('/src/lib/stores/browser.svelte.ts')
  browserExtensionsMod = await server.ssrLoadModule('/src/lib/stores/browserExtensions.svelte.ts')
  ;({ default: Masthead } = await server.ssrLoadModule('/src/lib/components/Masthead.svelte'))
  ;({ default: BrowserBubbles } = await server.ssrLoadModule('/src/lib/browser/BrowserBubbles.svelte'))
  ;({ default: BrowserExtensionPopupPane } = await server.ssrLoadModule('/src/lib/browser/BrowserExtensionPopupPane.svelte'))
  ;({ default: BrowserToolbar } = await server.ssrLoadModule('/src/lib/browser/BrowserToolbar.svelte'))
  ;({ default: BrowserViewport } = await server.ssrLoadModule('/src/lib/browser/BrowserViewport.svelte'))
})

after(() => server?.close())

beforeEach(() => {
  layout.show('files', true)
  plugins.list = []
  workspaceMode.set('documents')
  browserStoreMod.browserStore.activeFile = null
  browserStoreMod.browserStore.tabs = []
  browserStoreMod.browserStore.activeTabId = null
  browserStoreMod.browserStore.pinModeActive = false
  browserStoreMod.browserStore.activeToolbarBar = null
  browserStoreMod.browserStore.sidePaneOpen = false
  browserExtensionsMod.browserExtensions.setFixtureExtensions([])
  browserExtensionsMod.browserExtensions.setFixturePopupState({ open: false })
})

test('Browser contextual left rail includes Pin note and View (zoom %) and BrowserBubbles has no hidden ... tools menu', () => {
  plugins.list = [{ id: 'browser', name: 'Browser', enabled: true }]
  const unregister = workspaceMode.registerTab({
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
      nodes: [
        { id: 'n-1', url: 'https://example.com', title: 'Example' },
        { id: 'n-2', parentId: 'n-1', url: 'https://example.com/docs', title: 'Docs' },
      ],
      annotations: [],
    }
    browserStoreMod.browserStore.tabs = [{
      id: 't-1',
      title: 'Example',
      url: 'https://example.com',
      loading: false,
      canGoBack: false,
      canGoForward: false,
      zoomFactor: 1.25,
      muted: false,
      audible: false,
      appearance: 'system',
      viewportPreset: 'responsive',
      crashed: false,
    }]
    browserStoreMod.browserStore.activeTabId = 't-1'

    const railHtml = render(Masthead, {
      props: {
        toolWidth: 164,
        toolsExpanded: true,
        active: false,
        canvas: false,
        studioView: null,
        studioViewTitle: '',
        onopen: () => {},
        onreview: () => {},
        onexported: () => {},
      },
    }).body

    assert.match(railHtml, /data-rail-context="browser"/)
    for (const tool of ['pages', 'notes', 'pin-note', 'viewport', 'view', 'clip', 'add-to-canvas', 'find', 'extensions']) {
      assert.match(railHtml, new RegExp(`data-browser-tool="${tool}"`), `Browser rail includes ${tool}`)
    }
    assert.doesNotMatch(railHtml, /data-browser-tool="adblock"/, 'Browser rail must not include removed native adblock button')
    assert.match(railHtml, /Pin note/)
    assert.match(railHtml, /View 125%/)

    // Floating BrowserBubbles renders cleanly on Desktop with NO ... tools button
    browserStoreMod.browserStore.workspaceTrailOpen = true
    const bubblesHtml = render(BrowserBubbles, {
      props: { store: browserStoreMod.browserStore, compact: false },
    }).body
    assert.match(bubblesHtml, /data-browser-bubbles/)
    assert.match(bubblesHtml, /data-trail-node="n-1"/)
    assert.match(bubblesHtml, /data-trail-node="n-2"/)
    assert.doesNotMatch(bubblesHtml, /Browser tools/, 'BrowserBubbles must NOT include hidden ... Browser tools menu')
    assert.doesNotMatch(read('../src/lib/browser/BrowserBubbles.svelte'), /Ellipsis/, 'BrowserBubbles must not import Ellipsis')

    // BrowserWorkspace and BrowserSidePane must NOT render docked BrowserSidebar
    assert.doesNotMatch(read('../src/lib/browser/BrowserWorkspace.svelte'), /BrowserSidebar/)
    assert.doesNotMatch(read('../src/lib/browser/BrowserSidePane.svelte'), /BrowserSidebar/)

    // BrowserViewport renders floating BrowserBubbles inline in non-Electron environments
    const viewportHtml = render(BrowserViewport, {
      props: { store: browserStoreMod.browserStore, compact: false },
    }).body
    assert.match(viewportHtml, /data-browser-bubbles/)
  } finally {
    unregister()
  }
})

test('browserExtensions popupState handles open, close, bounds, toggle, openInTab, and BrowserExtensionPopupPane rendering', async () => {
  const calls = []
  let popupListener = null
  const fakeBridge = {
    listBrowserExtensions: async () => ([
      {
        id: 'nngceckbapebfimnlniiiahkandclblb',
        runtimeId: 'nngceckbapebfimnlniiiahkandclblb',
        name: 'Bitwarden',
        version: '2026.11.3',
        description: 'Password manager',
        path: '/tmp/bw',
        source: 'webstore',
        enabled: true,
        allowAiChat: false,
        defaultPopup: 'popup/index.html',
        optionsPage: 'options.html',
        installedAt: '2026-01-01T00:00:00Z',
      },
    ]),
    onBrowserExtensionsChanged: () => () => {},
    onBrowserExtensionPopupChanged: cb => {
      popupListener = cb
      return () => { popupListener = null }
    },
    getBrowserExtensionPopupState: async () => ({ open: false }),
    openBrowserExtensionPopup: async id => {
      calls.push(['open', id])
      return {
        open: true,
        extensionId: id,
        name: 'Bitwarden',
        url: `chrome-extension://${id}/popup/index.html`,
      }
    },
    setBrowserExtensionPopupBounds: async rect => {
      calls.push(['bounds', rect])
    },
    closeBrowserExtensionPopup: async () => {
      calls.push(['close'])
      return { ok: true }
    },
    triggerBrowserExtension: async (id, options) => {
      calls.push(['trigger', id, options])
      return {
        ok: true,
        id,
        name: 'Bitwarden',
        action: 'opened_popup',
        popup: options?.openInTab
          ? { open: false }
          : { open: true, extensionId: id, name: 'Bitwarden', url: `chrome-extension://${id}/popup/index.html` },
      }
    },
  }

  const extStore = new browserExtensionsMod.BrowserExtensionsStore(() => fakeBridge)
  const stop = extStore.start()
  try {
    await extStore.refresh()
    assert.equal(extStore.popupState.open, false)

    // Open via togglePopup -> calls trigger and sets popupState.open = true
    await extStore.togglePopup('nngceckbapebfimnlniiiahkandclblb')
    assert.equal(extStore.popupState.open, true)
    assert.equal(extStore.popupState.extensionId, 'nngceckbapebfimnlniiiahkandclblb')
    assert.equal(extStore.popupState.name, 'Bitwarden')

    // Bounds sync forwards to preload bridge
    await extStore.setPopupBounds({ x: 900, y: 44, width: 380, height: 756 })
    assert.deepEqual(calls.at(-1), ['bounds', { x: 900, y: 44, width: 380, height: 756 }])

    // BrowserExtensionPopupPane renders 44px chrome header + Open in tab + Options + Close + native anchor
    const paneHtml = render(BrowserExtensionPopupPane, {
      props: { store: extStore, browser: browserStoreMod.browserStore },
    }).body
    assert.match(paneHtml, /data-extension-popup-pane="nngceckbapebfimnlniiiahkandclblb"/)
    assert.match(paneHtml, /Bitwarden/)
    assert.match(paneHtml, /data-extension-popup-action="open-in-tab"/)
    assert.match(paneHtml, /data-extension-popup-action="options"/)
    assert.match(paneHtml, /data-extension-popup-action="close"/)
    assert.match(paneHtml, /data-extension-popup-anchor/)

    // Clicking toolbar icon again closes the docked popup pane
    await extStore.togglePopup('nngceckbapebfimnlniiiahkandclblb')
    assert.equal(extStore.popupState.open, false)
    assert.deepEqual(calls.at(-1), ['close'])

    // Direct openPopup + openInTab closes popup cleanly
    await extStore.openPopup('nngceckbapebfimnlniiiahkandclblb')
    assert.equal(extStore.popupState.open, true)
    await extStore.openInTab('nngceckbapebfimnlniiiahkandclblb')
    assert.equal(extStore.popupState.open, false)
    assert.deepEqual(calls.at(-1), ['trigger', 'nngceckbapebfimnlniiiahkandclblb', { openInTab: true }])

    // External popup state event updates store reactively
    popupListener?.({ open: true, extensionId: 'nngceckbapebfimnlniiiahkandclblb', name: 'Bitwarden' })
    assert.equal(extStore.popupState.open, true)
    popupListener?.({ open: false })
    assert.equal(extStore.popupState.open, false)
  } finally {
    stop()
  }
})

test('main content area close buttons close Recorder plugin tabs and open files cleanly without auto-reopening', () => {
  // 1. plugins.closeTab closes Recorder (or any plugin workspace tab) cleanly back to core mode
  const unregisterRecorder = workspaceMode.registerTab({
    id: 'plugin:recorder:studio',
    pluginId: 'recorder',
    label: 'Recorder',
    title: 'Recorder',
    icon: 'CircleDot',
    slot: true,
    openOnLoad: false,
  })
  try {
    workspaceMode.set('documents')
    workspaceMode.set('plugin:recorder:studio')
    assert.equal(workspaceMode.current, 'plugin:recorder:studio')
    assert.equal(plugins.closeTab('plugin:recorder:studio'), true)
    assert.equal(workspaceMode.current, 'documents')
    assert.equal(workspaceMode.pluginTab, null)
  } finally {
    unregisterRecorder()
  }

  // 2. BrowserToolbar renders trailing X close button when onclose is provided
  const toolbarHtml = render(BrowserToolbar, {
    props: {
      store: browserStoreMod.browserStore,
      onclose: () => {},
    },
  }).body
  assert.match(toolbarHtml, /data-main-close="browser"/)
  assert.match(toolbarHtml, /aria-label="Close"/)

  // 3. Collapsed-Projects Masthead renders trailing X close button when onclosemain is provided
  layout.show('files', false)
  const mastheadHtml = render(Masthead, {
    props: {
      toolWidth: 40,
      active: true,
      studioView: null,
      studioViewTitle: '',
      onopen: () => {},
      onreview: () => {},
      onexported: () => {},
      onclosemain: () => {},
    },
  }).body
  assert.match(mastheadHtml, /data-main-close="masthead"/)

  // 4. App.svelte wires close buttons on plugin tabs, document headers, and Browser + sets mainDocumentClosed guard
  const appSrc = read('../src/App.svelte')
  assert.match(appSrc, /data-main-close="plugin-tab"/)
  assert.match(appSrc, /data-main-close="document"/)
  assert.match(appSrc, /function closeMainPluginTab\(/)
  assert.match(appSrc, /async function closeMainDocument\(/)
  assert.match(appSrc, /if \(mainDocumentClosed\) return null/, 'pendingOpen must guard against auto-reopening after closeMainDocument()')
})
