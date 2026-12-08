// Wraps the real frontend entry: seeds localStorage for the scene named in
// ?scene=, then loads /src/main.ts unchanged and exposes the app stores so
// the Playwright script can put the UI in a realistic state.
import content from '../../content/content.json'

const scene = new URLSearchParams(location.search).get('scene') ?? ''
const set = (key, value) => localStorage.setItem(key, typeof value === 'string' ? value : JSON.stringify(value))
localStorage.clear()
set('edzet.chat.width', '470')
set('edzet.ai-defaults.v1', { provider: 'claude', models: { claude: 'sonnet', antigravity: 'gemini-4-hydrogen-low', codex: 'gpt-5.5' }, imageProvider: 'codex', imageModels: {} })
set('edzet.workspace-mode', scene.startsWith('presentation') ? 'presentations' : scene.startsWith('spreadsheet') ? 'spreadsheets' : 'documents')

// The finished chat transcript for the news report (document b).
const turns = content.chat.turns
const messages = []
let at = Date.now() - 9 * 60_000
for (let i = 0; i < turns.length; i++) {
  const turn = turns[i]
  if (turn.role === 'user') messages.push({ role: 'user', text: turn.text, at: at += 60_000 })
  else if (turn.role === 'assistant') {
    const tools = turns[i - 1]?.role === 'tool_activity' ? turns[i - 1].tools : []
    const first = messages.filter(m => m.role === 'assistant').length === 0
    messages.push({
      role: 'assistant', text: turn.text, harness: 'claude', model: 'sonnet', at: at += 60_000,
      thoughts: [first ? 4 : 6, null],
      activity: [
        { kind: 'thinking', text: first
          ? 'The writer wants the waste figures broken down and the participant count highlighted. Read the report first.'
          : 'Add the council president\'s thanks to the closing section of the report, in the formal register.' },
        ...tools.map((t, j) => ({ kind: 'mcp', callId: `c${i}-${j}`, toolName: t.name, status: t.status,
          arguments: JSON.stringify(t.name === 'edzet_get_document' ? { id: 'b' } : { id: 'b', version: 4 }, null, 2) })),
      ],
    })
  }
}
if (scene === 'chat' || scene === 'model-picker') {
  set('edzet.chat.v1.' + JSON.stringify(['p1', 'b']), { messages, sessions: { claude: 'session-1' }, antigravityProtocol: 'acp' })
}
if (scene === 'chat-ai-glow') {
  set('edzet.chat.v1.' + JSON.stringify(['p1', 'b']), { messages: messages.slice(0, 2), sessions: { claude: 'session-1' }, antigravityProtocol: 'acp' })
}

await import('/src/main.ts')
const [{ studio }, { editor }, { assistant }, { workspaceMode }, { presence }] = await Promise.all([
  import('/src/lib/stores/workspace.svelte.ts'), import('/src/lib/stores/editor.svelte.ts'),
  import('/src/lib/stores/assistant.svelte.ts'), import('/src/lib/stores/mode.svelte.ts'), import('/src/lib/stores/presence.svelte.ts'),
])
window.__app = { studio, editor, assistant, workspaceMode, presence, content, scene }
