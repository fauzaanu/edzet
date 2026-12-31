// Headless checks for the one full-height right sidebar: Chat, Outline and
// right-side plugin panels take turns in it, switched from the far-right rail.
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
  getItem: key => store.get(key) ?? null, setItem: (key, value) => store.set(key, String(value)), removeItem: key => store.delete(key),
}

let server, layout
before(async () => {
  server = await createServer({ cacheDir: fileURLToPath(new URL('../node_modules/.vite-right-sidebar', import.meta.url)), root, configFile: false,
    logLevel: 'silent', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true }, plugins: [] })
  ;({ layout } = await server.ssrLoadModule('/src/lib/stores/layout.svelte.ts'))
})
after(() => server?.close())

const rail = () => layout.railPanels.map(panel => panel.id)
beforeEach(() => {
  for (const panel of layout.active.filter(panel => panel.id.startsWith('plugin:'))) layout.unregister(panel.id)
  layout.close('outline')
  layout.rightActive = 'chat'
  layout.rightOpen = true
})

test('the rail hides without right-side panels and lists plugin panels and an open Outline', () => {
  assert.deepEqual(rail(), [])
  layout.register('plugin:read-aloud:player', 'right', false)
  assert.deepEqual(rail(), ['plugin:read-aloud:player'])
  layout.open('outline')
  assert.deepEqual(rail().sort(), ['outline', 'plugin:read-aloud:player'])
  layout.close('outline')
  assert.deepEqual(rail(), ['plugin:read-aloud:player'])
  // A left-docked plugin panel stays beside the canvas, off the rail.
  layout.register('plugin:left:tree', 'left', true)
  assert.deepEqual(rail(), ['plugin:read-aloud:player'])
  assert.equal(layout.visible('plugin:left:tree'), true)
})

test('registering a right panel never takes the sidebar from Chat', () => {
  layout.register('plugin:a:one', 'right', true)
  layout.register('plugin:read-aloud:player', 'right', false)
  assert.equal(layout.rightActive, 'chat')
  assert.equal(layout.rightOpen, true)
  assert.equal(layout.visible('plugin:a:one'), false)
})

test('one view at a time: switching between Chat, Outline and plugin panels', () => {
  layout.register('plugin:a:one', 'right')
  layout.register('plugin:b:two', 'right')
  layout.selectRight('plugin:a:one')
  assert.equal(layout.visible('plugin:a:one'), true)
  layout.selectRight('plugin:b:two')
  assert.deepEqual([layout.visible('plugin:a:one'), layout.visible('plugin:b:two')], [false, true])
  layout.selectRight('outline')
  assert.deepEqual([layout.visible('outline'), layout.visible('plugin:b:two')], [true, false])
  assert.ok(rail().includes('outline'))
  layout.selectRight('chat')
  assert.equal(layout.rightActive, 'chat')
  assert.equal(layout.visible('outline'), false)
  assert.ok(rail().includes('outline'), 'Outline keeps its rail button until closed')
})

test('the active rail button collapses the sidebar; any button reopens it to its view', () => {
  layout.register('plugin:a:one', 'right')
  layout.selectRight('plugin:a:one')
  layout.selectRight('plugin:a:one')
  assert.equal(layout.rightOpen, false)
  assert.equal(layout.visible('plugin:a:one'), false)
  layout.selectRight('chat')
  assert.deepEqual([layout.rightOpen, layout.rightActive], [true, 'chat'])
  layout.toggleChat()
  assert.equal(layout.rightOpen, false)
  layout.selectRight('plugin:a:one')
  assert.deepEqual([layout.rightOpen, layout.rightActive], [true, 'plugin:a:one'])
})

test('PanelHandle show, hide and toggle drive the shared sidebar', () => {
  layout.register('plugin:read-aloud:player', 'right', false)
  const id = 'plugin:read-aloud:player'
  layout.show(id, true)
  assert.deepEqual([layout.rightOpen, layout.rightActive, layout.visible(id)], [true, id, true])
  layout.show(id, true)
  assert.equal(layout.visible(id), true, 'show on the open panel keeps it open')
  layout.show(id, false)
  assert.deepEqual([layout.rightOpen, layout.rightActive, layout.visible(id)], [false, 'chat', false])
  assert.deepEqual(rail(), [id], 'a hidden plugin panel stays on the rail')
  layout.toggle(id)
  assert.equal(layout.visible(id), true)
  layout.toggle(id)
  assert.equal(layout.visible(id), false)
  // Hiding a panel that is not showing leaves Chat alone.
  layout.selectRight('chat')
  layout.show(id, false)
  assert.deepEqual([layout.rightOpen, layout.rightActive], [true, 'chat'])
})

test('disabling a plugin while its panel shows falls back to Chat', () => {
  layout.register('plugin:a:one', 'right')
  layout.selectRight('plugin:a:one')
  layout.unregister('plugin:a:one')
  assert.equal(layout.rightActive, 'chat')
  assert.deepEqual(rail(), [])
})

test('the shell renders one right sidebar and a rail instead of right docks beside chat', () => {
  const app = read('../src/App.svelte')
  assert.match(app, /item\.visible && item\.side === 'left'/)
  assert.doesNotMatch(app, /docks\.filter\(item => item\.side === 'right'\)/)
  assert.match(app, /<nav class="right-rail" aria-label="Right sidebar">/)
  assert.doesNotMatch(app, /\{#if railPanels\.length\}/)
  assert.match(app, /title="Chat" aria-label="Chat" aria-pressed=\{chatOpen\}/)
  assert.match(app, /aria-pressed=\{layout\.rightOpen && visibleRightOrder\.includes\(item\.id\)\}/)
  assert.doesNotMatch(app.match(/\.right-rail[^]*?@media print/)[0], /border-radius: 50%/, 'no status dots on the rail')
  const chat = read('../src/lib/ai/BottomChat.svelte')
  assert.match(chat, /<div class="chat-view" data-chat-pane hidden=\{!open\} inert=\{!open\}>/)
  assert.match(chat, /hidden=\{!sidebarOpen\}/)
  const runtime = read('../src/lib/plugins/runtime.svelte.ts')
  assert.match(runtime, /(?:icon:|const defaultIcon =) optionalText\(panel\.icon, 40\) \|\| optionalText\(this\.list\.find/)
})

test('compact browser panels can be reopened without rewriting dock preferences', () => {
  const original = layout.active
  layout.setCompactPanels(true, true)
  assert.equal(layout.visible('files'), false)
  assert.equal(layout.rightOpen, false)
  layout.toggle('files')
  layout.toggleChat()
  assert.equal(layout.visible('files'), true)
  assert.equal(layout.rightOpen, true)
  layout.close('files')
  layout.toggleChat()
  layout.setCompactPanels(false, false)
  assert.equal(layout.active, original)
  assert.equal(layout.visible('files'), true)
  assert.equal(layout.rightOpen, true)
})

test('Appearance owns expanded dock sizes across resize, collapse and reset', async () => {
  const { appearance } = await server.ssrLoadModule('/src/lib/appearance/index.svelte.ts')
  const width = id => layout.active.find(panel => panel.id === id).width
  appearance.set('files-width', 332)
  assert.equal(width('files'), 332)
  layout.close('files')
  layout.open('files')
  assert.equal(width('files'), 332)
  layout.resize('files', 299, false)
  assert.equal(width('files'), 299)
  assert.equal(appearance.value('files-width'), 332)
  layout.persist()
  assert.equal(appearance.value('files-width'), 299)
  layout.resize('files', 2000)
  assert.equal(appearance.value('files-width'), 480)
  layout.resize('files', 50)
  assert.equal(appearance.value('files-width'), 200)
  appearance.reset('files-width')
  assert.equal(width('files'), 244)
  layout.register('plugin:demo:panel', 'left')
  layout.resize('plugin:demo:panel', 360)
  assert.equal(width('plugin:demo:panel'), 360)
  assert.equal(width('files'), 244)
  layout.unregister('plugin:demo:panel')
})

test('previous sidebar preferences import built-in dimensions and dormant plugin dock widths', async () => {
  const { legacyLayoutValues, pluginWidthId } = await server.ssrLoadModule('/src/lib/appearance/layout.ts')
  const original = globalThis.localStorage
  const data = {
    'edzet.workspace-layout': JSON.stringify({ version: 1, active: [
      { id: 'files', width: 275 }, { id: 'outline', width: 224 },
      { id: 'plugin:demo:panel', width: 398 }, { id: 'dictionary', width: 351 },
    ] }),
    'edzet.chat.width': '445',
    'edzet.browser.side-pane-width': '500',
    'edzet.browser.comments-width': 'invalid',
  }
  try {
    globalThis.localStorage = { getItem: key => data[key] ?? null }
    assert.deepEqual(legacyLayoutValues(), {
      'files-width': 275, 'dictionary-width': 351, 'chat-width': 445, 'browser-width': 500,
      [pluginWidthId('plugin:demo:panel')]: 398,
    })
  } finally {
    globalThis.localStorage = original
  }
})

test('individual plugin dock widths follow registration, docking, resize and reset', async () => {
  const { appearance } = await server.ssrLoadModule('/src/lib/appearance/index.svelte.ts')
  const { pluginWidthId } = await server.ssrLoadModule('/src/lib/appearance/layout.ts')
  const a = 'plugin:a-b:tools'
  const b = 'plugin:a:b-tools'
  const first = pluginWidthId(a)
  const second = pluginWidthId(b)
  const width = id => layout.active.find(panel => panel.id === id).width
  const present = id => appearance.controls.some(control => control.id === id)
  assert.notEqual(first, second)
  assert.notEqual(first, pluginWidthId('plugin:a_b:tools'))
  const longest = pluginWidthId('plugin:' + 'x'.repeat(64) + ':' + 'y'.repeat(64))
  assert.match(longest, /^plugin-dock-[a-z0-9-]+-width$/)
  assert.ok(longest.length <= 160)
  layout.register(a, 'left')
  layout.register(b, 'right')
  assert.ok(present(first))
  assert.ok(!present(second))
  layout.move(b, 'left')
  appearance.set(first, 315)
  layout.resize(b, 366)
  assert.equal(width(a), 315)
  assert.equal(width(b), 366)
  assert.equal(appearance.value(second), 366)
  layout.move(a, 'right')
  assert.ok(!present(first))
  layout.move(a, 'left')
  assert.equal(width(a), 315)
  layout.unregister(a)
  assert.ok(!present(first))
  layout.register(a)
  assert.equal(width(a), 315)
  appearance.reset(first)
  assert.equal(width(a), 264)
  assert.equal(width(b), 366)
  layout.unregister(b)
  appearance.reset()
  layout.register(b)
  assert.equal(width(b), 264)
  layout.unregister(a)
  layout.unregister(b)
})

test('History, Export and Appearance share a resizable slot independently of Files and Citations', () => {
  layout.open('files')
  layout.open('citations')
  const docks = layout.active
  try {
    layout.selectTool('history')
    assert.equal(layout.tool, 'history')
    layout.resize('tools', 350, false)
    assert.equal(layout.toolWidth, 350)
    layout.persist()
    layout.selectTool('export')
    assert.deepEqual([layout.tool, layout.toolWidth], ['export', 350])
    assert.equal(layout.visible('files'), true)
    assert.equal(layout.visible('citations'), true)
    layout.selectTool('appearance')
    assert.equal(layout.tool, 'appearance')
    layout.selectTool('appearance')
    assert.deepEqual([layout.tool, layout.toolWidth], [null, 0])
    assert.deepEqual(layout.active, docks)
  } finally {
    layout.selectTool(null)
    layout.resize('tools', 320)
    layout.close('citations')
  }
})
