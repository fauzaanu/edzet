// From frontend, with playwright-core on NODE_PATH, run node --test tests/settingsView.mjs.
// Exercise the real lazy shell and Svelte effects with the desktop test transport.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'
import { assertRowSpacing } from './rowSpacing.mjs'

const { chromium } = createRequire(import.meta.url)('playwright-core')

test('Plugins follows settings deep links and Settings dismisses one layer at a time', async t => {
  const root = fileURLToPath(new URL('..', import.meta.url))
  const server = await createServer({
    root,
    configFile: false, cacheDir: resolve(root, 'node_modules/.vite-settings'), logLevel: 'silent',
    define: { __EDZET_VERSION__: '"test"' },
    server: { host: '127.0.0.1', port: 0, hmr: false },
    plugins: [svelte(), {
      name: 'settings-test-bindings', enforce: 'pre',
      resolveId(id) {
        if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability') return resolve(root, 'tests/remote/fixture.js')
      },
    }],
  })
  t.after(() => server.close())
  await server.listen()
  const browser = await chromium.launch({ headless: true })
  t.after(() => browser.close())
  const page = await browser.newPage({ viewport: { width: 1820, height: 800 }, reducedMotion: 'reduce' })
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
  await page.addInitScript(() => {
    const files = ['Field notes', 'ދިވެހި ލިޔުން'].map((title, i) => ({
      id: 'note-' + i, projectId: 'notes', title, kind: 'note', direction: 'auto', body: '', version: 1,
      updatedAt: '2026-12-24T01:00:00Z',
    }))
    window.fixture = { projectId: 'notes', projectName: 'Notes', files }
    window.ack = () => {}
  })
  await page.goto(origin)
  await page.waitForFunction(async () => {
    const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
    return studio.projectId && !studio.loading && !studio.switching
  })
  const files = page.locator('.ft-item[data-document]')
  await files.first().click()
  await page.locator('.ft-row.current').waitFor()
  const rows = page.locator('.ft-row.file-card')
  const original = await assertRowSpacing(rows, 'Project files')
  await files.nth(1).click()
  await rows.nth(1).locator('[aria-current="page"]').waitFor()
  assert.deepEqual(await assertRowSpacing(rows, 'Project files'), original, 'Selecting a file moved the rows')
  await files.nth(1).click({ button: 'right' })
  await assertRowSpacing(page.locator('.context-menu > [role="menuitem"]'), 'Context menu')
  await page.keyboard.press('Escape')
  await assertRowSpacing(page.locator('.masthead.docked .context-tools > button:visible'), 'Contextual tools')
  await assertRowSpacing(page.locator('.left-rail > .rail-button:visible'), 'Left rail')
  await assertRowSpacing(page.locator('.right-rail > .rail-button:visible'), 'Right rail')
  await page.getByRole('button', { name: 'Files view' }).click()
  await assertRowSpacing(page.locator('.ft-menu-row[aria-pressed]'), 'Files view')
  await page.keyboard.press('Escape')
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    const settingsSchema = [{ key: 'title', label: 'Title', type: 'string' }]
    window.fixture.plugins = ['notes', 'research', 'browser', 'recorder'].map(id => ({
      id, name: id, enabled: id !== 'recorder', source: 'bundled', settingsSchema: ['browser', 'recorder'].includes(id) ? [] : settingsSchema,
    }))
    await plugins.sync()
    plugins.settingsTabs = [{ pluginId: 'notes', key: 'notes:settings:sync', id: 'sync', title: 'Sync' }]
    plugins.openPluginSettings('research')
  })
  const detail = page.locator('.plugins-view .plugin-detail')
  await page.locator('[data-plugin-settings="research"]').waitFor()
  assert.equal(await detail.locator('h2').first().textContent(), 'research')
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    plugins.openPluginSettings('notes', 'sync')
  })
  await page.getByRole('tab', { name: 'Sync', selected: true }).waitFor()
  assert.equal(await detail.locator('h2').first().textContent(), 'notes')
  assert.equal(await page.locator('dialog[open]').count(), 0)

  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    plugins.openPluginSettings('browser')
  })
  await page.locator('[data-browser-settings]').waitFor()
  await detail.getByRole('button', { name: 'Back to Plugins' }).click()
  assert.equal(await page.locator('.plugins-view .row').count(), 4)
  await page.locator('.left-rail .rail-toggle').click()
  assert.equal((await page.locator('.plugins-view .studio-header').boundingBox()).y, 0)
  assert.equal(await page.locator('.masthead, .masthead-lead, [data-dock="files"]').count(), 0)
  await page.locator('.left-rail .rail-toggle').click()
  await page.getByRole('button', { name: 'recorder settings' }).click()
  await detail.getByText('Enable recorder to configure it.').waitFor()
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    window.fixture.plugins.find(plugin => plugin.id === 'recorder').enabled = true
    await plugins.sync()
  })
  await detail.getByRole('switch', { name: 'Desktop / App Audio' }).waitFor()
  assert.equal(await detail.getByRole('button', { name: /Start Recording/ }).count(), 0)
  await page.keyboard.press('Escape')
  await detail.waitFor({ state: 'detached' })
  await page.getByRole('button', { name: 'research settings' }).click()
  await detail.locator('[data-plugin-settings="research"]').waitFor()
  assert.equal((await page.locator('.plugins-view .studio-header').boundingBox()).height, 44)
  await page.locator('.left-rail #controls-toggle').click()
  await page.locator('[data-controls-panel] button').filter({ hasText: 'Phone' }).click()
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

  await page.locator('[data-controls-panel] button').filter({ hasText: 'Phone' }).click()
  await page.getByRole('tab', { name: 'Phone', selected: true }).press('Home')
  assert.equal((await page.locator('.settings-view .studio-header').boundingBox()).height, 44)
  assert.equal(await page.getByRole('tab', { name: /Plugins|Browser/ }).count(), 0)
  await page.getByRole('tab', { name: 'Appearance', selected: true }).waitFor()
  await assertRowSpacing(page.locator('.nav-row'), 'Settings')
  const search = page.getByRole('searchbox', { name: 'Search all controls' })
  await search.fill('document-width')
  await search.dispatchEvent('keydown', { key: 'Escape', isComposing: true })
  assert.equal(await search.inputValue(), 'document-width')
  await search.press('Escape')
  assert.equal(await search.inputValue(), '')
  await search.press('Escape')
  await page.locator('.settings-view').waitFor({ state: 'detached' })
  assert.equal(await page.evaluate(() => document.activeElement.id), 'settings-toggle')
  assert.deepEqual(errors, [])

  // The compact composer opens the marketplace alongside the docked Chat panel.
  await page.locator('.left-rail #controls-toggle').click()
  await page.setViewportSize({ width: 640, height: 800 })
  await page.locator('.chat-sidebar').waitFor({ state: 'hidden' })
  await page.locator('#files-collapse').click()
  await page.locator('#chat-toggle').click()
  await page.locator('.chat-sidebar.open').waitFor()
  await page.locator('.options-trigger:visible, .skills-trigger:visible').first().click()
  await page.getByRole('button', { name: 'Manage & Discover Skills' }).click()
  const discover = page.getByRole('heading', { name: 'Discover Skills' })
  await discover.waitFor()
  const heading = await discover.boundingBox()
  const sidebar = await page.locator('.chat-sidebar.open').boundingBox()
  assert.ok(heading.x + heading.width <= sidebar.x, 'Chat must not cover Settings')
  if (process.env.EDZET_SKILL_SCREENSHOTS) {
    await page.screenshot({ path: resolve('../agentdocs/issue-153/compact-navigation.png'), animations: 'disabled' })
  }
})
