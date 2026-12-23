/**
 * Describes a provider's own tool call (web search, URL fetch, command, file
 * read or edit, subagent, other MCP servers) for the chat activity row.
 * Groups consecutive calls and delegates for the chat timeline.
 */

import type { Subagent } from '../api/chat'
import type { Activity } from '../stores/assistant.svelte'

export type ToolIcon = 'web' | 'fetch' | 'search' | 'command' | 'read' | 'edit' | 'agent' | 'plan' | 'mcp' | 'image' | 'tool'

export interface ToolDescription {
  /** Short English label, at most three words. */
  label: string
  /** The query, URL, command or path the call works on; may be any script. */
  detail: string
  icon: ToolIcon
  /** The provider's own tool name, for the tooltip. */
  name: string
}

const detailKeys = ['query', 'url', 'command', 'pattern', 'file_path', 'path', 'notebook_path', 'files', 'paths',
  'description', 'prompt', 'q', 'title'] as const

function parse(args: string): Record<string, unknown> {
  try {
    const value = JSON.parse(args)
    return value && typeof value === 'object' && !Array.isArray(value) ? value : {}
  } catch { return {} }
}

function text(value: unknown): string {
  if (typeof value === 'string') return value
  if (Array.isArray(value)) return value.filter(item => typeof item === 'string').join(', ')
  return ''
}

/** The most telling argument: a query, URL, command or path, looking inside `input` too. */
function detailOf(args: Record<string, unknown>, keys: readonly string[] = detailKeys): string {
  const input = args.input && typeof args.input === 'object' && !Array.isArray(args.input)
    ? args.input as Record<string, unknown> : {}
  for (const source of [args, input]) {
    for (const key of keys) {
      const value = text(source[key]).trim()
      if (value) return value.replace(/\s+/g, ' ')
    }
  }
  return ''
}

const rules: [RegExp, string, ToolIcon][] = [
  [/^(web_?search|search_web|google_?search|websearch)$/i, 'Web search', 'web'],
  [/^(web_?fetch|fetch|fetch_url|read_url|open_?page|browse)$/i, 'Fetch page', 'fetch'],
  [/^web_find$/i, 'Find in page', 'fetch'],
  [/^(bash|command|shell|execute|run_?shell_?command|run_?terminal_?cmd|terminal|exec|exec_command|local_shell)$/i, 'Command', 'command'],
  [/^(bash_?output|kill_?shell|killbash)$/i, 'Command output', 'command'],
  [/^(read|read_?file|read_many_files|view|cat)$/i, 'Read file', 'read'],
  [/^(view_image|imageview)$/i, 'View image', 'image'],
  [/^(write|write_?file|create_?file)$/i, 'Write file', 'edit'],
  [/^(edit|multi_?edit|replace|file_change|apply_patch|str_replace\w*|notebook_?edit|edit_?file)$/i, 'Edit files', 'edit'],
  [/^(delete|delete_file)$/i, 'Delete file', 'edit'],
  [/^(move|move_file|rename_file)$/i, 'Move file', 'edit'],
  [/^(grep|glob|search|search_?files|search_file_content|find|list_?dir(ectory)?|ls)$/i, 'Search files', 'search'],
  [/^(task|agent|subagent)$|^agent_/i, 'Subagent', 'agent'],
  [/^(todo_?write|update_plan|plan|save_memory)$/i, 'Update plan', 'plan'],
  [/^image_generation$/i, 'Image', 'image'],
]

/** Splits `mcp__server__tool` (Claude Code, Codex) and `mcp_server_tool` (Antigravity). */
function mcpParts(name: string): [string, string] | null {
  const claude = /^mcp__([^_]+(?:_[^_]+)*?)__(.+)$/.exec(name)
  if (claude) return [claude[1], claude[2]]
  const acp = /^mcp_([a-z0-9-]+)_(.+)$/i.exec(name)
  return acp ? [acp[1], acp[2]] : null
}

export function describeTool(toolName: string, args = ''): ToolDescription {
  const name = toolName.trim() || 'tool'
  const parsed = parse(args)
  const mcp = mcpParts(name)
  if (mcp) return { label: mcp[0] + ' · ' + mcp[1], detail: detailOf(parsed), icon: 'mcp', name }
  const title = text(parsed.title).trim()
  // ACP names a call by kind; its title tells a web search from a file search.
  if (/^(search|fetch)$/i.test(name) && /\b(web|google|internet|online)\b/i.test(title)) {
    return { label: 'Web search', detail: title, icon: 'web', name }
  }
  for (const [pattern, label, icon] of rules) {
    if (!pattern.test(name)) continue
    // An Antigravity title such as "Read notes.md" says it best.
    return { label, detail: title || detailOf(parsed, detailKeys.filter(key => key !== 'title')), icon, name }
  }
  // ACP's catch-all kind is named only by its title.
  if (name === 'other' || name === 'tool') return { label: 'Tool', detail: title, icon: 'tool', name }
  return { label: name, detail: detailOf(parsed), icon: 'tool', name }
}

/**
 * Edzet's sub-agent and chat-thread tools: listing the providers a task can
 * go to, delegating a task, reading its status, cancelling it, and listing or
 * reading chat threads. They work on chats, never on a document, so they glow
 * and lock nothing.
 */
const orchestrationTool = /^edzet_(orchestrator_capabilities|delegate_task|task_status|task_cancel|list_chat_threads|read_chat_thread)$/

export function isOrchestrationTool(toolName: string): boolean {
  return orchestrationTool.test(toolName)
}

/** Ends native calls a provider never reported finished once their run is over. */
export function settleTools(activity: { kind: string; status?: string }[], completed: boolean) {
  for (const item of activity) {
    if (item.kind === 'tool' && item.status === 'Running') item.status = completed ? 'Done' : 'Failed'
  }
}

export type CallActivity = Extract<Activity, { kind: 'mcp' | 'tool' }>
export type ThinkingActivity = Extract<Activity, { kind: 'thinking' }>

/** A thought shares its row with the calls that follow it. Keep its source index for elapsed time. */
export type ActivityEntry =
  | { kind: 'group'; key: string; index: number; thought?: ThinkingActivity; calls: CallActivity[] }
  | { kind: 'agents'; key: string; tasks: Subagent[] }

// The server reserves delegate-<task UUID> before announcing the call.
// Only new tasks consume that UUID. A rejected call or an idempotent retry
// must never borrow another task's card, even while its event is in flight.
function delegationSlots(items: readonly Activity[], tasks: readonly Subagent[]) {
  const pending = new Map(tasks.map(task => [task.taskId, task]))
  const slots = new Map<number, Subagent>()
  const legacy = new Map<number, CallActivity>()
  const assign = (index: number, task: Subagent) => {
    slots.set(index, task)
    pending.delete(task.taskId)
  }
  if (!pending.size) return { slots, pending }
  items.forEach((item, index) => {
    if (item.kind !== 'mcp' || item.toolName !== 'edzet_delegate_task') return
    if (!item.callId.startsWith('delegate-')) {
      legacy.set(index, item)
      return
    }
    const task = pending.get(item.callId.slice('delegate-'.length))
    if (task) assign(index, task)
  })
  // Older activity has unrelated UUIDs. Prefer explicit matches before
  // pairing remaining successful calls with tasks in creation order.
  for (const [index, call] of legacy) {
    const args = parse(call.arguments)
    const available = [...pending.values()]
    const match = available.find(task => task.task && task.task === args.task)
      ?? available.find(task => task.title && task.title === args.title)
    if (match && (call.status !== 'Failed' || match.status === 'failed')) assign(index, match)
  }
  for (const [index, call] of legacy) {
    if (slots.has(index) || call.status === 'Failed') continue
    const next = pending.values().next().value
    if (next) assign(index, next)
  }
  return { slots, pending }
}

/** Matched calls are inspected in the child thread. Unmatched attempts remain ordinary calls. */
export function delegationFor(items: readonly Activity[], tasks: readonly Subagent[], taskId: string) {
  for (const [index, task] of delegationSlots(items, tasks).slots) {
    const item = items[index]
    if (task.taskId === taskId && item.kind === 'mcp') return item
  }
}

export function groupActivity(items: readonly Activity[], tasks: readonly Subagent[] = []): ActivityEntry[] {
  const entries: ActivityEntry[] = []
  const { slots, pending } = delegationSlots(items, tasks)
  function appendTask(task: Subagent) {
    const previous = entries.at(-1)
    if (previous?.kind === 'agents') previous.tasks.push(task)
    else entries.push({ kind: 'agents', key: 'task-' + task.taskId, tasks: [task] })
  }
  // A bounded snapshot may have lost its oldest delegations.
  for (const task of pending.values()) appendTask(task)
  items.forEach((item, index) => {
    const task = slots.get(index)
    if (task) return appendTask(task)
    const previous = entries.at(-1)
    if (item.kind === 'thinking') {
      entries.push({ kind: 'group', key: 'thinking-' + index, index, thought: item, calls: [] })
    } else if (previous?.kind === 'group') {
      previous.calls.push(item)
    } else {
      entries.push({ kind: 'group', key: 'group-' + index + '-' + item.callId, index, calls: [item] })
    }
  })
  return entries
}

/** Use only operation names, never document content or arbitrary arguments, for Edzet labels. */
export function actionLabel(call: CallActivity): string {
  if (call.kind === 'tool') return describeTool(call.toolName, call.arguments).label
  const name = call.toolName.trim()
  if (!name.startsWith('edzet_')) return name || 'Tool'
  if (name === 'edzet_edit_canvas') {
    const ops = parse(call.arguments).operations
    if (Array.isArray(ops) && ops.length === 1 && typeof ops[0]?.op === 'string') {
      const operation = ops[0].op
      if (/^(add_object|update_object|move_objects|delete_objects|add_stroke|erase_strokes|reorder_objects|connect|add_card)$/.test(operation)) {
        return humanize(operation)
      }
    }
  }
  return humanize(name.slice(6).replace(/^get_/, 'read_'))
}

function humanize(name: string) {
  return name.charAt(0).toUpperCase() + name.slice(1).replaceAll('_', ' ')
}

export function summarizeToolGroup(calls: readonly CallActivity[]) {
  const failed = calls.filter(call => call.status === 'Failed')
  const running = calls.filter(call => call.status === 'Running').length
  return { count: calls.length, running, failed }
}
