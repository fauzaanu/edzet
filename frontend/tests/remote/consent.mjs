// From frontend, with playwright-core on NODE_PATH, run node tests/remote/consent.mjs.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { build } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const output = resolve('../agentdocs/_remote-consent/pairing')
const fixture = `
  export const isMac = true
  export const studio = { projectId: 'sample', project: { name: 'Island notes' } }
  const status = window.fixture = { state: 'off', project: studio.project.name, relay: false, error: '', expiresAt: 0 }
  window.calls = []
  export const RemoteService = {
    async Status() {
      const snapshot = {...status}
      if (window.delayPoll) await new Promise(resolve => { window.releasePoll = resolve })
      return snapshot
    },
    Start(relay) {
      window.calls.push(['start', relay])
      // Deliberately unscannable placeholder for the invitation.
      const canvas = document.createElement('canvas')
      canvas.width = canvas.height = 41
      const ctx = canvas.getContext('2d')
      for (let x = 2; x < 39; x++) for (let y = 2; y < 39; y++) {
        if ((x * y + x + y) % 7 < 3) ctx.fillRect(x, y, 1, 1)
      }
      return Object.assign(status, {state: 'waiting', relay: !!relay, expiresAt: Date.now() + 120000, qr: canvas.toDataURL()})
    },
    Stop() {
      window.calls.push(['stop'])
      return Object.assign(status, {state: 'off', qr: '', error: ''})
    }
  }
`
const result = await build({
  configFile: false, logLevel: 'error',
  plugins: [svelte(), {
    name: 'consent-fixture', enforce: 'pre',
    resolveId(id) {
      if (/\/(ContextMenu\.svelte|workspace\.svelte|internal\/desktop)$/.test(id)) return '\0fixture'
    },
    load(id) { if (id === '\0fixture') return fixture },
  }],
  build: { write: false, rollupOptions: { input: resolve('tests/remote/consent.js'), output: { format: 'iife' } } },
})
const browser = await chromium.launch({ headless: true })
try {
  const page = await browser.newPage({ reducedMotion: 'reduce' })
  page.setDefaultTimeout(4000)
  await page.route('**/*', route => route.abort())
  await page.setContent('<div class="app" style="color-scheme:light"><main style="container:preferences / inline-size;width:530px;padding:16px;background:var(--surface)"></main></div>')
  for (const file of result.output) {
    if (file.type === 'chunk') await page.addScriptTag({ content: file.code })
    else if (file.fileName.endsWith('.css')) await page.addStyleTag({ content: file.source })
  }
  const button = name => page.getByRole('button', { name, exact: true })
  const shot = async name => {
    assert.equal(await page.getByRole('switch').count(), 0)
    assert.equal(await page.getByRole('checkbox').count(), 0)
    if (!name.endsWith('restore-error')) {
      assert(await scope.isVisible())
      assert.match(await scope.innerText(), /view and control live Browser pages in this project, including sites where you’re signed in/)
    }
    if (name.endsWith('confirm') || name.endsWith('restore-error')) {
      assert.match(await page.getByRole('alert').innerText(), /Revoke access to this project’s Chat and files.*no longer be able to view or control live Browser pages, including sites where you’re signed in/)
    }
    assert(await page.locator('main').evaluate(el => el.scrollWidth <= el.clientWidth))
    await page.locator('main').screenshot({ path: resolve(output, name + '.png') })
  }
  const refresh = changes => page.evaluate(async changes => {
    Object.assign(window.fixture, changes)
    await window.phone.refresh()
  }, changes)
  const scope = page.getByText(/read and manage project chats.*desktop AI providers.*AI tools can change existing files/)
  for (const narrow of [false, true]) {
    const prefix = narrow ? 'narrow-' : 'normal-'
    if (narrow) {
      await page.evaluate(() => {
        document.querySelector('main').style.width = '310px'
        document.querySelector('.app').style.colorScheme = 'dark'
      })
      await refresh({ project: 'ދިވެހި ލިޔުން' })
    }
    await scope.waitFor()
    await shot(prefix + 'default')
    await button('Internet relay').click()
    await page.getByRole('textbox').fill('wss://relay.example.com')
    await shot(prefix + 'relay')
    if (!narrow) await button('Same Wi-Fi').click()
    await button('Connect phone').click()
    await page.getByRole('img').waitFor()
    await scope.waitFor()
    await shot(prefix + 'scan')
    await refresh({ state: 'expired', qr: '' })
    await shot(prefix + 'expired')
    await button('Same Wi-Fi').click()
    await button('Connect phone').click()
    await refresh({ state: 'connected', qr: '' })
    await scope.waitFor()
    await shot(prefix + 'connected')
    await refresh({ state: 'disconnected' })
    await shot(prefix + 'reconnecting')
    await refresh({ state: 'paired' })
    await shot(prefix + 'offline')
    await button('Unpair phone').click()
    await shot(prefix + 'confirm')
    assert(await button('Cancel').evaluate(el => el === document.activeElement))
    await button('Cancel').click()
    assert(await button('Unpair phone').evaluate(el => el === document.activeElement))
    await button('Unpair phone').click()
    await page.evaluate(() => {
      window.delayPoll = true
      window.phone.refresh()
      window.delayPoll = false
    })
    await button('Unpair').click()
    await page.evaluate(() => window.releasePoll())
    await button('Connect phone').waitFor()
    assert.equal(await page.evaluate(() => window.phone.paired), false)
  }
  assert.deepEqual(await page.evaluate(() => window.calls), [
    ['start', ''], ['start', ''], ['stop'],
    ['start', 'wss://relay.example.com'], ['start', ''], ['stop'],
  ])
  await refresh({ state: 'disconnected', project: '', error: 'Could not restore the saved phone.' })
  await button('Unpair phone').click()
  await shot('narrow-restore-error')
  await page.evaluate(() => {
    document.querySelector('main').style.width = '530px'
    document.querySelector('.app').style.colorScheme = 'light'
  })
  await shot('normal-restore-error')
  await button('Unpair').click()
  await button('Connect phone').waitFor()
} finally {
  await browser.close()
}
