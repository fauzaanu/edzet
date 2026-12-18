import type { HarnessUsage } from '../api/ai'
import type { CreditBalanceDefinition } from './types'
import { providerQueryTimeout, quotaValue } from './providerBridge'

// Standalone credits live only as long as their plugin registration.
export const creditReports = $state<HarnessUsage[]>([])
const sources = new Map<string, () => void>()

export function refreshCredits() {
  for (const refresh of sources.values()) refresh()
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
      const { balance, permissionsUnavailable, unavailable } = quotaValue(value)
      generation++
      clearTimeout(timer)
      const report = { ...base, balance, permissionsUnavailable, unavailable, checkedAt: new Date().toISOString() }
      const index = creditReports.findIndex(item => item.harness === harness)
      if (index < 0) creditReports.push(report)
      else creditReports[index] = report
    }
    timer = setTimeout(() => publish({ unavailable: 'Request timed out.' }), providerQueryTimeout)
    Promise.resolve().then(read).then(publish).catch(() => publish({}))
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
