// Tab and Shift+Tab inside the active block. Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, tabKey
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('..', import.meta.url)), configFile: false, appType: 'custom',
    logLevel: 'silent', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true } })
  tabKey = (await server.ssrLoadModule('/src/lib/editor/tabKey.ts')).tabKey
})
after(async () => { await server?.close() })

const press = (text, start, end = start, shift = false, composing = false) => tabKey({ text, start, end, shift, composing })
const apply = (text, { change }) => text.slice(0, change.start) + change.text + text.slice(change.end)

test('an IME composition is left alone', () => {
  assert.deepEqual(press('ދިވެހި', 2, 2, false, true), { kind: 'ignore' })
  assert.deepEqual(press('- a', 3, 3, true, true), { kind: 'ignore' })
})

test('a caret in Thaana prose inserts and removes a real tab', () => {
  const text = 'ނަން: ޢަލީ'
  const action = press(text, 5)
  assert.equal(apply(text, action), 'ނަން:\t ޢަލީ')
  assert.equal(apply('ނަން:\t', press('ނަން:\t', 6, 6, true)), 'ނަން:')
})

test('Shift+Tab at a line start steps the indent back, elsewhere does nothing', () => {
  assert.deepEqual(press('ދިވެހި', 0, 0, true), { kind: 'indent', step: -1 })
  assert.deepEqual(press('abc', 2, 2, true), { kind: 'none' })
})

test('a multi-line selection steps the block indent', () => {
  assert.deepEqual(press('one\ntwo', 0, 7), { kind: 'indent', step: 1 })
  assert.deepEqual(press('one\ntwo', 0, 7, true), { kind: 'indent', step: -1 })
})

test('list items nest and un-nest', () => {
  const text = '- އެއް\n- ދެ'
  assert.equal(apply(text, press(text, text.length)), '- އެއް\n  - ދެ')
  const nested = '1. a\n   1. b'
  assert.equal(apply(nested, press(nested, nested.length, nested.length, true)), '1. a\n1. b')
  assert.deepEqual(press('- a', 3, 3, true), { kind: 'none' })
})

test('table cells are walked, and a row is added at the end', () => {
  const text = '| a | b |\n| --- | --- |\n| c | d |'
  const next = press(text, 2)
  assert.equal(text.slice(next.start, next.end), 'b')
  const back = press(text, text.indexOf('c'), text.indexOf('c'), true)
  assert.equal(text.slice(back.start, back.end), 'b')
  assert.equal(apply(text, press(text, text.indexOf('d'))), text + '\n|  |  |')
})

test('code blocks take a tab and give one back', () => {
  const text = '```\n\tx\n```'
  assert.equal(apply(text, press(text, 6)), '```\n\tx\t\n```')
  assert.equal(apply(text, press(text, 6, 6, true)), '```\nx\n```')
})
