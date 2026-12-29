// Headless checks for the Benchmark pure helpers. Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

// helpers.ts reuses the Model Picker grouping, whose provider list is a Svelte store
// and whose bindings import the desktop runtime: compile runes and stub the runtime.
const stubRuntimePlugin = {
  name: 'stub-edzet-runtime',
  enforce: 'pre',
  resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
  load(id) {
    if (id === '\0edzet-runtime') return `
      export class RuntimeError extends Error {}
      export const Call = { ByName: async () => [], RuntimeError }
      export class CancellablePromise extends Promise { cancel() {} }
      export const Browser = { OpenURL: async () => undefined }
      export const Clipboard = { SetText: async () => true, Text: async () => '' }
      export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
      export const isDesktopRuntime = () => false`
  },
}

const root = fileURLToPath(new URL('..', import.meta.url))
let server
let h

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-benchmark', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin, svelte({ compilerOptions: { runes: true } })],
  })
  h = await server.ssrLoadModule('/src/lib/benchmark/helpers.ts')
})
after(async () => { await server?.close() })

test('default effort starts at low, else the lowest level, else empty', () => {
  assert.equal(h.defaultEffort(['high', 'low', 'medium']), 'low')
  assert.equal(h.defaultEffort(['high', 'medium']), 'medium')
  assert.equal(h.defaultEffort(['max', 'minimal']), 'minimal')
  assert.equal(h.defaultEffort([]), '')
  assert.equal(h.defaultEffort(null), '')
})

const sizes = [
  { id: 'quick', perTask: 5, writing: 4 },
  { id: 'standard', perTask: 15, writing: 6 },
  { id: 'full', perTask: 318, writing: 6 },
]

test('turns multiply targets by selected items per size', () => {
  const all = ['mt', 'classification', 'ner', 'qa', 'writing']
  assert.equal(h.itemsPerTarget('quick', all, sizes), 24)
  assert.equal(h.totalTurns(4, h.itemsPerTarget('quick', all, sizes)), 96)
  assert.equal(h.itemsPerTarget('standard', ['mt', 'writing'], sizes), 21)
  assert.equal(h.itemsPerTarget('full', ['qa'], sizes, { qa: 300 }), 300)
  assert.equal(h.itemsPerTarget('full', ['writing'], sizes), 6)
  assert.equal(h.itemsPerTarget('quick', [], sizes), 0)
  assert.equal(h.itemsPerTarget('nope', all, sizes), 0)
  const ocrSizes = [{ id: 'quick', perTask: 5, writing: 4, ocr: 3 }, { id: 'standard', perTask: 15, writing: 6, ocr: 6 }, { id: 'full', perTask: 0, writing: 6, ocr: 6 }]
  assert.equal(h.itemsPerTarget('quick', ['ocr'], ocrSizes), 3)
  assert.equal(h.itemsPerTarget('quick', ['ocr'], ocrSizes, {}, 2), 5)
  assert.equal(h.itemsPerTarget('standard', ['ocr'], ocrSizes, {}, 4), 10)
  assert.equal(h.itemsPerTarget('full', ['ocr'], ocrSizes, {}, 1), 7)
  assert.equal(h.itemsPerTarget('quick', ['ocr', 'writing'], ocrSizes, {}, 2), 9)
  assert.equal(h.itemsPerTarget('quick', ['writing'], ocrSizes, {}, 2), 4)
  assert.equal(h.runSuitesLabel(['mt', 'ocr', 'writing']), 'FENVARU · Dhivehi OCR · Writing Arena')
  assert.equal(h.runSuitesLabel(['ocr']), 'Dhivehi OCR')
  assert.equal(h.totalTurns(0, 24), 0)
})

const row = (key, over) => ({
  targetKey: key, overallScore: null, mtScore: null, classificationScore: null, nerScore: null,
  qaScore: null, thaanaHygiene: null, arenaElo: 1000, arenaVotes: 0, avgLatencyMs: 0, ...over,
})

test('leaderboard sorts best first, nulls last, stable on ties', () => {
  const rows = [row('a', { overallScore: 50 }), row('b', { overallScore: 70 }), row('c'), row('d', { overallScore: 70 })]
  assert.deepEqual(h.sortScorecards(rows).map(r => r.targetKey), ['b', 'd', 'a', 'c'])
  const lat = [row('a', { avgLatencyMs: 900 }), row('b', { avgLatencyMs: 0 }), row('c', { avgLatencyMs: 300 })]
  assert.deepEqual(h.sortScorecards(lat, 'latency').map(r => r.targetKey), ['c', 'a', 'b'])
  const arena = [row('a', { arenaElo: 1100 }), row('b', { arenaElo: 1016, arenaVotes: 2 })]
  assert.deepEqual(h.sortScorecards(arena, 'arena').map(r => r.targetKey), ['b', 'a'])
  const mt = [row('a', { mtScore: 40, overallScore: 10 }), row('b', { mtScore: 40, overallScore: 60 })]
  assert.deepEqual(h.sortScorecards(mt, 'mt').map(r => r.targetKey), ['b', 'a'])
  const ocr = [
    row('a', { ocrScore: 70 }),
    row('b', { ocrScore: null, overallScore: 99 }),
    row('c', { ocrScore: 92.5 }),
  ]
  assert.deepEqual(h.sortScorecards(ocr, 'ocr').map(r => r.targetKey), ['c', 'a', 'b'])
})

test('arena helpers find unvoted pairs and count progress', () => {
  const pairs = [
    { pairId: '1', vote: 'a', revealed: true },
    { pairId: '2', vote: '', revealed: false },
    { pairId: '3', vote: '', revealed: false },
  ]
  assert.deepEqual(h.arenaProgress(pairs), { voted: 1, total: 3 })
  assert.equal(h.hasUnvoted(pairs), true)
  assert.equal(h.nextUnvoted(pairs), 1)
  assert.equal(h.nextUnvoted(pairs, 1), 2)
  assert.equal(h.nextUnvoted(pairs, 2), 1)
  assert.equal(h.nextUnvoted([{ pairId: 'x', vote: 'tie', revealed: true }]), -1)
  assert.equal(h.nextUnvoted([]), -1)
})

test('formatting', () => {
  assert.equal(h.formatScore(71.234), '71.2')
  assert.equal(h.formatScore(null), '–')
  assert.equal(h.formatLatency(1400), '1.4s')
  assert.equal(h.formatLatency(450), '450ms')
  assert.equal(h.formatLatency(0), '–')
  assert.equal(h.formatSpeed(42.6), '43 ch/s')
  assert.equal(h.formatSpeed(3.21), '3.2 ch/s')
  assert.equal(h.formatElapsed(65_000), '1:05')
  assert.equal(h.formatElapsed(3_725_000), '1:02:05')
  assert.equal(h.hygieneSummary({ thaanaRatio: 0.98, validFiliRatio: 99, foreignLeakCount: 1, hygieneScore: 97 }),
    'Thaana 98% · fili 99% · 1 leak')
  assert.equal(h.hygieneSummary(null), '')
  assert.equal(h.targetKey({ harness: 'claude', model: 'haiku', effort: 'low' }), 'claude|haiku|low')
})

test('benchmark models drop Default, image-only and orchestrator models', () => {
  const kept = h.benchmarkModels([
    { id: '', label: 'Default' },
    { id: 'img', label: 'Image', imageOnly: true },
    { id: 'gemini-pro-orchestrator-neon', label: 'Orchestrator (Neon)' },
    { id: 'x', label: 'Orchestrator (Carbon)' },
    { id: 'sonnet', label: 'Sonnet', efforts: ['low', 'high'] },
  ])
  assert.deepEqual(kept.map(m => m.id), ['sonnet'])
  const entries = h.benchmarkEntries('claude', [{ id: '', label: 'Default' }, { id: 'sonnet', label: 'Sonnet' }])
  assert.deepEqual(entries.map(e => e.baseId), ['sonnet'])
  assert.equal(h.benchmarkEntries('codex', []).length, 0)
})

test('benchmark entries collapse level variants and resolve model ID and effort', () => {
  const entries = h.benchmarkEntries('agy', [
    { id: 'gemini-4-neon-low', label: 'Gemini 4 Neon (Low)' },
    { id: 'gemini-4-neon-medium', label: 'Gemini 4 Neon (Medium)' },
    { id: 'gemini-4-neon-high', label: 'Gemini 4 Neon (High)' },
    { id: 'gemini-4-neon-xhigh', label: 'Gemini 4 Neon (XHigh)' },
  ])
  assert.equal(entries.length, 1)
  assert.equal(entries[0].label, 'Gemini 4 Neon')
  assert.deepEqual(entries[0].levels, ['low', 'medium', 'high', 'extra'])
  assert.deepEqual(h.benchmarkTarget(entries[0], 'low'), { model: 'gemini-4-neon-low', effort: '' })
  assert.deepEqual(h.benchmarkTarget(entries[0], 'extra'), { model: 'gemini-4-neon-xhigh', effort: '' })

  const [claude] = h.benchmarkEntries('claude', [{ id: 'opus', label: 'Opus', efforts: ['low', 'medium', 'high'] }])
  assert.deepEqual(h.benchmarkTarget(claude, 'high'), { model: 'opus', effort: 'high' })
  assert.deepEqual(h.benchmarkTarget(claude, 'max'), { model: 'opus', effort: 'low' })
  const [plain] = h.benchmarkEntries('codex', [{ id: 'm', label: 'M' }])
  assert.deepEqual(h.benchmarkTarget(plain, 'low'), { model: 'm', effort: '' })
})

test('target display shows one clean name and one level pill', () => {
  assert.deepEqual(h.targetDisplay({ model: 'fable', modelLabel: 'Fable', effort: 'low' }), { name: 'Fable', level: 'Low' })
  assert.deepEqual(h.targetDisplay({ model: 'gemini-4-neon-low', modelLabel: 'Gemini 4 Neon', effort: '' }), { name: 'Gemini 4 Neon', level: 'Low' })
  assert.deepEqual(h.targetDisplay({ model: 'gpt', modelLabel: 'GPT-6.2-Sol (Low)', effort: 'low' }), { name: 'GPT-6.2-Sol', level: 'Low' })
  assert.deepEqual(h.targetDisplay({ model: 'g-xhigh', modelLabel: 'G', effort: '' }), { name: 'G', level: 'Extra' })
  assert.deepEqual(h.targetDisplay({ model: 'plain', modelLabel: '', effort: '' }), { name: 'plain', level: '' })
  assert.deepEqual(h.targetDisplay({ model: '', effort: '' }), { name: 'Default', level: '' })
})

test('includesFenvaru detects FENVARU tasks', () => {
  assert.equal(h.includesFenvaru(['writing', 'qa']), true)
  assert.equal(h.includesFenvaru(['writing']), false)
  assert.equal(h.includesFenvaru(null), false)
})

test('runSuites splits a run into separate benchmarks', () => {
  assert.deepEqual(h.runSuites(['mt', 'qa']), ['fenvaru'])
  assert.deepEqual(h.runSuites(['ocr']), ['ocr'])
  assert.deepEqual(h.runSuites(['writing']), ['writing'])
  assert.deepEqual(h.runSuites(['writing', 'ner', 'ocr']), ['fenvaru', 'ocr', 'writing'])
  assert.deepEqual(h.runSuites(null), [])
  assert.deepEqual(h.suiteTasks('fenvaru'), ['mt', 'classification', 'ner', 'qa'])
  assert.deepEqual(h.suiteTasks('ocr'), ['ocr'])
  assert.equal(h.defaultSort('ocr'), 'ocr')
  assert.equal(h.defaultSort('writing'), 'writingHygiene')
  assert.equal(h.defaultSort('writing', true), 'arena')
  assert.equal(h.defaultSort('fenvaru'), 'overall')
})

test('per-suite sorting and item counts stay within one benchmark', () => {
  const base = { overallScore: null, mtScore: null, classificationScore: null, nerScore: null, qaScore: null, thaanaHygiene: null, arenaElo: 0, arenaVotes: 0, avgLatencyMs: 0 }
  const ocr = [
    { ...base, targetKey: 'a', ocrScore: 80, ocrNormScore: 70, ocrWordScore: 60 },
    { ...base, targetKey: 'b', ocrScore: 90, ocrNormScore: 95, ocrWordScore: null },
  ]
  assert.deepEqual(h.sortScorecards(ocr, 'ocrNorm').map(r => r.targetKey), ['b', 'a'])
  assert.deepEqual(h.sortScorecards(ocr, 'ocrWord').map(r => r.targetKey), ['a', 'b'])
  const writing = [{ ...base, targetKey: 'a', writingHygiene: 50 }, { ...base, targetKey: 'b', writingHygiene: 90 }, { ...base, targetKey: 'c' }]
  assert.deepEqual(h.sortScorecards(writing, 'writingHygiene').map(r => r.targetKey), ['b', 'a', 'c'])
  const sizes = [{ id: 'quick', perTask: 5, writing: 4, ocr: 3 }, { id: 'full', perTask: 50, writing: 6, ocr: 6 }]
  assert.equal(h.itemsPerTarget('quick', h.suiteTasks('fenvaru'), sizes), 20)
  assert.equal(h.itemsPerTarget('full', h.suiteTasks('ocr'), sizes, {}, 2), 8)
  assert.equal(h.itemsPerTarget('quick', h.suiteTasks('writing'), sizes), 4)
})
