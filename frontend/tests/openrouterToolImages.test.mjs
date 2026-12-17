// Exercise the real streaming client entirely in memory.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createClient } from '../../internal/plugins/bundled/openrouter/client.js'

const png = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jLNsAAAAASUVORK5CYII='
const jpeg = 'data:image/jpeg;base64,/9j/2Q=='

async function run(results) {
  const messages = []
  const tools = Object.keys(results).map(name => ({ name, inputSchema: { type: 'object' } }))
  const tool_calls = tools.map(({ name }, index) => ({ index, id: 'call_' + index, function: { name, arguments: '{}' } }))
  const client = createClient({
    secrets: { get: async () => 'fixture' }, storage: { get: async () => ({}) },
    net: {
      async stream({ json }) {
        messages.push(structuredClone(json.messages))
        const first = messages.length === 1
        const chunk = { choices: [{ delta: first ? { tool_calls } : { content: 'Done' }, finish_reason: first ? 'tool_calls' : 'stop' }] }
        return { status: 200, async *[Symbol.asyncIterator]() { yield new TextEncoder().encode('data: ' + JSON.stringify(chunk) + '\n') } }
      },
    },
  })
  await client.run({ prompt: 'Review the workspace.', history: [], attachments: [], tools, model: 'fixture' }, {
    signal: new AbortController().signal, callTool: async name => results[name], heartbeat() {}, emitText() {},
  })
  return messages
}

test('OpenRouter sends tool images to vision models after all corresponding tool replies', async () => {
  const [first, second] = await run({
    edzet_screenshot_ui: { ok: true, text: 'Captured', images: [png, jpeg] },
    edzet_get_appearance: { ok: true, text: 'Layout' },
  })
  assert.equal(first.length, 1)
  assert.deepEqual(second.map(item => item.role), ['user', 'assistant', 'tool', 'tool', 'user'])
  assert.deepEqual(second.slice(2, 4), [
    { role: 'tool', tool_call_id: 'call_0', content: 'Captured' },
    { role: 'tool', tool_call_id: 'call_1', content: 'Layout' },
  ])
  const parts = second.at(-1).content
  assert.match(parts[0].text, /edzet_screenshot_ui/)
  assert.deepEqual(parts.filter(part => part.type === 'image_url').map(part => part.image_url.url), [png, jpeg])
})

test('OpenRouter sends no image message for rejected, external or malformed results', async () => {
  const [, second] = await run({
    edzet_screenshot_ui: { ok: false, text: 'Declined', images: [png] },
    other_tool: { ok: true, text: 'Text', images: ['https://example.invalid/image.png', 'data:image/png;base64,!', null] },
  })
  assert.deepEqual(second.map(item => item.role), ['user', 'assistant', 'tool', 'tool'])
  assert.equal(second[2].content, 'Declined')
})
