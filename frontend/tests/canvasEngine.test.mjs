// Headless unit tests and scale benchmark for Edzet Canvas Wave 1B engine
// (types, codec, spatial index, geometry, history, and Canvas2D renderer).
// Run with: cd frontend && node --test tests/canvasEngine.test.mjs

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { performance } from 'node:perf_hooks'
import { describe, test } from 'node:test'

import {
  CURRENT_SCHEMA_VERSION,
  DARK_CANVAS_THEME,
  LIGHT_CANVAS_THEME,
  NOTE_PALETTE,
  SHAPE_PALETTE,
  resolveNoteSwatch,
  resolveShapeSwatch,
} from '../src/lib/canvas/types.ts'
import {
  createEmptyScene,
  generateObjectId,
  parseCanvasBody,
  serializeCanvasBody,
} from '../src/lib/canvas/codec.ts'
import { loadTsModule } from './tsLoader.mjs'
const { SpatialIndex } = await loadTsModule('/src/lib/canvas/spatial.ts')
import {
  CARD_CHROME_WIDTH,
  CARD_DEFAULT_CHROME_HEIGHT,
  CARD_IMAGE_CHROME_HEIGHT,
  ELBOW_CORNER_RADIUS,
  attachConnectorEnd,
  buildObjectMap,
  computeSceneBounds,
  connectorControlPoints,
  defaultChromeHeightForCard,
  detachConnectorsForDeleted,
  expandWithFrameMembers,
  extractSubPath,
  fitBounds,
  fitCardToImageRatio,
  getResizeHandles,
  hitTestConnector,
  hitTestObject,
  hitTestStroke,
  homeCamera,
  isPureImageMediaCard,
  isThaanaText,
  normalizeStrokePoints,
  recomputeAttachedConnectors,
  resizeCardWithImageRatio,
  resizeObject,
  resizeGroup,
  resolveConnectorEndpoints,
  resolveTextDir,
  sampleConnectorPath,
  screenToWorld,
  strokeIntersectsSegment,
  worldToScreen,
  zoomCameraAt,
} from '../src/lib/canvas/geometry.ts'
import { CanvasHistory } from '../src/lib/canvas/history.ts'
const { renderCanvas, wrapTextLinesWithDir, partitionCanvasLayers } = await loadTsModule('/src/lib/canvas/renderer.ts')

// ---------------------------------------------------------------------------
// 1. Types & Palettes
// ---------------------------------------------------------------------------

describe('types & theme palettes', () => {
  test('note and shape palettes provide light and dark swatches', () => {
    assert.equal(CURRENT_SCHEMA_VERSION, 1)
    for (const key of ['yellow', 'blue', 'green', 'pink', 'purple', 'neutral']) {
      assert.ok(NOTE_PALETTE[key].light.fill)
      assert.ok(NOTE_PALETTE[key].dark.fill)
    }
    for (const key of ['blue', 'amber', 'mint', 'lavender', 'coral', 'neutral']) {
      assert.ok(SHAPE_PALETTE[key].light.fill)
      assert.ok(SHAPE_PALETTE[key].dark.border)
    }
    assert.equal(resolveNoteSwatch('yellow', false).fill, NOTE_PALETTE.yellow.light.fill)
    assert.equal(resolveNoteSwatch('yellow', true).fill, NOTE_PALETTE.yellow.dark.fill)
    assert.equal(resolveNoteSwatch('yellow', false, '#abcdef').fill, '#abcdef')
    assert.equal(resolveShapeSwatch('amber', false).fill, SHAPE_PALETTE.amber.light.fill)
  })
})

// ---------------------------------------------------------------------------
// 2. Codec
// ---------------------------------------------------------------------------

describe('codec: parseCanvasBody & serializeCanvasBody', () => {
  test('empty or whitespace body initializes a clean editable v1 scene', () => {
    for (const raw of ['', '   \n\t  ']) {
      const res = parseCanvasBody(raw)
      assert.equal(res.readOnly, false)
      assert.equal(res.readOnlyReason, '')
      assert.equal(res.corrupt, false)
      assert.equal(res.scene.version, 1)
      assert.deepEqual(res.scene.objects, [])
      assert.equal(res.scene.meta.background, 'dots')
      assert.equal(res.scene.meta.gridSize, 24)
    }
  })

  test('round-trips all 7 object types and preserves literal assets/ paths', () => {
    const scene = createEmptyScene()
    scene.objects = [
      {
        id: 'frame_1',
        type: 'frame',
        x: 0,
        y: 0,
        width: 800,
        height: 500,
        title: 'Ocean Survey',
        dir: 'auto',
        background: 'assets/reef-bg.png',
        backgroundStyle: 'cover',
      },
      {
        id: 'shape_1',
        type: 'shape',
        x: 40,
        y: 80,
        width: 180,
        height: 70,
        frameId: 'frame_1',
        shape: 'pill',
        label: 'Check the tide',
        style: { fillColor: '#e6effe', strokeColor: '#5a7bb5', strokeWidth: 2 },
      },
      {
        id: 'note_1',
        type: 'note',
        x: 60,
        y: 260,
        width: 210,
        height: 120,
        rotation: -2.5,
        text: 'Ask the crew about currents.',
        dir: 'ltr',
        style: { noteColor: 'yellow' },
      },
      {
        id: 'text_1',
        type: 'text',
        x: 40,
        y: 10,
        width: 480,
        height: 48,
        text: 'How should we sample the reef?',
        style: { fontSize: 28, fontFamily: 'serif' },
      },
      {
        id: 'stroke_1',
        type: 'stroke',
        x: 45,
        y: 56,
        width: 200,
        height: 12,
        points: [
          [0, 6, 0.4],
          [100, 2, 0.7],
          [200, 8, 0.3],
        ],
        style: { strokeColor: '#1e40af', strokeWidth: 3 },
      },
      {
        id: 'card_1',
        type: 'card',
        x: 400,
        y: 80,
        width: 300,
        height: 200,
        cardKind: 'media',
        asset: 'assets/dive-log.m4a',
        title: 'Dive log.m4a',
        description: 'East transect recording',
        target: { mediaKind: 'audio', poster: 'assets/wave-poster.png' },
      },
      {
        id: 'conn_1',
        type: 'connector',
        x: 220,
        y: 115,
        width: 180,
        height: 65,
        from: { x: 220, y: 115, objectId: 'shape_1', side: 'right', anchorX: 1, anchorY: 0.5 },
        to: { x: 400, y: 180, objectId: 'card_1', side: 'left', anchorX: 0, anchorY: 0.5 },
        label: 'Yes',
        routing: 'elbow',
        startArrow: 'none',
        endArrow: 'arrow',
      },
    ]

    const serialized = serializeCanvasBody(scene)
    assert.ok(serialized.startsWith('```edzet-canvas\n'))
    assert.ok(serialized.includes('"assets/dive-log.m4a"'))
    assert.ok(serialized.includes('"assets/reef-bg.png"'))
    assert.ok(serialized.includes('"assets/wave-poster.png"'))
    assert.equal(serialized.includes('assets\\/'), false, 'must never escape slash in assets/')

    const parsed = parseCanvasBody(serialized)
    assert.equal(parsed.corrupt, false)
    assert.equal(parsed.readOnly, false)
    assert.deepEqual(parsed.scene, scene)
  })

  test('preserves unknown top-level, meta, object, style, connector-end, card-target, and unknown object types', () => {
    const raw = [
      '```edzet-canvas',
      JSON.stringify(
        {
          version: 1,
          futureTopFlag: { enabled: true },
          objects: [
            {
              id: 'obj_known',
              type: 'note',
              x: 10,
              y: 20,
              width: 160,
              height: 100,
              text: 'Hello',
              customAuthor: 'alice',
              style: { noteColor: 'yellow', glowStrength: 0.8 },
            },
            {
              id: 'obj_future',
              type: 'future_widget',
              x: 200,
              y: 50,
              width: 300,
              height: 180,
              widgetPayload: [1, 2, 3],
            },
          ],
          meta: {
            background: 'dots',
            gridSize: 24,
            themeHint: 'ocean',
          },
        },
        null,
        2,
      ),
      '```',
    ].join('\n')

    const parsed = parseCanvasBody(raw)
    assert.equal(parsed.corrupt, false)
    assert.equal(parsed.readOnly, false)
    assert.deepEqual(parsed.scene.extra, { futureTopFlag: { enabled: true } })
    assert.deepEqual(parsed.scene.meta.extra, { themeHint: 'ocean' })
    assert.deepEqual(parsed.scene.objects[0].extra, { customAuthor: 'alice' })
    assert.deepEqual(parsed.scene.objects[0].style?.extra, { glowStrength: 0.8 })
    assert.equal(parsed.scene.objects[1].type, 'unknown')
    if (parsed.scene.objects[1].type === 'unknown') {
      assert.equal(parsed.scene.objects[1].unknownType, 'future_widget')
      assert.deepEqual(parsed.scene.objects[1].extra, { widgetPayload: [1, 2, 3] })
    }

    const reserialized = serializeCanvasBody(parsed.scene)
    const jsonMatch = reserialized.match(/```edzet-canvas\n([\s\S]*)\n```/)
    assert.ok(jsonMatch)
    const reobj = JSON.parse(jsonMatch[1])
    assert.deepEqual(reobj.futureTopFlag, { enabled: true })
    assert.equal(reobj.meta.themeHint, 'ocean')
    assert.equal(reobj.objects[0].customAuthor, 'alice')
    assert.equal(reobj.objects[0].style.glowStrength, 0.8)
    assert.equal(reobj.objects[1].type, 'future_widget')
    assert.deepEqual(reobj.objects[1].widgetPayload, [1, 2, 3])
  })

  test('defensively maps misplaced text/label/title aliases on read without polluting extra', () => {
    const raw = [
      '```edzet-canvas',
      JSON.stringify(
        {
          version: 1,
          objects: [
            {
              id: 'shp_text',
              type: 'shape',
              x: 0,
              y: 0,
              width: 160,
              height: 70,
              shape: 'rounded',
              text: 'Legacy Shape Text',
            },
            {
              id: 'shp_title',
              type: 'shape',
              x: 200,
              y: 0,
              width: 160,
              height: 70,
              title: 'Legacy Shape Title',
              customKeep: 1,
            },
            {
              id: 'conn_text',
              type: 'connector',
              x: 0,
              y: 0,
              width: 100,
              height: 20,
              from: { x: 0, y: 0 },
              to: { x: 100, y: 20 },
              text: 'Legacy Edge Text',
            },
            {
              id: 'frame_label',
              type: 'frame',
              x: 0,
              y: 100,
              width: 400,
              height: 250,
              label: 'Legacy Frame Label',
            },
            {
              id: 'card_text',
              type: 'card',
              x: 20,
              y: 140,
              width: 240,
              height: 140,
              cardKind: 'url',
              url: 'https://example.com',
              text: 'Legacy Card Text',
              description: 'Card Caption',
            },
            {
              id: 'note_label',
              type: 'note',
              x: 300,
              y: 140,
              width: 180,
              height: 110,
              label: 'Legacy Note Label',
            },
            {
              id: 'text_title',
              type: 'text',
              x: 300,
              y: 280,
              width: 220,
              height: 40,
              title: 'Legacy Text Title',
            },
            {
              id: 'unknown_1',
              type: 'future_widget',
              x: 500,
              y: 0,
              width: 100,
              height: 100,
              text: 'Keep Raw Text',
              label: 'Keep Raw Label',
              title: 'Keep Raw Title',
            },
          ],
          meta: { background: 'dots', gridSize: 24 },
        },
        null,
        2,
      ),
      '```',
    ].join('\n')

    const parsed = parseCanvasBody(raw)
    assert.equal(parsed.corrupt, false)
    assert.equal(parsed.readOnly, false)

    const byId = Object.fromEntries(parsed.scene.objects.map(o => [o.id, o]))

    assert.equal(byId.shp_text.type, 'shape')
    assert.equal(byId.shp_text.label, 'Legacy Shape Text')
    assert.equal(byId.shp_text.extra, undefined)

    assert.equal(byId.shp_title.type, 'shape')
    assert.equal(byId.shp_title.label, 'Legacy Shape Title')
    assert.deepEqual(byId.shp_title.extra, { customKeep: 1 })

    assert.equal(byId.conn_text.type, 'connector')
    assert.equal(byId.conn_text.label, 'Legacy Edge Text')
    assert.equal(byId.conn_text.extra, undefined)

    assert.equal(byId.frame_label.type, 'frame')
    assert.equal(byId.frame_label.title, 'Legacy Frame Label')
    assert.equal(byId.frame_label.extra, undefined)

    assert.equal(byId.card_text.type, 'card')
    assert.equal(byId.card_text.title, 'Legacy Card Text')
    assert.equal(byId.card_text.description, 'Card Caption')
    assert.equal(byId.card_text.extra, undefined)

    assert.equal(byId.note_label.type, 'note')
    assert.equal(byId.note_label.text, 'Legacy Note Label')
    assert.equal(byId.note_label.extra, undefined)

    assert.equal(byId.text_title.type, 'text')
    assert.equal(byId.text_title.text, 'Legacy Text Title')
    assert.equal(byId.text_title.extra, undefined)

    assert.equal(byId.unknown_1.type, 'unknown')
    assert.deepEqual(byId.unknown_1.extra, {
      text: 'Keep Raw Text',
      label: 'Keep Raw Label',
      title: 'Keep Raw Title',
    })
  })

  test('newer schema version enters read-only mode without marking corrupt', () => {
    const raw = '```edzet-canvas\n{"version": 2, "objects": [], "meta": {"background": "dots"}}\n```\n'
    const res = parseCanvasBody(raw)
    assert.equal(res.readOnly, true)
    assert.equal(res.readOnlyReason, 'newer_version')
    assert.equal(res.corrupt, false)
    assert.equal(res.rawBody, raw)
    assert.equal(res.scene.version, 2)
  })

  test('corrupt or missing canvas blocks return structured corrupt read-only state', () => {
    for (const bad of [
      'plain markdown without a canvas fence',
      '```edzet-canvas\n{"version":1}\n```',
      '```edzet-canvas\n{"version":1,"objects":[{"type":"note"}]}\n```',
      '```edzet-canvas\n{"version":1,"objects":[{"id":"x","type":"note"},{"id":"x","type":"frame"}]}\n```',
      '```edzet-canvas\n{"version":1,"objects":[{"id":"bad","type":"stroke","points":"broken"}]}\n```',
      '```edzet-canvas\n{not valid json\n```',
      '```edzet-canvas\n{"version": 0, "objects": []}\n```',
      '```edzet-canvas\n{"version": 1, "objects": "oops"}\n```',
      '```edzet-canvas\n{"version": 1, "objects": [{"id": "bad"}]}\n```',
    ]) {
      const res = parseCanvasBody(bad)
      assert.equal(res.corrupt, true)
      assert.equal(res.scene, null)
      assert.equal(res.readOnly, true)
      assert.equal(res.readOnlyReason, 'corrupt')
      assert.equal(res.rawBody, bad)
      assert.ok(res.errorMessage)
    }
  })

  test('generateObjectId creates distinct prefixed ids', () => {
    const ids = new Set()
    for (let i = 0; i < 50; i++) ids.add(generateObjectId('note'))
    assert.equal(ids.size, 50)
    for (const id of ids) assert.match(id, /^note_[a-z0-9]+$/)
  })
})

// ---------------------------------------------------------------------------
// 3. Spatial Index
// ---------------------------------------------------------------------------

describe('SpatialIndex', () => {
  test('preserves back-to-front z-order and filters offscreen objects', () => {
    const objs = [
      { id: 'back', type: 'shape', x: 0, y: 0, width: 100, height: 100, shape: 'rectangle' },
      { id: 'far', type: 'shape', x: 5000, y: 5000, width: 100, height: 100, shape: 'rectangle' },
      { id: 'mid', type: 'note', x: 20, y: 20, width: 100, height: 100, text: 'mid' },
      { id: 'front', type: 'text', x: 40, y: 40, width: 80, height: 30, text: 'front' },
    ]
    const index = new SpatialIndex(256)
    index.rebuild(objs)

    const hits = index.queryRect({ x: -10, y: -10, width: 200, height: 200 })
    assert.deepEqual(
      hits.map(o => o.id),
      ['back', 'mid', 'front'],
    )

    const ptHits = index.queryPoint(50, 50, 4)
    assert.deepEqual(
      ptHits.map(o => o.id),
      ['back', 'mid', 'front'],
    )
  })

  test('returns connectors crossing the viewport even when BOTH endpoints are offscreen', () => {
    const viewport = { x: 400, y: 400, width: 200, height: 200 }
    const objects = [
      // Straight diagonal connector: (-500, -500) -> (1500, 1500) crosses right through (500, 500)
      {
        id: 'conn_straight_cross',
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: -500, y: -500 },
        to: { x: 1500, y: 1500 },
        routing: 'straight',
      },
      // Curved connector between two offscreen nodes whose curve passes through viewport
      {
        id: 'conn_curved_cross',
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: -100, y: 500 },
        to: { x: 1100, y: 500 },
        routing: 'curved',
      },
      // Elbow connector whose vertical drop passes through viewport at x = 500
      {
        id: 'conn_elbow_cross',
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: 100, y: 100 },
        to: { x: 900, y: 900 },
        routing: 'elbow',
      },
      // Straight connector completely missing the viewport (even though a loose bbox might be nearby)
      {
        id: 'conn_miss',
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: 0, y: 0 },
        to: { x: 1200, y: 50 },
        routing: 'straight',
      },
    ]

    const index = new SpatialIndex(256)
    index.rebuild(objects)
    const visible = index.queryRect(viewport).map(o => o.id)

    assert.deepEqual(visible, ['conn_straight_cross', 'conn_curved_cross', 'conn_elbow_cross'])
  })
})

// ---------------------------------------------------------------------------
// 4. Geometry: Camera, Connectors, Strokes, Frames, Resize, Thaana RTL
// ---------------------------------------------------------------------------

describe('geometry: camera & coordinates', () => {
  test('screenToWorld, worldToScreen, zoomCameraAt, and fitBounds work cleanly', () => {
    const cam = { x: 120, y: -40, zoom: 1.5 }
    const worldPt = { x: 340, y: 210 }
    const screenPt = worldToScreen(worldPt, cam)
    const back = screenToWorld(screenPt, cam)
    assert.ok(Math.abs(back.x - worldPt.x) < 1e-9)
    assert.ok(Math.abs(back.y - worldPt.y) < 1e-9)

    // Zooming at a focal screen point keeps the underlying world coordinate stationary
    const focalScreen = { x: 400, y: 300 }
    const worldBefore = screenToWorld(focalScreen, cam)
    const zoomed = zoomCameraAt(cam, 2, focalScreen)
    assert.equal(zoomed.zoom, 3)
    const worldAfter = screenToWorld(focalScreen, zoomed)
    assert.ok(Math.abs(worldAfter.x - worldBefore.x) < 1e-9)
    assert.ok(Math.abs(worldAfter.y - worldBefore.y) < 1e-9)

    // Clamping zoom bounds
    assert.equal(zoomCameraAt(cam, 100, focalScreen, 0.1, 5).zoom, 5)
    assert.equal(zoomCameraAt(cam, 0.001, focalScreen, 0.1, 5).zoom, 0.1)

    // Empty board camera helpers never produce NaN
    assert.equal(computeSceneBounds([]), null)
    const emptyFit = fitBounds(null, 1280, 800)
    assert.deepEqual(emptyFit, homeCamera())

    // Non-empty bounds center cleanly in viewport
    const bounds = { x: 100, y: 200, width: 600, height: 400 }
    const fitted = fitBounds(bounds, 1000, 800, 100)
    const centerScreen = worldToScreen({ x: 400, y: 400 }, fitted)
    assert.ok(Math.abs(centerScreen.x - 500) < 1e-6)
    assert.ok(Math.abs(centerScreen.y - 400) < 1e-6)
  })
})

describe('geometry: connectors, frames, strokes, hit testing & resizing', () => {
  test('connector attach, move/resize follow, delete detach, and routing hit tests', () => {
    const boxA = { id: 'a', type: 'shape', x: 0, y: 100, width: 120, height: 80, shape: 'rounded' }
    const boxB = { id: 'b', type: 'shape', x: 320, y: 200, width: 120, height: 80, shape: 'rounded' }

    // Snap near boxA right anchor (120, 140)
    const snappedFrom = attachConnectorEnd({ x: 128, y: 136 }, [boxA, boxB], 24)
    assert.equal(snappedFrom.objectId, 'a')
    assert.equal(snappedFrom.side, 'right')
    assert.equal(snappedFrom.x, 120)
    assert.equal(snappedFrom.y, 140)

    // Far point floats freely
    const floating = attachConnectorEnd({ x: 900, y: 900 }, [boxA, boxB], 24)
    assert.equal(floating.objectId, undefined)
    assert.equal(floating.x, 900)
    assert.equal(floating.y, 900)

    const conn = {
      id: 'c1',
      type: 'connector',
      x: 0,
      y: 0,
      width: 0,
      height: 0,
      from: snappedFrom,
      to: { x: 320, y: 240, objectId: 'b', side: 'left', anchorX: 0, anchorY: 0.5 },
      routing: 'curved',
    }

    // Move boxA by (+50, +30) and verify attached connector follows
    const movedA = { ...boxA, x: 50, y: 130 }
    const updated = recomputeAttachedConnectors([movedA, boxB, conn], ['a'])
    const updatedConn = updated.find(o => o.id === 'c1')
    assert.equal(updatedConn.from.x, 170)
    assert.equal(updatedConn.from.y, 170)
    assert.equal(updatedConn.to.x, 320)
    assert.equal(updatedConn.to.y, 240)

    // Hit test curved, straight, and elbow connectors at their midpoints
    const map = buildObjectMap(updated)
    for (const routing of ['straight', 'curved', 'elbow']) {
      const testConn = { ...updatedConn, routing }
      const path = connectorControlPoints(testConn, map)
      assert.equal(hitTestConnector(path.midpoint, testConn, map, 8), true, `${routing} midpoint hit`)
      assert.equal(hitTestConnector({ x: -500, y: -500 }, testConn, map, 8), false)
    }

    // Delete boxA -> connector survives with objectId cleared & last world (x, y) preserved
    const afterDelete = detachConnectorsForDeleted(updated, ['a'])
    assert.equal(afterDelete.some(o => o.id === 'a'), false)
    const detached = afterDelete.find(o => o.id === 'c1')
    assert.equal(detached.from.objectId, undefined)
    assert.equal(detached.from.x, 170)
    assert.equal(detached.from.y, 170)
    assert.equal(detached.to.objectId, 'b')
    const resolvedAfter = resolveConnectorEndpoints(detached, buildObjectMap(afterDelete))
    assert.equal(resolvedAfter.from.x, 170)
    assert.equal(resolvedAfter.from.y, 170)
  })

  test('frame move-with-contents uses explicit frameId only, never visual overlap', () => {
    const frame = { id: 'f1', type: 'frame', x: 0, y: 0, width: 400, height: 300, title: 'Group' }
    const member = { id: 'm1', type: 'note', x: 40, y: 40, width: 100, height: 100, text: 'in', frameId: 'f1' }
    const overlappingNonMember = { id: 'o1', type: 'note', x: 160, y: 40, width: 100, height: 100, text: 'overlap' }
    const objects = [frame, member, overlappingNonMember]

    const expanded = expandWithFrameMembers(['f1'], objects)
    assert.equal(expanded.has('f1'), true)
    assert.equal(expanded.has('m1'), true)
    assert.equal(expanded.has('o1'), false, 'visual overlap alone must not establish membership')

    // Frame hit test: header & border hit, deep interior misses
    assert.equal(hitTestObject({ x: 50, y: -10 }, frame), true, 'frame header hit')
    assert.equal(hitTestObject({ x: 2, y: 150 }, frame), true, 'frame left border hit')
    assert.equal(hitTestObject({ x: 200, y: 150 }, frame), false, 'frame interior does not intercept')
  })

  test('shape hit tests accurately distinguish diamond, ellipse, and triangle', () => {
    const diamond = { id: 'd', type: 'shape', x: 0, y: 0, width: 100, height: 100, shape: 'diamond' }
    assert.equal(hitTestObject({ x: 50, y: 50 }, diamond), true)
    assert.equal(hitTestObject({ x: 5, y: 5 }, diamond, undefined, 2), false, 'diamond corner is outside')

    const ellipse = { id: 'e', type: 'shape', x: 0, y: 0, width: 100, height: 100, shape: 'ellipse' }
    assert.equal(hitTestObject({ x: 50, y: 50 }, ellipse), true)
    assert.equal(hitTestObject({ x: 4, y: 4 }, ellipse, undefined, 2), false, 'ellipse corner is outside')

    const tri = { id: 't', type: 'shape', x: 0, y: 0, width: 100, height: 100, shape: 'triangle' }
    assert.equal(hitTestObject({ x: 50, y: 80 }, tri), true)
    assert.equal(hitTestObject({ x: 5, y: 5 }, tri, undefined, 2), false, 'triangle top-left is outside')
  })

  test('stroke normalization, hit test, drag-eraser segment test, and resizing', () => {
    // Straight collinear line with 50 samples should decimate cleanly
    const raw = []
    for (let i = 0; i <= 50; i++) {
      raw.push([100 + i * 4, 200 + i * 2, 0.5 + (i / 100)])
    }
    const norm = normalizeStrokePoints(raw, 0.6)
    assert.equal(norm.x, 100)
    assert.equal(norm.y, 200)
    assert.equal(norm.width, 200)
    assert.equal(norm.height, 100)
    assert.ok(norm.points.length < raw.length, 'RDP decimation reduces redundant collinear points')
    assert.deepEqual(norm.points[0].slice(0, 2), [0, 0])
    assert.deepEqual(norm.points[norm.points.length - 1].slice(0, 2), [200, 100])

    const stroke = { id: 's1', type: 'stroke', ...norm, style: { strokeWidth: 3 } }
    assert.equal(hitTestStroke({ x: 200, y: 250 }, stroke, 6), true)
    assert.equal(hitTestStroke({ x: 200, y: 310 }, stroke, 6), false)

    // Drag-eraser swipe crossing perpendicular to the stroke
    assert.equal(strokeIntersectsSegment(stroke, { x: 180, y: 200 }, { x: 220, y: 300 }, 6), true)
    assert.equal(strokeIntersectsSegment(stroke, { x: 0, y: 0 }, { x: 50, y: 50 }, 6), false)

    // Resizing scales stroke points cleanly and enforces min dimensions
    const handles = getResizeHandles({ x: 100, y: 200, width: 200, height: 100 })
    assert.equal(handles.length, 8)
    const doubled = resizeObject(stroke, 'se', 200, 100, false)
    assert.equal(doubled.width, 400)
    assert.equal(doubled.height, 200)
    assert.deepEqual(doubled.points[doubled.points.length - 1].slice(0, 2), [400, 200])

    const clamped = resizeObject(stroke, 'nw', 500, 500, false, 24, 24)
    assert.equal(clamped.width, 24)
    assert.equal(clamped.height, 24)
    assert.equal(clamped.x + clamped.width, stroke.x + stroke.width)
  })

  test('Thaana and BiDi text direction resolution', () => {
    assert.equal(isThaanaText('ދިވެހި ބަސް'), true)
    assert.equal(isThaanaText('Hello Reef'), false)
    assert.equal(resolveTextDir('ދިވެހި ބަސް', 'auto'), 'rtl')
    assert.equal(resolveTextDir('123 ދިވެހި', 'auto'), 'rtl')
    assert.equal(resolveTextDir('Survey plan', 'auto'), 'ltr')
    assert.equal(resolveTextDir('ދިވެހި', 'ltr'), 'ltr')
    assert.equal(resolveTextDir('Survey plan', 'rtl'), 'rtl')
  })
})

// ---------------------------------------------------------------------------
// 5. History: Delete+Detach Undo, Multi-Stroke Eraser Undo, 100-step Cap
// ---------------------------------------------------------------------------

describe('CanvasHistory', () => {
  test('deleting an object detaches connectors and undo restores BOTH object and bindings', () => {
    const history = new CanvasHistory(100)
    const box = { id: 'box1', type: 'shape', x: 20, y: 40, width: 120, height: 60, shape: 'rounded' }
    const conn = {
      id: 'conn1',
      type: 'connector',
      x: 140,
      y: 70,
      width: 160,
      height: 10,
      from: { x: 140, y: 70, objectId: 'box1', side: 'right', anchorX: 1, anchorY: 0.5 },
      to: { x: 300, y: 70 },
      routing: 'straight',
    }
    const before = { version: 1, objects: [box, conn], meta: { background: 'dots', gridSize: 24 } }
    const after = {
      ...before,
      objects: detachConnectorsForDeleted(before.objects, ['box1']),
    }

    assert.equal(after.objects.length, 1)
    assert.equal(after.objects[0].from.objectId, undefined)
    assert.equal(after.objects[0].from.x, 140)

    history.push(before, after, 'Delete shape')
    assert.equal(history.canUndo, true)
    assert.equal(history.canRedo, false)

    const undone = history.undo(after)
    assert.ok(undone)
    assert.equal(undone.objects.length, 2)
    assert.equal(undone.objects[0].id, 'box1')
    assert.equal(undone.objects[1].from.objectId, 'box1')
    assert.equal(undone.objects[1].from.side, 'right')

    const redone = history.redo(undone)
    assert.ok(redone)
    assert.equal(redone.objects.length, 1)
    assert.equal(redone.objects[0].from.objectId, undefined)
  })

  test('single eraser swipe removing multiple strokes is one atomic undoable transaction', () => {
    const history = new CanvasHistory(100)
    const strokes = [0, 1, 2, 3].map(i => ({
      id: `s${i}`,
      type: 'stroke',
      x: i * 30,
      y: 0,
      width: 10,
      height: 100,
      points: [
        [0, 0, 0.5],
        [0, 100, 0.5],
      ],
    }))
    const before = { version: 1, objects: strokes, meta: { background: 'dots', gridSize: 24 } }

    // Swipe across strokes s0, s1, s2 (missing s3 at x=90)
    const hitIds = new Set(
      strokes
        .filter(s => strokeIntersectsSegment(s, { x: -10, y: 50 }, { x: 70, y: 50 }, 6))
        .map(s => s.id),
    )
    assert.deepEqual([...hitIds], ['s0', 's1', 's2'])

    const after = {
      ...before,
      objects: before.objects.filter(o => !hitIds.has(o.id)),
    }
    history.push(before, after, 'Erase strokes')
    assert.equal(history.undoCount, 1)

    const restored = history.undo(after)
    assert.deepEqual(
      restored.objects.map(o => o.id),
      ['s0', 's1', 's2', 's3'],
    )
  })

  test('caps history depth at 100 transactions and clears cleanly', () => {
    const history = new CanvasHistory(100)
    let scene = createEmptyScene()
    for (let i = 0; i < 120; i++) {
      const next = {
        ...scene,
        objects: [
          ...scene.objects,
          { id: `n_${i}`, type: 'note', x: i * 10, y: 0, width: 80, height: 60, text: `#${i}` },
        ],
      }
      history.push(scene, next, `Add ${i}`)
      scene = next
    }
    assert.equal(history.undoCount, 100)
    history.clear()
    assert.equal(history.canUndo, false)
    assert.equal(history.canRedo, false)
  })
})

// ---------------------------------------------------------------------------
// 6. Renderer Headless Smoke Test (Light + Dark + LOD + Culling)
// ---------------------------------------------------------------------------

function createMockCtx() {
  let ops = 0
  const noop = () => {
    ops += 1
  }
  return {
    get ops() {
      return ops
    },
    fillStyle: '#000',
    strokeStyle: '#000',
    lineWidth: 1,
    lineCap: 'butt',
    lineJoin: 'miter',
    globalAlpha: 1,
    font: '14px sans-serif',
    textAlign: 'left',
    textBaseline: 'top',
    direction: 'ltr',
    shadowColor: 'transparent',
    shadowBlur: 0,
    shadowOffsetX: 0,
    shadowOffsetY: 0,
    save: noop,
    restore: noop,
    setTransform: noop,
    scale: noop,
    translate: noop,
    rotate: noop,
    beginPath: noop,
    closePath: noop,
    moveTo: noop,
    lineTo: noop,
    quadraticCurveTo: noop,
    bezierCurveTo: noop,
    arc: noop,
    arcTo: noop,
    ellipse: noop,
    rect: noop,
    clip: noop,
    fill: noop,
    stroke: noop,
    fillRect: noop,
    strokeRect: noop,
    fillText: noop,
    setLineDash: noop,
    measureText: text => ({ width: String(text).length * 7.5 }),
  }
}

describe('renderer: headless Canvas2D smoke & LOD verification', () => {
  test('renders all object types, Thaana RTL, overlays, culling, and distant LOD in light & dark themes', () => {
    const scene = createEmptyScene()
    scene.objects = [
      { id: 'f1', type: 'frame', x: 0, y: 0, width: 700, height: 420, title: 'ރީފް ސާވޭ' },
      { id: 's1', type: 'shape', x: 20, y: 40, width: 160, height: 60, shape: 'pill', label: 'Check the tide' },
      { id: 's2', type: 'shape', x: 240, y: 30, width: 140, height: 110, shape: 'diamond', label: 'Safe to\ndive?' },
      { id: 's3', type: 'shape', x: 460, y: 40, width: 160, height: 60, shape: 'rounded', label: 'Survey by boat' },
      { id: 's4', type: 'shape', x: 460, y: 140, width: 160, height: 60, shape: 'triangle', label: 'Alert' },
      { id: 's5', type: 'shape', x: 460, y: 240, width: 160, height: 60, shape: 'ellipse', label: 'Done' },
      { id: 'n1', type: 'note', x: 40, y: 200, width: 180, height: 110, rotation: -2, text: 'މޫސުން ޗެކް ކުރޭ', style: { noteColor: 'yellow' } },
      { id: 't1', type: 'text', x: 20, y: -50, width: 420, height: 40, text: 'How should we sample the reef?', style: { fontSize: 28 } },
      {
        id: 'st1',
        type: 'stroke',
        x: 20,
        y: 120,
        width: 140,
        height: 20,
        points: [
          [0, 10, 0.3],
          [40, 2, 0.7],
          [90, 16, 0.8],
          [140, 8, 0.4],
        ],
        style: { strokeColor: '#1e40af', strokeWidth: 3 },
      },
      {
        id: 'c1',
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: 180, y: 70, objectId: 's1', side: 'right' },
        to: { x: 240, y: 85, objectId: 's2', side: 'left' },
        routing: 'straight',
      },
      {
        id: 'c2',
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: 380, y: 85, objectId: 's2', side: 'right' },
        to: { x: 460, y: 70, objectId: 's3', side: 'left' },
        label: 'Yes',
        routing: 'elbow',
      },
      {
        id: 'c3',
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: 220, y: 255, objectId: 'n1', side: 'right' },
        to: { x: 310, y: 140, objectId: 's2', side: 'bottom' },
        routing: 'curved',
      },
      {
        id: 'card1',
        type: 'card',
        x: 240,
        y: 220,
        width: 200,
        height: 140,
        cardKind: 'spreadsheet',
        title: 'Coral cover',
        target: { sheetName: 'Sites', rangeRef: 'B3:D6' },
      },
      // Offscreen card to verify culling
      { id: 'card_far', type: 'card', x: 8000, y: 8000, width: 240, height: 160, cardKind: 'document', title: 'Far away' },
    ]

    const index = new SpatialIndex(256)
    index.rebuild(scene.objects)

    for (const theme of [LIGHT_CANVAS_THEME, DARK_CANVAS_THEME]) {
      const ctx = createMockCtx()
      const metrics = renderCanvas(ctx, { width: 1200, height: 800, dpr: 2 }, scene, {
        camera: { x: -100, y: -100, zoom: 1 },
        theme,
        spatialIndex: index,
        selectedIds: new Set(['card1']),
        focusedId: 's1',
        activeTool: 'connector',
        hoveredId: 's2',
        marqueeRect: { x: 10, y: 10, width: 100, height: 80 },
        activeStroke: {
          points: [
            [0, 0, 0.5],
            [20, 10, 0.8],
            [40, 5, 0.4],
          ],
          color: '#1e40af',
          width: 3,
        },
        eraserTrail: [
          { x: 0, y: 0 },
          { x: 30, y: 20 },
        ],
      })
      assert.equal(metrics.totalCount, scene.objects.length)
      assert.equal(metrics.visibleCount, scene.objects.length - 1, 'offscreen card culled')
      assert.equal(metrics.lodActive, false)
      assert.ok(ctx.ops > 50)
    }

    // Verify distant LOD activates below 0.35 zoom
    const lodCtx = createMockCtx()
    const lodMetrics = renderCanvas(lodCtx, { width: 1200, height: 800 }, scene, {
      camera: { x: -1000, y: -1000, zoom: 0.25 },
      theme: LIGHT_CANVAS_THEME,
      spatialIndex: index,
    })
    assert.equal(lodMetrics.lodActive, true)
  })
})

// ---------------------------------------------------------------------------
// 7. Scale Benchmark: 1,000 Mixed Cards + 500 Dense Strokes
// ---------------------------------------------------------------------------

describe('scale benchmark', () => {
  test('SpatialIndex handles 1,000 mixed cards + 500 dense strokes smoothly (< 2ms/query)', () => {
    const objects = []
    const cardKinds = ['document', 'presentation', 'spreadsheet', 'media', 'url']

    // 1,000 mixed cards in a 40x25 grid (world ~14,000 x 6,000)
    for (let i = 0; i < 1000; i++) {
      const col = i % 40
      const row = Math.floor(i / 40)
      objects.push({
        id: `card_${i}`,
        type: 'card',
        x: col * 340,
        y: row * 240,
        width: 280,
        height: 180,
        cardKind: cardKinds[i % cardKinds.length],
        docId: `doc_${i}`,
        title: `Card ${i}`,
      })
    }

    // 100 connectors linking neighboring cards
    for (let i = 0; i < 100; i++) {
      const fromCol = i % 39
      const row = Math.floor(i / 39)
      const fromId = `card_${row * 40 + fromCol}`
      const toId = `card_${row * 40 + fromCol + 1}`
      objects.push({
        id: `conn_${i}`,
        type: 'connector',
        x: 0,
        y: 0,
        width: 0,
        height: 0,
        from: { x: 0, y: 0, objectId: fromId, side: 'right' },
        to: { x: 0, y: 0, objectId: toId, side: 'left' },
        routing: i % 2 === 0 ? 'curved' : 'elbow',
      })
    }

    // 500 dense strokes (40 points each = 20,000 vertices)
    for (let s = 0; s < 500; s++) {
      const bx = (s % 25) * 450 + 50
      const by = Math.floor(s / 25) * 280 + 40
      const pts = []
      for (let p = 0; p < 40; p++) {
        pts.push([p * 6, Math.sin(p * 0.4) * 24 + 24, 0.3 + (p % 10) * 0.06])
      }
      objects.push({
        id: `stroke_${s}`,
        type: 'stroke',
        x: bx,
        y: by,
        width: 234,
        height: 48,
        points: pts,
        style: { strokeColor: '#1e40af', strokeWidth: 2.5 },
      })
    }

    const index = new SpatialIndex(256)
    const tRebuild0 = performance.now()
    index.rebuild(objects)
    const rebuildMs = performance.now() - tRebuild0

    let totalHits = 0
    const tQuery0 = performance.now()
    for (let q = 0; q < 100; q++) {
      const vx = (q * 137) % 12000
      const vy = (q * 97) % 5000
      const hits = index.queryRect({ x: vx, y: vy, width: 1440, height: 900 })
      totalHits += hits.length
    }
    const query100Ms = performance.now() - tQuery0
    const avgQueryMs = query100Ms / 100

    console.log(
      `[canvas-bench] objects=${objects.length} rebuild=${rebuildMs.toFixed(2)}ms 100xQuery=${query100Ms.toFixed(2)}ms avgQuery=${avgQueryMs.toFixed(3)}ms avgVisible=${(totalHits / 100).toFixed(1)}`,
    )

    assert.ok(totalHits > 0, 'viewport queries should find visible objects')
    assert.ok(rebuildMs < 150, `SpatialIndex.rebuild took ${rebuildMs.toFixed(2)}ms (expected < 150ms)`)
    assert.ok(avgQueryMs < 2, `Average queryRect took ${avgQueryMs.toFixed(3)}ms (expected < 2ms)`)
  })
})

describe('canvas parity: unknown cardKind preservation, extended CardTarget & chart/browser LOD', () => {
  test('preserves unknown cardKind and round-trips chart & browser CardTarget fields', () => {
    const raw = '```edzet-canvas\n' + JSON.stringify({
      version: 1,
      meta: { background: 'grid', gridSize: 24 },
      objects: [
        {
          id: 'c_future',
          type: 'card',
          cardKind: 'future_widget',
          title: 'Plugin Widget',
          x: 0,
          y: 0,
          width: 240,
          height: 160,
        },
        {
          id: 'c_chart',
          type: 'card',
          cardKind: 'spreadsheet',
          docId: 'wb-1',
          title: 'Q4 Chart',
          x: 280,
          y: 0,
          width: 360,
          height: 260,
          target: {
            mode: 'chart',
            sheetName: 'Sales',
            rangeRef: 'A1:C5',
            chartId: 'ch-9',
          },
        },
        {
          id: 'c_web',
          type: 'card',
          cardKind: 'browser',
          docId: 'br-1',
          url: 'https://edzet.com',
          title: 'Edzet',
          x: 680,
          y: 0,
          width: 320,
          height: 224,
          target: {
            browserDocId: 'br-1',
            trailNodeId: 'n1',
            annotationId: 'c2',
            faviconUrl: 'https://edzet.com/favicon.ico',
            snapshotAsset: 'assets/browser-snap-1.jpg',
            capturedAt: '2026-12-18T10:00:00Z',
            excerpt: 'Quoted excerpt text',
            anchorColor: 'green',
          },
        },
      ],
    }) + '\n```\n'

    const parsed = parseCanvasBody(raw)
    assert.equal(parsed.corrupt, false)
    assert.equal(parsed.scene.objects.length, 3)
    assert.equal(parsed.scene.objects[0].cardKind, 'future_widget')
    assert.equal(parsed.scene.objects[1].target?.chartId, 'ch-9')
    assert.equal(parsed.scene.objects[1].target?.mode, 'chart')
    assert.equal(parsed.scene.objects[2].cardKind, 'browser')
    assert.equal(parsed.scene.objects[2].target?.snapshotAsset, 'assets/browser-snap-1.jpg')
    assert.equal(parsed.scene.objects[2].target?.anchorColor, 'green')

    const reparsed = parseCanvasBody(serializeCanvasBody(parsed.scene))
    assert.equal(reparsed.scene.objects[0].cardKind, 'future_widget')
    assert.equal(reparsed.scene.objects[1].target?.chartId, 'ch-9')
    assert.equal(reparsed.scene.objects[2].target?.excerpt, 'Quoted excerpt text')
  })
})

describe('canvas image fill mode & optional fixed aspect ratio', () => {
  test('isPureImageMediaCard and defaultChromeHeightForCard distinguish chromeless images from headered cards', () => {
    const imgCard = { cardKind: 'media', asset: 'assets/photo.png', target: { mediaKind: 'image' } }
    const imgByExt = { cardKind: 'media', asset: 'assets/diagram.svg' }
    const audioCard = { cardKind: 'media', asset: 'assets/clip.mp3', target: { mediaKind: 'audio' } }
    const audioByExt = { cardKind: 'media', asset: 'assets/voice.m4a' }
    const videoCard = { cardKind: 'media', asset: 'assets/demo.mp4', target: { mediaKind: 'video' } }
    const videoByExt = { cardKind: 'media', asset: 'assets/reel.webm' }
    const docCard = { cardKind: 'document', docId: 'doc-1' }
    const urlSnapCard = { cardKind: 'url', url: 'https://example.com', target: { snapshotAsset: 'assets/snap.png' } }
    const browserCard = { cardKind: 'browser', docId: 'br-1' }

    assert.equal(CARD_IMAGE_CHROME_HEIGHT, 0)
    assert.equal(isPureImageMediaCard(imgCard), true)
    assert.equal(isPureImageMediaCard(imgByExt), true)
    assert.equal(defaultChromeHeightForCard(imgCard), 0)
    assert.equal(defaultChromeHeightForCard(imgByExt), 0)

    assert.equal(isPureImageMediaCard(audioCard), false)
    assert.equal(isPureImageMediaCard(audioByExt), false)
    assert.equal(isPureImageMediaCard(videoCard), false)
    assert.equal(isPureImageMediaCard(videoByExt), false)
    assert.equal(isPureImageMediaCard(imgCard, 'video'), false)
    assert.equal(isPureImageMediaCard(docCard), false)
    assert.equal(isPureImageMediaCard(urlSnapCard), false)
    assert.equal(isPureImageMediaCard(browserCard), false)

    assert.equal(defaultChromeHeightForCard(audioCard), CARD_DEFAULT_CHROME_HEIGHT)
    assert.equal(defaultChromeHeightForCard(videoCard), CARD_DEFAULT_CHROME_HEIGHT)
    assert.equal(defaultChromeHeightForCard(urlSnapCard), CARD_DEFAULT_CHROME_HEIGHT)
  })

  test('fitCardToImageRatio uses chromeHeight=0 for chromeless image cards and respects chromeHeight for web snapshots', () => {
    const portraitImageCard = {
      id: 'card_img_1',
      type: 'card',
      cardKind: 'media',
      asset: 'assets/tile.png',
      title: 'Tile',
      x: 40,
      y: 60,
      width: 300,
      height: 210,
      target: { mediaKind: 'image', lockAspectRatio: true },
    }
    // Chromeless image card defaults to chromeHeight=0, chromeWidth=0 -> exact 2:3 ratio (300 x 450)
    const fittedPure = fitCardToImageRatio(portraitImageCard, 600, 900)
    assert.equal(fittedPure.x, 40)
    assert.equal(fittedPure.y, 60)
    assert.equal(fittedPure.width, 300)
    assert.equal(fittedPure.height, 450)

    // Wide panorama (2000x200 = 10:1) on chromeless image card respects minHeight=88 -> width = 880, height = 88
    const widePure = fitCardToImageRatio(portraitImageCard, 2000, 200, 0, 160, 88)
    assert.equal(widePure.height, 88)
    assert.equal(widePure.width, 880)

    // Headered web snapshot card retains 36px vertical chrome + 2px border width
    const snapshotCard = {
      id: 'card_snap_1',
      type: 'card',
      cardKind: 'url',
      url: 'https://example.com',
      title: 'Snapshot',
      x: 40,
      y: 60,
      width: 302, // 300px inner width + 2px border
      height: 210,
      target: { snapshotAsset: 'assets/snap.png', lockAspectRatio: true },
    }
    const fittedSnap = fitCardToImageRatio(snapshotCard, 600, 900)
    assert.equal(fittedSnap.width, 302)
    assert.equal(fittedSnap.height, 486)

    // Wide panorama (2000x200 = 10:1) on headered card respects minHeight=88 (minInnerH=52)
    const wideSnap = fitCardToImageRatio(snapshotCard, 2000, 200, CARD_DEFAULT_CHROME_HEIGHT, 160, 88)
    assert.equal(wideSnap.height, 88)
    assert.equal(wideSnap.width, 52 * 10 + CARD_CHROME_WIDTH)

    // Web snapshot with compact excerpt chrome (chromeHeight=78)
    const withCaption = fitCardToImageRatio(snapshotCard, 1200, 600, 78)
    assert.equal(withCaption.width, 302)
    assert.equal(withCaption.height, 150 + 78)

    // Invalid natural dimensions return the original card unchanged
    assert.equal(fitCardToImageRatio(portraitImageCard, 0, 0), portraitImageCard)
  })

  test('resizeCardWithImageRatio keeps exact ratio for chromeless image cards (chromeHeight=0) and headered cards', () => {
    // 4:3 chromeless pure image card (360 x 270, chromeHeight = 0)
    const pureCard = {
      id: 'card_img_pure',
      type: 'card',
      cardKind: 'media',
      asset: 'assets/photo.jpg',
      title: 'Photo',
      x: 100,
      y: 100,
      width: 360,
      height: 270,
      target: { mediaKind: 'image', lockAspectRatio: true },
    }
    const ratio = 4 / 3

    // Drag SE corner wider by +120 -> 480 x 360 with zero header chrome
    const pureSe = resizeCardWithImageRatio(pureCard, 'se', 120, 40, ratio, 0)
    assert.equal(pureSe.x, 100)
    assert.equal(pureSe.y, 100)
    assert.ok(Math.abs(pureSe.width / pureSe.height - ratio) < 1e-6)
    assert.equal(Math.round(pureSe.width), 480)
    assert.equal(Math.round(pureSe.height), 360)

    // Default chromeHeight for pure image media card is also 0
    const pureDefault = resizeCardWithImageRatio(pureCard, 'e', 120, 0, ratio)
    assert.ok(Math.abs(pureDefault.width / pureDefault.height - ratio) < 1e-6)
    assert.equal(Math.round(pureDefault.width), 480)
    assert.equal(Math.round(pureDefault.height), 360)

    // 4:3 image inside headered web snapshot card (inner 360x270 + 2px border + 36px vertical chrome)
    const card = {
      id: 'card_snap_2',
      type: 'card',
      cardKind: 'url',
      url: 'https://example.com',
      title: 'Snapshot',
      x: 100,
      y: 100,
      width: 362,
      height: 306,
      target: { snapshotAsset: 'assets/snap.jpg', lockAspectRatio: true },
    }

    // Drag SE corner wider by +120 -> innerW = 480, innerH = 360 -> card = 482 x 396
    const se = resizeCardWithImageRatio(card, 'se', 120, 40, ratio, CARD_DEFAULT_CHROME_HEIGHT)
    assert.equal(se.x, 100)
    assert.equal(se.y, 100)
    assert.ok(Math.abs((se.width - CARD_CHROME_WIDTH) / (se.height - CARD_DEFAULT_CHROME_HEIGHT) - ratio) < 1e-6)
    assert.equal(Math.round(se.width), 482)
    assert.equal(Math.round(se.height), 396)

    // Drag NW corner inward -> bottom-right anchor stays fixed at (462, 406)
    const nw = resizeCardWithImageRatio(card, 'nw', 80, 20, ratio, CARD_DEFAULT_CHROME_HEIGHT)
    assert.ok(Math.abs(nw.x + nw.width - 462) < 1e-6)
    assert.ok(Math.abs(nw.y + nw.height - 406) < 1e-6)
    assert.ok(Math.abs((nw.width - CARD_CHROME_WIDTH) / (nw.height - CARD_DEFAULT_CHROME_HEIGHT) - ratio) < 1e-6)

    // Drag E edge -> vertical center stays fixed at y=253 and ratio holds
    const east = resizeCardWithImageRatio(card, 'e', 200, 0, ratio, CARD_DEFAULT_CHROME_HEIGHT)
    assert.ok(Math.abs(east.y + east.height / 2 - 253) < 1e-6)
    assert.ok(Math.abs((east.width - CARD_CHROME_WIDTH) / (east.height - CARD_DEFAULT_CHROME_HEIGHT) - ratio) < 1e-6)
  })

  test('Canvas2D renderer draws chromeless image cards without header bar or title in both LOD and fallback modes', () => {
    const ops = []
    const ctx = {
      save() {},
      restore() {},
      scale() {},
      translate() {},
      rotate() {},
      setTransform() {},
      clearRect() {},
      fillRect(x, y, w, h) { ops.push({ op: 'fillRect', x, y, w, h }) },
      strokeRect() {},
      beginPath() {},
      closePath() {},
      moveTo() {},
      lineTo() {},
      arc() {},
      arcTo() {},
      ellipse() {},
      quadraticCurveTo() {},
      bezierCurveTo() {},
      rect() {},
      clip() {},
      fill() { ops.push({ op: 'fill' }) },
      stroke() { ops.push({ op: 'stroke' }) },
      setLineDash() {},
      measureText(t) { return { width: String(t).length * 7 } },
      fillText(text, x, y) { ops.push({ op: 'fillText', text: String(text), x, y }) },
      drawImage(...args) { ops.push({ op: 'drawImage', args }) },
      createLinearGradient() { return { addColorStop() {} } },
    }

    const scene = createEmptyScene()
    scene.objects = [
      {
        id: 'card_pure_img',
        type: 'card',
        cardKind: 'media',
        asset: 'assets/photo.png',
        title: 'SecretImageHeaderTitle',
        x: 40,
        y: 40,
        width: 300,
        height: 200,
        target: { mediaKind: 'image' },
      },
      {
        id: 'card_doc',
        type: 'card',
        cardKind: 'document',
        docId: 'doc-1',
        title: 'DocumentHeaderTitle',
        x: 400,
        y: 40,
        width: 260,
        height: 160,
      },
      {
        id: 'card_audio',
        type: 'card',
        cardKind: 'media',
        asset: 'assets/sample.mp3',
        title: 'AudioHeaderTitle',
        x: 400,
        y: 240,
        width: 260,
        height: 96,
        target: { mediaKind: 'audio' },
      },
    ]

    // 1. Canvas2D fallback (non-LOD, no DOM overlay)
    ops.length = 0
    const mockImg = { naturalWidth: 600, naturalHeight: 400 }
    renderCanvas(ctx, { width: 1000, height: 600, dpr: 1 }, scene, {
      camera: homeCamera(),
      theme: LIGHT_CANVAS_THEME,
      cardImages: new Map([['card_pure_img', mockImg]]),
      animateConnectors: false,
    })
    const drawnTexts = ops.filter(o => o.op === 'fillText').map(o => o.text)
    assert.ok(!drawnTexts.some(t => t.includes('SecretImageHeaderTitle')), 'image card must never draw title header text')
    assert.ok(!drawnTexts.some(t => t.toLowerCase() === 'image'), 'image card must never draw Image subtext badge')
    assert.ok(drawnTexts.some(t => t.includes('DocumentHeaderTitle')), 'document card must keep header title')
    assert.ok(drawnTexts.some(t => t.includes('AudioHeaderTitle')), 'audio card must keep header title')
    assert.equal(ops.filter(o => o.op === 'drawImage').length, 1, 'image card draws full-bleed image when available')

    // 2. Distant LOD (< 35% zoom)
    ops.length = 0
    const lodMetrics = renderCanvas(ctx, { width: 1000, height: 600, dpr: 1 }, scene, {
      camera: { x: 0, y: 0, zoom: 0.25 },
      theme: LIGHT_CANVAS_THEME,
      cardImages: new Map([['card_pure_img', mockImg]]),
      animateConnectors: false,
    })
    assert.equal(lodMetrics.lodActive, true)
    assert.equal(ops.filter(o => o.op === 'drawImage').length, 1, 'LOD renders full-bleed image without header strip')
    // Ensure no header fillRect was drawn inside the image card rect (x=40..340, y=40..76)
    const imgHeaderRects = ops.filter(
      o => o.op === 'fillRect' && o.x === 40 && o.y === 40 && o.w === 300 && o.h < 100,
    )
    assert.equal(imgHeaderRects.length, 0, 'LOD must not draw a header bar fillRect on pure image cards')
  })

  test('codec round-trips lockAspectRatio and CanvasCardOverlay enforces fill mode (object-fit: cover)', () => {
    const scene = createEmptyScene()
    scene.objects.push(
      {
        id: 'card_locked',
        type: 'card',
        cardKind: 'media',
        asset: 'assets/a.png',
        title: 'Locked Ratio',
        x: 0,
        y: 0,
        width: 302,
        height: 486,
        target: { mediaKind: 'image', lockAspectRatio: true },
      },
      {
        id: 'card_free',
        type: 'card',
        cardKind: 'media',
        asset: 'assets/b.png',
        title: 'Free Fill',
        x: 340,
        y: 0,
        width: 300,
        height: 200,
        target: { mediaKind: 'image' },
      },
    )
    const serialized = serializeCanvasBody(scene)
    assert.ok(serialized.includes('"lockAspectRatio": true'))
    const parsed = parseCanvasBody(serialized)
    assert.equal(parsed.corrupt, false)
    assert.equal(parsed.scene.objects[0].target?.lockAspectRatio, true)
    assert.equal(parsed.scene.objects[1].target?.lockAspectRatio, undefined)

    const overlayCss = readFileSync(new URL('../src/lib/canvas/CanvasCardOverlay.svelte', import.meta.url), 'utf8')
    const mediaImgBlock = overlayCss.match(/\.media-img-body\s+img\s*\{[^}]*\}/)?.[0] ?? ''
    assert.ok(mediaImgBlock.includes('object-fit: cover'), 'media image cards must render in fill mode (object-fit: cover)')
    assert.ok(!mediaImgBlock.includes('object-fit: contain'), 'media image cards must never letterbox with object-fit: contain')

    const clipImgBlock = overlayCss.match(/\.web-snapshot-frame\.element-clip\s+img\s*\{[^}]*\}/)?.[0] ?? ''
    assert.ok(clipImgBlock.includes('object-fit: cover'), 'clipped snapshot cards must render in fill mode (object-fit: cover)')
    assert.ok(!clipImgBlock.includes('object-fit: contain'), 'clipped snapshot cards must never letterbox with object-fit: contain')
  })
})

// ---------------------------------------------------------------------------
// Canvas Finesse: Curve Sampling, Flowing Arrow Glow, DOM Overlay Skipping & Auto-Expand
// ---------------------------------------------------------------------------

describe('canvas finesse: connector sampling, glow rendering & auto-expand pinning', () => {
  test('sampleConnectorPath & extractSubPath accurately sample straight, curved, and rounded elbow connectors', () => {
    assert.equal(ELBOW_CORNER_RADIUS, 14)

    const straight = {
      id: 'c_str',
      type: 'connector',
      x: 0,
      y: 0,
      width: 200,
      height: 20,
      routing: 'straight',
      from: { x: 0, y: 0 },
      to: { x: 200, y: 0 },
      endArrow: 'arrow',
    }
    const sStraight = sampleConnectorPath(straight, [])
    assert.equal(sStraight.isDirectional, true)
    assert.equal(sStraight.reverseFlow, false)
    assert.ok(Math.abs(sStraight.totalLength - 200) < 1e-6)
    const sub = extractSubPath(sStraight, 50, 125)
    assert.equal(sub.length, 2)
    assert.ok(Math.abs(sub[0].x - 50) < 1e-6)
    assert.ok(Math.abs(sub[sub.length - 1].x - 125) < 1e-6)

    // Reverse flow when only startArrow is set
    const revConn = { ...straight, id: 'c_rev', startArrow: 'arrow', endArrow: 'none' }
    const sRev = sampleConnectorPath(revConn, [])
    assert.equal(sRev.isDirectional, true)
    assert.equal(sRev.reverseFlow, true)
    assert.equal(sRev.points[0].x, 200)
    assert.equal(sRev.points[sRev.points.length - 1].x, 0)

    // Non-directional plain connector
    const plainConn = { ...straight, id: 'c_plain', startArrow: 'none', endArrow: 'none' }
    assert.equal(sampleConnectorPath(plainConn, []).isDirectional, false)

    // Curved Bézier connector samples smoothly with monotonic cumulative lengths
    const srcNode = { id: 'src', type: 'note', x: 0, y: 0, width: 120, height: 80, text: 'Src' }
    const dstNode = { id: 'dst', type: 'note', x: 300, y: 120, width: 120, height: 80, text: 'Dst' }
    const curved = {
      id: 'c_curv',
      type: 'connector',
      x: 0,
      y: 0,
      width: 300,
      height: 140,
      routing: 'curved',
      from: { x: 120, y: 40, objectId: 'src', side: 'right' },
      to: { x: 300, y: 160, objectId: 'dst', side: 'left' },
      endArrow: 'arrow',
    }
    const sCurved = sampleConnectorPath(curved, [srcNode, dstNode])
    assert.equal(sCurved.points.length, 41)
    assert.ok(sCurved.totalLength > Math.hypot(180, 120))
    for (let i = 1; i < sCurved.cumLengths.length; i++) {
      assert.ok(sCurved.cumLengths[i] >= sCurved.cumLengths[i - 1])
    }
    const subCurved = extractSubPath(sCurved, sCurved.totalLength * 0.25, sCurved.totalLength * 0.65)
    assert.ok(subCurved.length >= 3)

    // Elbow connector samples rounded 14px circular arcs at orthogonal corners
    const boxA = { id: 'a', type: 'note', x: 0, y: 0, width: 140, height: 100, text: 'A' }
    const boxB = { id: 'b', type: 'note', x: 340, y: 180, width: 140, height: 100, text: 'B' }
    const elbow = {
      id: 'c_elb',
      type: 'connector',
      x: 0,
      y: 0,
      width: 400,
      height: 280,
      routing: 'elbow',
      from: { x: 140, y: 50, objectId: 'a', side: 'right' },
      to: { x: 340, y: 230, objectId: 'b', side: 'left' },
      endArrow: 'arrow',
    }
    const sElbow = sampleConnectorPath(elbow, [boxA, boxB])
    // 2 corners × 7 samples + start + end = 16 points
    assert.ok(sElbow.points.length >= 14)
    assert.ok(sElbow.totalLength > Math.hypot(200, 180))
    const subElbow = extractSubPath(sElbow, 40, sElbow.totalLength - 40)
    assert.ok(subElbow.length >= 4)
  })

  test('renderer skips Canvas2D drawNote & drawTextObject when listed in domOverlayIds and draws deterministic glow', () => {
    const makeSpyCtx = () => {
      const ops = []
      const gradStops = []
      const ctx = {
        fillStyle: '',
        strokeStyle: '',
        lineWidth: 1,
        lineCap: 'butt',
        lineJoin: 'miter',
        globalAlpha: 1,
        font: '',
        textAlign: 'left',
        textBaseline: 'alphabetic',
        shadowColor: '',
        shadowBlur: 0,
        shadowOffsetX: 0,
        shadowOffsetY: 0,
        save() {},
        restore() {},
        setTransform() {},
        scale() {},
        translate() {},
        rotate() {},
        clearRect() {},
        fillRect() {},
        strokeRect() {},
        beginPath() {},
        closePath() {},
        rect() {},
        clip() {},
        moveTo() {},
        lineTo() {},
        quadraticCurveTo() {},
        bezierCurveTo() {},
        arc() {},
        arcTo() {},
        ellipse() {},
        setLineDash() {},
        fill() { ops.push({ op: 'fill', fillStyle: ctx.fillStyle }) },
        stroke() { ops.push({ op: 'stroke', strokeStyle: ctx.strokeStyle, lineWidth: ctx.lineWidth }) },
        fillText(t) { ops.push({ op: 'fillText', text: t }) },
        measureText(t) { return { width: t.length * 8 } },
        createLinearGradient() {
          const g = { addColorStop(off, c) { gradStops.push({ off, c }) } }
          return g
        },
        createRadialGradient() {
          const g = { addColorStop(off, c) { gradStops.push({ off, c }) } }
          return g
        },
      }
      return { ctx, ops, gradStops }
    }

    const scene = createEmptyScene()
    scene.objects = [
      { id: 'n1', type: 'note', x: 20, y: 20, width: 200, height: 140, text: 'Overlay Note' },
      { id: 't1', type: 'text', x: 20, y: 200, width: 200, height: 40, text: 'Overlay Text' },
      {
        id: 'c1',
        type: 'connector',
        x: 220,
        y: 80,
        width: 240,
        height: 40,
        routing: 'curved',
        from: { x: 220, y: 90, objectId: 'n1', side: 'right' },
        to: { x: 460, y: 90 },
        endArrow: 'arrow',
      },
    ]

    // When domOverlayIds includes n1 & t1, neither text should be drawn by Canvas2D
    const spyOverlay = makeSpyCtx()
    renderCanvas(spyOverlay.ctx, { width: 800, height: 600, dpr: 1 }, scene, {
      camera: homeCamera(),
      theme: LIGHT_CANVAS_THEME,
      domOverlayIds: new Set(['n1', 't1']),
      animateConnectors: false,
    })
    assert.equal(spyOverlay.ops.filter(o => o.op === 'fillText').length, 0)
    const strokesWithoutGlow = spyOverlay.ops.filter(o => o.op === 'stroke').length

    // With animateConnectors: true and animationTimeMs set, flowing glow adds gradient strokes
    const spyGlow = makeSpyCtx()
    renderCanvas(spyGlow.ctx, { width: 800, height: 600, dpr: 1 }, scene, {
      camera: homeCamera(),
      theme: LIGHT_CANVAS_THEME,
      domOverlayIds: new Set(['n1', 't1']),
      animateConnectors: true,
      animationTimeMs: 1450,
    })
    const strokesWithGlow = spyGlow.ops.filter(o => o.op === 'stroke').length
    assert.ok(strokesWithGlow > strokesWithoutGlow, 'flowing glow should add subtle halo + sheen stroke passes')
    assert.ok(spyGlow.gradStops.length >= 4, 'flowing glow should use smooth linear gradient stops')

    // In distant LOD (zoom < 0.35), glow is skipped and LOD renders stripped note/text
    const spyLod = makeSpyCtx()
    const metrics = renderCanvas(spyLod.ctx, { width: 800, height: 600, dpr: 1 }, scene, {
      camera: { x: 0, y: 0, zoom: 0.25 },
      theme: LIGHT_CANVAS_THEME,
      animateConnectors: true,
      animationTimeMs: 1450,
    })
    assert.equal(metrics.lodActive, true)
    assert.equal(spyLod.gradStops.length, 0, 'flowing glow must be disabled during distant LOD')
  })

  test('recomputeAttachedConnectors keeps bottom-anchored arrows pinned after note height auto-expansion', () => {
    const noteTop = { id: 'n_top', type: 'note', x: 100, y: 80, width: 220, height: 120, text: 'Long note' }
    const noteBot = { id: 'n_bot', type: 'note', x: 100, y: 420, width: 220, height: 120, text: 'Target' }
    const conn = {
      id: 'c_pin',
      type: 'connector',
      x: 190,
      y: 200,
      width: 40,
      height: 220,
      routing: 'straight',
      from: { x: 210, y: 200, objectId: 'n_top', side: 'bottom' },
      to: { x: 210, y: 420, objectId: 'n_bot', side: 'top' },
      endArrow: 'arrow',
    }

    // Simulate auto-expansion growing n_top height from 120 -> 260
    const expanded = [{ ...noteTop, height: 260 }, noteBot, conn]
    const updated = recomputeAttachedConnectors(expanded, new Set(['n_top']))
    const nextConn = updated.find(o => o.id === 'c_pin')
    assert.equal(nextConn.from.y, 80 + 260, 'bottom anchor must move cleanly to y=340')
    assert.equal(nextConn.to.y, 420, 'target top anchor must remain pinned at y=420')
  })
})

describe('Canvas interaction transactions', () => {
  test('initial edit squashes creation, cancellation preserves redo even at maximum depth', () => {
    const history = new CanvasHistory(1)
    const blank = createEmptyScene()
    const draft = { ...blank, objects: [{ type: 'note', id: 'n', text: '', dir: 'rtl' }] }
    const edited = { ...blank, objects: [{ ...draft.objects[0], text: 'ދިވެހި' }] }
    const start = history.mark(blank)
    history.push(blank, draft, 'Create')
    history.push(draft, edited, 'Type')
    assert.equal(history.squashToMark(start, edited, 'Add note'), true)
    assert.deepEqual(history.undo(edited), blank)
    assert.equal(history.canUndo, false)
    const retry = history.mark(blank)
    history.push(blank, draft, 'Create')
    assert.deepEqual(history.bailToMark(retry), blank)
    assert.deepEqual(history.redo(blank), edited)
  })

  test('group resize scales offsets, dimensions and ink around a fixed corner with a common minimum', () => {
    const rect = { x: 20, y: 20, width: 300, height: 160 }
    const a = { type: 'shape', id: 'a', x: 20, y: 20, width: 100, height: 60 }
    const b = { type: 'stroke', id: 'b', x: 220, y: 100, width: 100, height: 80, points: [[50, 20, 0.5]] }
    const c = { ...a, id: 'locked', locked: true }
    const resize = (dx, dy) => resizeGroup([a, b, c], new Set(['a', 'b', 'locked']), rect, 'nw', dx, dy,
      false, () => ({ width: 50, height: 30 }))
    const [first, second, fixed] = resize(-300, -80)
    assert.deepEqual(first, { ...a, x: -280, y: -60, width: 200, height: 90 })
    assert.deepEqual(second, { ...b, x: 120, y: 60, width: 200, height: 120, points: [[100, 30, 0.5]] })
    assert.equal(fixed, c)
    const shrunk = resize(300, 160)
    assert.equal(shrunk[0].width, 50)
    assert.equal(shrunk[1].x, 270)
    assert.equal(shrunk[1].height, 40)
  })

  test('coincident connector anchors snap to the topmost eligible object', () => {
    const back = { type: 'note', id: 'back', x: 20, y: 20, width: 150, height: 100 }
    const objects = [back, { ...back, id: 'front' }]
    assert.equal(attachConnectorEnd({ x: 95, y: 20 }, objects).objectId, 'front')
    assert.equal(attachConnectorEnd({ x: 95, y: 20 }, objects, 24, new Set(['front'])).objectId, 'back')
  })
})

test('rotated frame header and rotated ink share bounds, hit and eraser geometry', () => {
  const stroke = { type: 'stroke', id: 'ink', x: 100, y: 100, width: 200, height: 0,
    rotation: 90, points: [[0, 0, 0.3], [200, 0, 0.9]] }
  const frame = { type: 'frame', id: 'frame', title: 'Plan', x: 500, y: 200, width: 240, height: 80, rotation: 90 }
  const index = new SpatialIndex()
  index.rebuild([stroke, frame])
  for (const [obj, pt] of [[stroke, { x: 200, y: 10 }], [frame, { x: 682, y: 135 }]]) {
    assert.deepEqual(index.queryPoint(pt.x, pt.y, 0), [obj])
    assert.ok(hitTestObject(pt, obj))
    const bounds = computeSceneBounds([obj])
    assert.ok(pt.x >= bounds.x && pt.x <= bounds.x + bounds.width)
    assert.ok(pt.y >= bounds.y && pt.y <= bounds.y + bounds.height)
  }
  assert.equal(hitTestStroke({ x: 110, y: 100 }, stroke), false)
  assert.ok(strokeIntersectsSegment(stroke, { x: 190, y: 15 }, { x: 210, y: 15 }))
})

test('moved entries retain exact z-order, refresh attached paths and leave distant cards culled', () => {
  const objects = Array.from({ length: 499 }, (_, i) => ({
    id: String(i), type: 'card', x: i * 500, y: 20, width: 120, height: 80,
  }))
  objects.splice(1, 0, { id: 'edge', type: 'connector', from: { objectId: '0', x: 120, y: 60, side: 'right' },
    to: { objectId: '1', x: 500, y: 60, side: 'left' }, routing: 'straight' })
  const index = new SpatialIndex()
  index.rebuild(objects)
  const query = () => index.queryRect({ x: 0, y: 0, width: 680, height: 180 })
  const layers = partitionCanvasLayers(query(), new Set(['0', '1']))
  assert.deepEqual(layers.middle, [[objects[1]]])
  assert.deepEqual(layers.background, [])
  assert.deepEqual(layers.foreground, [])
  const moved = [...objects]
  moved[0] = { ...objects[0], x: 900 }
  index.update(moved)
  assert.deepEqual(index.queryPoint(50, 60), [])
  assert.deepEqual(index.queryPoint(810, 60), [objects[1]])
  assert.deepEqual(query().map(o => o.id), ['edge', '1'])
  index.update(objects)
  assert.equal(query().length, 3)
})

test('20,000-unit fit is centered and uncropped even in a narrow viewport', () => {
  const rect = { x: -12000, y: 50, width: 20000, height: 250 }
  const camera = fitBounds(rect, 660, 440, 72)
  assert.ok(camera.zoom < 0.1)
  assert.ok(Math.abs(worldToScreen(rect, camera).x - 72) < 1e-6)
  assert.ok(Math.abs(worldToScreen({ x: 8000, y: 300 }, camera).x - 588) < 1e-6)
})

test('pressure peaks survive both distance filtering and RDP, and auto ink remains legible', async () => {
  const { resolveInk } = await loadTsModule('/src/lib/canvas/types.ts')
  const stroke = normalizeStrokePoints([[0, 0, 0.1], [0.2, 0, 1], [0.4, 0, 0.1], [90, 0, 0.1]])
  assert.ok(stroke.points.some(p => p[2] === 1))
  const luminance = hex => hex.slice(1).match(/../g).map(v => parseInt(v, 16) / 255)
    .map(v => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
    .reduce((sum, v, i) => sum + v * [0.2126, 0.7152, 0.0722][i], 0)
  for (const theme of [LIGHT_CANVAS_THEME, DARK_CANVAS_THEME]) {
    const a = luminance(resolveInk('auto', theme)), b = luminance(theme.background)
    assert.ok((Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05) >= 7)
    assert.equal(resolveInk('#1b1d21', theme), '#1b1d21')
  }
})

test('Thaana fili and emoji sequences survive hard breaks following another word', () => {
  const ctx = { measureText: text => ({ width: [...text].length * 10 }) }
  const clusters = ['ދި', 'ވެ', 'ހި', '👩🏽‍💻', 'ދި']
  const lines = wrapTextLinesWithDir(ctx, 'ދި ' + clusters.join(''), 24, 'auto')
  assert.deepEqual(lines.map(l => l.text), ['ދި', ...clusters])
  assert.ok(lines.every(l => l.dir === 'rtl'))
})
