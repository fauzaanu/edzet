// Sidebar quota lines show what each AI CLI reports as left, never run counts.
// Run with: npm test
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { bindingQuota, periodName, quotaGroups, quotaSummary, quotaTone, untilReset, usageBalance, usageHarness, usageName } from '../src/lib/ai/quota.ts'

const agy = {
  harness: 'agy', label: 'Antigravity', available: true, plan: 'Local CLI', checkedAt: '',
  quota: [
    { group: 'Gemini Models', period: '5h', leftPercent: 91, resetAt: '2026-12-07T22:37:09Z' },
    { group: 'Gemini Models', period: '7d', leftPercent: 37, resetAt: '2026-12-12T22:39:10Z' },
    { group: 'Claude and GPT models', period: '5h', leftPercent: 100, paused: true },
    { group: 'Claude and GPT models', period: '7d', leftPercent: 0, resetAt: '2026-12-10T23:16:07Z' },
  ],
}

test('the line shows the tightest window of the most usable model group', () => {
  assert.deepEqual(bindingQuota(agy), agy.quota[1])
  const codex = { ...agy, group: undefined, quota: [{ period: '5h', leftPercent: 12 }, { period: '7d', leftPercent: 60 }] }
  assert.equal(bindingQuota(codex).period, '5h')
  assert.equal(bindingQuota({ ...agy, quota: [] }), undefined)
  assert.deepEqual(quotaGroups(agy).map(item => item.group), ['Gemini Models', 'Claude and GPT models'])
})

test('tone follows quota left', () => {
  assert.equal(quotaTone(undefined), 'none')
  assert.equal(quotaTone(50), 'ok')
  assert.equal(quotaTone(20), 'warning')
  assert.equal(quotaTone(5), 'danger')
})

test('labels and summaries speak in quota left', () => {
  assert.equal(periodName('5h'), '5-hour')
  assert.equal(periodName('7d'), 'Weekly')
  const now = Date.parse('2026-12-07T20:00:00Z')
  assert.equal(untilReset('2026-12-07T22:37:09Z', now), '2h 37m')
  assert.equal(untilReset(undefined, now), '')
  const summary = quotaSummary(agy, now)
  assert.match(summary, /Gemini Models 5h 91% left, resets in 2h 37m/)
  assert.match(summary, /Claude and GPT models 5h not in effect/)
  assert.doesNotMatch(summary, /run/)
  assert.equal(quotaSummary({ ...agy, quota: [], unavailable: 'No source.' }, now), 'Unavailable: No source.')
})

test('usage distinguishes credit, permissions and quota windows', () => {
  const entry = { balance: { amount: 0, currency: 'USD' } }
  assert.equal(usageBalance(entry), '$0.00')
  assert.equal(usageBalance({ balance: { amount: 1250.5, unit: 'credits' } }), '1,250.5 credits')
  assert.equal(usageBalance({ balance: { amount: 0, unit: 'minutes' } }), '0 minutes')
  assert.equal(usageBalance({ balance: { amount: -3, currency: 'EUR' } }), '-€3.00')
  assert.equal(usageBalance({ balance: { amount: Infinity, currency: 'USD' } }), '')
  assert.equal(quotaSummary({ permissionsUnavailable: true }, 0), 'Permissions unavailable')
  assert.equal(quotaSummary({ ...entry, quota: [{ period: '5h', leftPercent: 30 }] }, 0), '$0.00 · 5h 30% left')
})

test('usageHarness and usageName support native Grok Build', () => {
  const list = [
    { id: 'antigravity', label: 'Antigravity' },
    { id: 'codex', label: 'Codex' },
    { id: 'claude', label: 'Claude Code' },
    { id: 'grok', label: 'Grok Build' },
  ]
  assert.equal(usageHarness({ harness: 'grok' }, list), 'grok')
  assert.equal(usageName({ harness: 'grok', label: 'Grok Build' }, list), 'Grok')
})
