// Headless checks of the update rules, store transitions and views.
// Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server, state, Updates, render, UpdateSettings, UpdateButton, ReleaseDetails
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-updater', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)), configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  const load = path => server.ssrLoadModule(path)
  state = await load('/src/lib/updater/state.ts')
  ;({ Updates } = await load('/src/lib/updater/store.svelte.ts'))
  ;({ render } = await load('svelte/server'))
  UpdateSettings = (await load('/src/lib/updater/UpdateSettings.svelte')).default
  UpdateButton = (await load('/src/lib/updater/UpdateButton.svelte')).default
  ReleaseDetails = (await load('/src/lib/updater/ReleaseDetails.svelte')).default
})
after(async () => { await server?.close() })

const check = (over = {}) => ({
  currentVersion: '0.1.0', latestVersion: '0.2.0', updateAvailable: true, releaseName: 'Edzet 0.2.0',
  releaseNotes: '## Changes\n\n<script>alert(1)</script> and [bad](javascript:alert(1))', releaseUrl: 'https://github.com/fauzaanu/edzet/releases/tag/v0.2.0',
  publishedAt: '2026-12-01T00:00:00Z', assetName: 'Edzet-macos-arm64.zip', assetSize: 20 * 1024 * 1024,
  checkedAt: '2026-12-08T00:00:00Z', error: '', ...over,
})
const status = (phase, over = {}) => ({
  state: phase, currentVersion: '0.1.0', repository: 'fauzaanu/edzet', error: '', installable: true, installNote: '', autoCheck: true,
  progress: { stage: phase, downloadedBytes: 0, totalBytes: 0, percent: 0 }, lastCheck: null, ...over,
})

function fake(initial = status('idle')) {
  const api = {
    current: initial, calls: [], listener: undefined, found: check(),
    async status() { return api.current },
    async check() {
      api.calls.push('check')
      api.current = status(api.found.error ? 'error' : api.found.updateAvailable ? 'available' : 'up_to_date',
        { lastCheck: api.found, error: api.found.error, autoCheck: api.current.autoCheck })
      return api.found
    },
    async install() { api.calls.push('install'); return api.current = status('downloading', { lastCheck: api.found }) },
    async cancel() { api.calls.push('cancel') },
    async restart() { api.calls.push('restart') },
    onProgress(listener) { api.listener = listener; return () => { api.listener = undefined } },
    async openURL(url) { api.calls.push('open ' + url) },
  }
  const host = { saved: true, async beforeRestart() { return host.saved }, message: cause => cause.message }
  return { api, host, updates: new Updates(api, host) }
}
const tick = () => new Promise(resolve => setTimeout(resolve, 10))

test('start checks quietly only when auto-check is on', async () => {
  const on = fake()
  const stop = on.updates.start(0)
  await tick()
  assert.deepEqual(on.api.calls, ['check'])
  assert.equal(on.updates.visible, true)
  assert.equal(on.updates.modalOpen, false, 'no popup')
  stop()
  assert.equal(on.api.listener, undefined)

  const off = fake(status('idle', { autoCheck: false }))
  off.updates.start(0)
  await tick()
  assert.deepEqual(off.api.calls, [])

  const offline = fake()
  offline.api.found = check({ updateAvailable: false, latestVersion: '', error: 'could not reach GitHub' })
  offline.updates.start(0)
  await tick()
  assert.equal(offline.updates.visible, false)
  assert.equal(offline.updates.modalOpen, false)
  assert.equal(offline.updates.failure, '')
})

test('install follows progress to restart, which waits for a save', async () => {
  const { api, host, updates } = fake()
  const stop = updates.start(60_000)
  await updates.check()
  await updates.install()
  api.listener({ stage: 'downloading', downloadedBytes: 5 * 1024 * 1024, totalBytes: 20 * 1024 * 1024, percent: 25 })
  assert.equal(updates.status.progress.percent, 25)
  assert.equal(state.progressText(updates.status), '5.0 MB / 20.0 MB')
  await updates.check()
  assert.deepEqual(api.calls, ['check', 'install'], 'no check while installing')
  api.current = status('ready_to_restart', { lastCheck: api.found })
  api.listener({ stage: 'ready_to_restart', downloadedBytes: 1, totalBytes: 1, percent: 100 })
  await tick()
  assert.equal(state.phaseOf(updates.status), 'ready_to_restart')
  host.saved = false
  await updates.restart()
  assert.ok(!api.calls.includes('restart'))
  assert.match(updates.failure, /Save your document/)
  host.saved = true
  await updates.restart()
  assert.equal(api.calls.at(-1), 'restart')
  stop()
})

test('later and skip hide the offer, and a refused install explains', async () => {
  const { api, updates } = fake()
  await updates.check()
  updates.open()
  updates.later()
  assert.equal(updates.visible, false)
  assert.equal(updates.modalOpen, false)
  await updates.check()
  assert.equal(updates.visible, true, 'a manual check brings it back')
  updates.skip()
  await updates.check()
  assert.equal(updates.visible, false, 'skipped stays hidden')
  assert.equal(state.showTrigger(status('available', { lastCheck: check({ latestVersion: '0.3.0' }) }), '0.2.0', ''), true)
  api.install = async () => { throw new Error('read-only folder') }
  await updates.install()
  assert.equal(updates.failure, 'read-only folder')
  updates.viewRelease()
  assert.equal(api.calls.at(-1), 'open ' + api.found.releaseUrl)
})

test('rules say when installing is possible', () => {
  const available = status('available', { lastCheck: check() })
  assert.equal(state.canInstall(available), true)
  assert.equal(state.canInstall({ ...available, installable: false }), false)
  assert.equal(state.canInstall(status('available', { lastCheck: check({ assetName: '' }) })), false)
  assert.equal(state.canInstall(status('downloading', { lastCheck: check() })), false)
  assert.match(state.blockedNote({ ...available, installable: false, installNote: 'development build' }), /development/)
  assert.match(state.statusText(status('up_to_date')), /up to date/)
  assert.equal(state.statusText(null), 'Not checked yet.')
})

const labels = html => [...html.matchAll(/<button[^>]*>([\s\S]*?)<\/button>/g)]
  .map(match => match[1].replace(/<!--[\s\S]*?-->|<[^>]*>/g, '').trim()).filter(Boolean)

test('settings render version, notes safely and short labels', () => {
  const { updates } = fake()
  updates.status = status('available', { lastCheck: check() })
  const html = render(UpdateSettings, { props: { updates, autoCheck: true, ontoggle() {} } }).body
  for (const text of ['v0.1.0', 'fauzaanu/edzet', 'Auto-check', 'Edzet 0.2.0', 'Changes', 'role="switch"']) assert.ok(html.includes(text), text)
  assert.ok(!html.includes('<script>alert'), 'release HTML is escaped')
  assert.ok(!html.includes('href="javascript'), 'unsafe links are dropped')
  const buttons = labels(html)
  assert.deepEqual(buttons, ['Check now', 'View release', 'Install update'])
  for (const label of buttons) assert.ok(label.split(/\s+/).length <= 3, label)

  updates.status = status('ready_to_restart', { lastCheck: check() })
  assert.ok(labels(render(UpdateSettings, { props: { updates, autoCheck: false, ontoggle() {} } }).body).includes('Restart now'))

  updates.status = status('downloading', { lastCheck: check(), progress: { stage: 'downloading', downloadedBytes: 1048576, totalBytes: 2097152, percent: 50 } })
  const downloading = render(ReleaseDetails, { props: { updates } }).body
  assert.ok(downloading.includes('<progress') && downloading.includes('1.0 MB / 2.0 MB'))
})

test('the masthead button exists only with something to say', () => {
  const { updates } = fake()
  updates.status = status('up_to_date', { lastCheck: check({ updateAvailable: false }) })
  assert.ok(!render(UpdateButton, { props: { updates } }).body.includes('<button'))
  updates.status = status('available', { lastCheck: check() })
  const html = render(UpdateButton, { props: { updates } }).body
  assert.ok(html.includes('aria-label="Version 0.2.0 is available"') && html.includes('Update'))
})
