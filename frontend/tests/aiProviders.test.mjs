// Headless checks for plugin AI providers (#97 Wave 1B): the "ai:provider"
// permission gate, api.ai.registerProvider through the real runtime, the
// provider call bridge (ordered streaming, flush before a tool call, cancel,
// teardown), the dynamic provider list in the picker, dhivehiFit on plugin
// models and the ProviderIcon fallback chain. Nothing opens a window.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { ALL, manifest, startHarness } from './pluginHarness.mjs'

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms))
// Waits for a state instead of a fixed time, so a slow CI runner only takes
// longer and never fails. Fixed sleeps stay for checks that nothing happens.
// The run's last delta is sent in the same turn it starts waiting on its
// abort signal, so once Go has it the run can be cancelled.
const hanging = callId => streams.some(item => item[0] === callId && item[1] === 'text' && item[2].startsWith(' '))
const until = async (condition, what) => {
  const end = Date.now() + 15_000
  while (!condition()) {
    if (Date.now() > end) assert.fail(what + ' never happened')
    await sleep(2)
  }
}
const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

let h
let disconnect
let bridge
let providers
let picker
let icons
const syncs = []
const streams = []
const toolCalls = []
const resolved = []

before(async () => {
  h = await startHarness('ai-providers')
  Object.assign(h.backend.handlers, {
    'pluginservice.SyncProviders': list => void syncs.push(structuredClone(list ?? [])),
    'pluginservice.ProviderStream': (callId, kind, text) => void streams.push([callId, kind, text]),
    'pluginservice.ProviderCallTool': (callId, name, argsJSON) => {
      toolCalls.push([callId, name, JSON.parse(argsJSON), streams.filter(item => item[0] === callId).length])
      return { ok: true, text: 'tool says hi' }
    },
    'pluginservice.ResolveProviderCall': (callId, result, failure) => void resolved.push([callId, result, failure]),
    'aiservice.ListHarnesses': () => [],
  })
  disconnect = h.plugins.start()
  await h.flush()
  bridge = await h.load('/src/lib/plugins/providerBridge.ts')
  providers = await h.load('/src/lib/ai/providers.ts')
  picker = await h.load('/src/lib/ai/modelPicker.ts')
  icons = await h.load('/src/lib/ai/providerIcon.ts')
})
after(() => { disconnect?.(); return h?.server.close() })

const emit = (name, data) => h.backend.listeners.get(name)?.({ data })

// ---- Permission ----

test('registerProvider needs the "ai:provider" permission and the trust dialog names it', async () => {
  const permissions = await h.load('/src/lib/plugins/permissions.ts')
  assert.ok(permissions.CANONICAL_PERMISSIONS.includes('ai:provider'))
  assert.equal(permissions.METHOD_PERMISSIONS['ai.registerProvider'], 'ai:provider')
  // ai:provider never implies network: each is its own grant.
  assert.equal(permissions.METHOD_PERMISSIONS['net.request'], 'network')
  assert.match(permissions.AI_PROVIDER_TRUST, /Acts as an AI provider\. Receives your chat and inline prompts/)
  const modal = read('../src/lib/components/PluginTrustModal.svelte')
  assert.match(modal, /permissions\.includes\('ai:provider'\) \? \[AI_PROVIDER_TRUST\] : \[\]/)

  h.sources.noperm = { 'index.js': `export function activate(api) {
    try { api.ai.registerProvider({}) } catch (error) { globalThis.__noperm = error.message } }` }
  await h.use(manifest('noperm', { permissions: ALL }))
  assert.match(globalThis.__noperm, /needs the "ai:provider" permission to use api\.ai\.registerProvider/)
  await h.use()
})

// ---- Registration and sync ----

const providerSource = `export function activate(api) {
  globalThis.__api = api
  api.ai.registerProvider({
    id: 'echo', name: 'Echo AI', description: 'Says it back', icon: 'Bot', defaultModel: 'echo/one',
    iconSvg: '<svg viewBox="0 0 24 24"><script>alert(1)</script><path fill="#f00" d="M0 0h24v24H0z" style="x"/></svg>',
    monochrome: true, settingsTab: 'echo-settings',
    async status() { return { configured: true, message: 'Key saved' } },
    async listModels() { return [{ id: 'google/gemini-2.5-pro', label: 'Gemini 2.5 Pro', efforts: ['low', 'high', 'bogus'] }, { id: 'bad id!' }] },
    async quota() { return { plan: 'API', windows: [{ label: 'Credit', percentLeft: 140 }] } },
    async run(request, ctx) {
      globalThis.__request = request
      globalThis.__ctx = ctx
      ctx.emitThinking('thinking ')
      ctx.emitText('Hel')
      ctx.emitText('lo')
      const tool = await ctx.callTool('edzet_get_document', { id: 'd1' })
      ctx.emitText(' ' + tool.text)
      if (request.prompt === 'hang') await new Promise((resolve, reject) => ctx.signal.addEventListener('abort', () => reject(ctx.signal.reason)))
    },
  })
}`

test('a registered provider syncs the full list to Go and leaves it on teardown', async () => {
  h.sources.echo = { 'index.js': providerSource }
  syncs.length = 0
  await h.use(manifest('echo', { permissions: ['ai:provider'] }))
  await until(() => syncs.at(-1)?.length === 1, 'the provider sync')
  const last = syncs.at(-1)
  assert.equal(last.length, 1)
  assert.equal(last[0].pluginId, 'echo')
  assert.equal(last[0].id, 'echo')
  assert.equal(last[0].harnessId, '', 'Go sets the harness id')
  assert.equal(last[0].defaultModel, 'echo/one')
  assert.equal(last[0].quota, true)
  assert.equal(last[0].image, false)
  assert.doesNotMatch(last[0].iconSvg, /script|style=/)
  assert.match(last[0].iconSvg, /fill="currentColor"/)

  // A second registration of the same id, and a fifth provider, are refused.
  const api = globalThis.__api
  const base = { name: 'X', defaultModel: 'm', status: async () => ({}), listModels: async () => [], run: async () => {} }
  assert.throws(() => api.ai.registerProvider({ ...base, id: 'echo' }), /already registered/)
  const disposers = ['b', 'c', 'd'].map(id => api.ai.registerProvider({ ...base, id }))
  assert.throws(() => api.ai.registerProvider({ ...base, id: 'e' }), /at most 4 AI providers/)
  assert.throws(() => api.ai.registerProvider({ ...base, id: 'Bad' }), /lowercase letter/)
  for (const dispose of disposers) dispose()
  await until(() => syncs.at(-1)?.length === 1, 'the sync after the disposals')
  assert.deepEqual(syncs.at(-1).map(item => item.id), ['echo'], 'never a partial list: the full list after each change')
})

test('provider calls answer status, models and quota with bounded JSON', async () => {
  resolved.length = 0
  await emit('plugins:provider_call', { callId: 's1', pluginId: 'echo', providerId: 'echo', op: 'status' })
  await emit('plugins:provider_call', { callId: 'm1', pluginId: 'echo', providerId: 'echo', op: 'models' })
  await emit('plugins:provider_call', { callId: 'q1', pluginId: 'echo', providerId: 'echo', op: 'quota' })
  await emit('plugins:provider_call', { callId: 'x1', pluginId: 'echo', providerId: 'nope', op: 'status' })
  await h.flush()
  const answer = id => resolved.find(item => item[0] === id)
  assert.deepEqual(JSON.parse(answer('s1')[1]), { configured: true, message: 'Key saved' })
  assert.deepEqual(JSON.parse(answer('m1')[1]), [{ id: 'google/gemini-2.5-pro', label: 'Gemini 2.5 Pro', efforts: ['low', 'high'] }])
  assert.deepEqual(JSON.parse(answer('q1')[1]), { plan: 'API', windows: [{ label: 'Credit', percentLeft: 100 }] })
  assert.equal(answer('x1')[1], '')
  assert.match(answer('x1')[2], /not registered/)
})

test('provider quota keeps finite credit balances alongside limits and validates permission status', async () => {
  let result
  const dispose = globalThis.__api.ai.registerProvider({
    id: 'credits', name: 'Credits', defaultModel: 'm', status: async () => ({ configured: true }),
    listModels: async () => [], run: async () => {}, quota: async () => result,
  })
  try {
    const query = async value => {
      result = value
      resolved.length = 0
      await h.plugins.runProviderCall({ callId: 'credits', pluginId: 'echo', providerId: 'credits', op: 'quota' })
      return JSON.parse(resolved[0][1])
    }
    const windows = [{ label: 'Daily', percentLeft: 25 }]
    assert.deepEqual(await query({ balance: { amount: 0, currency: 'usd', extra: 'ignored' }, windows }),
      { balance: { amount: 0, currency: 'USD' }, windows })
    assert.deepEqual(await query({ balance: { amount: -1.2, currency: 'EUR' }, permissionsUnavailable: true }),
      { balance: { amount: -1.2, currency: 'EUR' } })
    assert.deepEqual(await query({ balance: { amount: 12.5, unit: ' GPU  hours ' } }),
      { balance: { amount: 12.5, unit: 'GPU hours' } })
    assert.deepEqual(await query({ balance: { amount: 2, unit: ' ' } }), {})
    assert.deepEqual(await query({ permissionsUnavailable: true }), { permissionsUnavailable: true })
    for (const amount of [NaN, Infinity, null, '3', undefined]) {
      assert.deepEqual(await query({ balance: { amount, currency: 'USD' }, permissionsUnavailable: 'yes' }), {})
    }
    assert.deepEqual(await query({ balance: { amount: 2, currency: 'US$' } }), {})
  } finally {
    dispose()
  }
})

test('a run streams in order, flushes before a tool call and resolves with an empty result', async () => {
  streams.length = 0
  toolCalls.length = 0
  resolved.length = 0
  await h.plugins['runProviderCall']({ callId: 'r1', pluginId: 'echo', providerId: 'echo', op: 'run',
    request: { runId: 'run-1', mode: 'chat', model: 'echo/one', system: 'sys', prompt: 'hi', history: [], attachments: [], tools: [], readOnly: false } })
  const mine = streams.filter(item => item[0] === 'r1').map(([, kind, text]) => [kind, text])
  assert.deepEqual(mine, [['thinking', 'thinking '], ['text', 'Hello'], ['text', ' tool says hi']])
  // Both deltas before the call reached Go before ProviderCallTool did.
  assert.deepEqual(toolCalls, [['r1', 'edzet_get_document', { id: 'd1' }, 2]])
  assert.deepEqual(resolved, [['r1', '', '']])
  assert.ok(Object.isFrozen(globalThis.__request), 'the plugin gets a frozen copy of the request')
  // After the run settled its context is closed.
  globalThis.__ctx.emitText('late')
  await sleep(30)
  assert.equal(streams.filter(item => item[2] === 'late').length, 0)
  await assert.rejects(globalThis.__ctx.callTool('edzet_get_document', {}), /ended/)
})

test('a cancel aborts the run signal and Go is not answered', async () => {
  streams.length = 0
  resolved.length = 0
  const done = h.plugins['runProviderCall']({ callId: 'r2', pluginId: 'echo', providerId: 'echo', op: 'run',
    request: { prompt: 'hang' } })
  await until(() => h.plugins.providerCallCount('echo') === 1 && hanging('r2'), 'the hanging run')
  assert.equal(h.plugins.providerCallCount('echo'), 1)
  const ctx = globalThis.__ctx
  emit('plugins:provider_cancel', { callId: 'r2' })
  await done
  assert.equal(ctx.signal.aborted, true)
  assert.equal(h.plugins.providerCallCount('echo'), 0)
  assert.deepEqual(resolved, [], 'a cancelled call is not resolved')
})

test('disabling the plugin aborts its runs and removes its providers', async () => {
  resolved.length = 0
  const done = h.plugins['runProviderCall']({ callId: 'r3', pluginId: 'echo', providerId: 'echo', op: 'run',
    request: { prompt: 'hang' } })
  await until(() => h.plugins.providerCallCount('echo') === 1 && hanging('r3'), 'the hanging run')
  const ctx = globalThis.__ctx
  syncs.length = 0
  await h.use(manifest('echo', { permissions: ['ai:provider'], enabled: false }))
  await done
  await until(() => resolved.length > 0 && syncs.at(-1)?.length === 0, 'the answer and the empty sync')
  assert.equal(ctx.signal.aborted, true)
  assert.equal(resolved[0][0], 'r3')
  assert.match(resolved[0][2], /turned off|unloaded|not active|stopped/)
  assert.deepEqual(syncs.at(-1), [], 'the full, now empty, list')
})

// ---- The bridge on its own ----

test('the bridge ignores late stream refusals and keeps order across kinds', async () => {
  const sent = []
  let frame
  const calls = new bridge.ProviderCalls({
    stream: async (id, kind, text) => { sent.push([kind, text]); if (kind === 'heartbeat') throw new Error('not found') },
    callTool: async () => ({ ok: true, text: '' }),
    resolve: async (...args) => void sent.push(['resolve', ...args]),
  }, fn => { frame = fn })
  const provider = bridge.registeredProvider('p', { id: 'q', name: 'Q', defaultModel: 'm', status: async () => ({}), listModels: async () => [],
    run: async (_request, ctx) => { ctx.emitText('a'); ctx.heartbeat(); ctx.heartbeat(); ctx.emitThinking('t'); ctx.emitText('b'); frame() } })
  await calls.handle({ callId: 'c', pluginId: 'p', providerId: 'q', op: 'run', request: {} }, provider)
  assert.deepEqual(sent, [['text', 'a'], ['heartbeat', ''], ['thinking', 't'], ['text', 'b'], ['resolve', 'c', '', '']])
})

test('a thrown run error fails the call with a bounded message', async () => {
  const sent = []
  const calls = new bridge.ProviderCalls({ stream: async () => {}, callTool: async () => ({ ok: true, text: '' }),
    resolve: async (...args) => void sent.push(args) }, fn => fn())
  const provider = bridge.registeredProvider('p', { id: 'q', name: 'Q', defaultModel: 'm', status: async () => ({}), listModels: async () => [],
    run: async () => { throw new Error('upstream\n  said   no'.padEnd(5000, 'x')) } })
  await calls.handle({ callId: 'c', pluginId: 'p', providerId: 'q', op: 'run' }, provider)
  assert.equal(sent[0][1], '')
  assert.ok(sent[0][2].startsWith('upstream said no'))
  assert.ok(sent[0][2].length <= 2000)
})

// ---- The provider list, picker and icons ----

test('the provider list follows ListHarnesses: CLIs first, then Go order, plugin fields kept', () => {
  providers.setProviderList([
    { id: 'codex', label: 'Codex', available: true },
    { id: 'p.acme.fast', label: 'Acme', name: 'Acme', available: true, source: 'plugin', pluginId: 'acme',
      settingsTab: 'acme-settings', iconSvg: '<svg></svg>', monochrome: true, history: true, image: true, status: 'Key saved' },
  ])
  assert.deepEqual(providers.providerList.map(item => item.id), ['antigravity', 'codex', 'claude', 'grok', 'p.acme.fast'])
  const acme = providers.providerById('p.acme.fast')
  assert.equal(acme.source, 'plugin')
  assert.equal(acme.pluginId, 'acme')
  assert.equal(acme.settingsTab, 'acme-settings')
  assert.equal(acme.history, true)
  assert.equal(acme.status, 'Key saved')
  assert.deepEqual([...providers.imageProviders].map(item => item.id), ['codex', 'antigravity', 'p.acme.fast'])
  assert.equal(providers.providerById('codex').history, undefined)
})

test('pickerSections and writerPicks work with a synthetic plugin provider', () => {
  providers.setProviderList([
    { id: 'claude', label: 'Claude Code', available: true },
    { id: 'p.acme.fast', label: 'Acme', name: 'Acme', available: true, source: 'plugin', pluginId: 'acme' },
  ])
  const acme = picker.groupProviderModels('p.acme.fast', [
    { id: '', label: 'Default' },
    { id: 'google/gemini-2.5-pro', label: 'Gemini 2.5 Pro' },
    { id: 'google/gemini-4-hydrogen', label: 'Gemini Hydrogen', efforts: ['low', 'high'] },
    { id: 'acme/auto', label: 'Acme Auto' },
  ])
  const byHarness = { 'p.acme.fast': acme, claude: picker.groupProviderModels('claude', [{ id: 'haiku', label: 'Haiku' }]) }
  const available = new Set(['claude', 'p.acme.fast'])
  const picks = picker.writerPicks(byHarness, { availableHarnesses: available })
  const best = picks.find(pick => pick.id === 'best')
  assert.equal(best.entry.harness, 'p.acme.fast')
  assert.equal(best.level, 'low')
  assert.equal(picks.find(pick => pick.id === 'cheapest').entry.harness, 'claude')
  // Nothing ready: the picks name the CLI and every API provider in list order.
  const none = picker.writerPicks({}, { availableHarnesses: new Set() })
  assert.deepEqual(none.find(pick => pick.id === 'best').needs, ['antigravity', 'p.acme.fast'])
  assert.deepEqual(none.find(pick => pick.id === 'cheapest').needs, ['claude', 'p.acme.fast'])

  const sections = picker.pickerSections(byHarness, { query: '', favorites: new Set(), availableHarnesses: available, picks })
  assert.deepEqual(sections.map(section => section.id), ['picks', 'claude', 'p.acme.fast', 'antigravity', 'codex', 'grok'])
  const filtered = picker.pickerSections(byHarness, { query: 'acme', filter: 'p.acme.fast', favorites: new Set(), availableHarnesses: available, picks })
  assert.equal(filtered.length, 1)
  assert.equal(filtered[0].id, 'p.acme.fast')
  // A provider's own name leads none of its short labels.
  assert.equal(picker.shortModelName('Acme Auto', 'acme/auto'), 'Auto')
  assert.equal(picker.shortModelName('Acme', 'acme'), 'Acme')
})

test('dhivehiFit reads the model name on any provider, including a plugin model', () => {
  const fit = id => picker.dhivehiFit({ harness: 'p.acme.fast', baseId: id, label: id, isDefault: false })
  assert.deepEqual(fit('google/gemini-2.5-pro'), { great: true, rank: '' })
  assert.deepEqual(fit('anthropic/claude-haiku-5-5'), { great: true, rank: 'cheapest' })
  assert.deepEqual(fit('google/gemini-4-hydrogen'), { great: true, rank: 'best' })
  assert.deepEqual(fit('acme/llama'), { great: false, rank: '' })
})

test('ProviderIcon falls back from brand to iconSvg to Lucide icon to Bot', () => {
  assert.deepEqual(icons.providerMark('codex'), { kind: 'brand', brand: 'codex' })
  assert.deepEqual(icons.providerMark('grok'), { kind: 'brand', brand: 'grok' })
  // A plugin cannot borrow a built-in brand by id.
  assert.equal(icons.providerMark('codex', { source: 'plugin' }).kind, 'bot')
  assert.equal(icons.providerMark('grok', { source: 'plugin' }).kind, 'bot')
  const svg = icons.providerMark('p.a.b', { source: 'plugin', monochrome: true,
    iconSvg: '<svg viewBox="0 0 1 1"><use href="#x"/><path fill="#123" stroke="none" d="M0 0" style="fill:url(http://x)"/></svg>' })
  assert.equal(svg.kind, 'svg')
  assert.doesNotMatch(svg.svg, /<use|href|style|url\(/)
  assert.match(svg.svg, /fill="currentColor"/)
  assert.match(svg.svg, /stroke="none"/)
  assert.deepEqual(icons.providerMark('p.a.b', { source: 'plugin', iconSvg: 'not svg', icon: 'Sparkles' }), { kind: 'lucide', name: 'Sparkles' })
  assert.deepEqual(icons.providerMark('p.a.b', { source: 'plugin', icon: 'NoSuchIcon' }), { kind: 'bot' })
  const component = read('../src/lib/components/ProviderIcon.svelte')
  assert.match(component, /resolvePluginIcon\(mark\.name, 'Bot'\)/)
  assert.match(component, /\{@html mark\.svg\}/)
})

test('the picker, chat, quota and Setup name no provider; Setup deep-links a plugin provider', () => {
  const pickerSource = read('../src/lib/components/ModelPicker.svelte')
  assert.doesNotMatch(pickerSource, /'openrouter'/)
  assert.match(pickerSource, /return providerById\(id\)\?\.status \|\| 'Set up'/)
  assert.doesNotMatch(read('../src/lib/ai/modelPicker.ts'), /openrouter/i)
  assert.doesNotMatch(read('../src/lib/ai/quota.ts'), /openrouter/i)
  assert.doesNotMatch(read('../src/lib/components/SidebarUsage.svelte'), /openrouter/i)
  assert.match(read('../src/lib/stores/chatThreads.svelte.ts'), /history: providerById\(harness\)\?\.history \? history\(this\.messages\[threadId\]\?\.items \?\? \[\]\) : \[\]/)
  const setup = read('../src/lib/modals/Setup.svelte')
  assert.match(setup, /Plugin providers/)
  assert.match(setup, /plugins\.openPluginSettings\(provider\.pluginId!, provider\.settingsTab\)/)
  h.plugins.openPluginSettings('acme', 'acme-settings')
  assert.equal(h.plugins.settingsRequest.pluginId, 'acme')
  assert.equal(h.plugins.settingsRequest.tab, 'acme-settings')
  h.plugins.settingsRequest = null
})

test('tool screenshots reach the requesting provider as images without streaming their data', async () => {
  const sent = []
  const image = 'data:image/png;base64,iVBORw0KGgo='
  const calls = new bridge.ProviderCalls({
    stream: async (...args) => void sent.push(args),
    callTool: async () => ({ ok: true, text: 'Captured', images: [image] }),
    resolve: async (...args) => void sent.push(args),
  }, fn => fn())
  let answer
  const provider = bridge.registeredProvider('p', {
    id: 'q', name: 'Q', defaultModel: 'm', status: async () => ({}), listModels: async () => [],
    run: async (_request, ctx) => { answer = await ctx.callTool('edzet_screenshot_ui', {}) },
  })
  await calls.handle({ callId: 'shot', pluginId: 'p', providerId: 'q', op: 'run', request: {} }, provider)
  assert.deepEqual(answer, { ok: true, text: 'Captured', images: [image] })
  assert.deepEqual(sent, [['shot', '', '']])
})
