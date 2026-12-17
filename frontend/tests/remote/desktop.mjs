// Run by TestAndroidRemote and TestPhoneDesktopChat. Use the real App and Wails JS event runtime
// in headless Chromium, with local fixture reads in place of native bindings.
import { createRequire } from 'node:module'
import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { createInterface } from 'node:readline'
import { createServer } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const lines = createInterface({ input: process.stdin })[Symbol.asyncIterator]()
const workspace = JSON.parse((await lines.next()).value)
const output = resolve(workspace.testChat ? '../agentdocs/_135-desktop' : '../agentdocs/_remote-checks')
const bindings = 'bindings/edzet/internal/desktop'
const methods = {}
for (const file of readdirSync(bindings).filter(name => name.endsWith('service.ts'))) {
  const source = readFileSync(resolve(bindings, file), 'utf8')
  for (const [, name, id] of source.matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) methods[id] = name
}
const server = await createServer({
  configFile: false, cacheDir: resolve(output, 'vite'), logLevel: 'silent',
  define: {
    __EDZET_VERSION__: JSON.stringify(JSON.parse(readFileSync('package.json', 'utf8')).version),
    __METHODS__: JSON.stringify(methods),
  },
  server: { host: '127.0.0.1', port: 0, hmr: false },
  plugins: [svelte(), {
    name: 'remote-test-bindings', enforce: 'pre',
    resolveId(id) {
      if (id.endsWith('/core/capability')) return resolve('tests/remote/fixture.js')
    },
  }],
})
await server.listen()
const browser = await chromium.launch({ headless: true })
try {
  const page = await browser.newPage({ viewport: { width: 1150, height: 740 }, reducedMotion: 'reduce' })
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
  if (workspace.testChat) {
    workspace.browserId = 'trail'
    for (const [id, kind, title, body] of [
      ['deck', 'presentation', 'Island visit', '# Island visit\n\nA brief tour.\n\n---\n\n# Observations\n\nTide patterns.'],
      ['grid', 'spreadsheet', 'Survey data', ''],
      ['trail', 'browser', 'Research trail', ''],
      ['notes', 'note', 'Field notes', Array.from({ length: 75 }, (_, i) => 'Observation ' + i).join('\n\n')],
    ]) workspace.files.push({ ...workspace.files[0], id, kind, title, body })
  }
  await page.addInitScript(value => { window.fixture = value }, workspace)
  await page.goto(origin)
  await page.route("**/edzet-media/assets/{sunrise,sunset}.png", route => route.fulfill({ path: resolve(output, route.request().url().split("/").pop()) }))
  const shot = async (text, state) => {
    await page.getByText(text, { exact: false }).first().waitFor({ state: 'visible', timeout: 10000 })
    await page.screenshot({ path: resolve(output, state + '.png') })
  }
  if (workspace.testChat) {
    page.on('pageerror', error => console.error(error.message))
    await page.waitForFunction(async () => {
      const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
      return studio.projectId && !studio.loading && !studio.switching
    }, null, { timeout: 8000 })
    await page.evaluate(async () => {
      const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
      await studio.selectDocument(window.fixture.files[0].id)
    })
  }
  await shot('The tide turned', 'before').catch(async err => {
    await page.screenshot({ path: resolve(output, 'startup-error.png') })
    throw err
  })
  if (workspace.testChat) {
    const { checkChat } = await import('./chat.mjs')
    await checkChat(page, lines, output)
  } else await android(page, shot)
} finally {
  await browser.close()
  await server.close()
}

async function android(page, shot) {
  // Register only the host-mounted Browser tab, without executing plugin scripts.
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    const { workspaceMode } = await import('/src/lib/stores/mode.svelte.ts')
    const { BROWSER_TAB_MODE: mode } = await import('/src/lib/browser/feature.svelte.ts')
    const { assistant } = await import('/src/lib/stores/assistant.svelte.ts')
    const { modelPicker } = await import('/src/lib/stores/modelPicker.svelte.ts')
    const h = 'p.openrouter.openrouter'
    const id = 'google/gemini-survey-299:free'
    assistant.preference.provider = h
    assistant.preference.models[h] = id
    assistant.models[h] = [{ id, label: 'Gemini Survey', efforts: ['low', 'medium', 'high'] }]
    modelPicker.favorites = new Set([h + ':reef/report'])
    modelPicker.thinkingLevels = { [h + ':' + id]: 'medium' }
    // Deliberately differ from the first-ranked fallback model.
    modelPicker.picks = () => [{ id: 'best', entry: modelPicker.entriesFor(h).find(e => e.baseId === id), level: 'low' }]
    const tab = { pluginId: 'browser', label: 'Browser', title: 'Browser', slot: true }
    plugins.list = [{ id: 'browser', enabled: true }]
    plugins.workspaceTabs = [{ ...tab, id: 'browser', key: mode, mode }]
    workspaceMode.registerTab({ ...tab, id: mode })
  })
  // Mount a local Chromium page at the native surface anchor. Only this iframe
  // can be captured, and its input coordinates are relative to its own bounds.
  const viewport = { width: 480, height: 600 }
  const surface = page.locator('iframe[name="study"]')
  const html = `<!doctype html><style>
    body { margin:0; font:22px system-ui; text-align:center; color:#073d4b }
    section { height:100vh; box-sizing:border-box; padding:64px 18px; background:#eaf7f5 }
    button { display:block; margin:auto; width:80%; height:18vh; position:absolute;
      inset:41vh 10% auto; background:#087e77; color:white; border:0; font:600 24px system-ui; border-radius:14px }
    button:disabled { background:#64409f }
    section + section { background:#f6c26a; padding-top:25vh }
  </style><section><h1>Lagoon study</h1>North reef · Field notes
    <button onclick="this.disabled=true; this.textContent='Observation saved'">Save observation</button>
  </section><section><h1>Survey results</h1>Three nesting sites<br>Clear water</section>`
  console.log('READY')
  for await (const line of lines) {
    const event = JSON.parse(line)
    if (event.name === 'frame') {
      const jpeg = await surface.screenshot({ type: 'jpeg', quality: 90 })
      console.log(JSON.stringify({ ...viewport, jpeg: jpeg.toString('base64') }))
      continue
    }
    if (event.name === 'input') {
      const study = page.frame({ name: 'study' })
      const bounds = await surface.boundingBox()
      await page.mouse.move(bounds.x + event.x * bounds.width, bounds.y + event.y * bounds.height)
      if (event.action === 'click') await page.mouse.down().then(() => page.mouse.up())
      if (event.action === 'scroll') {
        await page.mouse.wheel(0, event.dy)
        await study.waitForFunction(() => scrollY > 0, null, { timeout: 2000 })
      }
      console.log(JSON.stringify(await study.evaluate(() => ({
        clicked: document.querySelector('button').disabled, scrolled: scrollY > 0,
      }))))
      continue
    }
    const ack = await page.evaluate(event => {
      const result = new Promise(resolve => { window.ack = resolve })
      window._wails.dispatchWailsEvent(event)
      return Promise.race([result, new Promise(resolve => setTimeout(() => resolve({}), 5000))])
    }, event)
    if (event.name === 'remote:open' && ack.opened) {
      if (event.data.documentId === workspace.browserId) {
        await page.locator('.browser-viewport .native-placeholder').evaluate((anchor, { html, viewport }) => {
          const frame = document.createElement('iframe')
          frame.name = 'study'
          frame.style.cssText = 'position:absolute;inset:0;margin:auto;border:none'
          frame.width = viewport.width
          frame.height = viewport.height
          frame.srcdoc = html
          anchor.appendChild(frame)
        }, { html, viewport })
        await page.frameLocator('iframe[name="study"]').getByRole('button').waitFor({ timeout: 3000 })
        await page.screenshot({ path: resolve(output, 'browser.png') })
      } else await shot('Island observations', 'after')
    }
    console.log(JSON.stringify(ack))
  }
}
