// Pure helpers for showing sub-agent tasks: status in words and an icon key
// (never a coloured dot), ordering, grouping by the turn that started them and
// the model behind an inline card. The module imports nothing at run time, so
// tests load it headlessly.

import type { Subagent } from '../../../bindings/edzet/internal/chat/models'

export type SubagentStatus = 'queued' | 'running' | 'done' | 'failed' | 'cancelled'
/** Lucide icons by key: Clock, Loader, Check, CircleX and Ban. */
export type SubagentStatusIcon = 'clock' | 'loader' | 'check' | 'circle-x' | 'ban'
export type SubagentRoleIcon = 'bot' | 'search' | 'clipboard-check' | 'image'
export type SubagentTone = 'neutral' | 'working' | 'success' | 'danger'

type StatusSource = Pick<Subagent, 'status'>

/** An unknown status reads as queued while unfinished and as failed once it has an end. */
export function subagentStatus(task: StatusSource & Partial<Pick<Subagent, 'finishedAt'>>): SubagentStatus {
  switch (task.status) {
    case 'queued': case 'running': case 'done': case 'failed': case 'cancelled': return task.status
    case 'completed': return 'done'
    default: return task.finishedAt ? 'failed' : 'queued'
  }
}

const labels: Record<SubagentStatus, string> = {
  queued: 'Queued', running: 'Running', done: 'Done', failed: 'Failed', cancelled: 'Cancelled',
}
const icons: Record<SubagentStatus, SubagentStatusIcon> = {
  queued: 'clock', running: 'loader', done: 'check', failed: 'circle-x', cancelled: 'ban',
}
const tones: Record<SubagentStatus, SubagentTone> = {
  queued: 'neutral', running: 'working', done: 'success', failed: 'danger', cancelled: 'neutral',
}

export function statusLabel(task: StatusSource): string {
  return labels[subagentStatus(task)]
}

export function statusIcon(task: StatusSource): SubagentStatusIcon {
  return icons[subagentStatus(task)]
}

/** Queued or running: the task can still be cancelled and its thread may stream. */
export function isLive(task: StatusSource): boolean {
  const status = subagentStatus(task)
  return status === 'queued' || status === 'running'
}

const roles: Record<string, { label: string; icon: SubagentRoleIcon }> = {
  general: { label: 'General', icon: 'bot' },
  research: { label: 'Research', icon: 'search' },
  review: { label: 'Review', icon: 'clipboard-check' },
  image: { label: 'Image', icon: 'image' },
}

export function roleLabel(role: string): string {
  return (roles[role] ?? roles.general).label
}

export function roleIcon(role: string): SubagentRoleIcon {
  return (roles[role] ?? roles.general).icon
}

/** Whether the chat that started a finished task has been given its result. */
export function deliveryLabel(task: Pick<Subagent, 'status' | 'delivered'>): string {
  if (isLive(task)) return ''
  return task.delivered ? 'Result delivered' : 'Result waiting'
}

const time = (value: string | undefined) => {
  const parsed = value ? Date.parse(value) : NaN
  return Number.isFinite(parsed) ? parsed : 0
}

/** Oldest first, in the order the tasks were started; ties keep a stable order by id. */
export function orderSubagents<T extends Pick<Subagent, 'taskId' | 'createdAt'>>(tasks: readonly T[]): T[] {
  return [...tasks].sort((a, b) => time(a.createdAt) - time(b.createdAt) || (a.taskId < b.taskId ? -1 : a.taskId > b.taskId ? 1 : 0))
}

/** Tasks by the parent run (the assistant turn) that started them, each group in start order. */
export function groupByParentRun<T extends Pick<Subagent, 'taskId' | 'createdAt' | 'parentRunId'>>(
  tasks: readonly T[],
): Map<string, T[]> {
  const groups = new Map<string, T[]>()
  for (const task of orderSubagents(tasks)) {
    const group = groups.get(task.parentRunId)
    if (group) group.push(task)
    else groups.set(task.parentRunId, [task])
  }
  return groups
}

/** Adds or replaces one task by id, keeping start order. A stale event never replaces a finished task or clears a pending cancel request. */
export function upsertSubagent<T extends Pick<Subagent, 'taskId' | 'createdAt' | 'status'> & Partial<Pick<Subagent, 'delivered' | 'cancelledBy'>>>(tasks: readonly T[], next: T): T[] {
  const known = tasks.find(task => task.taskId === next.taskId)
  if (known && ((!isLive(known) && isLive(next)) || (known.status === 'running' && next.status === 'queued')
    || (known.delivered && !next.delivered))) return [...tasks]
  const merged = known && isLive(known) && isLive(next) && known.cancelledBy && !next.cancelledBy
    ? { ...next, cancelledBy: known.cancelledBy }
    : next
  return orderSubagents([...tasks.filter(task => task.taskId !== next.taskId), merged])
}

const clip = (text: string, limit: number) => {
  const line = text.replace(/\s+/g, ' ').trim()
  const runes = Array.from(line)
  return runes.length > limit ? runes.slice(0, limit).join('').trimEnd() + '…' : line
}

/** What an inline sub-agent card shows. */
export interface SubagentCardModel {
  taskId: string
  childThreadId: string
  /** The task's title, or the start of its prompt. May be in any script. */
  title: string
  harness: string
  /** The model id, empty for the provider's default. */
  model: string
  role: string
  roleLabel: string
  roleIcon: SubagentRoleIcon
  status: SubagentStatus
  statusLabel: string
  statusIcon: SubagentStatusIcon
  tone: SubagentTone
  live: boolean
  /** The error of a failed task, else the start of its result. */
  detail: string
  detailKind: 'error' | 'summary' | 'none'
  canCancel: boolean
  cancelling: boolean
  canOpen: boolean
}

export function subagentCard(task: Subagent): SubagentCardModel {
  const status = subagentStatus(task)
  const live = isLive(task)
  const error = status === 'failed' ? clip(task.error ?? '', 240) : ''
  const summary = live ? '' : clip(task.summary ?? '', 240)
  return {
    taskId: task.taskId,
    childThreadId: task.childThreadId,
    title: clip(task.title ?? '', 120) || clip(task.task ?? '', 120) || 'Sub-agent task',
    harness: task.harness,
    model: task.model ?? '',
    role: task.role,
    roleLabel: roleLabel(task.role),
    roleIcon: roleIcon(task.role),
    status,
    statusLabel: labels[status],
    statusIcon: icons[status],
    tone: tones[status],
    live,
    detail: error || summary,
    detailKind: error ? 'error' : summary ? 'summary' : 'none',
    canCancel: live,
    cancelling: live && Boolean(task.cancelledBy),
    canOpen: !!task.childThreadId,
  }
}
