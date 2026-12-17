// Headless checks for studio views (Plugins, Benchmark): one at a time, inside the
// main content area, with nothing else highlighted while one shows. Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import {
  closeAppearance, connectAppearance, openAppearance, itemCurrent, leavesStudioView, modeChange, modeSelected, studioViews, studioViewTitle, studioViewToggleId, toggleStudioView,
} from '../src/lib/studioView.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

test('studio views are mutually exclusive and toggle closed', () => {
  assert.equal(toggleStudioView(null, 'plugins'), 'plugins')
  assert.equal(toggleStudioView('plugins', 'plugins'), null)
  assert.equal(toggleStudioView('benchmark', 'plugins'), 'plugins')
  assert.equal(toggleStudioView('plugins', 'benchmark'), 'benchmark')
  assert.equal(toggleStudioView('benchmark', 'benchmark'), null)
})

test('every studio view has a title and a toggle to return focus to', () => {
  assert.equal(studioViewTitle('plugins'), 'Plugins')
  assert.equal(studioViewTitle('appearance'), 'Appearance')
  assert.equal(studioViewToggleId('appearance'), 'appearance-toggle')
  assert.equal(studioViewTitle('benchmark'), 'Benchmark')
  assert.equal(studioViewTitle(null), '')
  assert.equal(studioViewToggleId('plugins'), 'plugins-toggle')
  assert.equal(studioViewToggleId('benchmark'), 'benchmark-toggle')
  for (const view of Object.values(studioViews)) assert.ok(view.title && view.toggleId)
  assert.match(read('../src/lib/components/Masthead.svelte'), /id="appearance-toggle"[^>]*aria-pressed=\{studioView === 'appearance'\}/)
  assert.match(read('../src/lib/components/Masthead.svelte'), /id="plugins-toggle"[^>]*aria-pressed=\{studioView === 'plugins'\}/)
  assert.match(read('../src/lib/components/Masthead.svelte'), /id="benchmark-toggle"[^>]*aria-pressed=\{studioView === 'benchmark'\}/)
})

test('no mode tab or file row is highlighted while a studio view shows', () => {
  assert.equal(modeSelected(false, 'documents', 'documents'), true)
  assert.equal(modeSelected(false, 'documents', 'presentations'), false)
  for (const mode of ['documents', 'presentations', 'spreadsheets', 'plugin:tab']) assert.equal(modeSelected(true, mode, mode), false)
  assert.equal(itemCurrent(false, 'a', 'a'), true)
  assert.equal(itemCurrent(false, 'a', 'b'), false)
  assert.equal(itemCurrent(false, undefined, 'a'), false)
  assert.equal(itemCurrent(true, 'a', 'a'), false)
  const tree = read('../src/lib/components/DocumentTree.svelte')
  assert.doesNotMatch(tree, /const active = editor\.draft\?\.document\.id === document\.id/)
})

test('a mode tab or another item leaves the studio view', () => {
  // The mode already underneath still closes the view, without a mode change.
  assert.deepEqual(modeChange('documents', 'documents'), { view: null, switchMode: false })
  assert.deepEqual(modeChange('documents', 'spreadsheets'), { view: null, switchMode: true })
  assert.equal(leavesStudioView('a', 'b'), true)
  assert.equal(leavesStudioView(undefined, 'a'), true)
  // The open item reloading, or closing, leaves the view alone.
  assert.equal(leavesStudioView('a', 'a'), false)
  assert.equal(leavesStudioView('a', undefined), false)
  // A row click closes the view even for the item already open.
  assert.match(read('../src/lib/components/DocumentTree.svelte'), /async function select\(id: string\) \{\s*if \(studio\.switching\) return\s*onselectitem\?\.\(\)/)
})

test('studio views render in the canvas stage and never cover or disable the sidebars', () => {
  const app = read('../src/App.svelte')
  assert.doesNotMatch(app, /plugins-layer|pluginsOpen|let benchmarkOpen/)
  assert.match(app, /\.studio-stage \{ flex: 1; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column; background: var\(--frame\); \}/)
  assert.match(app, /<div class="dock-slot">/)
  assert.doesNotMatch(app, /class="(dock-slot|canvas-stage)" inert/)
  assert.doesNotMatch(app, /bind:offsetWidth=\{chatInlineSize\} inert/)
  // The open item stays mounted, hidden and inert, and its status strip steps aside.
  assert.match(app, /hidden=\{!!pluginTab \|\| !!studioView\} inert=\{!!pluginTab \|\| !!studioView\}/)
  assert.match(app, /\{#if editor\.draft && !pluginTab && !studioView\}/)
  assert.doesNotMatch(read('../src/lib/components/PluginsView.svelte'), /\.plugins-view \{\s*position: absolute/)
})

test('Appearance tool navigation awaits the mounted panel and detaches on teardown', async () => {
  const actions = []
  const detach = connectAppearance({
    async open(control) {
      await new Promise(resolve => setImmediate(resolve))
      actions.push(control)
    },
    async close() { actions.push('closed') },
  })
  try {
    await openAppearance('document-width')
    assert.deepEqual(actions, ['document-width'])
    await openAppearance('theme')
    await closeAppearance()
    assert.deepEqual(actions, ['document-width', 'theme', 'closed'])
  } finally {
    detach()
  }
  await assert.rejects(openAppearance(), /not ready/)
})
