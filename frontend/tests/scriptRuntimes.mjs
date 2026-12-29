// From frontend with playwright-core on NODE_PATH, run node --test tests/scriptRuntimes.mjs.
// EDZET_RUNTIME_SCREENSHOTS=1 captures both widths and color schemes.
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const capture = process.env.EDZET_RUNTIME_SCREENSHOTS
const output = resolve('../agentdocs/issue-158')

test('custom package review, explicit approval, retry, removal and runtime availability', async t => {
  const server = await createServer({
    configFile: false, cacheDir: resolve('node_modules/.vite-script-runtimes'), logLevel: 'silent',
    define: { __EDZET_VERSION__: '"test"' },
    server: { host: '127.0.0.1', port: 0, hmr: false, fs: { allow: [resolve('..')] } },
    plugins: [svelte(), {
      name: 'runtime-fixture',
      enforce: 'pre',
      resolveId(id) {
        if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability') return '\0test-capability'
      },
      load(id) {
        if (id === '\0test-capability') return `
          export class RuntimeError extends Error { constructor(m) { super(m); this.name = 'RuntimeError' } }
          export const coreReady = Promise.resolve()
          export const hasCoreSession = () => true
          export const callGo = (service, method, args) => window.__edzetTestCall(service, method, args)
          export const connectEvents = async () => ({ send() {}, close() {} })`
      },
      transformIndexHtml: html => html.replace('/src/main.ts', '/tests/scriptRuntimes-fixture.js'),
    }],
  })
  t.after(() => server.close())
  await server.listen()
  const browser = await chromium.launch({ headless: true })
  t.after(() => browser.close())
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  if (capture) mkdirSync(output, { recursive: true })
  for (const width of capture ? [1200, 640] : [1200]) for (const theme of capture ? ['light', 'dark'] : ['light']) {
    const page = await browser.newPage({ viewport: { width, height: 800 }, reducedMotion: 'reduce' })
    page.setDefaultTimeout(10000)
    const errors = []
    page.on('pageerror', e => { errors.push(e.message); console.error(e.message) })
    await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
    const card = lang => page.locator('[data-runtime-id="' + lang + '"]')
    const field = lang => card(lang).getByLabel('Add custom library')
    const button = (lang, name) => card(lang).getByRole('button', { name, exact: true })
    const review = lang => button(lang, 'Review & Approve').click()
    const calls = () => page.evaluate(() => window.calls)
    async function shot(name, el, block = 'center') {
      await page.evaluate(() => document.fonts.ready)
      await el.evaluate((el, block) => el.scrollIntoView({ block }), block)
      const wide = await page.evaluate(() => [...document.querySelectorAll('.settings-pane, .dialog-content, .runtime-card, .library-row, .custom-form, .approval')]
        .filter(el => el.scrollWidth > el.clientWidth + 1).map(el => el.className))
      assert.deepEqual(wide, [], name + ' overflow')
      if (capture) await page.screenshot({ path: resolve(output, width + '-' + theme + '-' + name + '.png'), animations: 'disabled' })
    }
    await page.goto(origin, { timeout: 60000 })
    await field('python').waitFor()
    await page.evaluate(theme => { document.querySelector('.app').style.colorScheme = theme }, theme)
    assert.equal(await card('go').locator('input').count(), 0)
    if (width === 1200) await shot('overview', page.locator('.security-note'), 'nearest')
    for (const lang of ['python', 'r']) {
      assert.equal(await card(lang).getByText('User-approved').count(), 1)
      await shot(lang, card(lang), 'end')
      assert.ok(await card(lang).evaluate(el => el.getBoundingClientRect().top >= el.closest('.settings-pane').getBoundingClientRect().top))
    }
    await field('python').evaluate(input => {
      const clipboardData = new DataTransfer()
      clipboardData.setData('text/plain', 'requests\nother')
      input.dispatchEvent(new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true }))
    })
    await card('python').getByText('Paste one package on a single line.').waitFor()
    await field('python').fill('--extra-index-url')
    await review('python')
    await card('python').getByRole('alert').waitFor()
    assert.ok(await card('python').getByRole('alert').evaluate(el => el.getBoundingClientRect().bottom <= innerHeight))
    await shot('invalid', card('python').getByRole('alert'))
    assert.equal(await page.locator('.approval').count(), 0)
    assert.deepEqual(await calls(), [])

    for (const [lang, spec, registry, target] of [
      ['python', 'pydantic>=2.0,<3', 'PyPI (Python)', 'Isolated Edzet Python virtual environment'],
      ['r', 'forecast', 'CRAN (R)', 'Isolated Edzet R library'],
    ]) {
      const before = await calls()
      await field(lang).fill(' ' + spec + ' ')
      await review(lang)
      const approval = card(lang).getByRole('group', { name: 'Review custom library' })
      assert.equal(await approval.locator('code').innerText(), spec)
      assert.ok((await approval.innerText()).includes(registry))
      assert.ok((await approval.innerText()).includes(target))
      assert.match(await approval.innerText(), /Only approve packages you trust/)
      assert.deepEqual(await calls(), before)
      await shot(lang + '-approval', approval)
      if (lang === 'python') await page.keyboard.press('Escape')
      else await button(lang, 'Cancel').click()
      await field(lang).waitFor()
      assert.equal(await page.evaluate(() => !!window.closedPanel), false)
      assert.deepEqual(await calls(), before)
      await review(lang)
      await page.evaluate(() => { window.fail = window.hold = true })
      await button(lang, 'Approve & Install').click()
      await approval.getByRole('status').waitFor()
      assert.deepEqual(await calls(), [...before, ['InstallCustomScriptLibrary', lang, spec, true]])
      assert.ok(await button(lang, 'Cancel').isDisabled())
      if (width === 640 && lang === 'python') await shot('installing', approval)
      await page.evaluate(() => { window.hold = false; window.release() })
      await approval.getByRole('alert').waitFor()
      if (width === 1200 && lang === 'r') await shot('retry', approval)
      await page.evaluate(() => { window.fail = false })
      await button(lang, 'Retry').click()
      const id = spec.split('>')[0]
      const row = card(lang).locator('[data-library-id="' + id + '"]')
      await row.getByText('User-approved').waitFor()
      assert.equal(await field(lang).inputValue(), '')
      assert.equal(await approval.count(), 0)
      assert.deepEqual((await calls()).at(-1), ['InstallCustomScriptLibrary', lang, spec, true])
      await row.getByRole('button', { name: 'Remove' }).click()
      await row.waitFor({ state: 'detached' })
      assert.deepEqual((await calls()).at(-1), ['RemoveScriptLibrary', lang, id])
    }
    await card('r').locator('header button').click()
    const hint = card('r').getByText('Install R first to add custom libraries')
    await hint.waitFor()
    assert.equal(await field('r').count(), 0)
    if (width === 640) await shot('unavailable', hint)
    if (width === 640) {
      await page.goto(origin + '/?modal')
      await field('python').waitFor()
      await page.evaluate(theme => { document.querySelector('.app').style.colorScheme = theme }, theme)
      await field('python').fill('a'.repeat(64) + '==' + '1'.repeat(62))
      await review('python')
      await shot('modal-long', page.locator('.approval'))
      await page.keyboard.press('Escape')
      await field('python').waitFor()
      assert.equal(await page.evaluate(() => !!window.closedPanel), false)
    }
    assert.deepEqual(errors, [])
    await page.close()
  }
})
