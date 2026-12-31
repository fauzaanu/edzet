// Headless tests for Issue #173 Items #7 & #8 in BrowserViewport.svelte:
// - Cutout tracking avoids document.querySelectorAll when zero cutouts/toasts exist
// - Unrelated scroll subtrees (Chat, Projects, Editor) are ignored in O(1)
// - Direct Electron preload IPC fast-path updates native bounds immediately while
//   lazily debouncing Go syncBounds (~150ms) across rapid resize frames.
// Run with: npm test --prefix frontend
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'

let server
let viewportMod

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-browserViewportPerf', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    define: { __EDZET_VERSION__: '"0.7.1-test"' },
    plugins: [],
    optimizeDeps: { noDiscovery: true },
  })
  viewportMod = await server.ssrLoadModule('/src/lib/browser/BrowserViewport.svelte')
})

after(async () => {
  await server?.close()
})

function makeFakeElement({
  isCutout = false,
  isConnected = true,
  children = [],
  queryHits = [],
} = {}) {
  const el = {
    isConnected,
    childElementCount: children.length,
    _children: children,
    matches: (sel) => isCutout && sel.includes('data-browser-cutout'),
    contains: (node) => node === el || children.some((c) => c === node || c.contains?.(node)),
    querySelectorAll: () => queryHits,
  }
  return el
}

test('createCutoutTracker skips querySelectorAll when zero cutouts exist and tracks mounts/unmounts incrementally', () => {
  let rootQueryCount = 0
  const root = {
    matches: () => false,
    querySelectorAll: () => {
      rootQueryCount += 1
      return []
    },
  }

  const tracker = viewportMod.createCutoutTracker(() => root)
  tracker.syncFromRoot()
  assert.equal(rootQueryCount, 1, 'initial sync scans root once')
  assert.equal(tracker.count, 0)

  // Calling getConnectedCutouts 50 times with zero cutouts NEVER touches root.querySelectorAll!
  for (let i = 0; i < 50; i += 1) {
    assert.deepEqual(tracker.getConnectedCutouts(), [])
  }
  assert.equal(rootQueryCount, 1)

  // Unrelated DOM mutation (e.g. Chat streaming message node) does not change cutout set.
  const chatMsg = makeFakeElement({ isCutout: false })
  assert.equal(
    tracker.handleMutations([{ type: 'childList', addedNodes: [chatMsg], removedNodes: [] }]),
    false,
  )
  assert.equal(tracker.count, 0)

  // Mounting a plugin toast / browser cutout adds it incrementally.
  const toast = makeFakeElement({ isCutout: true })
  assert.equal(
    tracker.handleMutations([{ type: 'childList', addedNodes: [toast], removedNodes: [] }]),
    true,
  )
  assert.equal(tracker.count, 1)
  assert.deepEqual(tracker.getConnectedCutouts(), [toast])

  // Removing the toast clears it incrementally.
  assert.equal(
    tracker.handleMutations([{ type: 'childList', addedNodes: [], removedNodes: [toast] }]),
    true,
  )
  assert.equal(tracker.count, 0)
  assert.deepEqual(tracker.getConnectedCutouts(), [])

  // Attribute toggle adds and removes cutout cleanly.
  let hasAttr = true
  const attrTarget = {
    isConnected: true,
    matches: () => hasAttr,
  }
  assert.equal(tracker.handleMutations([{ type: 'attributes', target: attrTarget }]), true)
  assert.equal(tracker.count, 1)
  hasAttr = false
  assert.equal(tracker.handleMutations([{ type: 'attributes', target: attrTarget }]), true)
  assert.equal(tracker.count, 0)
})

test('isRelevantBrowserScrollTarget ignores unrelated scrollable panels and only triggers for ancestors or cutout containers', () => {
  const anchor = makeFakeElement()
  const workspaceScroll = makeFakeElement({ children: [anchor] })
  const chatPanel = makeFakeElement()
  const projectsSidebar = makeFakeElement()
  const toast = makeFakeElement({ isCutout: true })
  const toastContainer = makeFakeElement({ children: [toast] })

  const env = { window: {}, document: {}, documentElement: {}, body: {} }

  // Unrelated scroll targets are ignored when no cutouts exist.
  assert.equal(viewportMod.isRelevantBrowserScrollTarget(chatPanel, anchor, [], env), false)
  assert.equal(viewportMod.isRelevantBrowserScrollTarget(projectsSidebar, anchor, [], env), false)

  // Scrolling an ancestor of the browser anchor IS relevant.
  assert.equal(viewportMod.isRelevantBrowserScrollTarget(workspaceScroll, anchor, [], env), true)
  assert.equal(viewportMod.isRelevantBrowserScrollTarget(env.window, anchor, [], env), true)

  // Scrolling a container holding a mounted cutout IS relevant, while unrelated chatPanel stays ignored.
  assert.equal(viewportMod.isRelevantBrowserScrollTarget(toastContainer, anchor, [toast], env), true)
  assert.equal(viewportMod.isRelevantBrowserScrollTarget(chatPanel, anchor, [toast], env), false)
})

test('createViewportBoundsDispatcher uses direct preload IPC immediately and debounces Go syncBounds cleanly', async () => {
  const directCalls = []
  const goCalls = []

  const dispatcher = viewportMod.createViewportBoundsDispatcher({
    getDirectSender: () => (rect, visible) => {
      directCalls.push({ rect, visible })
    },
    syncGoBounds: (rect) => {
      goCalls.push(rect)
    },
    goDebounceMs: 40,
  })

  try {
    // 20 rapid drag frames -> direct IPC updates immediately on every changed frame,
    // while Go syncBounds is coalesced to 1 lazy metadata sync after debounce!
    for (let i = 0; i < 20; i += 1) {
      dispatcher.push({ x: 240, y: 44, width: 700 + i, height: 600, dpr: 2, chrome: [] }, true)
    }
    assert.equal(directCalls.length, 20, 'direct preload IPC must fire immediately per changed frame')
    assert.equal(goCalls.length, 0, 'Go syncBounds must be debounced during active drag')

    // Repeated identical frame skips direct IPC too!
    dispatcher.push({ x: 240, y: 44, width: 719, height: 600, dpr: 2, chrome: [] }, true)
    assert.equal(directCalls.length, 20, 'identical bounds must be dirty-checked before direct IPC')

    await new Promise((resolve) => setTimeout(resolve, 65))
    assert.equal(goCalls.length, 1, 'Go syncBounds must coalesce 20 drag frames into 1 lazy sync')
    assert.equal(goCalls[0].width, 719)

    // After invalidating direct cache (e.g. tab switch), identical bounds re-emit to direct IPC without extra Go sync.
    dispatcher.invalidateDirectCache()
    dispatcher.push({ x: 240, y: 44, width: 719, height: 600, dpr: 2, chrome: [] }, true)
    assert.equal(directCalls.length, 21)
    await new Promise((resolve) => setTimeout(resolve, 65))
    assert.equal(goCalls.length, 1, 'unchanged Go rect must not trigger redundant Go sync')
  } finally {
    dispatcher.dispose()
  }

  // Fallback when direct preload IPC is unavailable calls Go syncBounds immediately.
  const fallbackGoCalls = []
  const fallbackDispatcher = viewportMod.createViewportBoundsDispatcher({
    getDirectSender: () => undefined,
    syncGoBounds: (rect) => {
      fallbackGoCalls.push(rect)
    },
    goDebounceMs: 40,
  })
  fallbackDispatcher.push({ x: 0, y: 0, width: 800, height: 600, dpr: 1, chrome: [] }, true)
  assert.equal(fallbackGoCalls.length, 1)
  fallbackDispatcher.dispose()
})
