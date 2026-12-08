import assert from 'node:assert/strict'
import { test } from 'node:test'
const stored = new Map()
Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
  getItem: key => stored.get(key) ?? null, setItem: (key, value) => void stored.set(key, value) } })
const { Keybindings, KEYBINDING_STORAGE_KEY, normalizeChord, chordFromEvent } = await import('../src/lib/plugins/keybindings.ts')

test('chords normalize, and plain typing keys are refused', () => {
  assert.equal(normalizeChord('shift+cmd+p'), 'Mod+Shift+P')
  assert.equal(normalizeChord('Option + Up'), 'Alt+ArrowUp')
  assert.equal(normalizeChord('F6'), 'F6')
  for (const bad of ['p', 'Shift+P', 'Mod', 'Mod+ab', '']) assert.equal(normalizeChord(bad), '', bad)
})

test('events match by physical key, never during composition', () => {
  const event = { key: 'ޕ', code: 'KeyP', metaKey: true, shiftKey: true }
  assert.equal(chordFromEvent(event, true), 'Mod+Shift+P')
  assert.equal(chordFromEvent({ ...event, isComposing: true }, true), '')
  assert.equal(chordFromEvent({ key: 'p', code: 'KeyP', ctrlKey: true }, false), 'Mod+P')
})

test('conflicts are reported and overrides persist', () => {
  const keys = new Keybindings()
  keys.register('a', 'Mod+Shift+P')
  const dispose = keys.register('b', 'cmd+shift+p')
  keys.register('c', 'Mod+K')
  assert.deepEqual(keys.conflicts(), [{ chord: 'Mod+Shift+P', ids: ['a', 'b'], reserved: false },
    { chord: 'Mod+K', ids: ['c'], reserved: true }])
  const event = { key: 'p', code: 'KeyP', metaKey: true, shiftKey: true }
  assert.equal(keys.matchKeyboardEvent(event, true), 'a')
  keys.setOverride('a', '')
  assert.equal(keys.matchKeyboardEvent(event, true), 'b')
  keys.setOverride('b', 'Mod+Alt+B')
  assert.equal(new Keybindings().chordFor('b'), 'Mod+Alt+B')
  assert.match(stored.get(KEYBINDING_STORAGE_KEY), /Mod\+Alt\+B/)
  keys.setOverride('b', null)
  assert.equal(keys.chordFor('b'), 'Mod+Shift+P')
  assert.throws(() => keys.setOverride('b', 'x'), /not a usable shortcut/)
  dispose()
  assert.equal(keys.list().length, 2)
})
