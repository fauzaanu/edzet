// The plugin security boundary: sessions instead of plugin ids, cleaned CSS,
// user-confirmed forced deletes, the shared id rule and the core capability.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { manifest, startHarness } from './pluginHarness.mjs'

const root = new URL('../', import.meta.url).pathname
let h
before(async () => {
  h = await startHarness('plugin-security')
  h.sources.probe = { 'index.js': 'export function activate(api) { globalThis.__secure = api }' }
  h.backend.handlers['workspaceservice.ListMedia'] = () => [
    { path: 'assets/used.png', documentIds: ['a', 'b'] }, { path: 'assets/free.png', documentIds: [] }]
  h.backend.handlers['workspaceservice.DeleteMedia'] = () => undefined
})
after(() => h?.server.close())

const hostCall = name => h.backend.hostCalls.filter(([method]) => method === 'pluginhostservice.' + name)
const deletes = () => h.backend.calls.filter(([method]) => method === 'workspaceservice.DeleteMedia')

test('the frontend id rule is the Go one, up to 64 characters', async () => {
  const { idPattern } = await h.load('/src/lib/plugins/runtime.svelte.ts')
  const go = /idPattern\s*=\s*regexp\.MustCompile\(`([^`]+)`\)/.exec(readFileSync(root + '../internal/plugins/manifest.go', 'utf8'))[1]
  assert.equal(idPattern.source, go)
  assert.ok(idPattern.test('a' + 'b'.repeat(63)))
  assert.ok(!idPattern.test('a' + 'b'.repeat(64)))
  assert.ok(!idPattern.test('-lead'))
})

test('a plugin calls Go with its session token, never its id', async () => {
  await h.use(manifest('probe'))
  const [token] = [...h.backend.sessions].find(([, id]) => id === 'probe')
  await globalThis.__secure.storage.patch({ seen: true })
  const [, sent] = hostCall('PatchSettings').at(-1)
  assert.equal(sent, token)
  assert.notEqual(sent, 'probe')
  assert.deepEqual(h.backend.global.probe, { seen: true })
})

test('a reload ends the old session and issues a new one', async () => {
  await h.use(manifest('probe'))
  const [before] = [...h.backend.sessions].find(([, id]) => id === 'probe')
  await h.use(manifest('probe', { revision: 2 }))
  const tokens = [...h.backend.sessions].filter(([, id]) => id === 'probe').map(([token]) => token)
  assert.equal(tokens.length, 1)
  assert.notEqual(tokens[0], before)
  await h.use()
  assert.equal(h.backend.sessions.size, 0)
})

test('injectCSS cleans the stylesheet and logs what it removed', async () => {
  await h.use(manifest('probe', { revision: 3 }))
  const api = globalThis.__secure
  api.ui.injectCSS('@import url("https://example.com/x.css"); .a { color: red; background: url(javascript:alert(1)) }')
  const style = h.head.children.at(-1)
  assert.equal(style.dataset.pluginId, 'probe')
  assert.ok(!/@import|javascript:/i.test(style.textContent), style.textContent)
  assert.ok(h.plugins.logs.probe.some(entry => entry.source === 'styles' && entry.level === 'warn'))
  const count = h.plugins.logs.probe.length
  api.ui.injectCSS('.b { color: blue }')
  assert.equal(h.head.children.at(-1).textContent, '.b { color: blue }')
  assert.equal(h.plugins.logs.probe.length, count)
  assert.throws(() => api.ui.injectCSS(null), TypeError)
})

test('a forced delete of media in use waits for the user', async () => {
  await h.use(manifest('probe', { revision: 4 }))
  const api = globalThis.__secure

  // Without force, and for unused media, the plugin's own call goes out and never forces.
  await api.workspace.deleteMedia('assets/used.png')
  await api.workspace.deleteMedia('assets/free.png', { force: true })
  assert.deepEqual(deletes().map(call => call.slice(1)), [['assets/used.png', false], ['assets/free.png', false]])
  assert.equal(h.plugins.activeConfirm, null)

  const declined = api.workspace.deleteMedia('assets/used.png', { force: true })
  await h.flush()
  assert.equal(h.plugins.activeConfirm.pluginId, 'probe')
  assert.match(h.plugins.activeConfirm.message, /assets\/used\.png, which 2 documents use/)
  h.plugins.activeConfirm.resolve(false)
  await assert.rejects(declined, /still used and was kept/)
  assert.equal(deletes().length, 2)

  const accepted = api.workspace.deleteMedia('assets/used.png', { force: true })
  await h.flush()
  h.plugins.activeConfirm.resolve(true)
  await accepted
  assert.deepEqual(deletes().at(-1), ['workspaceservice.DeleteMedia', 'assets/used.png', true])
  // The forced delete is Edzet's own call, not one the plugin's session made.
  assert.ok(hostCall('DeleteMedia').every(([, , , force]) => force === undefined))
})

test('the capability is redeemed once and rides on every runtime call', async () => {
  const token = 'c'.repeat(64)
  const requests = []
  const json = body => new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } })
  const realFetch = globalThis.fetch
  globalThis.fetch = async (url, options) => {
    requests.push({ url, options })
    return url.endsWith('/edzet-internal/core-bootstrap') ? json({ token }) : json({ ok: true })
  }
  try {
    const { coreReady, callGo } = await h.load('/src/lib/core/capability.ts')
    await coreReady
    assert.equal(requests.length, 1)
    assert.equal(requests[0].options.method, 'POST')
    assert.equal(Object.getPrototypeOf(requests[0].options), null)

    // A plugin that replaces fetch afterwards sees nothing.
    let leaked = 0
    globalThis.fetch = async () => { leaked++; return json({}) }
    assert.deepEqual(await callGo('WorkspaceService', 'GetOpenFolder', ['x']), { ok: true })
    assert.equal(leaked, 0)
    const sent = requests[1]
    assert.ok(sent.url.endsWith('/edzet-rpc/call'))
    assert.equal(sent.options.headers['X-Edzet-Core-Cap'], token)
    assert.equal(sent.options.headers['X-Edzet-Window-Name'], 'main')
    assert.equal(Object.getPrototypeOf(sent.options.headers), null)
    assert.deepEqual(JSON.parse(sent.options.body), { service: 'WorkspaceService', method: 'GetOpenFolder', args: ['x'] })

    // Nowhere a plugin could read it.
    assert.ok(!Object.values(globalThis).includes(token))
    assert.equal(globalThis.localStorage.getItem('core'), null)
    assert.ok(!JSON.stringify(Object.keys(globalThis)).includes(token))
  } finally {
    globalThis.fetch = realFetch
  }
})

test('main.ts takes the capability before anything else, and plugins wait for it', () => {
  const main = readFileSync(root + 'src/main.ts', 'utf8')
  assert.match(main.slice(main.indexOf('import ')), /^import \{ coreReady \} from '\.\/lib\/core\/capability'/)
  const app = readFileSync(root + 'src/App.svelte', 'utf8')
  assert.ok(app.indexOf('coreReady') !== -1 && app.indexOf('coreReady') < app.indexOf('plugins.start()'))
  const capability = readFileSync(root + 'src/lib/core/capability.ts', 'utf8')
    .replace(/\/\*[^]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '')
  assert.doesNotMatch(capability, /localStorage|sessionStorage|window\.|document\./)
})
