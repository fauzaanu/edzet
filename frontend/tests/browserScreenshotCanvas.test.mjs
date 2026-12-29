// Headless tests for Browser screenshot-to-Canvas integration:
// - presence.ts & presence.svelte.ts live follow for edzet_browser_clip_to_canvas
// - canvas/codec.ts round-trip for CardTarget.selector and CardTarget.elementLabel
// - sendToCanvas dimensionsForImageCard aspect-ratio sizing
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: { getItem: () => null, setItem: () => undefined, removeItem: () => undefined },
})

const stubRuntimePlugin = {
  name: 'stub-edzet-runtime',
  enforce: 'pre',
  resolveId(id) {
    if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime'
  },
  load(id) {
    if (id === '\0edzet-runtime') {
      return `
        export class RuntimeError extends Error {}
        export const Call = { ByName: async () => [], RuntimeError }
        export class CancellablePromise extends Promise { cancel() {} }
        export const Browser = { OpenURL: async () => undefined }
        export const Clipboard = { SetText: async () => true, Text: async () => '' }
        export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
        export const isDesktopRuntime = () => false`
    }
  },
}

let server, presenceHelpers, presence, codec, sendToCanvasMod

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-browser-clip', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin, svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  presenceHelpers = await server.ssrLoadModule('/src/lib/ai/presence.ts')
  presence = (await server.ssrLoadModule('/src/lib/stores/presence.svelte.ts')).presence
  codec = await server.ssrLoadModule('/src/lib/canvas/codec.ts')
  sendToCanvasMod = await server.ssrLoadModule('/src/lib/canvas/sendToCanvas.svelte.ts')
})

after(async () => {
  await server?.close()
})

test('presence follow handles edzet_browser_clip_to_canvas browser-then-canvas handoff', () => {
  assert.equal(presenceHelpers.callMode('edzet_browser_clip_to_canvas'), 'write')
  const runTarget = presenceHelpers.callTarget(
    'edzet_browser_clip_to_canvas',
    JSON.stringify({ id: 'canvas-42', frameId: 'frame-1' }),
  )
  assert.deepEqual(runTarget, {
    mode: 'write',
    documents: [{ id: 'canvas-42' }],
    kind: 'canvas',
    item: { frameId: 'frame-1' },
  })

  // Running phase keeps browser tab in view (request = null).
  presence.follow(
    {
      kind: 'mcp',
      callId: 'clip-call-1',
      runId: 'run-1',
      toolName: 'edzet_browser_clip_to_canvas',
      status: 'Running',
      arguments: JSON.stringify({ id: 'canvas-42', frameId: 'frame-1' }),
      scope: { projectId: 'proj-1', documentId: '' },
    },
    'proj-1',
  )
  assert.equal(presence.request, null)

  // Done phase switches workspace to target canvas and sets objectId focus.
  presence.follow(
    {
      kind: 'mcp',
      callId: 'clip-call-1',
      runId: 'run-1',
      toolName: 'edzet_browser_clip_to_canvas',
      status: 'Done',
      arguments: JSON.stringify({ objectId: 'card_abc123', frameId: 'frame-1' }),
      scope: { projectId: 'proj-1', documentId: 'canvas-42' },
    },
    'proj-1',
  )
  assert.equal(presence.request?.documentId, 'canvas-42')
  assert.deepEqual(presence.focus('canvas-42')?.item, {
    objectId: 'card_abc123',
    frameId: 'frame-1',
  })
  presence.settle('clip-call-1')
})

test('canvas codec round-trips CardTarget selector and elementLabel cleanly', () => {
  const scene = codec.createEmptyScene()
  scene.objects.push({
    id: 'card_clip_1',
    type: 'card',
    x: 100,
    y: 120,
    width: 340,
    height: 224,
    cardKind: 'url',
    url: 'https://example.com/gallery',
    title: 'Hero Card',
    target: {
      browserDocId: 'browser-1',
      trailNodeId: 'n1',
      snapshotAsset: 'assets/clip-hero.png',
      capturedAt: '2026-12-19T02:00:00Z',
      selector: '#hero-card',
      elementLabel: 'Hero Card',
    },
  })
  const md = codec.serializeCanvasBody(scene)
  const parsed = codec.parseCanvasBody(md)
  assert.equal(parsed.corrupt, false)
  assert.equal(parsed.readOnly, false)
  const card = parsed.scene.objects[0]
  assert.equal(card.target?.selector, '#hero-card')
  assert.equal(card.target?.elementLabel, 'Hero Card')
  assert.equal(card.target?.snapshotAsset, 'assets/clip-hero.png')
})

test('dimensionsForImageCard preserves varied aspect ratios gracefully', () => {
  // Pure image media cards are chromeless (chromeHeight = 0)
  const banner = sendToCanvasMod.dimensionsForImageCard(1200, 300)
  assert.equal(banner.width, 400)
  assert.equal(banner.height, 100) // exact 4:1 aspect ratio, zero header chrome

  const square = sendToCanvasMod.dimensionsForImageCard(500, 500)
  assert.equal(square.width, 300)
  assert.equal(square.height, 300) // exact 1:1 aspect ratio, zero header chrome

  const tall = sendToCanvasMod.dimensionsForImageCard(300, 1200)
  assert.equal(tall.width, 260)
  assert.equal(tall.height, 480) // clamped 480, zero header chrome

  // Web/browser snapshot cards retain their header bar (+ optional caption)
  const withHeader = sendToCanvasMod.dimensionsForImageCard(800, 400, { hasHeader: true })
  assert.equal(withHeader.width, 400)
  assert.equal(withHeader.height, 234) // 200 + 34 header

  const withCaption = sendToCanvasMod.dimensionsForImageCard(800, 400, { hasHeader: true, hasCaption: true })
  assert.equal(withCaption.width, 400)
  assert.equal(withCaption.height, 270) // 200 + 34 + 36
})
