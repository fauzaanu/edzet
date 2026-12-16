// Headless checks for the one full-height right sidebar: Chat, Outline and
// right-side plugin panels take turns in it, switched from the far-right rail.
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
  getItem: key => store.get(key) ?? null, setItem: (key, value) => store.set(key, String(value)), removeItem: key => store.delete(key),
}

let server, layout
before(async () => {
  server = await createServer({ cacheDir: fileURLToPath(new URL('../node_modules/.vite-right-sidebar', import.meta.url)), root, configFile: false,
    logLevel: 'silent', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true }, plugins: [svelte()] })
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
  assert.match(app, /aria-pressed=\{layout\.rightOpen && layout\.rightActive === item\.id\}/)
  assert.doesNotMatch(app.match(/\.right-rail[^]*?@media print/)[0], /border-radius: 50%/, 'no status dots on the rail')
  const chat = read('../src/lib/ai/BottomChat.svelte')
  assert.match(chat, /<div class="chat-view" hidden=\{!open\} inert=\{!open\}>/)
  assert.match(chat, /hidden=\{!sidebarOpen\}/)
  const runtime = read('../src/lib/plugins/runtime.svelte.ts')
  assert.match(runtime, /icon: optionalText\(panel\.icon, 40\) \|\| optionalText\(this\.list\.find/)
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
