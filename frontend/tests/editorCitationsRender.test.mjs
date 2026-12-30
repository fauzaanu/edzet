// Unit tests for live formatted citations & bibliography rendering in Editing mode
// (renderRichBlock, renderClassicBlockWithCitations, caching/invalidation, and UI layout invariants).
// Run with: node --test frontend/tests/editorCitationsRender.test.mjs
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = rel => readFileSync(new URL(rel, import.meta.url), 'utf8')

let server
let md
let dm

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
      type: 'report',
      title: 'Household Income & Expenditure Survey: Mean Estimates',
      author: [{ literal: 'Maldives Bureau of Statistics' }],
      publisher: 'Maldives Bureau of Statistics',
    },
    {
      id: 'median',
      type: 'dataset',
      title: 'National Consumer Price Index Median Series',
      author: [{ family: 'Hussain', given: 'Aishath' }],
      issued: { 'date-parts': [[2023]] },
      publisher: 'Maldives Bureau of Statistics',
    },
    {
      id: 'mma2',
      type: 'report',
      title: 'Quarterly Monetary Policy Bulletin',
      author: [{ literal: 'Maldives Monetary Authority' }],
      issued: { 'date-parts': [[2024]] },
      publisher: 'Maldives Monetary Authority',
    },
    {
      id: 'dvbook',
      type: 'book',
      title: 'ދިވެހި އިޤްތިޞާދުގެ ތާރީޚު',
      author: [{ literal: 'ޢަބްދުﷲ ޞާދިޤު' }],
      issued: { 'date-parts': [[2022]] },
      publisher: 'މާލެ ޕްރެސް',
      language: 'dv',
    },
  ],
}

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-editor-citations', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    appType: 'custom',
  })
  md = await server.ssrLoadModule('/src/lib/markdown.ts')
  dm = await server.ssrLoadModule('/src/lib/docmodel/index.ts')
  await dm.ensureMathEngine()
})

after(async () => {
  await server?.close()
})

test('renderRichBlock renders formatted APA 7th citations and LTR isolation inside RTL Dhivehi prose', () => {
  const ctx = md.richContext(dm.preset('apa7').layout, 'auto', 'Economic Brief')
  const body = [
    'Macroeconomic indicators strengthened in 2024 [@mma].',
    '',
    'Distributional metrics show divergence across atolls [@mean; @median].',
    '',
    'ދިވެހިރާއްޖޭގެ އިޤްތިޞާދީ ކުރިއެރުން [@mma] އަދި [@dvbook].',
    '',
    ':::bibliography{title="References"}',
    ':::',
  ].join('\n')

  const parsed = md.richParse(body, ctx)
  const p1 = parsed.doc.blocks[0]
  const p2 = parsed.doc.blocks[1]
  const p3 = parsed.doc.blocks[2]
  const bib = parsed.doc.blocks[3]

  const html1 = md.renderRichBlock(parsed, p1, 'Economic Brief', sampleLibrary, 'apa7', 'en')
  assert.match(html1, /\(Maldives Monetary Authority, 2024\)/)
  assert.doesNotMatch(html1, /\[@mma\]/)
  assert.match(html1, /class="ez-cite"/)
  assert.match(html1, /title="[^"]*Annual economic review 2024/i)
  // Must NOT auto-append a bibliography inside a normal paragraph block even though apa7 sets autoBibliography: true.
  assert.doesNotMatch(html1, /class="ez-bibliography"/)

  const html2 = md.renderRichBlock(parsed, p2, 'Economic Brief', sampleLibrary, 'apa7', 'en')
  assert.match(html2, /Maldives Bureau of Statistics, n\.d\./)
  assert.match(html2, /Hussain, 2023/)
  assert.doesNotMatch(html2, /\[@mean/)

  // RTL Dhivehi paragraph isolates LTR English citation in <bdi dir="ltr">
  const html3 = md.renderRichBlock(parsed, p3, 'Economic Brief', sampleLibrary, 'apa7', 'auto')
  assert.match(html3, /dir="rtl"/)
  assert.match(html3, /<span class="ez-cite" data-ez-keys="mma" dir="ltr"[^>]*><bdi dir="ltr">\(Maldives Monetary Authority, 2024\)<\/bdi><\/span>/)
  assert.doesNotMatch(html3, /\[@dvbook\]/)

  // :::bibliography renders full hanging-indent References list for all keys cited in earlier blocks
  const bibHtml = md.renderRichBlock(parsed, bib, 'Economic Brief', sampleLibrary, 'apa7', 'en')
  assert.match(bibHtml, /<section class="ez-bibliography" role="doc-bibliography"/)
  assert.match(bibHtml, /<h2 class="ez-bib-title">References<\/h2>/)
  assert.match(bibHtml, /id="ez-ref-mma"/)
  assert.match(bibHtml, /id="ez-ref-mean"/)
  assert.match(bibHtml, /id="ez-ref-median"/)
  assert.match(bibHtml, /id="ez-ref-dvbook"/)
  assert.match(bibHtml, /class="ez-bib-entry ez-style-Bibliography"/)
  // Uncited mma2 must NOT appear in bibliography
  assert.doesNotMatch(bibHtml, /id="ez-ref-mma2"/)
})

test('renderRichBlock preserves document-wide IEEE numbering and APA disambiguation across blocks', () => {
  const ctx = md.richContext({ dialect: 2 }, 'ltr', 'Paper')
  const body = [
    'First source [@mma].',
    '',
    'Second and third sources [@mean; @median].',
    '',
    'All three together [@mma; @mean; @median] plus second 2024 MMA report [@mma2].',
    '',
    ':::bibliography{title="References"}',
    ':::',
  ].join('\n')

  const parsed = md.richParse(body, ctx)
  const [p1, p2, p3, bib] = parsed.doc.blocks

  // IEEE: numbering must be 1, 2, 3 across separate block renders, and compressed [1]–[3]
  const ieee1 = md.renderRichBlock(parsed, p1, 'Paper', sampleLibrary, 'ieee', 'en')
  const ieee2 = md.renderRichBlock(parsed, p2, 'Paper', sampleLibrary, 'ieee', 'en')
  const ieee3 = md.renderRichBlock(parsed, p3, 'Paper', sampleLibrary, 'ieee', 'en')
  const ieeeBib = md.renderRichBlock(parsed, bib, 'Paper', sampleLibrary, 'ieee', 'en')

  assert.match(ieee1, /<bdi dir="ltr">\[1\]<\/bdi>/)
  assert.match(ieee2, /<bdi dir="ltr">\[2\], \[3\]<\/bdi>/)
  assert.match(ieee3, /<bdi dir="ltr">\[1\][–-]\[3\]<\/bdi>/)
  assert.match(ieee3, /<bdi dir="ltr">\[4\]<\/bdi>/)
  assert.match(ieeeBib, /\[1\]/)
  assert.match(ieeeBib, /\[4\]/)

  // APA7: same author + year (mma & mma2) must disambiguate as 2024a / 2024b across separate blocks
  const apa1 = md.renderRichBlock(parsed, p1, 'Paper', sampleLibrary, 'apa7', 'en')
  const apa3 = md.renderRichBlock(parsed, p3, 'Paper', sampleLibrary, 'apa7', 'en')
  assert.match(apa1, /\(Maldives Monetary Authority, 2024a\)/)
  assert.match(apa3, /\(Maldives Monetary Authority, 2024b\)/)
})

test('renderRichBlock busts cache immediately when citation style or library changes', () => {
  const ctx = md.richContext({ dialect: 2 }, 'ltr', 'Cache Test')
  const body = 'Observed trend [@mma].\n\n:::bibliography\n:::\n'
  const parsed = md.richParse(body, ctx)
  const p1 = parsed.doc.blocks[0]
  const bib = parsed.doc.blocks[1]

  const apa = md.renderRichBlock(parsed, p1, 'Cache Test', { library: sampleLibrary, style: 'apa7', locale: 'en' })
  assert.match(apa, /\(Maldives Monetary Authority, 2024\)/)

  // Switch style on the exact same parsed RichDocument -> must bust cache immediately
  const ieee = md.renderRichBlock(parsed, p1, 'Cache Test', { library: sampleLibrary, style: 'ieee', locale: 'en' })
  assert.match(ieee, /<bdi dir="ltr">\[1\]<\/bdi>/)
  assert.doesNotMatch(ieee, /\(Maldives Monetary Authority, 2024\)/)

  // Update reference title/year in library -> must bust cache immediately
  const updatedLib = {
    version: 1,
    items: [
      {
        ...sampleLibrary.items[0],
        title: 'Revised Annual Economic Review',
        issued: { 'date-parts': [[2025]] },
      },
    ],
  }
  const apaUpdated = md.renderRichBlock(parsed, p1, 'Cache Test', { library: updatedLib, style: 'apa7', locale: 'en' })
  assert.match(apaUpdated, /\(Maldives Monetary Authority, 2025\)/)

  const bibUpdated = md.renderRichBlock(parsed, bib, 'Cache Test', { library: updatedLib, style: 'apa7', locale: 'en' })
  assert.match(bibUpdated, /Revised annual economic review/i)
  assert.match(bibUpdated, /2025/)
})

test('renderClassicBlockWithCitations formats dialect-1 Markdown blocks & bibliography without touching inline code', () => {
  const body = [
    'Growth accelerated [@mma] while literal `[@mma]` stays code.',
    '',
    'Secondary metrics [@mean; @median].',
    '',
    ':::bibliography{title="References"}',
    ':::',
  ].join('\n')

  const blocks = md.markdownBlocks(body)
  assert.equal(blocks.length, 3)

  const b1 = md.renderClassicBlockWithCitations(body, blocks[0].raw, blocks[0].start, 'ltr', true, blocks[0].token, {
    library: sampleLibrary,
    style: 'apa7',
    locale: 'en',
  })
  assert.match(b1, /\(Maldives Monetary Authority, 2024\)/)
  assert.match(b1, /<code>\[@mma\]<\/code>/)

  const b2Ieee = md.renderClassicBlockWithCitations(body, blocks[1].raw, blocks[1].start, 'ltr', true, blocks[1].token, {
    library: sampleLibrary,
    style: 'ieee',
    locale: 'en',
  })
  assert.match(b2Ieee, /\[2\], \[3\]/)

  const b3 = md.renderClassicBlockWithCitations(body, blocks[2].raw, blocks[2].start, 'ltr', true, blocks[2].token, {
    library: sampleLibrary,
    style: 'apa7',
    locale: 'en',
  })
  assert.match(b3, /<section class="ez-bibliography"/)
  assert.match(b3, /id="ez-ref-mma"/)
  assert.match(b3, /id="ez-ref-mean"/)
  assert.match(b3, /id="ez-ref-median"/)
})

test('ThaanaEditor and CitationsPanel uphold live citation loading and scroll-clipping invariants', () => {
  const editorSrc = read('../src/lib/editor/ThaanaEditor.svelte')
  const panelSrc = read('../src/lib/components/CitationsPanel.svelte')

  // ThaanaEditor auto-fetches citations, wires them to renderRichBlock & classic renderer, and styles .ez-cite
  assert.match(editorSrc, /renderRichBlock\(richPage, block\.block, title, activeDocCitations\)/)
  assert.match(editorSrc, /renderClassicBlockWithCitations\(/)
  assert.match(editorSrc, /ensureDocCitations\(true\)/)
  assert.match(editorSrc, /\.writing-preview :global\(\.ez-cite\)/)

  // CitationsPanel keeps .search-bar strictly outside .refs-scroll and clips overflow on .citations-panel
  assert.match(panelSrc, /<div class="search-bar">/)
  assert.match(panelSrc, /<div class="refs-scroll panel-scroll">/)
  assert.match(panelSrc, /\.citations-panel\s*\{[^}]*overflow:\s*hidden;/s)
  assert.match(panelSrc, /\.search-bar\s*\{[^}]*flex:\s*none;/s)
  assert.match(panelSrc, /\.panel-scroll\s*\{[^}]*min-block-size:\s*0;[^}]*overflow-y:\s*auto;/s)
})
