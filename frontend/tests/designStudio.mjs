// With playwright-core on NODE_PATH run node --test tests/designStudio.mjs from frontend.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createRequire } from 'node:module'
import { mkdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { createServer } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const output = resolve('../agentdocs/fix-split-layers')
test('Design layers, effects, AI previews and native cutouts', async (t) => {
  const server = await createServer({
    configFile: false,
    cacheDir: resolve('node_modules/.vite-design'),
    logLevel: 'error',
    define: { __EDZET_VERSION__: '"test"' },
    resolve: { alias: { '@lucide/svelte': resolve('src/lib/ui/icons/solarExports.ts') } },
    server: { host: '127.0.0.1', port: 0, hmr: false, fs: { allow: [resolve('..')] } },
    plugins: [
      svelte(),
      {
        name: 'design-fixture',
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
        transformIndexHtml: (html) => html.replace('/src/main.ts', '/tests/design-fixture.js'),
      },
    ],
  })
  t.after(() => server.close())
  await server.listen()
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  const browser = await chromium.launch({ headless: true, executablePath: process.env.EDZET_TEST_CHROMIUM })
  t.after(() => browser.close())
  mkdirSync(output, { recursive: true })
  for (const theme of ['light', 'dark']) {
    const page = await browser.newPage({ viewport: { width: 1400, height: 880 }, reducedMotion: 'reduce' })
    page.setDefaultTimeout(8000)
    const errors = []
    page.on('pageerror', (e) => {
      console.error(e.message)
      errors.push(e.message)
    })
    await page.route('**/*', (r) =>
      r
        .request()
        .url()
        .startsWith(origin + '/')
        ? r.continue()
        : r.abort(),
    )
    await page.goto(origin, { timeout: 60000 })
    const button = (name) => page.getByRole('button', { name, exact: true })
    const field = (name) => page.getByLabel(name, { exact: true })
    const section = (name) => page.locator('summary').filter({ hasText: name }).first()
    const chooseSelect = async (name, optionLabel) => {
      await page.getByRole('combobox', { name }).click()
      await page.locator('.ui-select-menu:popover-open').getByRole('option', { name: optionLabel, exact: true }).click()
    }
    async function shot(state, focus) {
      if (focus) await section(focus).evaluate((el) => el.scrollIntoView({ block: 'start' }))
      await page.evaluate(() => document.fonts.ready)
      await page.waitForTimeout(120)
      const wide = await page.evaluate(() =>
        [...document.querySelectorAll('.inspector,aside .scroll,fieldset')]
          .filter((el) => el.scrollWidth > el.clientWidth + 2)
          .map((el) => el.className),
      )
      assert.deepEqual(wide, [], state + ' overflow')
      if (!process.env.EDZET_DESIGN_SHOTS || process.env.EDZET_DESIGN_SHOTS.split(',').includes(state))
        await page.screenshot({ path: resolve(output, theme + '-' + state + '.png'), animations: 'disabled' })
    }
    await button('Mountain sunset').click()
    await page.evaluate((theme) => (document.querySelector('.app').style.colorScheme = theme), theme)
    const separator = page.getByRole('separator', { name: 'Resize layers panel' })
    const width = () => separator.getAttribute('aria-valuenow')
    assert.equal(await width(), '256')
    await shot('default')
    for (const label of ['Lessonplans / heading', 'Registration / card']) {
      assert.ok(
        await button(label)
          .locator('bdi')
          .evaluate((el) => el.scrollWidth <= el.clientWidth),
      )
    }
    const box = await separator.boundingBox()
    await page.mouse.move(box.x + 4, box.y + 80)
    await page.mouse.down()
    await page.mouse.move(box.x + 88, box.y + 80, { steps: 4 })
    await page.mouse.up()
    assert.equal(await width(), '340')
    await shot('wide')
    await button('Layers').click()
    await button('Layers').click()
    assert.equal(await width(), '340')
    await separator.press('ArrowLeft')
    assert.equal(await width(), '328')
    await separator.press('End')
    assert.equal(await width(), '440')
    await separator.dblclick()
    assert.equal(await width(), '256')
    const pixels = () =>
      page
        .locator('canvas')
        .first()
        .evaluate((c) => c.toDataURL().slice(-2400))
    const original = await pixels()
    await section('Duotone').click()
    await button('Cobalt Gold').click()
    await shot('duotone', 'Duotone')
    assert.notEqual(await pixels(), original)
    assert.equal(await page.evaluate(() => window.renderParity()), true)
    await field('Enable duotone').click()
    await section('Duotone').click()
    await section('Color Grading').click()
    await button('Teal & Orange').click()
    await shot('grading', 'Color Grading')
    assert.notEqual(await pixels(), original)
    assert.equal(await page.evaluate(() => window.renderParity()), true)
    await button('Clear grade').click()
    await section('Color Grading').click()
    await section('Adjustments').click()
    await page.getByRole('slider', { name: 'Temperature' }).press('End')
    await page.getByRole('slider', { name: 'Vignette' }).press('End')
    await shot('adjustments', 'Adjustments')
    assert.notEqual(await pixels(), original)
    assert.equal(await page.evaluate(() => window.renderParity()), true)
    await button('Reset All').click()
    await section('Adjustments').click()
    await section('AI Edit').click()
    await button('Relight & Color Match').click()
    await chooseSelect('Resolution', '2K')
    await shot('edit', 'AI Edit')
    await button('Generate Variations').click()
    await chooseSelect('Output', 'Replace Layer')
    await button('Generate preview').click()
    await button('Variant 2').click()
    await shot('variants', 'AI Edit')
    assert.deepEqual(
      await page.evaluate(() => [
        lastRequest.useMask,
        lastRequest.includeArtboardContext,
        lastRequest.imageOptions.count,
        lastRequest.imageOptions.imageSize,
      ]),
      [true, true, 2, '2K'],
    )
    await button('Replace Layer').click()
    await page.waitForFunction(() => window.output?.mode === 'replace' && !d.busy)
    assert.ok(await page.evaluate(() => window.output.images.length === 1 && window.pickedSubject))
    await page.evaluate(() => d.undo())
    await page.evaluate(() => window.closeInspector())
    await shot('toolbar')
    await button('Split Layers').click()
    await button('Decompose into Layers').waitFor()
    assert.equal(await button('Decompose into Layers').getAttribute('aria-pressed'), 'true')
    const model = page.getByRole('combobox', { name: 'Model', exact: true })
    assert.ok(await model.isDisabled())
    assert.equal(await model.locator('.ui-select-value').textContent(), 'Google: Nano Banana 3')
    assert.equal(await model.evaluate(el => el.value), 'google/gemini-nano-banana-3')
    const planes = field('Layers, back to front')
    const defaults = 'Clean Background\nForeground Subject'
    assert.equal(await planes.inputValue(), defaults)
    await chooseSelect('Resolution', '8K')
    await shot('decompose')
    await planes.fill('Background\n1\n2\n3\n4')
    assert.ok(await button('Generate preview').isDisabled())
    await shot('invalid-planes')
    await planes.fill(defaults)
    await page.evaluate(() => { window.stall = true })
    await button('Generate preview').click()
    await page.getByText('Splitting into layers…', { exact: true }).waitFor()
    await shot('splitting')
    await button('Cancel generation').click()
    await button('Generate preview').waitFor()
    assert.equal(await button('Apply as Cutout Layers').count(), 0)
    await page.evaluate(() => { window.stall = false })
    await button('Generate preview').click()
    await button('Apply as Cutout Layers').waitFor()
    assert.deepEqual(
      await page.evaluate(() => [lastRequest.harness, lastRequest.model, lastRequest.imageOptions.editMode,
        lastRequest.imageOptions.imageSize, lastRequest.planes]),
      ['openrouter', 'google/gemini-nano-banana-3', 'decompose', '8K', defaults.split('\n')],
    )
    assert.match(await button('Preview Foreground Subject').locator('img').evaluate(
      (el) => getComputedStyle(el).backgroundImage), /repeating-conic-gradient/)
    await shot('cutouts')
    await button('Apply as Cutout Layers').click()
    await button('Foreground Subject').waitFor()
    await shot('stack')
    await page.evaluate(() => d.undo())
    assert.equal(await button('Foreground Subject').count(), 0)
    await page.setViewportSize({ width: 860, height: 740 })
    await button('Mountain sunset').click()
    await button('Split Layers').click()
    await planes.fill('ފަހަތް މަންޒަރު\nގަސް')
    await shot('split-narrow')
    await button('Generate preview').click()
    await button('Apply as Cutout Layers').waitFor()
    await shot('preview-narrow')
    await button('Discard').click()
    await button('Inpaint Masked Region').click()
    await shot('narrow', 'AI Edit')
    await page.evaluate(() => {
      window.stall = true
    })
    await button('Generate preview').click()
    await button('Cancel generation').waitFor()
    await shot('loading', 'AI Edit')
    await button('Cancel generation').click()
    await button('Generate preview').waitFor()
    assert.equal(await button('Variant 1').count(), 0)
    await page.evaluate(() => {
      window.stall = false
      window.fail = true
    })
    await button('Generate preview').click()
    await page.getByRole('alert').waitFor()
    await shot('error', 'AI Edit')
    await page.evaluate(() => {
      window.missingNano = true
    })
    await button('Registration / card').click()
    assert.equal(await button('Split Layers').count(), 0)
    await section('Color Grading').click()
    await shot('styled', 'Color Grading')
    await button('Mountain sunset').click()
    await button('Split Layers').click()
    await page.getByText('Splitting into layers requires Google: Nano Banana 3 via OpenRouter.').waitFor()
    assert.equal(await button('Generate preview').count(), 0)
    await shot('missing-model')
    await page.evaluate(() => { window.empty = true })
    await button('Refresh').click()
    await button('Set up OpenRouter').waitFor()
    await shot('setup', 'AI Edit')
    await page.setViewportSize({ width: 740, height: 740 })
    await button('Layers').click()
    await shot('compact')
    const panel = await page.getByRole('complementary', { name: 'Design layers' }).boundingBox()
    const stage = await page.locator('.stage').boundingBox()
    assert.ok(stage.x >= panel.x + panel.width && stage.width >= 180)
    assert.deepEqual(errors, [])
    await page.close()
  }
})
