// Headless checks for the localStorage chat import helpers.
// Run with: node --test src/lib/chat/*.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'

// Loaded by URL so Node reads the TypeScript source directly.
const m: typeof import('./legacyImport') = await import(new URL('./legacyImport.ts', import.meta.url).href)

const key = (projectId: string, documentId = '') => m.LEGACY_CHAT_PREFIX + JSON.stringify([projectId, documentId])

function storage(entries: Record<string, string>) {
  const data = new Map(Object.entries(entries))
  const calls: string[] = []
  return {
    calls, data,
    get length() { return data.size },
    key: (index: number) => [...data.keys()][index] ?? null,
    getItem: (name: string) => data.get(name) ?? null,
    setItem: () => { calls.push('setItem') },
    removeItem: () => { calls.push('removeItem') },
    clear: () => { calls.push('clear') },
  }
}

test('a storage key names its project and document', () => {
  assert.deepEqual(m.legacyScope(key('p1', 'd1')), { projectId: 'p1', documentId: 'd1' })
  assert.deepEqual(m.legacyScope(key('p1')), { projectId: 'p1', documentId: '' })
  assert.equal(m.legacyScope(key('')), null)
  assert.equal(m.legacyScope('edzet.chat.width'), null)
  assert.equal(m.legacyScope(m.LEGACY_CHAT_PREFIX + 'not json'), null)
})

test('messages keep role, text, identity, error, epoch milliseconds and attachment refs', () => {
  const chat = m.legacyConversation(key('p1', 'd1'), JSON.stringify({
    messages: [
      { role: 'user', text: 'ސަލާމް', at: 1767261600123, files: [{ name: 'a.pdf', kind: 'document', path: '/tmp/a.pdf' }, { kind: 'image' }], contexts: ['Notes'] },
      { role: 'assistant', text: 'Hello', harness: 'claude', model: 'Sonnet', at: 1767261605000.7,
        activity: [{ kind: 'thinking', text: 'hm' }], thoughts: [2, null], error: 'Stopped' },
      { role: 'system', text: 'ignored' },
      'broken',
    ],
    sessions: {},
  }))
  assert.ok(chat)
  assert.deepEqual(chat.messages, [
    { role: 'user', text: 'ސަލާމް', at: 1767261600123, files: [{ name: 'a.pdf', kind: 'document', size: 0 }] },
    { role: 'assistant', text: 'Hello', harness: 'claude', model: 'Sonnet', error: 'Stopped', at: 1767261605000,
      activity: [{ kind: 'thinking', text: 'hm' }], thoughts: [2, null] },
  ])
  assert.deepEqual([chat.sourceKey, chat.projectId, chat.documentId], [key('p1', 'd1'), 'p1', 'd1'])
})

test('an Antigravity session survives only when it was saved over ACP', () => {
  const sessions = { codex: 's-codex', antigravity: 's-agy', 'bad key!': 'x', claude: 7 }
  const acp = m.legacyConversation(key('p1'), JSON.stringify({ messages: [], sessions, antigravityProtocol: 'acp' }))
  assert.deepEqual(acp?.sessions, { codex: 's-codex', antigravity: 's-agy' })
  assert.equal(acp?.antigravityProtocol, 'acp')
  const old = m.legacyConversation(key('p1'), JSON.stringify({ messages: [], sessions }))
  assert.deepEqual(old?.sessions, { codex: 's-codex' })
  assert.equal(old?.antigravityProtocol, '')
})

test('skills and the skills mode are normalized as the earlier loader did', () => {
  const read = (saved: object) => m.legacyConversation(key('p1'), JSON.stringify({ messages: [], ...saved }))
  assert.deepEqual([read({ skills: ['a', 3, 'b'] })?.skills, read({ skills: ['a'] })?.skillMode], [['a', 'b'], 'manual'])
  assert.deepEqual(read({ skills: [] })?.skills, [])
  // A saved chat without a selection predates the setting and loads every skill.
  assert.equal(read({})?.skills, null)
  assert.equal(read({ skills: 'all' })?.skills, null)
  assert.equal(read({ skillMode: 'auto' })?.skillMode, 'auto')
  assert.equal(read({ skillMode: 'AUTO' })?.skillMode, 'manual')
})

test('only the latest 50 messages are taken', () => {
  const messages = Array.from({ length: 60 }, (_, index) => ({ role: 'user', text: 'm' + index }))
  const chat = m.legacyConversation(key('p1'), JSON.stringify({ messages }))
  assert.equal(chat?.messages?.length, 50)
  assert.equal(chat?.messages?.[0].text, 'm10')
})

test('unreadable entries are skipped', () => {
  assert.equal(m.legacyConversation(key('p1'), null), null)
  assert.equal(m.legacyConversation(key('p1'), '{broken'), null)
  assert.equal(m.legacyConversation(key('p1'), '[]'), null)
  assert.equal(m.legacyConversation('edzet.ai-defaults.v1', '{"messages":[]}'), null)
})

test('collecting reads every saved chat and never writes or deletes a key', () => {
  const store = storage({
    'edzet.chat.width': '420',
    [key('p2', 'd9')]: JSON.stringify({ messages: [{ role: 'user', text: 'two' }] }),
    [key('p1')]: JSON.stringify({ messages: [{ role: 'user', text: 'one' }] }),
    [key('p1', 'd1')]: '{broken',
  })
  const before = new Map(store.data)
  const chats = m.collectLegacyChats(store)
  assert.deepEqual(chats.map(chat => [chat.projectId, chat.documentId]), [['p1', ''], ['p2', 'd9']])
  assert.deepEqual(store.calls, [])
  assert.deepEqual(store.data, before)
})

test('pending chats are those of the project with messages that were not handled before', () => {
  const chats = m.collectLegacyChats(storage({
    [key('p1')]: JSON.stringify({ messages: [{ role: 'user', text: 'one' }] }),
    [key('p1', 'd1')]: JSON.stringify({ messages: [{ role: 'user', text: 'two' }] }),
    [key('p1', 'd2')]: JSON.stringify({ messages: [] }),
    [key('p2')]: JSON.stringify({ messages: [{ role: 'user', text: 'other' }] }),
  }))
  const pending = m.pendingLegacyChats(chats, 'p1', new Set([key('p1')]))
  assert.deepEqual(pending.map(chat => chat.documentId), ['d1'])
})

test('batches hold at most 50 chats, and only settled outcomes count as handled', () => {
  const batches = m.legacyBatches(Array.from({ length: 120 }, (_, index) => index))
  assert.deepEqual(batches.map(batch => batch.length), [50, 50, 20])
  assert.deepEqual(m.legacyBatches([]), [])
  assert.deepEqual(['imported', 'already_imported', 'empty', 'project_missing', ''].map(m.legacyHandled),
    [true, true, true, false, false])
})
