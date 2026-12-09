// Headless checks for the plugin editor surface: live block processors with
// guaranteed cleanup and a static export fallback, suggesters and keymaps that
// stand aside for IME composition and a locked editor, hover cards, margin
// marks and folds, the Slides and Sheets bridges, and scoped injectCSS. The
// real runtime, stores, pipeline, deck editor and sheet controller load
// through Vite's SSR loader. No window opens. Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { container, documentRecord, manifest, startHarness } from './pluginHarness.mjs'

let h, pipeline, bridge, deck, DeckEditor, SheetController, workbook

const body = '# Report\n\n```chart\nދިވެހި,10\nEnglish,4\n```\n\n```live\nx < y\n```\n\nText with [[link'
const key = (name, extra = {}) => ({ key: name, metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, isComposing: false, ...extra })

before(async () => {
  h = await startHarness('editor-surface')
  pipeline = await h.load('/src/lib/export/pipeline.ts')
  bridge = (await h.load('/src/lib/plugins/editorBridge.ts')).editorBridge
  deck = await h.load('/src/lib/presentations/deck.ts')
  DeckEditor = (await h.load('/src/lib/presentations/editor.svelte.ts')).DeckEditor
  SheetController = (await h.load('/src/lib/spreadsheets/controller.svelte.ts')).SheetController
  workbook = await h.load('/src/lib/spreadsheets/workbook.ts')
  h.backend.documents.set('d1', documentRecord('d1', { title: 'Report', body, direction: 'auto' }))
  h.backend.documents.set('deck', documentRecord('deck', { kind: 'presentation', title: 'Deck', body: deck.newDeckBody('ފުރަތަމަ ސްލައިޑް') }))
  h.backend.documents.set('book', documentRecord('book', { kind: 'spreadsheet', title: 'Book', body: '' }))
  h.sources['html-design'] = { 'index.js': 'export function activate() {}' }
  h.sources.surface = { 'index.js': `
    export function activate(api) {
      const log = globalThis.__surface = { api, mounts: [], cleanups: [], keys: [], selected: [], contexts: [] }
      api.editor.registerBlockProcessor('chart', {
        render(source, container, context) {
          log.mounts.push(source)
          log.contexts.push(context)
          container.textContent = 'chart of ' + source.split('\\n').length + ' rows'
          return () => log.cleanups.push(source)
        },
        renderStatic: (source, context) =>
          '<figure class="chart" data-dir="' + context.direction + '"><figcaption>' + source.split('\\n')[0] +
          '</figcaption><script>steal()</scr' + 'ipt><iframe src="https://example.com"></iframe></figure>',
      })
      // Live only, given as a bare function: an export keeps the fence as code.
      api.editor.registerBlockProcessor('live', async (source, container) => {
        log.mounts.push(source)
        return () => log.cleanups.push(source)
      })
      api.editor.registerBlockRenderer({ id: 'old', language: 'legacy', render: (source, context) => '<b onclick="x()">' + context.language + ':' + source + '</b>' })
      api.editor.registerSuggester({
        id: 'links', trigger: '[[',
        getSuggestions: query => [{ label: 'ދިވެހި ލިޔުން', detail: 'doc' }, { label: 'Report', insertText: '[[Report]]' }].filter(item => item.label.includes(query)),
      })
      api.editor.registerSuggester({
        id: 'emoji', trigger: /:([a-z]{2,})$/,
        getSuggestions: query => [{ id: 'smile', label: ':' + query + ':' }],
        onSelect: (item, context) => { log.selected.push([item.id, context.match.query]); context.replace('🙂') },
      })
      api.editor.registerKeymap({ id: 'low', priority: 1, handleKeydown: event => { log.keys.push('low:' + event.key); return event.key === 'F2' } })
      api.editor.registerKeymap({ id: 'high', priority: 9, handleKeydown: (event, context) => { log.keys.push('high:' + event.key + '@' + context.documentId); return event.key === 'F1' } })
      api.editor.registerHoverProvider({ id: 'peek', provideHover: context => context.word === 'none' ? null
        : { title: context.word, html: '<p>about <b>' + context.word + '</b></p><script>steal()</scr' + 'ipt>' } })
      api.editor.registerGutterProvider({ id: 'marks', provideMarkers: ({ blocks }) =>
        blocks.filter(block => block.type === 'heading').map(block => ({ offset: block.start, text: 'H', title: 'Heading' })) })
      api.editor.registerFoldProvider({ id: 'sections', provideFoldRanges: ({ blocks }) =>
        blocks.filter(block => block.type === 'heading').map(block => ({ start: block.start, end: blocks.at(-1).end, label: 'Section' })) })
      api.editor.registerInlineWidget({ id: 'badge', match: /#(\\d+)/, render: () => {} })
    }` }
  h.sources.reader = { 'index.js': 'export function activate(api) { globalThis.__reader = api }' }
})
after(() => h?.server.close())

test('a live block processor mounts into its container and always cleans up', async () => {
  await h.use(manifest('surface'), manifest('html-design', { source: 'bundled' }))
  assert.deepEqual(h.plugins.status.surface, { state: 'active', error: '' })
  assert.equal(await h.editor.open('d1'), true)
  const log = globalThis.__surface

  // In the page a live block is a placeholder that carries its source, escaped.
  const placeholder = h.plugins.renderBlock('live', 'x < y & "z"', { live: true })
  assert.equal(placeholder, '<div class="plugin-block-live" data-block-language="live" data-block-source="x &lt; y &amp; &quot;z&quot;"></div>')
  assert.doesNotMatch(placeholder, /data-plugin-id/)

  const node = container()
  const source = 'ދިވެހި,10\nEnglish,4'
  const updates = []
  const mount = h.plugins.mountBlockProcessor(node, { language: 'chart', source, documentId: 'd1', blockStart: 10, blockEnd: 40,
    direction: 'rtl', updateSource: next => updates.push(next) })
  assert.deepEqual(log.mounts, [source])
  assert.equal(node.textContent, 'chart of 2 rows')
  assert.equal(node.dataset.pluginId, 'surface')
  const context = log.contexts[0]
  assert.equal(context.documentId, 'd1')
  assert.deepEqual([context.blockStart, context.blockEnd, context.direction], [10, 40, 'rtl'])
  assert.equal(context.signal.aborted, false)

  // updateSource writes through the host, and never while the editor is locked.
  context.updateSource('ދިވެހި,11')
  assert.deepEqual(updates, ['ދިވެހި,11'])
  h.editor.locked = true
  context.updateSource('locked out')
  h.editor.locked = false
  context.updateSource(42)
  assert.deepEqual(updates, ['ދިވެހި,11'])

  // The same block moving in the document is no remount; a new source is.
  mount.update({ language: 'chart', source, documentId: 'd1', blockStart: 90, blockEnd: 120, direction: 'rtl' })
  assert.equal(log.mounts.length, 1)
  assert.equal(context.blockStart, 90, 'a mounted block reads where it sits now')
  mount.update({ language: 'chart', source: 'a,1', documentId: 'd1', blockStart: 90, blockEnd: 100 })
  assert.deepEqual(log.cleanups, [source], 'the old render is cleaned up before the new one')
  assert.equal(context.signal.aborted, true)
  assert.deepEqual(log.mounts, [source, 'a,1'])
  context.updateSource('after unmount')
  assert.deepEqual(updates, ['ދިވެހި,11'], 'a cleaned-up block cannot write')

  // Unmounting cleans up once, however often it is asked.
  mount.destroy()
  mount.destroy()
  assert.deepEqual(log.cleanups, [source, 'a,1'])
  assert.equal(node.dataset.pluginId, undefined)
  assert.equal(node.children.length, 0)

  // A render that returns its cleanup later is still cleaned up.
  const late = container()
  const lateMount = h.plugins.mountBlockProcessor(late, { language: 'live', source: 'late' })
  lateMount.destroy()
  await h.flush()
  assert.deepEqual(log.cleanups.slice(2), ['late'])

  // A language nobody renders mounts nothing.
  const none = container()
  h.plugins.mountBlockProcessor(none, { language: 'nothing', source: 'x' }).destroy()
  assert.equal(none.dataset.pluginId, undefined)
})

test('a block processor needs editor:write to change its source', async () => {
  h.sources.viewer = { 'index.js': `
    export function activate(api) {
      api.editor.registerBlockProcessor('view', (source, container, context) => { globalThis.__viewer = context })
    }` }
  await h.use(manifest('surface'), manifest('html-design', { source: 'bundled' }), manifest('viewer', { permissions: ['ui:chrome'] }))
  const updates = []
  const mount = h.plugins.mountBlockProcessor(container(), { language: 'view', source: 'x', documentId: 'd1', updateSource: next => updates.push(next) })
  globalThis.__viewer.updateSource('changed')
  assert.deepEqual(updates, [])
  assert.ok(h.plugins.logs.viewer.some(entry => entry.source === 'permission' && entry.message.includes('"editor:write"')))
  mount.destroy()
  // One renderer per language, across processors and the old renderers.
  assert.throws(() => globalThis.__surface.api.editor.registerBlockProcessor('view', () => {}), /already have a renderer/)
  assert.throws(() => globalThis.__surface.api.editor.registerBlockRenderer({ id: 'again', language: 'chart', render: () => '' }), /already have a renderer/)
  assert.throws(() => globalThis.__surface.api.editor.registerBlockProcessor('bad lang', () => {}), /block language/)
  assert.throws(() => globalThis.__surface.api.editor.registerBlockProcessor('nofn', {}), /render must be a function/)
  await h.use(manifest('surface'), manifest('html-design', { source: 'bundled' }))
})

test('export uses renderStatic, sanitized, and falls back to a code block without it', async () => {
  // Static HTML, never the live placeholder, for files and the HTML view.
  const html = h.plugins.renderBlock('chart', 'ދިވެހި,10\nEnglish,4', { direction: 'rtl' })
  assert.equal(html, '<figure class="chart" data-dir="rtl"><figcaption>ދިވެހި,10</figcaption></figure>')
  assert.equal(h.plugins.renderBlock('live', 'x'), null, 'a block that is only live has no static form')
  // The deprecated renderer still works, as static HTML in both places.
  assert.equal(h.plugins.renderBlock('legacy', 'a'), '<b>legacy:a</b>')
  assert.equal(h.plugins.renderBlock('legacy', 'a', { live: true }), '<b>legacy:a</b>')
  assert.deepEqual(h.plugins.inspect('surface').blockRenderers.map(item => item.language), ['chart', 'live', 'legacy'])

  const prepared = await pipeline.prepareExport(documentRecord('d1', { title: 'Report', body, direction: 'auto' }), 'html')
  assert.match(prepared.html, /<div class="plugin-block" data-language="chart" dir="auto"><figure class="chart" data-dir="auto"><figcaption>ދިވެހި,10<\/figcaption><\/figure><\/div>/)
  assert.doesNotMatch(prepared.html, /plugin-block-live|<script|<iframe|steal\(/)
  // The live-only fence is exported as the code it is.
  assert.match(prepared.html, /<pre[^>]*><code class="language-live">x &lt; y\n<\/code><\/pre>/)
})

test('a suggester stays shut during IME composition and while the editor is locked', async () => {
  const log = globalThis.__surface
  const typed = 'Text with [[ދިވެ'
  const context = { documentId: 'd1', offset: 100 + typed.length, before: typed, blockStart: 100 }
  const found = h.plugins.matchSuggester(context)
  assert.equal(found.entry.key, 'surface:suggest:links')
  assert.deepEqual(found.match, { start: 110, end: 100 + typed.length, query: 'ދިވެ' })
  assert.deepEqual((await h.plugins.suggestions(found.entry, found.match.query, context)).map(item => item.label), ['ދިވެހި ލިޔުން'])

  assert.equal(h.plugins.matchSuggester(context, { isComposing: true }), null, 'never during composition')
  h.editor.locked = true
  assert.equal(h.plugins.editingPaused, true)
  assert.equal(h.plugins.matchSuggester(context), null, 'never while an AI run holds the document')
  const replaced = []
  assert.equal(h.plugins.selectSuggestion(found.entry, { label: 'x' }, context, found.match, text => replaced.push(text) > 0), false)
  h.editor.locked = false
  assert.equal(h.plugins.selectSuggestion(found.entry, { label: 'x' }, context, found.match, text => replaced.push(text) > 0, { isComposing: true }), false)
  assert.deepEqual(replaced, [], 'a pick changes nothing while composing or locked')

  // Without onSelect the item's text replaces the trigger and query.
  assert.equal(h.plugins.selectSuggestion(found.entry, { label: 'Report', insertText: '[[Report]]' }, context, found.match,
    text => replaced.push(text) > 0), true)
  assert.deepEqual(replaced, ['[[Report]]'])

  // A closed link, a query that starts with a space and plain prose open nothing.
  for (const before of ['see [[done]] and', 'a [[ spaced', 'no trigger here']) {
    assert.equal(h.plugins.matchSuggester({ documentId: 'd1', offset: before.length, before, blockStart: 0 }), null, before)
  }
  // The trigger is looked for on the caret's line only.
  assert.equal(h.plugins.matchSuggester({ documentId: 'd1', offset: 9, before: '[[up\nhere', blockStart: 0 }), null)

  // A RegExp trigger, with onSelect replacing through the guarded context.
  const emoji = h.plugins.matchSuggester({ documentId: 'd1', offset: 15, before: 'happy :smi', blockStart: 5 })
  assert.equal(emoji.entry.key, 'surface:suggest:emoji')
  assert.deepEqual(emoji.match, { start: 11, end: 15, query: 'smi' })
  const [item] = await h.plugins.suggestions(emoji.entry, emoji.match.query, {})
  h.plugins.selectSuggestion(emoji.entry, item, { documentId: 'd1', offset: 15, before: 'happy :smi', blockStart: 5 }, emoji.match,
    text => replaced.push(text) > 0)
  assert.deepEqual(log.selected, [['smile', 'smi']])
  assert.deepEqual(replaced, ['[[Report]]', '🙂'])

  assert.throws(() => log.api.editor.registerSuggester({ id: 'bad', trigger: 'two words', getSuggestions: () => [] }), /trigger/)
  assert.throws(() => log.api.editor.registerSuggester({ id: 'bad', trigger: '', getSuggestions: () => [] }), /trigger/)
})

test('keymaps run by priority and never during composition, while locked, or for Edzet\'s chords', () => {
  const log = globalThis.__surface
  const context = { documentId: 'd1', selection: null, block: null }
  log.keys.length = 0
  assert.equal(h.plugins.runKeymaps(key('F1'), context), true)
  assert.deepEqual(log.keys, ['high:F1@d1'], 'the higher priority takes the key first')
  log.keys.length = 0
  assert.equal(h.plugins.runKeymaps(key('F2'), context), true)
  assert.deepEqual(log.keys, ['high:F2@d1', 'low:F2'])
  log.keys.length = 0
  assert.equal(h.plugins.runKeymaps(key('a'), context), false)
  assert.deepEqual(log.keys, ['high:a@d1', 'low:a'])

  log.keys.length = 0
  assert.equal(h.plugins.runKeymaps(key('F1', { isComposing: true }), context), false)
  assert.equal(h.plugins.runKeymaps(key('F1'), context, { isComposing: true }), false)
  h.editor.locked = true
  assert.equal(h.plugins.runKeymaps(key('F1'), context), false)
  h.editor.locked = false
  for (const chord of ['\\', 's', 'S', 'k', 'p']) {
    assert.equal(h.plugins.runKeymaps(key(chord, { metaKey: true }), context), false, 'Mod+' + chord)
    assert.equal(h.plugins.runKeymaps(key(chord, { ctrlKey: true }), context), false, 'Ctrl+' + chord)
  }
  assert.deepEqual(log.keys, [], 'no keymap saw a composing, locked or reserved key')
  // Other chords are the plugins' to take.
  assert.equal(h.plugins.runKeymaps(key('b', { metaKey: true }), context), false)
  assert.deepEqual(log.keys, ['high:b@d1', 'low:b'])
})

test('the editor checks composition and the lock before it asks a suggester or a keymap', async () => {
  const { readFileSync } = await import('node:fs')
  const editorSource = readFileSync(new URL('../src/lib/editor/ThaanaEditor.svelte', import.meta.url), 'utf8')
  const keydown = editorSource.slice(editorSource.indexOf('function keydown(event: KeyboardEvent)'))
  const composing = keydown.indexOf('if (event.isComposing || composing) return')
  assert.ok(composing >= 0 && composing < keydown.indexOf('suggesterKey(event)'), 'composition is checked first')
  assert.ok(keydown.indexOf('suggesterKey(event)') < keydown.indexOf('plugins.runKeymaps('))
  assert.match(keydown, /plugins\.keymaps\.length && !disabled && plugins\.runKeymaps\(/)
  assert.match(editorSource, /if \(composing \|\| disabled \|\| slip \|\| !editing[^\n]*\) return closeSuggester\(\)/)
  assert.match(editorSource, /oncompositionstart=\{\(\) => \{[^}]*closeSuggester\(\)/)
  // The popovers follow their text's direction, and nothing draws a focus box in the page.
  const suggester = readFileSync(new URL('../src/lib/editor/PluginSuggester.svelte', import.meta.url), 'utf8')
  const hover = readFileSync(new URL('../src/lib/editor/PluginHoverCard.svelte', import.meta.url), 'utf8')
  assert.match(suggester, /class="label" dir="auto"/)
  assert.match(hover, /<p dir="auto">/)
  assert.match(hover, /class="card-html" dir="auto"/)
  assert.doesNotMatch(suggester + hover, /\boutline:(?! none)/)
})

test('hover cards are sanitized, and margin marks and folds are placed on their blocks', async () => {
  const card = await h.plugins.provideHover({ documentId: 'd1', offset: 3, word: 'ދިވެހި', coords: { x: 1, y: 2 } })
  assert.deepEqual(card, { pluginId: 'surface', title: 'ދިވެހި', text: '', html: '<p>about <b>ދިވެހި</b></p>' })
  assert.equal(await h.plugins.provideHover({ documentId: 'd1', offset: 3, word: 'none', coords: { x: 1, y: 2 } }), null)

  const blocks = [
    { index: 0, type: 'heading', start: 0, end: 8, text: '# Report' },
    { index: 1, type: 'paragraph', start: 10, end: 20, text: 'First text' },
    { index: 2, type: 'paragraph', start: 22, end: 30, text: 'More too' },
  ]
  const markers = h.plugins.gutterMarkers('d1', blocks)
  assert.deepEqual(markers.map(({ blockStart, text, title, pluginId }) => ({ blockStart, text, title, pluginId })),
    [{ blockStart: 0, text: 'H', title: 'Heading', pluginId: 'surface' }])
  assert.deepEqual(h.plugins.foldRanges('d1', blocks), [{ key: 'surface:fold:sections:0', pluginId: 'surface', headStart: 0, end: 30, label: 'Section' }])
  // A fold needs a block to hide: a heading on its own folds nothing.
  assert.deepEqual(h.plugins.foldRanges('d1', blocks.slice(0, 1)), [])
})

test('decorations follow an edit until their plugin recomputes them', () => {
  const api = globalThis.__surface.api
  const text = h.editor.draft.document.body
  const word = { start: text.indexOf('English'), end: text.indexOf('English') + 7 }
  api.editor.setDecorations('spell', [{ ...word, message: 'check', fixes: [{ label: 'Fix', text: 'Inglish' }] }])
  const edited = text.replace('# Report', '# ދިވެހި ރިޕޯޓް')
  const shift = edited.length - text.length
  h.plugins.remapDecorations('d1', { start: 2, oldEnd: 8, newEnd: 8 + shift })
  const [moved] = h.plugins.decorations[0].decorations
  assert.equal(edited.slice(moved.start, moved.end), 'English')
  assert.equal(moved.message, 'check')
  h.plugins.remapDecorations('other', { start: 0, oldEnd: 0, newEnd: 5 })
  assert.equal(h.plugins.decorations[0].decorations[0], moved, 'another document\'s edit moves nothing here')
  h.plugins.removeDecorations('d1', moved.start, moved.end)
  assert.deepEqual(h.plugins.decorations[0].decorations, [])
  api.editor.clearDecorations()
})

test('Slides exposes a bridge: plugins read slides and change them only while the deck is free', async () => {
  await h.use(manifest('surface'), manifest('html-design', { source: 'bundled' }), manifest('reader', { permissions: ['editor:read'] }))
  const api = globalThis.__surface.api
  assert.equal(await h.editor.open('deck'), true)
  // No deck is attached yet: reads are empty and writes refused.
  assert.equal(api.slides.getActiveSlide(), null)
  assert.deepEqual(api.slides.getSlides(), [])
  assert.equal(api.slides.insertSlide({ title: 'x' }), null)

  const saved = []
  let locked = false
  const editor = new DeckEditor(next => saved.push(next))
  editor.load('deck', h.editor.draft.document.body)
  const detach = bridge.attachSlides(editor.bridge(() => locked))
  assert.deepEqual(bridge.modes, ['presentations'])

  const first = api.slides.getActiveSlide()
  assert.equal(first.index, 0)
  assert.equal(first.title, 'ފުރަތަމަ ސްލައިޑް')
  assert.equal(first.layout, 'title')

  const added = api.slides.insertSlide({ title: 'ދެވަނަ', body: '- އެއް\n- ދޭއް', notes: 'say this' })
  assert.deepEqual([added.index, added.title, added.notes, added.layout], [1, 'ދެވަނަ', 'say this', 'title-content'])
  assert.equal(added.elements.find(el => el.placeholder === 'body').text, '- އެއް\n- ދޭއް')
  assert.equal(saved.length, 1, 'the change is saved through the deck\'s own autosave')
  assert.equal(editor.current, 1)
  assert.equal(api.slides.getSlides().length, 2)

  assert.equal(api.slides.updateSlide(added.id, { title: 'Renamed', hidden: true }), true)
  assert.deepEqual([api.slides.getSlides()[1].title, api.slides.getSlides()[1].hidden], ['Renamed', true])
  assert.equal(api.slides.updateSlide(0, { notes: 'opening' }), true)
  assert.equal(api.slides.getSlides()[0].notes, 'opening')
  assert.equal(api.slides.updateSlide(9, { title: 'x' }), false)
  assert.equal(api.slides.updateSlide('missing', { title: 'x' }), false)
  // A plugin change is an ordinary undo step.
  editor.undo()
  assert.equal(api.slides.getSlides()[0].notes, '')

  // An AI run on the deck, or a locked editor, keeps plugins out.
  const before = saved.length
  locked = true
  assert.equal(api.slides.insertSlide({ title: 'no' }), null)
  assert.equal(api.slides.updateSlide(0, { title: 'no' }), false)
  locked = false
  h.editor.locked = true
  assert.equal(api.slides.insertSlide({ title: 'no' }), null)
  assert.equal(api.slides.updateSlide(0, { title: 'no' }), false)
  h.editor.locked = false
  assert.equal(saved.length, before)

  // Reading needs editor:read, writing editor:write.
  assert.equal(globalThis.__reader.slides.getSlides().length, 2)
  assert.throws(() => globalThis.__reader.slides.insertSlide({ title: 'x' }), /"editor:write"/)

  // The bridge of another document is not the open one's.
  assert.equal(await h.editor.open('d1'), true)
  assert.equal(api.slides.getActiveSlide(), null)
  detach()
  assert.deepEqual(bridge.modes, [])
})

test('Sheets exposes a bridge: plugins read ranges and write cells only while the workbook is free', async () => {
  const api = globalThis.__surface.api
  assert.equal(await h.editor.open('book'), true)
  assert.equal(api.sheets.getWorkbookSummary(), null)
  assert.deepEqual(api.sheets.readRange('A1:B2'), [])
  assert.equal(api.sheets.setCellValues('A1', [['x']]), false)

  let changes = 0
  const ctl = new SheetController(() => { changes++ })
  const wb = workbook.normalizeWorkbook({ active: 0, sheets: [
    { name: 'ދިވެހި', rtl: true, cells: { A1: 'ނަން', B1: 'score', A2: 'ޢަލީ', B2: '30', B3: '=B2*2' }, freeze: { rows: 0, cols: 0 }, print: { fitWidth: true, repeatRows: 0 } },
    workbook.newSheet('Other'),
  ] })
  ctl.load(wb)
  const detach = bridge.attachSheets(ctl.bridge(() => 'book'))
  assert.deepEqual(bridge.modes, ['spreadsheets'])

  assert.deepEqual(api.sheets.getWorkbookSummary(), { active: 0, sheets: [
    { index: 0, name: 'ދިވެހި', rows: 3, cols: 2, rtl: true }, { index: 1, name: 'Other', rows: 0, cols: 0, rtl: false }] })
  assert.deepEqual(api.sheets.getActiveSheet(), { index: 0, name: 'ދިވެހި', rows: 3, cols: 2, rtl: true })
  assert.deepEqual(api.sheets.getSelectionRange(), { sheet: 0, range: 'A1', active: 'A1' })
  assert.deepEqual(api.sheets.readRange('A1:B3'), [['ނަން', 'score'], ['ޢަލީ', '30'], ['', '60']])
  assert.deepEqual(api.sheets.readRange('B3', { values: 'raw' }), [['=B2*2']])
  assert.deepEqual(api.sheets.readRange('A:B').length, 3, 'whole columns stop at the used rows')
  assert.deepEqual(api.sheets.readRange('nonsense'), [])
  assert.deepEqual(api.sheets.readRange('A1', { sheet: 'missing' }), [])

  assert.equal(api.sheets.setCellValues('A3', [['ސާރާ'], ['Total', '=SUM(B2:B3)'], [null, true, 5]]), true)
  assert.equal(changes, 1, 'one change, one undo step')
  assert.deepEqual(api.sheets.readRange('A3:C5'), [['ސާރާ', '60', ''], ['Total', '90', ''], ['', 'TRUE', '5']])
  assert.equal(api.sheets.setCellValues('A1', [['on other']], { sheet: 'other' }), true)
  assert.deepEqual(api.sheets.readRange('A1', { sheet: 1 }), [['on other']])
  ctl.undo()
  assert.deepEqual(api.sheets.readRange('A1', { sheet: 1 }), [['']])
  ctl.undo()
  assert.deepEqual(api.sheets.readRange('A3:B4'), [['', '60'], ['', '']])

  // Not while the workbook is locked, not past its edges, not without rows.
  const before = changes
  ctl.locked = true
  assert.equal(api.sheets.setCellValues('A1', [['no']]), false)
  ctl.locked = false
  h.editor.locked = true
  assert.equal(api.sheets.setCellValues('A1', [['no']]), false)
  h.editor.locked = false
  assert.equal(api.sheets.setCellValues('nonsense', [['no']]), false)
  assert.equal(api.sheets.setCellValues('A1', 'no'), false)
  assert.equal(api.sheets.setCellValues('A1', []), false)
  assert.equal(api.sheets.setCellValues('XFD1048576', [['a', 'b']]), false)
  assert.equal(changes, before)
  assert.deepEqual(api.sheets.readRange('A1'), [['ނަން']])

  assert.equal(globalThis.__reader.sheets.readRange('A1')[0][0], 'ނަން')
  assert.throws(() => globalThis.__reader.sheets.setCellValues('A1', [['x']]), /"editor:write"/)
  detach()
  assert.deepEqual(bridge.modes, [])
})

test('views, buttons and status items follow the mode of the open item', async () => {
  const api = globalThis.__surface.api
  const docsOnly = api.ui.registerStatusItem({ id: 'docs-only', text: 'Docs' })
  const everywhere = api.ui.registerStatusItem({ id: 'everywhere', text: 'All', modes: ['documents', 'presentations', 'spreadsheets'] })
  const sheetsView = api.ui.registerDocumentView({ id: 'pivot', label: 'Pivot', modes: ['spreadsheets'], render: () => {} })
  const docsView = api.ui.registerDocumentView({ id: 'reader', label: 'Reader', render: () => {} })
  const dispose = api.ui.registerMastheadButton({ id: 'slides-tool', label: 'Slides tool', modes: ['presentations'], onClick: () => {} })
  assert.throws(() => api.ui.registerStatusItem({ id: 'bad', text: 'x', modes: ['plugins'] }), /modes must list/)
  // A status item may stand in for Edzet's own counts, by slot and not by plugin id.
  const counts = api.ui.registerStatusItem({ id: 'counts', text: '3 words', replacesCoreSlot: 'document-stats' })
  assert.equal(h.plugins.statusItems.find(item => item.key.endsWith(':counts')).replacesCoreSlot, 'document-stats')
  assert.equal(h.plugins.statusItems.find(item => item.key.endsWith(':docs-only')).replacesCoreSlot, undefined)
  counts.update({ text: '4 words' })
  assert.equal(h.plugins.statusItems.find(item => item.key.endsWith(':counts')).replacesCoreSlot, 'document-stats')
  counts.dispose()
  assert.equal(h.plugins.statusItems.some(item => item.replacesCoreSlot), false)
  assert.throws(() => api.ui.registerStatusItem({ id: 'bad-slot', text: 'x', replacesCoreSlot: 'direction' }), /replacesCoreSlot/)
  assert.throws(() => api.ui.registerDocumentView({ id: 'bad', label: 'Bad', modes: [], render: () => {} }), /modes must list/)

  const find = (list, name) => list.find(entry => entry.key.endsWith(':' + name))
  const shown = mode => ({
    status: h.plugins.statusItems.filter(item => h.plugins.offeredIn(item, mode) && h.plugins.isVisible(item)).map(item => item.text).sort(),
    views: h.plugins.documentViews.filter(view => h.plugins.offeredIn(view, mode) && h.plugins.isVisible(view)).map(view => view.label).sort(),
    button: h.plugins.isVisible(find(h.plugins.mastheadButtons, 'slides-tool')),
  })
  assert.equal(await h.editor.open('d1'), true)
  assert.deepEqual(shown('documents'), { status: ['All', 'Docs'], views: ['Reader'], button: false })
  assert.equal(await h.editor.open('deck'), true)
  assert.deepEqual(shown('presentations'), { status: ['All'], views: [], button: true })
  assert.equal(await h.editor.open('book'), true)
  assert.deepEqual(shown('spreadsheets'), { status: ['All'], views: ['Pivot'], button: false })
  // A view that names no mode keeps the visibility it always had: `when` alone decides.
  assert.equal(h.plugins.isVisible(find(h.plugins.documentViews, 'reader')), true)

  docsOnly.dispose(); everywhere.dispose(); sheetsView.dispose(); docsView.dispose(); dispose()
  assert.equal(await h.editor.open('d1'), true)
})

test('injectCSS keeps working unscoped, scopes on request, and refuses Edzet\'s chrome', () => {
  const api = globalThis.__surface.api
  const styles = () => h.head.children.filter(node => node.tagName === 'style' && node.dataset.pluginId === 'surface')
  const count = styles().length

  const plain = api.ui.injectCSS('.note { color: red; }')
  assert.equal(styles().at(-1).textContent, '.note { color: red; }', 'plain injectCSS(css) is unchanged')

  const own = api.ui.injectCSS('.note { color: blue; }\nh2 { margin: 0; }', { scope: true })
  assert.equal(styles().at(-1).textContent, '@scope ([data-plugin-id="surface"]) {\n.note { color: blue; }\nh2 { margin: 0; }\n}')

  const picked = api.ui.injectCSS('p { margin: 0; }', { scope: '.plugin-view-host' })
  assert.equal(styles().at(-1).textContent, '@scope (.plugin-view-host) {\np { margin: 0; }\n}')
  const unscoped = api.ui.injectCSS('p { margin: 1px; }', { scope: false })
  assert.equal(styles().at(-1).textContent, 'p { margin: 1px; }')

  // A rule cannot close the scope early and reach the rest of the page.
  const escaped = api.ui.injectCSS('p { color: red; } } body { display: none; } @scope (x) {', { scope: true })
  assert.equal(styles().at(-1).textContent, '')
  // Unsafe CSS is cleaned inside a scope as it is outside one.
  const cleaned = api.ui.injectCSS('@import url(https://evil.example/x.css); p { color: red; }', { scope: true })
  assert.equal(styles().at(-1).textContent, '@scope ([data-plugin-id="surface"]) {\n p { color: red; }\n}')
  // Edzet's own chrome is out of reach, scoped or not.
  const chrome = api.ui.injectCSS('[data-edzet-core-chrome] { display: none !important; }')
  assert.equal(styles().at(-1).textContent, '')
  const hidden = api.ui.injectCSS('[data-edzet-core\\2d chrome] { display: none; }', { scope: true })
  assert.equal(styles().at(-1).textContent, '')

  for (const scope of ['a { } b', 'x; y', '@media', 'a)', '', 7, '</style>']) {
    assert.throws(() => api.ui.injectCSS('p { }', { scope }), /scope must be/, String(scope))
  }
  assert.equal(styles().length, count + 8)
  for (const dispose of [plain, own, picked, unscoped, escaped, cleaned, chrome, hidden]) dispose()
  assert.equal(styles().length, count)
})

test('disabling the plugin removes every registration and cleans up mounted blocks', async () => {
  const log = globalThis.__surface
  const node = container()
  h.plugins.mountBlockProcessor(node, { language: 'chart', source: 'still,here' })
  const cleaned = log.cleanups.length
  const context = log.contexts.at(-1)
  for (const name of ['blockRenderers', 'suggesters', 'hoverProviders', 'gutterProviders', 'foldProviders', 'inlineWidgets', 'keymaps']) {
    assert.ok(h.plugins[name].length > 0, name)
    assert.ok(h.plugins.inspect('surface')[name].length > 0, name + ' is listed for the plugin')
  }
  await h.use(manifest('html-design', { source: 'bundled' }))
  assert.deepEqual(log.cleanups.slice(cleaned), ['still,here'], 'a mounted block is cleaned up when its plugin stops')
  assert.equal(context.signal.aborted, true)
  assert.equal(node.dataset.pluginId, undefined)
  for (const name of ['blockRenderers', 'suggesters', 'hoverProviders', 'gutterProviders', 'foldProviders', 'inlineWidgets', 'keymaps']) {
    assert.deepEqual(h.plugins[name], [], name)
  }
  assert.equal(h.plugins.renderBlock('chart', 'a'), null)
  assert.equal(h.plugins.matchSuggester({ documentId: 'd1', offset: 2, before: '[[', blockStart: 0 }), null)
  assert.equal(h.plugins.runKeymaps(key('F1'), { documentId: 'd1', selection: null, block: null }), false)
  assert.throws(() => log.api.editor.registerKeymap({ id: 'late', handleKeydown: () => false }), /not active/)
})
