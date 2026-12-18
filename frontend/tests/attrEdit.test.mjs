// Attribute lines, spans, slip scopes, the dialect upgrade, table sources and
// the rich canvas. Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

Object.defineProperty(globalThis, 'localStorage', {
  configurable: true, value: { getItem: () => null, setItem: () => undefined, removeItem: () => undefined },
})

let server, edit, table, md, preview
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('..', import.meta.url)), configFile: false, appType: 'custom',
    logLevel: 'silent', plugins: [svelte()], server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-attr', import.meta.url)), optimizeDeps: { noDiscovery: true } })
  edit = await server.ssrLoadModule('/src/lib/editor/attrEdit.ts')
  table = await server.ssrLoadModule('/src/lib/editor/tableModel.ts')
  md = await server.ssrLoadModule('/src/lib/markdown.ts')
  preview = await server.ssrLoadModule('/src/lib/editor/previewPage.ts')
  const math = await server.ssrLoadModule('/src/lib/docmodel/math.ts')
  await math.ensureMathEngine()
})
after(async () => { await server?.close() })

test('a block gains, changes and loses its attribute line', () => {
  const body = 'ފުރަތަމަ\n\nދެވަނަ ޕެރެގްރާފް'
  const at = body.indexOf('ދެވަނަ')
  const added = edit.setBlockAttrs(body, at, { align: 'center', dir: 'rtl' }).body
  assert.equal(added, 'ފުރަތަމަ\n\n{align=center dir=rtl}\nދެވަނަ ޕެރެގްރާފް')
  const changed = edit.setBlockAttrs(added, added.indexOf('ދެވަނަ'), { align: 'end' }).body
  assert.match(changed, /\{align=end dir=rtl\}/)
  assert.equal(edit.setBlockAttrs(changed, changed.indexOf('ދެވަނަ'), { align: null, dir: null }).body, body)
})

test('unknown keys and the writing of untouched items are kept', () => {
  const body = '{.Lead  custom="a b" size=14pt}\nText'
  assert.equal(edit.setBlockAttrs(body, body.length, { size: '16pt' }).body, '{.Lead custom="a b" size=16pt}\nText')
  assert.deepEqual(edit.blockAttrs(body, body.length), { style: 'Lead', custom: 'a b', size: '14pt' })
})

test('a heading keeps its trailing list, and a block inside a container is found', () => {
  const heading = '## Findings {#sec align=center}'
  assert.equal(edit.setBlockAttrs(heading, 4, { align: null }).body, '## Findings {#sec}')
  const boxed = ':::callout{type=info}\nInside\n:::'
  assert.equal(edit.setBlockAttrs(boxed, boxed.indexOf('Inside'), { bold: true }).body, ':::callout{type=info}\n{bold=true}\nInside\n:::')
})

test('a selection becomes a span, is patched in place and unwrapped', () => {
  const body = 'އަގު ބޮޑު ވެއްޖެ'
  const start = body.indexOf('ބޮޑު')
  const first = edit.setSpanAttrs(body, start, start + 'ބޮޑު'.length, { color: '#a00000' })
  assert.equal(first.body, 'އަގު [ބޮޑު]{color="#a00000"} ވެއްޖެ')
  assert.equal(first.body.slice(first.start, first.end), 'ބޮޑު')
  const second = edit.setSpanAttrs(first.body, first.start, first.end, { bold: true })
  assert.equal(second.body, 'އަގު [ބޮޑު]{color="#a00000" bold=true} ވެއްޖެ')
  assert.equal(edit.setSpanAttrs(second.body, second.start, second.end, { color: null, bold: null }).body, body)
})

test('paragraph keys go to the block even with text selected', () => {
  const out = edit.setSpanAttrs('Some words here', 5, 10, { align: 'justify', italic: true })
  assert.equal(out.body, '{align=justify}\nSome [words]{italic=true} here')
  assert.equal(out.body.slice(out.start, out.end), 'words')
})

test('a slip scope never splits a span or takes the attribute line', () => {
  const text = 'a [bold words]{bold=true} z'
  const inside = edit.trimScope(text, text.indexOf('words'), text.length)
  assert.equal(inside.text, '[bold words]{bold=true} z')
  assert.equal(edit.trimScope(text, 3, 7).text, 'bold')
  assert.equal(edit.trimScope('{align=center}\nHello ', 0, 21).text, 'Hello')
})

test('the dialect upgrade carries offsets over', () => {
  const body = '    code\n\ncost {page} here'
  const at = body.indexOf('here')
  const next = edit.upgradeWithOffsets(body, [at])
  assert.match(next.body, /```\ncode\n```/)
  assert.equal(next.body.slice(next.offsets[0]), 'here')
})

test('table sources merge, split, grow and keep Thaana cells', () => {
  let model = table.parseTable('| ނަން | އަގު |\n| --- | ---: |\n| a | b |')
  model = table.merge(model, 1, 1, '<')
  assert.equal(table.serializeTable(model), ':::table\n| ނަން | އަގު |\n| --- | ---: |\n| a | < |\n:::')
  model = table.setWidth(table.addRow(table.split(model, 1, 1)), 0, 70)
  assert.match(table.serializeTable(model), /^:::table\{widths="70%,50%"\}/)
  assert.equal(model.rows.length, 3)
  assert.equal(table.parseTable(':::table\n:::row\n:::\n:::'), null)
})

const report = [
  '{align=center}', 'Title ދިވެހި', '', ':::callout{type=info title="Key"}', 'Inside **callout**', '', 'Second', ':::', '',
  ':::pagebreak', '', '# Heading', '', 'Note.[^a]', '', '$$', 'x^2', '$$', '', '[^a]: The note.',
].join('\n')

test('rich blocks are leaf units whose raw text includes the attribute line', () => {
  const context = md.richContext({ dialect: 2 }, 'auto')
  const parsed = md.richDocumentBlocks(report, context)
  const raws = parsed.units.map(unit => unit.raw)
  assert.equal(raws[0], '{align=center}\nTitle ދިވެހި')
  assert.ok(raws.includes('Inside **callout**') && raws.includes('Second') && raws.includes('[^a]: The note.'))
  for (const unit of parsed.units) assert.equal(report.slice(unit.start, unit.end), unit.raw)
  assert.equal(parsed.tree[1].type, 'wrapper')
  assert.deepEqual(md.blockOutline(parsed.units).map(item => item.label), ['Heading'])
  assert.deepEqual(md.markdownBlocks(report, undefined, context).map(unit => unit.raw), raws)
  assert.equal(md.richContext(null, 'auto'), null)
})

test('the editor renders a rich document with its wrappers, page sheet and math', async () => {
  const { render } = await server.ssrLoadModule('svelte/server')
  const { default: Content } = await server.ssrLoadModule('/src/lib/MarkdownContent.svelte')
  globalThis.window ??= { innerWidth: 1200, innerHeight: 800 }
  const { body } = render(Content, { props: { text: report, layout: { dialect: 2 } } })
  assert.match(body, /ez-callout/)
  assert.match(body, /<math/)
})

test('the page preview carries the paginator contract', () => {
  const context = md.richContext({ dialect: 2, headers: { default: { center: '{page}' }, first: 'none' } }, 'rtl')
  const parsed = md.richDocumentBlocks(report, context)
  const html = preview.previewDocument(parsed, { title: 'T', date: '2026-01-15' })
  assert.match(html, /<template id="ez-pages" data-config="[^"]+" data-auto="true">/)
  assert.match(html, /data-ez-band="header:default"/)
  assert.match(html, /data-ez-band="header:first" data-ez-none="true"/)
  assert.doesNotMatch(html, /edzetPreview|parent\.postMessage/)
})

test('rendered edits keep Dhivehi heading attributes, marks and link targets out of the editable text', async () => {
  const { visibleOffsets, visibleEdit } = await server.ssrLoadModule('/src/lib/editor/renderedCanvas.ts')
  const { diffEdit } = await server.ssrLoadModule('/src/lib/editor/decorations.ts')
  function change(source, shown, next, caret = 0) {
    const edit = visibleEdit(source, visibleOffsets(source, shown), diffEdit(shown, next), next, caret)
    return source.slice(0, edit.start) + edit.text + source.slice(edit.end)
  }
  assert.equal(change('**Attendance**', 'Attendance', 'Attendees'), '**Attendees**')
  assert.equal(change('**Attendance**', 'Attendance', 'Attendance '), '**Attendance** ')
  assert.equal(change('**Attendance**', 'Attendance', ''), '')
  const attrs = ' {align=center dvSize=30pt color=#087971}'
  assert.equal(change('# ދިވެހި' + attrs, 'ދިވެހި', 'ދިވެހި ބަސް'), '# ދިވެހި ބަސް' + attrs)
  assert.equal(change('[red]{color=#087971}color', 'redcolor', 'redcolour'), '[red]{color=#087971}colour')
  assert.equal(change('[Link](https://example.org)', 'Link', 'Links'), '[Links](https://example.org)')
})

test('classic headings and the active rich placeholder keep the document profile', async () => {
  const type = await server.ssrLoadModule('/src/lib/editor/documentType.ts')
  const { withAutomaticProfile } = await server.ssrLoadModule('/src/lib/docmodel/layout.ts')
  const { profileFor } = await server.ssrLoadModule('/src/lib/docmodel/parse.ts')
  const heading = '# ދިވެހި'
  const context = md.richContext({ dialect: 1 }, 'auto')
  context.layout = withAutomaticProfile(context.layout, profileFor('auto', heading))
  const classic = md.richParse('', context)
  const css = type.editorTypeCSS(classic.resolved, 'hint-1', true)
  assert.match(css, /Source Serif 4.*Faruma/)
  assert.match(css, /h1\{[^}]*MV Waheed/)
  assert.match(css, /Noto Sans Thaana/)
  const placeholder = type.typePlaceholder(heading, '\uE000')
  const parsed = md.richParse(placeholder, context)
  const props = parsed.resolved.blocks[parsed.units[0].block.ref]
  assert.equal(props.dvFont, 'MV Waheed')
  assert.equal(parsed.resolved.normal.dvFont, 'Faruma')
  assert.equal(type.typingStyle(props, true, false), type.typingStyle(type.classicType(classic.resolved, 'h1'), true, false))
})

test('custom document type yields to direct heading formatting while editing and in page preview', async () => {
  const type = await server.ssrLoadModule('/src/lib/editor/documentType.ts')
  const context = md.richContext({
    dialect: 2,
    profile: { id: 'custom', name: 'Custom', defaults: { enFont: 'Georgia' }, styles: { Heading1: { size: '30pt' } } },
    styles: { Heading1: { size: '27pt' } },
  }, 'auto')
  const source = '# Title {enFont="Courier New" size=22pt}'
  const parsed = md.richParse(type.typePlaceholder(source, '\uE000'), context)
  const props = parsed.resolved.blocks[parsed.units[0].block.ref]
  const typing = type.typingStyle(props, false, false)
  assert.match(typing, /Courier New/)
  assert.match(typing, /font-size:22pt/)
  const page = preview.previewDocument(md.richParse(source, context), { title: '', date: '2026-01-15' })
  assert.match(page, /\.ez-style-Heading1\{[^}]*font-size:27pt/)
  assert.match(page, /<h1[^>]*Courier New[^>]*font-size:22pt/)
  assert.match(page, /font-family:"Georgia"/)
})
