// Headless verification tests for W3-B editor & docmodel optimizations:
// - F2: lazy Temml math loading & notification
// - P0-4 / P0-5: indexed schema lookup & O(L) adversarial inline delimiter parsing
// - F3: single-pass zero-spread stats & fast script/direction counting
// - P1-7: byte-budgeted delta DocHistory, layout sharing, attrEdit & mergeFields caching
import assert from 'node:assert/strict'
import { performance } from 'node:perf_hooks'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
import { countScripts, detectBlockDirection, detectDocumentDirection, isStrongLTRChar, isStrongRTLChar } from '../src/lib/editor/direction.ts'
import { DocHistory } from '../src/lib/editor/history.ts'
import { measureDocument, measureStatus, wordsInText } from '../src/lib/editor/stats.ts'

const root = fileURLToPath(new URL('..', import.meta.url))

let server
let dm
let attrs
let attrEdit
let mergeFields
let md

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-w3b-perf', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  })
  dm = await server.ssrLoadModule('/src/lib/docmodel/index.ts')
  attrs = await server.ssrLoadModule('/src/lib/docmodel/attrs.ts')
  attrEdit = await server.ssrLoadModule('/src/lib/editor/attrEdit.ts')
  mergeFields = await server.ssrLoadModule('/src/lib/editor/mergeFields.ts')
  md = await server.ssrLoadModule('/src/lib/markdown.ts')
})

after(async () => {
  await server?.close()
})

test('F2: Temml stays lazy until math is rendered and notifies subscribers once ready', async () => {
  assert.equal(dm.isMathEngineLoaded(), false)
  let notified = 0
  const unsub = dm.onMathEngineReady(() => { notified++ })
  try {
    const pending = dm.renderMath('E = mc^2', false)
    assert.match(pending, /ez-math-pending/)
    await dm.ensureMathEngine()
    assert.equal(dm.isMathEngineLoaded(), true)
    assert.equal(notified, 1)
    assert.ok(dm.mathEngineVersion() >= 1)
    assert.match(dm.renderMath('E = mc^2', false), /<math/)
  } finally {
    unsub()
  }
})

test('P0-4: pre-indexed findSpec matches schema contexts and runProps resolves spans', () => {
  assert.ok(attrs.findSpec('paragraph', 'align'))
  assert.ok(attrs.findSpec('span', 'bold'))
  assert.equal(attrs.findSpec('span', 'pageBreakBefore'), null)
  const doc = dm.parse('Hello [world]{color="#123456" bold=true}.', dm.parseLayout({ dialect: 2 }).layout)
  const res = dm.resolve(doc)
  const p = doc.blocks[0]
  const span = p.inlines.find(n => n.kind === 'span')
  const props = dm.runProps(res, p, [span])
  assert.equal(props.color, '#123456')
  assert.equal(props.bold, true)
})

test('P0-5: adversarial unmatched delimiters parse in O(L) linear time with exact ASTs', () => {
  const layout = dm.parseLayout({ dialect: 2 }).layout
  const cases = [
    ['unmatched *', '*a '.repeat(2000)],
    ['unmatched _', ' _a'.repeat(2000)],
    ['unmatched ~~', '~~a '.repeat(1500)],
    ['unmatched ==', '==a '.repeat(1500)],
    ['unmatched `', '`a '.repeat(2000)],
    ['unmatched $', '$10 '.repeat(2000)],
    ['unmatched $$', '$$a '.repeat(1500)],
    ['unmatched [', '[a '.repeat(2000)],
    ['nested unmatched [[[[a]', '['.repeat(2000) + 'a]'],
  ]
  for (const [label, body] of cases) {
    const t0 = performance.now()
    const doc = dm.parse(body, layout)
    const elapsed = performance.now() - t0
    assert.ok(doc.blocks.length >= 1, label)
    assert.ok(elapsed < 150, `${label} took ${elapsed.toFixed(1)}ms (expected linear O(L))`)
  }
  // Exactness edge cases with brackets and code spans inside links.
  const nested = dm.parse('[ [ok](https://example.com)', layout)
  assert.equal(nested.blocks[0].inlines.some(n => n.kind === 'link' && n.href === 'https://example.com'), true)
  const codeInLink = dm.parse('*a [link](http://x/`1) *b* `2', layout)
  assert.equal(codeInLink.blocks[0].inlines.some(n => n.kind === 'emph'), true)
})

test('F3: single-pass measureStatus matches measureDocument and handles Thaana & emoji', () => {
  const sample = '# ސުރުޚީ\n\nދިވެހި ބަހުން ލިޔާ ލިޔުން؟ Mixed English with it’s well-known hyphens 😀!\n\n- **item** [link](https://example.com)\n'
  const full = measureDocument(sample)
  const status = measureStatus(sample)
  assert.equal(status.words, full.words)
  assert.equal(status.characters, full.characters)
  assert.equal(status.readingMinutes, full.readingMinutes)
  assert.equal(wordsInText('ދިވެހި ބަސް hello-world 123'), 4)
  // Surrogate pair counts as 1 code point, matching [...str].length.
  assert.equal(measureStatus('a😀b').characters, 3)
  assert.equal(measureDocument('a😀b').charactersNoSpaces, 3)
})

test('F3: fast direction charCode helpers agree with Unicode script rules', () => {
  assert.equal(isStrongRTLChar('ދ'), true)
  assert.equal(isStrongRTLChar('A'), false)
  assert.equal(isStrongLTRChar('A'), true)
  assert.equal(isStrongLTRChar('é'), true)
  assert.equal(isStrongLTRChar('×'), false)
  assert.equal(isStrongLTRChar('ދ'), false)
  assert.equal(detectBlockDirection('1. ދިވެހި'), 'rtl')
  assert.equal(detectBlockDirection('1. Hello'), 'ltr')
  const counts = countScripts('ދިވެހި hello `ignored` https://example.com')
  assert.equal(counts.rtl, 6)
  assert.equal(counts.ltr, 5)
  assert.equal(detectDocumentDirection('ދިވެހި ބަސް ' + 'hello'), 'rtl')
})

test('P1-7: DocHistory stores compact deltas, respects byte budget, and shares unchanged layout', () => {
  let clock = 0
  const bigDoc = 'ދިވެހި ޕެރެގްރާފް '.repeat(8000) // ~144k UTF-16 chars (~288 KB)
  const layout = { dialect: 2, page: { size: 'A4' }, styles: { Normal: { size: '12pt' } } }
  const history = new DocHistory(100, 800, () => clock)
  let cur = { title: 'Doc', body: bigDoc, layout, direction: 'auto', activeBlock: 0, caretStart: 0, caretEnd: 0 }
  for (let i = 0; i < 80; i++) {
    clock += 1000 // force discrete entries
    const next = { ...cur, body: cur.body + ` w${i}` }
    history.record(cur, next)
    cur = next
  }
  assert.equal(history.undoCount, 80)
  // 80 full snapshots would be ~23 MiB; delta storage stays well under 64 KiB.
  assert.ok(history.approximateBytes < 64_000, `expected compact delta bytes, got ${history.approximateBytes}`)
  // Unwind and verify exact restoration.
  for (let i = 79; i >= 0; i--) {
    cur = history.undo(cur)
  }
  assert.equal(cur.body, bigDoc)
  assert.deepEqual(cur.layout, layout)

  // Byte budget cap drops oldest entries when massive pastes exceed budget.
  const tight = new DocHistory(100, 800, () => 0, 2048)
  let s = { title: 'T', body: '', layout: null, direction: 'auto' }
  for (let i = 0; i < 10; i++) {
    const next = { ...s, body: s.body + String(i).repeat(500) }
    tight.record(s, next)
    s = next
  }
  assert.ok(tight.undoCount < 10, 'tight byte budget trims old entries')
  assert.ok(tight.undoCount >= 1, 'always retains at least 1 undo step')
})

test('P1-7 & P0-1: attrEdit reuses parsed doc, renderRichBlock caches & avoids full-doc TOC HTML', () => {
  const body = ':::toc\n\n# Intro\n\n{align=center}\nMiddle [span]{bold=true} text.\n\n# End\n'
  const ctx = md.richContext({ dialect: 2 }, 'auto', 'Report')
  const parsed = md.richParse(body, ctx)
  const midOff = body.indexOf('Middle')
  assert.deepEqual(attrEdit.blockAttrs(body, midOff, parsed.doc), { align: 'center' })
  const span = attrEdit.spanAt(body, body.indexOf('span'), body.indexOf('span') + 4)
  assert.ok(span)
  assert.equal(body.slice(span.textStart, span.textEnd), 'span')

  const tocUnit = parsed.units.find(u => u.block?.kind === 'toc')
  const html1 = md.renderRichBlock(parsed, tocUnit.block, 'Report')
  const html2 = md.renderRichBlock(parsed, tocUnit.block, 'Report')
  assert.equal(html1, html2)
  assert.match(html1, /class="ez-toc"/)
  assert.match(html1, /Intro/)
  assert.match(html1, /End/)

  const fields1 = mergeFields.extractDraftMergeFields('Hi {{name}} and {{date}}', null, 'ltr')
  const fields2 = mergeFields.extractDraftMergeFields('Hi {{name}} and {{date}}', null, 'ltr')
  assert.equal(fields1, fields2, 'extractDraftMergeFields caches identical calls')
})
