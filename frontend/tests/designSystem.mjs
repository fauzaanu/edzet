// Optional local visual suite, following the skillsStudio.mjs headless setup.
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'
import { assertRowSpacing } from './rowSpacing.mjs'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const output = resolve(process.env.EDZET_UI_SHOTS ?? '../agentdocs/_verify_design_system/desktop')

const skillTargets = ['input[type="search"]', 'ul', 'li', '.check', '.name', '.description', '.quick button', '[role="radio"]']
const chatTargets = [...skillTargets, '.ui-section:has([aria-label="Sub-agents"])', 'footer']
const sheetTargets = [...skillTargets, '.manage']

function geometry(surface, selectors) {
  return surface.evaluate((root, selectors) => {
    const rect = el => {
      const { x, y, width, height } = el.getBoundingClientRect()
      return { x, y, width, height }
    }
    const boxes = { surface: rect(root) }
    for (const selector of selectors) {
      const nodes = root.querySelectorAll(selector)
      if (!nodes.length) throw new Error('Missing layout target ' + selector)
      nodes.forEach((node, index) => { boxes[selector + index] = rect(node) })
    }
    return boxes
  }, selectors)
}

function assertStable(before, after, state) {
  assert.deepEqual(Object.keys(after), Object.keys(before))
  for (const [name, box] of Object.entries(before)) {
    for (const [key, value] of Object.entries(box)) {
      const delta = after[name][key] - value
      assert.ok(Math.abs(delta) <= 0.5, `${state} shifted ${name} ${key} by ${delta}px`)
    }
  }
}

test('Edzet UI catalog and desktop surfaces', async t => {
  const server = await createServer({
    configFile: false, cacheDir: resolve('node_modules/.vite-ui'), logLevel: 'error',
    define: { __EDZET_VERSION__: '"test"' },
    resolve: { alias: { '@lucide/svelte': resolve('src/lib/ui/icons/solarExports.ts') } },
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
    const chooseSelect = async (name, optionName) => {
      await get('combobox', name).click()
      await page.locator('.ui-select-menu:popover-open').getByRole('option', { name: optionName, exact: true }).click()
    }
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
    await assertRowSpacing(page.locator('.ui-scroll .ui-row'), 'Recent documents')
    await page.setViewportSize({ width, height: 820 })
    const style = (el, property) => el.evaluate((node, key) => getComputedStyle(node)[key], property)
    const radio = name => get('radio', name)
    const selected = radio('Draft')
    assert.equal(await page.getByText('No reading history').count(), 0)
    assert.equal(await page.locator('.ui-search.find input').count(), 1)
    assert.equal(await get('textbox', 'Notes').getAttribute('aria-label'), null)
    assert.equal(await get('textbox', 'Document title').inputValue(), dir === 'ltr' ? 'Island field notes' : 'ދިވެހި ލިޔުން')
    const plain = button('Focus attachments')
    assert.equal(await plain.getAttribute('type'), 'button')
    assert.equal(await plain.getAttribute('class'), 'ui-button plain')
    await plain.hover()
    for (const [property, expected] of Object.entries({
      backgroundColor: 'rgba(0, 0, 0, 0)', paddingInlineStart: '0px', borderTopWidth: '0px', minHeight: 'auto',
    })) assert.equal(await style(plain, property), expected, property)
    const checkbox = get('checkbox', 'Include notes')
    assert.ok(await checkbox.evaluate(el => el.indeterminate))
    await checkbox.click()
    await radio('HTML').click()
    assert.equal(await radio('Text').isChecked(), false)
    const slider = get('slider', 'Opacity')
    await slider.focus()
    await key('ArrowUp')
    await page.getByText('65%', { exact: true }).waitFor()
    await page.getByLabel('Paper color').fill('#654321')
    const files = page.getByLabel('Attachments')
    await files.setInputFiles(['one.txt', 'two.txt'].map(name => ({ name, mimeType: 'text/plain', buffer: Buffer.from(name) })))
    assert.equal(await page.locator('[data-test=export]').textContent(), 'With notes · HTML · #654321 · 2 attached')
    await button('Back').click()
    assert.ok(await plain.evaluate(el => el === document.activeElement))
    await key('Enter')
    assert.ok(await files.evaluate(el => el === document.activeElement))
    await shot('inputs', page.locator('.inputs'))
    await key('Tab')
    assert.notEqual(await style(plain, 'backgroundColor'), 'rgba(0, 0, 0, 0)')
    await shot('plain-focus', page.locator('.inputs'))
    for (const label of ['Copies', 'Print date', 'Deadline']) {
      assert.equal(await page.getByLabel(label).getAttribute('dir'), 'ltr')
    }
    assert.equal(await page.getByLabel('Source', { exact: true }).getAttribute('dir'), 'auto')
    await page.getByLabel('Copies').fill('')
    const printed = page.locator('[data-test=print]')
    assert.match(await printed.textContent(), /Choose copies/)
    await page.getByLabel('Copies').fill('4')
    await chooseSelect('Paper', 'A5')
    await chooseSelect('Pages', '2 pages')
    assert.equal(await printed.getAttribute('data-copies'), 'number')
    assert.equal(await printed.getAttribute('data-pages'), 'number')
    assert.match(await printed.textContent(), /4 copies · A5 · 2 pages/)
    const surface = await style(selected, 'backgroundColor')
    assert.notEqual(surface, 'rgba(0, 0, 0, 0)')
    await selected.hover()
    await shot('hover', page.locator('.ui-choices'))
    assert.equal(await style(selected, 'backgroundColor'), surface)
    await page.mouse.down()
    await shot('pressed', page.locator('.ui-choices'))
    assert.equal(await style(selected, 'backgroundColor'), surface)
    await page.mouse.up()
    await button('Pin').focus()
    await page.getByRole('tooltip').waitFor()
    await shot('tip', page.getByRole('tooltip'))
    await key('Escape')
    await key('Tab')
    await key('ArrowDown')
    const menu = page.getByRole('menu')
    await menu.waitFor()
    assert.equal(await menu.getByRole('menuitem').first().getAttribute('title'), 'Duplicate file')
    assert.equal(await style(page.locator('body'), 'pointerEvents'), 'auto')
    await shot('menu', menu)
    await assertRowSpacing(menu.getByRole('menuitem'), 'Dropdown menu')
    await key('End')
    await key('Enter')
    await page.getByText('share', { exact: true }).waitFor()
    assert.ok(await button('File').evaluate(el => el === document.activeElement))
    const search = get('searchbox', 'Find a file')
    await search.fill('ދިވެހި')
    assert.equal(await search.evaluate(el => getComputedStyle(el).direction), 'rtl')
    const defaultView = get('combobox', 'Default view')
    await chooseSelect('Default view', 'Reading')
    assert.equal(await defaultView.evaluate(el => el.value), 'read')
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
    assert.equal(await get('region', 'Recent documents').count(), 0)
    await page.waitForFunction(expected => getComputedStyle(document.querySelector('#pin-switch'), '::after').translate === expected,
      dir === 'rtl' ? '-14px' : '14px')
    await shot('view', page.locator('.ui-section').nth(2))
    await button('Controls').click()
    const popover = get('dialog', 'Controls')
    await shot('tools', popover)
    await button('Outline').click()
    assert.equal(await page.locator('#outline-toggle').getAttribute('aria-pressed'), 'true')
    await assertRowSpacing(popover.locator('[aria-labelledby="controls-panels-heading"] .ui-row'), 'Controls')
    await shot('outline', popover)
    await key('Escape')
    assert.ok(await button('Controls').evaluate(el => el === document.activeElement))
    // Exercise both the animated and reduced-motion native hosts.
    if (dir === 'ltr') await page.emulateMedia({ reducedMotion: 'no-preference' })
    for (const host of ['Popover', 'Dialog']) {
      const name = host + ' layers'
      await button(name).click()
      const layer = get('dialog', name)
      await layer.waitFor()
      if (host === 'Dialog') {
        assert.equal(await get('region', 'Short list').getAttribute('tabindex'), null)
        await layer.getByRole('radio', { name: 'Reading' }).click()
        assert.equal(await layer.getByRole('radio', { name: 'Draft' }).getAttribute('aria-checked'), 'true')
      }
      for (const [label, role] of [['Nested menu', 'menu'], ['Nested tip', 'tooltip']]) {
        const trigger = button(label)
        if (role === 'menu') await trigger.click()
        else await trigger.hover()
        const popup = layer.getByRole(role)
        await popup.waitFor()
        await page.waitForFunction(role => {
          const el = document.querySelector('[role="' + role + '"]')
          if (!el || el.closest('.clipped')) return false
          const { x, y, width, height } = el.getBoundingClientRect()
          return [y + 2, y + height - 2].every(top => el.contains(document.elementFromPoint(x + width / 2, top)))
        }, role)
        assert.equal(await style(page.locator('body'), 'pointerEvents'), 'auto')
        await shot(host + '-' + role)
        await key('Escape')
        await popup.waitFor({ state: 'hidden' })
        assert.ok(await layer.isVisible())
      }
      await key('Escape')
      await layer.waitFor({ state: 'hidden' })
    }
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await button('Chat options').click()
    const dialog = get('dialog', 'Chat options')
    await dialog.getByRole('searchbox').waitFor()
    assert.equal(await style(radio('Manual'), 'fontSize'), '13px')
    assert.equal(await style(dialog.getByRole('checkbox').first(), 'fontSize'), '13px')
    await assertRowSpacing(dialog.getByRole('checkbox'), 'Chat options')
    await shot('chat', dialog)
    const skill = dialog.getByRole('checkbox').first()
    await skill.focus()
    await key('Space')
    assert.equal(await skill.getAttribute('aria-checked'), 'false')
    await button('All').click()
    assert.equal(await dialog.getByRole('checkbox', { checked: true }).count(), 6)
    await button('None').click()
    assert.equal(await dialog.getByRole('checkbox', { checked: true }).count(), 0)
    const manual = await geometry(dialog, chatTargets)
    await get('radio', 'Manual').focus()
    await key('ArrowRight')
    await page.getByText('AI reads enabled skills on demand.').waitFor()
    assert.equal(await radio('Auto').getAttribute('aria-checked'), 'true')
    assert.ok(await button('All').isDisabled() && await button('None').isDisabled())
    assert.equal(await dialog.getByRole('checkbox', { checked: true, disabled: true }).count(), 6)
    assertStable(manual, await geometry(dialog, chatTargets), 'Auto')
    await get('radio', 'On').focus()
    await key('End')
    assert.equal(await get('radio', 'Off').getAttribute('aria-checked'), 'true')
    assertStable(manual, await geometry(dialog, chatTargets), 'Sub-agents Off')
    await shot('auto', dialog)
    await radio('Manual').click()
    assertStable(manual, await geometry(dialog, chatTargets), 'Manual')
    assert.equal(await dialog.getByRole('checkbox', { checked: true }).count(), 0)
    assert.ok(await skill.isEnabled())
    await radio('Auto').click()
    await dialog.getByRole('searchbox').fill('missing')
    await shot('filtered', dialog)
    await key('Escape')
    if (await dialog.isVisible()) await key('Escape')
    await dialog.waitFor({ state: 'hidden' })
    assert.ok(await button('Chat options').evaluate(el => el === document.activeElement))
    await page.goto(url + '&skills')
    const toggle = get('switch', 'Sub-agents')
    await toggle.waitFor()
    await page.evaluate(() => document.fonts.ready)
    const composerRow = toggle.locator('..')
    const composer = () => geometry(composerRow, ['.skills-trigger', '.subagent-toggle'])
    const enabled = await composer()
    await shot('composer-on', composerRow)
    await toggle.click()
    assert.equal(await toggle.getAttribute('aria-checked'), 'false')
    assertStable(enabled, await composer(), 'Composer Sub-agents Off')
    await shot('composer-off', composerRow)
    await page.locator('.skills-trigger').click()
    const sheet = get('dialog', 'Chat skills')
    await sheet.getByRole('searchbox').waitFor()
    await assertRowSpacing(sheet.locator('li'), 'Chat skills')
    await shot('skills-manual', sheet)
    const sheetManual = await geometry(sheet, sheetTargets)
    await radio('Auto').click()
    await shot('skills-auto', sheet)
    assertStable(enabled, await composer(), 'Composer Auto')
    assertStable(sheetManual, await geometry(sheet, sheetTargets), 'Skills popover Auto')
    await radio('Manual').click()
    assertStable(sheetManual, await geometry(sheet, sheetTargets), 'Skills popover Manual')
    await key('Escape')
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
