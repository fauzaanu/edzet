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
