// Headless checks for BrowserStore state transitions, overlay suppression,
// plugin teardown, bundled browser plugin, and Svelte 5 Browser UI SSR output.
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
})

after(async () => {
  await server?.close()
})

function makeTab(id, over = {}) {
  return {
    id,
    profileId: 'default',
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
    viewportPreset: 'desktop',
    controller: 'human',
    agentOwned: false,
    crashed: false,
    ...over,
  }
}

function createFakeBridge(initial = {}) {
  let tabSeq = 0
  let status = {
    state: 'not_installed',
    installed: false,
    version: '',
    downloadSizeBytes: 150 * 1024 * 1024,
    diskUsage: { engineBytes: 0, profilesBytes: 12 * 1024 * 1024, totalBytes: 12 * 1024 * 1024, profileCount: 2 },
    progress: null,
    error: '',
    ...initial.status,
  }
  let tabs = [...(initial.tabs ?? [])]
  let activeTabId = initial.activeTabId ?? tabs[0]?.id ?? null
  let profiles = [
    { id: 'default', name: 'Default', kind: 'default', sizeBytes: 8 * 1024 * 1024 },
    { id: 'incognito', name: 'Incognito', kind: 'incognito', sizeBytes: 0 },
    ...(initial.profiles ?? []),
  ]
  let settings = {
    searchEngine: 'duckduckgo',
    customSearchUrl: '',
    defaultZoom: 1,
    defaultAppearance: 'system',
    defaultViewportPreset: 'desktop',
    aiAccessEnabled: false,
    defaultProfileId: 'default',
    ...initial.settings,
  }

  const calls = []
  const listeners = {
    status: new Set(),
    progress: new Set(),
    tabs: new Set(),
    tabUpdate: new Set(),
    find: new Set(),
    profiles: new Set(),
    settings: new Set(),
  }

  const bridge = {
    calls,
    listeners,
    emitStatus(next) {
      status = { ...status, ...next }
      for (const fn of listeners.status) fn(status)
    },
    emitProgress(progress) {
      for (const fn of listeners.progress) fn(progress)
    },
    emitTabs(nextTabs, nextActiveId = nextTabs[0]?.id ?? null) {
      tabs = [...nextTabs]
      activeTabId = nextActiveId
      for (const fn of listeners.tabs) fn({ tabs, activeTabId })
    },
    emitTabUpdate(tab) {
      tabs = tabs.some(t => t.id === tab.id) ? tabs.map(t => (t.id === tab.id ? tab : t)) : [...tabs, tab]
      for (const fn of listeners.tabUpdate) fn(tab)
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
      if (options.deleteProfiles) {
        profiles = [
          { id: 'default', name: 'Default', kind: 'default', sizeBytes: 0 },
          { id: 'incognito', name: 'Incognito', kind: 'incognito', sizeBytes: 0 },
        ]
        status = {
          ...status,
          state: 'not_installed',
          installed: false,
          version: '',
          diskUsage: { engineBytes: 0, profilesBytes: 0, totalBytes: 0, profileCount: 1 },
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
            profileCount: profiles.filter(p => p.kind !== 'incognito').length,
          },
        }
      }
      return status
    },
    async listTabs() { calls.push(['listTabs']); return { tabs, activeTabId } },
    async openTab(options = {}) {
      calls.push(['openTab', options])
      const id = `tab-${++tabSeq}`
      const tab = makeTab(id, {
        profileId: options.profileId || 'default',
        url: options.url || 'about:blank',
        title: options.url ? options.url : 'New Tab',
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
    async takeControl(tabId) {
      calls.push(['takeControl', tabId])
      const cur = tabs.find(t => t.id === tabId) ?? makeTab(tabId)
      const next = { ...cur, controller: 'human', agentOwned: true }
      tabs = tabs.map(t => (t.id === tabId ? next : t))
      return next
    },
    async handBack(tabId) {
      calls.push(['handBack', tabId])
      const cur = tabs.find(t => t.id === tabId) ?? makeTab(tabId)
      const next = { ...cur, controller: 'ai', agentOwned: true }
      tabs = tabs.map(t => (t.id === tabId ? next : t))
      return next
    },
    async listProfiles() { calls.push(['listProfiles']); return profiles },
    async createProfile(name) {
      calls.push(['createProfile', name])
      const created = { id: name.toLowerCase().replace(/\s+/g, '-'), name, kind: 'named', sizeBytes: 0 }
      profiles = [...profiles, created]
      return created
    },
    async deleteProfile(profileId) {
      calls.push(['deleteProfile', profileId])
      profiles = profiles.filter(p => p.id !== profileId)
    },
    async clearProfileData(profileId) {
      calls.push(['clearProfileData', profileId])
      profiles = profiles.map(p => (p.id === profileId ? { ...p, sizeBytes: 0 } : p))
    },
    async getSettings() { calls.push(['getSettings']); return settings },
    async updateSettings(patch) {
      calls.push(['updateSettings', patch])
      settings = { ...settings, ...patch }
      return settings
    },
    onStatusChange(fn) { listeners.status.add(fn); return () => listeners.status.delete(fn) },
    onProgress(fn) { listeners.progress.add(fn); return () => listeners.progress.delete(fn) },
    onTabsChange(fn) { listeners.tabs.add(fn); return () => listeners.tabs.delete(fn) },
    onTabUpdate(fn) { listeners.tabUpdate.add(fn); return () => listeners.tabUpdate.delete(fn) },
    onFindResult(fn) { listeners.find.add(fn); return () => listeners.find.delete(fn) },
    onProfilesChange(fn) { listeners.profiles.add(fn); return () => listeners.profiles.delete(fn) },
    onSettingsChange(fn) { listeners.settings.add(fn); return () => listeners.settings.delete(fn) },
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

  // Cancel path on a fresh store and applyProgress clearing on not_installed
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

test('uninstall clears engine state and tabs while preserving profiles unless deleteProfiles is true', async () => {
  const bridge = createFakeBridge({
    status: {
      state: 'installed',
      installed: true,
      version: '132.0.0',
      diskUsage: { engineBytes: 300 * 1024 * 1024, profilesBytes: 24 * 1024 * 1024, totalBytes: 324 * 1024 * 1024 },
    },
    profiles: [{ id: 'research', name: 'Research', kind: 'named', sizeBytes: 16 * 1024 * 1024 }],
    tabs: [makeTab('t1')],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  assert.equal(store.installed, true)
  assert.equal(store.tabs.length, 1)
  assert.equal(store.profiles.some(p => p.id === 'research'), true)

  // Default uninstall preserves named profiles and profile bytes
  await store.uninstallEngine({ deleteProfiles: false })
  assert.equal(store.installed, false)
  assert.equal(store.tabs.length, 0)
  assert.equal(store.activeTabId, null)
  assert.equal(store.status.diskUsage.engineBytes, 0)
  assert.equal(store.status.diskUsage.profilesBytes, 24 * 1024 * 1024)
  assert.equal(store.profiles.some(p => p.id === 'research'), true)

  // Reinstall and uninstall with deleteProfiles: true
  bridge.emitStatus({ state: 'installed', installed: true, version: '132.0.0' })
  await store.uninstallEngine({ deleteProfiles: true })
  assert.equal(store.installed, false)
  assert.equal(store.status.diskUsage.profilesBytes, 0)
  assert.equal(store.profiles.some(p => p.id === 'research'), false)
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
  // Simulate backend emitting authoritative browser:tabs during closeTab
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
  // Backend promoted t1; store must preserve backend's choice and not call activateTab.
  assert.equal(store.activeTabId, 't1')
  assert.equal(bridge.calls.filter(c => c[0] === 'activateTab').length, 0)

  // Emitting an empty browser:tabs list resets find bar state automatically.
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
  store.setSurfaceMode('workspace')
  bridge.calls.length = 0

  const rectA = { x: 240, y: 80, width: 900, height: 640, dpr: 2 }
  const rectB = { x: 800, y: 40, width: 460, height: 700, dpr: 2 }
  const detachA = store.attachViewport(rectA)
  await Promise.resolve()
  assert.equal(store.viewportMounted, true)
  assert.equal(store.viewportVisible, true)

  // Incoming viewport B mounts before outgoing viewport A unmounts.
  const detachB = store.attachViewport(rectB)
  await Promise.resolve()
  assert.equal(store.viewportMounted, true)
  assert.deepEqual(store.lastBounds, rectB)

  // Outgoing viewport A unmounts (even twice): B stays attached and visible.
  detachA()
  detachA()
  await Promise.resolve()
  assert.equal(store.viewportMounted, true)
  assert.equal(store.viewportVisible, true)
  const visibilityCalls = () => bridge.calls.filter(call => call[0] === 'setViewportVisible').map(call => call[1])
  assert.deepEqual(visibilityCalls(), [true])

  // Unmounting B finally detaches and hides the native viewport.
  detachB()
  await Promise.resolve()
  assert.equal(store.viewportMounted, false)
  assert.equal(store.viewportVisible, false)
  assert.deepEqual(visibilityCalls(), [true, false])
})

test('Take Control pauses AI driving and Hand Back returns control to AI', async () => {
  const aiTab = makeTab('ai-1', { controller: 'ai', agentOwned: true, agentLabel: 'Research agent' })
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '132.0.0' },
    tabs: [aiTab],
    activeTabId: 'ai-1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()

  assert.equal(store.aiDrivingActiveTab, true)
  assert.equal(store.canHandBackActiveTab, false)

  await store.takeControl('ai-1')
  assert.equal(store.activeTab?.controller, 'human')
  assert.equal(store.aiDrivingActiveTab, false)
  assert.equal(store.canHandBackActiveTab, true)

  await store.handBack('ai-1')
  assert.equal(store.activeTab?.controller, 'ai')
  assert.equal(store.aiDrivingActiveTab, true)
  assert.equal(store.canHandBackActiveTab, false)
})

test('pushOverlay / popOverlay ref-counts overlays and hides/restores native viewport cleanly', async () => {
  const bridge = createFakeBridge({
    status: { state: 'installed', installed: true, version: '132.0.0' },
    tabs: [makeTab('t1')],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  await store.hydrate()
  store.setSurfaceMode('workspace')
  bridge.calls.length = 0

  const rect = { x: 240, y: 80, width: 900, height: 640, dpr: 2 }
  await store.attachViewport(rect)
  assert.equal(store.viewportVisible, true)

  const visibilityCalls = () => bridge.calls.filter(call => call[0] === 'setViewportVisible').map(call => call[1])
  assert.deepEqual(visibilityCalls(), [true])

  // Nested overlays: 0 -> 1 hides viewport; 1 -> 2 does not re-emit; 2 -> 1 stays hidden; 1 -> 0 restores & re-syncs bounds
  const releaseA = store.pushOverlay()
  const releaseB = store.pushOverlay()
  await Promise.resolve()
  assert.equal(store.overlayCount, 2)
  assert.equal(store.overlaySuppressed, true)
  assert.equal(store.viewportVisible, false)
  assert.deepEqual(visibilityCalls(), [true, false])

  releaseA()
  releaseA() // idempotent: double release must not decrement twice
  assert.equal(store.overlayCount, 1)
  assert.equal(store.viewportVisible, false)
  assert.deepEqual(visibilityCalls(), [true, false])

  releaseB()
  await Promise.resolve()
  assert.equal(store.overlayCount, 0)
  assert.equal(store.overlaySuppressed, false)
  assert.equal(store.viewportVisible, true)
  assert.deepEqual(visibilityCalls(), [true, false, true])

  const syncCalls = bridge.calls.filter(call => call[0] === 'syncBounds')
  assert.ok(syncCalls.length >= 2, 're-syncs viewport bounds when overlay closes')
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
  assert.equal(store.sidePaneOpen, false)
  assert.equal(store.surfaceMode, 'hidden')
  assert.equal(store.viewportMounted, false)
  assert.equal(store.overlayCount, 1, 'teardown preserves overlay ref-count owned by mounted overlays')
  assert.equal(store.findOpen, false)
  assert.equal(bridge.calls.filter(c => c[0] === 'setViewportVisible').at(-1)?.[1], false)

  // Stale detach is a safe no-op and closing the mounted overlay decrements back to 0 cleanly.
  detach()
  releaseOverlay()
  assert.equal(store.overlayCount, 0)
})

test('keyboard shortcut helper handles browser chords and guards IME 229, defaultPrevented, and overlaySuppressed', () => {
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

  const defaultPreventedIgnored = store.handleKeydown(
    { key: 'f', metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, isComposing: false, defaultPrevented: true, keyCode: 70, preventDefault() {} },
  )
  assert.equal(defaultPreventedIgnored, false)
  assert.equal(store.findOpen, false)

  const releaseOverlay = store.pushOverlay()
  const overlayIgnored = store.handleKeydown(
    { key: 'f', metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, isComposing: false, defaultPrevented: false, keyCode: 70, preventDefault() {} },
  )
  assert.equal(overlayIgnored, false)
  assert.equal(store.findOpen, false)
  releaseOverlay()
})

test('Browser UI components SSR-render cleanly with no chevrons and proper RTL support', async () => {
  const notInstalled = new BrowserStore(createFakeBridge())
  const setupHtml = render(BrowserSetup, { props: { store: notInstalled } }).body
  assert.ok(setupHtml.includes('Download Browser Engine'))
  assert.ok(setupHtml.includes('SHA-256'))
  assert.ok(!/[▸▼▶▾]/.test(setupHtml))

  const installedBridge = createFakeBridge({
    status: {
      state: 'installed',
      installed: true,
      version: '132.0.0',
      updateAvailable: true,
      diskUsage: { engineBytes: 300 * 1024 * 1024, profilesBytes: 18 * 1024 * 1024, totalBytes: 318 * 1024 * 1024 },
    },
    tabs: [
      makeTab('t1', { title: 'ދިވެހި ޞަފްޙާ', url: 'https://edzet.com', controller: 'ai', agentOwned: true, audible: true }),
    ],
    activeTabId: 't1',
  })
  const store = new BrowserStore(installedBridge)
  await store.hydrate()
  store.openFind()

  const workspaceHtml = render(BrowserWorkspace, { props: { store } }).body
  assert.ok(workspaceHtml.includes('AI driving'))
  assert.ok(workspaceHtml.includes('Take Control'))
  assert.ok(workspaceHtml.includes('dir="auto"'))
  assert.ok(workspaceHtml.includes('Find in page'))
  assert.ok(!/[▸▼▶▾]/.test(workspaceHtml))

  const sidePaneHtml = render(BrowserSidePane, { props: { store } }).body
  assert.ok(sidePaneHtml.includes('data-browser-surface="side-pane"'))
  assert.ok(sidePaneHtml.includes('role="separator"'))
  assert.ok(!/[▸▼▶▾]/.test(sidePaneHtml))

  const settingsHtml = render(BrowserSettings, { props: { store } }).body
  assert.ok(settingsHtml.includes('Browser Engine'))
  assert.ok(settingsHtml.includes('Verify Integrity'))
  assert.ok(settingsHtml.includes('Update Engine'))
  assert.ok(settingsHtml.includes('Uninstall Engine'))
  assert.ok(settingsHtml.includes('Allow AI browser access'))
  assert.ok(settingsHtml.includes('role="switch"'))
  assert.ok(settingsHtml.includes('chrome://'))
  assert.ok(settingsHtml.includes('devtools://'))
  assert.ok(settingsHtml.includes('wails://'))
  assert.ok(settingsHtml.includes('internal MCP loopback server'))
  assert.ok(!settingsHtml.includes('loopback/private network addresses'))
  assert.ok(!/[▸▼▶▾]/.test(settingsHtml))

  // Verify default settings match Go DefaultSettings()
  assert.equal(browserApiModule.DEFAULT_BROWSER_SETTINGS.aiAccessEnabled, true)
  assert.equal(browserApiModule.DEFAULT_BROWSER_SETTINGS.searchEngine, 'google')
  assert.equal(browserApiModule.DEFAULT_BROWSER_SETTINGS.defaultViewportPreset, 'responsive')

  // Verify formatBrowserBytes utility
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
  store.setSurfaceMode('side-pane')
  const detach = store.attachViewport()
  await Promise.resolve()
  sentRects.length = 0
  pendingResolvers.length = 0

  // Rapid drag events while first syncBounds is still in-flight.
  const p1 = store.syncBounds({ x: 400, y: 80, width: 390, height: 912, dpr: 2 })
  const p2 = store.syncBounds({ x: 350, y: 80, width: 450, height: 912, dpr: 2 })
  const p3 = store.syncBounds({ x: 300, y: 80, width: 520, height: 912, dpr: 2 })
  const p4 = store.syncBounds({ x: 250, y: 80, width: 602, height: 912, dpr: 2 })

  // Only the first request should be in-flight while intermediate rects wait/coalesce.
  assert.equal(sentRects.length, 1)
  assert.equal(sentRects[0].width, 390)

  // Resolve the first IPC call -> coalesced latest width (602) fires next; 450 & 520 were skipped.
  pendingResolvers.shift()()
  await Promise.resolve()
  await Promise.resolve()
  assert.equal(sentRects.length, 2)
  assert.equal(sentRects[1].width, 602)

  pendingResolvers.shift()()
  await Promise.all([p1, p2, p3, p4])
  assert.deepEqual(sentRects.map(r => r.width), [390, 602])
  assert.equal(store.lastBounds?.width, 602)

  // Transient error clears synced cache so retrying the exact same rect succeeds.
  failNext = true
  await store.syncBounds({ x: 200, y: 80, width: 700, height: 912, dpr: 2 })
  const retryPromise = store.syncBounds({ x: 200, y: 80, width: 700, height: 912, dpr: 2 })
  assert.equal(sentRects.at(-1)?.width, 700)
  assert.equal(pendingResolvers.length, 1)
  pendingResolvers.shift()()
  await retryPromise

  // Switching tabs re-syncs latest bounds even when viewport visibility was already true.
  const countBeforeSwitch = sentRects.length
  const activatePromise = store.activateTab('t2')
  // Wait microtasks for activateTab + syncViewportVisibility before resolving syncBounds.
  for (let i = 0; i < 6; i++) await Promise.resolve()
  assert.equal(sentRects.length, countBeforeSwitch + 1)
  assert.equal(sentRects.at(-1)?.width, 700)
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
  const mobileHtml = render(BrowserSidePane, { props: { store: mobileStore } }).body
  assert.ok(mobileHtml.includes('data-viewport-preset="mobile"'))
  assert.ok(mobileHtml.includes('emulation-bar'))
  assert.ok(mobileHtml.includes('390 × 844'))
  assert.ok(mobileHtml.includes('Responsive'))
  assert.ok(!/[▸▼▶▾]/.test(mobileHtml))
})
