// Data saved under the earlier product name stays available. Run with: npm test
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { adoptLegacyFonts, adoptLegacyStorage } from '../src/lib/legacy.ts'

function memory(entries, quota = Infinity) {
  const map = new Map(Object.entries(entries))
  return {
    map,
    get length() { return map.size },
    key: index => [...map.keys()][index] ?? null,
    getItem: key => map.get(key) ?? null,
    removeItem: key => void map.delete(key),
    setItem(key, value) {
      const size = [...map].reduce((sum, [name, item]) => sum + (name === key ? 0 : item.length), value.length)
      if (size > quota) throw new Error('quota')
      map.set(key, value)
    },
  }
}

test('chat history, sessions and model choices move to the current keys', () => {
  const chat = JSON.stringify({ messages: [{ role: 'user', text: 'ސަލާމް' }], sessions: { claude: 's1' } })
  const storage = memory({
    'fusedocs.chat.v1.["p","d"]': chat,
    'fusedocs.ai-defaults.v1': '{"provider":"codex"}',
    unrelated: 'x',
  })
  adoptLegacyStorage(storage)
  adoptLegacyStorage(storage)
  assert.deepEqual(Object.fromEntries(storage.map), {
    'edzet.chat.v1.["p","d"]': chat, 'edzet.ai-defaults.v1': '{"provider":"codex"}', unrelated: 'x',
  })
})

test('a current value is never overwritten', () => {
  const storage = memory({ 'fusedocs.ui-font': 'Inter', 'edzet.ui-font': 'Avenir Next' })
  adoptLegacyStorage(storage)
  assert.equal(storage.getItem('edzet.ui-font'), 'Avenir Next')
  assert.equal(storage.getItem('fusedocs.ui-font'), 'Inter')
})

test('a nearly full store moves values and keeps any that will not fit', () => {
  const full = memory({ 'fusedocs.chat.width': '12345678' }, 8)
  adoptLegacyStorage(full)
  assert.equal(full.getItem('edzet.chat.width'), '12345678')
  const refusing = memory({ 'fusedocs.chat.width': '400' })
  const set = refusing.setItem
  refusing.setItem = (key, value) => {
    if (key.startsWith('edzet.')) throw new Error('quota')
    set(key, value)
  }
  adoptLegacyStorage(refusing)
  assert.equal(refusing.getItem('fusedocs.chat.width'), '400')
})

// A small IndexedDB with one "fonts" store keyed by name.
function fakeIndexedDB(databases) {
  const settle = (request, result, error) => queueMicrotask(() => {
    request.result = result
    request.error = error
    error ? request.onerror?.() : request.onsuccess?.()
  })
  const database = rows => ({
    objectStoreNames: { contains: name => name === 'fonts' },
    close() {},
    transaction: () => ({ objectStore: () => ({
      getAll() { const request = {}; settle(request, [...rows.values()]); return request },
      add(row) {
        const request = {}
        if (rows.has(row.name)) settle(request, undefined, new Error('exists'))
        else { rows.set(row.name, row); settle(request, row.name) }
        return request
      },
    }) }),
  })
  return {
    database,
    open(name) {
      let aborted = false
      const request = { transaction: { abort: () => { aborted = true } } }
      queueMicrotask(() => {
        if (!databases[name]) request.onupgradeneeded?.()
        if (aborted) settle(request, undefined, new Error('aborted'))
        else settle(request, database(databases[name]))
      })
      return request
    },
  }
}

test('imported fonts are copied without replacing newer ones', async () => {
  const old = new Map([['A', { name: 'A', blob: 'old-a' }], ['B', { name: 'B', blob: 'old-b' }]])
  const current = new Map([['B', { name: 'B', blob: 'new-b' }]])
  const factory = fakeIndexedDB({ 'fusedocs.fonts': old })
  await adoptLegacyFonts(factory, async () => factory.database(current))
  assert.deepEqual([...current.values()].map(row => row.blob).sort(), ['new-b', 'old-a'])
  assert.equal(old.size, 2)
})

test('a new install creates no earlier font database', async () => {
  await adoptLegacyFonts(fakeIndexedDB({}), async () => assert.fail('opened the current database'))
})
