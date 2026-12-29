// Headless checks for Presentations: the deck format against the Go golden
// file, slide operations, undo/redo, keyboard rules, master inheritance and
// the presenter timer. Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const golden = readFileSync(new URL('../../internal/presentations/testdata/deck.md', import.meta.url), 'utf8')

let server, deck, history, keys, presenter, render, DeckEditor
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-presentations', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  deck = await server.ssrLoadModule('/src/lib/presentations/deck.ts')
  history = await server.ssrLoadModule('/src/lib/presentations/history.ts')
  keys = await server.ssrLoadModule('/src/lib/presentations/keys.ts')
  presenter = await server.ssrLoadModule('/src/lib/presentations/presenter.ts')
  render = await server.ssrLoadModule('/src/lib/presentations/render.ts')
  DeckEditor = (await server.ssrLoadModule('/src/lib/presentations/editor.svelte.ts')).DeckEditor
})
after(async () => { await server?.close() })

test('parses and writes the Go golden deck byte for byte', () => {
  const parsed = deck.parse(golden)
  assert.equal(deck.serialize(parsed), golden)
  assert.equal(parsed.slides.length, 3)
  assert.equal(parsed.settings.theme.headingFont, 'MV Faseyha')
  assert.equal(parsed.slides[0].notes, 'Welcome everyone.\n---\nKeep it short --> then move on.')
  const body = parsed.slides[1].elements[1].text
  assert.match(body, /\n---\n\\---\n<!-- slide not a slide -->$/)
  const image = parsed.slides[1].elements[2]
  assert.equal(image.src, 'assets/cover%20art.png')
  assert.equal(image.alt, 'Cover [art]')
  assert.deepEqual(parsed.slides[2].elements[0].table, [['Atoll', 'Count'], ['Malé | North', '12'], ['ހއ', 'multi\nline']])
  assert.deepEqual(parsed.slides[2].elements[1].chart.series[0].values, [3, 4.5, 2])
  assert.equal(parsed.slides[2].hidden, true)
  assert.equal(parsed.slides[1].transition.delaySeconds, 5)
})

test('opens plain Marp Markdown and keeps format syntax inside content', () => {
  const plain = deck.parse('# Hello\n\n- one\n- two\n\n---\n\n# Second\n\n<!-- notes\nSay hi\n-->\n')
  assert.equal(plain.slides.length, 2)
  assert.equal(deck.slideTitle(plain.slides[0]), 'Hello')
  assert.equal(plain.slides[1].notes, 'Say hi')
  const edited = deck.parse(deck.serialize(plain))
  deck.setPlaceholder(edited.slides[0], 'body', '---\n<!-- el {"x":1} -->\nnotes --> here')
  edited.slides[0].notes = '-->\n---'
  const again = deck.parse(deck.serialize(edited))
  assert.equal(again.slides.length, 2)
  assert.equal(again.slides[0].elements.find(el => el.placeholder === 'body').text, '---\n<!-- el {"x":1} -->\nnotes --> here')
  assert.equal(again.slides[0].notes, '-->\n---')
})

test('resolves placeholders from their layout master', () => {
  const d = deck.parse(golden)
  const slide = d.slides[1]
  let [title] = deck.resolved(d, slide)
  assert.equal(title.w, 1152)
  assert.equal(title.style.fontSize, 40)
  d.settings.masters['title-content'].elements[0].y = 12
  d.settings.masters['title-content'].elements[0].style.color = '#ff0000'
  d.settings.masters['title-content'].elements.push({ id: 'logo', type: 'text', x: 1, y: 1, w: 10, h: 10, text: 'Logo' })
  const drawn = deck.resolved(d, slide)
  assert.equal(drawn[0].text, 'Logo')
  assert.equal(drawn[0].master, true)
  assert.equal(drawn[1].y, 12)
  assert.equal(drawn[1].style.color, '#ff0000')
  slide.elements[0].style = { fontSize: 20 }
  title = deck.resolved(d, slide)[1]
  assert.equal(title.style.fontSize, 20)
  assert.equal(title.style.color, '#ff0000')
  deck.setSize(d, '4:3')
  assert.equal(d.settings.masters['title-content'].elements[1].w, 864)
})

test('slide operations add, duplicate, move and delete', () => {
  const d = deck.parse(golden)
  const at = deck.insertSlide(d, deck.newSlide(d, 'two-column'), 1)
  assert.equal(at, 1)
  assert.deepEqual(d.slides[1].elements.map(el => el.placeholder), ['title', 'left', 'right'])
  const copy = deck.duplicateSlide(d, 0)
  assert.equal(copy, 1)
  assert.notEqual(d.slides[1].id, d.slides[0].id)
  d.slides[1].elements[0].text = 'Changed'
  assert.equal(d.slides[0].elements[0].text, 'ދިވެހި ރިޕޯޓް')
  assert.equal(deck.moveSlide(d, 0, 99), d.slides.length - 1)
  deck.deleteSlide(d, 0)
  assert.equal(d.slides.length, 4)
  assert.throws(() => deck.deleteSlide(d, 10))
})

test('reads slide text into paragraphs, lists and runs', () => {
  const ps = deck.paragraphs('# Head\n- one **bold** and *it*\n  - two\n1. a\n2. b\nsnake_case\nދިވެހި English')
  assert.deepEqual(ps.map(p => [p.heading, p.list, p.level, p.number ?? 0]),
    [[1, '', 0, 0], [0, 'bullet', 0, 0], [0, 'bullet', 1, 0], [0, 'number', 0, 1], [0, 'number', 0, 2], [0, '', 0, 0], [0, '', 0, 0]])
  assert.deepEqual(ps[1].runs, [{ text: 'one ' }, { text: 'bold', bold: true }, { text: ' and ' }, { text: 'it', italic: true }])
  assert.equal(ps[5].runs[0].text, 'snake_case')
  assert.equal(deck.isRTL('ދިވެހި English'), true)
  assert.equal(deck.isRTL('English ދިވެހި'), false)
  assert.equal(deck.toggleList('  item', 'bullet'), '  - item')
  assert.equal(deck.toggleList('- item', 'number'), '1. item')
  assert.equal(deck.toggleList('1. item', 'number'), 'item')
  const mapped = deck.mapLines('a\nb\nc', 2, 3, line => deck.indentLine(line, 1))
  assert.equal(mapped.text, 'a\n  b\nc')
})

test('undo and redo whole edits and merge quick typing', () => {
  let clock = 0
  const saved = []
  const editor = new DeckEditor(body => saved.push(body), () => clock)
  editor.load('d1', golden)
  assert.equal(editor.canUndo, false)
  editor.addSlide('section')
  assert.equal(editor.deck.slides.length, 4)
  assert.equal(editor.current, 1)
  assert.equal(editor.canUndo, true)
  editor.setNotes('a')
  clock += 100
  editor.setNotes('ab')
  clock += 2000
  editor.setNotes('abc')
  editor.undo()
  assert.equal(editor.slide.notes, 'ab')
  editor.undo()
  assert.equal(editor.slide.notes, '')
  editor.undo()
  assert.equal(editor.deck.slides.length, 3)
  assert.equal(saved.at(-1), golden)
  editor.redo()
  assert.equal(editor.deck.slides.length, 4)
  assert.equal(editor.canRedo, true)
  editor.duplicate(0)
  assert.equal(editor.canRedo, false)
  // The editor's own save does not reload; an outside change does and clears undo history.
  editor.load('d1', saved.at(-1))
  assert.equal(editor.canUndo, true)
  editor.load('d1', golden)
  assert.equal(editor.deck.slides.length, 3)
  assert.equal(editor.canUndo, false)
  assert.equal(editor.canRedo, false)
  editor.load('d2', golden)
  assert.equal(editor.canUndo, false)
  assert.equal(editor.current, 0)
})

test('editing a master updates every slide using its layout', () => {
  const editor = new DeckEditor(() => undefined)
  editor.load('d1', golden)
  editor.master = 'title-content'
  editor.updateElement('title', { y: 5 })
  editor.master = null
  assert.equal(editor.resolve(editor.deck.slides[1])[0].y, 5)
  editor.addSlide('title-content')
  assert.equal(editor.resolve(editor.slide)[0].y, 5)
})

test('editor keyboard shortcuts', () => {
  const c = (key, extra = {}, typing = false) => keys.editorCommand({ key, ...extra }, typing)
  assert.equal(c('m', { metaKey: true }), 'new-slide')
  assert.equal(c('d', { ctrlKey: true }), 'duplicate-slide')
  assert.equal(c('z', { metaKey: true }), 'undo')
  assert.equal(c('z', { metaKey: true, shiftKey: true }), 'redo')
  assert.equal(c('y', { ctrlKey: true }), 'redo')
  assert.equal(c('ArrowDown'), 'next-slide')
  assert.equal(c('PageUp'), 'previous-slide')
  assert.equal(c('ArrowDown', {}, true), null)
  assert.equal(c('Delete'), 'delete-slide')
  assert.equal(c('Enter', { metaKey: true, shiftKey: true }), 'present-current')
  assert.equal(c('m', { metaKey: true, isComposing: true }), null)
})

test('slide show keys: next, back, jump, blank and exit', () => {
  const show = new keys.ShowKeys()
  const k = (key, blanked = false, extra = {}) => show.handle({ key, ...extra }, blanked)
  assert.deepEqual(k('ArrowRight'), { type: 'next' })
  assert.deepEqual(k(' '), { type: 'next' })
  assert.deepEqual(k(' ', false, { shiftKey: true }), { type: 'back' })
  assert.deepEqual(k('PageUp'), { type: 'back' })
  assert.equal(k('1'), null)
  assert.equal(k('2'), null)
  assert.deepEqual(k('Enter'), { type: 'goto', number: 12 })
  assert.deepEqual(k('Enter'), { type: 'next' })
  assert.deepEqual(k('b'), { type: 'blank', color: 'black' })
  assert.deepEqual(k('W'), { type: 'blank', color: 'white' })
  assert.deepEqual(k('ArrowRight', true), { type: 'unblank' })
  assert.deepEqual(k(' ', true), { type: 'unblank' })
  assert.deepEqual(k('Escape', true), { type: 'exit' })
  assert.equal(k('l', false, { metaKey: true }), null)
  assert.equal(keys.step([false, true, false], 0, 1), 2)
  assert.equal(keys.step([false, true, false], 2, -1), 0)
  assert.equal(keys.step([false], 0, 1), -1)
})

test('presenter stopwatch pauses, resumes and resets', () => {
  let now = 1000
  const watch = new presenter.Stopwatch(() => now)
  assert.equal(watch.elapsed(), 0)
  watch.start()
  now += 5000
  assert.equal(watch.elapsed(), 5000)
  watch.pause()
  now += 10000
  assert.equal(watch.elapsed(), 5000)
  watch.toggle()
  now += 1500
  assert.equal(watch.elapsed(), 6500)
  watch.reset()
  assert.equal(watch.elapsed(), 0)
  assert.equal(watch.running, true)
  now += 61000
  assert.equal(presenter.formatDuration(watch.elapsed()), '1:01')
  assert.equal(presenter.formatDuration(3_725_000), '1:02:05')
  assert.equal(presenter.isShowMessage({ type: 'state', documentId: 'd', body: '', index: 0, blank: '' }), true)
  assert.equal(presenter.isShowMessage({ type: 'state', documentId: 'd', body: '', index: 0, blank: 'red' }), false)
  assert.equal(presenter.isShowMessage(null), false)
})

test('history is bounded', () => {
  const h = new history.History(2, 0, () => 0)
  h.record('a'); h.record('b'); h.record('c')
  assert.equal(h.undo('d'), 'c')
  assert.equal(h.undo('c'), 'b')
  assert.equal(h.undo('b'), undefined)
})

test('renders slide text escaped, per-paragraph dir=auto, and safe styles', () => {
  const d = { settings: deck.defaultSettings(), slides: [] }
  const slide = deck.newSlide(d, 'title-content')
  deck.setPlaceholder(slide, 'title', 'ދިވެހި <script>alert(1)</script>')
  deck.setPlaceholder(slide, 'body', '- one\n- two')
  slide.elements.push({ id: 'x', type: 'shape', shape: 'ellipse', x: 0, y: 0, w: 10, h: 10,
    style: { fill: 'red;background:url(javascript:1)', fontFamily: 'x"; color: red' } })
  d.slides.push(slide)
  const html = render.renderSlide(d, slide, { media: 'static' })
  assert.doesNotMatch(html, /<script>/)
  assert.match(html, /&#60;script&#62;/)
  assert.match(html, /<p class="ez-p" dir="auto"/)
  assert.doesNotMatch(html, /javascript:/)
  assert.equal(render.safeColor('#0f766e'), '#0f766e')
  assert.equal(render.safeColor('red;x:y'), '')
})

test('draws bar, line and pie charts as SVG', () => {
  const theme = deck.defaultTheme()
  for (const type of ['bar', 'line', 'pie']) {
    const svg = render.chartSVG({ type, labels: ['A', 'B'], series: [{ name: 'S', values: [1, 3] }] }, 400, 300, theme)
    assert.match(svg, /^<svg/)
    assert.match(svg, type === 'pie' ? /<path/ : type === 'line' ? /<polyline|<path/ : /<rect/)
  }
})

test('print layouts cover slides, handouts and notes pages', () => {
  const d = deck.parse(golden)
  const slides = render.printDocument(d, 'Deck', { mode: 'slides', slideNumbers: false })
  assert.match(slides, /<!doctype html>/i)
  const handouts = render.printDocument(d, 'Deck', { mode: 'handouts', perPage: 3, noteLines: true, thumbnails: true })
  const notes = render.printDocument(d, 'Deck', { mode: 'notes' })
  assert.match(notes, /Welcome everyone\./)
  assert.notEqual(handouts, slides)
  const bare = render.printDocument(d, 'Deck', { mode: 'handouts', perPage: 3, noteLines: true, thumbnails: false })
  assert.ok(bare.length < handouts.length)
})

test('print layouts use the chosen writing fonts and fall back to system fonts', () => {
  const d = deck.parse(golden)
  const fallback = /:root \{ --writing-font: 'MV Faseyha', Faruma, 'Noto Sans Thaana', system-ui, sans-serif; \}/
  assert.match(render.printDocument(d, 'Deck', { mode: 'slides' }), fallback)
  const chosen = '"Georgia", system-ui, "MV Waheed", sans-serif'
  for (const mode of ['slides', 'handouts', 'notes']) {
    assert.ok(render.printDocument(d, 'Deck', { mode, writingFont: chosen }).includes(`:root { --writing-font: ${chosen}; }`))
  }
  assert.match(render.printDocument(d, 'Deck', { mode: 'notes', writingFont: 'x; } </style>' }), fallback)
})

test('newDeckBody starts with one titled slide', () => {
  const body = deck.newDeckBody('ތަޖުރިބާ')
  const parsed = deck.parse(body)
  assert.equal(parsed.slides.length, 1)
  assert.equal(parsed.slides[0].layout, 'title')
  assert.equal(deck.slideTitle(parsed.slides[0]), 'ތަޖުރިބާ')
  assert.equal(deck.serialize(parsed), body)
})

test('elementRange maps a text box to its exact body span', () => {
  const d = deck.parse(golden)
  const body = deck.serialize(d)
  const slide = d.slides[1]
  const el = slide.elements.find(item => item.type === 'text' && item.text)
  const range = deck.elementRange(body, slide.id, el.id, d)
  if (range) assert.equal(body.slice(range.start, range.end), range.text)
})

test('Home starters build decks that survive the stored format', async () => {
  const starters = await server.ssrLoadModule('/src/lib/presentations/starters.ts')
  assert.deepEqual(starters.DECK_STARTERS.map(item => item.id), ['blank', 'pitch', 'talk', 'bilingual'])
  for (const starter of starters.DECK_STARTERS) {
    assert.ok(starter.name.split(' ').length <= 3, starter.name)
    const body = starters.starterBody(starter, starter.title)
    const parsed = deck.parse(body)
    assert.equal(deck.serialize(parsed), body, starter.id + ' round-trips')
    assert.equal(parsed.slides.length, starter.build(starter.title).slides.length)
    assert.ok(parsed.slides.length >= (starter.blank ? 1 : 4), starter.id)
    assert.ok(deck.slideTitle(parsed.slides[0]), starter.id + ' opens on a titled slide')
  }
  const blank = deck.parse(starters.starterBody(starters.DECK_STARTERS[0], 'My deck'))
  assert.equal(deck.slideTitle(blank.slides[0]), 'My deck')
  const bilingual = starters.DECK_STARTERS[3].build('')
  assert.ok(deck.isRTL(deck.slideTitle(bilingual.slides[0])))
})

test('Home shows one relative timestamp', async () => {
  const { edited, editedTitle, greeting } = await server.ssrLoadModule('/src/lib/edited.ts')
  const now = new Date(2026, 5, 15, 12, 0).getTime()
  const ago = minutes => new Date(now - minutes * 60_000).toISOString()
  assert.equal(edited(ago(0), now), 'Edited just now')
  assert.equal(edited(ago(5), now), 'Edited 5 min ago')
  assert.equal(edited(ago(180), now), 'Edited 3h ago')
  assert.equal(edited(ago(24 * 60), now), 'Edited yesterday')
  assert.equal(edited(ago(3 * 24 * 60), now), 'Edited 3 days ago')
  assert.equal(edited(ago(30 * 24 * 60), now), 'Edited May 16')
  assert.match(edited(ago(400 * 24 * 60), now), /^Edited \w+ \d+, 2025$/)
  assert.equal(edited('', now), '')
  assert.equal(editedTitle('nonsense'), undefined)
  assert.match(editedTitle(ago(5)), /^Last edited /)
  assert.equal(greeting(new Date(2026, 5, 15, 9).getTime()), 'Good morning')
  assert.equal(greeting(new Date(2026, 5, 15, 14).getTime()), 'Good afternoon')
  assert.equal(greeting(new Date(2026, 5, 15, 22).getTime()), 'Good evening')
})

test('an outside reload shows a new image, keeps the slide and drops a vanished selection', () => {
  const editor = new DeckEditor(() => undefined)
  editor.load('d1', golden)
  editor.current = 1
  const old = editor.slide.elements[0]?.id ?? 'gone'
  editor.selected = old
  const d = deck.parse(golden)
  d.slides[1].elements = [{ id: 'img1', type: 'image', src: 'assets/photo.png', x: 0, y: 0, w: 100, h: 100 }]
  editor.load('d1', deck.serialize(d))
  assert.equal(editor.current, 1)
  assert.ok(editor.deck.slides[1].elements.some(el => el.id === 'img1' && el.type === 'image'))
  assert.equal(editor.selected, null)
})

test('slide images bust the media cache only when a media version is set', () => {
  const d = { settings: deck.defaultSettings(), slides: [] }
  const slide = deck.newSlide(d, 'title-content')
  slide.elements.push({ id: 'img', type: 'image', src: 'assets/photo.png', x: 0, y: 0, w: 100, h: 100 })
  d.slides.push(slide)
  const plain = render.renderSlide(d, slide, { media: 'static' })
  assert.match(plain, /src="[^"]*\/edzet-media\/[^"?]*photo\.png"/)
  assert.doesNotMatch(render.renderSlide(d, slide, { media: 'static', mediaVersion: 0 }), /v=/)
  assert.match(render.renderSlide(d, slide, { media: 'static', mediaVersion: 3 }), /photo\.png\?v=3"/)
  assert.doesNotMatch(render.printDocument(d, 'Deck', { mode: 'slides' }), /\?v=/)
})

test('file metrics count stored slides, cells by sheet, browser pages and readable words', async () => {
  const { fileMetric, fileLanguage } = await server.ssrLoadModule('/src/lib/components/fileMetrics.ts')
  assert.equal(fileMetric('presentation', golden), deck.parse(golden).slides.length + ' slides')
  assert.equal(fileMetric('presentation', '# Heading\n<!-- notes\n---\n-->\n---\n# Next'), '2 slides')
  assert.equal(fileMetric('spreadsheet', '## Income\nA1\t## text\n## Expenses\nB4\t22'), '2 sheets')
  assert.equal(fileMetric('browser', '## Trail\n- [n1] [Sample](https://example.org)\n## Annotations'), '1 page')
  assert.equal(fileMetric('browser', '', 3), '3 pages')
  assert.equal(fileMetric('note', '## ދިވެހި [poem](https://example.org)'), '2 words')
  assert.equal(fileMetric('note', ''), '0 words')
  assert.equal(fileLanguage('<!-- layout data --> [ދިވެހި](https://example.org)', 'English title'), 'dv')
  assert.equal(fileLanguage('Travel notes', 'ދިވެހި'), 'en')
  assert.equal(fileLanguage('', 'ދިވެހި'), 'dv')
  assert.equal(fileLanguage('123', ''), undefined)
  assert.equal(fileLanguage('日本語', ''), undefined)
})

test('wave 4A slides fixes keep filmstrip containment, IME guards, canvas drag/edit safety, and selectable findings', () => {
  const workspace = readFileSync(new URL('../src/lib/presentations/PresentationWorkspace.svelte', import.meta.url), 'utf8')
  const canvas = readFileSync(new URL('../src/lib/presentations/SlideCanvas.svelte', import.meta.url), 'utf8')
  const check = readFileSync(new URL('../src/lib/presentations/DesignCheckPopover.svelte', import.meta.url), 'utf8')

  // H17: filmstrip shrinks cleanly, thumbnails avoid paint containment clipping, drop indicator stays inside bounds.
  assert.match(workspace, /\.filmstrip-pane\s*\{[^}]*min-block-size:\s*0;/)
  assert.match(workspace, /li\[role="option"\]\s*\{[^}]*contain:\s*layout style;[^}]*contain-intrinsic-block-size:\s*auto var\(--thumb-block-size,/)
  assert.doesNotMatch(workspace, /li\[role="option"\]\s*\{[^}]*contain:[^;]*paint/)
  assert.match(workspace, /\.sorter li\[role="option"\]\s*\{[^}]*contain-intrinsic-block-size:\s*auto var\(--sorter-block-size,/)
  assert.match(workspace, /\.drop-target::before\s*\{[^}]*inset-block-start:\s*0;/)
  // Section rename guards IME composition and isolates Escape.
  assert.match(workspace, /renamingSectionTitle[\s\S]*?e\.isComposing \|\| e\.keyCode === 229[\s\S]*?e\.preventDefault\(\); e\.stopPropagation\(\); renamingSectionId = null/)
  // Format bar buttons keep focus on the active canvas textarea.
  assert.match(workspace, /class="format-bar"[^>]*\n\s*onmousedown=\{event => \{ if \(\(event\.target as HTMLElement\)\.closest\('button'\)\) event\.preventDefault\(\) \}\}/)

  // SlideCanvas: focusout across stage + format-bar ends inline edit when leaving both.
  assert.match(canvas, /document\.addEventListener\('focusout', onFocusOut\)/)
  assert.match(canvas, /stage\?\.contains\(next\) \|\| formatBar\?\.contains\(next\)/)
  // Drag tracks pointerId and cleans up on lostpointercapture + window blur.
  assert.match(canvas, /type Drag = \{ pointerId: number;/)
  assert.match(canvas, /if \(!drag \|\| drag\.pointerId !== event\.pointerId\) return/)
  assert.match(canvas, /onlostpointercapture=\{event => \{ if \(drag\?\.pointerId === event\.pointerId\) cancelDrag\(\) \}\}/)
  assert.match(canvas, /<svelte:window onblur=\{cancelDrag\} \/>/)
  // Inline text / table editing guards IME composition.
  assert.match(canvas, /function editKeys\(event: KeyboardEvent\)\s*\{\s*if \(event\.isComposing \|\| event\.keyCode === 229\) return/)

  // DesignCheckPopover: finding body and suggestion text allow selection.
  assert.match(check, /class="finding-body" data-selectable/)
  assert.match(check, /\.finding-body\s*\{[^}]*-webkit-user-select:\s*text;[^}]*user-select:\s*text;/)
})
