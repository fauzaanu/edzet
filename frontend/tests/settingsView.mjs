// From frontend, with playwright-core on NODE_PATH, run node --test tests/settingsView.mjs.
// Exercise the real lazy shell and Svelte effects with the desktop test transport.
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const { chromium } = createRequire(import.meta.url)('playwright-core')

test('Settings keeps the requested plugin and tab, follows Appearance, and dismisses one layer at a time', async t => {
  const bindings = resolve('bindings/edzet/internal/desktop')
  const methods = {}
  for (const file of readdirSync(bindings).filter(name => name.endsWith('service.ts'))) {
    const source = readFileSync(resolve(bindings, file), 'utf8')
    for (const [, name, id] of source.matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) methods[id] = name
  }
  const server = await createServer({
    configFile: false, cacheDir: resolve('node_modules/.vite-settings'), logLevel: 'silent',
    define: { __EDZET_VERSION__: '"test"', __METHODS__: JSON.stringify(methods) },
    server: { host: '127.0.0.1', port: 0, hmr: false },
    plugins: [svelte(), {
      name: 'settings-test-bindings', enforce: 'pre',
      resolveId(id) {
        if (id.endsWith('/core/capability')) return resolve('tests/remote/fixture.js')
      },
    }],
  })
  t.after(() => server.close())
  await server.listen()
  const browser = await chromium.launch({ headless: true })
  t.after(() => browser.close())
  const page = await browser.newPage({ viewport: { width: 1500, height: 800 }, reducedMotion: 'reduce' })
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
  await page.addInitScript(() => {
    window.fixture = { projectId: 'notes', projectName: 'Notes', files: [] }
    window.ack = () => {}
  })
  await page.goto(origin)
  await page.waitForFunction(async () => {
    const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
    return studio.projectId && !studio.loading && !studio.switching
  })
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    const settingsSchema = [{ key: 'title', label: 'Title', type: 'string' }]
    plugins.list = ['notes', 'research', 'browser'].map(id => ({ id, name: id, enabled: true, settingsSchema }))
    plugins.settingsTabs = [{ pluginId: 'notes', key: 'notes:settings:sync', id: 'sync', title: 'Sync' }]
    plugins.openPluginSettings('research')
  })
  const picker = page.locator('.plugin-choice select')
  await page.locator('[data-plugin-settings="research"]').waitFor()
  assert.equal(await picker.inputValue(), 'research')
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    plugins.openPluginSettings('notes', 'sync')
  })
  await page.getByRole('tab', { name: 'Sync', selected: true }).waitFor()
  assert.equal(await picker.inputValue(), 'notes')
  assert.equal(await page.locator('dialog[open]').count(), 0)

  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    plugins.openPluginSettings('browser')
  })
  await page.locator('[data-browser-settings]').waitFor()
  await page.getByRole('button', { name: 'Connect phone', exact: true }).click()
  await page.getByRole('tab', { name: 'Phone', selected: true }).waitFor()
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('edzet:browser-command', { detail: { action: 'open-settings' } })))
  await page.locator('[data-browser-settings]').waitFor()
  const composer = page.locator('textarea:not([disabled])').first()
  await composer.focus()
  await page.evaluate(async () => (await import('/src/lib/studioView.ts')).openAppearance('notes-width'))
  assert.ok(await composer.evaluate(el => el === document.activeElement))
  assert.ok(await page.locator('[data-preference="notes-width"].focused').isVisible())
  await page.evaluate(async () => (await import('/src/lib/studioView.ts')).closeAppearance())
  await page.locator('[data-browser-settings]').waitFor()

  await page.getByRole('tab', { name: 'Browser', selected: true }).press('Home')
  await page.getByRole('tab', { name: 'Appearance', selected: true }).waitFor()
  const search = page.getByRole('searchbox', { name: 'Search all controls' })
  await search.fill('document-width')
  await search.dispatchEvent('keydown', { key: 'Escape', isComposing: true })
  assert.equal(await search.inputValue(), 'document-width')
  await search.press('Escape')
  assert.equal(await search.inputValue(), '')
  await search.press('Escape')
  await page.locator('.settings-view').waitFor({ state: 'detached' })
  assert.equal(await page.evaluate(() => document.activeElement.id), 'settings-toggle')

  // The compact composer can cover Settings. Navigation must reveal the
  // marketplace and leave the Chat session mounted behind the closed rail.
  await page.setViewportSize({ width: 640, height: 800 })
  await page.locator('.chat-sidebar.overlay').waitFor({ state: 'attached' })
  const chat = page.locator('#chat-toggle')
  if (await chat.getAttribute('aria-pressed') !== 'true') await chat.click()
  await page.locator('.chat-sidebar.open.overlay').waitFor()
  await page.locator('.options-trigger, .skills-trigger').first().click()
  await page.getByRole('button', { name: 'Manage & Discover Skills' }).click()
  await page.getByRole('heading', { name: 'Discover Skills' }).waitFor()
  assert.equal(await page.locator('.chat-sidebar.open.overlay').count(), 0)
  if (process.env.EDZET_SKILL_SCREENSHOTS) {
    await page.screenshot({ path: resolve('../agentdocs/issue-153/compact-navigation.png'), animations: 'disabled' })
  }
})
