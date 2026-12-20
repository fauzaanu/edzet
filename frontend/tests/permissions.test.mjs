// Permission enforcement and liveness across every plugin API method.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { manifest, startHarness } from './pluginHarness.mjs'

let h, permissions
before(async () => {
  h = await startHarness('permissions')
  permissions = await h.load('/src/lib/plugins/permissions.ts')
  h.sources.probe = { 'index.js': `
    export function activate(api) { globalThis.__probe = api }
    export async function deactivate() {
      const api = globalThis.__probe
      await api.storage.patch({ saved: true })
      await api.settings.set('note', 'bye')
      try { api.editor.getContent() } catch (cause) { globalThis.__during = cause.message }
    }` }
})
after(() => h?.server.close())

const methods = api => Object.entries(api).filter(([name]) => name !== 'plugin')
  .flatMap(([namespace, group]) => Object.keys(group).map(name => [namespace + '.' + name, group[name]]))

test('the canonical set has eighteen permissions', () => {
  assert.equal(permissions.CANONICAL_PERMISSIONS.length, 18)
  for (const needed of Object.values(permissions.METHOD_PERMISSIONS)) assert.ok(permissions.CANONICAL_PERMISSIONS.includes(needed))
})

test('a plugin with no permissions is refused every gated method, and the refusal is logged', async () => {
  await h.use(manifest('probe', { permissions: [] }))
  const api = globalThis.__probe
  const all = methods(api)
  for (const [name] of Object.entries(permissions.METHOD_PERMISSIONS)) {
    assert.ok(all.some(([method]) => method === name), name + ' exists on the API')
  }
  for (const [name, call] of all) {
    const needed = permissions.METHOD_PERMISSIONS[name]
    if (needed) await assert.rejects(async () => call('x', 'y'), new RegExp('needs the "' + needed + '" permission'), name)
  }
  assert.throws(() => api.hooks.addAction('ai:runStart', () => {}), /"ai:hooks"/)
  assert.throws(() => api.hooks.addFilter('ai:prompt', () => {}), /"ai:hooks"/)
  api.hooks.addAction('document:open', () => {})()
  const logs = h.plugins.logs.probe
  // The log keeps the latest 100 entries, so the earliest refusals have rolled off by now.
  assert.ok(logs.some(entry => entry.source === 'permission' && entry.message.includes('api.search.registerProvider')))
  assert.ok(logs.length <= 100)
  assert.equal(h.plugins.inspect('probe').permissions.length, 0)
})

test('only storage and settings work during deactivate, and nothing works after', async () => {
  await h.use(manifest('probe', { revision: 2 }))
  const api = globalThis.__probe
  await h.use()
  assert.match(globalThis.__during, /not active/)
  assert.deepEqual(h.backend.global.probe, { saved: true, note: 'bye' })
  const calls = h.backend.calls.length
  for (const [name, call] of methods(api)) await assert.rejects(async () => call('x', 'y'), /not active/, name)
  assert.equal(h.backend.calls.length, calls, 'a stale plugin reaches no backend method')
})

test('manifest styles need ui:css', async () => {
  await h.use(manifest('probe', { revision: 3, permissions: [], styles: ['a.css'] }))
  assert.equal(h.head.children.length, 0)
  assert.ok(h.plugins.logs.probe.some(entry => entry.source === 'styles'))
  await h.use()
})
