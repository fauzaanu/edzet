// Isolated desktop transport for real Chat UI interaction tests.
import { mount } from 'svelte'
import { setTransport } from '@wailsio/runtime'
import WorkingAgentIndicator from '../src/lib/ai/WorkingAgentIndicator.svelte'
import { presence } from '../src/lib/stores/presence.svelte'
import { chat } from '../src/lib/api/chat'
import BottomChat from '../src/lib/ai/BottomChat.svelte'
import { studio } from '../src/lib/stores/workspace.svelte'
import { chatThreads } from '../src/lib/stores/chatThreads.svelte'
import '../src/app.css'

const createdAt = new Date(Date.now() - 18000).toISOString()
const tasks = ['Check sources', 'ދިވެހި ބަސް', 'Check the cover'].map((title, i) => ({
  title, taskId: 'agent' + i, parentThreadId: 'parent', childThreadId: 'child' + i, parentRunId: 'turn',
  status: ['running', 'done', 'queued'][i], role: i ? 'review' : 'research', createdAt,
  task: ['Check the reef guide against the field notes.', 'ކަނޑުގެ ދިރުން', 'Check the cover crop.'][i],
  harness: ['codex', 'antigravity', 'claude'][i], model: ['GPT-6.3 Astra', 'Gemini 3 Pro', 'Claude Sonnet'][i],
  finishedAt: i === 1 ? new Date().toISOString() : undefined,
}))
const call = (toolName, callId, status = 'Done', args = {}) =>
  ({ kind: 'mcp', callId, toolName, status, arguments: JSON.stringify(args) })
const activity = [
  { kind: 'thinking', text: 'ދިވެހި ބަސް' },
  call('edzet_get_canvas', '1'), call('edzet_edit_canvas', '2'), call('edzet_get_document', '3'),
  { ...call('WebSearch', '4'), kind: 'tool' },
  call('edzet_edit_canvas', '5', 'Failed', { operations: [{ op: 'move_objects', apiKey: 'private-fixture' }], version: 7 }),
  call('edzet_get_canvas', '6'), call('edzet_edit_canvas', '7'), call('edzet_get_document', '8', 'Running'),
  ...tasks.map(task => call('edzet_delegate_task', 'delegate-' + task.taskId, 'Done', { role: task.role, title: task.title })),
]
const parent = { id: 'parent', title: 'Reef guide', projectId: 'project', relation: 'chat', harness: 'codex' }
const child = { ...parent, id: 'child0', relation: 'subagent', parentThreadId: parent.id, title: tasks[0].title }
let pendingTasks
const methods = {
  GetThread: id => id === parent.id ? parent : child,
  ListThreads: () => ({ items: [parent] }),
  ListSubagents: id => id === 'parent' ? pendingTasks ?? tasks : [],
  ListMessages: id => ({ items: id === 'parent' ? [
    { seq: 2, id: 'turn', role: 'assistant', runId: 'turn', text: 'I’m checking the captions.', harness: 'codex', activity: JSON.stringify(activity) },
    { seq: 1, id: 'prompt', role: 'user', text: 'Tidy the reef guide and check the Dhivehi captions.' },
  ] : id === 'child2' ? [] : [
    { seq: 1, id: 'answer', role: 'assistant', text: id === 'child1' ? 'ކަނޑުގެ ދިރުން' : 'I found four source entries in the notes.' },
  ] }),
  CancelSubagent: id => ({ ...tasks.find(task => task.taskId === id), status: 'cancelled', finishedAt: new Date().toISOString() }),
}
setTransport({
  async call(object, method, name, args) {
    if (object !== 0) return false
    return methods[__METHODS__[args.methodID]]?.(...args.args) ?? []
  },
})
const target = document.querySelector('#app')
target.className = 'app'
target.style.cssText = 'display:flex;color-scheme:light;--writing-font:Faruma,serif'
studio.folder = { name: 'Field notes', workspace: { id: 'project' } }
const toolbar = target.appendChild(document.createElement('div'))
toolbar.style.flex = '1'
presence.start('worker', 'chat', 'codex', { projectId: parent.projectId, documentId: '' },
  { threadId: child.id, parentThreadId: parent.id, isSubagent: true })
mount(WorkingAgentIndicator, { target: toolbar, props: {
  projectId: parent.projectId, projectName: () => '', documentName: () => '',
  async onfocusagent(id) {
    pendingTasks = new Promise(resolve => {
      window.releaseTasks = () => { pendingTasks = undefined; resolve(tasks) }
    })
    delete chatThreads.subagents.parent
    delete chatThreads.threads.parent
    chatThreads.setActive(await chat.GetThread(presence.runs[id].threadId))
  },
} })
window.directChild = () => {
  chatThreads.threads[child.id] = { ...child, relation: 'chat' }
  Object.values(chatThreads.scopes)[0].activeThreadId = child.id
}
mount(BottomChat, { target, props: { open: true, onclose() {}, onsetup() {} } })
window.singleAgent = () => {
  chatThreads.subagents.parent = tasks.slice(0, 1)
  chatThreads.messages.parent.items.at(-1).activity = activity.slice(0, -2)
}
window.failedAgent = () => {
  const task = chatThreads.subagents.parent[0]
  task.status = 'failed'
  task.error = 'The field notes could not be opened.'
  task.finishedAt = new Date().toISOString()
  chatThreads.messages.parent.items.at(-1).activity = [call('edzet_get_document', 'single'), activity[9]]
}
