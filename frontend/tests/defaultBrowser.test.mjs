import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server
let render
let BrowserStore
let BrowserSettings
let browserApiModule

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-defaultBrowser-test', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    define: { __EDZET_VERSION__: '"0.6.1-test"' },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  ;({ render } = await server.ssrLoadModule('svelte/server'))
  BrowserStore = (await server.ssrLoadModule('/src/lib/stores/browser.svelte.ts')).BrowserStore
  BrowserSettings = (await server.ssrLoadModule('/src/lib/browser/BrowserSettings.svelte')).default
  browserApiModule = await server.ssrLoadModule('/src/lib/api/browser.ts')
})

after(async () => {
  await server?.close()
})

function makeBridge(overrides = {}) {
  const focusListeners = new Set()
  const status = {
    state: 'installed',
    installed: true,
    version: '134',
    diskUsage: { engineBytes: 0, profilesBytes: 0, totalBytes: 0 },
    error: '',
  }
  const settings = {
    searchEngine: 'google',
    customSearchUrl: '',
    defaultZoom: 1,
    defaultAppearance: 'system',
    defaultViewportPreset: 'responsive',
    aiAccessEnabled: true,
    adBlockEnabled: true,
    adBlockAllowlist: [],
    hideAnnotationPins: false,
  }
  return {
    focusListeners,
    emitFocusWorkspace(payload) {
      for (const fn of focusListeners) fn(payload)
    },
    async getStatus() { return status },
    async clearBrowsingData() {},
    async listTabs() { return { revision: 1, tabs: [], activeTabId: null } },
    async openTab(opts = {}) { return { id: 'tab-1', title: '', url: opts.url ?? '', loading: false, canGoBack: false, canGoForward: false, zoomFactor: 1, muted: false, audible: false, appearance: 'system', viewportPreset: 'responsive', crashed: false } },
    async closeTab() {},
    async activateTab() {},
    async navigate(tabId, url) { return { id: tabId, title: '', url, loading: false, canGoBack: false, canGoForward: false, zoomFactor: 1, muted: false, audible: false, appearance: 'system', viewportPreset: 'responsive', crashed: false } },
    async goBack() {},
    async goForward() {},
    async reload() {},
    async stop() {},
    async setZoom() {},
    async setMuted() {},
    async setAppearance() {},
    async setViewport() {},
    async findInPage() { return { query: '', activeMatchOrdinal: 0, matches: 0, finalUpdate: true } },
    async stopFindInPage() {},
    async syncBounds() {},
    async setViewportVisible() {},
    async getAdBlockStatus() { return { enabled: true, paused: false, host: '', blockedCount: 0, allowlist: [], ruleCount: 0 } },
    async setAdBlockEnabled() { return { enabled: true, paused: false, host: '', blockedCount: 0, allowlist: [], ruleCount: 0 } },
    async toggleAdBlockSite() { return { enabled: true, paused: false, host: '', blockedCount: 0, allowlist: [], ruleCount: 0 } },
    async syncAnnotations() {},
    async startPinMode() {},
    async cancelPinMode() {},
    async focusAnnotation() {},
    async setPinsVisible() {},
    async ensureBrowserDocument(projectId) {
      return {
        id: 'bdoc-1',
        projectId: projectId || 'proj-1',
        folderId: null,
        title: 'Browser',
        version: 1,
        updatedAt: '2026-12-30T00:00:00Z',
        meta: { activeNode: 'n1', zoom: 1, appearance: 'system', viewport: 'responsive' },
        nodes: [{ id: 'n1', parentId: '', title: 'Saved', url: 'https://saved.example/', active: true }],
        annotations: [],
      }
    },
    async createBrowserFile() { throw new Error('unused') },
    async getBrowserFile() { throw new Error('unused') },
    async saveBrowserFile(docId, payload) {
      return { id: docId, projectId: 'proj-1', folderId: null, title: 'Browser', version: payload.version + 1, updatedAt: '2026-12-30T00:00:01Z', ...payload }
    },
    async extractBrowserNode() { throw new Error('unused') },
    async getSettings() { return settings },
    async updateSettings(patch) { return { ...settings, ...patch } },
    async getDefaultBrowserStatus() { return { isDefault: false, supported: true, platform: 'darwin' } },
    async setAsDefaultBrowser() { return { isDefault: true, openedSettings: false } },
    async getTabDiagnostics() { return { tabId: '', url: '', issues: [], hasDirtyForm: false } },
    onStatusChange() { return () => {} },
    onTabsChange() { return () => {} },
    onTabUpdate() { return () => {} },
    onFindResult() { return () => {} },
    onSettingsChange() { return () => {} },
    onAnnotationEvent() { return () => {} },
    onDiagnostics() { return () => {} },
    onFocusWorkspace(fn) { focusListeners.add(fn); return () => focusListeners.delete(fn) },
    ...overrides,
  }
}

test('browserApi delegates getDefaultBrowserStatus, setAsDefaultBrowser, and onFocusWorkspace', async () => {
  const { browserApi, createBrowserBridge, setBrowserBridge, resetBrowserBridge } = browserApiModule
  const rpcBridge = createBrowserBridge()
  assert.equal(typeof rpcBridge.getDefaultBrowserStatus, 'function')
  assert.equal(typeof rpcBridge.setAsDefaultBrowser, 'function')
  assert.equal(typeof rpcBridge.onFocusWorkspace, 'function')

  let focusEvents = 0
  const bridge = makeBridge({
    async getDefaultBrowserStatus() { return { isDefault: true, supported: true, platform: 'darwin' } },
    async setAsDefaultBrowser() { return { isDefault: false, openedSettings: true } },
  })
  setBrowserBridge(bridge)
  try {
    assert.deepEqual(await browserApi.getDefaultBrowserStatus(), { isDefault: true, supported: true, platform: 'darwin' })
    assert.deepEqual(await browserApi.setAsDefaultBrowser(), { isDefault: false, openedSettings: true })
    const unsub = browserApi.onFocusWorkspace(() => { focusEvents += 1 })
    bridge.emitFocusWorkspace({ tabId: 'ext-1' })
    unsub()
    assert.equal(focusEvents, 1)
  } finally {
    resetBrowserBridge()
  }
})

test('BrowserStore and BrowserSettings handle default browser status and setAsDefaultBrowser', async () => {
  let currentDefault = false
  const bridge = makeBridge({
    async getDefaultBrowserStatus() {
      return { isDefault: currentDefault, supported: true, platform: 'darwin' }
    },
    async setAsDefaultBrowser() {
      currentDefault = true
      return { isDefault: true, openedSettings: false }
    },
  })
  const store = new BrowserStore(bridge)

  await store.refreshDefaultBrowserStatus()
  assert.deepEqual(store.defaultBrowserStatus, { isDefault: false, supported: true, platform: 'darwin' })
  const beforeHtml = render(BrowserSettings, { props: { store } }).body
  assert.match(beforeHtml, /Default Browser/)
  assert.match(beforeHtml, /Set as Default Browser/)

  const result = await store.setAsDefaultBrowser()
  assert.deepEqual(result, { isDefault: true, openedSettings: false })
  assert.equal(store.defaultBrowserStatus.isDefault, true)

  const afterHtml = render(BrowserSettings, { props: { store } }).body
  assert.match(afterHtml, /Edzet Electron is your default browser/)
  assert.doesNotMatch(afterHtml, /Set as Default Browser/)

  store.defaultBrowserStatus = { isDefault: false, supported: false, platform: 'linux' }
  const unsupportedHtml = render(BrowserSettings, { props: { store } }).body
  assert.doesNotMatch(unsupportedHtml, /data-default-browser-section/)
})

test('browser:focus_workspace switches to Browser workspace and preserves incoming external tab', async () => {
  const navigated = []
  let workspaceOpened = 0
  const externalTab = {
    id: 'ext-tab-1',
    projectId: '',
    documentId: '',
    title: 'External Link',
    url: 'https://external.example/article',
    active: true,
    loading: false,
    canGoBack: false,
    canGoForward: false,
    zoomFactor: 1,
    muted: false,
    audible: false,
    appearance: 'system',
    viewportPreset: 'responsive',
    crashed: false,
  }
  const bridge = makeBridge({
    async listTabs() {
      return { revision: 2, tabs: [externalTab], activeTabId: externalTab.id }
    },
    async navigate(tabId, url) {
      navigated.push({ tabId, url })
      return { ...externalTab, url }
    },
  })
  const store = new BrowserStore(bridge, {
    currentProject: () => 'proj-1',
    onOpenWorkspaceTab: () => { workspaceOpened += 1 },
  })

  const stop = store.start()
  try {
    await store.hydrate()
    store.openSidePane()
    assert.equal(store.surfaceMode, 'side-pane')
    assert.equal(store.sidePaneOpen, true)

    bridge.emitFocusWorkspace({ tabId: externalTab.id })
    await new Promise(resolve => setTimeout(resolve, 20))

    assert.equal(workspaceOpened, 1)
    assert.equal(store.surfaceMode, 'workspace')
    assert.equal(store.sidePaneOpen, false)
    assert.equal(store.activeFile?.id, 'bdoc-1')
    assert.deepEqual(navigated, [], 'must not navigate incoming external OS link away to saved activeNode')
  } finally {
    stop()
  }
})
