// Renders every Edzet product screenshot headlessly against the mocked
// backend. Usage: node shoot.mjs [scene ...]   (no args = all scenes)
// PNGs land in out/ at 1600×1000 CSS px, 2x device scale (3200×2000).
import { mkdirSync } from 'node:fs'
import { start } from './server.mjs'
import { chromium } from './node_modules/playwright-core/index.mjs'

const outDir = new URL('./out/', import.meta.url).pathname
mkdirSync(outDir, { recursive: true })
const scale = Number(process.env.SCALE ?? 2)

const server = await start()
const browser = await chromium.launch({ headless: true })

async function open(scene, setup) {
  const page = await browser.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: scale, colorScheme: 'light', reducedMotion: 'no-preference' })
  page.on('pageerror', e => console.log(`[${scene}] pageerror`, e.message))
  page.on('console', m => { if (m.type() === 'error') console.log(`[${scene}] console`, m.text().slice(0, 200)) })
  if (setup) await page.addInitScript(setup)
  await page.goto(`http://127.0.0.1:5199/?scene=${scene}`)
  // Headless Chromium's system-ui cascade reaches MV Boli for Thaana before
  // the configured Dhivehi font, so name the system Latin face and then Faruma.
  await page.addStyleTag({ content: `* {
    --ui-font: -apple-system, "SF Pro Text", "Helvetica Neue", "Faruma", sans-serif !important;
    --writing-font: "Helvetica Neue", "Faruma", sans-serif !important; }` })
  await page.waitForFunction(() => window.__app && !window.__app.studio.loading)
  await page.waitForTimeout(600)
  return page
}
const select = (page, id) => page.evaluate(id => window.__app.studio.selectDocument(id), id)
async function shot(page, name, { keepMouse = false } = {}) {
  if (!keepMouse) await page.mouse.move(800, 990).catch(() => {})
  await page.waitForTimeout(400)
  const missing = await page.evaluate(() => [...(window.__mock?.missing ?? [])])
  if (missing.length) console.log(`[${name}] unmocked calls:`, missing.join(', '))
  await page.screenshot({ path: outDir + name + '.png' })
  console.log('shot', name)
  await page.close()
}
/** Selects the whole text of the editor block containing `text`. */
async function selectBlock(page, text) {
  await page.evaluate(text => {
    const walker = document.createTreeWalker(document.querySelector('.editor-surface, [contenteditable="true"]') ?? document.body, NodeFilter.SHOW_TEXT)
    let node
    while ((node = walker.nextNode())) {
      if (node.textContent.includes(text)) {
        const block = node.parentElement.closest('p, li, h1, h2, h3, [data-block]') ?? node.parentElement
        const range = document.createRange()
        range.selectNodeContents(block)
        const sel = getSelection()
        sel.removeAllRanges()
        sel.addRange(range)
        block.scrollIntoView({ block: 'center' })
        document.dispatchEvent(new Event('selectionchange'))
        return
      }
    }
    throw new Error('text not found: ' + text)
  }, text)
}

const C = await (await import('node:fs/promises')).readFile(new URL('../content/content.json', import.meta.url), 'utf8').then(JSON.parse)
const mod = process.platform === 'darwin' ? 'Meta' : 'Control'

const scenes = {
  async home() {
    const page = await open('home')
    await shot(page, 'home')
  },
  async editor() {
    const page = await open('editor')
    await select(page, 'a')
    await page.waitForTimeout(800)
    await shot(page, 'editor')
  },
  async 'inline-actions'() {
    const page = await open('inline-actions')
    await select(page, 'b')
    await page.waitForTimeout(600)
    await openSlipOn(page, C.inline.polish.plain.slice(0, 30))
    await shot(page, 'inline-actions')
  },
  async 'inline-diff'() {
    const page = await open('inline-diff')
    await select(page, 'b')
    await page.waitForTimeout(600)
    await page.evaluate(text => { window.__mock.next = { inline: { thinking: 'Tighten the wording in the formal register.', text } } }, C.inline.polish.polished)
    await openSlipOn(page, C.inline.polish.polished.slice(0, 20))
    await page.keyboard.press('Enter')
    await page.waitForTimeout(6000)
    // Revert one change so both states (kept and reverted) show.
    await page.locator('.writing-target .change').nth(2).click().catch(e => console.log('toggle', e.message))
    await page.waitForTimeout(300)
    await shot(page, 'inline-diff')
  },
  async chat() {
    const page = await open('chat')
    await select(page, 'b')
    await page.waitForTimeout(500)
    await page.getByRole('button', { name: 'Chat', exact: true }).click()
    await page.waitForTimeout(1200)
    await shot(page, 'chat')
  },
  async 'chat-ai-glow'() {
    const page = await open('chat-ai-glow')
    await select(page, 'b')
    await page.waitForTimeout(500)
    await page.evaluate(({ turns }) => {
      const doc = window.__mock.docs.find(d => d.id === 'b')
      const closing = doc.body.trim().split('\n\n').at(-1)
      const body = doc.body.replace(closing, closing + ' ' + 'ކައުންސިލްގެ ރައީސް ވަނީ ޒުވާނުންނާއި މަސްވެރިންގެ އިސްނެގުމަށް ތަޢުރީފުކުރައްވައި، ތިމާވެށި ޙިމާޔަތްކުރުމުގައި ކައުންސިލްގެ ފުރިހަމަ އެއްބާރުލުން އަބަދުވެސް ލިބޭނެކަން ފާހަގަކުރައްވާފައެވެ.')
      window.__mock.next = { chat: { hold: true, stepMs: 250,
        thinking: 'Add the council president\'s thanks to the closing section of the report, in the formal register.',
        tools: [{ name: 'edzet_get_document', args: { id: 'b' } }, { name: 'edzet_update_document', args: { id: 'b', version: 4, body }, status: 'Running' }] } }
    }, C.chat)
    await page.getByRole('button', { name: 'Chat', exact: true }).click()
    await page.waitForTimeout(600)
    const box = page.locator('textarea').last()
    await box.fill(C.chat.turns[3].text)
    await box.press('Enter')
    await page.waitForTimeout(2500)
    await page.locator('.ai-glow').first().evaluate(el => el.scrollIntoView({ block: 'end' })).catch(e => console.log('no glow block', e.message))
    await page.waitForTimeout(800)
    await shot(page, 'chat-ai-glow')
  },
  async 'model-picker'() {
    const page = await open('model-picker')
    // Mockup only: lift the sheet's 468px cap so all four providers fit under the picks.
    await page.addStyleTag({ content: '.model-picker-popover { max-height: 900px !important; }' })
    await select(page, 'b')
    await page.waitForTimeout(500)
    await page.getByRole('button', { name: 'Chat', exact: true }).click()
    await page.waitForTimeout(800)
    await page.locator('.composer button', { hasText: 'Sonnet' }).first().click()
      .catch(() => page.getByRole('button', { name: /Sonnet/ }).last().click())
    await page.waitForTimeout(1200)
    await shot(page, 'model-picker')
  },
  async presentations() {
    const page = await open('presentations')
    await select(page, 'deck')
    await page.waitForTimeout(1500)
    await shot(page, 'presentations')
  },
  async spreadsheets() {
    const page = await open('spreadsheets')
    await select(page, 'sheet')
    await page.waitForTimeout(1500)
    // Select the total so the formula bar shows =SUM(D2:D9).
    await page.getByText('39,150.00', { exact: true }).first().click()
    await page.waitForTimeout(500)
    await shot(page, 'spreadsheets')
  },
  async 'presentations-sorter'() {
    const page = await open('presentations-sorter')
    await select(page, 'deck')
    await page.waitForTimeout(1200)
    await page.getByText('Sorter', { exact: true }).first().click()
    await page.waitForTimeout(1200)
    await shot(page, 'presentations-sorter')
  },
  async plugins() {
    const page = await open('plugins')
    await select(page, 'a')
    await page.waitForTimeout(500)
    await page.locator('#plugins-toggle').click()
    await page.waitForTimeout(1500)
    await shot(page, 'plugins')
  },
  async style() {
    const page = await open('style')
    await select(page, 'a')
    await page.waitForTimeout(500)
    await tool(page, 'Writing styles')
    await shot(page, 'style')
  },
  async templates() {
    const page = await open('templates')
    await tool(page, 'Templates')
    await shot(page, 'templates')
  },
  async settings() {
    const page = await open('settings')
    await select(page, 'c')
    await page.waitForTimeout(500)
    await tool(page, 'Settings')
    await page.getByText('Editor', { exact: true }).first().click()
    await page.waitForTimeout(800)
    await shot(page, 'settings')
  },
}

async function tool(page, label) {
  await page.getByRole('button', { name: 'More tools' }).click()
  await page.waitForTimeout(300)
  await page.locator('.popover-row', { hasText: label }).first().click()
  await page.waitForTimeout(1200)
}

async function openSlipOn(page, text) {
  const block = page.locator('.writing-preview', { hasText: text }).first()
  await block.scrollIntoViewIfNeeded()
  await block.evaluate(el => el.scrollIntoView({ block: 'start' }))
  await page.mouse.wheel(0, -160)
  await block.hover()
  await block.locator('.margin-mark').click()
  await page.waitForTimeout(500)
}

const wanted = process.argv.slice(2)
for (const [name, run] of Object.entries(scenes)) {
  if (wanted.length && !wanted.includes(name)) continue
  try { await run() } catch (error) { console.log(`[${name}] failed:`, error.message) }
}
await browser.close()
await server.close()
export { C, mod, selectBlock }
