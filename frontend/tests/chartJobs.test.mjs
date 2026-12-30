import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, ChartJobClient, chartJobRequest
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chart-jobs', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [{
      name: 'stub-edzet-runtime',
      enforce: 'pre',
      resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
      load(id) { if (id === '\0edzet-runtime') return 'export class RuntimeError extends Error {}; export const Call = { ByName: async () => [], RuntimeError }; export class CancellablePromise extends Promise { cancel() {} }; export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }; export const Browser = { OpenURL: async () => undefined }; export const Clipboard = { SetText: async () => true, Text: async () => "" }; export const isDesktopRuntime = () => false' },
    }],
  })
  const jobs = await server.ssrLoadModule('/src/lib/spreadsheets/chartJobs.ts')
  ChartJobClient = jobs.ChartJobClient
  chartJobRequest = jobs.chartJobRequest
})
after(async () => { await server?.close() })

const input = { id: 'doc', version: 6, sheet: 'Data', spec: { id: 'temporary', type: 'line', range: 'A1:B5' } }
const ref = { id: 'doc', version: 6, handle: 'opaque' }
const info = () => ({ ...ref, sheet: 'Data', profile: { rows: 4 }, expiresAt: Date.now() + 120000 })
const workbook = cells => ({ sheets: [{ name: 'Data', cells }] })

test('inspector sends only deltas, including clears and other sheets, with the saved revision', () => {
  const saved = { sheets: [{ name: 'Data', cells: { A1: 'Name', A2: 'old', B2: '=Inputs!B3' } }, { name: 'Inputs', cells: { B3: '7' } }] }
  const current = structuredClone(saved)
  delete current.sheets[0].cells.A2
  current.sheets[0].cells.A3 = 'ދިވެހި'
  current.sheets[1].cells.B3 = '0'
  const request = chartJobRequest({ ...input, saved, current })
  current.sheets[1].cells.B3 = '9'
  assert.deepEqual(JSON.parse(JSON.stringify(request)), {
    ...input, deltas: [
      { sheet: 'Data', ref: 'A3', raw: 'ދިވެހި' },
      { sheet: 'Data', ref: 'A2', raw: '' },
      { sheet: 'Inputs', ref: 'B3', raw: '0' },
    ],
  })
  const clean = { id: 'doc', version: 6, sheet: 'Data', chartId: 'chart' }
  assert.deepEqual(JSON.parse(JSON.stringify(chartJobRequest({ ...clean, saved, current: saved }))), clean)
})

test('preflight rejects missing baselines, structural changes, large or escaped edits before transport', () => {
  const saved = workbook({})
  const changed = cells => chartJobRequest({ ...input, saved, current: workbook(cells) })
  assert.throws(() => chartJobRequest({ ...input, version: 0 }), /saved/)
  assert.throws(() => chartJobRequest({ ...input, chartId: 'also' }), /one chart/)
  assert.throws(() => chartJobRequest({ ...input, current: saved }), /Save sheet/)
  assert.throws(() => chartJobRequest({ ...input, saved, current: { sheets: [{ name: 'New' }] } }), /Save sheet/)
  const cells = Object.fromEntries(Array.from({ length: 1024 }, (_, i) => ['B' + (i + 1), '7']))
  assert.equal(changed(cells).deltas.length, 1024)
  assert.throws(() => changed({ ...cells, A1: '1' }), /Save large/)
  for (const c of ['<', '>', '&', '\u2028', '\u2029']) {
    assert.throws(() => changed({ A1: c.repeat(20000), A2: c.repeat(20000) }), /Save large/)
  }
  assert.throws(() => changed({ A1: '界'.repeat(30000), A2: '界'.repeat(30000), A3: '界'.repeat(30000) }), /Save large/)
})

// Simulate cancellation racing an already dispatched response. The bridge
// may deliver a success, a late failure, or a cancellation rejection.
function deferred(request) {
  const entry = { request, cancelled: 0 }
  entry.promise = new Promise((resolve, reject) => Object.assign(entry, { resolve, reject }))
  entry.promise.cancel = () => { entry.cancelled++ }
  return entry
}
function harness() {
  const opens = [], pages = [], releases = []
  const client = new ChartJobClient({
    OpenChartJob(request) { opens.push(deferred(request)); return opens.at(-1).promise },
    ReadChartPage(request) { pages.push(deferred(request)); return pages.at(-1).promise },
    async ReleaseChartJob(request) { releases.push(request) },
  })
  return { client, opens, pages, releases }
}
async function opened() {
  const h = harness()
  const promise = h.client.open(input)
  h.opens[0].resolve(info())
  h.job = await promise
  return h
}
function response({ request: { sequence, offset } }) {
  return {
    sequence, offset, firstRow: offset + 2, nextOffset: offset === 2 ? undefined : offset + 2,
    labels: ['ދިވެހި', 'Other'], elapsed: [61, 65],
    columns: [{ column: 'B', values: [0, null], gaps: ['', 'blank'], base: [0, null], end: [0, null] }],
  }
}

test('a superseded open releases its late handle without losing the replacement', async () => {
  const { client, opens, releases } = harness()
  const first = client.open(input)
  const second = client.open({ ...input, version: 7 })
  assert.equal(opens[0].cancelled, 1)
  opens[1].resolve({ ...info(), version: 7, handle: 'replacement' })
  assert.equal((await second).version, 7)
  opens[0].resolve(info())
  assert.equal(await first, undefined)
  assert.deepEqual(releases, [ref])
  await client.close()
  await client.close()
  assert.deepEqual(releases, [ref, { ...ref, version: 7, handle: 'replacement' }])
})

test('cancel before open settles and reject stale or failed opens', async () => {
  const { client, opens, releases } = harness()
  const cancelled = client.open(input)
  await client.close()
  opens[0].reject(new Error('cancelled'))
  assert.equal(await cancelled, undefined)
  const stale = client.open(input)
  opens[1].resolve({ ...info(), expiresAt: Date.now() - 1 })
  await assert.rejects(stale, /stale/)
  assert.deepEqual(releases, [ref])
  const failed = client.open(input)
  opens[2].reject(new Error('document changed'))
  await assert.rejects(failed, /document changed/)
  await assert.rejects(client.page(0), /Open/)
})

test('short pages preserve offsets, zeroes, null gaps, elapsed values and sheet rows', async () => {
  const { client, pages, releases } = await opened()
  await assert.rejects(client.page(-1), /bounds/)
  await assert.rejects(client.page(0, 0), /bounds/)
  const first = client.page(0, 9999)
  assert.deepEqual(pages[0].request, { ...ref, offset: 0, limit: 2048, sequence: 1 })
  pages[0].resolve(response(pages[0]))
  const page = await first
  assert.deepEqual(page, response(pages[0]))
  const next = client.page(page.nextOffset)
  pages[1].resolve(response(pages[1]))
  assert.equal((await next).firstRow, 4)
  await client.close()
  assert.deepEqual(releases, [ref])
})

test('at most two outstanding reads and no stale results on navigation or teardown', async () => {
  const { client, pages, releases } = await opened()
  const first = client.page(0)
  const second = client.page(2)
  assert.equal(pages[0].cancelled, 1)
  await assert.rejects(client.page(0), /Wait/)
  assert.equal(pages.length, 2)
  pages[0].reject(new Error('cancelled'))
  assert.equal(await first, undefined)
  await client.close()
  assert.equal(pages[1].cancelled, 1)
  pages[1].resolve(response(pages[1]))
  assert.equal(await second, undefined)
  assert.deepEqual(releases, [ref])
})

test('bad vectors, stale sequence, stalled offsets and read errors retire the handle', async () => {
  for (const invalid of [{ elapsed: [1] }, { sequence: 12 }, { nextOffset: 0 }, { columns: [] }, null]) {
    const { client, pages, releases } = await opened()
    const page = client.page(0)
    if (invalid) pages[0].resolve({ ...response(pages[0]), ...invalid })
    else pages[0].reject(new Error('revision conflict'))
    await assert.rejects(page, invalid ? /Invalid chart page/ : /revision conflict/)
    await assert.rejects(client.page(0), /Open/)
    assert.deepEqual(releases, [ref])
  }
})

test('50 open, read and close cycles release each handle exactly once', async () => {
  const { client, opens, pages, releases } = harness()
  for (let i = 0; i < 50; i++) {
    const pending = client.open(input)
    opens[i].resolve({ ...info(), handle: String(i) })
    await pending
    const page = client.page(0)
    pages[i].resolve(response(pages[i]))
    await page
    await client.close()
  }
  assert.deepEqual(releases.map(r => r.handle), Array.from({ length: 50 }, (_, i) => String(i)))
})

test('expiration before or during navigation clears the inspector handle', async () => {
  for (const during of [false, true]) {
    const { client, pages, job, releases } = await opened()
    if (!during) job.expiresAt = 0
    const request = client.page(0)
    if (during) {
      job.expiresAt = 0
      pages[0].resolve(response(pages[0]))
    }
    await assert.rejects(request, /expired/)
    assert.deepEqual(releases, [ref])
    assert.equal(pages.length, during ? 1 : 0)
  }
})
