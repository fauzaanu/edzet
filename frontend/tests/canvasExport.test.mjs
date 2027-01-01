// Unit tests for Edzet Canvas Export math, bounds, selection scoping, and scaling.
// Run with: cd frontend && node --test tests/canvasExport.test.mjs

import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import { loadTsModule } from './tsLoader.mjs'

const {
  EMPTY_EXPORT_HEIGHT,
  EMPTY_EXPORT_WIDTH,
  MAX_EXPORT_DIMENSION_PX,
  MAX_EXPORT_TOTAL_PIXELS,
  computeClampedExportScale,
  computeExportBounds,
  dataUrlToBase64,
  formatPixelSummary,
  sanitizeExportFilename,
  selectExportObjects,
} = await loadTsModule('/src/lib/canvas/exportSnapshot.ts')

function makeSampleScene() {
  return {
    version: 1,
    meta: { background: 'dots', gridSize: 24 },
    objects: [
      {
        id: 'frame-1',
        type: 'frame',
        x: 100,
        y: 120,
        width: 500,
        height: 360,
        title: 'Sprint Plan',
      },
      {
        id: 'note-1',
        type: 'note',
        x: 140,
        y: 160,
        width: 220,
        height: 150,
        text: '**Research**\n- Interview notes',
        style: { noteColor: 'yellow' },
      },
      {
        id: 'note-2',
        type: 'note',
        x: 420,
        y: 160,
        width: 220,
        height: 150,
        text: 'Design review',
        style: { noteColor: 'blue' },
      },
      {
        id: 'note-3',
        type: 'note',
        x: 800,
        y: 500,
        width: 200,
        height: 120,
        text: 'Backlog item',
        style: { noteColor: 'green' },
      },
      {
        id: 'conn-12',
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: 360, y: 235, objectId: 'note-1', side: 'right' },
        to: { x: 420, y: 235, objectId: 'note-2', side: 'left' },
        routing: 'curved',
        endArrow: 'arrow',
      },
      {
        id: 'conn-23',
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: 640, y: 235, objectId: 'note-2', side: 'right' },
        to: { x: 800, y: 560, objectId: 'note-3', side: 'left' },
        routing: 'straight',
        endArrow: 'arrow',
      },
    ],
  }
}

describe('selectExportObjects', () => {
  test('returns all objects in original z-order when scope is all', () => {
    const scene = makeSampleScene()
    const out = selectExportObjects(scene, 'all', new Set(['note-1']))
    assert.deepEqual(
      out.map(o => o.id),
      scene.objects.map(o => o.id),
    )
  })

  test('selection scope includes connectors whose BOTH endpoints are selected', () => {
    const scene = makeSampleScene()
    const out = selectExportObjects(scene, 'selection', new Set(['note-1', 'note-2']))
    assert.deepEqual(
      out.map(o => o.id),
      ['note-1', 'note-2', 'conn-12'],
    )
  })

  test('selection scope excludes connectors with only one endpoint selected', () => {
    const scene = makeSampleScene()
    const out = selectExportObjects(scene, 'selection', new Set(['note-2']))
    assert.deepEqual(
      out.map(o => o.id),
      ['note-2'],
    )
  })

  test('never widens an empty selection to the whole board', () => {
    const scene = makeSampleScene()
    const out = selectExportObjects(scene, 'selection', new Set())
    assert.equal(out.length, 0)
  })
})

describe('computeExportBounds', () => {
  test('handles empty canvas with graceful 640x400 placeholder', () => {
    const emptyScene = { version: 1, meta: { background: 'dots', gridSize: 24 }, objects: [] }
    const res = computeExportBounds(emptyScene, 'all')
    assert.equal(res.empty, true)
    assert.equal(res.worldWidth, EMPTY_EXPORT_WIDTH)
    assert.equal(res.worldHeight, EMPTY_EXPORT_HEIGHT)
    assert.equal(res.objects.length, 0)
  })

  test('includes frame title headroom and symmetric padding around whole scene', () => {
    const scene = makeSampleScene()
    const res = computeExportBounds(scene, 'all', undefined, 48)
    assert.equal(res.empty, false)
    // Frame-1 sits at y=120 with a title pill extending ~30px above y=120.
    assert.ok(res.bounds.y < 100, `expected frame title headroom above y=120, got ${res.bounds.y}`)
    assert.equal(res.bounds.x, 100)
    // Rightmost edge is note-3 at 800 + 200 = 1000; bottom is 500 + 120 = 620.
    assert.equal(res.bounds.x + res.bounds.width, 1000)
    assert.equal(res.bounds.y + res.bounds.height, 620)
    assert.equal(res.paddedBounds.x, 100 - 48)
    assert.equal(res.worldWidth, Math.ceil(900 + 96))
  })

  test('computes tight bounds for selection scope', () => {
    const scene = makeSampleScene()
    const res = computeExportBounds(scene, 'selection', new Set(['note-1', 'note-2']), 32)
    assert.equal(res.empty, false)
    assert.equal(res.objects.length, 3) // note-1, note-2, conn-12
    assert.equal(res.bounds.x, 140)
    assert.equal(res.bounds.x + res.bounds.width, 640)
    assert.equal(res.worldWidth, Math.ceil(500 + 64))
  })
})

describe('computeClampedExportScale', () => {
  test('keeps requested 2x scale for normal boards', () => {
    const s = computeClampedExportScale(1200, 800, 2)
    assert.equal(s.clamped, false)
    assert.equal(s.effectiveScale, 2)
    assert.equal(s.widthPx, 2400)
    assert.equal(s.heightPx, 1600)
  })

  test('clamps huge boards to max dimension 8192 px', () => {
    const s = computeClampedExportScale(6000, 2000, 3)
    assert.equal(s.clamped, true)
    assert.ok(s.widthPx <= MAX_EXPORT_DIMENSION_PX)
    assert.ok(s.heightPx <= MAX_EXPORT_DIMENSION_PX)
    assert.ok(s.widthPx * s.heightPx <= MAX_EXPORT_TOTAL_PIXELS)
  })

  test('clamps large square boards to 36 MP total pixels', () => {
    const s = computeClampedExportScale(4000, 4000, 3)
    assert.equal(s.clamped, true)
    assert.ok(s.widthPx * s.heightPx <= MAX_EXPORT_TOTAL_PIXELS)
    assert.equal(s.widthPx, 6000)
    assert.equal(s.heightPx, 6000)
  })
})

describe('formatting and filename helpers', () => {
  test('formatPixelSummary formats cleanly', () => {
    assert.equal(formatPixelSummary(2480, 1620), '2480 × 1620 px')
  })

  test('dataUrlToBase64 strips data URL prefix', () => {
    assert.equal(dataUrlToBase64('data:image/jpeg;base64,/9j/4AAQ'), '/9j/4AAQ')
    assert.equal(dataUrlToBase64('rawbase64'), 'rawbase64')
  })

  test('sanitizeExportFilename cleans unsafe chars and preserves Dhivehi titles', () => {
    assert.equal(sanitizeExportFilename('Q3: Roadmap / v2', 'pdf'), 'Q3 Roadmap v2.pdf')
    assert.equal(sanitizeExportFilename('board.jpg', '.jpg'), 'board.jpg')
    assert.equal(sanitizeExportFilename('   ', 'png'), 'canvas.png')
    assert.equal(sanitizeExportFilename('މަޝްރޫޢު ޕްލޭން', 'pdf'), 'މަޝްރޫޢު ޕްލޭން.pdf')
  })
})

test('huge and awkward aspect ratios fit both pixel caps without truncating either edge', () => {
  for (const [w, h] of [[200000, 200000], [212345, 213456], [1900000, 101], [12345, 19232]]) {
    for (const limit of [720, 8192]) {
      const s = computeClampedExportScale(w, h, 3, limit)
      assert.ok(s.effectiveScale > 0 && s.widthPx <= limit && s.heightPx <= limit)
      assert.ok(s.widthPx * s.heightPx <= MAX_EXPORT_TOTAL_PIXELS)
      assert.equal(s.widthPx, Math.ceil(w * s.effectiveScale))
      assert.equal(s.heightPx, Math.ceil(h * s.effectiveScale))
    }
  }
  assert.equal(computeClampedExportScale(200000, 200000).effectiveScale, 0.03)
})

test('connector-only exports keep attached endpoints, both tangents and interior maxima', async () => {
  const { renderCanvas } = await loadTsModule('/src/lib/canvas/renderer.ts')
  const { LIGHT_CANVAS_THEME } = await loadTsModule('/src/lib/canvas/types.ts')
  const scene = makeSampleScene()
  const edge = scene.objects[4]
  edge.from = { objectId: 'note-1', side: 'top', x: 0, y: 0 }
  edge.to = { objectId: 'note-2', side: 'top', x: 0, y: 0 }
  scene.objects[2].x = 740
  const plan = computeExportBounds(scene, 'selection', new Set([edge.id]), 0)
  assert.deepEqual(plan.objects.map(o => o.id), [edge.id])
  // The control points are at -20. The curve reaches y=25 at t=0.5.
  assert.equal(plan.bounds.y, 25 - 10)
  assert.equal(plan.bounds.x, 250 - 10)
  const curves = []
  let dots = 0
  const ctx = new Proxy({
    bezierCurveTo: (...pts) => curves.push(pts),
    fillRect() { if (++dots > 200000) assert.fail('Grid stride ignored export scale') },
  }, { get(target, key) { return target[key] ?? (() => {}) } })
  renderCanvas(ctx, { width: 200000, height: 200000, dpr: 0.03 }, { ...scene, objects: plan.objects }, {
    theme: LIGHT_CANVAS_THEME, camera: { x: 0, y: 0, zoom: 1 },
    connectorTargets: new Map(scene.objects.map(o => [o.id, o])),
  })
  assert.deepEqual(curves[0], [250, -20, 850, -20, 850, 160])
  assert.ok(dots > 1)
})

test('versioned clipboard remaps frames, parent extensions and edges and detaches excluded targets', async () => {
  const { copyCanvasObjects, pasteCanvasObjects, readCanvasObjects } = await loadTsModule('/src/lib/canvas/clipboard.ts')
  const scene = makeSampleScene()
  scene.objects[1].frameId = 'frame-1'
  scene.objects[2].parentId = 'frame-1'
  const payload = copyCanvasObjects(scene, new Set(['frame-1', 'conn-23']))
  assert.equal(JSON.parse(payload.text).type, 'edzet-canvas/v1')
  assert.equal(readCanvasObjects('not JSON'), null)
  assert.equal(readCanvasObjects('{"type":"edzet-canvas/v2","objects":[]}'), null)
  const objects = readCanvasObjects(payload.text)
  const viewport = { x: 0, y: 0, width: 1200, height: 900 }
  const [frame, a, b, edge, half] = pasteCanvasObjects(objects, viewport, 0)
  assert.notEqual(frame.id, 'frame-1')
  assert.equal(a.frameId, frame.id)
  assert.equal(b.parentId, frame.id)
  assert.equal(edge.from.objectId, a.id)
  assert.equal(edge.to.objectId, b.id)
  assert.equal(half.from.objectId, b.id)
  assert.equal(half.to.objectId, undefined)
  assert.equal(half.to.x, 824)
  assert.equal(pasteCanvasObjects(objects, viewport, 1)[0].x, frame.x + 24)
  assert.ok(pasteCanvasObjects(objects, { ...viewport, x: 5000 }, 0)[0].x >= 5000)
})

test('standalone SVG preserves uncapped coordinates, z order, curves, pressure, rotation and escaped RTL text', async () => {
  const { generateCanvasSVG } = await loadTsModule('/src/lib/canvas/exportSvg.ts')
  const scene = makeSampleScene()
  const data = 'data:image/png;base64,iVBORw0KGgo='
  scene.objects.push(
    { type: 'shape', id: 'shape', shape: 'ellipse', x: 20000, y: 80, width: 300, height: 80, rotation: 90 },
    { type: 'stroke', id: 'stroke', x: 50, y: 100, width: 120, height: 30,
      points: [[0, 0, 0.1], [50, 30, 1], [120, 0, 0.1]], style: { strokeWidth: 6, strokeColor: 'auto' } },
    { type: 'text', id: 'text', x: 40, y: 300, width: 100, height: 50, text: 'ދިވެހި & <script>', dir: 'rtl' },
    { type: 'card', id: 'photo', cardKind: 'media', target: { mediaKind: 'image' }, x: 300, y: 400, width: 120, height: 100 },
  )
  const svg = generateCanvasSVG({ scene, scope: 'all', theme: 'dark' }, new Map([['photo', data]]))
  assert.match(svg, /^<svg xmlns="http:\/\/www.w3.org\/2000\/svg"/)
  assert.ok(Number(svg.match(/width="(\d+)"/)[1]) > 20000)
  assert.match(svg, /<path d="M[^"]+C/)
  assert.match(svg, /rotate\(90 20150 120\)/)
  assert.match(svg, /<path d="M[^"]+Q[^"]+Z" fill="#eff1f5"/)
  assert.ok(svg.indexOf('<ellipse') < svg.indexOf('<image'))
  assert.match(svg, /direction="rtl"[^>]*>ދިވެހި &amp; &lt;script&gt;/)
  assert.ok(svg.includes('href="' + data + '"'))
  assert.doesNotMatch(svg, /NaN|undefined|<script>|foreignObject/)
  assert.ok(svg.endsWith('</svg>'))
})

test('card readiness distinguishes unresolved, missing and usable previews', async () => {
  const { cardReadiness } = await loadTsModule('/src/lib/canvas/exportSnapshot.ts')
  const card = { cardKind: 'document' }
  assert.equal(cardReadiness(card), 'loading')
  assert.equal(cardReadiness(card, { status: 'missing_source' }), 'degraded')
  assert.equal(cardReadiness(card, { status: 'ok' }), 'degraded')
  assert.equal(cardReadiness(card, { status: 'ok', document: { excerpt: 'Plan' } }), 'ready')
})
