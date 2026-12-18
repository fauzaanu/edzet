import assert from 'node:assert/strict'
import { test } from 'node:test'
import { manifest, startHarness } from './pluginHarness.mjs'

test('standalone credits respect chrome permission, refresh races and plugin cleanup', async t => {
  const h = await startHarness('credit-balance')
  t.after(async () => { await h.server.close(); delete globalThis.__creditAPI })
  const { creditReports, refreshCredits } = await h.load('/src/lib/plugins/credits.svelte.ts')
  h.sources.wallet = { 'index.js': 'export function activate(api) { globalThis.__creditAPI = api.ui }' }
  await h.use(manifest('wallet', { permissions: [] }))
  const source = { id: 'account', label: 'Account', read: () => ({ balance: { amount: 0, currency: 'usd' } }) }
  assert.throws(() => globalThis.__creditAPI.registerCreditBalance(source), /ui:chrome/)
  await h.use()
  await h.use(manifest('wallet', { permissions: ['ui:chrome'] }))
  let read = source.read
  const dispose = globalThis.__creditAPI.registerCreditBalance({ ...source, read: () => read() })
  const settle = () => new Promise(resolve => setImmediate(resolve))
  await settle()
  assert.equal(creditReports[0].harness, 'wallet:credit:account')
  assert.deepEqual(creditReports[0].balance, { amount: 0, currency: 'USD' })
  assert.throws(() => globalThis.__creditAPI.registerCreditBalance(source), /already registered/)
  read = () => ({ balance: { amount: 42, unit: 'points' } })
  refreshCredits()
  await settle()
  assert.deepEqual(creditReports[0].balance, { amount: 42, unit: 'points' })
  let finish
  read = () => new Promise(resolve => { finish = resolve })
  refreshCredits()
  await settle()
  read = () => ({ permissionsUnavailable: true })
  refreshCredits()
  await settle()
  finish(source.read())
  await settle()
  assert.equal(creditReports[0].permissionsUnavailable, true)
  assert.equal(creditReports[0].balance, undefined)
  dispose()
  assert.equal(creditReports.length, 0)
  globalThis.__creditAPI.registerCreditBalance(source)
  await settle()
  assert.equal(creditReports.length, 1)
  await h.use()
  assert.equal(creditReports.length, 0)
})
