// Run from frontend with playwright-core on NODE_PATH and headless Chromium installed.
import assert from 'node:assert/strict'
import { mkdirSync, readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const { chromium } = createRequire(import.meta.url)('playwright-core')
test('compact activity, tool inspection and direct child navigation', async t => {
  const source = readFileSync('bindings/edzet/internal/desktop/chatservice.ts', 'utf8')
  const methods = {}
  for (const [, name, id] of source.matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) methods[id] = name
  const server = await createServer({
    configFile: false, cacheDir: resolve('node_modules/.vite-chat-activity'), logLevel: 'silent',
    define: { __EDZET_VERSION__: '"test"', __METHODS__: JSON.stringify(methods) },
    server: { host: '127.0.0.1', port: 0, hmr: false, fs: { allow: [resolve('..')] } },
    plugins: [svelte(), { name: 'chat-activity', transformIndexHtml: html => html.replace('/src/main.ts', '/tests/chatActivity-fixture.js') }],
  })
  t.after(() => server.close())
  await server.listen()
  const browser = await chromium.launch({ headless: true })
  t.after(() => browser.close())
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  const output = resolve('../agentdocs/_chat-activity')
  if (process.env.EDZET_CHAT_SCREENSHOTS) mkdirSync(output, { recursive: true })
  for (const [width, theme] of [[340, 'light'], [440, 'dark']]) {
    const page = await browser.newPage({ viewport: { width: 1060, height: 718 }, reducedMotion: 'reduce' })
    page.setDefaultTimeout(6000)
    const errors = []
    page.on('pageerror', e => { errors.push(e.message); console.error(e.message) })
    await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
    await page.goto(origin, { timeout: 60000 })
    const chat = page.locator('#bottom-chat')
    const click = selector => chat.locator(selector).click()
    async function shot(state) {
      await page.evaluate(() => document.fonts.ready)
      const wide = await chat.evaluate(el => [...el.querySelectorAll('.timeline,.activity-line,.flow,.call,.inspector,.scroller,.branch,.foot')]
        .filter(el => el.scrollWidth > el.clientWidth + 1).map(el => el.className))
      assert.deepEqual(wide, [], state)
      if (process.env.EDZET_CHAT_SCREENSHOTS) await chat.screenshot({ path: resolve(output, width + '-' + state + '.png'), animations: 'disabled' })
    }
    await chat.locator('.tools').waitFor()
    await page.addStyleTag({ content: '#bottom-chat { --chat-width:' + width + 'px !important } .app { color-scheme:' + theme + ' !important }' })
    await shot('parent')
    assert.equal(await chat.locator('.step').count(), 0)
    await click('.tools')
    await chat.locator('.flow > svg path[d^="M"]').waitFor({ state: 'attached' })
    assert.equal(await chat.locator('.step').count(), 8)
    assert.match(await chat.locator('.flow > svg path').getAttribute('d'), /a[0-9]/)
    await shot('expanded')
    await click('.failure')
    await click('.call button')
    assert.match(await chat.locator('.call').innerText(), /edzet_edit_canvas/)
    assert.doesNotMatch(await chat.locator('.call').innerText(), /private-fixture/)
    await shot('failure')
    await click('.tools')
    await click('.disclosure')
    await click('.agents .heading')
    await shot('thought')
    await click('.agents .heading')
    await click('.disclosure')
    await click('.tools')
    await chat.locator('[data-chat-prompt]').fill('Draft')
    await click('[data-subagent="agent0"]')
    await chat.getByText('I found four source entries in the notes.').waitFor()
    assert.equal(await chat.locator('.parent').innerText(), 'Sub-agent of Reef guide')
    await shot('child')
    await click('.delegation')
    await click('.inspector .call button')
    await shot('delegation')
    await click('.foot button')
    await shot('confirm')
    await page.keyboard.press('Escape')
    await page.keyboard.press('Escape')
    assert.equal(await page.evaluate(() => document.activeElement.dataset.subagent), 'agent0')
    assert.equal(await chat.locator('[data-chat-prompt]').inputValue(), 'Draft')
    assert.equal(await chat.locator('.step:visible').count(), 8)
    await click('[data-subagent="agent1"]')
    await shot('rtl')
    await click('.back')
    await click('[data-subagent="agent2"]')
    await shot('queued')
    await click('.foot button')
    await click('.stop')
    await chat.getByText('Task cancelled.').waitFor()
    await shot('cancelled')
    await click('.back')
    await page.evaluate(() => window.singleAgent())
    await shot('single')
    await click('.tools')
    assert.equal(await chat.locator('.tools .spin').count(), 1)
    assert.equal(await chat.locator('.step').count(), 0)
    await shot('live')
    await page.evaluate(() => window.failedAgent())
    await shot('clean')
    await click('.tools')
    await click('.step')
    await shot('one')
    await click('[data-subagent="agent0"]')
    await chat.getByText('The field notes could not be opened.').waitFor()
    await shot('failed')
    assert.deepEqual(errors, [])
    await page.close()
  }
})
