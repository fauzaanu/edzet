// Quota left per AI CLI, as each CLI reports it. Edzet never counts its
// own runs here: the CLIs own the quota.
import type { HarnessUsage, QuotaWindow } from '../api/ai'
// Pure: the provider list is passed in, so this stays loadable without Svelte.
type KnownProvider = { id: string; label: string }

/** The provider a quota report belongs to (`agy` reports for Antigravity), when it is in `providers`. */
export function usageHarness(entry: Pick<HarnessUsage, 'harness'>, providers: readonly KnownProvider[]): string | undefined {
  if (entry.harness === 'agy' || entry.harness === 'antigravity') return 'antigravity'
  return providers.find(item => item.id === entry.harness)?.id
}

/** The name a quota row shows: the CLI's short name, else the provider's own, else the report's label. */
export function usageName(entry: Pick<HarnessUsage, 'harness' | 'label'>, providers: readonly KnownProvider[]): string {
  const short: Record<string, string> = { codex: 'Codex', claude: 'Claude', agy: 'Antigravity', antigravity: 'Antigravity', grok: 'Grok' }
  return short[entry.harness] ?? providers.find(item => item.id === entry.harness)?.label ?? (entry.label || entry.harness)
}

export type QuotaTone = 'ok' | 'warning' | 'danger' | 'none'

/** Amber at 20% left or less, red at 5% left or less. */
export function quotaTone(left: number | null | undefined): QuotaTone {
  if (left == null) return 'none'
  if (left <= 5) return 'danger'
  if (left <= 20) return 'warning'
  return 'ok'
}

export const clampPercent = (value: number) => Math.round(Math.max(0, Math.min(100, value)))

/** Windows grouped by the models that share them, in CLI order. */
export function quotaGroups(entry: HarnessUsage): { group: string; windows: QuotaWindow[] }[] {
  const groups: { group: string; windows: QuotaWindow[] }[] = []
  for (const window of entry.quota ?? []) {
    const group = window.group ?? ''
    let found = groups.find(item => item.group === group)
    if (!found) groups.push(found = { group, windows: [] })
    found.windows.push(window)
  }
  return groups
}

/**
 * The window to show on one line: within each model group the window with the
 * least left limits it; across groups, the group with the most left is what a
 * writer can still use. Paused windows do not limit anything.
 */
export function bindingQuota(entry: HarnessUsage): QuotaWindow | undefined {
  let best: QuotaWindow | undefined
  for (const { windows } of quotaGroups(entry)) {
    const active = windows.filter(window => !window.paused)
    if (!active.length) continue
    const tightest = active.reduce((low, window) => window.leftPercent < low.leftPercent ? window : low)
    if (!best || tightest.leftPercent > best.leftPercent) best = tightest
  }
  return best ?? entry.quota?.[0]
}

/** "5h" → "5-hour", "7d" → "Weekly", anything else unchanged. */
export function periodName(period: string): string {
  if (period === '7d') return 'Weekly'
  if (period === '1d') return 'Daily'
  const match = /^(\d+)([mh])$/.exec(period)
  return match ? match[1] + (match[2] === 'h' ? '-hour' : '-minute') : period
}

/** Compact countdown such as "45m", "2h 5m" or "3d 4h"; empty when unknown. */
export function untilReset(resetAt: string | undefined, now: number): string {
  const at = resetAt ? Date.parse(resetAt) : NaN
  if (!Number.isFinite(at)) return ''
  const minutes = Math.max(0, Math.round((at - now) / 60_000))
  if (minutes < 60) return minutes + 'm'
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return hours + 'h ' + (minutes % 60) + 'm'
  return Math.floor(hours / 24) + 'd ' + (hours % 24) + 'h'
}

/** Preserve the provider's unit and keep zero distinct from a missing balance. */
export function usageBalance(entry: Pick<HarnessUsage, 'balance'>): string {
  const balance = entry.balance
  if (!balance || !Number.isFinite(balance.amount)) return ''
  if (balance.unit) return balance.amount.toLocaleString('en-US', { maximumFractionDigits: 6 }) + ' ' + balance.unit
  if (!balance.currency || !/^[A-Z]{3}$/.test(balance.currency)) return ''
  return new Intl.NumberFormat('en-US', { style: 'currency', currency: balance.currency }).format(balance.amount)
}

/** "Codex 5h: 63% left, resets in 2h 5m" style summary for titles and labels. */
export function quotaSummary(entry: HarnessUsage, now: number): string {
  const credit = usageBalance(entry) || (entry.permissionsUnavailable ? 'Permissions unavailable' : '')
  if (!entry.quota?.length) return credit || 'Unavailable' + (entry.unavailable ? ': ' + entry.unavailable : '')
  return [credit, ...entry.quota.map(window => {
    const reset = untilReset(window.resetAt, now)
    return (window.group ? window.group + ' ' : '') + window.period + ' '
      + (window.paused ? 'not in effect' : clampPercent(window.leftPercent) + '% left' + (reset ? ', resets in ' + reset : ''))
  })].filter(Boolean).join(' · ')
}
