import type { HarnessUsage } from '../api/ai'
import type { CreditBalanceDefinition } from './types'
import { providerQueryTimeout, quotaValue } from './providerBridge'

// Standalone credits live only as long as their plugin registration.
export const creditReports = $state<HarnessUsage[]>([])
const sources = new Map<string, () => void>()

export function refreshCredits() {
  for (const refresh of sources.values()) refresh()
}

const SECRET_PATTERNS = [
  /\bbearer[ \t]+[a-z0-9._~+/-]+=*/gi,
  /\b(?:sk|pk|rk|ak|ghp|gho|ghu|ghs|glpat|xox[baprs])-[a-z0-9._-]{8,}/gi,
  /\b((?:api[_-]?key|access[_-]?token|refresh[_-]?token|auth[_-]?token|secret|password|authorization)\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^\s,;}\]]+)/gi,
]

function scrubCreditText(raw: string | undefined): string | undefined {
  if (!raw) return raw
  let out = raw
  out = out.replace(SECRET_PATTERNS[0], 'Bearer [redacted]')
  out = out.replace(SECRET_PATTERNS[1], '[redacted]')
  out = out.replace(SECRET_PATTERNS[2], '$1[redacted]')
  return out
}

export function registerCreditBalance(harness: string, label: string, read: CreditBalanceDefinition['read']) {
  if (sources.has(harness)) throw new Error(harness + ' is already registered.')
  const base = { harness, label, available: true, quota: [], plan: '' }
  let timer: ReturnType<typeof setTimeout> | undefined
  let generation = 0

  function refresh() {
    const current = ++generation
    clearTimeout(timer)
    function publish(value: unknown) {
      if (current !== generation) return
      const parsed = quotaValue(value)
      const balance = parsed.balance
        ? { ...parsed.balance, ...(parsed.balance.unit ? { unit: scrubCreditText(parsed.balance.unit) } : {}) }
        : undefined
      const unavailable = scrubCreditText(parsed.unavailable)
      generation++
      clearTimeout(timer)
      const report = {
        ...base,
        balance,
        permissionsUnavailable: parsed.permissionsUnavailable,
        unavailable,
        checkedAt: new Date().toISOString(),
      }
      const index = creditReports.findIndex(item => item.harness === harness)
      if (index < 0) creditReports.push(report)
      else creditReports[index] = report
    }
    timer = setTimeout(() => publish({ unavailable: 'Request timed out.' }), providerQueryTimeout)
    Promise.resolve().then(read).then(publish).catch(() => publish({ unavailable: 'Could not read balance.' }))
  }

  sources.set(harness, refresh)
  refresh()
  return () => {
    generation++
    clearTimeout(timer)
    sources.delete(harness)
    const index = creditReports.findIndex(item => item.harness === harness)
    if (index >= 0) creditReports.splice(index, 1)
  }
}
