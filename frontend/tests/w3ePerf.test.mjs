// Headless regression tests for Wave 3E optimizations:
// PLG-04 per-hook revisions, PLG-05 parallel boot & declarative packs,
// PLG-06 linear HTML sanitizer (no ReDoS), PLG-07 background rAF fallback &
// zero-copy request freezing, PLG-12 O(N) net framing & SSE parsing,
// AI-01 throttled single-flight GetRun, AI-03 polyphase resampler & retainPcm,
// AI-04 streaming Markdown splitting & LRU cache protection, AI-07 chatThreads
// coalescing & entry identity preservation, AI-08 lazy MCPActivity parsing,
// F9 GPU-composited AIIndicator animation.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { manifest, startHarness } from './pluginHarness.mjs'
import { sanitizeHeadHTML, sanitizePluginHTML } from '../src/lib/plugins/sanitize.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

let h
let disconnect
let hookState
let hooks
let providerBridge
let apiPlugins
let audioCapture
let streamingMarkdown
let markdownMod
let assistant
let chatThreads
let MCPActivityComponent
let renderSvelte

before(async () => {
  h = await startHarness('w3e-perf')
  Object.assign(h.backend.handlers, {
    'pluginservice.SyncProviders': () => undefined,
  })
  disconnect = h.plugins.start()
  await h.flush()
  const core = await h.load('/src/lib/plugins/core.svelte.ts')
  hookState = core.hookState
  hooks = core.hooks
  providerBridge = await h.load('/src/lib/plugins/providerBridge.ts')
  apiPlugins = await h.load('/src/lib/api/plugins.ts')
  audioCapture = await h.load('/src/lib/voice/audioCapture.ts')
  streamingMarkdown = await h.load('/src/lib/ai/streamingMarkdown.ts')
  markdownMod = await h.load('/src/lib/markdown.ts')
  assistant = (await h.load('/src/lib/stores/assistant.svelte.ts')).assistant
  chatThreads = (await h.load('/src/lib/stores/chatThreads.svelte.ts')).chatThreads
  MCPActivityComponent = (await h.load('/src/lib/ai/MCPActivity.svelte')).default
  renderSvelte = (await h.load('svelte/server')).render
})

after(() => {
  disconnect?.()
  return h?.server.close()
})

test('PLG-04: per-hook revision counters isolate Markdown and HTMLDesign from unrelated hooks', () => {
  const mdBefore = hookState.markdownRevision
  const htmlBefore = hookState.htmlRevision
  const revBefore = hookState.revision

  const stopVoice = hooks.addAction('voice:stop', () => {}, 10, 'test-p')
  const stopDoc = hooks.addAction('document:change', () => {}, 10, 'test-p')
  assert.equal(hookState.revision, revBefore + 2)
  assert.equal(hookState.markdownRevision, mdBefore, 'unrelated hooks never bump markdownRevision')
  assert.equal(hookState.htmlRevision, htmlBefore, 'unrelated hooks never bump htmlRevision')
  assert.ok(hookState.revisionFor('voice:stop') > 0)

  const stopHtml = hooks.addFilter('html:css', css => css, 10, 'test-p')
  assert.equal(hookState.markdownRevision, mdBefore, 'html:css does not bump markdownRevision')
  assert.equal(hookState.htmlRevision, htmlBefore + 1, 'html:css bumps htmlRevision')

  const stopMd = hooks.addFilter('markdown:afterRender', html => html, 10, 'test-p')
  assert.equal(hookState.markdownRevision, mdBefore + 1, 'markdown:afterRender bumps markdownRevision')
  assert.equal(hookState.htmlRevision, htmlBefore + 2, 'markdown:afterRender bumps htmlRevision')

  stopVoice()
  stopDoc()
  assert.equal(hookState.markdownRevision, mdBefore + 1)
  assert.equal(hookState.htmlRevision, htmlBefore + 2)

  stopHtml()
  stopMd()
  assert.equal(hookState.markdownRevision, mdBefore + 2)
  assert.equal(hookState.htmlRevision, htmlBefore + 4)
})

test('PLG-05: declarative bundled packs skip JS module import and independent plugins load concurrently', async () => {
  let concurrent = 0
  let maxConcurrent = 0
  globalThis.__w3eOrder = []
  globalThis.__w3eEnter = async id => {
    concurrent++
    maxConcurrent = Math.max(maxConcurrent, concurrent)
    globalThis.__w3eOrder.push('start:' + id)
    await new Promise(resolve => setTimeout(resolve, 15))
    concurrent--
    globalThis.__w3eOrder.push('end:' + id)
  }

  globalThis.__packEvaluated = false
  h.sources['pack-only'] = { 'index.js': 'globalThis.__packEvaluated = true; export function activate() {}' }
  h.sources.p1 = { 'index.js': 'export async function activate() { await globalThis.__w3eEnter("p1") }' }
  h.sources.p2 = { 'index.js': 'export async function activate() { await globalThis.__w3eEnter("p2") }' }
  h.sources.p3 = { 'index.js': 'export async function activate() { await globalThis.__w3eEnter("p3") }' }
  // p4 depends on p1, so it must start after p1 finishes.
  h.sources.p4 = { 'index.js': 'export async function activate() { await globalThis.__w3eEnter("p4") }' }

  await h.use(
    manifest('pack-only', { source: 'bundled', path: '', permissions: [], styles: [], skills: ['skill-a'] }),
    manifest('p1', { permissions: [] }),
    manifest('p2', { permissions: [] }),
    manifest('p3', { permissions: [] }),
    manifest('p4', { permissions: [], dependencies: ['p1'] }),
  )

  assert.equal(h.plugins.status['pack-only']?.state, 'active')
  assert.equal(globalThis.__packEvaluated, false, 'bundled declarative pack skips JS module evaluation')
  assert.ok(maxConcurrent >= 2, 'independent plugins load in parallel, maxConcurrent=' + maxConcurrent)
  assert.ok(
    globalThis.__w3eOrder.indexOf('end:p1') < globalThis.__w3eOrder.indexOf('start:p4'),
    'dependency order honored: ' + globalThis.__w3eOrder.join(', '),
  )
  await h.use()
})

test('PLG-06: sanitizePluginHTML and sanitizeHeadHTML handle pathological ReDoS inputs in linear time', () => {
  const pathological = '<div' + ' '.repeat(5000) + '"'
  const t0 = performance.now()
  const out = sanitizePluginHTML(pathological)
  const elapsed = performance.now() - t0
  assert.ok(elapsed < 50, 'pathological input completed in ' + elapsed.toFixed(2) + 'ms')
  assert.ok(out.startsWith('&lt;div'))

  const headPathological = '<meta' + ' '.repeat(2000) + '"'
  const t1 = performance.now()
  assert.equal(sanitizeHeadHTML(headPathological), '')
  assert.ok(performance.now() - t1 < 50)

  // Quoted '>' inside attributes still stays part of the tag.
  assert.equal(sanitizePluginHTML('<a href="https://example.test" title="a > b">ok</a>'), '<a href="https://example.test" title="a &gt; b">ok</a>')
})

test('PLG-07: defaultSchedule flushes when hidden or when rAF stalls, and requestValue avoids cloning large strings', async () => {
  const prevRaf = globalThis.requestAnimationFrame
  const prevCancel = globalThis.cancelAnimationFrame
  const prevVis = Object.getOwnPropertyDescriptor(globalThis.document, 'visibilityState')
  try {
    // Simulate occluded WKWebView where rAF never fires.
    globalThis.requestAnimationFrame = () => 123
    globalThis.cancelAnimationFrame = () => {}
    Object.defineProperty(globalThis.document, 'visibilityState', { configurable: true, value: 'visible' })

    const flushed = await new Promise(resolve => {
      const t0 = performance.now()
      providerBridge.defaultSchedule(() => resolve(performance.now() - t0))
    })
    assert.ok(flushed < 180, 'watchdog flushed stalled rAF within ' + flushed.toFixed(1) + 'ms')

    // Simulate large 4 MiB attachment string — must not stall or mutate caller object.
    const big = 'A'.repeat(4 * 1024 * 1024)
    const input = { prompt: 'hi', attachments: [{ mime: 'image/png', data: big }], history: [] }
    let seenReq
    const calls = new providerBridge.ProviderCalls({
      async stream() {},
      async callTool() { return { ok: true, text: '' } },
      async resolve() {},
    })
    const reg = providerBridge.registeredProvider('p', {
      id: 'fast', name: 'Fast', defaultModel: 'm/1',
      status: () => ({ configured: true }),
      listModels: () => [],
      async run(req) { seenReq = req },
    })
    const t0 = performance.now()
    await calls.handle({ callId: 'c-big', pluginId: 'p', providerId: 'fast', op: 'run', request: input }, reg)
    const elapsed = performance.now() - t0
    assert.ok(elapsed < 50, '4 MiB attachment run setup took ' + elapsed.toFixed(2) + 'ms')
    assert.equal(seenReq.attachments[0].data, big)
    assert.equal(Object.isFrozen(seenReq), true)
    assert.equal(Object.isFrozen(seenReq.attachments), true)
    assert.equal(Object.isFrozen(input), false, 'caller object is not frozen')
  } finally {
    globalThis.requestAnimationFrame = prevRaf
    globalThis.cancelAnimationFrame = prevCancel
    if (prevVis) Object.defineProperty(globalThis.document, 'visibilityState', prevVis)
    else delete globalThis.document.visibilityState
  }
})

test('PLG-12: readNetFrames handles fragmented multi-chunk frames and parseServerSentEvents splits CRLF cleanly', async () => {
  const enc = new TextEncoder()
  const payload1 = enc.encode('event: token\r\ndata: hello\r\n\r\n')
  const payload2 = enc.encode('data: world\n\n')
  const endBytes = enc.encode(JSON.stringify({ ok: true }))

  const frame = (kind, bytes) => {
    const out = new Uint8Array(5 + bytes.length)
    out[0] = kind
    out[1] = (bytes.length >>> 24) & 0xff
    out[2] = (bytes.length >>> 16) & 0xff
    out[3] = (bytes.length >>> 8) & 0xff
    out[4] = bytes.length & 0xff
    out.set(bytes, 5)
    return out
  }
  const wire = new Uint8Array(5 + payload1.length + 5 + payload2.length + 5 + endBytes.length)
  let off = 0
  for (const part of [frame(0x64, payload1), frame(0x64, payload2), frame(0x65, endBytes)]) {
    wire.set(part, off)
    off += part.length
  }

  // Feed 3 bytes at a time to stress split headers, split payloads, and split CRLF!
  const stream = new ReadableStream({
    start(controller) {
      for (let i = 0; i < wire.length; i += 3) {
        controller.enqueue(wire.subarray(i, Math.min(wire.length, i + 3)))
      }
      controller.close()
    },
  })

  const { parseServerSentEvents } = await h.load('/src/lib/plugins/runtime.svelte.ts')
  const events = []
  for await (const ev of parseServerSentEvents(apiPlugins.readNetFrames(stream))) {
    events.push(ev)
  }
  assert.deepEqual(events, [
    { event: 'token', data: 'hello', id: '' },
    { event: 'message', data: 'world', id: '' },
  ])
})

test('AI-01: Assistant coalesces and throttles truncated streaming GetRun calls', async () => {
  let getRunCalls = 0
  h.backend.handlers['aiservice.StartChat'] = () => 'run-trunc-1'
  h.backend.handlers['aiservice.GetRun'] = () => {
    getRunCalls++
    return { id: 'run-trunc-1', status: 'running', text: 'x'.repeat(20000), sessionId: 's1', events: [] }
  }
  const stop = assistant.connect()
  try {
    await assistant.startChat({ scope: { projectId: 'p1', documentId: '' }, harness: 'codex', model: '', effort: '', message: 'go', history: [] })
    await h.flush()
    const baseCalls = getRunCalls
    const listener = h.backend.listeners.get('ai:run')
    for (let seq = 1; seq <= 200; seq++) {
      listener({ data: { runId: 'run-trunc-1', sequence: seq, kind: 'response', text: 'x'.repeat(16384), truncated: true } })
    }
    await h.flush()
    const deltaCalls = getRunCalls - baseCalls
    assert.ok(deltaCalls <= 2, '200 truncated deltas triggered only ' + deltaCalls + ' GetRun call(s)')

    // Terminal status still reconciles promptly.
    h.backend.handlers['aiservice.GetRun'] = () => {
      getRunCalls++
      return {
        id: 'run-trunc-1', status: 'done', text: 'final', sessionId: 's1',
        events: [{ runId: 'run-trunc-1', sequence: 201, kind: 'status', status: 'done' }],
      }
    }
    listener({ data: { runId: 'run-trunc-1', sequence: 201, kind: 'status', status: 'done' } })
    await h.flush()
    assert.equal(assistant.runs['run-trunc-1'].settled, true)
    assert.equal(assistant.runs['run-trunc-1'].text, 'final')
  } finally {
    stop()
    assistant.release('run-trunc-1')
  }
})

test('AI-04: splitStreamingMarkdown keeps fences/lists intact and renderStreamingBlock leaves global LRU cache untouched', () => {
  markdownMod.clearMarkdownCache()
  markdownMod.renderMarkdown('# Cached editor block', 'auto', false)
  const before = markdownMod.markdownCacheSize()
  assert.equal(before.entries, 1)

  const reply = [
    '# Heading',
    '',
    'First paragraph with **bold** and ދިވެހި.',
    '',
    '```js',
    'const x = 1',
    '',
    'const y = 2',
    '```',
    '',
    '1. Item one',
    '',
    '2. Item two',
    '',
    'Trailing active paragraph still streaming',
  ].join('\n')

  const split = streamingMarkdown.splitStreamingMarkdown(reply)
  assert.equal(split.settled.length, 4, 'heading, paragraph, fenced block (not split on inner blank line), loose list')
  assert.ok(split.settled[2].includes('const y = 2'), 'code fence kept intact across blank line')
  assert.ok(split.settled[3].includes('2. Item two'), 'loose list kept intact across blank line')
  assert.equal(split.active, 'Trailing active paragraph still streaming')

  // Simulate 50 streaming frames; global LRU cache must not grow or evict.
  for (let i = 1; i <= 50; i++) {
    const partial = reply.slice(0, Math.floor((reply.length * i) / 50))
    const parts = streamingMarkdown.splitStreamingMarkdown(partial)
    for (const block of parts.settled) streamingMarkdown.renderStreamingBlock(block, 'auto', false)
    streamingMarkdown.renderStreamingBlock(parts.active, 'auto', false)
  }
  const afterSize = markdownMod.markdownCacheSize()
  assert.equal(afterSize.entries, before.entries, 'streaming frames never pollute global LRU cache')
  assert.equal(afterSize.characters, before.characters)
})

test('AI-07: chatThreads coalesces finishRun with chat:changed and preserves unchanged ChatEntry identity', async () => {
  let listCalls = 0
  const msg1 = { id: 'm1', seq: 1, role: 'user', text: 'hi', createdAt: '2026-12-18T00:00:00Z' }
  const msg2 = {
    id: 'm2', seq: 2, role: 'assistant', text: 'hello', runId: 'r-sync-1',
    activity: JSON.stringify([{ kind: 'mcp', callId: 'c1', toolName: 'edzet_get_document', arguments: '{"id":"d1"}', status: 'Done' }]),
    createdAt: '2026-12-18T00:00:01Z',
  }
  h.backend.handlers['chatservice.ListMessages'] = () => {
    listCalls++
    return { items: [msg2, msg1], nextCursor: '' }
  }
  h.backend.handlers['chatservice.ListSubagents'] = () => []

  await chatThreads.openThread('t-sync-1')
  assert.equal(listCalls, 1)
  const firstEntry = chatThreads.messages['t-sync-1'].items[0]
  const secondEntry = chatThreads.messages['t-sync-1'].items[1]

  // finishRun sees the stored assistant reply for r-sync-1 already present -> 0 extra ListMessages!
  await chatThreads.finishRun('t-sync-1', 'r-sync-1')
  assert.equal(listCalls, 1, 'finishRun skips redundant ListMessages when stored reply is already loaded')

  // Refreshing with a 3rd message reuses exact object identity of unchanged entries 1 & 2.
  const msg3 = { id: 'm3', seq: 3, role: 'user', text: 'follow up', createdAt: '2026-12-18T00:00:02Z' }
  h.backend.handlers['chatservice.ListMessages'] = () => {
    listCalls++
    return { items: [msg3, msg2, msg1], nextCursor: '' }
  }
  await Promise.all([chatThreads.refreshLatest('t-sync-1'), chatThreads.refreshLatest('t-sync-1')])
  assert.equal(listCalls, 2, 'concurrent refreshLatest calls coalesce into one RPC')
  assert.equal(chatThreads.messages['t-sync-1'].items[0], firstEntry, 'unchanged user entry keeps identity')
  assert.equal(chatThreads.messages['t-sync-1'].items[1], secondEntry, 'unchanged assistant entry keeps identity')
})

test('AI-08: MCPActivity avoids JSON.parse while collapsed and still handles empty vs non-empty arguments', () => {
  const realParse = JSON.parse
  let parseCalls = 0
  JSON.parse = (...args) => {
    parseCalls++
    return realParse(...args)
  }
  try {
    const withArgs = renderSvelte(MCPActivityComponent, {
      props: { call: { kind: 'mcp', callId: 'c1', toolName: 'edzet_update_document', status: 'Done', arguments: '{"id":"d1","body":"hello"}' } },
    }).body
    const emptyObj = renderSvelte(MCPActivityComponent, {
      props: { call: { kind: 'mcp', callId: 'c2', toolName: 'edzet_list_documents', status: 'Done', arguments: '{}' } },
    }).body
    assert.equal(parseCalls, 0, 'collapsed MCPActivity pills never call JSON.parse')
    assert.match(withArgs, /aria-expanded="false"/)
    assert.doesNotMatch(emptyObj, /aria-expanded=/)
  } finally {
    JSON.parse = realParse
  }
})

test('F9 & F2: AIIndicator animates composited transform/opacity and BottomChat lazy-loads ChatHistory/ChatOptionsModal', () => {
  const indicator = read('../src/lib/ai/AIIndicator.svelte')
  assert.match(indicator, /@keyframes aurora\s*\{[^}]*transform:\s*translate3d/)
  assert.doesNotMatch(indicator, /@keyframes aurora\s*\{[^}]*(background-position|box-shadow)/)

  const chat = read('../src/lib/ai/BottomChat.svelte')
  assert.match(chat, /lazy\(\(\) => import\('\.\/ChatHistory\.svelte'\)\)/)
  assert.match(chat, /lazy\(\(\) => import\('\.\.\/components\/ChatOptionsModal\.svelte'\)\)/)
  assert.doesNotMatch(chat, /^import ChatHistory from/m)
  assert.doesNotMatch(chat, /^import ChatOptionsModal from/m)
})
