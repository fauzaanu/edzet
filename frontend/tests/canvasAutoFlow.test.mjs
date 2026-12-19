// Unit tests for Edzet Canvas Auto-Flow & Smart Layout Engine.
// Run with: cd frontend && node --test tests/canvasAutoFlow.test.mjs

import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import {
  computeAutoFlowLayout,
  computeBatchPlacement,
} from '../src/lib/canvas/autoflow.ts'
import {
  buildObjectMap,
  resolveConnectorEndpoints,
} from '../src/lib/canvas/geometry.ts'
import { CanvasHistory } from '../src/lib/canvas/history.ts'

function rectsOverlap(a, b, tol = 0.5) {
  return (
    a.x + tol < b.x + b.width &&
    a.x + a.width > b.x + tol &&
    a.y + tol < b.y + b.height &&
    a.y + a.height > b.y + tol
  )
}

function assertNoPairwiseOverlap(objects, label = '') {
  for (let i = 0; i < objects.length; i++) {
    for (let j = i + 1; j < objects.length; j++) {
      const a = objects[i]
      const b = objects[j]
      assert.equal(
        rectsOverlap(a, b),
        false,
        `${label}: objects ${a.id} (${a.x},${a.y},${a.width}x${a.height}) and ${b.id} (${b.x},${b.y},${b.width}x${b.height}) overlap`,
      )
    }
  }
}

function makeImageCard(id, x, y, width, height, extra = {}) {
  return {
    id,
    type: 'card',
    cardKind: 'media',
    asset: `assets/${id}.png`,
    title: `Photo ${id}`,
    target: { mediaKind: 'image' },
    x,
    y,
    width,
    height,
    ...extra,
  }
}

function makeShape(id, x, y, width = 180, height = 76, label = id, extra = {}) {
  return {
    id,
    type: 'shape',
    shape: 'rounded',
    label,
    x,
    y,
    width,
    height,
    ...extra,
  }
}

function makeNote(id, x, y, width = 200, height = 140, text = id, extra = {}) {
  return {
    id,
    type: 'note',
    text,
    x,
    y,
    width,
    height,
    style: { noteColor: 'yellow' },
    ...extra,
  }
}

function makeConnector(id, fromObj, toObj, extra = {}) {
  return {
    id,
    type: 'connector',
    x: 0,
    y: 0,
    width: 10,
    height: 10,
    routing: 'curved',
    startArrow: 'none',
    endArrow: 'arrow',
    from: {
      x: fromObj.x + fromObj.width,
      y: fromObj.y + fromObj.height / 2,
      objectId: fromObj.id,
      side: 'bottom',
      anchorX: 0.5,
      anchorY: 1,
    },
    to: {
      x: toObj.x,
      y: toObj.y + toObj.height / 2,
      objectId: toObj.id,
      side: 'top',
      anchorX: 0.5,
      anchorY: 0,
    },
    ...extra,
  }
}

describe('computeAutoFlowLayout — 17-item horizontal strip optimization', () => {
  test('packs 17 mixed portrait & landscape image cards into a viewport-filling balanced gallery', () => {
    // Reproduces a 1x17 horizontal strip where items are tiny at zoom-to-fit
    const dims = [
      [240, 320], [340, 220], [260, 340], [320, 240], [250, 310],
      [340, 230], [260, 320], [300, 220], [240, 330], [340, 240],
      [260, 300], [320, 230], [250, 320], [330, 220], [260, 340],
      [310, 230], [250, 310],
    ]
    let x = 60
    const strip = dims.map(([w, h], idx) => {
      const card = makeImageCard(`img-${String(idx + 1).padStart(2, '0')}`, x, 120 + (idx % 3) * 8, w, h)
      x += w + 28
      return card
    })

    const res = computeAutoFlowLayout(strip, {
      mode: 'smart',
      viewportWidth: 1280,
      viewportHeight: 800,
    })

    assert.equal(res.changed, true)
    assert.equal(res.stats.looseItems, 17)
    assert.equal(res.stats.connectedClusters, 0)
    assert.ok(
      res.stats.effectiveScaleAfter >= res.stats.effectiveScaleBefore * 2.0,
      `Expected >= 2x preview scale improvement: before=${res.stats.effectiveScaleBefore.toFixed(3)}, after=${res.stats.effectiveScaleAfter.toFixed(3)}`,
    )
    assertNoPairwiseOverlap(res.objects, '17-card gallery')

    // Aspect ratio of arranged gallery should be reasonably close to 16:10 (1.6)
    const aspect = res.bounds.width / res.bounds.height
    assert.ok(
      aspect >= 0.9 && aspect <= 2.6,
      `Expected balanced viewport aspect ratio, got ${aspect.toFixed(2)} (${res.bounds.width}x${res.bounds.height})`,
    )

    // Verify balanced 2D structure (either balanced rows or balanced masonry columns, zero 1-item orphans)
    const colBuckets = new Map()
    const rowBuckets = new Map()
    for (const o of res.objects) {
      const col = Math.round(o.x / 10)
      const row = Math.round(o.y / 10)
      colBuckets.set(col, (colBuckets.get(col) ?? 0) + 1)
      rowBuckets.set(row, (rowBuckets.get(row) ?? 0) + 1)
    }
    const colCounts = [...colBuckets.values()]
    const rowCounts = [...rowBuckets.values()]
    const balancedRows = rowCounts.length >= 2 && rowCounts.length <= 5 && Math.min(...rowCounts) >= 2
    const balancedCols = colCounts.length >= 3 && colCounts.length <= 7 && Math.min(...colCounts) >= 2
    assert.ok(
      balancedRows || balancedCols,
      `Expected balanced rows (${rowCounts}) or balanced masonry columns (${colCounts}) with no 1-item orphans`,
    )

    // Verify 100% idempotency on the 17-card mixed gallery
    const rerun = computeAutoFlowLayout(res.objects, {
      mode: 'smart',
      viewportWidth: 1280,
      viewportHeight: 800,
    })
    assert.equal(rerun.changed, false, 'Re-running Auto-Flow on 17-card gallery must be idempotent')
  })
})

describe('computeAutoFlowLayout — connected graph topology & Sugiyama layout', () => {
  test('orders DAG upstream-to-downstream, minimizes crossings, and updates connector anchor sides', () => {
    // Deliberately crossed bipartite DAG:
    // Layer 0: a1 (y=0), a2 (y=200)
    // Layer 1 initially inverted: b2 (y=0) connected from a2, b1 (y=200) connected from a1
    // Layer 2: c1 connected from both b1 and b2
    const a1 = makeShape('a1', 600, 0, 160, 72, 'Ingest A')
    const a2 = makeShape('a2', 600, 240, 160, 72, 'Ingest B')
    const b2 = makeShape('b2', 100, 0, 160, 72, 'Process B')
    const b1 = makeShape('b1', 100, 240, 160, 72, 'Process A')
    const c1 = makeShape('c1', 300, 500, 180, 72, 'Publish')

    const conns = [
      makeConnector('e1', a1, b1, { label: 'stream A' }),
      makeConnector('e2', a2, b2, { label: 'stream B' }),
      makeConnector('e3', b1, c1),
      makeConnector('e4', b2, c1),
    ]

    const res = computeAutoFlowLayout([a1, a2, b2, b1, c1, ...conns], {
      mode: 'flow-lr',
      viewportWidth: 1280,
      viewportHeight: 800,
    })

    const map = buildObjectMap(res.objects)
    const na1 = map.get('a1')
    const na2 = map.get('a2')
    const nb1 = map.get('b1')
    const nb2 = map.get('b2')
    const nc1 = map.get('c1')

    assertNoPairwiseOverlap([na1, na2, nb1, nb2, nc1], 'DAG LR')

    // Upstream strictly left of downstream in LR mode
    assert.ok(na1.x + na1.width < nb1.x, 'a1 must be left of b1')
    assert.ok(na2.x + na2.width < nb2.x, 'a2 must be left of b2')
    assert.ok(nb1.x + nb1.width < nc1.x, 'b1 must be left of c1')
    assert.ok(nb2.x + nb2.width < nc1.x, 'b2 must be left of c1')

    // Crossing minimization: if a1 is above a2, b1 must be above b2 (0 crossings!)
    const a1AboveA2 = na1.y < na2.y
    const b1AboveB2 = nb1.y < nb2.y
    assert.equal(a1AboveA2, b1AboveB2, 'Barycenter sweep should eliminate edge crossing between layers 0 and 1')

    // Smart anchor sides: LR forward edges should exit right and enter left
    const e1 = map.get('e1')
    assert.equal(e1.from.side, 'right')
    assert.equal(e1.to.side, 'left')
    assert.equal(e1.from.anchorX, 1)
    assert.equal(e1.from.anchorY, 0.5)
    assert.equal(e1.to.anchorX, 0)
    assert.equal(e1.to.anchorY, 0.5)

    // Connector endpoints must match resolved geometry exactly
    const resolved = resolveConnectorEndpoints(e1, map)
    assert.ok(Math.abs(e1.from.x - resolved.from.x) < 1)
    assert.ok(Math.abs(e1.to.x - resolved.to.x) < 1)

    // Now test TB mode on the same graph
    const tb = computeAutoFlowLayout([a1, a2, b2, b1, c1, ...conns], {
      mode: 'flow-tb',
      viewportWidth: 1280,
      viewportHeight: 800,
    })
    const tbMap = buildObjectMap(tb.objects)
    assert.ok(tbMap.get('a1').y + tbMap.get('a1').height < tbMap.get('b1').y)
    assert.ok(tbMap.get('b1').y + tbMap.get('b1').height < tbMap.get('c1').y)
    assert.equal(tbMap.get('e1').from.side, 'bottom')
    assert.equal(tbMap.get('e1').to.side, 'top')
  })

  test('handles hub-and-spoke fan-out cleanly without overlaps', () => {
    const hub = makeShape('hub', 0, 0, 180, 80, 'Core Hub')
    const leaves = Array.from({ length: 8 }, (_, i) =>
      makeShape(`leaf-${i}`, 400 + i * 220, 0, 170, 68, `Service ${i + 1}`),
    )
    const conns = leaves.map((leaf, i) => makeConnector(`c-${i}`, hub, leaf))

    const res = computeAutoFlowLayout([hub, ...leaves, ...conns], {
      mode: 'smart',
      viewportWidth: 1280,
      viewportHeight: 800,
    })

    const nodes = res.objects.filter(o => o.type !== 'connector')
    assertNoPairwiseOverlap(nodes, 'hub-and-spoke')
    assert.equal(res.stats.connectedClusters, 1)
    assert.ok(res.stats.effectiveScaleAfter > res.stats.effectiveScaleBefore)
  })

  test('breaks cycles cleanly without infinite loops and routes back-edge anchors', () => {
    const a = makeShape('a', 0, 0, 160, 70, 'Draft')
    const b = makeShape('b', 40, 20, 160, 70, 'Review')
    const c = makeShape('c', 80, 40, 160, 70, 'Revise')
    const e1 = makeConnector('e1', a, b)
    const e2 = makeConnector('e2', b, c)
    const e3 = makeConnector('e3', c, a, { label: 'retry' })

    const res = computeAutoFlowLayout([a, b, c, e1, e2, e3], {
      mode: 'flow-lr',
      viewportWidth: 1200,
      viewportHeight: 800,
    })

    const map = buildObjectMap(res.objects)
    assertNoPairwiseOverlap([map.get('a'), map.get('b'), map.get('c')], 'cyclic graph')
    assert.ok(map.get('a').x + map.get('a').width < map.get('b').x)
    assert.ok(map.get('b').x + map.get('b').width < map.get('c').x)
    // Back-edge c -> a spans 2 ranks backward, so it loops cleanly under bottom->bottom
    assert.equal(map.get('e3').from.side, 'bottom')
    assert.equal(map.get('e3').to.side, 'bottom')
  })
})

describe('computeAutoFlowLayout — mixed canvas with frames, clusters, and loose items', () => {
  test('keeps frame children snugly inside resized frame and avoids all overlaps', () => {
    // 1. Connected 4-node flowchart
    const s1 = makeShape('s1', 0, 0, 170, 70, 'Start')
    const s2 = makeShape('s2', 50, 10, 170, 70, 'Validate')
    const s3 = makeShape('s3', 100, 20, 170, 70, 'Store')
    const s4 = makeShape('s4', 150, 30, 170, 70, 'Notify')
    const flowConns = [
      makeConnector('fc1', s1, s2),
      makeConnector('fc2', s2, s3),
      makeConnector('fc3', s2, s4),
    ]

    // 2. Frame containing 4 overlapping notes
    const frame = {
      id: 'fr-1',
      type: 'frame',
      title: 'Design Sprint',
      x: 500,
      y: 0,
      width: 320,
      height: 240,
    }
    const notes = [
      makeNote('n1', 520, 40, 190, 130, 'Idea 1', { frameId: 'fr-1' }),
      makeNote('n2', 530, 50, 190, 130, 'Idea 2', { frameId: 'fr-1' }),
      makeNote('n3', 540, 60, 190, 130, 'Idea 3', { frameId: 'fr-1' }),
      makeNote('n4', 550, 70, 190, 130, 'Idea 4', { frameId: 'fr-1' }),
    ]

    // 3. 9 loose image cards in a long strip
    const cards = Array.from({ length: 9 }, (_, i) =>
      makeImageCard(`card-${i + 1}`, i * 310, 600, i % 2 === 0 ? 280 : 220, i % 2 === 0 ? 200 : 280),
    )

    const all = [s1, s2, s3, s4, ...flowConns, frame, ...notes, ...cards]
    const res = computeAutoFlowLayout(all, {
      mode: 'smart',
      viewportWidth: 1280,
      viewportHeight: 800,
    })

    assert.equal(res.stats.frameGroups, 1)
    assert.equal(res.stats.connectedClusters, 1)
    assert.equal(res.stats.looseItems, 9)

    const map = buildObjectMap(res.objects)
    const fr = map.get('fr-1')
    const arrangedNotes = notes.map(n => map.get(n.id))

    // Every child note must lie strictly inside the resized frame with title headroom
    for (const n of arrangedNotes) {
      assert.ok(n.x >= fr.x + 28, `note ${n.id} left inside frame`)
      assert.ok(n.y >= fr.y + 48, `note ${n.id} below frame title headroom`)
      assert.ok(n.x + n.width <= fr.x + fr.width - 28, `note ${n.id} right inside frame`)
      assert.ok(n.y + n.height <= fr.y + fr.height - 28, `note ${n.id} bottom inside frame`)
    }
    assertNoPairwiseOverlap(arrangedNotes, 'notes inside frame')

    // Top-level units (shapes, frame, loose cards) must have zero pairwise overlaps
    const topLevel = res.objects.filter(
      o => o.type !== 'connector' && o.frameId !== 'fr-1',
    )
    assertNoPairwiseOverlap(topLevel, 'mixed canvas top-level')
  })

  test('detects geometric frame containment when frameId is unset', () => {
    const frame = {
      id: 'geo-frame',
      type: 'frame',
      title: 'Moodboard',
      x: 100,
      y: 100,
      width: 500,
      height: 360,
    }
    const inside1 = makeNote('in-1', 140, 160, 180, 120, 'Inside 1')
    const inside2 = makeNote('in-2', 200, 180, 180, 120, 'Inside 2')
    const outside = makeNote('out-1', 900, 100, 180, 120, 'Outside')

    const res = computeAutoFlowLayout([frame, inside1, inside2, outside], {
      mode: 'smart',
      viewportWidth: 1200,
      viewportHeight: 800,
    })

    assert.equal(res.stats.frameGroups, 1)
    const map = buildObjectMap(res.objects)
    const fr = map.get('geo-frame')
    for (const id of ['in-1', 'in-2']) {
      const child = map.get(id)
      assert.ok(child.x >= fr.x && child.x + child.width <= fr.x + fr.width)
      assert.ok(child.y >= fr.y + 48 && child.y + child.height <= fr.y + fr.height)
    }
    assertNoPairwiseOverlap([map.get('in-1'), map.get('in-2')], 'geometric children')
    assertNoPairwiseOverlap([fr, map.get('out-1')], 'frame vs outside')
  })
})

describe('computeAutoFlowLayout — selection scope, locks, idempotency & undo', () => {
  test('selection scope rearranges ONLY selected items and leaves others untouched', () => {
    const objs = Array.from({ length: 10 }, (_, i) =>
      makeNote(`n-${i}`, i * 240, 100, 200, 140, `Note ${i}`),
    )
    const selectedIds = new Set(['n-2', 'n-3', 'n-4', 'n-5'])

    const res = computeAutoFlowLayout(objs, {
      mode: 'smart',
      viewportWidth: 1200,
      viewportHeight: 800,
      selectedIds,
    })

    const map = buildObjectMap(res.objects)
    for (const orig of objs) {
      const after = map.get(orig.id)
      if (!selectedIds.has(orig.id)) {
        assert.equal(after.x, orig.x, `Unselected ${orig.id} x must not change`)
        assert.equal(after.y, orig.y, `Unselected ${orig.id} y must not change`)
      }
    }
    const movedSelected = [...selectedIds].map(id => map.get(id))
    assertNoPairwiseOverlap(movedSelected, 'selected subset')
    assert.ok(res.movedIds.every(id => selectedIds.has(id)))
  })

  test('locked objects never move and unlocked arranged objects avoid overlapping them', () => {
    const locked = makeNote('locked-anchor', 120, 120, 280, 200, 'Locked Banner', { locked: true })
    const unlocked = Array.from({ length: 6 }, (_, i) =>
      makeNote(`u-${i}`, 120 + i * 20, 120 + i * 15, 200, 140, `Unlocked ${i}`),
    )

    const res = computeAutoFlowLayout([locked, ...unlocked], {
      mode: 'smart',
      viewportWidth: 1200,
      viewportHeight: 800,
    })

    const map = buildObjectMap(res.objects)
    const lockedAfter = map.get('locked-anchor')
    assert.equal(lockedAfter.x, 120)
    assert.equal(lockedAfter.y, 120)
    assert.equal(res.movedIds.includes('locked-anchor'), false)

    // Zero overlaps across ALL objects including the locked one!
    assertNoPairwiseOverlap(res.objects, 'locked obstacle avoidance')
  })

  test('idempotent and deterministic across repeated runs', () => {
    const items = Array.from({ length: 12 }, (_, i) =>
      makeImageCard(`p-${i}`, i * 320, 80, i % 3 === 0 ? 340 : 250, i % 3 === 0 ? 220 : 300),
    )
    const first = computeAutoFlowLayout(items, {
      mode: 'smart',
      viewportWidth: 1280,
      viewportHeight: 800,
    })
    const second = computeAutoFlowLayout(first.objects, {
      mode: 'smart',
      viewportWidth: 1280,
      viewportHeight: 800,
    })

    assert.equal(second.changed, false, 'Second Auto-Flow run on already arranged gallery must be a no-op')
    assert.deepEqual(second.objects, first.objects)

    // Also verify idempotency on a connected DAG
    const n1 = makeShape('g1', 0, 0)
    const n2 = makeShape('g2', 50, 50)
    const n3 = makeShape('g3', 100, 100)
    const c1 = makeConnector('gc1', n1, n2)
    const c2 = makeConnector('gc2', n1, n3)
    const dag1 = computeAutoFlowLayout([n1, n2, n3, c1, c2], {
      mode: 'smart',
      viewportWidth: 1280,
      viewportHeight: 800,
    })
    const dag2 = computeAutoFlowLayout(dag1.objects, {
      mode: 'smart',
      viewportWidth: 1280,
      viewportHeight: 800,
    })
    assert.equal(dag2.changed, false, 'Second Auto-Flow run on arranged DAG must be a no-op')
  })

  test('commits cleanly as a single undoable CanvasHistory transaction', () => {
    const beforeObjs = Array.from({ length: 8 }, (_, i) =>
      makeImageCard(`h-${i}`, i * 320, 100, 280, 200),
    )
    const beforeScene = { version: 1, objects: beforeObjs, meta: { background: 'dots' } }
    const res = computeAutoFlowLayout(beforeScene.objects, {
      mode: 'smart',
      viewportWidth: 1280,
      viewportHeight: 800,
    })
    assert.equal(res.changed, true)

    const afterScene = { ...beforeScene, objects: res.objects }
    const history = new CanvasHistory()
    assert.equal(history.push(beforeScene, afterScene, 'Auto-flow layout'), true)
    assert.equal(history.undoCount, 1)

    const undone = history.undo(afterScene)
    assert.deepEqual(undone.objects, beforeObjs)
    const redone = history.redo(undone)
    assert.deepEqual(redone.objects, res.objects)
  })
})

describe('computeBatchPlacement — viewport-balanced multi-drop placement', () => {
  test('places 12 dropped images in a balanced 2D grid centered on drop point (not a 1x12 line)', () => {
    const items = Array.from({ length: 12 }, (_, i) => ({
      width: i % 2 === 0 ? 280 : 240,
      height: i % 2 === 0 ? 210 : 280,
    }))
    const batch = computeBatchPlacement(items, {
      viewportWidth: 1280,
      viewportHeight: 800,
      gap: 28,
      centerAt: { x: 640, y: 400 },
    })

    assert.equal(batch.positions.length, 12)
    // Must not be a 1x12 horizontal strip or 12x1 vertical strip
    const uniqueRows = new Set(batch.positions.map(p => Math.round(p.y / 100)))
    const uniqueCols = new Set(batch.positions.map(p => Math.round(p.x / 100)))
    assert.ok(uniqueRows.size >= 2 && uniqueRows.size <= 4, `Expected 2..4 rows, got ${uniqueRows.size}`)
    assert.ok(uniqueCols.size >= 3, `Expected >= 3 columns, got ${uniqueCols.size}`)

    // Zero pairwise overlaps
    for (let i = 0; i < batch.positions.length; i++) {
      for (let j = i + 1; j < batch.positions.length; j++) {
        assert.equal(rectsOverlap(batch.positions[i], batch.positions[j]), false)
      }
    }

    // Centered roughly around (640, 400)
    const minX = Math.min(...batch.positions.map(p => p.x))
    const maxX = Math.max(...batch.positions.map(p => p.x + p.width))
    const minY = Math.min(...batch.positions.map(p => p.y))
    const maxY = Math.max(...batch.positions.map(p => p.y + p.height))
    const cx = (minX + maxX) / 2
    const cy = (minY + maxY) / 2
    assert.ok(Math.abs(cx - 640) <= 2, `Expected centered X near 640, got ${cx}`)
    assert.ok(Math.abs(cy - 400) <= 2, `Expected centered Y near 400, got ${cy}`)
  })
})
