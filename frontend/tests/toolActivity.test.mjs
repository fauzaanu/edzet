// Headless checks that a provider's own tool calls (web search, fetch,
// commands, file reads and edits, other MCP servers) show in chat activity
// with clear labels and status, stay out of document presence, and survive
// the chat's localStorage round trip.
// Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: { getItem: () => null, setItem: () => undefined, removeItem: () => undefined },
})

const backend = { run: null, runs: 0 }
// StartChat takes a request object; GetRun takes the run ID.
globalThis.__edzetToolCall = async (_call, arg) => typeof arg === 'string'
  ? structuredClone(backend.run ?? { status: 'queued', text: '', sessionId: '', events: [] })
  : 'run-' + (++backend.runs)
const stubWailsPlugin = {
  name: 'stub-wails-runtime',
  enforce: 'pre',
  resolveId(id) { if (id === '@wailsio/runtime') return '\0wails-runtime' },
  load(id) {
    if (id === '\0wails-runtime') return `
      export const Call = { ByID: (...args) => globalThis.__edzetToolCall(...args) }
      export const Create = new Proxy({}, { get: () => () => value => value })
      export class CancellablePromise extends Promise {}
      export const Browser = { OpenURL: async () => undefined }
      export const Events = { On: () => () => undefined }`
  },
}

let server, describeTool, groupActivity, summarizeToolGroup, assistant, presence, render, RunActivity
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-tool-activity', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    ssr: { noExternal: ['@wailsio/runtime'] },
    plugins: [stubWailsPlugin, svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  ;({ describeTool, groupActivity, summarizeToolGroup } = await server.ssrLoadModule('/src/lib/ai/toolActivity.ts'))
  assistant = (await server.ssrLoadModule('/src/lib/stores/assistant.svelte.ts')).assistant
  presence = (await server.ssrLoadModule('/src/lib/stores/presence.svelte.ts')).presence
  render = (await server.ssrLoadModule('svelte/server')).render
  RunActivity = (await server.ssrLoadModule('/src/lib/ai/RunActivity.svelte')).default
})
after(async () => { await server?.close() })

const args = value => JSON.stringify(value)

test('native tools of every provider get a short label and the query, URL, command or path', () => {
  const cases = [
    // Claude Code
    ['WebSearch', { query: 'ދިވެހި news' }, 'Web search', 'ދިވެހި news', 'web'],
    ['WebFetch', { url: 'https://example.com', prompt: 'summarise' }, 'Fetch page', 'https://example.com', 'fetch'],
    ['Bash', { command: 'ls -la', description: 'List files' }, 'Command', 'ls -la', 'command'],
    ['Read', { file_path: '/vault/a.edzet' }, 'Read file', '/vault/a.edzet', 'read'],
    ['Edit', { file_path: '/vault/a.edzet', old_string: 'a', new_string: 'b' }, 'Edit files', '/vault/a.edzet', 'edit'],
    ['Grep', { pattern: 'ތާނަ' }, 'Search files', 'ތާނަ', 'search'],
    ['Task', { description: 'Check sources', prompt: 'long' }, 'Subagent', 'Check sources', 'agent'],
    ['web_search', { query: 'Malé' }, 'Web search', 'Malé', 'web'],
    ['mcp__github__search_issues', { q: 'bug' }, 'github · search_issues', 'bug', 'mcp'],
    // Codex
    ['command', { command: 'npm test' }, 'Command', 'npm test', 'command'],
    ['web_fetch', { url: 'https://example.com/a' }, 'Fetch page', 'https://example.com/a', 'fetch'],
    ['file_change', { files: ['update notes.md', 'add b.md'] }, 'Edit files', 'update notes.md, add b.md', 'edit'],
    ['agent_spawnAgent', { prompt: 'Check sources' }, 'Subagent', 'Check sources', 'agent'],
    // Antigravity (ACP kinds with a title)
    ['fetch', { title: 'Searching the web for ދިވެހި', input: { query: 'ދިވެހި' } }, 'Web search', 'Searching the web for ދިވެހި', 'web'],
    ['execute', { title: 'Run ls', input: { command: 'ls' } }, 'Command', 'Run ls', 'command'],
    ['read', { paths: ['/vault/notes.md'] }, 'Read file', '/vault/notes.md', 'read'],
    ['mcp_github_search', {}, 'github · search', '', 'mcp'],
    ['other', { title: 'Open browser' }, 'Tool', 'Open browser', 'tool'],
  ]
  for (const [name, input, label, detail, icon] of cases) {
    const described = describeTool(name, args(input))
    assert.deepEqual([described.label, described.detail, described.icon], [label, detail, icon], name)
    assert.ok(described.label.split(' ').filter(word => word !== '·').length <= 3 || icon === 'mcp', name + ' label is short')
  }
  // An unknown tool keeps its own name; unreadable arguments are ignored.
  assert.deepEqual(describeTool('notebook_magic', 'not json'), { label: 'notebook_magic', detail: '', icon: 'tool', name: 'notebook_magic' })
})

const tick = () => new Promise(resolve => setTimeout(resolve, 5))

test('native tool events become chat activity, never touch presence and finish with the run', async () => {
  backend.run = null
  const id = await assistant.startChat({ message: 'search', harness: 'claude', model: '', scope: { projectId: 'p', documentId: 'deck' } })
  await tick()
  let sequence = 0
  const event = (kind, callId, toolName, status, input = {}) =>
    ({ kind, sequence: ++sequence, callId, toolName, status, arguments: args(input) })
  const events = [
    event('tool', 'tool-1', 'WebSearch', 'Running', { query: 'ދިވެހި' }),
    event('tool', 'tool-1', 'WebSearch', 'Done', { query: 'ދިވެހި' }),
    event('tool', 'tool-2', 'Bash', 'Running', { command: 'ls' }),
    // A late Running never reopens a finished call.
    event('tool', 'tool-1', 'WebSearch', 'Running'),
    // A non-Edzet name on the MCP channel is still ignored there.
    event('mcp', 'm-1', 'github_search', 'Running'),
  ]
  backend.run = { status: 'running', text: '', sessionId: '', events }
  await assistant.reconcile(id)
  const run = assistant.runs[id]
  const tools = run.activity.filter(item => item.kind === 'tool')
  assert.deepEqual(tools.map(item => [item.toolName, item.status]), [['WebSearch', 'Done'], ['Bash', 'Running']])
  assert.equal(run.activity.some(item => item.kind === 'mcp'), false)
  assert.deepEqual(presence.runs[id]?.written ?? [], [])
  assert.equal(presence.pulses.filter(pulse => pulse.runId === id).length, 0, 'native tools never glow')

  // An Edzet call on the same run still reaches presence.
  events.push(event('mcp', 'm-2', 'edzet_get_document', 'Running', { id: 'deck' }))
  backend.run = { status: 'running', text: '', sessionId: '', events: [...events] }
  await assistant.reconcile(id)
  assert.equal(run.activity.filter(item => item.kind === 'mcp').length, 1)

  events.push(event('mcp', 'm-2', 'edzet_get_document', 'Done', { id: 'deck' }))
  backend.run = { status: 'done', text: 'Found it.', sessionId: '', events: [...events] }
  await assistant.reconcile(id)
  assert.equal(run.settled, true)
  assert.deepEqual(run.activity.filter(item => item.kind === 'tool').map(item => item.status), ['Done', 'Done'],
    'a call still running when the run completes is shown done')

  // The chat saves activity as JSON in localStorage and reads it back unchanged.
  const saved = JSON.parse(JSON.stringify({ messages: [{ role: 'assistant', text: run.text, activity: run.activity }] }))
  assert.deepEqual(saved.messages[0].activity, JSON.parse(JSON.stringify(run.activity)))
  backend.run = null
})

test('a cancelled run shows its unfinished native calls as failed', async () => {
  backend.run = null
  const id = await assistant.startChat({ message: 'run', harness: 'codex', model: '', scope: { projectId: 'p', documentId: '' } })
  await tick()
  backend.run = { status: 'cancelled', text: '', sessionId: '', events: [
    { kind: 'tool', sequence: 1, callId: 'tool-c', toolName: 'command', status: 'Running', arguments: args({ command: 'sleep 9' }) },
  ] }
  await assistant.reconcile(id)
  assert.deepEqual(assistant.runs[id].activity.map(item => item.status), ['Failed'])
  backend.run = null
})

test('activity rows render labels in English chrome and user text with dir="auto"', () => {
  const items = [
    { kind: 'tool', callId: 't1', toolName: 'WebSearch', arguments: args({ query: 'ދިވެހި ބަސް' }), status: 'Done' },
    { kind: 'tool', callId: 't2', toolName: 'Bash', arguments: args({ command: 'ls', token: 'abc' }), status: 'Failed' },
    { kind: 'tool', callId: 't3', toolName: 'mcp__github__search', arguments: '', status: 'Running' },
    { kind: 'mcp', callId: 'm1', toolName: 'edzet_get_document', arguments: args({ id: 'd' }), status: 'Done' },
  ]
  // One call per burst, so every row renders on its own.
  const body = items.map(item => render(RunActivity, { props: { items: [item], live: false } }).body).join('')
  assert.match(body, />Web search</)
  assert.match(body, /<span class="detail[^"]*" dir="auto">ދިވެހި ބަސް<\/span>/)
  assert.match(body, />Command</)
  assert.match(body, /<code dir="ltr"[^>]*>github · search<\/code>/)
  assert.match(body, /<code dir="ltr"[^>]*>edzet_get_document<\/code>/, 'Edzet calls keep their exact names')
  assert.match(body, />Failed</)
  assert.match(body, />Running</)
  assert.doesNotMatch(body, /abc/, 'secret arguments are never rendered')
})

const call = (callId, toolName = 'edzet_get_document', status = 'Done', kind = 'mcp') =>
  ({ kind, callId, toolName, arguments: '', status })
const thought = text => ({ kind: 'thinking', text })

test('consecutive calls group into one row while thinking keeps its original index', () => {
  assert.deepEqual(groupActivity([]), [])
  const [single] = groupActivity([call('a')])
  assert.deepEqual([single.kind, single.index, single.item.callId], ['call', 0, 'a'])

  const items = [thought('one'), call('a'), call('b', 'WebSearch', 'Done', 'tool'), call('c'), thought('two'),
    call('d'), thought('three'), call('e', 'Bash', 'Done', 'tool'), call('f')]
  const entries = groupActivity(items)
  assert.deepEqual(entries.map(entry => [entry.kind, entry.kind === 'group' ? entry.calls.map(c => c.callId).join('') : entry.index]),
    [['thinking', 0], ['group', 'abc'], ['thinking', 4], ['call', 5], ['thinking', 6], ['group', 'ef']])
  for (const entry of entries) if (entry.kind !== 'group') assert.equal(entry.item, items[entry.index])
  assert.equal(new Set(entries.map(entry => entry.key)).size, entries.length)

  // A live group keeps its key as calls are appended, so it stays expanded.
  const before = groupActivity([thought('x'), call('a'), call('b')])[1]
  const later = groupActivity([thought('x'), call('a'), call('b'), call('c')])[1]
  assert.equal(later.key, before.key)
  assert.equal(later.calls.length, 3)
})

test('a group summary reports count, status, failures and what it is doing', () => {
  const done = summarizeToolGroup([call('a'), call('b', 'edzet_update_document'), call('c')])
  assert.deepEqual(done, { count: 3, label: '3 tool calls', status: 'Done', failedCount: 0, runningCount: 0,
    detail: 'edzet_get_document, edzet_update_document' })

  const running = summarizeToolGroup([call('a', 'edzet_get_document', 'Failed'), call('b', 'WebSearch', 'Running', 'tool'), call('c')])
  assert.deepEqual([running.status, running.runningCount, running.failedCount, running.detail], ['Running', 1, 1, 'Web search'])

  const partial = summarizeToolGroup([call('a'), call('b', 'Bash', 'Failed', 'tool')])
  assert.deepEqual([partial.status, partial.failedCount, partial.detail], ['Failed', 1, 'edzet_get_document, Command'])
  const all = summarizeToolGroup([call('a', 'x', 'Failed'), call('b', 'x', 'Failed')])
  assert.deepEqual([all.status, all.failedCount, all.count], ['Failed', 2, 2])
})

test('a burst renders as one collapsed, accessible row', () => {
  const draw = items => render(RunActivity, { props: { items, live: false } }).body
  const body = draw([call('a'), call('b', 'edzet_update_document'), call('c', 'WebSearch', 'Failed', 'tool')])
  assert.equal(body.match(/<button/g).length, 1)
  assert.match(body, /aria-expanded="false"/)
  assert.match(body, /title="Show 3 tool calls"/)
  const controls = /aria-controls="([^"]+)"/.exec(body)[1]
  assert.ok(body.includes(`id="${controls}"`), 'the controlled list exists')
  assert.match(body, />3 tool calls</)
  assert.match(body, /1 failed/)
  assert.doesNotMatch(body, /<code/, 'individual calls stay hidden until expanded')
})

const delegate = (id, status = 'Done') => call('delegate-' + id, 'edzet_delegate_task', status)
const child = (id, status = 'running') => ({
  taskId: id, childThreadId: 'thread-' + id, title: 'Review ' + id, role: 'review',
  task: 'Check ' + id, harness: 'codex', model: '', status,
})
test('parallel delegations split bursts at launch, keeping later activity and original thinking indices', () => {
  const items = [call('1'), call('2'), delegate('b', 'Running'), delegate('retry'), delegate('a'),
    call('3'), call('4'), thought('After'), delegate('refused', 'Failed'), call('5')]
  const tasks = [child('a', 'done'), child('b')]
  const keys = cards => groupActivity(items, cards).map(entry => entry.key)
  assert.deepEqual(keys(tasks), ['group-0-1', 'call-2-delegate-b', 'task-b', 'call-3-delegate-retry',
    'call-4-delegate-a', 'task-a', 'group-5-3', 'thinking-7', 'call-8-delegate-refused', 'call-9-5'])
  assert.deepEqual(keys([child('b', 'failed'), child('a', 'done')]), keys(tasks))
  assert.deepEqual(keys(tasks.slice(0, 1)), keys(tasks).filter(key => key !== 'task-b'))
  const body = render(RunActivity, { props: { items, subagents: tasks, live: true, durations: { 7: 4 } } }).body
  assert.equal(body.match(/>Open thread</g)?.length, 2)
  assert.match(body, /Review b.*Review a.*2 tool calls.*Thought for 4s.*Failed.*edzet_get_document/s)
})

test('legacy calls use task details before start order and truncated history keeps unmatched children visible once', () => {
  const older = (id, fields, status) => ({ ...call(id, 'edzet_delegate_task', status), arguments: args(fields) })
  const items = [older('bad', {}, 'Failed'), older('first', {}), thought('working'), older('second', { title: 'Review a' }), call('last')]
  assert.deepEqual(groupActivity(items, [child('a'), child('b')]).map(entry => entry.key),
    ['call-0-bad', 'call-1-first', 'task-b', 'thinking-2', 'call-3-second', 'task-a', 'call-4-last'])
  assert.deepEqual(groupActivity([call('last')], [child('a'), child('a')]).map(entry => entry.key), ['task-a', 'call-0-last'])
})
