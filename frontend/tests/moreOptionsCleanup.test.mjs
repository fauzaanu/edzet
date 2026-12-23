// Headless checks for More tools cleanup, Templates placement in Documents UI,
// Content width in Appearance Settings, and right-rail panel deduplication.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

const store = new Map()
globalThis.localStorage ??= {
  getItem: key => store.get(key) ?? null,
  setItem: (key, value) => store.set(key, String(value)),
  removeItem: key => store.delete(key),
}

let server, render, layout, plugins, studio, MoreOptions, AppearanceBasics, EmptyCanvas

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-more-options', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    plugins: [svelte()],
  })
  ;({ render } = await server.ssrLoadModule('svelte/server'))
  ;({ layout } = await server.ssrLoadModule('/src/lib/stores/layout.svelte.ts'))
  ;({ plugins } = await server.ssrLoadModule('/src/lib/plugins/runtime.svelte.ts'))
  ;({ studio } = await server.ssrLoadModule('/src/lib/stores/workspace.svelte.ts'))
  ;({ default: MoreOptions } = await server.ssrLoadModule('/src/lib/popovers/MoreOptions.svelte'))
  ;({ default: AppearanceBasics } = await server.ssrLoadModule('/src/lib/components/AppearanceBasics.svelte'))
  ;({ default: EmptyCanvas } = await server.ssrLoadModule('/src/lib/components/EmptyCanvas.svelte'))
})

after(() => server?.close())

beforeEach(() => {
  for (const panel of layout.active.filter(panel => panel.id.startsWith('plugin:'))) layout.unregister(panel.id)
  plugins.panels = []
  layout.setComfortable(false)
})

test('MoreOptions omits Templates, Comfortable width, and right-docked plugin panels', () => {
  layout.register('plugin:read-aloud:player', 'right', false)
  layout.register('plugin:notes:sidebar', 'right', false)
  plugins.panels = [
    { key: 'read-aloud:player', pluginId: 'read-aloud', id: 'player', dockId: 'plugin:read-aloud:player', title: 'Read Aloud', icon: 'Volume2' },
    { key: 'notes:sidebar', pluginId: 'notes', id: 'sidebar', dockId: 'plugin:notes:sidebar', title: 'Notes Panel', icon: 'StickyNote' },
  ]

  const { body } = render(MoreOptions, { props: { onselect: () => {}, outline: false } })
  assert.match(body, /Command Palette/)
  assert.match(body, /AI Setup/)
  assert.match(body, /Connect via MCP/)
  assert.doesNotMatch(body, /Templates/)
  assert.doesNotMatch(body, /Comfortable width/)
  assert.doesNotMatch(body, /more-view-title/)
  assert.doesNotMatch(body, /more-panels-title/)
  assert.doesNotMatch(body, /Read Aloud/)
  assert.doesNotMatch(body, /Notes Panel/)
})

test('MoreOptions renders Panels section for Outline and left-docked plugin panels only', () => {
  layout.register('plugin:right:rail', 'right', false)
  layout.register('plugin:left:drawer', 'left', true)
  plugins.panels = [
    { key: 'right:rail', pluginId: 'right', id: 'rail', dockId: 'plugin:right:rail', title: 'Right Rail Panel', icon: 'PanelRight' },
    { key: 'left:drawer', pluginId: 'left', id: 'drawer', dockId: 'plugin:left:drawer', title: 'Left Drawer Panel', icon: 'PanelLeft' },
  ]

  const withLeft = render(MoreOptions, { props: { onselect: () => {}, outline: false } }).body
  assert.match(withLeft, /more-panels-title/)
  assert.match(withLeft, /Left Drawer Panel/)
  assert.doesNotMatch(withLeft, /Right Rail Panel/)
  assert.doesNotMatch(withLeft, /outline-toggle/)

  const withOutline = render(MoreOptions, { props: { onselect: () => {}, outline: true } }).body
  assert.match(withOutline, /more-panels-title/)
  assert.match(withOutline, /outline-toggle/)
  assert.match(withOutline, /Outline/)
  assert.match(withOutline, /Left Drawer Panel/)
  assert.doesNotMatch(withOutline, /Right Rail Panel/)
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
  assert.match(strip, /aria-label=\{t\('templates'\)\} title=\{t\('templates'\)\} disabled=\{studio\.switching\}\s*onclick=\{\(\) => onopen\('templates'\)\}><LayoutTemplate/)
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
