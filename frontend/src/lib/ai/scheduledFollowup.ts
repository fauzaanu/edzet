export const SCHEDULE_RUN_NOTE = 'Runs when Edzet is open and this chat is idle.'

const UUID_PATTERN = '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}'
const UUID_PARENS_RE = new RegExp(
  `\\s*[\\(\\[]\\s*(?:(?:id|taskId|threadId|documentId|projectId|runId)\\s*[:=]\\s*)?${UUID_PATTERN}(?:\\s*,\\s*(?:(?:id|taskId|threadId|documentId|projectId|runId)\\s*[:=]\\s*)?${UUID_PATTERN})*\\s*[\\)\\]]`,
  'gi',
)

function normalizeLine(text: string | null | undefined): string {
  return (text ?? '').replace(/\s+/g, ' ').trim()
}

/**
 * Produces a concise single-line summary for the inline scheduled follow-up strip.
 * Prefers an explicit schedule title when it differs from the thread title;
 * otherwise collapses whitespace and strips noisy UUID parentheticals from task.
 */
export function formatFollowupSummary(
  schedule: { title?: string | null; task: string },
  threadTitle?: string | null,
): string {
  const title = normalizeLine(schedule.title)
  const parentTitle = normalizeLine(threadTitle)
  if (title && title !== parentTitle) return title

  const normalizedTask = normalizeLine(schedule.task)
  if (!normalizedTask) return ''

  const cleaned = normalizeLine(normalizedTask.replace(UUID_PARENS_RE, ''))
  return cleaned || normalizedTask
}

/**
 * Formats a schedule due timestamp concisely without seconds.
 */
export function formatFollowupTime(dueAt: string, locale?: string): string {
  const date = new Date(dueAt)
  if (Number.isNaN(date.getTime())) return dueAt
  return date.toLocaleString(locale, {
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
  })
}

/**
 * Formats the full hover tooltip for a scheduled follow-up header/time.
 */
export function formatFollowupTimeTitle(dueAt: string, locale?: string): string {
  const date = new Date(dueAt)
  if (Number.isNaN(date.getTime())) return `${dueAt} — ${SCHEDULE_RUN_NOTE}`
  return `${date.toLocaleString(locale)} — ${SCHEDULE_RUN_NOTE}`
}
