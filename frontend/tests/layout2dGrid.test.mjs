// Headless unit tests for 4-Edge Panel Hosts (Left, Right, Bottom, Top), Dynamic 2D Panel Tiling,
// v1/v2 -> v3 persistence migration, and Multi-Monitor Detached Window state transitions.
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

let server, layoutMod, layout, detachedBridgeMod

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
  detachedBridgeMod = await server.ssrLoadModule('/src/lib/core/detachedBridge.ts')
  layout = layoutMod.layout
})

after(() => server?.close())

beforeEach(() => {
  for (const id of [...layout.dockedFileIds]) layout.closeFilePanel(id)
  for (const id of [...layout.detachedPanels]) layout.dockBack(id)
  for (const id of [...layout.bottomPanels]) layout.removeFromEdge(id, 'bottom')
  for (const id of [...layout.topPanels]) layout.removeFromEdge(id, 'top')
  for (const id of [...layout.leftExtras]) layout.removeLeftExtra(id)
  layout.resetEdgeHeight('bottom')
  layout.resetEdgeHeight('top')
  for (const panel of layout.active.filter(panel => panel.id.startsWith('plugin:'))) layout.unregister(panel.id)
  layout.dock('files', 'left')
  layout.open('files')
  layout.dock('usage', 'left')
  layout.close('usage')
  layout.dock('controls', 'left')
  layout.close('controls')
  layout.dock('outline', 'right')
  layout.dock('citations', 'right')
  layout.close('outline')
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
  layout.setCitationsRail(true)
})

test('parseStoredLayout migrates v1 layouts cleanly to v3 defaults', () => {
  const { parseStoredLayout, DEFAULT_BOTTOM_HOST_HEIGHT, DEFAULT_TOP_HOST_HEIGHT } = layoutMod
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
  assert.deepEqual(parsed.leftExtras, [])
  assert.equal(parsed.centerSplitOrientation, 'horizontal')
  assert.equal(parsed.centerSplitRatio, 0.5)
  assert.equal(parsed.centerSplitSwapped, false)
  assert.deepEqual(parsed.rightStack, ['chat'])
  assert.deepEqual(parsed.rightRatios, [1])
  assert.deepEqual(parsed.bottomPanels, [])
  assert.deepEqual(parsed.bottomRatios, [])
  assert.equal(parsed.bottomHeight, DEFAULT_BOTTOM_HOST_HEIGHT)
  assert.deepEqual(parsed.topPanels, [])
  assert.deepEqual(parsed.topRatios, [])
  assert.equal(parsed.topHeight, DEFAULT_TOP_HOST_HEIGHT)
})

test('parseStoredLayout migrates v2 layouts to v3 and parses v3 bottom/top hosts with ratio & height clamping', () => {
  const { parseStoredLayout, MIN_EDGE_HOST_HEIGHT, DEFAULT_BOTTOM_HOST_HEIGHT, DEFAULT_TOP_HOST_HEIGHT } = layoutMod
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
  const parsedV2 = parseStoredLayout(v2)
  assert.equal(parsedV2.leftGroups.length, 1)
  assert.deepEqual(parsedV2.leftGroups[0].items, ['files', 'tools'])
  assert.equal(parsedV2.leftGroups[0].ratios[0], 0.8)
  assert.equal(parsedV2.leftGroups[0].ratios[1], 0.2)
  assert.equal(parsedV2.centerSplitOrientation, 'vertical')
  assert.equal(parsedV2.centerSplitRatio, 0.8)
  assert.equal(parsedV2.centerSplitSwapped, true)
  assert.deepEqual(parsedV2.rightStack, ['citations', 'chat'])
  assert.deepEqual(parsedV2.rightRatios, [0.4, 0.6])
  assert.deepEqual(parsedV2.bottomPanels, [])
  assert.equal(parsedV2.bottomHeight, DEFAULT_BOTTOM_HOST_HEIGHT)
  assert.deepEqual(parsedV2.topPanels, [])
  assert.equal(parsedV2.topHeight, DEFAULT_TOP_HOST_HEIGHT)

  // v3 restores bottomHost, topHost, leftExtras, deduplicates across zones, and clamps heights/ratios.
  const v3 = JSON.stringify({
    version: 3,
    active: [
      { id: 'files', side: 'left', width: 244, visible: true },
      { id: 'outline', side: 'right', width: 224, visible: true },
      { id: 'citations', side: 'right', width: 340, visible: true },
      { id: 'dictionary', side: 'right', width: 296, visible: false },
    ],
    leftGroups: [],
    leftExtras: ['chat', 'browser'], // 'browser' already claimed by bottomHost below -> dropped
    centerSplit: { orientation: 'horizontal', ratio: 0.5, swapped: false },
    rightStack: ['citations', 'history'],
    rightRatios: [0.5, 0.5],
    bottomHost: {
      panels: ['browser', 'history', 'invalid-panel', 'browser'],
      ratios: [0.95, 0.05],
      height: 50, // below MIN_EDGE_HOST_HEIGHT -> clamped up
    },
    topHost: {
      panels: ['outline', 'browser', 'export'], // 'browser' already in bottomHost -> dropped
      ratios: [0.3, 0.7],
      height: 9999, // above 55% cap -> clamped down
    },
  })
  const parsedV3 = parseStoredLayout(v3)
  assert.deepEqual(parsedV3.bottomPanels, ['browser', 'history'])
  assert.deepEqual(parsedV3.bottomRatios, [0.8, 0.2])
  assert.equal(parsedV3.bottomHeight, MIN_EDGE_HOST_HEIGHT)
  assert.deepEqual(parsedV3.topPanels, ['outline', 'export'])
  assert.deepEqual(parsedV3.topRatios, [0.3, 0.7])
  assert.equal(parsedV3.topHeight, 550) // 55% of default 1000px fallback
  assert.deepEqual(parsedV3.leftExtras, ['chat'])
  assert.deepEqual(parsedV3.rightStack, ['citations']) // 'history' claimed by bottomHost

  // Damaged JSON falls back cleanly.
  const broken = parseStoredLayout('{not-json')
  assert.equal(broken.centerSplitOrientation, 'horizontal')
  assert.deepEqual(broken.rightStack, ['chat'])
  assert.deepEqual(broken.bottomPanels, [])
  assert.deepEqual(broken.topPanels, [])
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
  assert.equal(persisted.version, 3)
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
  const dictionary = 'plugin:dhivehi-thaana:dictionary'
  layout.register(dictionary, 'right', false)
  layout.stackRight(dictionary, 'top')
  assert.deepEqual(layout.rightStack, [dictionary, 'chat'])
  layout.soloRightView(dictionary)
  assert.deepEqual(layout.rightStack, [dictionary])
  assert.deepEqual(layout.rightRatios, [1])

  // Compact panel mode preserves stacked right state cleanly across collapse and restore.
  layout.stackRight('chat', 'bottom')
  assert.deepEqual(layout.rightStack, [dictionary, 'chat'])
  layout.setCompactPanels(true, true)
  assert.equal(layout.rightOpen, false)
  layout.setCompactPanels(false, false)
  assert.equal(layout.rightOpen, true)
  assert.deepEqual(layout.rightStack, [dictionary, 'chat'])
})

test('Bottom and Top edge panel hosts support multi-panel horizontal splitting, reordering, height clamping, and 4-edge docking', () => {
  const { MIN_EDGE_HOST_HEIGHT, DEFAULT_BOTTOM_HOST_HEIGHT, DEFAULT_TOP_HOST_HEIGHT } = layoutMod
  layout.register('plugin:demo:terminal', 'right', false)

  // Dock Browser and History side-by-side in the Bottom host.
  layout.dockToEdge('browser', 'bottom')
  layout.dockToEdge('history', 'bottom')
  assert.deepEqual(layout.bottomPanels, ['browser', 'history'])
  assert.deepEqual(layout.bottomRatios, [0.5, 0.5])
  assert.equal(layout.edgeZoneOf('browser'), 'bottom')
  assert.equal(layout.panelZone('history'), 'bottom')

  // Dock a 3rd plugin panel into the Bottom host and resize horizontal col-resize splitters.
  layout.dockToEdge('plugin:demo:terminal', 'bottom')
  assert.deepEqual(layout.bottomPanels, ['browser', 'history', 'plugin:demo:terminal'])
  assert.equal(layout.visible('plugin:demo:terminal'), true)
  assert.equal(layout.isRight('plugin:demo:terminal'), false)

  const thirdShareBefore = layout.bottomRatios[2]
  layout.setEdgeSplitRatio('bottom', 0, 0.44, false)
  assert.equal(layout.bottomRatios[0], 0.44)
  layout.setEdgeSplitRatio('bottom', 0, 0.42, true)
  assert.ok(Math.abs(layout.bottomRatios[2] - thirdShareBefore) < 0.01)

  // Reorder horizontally inside the Bottom host.
  layout.moveInEdge('bottom', 'history', -1)
  assert.deepEqual(layout.bottomPanels, ['history', 'browser', 'plugin:demo:terminal'])

  // Reset horizontal ratios back to equal shares.
  layout.resetEdgeSplitRatios('bottom')
  assert.equal(layout.bottomRatios.length, 3)

  // Bottom host height resizing & clamping (180px..55% of viewport).
  layout.setEdgeHeight('bottom', 320, 900, false)
  assert.equal(layout.bottomHeight, 320)
  layout.setEdgeHeight('bottom', 40, 900, true)
  assert.equal(layout.bottomHeight, MIN_EDGE_HOST_HEIGHT)
  layout.setEdgeHeight('bottom', 900, 900, true)
  assert.equal(layout.bottomHeight, Math.round(900 * 0.55))
  layout.resetEdgeHeight('bottom')
  assert.equal(layout.bottomHeight, DEFAULT_BOTTOM_HOST_HEIGHT)

  // Dock Outline and Export into the Top host; moving a panel from bottom -> top removes it from bottom cleanly.
  layout.dockPanel('outline', 'top')
  layout.dockPanel('browser', 'top')
  assert.deepEqual(layout.topPanels, ['outline', 'browser'])
  assert.deepEqual(layout.topRatios, [0.5, 0.5])
  assert.deepEqual(layout.bottomPanels, ['history', 'plugin:demo:terminal'])
  assert.equal(layout.edgeZoneOf('browser'), 'top')

  layout.setEdgeHeight('top', 240, 800, true)
  assert.equal(layout.topHeight, 240)
  layout.setEdgeHeight('top', 700, 800, true)
  assert.equal(layout.topHeight, Math.round(800 * 0.55))
  layout.resetEdgeHeight('top')
  assert.equal(layout.topHeight, DEFAULT_TOP_HOST_HEIGHT)

  // Persist verifies v3 payload includes bottomHost & topHost.
  const persisted = JSON.parse(localStorage.getItem('edzet.workspace-layout'))
  assert.equal(persisted.version, 3)
  assert.deepEqual(persisted.bottomHost.panels, ['history', 'plugin:demo:terminal'])
  assert.deepEqual(persisted.topHost.panels, ['outline', 'browser'])

  // Removing a panel from an edge host collapses remaining ratios cleanly.
  layout.removeFromEdge('outline', 'top')
  assert.deepEqual(layout.topPanels, ['browser'])
  assert.deepEqual(layout.topRatios, [1])
  assert.equal(layout.visible('outline'), false)
})

test('detachPanel, dockBack, and syncDetachedPanels preserve return zones and bridge calls', async () => {
  // Detach Chat from right sidebar -> removes from main window and remembers 'right'.
  layout.detachPanel('chat')
  assert.equal(layout.isDetached('chat'), true)
  assert.deepEqual(layout.detachedPanels, ['chat'])
  assert.equal(layout.isRightVisible('chat'), false)
  assert.equal(layout.panelZone('chat'), 'detached')

  // Detach Citations from bottom host -> remembers 'bottom'.
  layout.dockToEdge('citations', 'bottom')
  assert.deepEqual(layout.bottomPanels, ['citations'])
  layout.detachPanel('citations')
  assert.equal(layout.isDetached('citations'), true)
  assert.deepEqual(layout.bottomPanels, [])
  assert.equal(layout.visible('citations'), false)

  // Dock Citations back -> restores cleanly into bottom host!
  layout.dockBack('citations')
  assert.equal(layout.isDetached('citations'), false)
  assert.deepEqual(layout.bottomPanels, ['citations'])
  assert.equal(layout.visible('citations'), true)

  // Dock Chat back -> restores cleanly into right sidebar!
  layout.dockBack('chat')
  assert.equal(layout.isDetached('chat'), false)
  assert.equal(layout.isRightVisible('chat'), true)

  // syncDetachedPanels reconciles with Electron main process list.
  layout.syncDetachedPanels(['browser', 'history'])
  assert.deepEqual(layout.detachedPanels, ['browser', 'history'])
  layout.syncDetachedPanels(['history'])
  assert.deepEqual(layout.detachedPanels, ['history'])
  assert.equal(layout.isDetached('browser'), false)

  // Verify detachedBridge with injected mock Electron bridge (headless testing path).
  const calls = []
  let listener = null
  globalThis.__edzetElectron = {
    platform: 'darwin',
    openDetachedPanel: async (panelId, title) => {
      calls.push({ fn: 'open', panelId, title })
      return { ok: true, panelId, focused: false, detachedPanels: [panelId] }
    },
    dockPanelBack: async (panelId) => {
      calls.push({ fn: 'dockBack', panelId })
      return { ok: true, panelId, detachedPanels: [] }
    },
    listDetachedPanels: async () => ['chat'],
    onDetachedPanelChanged: (cb) => {
      listener = cb
      return () => { listener = null }
    },
  }
  try {
    assert.equal(detachedBridgeMod.hasDetachedWindowBridge(), true)
    assert.equal(detachedBridgeMod.getDetachedPanelParam('?detachedPanel=citations'), 'citations')
    assert.equal(detachedBridgeMod.getDetachedPanelParam('?detachedPanel=../evil'), null)
    const opened = await detachedBridgeMod.openDetachedPanelWindow('citations', 'Citations')
    assert.equal(opened.ok, true)
    assert.deepEqual(opened.detachedPanels, ['citations'])
    const listed = await detachedBridgeMod.listDetachedPanelWindows()
    assert.deepEqual(listed, ['chat'])

    const received = []
    const unsub = detachedBridgeMod.subscribeDetachedPanelChanges(ev => received.push(ev))
    listener?.({ panelId: 'citations', action: 'closed', detachedPanels: [] })
    assert.equal(received.length, 1)
    assert.equal(received[0].panelId, 'citations')
    unsub()

    const docked = await detachedBridgeMod.dockDetachedPanelBack('citations')
    assert.equal(docked.ok, true)
    assert.equal(calls.length, 2)
  } finally {
    delete globalThis.__edzetElectron
  }
})

test('4-edge panel hosts, splitters, drop preview, and DetachedPanelShell follow design system invariants', () => {
  const app = read('../src/App.svelte')
  const browserPane = read('../src/lib/browser/BrowserSidePane.svelte')
  const viewport = read('../src/lib/browser/BrowserViewport.svelte')
  const splitter = read('../src/lib/components/RowSplitter.svelte')
  const colSplitter = read('../src/lib/components/ColSplitter.svelte')
  const edgeHost = read('../src/lib/components/EdgePanelHost.svelte')
  const detachedShell = read('../src/lib/components/DetachedPanelShell.svelte')
  const layoutMenu = read('../src/lib/components/PanelLayoutMenu.svelte')

  assert.match(splitter, /role="separator"/)
  assert.match(splitter, /aria-orientation="horizontal"/)
  assert.match(splitter, /cursor: row-resize;/)
  assert.match(splitter, /ondblclick=\{onreset\}/)

  assert.match(colSplitter, /role="separator"/)
  assert.match(colSplitter, /aria-orientation="vertical"/)
  assert.match(colSplitter, /cursor: col-resize;/)
  assert.match(colSplitter, /ondblclick=\{onreset\}/)

  assert.match(edgeHost, /<PanelFrame \/>/)
  assert.match(edgeHost, /block-size: var\(--h-workspace-header\);/)
  assert.match(edgeHost, /cursor: row-resize;/)
  assert.match(edgeHost, /<ColSplitter/)

  assert.match(detachedShell, /<PanelFrame \/>/)
  assert.match(detachedShell, /Dock back/)
  assert.match(detachedShell, /dockDetachedPanelBack/)
  assert.match(detachedShell, /padding-inline-start: 78px;/)

  assert.match(layoutMenu, /PictureInPicture2/)
  assert.match(layoutMenu, /PanelBottom/)
  assert.match(layoutMenu, /PanelTop/)

  assert.match(browserPane, /Columns2/)
  assert.match(browserPane, /Rows2/)
  assert.match(browserPane, /store\.requestBoundsSync\(\)/)
  assert.match(viewport, /canvas-workspace/)

  assert.match(app, /class="drop-preview"/)
  assert.match(app, /background: var\(--selection\);/)
  assert.match(app, /border: 1\.5px solid var\(--chrome-bezel\);/)
  assert.match(app, /label: 'Dock to bottom'/)
  assert.match(app, /label: 'Dock to top'/)
  assert.match(app, /label: 'Pop out to window'/)
})

test('usage and controls panels support 4-edge docking, stacking, detaching, and persistence migration', () => {
  const { parseStoredLayout, isBuiltinPanel, isDetachablePanelId } = layoutMod

  assert.equal(isBuiltinPanel('usage'), true)
  assert.equal(isBuiltinPanel('controls'), true)
  assert.equal(isDetachablePanelId('usage'), true)
  assert.equal(isDetachablePanelId('controls'), true)

  // Legacy v1 layout missing usage/controls still migrates cleanly with defaults appended
  const migrated = parseStoredLayout(JSON.stringify({
    version: 1,
    active: [{ id: 'files', side: 'left', width: 250, visible: true }],
  }))
  assert.equal(migrated.active.find(p => p.id === 'usage')?.side, 'left')
  assert.equal(migrated.active.find(p => p.id === 'usage')?.visible, false)
  assert.equal(migrated.active.find(p => p.id === 'controls')?.side, 'left')
  assert.equal(migrated.active.find(p => p.id === 'controls')?.visible, false)

  // 4-edge docking for usage
  layout.open('usage')
  assert.equal(layout.visible('usage'), true)
  assert.equal(layout.panelZone('usage'), 'left')

  // Stacking usage vertically under Projects in the left column
  layout.stackLeft('usage', 'files', 'bottom')
  const cols = layout.leftColumns(layout.active.filter(p => p.side === 'left' && layout.visible(p.id)))
  assert.equal(cols.length, 1)
  assert.deepEqual(cols[0].slots.map(s => s.kind === 'panel' ? s.panel.id : 'tools'), ['files', 'usage'])

  // Dock usage to right, bottom, top, and detach
  layout.dockPanel('usage', 'right')
  assert.equal(layout.panelZone('usage'), 'right')
  assert.equal(layout.visible('usage'), true)

  layout.dockPanel('usage', 'bottom')
  assert.equal(layout.panelZone('usage'), 'bottom')
  assert.ok(layout.bottomPanels.includes('usage'))

  layout.dockPanel('usage', 'top')
  assert.equal(layout.panelZone('usage'), 'top')
  assert.ok(layout.topPanels.includes('usage'))
  assert.equal(layout.bottomPanels.includes('usage'), false)

  layout.detachPanel('usage')
  assert.equal(layout.isDetached('usage'), true)
  assert.equal(layout.panelZone('usage'), 'detached')
  layout.dockBack('usage')
  assert.equal(layout.isDetached('usage'), false)
  assert.equal(layout.panelZone('usage'), 'top')

  // Controls panel 4-edge docking & stacking
  layout.open('controls')
  assert.equal(layout.visible('controls'), true)
  layout.dockPanel('controls', 'right')
  assert.equal(layout.panelZone('controls'), 'right')
  layout.stackRight('controls', 'bottom')
  assert.ok(layout.rightStack.includes('controls'))
  layout.dockPanel('controls', 'bottom')
  assert.ok(layout.bottomPanels.includes('controls'))
  layout.detachPanel('controls')
  assert.equal(layout.isDetached('controls'), true)
  layout.dockBack('controls', 'left')
  assert.equal(layout.panelZone('controls'), 'left')
  assert.equal(layout.visible('controls'), true)

  // Persistence round-trip in v3
  const saved = storage.get('edzet.workspace-layout')
  const parsed = parseStoredLayout(saved)
  assert.ok(parsed.topPanels.includes('usage'))
  assert.equal(parsed.active.find(p => p.id === 'controls')?.side, 'left')
  assert.equal(parsed.active.find(p => p.id === 'controls')?.visible, true)
})

test('browser panel supports full 4-edge docking, vertical stacking in left & right, detach, and v3 persistence round-trip', () => {
  const { parseStoredLayout, isDetachablePanelId } = layoutMod
  assert.equal(isDetachablePanelId('browser'), true)

  // 1. Stack Browser vertically above Chat in the right sidebar (e.g. YouTube above Chat).
  layout.stackRight('browser', 'top', 'chat')
  assert.equal(layout.panelZone('browser'), 'right')
  assert.deepEqual(layout.rightStack, ['browser', 'chat'])
  assert.deepEqual(layout.rightRatios, [0.5, 0.5])
  assert.equal(layout.isRightStacked, true)

  // Persist & round-trip rightStack with browser + chat.
  let parsed = parseStoredLayout(storage.get('edzet.workspace-layout'))
  assert.deepEqual(parsed.rightStack, ['browser', 'chat'])
  assert.deepEqual(parsed.rightRatios, [0.5, 0.5])

  // Reorder inside right stack and verify ratio swap.
  layout.moveRightView('browser', 1)
  assert.deepEqual(layout.rightStack, ['chat', 'browser'])

  // 2. Stack Browser vertically below Projects in the left sidebar.
  layout.stackLeft('browser', 'files', 'bottom')
  assert.equal(layout.panelZone('browser'), 'left')
  assert.ok(layout.leftExtras.includes('browser'))
  assert.equal(layout.browserLeftStacked, true)
  assert.equal(layout.isLeftStacked('browser'), true)
  assert.equal(layout.rightStack.includes('browser'), false)

  const leftCols = layout.leftColumns(layout.active.filter(p => p.side === 'left' && layout.visible(p.id)))
  assert.equal(leftCols.length, 1)
  assert.deepEqual(
    leftCols[0].slots.map(s => s.kind === 'panel' ? s.panel.id : s.kind),
    ['files', 'browser'],
  )

  // Persist & round-trip leftGroups containing browser.
  parsed = parseStoredLayout(storage.get('edzet.workspace-layout'))
  assert.ok(parsed.leftExtras.includes('browser'))
  assert.equal(parsed.leftGroups.length, 1)
  assert.deepEqual(parsed.leftGroups[0].items, ['files', 'browser'])

  // Unstacking Browser in left keeps it docked on the left as its own column.
  layout.unstackLeft('browser')
  assert.equal(layout.browserLeftStacked, false)
  assert.equal(layout.panelZone('browser'), 'left')

  // 3. Dock Browser to Top and Bottom horizontal hosts.
  layout.dockPanel('browser', 'top')
  assert.equal(layout.panelZone('browser'), 'top')
  assert.deepEqual(layout.topPanels, ['browser'])
  assert.equal(layout.leftExtras.includes('browser'), false)

  parsed = parseStoredLayout(storage.get('edzet.workspace-layout'))
  assert.deepEqual(parsed.topPanels, ['browser'])

  layout.dockPanel('browser', 'bottom')
  assert.equal(layout.panelZone('browser'), 'bottom')
  assert.deepEqual(layout.bottomPanels, ['browser'])
  assert.deepEqual(layout.topPanels, [])

  // 4. Detach Browser to its own window and dock back cleanly to previous host ('bottom').
  layout.detachPanel('browser')
  assert.equal(layout.isDetached('browser'), true)
  assert.equal(layout.panelZone('browser'), 'detached')
  assert.deepEqual(layout.bottomPanels, [])

  layout.dockBack('browser')
  assert.equal(layout.isDetached('browser'), false)
  assert.equal(layout.panelZone('browser'), 'bottom')
  assert.deepEqual(layout.bottomPanels, ['browser'])

  // 5. closeBrowserPanel clears Browser from whichever host contains it.
  layout.closeBrowserPanel()
  assert.equal(layout.panelZone('browser'), null)
  assert.deepEqual(layout.bottomPanels, [])
})

test('Browser 4-edge single-viewport guard, workspace layout menu, and right-stack self-header wiring', () => {
  const app = read('../src/App.svelte')
  const chat = read('../src/lib/ai/BottomChat.svelte')
  const toolbar = read('../src/lib/browser/BrowserToolbar.svelte')
  const workspace = read('../src/lib/browser/BrowserWorkspace.svelte')

  assert.match(app, /const activeBrowserSurface = \$derived\.by/)
  assert.match(app, /activeBrowserSurface === 'right'/)
  assert.match(app, /activeBrowserSurface === 'left'/)
  assert.match(app, /activeBrowserSurface === hostEdge/)
  assert.match(app, /Stack above Chat/)
  assert.match(app, /Expand to Main Workspace/)
  assert.match(chat, /const selfHeader = item\.id === 'browser'/)
  assert.match(chat, /const selfHeader = singleRightId === 'browser'/)
  assert.match(toolbar, /<PanelLayoutMenu/)
  assert.match(workspace, /BrowserExtensionsPanel/)
})

test('dynamic file:<docId> panels support all 4 edges, stacking with Chat and Projects, detaching, v3 persistence, and pruning', () => {
  const {
    FILE_PANEL_PREFIX,
    filePanelId,
    isFilePanelId,
    filePanelDocId,
    isPanelId,
    isDetachablePanelId,
    parseStoredLayout,
  } = layoutMod

  assert.equal(FILE_PANEL_PREFIX, 'file:')
  assert.equal(filePanelId('doc-alpha'), 'file:doc-alpha')
  assert.equal(isFilePanelId('file:doc-alpha'), true)
  assert.equal(isPanelId('file:doc-alpha'), true)
  assert.equal(isDetachablePanelId('file:doc-alpha'), true)
  assert.equal(filePanelDocId('file:doc-alpha'), 'doc-alpha')
  assert.equal(filePanelDocId('chat'), '')

  for (const bad of ['file:', 'file:../secret', 'file:/abs', 'file:trail/', 'file:has space', 'file:bad?x=1']) {
    assert.equal(isFilePanelId(bad), false, `expected reject for ${bad}`)
  }
  assert.throws(() => filePanelId('../bad'), /Invalid file panel document ID/i)

  // 1. Stack Document A above Chat in the right sidebar.
  const docA = layout.dockFileToPanel('doc-alpha', 'right', { stack: true })
  assert.equal(docA, 'file:doc-alpha')
  assert.equal(layout.panelZone(docA), 'right')
  assert.deepEqual(layout.rightStack, ['file:doc-alpha', 'chat'])
  assert.deepEqual(layout.rightRatios, [0.5, 0.5])
  assert.equal(layout.isFileDocked('doc-alpha'), true)
  assert.ok(layout.dockedFileIds.includes('file:doc-alpha'))

  // Persist & round-trip rightStack with file:<docId> + chat.
  let parsed = parseStoredLayout(storage.get('edzet.workspace-layout'))
  assert.deepEqual(parsed.rightStack, ['file:doc-alpha', 'chat'])
  assert.deepEqual(parsed.rightRatios, [0.5, 0.5])

  // 2. Dock Canvas B in the bottom host and Sheet C in the top host simultaneously.
  const canvasB = layout.dockFileToPanel('canvas-beta', 'bottom')
  const sheetC = layout.dockFileToPanel('sheet-gamma', 'top')
  assert.equal(layout.panelZone(canvasB), 'bottom')
  assert.deepEqual(layout.bottomPanels, ['file:canvas-beta'])
  assert.equal(layout.panelZone(sheetC), 'top')
  assert.deepEqual(layout.topPanels, ['file:sheet-gamma'])

  parsed = parseStoredLayout(storage.get('edzet.workspace-layout'))
  assert.deepEqual(parsed.bottomPanels, ['file:canvas-beta'])
  assert.deepEqual(parsed.topPanels, ['file:sheet-gamma'])

  // 3. Dock Deck D on the left, stacked vertically below Projects.
  const deckD = layout.dockFileToPanel('deck-delta', 'left', { stack: true })
  assert.equal(layout.panelZone(deckD), 'left')
  assert.equal(layout.visible(deckD), true)
  assert.equal(layout.isLeftStacked(deckD), true)

  const leftCols = layout.leftColumns(layout.active.filter(p => p.side === 'left' && layout.visible(p.id)))
  assert.equal(leftCols.length, 1)
  assert.deepEqual(
    leftCols[0].slots.map(s => (s.kind === 'panel' ? s.panel.id : s.kind)),
    ['files', 'file:deck-delta'],
  )

  parsed = parseStoredLayout(storage.get('edzet.workspace-layout'))
  assert.equal(parsed.leftGroups.length, 1)
  assert.deepEqual(parsed.leftGroups[0].items, ['files', 'file:deck-delta'])

  // 4. Detach Document A to a separate OS window and dock back cleanly to its previous zone ('right').
  layout.dockFileToPanel('doc-alpha', 'detached')
  assert.equal(layout.isDetached(docA), true)
  assert.equal(layout.panelZone(docA), 'detached')
  assert.deepEqual(layout.rightStack, ['chat'])
  assert.equal(detachedBridgeMod.getDetachedPanelParam('?detachedPanel=file:doc-alpha'), 'file:doc-alpha')

  layout.dockBack(docA)
  assert.equal(layout.isDetached(docA), false)
  assert.equal(layout.panelZone(docA), 'right')
  assert.equal(layout.isRightVisible(docA), true)

  // 5. Closing a file panel removes it completely and collapses remaining stack ratios cleanly.
  layout.closeFilePanel('canvas-beta')
  assert.equal(layout.isFileDocked('canvas-beta'), false)
  assert.deepEqual(layout.bottomPanels, [])
  assert.equal(layout.panelZone(canvasB), null)

  // 6. Pruning deleted documents closes only stale file panels and preserves live ones.
  const pruned = layout.pruneFilePanels(new Set(['doc-alpha', 'deck-delta']))
  assert.deepEqual(pruned, ['file:sheet-gamma'])
  assert.equal(layout.isFileDocked('sheet-gamma'), false)
  assert.equal(layout.isFileDocked('doc-alpha'), true)
  assert.equal(layout.isFileDocked('deck-delta'), true)

  // Clean close of remaining panels leaves dockedFileIds empty.
  layout.closeFilePanel('doc-alpha')
  layout.closeFilePanel('deck-delta')
  assert.deepEqual(layout.dockedFileIds, [])
})

test('Universal file-to-panel multitasking wires DockedFilePanel, main header menu, hosts, and Projects context menu', () => {
  const dockedFile = read('../src/lib/components/DockedFilePanel.svelte')
  const app = read('../src/App.svelte')
  const tree = read('../src/lib/components/DocumentTree.svelte')
  const edgeHost = read('../src/lib/components/EdgePanelHost.svelte')
  const chat = read('../src/lib/ai/BottomChat.svelte')
  const detachedShell = read('../src/lib/components/DetachedPanelShell.svelte')
  const dockPanel = read('../src/lib/components/DockPanel.svelte')

  assert.match(dockedFile, /<PanelFrame \/>/)
  assert.match(dockedFile, /<PanelLayoutMenu/)
  assert.match(dockedFile, /block-size: var\(--h-workspace-header\);/)
  assert.match(dockedFile, /Expand to Main Workspace/)
  assert.doesNotMatch(dockedFile, /stores\/editor\.svelte/, 'DockedFilePanel must never mutate the main editor singleton')

  assert.match(app, /Dock in Right Panel/)
  assert.match(app, /Stack in Right/)
  assert.match(app, /Dock in Left Panel/)
  assert.match(app, /Dock in Top Panel/)
  assert.match(app, /Dock in Bottom Panel/)
  assert.match(app, /Detach Window/)
  assert.match(app, /<DockedFilePanel/)
  assert.match(app, /runMainFileLayoutAction/)
  assert.match(app, /expandFileToMain/)

  assert.match(tree, /Open in Right Panel/)
  assert.match(tree, /Open in New Window/)
  assert.match(tree, /isDockedFile\?\.\(id\)/)

  assert.match(edgeHost, /isFilePanelId\(id\)/)
  assert.match(chat, /isFilePanelId\(item\.id\)/)
  assert.match(chat, /isFilePanelId\(singleRightId\)/)
  assert.match(detachedShell, /<DockedFilePanel/)
  assert.match(dockPanel, /selfHeader/)
})

test('left rail selects solo, stacks, preserves ratios across collapse, and keeps file and extra hosts', () => {
  const columns = () => layout.leftColumns(layout.active.filter(p => layout.leftSlotVisible(p.id)))
  const ids = () => columns().map(col => col.slots.map(slot => slot.kind === 'panel' ? slot.panel.id : slot.kind))
  layout.selectLeft('usage')
  assert.deepEqual(ids(), [['usage']])
  layout.selectLeft('usage')
  assert.deepEqual(ids(), [])
  layout.selectLeft('files')
  layout.selectLeft('usage', true)
  assert.deepEqual(ids(), [['files', 'usage']])
  layout.setLeftSplitRatio('files', ['files', 'usage'], 0, 0.6, true)
  layout.setLeftOpen(false)
  assert.deepEqual(ids(), [])
  layout.setLeftOpen(true)
  assert.deepEqual(ids(), [['files', 'usage']])
  assert.deepEqual(columns()[0].ratios, [0.6, 0.4])
  layout.selectLeft('usage', true)
  assert.deepEqual(ids(), [['files']])
  layout.stackLeft('chat', 'files')
  assert.equal(layout.rightStack.includes('chat'), false)
  assert.equal(layout.rightOpen, false)
  layout.stackLeft('browser', 'chat')
  assert.deepEqual(ids(), [['files', 'chat', 'browser']])
  assert.deepEqual(layoutMod.parseStoredLayout(storage.get('edzet.workspace-layout')).leftGroups, layout.leftGroups)
  layout.selectLeft('files', true)
  assert.deepEqual(ids(), [['chat', 'browser']])
  layout.dockFileToPanel('reef', 'left')
  layout.selectLeft('chat')
  assert.deepEqual(ids(), [['chat']])
  assert.equal(layout.isFileDocked('reef'), true)
  layout.selectLeft('file:reef', true)
  assert.deepEqual(ids(), [['chat', 'file:reef']])
  layout.unstackLeft('file:reef')
  assert.equal(columns().length, 2)
  layout.dockPanel('chat', 'right')
  assert.equal(layout.leftGroupOf('chat'), undefined)
})

test('saved dictionaries stay parked until registered and leave no empty host on unload', () => {
  const key = 'plugin:dhivehi-thaana:dictionary'
  assert.equal(layoutMod.isBuiltinPanel('dictionary'), false)
  assert.equal(detachedBridgeMod.getDetachedPanelParam('?detachedPanel=dictionary'), key)
  for (const id of ['dictionary', key]) {
    const saved = { version: 3, active: [{ id, side: 'right', visible: true, width: 320 }], rightStack: [id] }
    const parsed = layoutMod.parseStoredLayout(JSON.stringify(saved))
    assert.deepEqual(parsed.rightStack, ['chat'])
    assert.equal(parsed.active.some(item => item.id === id || item.id === key), false)
    assert.equal(parsed.parked.get(key).width, 320)
    for (const zone of ['left', 'right', 'top', 'bottom']) {
      const placement = { ...saved, active: [{ ...saved.active[0], side: zone === 'left' ? 'left' : 'right' }],
        leftGroups: [{ items: ['files', id] }], [zone + 'Host']: { panels: [id] } }
      localStorage.setItem('edzet.workspace-layout', JSON.stringify(placement))
      const restored = new layout.constructor()
      assert.equal(restored.visible(key), false)
      assert.equal(restored.railPanels.some(panel => panel.id === key), false)
      restored.register(key, 'right', false)
      restored.open(key)
      assert.equal(restored.panelZone(key), zone)
      assert.equal(restored.visible(key), true)
      if (zone === 'left') assert.deepEqual(restored.leftGroups[0].items, ['files', key])
      restored.detachPanel(key)
      assert.equal(restored.isDetached(key), true)
      restored.dockBack(key)
      assert.equal(restored.panelZone(key), zone)
      restored.unregister(key)
      assert.equal(restored.visible(key), false)
      assert.equal(restored.edgeZoneOf(key), null)
      assert.deepEqual(restored.rightStack, ['chat'])
    }
  }
})
