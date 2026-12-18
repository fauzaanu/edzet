import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server, subtotalRows, markSubtotal
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-stage-fields', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
  })
  const module = await server.ssrLoadModule('/src/lib/spreadsheets/StageFields.svelte')
  subtotalRows = module.subtotalRows
  markSubtotal = module.markSubtotal
})
after(async () => { await server?.close() })

test('subtotal choices follow physical value cells and retain repeat labels, leading gaps and valid zeros', () => {
  const data = { firstRow: 7, labels: ['', 'Start', 'Change', 'މާލެ', 'Change', 'Total', 'Unchanged'],
    series: [{ column: 'AA', values: [null, 10, 7, 17, -4, 13, 0], gaps: ['formulaEmpty'] }] }
  const rows = subtotalRows(data)
  assert.deepEqual(rows.map(row => row.ref), ['AA7', 'AA8', 'AA9', 'AA10', 'AA11', 'AA12', 'AA13'])
  assert.deepEqual(rows.filter(r => r.opening).map(r => r.ref), ['AA8'])
  assert.equal(rows[0].gap, 'formulaEmpty')
  assert.equal(rows[3].label, 'މާލެ')
  assert.equal(rows[6].value, 0)
  assert.equal(subtotalRows({ ...data, series: [{ ...data.series[0], values: [null, 0, 1] }] })[1].opening, true)
  for (const invalid of [null, { ...data, series: [] }, { ...data, rowSeries: true }, { ...data, labels: Array(129).fill('') },
    { ...data, series: [...data.series, ...data.series] }]) assert.deepEqual(subtotalRows(invalid), [])
})

test('marking subtotals orders by source row without mutating the saved references or adding duplicates', () => {
  const input = ['AA12']
  const withEarlier = markSubtotal(input, 'AA9', true)
  assert.deepEqual(withEarlier, ['AA9', 'AA12'])
  assert.deepEqual(input, ['AA12'])
  assert.deepEqual(markSubtotal(withEarlier, 'AA9', true), withEarlier)
  assert.deepEqual(markSubtotal(withEarlier, 'AA9', false), input)
})
