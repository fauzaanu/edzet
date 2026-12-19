// Unit tests for Edzet Canvas Export math, bounds, selection scoping, and scaling.
// Run with: cd frontend && node --test tests/canvasExport.test.mjs

import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import {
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
} from '../src/lib/canvas/exportSnapshot.ts'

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

  test('falls back to all objects when selection is empty', () => {
    const scene = makeSampleScene()
    const out = selectExportObjects(scene, 'selection', new Set())
    assert.equal(out.length, scene.objects.length)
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
