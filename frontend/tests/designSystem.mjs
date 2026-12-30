// Optional local visual suite, following the skillsStudio.mjs headless setup.
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const output = resolve('../agentdocs/_verify_design_system')

test('Edzet UI catalog and desktop surfaces', async t => {
  const server = await createServer({
    configFile: false, cacheDir: resolve('node_modules/.vite-ui'), logLevel: 'error',
    define: { __EDZET_VERSION__: '"test"' },
    server: { host: '127.0.0.1', port: 0, hmr: false, fs: { allow: [resolve('..')] } },
    plugins: [svelte(), {
      name: 'ui-fixture', enforce: 'pre',
      resolveId(id) {
        if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability') return '\0test-capability'
      },
      load(id) {
        if (id === '\0test-capability') return `
          export class RuntimeError extends Error {}
          export const coreReady = Promise.resolve()
          export const hasCoreSession = () => true
          export const callGo = async (_, method) => method === 'ListSkills' ? window.fixtureSkills : null
          export const connectEvents = async () => ({ send() {}, close() {} })`
      },
      transformIndexHtml: html => html.replace('/src/main.ts', '/tests/designSystem-fixture.js'),
    }],
  })
  t.after(() => server.close())
  await server.listen()
  const browser = await chromium.launch({ headless: true })
  t.after(() => browser.close())
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  mkdirSync(output, { recursive: true })
  for (const width of [1024, 390]) for (const theme of ['light', 'dark']) for (const dir of ['ltr', 'rtl']) {
    const page = await browser.newPage({ viewport: { width, height: 820 }, reducedMotion: 'reduce' })
    const errors = []
    page.setDefaultTimeout(10000)
    page.on('pageerror', error => { console.error(error.message); errors.push(error.message) })
    await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
    const url = origin + '/?theme=' + theme + (dir === 'rtl' ? '&rtl' : '')
    await page.goto(url, { timeout: 90000 })
    const get = (role, name) => page.getByRole(role, { name, exact: true })
    const button = name => get('button', name)
    const key = key => page.keyboard.press(key)
    const shot = async (state, locator) => {
      await page.evaluate(() => document.fonts.ready)
      const overflow = await page.evaluate(() => [...document.querySelectorAll('article, main, .ui-section, dialog, [popover], .ui-scroll, .ui-menu, .ui-banner')]
        .filter(el => el.scrollWidth > el.clientWidth + 1).map(el => el.className))
      assert.deepEqual(overflow, [], state + ' overflow')
      const path = resolve(output, [width, theme, dir, state].join('-') + '.png')
      await (locator ?? page).screenshot({ path, animations: 'disabled' })
    }
    await button('Chat options').waitFor()
    // Fit all catalog rows for inspection, then exercise overlays at a normal window height.
    const height = await page.locator('main').evaluate(el => el.scrollHeight)
    await page.setViewportSize({ width, height })
    await shot('catalog')
    await page.setViewportSize({ width, height: 820 })
    await button('Pin').focus()
    await page.getByRole('tooltip').waitFor()
    await shot('tip', page.getByRole('tooltip'))
    await key('Escape')
    await key('Tab')
    await key('ArrowDown')
    const menu = page.getByRole('menu')
    await menu.waitFor()
    await shot('menu', menu)
    await key('End')
    await key('Enter')
    await page.getByText('share', { exact: true }).waitFor()
    assert.ok(await button('File').evaluate(el => el === document.activeElement))
    const search = get('searchbox', 'Find a file')
    await search.fill('ދިވެހި')
    assert.equal(await search.evaluate(el => getComputedStyle(el).direction), 'rtl')
    await page.getByLabel('Default view').selectOption('read')
    assert.equal(await page.getByLabel('Default view').inputValue(), 'read')
    const sw = get('switch', 'Pinned')
    await sw.focus()
    await key('Space')
    assert.equal(await sw.getAttribute('aria-checked'), 'true')
    const arrow = dir === 'rtl' ? 'ArrowLeft' : 'ArrowRight'
    await get('radio', 'Draft').focus()
    await key(arrow)
    assert.equal(await get('radio', 'Reading').getAttribute('aria-checked'), 'true')
    await get('tab', 'Draft').focus()
    await key(arrow)
    await page.getByText('No reading history').waitFor()
    await shot('view', page.locator('.ui-section').nth(2))
    await button('More tools').click()
    const popover = get('dialog', 'More tools')
    await shot('tools', popover)
    await button('Outline').click()
    assert.equal(await page.locator('#outline-toggle').getAttribute('aria-pressed'), 'true')
    await shot('outline', popover)
    await key('Escape')
    assert.ok(await button('More tools').evaluate(el => el === document.activeElement))
    await button('Chat options').click()
    const dialog = get('dialog', 'Chat options')
    await dialog.getByRole('searchbox').waitFor()
    await shot('chat', dialog)
    const skill = dialog.getByRole('checkbox').first()
    await skill.focus()
    await key('Space')
    assert.equal(await skill.getAttribute('aria-checked'), 'false')
    await button('All').click()
    assert.equal(await dialog.getByRole('checkbox', { checked: true }).count(), 6)
    await button('None').click()
    assert.equal(await dialog.getByRole('checkbox', { checked: true }).count(), 0)
    await get('radio', 'Manual').focus()
    await key('ArrowRight')
    await page.getByText('AI reads enabled skills on demand.').waitFor()
    await get('radio', 'On').focus()
    await key('End')
    assert.equal(await get('radio', 'Off').getAttribute('aria-checked'), 'true')
    await shot('auto', dialog)
    await dialog.getByRole('searchbox').fill('missing')
    await shot('filtered', dialog)
    await key('Escape')
    if (await dialog.isVisible()) await key('Escape')
    await dialog.waitFor({ state: 'hidden' })
    assert.ok(await button('Chat options').evaluate(el => el === document.activeElement))
    if (dir === 'rtl') {
      await page.goto(url + '&empty&custom&kind=' + (theme === 'light' ? 'presentation' : 'spreadsheet'))
      await button('Chat options').waitFor()
      await shot('notice', page.locator('.ui-banner').first())
      await button('Close').click()
      await button('Chat options').click()
      await shot('empty', dialog)
    }
    assert.deepEqual(errors, [])
    await page.close()
  }
})
