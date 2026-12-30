import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

test('H15: CanvasWorkspace clears spacePanning on blur, visibilitychange, and modal/menu opens', () => {
  const ws = read('../src/lib/canvas/CanvasWorkspace.svelte')
  assert.match(ws, /window\.addEventListener\('blur', onWindowBlur\)/)
  assert.match(ws, /window\.removeEventListener\('blur', onWindowBlur\)/)
  assert.match(ws, /document\.addEventListener\('visibilitychange', onVisibilityChange\)/)
  assert.match(ws, /document\.removeEventListener\('visibilitychange', onVisibilityChange\)/)
  assert.match(ws, /onblur=\{\(\) => \{ spacePanning = false \}\}/)
  assert.match(ws, /function openInsertModal[\s\S]*?spacePanning = false/)
  assert.match(ws, /function openRelinkForCard[\s\S]*?spacePanning = false/)
  assert.match(ws, /export function openExport\(\): void \{\s*spacePanning = false/)
  assert.match(ws, /spacePanning = false\s*mediaViewerState = \{/)
  assert.match(ws, /function handleStageContextMenu[\s\S]*?spacePanning = false/)
  assert.match(ws, /function handleCardContextMenu[\s\S]*?spacePanning = false/)
})

test('H16: CanvasWorkspace cancels interrupted gestures without committing partial edits', () => {
  const ws = read('../src/lib/canvas/CanvasWorkspace.svelte')
  assert.match(ws, /function cancelGesture\(pointerId\?: number\)/)
  assert.match(ws, /if \('beforeScene' in current\)\s*\{\s*scene = current\.beforeScene\s*rebuildIndex\(\)/)
  assert.match(ws, /activeStroke = null\s*activeConnector = null\s*snappedAnchor = null\s*marqueeRect = null\s*eraserTrail = null/)
  assert.match(ws, /stageEl\.releasePointerCapture\(current\.pointerId\)/)
  assert.match(ws, /onpointercancel=\{\(e\) => cancelGesture\(e\.pointerId\)\}/)
  assert.match(ws, /onlostpointercapture=\{\(e\) => cancelGesture\(e\.pointerId\)\}/)
  assert.match(ws, /const onWindowBlur = \(\) => \{\s*spacePanning = false\s*cancelGesture\(\)\s*\}/)
  assert.match(ws, /if \(document\.hidden\) cancelGesture\(\)/)
})

test('H18b: floating Object List and Inspector avoid overlapping each other and CanvasToolbar', () => {
  const ws = read('../src/lib/canvas/CanvasWorkspace.svelte')
  const list = read('../src/lib/canvas/CanvasObjectList.svelte')
  const inspector = read('../src/lib/canvas/CanvasInspector.svelte')
  const toolbar = read('../src/lib/canvas/CanvasToolbar.svelte')

  assert.match(ws, /label: 'Inspect card'[\s\S]*?showInspector = true\s*if \(viewportWidth < 820\) showObjectList = false/)
  assert.match(ws, /if \(viewportWidth < 820 && showInspector && showObjectList\)\s*\{\s*showObjectList = false/)
  assert.match(ws, /style:--canvas-panel-top=\{`\$\{panelTopOffset\}px`\}/)
  assert.match(ws, /onheightchange=\{\(h\) => \{ toolbarHeight = h \}\}/)
  assert.match(list, /inset-block-start:\s*var\(--canvas-panel-top, 14px\);/)
  assert.match(list, /inset-block-end:\s*14px;/)
  assert.match(inspector, /inset-block-start:\s*var\(--canvas-panel-top, 14px\);/)
  assert.match(inspector, /inset-block-end:\s*14px;/)
  assert.match(ws, /--z-canvas-tools:\s*28;/)
  assert.match(toolbar, /\.toolbar-stack\s*\{[^}]*z-index:\s*var\(--z-canvas-tools\);/)
  assert.match(toolbar, /new ResizeObserver\(report\)/)
})

test('card [data-selectable] regions allow text selection instead of initiating card drag', () => {
  const ws = read('../src/lib/canvas/CanvasWorkspace.svelte')
  const overlay = read('../src/lib/canvas/CanvasCardOverlay.svelte')
  assert.match(ws, /targetEl\?\.closest\('\[data-selectable\]'\) && !targetEl\.closest\('\.card-header'\)/)
  assert.match(overlay, /\.card-body \[data-selectable\]\s*\{\s*cursor:\s*text;\s*\}/)
})

test('narrow Canvas status strip scrolls horizontally and hides secondary count label', () => {
  const ws = read('../src/lib/canvas/CanvasWorkspace.svelte')
  assert.match(ws, /container-type:\s*inline-size;\s*container-name:\s*canvas-workspace;/)
  assert.match(ws, /\.status-strip\s*\{[^}]*overflow-x:\s*auto;[^}]*scrollbar-width:\s*none;/)
  assert.match(ws, /\.status-strip::-webkit-scrollbar\s*\{\s*display:\s*none;\s*\}/)
  assert.match(ws, /@container canvas-workspace \(max-width:\s*560px\)/)
  assert.match(ws, /\.status-left \.count-label\s*\{\s*display:\s*none;/)
})

test('IME composition and Escape defaultPrevented guards protect Canvas editors and panels', () => {
  const ws = read('../src/lib/canvas/CanvasWorkspace.svelte')
  const list = read('../src/lib/canvas/CanvasObjectList.svelte')
  const inspector = read('../src/lib/canvas/CanvasInspector.svelte')
  assert.match(ws, /function handleKeyDown\(event: KeyboardEvent\)\s*\{\s*if \(event\.isComposing \|\| event\.keyCode === 229\) return/)
  assert.match(ws, /class="inline-editor multiline"[\s\S]*?onkeydown=\{\(e\) => \{\s*if \(e\.isComposing \|\| e\.keyCode === 229\) return/)
  assert.match(ws, /class="inline-editor singleline"[\s\S]*?onkeydown=\{\(e\) => \{\s*if \(e\.isComposing \|\| e\.keyCode === 229\) return/)
  assert.match(ws, /if \(event\.key === 'Escape'\)\s*\{\s*if \(event\.defaultPrevented\) return/)
  assert.match(list, /if \(event\.defaultPrevented \|\| event\.isComposing \|\| event\.keyCode === 229\) return/)
  assert.match(inspector, /if \(event\.defaultPrevented \|\| event\.isComposing \|\| event\.keyCode === 229\) return/)
})

test('polish: active shape palette matching, vaultPath fetch fencing, and logical search input padding', () => {
  const toolbar = read('../src/lib/canvas/CanvasToolbar.svelte')
  const overlay = read('../src/lib/canvas/CanvasCardOverlay.svelte')
  const list = read('../src/lib/canvas/CanvasObjectList.svelte')

  assert.match(toolbar, /const activeShapePalette = \$derived\.by\(/)
  assert.match(toolbar, /aria-pressed=\{activeShapePalette === pk\}/)
  assert.match(toolbar, /\.swatch-btn\[aria-pressed="true"\]/)
  assert.match(overlay, /const reqVaultPath = vaultPath\s*const reqEpoch = vaultEpoch/)
  assert.match(overlay, /if \(disposed \|\| vaultEpoch !== reqEpoch \|\| vaultPath !== reqVaultPath\) return/)
  assert.match(overlay, /vaultEpoch\+\+\s*inFlight\.clear\(\)/)
  assert.match(overlay, /if \(vaultEpoch === reqEpoch\) inFlight\.delete\(cacheKey\)/)
  assert.match(list, /\.object-list-panel :global\(\.search-input\)\s*\{[^}]*padding-block:\s*5px;[^}]*padding-inline:\s*28px 10px;/)
  assert.doesNotMatch(list, /padding:\s*5px 10px 5px 28px;/)
})
