// Headless checks for the system-font writing and interface stacks. Run with: npm test
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { dhivehiDefaults, englishDefault, uiFontStack, validFontName, writingFontStack } from '../src/lib/editor/fonts.svelte.ts'

const auto = 'system-ui, -apple-system, "Segoe UI", "MV Faseyha", "Faruma", "Noto Sans Thaana", sans-serif'

test('both automatic uses system sans then system Thaana names', () => {
  assert.equal(writingFontStack('', ''), auto)
  assert.equal(writingFontStack(englishDefault, ''), auto)
  assert.deepEqual([...dhivehiDefaults], ['MV Faseyha', 'Faruma', 'Noto Sans Thaana'])
})

test('English only puts the English font first', () => {
  assert.equal(writingFontStack('Inter', ''), '"Inter", system-ui, -apple-system, "Segoe UI", "MV Faseyha", "Faruma", "Noto Sans Thaana", sans-serif')
})

test('Dhivehi only replaces the Thaana defaults after the Latin part', () => {
  assert.equal(writingFontStack('', 'Faruma'), 'system-ui, -apple-system, "Segoe UI", "Faruma", sans-serif')
})

test('both custom are quoted, English before Dhivehi', () => {
  assert.equal(writingFontStack('Helvetica Neue', 'A Waheed'), '"Helvetica Neue", system-ui, -apple-system, "Segoe UI", "A Waheed", sans-serif')
})

test('no Edzet aliases in any stack', () => {
  for (const stack of [writingFontStack('', ''), writingFontStack('Inter', 'Faruma'), uiFontStack('system-ui'), uiFontStack('Inter')]) {
    assert.doesNotMatch(stack, /Edzet/)
  }
})

test('invalid or injected names are rejected', () => {
  for (const bad of ['x"; color: red', 'a{b}', "it's", 'a<b', ' padded', 'a\\b', 'x'.repeat(121), 'line\nbreak']) {
    assert.equal(validFontName(bad), false, bad)
    assert.equal(writingFontStack(bad, bad), auto)
  }
  assert.equal(validFontName('MV Faseyha'), true)
})

test('uiFontStack', () => {
  assert.equal(uiFontStack('system-ui'), 'system-ui, -apple-system, "Segoe UI", "MV Faseyha", "Faruma", "Noto Sans Thaana", sans-serif')
  assert.equal(uiFontStack(''), uiFontStack('system-ui'))
  assert.match(uiFontStack('Avenir Next'), /^"Avenir Next", system-ui/)
  assert.equal(uiFontStack('bad"name'), uiFontStack('system-ui'))
})
