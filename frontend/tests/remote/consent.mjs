// From frontend, with playwright-core on NODE_PATH, run node tests/remote/consent.mjs.
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { build } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const output = resolve('../agentdocs/_phone-settings-shots')
mkdirSync(output, { recursive: true })

const fixture = `
  export const isMac = true
  export const studio = window.studioFixture = { projectId: 'sample', project: { name: 'Island notes' }, switching: false }
  export function onWorkspaceChanged() { return () => {} }
  const status = window.fixture = { state: 'off', savedTunnelHost: 'saved.example.com', savedLocalPort: 19191, mode: '', project: 'Island notes', relay: false, endpoint: '', localPort: 0, ephemeral: false, error: '', expiresAt: 0 }
  window.cfStatus = { available: false, version: '', installHint: 'brew install cloudflared' }
  window.calls = []
  function makeQR() {
    // Deliberately unscannable placeholder for the invitation.
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 41
    const ctx = canvas.getContext('2d')
    for (let x = 2; x < 39; x++) for (let y = 2; y < 39; y++) {
      if ((x * y + x + y) % 7 < 3) ctx.fillRect(x, y, 1, 1)
    }
    return canvas.toDataURL()
  }
  export const RemoteService = window.remoteFixture = {
    async Status() {
      const snapshot = {...status}
      if (window.delayPoll) await new Promise(resolve => { window.releasePoll = resolve })
      return snapshot
    },
    async CloudflaredStatus() {
      return {...window.cfStatus}
    },
    Start(relay) {
      window.calls.push(['start', relay])
      return Object.assign(status, {state: 'waiting', mode: relay ? 'relay' : 'local', relay: !!relay, endpoint: relay || '', ephemeral: false, expiresAt: Date.now() + 120000, qr: makeQR()})
    },
    StartWithOptions(opts) {
      window.calls.push(['startOptions', opts.mode])
      return Object.assign(status, {
        state: window.failStart ? 'error' : 'starting',
        lastError: window.failStart ? 'Check the token in Cloudflare Zero Trust and try again.' : '',
        mode: opts.mode,
        relay: true,
        endpoint: opts.hostname ? 'wss://' + opts.hostname : '',
        localPort: opts.localPort || 18787,
        ephemeral: opts.mode === 'cloudflare_quick',
        expiresAt: 0,
        qr: '',
      })
    },
    RestartTunnel() {
      window.calls.push(['restart'])
      return Object.assign(status, { state: 'starting', lastError: '', tunnelHealthy: false })
    },
    Stop() {
      window.calls.push(['stop'])
      return Object.assign(status, {state: 'off', mode: '', relay: false, endpoint: '', localPort: 0, ephemeral: false, qr: '', error: ''})
    }
  }
`
const result = await build({
  configFile: false, logLevel: 'error',
  plugins: [svelte(), {
    name: 'consent-fixture', enforce: 'pre',
    resolveId(id) {
      if (/\/(ContextMenu\.svelte|workspace\.svelte|api\/workspace|internal\/desktop)$/.test(id)) return '\0fixture'
    },
    load(id) { if (id === '\0fixture') return fixture },
  }],
  build: { write: false, rollupOptions: { input: resolve('tests/remote/consent.js'), output: { format: 'iife' } } },
})
const browser = await chromium.launch({ headless: true, executablePath: process.env.CHROMIUM_PATH || undefined })
try {
  for (const dark of [false, true]) for (const narrow of [false, true]) {
    const page = await browser.newPage({ viewport: { width: 900, height: 1100 }, reducedMotion: 'reduce' })
    page.setDefaultTimeout(4000)
    await page.route('**/*', route => route.abort())
    await page.setContent('<div class="app" style="color-scheme:light"><main style="container:preferences / inline-size;width:530px;align-self:start;height:fit-content;padding:16px;background:var(--surface)"></main></div>')
    for (const file of result.output) {
      if (file.type === 'chunk') await page.addScriptTag({ content: file.code })
      else if (file.fileName.endsWith('.css')) await page.addStyleTag({ content: file.source })
    }
    const button = name => page.getByRole('button', { name, exact: true })
    const checkSingleRowRoutes = async label => {
      const routes = page.locator('.routes button')
      if (await routes.count() === 0) return
      assert.equal(await routes.count(), 3, `${label}: expected 3 route pills`)
      const tops = await routes.evaluateAll(els => els.map(el => el.getBoundingClientRect().top))
      for (let i = 1; i < tops.length; i++) {
        assert(Math.abs(tops[i] - tops[0]) <= 1, `${label}: route pills wrapped onto multiple rows: ${JSON.stringify(tops)}`)
      }
    }
    const shot = async name => {
      assert.equal(await page.getByRole('switch').count(), 0)
      assert.equal(await page.getByRole('checkbox').count(), 0)
      const bodyText = await page.locator('main').innerText()
      assert(!/[▸▼]/.test(bodyText), `${name}: disclosure chevron found in UI`)
      if (name.endsWith('confirm') || name.endsWith('restore-error')) {
        assert.match(await page.getByRole('alert').innerText(), /Unpair this phone\?.*projects, AI chat, and live Browser pages/)
      }
      await checkSingleRowRoutes(name)
      assert(await page.locator('main').evaluate(el => el.scrollWidth <= el.clientWidth), `${name}: horizontal overflow detected`)
      await page.locator('main').screenshot({ path: resolve(output, name + '.png') })
    }
    const refresh = changes => page.evaluate(async changes => {
      Object.assign(window.fixture, changes)
      await window.phone.refresh()
    }, changes)

    const prefix = (dark ? 'dark-' : 'light-') + (narrow ? 'narrow-' : 'normal-')
    await page.evaluate(({ narrow, dark }) => {
      window.calls = []
      document.querySelector('main').style.width = narrow ? '310px' : '530px'
      document.querySelector('.app').style.colorScheme = dark ? 'dark' : 'light'
    }, { narrow, dark })
    await button('Wi-Fi').click()

    // Default Wi-Fi view (and verify pairing works with no project open).
    await button('Show QR code').waitFor()
    await shot(prefix + 'default')

    await page.evaluate(() => { window.studioFixture.project = undefined })
    await refresh({ project: '' })
    assert.equal(await button('Show QR code').isEnabled(), true, `${prefix}: pairing must stay enabled with no open project`)
    await shot(prefix + 'no-project')
    await page.evaluate(name => { window.studioFixture.project = { name } }, narrow ? 'ދިވެހި ލިޔުން' : 'Island notes')
    await refresh({ project: narrow ? 'ދިވެހި ލިޔުން' : 'Island notes' })

    // Cloudflare missing -> quick -> custom domain -> starting
    await button('Cloudflare').click()
    await page.getByText('brew install cloudflared').waitFor()
    await shot(prefix + 'cf-missing')
    await page.evaluate(() => {
      window.cfStatus = { available: true, version: 'cloudflared version 2025.4.0', installHint: 'brew install cloudflared' }
    })
    await button('Check again').click()
    await button('Start Quick Tunnel').waitFor()
    await shot(prefix + 'cf-quick')
    await button('Start Quick Tunnel').click()
    await shot(prefix + 'quick-starting')
    await refresh({ state: 'expired', mode: '', ephemeral: false })
    await shot(prefix + 'quick-expired')
    await button('Generate new code').click()
    await button('Cancel').click()
    await button('Use custom domain').click()
    assert.equal(await page.getByPlaceholder('edzet.example.com').inputValue(), 'saved.example.com')
    assert.equal(await page.getByRole('spinbutton').inputValue(), '19191')
    await page.getByRole('spinbutton').fill('19999')
    await page.getByPlaceholder('edzet.example.com').fill('edzet.example.com')
    await page.getByPlaceholder('Paste Cloudflare Zero Trust token').fill('secret-sample-token')
    await shot(prefix + 'cf-named')
    await page.evaluate(() => window.failStart = true)
    await button('Start Tunnel').click()
    await page.getByText(/Check the token/).waitFor()
    assert.equal(await page.getByPlaceholder('Paste Cloudflare Zero Trust token').inputValue(), '')
    assert.equal(await page.getByPlaceholder('edzet.example.com').inputValue(), 'edzet.example.com')
    assert.equal(await page.getByRole('spinbutton').inputValue(), '19999')
    await shot(prefix + 'cf-error')
    await page.evaluate(() => window.failStart = false)
    await page.getByPlaceholder('Paste Cloudflare Zero Trust token').fill('fixture')
    await button('Start Tunnel').click()
    await page.getByText('Starting Cloudflare Tunnel…').waitFor()
    await shot(prefix + 'cf-starting')
    await refresh({ state: 'expired', mode: '', endpoint: '' })
    assert.equal(await button('Generate new code').isEnabled(), false)
    await shot(prefix + 'named-expired')
    await page.getByPlaceholder('Paste Cloudflare Zero Trust token').fill('fixture')
    await button('Generate new code').click()
    await button('Cancel').click()

    // Custom Relay
    await button('Relay').click()
    await page.getByRole('textbox').fill('wss://relay.example.com')
    await shot(prefix + 'relay')
    if (!narrow) {
      await button('Wi-Fi').click()
      await button('Show QR code').click()
    } else {
      await button('Connect').click()
    }
    await page.getByRole('img').waitFor()
    await shot(prefix + 'scan')

    // Expired -> re-start -> connected -> reconnecting -> offline -> unpair confirm
    await refresh({ state: 'expired', qr: '' })
    await shot(prefix + 'expired')
    await button('Generate new code').click()
    await page.getByRole('img').waitFor()
    await refresh({ state: 'connected', mode: 'cloudflare_named', relay: true, endpoint: 'wss://edzet.example.com',
      lanHint: 'ws://192.168.1.12:51234', connectedSince: Date.now() - 3780000, tunnelHealthy: true,
      cloudflaredVersion: 'cloudflared version 2025.4.0', qr: '' })
    await page.getByText('Active project').waitFor()
    await shot(prefix + 'connected')
    await refresh({ state: 'disconnected', tunnelHealthy: false })
    await shot(prefix + 'reconnecting')
    await refresh({ lastError: 'Tunnel token rejected. Check the token in Cloudflare Zero Trust.' })
    await shot(prefix + 'disconnected')
    await button('Restart tunnel').click()
    await page.getByText('Restarting tunnel…').waitFor()
    assert.equal(await button('Cancel').count(), 0)
    await shot(prefix + 'restart')
    await refresh({ state: 'paired', tunnelHealthy: true })
    await page.getByText('Phone offline').waitFor()
    await shot(prefix + 'offline')
    await button('Unpair').click()
    await shot(prefix + 'confirm')
    assert(await button('Cancel').evaluate(el => el === document.activeElement))
    await page.keyboard.press('Escape')
    assert(await button('Unpair').evaluate(el => el === document.activeElement))
    await button('Unpair').click()
    await page.evaluate(() => {
      window.delayPoll = true
      window.phone.refresh()
      window.delayPoll = false
    })
    await button('Unpair').click()
    await page.evaluate(() => window.releasePoll())
    await button('Wi-Fi').waitFor()
    assert.equal(await page.evaluate(() => window.phone.paired), false)
    await page.evaluate(() => {
      window.cfStatus = { available: false, version: '', installHint: 'brew install cloudflared' }
    })
    const relay = narrow ? 'wss://relay.example.com' : ''
    assert.deepEqual(await page.evaluate(() => window.calls), [
      ['startOptions', 'cloudflare_quick'], ['startOptions', 'cloudflare_quick'], ['stop'],
      ['startOptions', 'cloudflare_named'], ['startOptions', 'cloudflare_named'],
      ['startOptions', 'cloudflare_named'], ['stop'],
      ['start', relay], ['start', relay], ['restart'], ['stop'],
    ])
    await refresh({ state: 'disconnected', project: '', error: 'Could not restore the saved phone.' })
    await button('Unpair').click()
    await shot(prefix + 'restore-error')
    await button('Unpair').click()
    await button('Wi-Fi').waitFor()
    await refresh({ state: 'paired', mode: 'local', error: '' })
    await page.evaluate(() => delete window.remoteFixture.RestartTunnel)
    await button('Restart tunnel').click()
    await page.getByText(/Restart Edzet to reconnect/).waitFor()
    assert(await page.evaluate(() => window.phone.paired))
    await shot(prefix + 'no-binding')
    await page.close()
  }
} finally {
  await browser.close()
}
