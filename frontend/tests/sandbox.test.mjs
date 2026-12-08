// The sandbox boundary: the guest runs in a separate VM context with no app
// globals, and everything crossing is structured-cloned, as postMessage does.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import vm from 'node:vm'
import { manifest, startHarness } from './pluginHarness.mjs'

let h, sandbox
before(async () => {
  h = await startHarness('sandbox')
  sandbox = await h.load('/src/lib/plugins/sandbox.ts')
})
after(() => h?.server.close())

function vmTransport(log = []) {
  let toHost = () => {}, toGuest = () => {}, closed = false
  const context = vm.createContext({})
  const guest = vm.runInContext('(' + sandbox.sandboxGuest.toString() + ')', context)
  guest({ post: message => { const copy = structuredClone(message); log.push(copy); queueMicrotask(() => toHost(copy)) },
    onMessage: listener => { toGuest = listener } },
    async source => vm.runInContext('(() => {' + source.replace(/export (async )?function (\w+)/g, 'exports.$2 = $1function $2')
      .replace(/^/, 'const exports = {};') + ';return exports })()', context))
  return { context, log, closed: () => closed,
    post: message => { const copy = structuredClone(message); queueMicrotask(() => { if (!closed) toGuest(copy) }) },
    onMessage: listener => { toHost = listener },
    terminate: () => { closed = true } }
}

const source = `
  export async function activate(api) {
    globalThis.seen = [typeof window, typeof document, typeof __edzetCall, typeof go, typeof process, typeof require]
    globalThis.api = api
    await api.ai.registerTool({ name: 'echo', description: 'Echo', execute: args => ({ said: args.text, seen: globalThis.seen }) })
    await api.commands.registerSlashCommand({ id: 'boxed', name: 'Boxed', run: context => context.insert('from the box') })
    await api.storage.patch({ ran: true })
    try { await api.editor.getContent() } catch (cause) { await api.storage.patch({ denied: cause.message }) }
    try { await api.hooks.addFilter('markdown:afterRender', html => html) } catch (cause) { await api.storage.patch({ sync: cause.message }) }
  }
  export async function deactivate() { await globalThis.api.storage.patch({ stopped: true }) }
`

test('a sandboxed plugin reaches only permitted calls and no host globals', async () => {
  const transports = []
  h.plugins.createSandboxTransport = () => { const t = vmTransport(); transports.push(t); return t }
  h.backend.files.boxed = { 'index.js': source }
  await h.use(manifest('boxed', { isolation: 'sandbox', permissions: ['ai:tools', 'ui:chrome', 'storage'] }))
  assert.deepEqual(h.plugins.status.boxed, { state: 'active', error: '' })
  const result = await h.plugins.testTool('boxed', 'echo', { text: 'hi' })
  assert.equal(result.ok, true, result.error)
  assert.deepEqual(JSON.parse(result.output), { said: 'hi', seen: Array(6).fill('undefined') })
  assert.match(h.backend.global.boxed.denied, /"editor:read"/)
  assert.match(h.backend.global.boxed.sync, /not available to sandboxed/)

  // The command context reaches back through a host callback.
  h.backend.documents.set('d', { id: 'd', version: 1, projectId: 'p', folderId: null, kind: 'note', title: 'T', body: 'x',
    styleId: null, createdAt: '', updatedAt: '', position: 0 })
  await h.editor.open('d')
  h.plugins.runSlashCommand(h.plugins.slashCommands[0])
  await h.flush(30)
  assert.equal(h.editor.draft.document.body, 'x\n\nfrom the box')
  h.backend.handlers['writingservice.UpdateDocument'] = (document, version) => ({ ...document, version: version + 1 })
  await h.editor.open(null)

  await h.use()
  assert.equal(h.backend.global.boxed.stopped, true)
  assert.equal(transports[0].closed(), true)
  assert.deepEqual(h.plugins.aiTools, [])
})

test('forged messages cannot call outside the allow list, and a silent guest times out', async () => {
  const sent = []
  let receive
  const api = { plugin: { id: 'x', name: 'x', version: '1', permissions: [] }, ui: { openModal: () => assert.fail('reached') } }
  const host = new sandbox.SandboxPluginHost({ api, source: '', timeoutMs: 20,
    transport: { post: m => sent.push(m), onMessage: l => { receive = l }, terminate() {} } })
  for (const [id, method] of ['ui.openModal', 'plugin.id', 'constructor.constructor', '__proto__.x', 'editor.getContent'].entries()) {
    receive({ type: 'call', id, method, args: [] })
  }
  receive({ type: 'callHost', id: 9, fn: 1, args: [] })
  await h.flush()
  assert.equal(sent.length, 6)
  assert.ok(sent.every(message => message.ok === false))
  assert.match(sent.find(message => message.id === 4).error, /"editor:read"/)
  const keepAlive = setInterval(() => {}, 5)
  await assert.rejects(host.activate(), /did not activate in time/)
  clearInterval(keepAlive)
  host.terminate()
})

test('the iframe has scripts only, an opaque origin and no network', () => {
  const html = sandbox.sandboxDocument()
  assert.match(html, /connect-src 'none'/)
  assert.doesNotMatch(html, /__vi_|allow-same-origin/)
  new vm.Script(html.slice(html.indexOf('<script>') + 8, html.lastIndexOf('</script>')))
  const attributes = {}
  const frame = { setAttribute: (k, v) => { attributes[k] = v }, addEventListener() {}, remove() {} }
  const transport = sandbox.iframeTransport({ createElement: () => frame, body: { append() {} } })
  assert.equal(attributes.sandbox, 'allow-scripts')
  transport.terminate()
})
