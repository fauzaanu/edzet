// Headless checks for BrowserStore state transitions, File-over-App Trail &
// Annotations, Ad Blocker, overlay suppression, plugin teardown, and Svelte 5 SSR output.
// Run with: npm test --prefix frontend
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server
let BrowserStore
let browserApiModule
let render
let BrowserSetup
let BrowserWorkspace
let BrowserSidePane
let BrowserSettings
let BrowserSidebar
let BrowserAnnotationsPopover
let BrowserAdBlockBar
let BrowserViewBar
let BrowserEngineBar
let BrowserCompatBanner
let BrowserToolbar
let BrowserViewport
let presenceStore

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-browserStore', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  const load = path => server.ssrLoadModule(path)
  browserApiModule = await load('/src/lib/api/browser.ts')
  ;({ BrowserStore } = await load('/src/lib/stores/browser.svelte.ts'))
  ;({ render } = await load('svelte/server'))
  BrowserSetup = (await load('/src/lib/browser/BrowserSetup.svelte')).default
  BrowserWorkspace = (await load('/src/lib/browser/BrowserWorkspace.svelte')).default
  BrowserSidePane = (await load('/src/lib/browser/BrowserSidePane.svelte')).default
  BrowserSettings = (await load('/src/lib/browser/BrowserSettings.svelte')).default
  BrowserSidebar = (await load('/src/lib/browser/BrowserSidebar.svelte')).default
  BrowserAnnotationsPopover = (await load('/src/lib/browser/BrowserAnnotationsPopover.svelte')).default
  BrowserAdBlockBar = (await load('/src/lib/browser/BrowserAdBlockBar.svelte')).default
  BrowserViewBar = (await load('/src/lib/browser/BrowserViewBar.svelte')).default
  BrowserEngineBar = (await load('/src/lib/browser/BrowserEngineBar.svelte')).default
  BrowserCompatBanner = (await load('/src/lib/browser/BrowserCompatBanner.svelte')).default
  BrowserToolbar = (await load('/src/lib/browser/BrowserToolbar.svelte')).default
  BrowserViewport = (await load('/src/lib/browser/BrowserViewport.svelte')).default
  ;({ presence: presenceStore } = await load('/src/lib/stores/presence.svelte.ts'))
})

after(async () => {
  await server?.close()
})

function makeTab(id, over = {}) {
  return {
    id,
    title: `Tab ${id}`,
    url: `https://example.com/${id}`,
    faviconUrl: '',
    loading: false,
    canGoBack: false,
    canGoForward: false,
    zoomFactor: 1,
    muted: false,
    audible: false,
    appearance: 'system',
    viewportPreset: 'responsive',
    engine: 'chromium',
    engineGeneration: 1,
    compatibilitySuggestion: null,
    blockedCount: 0,
    adBlockPaused: false,
    adBlockHost: 'example.com',
    crashed: false,
    ...over,
  }
}

function makeBrowserFile(id, over = {}) {
  return {
    id,
    projectId: 'proj-1',
    folderId: null,
    title: `Research ${id}`,
    version: 1,
    updatedAt: '2026-12-16T10:00:00Z',
    meta: {
      activeNode: 'n1',
      zoom: 1,
      appearance: 'system',
      viewport: 'responsive',
    },
    nodes: [
      { id: 'n1', parentId: '', title: 'Edzet Home', url: 'https://edzet.com', active: true },
    ],
    annotations: [],
    ...over,
  }
}

function createFakeBridge(initial = {}) {
  let tabSeq = 0
  let fileSeq = 0
  let status = {
    state: 'not_installed',
    installed: false,
    version: '',
    downloadSizeBytes: 150 * 1024 * 1024,
    diskUsage: { engineBytes: 0, profilesBytes: 12 * 1024 * 1024, totalBytes: 12 * 1024 * 1024 },
    progress: null,
    error: '',
    ...initial.status,
  }
  let tabs = [...(initial.tabs ?? [])]
  let activeTabId = initial.activeTabId ?? tabs[0]?.id ?? null
  let settings = {
    searchEngine: 'google',
    customSearchUrl: '',
    defaultZoom: 1,
    defaultAppearance: 'system',
    defaultViewportPreset: 'responsive',
    aiAccessEnabled: true,
    adBlockEnabled: true,
    adBlockAllowlist: [],
    hideAnnotationPins: false,
    defaultEngine: '',
    agentEngineSwitchPolicy: 'automatic',
    siteEnginePreferences: {},
    ...initial.settings,
  }
  let enginesStatus = {
    platform: initial.enginesStatus?.platform ?? '',
    defaultEngine: initial.enginesStatus?.defaultEngine ?? settings.defaultEngine ?? '',
    agentSwitchPolicy: initial.enginesStatus?.agentSwitchPolicy ?? settings.agentEngineSwitchPolicy ?? 'automatic',
    engines: structuredClone(initial.enginesStatus?.engines ?? []),
    sitePreferences: { ...(initial.enginesStatus?.sitePreferences ?? settings.siteEnginePreferences ?? {}) },
  }
  let adBlockStatus = {
    enabled: settings.adBlockEnabled,
    paused: false,
    host: 'example.com',
    blockedCount: 0,
    allowlist: [...settings.adBlockAllowlist],
    ruleCount: 4120,
    ...initial.adBlockStatus,
  }
  const files = new Map()
  for (const file of initial.files ?? []) {
    files.set(file.id, structuredClone(file))
  }

  const calls = []
  const listeners = {
    status: new Set(),
    progress: new Set(),
    tabs: new Set(),
    tabUpdate: new Set(),
    find: new Set(),
    settings: new Set(),
    annotation: new Set(),
    engines: new Set(),
    diagnostics: new Set(),
    switchRequest: new Set(),
  }

  const bridge = {
    calls,
    listeners,
    files,
    emitStatus(next) {
      status = { ...status, ...next }
      for (const fn of listeners.status) fn(status)
    },
    emitProgress(progress) {
      for (const fn of listeners.progress) fn(progress)
    },
    emitTabs(nextTabs, nextActiveId = nextTabs[0]?.id ?? null, agentProjectId, agentBackground = false) {
      tabs = [...nextTabs]
      activeTabId = nextActiveId
      const agentDocumentId = agentProjectId && files.keys().next().value
      if (agentDocumentId) tabs = tabs.map(tab => ({ projectId: agentProjectId, documentId: agentDocumentId, ...tab }))
      for (const fn of listeners.tabs) fn({ tabs, activeTabId, agentProjectId, agentDocumentId, agentBackground })
    },
    emitTabUpdate(tab) {
      tabs = tabs.some(t => t.id === tab.id) ? tabs.map(t => (t.id === tab.id ? tab : t)) : [...tabs, tab]
      for (const fn of listeners.tabUpdate) fn(tab)
    },
    emitAnnotation(tabId, event) {
      for (const fn of listeners.annotation) fn({ tabId, event })
    },
    emitEngines(next) {
      enginesStatus = {
        ...enginesStatus,
        ...next,
        engines: structuredClone(next.engines ?? enginesStatus.engines),
        sitePreferences: { ...(next.sitePreferences ?? enginesStatus.sitePreferences) },
      }
      for (const fn of listeners.engines) fn(structuredClone(enginesStatus))
    },
    emitDiagnostic(ev) {
      for (const fn of listeners.diagnostics) fn(ev)
    },
    emitSwitchRequest(req) {
      for (const fn of listeners.switchRequest) fn(req)
    },

    async getStatus() { calls.push(['getStatus']); return status },
    async installEngine() {
      calls.push(['installEngine'])
      status = {
        ...status,
        state: 'downloading',
        installed: false,
        progress: { stage: 'downloading', downloadedBytes: 0, totalBytes: 150 * 1024 * 1024, percent: 0 },
      }
      return status
    },
    async cancelInstall() {
      calls.push(['cancelInstall'])
      status = { ...status, state: 'not_installed', installed: false, progress: null }
    },
    async verifyEngine() {
      calls.push(['verifyEngine'])
      return { ok: true, checkedFiles: 42, message: 'All 42 engine files verified.' }
    },
    async updateEngine() {
      calls.push(['updateEngine'])
      status = { ...status, state: 'installed', installed: true, version: '132.0.1', updateAvailable: false }
      return status
    },
    async uninstallEngine(options = {}) {
      calls.push(['uninstallEngine', options])
      tabs = []
      activeTabId = null
      if (options.deleteSessionData) {
        status = {
          ...status,
          state: 'not_installed',
          installed: false,
          version: '',
          diskUsage: { engineBytes: 0, profilesBytes: 0, totalBytes: 0 },
        }
      } else {
        status = {
          ...status,
          state: 'not_installed',
          installed: false,
          version: '',
          diskUsage: {
            engineBytes: 0,
            profilesBytes: status.diskUsage.profilesBytes,
            totalBytes: status.diskUsage.profilesBytes,
          },
        }
      }
      return status
    },
    async clearBrowsingData() {
      calls.push(['clearBrowsingData'])
      status = {
        ...status,
        diskUsage: { ...status.diskUsage, profilesBytes: 0, totalBytes: status.diskUsage.engineBytes },
      }
    },
    async listTabs() { calls.push(['listTabs']); return { tabs, activeTabId } },
    async openTab(options = {}) {
      calls.push(['openTab', options])
      const id = `tab-${++tabSeq}`
      const tab = makeTab(id, {
        url: options.url || 'about:blank',
        title: options.url ? options.url : 'New Tab',
        engine: options.engine || enginesStatus.defaultEngine || 'chromium',
      })
      tabs = [...tabs, tab]
      if (options.activate !== false) activeTabId = id
      return tab
    },
    async closeTab(tabId) {
      calls.push(['closeTab', tabId])
      tabs = tabs.filter(t => t.id !== tabId)
      if (activeTabId === tabId) activeTabId = tabs[0]?.id ?? null
    },
    async activateTab(tabId) {
      calls.push(['activateTab', tabId])
      activeTabId = tabId
    },
    async navigate(tabId, input) {
      calls.push(['navigate', tabId, input])
      const updated = makeTab(tabId, { url: input, title: input })
      tabs = tabs.map(t => (t.id === tabId ? updated : t))
      return updated
    },
    async goBack(tabId) { calls.push(['goBack', tabId]) },
    async goForward(tabId) { calls.push(['goForward', tabId]) },
    async reload(tabId, ignoreCache) { calls.push(['reload', tabId, Boolean(ignoreCache)]) },
    async stop(tabId) { calls.push(['stop', tabId]) },
    async setZoom(tabId, zoomFactor) { calls.push(['setZoom', tabId, zoomFactor]) },
    async setMuted(tabId, muted) { calls.push(['setMuted', tabId, muted]) },
    async setAppearance(tabId, appearance) { calls.push(['setAppearance', tabId, appearance]) },
    async setViewport(tabId, preset) { calls.push(['setViewport', tabId, preset]) },
    async findInPage(tabId, query, options) {
      calls.push(['findInPage', tabId, query, options])
      return { tabId, query, activeMatchOrdinal: query ? 1 : 0, matches: query ? 3 : 0, finalUpdate: true }
    },
    async stopFindInPage(tabId) { calls.push(['stopFindInPage', tabId]) },
    async syncBounds(rect) { calls.push(['syncBounds', rect]) },
    async setViewportVisible(visible) { calls.push(['setViewportVisible', visible]) },
    async getAdBlockStatus(tabId = '') {
      calls.push(['getAdBlockStatus', tabId])
      return { ...adBlockStatus, allowlist: [...adBlockStatus.allowlist] }
    },
    async setAdBlockEnabled(enabled) {
      calls.push(['setAdBlockEnabled', enabled])
      settings = { ...settings, adBlockEnabled: enabled }
      adBlockStatus = { ...adBlockStatus, enabled }
      return { ...adBlockStatus, allowlist: [...adBlockStatus.allowlist] }
    },
    async toggleAdBlockSite(hostOrUrl) {
      calls.push(['toggleAdBlockSite', hostOrUrl])
      const host = hostOrUrl.replace(/^https?:\/\//i, '').split('/')[0].toLowerCase()
      const exists = adBlockStatus.allowlist.includes(host)
      const nextAllow = exists
        ? adBlockStatus.allowlist.filter(item => item !== host)
        : [...adBlockStatus.allowlist, host]
      settings = { ...settings, adBlockAllowlist: nextAllow }
      adBlockStatus = { ...adBlockStatus, paused: !exists, host, allowlist: nextAllow }
      return { ...adBlockStatus, allowlist: [...adBlockStatus.allowlist] }
    },
    async syncAnnotations(tabId, anns, visible, activeNodeId) {
      calls.push(['syncAnnotations', tabId, anns, visible, activeNodeId])
    },
    async startPinMode(tabId, repinAnnotationId = '') {
      calls.push(['startPinMode', tabId, repinAnnotationId])
    },
    async cancelPinMode(tabId) {
      calls.push(['cancelPinMode', tabId])
    },
    async focusAnnotation(tabId, annotationId) {
      calls.push(['focusAnnotation', tabId, annotationId])
    },
    async setPinsVisible(tabId, visible) {
      calls.push(['setPinsVisible', tabId, visible])
    },
    async createBrowserFile(req = {}) {
      calls.push(['createBrowserFile', req])
      const id = `bfile-${++fileSeq}`
      const nodes = req.initialUrl
        ? [{ id: 'n1', parentId: '', title: req.pageTitle || req.initialUrl, url: req.initialUrl, active: true }]
        : []
      const created = makeBrowserFile(id, {
        projectId: req.projectId || 'proj-1',
        folderId: req.folderId ?? null,
        title: req.title || 'Untitled browser',
        meta: {
          activeNode: nodes[0]?.id ?? '',
          zoom: req.meta?.zoom ?? 1,
          appearance: req.meta?.appearance ?? 'system',
          viewport: req.meta?.viewport ?? 'responsive',
        },
        nodes,
        annotations: [],
      })
      files.set(id, structuredClone(created))
      return structuredClone(created)
    },
    async ensureBrowserDocument(projectId, docId) {
      calls.push(['ensureBrowserDocument', projectId, docId])
      if (docId) return bridge.getBrowserFile(docId)
      return structuredClone(files.values().next().value) ?? bridge.createBrowserFile({ projectId })
    },
    async getBrowserFile(docId) {
      calls.push(['getBrowserFile', docId])
      const existing = files.get(docId)
      if (!existing) throw new Error(`browser file ${docId} not found`)
      return structuredClone(existing)
    },
    async saveBrowserFile(docId, payload) {
      calls.push(['saveBrowserFile', docId, payload])
      const existing = files.get(docId) ?? makeBrowserFile(docId)
      const saved = {
        ...existing,
        version: payload.version + 1,
        meta: structuredClone(payload.meta),
        nodes: structuredClone(payload.nodes),
        annotations: structuredClone(payload.annotations),
      }
      files.set(docId, structuredClone(saved))
      return structuredClone(saved)
    },
    async extractBrowserNode(docId, nodeId, title = '') {
      calls.push(['extractBrowserNode', docId, nodeId, title])
      const src = files.get(docId)
      const node = src?.nodes.find(n => n.id === nodeId)
      const id = `bfile-extract-${++fileSeq}`
      const extracted = makeBrowserFile(id, {
        projectId: src?.projectId ?? 'proj-1',
        folderId: src?.folderId ?? null,
        title: title || node?.title || 'Extracted page',
        nodes: node ? [{ id: 'n1', parentId: '', title: node.title, url: node.url, active: true }] : [],
        annotations: (src?.annotations ?? [])
          .filter(a => a.node === nodeId)
          .map(a => ({ ...a, node: 'n1' })),
      })
      files.set(id, structuredClone(extracted))
      return structuredClone(extracted)
    },
    async getSettings() { calls.push(['getSettings']); return settings },
    async updateSettings(patch) {
      calls.push(['updateSettings', patch])
      settings = { ...settings, ...patch }
      if (patch.defaultEngine !== undefined) {
        enginesStatus = {
          ...enginesStatus,
          defaultEngine: patch.defaultEngine,
          engines: enginesStatus.engines.map(e => ({ ...e, isDefault: e.id === patch.defaultEngine })),
        }
      }
      if (patch.agentEngineSwitchPolicy !== undefined) {
        enginesStatus = { ...enginesStatus, agentSwitchPolicy: patch.agentEngineSwitchPolicy }
      }
      if (patch.siteEnginePreferences !== undefined) {
        enginesStatus = { ...enginesStatus, sitePreferences: { ...patch.siteEnginePreferences } }
      }
      return settings
    },
    async listEngines() {
      calls.push(['listEngines'])
      return structuredClone(enginesStatus)
    },
    async switchTabEngine(tabId, engine, options = {}) {
      calls.push(['switchTabEngine', tabId, engine, options])
      const existing = tabs.find(t => t.id === tabId) ?? makeTab(tabId)
      const prevEngine = existing.engine || 'chromium'
      if (initial.dirtySwitch && !options.force) {
        return {
          tab: existing,
          previousEngine: prevEngine,
          engine: prevEngine,
          switched: false,
          needsConfirmation: true,
          dirtyFieldCount: initial.dirtyFieldCount ?? 2,
          capabilities: { snapshots: 'full', actions: 'full', frameAccess: 'all_frames', annotations: 'full', filtering: 'network_and_cosmetic', blockedCount: true, downloads: 'full', screenshots: 'full', findInPage: 'full', devtools: 'full', mediaCodecs: 'open_codecs', viewportEmulation: 'full' },
        }
      }
      const nextTab = {
        ...existing,
        engine,
        engineGeneration: (existing.engineGeneration ?? 1) + 1,
        compatibilitySuggestion: null,
        url: initial.switchRedirectUrl ?? existing.url,
      }
      tabs = tabs.map(t => (t.id === tabId ? nextTab : t))
      if (options.remember && existing.url) {
        try {
          const host = new URL(existing.url).hostname.toLowerCase()
          enginesStatus.sitePreferences[host] = engine
          settings.siteEnginePreferences = { ...enginesStatus.sitePreferences }
        } catch { /* ignore */ }
      }
      return {
        tab: nextTab,
        previousEngine: prevEngine,
        engine,
        switched: true,
        needsConfirmation: false,
        dirtyFieldCount: 0,
        capabilities: { snapshots: engine === 'webkit' ? 'dom_js' : 'full', actions: engine === 'webkit' ? 'dom_js' : 'full', frameAccess: engine === 'webkit' ? 'same_origin' : 'all_frames', annotations: 'full', filtering: engine === 'webkit' ? 'content_rules_and_cosmetic' : 'network_and_cosmetic', blockedCount: engine !== 'webkit', downloads: 'full', screenshots: engine === 'webkit' ? 'viewport' : 'full', findInPage: engine === 'webkit' ? 'basic' : 'full', devtools: engine === 'webkit' ? 'diagnostics_only' : 'full', mediaCodecs: engine === 'webkit' ? 'system_codecs' : 'open_codecs', viewportEmulation: engine === 'webkit' ? 'bounds_and_ua' : 'full' },
      }
    },
    async getTabDiagnostics(tabId = '') {
      calls.push(['getTabDiagnostics', tabId])
      const tab = tabs.find(t => t.id === tabId) ?? tabs[0]
      return { tabId: tab?.id ?? tabId, engine: tab?.engine ?? 'chromium', url: tab?.url ?? '', issues: [], hasDirtyForm: false }
    },
    async dismissCompatibilitySuggestion(tabId, remember = false) {
      calls.push(['dismissCompatibilitySuggestion', tabId, remember])
      tabs = tabs.map(t => (t.id === tabId ? { ...t, compatibilitySuggestion: null } : t))
    },
    async setSiteEnginePreference(host, engine) {
      calls.push(['setSiteEnginePreference', host, engine])
      if (!engine) delete enginesStatus.sitePreferences[host]
      else enginesStatus.sitePreferences[host] = engine
      settings.siteEnginePreferences = { ...enginesStatus.sitePreferences }
    },
    async clearSiteEnginePreferences() {
      calls.push(['clearSiteEnginePreferences'])
      enginesStatus.sitePreferences = {}
      settings.siteEnginePreferences = {}
    },
    async respondEngineSwitchRequest(requestId, allow, remember = false) {
      calls.push(['respondEngineSwitchRequest', requestId, allow, remember])
    },
    onStatusChange(fn) { listeners.status.add(fn); return () => listeners.status.delete(fn) },
    onProgress(fn) { listeners.progress.add(fn); return () => listeners.progress.delete(fn) },
    onTabsChange(fn) { listeners.tabs.add(fn); return () => listeners.tabs.delete(fn) },
    onTabUpdate(fn) { listeners.tabUpdate.add(fn); return () => listeners.tabUpdate.delete(fn) },
    onFindResult(fn) { listeners.find.add(fn); return () => listeners.find.delete(fn) },
    onSettingsChange(fn) { listeners.settings.add(fn); return () => listeners.settings.delete(fn) },
    onAnnotationEvent(fn) { listeners.annotation.add(fn); return () => listeners.annotation.delete(fn) },
    onEnginesChange(fn) { listeners.engines.add(fn); return () => listeners.engines.delete(fn) },
    onDiagnostics(fn) { listeners.diagnostics.add(fn); return () => listeners.diagnostics.delete(fn) },
    onSwitchRequest(fn) { listeners.switchRequest.add(fn); return () => listeners.switchRequest.delete(fn) },
  }
  return bridge
}

test('install progress transitions from not_installed to installed and supports cancel', async () => {
  const bridge = createFakeBridge()
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()

  assert.equal(store.installed, false)
  assert.equal(store.installing, false)

  await store.installEngine()
  assert.equal(store.status.state, 'downloading')
  assert.equal(store.installing, true)

  bridge.emitProgress({ stage: 'downloading', downloadedBytes: 75 * 1024 * 1024, totalBytes: 150 * 1024 * 1024, percent: 50 })
  assert.equal(store.progress.percent, 50)
  assert.equal(store.status.state, 'downloading')

  bridge.emitProgress({ stage: 'verifying', downloadedBytes: 150 * 1024 * 1024, totalBytes: 150 * 1024 * 1024, percent: 100 })
  assert.equal(store.status.state, 'verifying')

  bridge.emitProgress({ stage: 'extracting', downloadedBytes: 150 * 1024 * 1024, totalBytes: 150 * 1024 * 1024, percent: 100 })
  assert.equal(store.status.state, 'extracting')

  bridge.emitStatus({
    state: 'installed',
    installed: true,
    version: '132.0.0',
    diskUsage: { engineBytes: 310 * 1024 * 1024, profilesBytes: 12 * 1024 * 1024, totalBytes: 322 * 1024 * 1024 },
  })
  assert.equal(store.installed, true)
  assert.equal(store.installing, false)
  assert.equal(store.status.version, '132.0.0')
  stop()

  const bridge2 = createFakeBridge()
  const store2 = new BrowserStore(bridge2)
  const stop2 = store2.start()
  await store2.installEngine()
  assert.equal(store2.installing, true)
  bridge2.emitProgress({ stage: 'downloading', downloadedBytes: 10, totalBytes: 100, percent: 10 })
  assert.equal(store2.progress?.percent, 10)
  bridge2.emitProgress({ stage: 'not_installed', downloadedBytes: 0, totalBytes: 0, percent: 0 })
  assert.equal(store2.progress, null)
  assert.equal(store2.status.state, 'not_installed')
  assert.equal(store2.status.progress, null)
  await store2.cancelInstall()
  assert.equal(store2.installing, false)
  assert.equal(store2.status.state, 'not_installed')
  stop2()
})

test('uninstall clears engine state and tabs while preserving session data unless deleteSessionData is true', async () => {
  const bridge = createFakeBridge({
    status: {
      state: 'installed',
      installed: true,
      version: '132.0.0',
      diskUsage: { engineBytes: 300 * 1024 * 1024, profilesBytes: 24 * 1024 * 1024, totalBytes: 324 * 1024 * 1024 },
    },
    tabs: [makeTab('t1')],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  assert.equal(store.installed, true)
  assert.equal(store.tabs.length, 1)

  await store.uninstallEngine({ deleteSessionData: false })
  assert.equal(store.installed, false)
  assert.equal(store.tabs.length, 0)
  assert.equal(store.activeTabId, null)
  assert.equal(store.status.diskUsage.engineBytes, 0)
  assert.equal(store.status.diskUsage.profilesBytes, 24 * 1024 * 1024)

  bridge.emitStatus({ state: 'installed', installed: true, version: '132.0.0' })
  await store.uninstallEngine({ deleteSessionData: true })
  assert.equal(store.installed, false)
  assert.equal(store.status.diskUsage.profilesBytes, 0)
})

test('clearBrowsingData invokes single-session wipe and refreshes disk usage', async () => {
  const bridge = createFakeBridge({
    status: {
      state: 'installed',
      installed: true,
      version: '156.0.0',
      diskUsage: { engineBytes: 200 * 1024 * 1024, profilesBytes: 42 * 1024 * 1024, totalBytes: 242 * 1024 * 1024 },
    },
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  assert.equal(store.status.diskUsage.profilesBytes, 42 * 1024 * 1024)

  const ok = await store.clearBrowsingData()
  assert.equal(ok, true)
  assert.equal(store.status.diskUsage.profilesBytes, 0)
  assert.equal('profiles' in store, false, 'multi-profile state must be completely removed')
})

test('File-over-App Trail lifecycle: open, branch, switch, close, extract without duplicates', async () => {
  const initialFile = makeBrowserFile('doc-browser-1', {
    title: 'Maldives History Research',
    meta: { activeNode: 'n1', zoom: 1.25, appearance: 'dark', viewport: 'desktop' },
    nodes: [
      { id: 'n1', parentId: '', title: 'Edzet', url: 'https://edzet.com', active: true },
      { id: 'n2', parentId: 'n1', title: 'Docs', url: 'https://edzet.com/docs', active: false },
    ],
    annotations: [
      { id: 'c1', node: 'n1', selector: 'h1', exact: 'Edzet Studio', color: 'amber', body: 'Intro note' },
    ],
  })

  let filesChangedCount = 0
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    files: [initialFile],
  })
  const store = new BrowserStore(bridge, {
    onFilesChanged() { filesChangedCount += 1 },
  })
  const stop = store.start()
  await store.hydrate()

  // Open browser file -> applies meta, opens tab for active node n1, syncs n1's annotations
  const loaded = await store.openBrowserFile('doc-browser-1')
  assert.equal(loaded?.title, 'Maldives History Research')
  assert.equal(store.activeFile?.id, 'doc-browser-1')
  assert.equal(store.activeTrailNode?.id, 'n1')
  assert.equal(store.activeTab?.url, 'https://edzet.com')
  assert.equal(store.activeTab?.zoomFactor, 1.25)
  assert.equal(store.activeTab?.appearance, 'dark')
  assert.equal(store.activeTab?.viewportPreset, 'desktop')
  assert.ok(bridge.calls.some(c => c[0] === 'syncAnnotations' && c[4] === 'n1'))

  // Programmatic switch to existing node n2 must not create a duplicate node
  await store.switchTrailNode('n2')
  assert.equal(store.activeTrailNode?.id, 'n2')
  assert.equal(store.activeFile?.nodes.length, 2)
  assert.equal(store.activeTab?.url, 'https://edzet.com/docs')

  // User navigates from n2 to a brand-new URL -> creates child node n3 under n2
  await store.navigate('https://edzet.com/docs/trail')
  assert.equal(store.activeFile?.nodes.length, 3)
  const n3 = store.activeTrailNode
  assert.equal(n3?.parentId, 'n2')
  assert.equal(n3?.url, 'https://edzet.com/docs/trail')

  // Reloading the same URL deduplicates in place, updates title, and preserves faviconUrl across saves
  const fav = 'data:image/svg+xml,<svg xmlns="http://www.w3.org/2000/svg"/>'
  bridge.emitTabUpdate(makeTab(store.activeTab.id, { url: 'https://edzet.com/docs/trail', title: 'Trail Guide', faviconUrl: fav }))
  assert.equal(store.activeFile?.nodes.length, 3)
  assert.equal(store.activeTrailNode?.title, 'Trail Guide')
  assert.equal(store.trailNodeFavicon(store.activeTrailNode), fav)
  await store.saveActiveFileNow()
  assert.equal(store.trailNodeFavicon(store.activeTrailNode), fav, 'faviconUrl survives saveBrowserFile round-trip')

  // Collapsing n1 hides n2/n3 in visibleTrailItems, and switching to n3 expands n1 automatically
  store.toggleTrailNodeCollapsed('n1')
  assert.equal(store.isTrailNodeCollapsed('n1'), true)
  assert.deepEqual(store.visibleTrailItems.map(i => i.node.id), ['n1'])
  assert.equal(store.flatTrailItems.length, 3, 'flatTrailItems still reports total trail count')
  const collapsed = render(BrowserSidebar, { props: { store } }).body
  const filter = collapsed.match(/<div class="filter[^"]*">([\s\S]*?)<\/div>/)?.[1] ?? ''
  assert.match(filter, /title="Reveal active tab"/)
  assert.match(filter, /aria-label="Reveal active tab"/)
  assert.match(collapsed, /class="stack [^"]*grouped/, 'collapsed branch retains its header inset')
  await store.switchTrailNode(n3.id)
  assert.equal(store.isTrailNodeCollapsed('n1'), false, 'switching to a descendant uncollapses its ancestors')
  assert.doesNotMatch(render(BrowserSidebar, { props: { store } }).body, /Reveal active tab/)
  assert.deepEqual(store.visibleTrailItems.map(i => i.node.id), ['n1', 'n2', n3.id])

  // Adding a parallel root trail branch creates a root node (parentId === '')
  const rootBranch = await store.addNewTrailBranch('https://svelte.dev')
  assert.equal(rootBranch?.parentId, '')
  assert.equal(store.activeTrailNode?.id, rootBranch?.id)
  assert.equal(store.activeFile?.nodes.length, 4)

  // Extracting n1 into a standalone kind: browser file
  const extracted = await store.extractTrailNode('n1', 'Edzet Standalone')
  assert.equal(extracted?.title, 'Edzet Standalone')
  assert.equal(extracted?.annotations.length, 1)
  assert.equal(extracted?.annotations[0].node, 'n1')
  assert.ok(filesChangedCount >= 1)

  // Closing n2 re-parents n3 cleanly under n1
  await store.closeTrailNode('n2')
  const updatedN3 = store.activeFile?.nodes.find(n => n.id === n3.id)
  assert.equal(updatedN3?.parentId, 'n1')

  stop()
})

test('foreground agent pages reveal the browser from a document without restoring a stale saved URL', async () => {
  const page = makeTab('research', { active: true })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true },
    files: [makeBrowserFile('saved')],
    tabs: [page],
  })
  let mode = 'document'
  const store = new BrowserStore(bridge, {
    onAgentPage(projectId) {
      if (projectId !== 'proj-1') return false
      mode = 'browser'
      return true
    },
  })
  const stop = store.start()
  await store.hydrate()
  bridge.emitTabs([page], page.id)
  bridge.emitTabs([page], page.id, 'elsewhere')
  assert.equal(mode, 'document')
  bridge.emitTabs([page], page.id, 'proj-1')
  assert.equal(mode, 'browser', 'even an already active native tab needs to reveal the workspace')
  await new Promise(resolve => setImmediate(resolve))
  assert.equal(store.activeFile.id, 'saved')
  assert.ok(!render(BrowserWorkspace, { props: { store } }).body.includes('data-browser-empty'))
  assert.equal(store.activeTrailNode?.url, page.url)
  assert.ok(!bridge.calls.some(([name]) => name === 'navigate' || name === 'openTab'))
  mode = 'document'
  bridge.emitTabs([page], page.id)
  assert.equal(mode, 'document', 'passive updates never steal focus')
  bridge.emitTabs([page], page.id, 'proj-1')
  assert.equal(mode, 'browser')
  await store.flushActiveFileSave()
  stop()
})

test('empty browser file records root trail node on navigation, existing live tab, applyTabs, openTab, and ignores stale programmaticNav', async () => {
  // 1. Newly created empty browser file -> navigating from about:blank to https://www.google.com records Trail 1 and saves.
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
  })
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()

  const created = await store.createBrowserFile({ projectId: 'proj-1', title: 'Fauzaan' })
  assert.equal(created?.nodes.length, 0)
  assert.equal(store.flatTrailItems.length, 0)

  await store.navigate('https://www.google.com')
  assert.equal(store.flatTrailItems.length, 1, 'navigating empty browser file records root trail node immediately')
  assert.equal(store.activeTrailNode?.url, 'https://www.google.com')

  bridge.emitTabUpdate(makeTab(store.activeTab.id, { url: 'https://www.google.com', title: 'Google' }))
  assert.equal(store.flatTrailItems.length, 1, 'title refinement updates root node in place')
  assert.equal(store.activeTrailNode?.title, 'Google')
  await store.saveActiveFileNow()
  assert.equal(bridge.files.get(created.id)?.nodes.length, 1, 'root trail node persists via saveBrowserFile')

  // 2. Opening another empty browser file while a live tab already displays https://www.google.com
  //    AND even if a prior programmaticNav was still in flight -> clears stale guard and seeds Trail 1!
  const emptyDoc = makeBrowserFile('doc-empty-live', {
    title: 'Empty Live File',
    meta: { activeNode: '', zoom: 1, appearance: 'system', viewport: 'responsive' },
    nodes: [],
  })
  bridge.files.set(emptyDoc.id, structuredClone(emptyDoc))

  await store.openBrowserFile(emptyDoc.id)
  assert.equal(store.activeFile?.id, emptyDoc.id)
  assert.equal(store.flatTrailItems.length, 1, 'opening empty browser file with live tab seeds root trail node')
  assert.equal(store.activeTrailNode?.url, 'https://www.google.com')

  // 3. Creating a new browser file without initialUrl while a live real URL is already open captures Trail 1.
  const createdWithLiveTab = await store.createBrowserFile({ projectId: 'proj-1', title: 'Live Capture' })
  assert.equal(store.activeFile?.id, createdWithLiveTab?.id)
  assert.equal(store.flatTrailItems.length, 1, 'creating empty browser file with live tab seeds root trail node')
  assert.equal(store.activeTrailNode?.url, 'https://www.google.com')

  // 4. applyTabs (browser:tabs) arriving after opening an empty browser file seeds Trail 1.
  const emptyForTabs = makeBrowserFile('doc-empty-tabs', {
    title: 'Waiting For Tabs',
    meta: { activeNode: '', zoom: 1, appearance: 'system', viewport: 'responsive' },
    nodes: [],
  })
  bridge.files.set(emptyForTabs.id, structuredClone(emptyForTabs))
  bridge.emitTabs([], null)
  await store.openBrowserFile(emptyForTabs.id)
  assert.equal(store.flatTrailItems.length, 0)
  bridge.emitTabs([makeTab('agent-tab', { url: 'https://www.google.com', title: 'Google', active: true })], 'agent-tab')
  assert.equal(store.flatTrailItems.length, 1, 'applyTabs seeds root trail node when empty browser file receives a live tab')
  assert.equal(store.activeTrailNode?.url, 'https://www.google.com')

  // 5. openTab({ url, activate: true }) when another tab exists activates activeTabId BEFORE upsertTab, seeding Trail 1.
  const emptyForOpenTab = makeBrowserFile('doc-empty-opentab', {
    title: 'OpenTab Seed',
    meta: { activeNode: '', zoom: 1, appearance: 'system', viewport: 'responsive' },
    nodes: [],
  })
  bridge.files.set(emptyForOpenTab.id, structuredClone(emptyForOpenTab))
  bridge.emitTabs([makeTab('blank-tab', { url: 'about:blank', title: 'New Tab' })], 'blank-tab')
  await store.openBrowserFile(emptyForOpenTab.id)
  assert.equal(store.flatTrailItems.length, 0)
  await store.openTab({ url: 'https://www.google.com', activate: true })
  assert.equal(store.flatTrailItems.length, 1, 'openTab activates tab before reconciling trail')
  assert.equal(store.activeTrailNode?.url, 'https://www.google.com')

  stop()
})

test('browser:annotation events handle ready, create, update, heal, repin, anchor_status, delete, and pin_mode_changed', async () => {
  const file = makeBrowserFile('doc-ann-1', {
    nodes: [
      { id: 'n1', parentId: '', title: 'Page One', url: 'https://edzet.com/p1', active: true },
      { id: 'n2', parentId: 'n1', title: 'Page Two', url: 'https://edzet.com/p2', active: false },
    ],
    annotations: [
      { id: 'c1', node: 'n2', selector: 'h2', exact: 'Section', color: 'blue', body: 'On page two' },
    ],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1', { url: 'https://edzet.com/p1' })],
    activeTabId: 't1',
    files: [file],
  })
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()
  await store.openBrowserFile('doc-ann-1')

  // 1. pin_mode_changed updates reactive pinModeActive + repinAnnotationId
  bridge.emitAnnotation('t1', { type: 'pin_mode_changed', active: true, repinId: '' })
  assert.equal(store.pinModeActive, true)
  assert.equal(store.repinAnnotationId, null)

  // 2. create adds annotation to active node, persists, and syncs overlay
  bridge.emitAnnotation('t1', {
    type: 'create',
    annotation: {
      id: 'c2',
      selector: 'article p:nth-of-type(1)',
      exact: 'ދިވެހި ލިޔުން',
      color: 'amber',
      pageLevel: false,
      unanchored: false,
      body: 'މުހިންމު ނޯޓު',
    },
  })
  await Promise.resolve()
  await Promise.resolve()
  assert.equal(store.activeNodeAnnotations.length, 1)
  assert.equal(store.activeNodeAnnotations[0].id, 'c2')
  assert.equal(store.activeNodeAnnotations[0].body, 'މުހިންމު ނޯޓު')

  // 3. update modifies body/color
  bridge.emitAnnotation('t1', { type: 'update', id: 'c2', body: 'Updated note', color: 'green' })
  await Promise.resolve()
  assert.equal(store.activeNodeAnnotations[0].body, 'Updated note')
  assert.equal(store.activeNodeAnnotations[0].color, 'green')

  // 4. anchor_status marks c2 unanchored IN MEMORY without deleting quote or body
  bridge.emitAnnotation('t1', { type: 'anchor_status', statuses: { c2: 'unanchored' } })
  await Promise.resolve()
  assert.equal(store.unanchoredCount, 1)
  assert.equal(store.activeNodeAnnotations[0].unanchored, true)
  assert.equal(store.activeNodeAnnotations[0].exact, 'ދިވެހި ލިޔުން')
  assert.equal(store.activeNodeAnnotations[0].body, 'Updated note')

  // 5. repin updates anchor and clears unanchored
  bridge.emitAnnotation('t1', {
    type: 'repin',
    id: 'c2',
    selector: 'main h1',
    elementLabel: 'Hero heading',
    rect: { x: 0.4, y: 0.5 },
  })
  await Promise.resolve()
  assert.equal(store.unanchoredCount, 0)
  assert.equal(store.activeNodeAnnotations[0].selector, 'main h1')
  assert.equal(Boolean(store.activeNodeAnnotations[0].unanchored), false)

  // 6. heal updates selector silently
  bridge.emitAnnotation('t1', { type: 'heal', id: 'c2', selector: 'main h1.healed', rect: { x: 0.5, y: 0.5 } })
  await Promise.resolve()
  assert.equal(store.activeNodeAnnotations[0].selector, 'main h1.healed')

  // 7. keepAsPageNote converts c2 to pageLevel
  await store.keepAsPageNote('c2')
  assert.equal(store.activeNodeAnnotations[0].pageLevel, true)
  assert.equal(store.activeNodeAnnotations[0].selector, undefined)

  // 8. focusAnnotation on another node (c1 on n2) switches trail node first, then focuses on ready
  bridge.calls.length = 0
  await store.focusAnnotation('c1')
  assert.equal(store.activeTrailNode?.id, 'n2')
  bridge.emitAnnotation('t1', { type: 'ready' })
  await Promise.resolve()
  await Promise.resolve()
  assert.ok(bridge.calls.some(c => c[0] === 'focusAnnotation' && c[2] === 'c1'))

  // 9. delete removes annotation
  bridge.emitAnnotation('t1', { type: 'delete', id: 'c1' })
  await Promise.resolve()
  assert.equal(store.activeNodeAnnotations.length, 0)

  stop()
})

test('Ad Blocker actions toggle global state, site allowlist, and quiet view pins', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1', { url: 'https://news.example.org/story', blockedCount: 14, adBlockHost: 'news.example.org' })],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()

  assert.equal(store.effectiveBlockedCount, 14)
  assert.equal(store.effectiveAdBlockPaused, false)

  await store.toggleAdBlockSite('news.example.org')
  assert.equal(store.effectiveAdBlockPaused, true)
  assert.deepEqual(store.settings.adBlockAllowlist, ['news.example.org'])

  await store.toggleAdBlockSite('news.example.org')
  assert.equal(store.effectiveAdBlockPaused, false)
  assert.deepEqual(store.settings.adBlockAllowlist, [])

  await store.setAdBlockEnabled(false)
  assert.equal(store.settings.adBlockEnabled, false)
  assert.equal(store.adBlockStatus.enabled, false)

  await store.toggleHidePins()
  assert.equal(store.pinsVisible, false)
  assert.ok(bridge.calls.some(c => c[0] === 'setPinsVisible' && c[2] === false))
})

test('inline docked panels and toolbar bars NEVER suppress or pause native viewport', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1')],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('workspace')
  const detach = store.attachViewport({ x: 240, y: 80, width: 900, height: 640, dpr: 2 })
  await Promise.resolve()
  assert.equal(store.viewportVisible, true)
  bridge.calls.length = 0

  store.narrowWorkspace = true
  assert.equal(store.trailPanelOpen, false, 'small workspaces start with only the toolbar toggle')
  store.toggleTrailPanel()
  assert.equal(store.trailPanelOpen, true)
  store.closeTrailPanel()
  store.narrowWorkspace = false

  // Workspace defaults Trails sidebar open; toggling closes and reopens cleanly without pausing CEF.
  assert.equal(store.workspaceTrailOpen, true)
  assert.equal(store.trailPanelOpen, true)

  store.toggleCommentsPanel()
  assert.equal(store.commentsPanelOpen, true)
  assert.equal(store.trailPanelOpen, true, 'workspace allows left Trails and right Notes panels simultaneously')
  assert.equal(store.overlaySuppressed, false)
  assert.equal(store.viewportVisible, true)

  store.toggleTrailPanel()
  assert.equal(store.trailPanelOpen, false)
  store.toggleTrailPanel()
  assert.equal(store.trailPanelOpen, true)
  assert.equal(store.commentsPanelOpen, true)
  assert.equal(store.overlaySuppressed, false)
  assert.equal(store.viewportVisible, true)

  store.toggleToolbarBar('adblock')
  assert.equal(store.activeToolbarBar, 'adblock')
  assert.equal(store.overlaySuppressed, false)
  assert.equal(store.viewportVisible, true)

  store.toggleToolbarBar('view')
  assert.equal(store.activeToolbarBar, 'view')
  assert.equal(store.overlaySuppressed, false)
  assert.equal(store.viewportVisible, true)

  // Escape closes active toolbar bar cleanly.
  const escHandled = store.handleKeydown({
    key: 'Escape', metaKey: false, ctrlKey: false, altKey: false, shiftKey: false,
    isComposing: false, defaultPrevented: false, keyCode: 27, preventDefault() {},
  })
  assert.equal(escHandled, true)
  assert.equal(store.activeToolbarBar, null)

  // Zero setViewportVisible(false) calls were ever triggered by toolbar controls.
  assert.equal(
    bridge.calls.filter(c => c[0] === 'setViewportVisible' && c[1] === false).length,
    0,
  )

  // In narrow side-pane mode, Trails defaults collapsed and Trail/Comments drawers are mutually exclusive.
  store.setSurfaceMode('side-pane')
  assert.equal(store.sidePaneTrailOpen, false)
  assert.equal(store.trailPanelOpen, false)
  store.closeCommentsPanel()
  store.toggleCommentsPanel()
  assert.equal(store.commentsPanelOpen, true)
  assert.equal(store.trailPanelOpen, false)
  store.toggleTrailPanel()
  assert.equal(store.trailPanelOpen, true)
  assert.equal(store.commentsPanelOpen, false)
  assert.equal(store.workspaceTrailOpen, true, 'side-pane toggle does not overwrite workspace default')

  detach()
})

test('visibility drain queue serializes rapid hide/show transitions, captures backdrop preview, and remeasures without replaying stale bounds', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1')],
    activeTabId: 't1',
  })

  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('workspace')

  const visResolvers = []
  const visOrder = []
  bridge.setViewportVisible = visible => {
    bridge.calls.push(['setViewportVisible', visible])
    visOrder.push(visible)
    return new Promise(resolve => { visResolvers.push(resolve) })
  }
  bridge.captureViewportPreview = async tabId => {
    bridge.calls.push(['captureViewportPreview', tabId])
    return 'data:image/jpeg;base64,/9j/previewFrame'
  }

  const detach = store.attachViewport({ x: 240, y: 80, width: 900, height: 640, dpr: 2 })
  assert.deepEqual(visOrder, [true])
  visResolvers.shift()()
  for (let i = 0; i < 4; i++) await Promise.resolve()

  const tickBefore = store.boundsSyncTick
  const release = store.pushOverlay()
  for (let i = 0; i < 4; i++) await Promise.resolve()

  assert.equal(store.overlaySuppressed, true)
  assert.equal(store.viewportBackdropUrl, 'data:image/jpeg;base64,/9j/previewFrame')
  assert.deepEqual(visOrder, [true, false])

  // BrowserViewport keeps native-placeholder mounted and renders backdrop image, never "paused" notice.
  const backdropHtml = render(BrowserViewport, { props: { store } }).body
  assert.ok(backdropHtml.includes('native-placeholder'))
  assert.ok(backdropHtml.includes('viewport-backdrop'))
  assert.ok(!backdropHtml.includes('Browser view paused'))

  // Release overlay WHILE setViewportVisible(false) is still in flight -> must serialize, never race!
  release()
  assert.deepEqual(visOrder, [true, false], 'must wait for in-flight hide before sending show')

  visResolvers.shift()() // finish hide
  for (let i = 0; i < 4; i++) await Promise.resolve()
  assert.deepEqual(visOrder, [true, false, true], 'sends show strictly after hide completes')

  const syncCountBeforeShow = bridge.calls.filter(c => c[0] === 'syncBounds').length
  visResolvers.shift()() // finish show
  for (let i = 0; i < 6; i++) await Promise.resolve()

  assert.equal(bridge.calls.filter(c => c[0] === 'syncBounds').length, syncCountBeforeShow)
  assert.ok(store.boundsSyncTick > tickBefore, 'bumps boundsSyncTick to re-measure DOM on restore')
  assert.equal(store.viewportBackdropUrl, '', 'clears backdrop preview after native view restores')

  detach()
})

test('tab open, activate, zoom clamping, mute, find-in-page, and close fallback', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '132.0.0' },
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()

  const first = await store.openTab({ url: 'https://edzet.com' })
  const second = await store.openTab({ url: 'https://example.org' })
  assert.equal(store.tabs.length, 2)
  assert.equal(store.activeTab?.id, second.id)

  await store.activateTab(first.id)
  assert.equal(store.activeTab?.id, first.id)

  await store.setZoom(99)
  assert.equal(store.activeTab?.zoomFactor, 5)
  await store.setZoom(0.01)
  assert.equal(store.activeTab?.zoomFactor, 0.25)

  await store.toggleMute(first.id)
  assert.equal(store.activeTab?.muted, true)

  store.openFind()
  await store.setFindQuery('dhivehi')
  assert.equal(store.findMatches, 3)
  assert.equal(store.findActiveOrdinal, 1)
  await store.closeFind()
  assert.equal(store.findOpen, false)
  assert.equal(store.findMatches, 0)

  bridge.calls.length = 0
  await store.closeTab(first.id)
  assert.equal(store.tabs.length, 1)
  assert.equal(store.activeTab?.id, second.id)
  assert.equal(
    bridge.calls.filter(call => call[0] === 'activateTab').length,
    0,
    'closeTab must not race a second client-side activateTab call',
  )
})

test('applyTabs resets find bar when tabs become empty and closeTab lets backend decide promoted tab', async () => {
  const t1 = makeTab('t1')
  const t2 = makeTab('t2')
  const t3 = makeTab('t3')
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '132.0.0' },
    tabs: [t1, t2, t3],
    activeTabId: 't2',
  })
  const origClose = bridge.closeTab.bind(bridge)
  bridge.closeTab = async tabId => {
    await origClose(tabId)
    bridge.emitTabs(
      tabId === 't2' ? [t1, t3] : [],
      tabId === 't2' ? 't1' : null,
    )
  }

  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()

  store.openFind()
  await store.setFindQuery('edzet')
  assert.equal(store.findOpen, true)
  assert.equal(store.findQuery, 'edzet')
  assert.equal(store.findMatches, 3)

  bridge.calls.length = 0
  await store.closeTab('t2')
  assert.equal(store.activeTabId, 't1')
  assert.equal(bridge.calls.filter(c => c[0] === 'activateTab').length, 0)

  bridge.emitTabs([], null)
  assert.equal(store.tabs.length, 0)
  assert.equal(store.activeTabId, null)
  assert.equal(store.findOpen, false)
  assert.equal(store.findQuery, '')
  assert.equal(store.findMatches, 0)
  assert.equal(store.findActiveOrdinal, 0)
  stop()
})

test('attachViewport mount tokens prevent unmount race when switching workspace and side pane', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '132.0.0' },
    tabs: [makeTab('t1')],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('workspace')
  bridge.calls.length = 0

  const rectA = { x: 240, y: 80, width: 900, height: 640, dpr: 2 }
  const rectB = { x: 800, y: 40, width: 460, height: 700, dpr: 2 }
  const detachA = store.attachViewport(rectA)
  await Promise.resolve()
  assert.equal(store.viewportMounted, true)
  assert.equal(store.viewportVisible, true)

  const detachB = store.attachViewport(rectB)
  await Promise.resolve()
  assert.equal(store.viewportMounted, true)
  assert.deepEqual(store.lastBounds, rectB)

  detachA()
  detachA()
  await Promise.resolve()
  assert.equal(store.viewportMounted, true)
  assert.equal(store.viewportVisible, true)
  const visibilityCalls = () => bridge.calls.filter(call => call[0] === 'setViewportVisible').map(call => call[1])
  assert.deepEqual(visibilityCalls(), [true])

  detachB()
  await Promise.resolve()
  assert.equal(store.viewportMounted, false)
  assert.equal(store.viewportVisible, false)
  assert.deepEqual(visibilityCalls(), [true, false])
})

test('background & inactive tabs record Trail nodes (3-step repro, 18 parallel opens with serialized saves, and live tab activation)', async () => {
  // 1. Exact 3-step repro:
  //    Step 1: background: true open -> records Trail node without stealing activeNode
  //    Step 2: background: false open -> records Trail node and sets activeNode
  //    Step 3: navigate on inactive background tab -> appends child under that tab's node without stealing activeNode
  const initialFile = makeBrowserFile('doc-bg-1', {
    title: 'Research Run',
    meta: { activeNode: 'n1', zoom: 1, appearance: 'system', viewport: 'responsive' },
    nodes: [
      { id: 'n1', parentId: '', title: 'Start', url: 'https://start.example.com', active: true },
    ],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t-start', { url: 'https://start.example.com', title: 'Start', active: true })],
    activeTabId: 't-start',
    files: [initialFile],
  })
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()
  await store.openBrowserFile('doc-bg-1')
  assert.equal(store.activeTrailNode?.id, 'n1')

  // Step 1: background: true tab opened via MCP (Go emits browser:tabs with activeTabId still 't-start').
  const bgTab = makeTab('t-bg-1', {
    url: 'https://example.com',
    title: 'Example Domain',
    faviconUrl: 'https://example.com/favicon.ico',
    active: false,
    parentTabId: 't-start',
  })
  bridge.emitTabs([store.tabs[0], bgTab], 't-start')
  assert.equal(store.activeFile?.nodes.length, 2, 'Step 1: background tab recorded in Trail')
  const bgNode1 = store.activeFile?.nodes.find(n => n.url === 'https://example.com')
  assert.ok(bgNode1)
  assert.equal(bgNode1.parentId, 'n1')
  assert.equal(bgNode1.active, false)
  assert.equal(store.activeTrailNode?.id, 'n1', 'Step 1: background tab never steals activeNode')
  assert.equal(store.trailNodeFavicon(bgNode1), 'https://example.com/favicon.ico')

  // Step 2: background: false tab opened via MCP -> active tab, node appended & becomes activeNode.
  const fgTab = makeTab('t-fg-2', {
    url: 'https://example.com',
    title: 'Example Foreground',
    active: true,
    parentTabId: 't-start',
  })
  bridge.emitTabs(
    [
      { ...store.tabs[0], active: false },
      bgTab,
      fgTab,
    ],
    't-fg-2',
  )
  assert.equal(store.activeFile?.nodes.length, 3, 'Step 2: foreground tab appended to Trail')
  const fgNode = store.activeTrailNode
  assert.ok(fgNode)
  assert.notEqual(fgNode.id, bgNode1.id)
  assert.equal(fgNode.url, 'https://example.com')
  assert.equal(fgNode.active, true)

  // Step 3: a page redirect on inactive background tab 't-bg-1' -> child node under bgNode1, activeNode unchanged!
  bridge.emitTabUpdate(
    makeTab('t-bg-1', {
      url: 'https://example.org',
      title: 'Example Org',
      faviconUrl: 'https://example.org/favicon.ico',
      active: false,
    }),
  )
  assert.equal(store.activeFile?.nodes.length, 4, 'Step 3: inactive tab navigate recorded as child Trail node')
  const bgChildNode = store.activeFile?.nodes.find(n => n.url === 'https://example.org')
  assert.ok(bgChildNode)
  assert.equal(bgChildNode.parentId, bgNode1.id)
  assert.equal(bgChildNode.active, false)
  assert.equal(store.activeTrailNode?.id, fgNode.id, 'Step 3: navigating inactive tab never steals activeNode')

  // Same-URL title refinement on inactive tab updates in place with zero duplicates.
  bridge.emitTabUpdate(
    makeTab('t-bg-1', {
      url: 'https://example.org/',
      title: 'Example Org — Loaded',
      faviconUrl: 'https://example.org/favicon.ico',
      active: false,
    }),
  )
  assert.equal(store.activeFile?.nodes.length, 4, 'same-URL update on inactive tab deduplicates in place')
  assert.equal(store.activeFile?.nodes.find(n => n.id === bgChildNode.id)?.title, 'Example Org — Loaded')

  // Native tool activation selects the exact live page even when URLs match.
  bridge.calls.length = 0
  function selectNative(id) {
    bridge.emitTabs(store.tabs.map(tab => ({ ...tab, active: tab.id === id })), id)
  }
  selectNative('t-start')
  assert.equal(store.activeTrailNode?.id, 'n1')
  selectNative('t-bg-1')
  assert.equal(store.activeTrailNode?.id, bgChildNode.id)
  assert.equal(store.activeTab?.url, 'https://example.org/')
  selectNative('t-fg-2')
  assert.equal(store.activeTrailNode?.id, fgNode.id)
  assert.equal(store.activeFile?.nodes.length, 4)
  assert.equal(bridge.calls.some(c => c[0] === 'activateTab' || c[0] === 'navigate'), false)
  await store.flushActiveFileSave()
  assert.equal(bridge.files.get('doc-bg-1').meta.activeNode, fgNode.id)

  // Clicking the background tab's Trail node activates that live tab cleanly (no reload/navigate).
  bridge.calls.length = 0
  await store.switchTrailNode(bgChildNode.id)
  assert.equal(store.activeTrailNode?.id, bgChildNode.id)
  assert.equal(store.activeTabId, 't-bg-1')
  assert.ok(bridge.calls.some(c => c[0] === 'activateTab' && c[1] === 't-bg-1'))
  assert.equal(bridge.calls.filter(c => c[0] === 'navigate').length, 0, 'reuses already-loaded live tab')

  // 2. Rapid fan-out of 18 parallel background tabs with slow async saves:
  //    all 18 nodes recorded, saves strictly serialized with monotonic versions, zero clobbering!
  const researchFile = makeBrowserFile('doc-bg-18', {
    title: '18 Source Research',
    meta: { activeNode: 'n1', zoom: 1, appearance: 'system', viewport: 'responsive' },
    nodes: [{ id: 'n1', parentId: '', title: 'Hub', url: 'https://hub.example.com', active: true }],
  })
  bridge.files.set(researchFile.id, structuredClone(researchFile))
  bridge.emitTabs([makeTab('t-hub', { url: 'https://hub.example.com', title: 'Hub', active: true })], 't-hub')
  await store.openBrowserFile(researchFile.id)

  let inFlightSaves = 0
  let maxConcurrentSaves = 0
  const seenSaveVersions = []
  const saveResolvers = []
  const origSave = bridge.saveBrowserFile.bind(bridge)
  bridge.saveBrowserFile = (docId, payload) => {
    inFlightSaves += 1
    if (inFlightSaves > maxConcurrentSaves) maxConcurrentSaves = inFlightSaves
    seenSaveVersions.push(payload.version)
    return new Promise((resolve, reject) => {
      saveResolvers.push(async () => {
        try {
          const saved = await origSave(docId, payload)
          inFlightSaves -= 1
          resolve(saved)
        } catch (err) {
          inFlightSaves -= 1
          reject(err)
        }
      })
    })
  }

  let currentTabs = [makeTab('t-hub', { url: 'https://hub.example.com', title: 'Hub', active: true })]
  // Open first 6 background tabs and kick off a save mid-burst.
  for (let i = 1; i <= 6; i++) {
    currentTabs = [
      ...currentTabs,
      makeTab(`bg-${i}`, {
        url: `https://source-${i}.example.com/article`,
        title: `Source ${i}`,
        active: false,
        parentTabId: 't-hub',
      }),
    ]
    bridge.emitTabs(currentTabs, 't-hub')
  }
  const flushP = store.flushActiveFileSave()
  assert.equal(saveResolvers.length, 1, 'first save is in flight')

  // While the first save is in flight, 12 more background tabs arrive!
  for (let i = 7; i <= 18; i++) {
    currentTabs = [
      ...currentTabs,
      makeTab(`bg-${i}`, {
        url: `https://source-${i}.example.com/article`,
        title: `Source ${i}`,
        active: false,
        parentTabId: 't-hub',
      }),
    ]
    bridge.emitTabs(currentTabs, 't-hub')
  }

  // Drain all serialized saves.
  while (saveResolvers.length > 0) {
    await saveResolvers.shift()()
    await Promise.resolve()
    await Promise.resolve()
  }
  await flushP

  assert.equal(maxConcurrentSaves, 1, 'saveBrowserFile calls must be strictly serialized')
  assert.equal(store.activeFile?.nodes.length, 19, 'hub + all 18 background tabs preserved without clobbering')
  assert.equal(bridge.files.get(researchFile.id)?.nodes.length, 19, 'all 19 nodes persisted to storage')
  assert.equal(store.activeTrailNode?.id, 'n1', 'activeNode stayed on hub throughout all 18 background opens')
  for (let i = 1; i < seenSaveVersions.length; i++) {
    assert.ok(seenSaveVersions[i] > seenSaveVersions[i - 1], 'chained save versions strictly increase')
  }

  stop()
})

test('resizable Trails and Comments panel widths clamp, reset, persist, and render accessible handles', async () => {
  const storage = new Map()
  const prevStorage = globalThis.localStorage
  globalThis.localStorage = {
    getItem: key => (storage.has(key) ? storage.get(key) : null),
    setItem: (key, value) => { storage.set(key, String(value)) },
    removeItem: key => { storage.delete(key) },
  }

  try {
    const bridge = createFakeBridge({
      status: { state: 'installed', installed: true, version: '156.0.0' },
      tabs: [makeTab('t1', { url: 'https://edzet.com' })],
      activeTabId: 't1',
      files: [makeBrowserFile('doc-resize')],
    })
    const store = new BrowserStore(bridge)
    await store.hydrate()
    await store.openBrowserFile('doc-resize')

    assert.equal(store.trailPanelWidth, 280)
    assert.equal(store.commentsPanelWidth, 320)

    store.setTrailPanelWidth(420)
    assert.equal(store.trailPanelWidth, 420)
    assert.equal(storage.get('edzet.browser.trail-width'), '420')
    store.setTrailPanelWidth(999)
    assert.equal(store.trailPanelWidth, 520)
    store.setTrailPanelWidth(50)
    assert.equal(store.trailPanelWidth, 200)
    store.resetTrailPanelWidth()
    assert.equal(store.trailPanelWidth, 280)

    store.setCommentsPanelWidth(440)
    assert.equal(store.commentsPanelWidth, 440)
    assert.equal(JSON.parse(storage.get('edzet.appearance.v1'))['notes-width'], 440)
    store.setSidePaneWidth(650)
    assert.equal(JSON.parse(storage.get('edzet.appearance.v1'))['browser-width'], 650)
    store.setCommentsPanelWidth(999)
    assert.equal(store.commentsPanelWidth, 520)
    store.setCommentsPanelWidth(100)
    assert.equal(store.commentsPanelWidth, 260)
    store.resetCommentsPanelWidth()
    assert.equal(store.commentsPanelWidth, 320)

    // New store hydrates persisted widths from localStorage.
    store.setTrailPanelWidth(380)
    store.setCommentsPanelWidth(360)
    const store2 = new BrowserStore(bridge)
    assert.equal(store2.trailPanelWidth, 380)
    assert.equal(store2.commentsPanelWidth, 360)
    assert.equal(store2.sidePaneWidth, 650)
    const { appearance } = await server.ssrLoadModule('/src/lib/appearance/index.svelte.ts')
    appearance.set('browser-width', 550)
    assert.equal(store.sidePaneWidth, 550)
    appearance.reset('browser-width')
    assert.equal(store2.sidePaneWidth, 460)

    // Only Notes reserves canvas space.
    store.toggleCommentsPanel()
    const html = render(BrowserWorkspace, { props: { store } }).body
    assert.ok(!html.includes('data-resize-handle="trail"'))
    assert.ok(html.includes('data-resize-handle="comments"'))
    assert.ok(html.includes('data-browser-cutout'))
    assert.ok(html.includes('--comments-panel-width: 360px'))
    assert.ok(html.includes('role="separator"'))
    assert.ok(html.includes('aria-orientation="vertical"'))
    appearance.reset('notes-width')
    assert.equal(store.commentsPanelWidth, 320)
  } finally {
    globalThis.localStorage = prevStorage
  }
})

test('Files menus leave a disjoint native page live and suppress overlapping surfaces', async t => {
  const { contextMenu, sidebarMenuLeft } = await server.ssrLoadModule('/src/lib/stores/contextMenu.svelte.ts')
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true },
    tabs: [makeTab('t1')], activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('workspace')
  const detach = store.attachViewport({ x: 300, y: 80, width: 900, height: 640, dpr: 2 })
  await new Promise(resolve => setImmediate(resolve))
  bridge.calls.length = 0
  bridge.captureViewportPreview = async () => { bridge.calls.push(['preview']); return '' }
  const changes = () => bridge.calls.filter(([name]) => ['preview', 'setViewportVisible'].includes(name))
  globalThis.document = { activeElement: null }
  globalThis.HTMLElement = class {}
  t.after(() => {
    contextMenu.close(false)
    detach()
    delete globalThis.document
    delete globalThis.HTMLElement
  })
  const event = { clientX: 270, clientY: 160, preventDefault() {}, stopPropagation() {} }
  const viewport = () => store.lastBounds
  const entries = [{ label: 'Open', run() {} }]
  const open = () => contextMenu.open(event, entries, undefined, viewport)
  let release
  function sync() {
    if (contextMenu.occludesBrowser) release ??= store.pushOverlay()
    else { release?.(); release = undefined }
  }
  open()
  sync()
  const left = sidebarMenuLeft(270, 216, viewport(), 12, 1200)
  const root = { left, right: left + 216 }
  assert.ok(root.left >= 12 && root.right < 300)
  contextMenu.measure([root])
  sync()
  contextMenu.close(false)
  sync()
  await Promise.resolve()
  assert.deepEqual(changes(), [])

  open()
  contextMenu.measure([root, { left: root.right - 4, right: root.right + 172 }])
  sync()
  await new Promise(resolve => setImmediate(resolve))
  assert.deepEqual(changes(), [['preview'], ['setViewportVisible', false]])
  contextMenu.measure([root])
  sync()
  await new Promise(resolve => setImmediate(resolve))
  assert.deepEqual(changes().at(-1), ['setViewportVisible', true])

  store.lastBounds = { ...viewport(), x: 190 }
  assert.equal(contextMenu.occludesBrowser, true, 'a narrower dock no longer fits')
  store.lastBounds = { ...viewport(), x: 0 }
  const right = sidebarMenuLeft(1160, 216, viewport(), 12, 1200)
  contextMenu.measure([{ left: right, right: right + 216 }])
  assert.equal(contextMenu.occludesBrowser, false, 'right dock')
  contextMenu.open(event, entries)
  assert.equal(contextMenu.occludesBrowser, true, 'unmeasured global menus stay conservative')
})

test('contextMenu.open returns boolean, skips empty menus, and closes replaced menu callback', async t => {
  const { contextMenu } = await server.ssrLoadModule('/src/lib/stores/contextMenu.svelte.ts')
  globalThis.document = { activeElement: null }
  globalThis.HTMLElement = class {}
  t.after(() => {
    contextMenu.close(false)
    delete globalThis.document
    delete globalThis.HTMLElement
  })
  const event = { clientX: 100, clientY: 120, preventDefault() {}, stopPropagation() {} }
  const closed = []
  assert.equal(contextMenu.open(event, []), false, 'empty entries return false')
  assert.equal(contextMenu.open(event, ['divider', 'divider']), false, 'divider-only entries return false')
  assert.equal(contextMenu.current, null)

  const openedFirst = contextMenu.open(event, [{ label: 'First', run() {} }], () => closed.push('first'))
  assert.equal(openedFirst, true)
  assert.equal(contextMenu.current?.entries[0]?.label, 'First')

  // Replacing with an empty menu does not replace the open menu.
  assert.equal(contextMenu.open(event, []), false)
  assert.equal(contextMenu.current?.entries[0]?.label, 'First')
  assert.deepEqual(closed, [])

  // Replacing with a valid menu calls the previous menu's onclose callback first.
  const openedSecond = contextMenu.open(event, [{ label: 'Second', run() {} }], () => closed.push('second'))
  assert.equal(openedSecond, true)
  assert.deepEqual(closed, ['first'])
  assert.equal(contextMenu.current?.entries[0]?.label, 'Second')

  contextMenu.close(false)
  assert.deepEqual(closed, ['first', 'second'])
  assert.equal(contextMenu.current, null)
})

test('pushOverlay / popOverlay ref-counts overlays and hides/restores native viewport cleanly', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '132.0.0' },
    tabs: [makeTab('t1')],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('workspace')
  bridge.calls.length = 0

  const rect = { x: 240, y: 80, width: 900, height: 640, dpr: 2 }
  await store.attachViewport(rect)
  assert.equal(store.viewportVisible, true)

  const visibilityCalls = () => bridge.calls.filter(call => call[0] === 'setViewportVisible').map(call => call[1])
  assert.deepEqual(visibilityCalls(), [true])

  const releaseA = store.pushOverlay()
  const releaseB = store.pushOverlay()
  await Promise.resolve()
  assert.equal(store.overlayCount, 2)
  assert.equal(store.overlaySuppressed, true)
  assert.equal(store.viewportVisible, false)
  assert.deepEqual(visibilityCalls(), [true, false])

  releaseA()
  releaseA()
  assert.equal(store.overlayCount, 1)
  assert.equal(store.viewportVisible, false)
  assert.deepEqual(visibilityCalls(), [true, false])

  releaseB()
  for (let i = 0; i < 6; i++) await Promise.resolve()
  assert.equal(store.overlayCount, 0)
  assert.equal(store.overlaySuppressed, false)
  assert.equal(store.viewportVisible, true)
  assert.deepEqual(visibilityCalls(), [true, false, true])

  const syncCalls = bridge.calls.filter(call => call[0] === 'syncBounds')
  assert.equal(syncCalls.length, 1, 'only mount sends bounds for a stationary viewport')
})

test('teardownForPluginDisable unsubscribes events, hides viewport, and preserves overlayCount', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '132.0.0' },
    tabs: [makeTab('t1')],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  store.start()
  await store.hydrate()
  store.openSidePane()
  store.openFind()
  const detach = store.attachViewport({ x: 0, y: 0, width: 420, height: 700, dpr: 2 })
  const releaseOverlay = store.pushOverlay()

  assert.equal(bridge.listeners.status.size, 1)
  assert.equal(store.sidePaneOpen, true)
  assert.equal(store.findOpen, true)
  assert.equal(store.overlayCount, 1)

  await store.teardownForPluginDisable()

  assert.equal(bridge.listeners.status.size, 0)
  assert.equal(bridge.listeners.tabs.size, 0)
  assert.equal(bridge.listeners.annotation.size, 0)
  assert.equal(store.sidePaneOpen, false)
  assert.equal(store.surfaceMode, 'hidden')
  assert.equal(store.viewportMounted, false)
  assert.equal(store.overlayCount, 1, 'teardown preserves overlay ref-count owned by mounted overlays')
  assert.equal(store.findOpen, false)
  assert.equal(bridge.calls.filter(c => c[0] === 'setViewportVisible').at(-1)?.[1], false)

  detach()
  releaseOverlay()
  assert.equal(store.overlayCount, 0)
})

test('keyboard shortcut helper handles browser chords, Escape cancels pin mode, and guards IME 229', () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '132.0.0' },
    tabs: [makeTab('t1')],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  store.tabs = [makeTab('t1')]
  store.activeTabId = 't1'

  let focused = false
  let prevented = false
  const handled = store.handleKeydown(
    { key: 'l', metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, isComposing: false, defaultPrevented: false, keyCode: 76, preventDefault() { prevented = true } },
    { focusAddressBar() { focused = true } },
  )
  assert.equal(handled, true)
  assert.equal(focused, true)
  assert.equal(prevented, true)

  store.pinModeActive = true
  const escCancelledPin = store.handleKeydown(
    { key: 'Escape', metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, isComposing: false, defaultPrevented: false, keyCode: 27, preventDefault() {} },
  )
  assert.equal(escCancelledPin, true)
  assert.equal(store.pinModeActive, false)

  const imeIgnored = store.handleKeydown(
    { key: 'f', metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, isComposing: true, defaultPrevented: false, keyCode: 70, preventDefault() {} },
  )
  assert.equal(imeIgnored, false)
  assert.equal(store.findOpen, false)

  const webkitImeIgnored = store.handleKeydown(
    { key: 'f', metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, isComposing: false, defaultPrevented: false, keyCode: 229, preventDefault() {} },
  )
  assert.equal(webkitImeIgnored, false)
  assert.equal(store.findOpen, false)
})

test('Browser UI components SSR-render cleanly with File-over-App empty state, Trail, Annotations, Ad Blocker, and zero profiles/incognito', async () => {
  const notInstalled = new BrowserStore(createFakeBridge())
  const setupHtml = render(BrowserSetup, { props: { store: notInstalled } }).body
  assert.ok(setupHtml.includes('Download Browser Engine'))
  assert.ok(setupHtml.includes('SHA-256'))
  assert.ok(!/[▸▼▶▾]/.test(setupHtml))

  const emptyBridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
  })
  const emptyStore = new BrowserStore(emptyBridge)
  await emptyStore.hydrate()
  const emptyHtml = render(BrowserWorkspace, { props: { store: emptyStore } }).body
  assert.ok(emptyHtml.includes('New browser'))
  assert.ok(emptyHtml.includes('data-browser-empty'))

  const sampleFile = makeBrowserFile('doc-1', {
    title: 'Dhivehi Research',
    nodes: [
      { id: 'n1', parentId: '', title: 'ދިވެހި ޞަފްޙާ', url: 'https://edzet.com', active: true },
      { id: 'n2', parentId: 'n1', title: 'Sub Article', url: 'https://edzet.com/article', active: false },
    ],
    annotations: [
      { id: 'c1', node: 'n1', selector: 'p', quote: 'ދިވެހި ޖުމްލަ', color: 'amber', body: 'މުހިންމު ނޯޓު' },
      { id: 'c2', node: 'n1', selector: 'h2', quote: 'Changed heading', unanchored: true, color: 'rose', body: 'Needs repin' },
    ],
  })

  const installedBridge = createFakeBridge({
    status: {
      state: 'installed',
      installed: true,
      version: '156.0.0',
      updateAvailable: true,
      diskUsage: { engineBytes: 300 * 1024 * 1024, profilesBytes: 18 * 1024 * 1024, totalBytes: 318 * 1024 * 1024 },
    },
    tabs: [
      makeTab('t1', {
        title: 'ދިވެހި ޞަފްޙާ',
        url: 'https://edzet.com',
        audible: true,
        blockedCount: 9,
        adBlockHost: 'edzet.com',
      }),
    ],
    activeTabId: 't1',
    files: [sampleFile],
    settings: { adBlockAllowlist: ['docs.example.com'] },
  })
  const store = new BrowserStore(installedBridge)
  await store.hydrate()
  await store.openBrowserFile('doc-1')
  store.openFind()

  const workspaceHtml = render(BrowserWorkspace, { props: { store } }).body
  const toolbar = workspaceHtml.split('class="browser-stage')[0]
  assert.match(toolbar, /aria-label="Browser sidebar"/)
  assert.match(toolbar, /aria-label="Address or search"/)
  assert.doesNotMatch(toolbar, /Browser tools|Pin a note|Ad blocker|Dock to side pane/)
  assert.match(workspaceHtml, /aria-label="Search pages"/)
  assert.match(workspaceHtml, /aria-label="Browser tools"/)
  assert.match(workspaceHtml, /Move or collapse pages/)
  assert.equal(workspaceHtml.match(/data-browser-cutout=/g)?.length, 3, 'handle and two separate page cutouts')
  assert.match(workspaceHtml, /<span[^>]*dir="auto"[^>]*>Sub Article<\/span>/, 'child title is visible without hover')
  assert.doesNotMatch(workspaceHtml, /Dock to side pane|docked-left/)
  const tools = render(BrowserSidebar, { props: { store, mode: 'tools' } }).body
  assert.match(tools, /Pin a note/)
  assert.match(tools, /Ad blocker/)
  assert.match(tools, /Dock to side pane/)
  assert.match(tools, /Zoom, appearance, and viewport/)
  assert.doesNotMatch(tools, /Search pages/)
  store.toggleTrailPanel('workspace')
  const closedHtml = render(BrowserWorkspace, { props: { store } }).body
  assert.doesNotMatch(closedHtml, /Browser tools|data-browser-trail-panel/)
  assert.match(closedHtml, /aria-label="Expand pages"/)
  store.toggleTrailPanel('workspace')
  store.toggleTrailPanel('side-pane')
  const paneToolsHtml = render(BrowserSidePane, { props: { store } }).body
  assert.match(paneToolsHtml, /Browser tools/)
  assert.doesNotMatch(paneToolsHtml, /Dock to side pane/)
  store.toggleTrailPanel('side-pane')

  assert.ok(workspaceHtml.includes('data-browser-trail-panel'), 'workspace renders floating pages by default')
  assert.ok(!workspaceHtml.includes('AI driving'), 'AI driving indicator is fully removed')
  assert.ok(!workspaceHtml.includes('Take Control'), 'Take Control button is fully removed')
  assert.ok(!workspaceHtml.includes('Hand Back'), 'Hand Back button is fully removed')
  assert.ok(workspaceHtml.includes('dir="auto"'))
  assert.ok(workspaceHtml.includes('Find in page'))
  assert.ok(!workspaceHtml.includes('Incognito'))
  assert.ok(!/[▸▼▶▾]/.test(workspaceHtml))

  const trailHtml = render(BrowserSidebar, { props: { store } }).body
  assert.ok(trailHtml.includes('Search pages'))
  assert.ok(workspaceHtml.includes('New branch'))
  assert.ok(trailHtml.includes('ދިވެހި ޞަފްޙާ'))
  assert.ok(trailHtml.includes('Sub Article'))
  assert.ok(trailHtml.includes('trail-title'))
  assert.ok(trailHtml.includes('trail-site'))
  assert.ok(trailHtml.includes('Save page as standalone browser file'))
  assert.ok(!/[▸▼▶▾]/.test(trailHtml))

  const annHtml = render(BrowserAnnotationsPopover, { props: { store } }).body
  assert.ok(annHtml.includes('Page changed — unanchored'))
  assert.ok(annHtml.includes('Re-pin'))
  assert.ok(annHtml.includes('Keep as page note'))
  assert.ok(annHtml.includes('މުހިންމު ނޯޓު'))
  assert.ok(annHtml.includes('Hide pins'))
  assert.ok(!/[▸▼▶▾]/.test(annHtml))

  const adBlockHtml = render(BrowserAdBlockBar, { props: { store } }).body
  assert.ok(adBlockHtml.includes('Pause on edzet.com'))
  assert.ok(adBlockHtml.includes('blocked'))
  assert.ok(adBlockHtml.includes('Settings'))
  assert.ok(!/[▸▼▶▾]/.test(adBlockHtml))

  const viewBarHtml = render(BrowserViewBar, { props: { store } }).body
  assert.ok(viewBarHtml.includes('Zoom'))
  assert.ok(viewBarHtml.includes('Appearance'))
  assert.ok(viewBarHtml.includes('Viewport'))
  assert.ok(viewBarHtml.includes('Responsive'))
  assert.ok(!/[▸▼▶▾]/.test(viewBarHtml))

  const sidePaneHtml = render(BrowserSidePane, { props: { store } }).body
  assert.ok(sidePaneHtml.includes('data-browser-surface="side-pane"'))
  assert.ok(sidePaneHtml.includes('role="separator"'))
  assert.ok(!sidePaneHtml.includes('data-browser-trail-panel'), 'narrow side pane keeps Trails collapsed by default')
  assert.ok(!/[▸▼▶▾]/.test(sidePaneHtml))

  const settingsHtml = render(BrowserSettings, { props: { store } }).body
  assert.ok(settingsHtml.includes('Browser Engine'))
  assert.ok(settingsHtml.includes('Session &amp; Storage'))
  assert.ok(settingsHtml.includes('Clear browsing data'))
  assert.ok(settingsHtml.includes('Ad Blocker'))
  assert.ok(settingsHtml.includes('docs.example.com'))
  assert.ok(settingsHtml.includes('Show pins on pages by default'))
  assert.ok(settingsHtml.includes('Allow AI browser access'))
  assert.ok(!settingsHtml.includes('Add Profile'))
  assert.ok(!settingsHtml.includes('Incognito'))
  assert.ok(!/[▸▼▶▾]/.test(settingsHtml))

  assert.equal(browserApiModule.DEFAULT_BROWSER_SETTINGS.aiAccessEnabled, true)
  assert.equal(browserApiModule.DEFAULT_BROWSER_SETTINGS.searchEngine, 'google')
  assert.equal(browserApiModule.DEFAULT_BROWSER_SETTINGS.defaultViewportPreset, 'responsive')
  assert.equal(browserApiModule.DEFAULT_BROWSER_SETTINGS.adBlockEnabled, true)
  assert.equal(browserApiModule.formatBrowserBytes(150 * 1024 * 1024), '150 MB')
})

test('bundled browser plugin manifest and module register tab, settings tab, and commands', async () => {
  const manifestUrl = new URL('../../internal/plugins/bundled/browser/edzet-plugin.json', import.meta.url)
  const manifest = JSON.parse(await readFile(manifestUrl, 'utf8'))
  assert.equal(manifest.apiVersion, 1)
  assert.equal(manifest.id, 'browser')
  assert.equal(manifest.icon, 'Globe')
  assert.equal(manifest.kind, 'extension')
  assert.equal(manifest.entry, 'index.js')
  assert.deepEqual(manifest.styles, ['styles.css'])
  assert.ok(manifest.permissions.includes('ui:chrome'))
  assert.ok(manifest.permissions.includes('storage'))

  const pluginModule = await import(new URL('../../internal/plugins/bundled/browser/index.js', import.meta.url))
  const registered = { workspaceTabs: [], settingsTabs: [], commands: [], disposed: 0 }
  const fakeApi = {
    ui: {
      registerWorkspaceTab(def) {
        registered.workspaceTabs.push(def)
        return { activate() {}, dispose() { registered.disposed++ } }
      },
      registerSettingsTab(def) {
        registered.settingsTabs.push(def)
        return () => { registered.disposed++ }
      },
    },
    commands: {
      registerCommand(def) {
        registered.commands.push(def)
        return () => { registered.disposed++ }
      },
    },
  }

  pluginModule.activate(fakeApi)
  assert.equal(registered.workspaceTabs.length, 1)
  assert.equal(registered.workspaceTabs[0].id, 'browser')
  assert.equal(registered.workspaceTabs[0].icon, 'Globe')
  assert.equal(registered.settingsTabs.length, 1)
  assert.equal(registered.settingsTabs[0].id, 'browser')
  assert.deepEqual(
    registered.commands.map(c => c.name),
    ['Open Browser', 'New Browser Tab', 'Toggle Browser Side Pane', 'Browser Settings'],
  )

  pluginModule.deactivate()
  assert.equal(registered.disposed, 6)
})

test('syncBounds serializes in-flight calls, coalesces intermediate drag widths, retries after error, and re-syncs on activateTab', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1', { viewportPreset: 'responsive' }), makeTab('t2', { viewportPreset: 'responsive' })],
    activeTabId: 't1',
  })

  const sentRects = []
  const pendingResolvers = []
  let failNext = false
  bridge.syncBounds = rect => {
    bridge.calls.push(['syncBounds', rect])
    sentRects.push(rect)
    if (failNext) {
      failNext = false
      return Promise.reject(new Error('transient ipc failure'))
    }
    return new Promise(resolve => {
      pendingResolvers.push(resolve)
    })
  }

  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('side-pane')
  const detach = store.attachViewport()
  await Promise.resolve()
  sentRects.length = 0
  pendingResolvers.length = 0

  const p1 = store.syncBounds({ x: 400, y: 80, width: 390, height: 912, dpr: 2 })
  const p2 = store.syncBounds({ x: 350, y: 80, width: 450, height: 912, dpr: 2 })
  const p3 = store.syncBounds({ x: 300, y: 80, width: 520, height: 912, dpr: 2 })
  const p4 = store.syncBounds({ x: 250, y: 80, width: 602, height: 912, dpr: 2 })

  assert.equal(sentRects.length, 1)
  assert.equal(sentRects[0].width, 390)

  pendingResolvers.shift()()
  await Promise.resolve()
  await Promise.resolve()
  assert.equal(sentRects.length, 2)
  assert.equal(sentRects[1].width, 602)

  pendingResolvers.shift()()
  await Promise.all([p1, p2, p3, p4])
  assert.deepEqual(sentRects.map(r => r.width), [390, 602])
  assert.equal(store.lastBounds?.width, 602)

  failNext = true
  await store.syncBounds({ x: 200, y: 80, width: 700, height: 912, dpr: 2 })
  const retryPromise = store.syncBounds({ x: 200, y: 80, width: 700, height: 912, dpr: 2 })
  assert.equal(sentRects.at(-1)?.width, 700)
  assert.equal(pendingResolvers.length, 1)
  pendingResolvers.shift()()
  await retryPromise

  const moved = { ...store.lastBounds, chrome: [[42, 70, 72, 310, 20], [114, 70, 220, 80, 14]] }
  const moving = store.syncBounds(moved)
  assert.deepEqual(sentRects.at(-1).chrome, moved.chrome)
  pendingResolvers.shift()()
  await moving
  await store.syncBounds(structuredClone(moved))
  assert.equal(pendingResolvers.length, 0)
  const countBeforeSwitch = sentRects.length
  const activatePromise = store.activateTab('t2')
  for (let i = 0; i < 6; i++) await Promise.resolve()
  assert.equal(sentRects.length, countBeforeSwitch + 1)
  assert.equal(sentRects.at(-1)?.width, 700)
  assert.deepEqual(sentRects.at(-1).chrome, moved.chrome)
  pendingResolvers.shift()()
  await activatePromise

  detach()
})

test('BrowserViewport SSR renders centered device frame for emulated presets and fills cleanly for responsive', async () => {
  const responsiveBridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1', { viewportPreset: 'responsive' })],
    activeTabId: 't1',
  })
  const responsiveStore = new BrowserStore(responsiveBridge)
  await responsiveStore.hydrate()
  await responsiveStore.ensureFile()
  const responsiveHtml = render(BrowserSidePane, { props: { store: responsiveStore } }).body
  assert.ok(responsiveHtml.includes('data-viewport-preset="responsive"'))
  assert.ok(!responsiveHtml.includes('emulation-bar'))

  const mobileBridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1', { viewportPreset: 'mobile' })],
    activeTabId: 't1',
  })
  const mobileStore = new BrowserStore(mobileBridge)
  await mobileStore.hydrate()
  mobileStore.activeFile = makeBrowserFile('mobile', { meta: { viewport: 'mobile' } })
  const mobileHtml = render(BrowserSidePane, { props: { store: mobileStore } }).body
  assert.ok(mobileHtml.includes('data-viewport-preset="mobile"'))
  assert.ok(mobileHtml.includes('emulation-bar'))
  assert.ok(mobileHtml.includes('390 × 844'))
  assert.ok(mobileHtml.includes('Responsive'))
  assert.ok(!/[▸▼▶▾]/.test(mobileHtml))
})

test('Trail favicons stay strictly isolated across cross-origin navigations, node switches, saves, and node ID reuse', async () => {
  const sites = [
    { url: 'https://google.com/search?q=soil', title: 'soil - Google Search', fav: 'https://google.com/favicon.ico' },
    { url: 'https://en.wikipedia.org/wiki/Soil', title: 'Soil - Wikipedia', fav: 'https://en.wikipedia.org/static/favicon/wikipedia.ico' },
    { url: 'https://www.fao.org/soils-portal', title: 'FAO Soils Portal', fav: 'https://www.fao.org/favicon.ico' },
    { url: 'https://github.com/edzet/edzet', title: 'edzet/edzet - GitHub', fav: 'https://github.githubassets.com/favicons/favicon.svg' },
    { url: 'https://www.reddit.com/r/farming', title: 'r/farming - Reddit', fav: 'https://www.redditstatic.com/desktop2x/img/favicon/favicon-32x32.png' },
    { url: 'https://developer.mozilla.org/en-US/', title: 'MDN Web Docs', fav: 'https://developer.mozilla.org/favicon-48x48.png' },
  ]

  const initialFile = makeBrowserFile('doc-fav-isolation', {
    title: 'Soil Research',
    meta: { activeNode: 'n1', zoom: 1, appearance: 'system', viewport: 'responsive' },
    nodes: [{ id: 'n1', parentId: '', title: sites[0].title, url: sites[0].url, active: true }],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1', { url: sites[0].url, title: sites[0].title, faviconUrl: sites[0].fav, active: true })],
    activeTabId: 't1',
    files: [initialFile],
  })
  // Simulate real Go SaveBrowserFile stripping ephemeral faviconUrl from serialized Markdown nodes.
  const baseSave = bridge.saveBrowserFile.bind(bridge)
  bridge.saveBrowserFile = async (docId, payload) => {
    const saved = await baseSave(docId, payload)
    return {
      ...saved,
      nodes: saved.nodes.map(({ faviconUrl: _omit, ...rest }) => rest),
    }
  }

  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()
  await store.openBrowserFile('doc-fav-isolation')

  // Site A gets Google favicon.
  bridge.emitTabUpdate(makeTab('t1', { url: sites[0].url, title: sites[0].title, faviconUrl: sites[0].fav, active: true }))
  const nodeA = store.activeFile.nodes.find(n => n.id === 'n1')
  assert.equal(store.trailNodeFavicon(nodeA), sites[0].fav)

  // Navigate tab t1 from Site A (Google) to Site B (Wikipedia) WITH stale Google favicon still attached!
  bridge.emitTabUpdate(makeTab('t1', {
    url: sites[1].url,
    title: sites[1].title,
    faviconUrl: sites[0].fav, // stale favicon from Site A!
    active: true,
    loading: true,
  }))
  const nodeB = store.activeFile.nodes.find(n => n.url === sites[1].url)
  assert.ok(nodeB, 'Site B node created')
  assert.equal(store.trailNodeFavicon(nodeB), '', 'stale Site A favicon must NEVER be stamped onto Site B')
  assert.equal(store.trailNodeFavicon(store.activeFile.nodes.find(n => n.id === nodeA.id)), sites[0].fav, 'Site A keeps its favicon')

  // Subsequent load-finished event still carrying stale Site A favicon must STILL not poison Site B.
  bridge.emitTabUpdate(makeTab('t1', {
    url: sites[1].url,
    title: sites[1].title,
    faviconUrl: sites[0].fav,
    active: true,
    loading: false,
  }))
  assert.equal(store.trailNodeFavicon(store.activeFile.nodes.find(n => n.id === nodeB.id)), '')

  // Now Site B emits its own real Wikipedia favicon.
  bridge.emitTabUpdate(makeTab('t1', {
    url: sites[1].url,
    title: sites[1].title,
    faviconUrl: sites[1].fav,
    active: true,
    loading: false,
  }))
  assert.equal(store.trailNodeFavicon(store.activeFile.nodes.find(n => n.id === nodeB.id)), sites[1].fav)
  assert.equal(store.trailNodeFavicon(store.activeFile.nodes.find(n => n.id === nodeA.id)), sites[0].fav)

  // Switch back to Site A: even if navigate returns stale favicon or late Site B event arrives mid-switch,
  // Site A MUST keep Google's favicon (never clobbered by Site B).
  const origNavigate = bridge.navigate.bind(bridge)
  bridge.navigate = async (tabId, input) => {
    // Late event from outgoing Site B right before navigate commits!
    bridge.emitTabUpdate(makeTab(tabId, {
      url: sites[1].url,
      title: 'Late Site B Title',
      faviconUrl: sites[1].fav,
      active: true,
      loading: true,
    }))
    const updated = await origNavigate(tabId, input)
    return { ...updated, faviconUrl: sites[1].fav, loading: true }
  }
  await store.switchTrailNode(nodeA.id)
  assert.equal(store.activeFile.nodes.find(n => n.id === nodeA.id)?.title, sites[0].title, 'late outgoing event never overwrites target title')
  assert.equal(store.trailNodeFavicon(store.activeFile.nodes.find(n => n.id === nodeA.id)), sites[0].fav, 'Site A favicon untouched on switch')
  assert.equal(store.trailNodeFavicon(store.activeFile.nodes.find(n => n.id === nodeB.id)), sites[1].fav, 'Site B favicon untouched on switch')
  bridge.navigate = origNavigate

  // Finish loading Site A and fan out 4 more background tabs (6 distinct sites total).
  bridge.emitTabUpdate(makeTab('t1', { url: sites[0].url, title: sites[0].title, faviconUrl: sites[0].fav, active: true, loading: false }))
  const extraTabs = sites.slice(2).map((site, idx) =>
    makeTab(`t-bg-${idx + 2}`, {
      url: site.url,
      title: site.title,
      faviconUrl: site.fav,
      active: false,
      parentTabId: 't1',
    }),
  )
  bridge.emitTabs([store.tabs[0], ...extraTabs], 't1')

  // Save to backend (which strips faviconUrl from returned nodes) and verify all 6 nodes retain their own exact favicons.
  await store.saveActiveFileNow()
  assert.equal(store.activeFile.nodes.length, 6)
  for (const site of sites) {
    const node = store.activeFile.nodes.find(n => n.url === site.url)
    assert.ok(node, `node exists for ${site.url}`)
    assert.equal(store.trailNodeFavicon(node), site.fav, `exact favicon preserved across save for ${site.url}`)
  }

  // Close the last node (n6, MDN) and open a brand-new site that reuses node ID n6:
  // it must NOT inherit MDN's old cached favicon!
  const mdnNode = store.activeFile.nodes.find(n => n.url === sites[5].url)
  assert.equal(mdnNode.id, 'n6')
  await store.closeTrailNode(mdnNode.id)
  const freshTab = makeTab('t-bg-fresh', {
    url: 'https://fresh-site.example.org/page',
    title: 'Fresh Site',
    faviconUrl: '',
    active: false,
    parentTabId: 't1',
  })
  bridge.emitTabs([...store.tabs.filter(t => t.id !== 't-bg-5'), freshTab], 't1')
  const reusedNode = store.activeFile.nodes.find(n => n.url === 'https://fresh-site.example.org/page')
  assert.equal(reusedNode.id, 'n6', 'reused trailing node ID n6')
  assert.equal(store.trailNodeFavicon(reusedNode), '', 'reused node ID must NEVER inherit closed node favicon')

  // Verify SSR output renders each Trail row with its own distinct favicon src.
  const html = render(BrowserSidebar, { props: { store } }).body
  for (const site of sites.slice(0, 5)) {
    assert.ok(html.includes(`src="${site.fav}"`), `SSR includes favicon for ${site.url}`)
  }
  assert.ok(!html.includes(`src="${sites[5].fav}"`), 'closed MDN favicon is absent from SSR')

  stop()
})

test('a pending preview cannot delay hiding Chromium or expose it between a menu and Delete', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1')], activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('workspace')
  const detach = store.attachViewport()
  await Promise.resolve()
  bridge.calls.length = 0
  const visibility = () => bridge.calls.filter(([name]) => name === 'setViewportVisible').map(([, show]) => show)
  const previews = []
  bridge.captureViewportPreview = () => new Promise(resolve => previews.push(resolve))
  const menu = store.pushOverlay()
  assert.deepEqual(visibility(), [false])
  await Promise.resolve()
  menu()
  const confirm = store.pushOverlay()
  previews.forEach(resolve => resolve(''))
  await new Promise(resolve => setImmediate(resolve))
  assert.deepEqual(visibility(), [false])
  confirm()
  await new Promise(resolve => setImmediate(resolve))
  assert.deepEqual(visibility(), [false, true])
  detach()
})

test('menu cleanup reading the previous Svelte snapshot does not release the new dialog', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '156.0.0' },
    tabs: [makeTab('t1')], activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('side-pane')
  const detach = store.attachViewport()
  await Promise.resolve()
  const menu = store.pushOverlay()
  await Promise.resolve()
  const previous = store.overlayCount
  const dialog = store.pushOverlay()
  // SSR has no effect batches. Model the old read snapshot that Svelte
  // exposes to the outgoing effect while writes go to the current batch.
  let current = store.overlayCount
  let cleaningUp = true
  Object.defineProperty(store, 'overlayCount', {
    get: () => cleaningUp ? previous : current,
    set: value => { current = value },
  })
  menu()
  cleaningUp = false
  await new Promise(resolve => setImmediate(resolve))
  assert.equal(store.overlayCount, 1)
  assert.equal(store.viewportVisible, false)
  const lastVisibility = () => bridge.calls.filter(([name]) => name === 'setViewportVisible').at(-1)[1]
  assert.equal(lastVisibility(), false)
  dialog()
  await new Promise(resolve => setImmediate(resolve))
  assert.equal(lastVisibility(), true)
  detach()
})

test('same-tab agent navigation preserves a loading restored page, including revisits and native history', async () => {
  const first = makeTab('shared', { url: 'https://edzet.com', title: 'Start' })
  const second = { ...first, url: 'https://edzet.com/results?q=poetry', title: 'Results' }
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true },
    files: [makeBrowserFile('research')],
    tabs: [makeTab('shared', { url: 'about:blank' })],
  })
  const navigate = bridge.navigate.bind(bridge)
  bridge.navigate = async (...args) => ({ ...await navigate(...args), loading: true })
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()
  await store.openBrowserFile('research')
  bridge.emitTabs([{ ...first, loading: true }], first.id, 'proj-1')
  bridge.emitTabUpdate({ ...second, loading: true })
  bridge.emitTabUpdate(second)
  bridge.emitTabs([second], second.id, 'proj-1')
  await store.flushActiveFileSave()
  assert.deepEqual(bridge.files.get('research').nodes.map(n => n.url), [first.url, second.url])
  const resultId = store.activeTrailNode.id
  await store.goBack()
  bridge.emitTabUpdate({ ...first, canGoForward: true })
  assert.equal(store.activeTrailNode.id, 'n1')
  await store.goForward()
  bridge.emitTabUpdate(second)
  assert.equal(store.activeTrailNode.id, resultId)
  await store.switchTrailNode('n1')
  assert.equal(store.activeTab.url, first.url)
  await store.navigate(second.url)
  assert.equal(store.activeTrailNode.id, resultId)
  assert.equal(store.flatTrailItems.length, 2)
  await store.flushActiveFileSave()
  stop()
})

test('background agent visits bind to disk and replay redirects during load without taking focus', async () => {
  const first = makeTab('tool', { url: 'https://edzet.com/one', title: 'One', projectId: 'proj-1', documentId: 'research' })
  const second = { ...first, url: 'https://edzet.com/two', title: 'Two' }
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true },
    files: [makeBrowserFile('research')],
  })
  let refreshed = 0
  const store = new BrowserStore(bridge, {
    onAgentPage() { assert.fail('background page stole focus') },
    onFilesChanged() { refreshed++ },
  })
  const stop = store.start()
  await store.hydrate()
  bridge.emitTabs([first], first.id, 'proj-1', true)
  bridge.emitTabUpdate(second)
  bridge.emitTabUpdate(second)
  assert.equal(store.trailDocument, null)
  await new Promise(resolve => setImmediate(resolve))
  assert.equal(refreshed, 1)
  assert.equal(store.activeFile.id, 'research')
  assert.match(render(BrowserSidebar, { props: { store } }).body, /Search pages/)
  await store.flushActiveFileSave()
  assert.deepEqual(bridge.files.get('research').nodes.map(n => n.url), ['https://edzet.com', first.url, second.url])
  stop()
})

test('concurrent dock navigation prepares one project file and fails closed on disk error', async () => {
  const bridge = createFakeBridge({ status: { state: 'installed', installed: true } })
  const store = new BrowserStore(bridge, { currentProject: () => 'proj-1' })
  await store.hydrate()
  store.openSidePane()
  await Promise.all([store.navigate('https://example.org'), store.openTab({ url: 'https://example.com' })])
  assert.equal(bridge.files.size, 1)
  const opens = bridge.calls.filter(([name]) => name === 'openTab')
  assert.equal(opens.length, 2)
  assert.ok(opens.every(([, opts]) => opts.documentId === store.activeFile.id && opts.projectId === 'proj-1'))
  await store.flushActiveFileSave()
  store.clearActiveFile()
  bridge.calls.length = 0
  bridge.ensureBrowserDocument = async () => { throw new Error('disk unavailable') }
  await store.navigate('https://example.org/later')
  assert.equal(store.viewportVisible, false)
  assert.match(store.error, /disk unavailable/)
  assert.ok(!bridge.calls.some(([name]) => name === 'openTab' || name === 'navigate'))
})

test('Windows WebView2 can be rechecked without a CEF download or uninstall', async () => {
  const bridge = createFakeBridge()
  bridge.getStatus = async () => ({ systemManaged: true, installed: true, version: '152.0.1.2', state: 'installed' })
  const store = new BrowserStore(bridge)
  store.status = { ...store.status, systemManaged: true, error: 'Repair Microsoft Edge WebView2 Runtime.' }
  for (const Component of [BrowserSetup, BrowserSettings]) {
    const html = render(Component, { props: { store } }).body
    assert.match(html, /WebView2/)
    assert.match(html, /Check again/)
    assert.doesNotMatch(html, /Download Engine|Retry Download|Download Browser Engine|SHA-256|Uninstall Engine/)
  }
  await store.refreshStatus()
  assert.equal(store.installed, true)
  const html = render(BrowserSettings, { props: { store } }).body
  assert.match(html, /152\.0\.1\.2/)
  assert.doesNotMatch(html, /Verify Integrity|Uninstall Engine|Update Engine|SHA-256/)
})

test('a project switch during file preparation cancels navigation and rejects stale agent events', async () => {
  const bridge = createFakeBridge({ status: { state: 'installed', installed: true } })
  let project = 'proj-1'
  const store = new BrowserStore(bridge, {
    currentProject: () => project,
    onAgentPage() { assert.fail('revealed an unrelated project') },
  })
  const stop = store.start()
  await store.hydrate()
  const opening = store.openTab({ url: 'https://example.org' })
  project = 'proj-2'
  await opening
  bridge.emitTabs([makeTab('old')], 'old', 'proj-1')
  assert.equal(store.activeFile, null)
  assert.equal(store.viewportVisible, false)
  assert.ok(!bridge.calls.some(([name]) => name === 'openTab'))
  stop()
})

test('research follows each same-file open despite delayed Google events and hydration', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true },
    files: [makeBrowserFile('research', { nodes: [], meta: { activeNode: '' } })],
  })
  let reveals = 0
  const store = new BrowserStore(bridge, {
    currentProject: () => 'proj-1',
    onAgentPage() { reveals++; return true },
  })
  const stop = store.start()
  await store.hydrate()
  const tabs = ['www.google.com', 'www.britannica.com', 'orias.berkeley.edu'].map((host, i) =>
    makeTab(host, { url: 'https://' + host, title: host, documentId: 'research', projectId: 'proj-1', active: true }))
  const snapshot = i => ({
    tabs: tabs.slice(0, i + 1).map((tab, j) => ({ ...tab, active: j === i, parentTabId: tabs[j - 1]?.id })),
    activeTabId: tabs[i].id, agentDocumentId: 'research', agentProjectId: 'proj-1', revision: i + 1,
  })
  const emit = i => { for (const fn of bridge.listeners.tabs) fn(snapshot(i)) }
  emit(0)
  await new Promise(resolve => setImmediate(resolve))
  assert.equal(store.activeTrailNode.url, tabs[0].url)
  let release
  bridge.listTabs = () => new Promise(resolve => { release = resolve })
  const pending = store.refreshTabs()
  for (const i of [1, 2]) {
    emit(i)
    bridge.emitTabUpdate({ ...tabs[0], title: 'Google Search' })
    emit(0)
    assert.equal(store.activeTab.id, tabs[i].id)
    assert.equal(store.activeTrailNode.url, tabs[i].url)
  }
  release(snapshot(0))
  await pending
  assert.equal(reveals, 3)
  assert.equal(store.activeTab.id, tabs[2].id)
  await store.flushActiveFileSave()
  const saved = bridge.files.get('research')
  assert.equal(saved.nodes.find(n => n.id === saved.meta.activeNode).url, tabs[2].url)
  assert.deepEqual(saved.nodes.map(n => n.url), tabs.map(t => t.url))
  stop()
})

test('parallel research switches files, preserves native bindings and saves redirects without stealing focus', async () => {
  const files = ['a', 'b', 'c'].map(id => makeBrowserFile(id, { nodes: [], meta: { activeNode: '' } }))
  const bridge = createFakeBridge({ status: { state: 'installed', installed: true }, files })
  const reveals = []
  const store = new BrowserStore(bridge, { currentProject: () => 'proj-1', onAgentPage() { reveals.push('show'); return true } })
  const stop = store.start()
  await store.hydrate()
  const tabs = []
  const page = (id, documentId) => makeTab(id, { documentId, projectId: 'proj-1', url: 'https://example.org/' + id, title: id })
  const show = (tab, background = false) => {
    if (!tabs.includes(tab)) tabs.push(tab)
    for (const fn of bridge.listeners.tabs) fn({
      tabs: [...tabs], activeTabId: background ? store.activeTabId : tab.id, agentProjectId: 'proj-1',
      agentDocumentId: tab.documentId, agentBackground: background,
    })
  }
  const a1 = page('one', 'a'), a2 = page('two', 'a'), b = page('three', 'b')
  show(a1)
  show(a2)
  show(b)
  await new Promise(resolve => setImmediate(resolve))
  assert.equal(store.activeTab.id, b.id)
  a2.url = 'https://example.org/redirect'
  bridge.emitTabUpdate({ ...a2 })
  show(page('four', 'c'), true)
  await store.flushActiveFileSave()
  assert.equal(store.activeFile.id, 'b')
  assert.equal(bridge.files.get('c').nodes[0].url, tabs[3].url)
  show(a1)
  show(b)
  show(a2)
  await new Promise(resolve => setImmediate(resolve))
  await store.flushActiveFileSave()
  assert.equal(store.activeTab.id, a2.id)
  assert.equal(store.activeTrailNode.url, a2.url)
  assert.equal(reveals.length, 6)
  assert.deepEqual(bridge.files.get('a').nodes.map(n => n.url), [a1.url, 'https://example.org/two', a2.url])
  assert.deepEqual(bridge.files.get('b').nodes.map(n => n.url), [b.url])
  assert.ok(!bridge.calls.some(([name]) => name === 'navigate' || name === 'openTab'))
  await store.openBrowserFile('b')
  assert.equal(store.activeTab.id, b.id)
  assert.equal(store.activeTrailNode.url, b.url)
  stop()
})

test('a failed Trail save stays on its own file until a successful retry', async () => {
  const file = makeBrowserFile('study')
  const bridge = createFakeBridge({ files: [file] })
  const store = new BrowserStore(bridge)
  store.activeFile = file
  const save = bridge.saveBrowserFile.bind(bridge)
  bridge.saveBrowserFile = async () => { throw new Error('Disk full') }
  await store.saveActiveFileNow()
  assert.ok(store.fileErrors.study)
  assert.equal(store.fileErrors.other, undefined)
  assert.equal(store.fileSaving, false)
  bridge.saveBrowserFile = save
  await store.saveActiveFileNow()
  assert.equal(store.fileErrors.study, undefined)
})

test('reselecting the live page and resizing keep one viewport with no reload or visibility writes', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true },
    tabs: [makeTab('t1')], activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('workspace')
  const rect = { x: 250, y: 50, width: 900, height: 600, dpr: 2, chrome: [[8, 20, 200, 42, 13]] }
  const detach = store.attachViewport(rect)
  await new Promise(resolve => setImmediate(resolve))
  bridge.calls.length = 0
  const node = store.activeTrailNode
  assert.ok(node)
  for (let i = 0; i < 20; i++) {
    await store.switchTrailNode(node.id)
    store.requestBoundsSync()
    await store.syncBounds(structuredClone(rect))
  }
  const writes = () => bridge.calls.filter(([name]) =>
    ['syncBounds', 'setViewportVisible', 'activateTab', 'openTab', 'closeTab', 'reload', 'navigate'].includes(name))
  assert.deepEqual(writes(), [])
  for (let i = 1; i <= 20; i++) {
    const next = { ...rect, width: rect.width + i }
    await Promise.all([store.syncBounds(next), store.syncBounds(rect), store.syncBounds(next)])
  }
  assert.deepEqual(writes().map(([name, bounds]) => [name, bounds.width]),
    Array.from({ length: 20 }, (_, i) => ['syncBounds', 901 + i]))
  assert.equal(store.activeTabId, 't1')
  assert.equal(store.viewportVisible, true)
  detach()
})

test('an overlay never displays a preview from a different tab or a previous URL', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true },
    tabs: [makeTab('t1'), makeTab('t2')], activeTabId: 't1',
  })
  bridge.captureViewportPreview = async () => 'data:image/jpeg;base64,preview'
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('workspace')
  const detach = store.attachViewport()
  const release = store.pushOverlay()
  await new Promise(resolve => setImmediate(resolve))
  assert.ok(store.viewportBackdropUrl)
  await store.activateTab('t2')
  assert.equal(store.viewportBackdropUrl, '')
  await store.activateTab('t1')
  await store.navigate('https://example.org/changed')
  assert.equal(store.viewportBackdropUrl, '')
  release()
  detach()
})

function makeMacEngines(chromiumInstalled = true, defaultEngine = 'chromium') {
  return {
    platform: 'darwin/arm64',
    defaultEngine,
    agentSwitchPolicy: 'automatic',
    engines: [
      {
        id: 'chromium',
        displayName: 'Chromium',
        installed: chromiumInstalled,
        ready: chromiumInstalled,
        systemManaged: false,
        isDefault: defaultEngine === 'chromium',
        version: chromiumInstalled ? '134.0.0' : '',
        state: chromiumInstalled ? 'ready' : 'not_installed',
        capabilities: {
          snapshots: 'full', actions: 'full', frameAccess: 'all_frames', annotations: 'full',
          filtering: 'network_and_cosmetic', blockedCount: true, downloads: 'full', screenshots: 'full',
          findInPage: 'full', devtools: 'full', mediaCodecs: 'open_codecs', viewportEmulation: 'full',
        },
      },
      {
        id: 'webkit',
        displayName: 'WebKit',
        installed: true,
        ready: true,
        systemManaged: true,
        isDefault: defaultEngine === 'webkit',
        version: 'macOS',
        state: 'ready',
        capabilities: {
          snapshots: 'dom_js', actions: 'dom_js', frameAccess: 'same_origin', annotations: 'full',
          filtering: 'content_rules_and_cosmetic', blockedCount: false, downloads: 'full', screenshots: 'viewport',
          findInPage: 'basic', devtools: 'diagnostics_only', mediaCodecs: 'system_codecs', viewportEmulation: 'bounds_and_ua',
        },
      },
    ],
    sitePreferences: {},
  }
}

test('macOS WebKit is usable without Chromium installed via useWebKitNow and BrowserSetup shows both options', async () => {
  const bridge = createFakeBridge({
    status: { state: 'not_installed', installed: false },
    settings: { defaultEngine: 'chromium', agentEngineSwitchPolicy: 'automatic', siteEnginePreferences: {} },
    enginesStatus: makeMacEngines(false, 'chromium'),
    files: [makeBrowserFile('b1', { nodes: [{ id: 'n1', parentId: '', title: 'Home', url: 'https://edzet.com', active: true }] })],
  })
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()

  assert.equal(store.engines.length, 2)
  assert.equal(store.chromiumInstalled, false)
  assert.equal(store.webkitAvailable, true)
  assert.equal(store.hasAnyReadyEngine, true)
  // Default engine is Chromium (not installed) and no tabs open -> setup screen offers both choices.
  assert.equal(store.installed, false)
  const setupHtml = render(BrowserSetup, { props: { store } }).body
  assert.match(setupHtml, /Download Chromium/)
  assert.match(setupHtml, /Use WebKit now/)

  // Clicking "Use WebKit now" switches defaultEngine to webkit and opens browsing immediately.
  await store.useWebKitNow()
  assert.equal(store.defaultEngine, 'webkit')
  assert.equal(store.installed, true)
  assert.equal(store.chromiumInstalled, false)
  assert.equal(store.activeTab?.engine, 'webkit')
  assert.ok(bridge.calls.some(([name, arg]) => name === 'updateSettings' && arg?.defaultEngine === 'webkit'))
  assert.ok(bridge.calls.some(([name]) => name === 'openTab'))
  stop()
})

test('switchTabEngine preserves tab ID and Trail node without duplicate branching, re-syncs annotations, and handles errors', async () => {
  const file = makeBrowserFile('video-research', {
    nodes: [{ id: 'n1', parentId: '', title: 'Vimeo Clip', url: 'https://vimeo.com/123', active: true }],
    annotations: [{ id: 'a1', node: 'n1', color: 'amber', body: 'Check codec note', pageLevel: true }],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '134.0.0' },
    settings: { defaultEngine: 'chromium', agentEngineSwitchPolicy: 'automatic', siteEnginePreferences: {} },
    enginesStatus: makeMacEngines(true, 'chromium'),
    files: [file],
    tabs: [makeTab('tab-1', { projectId: 'proj-1', documentId: 'video-research', url: 'https://vimeo.com/123', title: 'Vimeo Clip', engine: 'chromium', active: true })],
    activeTabId: 'tab-1',
    switchRedirectUrl: 'https://vimeo.com/123/watch',
  })
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()
  await store.openBrowserFile('video-research')

  assert.equal(store.activeFile.nodes.length, 1)
  assert.equal(store.activeTab.id, 'tab-1')
  assert.equal(store.activeTab.engine, 'chromium')
  bridge.calls.length = 0

  const res = await store.switchTabEngine('tab-1', 'webkit', { remember: true })
  assert.equal(res?.switched, true)
  assert.equal(store.activeTab.id, 'tab-1')
  assert.equal(store.activeTab.engine, 'webkit')
  // Even with a redirect during switch, Trail updates in place and NEVER forks a duplicate branch.
  assert.equal(store.activeFile.nodes.length, 1)
  assert.equal(store.activeFile.nodes[0].id, 'n1')
  assert.ok(bridge.calls.some(([name, id]) => name === 'syncAnnotations' && id === 'tab-1'))
  assert.equal(store.siteEnginePreferences['vimeo.com'], 'webkit')

  // Failure during switch keeps the original tab intact and populates engineSwitchError.
  bridge.switchTabEngine = async () => { throw new Error('WebKit process failed to launch') }
  const failed = await store.switchTabEngine('tab-1', 'chromium')
  assert.equal(failed, null)
  assert.equal(store.activeTab.id, 'tab-1')
  assert.equal(store.activeTab.engine, 'webkit')
  assert.match(store.engineSwitchError ?? '', /WebKit process failed/)
  stop()
})

test('dirty-form engine switch prompts confirmation and completes on confirmDirtySwitch', async () => {
  const file = makeBrowserFile('form-doc', {
    nodes: [{ id: 'n1', parentId: '', title: 'Form Page', url: 'https://forms.example.com', active: true }],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '134.0.0' },
    settings: { defaultEngine: 'chromium', agentEngineSwitchPolicy: 'automatic', siteEnginePreferences: {} },
    enginesStatus: makeMacEngines(true, 'chromium'),
    files: [file],
    tabs: [makeTab('tab-1', { projectId: 'proj-1', documentId: 'form-doc', url: 'https://forms.example.com', engine: 'chromium', active: true })],
    activeTabId: 'tab-1',
    dirtySwitch: true,
    dirtyFieldCount: 3,
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.openBrowserFile('form-doc')
  store.toggleToolbarBar('engine')

  const first = await store.switchTabEngine('tab-1', 'webkit', { remember: true })
  assert.equal(first?.needsConfirmation, true)
  assert.equal(store.activeTab.engine, 'chromium')
  assert.deepEqual(store.pendingDirtyConfirm, {
    tabId: 'tab-1',
    targetEngine: 'webkit',
    remember: true,
    reason: undefined,
    dirtyFieldCount: 3,
  })

  const barHtml = render(BrowserEngineBar, { props: { store } }).body
  assert.match(barHtml, /Unsaved form input \(3 fields\) will be lost on reload\./)
  assert.match(barHtml, /Switch anyway/)
  assert.match(barHtml, /Cancel/)

  store.cancelDirtySwitch()
  assert.equal(store.pendingDirtyConfirm, null)

  await store.switchTabEngine('tab-1', 'webkit', { remember: true })
  const confirmed = await store.confirmDirtySwitch()
  assert.equal(confirmed?.switched, true)
  assert.equal(store.activeTab.engine, 'webkit')
  assert.equal(store.pendingDirtyConfirm, null)
  assert.ok(bridge.calls.some(([name, id, eng, opts]) =>
    name === 'switchTabEngine' && id === 'tab-1' && eng === 'webkit' && opts?.force === true && opts?.remember === true))
})

test('compatibility suggestion banner, dismiss/remember, site preferences, and BrowserSettings multi-engine vs single-engine SSR', async () => {
  const suggestion = {
    host: 'media.example.com',
    issueKind: 'media_unsupported_codec',
    reason: 'H.264 video playback failed in Chromium.',
    currentEngine: 'chromium',
    suggestedEngine: 'webkit',
    occurredAt: '2026-12-18T12:00:00Z',
  }
  const file = makeBrowserFile('media-doc', {
    nodes: [{ id: 'n1', parentId: '', title: 'Stream', url: 'https://media.example.com/watch', active: true }],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '134.0.0' },
    settings: { defaultEngine: 'chromium', agentEngineSwitchPolicy: 'automatic', siteEnginePreferences: { 'vimeo.com': 'webkit' } },
    enginesStatus: { ...makeMacEngines(true, 'chromium'), sitePreferences: { 'vimeo.com': 'webkit' } },
    files: [file],
    tabs: [makeTab('tab-1', { projectId: 'proj-1', documentId: 'media-doc', url: 'https://media.example.com/watch', engine: 'chromium', compatibilitySuggestion: suggestion, active: true })],
    activeTabId: 'tab-1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.openBrowserFile('media-doc')

  const bannerHtml = render(BrowserCompatBanner, { props: { store } }).body
  assert.match(bannerHtml, /H\.264 video playback failed in Chromium\./)
  assert.match(bannerHtml, /Switch to WebKit/)
  assert.match(bannerHtml, /Keep Chromium/)
  assert.match(bannerHtml, /Remember for .*media\.example\.com/)

  // Dismiss with remember=true clears banner and calls bridge.
  await store.dismissSuggestion('tab-1', true)
  assert.equal(store.activeTab.compatibilitySuggestion, null)
  assert.ok(bridge.calls.some(([name, id, rem]) => name === 'dismissCompatibilitySuggestion' && id === 'tab-1' && rem === true))

  // Site preference CRUD.
  await store.setSiteEnginePreference('stream.example.org', 'webkit')
  assert.equal(store.siteEnginePreferences['stream.example.org'], 'webkit')
  const macSettingsHtml = render(BrowserSettings, { props: { store } }).body
  assert.match(macSettingsHtml, /Default browser engine/)
  assert.match(macSettingsHtml, /Engine Switching &amp; Site Choices/)
  assert.match(macSettingsHtml, /Agent engine switching/)
  assert.match(macSettingsHtml, /stream\.example\.org/)
  assert.match(macSettingsHtml, /Clear all/)
  assert.match(macSettingsHtml, /Built into macOS/)

  await store.setSiteEnginePreference('stream.example.org', '')
  assert.equal(store.siteEnginePreferences['stream.example.org'], undefined)
  await store.clearSiteEnginePreferences()
  assert.deepEqual(store.siteEnginePreferences, {})

  // Single-engine platform (Windows/Linux) hides multi-engine settings & toolbar engine toggle.
  const singleBridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '134.0.0' },
    enginesStatus: {
      platform: 'linux/amd64',
      defaultEngine: 'chromium',
      agentSwitchPolicy: 'automatic',
      engines: [makeMacEngines(true, 'chromium').engines[0]],
      sitePreferences: {},
    },
    tabs: [makeTab('tab-1', { active: true })],
    activeTabId: 'tab-1',
  })
  const singleStore = new BrowserStore(singleBridge)
  await singleStore.hydrate()
  const singleSettingsHtml = render(BrowserSettings, { props: { store: singleStore } }).body
  assert.doesNotMatch(singleSettingsHtml, /Default browser engine|Engine Switching|Remembered site choices/)
  const singleToolbarHtml = render(BrowserToolbar, { props: { store: singleStore, sidebarOpen: false, ontoggle: () => {} } }).body
  assert.doesNotMatch(singleToolbarHtml, /Switch browser engine/)
})

test('Ask-first browser:switch_request takes precedence over compatibility suggestion and sends response', async () => {
  const suggestion = {
    host: 'media.example.com',
    issueKind: 'media_unsupported_codec',
    reason: 'Codec missing.',
    currentEngine: 'chromium',
    suggestedEngine: 'webkit',
    occurredAt: '2026-12-18T12:00:00Z',
  }
  const file = makeBrowserFile('ask-doc', {
    nodes: [{ id: 'n1', parentId: '', title: 'Media', url: 'https://media.example.com', active: true }],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '134.0.0' },
    enginesStatus: makeMacEngines(true, 'chromium'),
    files: [file],
    tabs: [makeTab('tab-1', { projectId: 'proj-1', documentId: 'ask-doc', url: 'https://media.example.com', engine: 'chromium', compatibilitySuggestion: suggestion, active: true })],
    activeTabId: 'tab-1',
  })
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()
  await store.openBrowserFile('ask-doc')

  bridge.emitSwitchRequest({
    requestId: 'req-42',
    tabId: 'tab-1',
    host: 'media.example.com',
    currentEngine: 'chromium',
    targetEngine: 'webkit',
    reason: 'Play H.264 stream with system codecs.',
    createdAt: '2026-12-18T12:01:00Z',
  })
  assert.equal(store.pendingSwitchRequest?.requestId, 'req-42')

  const approvalHtml = render(BrowserCompatBanner, { props: { store } }).body
  assert.match(approvalHtml, /data-browser-approval-banner/)
  assert.match(approvalHtml, /AI wants to switch this tab to WebKit/)
  assert.match(approvalHtml, /Allow once/)
  assert.match(approvalHtml, /Always for site/)
  assert.match(approvalHtml, /Keep Chromium/)
  assert.doesNotMatch(approvalHtml, /data-browser-compat-banner/)

  await store.respondEngineSwitchRequest('req-42', true, true)
  assert.equal(store.pendingSwitchRequest, null)
  assert.ok(bridge.calls.some(([name, id, allow, rem]) =>
    name === 'respondEngineSwitchRequest' && id === 'req-42' && allow === true && rem === true))
  stop()
})

test('presence.follow excludes edzet_browser_engines alongside edzet_browser_status from clearing follow request', () => {
  const prevReq = presenceStore.request
  try {
    presenceStore.request = { key: 'doc-1', projectId: 'proj-1', documentId: 'doc-1', created: false }

    // edzet_browser_engines has no navigable target: must leave workspace view undisturbed.
    presenceStore.follow({
      callId: 'c-engines',
      toolName: 'edzet_browser_engines',
      arguments: '{}',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: '' },
    }, 'proj-1')
    assert.equal(presenceStore.request?.key, 'doc-1')

    // edzet_browser_status also leaves workspace view undisturbed.
    presenceStore.follow({
      callId: 'c-status',
      toolName: 'edzet_browser_status',
      arguments: '{}',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: '' },
    }, 'proj-1')
    assert.equal(presenceStore.request?.key, 'doc-1')

    // edzet_browser_switch_engine hands view ownership to browser activation events (clears document follow request).
    presenceStore.follow({
      callId: 'c-switch',
      toolName: 'edzet_browser_switch_engine',
      arguments: '{"engine":"webkit"}',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: '' },
    }, 'proj-1')
    assert.equal(presenceStore.request, null)
  } finally {
    presenceStore.request = prevReq
  }
})

test('wave 3A: switchTabEngine opens engine bar for dirty confirm and errors, including background tabs', async () => {
  const file = makeBrowserFile('wave3a-doc', {
    nodes: [
      { id: 'n1', parentId: '', title: 'Active Page', url: 'https://a.example.com', active: true },
      { id: 'n2', parentId: '', title: 'Background Form', url: 'https://b.example.com', active: false },
    ],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '134.0.0' },
    settings: { defaultEngine: 'chromium', agentEngineSwitchPolicy: 'automatic', siteEnginePreferences: {} },
    enginesStatus: makeMacEngines(true, 'chromium'),
    files: [file],
    tabs: [
      makeTab('tab-1', { projectId: 'proj-1', documentId: 'wave3a-doc', url: 'https://a.example.com', title: 'Active Page', engine: 'chromium', active: true }),
      makeTab('tab-2', { projectId: 'proj-1', documentId: 'wave3a-doc', url: 'https://b.example.com', title: 'Background Form', engine: 'chromium', active: false }),
    ],
    activeTabId: 'tab-1',
    dirtySwitch: true,
    dirtyFieldCount: 2,
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.openBrowserFile('wave3a-doc')

  // Engine bar starts closed; switching a background tab with dirty fields must open it.
  assert.equal(store.activeToolbarBar, null)
  const dirtyRes = await store.switchTabEngine('tab-2', 'webkit')
  assert.equal(dirtyRes?.needsConfirmation, true)
  assert.equal(store.activeToolbarBar, 'engine')
  const bgBarHtml = render(BrowserEngineBar, { props: { store } }).body
  assert.match(bgBarHtml, /data-browser-dirty-confirm/)
  assert.match(bgBarHtml, /Background Form/)
  assert.match(bgBarHtml, /Unsaved form input \(2 fields\) will be lost on reload\./)

  // Close engine bar, then trigger a switch error; engine bar must open again.
  store.closeToolbarBar()
  assert.equal(store.activeToolbarBar, null)
  bridge.switchTabEngine = async () => { throw new Error('Engine launch failed') }
  const errRes = await store.switchTabEngine('tab-1', 'webkit')
  assert.equal(errRes, null)
  assert.equal(store.activeToolbarBar, 'engine')
  assert.match(store.engineSwitchError ?? '', /Engine launch failed/)
  const errBarHtml = render(BrowserEngineBar, { props: { store } }).body
  assert.match(errBarHtml, /data-browser-engine-error/)
  assert.match(errBarHtml, /Engine launch failed/)
})

test('wave 3A: BrowserAnnotationsPopover places selectable quote and body outside jump button', async () => {
  const file = makeBrowserFile('ann-select-doc', {
    nodes: [{ id: 'n1', parentId: '', title: 'Notes Page', url: 'https://notes.example.com', active: true }],
    annotations: [
      { id: 'a1', node: 'n1', color: 'amber', quote: 'Quoted line to copy', body: 'Selectable body text', pageLevel: false },
    ],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '134.0.0' },
    files: [file],
    tabs: [makeTab('tab-1', { projectId: 'proj-1', documentId: 'ann-select-doc', url: 'https://notes.example.com', active: true })],
    activeTabId: 'tab-1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.openBrowserFile('ann-select-doc')

  const html = render(BrowserAnnotationsPopover, { props: { store } }).body
  assert.match(html, /Jump to pin/)
  assert.match(html, /<blockquote class="ann-quote[^>]*data-selectable[^>]*>Quoted line to copy<\/blockquote>/)
  assert.match(html, /<p class="ann-body[^>]*data-selectable[^>]*>Selectable body text<\/p>/)
  // Neither quote nor body may be nested inside a <button>.
  const buttonBlocks = html.match(/<button\b[\s\S]*?<\/button>/g) ?? []
  for (const btn of buttonBlocks) {
    assert.ok(!btn.includes('Quoted line to copy'), 'quote must not be inside <button>')
    assert.ok(!btn.includes('Selectable body text'), 'body must not be inside <button>')
  }
})

test('browser file save recovers from stale version conflict (e.g., rename/AI edit) and merges external additions', async () => {
  const initial = makeBrowserFile('study-conflict', {
    title: 'Original research',
    version: 2,
    nodes: [{ id: 'n1', parentId: '', title: 'Start', url: 'https://start.example.com', active: true }],
    annotations: [
      { id: 'a1', node: 'n1', color: 'amber', quote: 'Old note', body: 'To delete locally', pageLevel: false },
    ],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true },
    tabs: [makeTab('t1', { projectId: 'proj-1', documentId: 'study-conflict', url: 'https://start.example.com', title: 'Start', active: true })],
    activeTabId: 't1',
    files: [initial],
  })
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()
  await store.openBrowserFile('study-conflict')
  await store.flushActiveFileSave()

  // Simulate an external rename + AI annotation bumping server version from 2 -> 3
  // while the open browser file still holds version 2.
  const onDisk = bridge.files.get('study-conflict')
  bridge.files.set('study-conflict', {
    ...onDisk,
    title: 'Renamed research',
    version: onDisk.version + 1,
    annotations: [
      ...onDisk.annotations,
      { id: 'a-ai', node: 'n1', color: 'sage', quote: 'AI finding', body: 'Added by assistant', pageLevel: false },
    ],
  })

  // Make local edits: delete a1 and add a local note via annotation event, then save.
  const baseSave = bridge.saveBrowserFile.bind(bridge)
  let conflictCount = 0
  bridge.saveBrowserFile = async (docId, payload) => {
    const current = bridge.files.get(docId)
    if (current && payload.version !== current.version) {
      conflictCount++
      throw new Error(
        `browser workspace changed: expected version ${payload.version}, found ${current.version}; read it again before saving`,
        { cause: { code: 'conflict', message: `browser workspace changed: expected version ${payload.version}, found ${current.version}` } },
      )
    }
    return baseSave(docId, payload)
  }

  await store.deleteAnnotation('a1')
  bridge.emitAnnotation('t1', {
    type: 'create',
    annotation: {
      id: 'a-local',
      selector: 'p',
      exact: 'Local',
      color: 'sky',
      pageLevel: false,
      unanchored: false,
      body: 'User note',
    },
  })
  await store.flushActiveFileSave()

  assert.equal(conflictCount, 1, 'initial save hit version conflict and automatically recovered')
  assert.equal(store.fileErrors['study-conflict'], undefined, 'save error cleared after conflict recovery')
  assert.equal(store.activeFile?.title, 'Renamed research', 'external rename preserved')
  const savedIds = store.activeFile?.annotations.map(a => a.id) ?? []
  assert.ok(!savedIds.includes('a1'), 'local deletion of a1 must stay deleted')
  assert.ok(savedIds.includes('a-ai'), 'externally added AI annotation must be preserved')
  assert.ok(store.activeFile?.annotations.some(a => a.body === 'User note'), 'local annotation must be persisted')
  stop()
})

test('reconcileActiveFile and syncActiveFileMeta keep browser file version synced after external updates', async () => {
  const initial = makeBrowserFile('sync-doc', {
    title: 'Before rename',
    version: 1,
    nodes: [{ id: 'n1', parentId: '', title: 'Home', url: 'https://home.example.com', active: true }],
  })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true },
    tabs: [makeTab('t1', { projectId: 'proj-1', documentId: 'sync-doc', url: 'https://home.example.com', title: 'Home', active: true })],
    activeTabId: 't1',
    files: [initial],
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.openBrowserFile('sync-doc')
  await store.flushActiveFileSave()

  // Sidebar rename updates version directly via syncActiveFileMeta.
  store.syncActiveFileMeta({ id: 'sync-doc', title: 'After rename', version: 2 })
  assert.equal(store.activeFile?.title, 'After rename')
  assert.equal(store.activeFile?.version, 2)

  // External edit advances version on disk to 3; reconcileActiveFile adopts it cleanly.
  const onDisk = bridge.files.get('sync-doc')
  bridge.files.set('sync-doc', {
    ...onDisk,
    title: 'After rename',
    version: 3,
    annotations: [{ id: 'ext-1', node: 'n1', color: 'amber', quote: 'Q', body: 'External', pageLevel: true }],
  })
  await store.reconcileActiveFile(3, 'proj-1')
  assert.equal(store.activeFile?.version, 3)
  assert.equal(store.activeFile?.annotations.length, 1)
  assert.equal(store.activeFile?.annotations[0].id, 'ext-1')
})
