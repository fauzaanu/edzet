import assert from 'node:assert/strict'
import { test } from 'node:test'
import { direction, imageRect, resolved } from '../../internal/design/draw.js'

test('design text uses the first strong character and respects explicit direction', () => {
  assert.equal(direction('2026 / ދިވެހި English', 'auto'), 'rtl')
  assert.equal(direction('English ދިވެހި'), 'ltr')
  assert.equal(direction('١٢ • العربية'), 'rtl')
  assert.equal(direction('ދިވެހި', 'ltr'), 'ltr')
})

test('design groups rotate descendants around the group center without mutating saved layers', () => {
  const layer = { parentId: 'g', x: 70, y: 45, width: 10, height: 10, opacity: 0.6 }
  const group = { x: 0, y: 0, width: 100, height: 100, rotation: 90, locked: true, opacity: 0.5 }
  const painted = resolved(layer, new Map([['g', group]]))
  assert.deepEqual([painted.x, painted.y, painted.rotation], [45, 70, 90])
  assert.equal(painted.opacity, 0.3)
  assert.equal(painted.locked, true)
  assert.equal(layer.x, 70)
})

test('focal point, normalized crop and fit are shared by previews and exports', () => {
  const image = { naturalWidth: 800, naturalHeight: 400 }
  const layer = { width: 200, height: 200, focalX: 1, fit: 'cover' }
  const rect = (fields) => imageRect(image, { ...layer, ...fields })
  assert.deepEqual(rect({}), [0, 0, 800, 400, -200, 0, 400, 200])
  assert.deepEqual(rect({ cropX: 0.25, cropW: 0.5 }), [200, 0, 400, 400, 0, 0, 200, 200])
  assert.deepEqual(rect({ fit: 'contain' }), [0, 0, 800, 400, 0, 50, 200, 100])
  assert.deepEqual(rect({ fit: 'fill' }), [0, 0, 800, 400, 0, 0, 200, 200])
})

