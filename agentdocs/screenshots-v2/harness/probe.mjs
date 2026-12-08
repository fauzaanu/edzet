// Quick probe: load a scene headless, report console errors and missing mock
// handlers, and save a screenshot to out/probe.png.
import { start } from './server.mjs'
import { chromium } from './node_modules/playwright-core/index.mjs'

const scene = process.argv[2] ?? 'home'
const server = await start()
const browser = await chromium.launch({ headless: true })
const page = await browser.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 1 })
page.on('console', m => { if (m.type() === 'error' || m.type() === 'warning') console.log('[console]', m.type(), m.text().slice(0, 300)) })
page.on('pageerror', e => console.log('[pageerror]', e.message))
await page.goto(`http://127.0.0.1:5199/?scene=${scene}`)
await page.waitForTimeout(3000)
console.log('missing:', await page.evaluate(() => [...(window.__mock?.missing ?? [])]))
await page.screenshot({ path: new URL('./out/probe.png', import.meta.url).pathname })
await browser.close()
await server.close()
