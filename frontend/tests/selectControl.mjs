// Run with playwright-core on NODE_PATH. Set EDZET_SELECT_SCREENSHOTS to capture the visual matrix.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'
import { assertRowSpacing } from './rowSpacing.mjs'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const root = fileURLToPath(new URL('..', import.meta.url))
const output = process.env.EDZET_SELECT_SCREENSHOTS

test('Edzet comboboxes in Documents, Citations, Plugins and Settings', async t => {
  const server = await createServer({
    root, configFile: false, cacheDir: resolve(root, 'node_modules/.vite-select'), logLevel: 'error',
    define: { __EDZET_VERSION__: '"test"' },
    resolve: { alias: { '@lucide/svelte': resolve(root, 'src/lib/ui/icons/solarExports.ts') } },
    server: { host: '127.0.0.1', port: 0, hmr: false },
    plugins: [svelte(), {
      name: 'select-test', enforce: 'pre',
      resolveId(id) {
        if (id === '/tests/SelectFixture.svelte') return resolve(root, 'tests/SelectFixture.svelte')
        if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability') return resolve(root, 'tests/remote/fixture.js')
      },
      load(id) {
        if (id === resolve(root, 'tests/SelectFixture.svelte')) return fixture
      },
    }],
  })
  t.after(() => server.close())
  await server.listen()
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  const browser = await chromium.launch({ headless: true })
  t.after(() => browser.close())

  for (const theme of ['light', 'dark']) {
    const page = await browser.newPage({
      viewport: { width: 1280, height: 800 }, reducedMotion: 'reduce', colorScheme: theme,
      deviceScaleFactor: output ? 2 : 1,
    })
    page.setDefaultTimeout(10000)
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
    await page.addInitScript(theme => {
      window.fixture = {
        projectId: 'notes', projectName: 'Field notes', settings: [{ key: 'theme', value: theme, version: 1 }],
        files: [{
          id: 'note', projectId: 'notes', kind: 'note', title: 'Lagoon survey', direction: 'auto',
          body: 'At low tide the reef appears just above the water. A narrow channel runs along the eastern edge.',
          updatedAt: '2026-12-24T01:00:00Z', version: 1,
        }],
      }
      window.ack = () => {}
    }, theme)
    await page.goto(origin, { timeout: 60000 })
    await page.waitForFunction(async () => {
      const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
      return studio.projectId && !studio.loading && !studio.switching
    }, null, { timeout: 60000 })
    await page.evaluate(async () => {
      const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
      const { editor } = await import('/src/lib/stores/editor.svelte.ts')
      const { layout } = await import('/src/lib/stores/layout.svelte.ts')
      if (layout.rightOpen) layout.toggleChat()
      await studio.selectDocument('note')
      editor.view = 'reading'
      Object.assign(window, { layout, editor })
    })
    const menu = page.locator('.ui-select-menu:popover-open')
    const combo = name => page.getByRole('combobox', { name })
    const noNative = async () => assert.equal(await page.locator('select').count(), 0)
    async function shot(name) {
      if (output) await page.screenshot({ path: resolve(output, name + '-' + theme + '.png'), animations: 'disabled' })
    }
    async function checkMenu(trigger) {
      await menu.waitFor()
      await noNative()
      assert.equal(await trigger.getAttribute('aria-controls'), await menu.getAttribute('id'))
      assert.equal(await menu.getAttribute('data-browser-cutout'), '8')
      const rows = menu.getByRole('option')
      await assertRowSpacing(rows, 'Select options')
      assert.equal(await menu.locator('[aria-selected="true"] svg').count(), 1)
      assert.ok(await menu.evaluate(panel => {
        const box = panel.getBoundingClientRect()
        return box.top >= 0 && box.left >= 0 && box.bottom <= innerHeight && box.right <= innerWidth &&
          [panel, ...panel.querySelectorAll('[role="option"]')].every(node => {
            const css = getComputedStyle(node)
            return ['Left', 'Right', 'Top', 'Bottom'].every(side =>
              css['border' + side + 'Width'] === (node === panel ? '1px' : '0px') &&
              css['border' + side + 'Color'] === css.borderLeftColor)
          })
      }))
    }

    const view = combo('Document view')
    await view.getByText('Reading').waitFor()
    const direction = page.locator('.capsule .direction [role="combobox"]')
    await direction.getByText('Auto').waitFor()
    await page.evaluate(() => document.fonts.ready)
    const geometry = () => page.locator('.capsule, .capsule button, .capsule .counts').evaluateAll(nodes =>
      nodes.map(node => node.getBoundingClientRect().toJSON()))
    const before = await geometry()
    await view.evaluate(button => button.addEventListener('change', event => {
      window.changed = [event.target.value, event.currentTarget.value]
    }))
    await view.click()
    await checkMenu(view)
    const bounds = await menu.boundingBox()
    assert.ok(bounds.y + bounds.height < (await view.boundingBox()).y)
    assert.deepEqual(await geometry(), before)
    await shot('document')
    await menu.getByRole('option', { name: 'Editing' }).click()
    assert.deepEqual(await page.evaluate(() => window.changed), ['editing', 'editing'])
    assert.equal(await page.evaluate(() => window.editor.view), 'editing')
    await view.getByText('Editing').waitFor()
    assert.deepEqual(await geometry(), before)
    await view.click()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    await view.getByText('Source').waitFor()
    assert.equal(await page.evaluate(() => window.editor.view), 'source')
    assert.deepEqual(await geometry(), before)
    await view.press('Space')
    await menu.waitFor()
    await page.keyboard.press('ArrowUp')
    await page.keyboard.press('Escape')
    assert.ok(await view.evaluate(node => node === document.activeElement && node.value === 'source'))
    assert.deepEqual(await geometry(), before)
    await direction.click()
    await checkMenu(direction)
    await shot('direction')
    await page.mouse.click(5, 5)
    await menu.waitFor({ state: 'detached' })

    await page.evaluate(() => window.layout.open('citations'))
    const style = combo('Citation style')
    await style.click()
    await checkMenu(style)
    await shot('citations')
    await page.keyboard.press('Escape')
    await page.evaluate(async () => {
      window.layout.close('citations')
      const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
      window.fixture.plugins = [{
        id: 'notes', name: 'Reading notes', enabled: true, source: 'bundled',
        settingsSchema: [{ key: 'title', label: 'Title', type: 'string' }],
      }]
      await plugins.sync()
      plugins.openPluginSettings('notes')
    })
    const scope = page.locator('[data-plugin-settings="notes"]').getByRole('combobox', { name: 'Save to' })
    await scope.getByText('All vaults').waitFor()
    const scopeBox = await scope.boundingBox()
    await scope.click()
    await checkMenu(scope)
    await shot('plugins')
    await menu.getByRole('option', { name: 'This vault' }).click()
    await scope.getByText('This vault').waitFor()
    assert.deepEqual(await scope.boundingBox(), scopeBox)
    await page.locator('.left-rail #controls-toggle').click()
    await page.locator('#settings-toggle').click()
    const category = page.locator('.settings-view').getByRole('combobox', { name: 'Appearance category' })
    await category.click()
    await checkMenu(category)
    await shot('settings')
    await page.keyboard.press('Escape')
    assert.ok(await category.isVisible())
    await noNative()
    await page.evaluate(() => { window.layout.close('controls'); window.layout.close('files') })
    await page.setViewportSize({ width: 390, height: 580 })
    const sections = combo('Settings section')
    await sections.waitFor()
    await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done()))))
    await sections.click()
    await checkMenu(sections)
    await shot('compact')
    await page.keyboard.press('Escape')

    // Exercise typed bindings, resets and live snippets without modifying product call sites.
    await page.evaluate(async () => {
      const { mount, default: Fixture } = await import('/tests/SelectFixture.svelte')
      const target = document.createElement('div')
      target.className = 'app'
      target.style.cssText = 'position:fixed;inset:0;background:var(--paper);padding:20px;z-index:10000'
      target.dataset.theme = document.querySelector('.app').dataset.theme
      document.body.append(target)
      mount(Fixture, { target })
    })
    const number = combo('Count')
    await shot('closed')
    await number.click()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    assert.deepEqual(await page.evaluate(() => window.count()), [3, '3'])
    await number.press('Home')
    await page.keyboard.press('Enter')
    assert.deepEqual(await page.evaluate(() => window.count()), [1, '1'])
    await number.press('End')
    await page.evaluate(() => window.rename())
    await menu.getByRole('option', { name: 'Three columns' }).waitFor()
    await shot('groups')
    await page.keyboard.press('Escape')
    await number.press('t')
    await page.keyboard.press('h')
    await page.keyboard.press('Enter')
    assert.deepEqual(await page.evaluate(() => window.count()), [3, '3'])
    const reset = combo('Add field')
    await reset.click()
    await shot('add-field')
    await menu.getByRole('group', { name: 'Fields' }).getByText('Title').click()
    assert.equal(await page.evaluate(() => window.added), 'title')
    await reset.getByText('Choose').waitFor()
    await reset.click()
    await menu.waitFor()
    await page.evaluate(() => document.dispatchEvent(new Event('scroll')))
    await menu.waitFor({ state: 'detached' })
    const rtl = combo('Language')
    await rtl.click()
    await checkMenu(rtl)
    await shot('rtl')
    assert.ok(await menu.evaluate(node => getComputedStyle(node).direction === 'rtl'))
    await page.keyboard.press('Escape')
    assert.ok(await combo('Disabled').isDisabled())
    const long = combo('Long list')
    await long.press('End')
    await menu.waitFor()
    const last = menu.getByRole('option').last()
    await last.waitFor()
    assert.ok(await last.evaluate(row => {
      const panel = row.closest('[role="listbox"]')
      const rect = panel.getBoundingClientRect()
      return panel.scrollTop > 0 && rect.top >= 0 && rect.bottom <= innerHeight &&
        row.getBoundingClientRect().bottom <= rect.bottom && panel.scrollWidth === panel.clientWidth
    }))
    await shot('scroll')
    await page.keyboard.press('Enter')
    assert.equal(await long.evaluate(node => node.value), '49')
    assert.deepEqual(errors, [])
    await page.close()
  }
})

// Served from memory so the fixture uses exactly the same compiler and CSS as the app.
const fixture = `
  <script module>
    export { mount } from 'svelte'
  </script>
  <script>
    import Select from '/src/lib/ui/Select.svelte'
    let count = $state(1)
    let label = $state('Three')
    let ref = $state()
    window.count = () => [count, ref.value]
    window.rename = () => label = 'Three columns'
  </script>
  <div style="display:grid;gap:12px;align-content:start;width:100%">
    <Select label="Count" bind:value={count} bind:ref>
      <optgroup label="Columns">
        <option value={1}>One</option>
        <option value={2} disabled>Two</option>
        <option value={3}>{label}</option>
      </optgroup>
    </Select>
    <Select label="Add field" size="sm" options={[{ id: '', label: 'Choose' }]}
      groups={[{ label: 'Fields', options: [{ id: 'title', label: 'Title' }] }]}
      onchangecapture={event => { window.added = event.currentTarget.value; event.currentTarget.value = '' }} />
    <Select label="Language" value="dv" dir="rtl"
      options={[{ id: 'dv', label: 'ދިވެހި' }, { id: 'en', label: 'English' }]} />
    <Select label="Long list" options={Array.from({ length: 50 }, (_, i) => ({
      id: String(i), label: i === 49 ? 'A very long option that wraps in a narrow viewport without overflowing' : 'Entry ' + i
    }))} />
    <Select label="Disabled" disabled options={[{ id: 'none', label: 'Unavailable' }]} />
  </div>
`
