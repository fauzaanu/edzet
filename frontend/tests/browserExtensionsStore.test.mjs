// Headless unit tests for BrowserExtensionsStore, BrowserExtensionsPanel, and BrowserToolbar extension actions.
// Run with: node --test frontend/tests/browserExtensionsStore.test.mjs
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'

const root = fileURLToPath(new URL('..', import.meta.url))
const storage = new Map()
globalThis.localStorage ??= {
  getItem: key => storage.get(key) ?? null,
  setItem: (key, value) => storage.set(key, String(value)),
  removeItem: key => storage.delete(key),
}

let server, render, storeMod, BrowserExtensionsPanel, BrowserToolbar

const sampleExtensions = () => ([
  {
    id: 'ext-ublock',
    runtimeId: 'rt-1',
    name: 'uBlock Origin',
    version: '1.60.0',
    description: 'Efficient wide-spectrum content blocker.',
    path: '/tmp/ext-ublock',
    source: 'webstore',
    enabled: true,
    allowAiChat: false,
    defaultPopup: 'popup.html',
    optionsPage: 'dashboard.html',
    installedAt: '2026-12-30T10:00:00Z',
  },
  {
    id: 'ext-dev',
    runtimeId: 'rt-2',
    name: 'Local Dev Helper',
    version: '0.2.1',
    description: 'Unpacked test helper.',
    path: '/tmp/ext-dev',
    source: 'unpacked',
    enabled: false,
    allowAiChat: true,
    installedAt: '2026-12-30T11:00:00Z',
  },
])

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-browser-extensions', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    plugins: [],
  })
  ;({ render } = await server.ssrLoadModule('svelte/server'))
  storeMod = await server.ssrLoadModule('/src/lib/stores/browserExtensions.svelte.ts')
  ;({ default: BrowserExtensionsPanel } = await server.ssrLoadModule('/src/lib/browser/BrowserExtensionsPanel.svelte'))
  ;({ default: BrowserToolbar } = await server.ssrLoadModule('/src/lib/browser/BrowserToolbar.svelte'))
})

after(() => server?.close())

test('BrowserExtensionsStore gracefully no-ops when Electron bridge is absent and supports fixture injection', async () => {
  const store = new storeMod.BrowserExtensionsStore(() => undefined)
  assert.equal(store.available, false)
  assert.deepEqual(store.extensions, [])

  const stop = store.start()
  assert.deepEqual(await store.refresh(), [])
  assert.equal(await store.installFromStore('https://chromewebstore.google.com/detail/test/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'), null)
  assert.equal(await store.installUnpacked(), null)
  assert.equal(await store.installCrx(), null)
  assert.equal(await store.setEnabled('ext-1', true), null)
  assert.equal(await store.setAllowAiChat('ext-1', true), null)
  assert.equal(await store.remove('ext-1'), false)
  assert.equal(await store.trigger('ext-1'), null)
  assert.equal(await store.openOptions('ext-1'), null)
  assert.equal(store.error, '')
  stop()

  // Fixture injection works cleanly in non-Electron/headless test environments.
  store.setFixtureExtensions(sampleExtensions())
  assert.equal(store.extensions.length, 2)
  assert.deepEqual(store.enabledExtensions.map(e => e.id), ['ext-ublock'])
})

test('BrowserExtensionsStore wires all Electron bridge actions, allowAiChat toggling, and live change subscriptions', async () => {
  let backing = sampleExtensions()
  let onChangedCb = null
  const calls = []

  const mockBridge = {
    listBrowserExtensions: async () => {
      calls.push(['list'])
      return [...backing]
    },
    installBrowserExtensionFromStore: async (idOrUrl) => {
      calls.push(['installStore', idOrUrl])
      const created = {
        id: 'ext-store-new',
        runtimeId: 'rt-3',
        name: 'Store Tool',
        version: '2.0.0',
        description: 'Installed from store.',
        path: '/tmp/store-tool',
        source: 'webstore',
        storeUrl: idOrUrl,
        enabled: true,
        allowAiChat: false,
        installedAt: '2026-12-31T00:00:00Z',
      }
      backing = [...backing, created]
      return created
    },
    installBrowserExtensionUnpacked: async () => {
      calls.push(['installUnpacked'])
      const created = {
        id: 'ext-unpacked-new',
        runtimeId: 'rt-4',
        name: 'Unpacked Tool',
        version: '0.1.0',
        description: '',
        path: '/tmp/unpacked-tool',
        source: 'unpacked',
        enabled: true,
        allowAiChat: false,
        installedAt: '2026-12-31T00:01:00Z',
      }
      backing = [...backing, created]
      return created
    },
    installBrowserExtensionCrx: async () => {
      calls.push(['installCrx'])
      const created = {
        id: 'ext-crx-new',
        runtimeId: 'rt-5',
        name: 'CRX Tool',
        version: '1.0.0',
        description: 'CRX archive.',
        path: '/tmp/crx-tool',
        source: 'crx',
        enabled: true,
        allowAiChat: false,
        installedAt: '2026-12-31T00:02:00Z',
      }
      backing = [...backing, created]
      return created
    },
    setBrowserExtensionEnabled: async (id, enabled) => {
      calls.push(['setEnabled', id, enabled])
      backing = backing.map(item => item.id === id ? { ...item, enabled } : item)
      return backing.find(item => item.id === id)
    },
    setBrowserExtensionAllowAiChat: async (id, allow) => {
      calls.push(['setAllowAiChat', id, allow])
      backing = backing.map(item => item.id === id ? { ...item, allowAiChat: allow } : item)
      return backing.find(item => item.id === id)
    },
    removeBrowserExtension: async (id) => {
      calls.push(['remove', id])
      backing = backing.filter(item => item.id !== id)
      return { ok: true, id }
    },
    triggerBrowserExtension: async (id) => {
      calls.push(['trigger', id])
      return { ok: true, id, name: 'uBlock Origin', action: 'opened_popup', url: 'chrome-extension://rt-1/popup.html' }
    },
    openBrowserExtensionOptions: async (id) => {
      calls.push(['openOptions', id])
      return { ok: true, url: 'chrome-extension://rt-1/dashboard.html' }
    },
    onBrowserExtensionsChanged: (cb) => {
      onChangedCb = cb
      return () => { onChangedCb = null }
    },
  }

  const store = new storeMod.BrowserExtensionsStore(() => mockBridge)
  assert.equal(store.available, true)

  const unsub = store.start()
  await store.refresh()
  assert.equal(store.extensions.length, 2)
  assert.equal(store.enabledExtensions.length, 1)

  // Install from store, unpacked, and CRX
  const fromStore = await store.installFromStore('https://chromewebstore.google.com/detail/store-tool/abc')
  assert.equal(fromStore?.id, 'ext-store-new')
  const fromUnpacked = await store.installUnpacked()
  assert.equal(fromUnpacked?.source, 'unpacked')
  const fromCrx = await store.installCrx()
  assert.equal(fromCrx?.source, 'crx')
  assert.equal(store.extensions.length, 5)

  // Toggle enabled and Allow AI Chat explicitly per extension
  const toggledAi = await store.setAllowAiChat('ext-ublock', true)
  assert.equal(toggledAi?.allowAiChat, true)
  assert.equal(store.extensions.find(e => e.id === 'ext-ublock')?.allowAiChat, true)
  assert.equal(store.isBusy('ext-ublock'), false)

  const toggledEnable = await store.setEnabled('ext-dev', true)
  assert.equal(toggledEnable?.enabled, true)
  assert.equal(store.extensions.find(e => e.id === 'ext-dev')?.enabled, true)

  // Trigger & Options
  const trig = await store.trigger('ext-ublock')
  assert.equal(trig?.action, 'opened_popup')
  const opts = await store.openOptions('ext-ublock')
  assert.equal(opts?.ok, true)

  // Remove
  assert.equal(await store.remove('ext-crx-new'), true)
  assert.equal(store.extensions.some(e => e.id === 'ext-crx-new'), false)

  // Live subscription push updates list reactively
  onChangedCb?.([backing[0]])
  assert.equal(store.extensions.length, 1)
  assert.equal(store.extensions[0].id, 'ext-ublock')

  unsub()
  assert.equal(onChangedCb, null)
  assert.ok(calls.some(([name]) => name === 'setAllowAiChat'))
})

test('BrowserExtensionsPanel and BrowserToolbar render extension cards, Allow AI Chat toggle, and toolbar overflow', () => {
  const store = new storeMod.BrowserExtensionsStore(() => undefined)
  store.setFixtureExtensions(sampleExtensions())

  const panelHtml = render(BrowserExtensionsPanel, { props: { store } }).body
  assert.match(panelHtml, /data-browser-extensions-panel/)
  assert.match(panelHtml, /Chrome Web Store URL or Extension ID/)
  assert.match(panelHtml, /Load Unpacked/)
  assert.match(panelHtml, /Install \.crx/)
  assert.match(panelHtml, /chromewebstore\.google\.com/)
  assert.match(panelHtml, /uBlock Origin/)
  assert.match(panelHtml, /Web Store/)
  assert.match(panelHtml, /Unpacked/)
  assert.match(panelHtml, /Allow AI Chat/)
  assert.match(panelHtml, /Options/)

  // Verify toolbar renders enabled extension buttons + overflow when > 5 enabled extensions exist
  const many = Array.from({ length: 7 }, (_, i) => ({
    id: `ext-${i}`,
    runtimeId: `rt-${i}`,
    name: `Extension ${i}`,
    version: '1.0.0',
    description: '',
    path: `/tmp/ext-${i}`,
    source: 'webstore',
    enabled: true,
    allowAiChat: false,
    installedAt: '2026-12-31T00:00:00Z',
  }))
  storeMod.browserExtensions.setFixtureExtensions(many)
  try {
    const toolbarHtml = render(BrowserToolbar, { props: { compact: false } }).body
    assert.match(toolbarHtml, /data-extension-action="ext-0"/)
    assert.match(toolbarHtml, /data-extension-action="ext-4"/)
    assert.doesNotMatch(toolbarHtml, /data-extension-action="ext-5"/)
    assert.match(toolbarHtml, /\+2/)
  } finally {
    storeMod.browserExtensions.setFixtureExtensions([])
  }
})

test('Managing extensions keeps disabled toolbar slots in place and inert', () => {
  const extensions = sampleExtensions()
  storeMod.browserExtensions.setFixtureExtensions(extensions)
  try {
    const toolbar = extensionsPanelOpen => render(BrowserToolbar, {
      props: { store: { extensionsPanelOpen } },
    }).body
    assert.doesNotMatch(toolbar(false), /data-extension-action="ext-dev"/)
    const disabled = toolbar(true)
    assert.match(disabled, /<button(?=[^>]*data-extension-action="ext-dev")(?=[^>]* disabled)[^>]*>/)
    storeMod.browserExtensions.setFixtureExtensions(extensions.map(ext => ({ ...ext, enabled: true })))
    const actions = html => html.match(/data-extension-action="[^"]+"/g)
    assert.deepEqual(actions(toolbar(true)), actions(disabled))
  } finally {
    storeMod.browserExtensions.setFixtureExtensions([])
  }
})
