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
globalThis.__edzetToolCall = async (_service, _method, arg) => typeof arg === 'string'
  ? structuredClone(backend.run ?? { status: 'queued', text: '', sessionId: '', events: [] })
  : 'run-' + (++backend.runs)
const stubRuntimePlugin = {
  name: 'stub-edzet-runtime',
  enforce: 'pre',
  resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
  load(id) {
    if (id === '\0edzet-runtime') return `
      export class RuntimeError extends Error {}
      export const Call = { ByName: (...args) => globalThis.__edzetToolCall(...args), RuntimeError }
      export class CancellablePromise extends Promise { cancel() {} }
      export const Browser = { OpenURL: async () => undefined }
      export const Clipboard = { SetText: async () => true, Text: async () => '' }
      export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
      export const isDesktopRuntime = () => false`
  },
}

let server, describeTool, groupActivity, summarizeToolGroup, delegationFor, actionLabel, assistant, presence, render, RunActivity
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-tool-activity', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin, svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  ;({ describeTool, groupActivity, summarizeToolGroup, delegationFor, actionLabel } = await server.ssrLoadModule('/src/lib/ai/toolActivity.ts'))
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

const call = (callId, toolName = 'edzet_get_document', status = 'Done', kind = 'mcp') =>
  ({ kind, callId, toolName, arguments: '', status })
const thought = text => ({ kind: 'thinking', text })

test('a thought shares its row with consecutive calls and keeps its source index and live key', () => {
  assert.deepEqual(groupActivity([]), [])
  const items = [thought('one'), call('a'), call('b', 'WebSearch', 'Done', 'tool'), thought('two'), thought('three'), call('c')]
  const rows = groupActivity(items)
  assert.deepEqual(rows.map(row => [row.index, row.thought.text, row.calls.map(c => c.callId)]),
    [[0, 'one', ['a', 'b']], [3, 'two', []], [4, 'three', ['c']]])
  for (const length of [1, 2, 3]) assert.equal(groupActivity(items.slice(0, length))[0].key, rows[0].key)
  assert.equal(groupActivity([call('a')])[0].key, groupActivity([call('a'), call('b')])[0].key)
})

test('action labels use known verbs without copying arbitrary input into the timeline', () => {
  assert.equal(actionLabel(call('a')), 'Read document')
  assert.equal(actionLabel(call('b', 'WebSearch', 'Done', 'tool')), 'Web search')
  const edit = op => ({ ...call('c', 'edzet_edit_canvas'), arguments: args({ operations: [{ op }] }) })
  assert.equal(actionLabel(edit('move_objects')), 'Move objects')
  assert.equal(actionLabel(edit('private title')), 'Edit canvas')
})

test('single calls and mixed bursts start collapsed, showing failure count even while running', () => {
  const draw = items => render(RunActivity, { props: { items, live: true } }).body
  const single = draw([{ ...call('a'), arguments: args({ token: 'private argument' }) }])
  assert.match(single, /title="Show 1 tool call"/)
  assert.doesNotMatch(single, /edzet_get_document|private argument|>1 tool call</)
  const calls = [call('a'), call('b', 'edzet_update_document', 'Running'), call('c', 'WebSearch', 'Failed', 'tool')]
  assert.deepEqual(summarizeToolGroup(calls), { count: 3, running: 1, failed: [calls[2]] })
  const body = draw(calls)
  assert.equal(body.match(/<button/g).length, 2)
  assert.match(body, /aria-expanded="false"/)
  assert.match(body, /aria-label="3 tool calls, 1 running"/)
  assert.match(body, /aria-label="Inspect 1 failed call"/)
  const controls = /aria-controls="([^"]+)"/.exec(body)[1]
  assert.ok(body.includes(`id="${controls}"`))
  assert.doesNotMatch(body, /<code|>3 tool calls<|>Failed<|>Running<|class="flow/)
})

const delegate = (id, status = 'Done') => call('delegate-' + id, 'edzet_delegate_task', status)
const child = (id, status = 'running') => ({
  taskId: id, childThreadId: 'thread-' + id, title: 'Review ' + id, role: 'review',
  task: 'Check ' + id, harness: 'codex', model: '', status,
})
test('parallel children replace only matched calls, preserving failed attempts and timing', () => {
  const items = [call('1'), delegate('b', 'Running'), delegate('a'), delegate('retry'), thought('After'),
    delegate('refused', 'Failed'), call('5')]
  const tasks = [child('a', 'done'), child('b')]
  const rows = groupActivity(items, tasks)
  assert.deepEqual(rows.map(row => row.kind === 'agents' ? row.tasks.map(t => t.taskId) : row.calls.map(c => c.callId)),
    [['1'], ['b', 'a'], ['delegate-retry'], ['delegate-refused', '5']])
  assert.equal(rows[3].index, 4)
  assert.equal(delegationFor(items, tasks, 'b'), items[1])
  assert.equal(delegationFor(items, tasks, 'retry'), undefined)
  const body = render(RunActivity, { props: { items, subagents: tasks, live: true, durations: { 4: 4 } } }).body
  assert.match(body, /2 sub-agents.*data-subagent="b".*data-subagent="a".*Thought for 4s.*Inspect 1 failed call/s)
  assert.doesNotMatch(body, /Open thread|Cancel task|edzet_delegate_task/)
})

test('legacy calls match titles before start order and truncated children stay visible once', () => {
  const older = (id, fields, status) => ({ ...call(id, 'edzet_delegate_task', status), arguments: args(fields) })
  const items = [older('bad', {}, 'Failed'), older('first', {}), thought('working'), older('second', { title: 'Review a' }), call('last')]
  const tasks = [child('a'), child('b')]
  assert.equal(delegationFor(items, tasks, 'a'), items[3])
  assert.equal(delegationFor(items, tasks, 'b'), items[1])
  assert.deepEqual(groupActivity(items, tasks).map(entry => entry.key),
    ['group-0-bad', 'task-b', 'thinking-2', 'task-a', 'group-4-last'])
  assert.deepEqual(groupActivity([call('last')], [child('a'), child('a')])[0].tasks, [child('a')])
})
