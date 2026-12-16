import assert from 'node:assert/strict'
import { test } from 'node:test'
import { elapsed, projects, loadFocus, saveFocus } from '../src/lib/components/projectFocus.ts'

const now = 1700000000000, day = 86400000
const cards = ['old', 'pin', 'new', 'current', 'unknown'].map(path => ({ path, active: path === 'current' }))
const focus = {
  old: { last: now - 7 * day, pinned: false, files: [] },
  pin: { last: now - 10 * day, pinned: true, files: ['deck'] },
  new: { last: now - day, pinned: false, files: [] },
}
test('current and pinned projects stay visible while stale folders settle without changing the folder list', () => {
  const { active, settled } = projects(cards, focus, now)
  assert.deepEqual(active.map(c => c.path), ['current', 'pin', 'new'])
  assert.deepEqual(settled.map(c => c.path), ['old', 'unknown'])
  assert.equal(cards[0].path, 'old')
  assert.deepEqual(projects(cards, { ...focus, new: { last: 0 } }, now).settled.map(c => c.path), ['old', 'new', 'unknown'])
})
test('pins persist by project and corrupt state is ignored', () => {
  let data
  globalThis.localStorage = { getItem: () => data, setItem: (_, value) => { data = value } }
  try {
    saveFocus({ ...focus, broken: { files: 'text' } })
    assert.deepEqual(loadFocus(), focus)
    data = '{'
    assert.deepEqual(loadFocus(), {})
  } finally { delete globalThis.localStorage }
})
test('display elapsed minutes, hours and days only for known times', () => {
  assert.deepEqual([0, 60000, 3600000, day, NaN].map(age => elapsed(now, now - age)), ['now', '1m', '1h', '1d', ''])
})
