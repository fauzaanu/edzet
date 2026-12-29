// Regression tests for Issue #167 GUI Audit — Lane 1 (Domains 1, 3 #7a, and 6).
// Run with: cd frontend && node --test tests/guiAuditLane1.test.mjs
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

let server

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-guiAuditLane1', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    define: { __EDZET_VERSION__: '"0.3.2-test"' },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
})

after(async () => {
  await server?.close()
})

// ---- Domain 6 #1: browserApi method parity & delegation ----
test('D6 #1: browserApi exposes and delegates every method of createWailsBrowserBridge including vault snapshot/screenshot', async () => {
  const mod = await server.ssrLoadModule('/src/lib/api/browser.ts')
  const { browserApi, createWailsBrowserBridge, setBrowserBridge, resetBrowserBridge } = mod
  const wailsBridge = createWailsBrowserBridge()
  const missing = Object.keys(wailsBridge).filter(key => typeof browserApi[key] !== 'function')
  assert.deepEqual(missing, [], `browserApi is missing bridge methods: ${missing.join(', ')}`)

  let snapshotTab = ''
  let screenshotCall = null
  setBrowserBridge({
    ...wailsBridge,
    async saveTabSnapshotToVault(tabId) {
      snapshotTab = tabId
      return 'assets/snap-1.png'
    },
    async saveTabScreenshotToVault(tabId, options) {
      screenshotCall = { tabId, options }
      return {
        assetPath: 'assets/clip-1.png',
        width: 240,
        height: 120,
        url: 'https://example.com',
        title: 'Example',
        targetKind: 'element',
        capturedAt: '2026-12-29T00:00:00Z',
      }
    },
  })
  try {
    const snap = await browserApi.saveTabSnapshotToVault('tab-9')
    assert.equal(snap, 'assets/snap-1.png')
    assert.equal(snapshotTab, 'tab-9')

    const shot = await browserApi.saveTabScreenshotToVault('tab-9', { selector: '.hero' })
    assert.equal(shot.assetPath, 'assets/clip-1.png')
    assert.deepEqual(screenshotCall, { tabId: 'tab-9', options: { selector: '.hero' } })
  } finally {
    resetBrowserBridge()
  }
})

// ---- Domain 6 #2: BrowserStore async CEF OnFindResult handling ----
test('D6 #2: BrowserStore accepts async CEF find results with empty query and prevents stale non-final clobbering', async () => {
  const { BrowserStore } = await server.ssrLoadModule('/src/lib/stores/browser.svelte.ts')
  const findListeners = new Set()
  let resolveFind = null

  const fakeBridge = {
    async getStatus() {
      return { state: 'installed', installed: true, version: '134', downloadSizeBytes: 0, diskUsage: { engineBytes: 0, profilesBytes: 0, totalBytes: 0 }, progress: null, error: '' }
    },
    async listTabs() {
      return {
        revision: 1,
        tabs: [{ id: 't1', profileId: 'default', title: 'Page', url: 'https://example.com', faviconUrl: '', loading: false, canGoBack: false, canGoForward: false, zoomFactor: 1, muted: false, audible: false, appearance: 'system', viewportPreset: 'responsive', crashed: false }],
        activeTabId: 't1',
      }
    },
    async listEngines() { return { defaultEngine: 'chromium', engines: [] } },
    async getSettings() {
      return { searchEngine: 'google', customSearchUrl: '', defaultZoom: 1, defaultAppearance: 'system', defaultViewportPreset: 'responsive', aiAccessEnabled: true, adBlockEnabled: true, adBlockAllowlist: [], hideAnnotationPins: false }
    },
    async getAdBlockStatus() { return { enabled: true, paused: false, host: '', blockedCount: 0, allowlist: [], ruleCount: 0 } },
    async findInPage(tabId, query) {
      return new Promise(resolve => {
        resolveFind = () => resolve({ tabId, query, activeMatchOrdinal: 0, matches: 0, finalUpdate: false })
      })
    },
    async stopFindInPage() {},
    async syncBounds() {},
    async setViewportVisible() {},
    onStatusChange() { return () => {} },
    onProgress() { return () => {} },
    onTabsChange() { return () => {} },
    onTabUpdate() { return () => {} },
    onFindResult(fn) { findListeners.add(fn); return () => findListeners.delete(fn) },
    onSettingsChange() { return () => {} },
    onAnnotationEvent() { return () => {} },
    onEnginesChange() { return () => {} },
    onDiagnostics() { return () => {} },
    onSwitchRequest() { return () => {} },
  }

  const store = new BrowserStore(fakeBridge)
  store.start()
  await new Promise(r => setTimeout(r, 10))

  // Start find; simulate CEF async event arriving with empty query before initial non-final return resolves.
  const pending = store.setFindQuery('dhivehi')
  await Promise.resolve()
  for (const fn of findListeners) {
    fn({ tabId: 't1', query: '', activeMatchOrdinal: 2, matches: 5, finalUpdate: true })
  }
  assert.equal(store.findMatches, 5)
  assert.equal(store.findActiveOrdinal, 2)

  // Now the initial synchronous non-final {0/0} resolves — it must NOT clobber the fresher 2 / 5 event!
  resolveFind?.()
  await pending
  assert.equal(store.findMatches, 5)
  assert.equal(store.findActiveOrdinal, 2)

  // Mismatched non-empty query is still rejected.
  for (const fn of findListeners) {
    fn({ tabId: 't1', query: 'other', activeMatchOrdinal: 1, matches: 9, finalUpdate: true })
  }
  assert.equal(store.findMatches, 5)

  // Late async result after closing/clearing find is ignored.
  await store.setFindQuery('')
  for (const fn of findListeners) {
    fn({ tabId: 't1', query: '', activeMatchOrdinal: 1, matches: 7, finalUpdate: true })
  }
  assert.equal(store.findMatches, 0)
  store.stop()
})

// ---- Domain 6 #11: UTF-8 byte length chunking threshold ----
test('D6 #11: capability.ts chunks payloads by UTF-8 byte length, not UTF-16 code units', async () => {
  const src = read('../src/lib/core/capability.ts')
  assert.match(src, /text\.length \* 3 > chunkThreshold/)
  assert.match(src, /bytes && bytes\.length > chunkThreshold \? await postChunked\(headers, bytes\)/)
  assert.doesNotMatch(src, /text\.length > chunkThreshold/)
  // Verify the math: 300,000 Thaana chars have length < 512 KiB (524,288) in UTF-16,
  // but 600,000 bytes in UTF-8 (> 512 KiB).
  const thaana = 'ދ'.repeat(300_000)
  const threshold = 512 * 1024
  assert.ok(thaana.length < threshold, 'UTF-16 length is under threshold')
  assert.ok(thaana.length * 3 > threshold, 'fast-path guard triggers encoding')
  assert.ok(new TextEncoder().encode(thaana).length > threshold, 'UTF-8 byte length exceeds threshold')
})

// ---- Domain 1 #1 & #9: Dhivehi store document-switch clearing & custom-word error handling ----
test('D1 #1 & #9: dhivehi store clears document issues on document switch and surfaces custom word errors', async () => {
  const { createDhivehiStore } = await server.ssrLoadModule('/src/lib/stores/dhivehi.svelte.ts')
  const store = createDhivehiStore({
    async checkText() {
      return {
        issues: [{ kind: 'missing_fili', severity: 'error', start: 0, end: 4, word: 'ދވެހ', message: 'Missing fili', fixes: [] }],
        summary: { total: 1, errors: 1, warnings: 0, info: 0, thaanaWords: 1, orthographyIssues: 1, unknownWords: 0 },
        dictionaryReady: true,
      }
    },
    async addCustomWord() { throw new Error('disk full') },
    async removeCustomWord() { throw new Error('read-only glossary') },
    async getStatus() { return null },
    onDhivehiProgress() { return () => {} },
  })

  store.setActiveDocument('doc-1')
  await store.checkDocument('ދވެހ', 'proj-1')
  assert.equal(store.issues.length, 1)

  // Switching to another doc or empty doc (non-text / Source view) immediately clears issues.
  store.setActiveDocument('')
  assert.equal(store.issues.length, 0)
  assert.equal(store.summary, null)

  // Custom word mutation errors are captured in store.error instead of throwing unhandled rejections.
  const added = await store.addCustomWord('personal', 'proj-1', 'އެޑްޒެޓް')
  assert.equal(added, null)
  assert.match(store.error, /disk full/)

  const removed = await store.removeCustomWord('personal', 'proj-1', 'އެޑްޒެޓް')
  assert.equal(removed, false)
  assert.match(store.error, /read-only glossary/)
})

test('D1 #1 & #9: DictionaryPanel requires strict applied===true, gates text docs, and awaits clipboard', () => {
  const src = read('../src/lib/components/DictionaryPanel.svelte')
  assert.match(src, /import \{ Clipboard \} from '@wailsio\/runtime'/)
  assert.match(src, /const applied = bridge\?\.replaceRange\(span\.start, span\.end, suggestion\.replacement\) === true/)
  assert.match(src, /if \(applied\) \{\s*store\.dismissSuggestion\(suggestion\.id\)/)
  assert.doesNotMatch(src, /if \(applied !== false\)/)
  assert.match(src, /openKind !== 'presentation'[\s\S]*openKind !== 'spreadsheet'[\s\S]*openKind !== 'design'[\s\S]*openKind !== 'canvas'/)
  assert.match(src, /await Clipboard\.SetText\(text\)/)
  assert.match(src, /if \(!await writeClipboard\(text\)\)/)
})

// ---- Domain 1 #7: settings.svelte.ts queueing & setUIFont rollback safety ----
test('D1 #7: settings.save coalesces concurrent patches and setUIFont does not desync localStorage on failure', async () => {
  const originalStorage = globalThis.localStorage
  const storageMap = new Map([['edzet.ui-font', 'system-ui']])
  globalThis.localStorage = {
    getItem: k => storageMap.get(k) ?? null,
    setItem: (k, v) => storageMap.set(k, String(v)),
    removeItem: k => storageMap.delete(k),
  }

  let version = 1
  const batches = []
  let releaseFirst = null
  let failNext = false

  globalThis.__lane1SettingsMock = {
    GetSettings: async () => [],
    UpdateSettings: async updates => {
      batches.push(updates)
      if (batches.length === 1) {
        await new Promise(resolve => { releaseFirst = resolve })
      }
      if (failNext) {
        failNext = false
        throw new Error('sqlite locked')
      }
      return updates.map(u => ({ key: u.key, value: u.value, version: ++version }))
    },
  }

  const mockServer = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-guiAuditLane1-settings', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [
      svelte(),
      {
        name: 'mock-workspace-api',
        enforce: 'pre',
        resolveId(id) {
          if (id.endsWith('/api/workspace') || id === '../api/workspace') return '\0mock-workspace-api'
        },
        load(id) {
          if (id === '\0mock-workspace-api') {
            return `
              export const SettingKey = {
                SettingDhivehiFontFamily: 'dhivehiFontFamily',
                SettingEnglishFontFamily: 'englishFontFamily',
                SettingUIFontFamily: 'uiFontFamily',
                SettingFontSize: 'fontSize',
                SettingLineHeight: 'lineHeight',
                SettingTheme: 'theme',
                SettingAccentColor: 'accentColor',
                SettingActiveProjectColor: 'activeProjectColor',
                SettingInactiveProjectColor: 'inactiveProjectColor',
                SettingDefaultHarness: 'defaultHarness',
                SettingAutoCheckUpdates: 'autoCheckUpdates',
              }
              export const workspace = {
                GetSettings: (...a) => globalThis.__lane1SettingsMock.GetSettings(...a),
                UpdateSettings: (...a) => globalThis.__lane1SettingsMock.UpdateSettings(...a),
                ListSystemFonts: async () => [],
              }
            `
          }
        },
      },
    ],
    optimizeDeps: { noDiscovery: true },
  })

  try {
    const { settings } = await mockServer.ssrLoadModule('/src/lib/stores/settings.svelte.ts')

    // 1. Concurrent saves coalesce and execute sequentially rather than returning false and dropping the second update.
    const first = settings.save({ fontSize: 22 })
    const second = settings.save({ lineHeight: 2.0 })
    const third = settings.save({ fontSize: 24 })
    releaseFirst?.()
    const [r1, r2, r3] = await Promise.all([first, second, third])
    assert.equal(r1, true)
    assert.equal(r2, true)
    assert.equal(r3, true)
    assert.equal(batches.length, 2, 'second and third patches coalesced into one follow-up write')
    assert.equal(settings.preferences.fontSize, 24)
    assert.equal(settings.preferences.lineHeight, 2.0)

    // 2. Failing setUIFont must NOT dirty localStorage with the unsaved font.
    failNext = true
    const failed = await settings.setUIFont('Inter')
    assert.equal(failed, false)
    assert.equal(storageMap.get('edzet.ui-font'), 'system-ui')

    // 3. Succeeding setUIFont persists to localStorage.
    const ok = await settings.setUIFont('Inter')
    assert.equal(ok, true)
    assert.equal(storageMap.get('edzet.ui-font'), 'Inter')
  } finally {
    delete globalThis.__lane1SettingsMock
    await mockServer.close()
    globalThis.localStorage = originalStorage
  }
})

// ---- Domain 1 #10: Dead Appearance sliders removed unless left-docked ----
test('D1 #10: outline-width and dictionary-width only register in appearance when docked left', async () => {
  const { appearance } = await server.ssrLoadModule('/src/lib/appearance/index.svelte.ts')
  const { builtinDockWidthId } = await server.ssrLoadModule('/src/lib/appearance/layout.ts')
  const { layout } = await server.ssrLoadModule('/src/lib/stores/layout.svelte.ts')
  const hasControl = id => appearance.controls.some(c => c.id === id)
  const dictId = builtinDockWidthId('dictionary')
  const outlineId = builtinDockWidthId('outline')

  assert.equal(hasControl('outline-width'), false, 'right-docked outline has no dead left-width slider')
  assert.equal(hasControl('dictionary-width'), false, 'right-docked dictionary has no dead left-width slider')
  assert.equal(hasControl(outlineId), false, 'right-docked outline dynamic slider absent')
  assert.equal(hasControl(dictId), false, 'right-docked dictionary dynamic slider absent')

  layout.move('dictionary', 'left')
  assert.equal(hasControl(dictId), true, 'moving dictionary left registers its width slider')
  assert.equal(layout.active.find(p => p.id === 'dictionary').width, 296)
  layout.resize('dictionary', 340)
  assert.equal(layout.active.find(p => p.id === 'dictionary').width, 340)
  layout.move('dictionary', 'right')
  assert.equal(hasControl(dictId), false, 'moving dictionary back right unregisters its width slider')

  const appSrc = read('../src/App.svelte')
  assert.match(appSrc, /rightPanel\?\.id === 'dictionary' \|\| docks\.some\(dock => dock\.id === 'dictionary'\)/)
  assert.match(appSrc, /\{:else if item\.id === 'dictionary'\}\s*\{#if dictionaryPanel\.component\}<dictionaryPanel\.component \/>\{\/if\}/)
})

// ---- Domain 3 #7a: studio.templates invalidates on plugins:changed & supports forced refresh ----
test('D3 #7a: workspace store invalidates templates on plugins:changed and supports forced refresh', () => {
  const src = read('../src/lib/stores/workspace.svelte.ts')
  assert.match(src, /import \{ onPluginsChanged \} from '\.\.\/api\/plugins'/)
  assert.match(src, /onPluginsChanged\(\(\) => \{\s*this\.invalidateTemplates\(\)/)
  assert.match(src, /invalidateTemplates\(\)/)
  assert.match(src, /async ensureTemplates\(projectId = this\.projectId, force = false\)/)
})

// ---- Domain 1 #2, #4, #5, #6, #8, #11 & Domain 6 #3, #6, #9 structural contracts ----
test('D1 #2, #4, #5, #6, #8, #11 & D6 #3, #6, #9: shell, masthead, popover, media, and browser overlay contracts', () => {
  const appSrc = read('../src/App.svelte')
  const mastheadSrc = read('../src/lib/components/Masthead.svelte')
  const historySrc = read('../src/lib/popovers/HistoryOptions.svelte')
  const popoverSrc = read('../src/lib/components/Popover.svelte')
  const mediaSrc = read('../src/lib/components/MediaSettingsPanel.svelte')
  const viewportSrc = read('../src/lib/browser/BrowserViewport.svelte')
  const exportToastSrc = read('../src/lib/components/ExportToast.svelte')

  // D1 #1 & #2: App clears dhivehi issues & stale outline headings; jumpToHeading switches to editing view; Masthead hides outline on decks.
  assert.match(appSrc, /dhivehi\.setActiveDocument\(activeTextId\)/)
  assert.match(appSrc, /dhivehi\.clearDocumentIssues\(\)/)
  assert.match(appSrc, /thaanaEditorMounted \? headings : markdownOutline\(editor\.draft\.document\.body\)/)
  assert.match(appSrc, /async function jumpToHeading\(start: number\)[\s\S]*if \(editor\.view !== 'editing'\) editor\.view = 'editing'/)
  assert.match(mastheadSrc, /const outlineShown = \$derived\(active\)/)
  assert.match(mastheadSrc, /<moreOptions\.component outline=\{outlineShown\}/)

  // D1 #4: AI lock guards History across all document kinds; SnapshotPreview Restore decoupled from editor.pagesView.
  assert.match(mastheadSrc, /const aiLocked = \$derived\(titleShown && presence\.locking\(editor\.draft\?\.document\.id\)\.length > 0\)/)
  assert.match(mastheadSrc, /const restoreDisabled = \$derived\(studio\.switching \|\| editor\.locked \|\| aiLocked\)/)
  assert.match(mastheadSrc, /disabled=\{studio\.switching \|\| aiLocked\}/)
  assert.match(mastheadSrc, /disabled=\{previewBusy \|\| !previewReady \|\| !snapshotPreview\.component \|\| restoreDisabled\}/)
  assert.match(historySrc, /const aiLocked = \$derived\(presence\.locking\(editor\.draft\?\.document\.id\)\.length > 0\)/)
  assert.match(historySrc, /const actionDisabled = \$derived\(busy \|\| editor\.locked \|\| studio\.switching \|\| aiLocked\)/)

  // D1 #5: App uses contextMenu.occludesBrowser for browser overlay suppression while keeping Boolean(contextMenu.current) for blockingOverlay.
  assert.match(appSrc, /contextMenuOpen: Boolean\(contextMenu\.current\)/)
  assert.match(appSrc, /contextMenuOpen: contextMenu\.occludesBrowser/)

  // D1 #6: Popover listens for Escape in bubble phase and checks !event.defaultPrevented.
  assert.match(popoverSrc, /if \(!open \|\| event\.key !== 'Escape' \|\| event\.isComposing \|\| event\.defaultPrevented\) return/)
  assert.match(popoverSrc, /document\.addEventListener\('keydown', escape\)/)
  assert.match(popoverSrc, /document\.removeEventListener\('keydown', escape\)/)

  // D1 #8: MediaSettingsPanel tracks studio.mediaRevision.
  assert.match(mediaSrc, /const rev = studio\.mediaRevision[\s\S]*void loadMedia\(true\)/)

  // D1 #11: createNewCanvasFromCommand uses createItem + try/catch; exitSafeMode sets studio.error; Masthead export/history have error+retry UI.
  assert.match(appSrc, /createItem\('canvas', studio\.projectId, null, siblings\)/)
  assert.match(appSrc, /async function exitSafeMode\(\)[\s\S]*studio\.error = errorMessage\(cause\)/)
  assert.match(mastheadSrc, /function loadExportOptions\(\)/)
  assert.match(mastheadSrc, /function loadHistoryOptions\(\)/)
  assert.match(mastheadSrc, /onclick=\{loadExportOptions\}>Retry</)
  assert.match(mastheadSrc, /onclick=\{loadHistoryOptions\}>Retry</)

  // D6 #3: showBrowserSidePane checks !pluginTab && !studioView.
  assert.match(appSrc, /const showBrowserSidePane = \$derived\(\s*browserFeature\.enabled && browserStore\.sidePaneOpen && !pluginTab && !studioView/)

  // D6 #6: BrowserViewport measures document-level cutouts; Safe Mode, Publish strip, ExportToast, and Masthead export-notice declare cutouts & sync bounds.
  assert.match(viewportSrc, /querySelectorAll<HTMLElement>\('\[data-browser-cutout\], \.plugin-toast'\)/)
  assert.match(appSrc, /class="safe-mode" data-browser-cutout="10"/)
  assert.match(appSrc, /class="publish-strip" data-browser-cutout="10"/)
  assert.match(exportToastSrc, /data-browser-cutout="12"/)
  assert.match(exportToastSrc, /browserStore\.requestBoundsSync\(\)/)
  assert.match(mastheadSrc, /data-browser-cutout=\{notice \? '8' : undefined\}/)

  // D6 #9: Browser Pin Mode shortcut (Mod+Shift+M) routes before voice dictation when browserActive.
  const pinIdx = appSrc.indexOf('isBrowserPinShortcut(event)')
  const voiceIdx = appSrc.indexOf('voice.available')
  assert.ok(pinIdx > 0 && voiceIdx > 0 && pinIdx < voiceIdx, 'isBrowserPinShortcut must be checked before voice.available')
})
