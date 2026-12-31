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

async function checkSizes(page, icons, text, controlsOpen = false) {
  const metrics = await page.evaluate(controlsOpen => {
    const root = getComputedStyle(document.documentElement)
    const property = name => root.getPropertyValue(name).trim()
    const fonts = {
      '.project-name': 13, '.file-card .ft-label': 13, '.folder-tab-count': 10.5,
      '#controls-toggle': 12, '.setting-row': 13.5, '.tool-header h2': 14, '.capsule': 13,
    }
    if (controlsOpen) Object.assign(fonts, { '#settings-toggle .row-label': 13, '.rail-title': 13, '.dock-title': 11 })
    const regions = ['.masthead', '.left-rail', '.right-rail', '.document-tree', '.dock-header', '.tool-header', '.document-header', '.capsule']
    if (controlsOpen) regions.push('.controls-panel')
    else regions.push('.chat-header')
    const glyphs = regions.map(selector => {
      const nodes = document.querySelectorAll(selector + ' svg[data-solar-icon]')
      return [...nodes].filter(svg => svg.getClientRects().length).map(svg => {
        const r = svg.getBoundingClientRect()
        const box = (svg.closest('button') ?? svg.closest(selector)).getBoundingClientRect()
        return {
          name: selector + ' ' + svg.dataset.solarIcon, base: Number(svg.getAttribute('width')),
          width: r.width, height: r.height,
          fits: r.top >= box.top && r.bottom <= box.bottom && r.left >= box.left && r.right <= box.right,
        }
      })
    })
    const headers = document.querySelectorAll('.dock-header, .rail-header, .document-header, .tool-header, .chat-header')
    const rows = document.querySelectorAll('.preferences, .setting-row, .size-control, .size-control output, .ui-choices, .rail-title, .capsule')
    return {
      iconSize: property('--ui-icon-size'), iconScale: property('--ui-icon-scale'),
      textSize: property('--font-size-ui'), textScale: property('--ui-font-scale'),
      fonts: Object.entries(fonts).map(([selector, base]) => ({
        selector, base, size: parseFloat(getComputedStyle(document.querySelector(selector)).fontSize),
      })),
      headers: [...headers].filter(el => el.getClientRects().length).map(el => el.getBoundingClientRect().height),
      overflow: [...rows].filter(el => el.scrollWidth > el.clientWidth + 1).map(el => el.className),
      glyphs, regions,
    }
  }, controlsOpen)
  const scale = Math.round(text / 13.5 * 10000) / 10000
  assert.equal(metrics.iconSize, icons + 'px')
  assert.equal(metrics.iconScale, String(icons / 16))
  assert.equal(metrics.textSize, text + 'px')
  assert.equal(metrics.textScale, String(scale))
  assert.deepEqual(metrics.overflow, [])
  assert.ok(metrics.headers.length >= 5 && metrics.headers.every(h => h === 44), metrics.headers.join(', '))
  for (const { selector, base, size } of metrics.fonts) {
    assert.ok(Math.abs(size - base * scale) < 0.01, selector + ' font size ' + size)
  }
  for (const [i, region] of metrics.glyphs.entries()) {
    assert.ok(region.length, metrics.regions[i] + ' should have visible icons')
    for (const { name, base, width, height, fits } of region) {
      assert.equal(width, base * icons / 16, name)
      assert.equal(height, width, name)
      assert.ok(fits, name + ' exceeds its button or panel')
    }
  }
}

async function changeSizes(panel, icons, text) {
  for (const [name, value] of [['Icon size', icons], ['Text size', text]]) {
    await panel.getByRole('slider', { name, exact: true }).fill(String(value))
  }
  assert.deepEqual(await panel.locator('.size-control output').allTextContents(), [icons + 'px', text + 'px'])
  assert.equal(await panel.locator('.control[data-preference="ui-icon-size"] input[type=number]').inputValue(), String(icons))
  assert.equal(await panel.locator('.control[data-preference="ui-font-size"] input[type=number]').inputValue(), String(text))
}

test('Solar style switches without layout shift, icon and text sizes scale live, persist and reset', async t => {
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
      viewport: { width: 1640, height: 982 },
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

    const checkVariant = async expected => {
      const stats = await page.evaluate(() => {
        const icons = [...document.querySelectorAll('svg[data-solar-icon]')]
        return {
          count: icons.length,
          variants: [...new Set(icons.map(el => el.getAttribute('data-solar-variant')))],
          empty: icons.filter(el => !el.innerHTML.trim()).length,
        }
      })
      assert.ok(stats.count >= 15, `Expected >= 15 Solar icons on workspace, got ${stats.count}`)
      assert.deepEqual(stats.variants, [expected], `Every Solar icon should render as ${expected}`)
      assert.equal(stats.empty, 0, 'Every rendered Solar icon must have non-empty SVG markup')
    }
    await checkVariant('linear')
    assert.deepEqual(externalRequests, [], 'Solar icons must make zero network requests')

    // Open docked Appearance tool panel and verify Icon style selector works live with 0px layout shift.
    await page.evaluate(async () => {
      const { layout } = await import('/src/lib/stores/layout.svelte.ts')
      layout.selectTool('appearance')
    })
    const dockedSelect = page.locator('#workspace-tool').getByRole('combobox', { name: 'Icon style' })
    await dockedSelect.waitFor()
    await dockedSelect.getByText('Linear').waitFor()
    await page.evaluate(() => document.fonts.ready)

    for (const [name, count] of [['Theme', 3], ['File browser position', 2]]) {
      const group = page.locator('#workspace-tool').getByRole('radiogroup', { name, exact: true })
      assert.equal(await group.locator('svg[data-solar-icon]').count(), count)
    }
    const dock = page.locator('#workspace-tool')
    const shot = async name => {
      if (output) await page.screenshot({ path: resolve(output, `${theme}-${name}.png`), animations: 'disabled' })
    }
    await page.locator('.chat-header').waitFor()
    await checkSizes(page, 16, 13.5)
    await shot('docked-linear')
    await page.setViewportSize({ width: 1360, height: 860 })
    await page.locator('.chat-header').waitFor({ state: 'hidden' })
    const measureChrome = () => page.evaluate(() => {
      const nodes = [...document.querySelectorAll('.masthead button, .left-rail button, .right-rail button, .document-header, #workspace-tool .setting-row, #workspace-tool .ui-choices button')]
      return nodes.map(el => {
        const r = el.getBoundingClientRect()
        return { x: Math.round(r.x * 10) / 10, y: Math.round(r.y * 10) / 10, w: Math.round(r.width * 10) / 10, h: Math.round(r.height * 10) / 10 }
      })
    })
    const baseline = await measureChrome()

    const menu = page.locator('.ui-select-menu:popover-open')
    await dockedSelect.click()
    assert.deepEqual(await menu.getByRole('option').allInnerTexts(), ['Linear', 'Line Duotone', 'Bold Duotone', 'Bold'])
    await shot('style-menu')
    await page.keyboard.press('Escape')

    for (const [id, label] of [
      ['line-duotone', 'Line Duotone'],
      ['linear', 'Linear'],
      ['bold', 'Bold'],
      ['bold-duotone', 'Bold Duotone'],
    ]) {
      await dockedSelect.click()
      await menu.getByRole('option', { name: label, exact: true }).click()
      await dockedSelect.getByText(label).waitFor()
      await checkVariant(id)
      assert.deepEqual(await measureChrome(), baseline, `Switching to ${id} must cause 0px layout shift`)
      if (id !== 'linear') await shot(`docked-${id}`)
    }

    // A style change alone must enable Reset and appear in Modified.
    assert.equal(await dock.locator('.reset-all').isEnabled(), true)
    const category = dock.getByRole('combobox', { name: 'Appearance category' })
    await category.click()
    await menu.getByRole('option', { name: 'Modified (1)', exact: true }).click()
    await dockedSelect.getByText('Bold Duotone').waitFor()
    await shot('modified')
    await dock.getByRole('button', { name: 'Reset all', exact: true }).click()
    await shot('modified-confirm')
    await dock.getByRole('button', { name: 'Confirm reset' }).click()
    await category.getByText('Modified (0)').waitFor()
    await checkVariant('linear')
    await shot('modified-reset')
    await category.click()
    await menu.getByRole('option', { name: 'All', exact: true }).click()
    await dockedSelect.getByText('Linear').waitFor()
    assert.equal(await dock.locator('.reset-all').isDisabled(), true)
    await page.setViewportSize({ width: 1640, height: 940 })
    await page.locator('.chat-header').waitFor()
    await checkSizes(page, 16, 13.5)
    // Check live input before releasing the pointer and committing the change.
    const slider = dock.getByRole('slider', { name: 'Icon size', exact: true })
    const beforeChange = await slider.boundingBox()
    await page.mouse.move(beforeChange.x + 1, beforeChange.y + beforeChange.height / 2)
    await page.mouse.down()
    await dock.locator('.size-control output').getByText('12px', { exact: true }).waitFor()
    await checkSizes(page, 12, 13.5)
    assert.deepEqual(await slider.boundingBox(), beforeChange)
    await page.mouse.up()
    await page.mouse.move(0, 0)
    for (const [icons, text, name] of [[13, 12, 'compact'], [20, 16, 'large']]) {
      await changeSizes(dock, icons, text)
      await checkSizes(page, icons, text)
      await shot(name)
    }

    // Keep Projects, expanded rail labels, Controls and the 280px dock visible together.
    await page.evaluate(async () => {
      const { appearance } = await import('/src/lib/appearance/index.svelte.ts')
      appearance.set('tools-width', 280)
    })
    await page.locator('.masthead .rail-toggle').click()
    await page.locator('.left-rail #controls-toggle').click()
    await page.locator('#settings-toggle').waitFor()
    await page.mouse.move(0, 0)
    for (const [icons, text] of [[12, 11], [16, 13.5], [22, 17], [22, 18]]) {
      await changeSizes(dock, icons, text)
      await checkSizes(page, icons, text, true)
    }
    await shot('max')
    await dock.getByRole('button', { name: 'Reset Icon size', exact: true }).click()
    await checkSizes(page, 16, 18, true)
    await page.locator('.masthead .rail-toggle').click()
    await page.setViewportSize({ width: 2100, height: 980 })

    // Switch to Line Duotone in Settings -> Appearance and verify persistence across reload.
    await page.locator('#settings-toggle').click()
    const settingsSelect = page.locator('.settings-view').getByRole('combobox', { name: 'Icon style' })
    await settingsSelect.waitFor()
    await settingsSelect.getByText('Linear').waitFor()
    const settings = page.locator('.settings-view')
    await changeSizes(settings, 22, 17)
    assert.deepEqual(await dock.locator('.size-control output').allTextContents(), ['22px', '17px'])
    await shot('settings-linear')

    await settingsSelect.click()
    await menu.getByRole('option', { name: 'Line Duotone', exact: true }).click()
    await settingsSelect.getByText('Line Duotone').waitFor()
    await shot('settings-line-duotone')

    await page.reload()
    await page.waitForFunction(async () => {
      const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
      return studio.projectId === 'solar' && !studio.loading && !studio.switching
    }, null, { timeout: 60000 })
    await checkVariant('line-duotone')
    await page.evaluate(async () => {
      const { layout } = await import('/src/lib/stores/layout.svelte.ts')
      layout.selectTool('appearance')
    })
    await dockedSelect.waitFor()
    assert.deepEqual(await dock.locator('.size-control output').allTextContents(), ['22px', '17px'])
    await dockedSelect.getByText('Line Duotone').waitFor()
    await dock.locator('.reset-all').click()
    await dock.getByRole('button', { name: 'Confirm reset' }).click()
    await dockedSelect.getByText('Linear').waitFor()
    await checkVariant('linear')
    await shot('reset')
    assert.deepEqual(await dock.locator('.size-control output').allTextContents(), ['16px', '13.5px'])
    await page.locator('.chat-header').waitFor()
    await checkSizes(page, 16, 13.5)
    assert.deepEqual(externalRequests, [])
    assert.deepEqual(errors, [])
    await page.close()
  }
})
