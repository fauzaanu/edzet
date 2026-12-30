// Headless unit tests for Dynamic 2D Panel Tiling & Vertical Stacking:
// left vertical stacking (panels + workspace tools), center Document <-> Browser horizontal/vertical split & swap,
// right multi-panel vertical stacking, ratio clamping/resets, v1->v2 persistence migration, and compact mode preservation.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
const storage = new Map()
globalThis.localStorage ??= {
  getItem: key => storage.get(key) ?? null,
  setItem: (key, value) => storage.set(key, String(value)),
  removeItem: key => storage.delete(key),
}

let server, layoutMod, layout

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-layout-2d', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    plugins: [],
  })
  layoutMod = await server.ssrLoadModule('/src/lib/stores/layout.svelte.ts')
  layout = layoutMod.layout
})

after(() => server?.close())

beforeEach(() => {
  for (const panel of layout.active.filter(panel => panel.id.startsWith('plugin:'))) layout.unregister(panel.id)
  layout.dock('files', 'left')
  layout.open('files')
  layout.dock('outline', 'right')
  layout.dock('dictionary', 'right')
  layout.dock('citations', 'right')
  layout.close('outline')
  layout.close('dictionary')
  layout.close('citations')
  layout.unstackLeft('files')
  layout.unstackLeft('tools')
  layout.selectTool(null)
  layout.setCenterSplitOrientation('horizontal')
  if (layout.centerSplitSwapped) layout.swapCenterSplit()
  layout.resetCenterSplitRatio()
  layout.setCompactPanels(false, false)
  layout.rightActive = 'chat'
  layout.rightOpen = true
  layout.enableDictionaryRail()
  layout.setCitationsRail(true)
})

test('parseStoredLayout migrates v1 layouts cleanly to v2 defaults', () => {
  const { parseStoredLayout } = layoutMod
  const v1 = JSON.stringify({
    version: 1,
    active: [
      { id: 'files', side: 'left', width: 280, visible: true },
      { id: 'outline', side: 'left', width: 240, visible: true },
      { id: 'plugin:demo:notes', side: 'right', width: 300, visible: true },
    ],
  })
  const parsed = parseStoredLayout(v1)
  assert.equal(parsed.active.find(p => p.id === 'files')?.width, 280)
  assert.equal(parsed.active.find(p => p.id === 'outline')?.side, 'left')
  assert.equal(parsed.parked.get('plugin:demo:notes')?.side, 'right')
  assert.deepEqual(parsed.leftGroups, [])
  assert.equal(parsed.centerSplitOrientation, 'horizontal')
  assert.equal(parsed.centerSplitRatio, 0.5)
  assert.equal(parsed.centerSplitSwapped, false)
  assert.deepEqual(parsed.rightStack, ['chat'])
  assert.deepEqual(parsed.rightRatios, [1])
})

test('parseStoredLayout restores v2 2D stacks, center split, and clamps invalid ratios', () => {
  const { parseStoredLayout } = layoutMod
  const v2 = JSON.stringify({
    version: 2,
    active: [
      { id: 'files', side: 'left', width: 260, visible: true },
      { id: 'outline', side: 'left', width: 240, visible: true },
      { id: 'citations', side: 'right', width: 340, visible: true },
      { id: 'dictionary', side: 'right', width: 296, visible: false },
    ],
    leftGroups: [
      { items: ['files', 'tools'], ratios: [0.95, 0.05] },
      { items: ['files', 'outline'], ratios: [0.5, 0.5] }, // duplicate 'files' ignored -> <2 items dropped
    ],
    centerSplit: {
      orientation: 'vertical',
      ratio: 0.92,
      swapped: true,
    },
    rightStack: ['citations', 'chat', 'dictionary', 'citations'], // dictionary hidden + duplicate ignored
    rightRatios: [0.4, 0.6],
  })
  const parsed = parseStoredLayout(v2)
  assert.equal(parsed.leftGroups.length, 1)
  assert.deepEqual(parsed.leftGroups[0].items, ['files', 'tools'])
  assert.equal(parsed.leftGroups[0].ratios[0], 0.8)
  assert.equal(parsed.leftGroups[0].ratios[1], 0.2)
  assert.equal(parsed.centerSplitOrientation, 'vertical')
  assert.equal(parsed.centerSplitRatio, 0.8)
  assert.equal(parsed.centerSplitSwapped, true)
  assert.deepEqual(parsed.rightStack, ['citations', 'chat'])
  assert.deepEqual(parsed.rightRatios, [0.4, 0.6])

  // Damaged JSON falls back cleanly.
  const broken = parseStoredLayout('{not-json')
  assert.equal(broken.centerSplitOrientation, 'horizontal')
  assert.deepEqual(broken.rightStack, ['chat'])
})

test('left column vertical stacking supports Projects + workspace tools and arbitrary left panels', () => {
  layout.selectTool('export')
  assert.equal(layout.toolStacked, false)

  // Stack active workspace tool below Projects.
  layout.stackLeft('tools', 'files', 'bottom')
  assert.equal(layout.toolStacked, true)
  assert.equal(layout.isLeftStacked('files'), true)
  assert.equal(layout.isLeftStacked('tools'), true)

  const visibleLeft = layout.active.filter(p => p.side === 'left' && layout.visible(p.id))
  const cols = layout.leftColumns(visibleLeft)
  assert.equal(cols.length, 1)
  assert.equal(cols[0].slots.length, 2)
  assert.equal(cols[0].slots[0].kind, 'panel')
  assert.equal(cols[0].slots[1].kind, 'tool')
  assert.deepEqual(cols[0].ratios, [0.5, 0.5])

  // Adjust vertical ratio with clamping (0.2..0.8), preview vs persist, and reset.
  layout.setLeftSplitRatio('files', ['files', 'tools'], 0, 0.65, false)
  assert.deepEqual(layout.leftColumns(visibleLeft)[0].ratios, [0.65, 0.35])
  layout.setLeftSplitRatio('files', ['files', 'tools'], 0, 0.99, true)
  assert.deepEqual(layout.leftColumns(visibleLeft)[0].ratios, [0.8, 0.2])
  layout.resetLeftSplitRatio('files')
  assert.deepEqual(layout.leftColumns(visibleLeft)[0].ratios, [0.5, 0.5])

  // Reordering inside the vertical stack swaps slots and ratios.
  layout.moveLeftInStack('tools', -1)
  const swapped = layout.leftColumns(visibleLeft)
  assert.equal(swapped[0].slots[0].kind, 'tool')
  assert.equal(swapped[0].slots[1].kind, 'panel')

  // Closing the tool collapses the column back to 100% height for Projects.
  layout.selectTool(null)
  assert.equal(layout.toolStacked, false)
  const collapsed = layout.leftColumns(visibleLeft)
  assert.equal(collapsed.length, 1)
  assert.equal(collapsed[0].slots.length, 1)
  assert.deepEqual(collapsed[0].ratios, [1])

  // Reopening another tool restores the stacked placement; unstacking separates it back out.
  layout.selectTool('history')
  assert.equal(layout.toolStacked, true)
  layout.unstackLeft('tools')
  assert.equal(layout.toolStacked, false)

  // Stacking a right panel onto a left panel moves it to the left and stacks vertically.
  layout.stackLeft('outline', 'files', 'bottom')
  assert.equal(layout.isRight('outline'), false)
  assert.equal(layout.visible('outline'), true)
  const withOutline = layout.leftColumns(layout.active.filter(p => p.side === 'left' && layout.visible(p.id)))
  assert.equal(withOutline.length, 1)
  assert.equal(withOutline[0].slots.length, 2)
  assert.equal(withOutline[0].slots[0].kind === 'panel' && withOutline[0].slots[0].panel.id, 'files')
  assert.equal(withOutline[0].slots[1].kind === 'panel' && withOutline[0].slots[1].panel.id, 'outline')

  // Docking back to right automatically prunes the left stack group.
  layout.dock('outline', 'right')
  assert.equal(layout.isLeftStacked('files'), false)
})

test('center workspace split switches between horizontal and vertical, swaps panes, and clamps ratio', () => {
  assert.equal(layout.centerSplitOrientation, 'horizontal')
  assert.equal(layout.centerSplitSwapped, false)
  assert.equal(layout.centerSplitRatio, 0.5)

  layout.toggleCenterSplitOrientation()
  assert.equal(layout.centerSplitOrientation, 'vertical')

  layout.swapCenterSplit()
  assert.equal(layout.centerSplitSwapped, true)

  layout.setCenterSplitRatio(0.35, false)
  assert.equal(layout.centerSplitRatio, 0.35)
  layout.setCenterSplitRatio(0.05, true)
  assert.equal(layout.centerSplitRatio, 0.2)
  layout.setCenterSplitRatio(0.95, true)
  assert.equal(layout.centerSplitRatio, 0.8)

  layout.resetCenterSplitRatio()
  assert.equal(layout.centerSplitRatio, 0.5)

  const persisted = JSON.parse(localStorage.getItem('edzet.workspace-layout'))
  assert.equal(persisted.version, 2)
  assert.deepEqual(persisted.centerSplit, { orientation: 'vertical', ratio: 0.5, swapped: true })
})

test('right sidebar supports multi-panel vertical stacking, Shift+Click toggle, reordering, and clean collapse', () => {
  layout.register('plugin:notes:scratch', 'right', true)

  // Default: Chat only.
  assert.deepEqual(layout.rightStack, ['chat'])
  assert.equal(layout.isRightStacked, false)

  // Stack Citations -> places Citations above Chat by default!
  layout.toggleRightStack('citations')
  assert.deepEqual(layout.rightStack, ['citations', 'chat'])
  assert.deepEqual(layout.rightRatios, [0.5, 0.5])
  assert.equal(layout.isRightStacked, true)
  assert.equal(layout.visible('citations'), true)
  assert.equal(layout.isRightVisible('chat'), true)

  // Stack a 3rd panel (plugin panel) above Chat too.
  layout.stackRight('plugin:notes:scratch')
  assert.deepEqual(layout.rightStack, ['citations', 'plugin:notes:scratch', 'chat'])
  assert.equal(layout.rightRatios.length, 3)

  // Dragging splitter between slot 0 and slot 1 adjusts adjacent shares without altering slot 2.
  const chatShareBefore = layout.rightRatios[2]
  layout.setRightSplitRatio(0, 0.45, true)
  assert.ok(Math.abs(layout.rightRatios[2] - chatShareBefore) < 0.01)

  // Reordering moves a stacked panel cleanly.
  layout.moveRightView('citations', 1)
  assert.deepEqual(layout.rightStack, ['plugin:notes:scratch', 'citations', 'chat'])

  // Unregistering a stacked plugin removes only it and keeps remaining panels stacked cleanly.
  layout.unregister('plugin:notes:scratch')
  assert.deepEqual(layout.rightStack, ['citations', 'chat'])
  assert.deepEqual(layout.rightRatios, [0.5, 0.5])

  // Closing one stacked panel expands the remaining panel to 100% height!
  layout.closeRightView('citations')
  assert.deepEqual(layout.rightStack, ['chat'])
  assert.deepEqual(layout.rightRatios, [1])
  assert.equal(layout.rightOpen, true)
  assert.equal(layout.visible('citations'), false)

  // Normal selectRight replaces stack; soloRightView expands a stacked view.
  layout.stackRight('dictionary', 'top')
  assert.deepEqual(layout.rightStack, ['dictionary', 'chat'])
  layout.soloRightView('dictionary')
  assert.deepEqual(layout.rightStack, ['dictionary'])
  assert.deepEqual(layout.rightRatios, [1])

  // Compact panel mode preserves stacked right state cleanly across collapse and restore.
  layout.stackRight('chat', 'bottom')
  assert.deepEqual(layout.rightStack, ['dictionary', 'chat'])
  layout.setCompactPanels(true, true)
  assert.equal(layout.rightOpen, false)
  layout.setCompactPanels(false, false)
  assert.equal(layout.rightOpen, true)
  assert.deepEqual(layout.rightStack, ['dictionary', 'chat'])
})

test('2D splitters, drop preview, and BrowserSidePane orientation controls follow design system invariants', () => {
  const app = read('../src/App.svelte')
  const browserPane = read('../src/lib/browser/BrowserSidePane.svelte')
  const viewport = read('../src/lib/browser/BrowserViewport.svelte')
  const splitter = read('../src/lib/components/RowSplitter.svelte')

  assert.match(splitter, /role="separator"/)
  assert.match(splitter, /aria-orientation="horizontal"/)
  assert.match(splitter, /cursor: row-resize;/)
  assert.match(splitter, /ondblclick=\{onreset\}/)

  assert.match(browserPane, /Columns2/)
  assert.match(browserPane, /Rows2/)
  assert.match(browserPane, /store\.requestBoundsSync\(\)/)
  assert.match(viewport, /canvas-workspace/)

  assert.match(app, /class="drop-preview"/)
  assert.match(app, /background: var\(--selection\);/)
  assert.match(app, /border: 1\.5px solid var\(--chrome-bezel\);/)
  assert.match(app, /event\.shiftKey \? layout\.toggleRightStack\(/)
})
