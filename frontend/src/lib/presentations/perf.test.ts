// Targeted correctness & performance tests for presentation optimizations:
// PR-FE-01 (pure checkDeck without deep clone + per-slide DeckCheckCache),
// PR-FE-02 (debounced DeckEditor serialize + keyed renderElementParts parity),
// PR-FE-03 (standalone zero-import count.ts, hoisted resolveTheme, O(N) printDocument).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { performance } from 'node:perf_hooks'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer, type ViteDevServer } from 'vite'

const root = fileURLToPath(new URL('../../..', import.meta.url))
const goldenDeck = readFileSync(new URL('../../../../internal/presentations/testdata/deck.md', import.meta.url), 'utf8')
const countSource = readFileSync(new URL('./count.ts', import.meta.url), 'utf8')

let server: ViteDevServer
let deckMod: typeof import('./deck')
let checkMod: typeof import('./check')
let renderMod: typeof import('./render')
let countMod: typeof import('./count')
let editorMod: typeof import('./editor.svelte')

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../../../node_modules/.vite-presentations-perf', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  deckMod = (await server.ssrLoadModule('/src/lib/presentations/deck.ts')) as unknown as typeof import('./deck')
  checkMod = (await server.ssrLoadModule('/src/lib/presentations/check.ts')) as unknown as typeof import('./check')
  renderMod = (await server.ssrLoadModule('/src/lib/presentations/render.ts')) as unknown as typeof import('./render')
  countMod = (await server.ssrLoadModule('/src/lib/presentations/count.ts')) as unknown as typeof import('./count')
  editorMod = (await server.ssrLoadModule('/src/lib/presentations/editor.svelte.ts')) as unknown as typeof import('./editor.svelte')
})

after(async () => { await server?.close() })

function makeDeck(slideCount: number) {
  const deck = deckMod.parse(goldenDeck)
  while (deck.slides.length < slideCount) {
    const idx = deck.slides.length
    const slide = deckMod.newSlide(deck, idx % 2 === 0 ? 'title-content' : 'two-column')
    slide.id = `s-${idx}`
    deckMod.setPlaceholder(slide, 'title', `Slide ${idx + 1} Heading`)
    deckMod.setPlaceholder(slide, 'body', `- Point one for slide ${idx + 1}\n- Point two with details`)
    deck.slides.push(slide)
  }
  return deck
}

test('PR-FE-01: checkDeck is pure (non-mutating) and DeckCheckCache speeds up single-slide re-checks', () => {
  const deck = makeDeck(80)
  const snapshotBefore = JSON.stringify(deck)
  const cache = new checkMod.DeckCheckCache()
  const versions = new Map<string, number>()
  const slideVersion = (id: string) => versions.get(id) ?? 0

  const t0 = performance.now()
  const first = checkMod.checkDeck(deck, undefined, cache, { globalVersion: 1, slideVersion })
  const coldMs = performance.now() - t0
  // Input deck must not be mutated at all.
  assert.equal(JSON.stringify(deck), snapshotBefore)

  // Modify only slide 10 and bump only slide 10's version.
  const target = deck.slides[10]
  target.elements[0].text = 'Lorem ipsum updated title'
  versions.set(target.id, 1)

  const t1 = performance.now()
  const cached = checkMod.checkDeck(deck, undefined, cache, { globalVersion: 1, slideVersion })
  const warmMs = performance.now() - t1

  // Must match an uncached checkDeck byte-for-byte.
  const fresh = checkMod.checkDeck(deck)
  assert.deepEqual(cached, fresh)
  assert.ok(cached.findings.some(f => f.slideIndex === 10 && f.code === 'placeholder_text'))
  assert.equal(first.slideCount, 80)
  console.log(`[bench] checkDeck 80 slides: cold=${coldMs.toFixed(2)}ms, 1-slide cached=${warmMs.toFixed(2)}ms`)
  assert.ok(warmMs < coldMs || warmMs < 5, `cached check (${warmMs.toFixed(2)}ms) should be fast`)
})

test('PR-FE-02: DeckEditor debounces serialize() on rapid typing, flushes synchronously, and preserves undo/redo', () => {
  let clock = 0
  let saves = 0
  let lastSaved = ''
  const editor = new editorMod.DeckEditor(body => { saves++; lastSaved = body }, () => clock)
  const bigBody = deckMod.serialize(makeDeck(60))
  editor.load('d-perf', bigBody)
  const elId = editor.slide!.elements[0].id

  const t0 = performance.now()
  // Simulate 50 rapid keystrokes within the merge window.
  for (let i = 1; i <= 50; i++) {
    clock += 10
    editor.updateElement(elId, { text: `Typed ${i}` }, 'text')
  }
  const typingMs = performance.now() - t0
  console.log(`[bench] 50 rapid keystrokes on 60-slide deck: ${typingMs.toFixed(2)}ms (saves=${saves})`)
  // Zero synchronous full-deck saves while typing rapidly inside the merge window.
  assert.equal(saves, 0)
  assert.equal(editor.slide!.elements[0].text, 'Typed 50')

  // Synchronous flush (e.g. before export/AI/Present Mode) serializes immediately.
  const flushed = editor.source
  assert.equal(saves, 1)
  assert.ok(flushed.includes('Typed 50'))
  assert.equal(lastSaved, flushed)

  // Undo restores original text cleanly in 1 step.
  editor.undo()
  assert.equal(editor.source, bigBody)
  editor.redo()
  assert.equal(editor.slide!.elements[0].text, 'Typed 50')
  editor.dispose()
})

test('PR-FE-02/03: renderElementParts matches renderSlide byte-for-byte and printDocument preserves slide numbers', () => {
  const deck = deckMod.parse(goldenDeck)
  for (const slide of deck.slides) {
    const opts = { media: 'live' as const, ids: true, mediaVersion: 2 }
    const expected = renderMod.renderSlide(deck, slide, opts)
    const frame = renderMod.renderSlideFrame(deck, slide, opts)
    const els = deckMod.resolved(deck, slide)
    const partsHTML = els.map(el => {
      const part = renderMod.renderElementParts(deck, el, frame.roles, frame.rt, opts)
      const id = ` data-element="${el.id}"${el.master ? ' data-master="1"' : ''}`
      const style = renderMod.elementBoxGeometry(el.x, el.y, el.w, el.h, part.restStyle)
      return `<div class="${part.className}"${id} style="${style}">${part.innerHTML}</div>`
    }).join('')
    const rebuilt = `<div class="ez-slide" style="${frame.style}">${frame.bgLayer}${partsHTML}</div>`
    assert.equal(rebuilt, expected)
  }

  // printDocument preserves original 1-based slide numbers when a middle slide is hidden.
  const d3 = makeDeck(4)
  for (const s of d3.slides) s.hidden = undefined
  d3.slides[1].hidden = true
  const printed = renderMod.printDocument(d3, 'Test', { mode: 'slides', slideNumbers: true, includeHidden: false })
  assert.ok(printed.includes('<footer>1</footer>'))
  assert.ok(!printed.includes('<footer>2</footer>'))
  assert.ok(printed.includes('<footer>3</footer>'))
  assert.ok(printed.includes('<footer>4</footer>'))
})

test('PR-FE-03: standalone count.ts has zero imports and matches deck parsing on edge cases', () => {
  assert.ok(!/\bimport\b/.test(countSource), 'count.ts must have zero imports')
  assert.equal(countMod.countSlides(''), 0)
  assert.equal(countMod.countSlides('   \n\n  '), 0)
  assert.equal(countMod.countSlides('<!-- edzet:deck {"size":"16:9"} -->'), 0)
  assert.equal(countMod.countSlides(goldenDeck), deckMod.parse(goldenDeck).slides.length)
  assert.equal(countMod.countSlides('# One\n<!-- notes\n---\n-->\n---\n# Two\r\n---\r\n# Three\n'), 3)
  assert.equal(countMod.countSlides('<!-- notes inline --- -->\n---\n# Two'), 2)
  assert.equal(countMod.countSlides(goldenDeck), deckMod.countSlides(goldenDeck))
})
