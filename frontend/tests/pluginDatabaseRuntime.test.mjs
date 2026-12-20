import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { manifest, startHarness } from './pluginHarness.mjs'

let h
const permissions = ['database', 'runtime:go', 'runtime:python', 'runtime:r']
const runMethods = { go: 'runGo', python: 'runPython', r: 'runR' }
const ready = { installed: true, ready: true, builtin: true, libraries: ['math'] }
const missing = { installed: false, ready: false, builtin: false, libraries: [] }
const inventory = { go: ready, python: missing, r: missing }

before(async () => {
  h = await startHarness('database-runtime')
  h.sources.probe = { 'index.js': 'export function activate(api) { globalThis.__dbProbe = api }' }
  Object.assign(h.backend.handlers, {
    'pluginservice.SyncProviders': () => undefined,
    'pluginhostservice.RuntimeStatus': () => inventory,
    'pluginhostservice.RunScript': (id, lang, req) => ({ ok: true, lang, value: req.input, runtimeMs: 1 }),
    'pluginhostservice.DBQuery': () => ({ columns: ['n'], rows: [{ n: 7 }], truncated: true }),
    'pluginhostservice.DBExec': () => ({ rowsAffected: 1, lastInsertRowId: 3 }),
    'pluginhostservice.DBTransaction': () => ({ results: [] }),
    'pluginhostservice.DBMigrate': () => ({ schemaVersion: 1, applied: [1] }),
    'pluginhostservice.DBInfo': () => ({ name: 'main', scope: 'global', sizeBytes: 4096, tables: ['t'], schemaVersion: 1 }),
    'pluginhostservice.DBClose': () => undefined,
  })
})
after(() => h?.server.close())

test('database and script bindings carry the issuing session and preserve JSON and options', async () => {
  await h.use(manifest('probe', { permissions }))
  const { db, runtime } = globalThis.__dbProbe
  const opts = { name: 'notes', scope: 'vault', maxRows: 1, timeoutMs: 1500 }
  const sql = 'SELECT ? AS n'
  const stmt = { sql, params: [7] }
  const migration = { version: 1, name: 'create', sql: ['CREATE TABLE t(n)'] }
  const from = h.backend.hostCalls.length
  assert.deepEqual(await db.query(sql, [7], opts), { columns: ['n'], rows: [{ n: 7 }], truncated: true })
  assert.equal((await db.exec('DELETE FROM t')).rowsAffected, 1)
  assert.deepEqual((await db.transaction([stmt], opts)).results, [])
  assert.deepEqual((await db.migrate([migration], opts)).applied, [1])
  assert.equal((await db.info()).schemaVersion, 1)
  await db.close(opts)
  assert.deepEqual(await runtime.status(), inventory)
  const req = { file: 'tools/example.go', input: { nested: [true, 'x', null] }, args: [0], timeoutMs: 1000 }
  for (const [lang, method] of Object.entries(runMethods)) {
    assert.deepEqual(await runtime[method](req), { ok: true, lang, value: req.input, runtimeMs: 1 })
  }
  const calls = h.backend.hostCalls.slice(from)
  assert.ok(calls.every(([, token]) => h.backend.sessions.get(token) === 'probe'))
  assert.deepEqual(calls.map(([method, , ...args]) => [method.split('.')[1], ...args]), [
    ['DBQuery', stmt, opts], ['DBExec', { sql: 'DELETE FROM t', params: [] }, {}], ['DBTransaction', [stmt], opts],
    ['DBMigrate', [migration], opts], ['DBInfo', {}], ['DBClose', opts], ['RuntimeStatus'],
    ...Object.keys(runMethods).map(lang => ['RunScript', lang, req]),
  ])
  await h.use()
  await assert.rejects(db.info(), /not active/)
  await assert.rejects(runtime.runGo({ code: '1' }), /not active/)
})

test('database and each language have independent grants, any runtime can inspect status', async () => {
  for (const [index, grant] of [...permissions, 'storage'].entries()) {
    await h.use(manifest('probe', { permissions: [grant], revision: index + 2 }))
    const { db, runtime } = globalThis.__dbProbe
    if (grant.startsWith('runtime:')) assert.deepEqual(await runtime.status(), inventory)
    const before = h.backend.hostCalls.length
    if (!grant.startsWith('runtime:')) await assert.rejects(runtime.status(), /runtime permission/)
    if (grant !== 'database') for (const method of Object.values(db)) await assert.rejects(method(), /"database"/)
    for (const [lang, method] of Object.entries(runMethods)) {
      if (grant !== 'runtime:' + lang) await assert.rejects(runtime[method]({ code: '1' }), new RegExp('"runtime:' + lang + '"'))
    }
    assert.equal(h.backend.hostCalls.length, before)
  }
})

test('the rendered trust dialog discloses only requested databases and languages', async () => {
  const { render } = await h.load('svelte/server')
  const { default: Modal } = await h.load('/src/lib/components/PluginTrustModal.svelte')
  const { DATABASE_RUNTIME_TRUST: disclosures } = await h.load('/src/lib/plugins/permissions.ts')
  assert.match(disclosures.database, /isolated SQLite.*core database/)
  assert.match(disclosures['runtime:go'], /Go.*built-in sandboxed interpreter/)
  for (const [id, lang] of [['runtime:python', 'Python'], ['runtime:r', 'R']]) {
    assert.match(disclosures[id], new RegExp(lang + ' scripts.*isolated runtime managed by Edzet'))
  }
  for (const grants of [[], ...permissions.map(p => [p]), permissions]) {
    const { body } = render(Modal, { props: { action: 'enable', permissions: grants, onconfirm() {}, oncancel() {} } })
    for (const p of permissions) assert.equal(body.includes(disclosures[p]), grants.includes(p), p)
    assert.equal(body.includes('operating system permissions'), grants.includes('runtime:r') || grants.includes('runtime:python'))
  }
})
