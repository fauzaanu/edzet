import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server, marketDraft, marketAssignments, assignMarketField
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-market-fields', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
  })
  const module = await server.ssrLoadModule('/src/lib/spreadsheets/MarketFields.svelte')
  marketDraft = module.marketDraft
  marketAssignments = module.marketAssignments
  assignMarketField = module.assignMarketField
})
after(async () => { await server?.close() })

test('stock roles start unassigned and retain explicit physical bindings in arbitrary order', () => {
  let draft = marketDraft()
  assert.deepEqual(marketAssignments(draft), [])
  for (const [role, field] of [['volume', 'C'], ['close', 'AA'], ['high', 'Z'], ['low', 'G'], ['open', 'K']]) {
    draft = assignMarketField(draft, role, field)
  }
  const saved = { volume: 'C', close: 'AA', high: 'Z', low: 'G', open: 'K', candles: true }
  assert.deepEqual({ ...draft, candles: true }, saved)
  const copy = marketDraft(saved)
  assert.deepEqual(copy, saved)
  assert.notEqual(copy, saved)
  assert.deepEqual(marketAssignments(copy), ['Z', 'G', 'AA', 'K', 'C'])
})

test('clearing open also removes candles, clearing volume leaves the price bindings intact', () => {
  const saved = { open: 'F', high: 'D', low: 'C', close: 'E', volume: 'B', candles: true }
  const noVolume = assignMarketField(saved, 'volume', '')
  assert.deepEqual(noVolume, { open: 'F', high: 'D', low: 'C', close: 'E', candles: true })
  assert.deepEqual(assignMarketField(noVolume, 'open', ''), { high: 'D', low: 'C', close: 'E' })
  assert.deepEqual(assignMarketField(saved, 'open', ''), { high: 'D', low: 'C', close: 'E', volume: 'B' })
  assert.deepEqual(marketAssignments(assignMarketField(noVolume, 'low', '')), ['D', 'E', 'F'])
  assert.equal(saved.candles, true)
  assert.equal(saved.volume, 'B')
})
