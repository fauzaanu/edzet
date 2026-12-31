// Headless checks for More tools cleanup, Templates placement in Documents UI,
// Content width in Appearance Settings, and right-rail panel deduplication.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
const root = fileURLToPath(new URL('..', import.meta.url))
const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

const store = new Map()
globalThis.localStorage ??= {
  getItem: key => store.get(key) ?? null,
  setItem: (key, value) => store.set(key, String(value)),
  removeItem: key => store.delete(key),
}

let server, render, layout, plugins, studio, ControlsPanel, AppearanceBasics, EmptyCanvas

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-more-options', import.meta.url)),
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
  ;({ studio } = await server.ssrLoadModule('/src/lib/stores/workspace.svelte.ts'))
  ;({ default: ControlsPanel } = await server.ssrLoadModule('/src/lib/components/ControlsPanel.svelte'))
  ;({ default: AppearanceBasics } = await server.ssrLoadModule('/src/lib/components/AppearanceBasics.svelte'))
  ;({ default: EmptyCanvas } = await server.ssrLoadModule('/src/lib/components/EmptyCanvas.svelte'))
})

after(() => server?.close())

beforeEach(() => {
  for (const panel of layout.active.filter(panel => panel.id.startsWith('plugin:'))) layout.unregister(panel.id)
  plugins.panels = []
  plugins.commands = []
  plugins.list = []
  layout.setComfortable(false)
})

test('ControlsPanel renders built-in Panels, Workspace & Devices, and omits Templates & Comfortable width', () => {
  layout.register('plugin:read-aloud:player', 'right', false)
  layout.register('plugin:notes:sidebar', 'left', true)
  plugins.panels = [
    { key: 'read-aloud:player', pluginId: 'read-aloud', id: 'player', dockId: 'plugin:read-aloud:player', title: 'Read Aloud', icon: 'Volume2' },
    { key: 'notes:sidebar', pluginId: 'notes', id: 'sidebar', dockId: 'plugin:notes:sidebar', title: 'Notes Panel', icon: 'StickyNote' },
  ]

  const { body } = render(ControlsPanel, { props: { onselect: () => {}, outline: false } })
  assert.match(body, /controls-panels-heading/)
  assert.match(body, /Projects/)
  assert.match(body, /Usage/)
  assert.match(body, /Chat/)
  assert.match(body, /Citations/)
  assert.doesNotMatch(body, /Dhivehi Dictionary/)
  assert.match(body, /Read Aloud/)
  assert.match(body, /Read Aloud[^]*Notes Panel/)
  assert.match(body, /Appearance/)
  assert.match(body, /Settings/)
  assert.match(body, /Phone/)
  assert.match(body, /Plugins/)
  assert.match(body, /Command Palette/)
  assert.match(body, /AI Setup/)
  assert.match(body, /Connect via MCP/)
  assert.doesNotMatch(body, /Templates/)
  assert.doesNotMatch(body, /Comfortable width/)
  assert.doesNotMatch(body, /outline-toggle/)
})

test('ControlsPanel toggles Outline row only when active document supports outline', () => {
  const withoutOutline = render(ControlsPanel, { props: { onselect: () => {}, outline: false } }).body
  assert.doesNotMatch(withoutOutline, /outline-toggle/)

  const withOutline = render(ControlsPanel, { props: { onselect: () => {}, outline: true } }).body
  assert.match(withOutline, /outline-toggle/)
  assert.match(withOutline, /Citations[^]*Outline/)
  assert.doesNotMatch(withOutline, /Dhivehi Dictionary/)
})

test('layout.setComfortable and toggleComfortable persist preference and AppearanceBasics renders Content width', () => {
  assert.equal(layout.comfortable, false)
  layout.setComfortable(true)
  assert.equal(layout.comfortable, true)
  assert.equal(store.get('edzet.comfortable-width'), '1')
  layout.toggleComfortable()
  assert.equal(layout.comfortable, false)
  assert.equal(store.get('edzet.comfortable-width'), '0')
  layout.setComfortable(true)

  const { body } = render(AppearanceBasics, { props: { target: 'comfortableWidth' } })
  assert.match(body, /data-preference="comfortableWidth"/)
  assert.match(body, /class="setting-row [^"]*focused"/)
  assert.match(body, /Content width/)
  assert.match(body, /Full/)
  assert.match(body, /Comfortable/)
  assert.match(body, /Center full-page studio views in a narrower column/)

  const section = read('../src/lib/components/AppearanceSection.svelte')
  for (const word of ['comfortable', 'width', 'content', 'column', 'full', 'studio', 'plugins']) {
    assert.ok(section.includes(word), `AppearanceSection search keywords include ${word}`)
  }
  const i18n = read('../src/lib/i18n.svelte.ts')
  assert.doesNotMatch(i18n, /Centre Home and Plugins/)
})

test('EmptyCanvas shows From template only for documents mode when a project is open', () => {
  const prevProject = studio.project
  studio.project = { id: 'p1', name: 'Notes' }
  try {
    const docs = render(EmptyCanvas, { props: { mode: 'documents', ontemplates: () => {} } }).body
    assert.match(docs, /class="empty-actions\b/)
    assert.match(docs, /New document/)
    assert.match(docs, /From template/)

    const decks = render(EmptyCanvas, { props: { mode: 'presentations', ontemplates: () => {} } }).body
    assert.doesNotMatch(decks, /empty-actions/)
    assert.match(decks, /New presentation/)
    assert.doesNotMatch(decks, /From template/)

    const docsWithoutCallback = render(EmptyCanvas, { props: { mode: 'documents' } }).body
    assert.doesNotMatch(docsWithoutCallback, /From template/)
  } finally {
    studio.project = prevProject
  }
})

test('DocumentTree, Masthead, CommandPalette, and App wire Templates into the Documents UI', () => {
  const tree = read('../src/lib/components/DocumentTree.svelte')
  assert.match(tree, /ontemplates\?: \(\) => void/)
  assert.match(tree, /class="ft-menu-row subtype"[^>]*title="Start a new document from a template"/)
  assert.match(tree, /inCard\(card, \(\) => \{ ontemplates\(\) \}\)/)
  assert.match(tree, /Use saved templates from Add → From template or Document tools\./)
  assert.doesNotMatch(tree, /Saved templates appear in Templates\./)

  const masthead = read('../src/lib/components/Masthead.svelte')
  assert.match(masthead, /export type Panel = ToolPanel \| 'mcp' \| 'templates'/)
  const strip = masthead.slice(masthead.indexOf('{#snippet documentStrip()}'), masthead.indexOf('<svelte:window'))
  assert.match(strip, /<IconButton label=\{t\('templates'\)\} title=\{t\('templates'\)\} disabled=\{studio\.switching\}\s*onclick=\{\(\) => onopen\('templates'\)\}><LayoutTemplate/)
  const editing = masthead.slice(masthead.indexOf('{#snippet editingCommands('), masthead.indexOf('{#snippet documentStrip()}'))
  assert.doesNotMatch(editing, /templates/)

  const palette = read('../src/lib/components/CommandPalette.svelte')
  assert.match(palette, /onopentemplates\?: \(\) => void/)
  assert.match(palette, /key: 'core:templates', name: 'Document Templates'/)
  assert.match(palette, /keywords: 'template starter new document'/)

  const app = read('../src/App.svelte')
  assert.match(app, /<EmptyCanvas mode=\{workspaceMode\.core\} oncreated=\{\(\) => void created\(\)\} ontemplates=\{\(\) => \{ panel = 'templates' \}\} \/>/)
  assert.match(app, /<DocumentTree [^]*?ontemplates=\{\(\) => \{ panel = 'templates' \}\}/)
  assert.match(app, /onopentemplates=\{studio\.project \? \(\) => \{ panel = 'templates' \} : undefined\}/)
})

test('Dhivehi chrome follows plugin registration, including disable during unload', async () => {
  const { DHIVEHI_PLUGIN_ID, DHIVEHI_PANEL_KEY: key, dhivehiFeature, isDhivehiPanelKey } =
    await server.ssrLoadModule('/src/lib/dhivehi/feature.svelte.ts')
  const { default: CommandPalette } = await server.ssrLoadModule('/src/lib/components/CommandPalette.svelte')
  const controls = () => render(ControlsPanel).body
  const writing = () => render(AppearanceBasics, { props: { writing: true } }).body
  const commands = () => render(CommandPalette, { props: { open: true, onclose() {} } }).body
  assert.equal(DHIVEHI_PLUGIN_ID, 'dhivehi-thaana')
  assert.equal(isDhivehiPanelKey('plugin:dhivehi-thaana:dictionary'), true)
  assert.equal(isDhivehiPanelKey('dictionary'), false)
  assert.equal(dhivehiFeature.enabled, false)
  assert.doesNotMatch(controls() + commands() + writing(), /Dhivehi Dictionary|Dhivehi font/)
  assert.equal(layout.railPanels.some(panel => panel.id === key), false)

  const plugin = { id: DHIVEHI_PLUGIN_ID, enabled: true }
  plugins.list = [{ ...plugin, error: 'Unavailable' }]
  assert.equal(dhivehiFeature.enabled, false)
  plugins.list = [plugin]
  assert.equal(dhivehiFeature.enabled, true)
  const panel = { key, dockId: key, pluginId: plugin.id, title: 'Dhivehi Dictionary', icon: 'BookOpen' }
  plugins.panels = [panel]
  plugins.commands = [{ key: plugin.id + ':cmd:open-dictionary', pluginId: plugin.id,
    name: 'Open Dhivehi Dictionary', category: 'Dhivehi', description: 'Search Radheef' }]
  layout.register(key, 'right', false)
  assert.equal(dhivehiFeature.panel, panel)
  assert.equal(controls().match(/Dhivehi Dictionary/g)?.length, 1)
  assert.match(commands(), /Open Dhivehi Dictionary/)
  assert.match(writing(), /English font[^]*Dhivehi font/)
  assert.equal(layout.railPanels.some(item => item.id === key), true)
  layout.open(key)
  assert.equal(layout.visible(key), true)
  const { default: DictionaryPanel } = await server.ssrLoadModule('/src/lib/components/DictionaryPanel.svelte')
  assert.match(render(DictionaryPanel).body, /Dhivehi language tools/)
  plugins.list = [{ ...plugin, enabled: false }]
  assert.equal(dhivehiFeature.panel, undefined)
  assert.doesNotMatch(controls() + commands() + writing(), /Dhivehi Dictionary|Dhivehi font/)
  layout.unregister(key)
  assert.equal(layout.railPanels.some(item => item.id === key), false)
  assert.deepEqual(layout.rightStack, ['chat'])
})

test('disabled language tools skip automatic checks and download notifications', async () => {
  const { createDhivehiStore } = await server.ssrLoadModule('/src/lib/stores/dhivehi.svelte.ts')
  const { dhivehiFeature } = await server.ssrLoadModule('/src/lib/dhivehi/feature.svelte.ts')
  let progress
  let calls = 0
  const store = createDhivehiStore({
    onDhivehiProgress(listener) { progress = listener; return () => {} },
    async getStatus() { calls++ },
    async checkText() { calls++; return { issues: [] } },
  }, () => dhivehiFeature.enabled)
  await store.checkDocument('ދިވެހި')
  progress({ stage: 'completed' })
  assert.equal(calls, 0)
  plugins.list = [{ id: 'dhivehi-thaana', enabled: true }]
  await store.checkDocument('ދިވެހި')
  assert.equal(calls, 1)
  store.destroy()
})
