// Unit tests for the shared paginator's pure helpers (internal/docmodel/assets/paginate.js).
// Layout itself needs a browser engine and is covered by the Go PDF tests.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import vm from 'node:vm'

const source = readFileSync(new URL('../../internal/docmodel/assets/paginate.js', import.meta.url), 'utf8')

function load() {
  const sandbox = { window: {}, module: { exports: {} } }
  vm.runInNewContext(source, sandbox)
  return sandbox.window.edzetPaginate
}

test('paginate script is ES2020 without requestAnimationFrame or network', () => {
  assert.doesNotMatch(source.replace(/\/\*[\s\S]*?\*\//, ""), /requestAnimationFrame|fetch\(|XMLHttpRequest|import\(/)
  assert.equal(typeof load(), 'function')
})

test('generated frontend asset mirrors the script', () => {
  const assets = readFileSync(new URL('../src/lib/docmodel/assets.ts', import.meta.url), 'utf8')
  const line = assets.split('\n').find((l) => l.startsWith('export const paginateJS'))
  assert.ok(line)
  assert.equal(JSON.parse(line.slice(line.indexOf('= ') + 2)), source)
})

test('lengths and margins', () => {
  const { length, margins } = load().internals
  assert.equal(length('72pt'), 96)
  assert.equal(length('1in'), 96)
  assert.equal(length('1440tw'), 96)
  assert.ok(Math.abs(length('210mm') - 793.7) < 0.1)
  assert.equal(length('bogus', 5), 5)
  assert.deepEqual({ ...margins('1440tw 720tw') }, { top: 96, end: 48, bottom: 96, start: 48 })
  assert.deepEqual({ ...margins({ top: 10, right: 20, bottom: 30, left: 40 }) }, { top: 10, end: 20, bottom: 30, start: 40 })
})

test('page number formats', () => {
  const { formatNumber } = load().internals
  assert.equal(formatNumber(4, 'decimal'), '4')
  assert.equal(formatNumber(14, 'lower-roman'), 'xiv')
  assert.equal(formatNumber(9, 'upper-roman'), 'IX')
  assert.equal(formatNumber(12, 'arabic-indic'), '١٢')
  assert.equal(formatNumber(1, 'thaana'), 'ހ')
  assert.equal(formatNumber(25, 'thaana'), 'ހހ')
})

test('tab stops and defaults', () => {
  const { parseTabs, nextStop } = load().internals
  const stops = parseTabs('2880tw:end:dot,720tw:start:none')
  assert.deepEqual(JSON.parse(JSON.stringify(stops.map((s) => [s.pos, s.align, s.leader]))), [[48, 'start', 'none'], [192, 'end', 'dot']])
  assert.equal(nextStop(stops, 10, 48).pos, 48)
  assert.equal(nextStop(stops, 100, 48).align, 'end')
  assert.equal(nextStop(stops, 200, 48).pos, 240)
})

test('config normalizes size, orientation and the 2,000 page cap', () => {
  const { normalize, MAX_PAGES } = load().internals
  const cfg = normalize({ size: 'A4', orientation: 'landscape', maxPages: 99999, direction: 'rtl' }, {})
  assert.ok(cfg.width > cfg.height)
  assert.equal(cfg.maxPages, MAX_PAGES)
  assert.equal(MAX_PAGES, 2000)
  assert.equal(cfg.direction, 'rtl')
  assert.equal(cfg.widows, 2)
})
