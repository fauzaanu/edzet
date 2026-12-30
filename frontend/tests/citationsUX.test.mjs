import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const storage = new Map()
Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
  getItem: k => storage.get(k) ?? null,
  setItem: (k, v) => storage.set(k, v),
} })
const path = '/src/lib/stores/citationsState.svelte.ts'
const panel = readFileSync(root + 'src/lib/components/CitationsPanel.svelte', 'utf8')
const modal = readFileSync(root + 'src/lib/modals/ReferenceModal.svelte', 'utf8')
let server, ux
before(async () => {
  server = await createServer({
    root, configFile: false, cacheDir: 'node_modules/.vite-citations-ux', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true }, plugins: [svelte()],
  })
  ux = await server.ssrLoadModule(path)
})
after(async () => { await server?.close() })

const year = { code: 'missing_field', field: 'issued', citeKey: 'mma', severity: 'warning', line: 9, excerpt: 'A  Study' }
const claim = { code: 'uncited_claim', severity: 'info', line: 12, excerpt: 'Population rose by 42%.' }
const orphan = { code: 'orphan_citation', severity: 'error', citeKey: 'mean', line: 3 }

test('fingerprints survive whitespace and line edits but separate fields, sources and repeated paragraphs', () => {
  const key = ux.findingFingerprint
  assert.equal(key(year), key({ ...year, excerpt: '  a study ', line: 18 }))
  assert.notEqual(key(year), key({ ...year, field: 'author' }))
  assert.notEqual(key(year), key({ ...year, citeKey: 'other' }))
  assert.notEqual(key(orphan), key({ ...orphan, line: 10 }))
  assert.notEqual(key({ ...claim, match: { sourceId: 'a' } }), key({ ...claim, match: { sourceId: 'b' } }))
  const rows = ux.issueRows([claim, { ...claim, line: 15 }])
  assert.notEqual(rows[0].id, rows[1].id)
})

test('reports, tab, filter and decisions survive cold reload, restore and restore all per document', async () => {
  const state = ux.citationState('doc')
  const items = [year, claim, orphan]
  const rows = ux.issueRows(items)
  const first = rows[0].id
  const second = rows[1].id
  const now = new Date().toISOString()
  state.update({ auditReport: { findings: items }, auditedVersion: 7, auditedAt: now,
    overlapReport: { matches: [] }, overlapVersion: 6, overlapAt: now, tab: 'integrity', filter: 'info' })
  state.decide(first, 'ignored')
  state.decide(second, 'resolved')
  assert.deepEqual(ux.citationState('other').value.dismissed, {})
  const reloaded = await server.ssrLoadModule(path + '?cold')
  const next = reloaded.citationState('doc')
  assert.notEqual(next, state)
  assert.deepEqual(next.value, state.value)
  assert.equal(ux.auditStale(next.value, 7), false)
  assert.equal(ux.auditStale(next.value, 8), true)
  assert.equal(ux.auditStale(ux.citationState('other').value, 8), false)
  const visible = filter => ux.filterRows(rows, next.value.dismissed, filter).map(row => row.issue)
  assert.deepEqual(visible('all'), [orphan])
  assert.deepEqual(visible('error'), [orphan])
  assert.deepEqual(visible('ignored'), [year])
  assert.deepEqual(visible('info'), [])
  next.decide(second)
  assert.deepEqual(visible('info'), [claim])
  next.decide(second, 'resolved')
  next.restoreAll(true)
  assert.deepEqual(visible('all'), [year, orphan])
  next.restoreAll()
  assert.deepEqual(visible('warning'), [year])
  const restored = await server.ssrLoadModule(path + '?restored')
  assert.deepEqual(restored.citationState('doc').value.dismissed, {})
})

test('cache evicts the least recently accessed document and tolerates invalid storage', async () => {
  const cacheKey = 'edzet.citations.audit.v1'
  storage.set(cacheKey, '{')
  const fresh = await server.ssrLoadModule(path + '?fresh')
  for (let i = 0; i < 30; i++) fresh.citationState('d' + i).update({ tab: 'integrity' })
  fresh.citationState('d0')
  fresh.citationState('last').update({ tab: 'integrity' })
  const persisted = new Map(JSON.parse(storage.get(cacheKey)))
  assert.equal(persisted.size, 30)
  assert.ok(persisted.has('d0'))
  assert.ok(!persisted.has('d1'))
})

test('repair controls focus the CSL field, seed orphan keys and preserve verification metadata', () => {
  assert.match(panel, /<ReferenceModal[^>]*\{initialKey\}[^>]*\{focusField\}/)
  assert.match(modal, /refId = initialKey/)
  assert.match(modal, /form.elements.namedItem\(name\)/)
  assert.match(modal, /field\.focus\(\)/)
  for (const field of ['author', 'title', 'issued', 'container-title', 'publisher', 'publisher-place', 'URL', 'DOI']) {
    assert.ok(modal.includes('name="' + field + '"'))
  }
  const ref = { id: 'mma', title: 'Report', edzet: { quoteExcerpt: 'Original text' } }
  const verified = ux.verifiedReference(ref)
  assert.equal(new Date(verified.edzet.verifiedAt).toISOString(), verified.edzet.verifiedAt)
  assert.deepEqual(verified, { ...ref, edzet: { ...ref.edzet, verifiedAt: verified.edzet.verifiedAt } })
  assert.equal(ref.edzet.verifiedAt, undefined)
  assert.match(panel, /updateReference\(id, v, ref.id, verifiedReference\(ref\)\)/)
})

test('stale navigation finds a moved reference or wrapped paragraph and rejects deleted matches', () => {
  const text = '# Header\r\n\r\nResults [@mma].\r\n\r\n> Population rose\r\n> by 42%.'
  assert.equal(ux.locateFinding(text, year), 3)
  assert.equal(ux.locateFinding(text, claim), 5)
  assert.equal(ux.locateFinding(text, orphan), undefined)
  assert.equal(ux.locateFinding(text, { excerpt: 'Results [@mma].', blockRef: 'b2' }), 3)
  assert.equal(ux.locateFinding(text, { excerpt: 'Results [@mma]!' }), undefined)
})
