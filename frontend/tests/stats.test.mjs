// Edzet counts a document in one place (src/lib/editor/stats.ts). The status
// strip uses it directly and the bundled Reading Stats plugin reads it through
// api.editor.getStats(), so the two never disagree. Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { measureDocument, readableText, WORDS_PER_MINUTE } from '../src/lib/editor/stats.ts'

const plugin = readFileSync(new URL('../../internal/plugins/bundled/reading-stats/index.js', import.meta.url), 'utf8')
const manifest = JSON.parse(readFileSync(new URL('../../internal/plugins/bundled/reading-stats/edzet-plugin.json', import.meta.url), 'utf8'))

test('counts ignore Markdown syntax', () => {
  const stats = measureDocument('## Title\n\n- **bold** item\n- [link](https://example.com)')
  assert.equal(stats.words, 4)
  assert.equal(stats.readingMinutes, 1)
  assert.deepEqual(measureDocument(''), { words: 0, characters: 0, charactersNoSpaces: 0, paragraphs: 0, sentences: 0, readingMinutes: 0 })
  assert.equal(measureDocument(undefined).words, 0)
  assert.equal(readableText('![Alt](a.png) [x](y)\r\n```js'), 'Alt x\n')
})

test('Thaana marks stay part of their word and Thaana question marks end sentences', () => {
  const stats = measureDocument('ދިވެހި ބަހުން ލިޔާ ލިޔުން؟ ދެވަނަ ޖުމްލަ.')
  assert.equal(stats.words, 6)
  assert.equal(stats.sentences, 2)
  assert.equal(measureDocument('Mixed ދިވެހި and English, with it’s apostrophes and well-known hyphens.\r\nSecond line?\n\nThird paragraph!').paragraphs, 2)
})

test('reading time follows the default speed', () => {
  const words = Array.from({ length: WORDS_PER_MINUTE + 1 }, () => 'word').join(' ')
  assert.equal(measureDocument(words).readingMinutes, 2)
})

test('Reading Stats uses Edzet\'s counts and the status bar instead of its own counter', () => {
  assert.match(plugin, /api\.editor\.getStats\(\)/)
  assert.match(plugin, /api\.ui\.registerStatusItem\(/)
  assert.match(plugin, /api\.settings\.get\('wordsPerMinute'\)/)
  assert.match(plugin, /api\.settings\.onChange\(/)
  for (const hook of ['document:open', 'document:change', 'document:close']) assert.ok(plugin.includes(`'${hook}'`), hook)
  // No second implementation of the counting rules.
  assert.doesNotMatch(plugin, /function (measure|readableText)\b/)
  assert.doesNotMatch(plugin, /\\p\{L\}/)
  assert.ok(manifest.permissions.includes('storage'))
  assert.equal(manifest.settingsSchema.find(field => field.key === 'wordsPerMinute').default, WORDS_PER_MINUTE)
})
