// Headless unit and integration tests for Wave 2 Slice B:
// App shell host mounts, Masthead side-pane toggle, Settings & Plugins Studio
// host-mounted BrowserSettings, BROWSER_COMMAND_EVENT routing, overlay z-order
// suppression, keyboard shortcut gating, and plugin disable teardown.
// Run with: npm test --prefix frontend
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

let server
let render
let BrowserStore
let featureMod
let hostMod
let pluginsStore
let workspaceModeStore
let browserStoreSingleton
let Masthead
let Settings
let PluginSettingsHost

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-browserHost', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    define: { __EDZET_VERSION__: '"0.3.2-test"' },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  const load = path => server.ssrLoadModule(path)
  ;({ render } = await load('svelte/server'))
  ;({ BrowserStore, browserStore: browserStoreSingleton } = await load('/src/lib/stores/browser.svelte.ts'))
  featureMod = await load('/src/lib/browser/feature.svelte.ts')
  hostMod = await load('/src/lib/browser/host.ts')
  ;({ plugins: pluginsStore } = await load('/src/lib/plugins/runtime.svelte.ts'))
  ;({ workspaceMode: workspaceModeStore } = await load('/src/lib/stores/mode.svelte.ts'))
  Masthead = (await load('/src/lib/components/Masthead.svelte')).default
  Settings = (await load('/src/lib/components/SettingsView.svelte')).default
  PluginSettingsHost = (await load('/src/lib/components/PluginSettingsHost.svelte')).default
})

after(async () => {
  await server?.close()
})

function makeTab(id, over = {}) {
  return {
    id,
    profileId: 'default',
    title: `Tab ${id}`,
    url: `https://edzet.com/${id}`,
    faviconUrl: '',
    loading: false,
    canGoBack: true,
    canGoForward: false,
    zoomFactor: 1,
    muted: false,
    audible: false,
    appearance: 'system',
    viewportPreset: 'desktop',
    crashed: false,
    ...over,
  }
}

function createFakeBridge(initial = {}) {
  let tabSeq = 0
  const calls = []
  const listeners = {
    status: new Set(),
    progress: new Set(),
    tabs: new Set(),
    tabUpdate: new Set(),
    find: new Set(),
    settings: new Set(),
    annotation: new Set(),
  }
  const status = {
    state: 'installed',
    installed: true,
    version: '134.0.0',
    downloadSizeBytes: 150 * 1024 * 1024,
    diskUsage: { engineBytes: 280 * 1024 * 1024, profilesBytes: 14 * 1024 * 1024, totalBytes: 294 * 1024 * 1024 },
    progress: null,
    error: '',
    ...initial.status,
  }
  let tabs = [...(initial.tabs ?? [makeTab('t1')])]
  let activeTabId = initial.activeTabId ?? tabs[0]?.id ?? null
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
  const adBlockStatus = {
    enabled: true,
    paused: false,
    host: 'example.com',
    blockedCount: 0,
    allowlist: [],
    ruleCount: 1000,
  }

  return {
    calls,
    listeners,
    async getStatus() { calls.push(['getStatus']); return status },
    async installEngine() { calls.push(['installEngine']); return status },
    async cancelInstall() { calls.push(['cancelInstall']) },
    async verifyEngine() { calls.push(['verifyEngine']); return { ok: true, checkedFiles: 42, message: 'OK' } },
    async updateEngine() { calls.push(['updateEngine']); return status },
    async uninstallEngine(opts) { calls.push(['uninstallEngine', opts]); return { ...status, state: 'not_installed', installed: false } },
    async clearBrowsingData() { calls.push(['clearBrowsingData']) },
    async listTabs() { calls.push(['listTabs']); return { tabs, activeTabId } },
    async openTab(opts = {}) {
      calls.push(['openTab', opts])
      const tab = makeTab(`new-${++tabSeq}`, { url: opts.url ?? 'about:blank' })
      tabs = [...tabs, tab]
      if (opts.activate !== false) activeTabId = tab.id
      return tab
    },
    async closeTab(id) { calls.push(['closeTab', id]); tabs = tabs.filter(t => t.id !== id) },
    async activateTab(id) { calls.push(['activateTab', id]); activeTabId = id },
    async navigate(id, url) { calls.push(['navigate', id, url]); return makeTab(id, { url }) },
    async goBack(id) { calls.push(['goBack', id]) },
    async goForward(id) { calls.push(['goForward', id]) },
    async reload(id, hard) { calls.push(['reload', id, hard]) },
    async stop(id) { calls.push(['stop', id]) },
    async setZoom(id, z) { calls.push(['setZoom', id, z]) },
    async setMuted(id, m) { calls.push(['setMuted', id, m]) },
    async setAppearance(id, a) { calls.push(['setAppearance', id, a]) },
    async setViewport(id, v) { calls.push(['setViewport', id, v]) },
    async findInPage(id, q, o) { calls.push(['findInPage', id, q, o]); return { tabId: id, query: q, activeMatchOrdinal: 1, matches: 2, finalUpdate: true } },
    async stopFindInPage(id) { calls.push(['stopFindInPage', id]) },
    async syncBounds(rect) { calls.push(['syncBounds', rect]) },
    async setViewportVisible(visible) { calls.push(['setViewportVisible', visible]) },
    async getAdBlockStatus(id = '') { calls.push(['getAdBlockStatus', id]); return adBlockStatus },
    async setAdBlockEnabled(enabled) { calls.push(['setAdBlockEnabled', enabled]); return { ...adBlockStatus, enabled } },
    async toggleAdBlockSite(host) { calls.push(['toggleAdBlockSite', host]); return { ...adBlockStatus, paused: true, host } },
    async syncAnnotations(id, anns, visible, nodeId) { calls.push(['syncAnnotations', id, anns, visible, nodeId]) },
    async startPinMode(id, repinId = '') { calls.push(['startPinMode', id, repinId]) },
    async cancelPinMode(id) { calls.push(['cancelPinMode', id]) },
    async focusAnnotation(id, annId) { calls.push(['focusAnnotation', id, annId]) },
    async setPinsVisible(id, visible) { calls.push(['setPinsVisible', id, visible]) },
    async createBrowserFile(req) { calls.push(['createBrowserFile', req]); return { id: 'b1', projectId: 'p1', folderId: null, title: req.title || 'Browser', version: 1, updatedAt: '', meta: { activeNode: '', zoom: 1, appearance: 'system', viewport: 'responsive' }, nodes: [], annotations: [] } },
    async ensureBrowserDocument(projectId, id) {
      calls.push(['ensureBrowserDocument', projectId, id])
      return this.getBrowserFile(id || 'b1')
    },
    async getBrowserFile(docId) { calls.push(['getBrowserFile', docId]); return { id: docId, projectId: 'p1', folderId: null, title: 'Browser', version: 1, updatedAt: '', meta: { activeNode: '', zoom: 1, appearance: 'system', viewport: 'responsive' }, nodes: [], annotations: [] } },
    async saveBrowserFile(docId, payload) { calls.push(['saveBrowserFile', docId, payload]); return { id: docId, projectId: 'p1', folderId: null, title: 'Browser', version: payload.version + 1, updatedAt: '', meta: payload.meta, nodes: payload.nodes, annotations: payload.annotations } },
    async extractBrowserNode(docId, nodeId, title = '') { calls.push(['extractBrowserNode', docId, nodeId, title]); return { id: 'b2', projectId: 'p1', folderId: null, title: title || 'Extracted', version: 1, updatedAt: '', meta: { activeNode: 'n1', zoom: 1, appearance: 'system', viewport: 'responsive' }, nodes: [], annotations: [] } },
    async getSettings() { calls.push(['getSettings']); return settings },
    async updateSettings(patch) { calls.push(['updateSettings', patch]); return { ...settings, ...patch } },
    onStatusChange(fn) { listeners.status.add(fn); return () => listeners.status.delete(fn) },
    onProgress(fn) { listeners.progress.add(fn); return () => listeners.progress.delete(fn) },
    onTabsChange(fn) { listeners.tabs.add(fn); return () => listeners.tabs.delete(fn) },
    onTabUpdate(fn) { listeners.tabUpdate.add(fn); return () => listeners.tabUpdate.delete(fn) },
    onFindResult(fn) { listeners.find.add(fn); return () => listeners.find.delete(fn) },
    onSettingsChange(fn) { listeners.settings.add(fn); return () => listeners.settings.delete(fn) },
    onAnnotationEvent(fn) { listeners.annotation.add(fn); return () => listeners.annotation.delete(fn) },
  }
}

test('browserFeature.enabled syncs with plugins.list and matches both browser tab keys', () => {
  const { browserEnabledIn, browserFeature, isBrowserTabKey, BROWSER_TAB_KEY, BROWSER_TAB_MODE } = featureMod
  assert.equal(isBrowserTabKey(BROWSER_TAB_KEY), true)
  assert.equal(isBrowserTabKey(BROWSER_TAB_MODE), true)
  assert.equal(isBrowserTabKey('documents'), false)
  assert.equal(isBrowserTabKey('plugin:other:tab:browser'), false)

  assert.equal(browserEnabledIn([]), false)
  assert.equal(browserEnabledIn([{ id: 'browser', enabled: false }]), false)
  assert.equal(browserEnabledIn([{ id: 'browser', enabled: true, error: 'boom' }]), false)
  assert.equal(browserEnabledIn([{ id: 'browser', enabled: true }]), true)

  const prevList = pluginsStore.list
  try {
    pluginsStore.list = [{ id: 'browser', name: 'Browser', enabled: true, error: '' }]
    assert.equal(browserFeature.enabled, true)
    pluginsStore.list = [{ id: 'browser', name: 'Browser', enabled: false, error: '' }]
    assert.equal(browserFeature.enabled, false)
  } finally {
    pluginsStore.list = prevList
  }
})

test('handleBrowserCommand routes all bundled browser plugin commands and teardown', async () => {
  const { handleBrowserCommand } = hostMod
  const bridge = createFakeBridge()
  const store = new BrowserStore(bridge)
  store.start()
  await store.hydrate()

  let enabled = true
  let workspaceTabOpen = false
  const log = []
  const actions = {
    isEnabled: () => enabled,
    isWorkspaceTabOpen: () => workspaceTabOpen,
    openWorkspaceTab: () => { workspaceTabOpen = true; log.push('open-workspace') },
    dockToSidePane: () => { workspaceTabOpen = false; store.openSidePane(); log.push('dock-side-pane') },
    openSettings: () => { log.push('open-settings') },
    leaveStudioView: () => { log.push('leave-studio') },
  }

  assert.equal(handleBrowserCommand(store, { action: 'open-browser' }, actions), true)
  assert.deepEqual(log.slice(-1), ['open-workspace'])
  assert.equal(workspaceTabOpen, true)

  // Toggling side pane while on full Browser workspace tab docks cleanly to side pane.
  assert.equal(handleBrowserCommand(store, { action: 'toggle-side-pane' }, actions), true)
  assert.equal(workspaceTabOpen, false)
  assert.equal(store.sidePaneOpen, true)
  assert.deepEqual(log.slice(-1), ['dock-side-pane'])

  // Toggling again closes the side pane.
  assert.equal(handleBrowserCommand(store, { action: 'toggle-side-pane' }, actions), true)
  assert.equal(store.sidePaneOpen, false)

  // New Browser Tab when neither surface is open activates the workspace tab and opens a tab.
  // Deprecated `profileId` passed at runtime is gracefully ignored.
  assert.equal(
    handleBrowserCommand(store, { action: 'new-tab', url: 'https://edzet.com/docs', profileId: 'deprecated-profile' }, actions),
    true,
  )
  assert.equal(workspaceTabOpen, true)
  await new Promise(resolve => setImmediate(resolve))
  const openTabCall = bridge.calls.find(c => c[0] === 'openTab' && c[1]?.url === 'https://edzet.com/docs')
  assert.equal(openTabCall?.[1].documentId, 'b1')
  assert.notEqual(openTabCall[1]?.profileId, 'deprecated-profile', 'deprecated profileId from command detail is ignored')

  // Browser Settings command opens Settings view directly to Browser.
  assert.equal(handleBrowserCommand(store, { action: 'open-settings' }, actions), true)
  assert.deepEqual(log.slice(-1), ['open-settings'])

  // Commands are ignored when the plugin is disabled, except plugin-deactivated teardown.
  enabled = false
  assert.equal(handleBrowserCommand(store, { action: 'open-browser' }, actions), false)
  assert.equal(handleBrowserCommand(store, { action: 'plugin-deactivated' }, actions), true)
  assert.equal(bridge.listeners.status.size, 0)
  assert.equal(store.sidePaneOpen, false)
  assert.equal(store.surfaceMode, 'hidden')
})

test('overlay z-order suppression hides native Chromium on modal/popover open and restores on close', async () => {
  const { hasActiveAppOverlay } = hostMod
  const empty = {
    panel: null,
    paletteOpen: false,
    updateModalOpen: false,
    pageStylesOpen: false,
    contextMenuOpen: false,
    pluginModalOpen: false,
    chatOverlayOpen: false,
  }
  assert.equal(hasActiveAppOverlay(empty), false)
  for (const [key, value] of [
    ['panel', 'templates'],
    ['panel', 'setup'],
    ['panel', 'conflict'],
    ['panel', 'mailmerge'],
    ['paletteOpen', true],
    ['updateModalOpen', true],
    ['pageStylesOpen', true],
    ['contextMenuOpen', true],
    ['pluginModalOpen', true],
    ['chatOverlayOpen', true],
  ]) {
    assert.equal(hasActiveAppOverlay({ ...empty, [key]: value }), true, `overlay active for ${key}=${value}`)
  }

  // Verify nested ref-counted suppression with BrowserStore.
  const bridge = createFakeBridge()
  const store = new BrowserStore(bridge)
  await store.hydrate()
  await store.ensureFile()
  store.setSurfaceMode('workspace')
  await store.attachViewport({ x: 240, y: 80, width: 800, height: 600, dpr: 2 })
  assert.equal(store.viewportVisible, true)
  assert.equal(bridge.calls.filter(c => c[0] === 'setViewportVisible').at(-1)?.[1], true)

  const releaseModal = store.pushOverlay()
  const releasePopover = store.pushOverlay()
  assert.equal(store.overlayCount, 2)
  assert.equal(store.overlaySuppressed, true)
  assert.equal(store.viewportVisible, false)
  assert.equal(bridge.calls.filter(c => c[0] === 'setViewportVisible').at(-1)?.[1], false)

  // Closing one overlay keeps viewport hidden until all overlays close.
  releasePopover()
  assert.equal(store.overlayCount, 1)
  assert.equal(store.viewportVisible, false)

  // Closing the last overlay immediately restores the viewport and re-syncs bounds.
  releaseModal()
  assert.equal(store.overlayCount, 0)
  assert.equal(store.overlaySuppressed, false)
  assert.equal(store.viewportVisible, true)
  for (let i = 0; i < 6; i++) await Promise.resolve()
  assert.equal(bridge.calls.filter(c => c[0] === 'setViewportVisible').at(-1)?.[1], true)
})

test('routeBrowserShortcut guards IME composition and never intercepts Edzet core chords', async () => {
  const { isEdzetCoreShortcut, routeBrowserShortcut } = hostMod
  const bridge = createFakeBridge()
  const store = new BrowserStore(bridge)
  await store.hydrate()

  const makeKey = (key, opts = {}) => ({
    key,
    code: opts.code ?? '',
    metaKey: opts.metaKey ?? false,
    ctrlKey: opts.ctrlKey ?? false,
    altKey: opts.altKey ?? false,
    shiftKey: opts.shiftKey ?? false,
    isComposing: opts.isComposing ?? false,
    defaultPrevented: opts.defaultPrevented ?? false,
    keyCode: opts.keyCode ?? 0,
    prevented: false,
    preventDefault() { this.prevented = true },
  })

  // Core Edzet chords must NEVER be intercepted.
  for (const chord of [
    makeKey('s', { metaKey: true, code: 'KeyS' }),
    makeKey('k', { metaKey: true, code: 'KeyK' }),
    makeKey('p', { metaKey: true, code: 'KeyP' }),
    makeKey('\\', { ctrlKey: true, code: 'Backslash' }),
    makeKey('p', { metaKey: true, shiftKey: true, code: 'KeyP' }),
    makeKey('b', { metaKey: true, shiftKey: true, code: 'KeyB' }),
    makeKey('d', { metaKey: true, shiftKey: true, code: 'KeyD' }),
  ]) {
    assert.equal(isEdzetCoreShortcut(chord), true, `core chord ${chord.key} guarded`)
    assert.equal(routeBrowserShortcut(store, chord, {
      enabled: true, active: true, overlayOpen: false, studioViewOpen: false, typing: false,
    }), false)
    assert.equal(chord.prevented, false)
  }

  // IME composition events are ignored.
  const imeEvent = makeKey('f', { metaKey: true, isComposing: true })
  assert.equal(routeBrowserShortcut(store, imeEvent, {
    enabled: true, active: true, overlayOpen: false, studioViewOpen: false, typing: false,
  }), false)
  assert.equal(store.findOpen, false)

  // Browser chords work when active and no overlay is open.
  const findEvent = makeKey('f', { metaKey: true })
  assert.equal(routeBrowserShortcut(store, findEvent, {
    enabled: true, active: true, overlayOpen: false, studioViewOpen: false, typing: false,
  }), true)
  assert.equal(findEvent.prevented, true)
  assert.equal(store.findOpen, true)

  // Ignored when overlay is open or Browser is inactive.
  const reloadEvent = makeKey('r', { metaKey: true })
  assert.equal(routeBrowserShortcut(store, reloadEvent, {
    enabled: true, active: true, overlayOpen: true, studioViewOpen: false, typing: false,
  }), false)
  assert.equal(routeBrowserShortcut(store, reloadEvent, {
    enabled: true, active: false, overlayOpen: false, studioViewOpen: false, typing: false,
  }), false)

  // One-shot Pin shortcut (Cmd+Shift+M / Ctrl+Shift+M) is NOT swallowed by isEdzetCoreShortcut
  // and routes to context.startPinMode or store.startPinMode().
  const { isBrowserPinShortcut } = hostMod
  const macPin = makeKey('m', { metaKey: true, shiftKey: true, code: 'KeyM' })
  const winPin = makeKey('M', { ctrlKey: true, shiftKey: true, code: 'KeyM' })
  const thaanaPin = makeKey('މ', { metaKey: true, shiftKey: true, code: 'KeyM' })
  const plainModM = makeKey('m', { metaKey: true, code: 'KeyM' })

  assert.equal(isEdzetCoreShortcut(macPin), false, 'Cmd+Shift+M is not a core Edzet shortcut')
  assert.equal(isEdzetCoreShortcut(winPin), false, 'Ctrl+Shift+M is not a core Edzet shortcut')
  assert.equal(isBrowserPinShortcut(macPin), true)
  assert.equal(isBrowserPinShortcut(winPin), true)
  assert.equal(isBrowserPinShortcut(thaanaPin), true)
  assert.equal(isBrowserPinShortcut(plainModM), false)

  let pinCalls = 0
  assert.equal(routeBrowserShortcut(store, macPin, {
    enabled: true, active: true, overlayOpen: false, studioViewOpen: false, typing: false,
    startPinMode: () => { pinCalls += 1 },
  }), true)
  assert.equal(macPin.prevented, true)
  assert.equal(pinCalls, 1)

  assert.equal(routeBrowserShortcut(store, winPin, {
    enabled: true, active: true, overlayOpen: false, studioViewOpen: false, typing: true,
    startPinMode: () => { pinCalls += 1 },
  }), true)
  assert.equal(winPin.prevented, true)
  assert.equal(pinCalls, 2)

  // Falls back to store.startPinMode() when context.startPinMode is omitted.
  let storePinCalls = 0
  store.startPinMode = () => { storePinCalls += 1 }
  assert.equal(routeBrowserShortcut(store, thaanaPin, {
    enabled: true, active: true, overlayOpen: false, studioViewOpen: false, typing: false,
  }), true)
  assert.equal(thaanaPin.prevented, true)
  assert.equal(storePinCalls, 1)

  // Guarded when overlay is open or IME composing.
  const blockedPin = makeKey('m', { metaKey: true, shiftKey: true, code: 'KeyM' })
  assert.equal(routeBrowserShortcut(store, blockedPin, {
    enabled: true, active: true, overlayOpen: true, studioViewOpen: false, typing: false,
    startPinMode: () => { pinCalls += 1 },
  }), false)
  assert.equal(blockedPin.prevented, false)
  assert.equal(pinCalls, 2)

  // Without any startPinMode callback on context or store, does not preventDefault.
  store.startPinMode = undefined
  const unhandledPin = makeKey('m', { metaKey: true, shiftKey: true, code: 'KeyM' })
  assert.equal(routeBrowserShortcut(store, unhandledPin, {
    enabled: true, active: true, overlayOpen: false, studioViewOpen: false, typing: false,
  }), false)
  assert.equal(unhandledPin.prevented, false)
})

test('Masthead, Settings, and PluginSettingsHost SSR-render Browser host controls accurately', () => {
  const prevList = pluginsStore.list
  const prevSettingsTabs = pluginsStore.settingsTabs
  const prevMode = workspaceModeStore.current
  const prevSidePane = browserStoreSingleton.sidePaneOpen
  const unregisterTab = workspaceModeStore.registerTab({
    id: featureMod.BROWSER_TAB_MODE,
    pluginId: 'browser',
    label: 'Browser',
    title: 'Browser',
    icon: 'Globe',
    slot: true,
    openOnLoad: false,
  })

  try {
    const mastheadProps = {
      onopen: () => {},
      onreview: () => {},
      active: true,
      onmode: () => {},
      studioView: null,
      studioViewTitle: '',
      ontoggleplugins: () => {},
      chatOpen: false,
      ontogglechat: () => {},
      onexported: () => {},
    }

    // Disabled: no Browser side-pane button in Masthead, no Browser section in Settings.
    pluginsStore.list = [{ id: 'browser', name: 'Browser', enabled: false, error: '' }]
    pluginsStore.settingsTabs = []
    workspaceModeStore.set('documents')
    const mastheadDisabled = render(Masthead, { props: mastheadProps }).body
    assert.ok(!mastheadDisabled.includes('id="browser-pane-toggle"'))
    const settingsDisabled = render(Settings, { props: {} }).body
    assert.ok(!settingsDisabled.includes('tab-browser'))

    // Enabled on Docs: Masthead shows Browser side-pane button with aria-pressed & tooltip.
    pluginsStore.list = [{ id: 'browser', name: 'Browser', enabled: true, error: '' }]
    pluginsStore.settingsTabs = [{
      key: featureMod.BROWSER_SETTINGS_KEY,
      pluginId: 'browser',
      id: 'browser',
      title: 'Browser',
      icon: 'Globe',
      render: () => () => {},
    }]
    browserStoreSingleton.sidePaneOpen = true
    const mastheadEnabled = render(Masthead, { props: mastheadProps }).body
    assert.ok(mastheadEnabled.includes('id="browser-pane-toggle"'))
    assert.ok(mastheadEnabled.includes('title="Toggle Browser side pane"'))
    assert.ok(mastheadEnabled.includes('aria-pressed="true"'))

    // When full Browser workspace tab is active, Masthead hides the redundant side-pane toggle.
    workspaceModeStore.set(featureMod.BROWSER_TAB_MODE)
    const mastheadOnBrowserTab = render(Masthead, { props: { ...mastheadProps, active: false, page: 'Browser' } }).body
    assert.ok(!mastheadOnBrowserTab.includes('id="browser-pane-toggle"'))

    // Settings view exposes a single top-level Browser section tab and does NOT duplicate browser in Plugins.
    workspaceModeStore.set('documents')
    const settingsEnabled = render(Settings, { props: { section: 'browser' } }).body
    assert.match(settingsEnabled, /data-browser-settings/)
    assert.ok(settingsEnabled.includes('-tab-browser'))
    assert.ok(!settingsEnabled.includes('-tab-plugins'), 'Browser alone must not trigger a duplicate Plugins section')

    // When another plugin also has settings, Plugins section appears but omits Browser.
    pluginsStore.list = [
      { id: 'browser', name: 'Browser', enabled: true, error: '' },
      { id: 'other', name: 'Other Plugin', enabled: true, error: '', settingsSchema: [{ key: 'k', label: 'K', type: 'string' }] },
    ]
    const settingsWithOtherPlugin = render(Settings, { props: { section: 'plugins' } }).body
    assert.ok(settingsWithOtherPlugin.includes('-tab-browser'))
    assert.ok(settingsWithOtherPlugin.includes('-tab-plugins'))
    assert.match(settingsWithOtherPlugin, /Other Plugin/)
    assert.doesNotMatch(settingsWithOtherPlugin, /data-browser-settings/)
    assert.ok(!settingsWithOtherPlugin.includes('<option value="browser"'))
    pluginsStore.list = [{ id: 'browser', name: 'Browser', enabled: true, error: '' }]

    // PluginSettingsHost host-mounts BrowserSettings for BROWSER_SETTINGS_KEY.
    const hostHtml = render(PluginSettingsHost, {
      props: {
        plugin: { id: 'browser', name: 'Browser', enabled: true, revision: 1, settingsSchema: [] },
      },
    }).body
    assert.ok(hostHtml.includes(`data-host-settings="${featureMod.BROWSER_SETTINGS_KEY}"`))
    assert.ok(hostHtml.includes('Browser Engine'))
    assert.ok(hostHtml.includes('Allow AI browser access'))
    assert.ok(!/[▸▼▶▾]/.test(hostHtml))
  } finally {
    unregisterTab()
    pluginsStore.list = prevList
    pluginsStore.settingsTabs = prevSettingsTabs
    workspaceModeStore.set(prevMode)
    browserStoreSingleton.sidePaneOpen = prevSidePane
  }
})

test('App shell, Modal, Popover, and Browser UI contain zero chevrons and zero status dots', () => {
  const app = read('../src/App.svelte')
  assert.match(app, /browserStore\.setHostHooks\(/)
  assert.match(app, /browserStore\.start\(\)/)
  assert.match(app, /browserStore\.teardownForPluginDisable\(\)/)
  assert.match(app, /window\.addEventListener\(BROWSER_COMMAND_EVENT, onBrowserCommand\)/)
  assert.match(app, /browserStore\.pushOverlay\(\)/)
  assert.match(app, /routeBrowserShortcut\(browserStore, event,/)
  assert.match(app, /BrowserWorkspace\.svelte/)
  assert.match(app, /BrowserSidePane\.svelte/)

  const modal = read('../src/lib/components/Modal.svelte')
  const popover = read('../src/lib/components/Popover.svelte')
  const picker = read('../src/lib/components/ModelPicker.svelte')
  const browserSettingsSrc = read('../src/lib/browser/BrowserSettings.svelte')
  assert.match(modal, /browserStore\.pushOverlay\(\)/)
  assert.match(popover, /browserStore\.pushOverlay\(\)/)
  assert.match(picker, /browserStore\.pushOverlay\(\)/)
  assert.doesNotMatch(browserSettingsSrc, /pushOverlay\(/, 'the studio view already hides the native browser')

  const browserToolbarSrc = read('../src/lib/browser/BrowserToolbar.svelte')
  assert.doesNotMatch(browserToolbarSrc, /<Popover\b/, 'BrowserToolbar must not use floating Popovers that pause CEF')
  assert.doesNotMatch(browserToolbarSrc, /pushOverlay\(/, 'BrowserToolbar must never suppress CEF view')
  assert.doesNotMatch(browserToolbarSrc, /setToolbarPopoverOpen/, 'BrowserToolbar must not use toolbarPopoverOpen')

  const browserViewportSrc = read('../src/lib/browser/BrowserViewport.svelte')
  assert.doesNotMatch(browserViewportSrc, /Browser view paused/, 'BrowserViewport must never render a paused notice card')

  // Confirm zero disclosure chevrons and zero circular status dots across browser UI files.
  const browserFiles = [
    '../src/lib/browser/BrowserSetup.svelte',
    '../src/lib/browser/BrowserWorkspace.svelte',
    '../src/lib/browser/BrowserSidePane.svelte',
    '../src/lib/browser/BrowserSettings.svelte',
    '../src/lib/browser/BrowserToolbar.svelte',
    '../src/lib/browser/BrowserSidebar.svelte',
    '../src/lib/browser/BrowserAnnotationsPopover.svelte',
    '../src/lib/browser/BrowserAdBlockBar.svelte',
    '../src/lib/browser/BrowserViewBar.svelte',
    '../src/lib/browser/BrowserEngineBar.svelte',
    '../src/lib/browser/BrowserCompatBanner.svelte',
    '../src/lib/browser/BrowserFindBar.svelte',
    '../src/lib/browser/BrowserViewport.svelte',
  ]
  for (const file of browserFiles) {
    const src = read(file)
    assert.doesNotMatch(src, /[▸▼▶▾]/, `${file} has no disclosure chevrons`)
    assert.doesNotMatch(src, /border-radius:\s*50%/, `${file} has no circular status dots`)
  }
})

test('DOC -> WEB -> same DOC -> same WEB round-trip exits and re-enters Browser mode cleanly', async () => {
  const bridge = createFakeBridge({
    tabs: [makeTab('t1', { url: 'https://maldives-soil.example/research', title: 'Soil Research', active: true })],
    activeTabId: 't1',
  })
  const store = new BrowserStore(bridge)
  const stop = store.start()
  await store.hydrate()

  const unregister = workspaceModeStore.registerTab({
    id: featureMod.BROWSER_TAB_MODE,
    pluginId: 'browser',
    label: 'Browser',
    title: 'Browser',
    icon: 'Globe',
    slot: true,
    openOnLoad: false,
  })
  const prevMode = workspaceModeStore.current

  try {
    // Start in Docs mode.
    workspaceModeStore.set('documents')
    assert.equal(workspaceModeStore.current, 'documents')

    // Click WEB file -> enters Browser mode and shows native CEF viewport.
    workspaceModeStore.set(featureMod.BROWSER_TAB_MODE)
    store.setSurfaceMode('workspace')
    const detachFirst = store.attachViewport({ x: 240, y: 80, width: 820, height: 640, dpr: 2 })
    const openedFirst = await store.openBrowserFile('web-research')
    assert.equal(openedFirst?.id, 'web-research')
    assert.equal(workspaceModeStore.current, featureMod.BROWSER_TAB_MODE)
    assert.equal(store.viewportVisible, true)
    for (let i = 0; i < 6; i++) await Promise.resolve()
    assert.equal(bridge.calls.filter(c => c[0] === 'setViewportVisible').at(-1)?.[1], true)

    // Click back to the SAME DOC -> exits Browser mode and hides native CEF viewport.
    workspaceModeStore.set('documents')
    detachFirst()
    store.setSurfaceMode('hidden')
    assert.equal(workspaceModeStore.current, 'documents')
    assert.equal(store.viewportVisible, false)
    for (let i = 0; i < 6; i++) await Promise.resolve()
    assert.equal(bridge.calls.filter(c => c[0] === 'setViewportVisible').at(-1)?.[1], false)

    // Click back to the SAME WEB file -> re-enters Browser mode and restores live CEF viewport.
    workspaceModeStore.set(featureMod.BROWSER_TAB_MODE)
    store.setSurfaceMode('workspace')
    const detachSecond = store.attachViewport({ x: 240, y: 80, width: 820, height: 640, dpr: 2 })
    const reopened = await store.openBrowserFile('web-research')
    assert.equal(reopened?.id, 'web-research')
    assert.equal(workspaceModeStore.current, featureMod.BROWSER_TAB_MODE)
    assert.equal(store.viewportVisible, true)
    for (let i = 0; i < 6; i++) await Promise.resolve()
    assert.equal(bridge.calls.filter(c => c[0] === 'setViewportVisible').at(-1)?.[1], true)
    detachSecond()

    // Confirm DocumentTree and App wire mode reset + surface teardown for returning to the same DOC.
    const docTreeSrc = read('../src/lib/components/DocumentTree.svelte')
    assert.match(docTreeSrc, /workspaceMode\.set\(modeForKind\(targetKind\)\)/)
    const appSrc = read('../src/App.svelte')
    assert.match(appSrc, /browserStore\.surfaceMode === 'workspace'/)
  } finally {
    stop()
    unregister()
    workspaceModeStore.set(prevMode)
  }
})

test('Settings deep links select the requested core section and render its controls inline', () => {
  for (const [section, expected] of [
    ['appearance', /Search all controls[^]*Writing canvas/],
    ['editor', /Dhivehi font[^]*English font[^]*lang="dv"/],
    ['runtimes', /Refresh runtime status/],
    ['skills', /New Skill/],
    ['media', /Import media files/],
    ['phone', /Checking phone connection/],
    ['updates', /Auto-check/],
  ]) {
    const { body } = render(Settings, { props: { section, onclose() {} } })
    assert.match(body, new RegExp('-tab-' + section + '"[^>]+aria-selected="true"'))
    assert.match(body, expected, section)
    assert.doesNotMatch(body, /<dialog\b|aria-modal="true"/)
  }
})
