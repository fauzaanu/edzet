// Headless checks for stored chats and sub-agents: the helper suites kept
// beside their sources, then the UI rules of the new components. Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

// Importing a suite registers its cases here, so `npm test` runs them too.
await import('../src/lib/chat/legacyImport.test.ts')
await import('../src/lib/chat/subagentState.test.ts')

const names = ['ChatHistory', 'SubagentCard', 'SubagentInspector', 'SubagentToggle']
const source = Object.fromEntries(names.map(name =>
  [name, readFileSync(new URL(`../src/lib/ai/${name}.svelte`, import.meta.url), 'utf8')]))
const markup = name => source[name].replace(/<script[\s\S]*?<\/script>|<style[\s\S]*?<\/style>/g, '')
const style = name => source[name].match(/<style[^>]*>([\s\S]*?)<\/style>/)?.[1] ?? ''

/** Asserts that every element printing `expression` as its text carries dir="auto". */
function autoDirection(name, expression) {
  const escaped = expression.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const tags = [...markup(name).matchAll(new RegExp(`<([a-z][\\w]*)\\b((?:[^<>]|=>)*)>\\{${escaped}\\}</\\1>`, 'g'))]
  assert.ok(tags.length, `${name} no longer shows {${expression}}`)
  for (const [tag, , attributes] of tags) assert.match(attributes, /\bdir="auto"/, `${name}: ${tag}`)
}

test('no sub-agent or chat history component draws a coloured status dot', () => {
  for (const name of names) {
    assert.doesNotMatch(markup(name), /class(?:=["'{][^"'}]*\b|:)(?:[\w-]*-)?dot\b/i, `${name} has a dot element`)
    assert.doesNotMatch(markup(name), /<(span|i|div)\b[^<>]*class="[^"]*\b(status|state|indicator)\b[^"]*"[^<>]*(\/>|>\s*<\/\1>)/, `${name} has an empty status element`)
    assert.doesNotMatch(markup(name), /[●•⬤🟢🔴🟡]/u, `${name} has a dot character`)
    assert.doesNotMatch(style(name), /border-radius:\s*(50%|999+px)/, `${name} styles a round mark`)
  }
})

test('task status is shown in words with an icon', () => {
  for (const name of ['SubagentCard', 'SubagentInspector']) {
    assert.match(markup(name), /<StatusIcon\b[^>]*\/>\{card\.statusLabel\}/, name)
  }
  assert.match(markup('SubagentToggle'), /\{enabled \? 'On' : 'Off'\}/)
})

test('providers are marked with their ProviderIcon logo', () => {
  const uses = {
    ChatHistory: /<ProviderIcon provider=\{thread\.harness\}/,
    SubagentCard: /<ProviderIcon provider=\{card\.harness\}/,
    SubagentInspector: /<ProviderIcon provider=\{card\.harness\}/,
  }
  for (const [name, pattern] of Object.entries(uses)) {
    assert.match(source[name], /import ProviderIcon from '\.\.\/components\/ProviderIcon\.svelte'/, name)
    assert.match(markup(name), pattern, name)
  }
})

test('user titles, messages and tasks take their own direction', () => {
  autoDirection('ChatHistory', "thread.title.trim() || 'New chat'")
  autoDirection('ChatHistory', "target.thread.title.trim() || 'this chat'")
  autoDirection('ChatHistory', 'documentLabel(thread)')
  autoDirection('SubagentCard', 'card.title')
  autoDirection('SubagentInspector', 'parentTitle')
  autoDirection('SubagentInspector', 'card.title')
  autoDirection('SubagentInspector', 'task.task')
  autoDirection('SubagentInspector', 'entry.text')
  autoDirection('SubagentInspector', 'task.error')
  for (const field of ['bind:value={query}', 'bind:value={renameText}']) {
    const input = markup('ChatHistory').split('<input').find(part => part.includes(field))
    assert.match(input?.split('/>')[0] ?? '', /\bdir="auto"/, field)
  }
})

test('the running spinner stops for reduced motion', () => {
  const spinning = names.filter(name => /animation:\s*[\w-]*spin/.test(style(name)))
  assert.deepEqual(spinning, ['SubagentCard', 'SubagentInspector'])
  for (const name of spinning) {
    assert.match(style(name), /@media \(prefers-reduced-motion: reduce\)\s*\{\s*\.status\.live :global\(svg\)\s*\{\s*animation:\s*none;/, name)
  }
})

test('opening a child by ID selects its parent and resolves the matching task', async t => {
  const { startHarness } = await import('./pluginHarness.mjs')
  const h = await startHarness('chat-child-navigation')
  t.after(() => h.server.close())
  const { chatThreads } = await h.load('/src/lib/stores/chatThreads.svelte.ts')
  const parent = { projectId: 'p', documentId: '', id: 'parent', relation: 'chat' }
  const child = { ...parent, id: 'child', parentThreadId: parent.id, relation: 'subagent' }
  const calls = []
  h.backend.handlers['chatservice.GetThread'] = id => id === child.id ? child : parent
  h.backend.handlers['chatservice.ListMessages'] = () => ({ items: [] })
  h.backend.handlers['chatservice.ListSubagents'] = id => {
    calls.push(id)
    return ['other', 'child'].map(childThreadId => ({
      taskId: 'task-' + childThreadId, childThreadId, parentThreadId: id, status: 'done', createdAt: '',
    }))
  }
  await chatThreads.openThread(child.id)
  assert.deepEqual(calls, [parent.id])
  assert.equal(chatThreads.activeThread(parent).id, parent.id)
  assert.equal(chatThreads.inspected.taskId, 'task-child')
  chatThreads.closeInspector()
  assert.equal(chatThreads.inspected, undefined)
  assert.equal(chatThreads.activeThread(parent).id, parent.id)
})

test('cancelSubagent keeps cancelling state until settled, falls back on stale errors, and releases presence immediately', async t => {
  const { startHarness } = await import('./pluginHarness.mjs')
  const h = await startHarness('chat-subagent-cancel')
  t.after(() => h.server.close())
  const { chatThreads } = await h.load('/src/lib/stores/chatThreads.svelte.ts')
  const { assistant } = await h.load('/src/lib/stores/assistant.svelte.ts')
  const { presence } = await h.load('/src/lib/stores/presence.svelte.ts')

  const parentId = 'parent-cancel'
  const baseTask = (id, patch = {}) => ({
    taskId: id, parentThreadId: parentId, childThreadId: 'child-' + id, parentRunId: 'pr1',
    childRunId: 'run-' + id, role: 'general', mode: 'async', title: 'Task ' + id, task: 'Work',
    harness: 'codex', model: '', effort: '', status: 'running', workState: 'working',
    summary: '', resultTruncated: false, error: '', delivered: false,
    createdAt: '2026-01-01T10:00:00Z', ...patch,
  })

  // 1. Immediate cancellation settles assistant run and clears presence lock without waiting for ai:run.
  const t1 = baseTask('t1')
  chatThreads.subagents[parentId] = [t1]
  assistant.attach(t1.childRunId, {
    origin: 'subagent', parentThreadId: parentId, harness: 'codex', model: '',
    threadId: t1.childThreadId, scope: { projectId: 'p', documentId: 'doc-1' },
  })
  presence.observe(t1.childRunId, {
    callId: 'w1', toolName: 'edzet_update_document', arguments: JSON.stringify({ id: 'doc-1' }), status: 'Running',
  })
  assert.equal(presence.locking('doc-1').length, 1)
  h.backend.handlers['chatservice.CancelSubagent'] = id => ({ ...t1, taskId: id, status: 'cancelled', cancelledBy: 'user' })
  h.backend.handlers['chatservice.ListMessages'] = () => ({ items: [] })
  await chatThreads.cancelSubagent('t1')
  assert.equal(chatThreads.subagent('t1').status, 'cancelled')
  assert.equal(chatThreads.isCancellingSubagent(chatThreads.subagent('t1')), false)
  assert.equal(presence.locking('doc-1').length, 0, 'cancelled subagent releases document lock immediately')

  // 2. When CancelSubagent times out waiting for the CLI and returns status=running,
  // UI stays in Cancelling state and issues belt-and-suspenders ai.CancelRun.
  const t2 = baseTask('t2')
  chatThreads.subagents[parentId] = [t2]
  const cancelledRuns = []
  h.backend.handlers['aiservice.CancelRun'] = runId => { cancelledRuns.push(runId) }
  h.backend.handlers['chatservice.CancelSubagent'] = () => ({ ...t2, status: 'running', cancelledBy: 'user' })
  h.backend.handlers['chatservice.GetSubagent'] = () => ({ ...t2, status: 'cancelled', cancelledBy: 'user' })
  await chatThreads.cancelSubagent('t2')
  assert.equal(chatThreads.isCancellingSubagent(chatThreads.subagent('t2')), true)
  assert.deepEqual(cancelledRuns, ['run-t2'])
  // Reconcile completion via incoming event clears cancelling state.
  h.backend.handlers['chatservice.CancelSubagent'] = () => ({ ...t2, status: 'cancelled', cancelledBy: 'user' })
  chatThreads.subagents[parentId] = [{ ...t2, status: 'cancelled', cancelledBy: 'user' }]
  delete chatThreads.cancellingSubagents.t2

  // 3. When CancelSubagent fails because the task already finished, GetSubagent reconciles cleanly.
  const t3 = baseTask('t3')
  chatThreads.subagents[parentId] = [t3]
  h.backend.handlers['chatservice.CancelSubagent'] = () => { throw new Error('the task has no run to interrupt') }
  h.backend.handlers['chatservice.GetSubagent'] = () => ({ ...t3, status: 'done', summary: 'Finished' })
  await chatThreads.cancelSubagent('t3')
  assert.equal(chatThreads.subagent('t3').status, 'done')
  assert.equal(chatThreads.isCancellingSubagent(chatThreads.subagent('t3')), false)

  // 4. cancelAllSubagents cancels every live subagent in the thread in parallel.
  const t4 = baseTask('t4')
  const t5 = baseTask('t5')
  const t6 = baseTask('t6', { status: 'done' })
  chatThreads.subagents[parentId] = [t4, t5, t6]
  const cancelledIds = []
  h.backend.handlers['chatservice.CancelSubagent'] = id => {
    cancelledIds.push(id)
    const found = chatThreads.subagent(id)
    return { ...found, status: 'cancelled', cancelledBy: 'user' }
  }
  await chatThreads.cancelAllSubagents(parentId)
  assert.deepEqual(cancelledIds.sort(), ['t4', 't5'])
  assert.equal(chatThreads.subagent('t4').status, 'cancelled')
  assert.equal(chatThreads.subagent('t5').status, 'cancelled')
  assert.equal(chatThreads.subagent('t6').status, 'done')
})
