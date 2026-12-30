// Shared Go/TS golden parity + BibTeX/RIS/syntax/RTL tests for frontend/src/lib/citations.
// Run with: node --test frontend/tests/citations.test.mjs
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const goldenPath = fileURLToPath(new URL('../../internal/citations/testdata/citations.json', import.meta.url))
const golden = JSON.parse(readFileSync(goldenPath, 'utf8'))

let server
let cit

before(async () => {
  server = await createServer({
    root,
    configFile: false,
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false },
    appType: 'custom',
  })
  cit = await server.ssrLoadModule('/src/lib/citations/index.ts')
})

after(async () => {
  await server?.close()
})

test('golden fixture contains syntax, citeKey, and all 7 style format cases', () => {
  assert.ok(golden.syntaxCases.length >= 6)
  assert.ok(golden.citeKeyCases.length >= 4)
  assert.ok(golden.formatCases.length >= 9)
})

for (const tc of golden.syntaxCases) {
  test(`golden parity syntax/${tc.name}`, () => {
    const groups = cit.parseCitations(tc.text)
    const got = groups.map((g) => {
      assert.equal(tc.text.slice(g.start, g.end), g.raw, 'slice offsets match raw text')
      return { raw: g.raw, items: g.items }
    })
    assert.deepEqual(got, tc.expected)
  })
}

for (const tc of golden.citeKeyCases) {
  test(`golden parity citekey/${tc.name}`, () => {
    const existing = new Set(tc.existing ?? [])
    const got = cit.generateCiteKey(tc.ref, existing)
    assert.equal(got, tc.expected)
  })
}

for (const tc of golden.formatCases) {
  test(`golden parity format/${tc.name}`, () => {
    const groups = tc.texts.flatMap((t) => cit.parseCitations(t))
    const got = cit.formatDocument(golden.library, groups, tc.options)
    assert.deepEqual(got, tc.expected)
  })
}

test('style metadata and Dhivehi default headings', () => {
  const styles = cit.allStyles()
  assert.equal(styles.length, 7)
  for (const s of styles) {
    assert.equal(cit.validStyle(s.id), true)
    assert.equal(cit.defaultHeading(s.id, 'dv'), 'މަޞްދަރުތައް')
    assert.equal(cit.defaultHeading(s.id, 'en'), s.defaultHeading)
  }
  assert.equal(cit.validStyle('nope'), false)
  assert.equal(cit.normalizeStyle('nope'), 'apa7')
})

test('BibTeX parse, LaTeX accents, corporate authors, and round-trip', () => {
  const input = `
@string{jmar = "Journal of Marine Ecology"}
@comment{skip me}

@article{smith2024coral,
  author = {Smith, Jane Anne and M{\\"{u}}ller, Ren{\\'{e}} and {World Coral Institute}},
  title = {Coral Reef Resilience in {COVID-19} Era: A Study of O{\\c{c}}eans \\& Atolls},
  journal = jmar,
  year = 2024,
  month = mar,
  volume = {12},
  number = {3},
  pages = {45--52},
  doi = {https://doi.org/10.1000/coral.2024.01}
}

@book{van2022atolls,
  author = {Pieter van der Berg},
  title = {Atoll Geomorphology},
  publisher = {Ocean Press},
  address = {Mal{\\'e}},
  year = {2022}
}
`
  const refs = cit.parseBibTeX(input)
  assert.equal(refs.length, 2)
  assert.equal(refs[0].id, 'smith2024coral')
  assert.equal(refs[0].author[1].family, 'Müller')
  assert.equal(refs[0].author[1].given, 'René')
  assert.equal(refs[0].author[2].literal, 'World Coral Institute')
  assert.equal(refs[0]['container-title'], 'Journal of Marine Ecology')
  assert.equal(refs[0].title, 'Coral Reef Resilience in COVID-19 Era: A Study of Oçeans & Atolls')
  assert.equal(refs[0].DOI, '10.1000/coral.2024.01')
  assert.equal(refs[1].author[0]['non-dropping-particle'], 'van der')
  assert.equal(refs[1].author[0].family, 'Berg')
  assert.equal(refs[1]['publisher-place'], 'Malé')

  const serialized = cit.formatBibTeX(refs)
  const reparsed = cit.parseBibTeX(serialized)
  assert.equal(reparsed.length, 2)
  assert.equal(reparsed[0].title, refs[0].title)
  assert.equal(reparsed[0].DOI, refs[0].DOI)
  assert.equal(reparsed[1].title, refs[1].title)
})

test('RIS parse and round-trip', () => {
  const ris = `TY  - JOUR
ID  - smith2024coral
AU  - Smith, Jane A.
AU  - Jones, Bob
TI  - Coral Reef Resilience in Warming Oceans
JO  - Marine Ecology Progress
PY  - 2024/05/14
VL  - 12
IS  - 3
SP  - 45
EP  - 52
DO  - 10.1000/coral.2024.01
SN  - 1234-5678
ER  - 
`
  const refs = cit.parseRIS(ris)
  assert.equal(refs.length, 1)
  assert.equal(refs[0].id, 'smith2024coral')
  assert.equal(refs[0].page, '45-52')
  assert.equal(refs[0].ISSN, '1234-5678')
  assert.deepEqual(refs[0].issued['date-parts'], [[2024, 5, 14]])

  const reparsed = cit.parseRIS(cit.formatRIS(refs))
  assert.equal(reparsed.length, 1)
  assert.equal(reparsed[0].title, refs[0].title)
  assert.equal(reparsed[0].page, refs[0].page)
})

test('RTL bilingual bibliography HTML and bidi isolation', () => {
  const res = cit.formatDocument(
    golden.library,
    cit.parseCitations('ދިވެހި [@dv_two] އަދި އިނގިރޭސި [@smith2024coral].'),
    { style: 'apa7', locale: 'dv' },
  )
  assert.equal(res.dir, 'rtl')
  assert.equal(res.heading, 'މަޞްދަރުތައް')
  assert.match(res.citations[0].html, /^<bdi dir="rtl">.*އަދި.*<\/bdi>$/)
  assert.match(res.citations[1].html, /^<bdi dir="ltr">\(Smith &amp; Jones, 2024\)<\/bdi>$/)
  const bibHTML = cit.renderBibliographyHTML(res)
  assert.match(bibHTML, /class="ez-bibliography" dir="rtl"/)
  assert.match(bibHTML, /ez-bib-hanging/)
})
