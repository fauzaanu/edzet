// Headless Playwright E2E + visual verification for Offline Solar Icons & live Icon style switcher.
// Run with playwright-core on NODE_PATH:
//   NODE_PATH=... node --test tests/solarIcons.mjs
// Optional: EDZET_SOLAR_SHOTS=../agentdocs/_verify_solar_icons
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const root = fileURLToPath(new URL('..', import.meta.url))
const output = process.env.EDZET_SOLAR_SHOTS ? resolve(root, process.env.EDZET_SOLAR_SHOTS) : ''

test('Offline Solar Icons default to Bold Duotone, switch live with 0px layout shift, and persist across reload', async t => {
  const server = await createServer({
    root,
    configFile: false,
    cacheDir: resolve(root, 'node_modules/.vite-solar-icons'),
    logLevel: 'error',
    define: { __EDZET_VERSION__: '"test"' },
    resolve: { alias: { '@lucide/svelte': resolve(root, 'src/lib/ui/icons/solarExports.ts') } },
    server: { host: '127.0.0.1', port: 0, hmr: false },
    plugins: [svelte(), {
      name: 'solar-test-fixture',
      enforce: 'pre',
      resolveId(id) {
        if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability') {
          return resolve(root, 'tests/remote/fixture.js')
        }
      },
    }],
  })
  t.after(() => server.close())
  await server.listen()
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  const browser = await chromium.launch({ headless: true })
  t.after(() => browser.close())
  if (output) mkdirSync(output, { recursive: true })

  for (const theme of ['light', 'dark']) {
    const page = await browser.newPage({
      viewport: { width: 1360, height: 860 },
      reducedMotion: 'reduce',
      colorScheme: theme,
      deviceScaleFactor: output ? 2 : 1,
    })
    page.setDefaultTimeout(10000)
    const errors = []
    const externalRequests = []
    page.on('pageerror', err => errors.push(err.message))
    await page.route('**/*', route => {
      if (route.request().url().startsWith(origin + '/')) return route.continue()
      externalRequests.push(route.request().url())
      return route.abort()
    })
    await page.addInitScript(theme => {
      window.fixture = {
        projectId: 'solar',
        projectName: 'Lagoon Studio',
        settings: [{ key: 'theme', value: theme, version: 1 }],
        files: [
          {
            id: 'note-1',
            projectId: 'solar',
            kind: 'note',
            title: 'Field journal',
            direction: 'auto',
            body: '# Field journal\n\nSolar icons render offline across every Edzet workspace surface.',
            updatedAt: '2026-12-31T00:00:00Z',
            version: 1,
          },
          {
            id: 'board-1',
            projectId: 'solar',
            kind: 'canvas',
            title: 'Architecture map',
            direction: 'ltr',
            body: '',
            updatedAt: '2026-12-31T00:01:00Z',
            version: 1,
          },
        ],
      }
      window.ack = () => {}
    }, theme)

    await page.goto(origin, { timeout: 60000 })
    await page.waitForFunction(async () => {
      const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
      return studio.projectId === 'solar' && !studio.loading && !studio.switching
    }, null, { timeout: 60000 })

    // Verify all rendered UI icons are Solar icons in default bold-duotone with zero external requests.
    const initialStats = await page.evaluate(() => {
      const icons = [...document.querySelectorAll('svg[data-solar-icon]')]
      const variants = [...new Set(icons.map(el => el.getAttribute('data-solar-variant')))]
      const empty = icons.filter(el => !el.innerHTML.trim()).length
      return { count: icons.length, variants, empty }
    })
    assert.ok(initialStats.count >= 15, `Expected >= 15 Solar icons on workspace, got ${initialStats.count}`)
    assert.deepEqual(initialStats.variants, ['bold-duotone'])
    assert.equal(initialStats.empty, 0, 'Every rendered Solar icon must have non-empty SVG markup')
    assert.deepEqual(externalRequests, [], 'Solar icons must make zero network requests')

    // Open docked Appearance tool panel and verify Icon style selector works live with 0px layout shift.
    await page.evaluate(async () => {
      const { layout } = await import('/src/lib/stores/layout.svelte.ts')
      layout.selectTool('appearance')
    })
    const dockedSelect = page.locator('#workspace-tool').getByRole('combobox', { name: 'Icon style' })
    await dockedSelect.waitFor()
    await dockedSelect.getByText('Bold Duotone').waitFor()
    await page.evaluate(() => document.fonts.ready)

    for (const [name, count] of [['Theme', 3], ['File browser position', 2]]) {
      const group = page.locator('#workspace-tool').getByRole('radiogroup', { name, exact: true })
      assert.equal(await group.locator('svg[data-solar-icon]').count(), count)
    }
    const measureChrome = () => page.evaluate(() => {
      const nodes = [...document.querySelectorAll('.masthead button, .right-rail button, .document-header, #workspace-tool .setting-row, #workspace-tool .ui-choices button')]
      return nodes.map(el => {
        const r = el.getBoundingClientRect()
        return { x: Math.round(r.x * 10) / 10, y: Math.round(r.y * 10) / 10, w: Math.round(r.width * 10) / 10, h: Math.round(r.height * 10) / 10 }
      })
    })
    const baseline = await measureChrome()

    const shot = async name => {
      if (output) await page.screenshot({ path: resolve(output, `${theme}-${name}.png`), animations: 'disabled' })
    }
    await shot('docked-bold-duotone')

    for (const [id, label] of [
      ['line-duotone', 'Line Duotone'],
      ['linear', 'Linear'],
      ['bold', 'Bold'],
      ['bold-duotone', 'Bold Duotone'],
    ]) {
      await dockedSelect.click()
      await page.locator('.ui-select-menu:popover-open').getByRole('option', { name: label, exact: true }).click()
      await dockedSelect.getByText(label).waitFor()
      const state = await page.evaluate(() => {
        const icons = [...document.querySelectorAll('svg[data-solar-icon]')]
        return {
          variants: [...new Set(icons.map(el => el.getAttribute('data-solar-variant')))],
          empty: icons.filter(el => !el.innerHTML.trim()).length,
        }
      })
      assert.deepEqual(state.variants, [id], `Every visible icon should switch immediately to ${id}`)
      assert.equal(state.empty, 0)
      assert.deepEqual(await measureChrome(), baseline, `Switching to ${id} must cause 0px layout shift`)
      if (id !== 'bold-duotone') await shot(`docked-${id}`)
    }

    // Switch to Line Duotone in Settings -> Appearance and verify persistence across reload.
    await page.locator('#controls-toggle').click()
    await page.locator('#settings-toggle').click()
    const settingsSelect = page.locator('.settings-view').getByRole('combobox', { name: 'Icon style' })
    await settingsSelect.waitFor()
    await settingsSelect.getByText('Bold Duotone').waitFor()
    await shot('settings-bold-duotone')

    await settingsSelect.click()
    await page.locator('.ui-select-menu:popover-open').getByRole('option', { name: 'Line Duotone', exact: true }).click()
    await settingsSelect.getByText('Line Duotone').waitFor()
    await shot('settings-line-duotone')

    await page.reload()
    await page.waitForFunction(async () => {
      const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
      return studio.projectId === 'solar' && !studio.loading && !studio.switching
    }, null, { timeout: 60000 })
    const persisted = await page.evaluate(() => {
      const icons = [...document.querySelectorAll('svg[data-solar-icon]')]
      return [...new Set(icons.map(el => el.getAttribute('data-solar-variant')))]
    })
    assert.deepEqual(persisted, ['line-duotone'], 'Selected iconVariant must persist cleanly across reload')
    assert.deepEqual(externalRequests, [])
    assert.deepEqual(errors, [])
    await page.close()
  }
})
