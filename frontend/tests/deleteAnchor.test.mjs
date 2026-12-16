import assert from 'node:assert/strict'
import { test } from 'node:test'
import { deleteAnchor, deletePosition, repeatsInvocation } from '../src/lib/components/deleteAnchor.ts'

const rect = { left: 400, width: 120, top: 400, bottom: 430 }
const button = { getBoundingClientRect: () => ({ ...rect }) }
const click = { detail: 1, clientX: 415, clientY: 410 }

test('a closing menu preserves the clicked point and returns focus to the persistent trigger', () => {
  const menuItem = { ...button }
  const anchor = deleteAnchor(click, menuItem, button)
  menuItem.getBoundingClientRect = () => { throw new Error('menu already closed') }
  assert.equal(anchor.restore, button)
  assert.deepEqual(deletePosition(anchor, 380, 160, 900, 700, 310), { left: 105, top: 234 })
})

test('keyboard activation uses the focused row even when a synthetic click reports zero coordinates', () => {
  const anchor = deleteAnchor({ detail: 0, clientX: 0, clientY: 0 }, button)
  assert.equal(anchor.x, 460)
  assert.equal(anchor.pointer, null)
  assert.equal(anchor.restore, button)
  assert.equal(repeatsInvocation(anchor, click, 5), false)
})

test('flip below near the top, clamp either edge and refit after content or viewport changes', () => {
  const anchor = { top: 10, bottom: 40, x: 12 }
  assert.deepEqual(deletePosition(anchor, 380, 160, 900, 700, 130), { left: 12, top: 46 })
  anchor.x = 888
  assert.deepEqual(deletePosition(anchor, 380, 160, 900, 700, 310), { left: 508, top: 46 })
  anchor.top = 380
  anchor.bottom = 410
  assert.deepEqual(deletePosition(anchor, 308, 242, 340, 290, 245), { left: 20, top: 36 })
})

test('a repeated pointer hit cannot activate a replacement target, while intentional input works immediately', () => {
  const anchor = deleteAnchor(click, button)
  assert.equal(repeatsInvocation(anchor, { ...click, clientX: 418 }, 200), true)
  assert.equal(repeatsInvocation(anchor, { ...click, clientY: 365 }, 60), false)
  assert.equal(repeatsInvocation(anchor, { ...click, detail: 0 }, 60), false)
  assert.equal(repeatsInvocation(anchor, click, 600), false)
})
