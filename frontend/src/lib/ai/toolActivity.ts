/**
 * Describes a provider's own tool call (web search, URL fetch, command, file
 * read or edit, subagent, other MCP servers) for the chat activity row.
 * Edzet's own MCP calls keep their exact `edzet_*` names and are never described.
 * Also folds a burst of calls into one collapsed row.
 */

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

/** One rendered row of a run's activity. `index` is the item's place in the original list. */
export type ActivityEntry =
  | { kind: 'thinking'; key: string; index: number; item: ThinkingActivity }
  | { kind: 'call'; key: string; index: number; item: CallActivity }
  | { kind: 'group'; key: string; calls: CallActivity[] }

/**
 * Folds consecutive tool calls into groups; thinking splits a burst. Keys come
 * from where a row starts, so a live group keeps its key as calls are appended.
 */
export function groupActivity(items: readonly Activity[]): ActivityEntry[] {
  const entries: ActivityEntry[] = []
  let burst: CallActivity[] = []
  let start = 0
  const flush = () => {
    if (burst.length === 1) entries.push({ kind: 'call', key: `call-${start}-${burst[0].callId}`, index: start, item: burst[0] })
    else if (burst.length) entries.push({ kind: 'group', key: `group-${start}-${burst[0].callId}`, calls: burst })
    burst = []
  }
  items.forEach((item, index) => {
    if (item.kind === 'thinking') {
      flush()
      entries.push({ kind: 'thinking', key: `thinking-${index}`, index, item })
      return
    }
    if (!burst.length) start = index
    burst.push(item)
  })
  flush()
  return entries
}

export interface ToolGroupSummary {
  count: number
  /** Short English label, at most three words. */
  label: string
  status: CallActivity['status']
  failedCount: number
  runningCount: number
  /** The running call's name, else the distinct names in the group. */
  detail: string
}

function callName(call: CallActivity): string {
  return call.kind === 'tool' ? describeTool(call.toolName, call.arguments).label : call.toolName
}

export function summarizeToolGroup(calls: readonly CallActivity[]): ToolGroupSummary {
  const running = calls.filter(call => call.status === 'Running')
  const failedCount = calls.filter(call => call.status === 'Failed').length
  const active = running.at(-1)
  return {
    count: calls.length,
    label: `${calls.length} tool calls`,
    status: active ? 'Running' : failedCount ? 'Failed' : 'Done',
    failedCount,
    runningCount: running.length,
    detail: active ? callName(active) : [...new Set(calls.map(callName))].join(', '),
  }
}
