// Tests for docmodel citation wiring, equation auto-numbering, and academic presets.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))

let server
let dm

const sampleLibrary = {
  version: 1,
  items: [
    {
      id: 'smith2024',
      type: 'article-journal',
      title: 'Coral Reef Resilience in the Indian Ocean',
      author: [{ family: 'Smith', given: 'Jane' }],
      issued: { 'date-parts': [[2024]] },
      'container-title': 'Marine Ecology Journal',
      volume: '42',
      issue: '3',
      page: '112-130',
      DOI: '10.1234/mej.2024.001',
    },
    {
      id: 'ali2023',
      type: 'book',
      title: 'ދިވެހި ބަހުގެ ތާރީޚު',
      author: [{ family: 'ޢަލީ', given: 'ޙަސަން' }],
      issued: { 'date-parts': [[2023]] },
      publisher: 'މާލެ ޕްރެސް',
      language: 'dv',
    },
  ],
}

before(async () => {
  server = await createServer({ root, configFile: false, logLevel: 'silent', server: { middlewareMode: true, hmr: false }, appType: 'custom' })
  dm = await server.ssrLoadModule('/src/lib/docmodel/index.ts')
  await dm.ensureMathEngine()
})

after(async () => {
  await server?.close()
})

test('all 6 academic presets are registered and validate cleanly', () => {
  const names = dm.presets()
  for (const name of ['apa7', 'mla9', 'chicago17', 'ieee', 'thesis', 'academic-dv']) {
    assert.ok(names.includes(name), `missing preset ${name}`)
    const p = dm.preset(name)
    assert.ok(p, `preset(${name}) returned null`)
    assert.deepEqual(dm.validateLayout(p.layout), [], `preset ${name} warnings`)
    const { layout, warnings } = dm.parseLayout(p.layout)
    assert.deepEqual(warnings, [])
    assert.ok(layout.citations?.style, `preset ${name} missing citations.style`)
    assert.equal(layout.citations?.autoBibliography, true)
  }
  assert.equal(dm.preset('academic-dv').direction, 'rtl')
  assert.equal(dm.parseLayout(dm.preset('ieee').layout).layout.page.columns.count, 2)
})

test('citations parse before link resolution with zero false positives', () => {
  const layout = dm.parseLayout({ dialect: 2 }).layout
  const body = [
    'Cite [@smith2024], [@smith2024, p. 42], [-@smith2024], [+@smith2024], [see @smith2024; @ali2023].',
    '',
    'Not cites: [link](https://example.com) [@user](https://example.com/u) [ref][r1] [foo@bar.com] [info@example.org]{.Ref} `[@code]` \\[@esc] [^fn1].',
    '',
    '[r1]: https://example.com/ref',
    '',
    '[^fn1]: Note.',
  ].join('\n')

  const doc = dm.parse(body, layout)
  const cites = doc.blocks[0].inlines.filter((n) => n.kind === 'citation')
  assert.equal(cites.length, 5)
  assert.equal(cites[0].arg, 'smith2024')
  assert.equal(cites[4].arg, 'smith2024,ali2023')
  const falsePositives = doc.blocks[1].inlines.filter((n) => n.kind === 'citation')
  assert.equal(falsePositives.length, 0)
})

test('equation auto-numbering, cross-references, and list-of equations', () => {
  const layout = dm.parseLayout({ dialect: 2 }).layout
  const body = [
    ':::list-of{kind=equation title="Equations"}',
    '',
    'See [](#eq-1) and [](#eq-3).',
    '',
    '{#eq-1}',
    '$$',
    'E = mc^2',
    '$$',
    '',
    '$$',
    'a^2 + b^2 = c^2',
    '$$',
    '',
    '{number=true}',
    '$$',
    'F = ma',
    '$$',
    '',
    '{#eq-3}',
    '$$',
    'e^{i\\pi} + 1 = 0',
    '$$',
  ].join('\n')

  const doc = dm.parse(body, layout)
  assert.deepEqual(doc.warnings ?? [], [])
  assert.equal(doc.anchors['eq-1'].label, 'Equation 1')
  assert.equal(doc.anchors['eq-3'].label, 'Equation 3')
  assert.equal(dm.plainText(doc.blocks[1].inlines), 'See Equation 1 and Equation 3.')
  assert.deepEqual([doc.blocks[2].number, doc.blocks[3].number ?? '', doc.blocks[4].number, doc.blocks[5].number], ['(1)', '', '(2)', '(3)'])

  const res = dm.resolve(doc)
  const { html, warnings } = dm.renderHTML(res, { noMath: true })
  assert.deepEqual(warnings, [])
  assert.match(html, /data-ez-kind="equation"/)
  assert.match(html, /<a href="#ez-eq-1">Equation 1<\/a>/)
  assert.match(html, /<span class="ez-eq-num">\(1\)<\/span>/)
  assert.match(html, /<span class="ez-eq-num">\(2\)<\/span>/)
  assert.match(html, /<span class="ez-eq-num">\(3\)<\/span>/)
})

test('HTML rendering for APA7 auto-bibliography and Chicago17 notes footnotes', () => {
  const apaLayout = dm.parseLayout(dm.preset('apa7').layout).layout
  const apaDoc = dm.parse('Reefs [@smith2024, p. 115] and history [@ali2023].\n', apaLayout)
  const apaRes = dm.resolve(apaDoc)
  const { html: apaHTML } = dm.renderHTML(apaRes, { citations: sampleLibrary })
  assert.match(apaHTML, /<span class="ez-cite" data-ez-keys="smith2024" dir="ltr"><bdi dir="ltr">\(Smith, 2024, p\. 115\)<\/bdi><\/span>/)
  assert.match(apaHTML, /<section class="ez-bibliography" role="doc-bibliography"/)
  assert.match(apaHTML, /id="ez-ref-smith2024"/)
  assert.match(apaHTML, /id="ez-ref-ali2023"/)

  const chiLayout = dm.parseLayout(dm.preset('chicago17').layout).layout
  const chiDoc = dm.parse('Claim [@smith2024, p. 120].\n\n:::bibliography{title="Sources"}\n', chiLayout)
  const chiRes = dm.resolve(chiDoc)
  const { html: chiHTML } = dm.renderHTML(chiRes, { citations: sampleLibrary })
  assert.match(chiHTML, /<sup class="ez-fnref ez-cite-fnref" id="ez-fnref-cite-1" data-ez-keys="smith2024"><a href="#ez-fn-cite-1">1<\/a><\/sup>/)
  assert.match(chiHTML, /<section class="ez-footnotes" role="doc-endnotes">/)
  assert.match(chiHTML, /<li id="ez-fn-cite-1">/)
  assert.match(chiHTML, /<h2 class="ez-bib-title">Sources<\/h2>/)
  assert.equal((chiHTML.match(/class="ez-bibliography"/g) ?? []).length, 1)

  // PlainMarkdown with and without library
  assert.match(dm.plainMarkdown(apaDoc), /Reefs \[@smith2024, p\. 115\]/)
  const mdResolved = dm.plainMarkdownWithOptions(apaDoc, { citations: sampleLibrary })
  assert.match(mdResolved, /Reefs \(Smith, 2024, p\. 115\)/)
  assert.match(mdResolved, /## References/)
})
