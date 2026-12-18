import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server, distributionDraft, prepareDistribution
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-distribution-fields', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
  })
  const module = await server.ssrLoadModule('/src/lib/spreadsheets/DistributionFields.svelte')
  distributionDraft = module.distributionDraft
  prepareDistribution = module.prepareDistribution
})
after(async () => { await server?.close() })

test('histogram controls preserve zero cutoffs and isolate each rule when switching chart families', () => {
  const options = { binning: 'frequency', bins: 12, underflow: 0, overflow: 8 }
  const draft = distributionDraft(options)
  assert.deepEqual(prepareDistribution('histogram', draft, 1).options, options)
  draft.rule = 'fixed'
  draft.width = '0.25'
  assert.deepEqual(prepareDistribution('pareto', draft, 1).options, { width: 0.25, underflow: 0, overflow: 8 })
  draft.rule = 'edges'
  draft.edges = '-.1, 0, 2E-2, 3.'
  const edges = { edges: [-0.1, 0, 0.02, 3] }
  assert.deepEqual(prepareDistribution('histogram', draft, 1).options, edges)
  assert.deepEqual(prepareDistribution('pareto', distributionDraft(edges), 1).options, edges)
  const box = { quartiles: 'exclusive', showMean: true, meanLine: true, hideOutliers: true }
  Object.assign(draft, { quartiles: 'exclusive', mean: true, line: true, outliers: false })
  assert.deepEqual(prepareDistribution('box', draft, 32).options, box)
  assert.deepEqual(prepareDistribution('box', distributionDraft(box), 1).options, box)
  assert.deepEqual(prepareDistribution('column', draft, 2), {})
})

test('the inspector rejects partial numbers, invalid cutoffs, malformed edges and excess fields without an automatic fallback', () => {
  const prepare = (overrides, count = 1, type = 'histogram') => prepareDistribution(type, { ...distributionDraft(), ...overrides }, count)
  for (const bins of ['0', '-1', '1.5', '101', '2e', 'Infinity']) assert.match(prepare({ bins }).problem, /1–100/)
  for (const width of ['0', '', '-2', 'NaN', '1e999', '1e-999']) assert.match(prepare({ rule: 'fixed', width }).problem, /width/)
  for (const edges of ['', ' ', '0x10', '1,', '1,,3', '2,2', '2,1', '-1,2e', '0,Infinity', Array.from({ length: 100 }, (_, i) => i).join(',')]) {
    assert.match(prepare({ rule: 'edges', edges }).problem, /cut points/)
  }
  assert.equal(prepare({ bins: '100' }).options.bins, 100)
  assert.equal(prepare({ rule: 'edges', edges: Array.from({ length: 99 }, (_, i) => i).join(',') }).options.edges.length, 99)
  assert.match(prepare({ underflow: '0', overflow: '0' }).problem, /less/)
  assert.match(prepare({ underflow: '1e-999' }).problem, /finite/)
  assert.match(prepare({ overflow: '2.4.3' }).problem, /finite/)
  assert.match(prepare({}, 2, 'pareto').problem, /one numeric/)
  assert.match(prepare({}, 33, 'box').problem, /32/)
})
