// Regression tests for Reading view (PagePreview.svelte + previewPage.ts + App.svelte):
// verifies paginated .ez-page output, APA 7th citations & bibliography, inline fonts
// inside sandboxed srcdoc iframes, and immunity to Chromium's display:contents + rapid
// srcdoc mutation 0x0 blank-frame bug.
// Run with: cd frontend && node --test tests/readingView.test.mjs
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'
import { createFastViteServer } from './viteTestHelper.mjs'

const frontendRoot = fileURLToPath(new URL('..', import.meta.url))
const repoRoot = resolve(frontendRoot, '..')
const read = rel => readFileSync(new URL(rel, import.meta.url), 'utf8')

const sampleLibrary = {
  version: 1,
  items: [
    {
      id: 'mma',
      type: 'report',
      title: 'Annual Economic Review 2024',
      author: [{ literal: 'Maldives Monetary Authority' }],
      issued: { 'date-parts': [[2024]] },
      publisher: 'Maldives Monetary Authority',
    },
    {
      id: 'mean',
      type: 'article-journal',
      title: 'Central Tendency in Economic Series',
      author: [{ family: 'Smith', given: 'Alice' }],
      issued: { 'date-parts': [[2022]] },
      'container-title': 'Journal of Applied Statistics',
      volume: '14',
      issue: '2',
      page: '101-120',
    },
    {
      id: 'median',
      type: 'book',
      title: 'Robust Measures of Location',
      author: [{ family: 'Jones', given: 'Robert' }, { family: 'Lee', given: 'Min' }],
      issued: { 'date-parts': [[2023]] },
      publisher: 'Academic Press',
    },
  ],
}

const standardDoc = {
  id: 'doc-std',
  title: 'Standard Markdown Note',
  body: '# Hello Reading View\n\nThis is a **standard** Markdown document with Dhivehi: ދިވެހި.\n\n- First item\n- Second item\n',
  layout: null,
  direction: 'auto',
}

const apa7Doc = {
  id: 'doc-apa7',
  title: 'Economic Resilience in Island Nations',
  body: [
    '# Economic Resilience in Island Nations',
    '',
    'Recent macroeconomic reviews highlight tourism dependence [@mma]. Statistical comparisons rely on central tendency [@mean; @median].',
    '',
    '## Methodology',
    '',
    'We analyze quarterly time series data across multiple atolls. Also in Dhivehi: ދިވެހިރާއްޖޭގެ އިޤްތިޞާދު.',
    '',
    ':::bibliography{title="References"}',
    ':::',
  ].join('\n'),
  layout: {
    dialect: 2,
    preset: 'apa7',
    page: {
      size: 'Letter',
      margins: { top: '1in', bottom: '1in', start: '1in', end: '1in', header: '0.5in', footer: '0.5in' },
    },
    defaults: { enFont: 'Times New Roman', size: '12pt', lineHeight: 2.0, firstLine: '0.5in', spaceAfter: '0pt' },
    citations: { style: 'apa7', bibliographyTitle: 'References', autoBibliography: true },
  },
  direction: 'ltr',
}

let ssrServer
let mdMod
let previewMod

before(async () => {
  ssrServer = await createFastViteServer({ useSvelte: false })
  mdMod = await ssrServer.ssrLoadModule('/src/lib/markdown.ts')
  previewMod = await ssrServer.ssrLoadModule('/src/lib/editor/previewPage.ts')
})

after(async () => {
  await ssrServer?.close()
})

test('previewDocument renders standard dialect-1 Markdown with paginator template', () => {
  const ctx = mdMod.richContext({ dialect: 1 }, standardDoc.direction, standardDoc.title)
  const parsed = mdMod.richParse(standardDoc.body, ctx)
  const html = previewMod.previewDocument(parsed, { title: standardDoc.title, date: '2026-12-30' })

  assert.match(html, /<template id="ez-pages" data-config="[^"]+" data-auto="true">/)
  assert.match(html, /Hello Reading View/)
  assert.match(html, /<strong>standard<\/strong>/)
  assert.match(html, /window\.edzetPaginate/)
})

test('previewDocument formats APA 7th inline citations, hanging-indent bibliography, and citationStyle overrides', () => {
  const ctx = mdMod.richContext(apa7Doc.layout, apa7Doc.direction, apa7Doc.title)
  const parsed = mdMod.richParse(apa7Doc.body, ctx)
  const html = previewMod.previewDocument(parsed, {
    title: apa7Doc.title,
    date: '2026-12-30',
    citations: sampleLibrary,
  })

  assert.match(html, /\(Maldives Monetary Authority, 2024\)/)
  assert.match(html, /\(Smith, 2022; Jones &amp; Lee, 2023\)/)
  assert.match(html, /class="ez-bibliography"/)
  assert.match(html, /<h2 class="ez-bib-title">References<\/h2>/)
  assert.match(html, /class="ez-bib-entry ez-style-Bibliography"/)
  assert.match(html, /Jones, R\., &amp; Lee, M\. \(2023\)/)
  assert.match(html, /padding-inline-start:\s*0\.5in;\s*text-indent:\s*-0\.5in/)

  // Meta citationStyle override (e.g. IEEE) applies even when layout defaults to APA 7th.
  const ieeeHtml = previewMod.previewDocument(parsed, {
    title: apa7Doc.title,
    date: '2026-12-30',
    citations: sampleLibrary,
    citationStyle: 'ieee',
  })
  assert.match(ieeeHtml, /\[1\]/)
  assert.match(ieeeHtml, /\[2\],\s*\[3\]/)
})

test('PagePreview and App.svelte uphold Reading view anti-blank and inline-font contracts', () => {
  const pagePreview = read('../src/lib/editor/PagePreview.svelte')
  const app = read('../src/App.svelte')

  // Uses base64 inline fonts rather than CORS-blocked HTTP @font-face URLs in sandboxed srcdoc.
  assert.match(pagePreview, /import \{ loadDocumentFontCSS \} from '\.\.\/documentFonts'/)
  assert.doesNotMatch(pagePreview, /import \{[^}]*\bdocumentFontCSS\b[^}]*\} from '\.\.\/documentFonts'/)

  // Keyed iframe prevents in-place srcdoc mutation from aborting in-flight about:srcdoc navigation.
  assert.match(pagePreview, /\{#key source\}\s*<iframe class="page-preview"[^>]*sandbox="allow-scripts"[^>]*srcdoc=\{source\}><\/iframe>\s*\{\/key\}/)

  // Guards zero-width initial measurement and observes resizes.
  assert.match(pagePreview, /if \(width <= 0\) return;/)
  assert.match(pagePreview, /new ResizeObserver\(fit\)\.observe\(document\.documentElement\)/)

  // Forwards full citation style/locale from getDocumentCitations.
  assert.match(pagePreview, /citationStyle:\s*effectiveCitationStyle/)
  assert.match(pagePreview, /citationLocale:\s*effectiveCitationLocale/)

  // Reading view .doc-stage uses a real flex box (not display: contents) and stretches split views.
  assert.match(app, /class="doc-stage"[^>]*class:reading=\{editor\.pagesView && !hostView && !replacing\}/)
  assert.match(app, /\.doc-stage\.reading:not\(\.split\) \{[^}]*display:\s*flex;[^}]*flex-direction:\s*column;/)
  assert.match(app, /\.doc-stage\.split\.reading \{[^}]*align-items:\s*stretch;/)
})

function loadPlaywright() {
  const req = createRequire(import.meta.url)
  try {
    return req('playwright-core')
  } catch {
    return null
  }
}

test('headless Chromium renders paginated .ez-page content, citations, and inline fonts without blanking on async srcdoc updates', async t => {
  const pw = loadPlaywright()
  if (!pw) {
    t.skip('playwright-core not installed in NODE_PATH')
    return
  }

  const fixtureCode = `
    import { mount } from 'svelte'
    import '/src/app.css'
    import '/src/lib/ui/controls.css'
    import PagePreview from '/src/lib/editor/PagePreview.svelte'

    const docs = ${JSON.stringify({ standard: standardDoc, apa7: apa7Doc })}
    const params = new URLSearchParams(location.search)
    const key = params.get('doc') || 'standard'
    const delayMs = Number(params.get('delay') || '5')
    const d = docs[key]
    window.__readingTestLibrary = key === 'apa7' ? ${JSON.stringify(sampleLibrary)} : { version: 1, items: [] }
    window.__readingTestDelay = delayMs

    const root = document.getElementById('app')
    root.innerHTML = \`
      <div class="app" data-theme="light" style="color-scheme: light;">
        <div class="workspace-region" style="display:flex;height:100vh;width:100vw;">
          <div class="canvas-column" style="flex:1;display:flex;flex-direction:column;min-height:0;">
            <div class="canvas-stage" style="flex:1;display:flex;flex-direction:column;min-height:0;">
              <div class="canvas-workspace" style="flex:1;display:flex;min-height:0;">
                <div class="canvas-primary" style="flex:1;display:flex;flex-direction:column;min-height:0;">
                  <main class="writing-pane" style="flex:1;min-block-size:0;" dir="ltr">
                    <div class="doc-stage reading" style="flex:1 1 auto;display:flex;flex-direction:column;min-inline-size:0;min-block-size:0;" id="stage"></div>
                  </main>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    \`

    mount(PagePreview, {
      target: document.getElementById('stage'),
      props: {
        documentId: d.id,
        documentVersion: 1,
        body: d.body,
        layout: d.layout,
        title: d.title,
        direction: d.direction,
        htmlCss: '',
        baseFonts: { dhivehiFont: '', englishFont: '', lineHeight: 1.5 },
      },
    })
  `

  const server = await createServer({
    root: frontendRoot,
    configFile: false,
    logLevel: 'silent',
    server: { host: '127.0.0.1', port: 0, hmr: false, fs: { allow: [repoRoot] } },
    plugins: [
      svelte(),
      {
        name: 'reading-view-e2e-fixture',
        enforce: 'pre',
        resolveId(id) {
          if (id === '/reading-view-entry.js') return '\0reading-view-entry'
          if (/(?:^|\/)api\/citations(?:\.[jt]s)?$/.test(id)) return '\0mock-reading-citations'
          if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability') return '\0mock-reading-cap'
        },
        load(id) {
          if (id === '\0reading-view-entry') return fixtureCode
          if (id === '\0mock-reading-citations') {
            return `
              export async function getDocumentCitations(docId) {
                await new Promise(r => setTimeout(r, window.__readingTestDelay || 5))
                return {
                  documentId: docId,
                  version: 1,
                  library: window.__readingTestLibrary || { version: 1, items: [] },
                  style: 'apa7',
                  locale: 'auto',
                  citeCounts: {},
                  previews: {},
                }
              }
            `
          }
          if (id === '\0mock-reading-cap') {
            return `
              export class RuntimeError extends Error { constructor(m) { super(m); this.name = 'RuntimeError' } }
              export const coreReady = Promise.resolve()
              export const hasCoreSession = () => true
              export const callGo = async () => ({})
              export const connectEvents = async () => ({ send() {}, close() {} })
            `
          }
        },
        transformIndexHtml(html) {
          return html.replace('/src/main.ts', '/reading-view-entry.js')
        },
      },
    ],
  })
  t.after(() => server.close())
  await server.listen()
  const addr = server.httpServer.address()
  const baseUrl = `http://127.0.0.1:${addr.port}`

  let browser
  try {
    browser = await pw.chromium.launch({ headless: true })
  } catch (err) {
    if (!existsSync(pw.chromium.executablePath?.() ?? '')) {
      t.skip(`Chromium executable not installed: ${err.message}`)
      return
    }
    throw err
  }
  t.after(() => browser.close())

  for (const docKey of ['standard', 'apa7']) {
    const page = await browser.newPage({ viewport: { width: 1280, height: 840 } })
    const errors = []
    page.on('pageerror', err => errors.push(`pageerror: ${err.message}`))
    page.on('console', msg => {
      if (msg.type() === 'error') errors.push(`console.error: ${msg.text()}`)
    })

    await page.goto(`${baseUrl}/?doc=${docKey}&delay=5`, { waitUntil: 'networkidle' })
    const iframeLocator = page.locator('iframe.page-preview')
    await iframeLocator.waitFor({ state: 'visible', timeout: 10_000 })

    // Wait until pagination completes and inline fonts + citations settle.
    await page.waitForFunction(
      (wantCite) => {
        const ifr = document.querySelector('iframe.page-preview')
        if (!ifr) return false
        const r = ifr.getBoundingClientRect()
        if (r.width < 200 || r.height < 200) return false
        const srcdoc = ifr.getAttribute('srcdoc') || ''
        if (!srcdoc.includes('data:font/') && !srcdoc.includes('data:application/')) return false
        if (wantCite && !srcdoc.includes('Maldives Monetary Authority, 2024')) return false
        return true
      },
      docKey === 'apa7',
      { timeout: 10_000 },
    )
    // Give the freshly keyed iframe a moment to run paginate.js inside its sandbox.
    await page.waitForTimeout(300)

    const outerRect = await iframeLocator.boundingBox()
    assert.ok(outerRect && outerRect.width >= 600 && outerRect.height >= 600, `${docKey}: iframe rect collapsed: ${JSON.stringify(outerRect)}`)

    const childFrames = page.frames().filter(f => f !== page.mainFrame())
    assert.equal(childFrames.length, 1, `${docKey}: expected 1 srcdoc child frame, got ${childFrames.length}`)

    const inner = await childFrames[0].evaluate(async () => {
      const deadline = Date.now() + 5000
      while (!window.edzetPaginated && Date.now() < deadline) {
        await new Promise(r => setTimeout(r, 25))
      }
      const pages = [...document.querySelectorAll('.ez-pages > .ez-page')]
      const firstPage = pages[0]
      const firstBib = document.querySelector('.ez-bib-entry')
      const fonts = [...document.fonts].map(f => ({ family: f.family, status: f.status }))
      return {
        edzetPaginated: window.edzetPaginated,
        pageCount: pages.length,
        labelCount: document.querySelectorAll('.preview-label').length,
        bodyRect: document.body.getBoundingClientRect().toJSON(),
        firstPageRect: firstPage?.getBoundingClientRect().toJSON() ?? null,
        bibStyle: firstBib ? {
          paddingInlineStart: getComputedStyle(firstBib).paddingInlineStart,
          textIndent: getComputedStyle(firstBib).textIndent,
        } : null,
        fonts,
        bodyText: document.body.innerText,
      }
    })

    assert.equal(errors.length, 0, `${docKey}: unexpected console/page errors (including CORS): ${errors.join('; ')}`)
    assert.ok(inner.pageCount >= 1, `${docKey}: expected >= 1 .ez-page, got ${inner.pageCount}`)
    assert.equal(inner.labelCount, inner.pageCount, `${docKey}: expected page labels for all pages`)
    assert.ok(inner.bodyRect.width > 100 && inner.bodyRect.height > 100, `${docKey}: inner body collapsed to 0x0: ${JSON.stringify(inner.bodyRect)}`)
    assert.ok(inner.firstPageRect && inner.firstPageRect.width > 300 && inner.firstPageRect.height > 300, `${docKey}: .ez-page collapsed: ${JSON.stringify(inner.firstPageRect)}`)
    assert.ok(!inner.fonts.some(f => f.status === 'error'), `${docKey}: bundled font failed to load: ${JSON.stringify(inner.fonts)}`)

    if (docKey === 'standard') {
      assert.match(inner.bodyText, /Hello Reading View/)
      assert.match(inner.bodyText, /standard Markdown document/)
    } else {
      assert.match(inner.bodyText, /\(Maldives Monetary Authority, 2024\)/)
      assert.match(inner.bodyText, /\(Smith, 2022; Jones & Lee, 2023\)/)
      assert.match(inner.bodyText, /References/)
      assert.match(inner.bodyText, /Jones, R\., & Lee, M\. \(2023\)/)
      assert.ok(inner.bibStyle, 'expected .ez-bib-entry computed style')
      assert.ok(parseFloat(inner.bibStyle.paddingInlineStart) > 0, `expected hanging indent padding, got ${JSON.stringify(inner.bibStyle)}`)
      assert.ok(parseFloat(inner.bibStyle.textIndent) < 0, `expected negative text-indent, got ${JSON.stringify(inner.bibStyle)}`)
    }

    await page.close()
  }
})
