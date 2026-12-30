import assert from 'node:assert/strict'

// Compare the painted row wrappers, including the selected row and its hovered neighbour.
export async function assertRowSpacing(rows, label) {
  const boxes = () => rows.evaluateAll(nodes => nodes.map(node => node.getBoundingClientRect().toJSON()))
  await rows.nth(1).waitFor()
  const before = await boxes()
  await rows.nth(1).hover()
  const after = await boxes()
  assert.deepEqual(after, before, label + ' moved on hover')
  for (let i = 1; i < after.length; i++) {
    const gap = after[i].top - after[i - 1].bottom
    assert.ok(gap >= 2, `${label} rows ${i} and ${i + 1} have a ${gap}px gap`)
  }
  return after
}
