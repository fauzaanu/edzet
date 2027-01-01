// Headless checks for Edzet Canvas desktop shell routing, sidebar, stores,
// plugin protection, AI live-following, and return-to-canvas restoration.
// Run with: cd frontend && node --test tests/canvasWorkspace.test.mjs
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
import {
  CORE_MODES, isCoreMode, kindBadge, kindInMode, kindName, liveFileCounts,
  modeForDocumentKind, modeForKind, newItemLabels, pickForMode, projectSummary,
} from '../src/lib/modeOpen.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
const root = fileURLToPath(new URL('..', import.meta.url))

const memoryStorage = () => {
  const map = new Map()
  return {
    getItem: key => map.get(key) ?? null,
    setItem: (key, value) => { map.set(key, String(value)) },
    removeItem: key => { map.delete(key) },
    map,
  }
}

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
        export const isDesktopRuntime = () => false
      `
    }
  },
}

let server
let canvasStatusMod
let presenceHelpers
let presenceStore
let chatScopeMod
let chatThreadsMod
let modeStoreMod

before(async () => {
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: memoryStorage(),
  })
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-canvas-workspace', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin],
    optimizeDeps: { noDiscovery: true },
  })
  canvasStatusMod = await server.ssrLoadModule('/src/lib/canvas/canvasStatus.svelte.ts')
  presenceHelpers = await server.ssrLoadModule('/src/lib/ai/presence.ts')
  presenceStore = (await server.ssrLoadModule('/src/lib/stores/presence.svelte.ts')).presence
  chatScopeMod = await server.ssrLoadModule('/src/lib/ai/chatScope.ts')
  chatThreadsMod = await server.ssrLoadModule('/src/lib/stores/chatThreads.svelte.ts')
  modeStoreMod = await server.ssrLoadModule('/src/lib/stores/mode.svelte.ts')
})

after(async () => {
  await server?.close()
})

test('modeOpen routes canvas documents cleanly and reconciles ProjectCounts.canvases', () => {
  assert.ok(CORE_MODES.includes('canvases'))
  assert.equal(isCoreMode('canvases'), true)
  assert.equal(modeForKind('canvas'), 'canvases')
  assert.equal(modeForDocumentKind('canvas'), 'canvases')
  assert.equal(kindInMode('canvas', 'canvases'), true)
  assert.equal(kindInMode('canvas', 'documents'), false)
  assert.equal(kindBadge('canvas'), 'canvas')
  assert.equal(kindName('canvas'), 'Canvas')
  assert.equal(newItemLabels.canvases, 'New canvas')

  const docs = [
    { id: 'doc-1', kind: 'note', updatedAt: '2026-01-01T00:00:00Z' },
    { id: 'board-old', kind: 'canvas', updatedAt: '2026-02-01T00:00:00Z' },
    { id: 'board-new', kind: 'canvas', updatedAt: '2026-03-01T00:00:00Z' },
  ]
  assert.equal(pickForMode(docs, 'canvases'), 'board-new')
  assert.equal(pickForMode(docs, 'canvases', 'board-old'), 'board-old')
  assert.equal(pickForMode(docs, 'documents', 'board-new'), 'doc-1', 'Docs never picks a canvas board')

  const live = liveFileCounts(docs)
  assert.deepEqual(live, { documents: 1, presentations: 0, spreadsheets: 0, browsers: 0, canvases: 2, designs: 0 })
  const indexed = { documents: 1, presentations: 0, spreadsheets: 0, browsers: 0, canvases: 2, chats: 4 }
  assert.deepEqual(projectSummary(3, indexed), indexed)
  assert.deepEqual(projectSummary(3, { documents: 1, presentations: 0, spreadsheets: 0, browsers: 0, canvases: 1, chats: 4 }), { files: 3, chats: 4 })
  assert.deepEqual(projectSummary(3, indexed, live), { ...live, chats: 4 })

  const modeEntry = modeStoreMod.workspaceModes.find(item => item.id === 'canvases')
  assert.ok(modeEntry)
  assert.equal(modeEntry.label, 'Canvas')
  assert.equal(modeEntry.name, 'Canvas')
  assert.equal(modeEntry.kind, 'canvas')
})

test('canvasStatus persists local camera LRU up to 40 boards and restores return-to-canvas once', () => {
  const { loadCanvasCamera, saveCanvasCamera, canvasStatus } = canvasStatusMod
  const storage = memoryStorage()

  assert.equal(loadCanvasCamera('/vault', 'board-1', storage), null)
  saveCanvasCamera('/vault', 'board-1', { x: 120.456, y: -42.123, zoom: 1.25 }, storage)
  assert.deepEqual(loadCanvasCamera('/vault', 'board-1', storage), { x: 120.46, y: -42.12, zoom: 1.25 })

  // Invalid cameras never overwrite or throw.
  saveCanvasCamera('/vault', 'board-1', { x: Number.NaN, y: 0, zoom: 1 }, storage)
  saveCanvasCamera('/vault', 'board-1', { x: 0, y: 0, zoom: 0 }, storage)
  assert.deepEqual(loadCanvasCamera('/vault', 'board-1', storage), { x: 120.46, y: -42.12, zoom: 1.25 })

  // LRU cap stays at 40 entries, evicting the oldest boards.
  for (let index = 0; index < 45; index++) {
    saveCanvasCamera('/vault', 'b-' + index, { x: index, y: index * 2, zoom: 1 }, storage)
  }
  const stored = JSON.parse(storage.getItem('edzet.canvas-cameras'))
  assert.equal(Object.keys(stored).length, 40)
  assert.equal(loadCanvasCamera('/vault', 'board-1', storage), null)
  assert.equal(loadCanvasCamera('/vault', 'b-0', storage), null)
  assert.deepEqual(loadCanvasCamera('/vault', 'b-44', storage), { x: 44, y: 88, zoom: 1 })

  // Save status transitions.
  let retried = 0
  const retry = () => { retried++ }
  canvasStatus.report('board-1', { dirty: true, saving: false, error: '', conflict: false, canUndo: true, canRedo: false }, retry)
  assert.equal(canvasStatus.state, 'dirty')
  assert.equal(canvasStatus.canUndo, true)
  canvasStatus.report('board-1', { dirty: true, saving: true, error: '', conflict: false, canUndo: true, canRedo: false }, retry)
  assert.equal(canvasStatus.state, 'saving')
  canvasStatus.report('board-1', { dirty: true, saving: false, error: 'Disk full', conflict: false, canUndo: true, canRedo: false }, retry)
  assert.equal(canvasStatus.state, 'failed')
  canvasStatus.retry?.()
  assert.equal(retried, 1)
  canvasStatus.report('board-1', { dirty: true, saving: false, error: '', conflict: true, canUndo: true, canRedo: false }, retry)
  assert.equal(canvasStatus.state, 'conflict')
  canvasStatus.clear('other-board')
  assert.equal(canvasStatus.documentId, 'board-1', 'clear only clears its own board')
  canvasStatus.clear('board-1')
  assert.equal(canvasStatus.state, 'idle')

  // Return-to-canvas breadcrumb arms a one-shot restore.
  canvasStatus.setReturnToCanvas({
    canvasId: 'board-9',
    canvasTitle: 'System Map',
    camera: { x: 300, y: 150, zoom: 0.75 },
    selection: ['card-1'],
    focusedId: 'card-1',
    sourceDocId: 'doc-42',
  })
  assert.equal(canvasStatus.returnToCanvas?.canvasTitle, 'System Map')
  const armed = canvasStatus.prepareReturnToCanvas()
  assert.equal(armed?.canvasId, 'board-9')
  assert.equal(canvasStatus.returnToCanvas, null, 'preparing clears the header breadcrumb')
  assert.equal(canvasStatus.consumePendingRestore('other'), null)
  const restored = canvasStatus.consumePendingRestore('board-9')
  assert.deepEqual(restored?.camera, { x: 300, y: 150, zoom: 0.75 })
  assert.deepEqual(restored?.selection, ['card-1'])
  assert.equal(restored?.focusedId, 'card-1')
  assert.equal(canvasStatus.consumePendingRestore('board-9'), null, 'restore is consumed once')
})

test('presence classifies canvas MCP tools and live-follows canvas object targets', () => {
  const { callMode, callTarget, itemKind } = presenceHelpers
  assert.equal(itemKind('canvas'), 'canvas')
  assert.equal(callMode('edzet_get_canvas'), 'read')
  assert.equal(callMode('edzet_create_canvas'), 'write')
  assert.equal(callMode('edzet_edit_canvas'), 'write')

  assert.deepEqual(
    callTarget('edzet_create_canvas', JSON.stringify({ title: 'Architecture Board' })),
    { mode: 'write', documents: [], created: { kind: 'canvas', title: 'Architecture Board' } },
  )
  assert.deepEqual(
    callTarget('edzet_get_canvas', JSON.stringify({ id: 'board-1', objectId: 'note-7' })),
    { mode: 'read', documents: [{ id: 'board-1' }], kind: 'canvas', item: { objectId: 'note-7' } },
  )
  assert.deepEqual(
    callTarget('edzet_edit_canvas', JSON.stringify({ documentId: 'board-1', objectId: 'card-3', frameId: 'frame-2' })),
    { mode: 'write', documents: [{ id: 'board-1' }], kind: 'canvas', item: { objectId: 'card-3', frameId: 'frame-2' } },
  )

  presenceStore.start('canvas-run', 'chat', 'claude', { projectId: 'proj-1', documentId: '' })
  presenceStore.follow({
    callId: 'call-1',
    toolName: 'edzet_edit_canvas',
    runId: 'canvas-run',
    status: 'Running',
    scope: { projectId: 'proj-1' },
    arguments: JSON.stringify({ id: 'board-1', objectId: 'obj-99' }),
  }, 'proj-1')
  assert.equal(presenceStore.request?.documentId, 'board-1')
  assert.deepEqual(presenceStore.focus('board-1')?.item, { objectId: 'obj-99' })
  assert.equal(presenceStore.locking('board-1').length, 1)
  presenceStore.settle('call-1')

  presenceStore.follow({
    callId: 'call-2',
    toolName: 'edzet_create_canvas',
    runId: 'canvas-run',
    status: 'Running',
    scope: { projectId: 'proj-1' },
    arguments: JSON.stringify({ title: 'New Board' }),
  }, 'proj-1')
  presenceStore.follow({
    callId: 'call-2',
    toolName: 'edzet_create_canvas',
    runId: 'canvas-run',
    status: 'Done',
    scope: { projectId: 'proj-1', documentId: 'board-created' },
    arguments: JSON.stringify({ title: 'New Board' }),
  }, 'proj-1')
  assert.equal(presenceStore.request?.documentId, 'board-created')
  assert.equal(presenceStore.request?.created, true)
  presenceStore.settle('call-2')
  presenceStore.end('canvas-run')
  assert.deepEqual(presenceStore.locking('board-1'), [])

  // revealItem sets a transient focus target for linked card jumps without locking or glowing.
  presenceStore.revealItem('proj-1', 'deck-1', { slideId: 'slide-4' })
  assert.deepEqual(presenceStore.focus('deck-1')?.item, { slideId: 'slide-4' })
  assert.deepEqual(presenceStore.locking('deck-1'), [])
  assert.equal(presenceStore.glow('deck-1').page, null)
})

test('chatScope and chatThreads classify canvas documents and workspace mode', () => {
  const { chatScopeKind, resolveChatScope } = chatScopeMod
  assert.equal(chatScopeKind('canvas'), 'canvas')
  const scoped = resolveChatScope({
    projectId: 'p1',
    browserModeActive: false,
    editorDocument: { id: 'board-1', projectId: 'p1', title: 'Map', kind: 'canvas' },
  })
  assert.equal(scoped.kind, 'canvas')
  assert.deepEqual(scoped.scope, { projectId: 'p1', documentId: 'board-1' })
  assert.equal(chatThreadsMod.resolveScopeKind({ projectId: 'p1', documentId: '' }, { workspaceCoreMode: 'canvases' }), 'canvas')
  assert.equal(chatThreadsMod.resolveScopeKind({ projectId: 'p1', documentId: 'b1' }, { documentKind: 'canvas' }), 'canvas')
})

test('plugins protect builtin canvas kind and allow canvases in StudioMode', () => {
  const runtimeSrc = read('../src/lib/plugins/runtime.svelte.ts')
  const typesSrc = read('../src/lib/plugins/types.ts')
  assert.match(runtimeSrc, /const builtinKinds = new Set<string>\(\[\.\.\.Object\.values\(DocumentKind\), 'presentation', 'spreadsheet', 'canvas'\]\)/)
  assert.match(typesSrc, /export type StudioMode = 'documents' \| 'presentations' \| 'spreadsheets' \| 'canvases'/)
  assert.match(runtimeSrc, /const all: StudioMode\[\] = \['documents', 'presentations', 'spreadsheets', 'canvases', 'designs'\]/)
})

test('DocumentTree, FileSaveStatus, Masthead, editor, remoteSidebar, remoteNavigation and App wire Canvas cleanly', () => {
  const tree = read('../src/lib/components/DocumentTree.svelte')
  assert.match(tree, /canvas: VectorSquare/)
  assert.match(tree, /\['canvases', VectorSquare, 'canvas'\]/)
  assert.match(tree, /createInTree\('canvas'\)/)
  assert.match(tree, /Export JSON Canvas \(\.canvas\)/)
  assert.match(tree, /const canvas = document\.kind === 'canvas'\s*const actions: MenuItem\[\] = browser \|\| canvas \|\| document\.kind === 'design' \? \[\] : \[/)
  assert.match(tree, /draggable="true"[^]*application\/x-edzet-document/)
  assert.match(tree, /<FileSaveStatus[^>]*canvas=\{activeFile\.kind === 'canvas' \? canvasStatus : undefined\}/)

  const saveStatus = read('../src/lib/components/FileSaveStatus.svelte')
  assert.match(saveStatus, /canvasStatus/)
  assert.match(saveStatus, /canvasStore/)
  assert.doesNotMatch(saveStatus, /status-dot|green-dot|background:\s*(?:green|#0|#10b981)/)

  const masthead = read('../src/lib/components/Masthead.svelte')
  assert.match(masthead, /canvas = false/)
  assert.match(masthead, /<FileSaveStatus browser=\{browserActive\} \{sheet\} \{canvas\} \{onreview\} \/>/)
  assert.match(masthead, /canvas \? 'canvas' : 'document'/)

  const editorSrc = read('../src/lib/stores/editor.svelte.ts')
  assert.match(editorSrc, /doc\.kind !== DocumentKind\.DocumentCanvas/)

  const remoteSidebarSrc = read('../src/lib/remoteSidebar.ts')
  assert.match(remoteSidebarSrc, /file\.kind === 'canvas' \? canvasStatus\.documentId === id && canvasStatus/)

  const remoteNavSrc = read('../src/lib/remoteNavigation.ts')
  assert.match(remoteNavSrc, /if \(view\.ready && !await view\.ready\(\)\) return false/)
  assert.match(remoteNavSrc, /focusCanvasObject/)

  const app = read('../src/App.svelte')
  assert.match(app, /const isCanvas = \$derived\(editor\.draft\?\.document\.kind === 'canvas'\)/)
  assert.match(app, /const canvasView = lazy\(\(\) => import\('\.\/lib\/canvas\/CanvasWorkspace\.svelte'\)\)/)
  assert.match(app, /class:canvas-pane=\{isCanvas \|\| isDesign\}/)
  assert.match(app, /\.writing-pane\.canvas-pane \{[^}]*overflow: hidden;/)
  assert.match(app, /onopenlink=\{\(action: CanvasLinkAction\) => void openCanvasLink\(action\)\}/)
  assert.match(app, /onimported=\{\(docId: string\) => void handleCanvasImported\(docId\)\}/)
  assert.match(app, /Back to <bdi dir="auto">\{back\.canvasTitle\}<\/bdi>/)
  assert.match(app, /canvasStatus\.prepareReturnToCanvas\(\)/)
  assert.match(app, /canvasStatus\.clearReturnToCanvas\(\)/)
  assert.match(app, /workspaceRef\.focusObject\(targetId\)/)
})

test('presence classifies edzet_list_charts with chartId and canvasStatus handles pendingFocus', () => {
  const target = presenceHelpers.callTarget('edzet_list_charts', JSON.stringify({
    id: 'wb-1',
    sheet: 'Summary',
    chartId: 'ch-1',
  }))
  assert.equal(target.kind, 'spreadsheet')
  assert.equal(target.mode, 'read')
  assert.deepEqual(target.item, { sheet: 'Summary', chartId: 'ch-1' })

  const { canvasStatus } = canvasStatusMod
  canvasStatus.requestFocusObject('board-9', 'note-42')
  assert.equal(canvasStatus.consumePendingFocus('board-other'), null)
  assert.equal(canvasStatus.consumePendingFocus('board-9'), 'note-42')
  assert.equal(canvasStatus.consumePendingFocus('board-9'), null)

  assert.equal('registerVoiceSink' in canvasStatus, false)
  assert.equal('insertVoiceText' in canvasStatus, false)
  assert.doesNotMatch(read('../src/lib/canvas/CanvasWorkspace.svelte'), /voice|dictat/i)
})

test('title-resolved charts in the same workbook do not share a card preview', async () => {
  const { cardPreviewCacheKey, CardPreviewCache } = await server.ssrLoadModule('/src/lib/canvas/api.ts')
  const key = title => cardPreviewCacheKey('/vault', { cardKind: 'spreadsheet', docId: 'workbook', title, target: { mode: 'chart' } }, 1)
  assert.notEqual(key('Revenue'), key('Costs'))
  const cache = new CardPreviewCache()
  for (const invalidate of [() => cache.invalidateSource('workbook'), () => cache.invalidateVault('/vault')]) {
    cache.set(key('Revenue'), {})
    cache.set(key('Costs'), {})
    invalidate()
    assert.equal(cache.size, 0)
  }
})

test('pointer transitions ignore other owners, retain final samples and cancel explicitly', async () => {
  const { pointerTransition, pointerSamples } = await import('../src/lib/canvas/gestureMachine.ts')
  const input = { type: 'pointermove', pointerId: 7, buttons: 1 }
  assert.equal(pointerTransition(null, input), 'ignore')
  for (const kind of ['pan', 'marquee', 'move', 'resize', 'pen', 'eraser', 'shape', 'frame', 'connector']) {
    const state = { kind, pointerId: 7, buttonMask: 1 }
    assert.equal(pointerTransition(state, input), 'update')
    assert.equal(pointerTransition(state, { ...input, pointerId: 8 }), 'ignore')
    assert.equal(pointerTransition(state, { ...input, buttons: 0 }), 'finish')
    assert.equal(pointerTransition(state, { ...input, type: 'pointerdown' }), 'finish')
    assert.equal(pointerTransition(state, { ...input, type: 'pointercancel' }), 'cancel')
    assert.equal(pointerTransition(state, { ...input, type: 'pointerup' }), 'release')
    assert.equal(pointerTransition(state, 'blur'), kind === 'pen' ? 'finish' : 'cancel')
  }
  const pen = { kind: 'pen' }
  assert.deepEqual(pointerSamples(pen, input), [input])
  const samples = [{ pressure: 0.2 }, { pressure: 0.8 }]
  assert.equal(pointerSamples(pen, { getCoalescedEvents: () => samples }), samples)
  const empty = { getCoalescedEvents: () => [] }
  assert.deepEqual(pointerSamples(pen, empty), [empty])
  assert.equal(pointerTransition({ kind: 'pan', pointerId: 7, buttonMask: 4 }, { ...input, buttons: 4 }), 'update')
})

test('shift removal clears the deselected focus and preserves the prior selection snapshot', async () => {
  const { selectHit } = await import('../src/lib/canvas/gestureMachine.ts')
  const prior = { ids: new Set(['a', 'b']), focus: 'b' }
  assert.deepEqual(selectHit(prior, 'b', true), { ids: new Set(['a']), focus: null })
  assert.deepEqual([...prior.ids], ['a', 'b'])
})

test('frame locks propagate to descendants and Auto-flow pins the whole group around locked children', async () => {
  const { resolveCanvasLocks, computeAutoFlowLayout } = await import('../src/lib/canvas/autoflow.ts')
  const frame = { type: 'frame', id: 'f', x: 400, y: 80, width: 540, height: 330 }
  const child = { type: 'note', id: 'n', frameId: 'f', x: 500, y: 180, width: 200, height: 140 }
  const free = [1, 2, 3].map(i => ({ ...child, id: 'free-' + i, frameId: undefined, x: i * 1200 }))
  assert.ok(resolveCanvasLocks([{ ...frame, locked: true }, child]).has(child.id))
  for (const pair of [[{ ...frame, locked: true }, child], [frame, { ...child, locked: true }]]) {
    const result = computeAutoFlowLayout([...pair, ...free], { viewportWidth: 1000, viewportHeight: 650 })
    assert.equal(result.changed, true)
    assert.deepEqual(result.objects.slice(0, 2), pair)
    assert.ok(result.movedIds.every(id => id.startsWith('free-')))
  }
})

test('browser SVG fallback retains Unicode, sanitizes names and reports no desktop flush', async () => {
  const { exportCanvasSVGFile, flushCanvas } = await server.ssrLoadModule('/src/lib/canvas/api.ts')
  const result = await exportCanvasSVGFile('id', '<svg><text>ދިވެހި</text></svg>', 'ދިވެހި/notes.svg')
  assert.equal(result.filename, 'ދިވެހި notes.svg')
  assert.equal(result.mediaType, 'image/svg+xml')
  assert.equal(result.path, '')
  assert.equal(await flushCanvas('id'), false)
})
