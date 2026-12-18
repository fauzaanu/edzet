// Headless checks for the one export pipeline: the Files sidebar and the top
// bar's Export menu export alike, export:before is a filter that can change
// or cancel, and html:head adds only inert meta and link tags. The real
// pipeline, runtime and hooks load through Vite's SSR loader; the desktop
// backend is a stand-in. No window opens. Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, beforeEach, test } from 'node:test'
import { documentRecord, manifest, startHarness } from './pluginHarness.mjs'
import { sanitizeHeadHTML } from '../src/lib/plugins/sanitize.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
let h, pipeline
/** What reached Go's ExportService, in order. */
let sent = []
let after_ = []

const body = '# Report\n\nTOKEN and text.\n\n```chart\na < b & "c"\n```\n\n```js\nconst x = 1\n```\n'

before(async () => {
  h = await startHarness('export-pipeline')
  pipeline = await h.load('/src/lib/export/pipeline.ts')
  const saved = name => (...args) => {
    sent.push([name, ...args])
    return { cancelled: false, path: '/out/Report.' + args[0].format, filename: 'Report.' + args[0].format }
  }
  Object.assign(h.backend.handlers, {
    'exportservice.ExportDocument': saved('ExportDocument'),
    'exportservice.ExportDocumentStyled': saved('ExportDocumentStyled'),
    'exportservice.ExportDocumentRendered': saved('ExportDocumentRendered'),
    'exportservice.ExportDocumentMarkdown': saved('ExportDocumentMarkdown'),
    'exportservice.SaveCustomExport': (filename, data) => {
      sent.push(['SaveCustomExport', filename, Buffer.from(data, 'base64').toString('utf8')])
      return { cancelled: false, path: '/out/' + filename, filename }
    },
  })
  h.hooks.addAction('export:after', info => after_.push(info))
  h.backend.documents.set('d1', documentRecord('d1', { title: 'Report', body, htmlCss: 'h1 { color: red; }', direction: 'auto' }))
  // HTML Design must be on for publication CSS to reach an export.
  h.sources['html-design'] = { 'index.js': 'export function activate() {}' }
  h.sources.shaper = { 'index.js': `
    export function activate(api) {
      globalThis.__shaper = { cancel: false, formats: [] }
      api.hooks.addFilter('export:before', info => {
        globalThis.__shaper.formats.push(info.format)
        if (globalThis.__shaper.cancel) return false
        return { ...info, title: info.title + ' (final)', content: info.content + '\\nAdded by export:before.',
          htmlCss: info.htmlCss + ' .before { }', headTags: info.headTags + '<meta name="generator" content="shaper">' }
      })
      api.hooks.addFilter('markdown:beforeRender', source => source.replace('TOKEN', 'replaced'))
      api.hooks.addFilter('markdown:afterRender', html => html + '<footer class="after">after</footer><script>steal()</scr' + 'ipt>')
      api.hooks.addFilter('html:css', css => css + ' .from-plugin { }')
      api.hooks.addFilter('html:head', (head, context) => head +
        '<meta name="description" content="' + context.title + '">' +
        '<link rel="canonical" href="https://edzet.com/report">' +
        '<script>steal()</scr' + 'ipt><script src="https://evil.example/x.js"></scr' + 'ipt>' +
        '<img src=x onerror="steal()">' +
        '<meta http-equiv="refresh" content="0; url=https://evil.example">' +
        '<link rel="stylesheet" href="https://evil.example/x.css" onload="steal()">' +
        '<link rel="canonical" href="javascript:steal()">' +
        '<style>body { display: none }</style>')
      api.editor.registerBlockRenderer({ id: 'chart', language: 'chart',
        render: source => '<figure class="chart" onclick="steal()">' + source.replace(/[<&"]/g, '?') + '</figure>' })
      api.ui.registerExportFormat({ id: 'txt', label: 'Plain text', ext: 'txt', run: doc => doc.title + '|' + doc.body })
    }` }
})
after(() => h?.server.close())
beforeEach(() => { sent = []; after_ = [] })

const plain = () => h.use(manifest('html-design'))
const shaped = () => h.use(manifest('html-design'), manifest('shaper'))

test('the Files sidebar and the top bar export through the same pipeline', async () => {
  const masthead = read('../src/lib/components/Masthead.svelte')
  const tree = read('../src/lib/components/DocumentTree.svelte')
  for (const [name, source] of [['Masthead', masthead], ['DocumentTree', tree]]) {
    assert.match(source, /import \{ exportDocumentUnified \} from '\.\.\/export\/pipeline'/, name)
    assert.match(source, /await exportDocumentUnified\(/, name)
    // Neither calls Go's export or fires the export hooks on its own any more.
    assert.doesNotMatch(source, /exportDocument\(|exportStyled|exportRendered|exportMarkdown|export:before|markdown:(before|after)Render/, name)
  }
  assert.doesNotMatch(tree, /export:after/)
  assert.match(tree, /const outcome = await exportDocumentUnified\(document, format\)/)
  assert.match(masthead, /const outcome = await exportDocumentUnified\(\{ id \}, format\)/)

  await shaped()
  for (const format of ['html', 'pdf', 'html_pdf', 'markdown', 'docx']) {
    // The top bar exports the open document; the sidebar exports a row that may not be open.
    assert.equal(await h.editor.open('d1'), true)
    sent = []; after_ = []
    const fromBar = await pipeline.exportDocumentUnified({ id: 'd1' }, format)
    const barCalls = structuredClone(sent), barAfter = structuredClone(after_)
    assert.equal(await h.editor.open(null), true)
    sent = []; after_ = []
    const fromSidebar = await pipeline.exportDocumentUnified(documentRecord('d1', { title: 'stale row', body: 'stale' }), format)
    assert.deepEqual(fromSidebar, fromBar, format)
    assert.deepEqual(sent, barCalls, format + ': Go receives the same call from both menus')
    assert.deepEqual(after_, barAfter, format)
    assert.equal(sent.length, 1, format)
    assert.deepEqual(after_, [{ documentId: 'd1', format, path: '/out/Report.' + format, filename: 'Report.' + format }])
    assert.deepEqual(fromBar, { status: 'saved', path: '/out/Report.' + format, filename: 'Report.' + format })
  }
})

test('HTML and PDF exports carry every plugin step, sanitized', async () => {
  await shaped()
  await pipeline.exportDocumentUnified({ id: 'd1' }, 'html')
  const [name, request, css, html, head, title] = sent[0]
  assert.equal(name, 'ExportDocumentRendered')
  assert.deepEqual(request, { documentId: 'd1', format: 'html', destination: '' })
  // export:before changed the title, the content and the CSS; html:css extended the CSS.
  assert.equal(title, 'Report (final)')
  assert.equal(css, 'h1 { color: red; } .before { } .from-plugin { }')
  assert.match(html, /Added by export:before\./)
  // markdown:beforeRender, then the block renderer with the fence's own text, then markdown:afterRender.
  assert.match(html, /replaced and text\./)
  assert.doesNotMatch(html, /TOKEN/)
  assert.match(html, /<div class="plugin-block" data-language="chart" dir="auto"><figure class="chart">a \? b \? \?c\?<\/figure><\/div>/)
  assert.match(html, /<pre[^>]*><code class="language-js">const x = 1\n<\/code><\/pre>/, 'a fence no plugin renders stays a code block')
  assert.match(html, /<footer class="after">after<\/footer>/)
  assert.doesNotMatch(html, /<script|steal\(|onclick/)
  // html:head: the safe tags from export:before and from the filter survive, nothing else does.
  assert.equal(head, ['<meta name="generator" content="shaper">', '<meta name="description" content="Report (final)">',
    '<link rel="canonical" href="https://edzet.com/report">'].join('\n'))

  // A plain PDF takes no publication CSS, and keeps the rendering and the head.
  sent = []
  await pipeline.exportDocumentUnified({ id: 'd1' }, 'pdf')
  assert.deepEqual([sent[0][0], sent[0][2], sent[0][4], sent[0][5]], ['ExportDocumentRendered', null, head, 'Report (final)'])
  assert.equal(sent[0][3], html)
})

test('Markdown and DOCX get the filtered Markdown and none of the HTML-only steps', async () => {
  await shaped()
  for (const format of ['markdown', 'docx']) {
    sent = []
    await pipeline.exportDocumentUnified({ id: 'd1' }, format)
    const [name, request, markdown, title] = sent[0]
    assert.equal(name, 'ExportDocumentMarkdown')
    assert.equal(request.format, format)
    assert.equal(title, 'Report (final)')
    assert.equal(markdown, body.replace('TOKEN', 'replaced') + '\nAdded by export:before.')
    assert.doesNotMatch(markdown, /after<\/footer>|plugin-block|canonical/)
    assert.equal(sent[0].length, 4, 'no CSS, rendered HTML or head tags are sent')
  }
})

test('export:before can cancel, and a document no plugin touches goes to Go untouched', async () => {
  await shaped()
  globalThis.__shaper.cancel = true
  assert.deepEqual(await pipeline.exportDocumentUnified({ id: 'd1' }, 'html'), { status: 'cancelled' })
  assert.deepEqual(await pipeline.exportDocumentUnified({ id: 'd1' }, 'docx'), { status: 'cancelled' })
  assert.deepEqual(sent, [], 'a cancelled export reaches no backend method')
  assert.deepEqual(after_, [], 'and export:after does not fire')
  assert.equal(await pipeline.prepareExport(documentRecord('d1'), 'html'), null)
  globalThis.__shaper.cancel = false

  await plain()
  await pipeline.exportDocumentUnified({ id: 'd1' }, 'html')
  await pipeline.exportDocumentUnified({ id: 'd1' }, 'markdown')
  await pipeline.exportDocumentUnified({ id: 'd1' }, 'pptx')
  assert.deepEqual(sent, [
    // No plugin rendering: Go renders the saved body itself, with the saved design and no head tags.
    ['ExportDocumentRendered', { documentId: 'd1', format: 'html', destination: '' }, null, '', '', null],
    ['ExportDocument', { documentId: 'd1', format: 'markdown', destination: '' }],
    ['ExportDocument', { documentId: 'd1', format: 'pptx', destination: '' }],
  ])
  assert.equal(after_.length, 3)

  // The user closing the save dialog is not a failure and announces nothing.
  after_ = []
  const handler = h.backend.handlers['exportservice.ExportDocument']
  h.backend.handlers['exportservice.ExportDocument'] = () => ({ cancelled: true, path: '', filename: '' })
  assert.deepEqual(await pipeline.exportDocumentUnified({ id: 'd1' }, 'docx'), { status: 'dismissed' })
  assert.deepEqual(after_, [])
  h.backend.handlers['exportservice.ExportDocument'] = handler

  // With HTML Design off, an export carries no publication CSS at all.
  await h.use()
  sent = []
  await pipeline.exportDocumentUnified({ id: 'd1' }, 'html')
  assert.equal(sent[0][2], '')
})

test('document menus share both PDF renderers and respect HTML Design availability', async () => {
  const { documentFormats } = await h.load('/src/lib/export/formats.ts')
  await shaped()
  assert.deepEqual(documentFormats().map(item => item.id), ['markdown', 'docx', 'html', 'html_pdf', 'pdf'])
  await h.use(manifest('shaper'))
  assert.deepEqual(documentFormats().map(item => item.id), ['markdown', 'docx', 'html', 'pdf'])
  for (const path of ['components/DocumentTree', 'popovers/ExportOptions']) {
    const menu = read('../src/lib/' + path + '.svelte')
    assert.match(menu, /documentFormats\(\)/)
    assert.match(menu, /plugins\.exportFormats/)
  }
})

test('plugin export uses the selected file even when another document is open', async () => {
  await shaped()
  assert.equal(await h.editor.open('d1'), true)
  h.backend.documents.set('d2', documentRecord('d2', { title: 'Other', body: 'Selected' }))
  const format = h.plugins.exportFormats.find(entry => entry.key === 'shaper:export:txt')
  const outcome = await pipeline.exportDocumentUnified({ id: 'd2' }, format)
  assert.equal(outcome.status, 'saved')
  assert.deepEqual(sent, [['SaveCustomExport', 'Other (final).txt', 'Other (final)|Selected\nAdded by export:before.']])
  assert.deepEqual(after_.map(info => [info.documentId, info.format]), [['d2', format.key]])
  assert.equal(h.editor.draft.document.id, 'd1')
  assert.equal(await h.editor.open(null), true)
})

test('a plugin export format runs export:before as a filter (F10)', async () => {
  const runtime = read('../src/lib/plugins/runtime.svelte.ts')
  assert.doesNotMatch(runtime, /doAction\('export:before'/)
  assert.match(runtime, /const prepared = await applyExportBefore\(hooks, initial\)\s*if \(!prepared\) return null/)

  await shaped()
  assert.equal(await h.editor.open('d1'), true)
  const format = h.plugins.exportFormats.find(entry => entry.key === 'shaper:export:txt')
  globalThis.__shaper.formats = []
  assert.deepEqual(await h.plugins.runExportFormat(format), { path: '/out/Report (final).txt', filename: 'Report (final).txt' })
  // The format received the title and content the filter returned.
  assert.deepEqual(sent, [['SaveCustomExport', 'Report (final).txt', 'Report (final)|' + body + '\nAdded by export:before.']])
  assert.deepEqual(globalThis.__shaper.formats, ['shaper:export:txt'])

  sent = []
  globalThis.__shaper.cancel = true
  assert.equal(await h.plugins.runExportFormat(format), null)
  assert.deepEqual(sent, [], 'a cancelled plugin export saves nothing')
  globalThis.__shaper.cancel = false
  assert.equal(await h.editor.open(null), true)
})

test('sanitizeHeadHTML keeps inert meta and link tags and nothing else', () => {
  const kept = sanitizeHeadHTML(`
    <meta name="description" content="A &quot;quoted&quot; summary">
    <meta property="og:title" content="ހެލޯ" onload="steal()">
    <meta charset="utf-8">
    <link rel="canonical" href="https://edzet.com/post" onerror="steal()">
    <link rel="alternate" hreflang="dv" href="https://edzet.com/dv">
    <LINK REL="Icon" HREF="https://edzet.com/icon.png" sizes="32x32">
    <meta name=author content=Aisha />`)
  assert.equal(kept, [
    '<meta name="description" content="A &quot;quoted&quot; summary">',
    '<meta property="og:title" content="ހެލޯ">',
    '<meta charset="utf-8">',
    '<link rel="canonical" href="https://edzet.com/post">',
    '<link rel="alternate" hreflang="dv" href="https://edzet.com/dv">',
    '<link rel="Icon" href="https://edzet.com/icon.png" sizes="32x32">',
    '<meta name="author" content="Aisha">',
  ].join('\n'))

  const dropped = [
    '<script>steal()</script>', '<script src="https://evil.example/x.js"></script>', '<style>body { display: none }</style>',
    '<iframe src="https://evil.example"></iframe>', '<base href="https://evil.example/">', '<title>Other</title>',
    '<meta http-equiv="refresh" content="0; url=https://evil.example">',
    '<meta http-equiv="Content-Security-Policy" content="default-src *">',
    '<meta name="viewport" content="width=1">', '<meta name="referrer" content="unsafe-url">', '<meta charset="utf-7">',
    '<meta name="empty">', '<meta content="no name">',
    '<link rel="stylesheet" href="https://evil.example/x.css">', '<link rel="canonical stylesheet" href="https://evil.example/y.css">',
    '<link rel="preload" as="script" href="https://evil.example/z.js">', '<link rel="modulepreload" href="https://evil.example/m.js">',
    '<link rel="canonical" href="javascript:steal()">', '<link rel="canonical" href="java&#10;script:steal()">',
    '<link rel="canonical" href="&#106;avascript:steal()">', '<link rel="icon" href="data:image/svg+xml,<svg onload=steal()>">',
    '<link rel="canonical" href="/relative">', '<link href="https://edzet.com/no-rel">',
    '<div><meta name="nested" content="inside a div"></div>', '<noscript><meta name="nested" content="x"></noscript>',
    '<img src=x onerror="steal()">', '<svg onload="steal()"><meta name="nested" content="x"></svg>', 'plain text',
    '<!-- <meta name="commented" content="x"> -->', '<meta name="oversized" content="' + 'b'.repeat(3000) + '">',
  ]
  for (const markup of dropped) assert.equal(sanitizeHeadHTML(markup), '', markup)
  const mixed = sanitizeHeadHTML(dropped.join('\n') + '\n<meta name="keywords" content="a, b">')
  assert.doesNotMatch(mixed, /script|steal|evil\.example|http-equiv|stylesheet|onerror|onload|<style|<base|<img|<div|nested|commented/i)

  // A value can never close its attribute or its tag.
  assert.equal(sanitizeHeadHTML(`<meta name="x" content='"><script>steal()</script>'>`),
    '<meta name="x" content="&quot;&gt;&lt;script&gt;steal()&lt;/script&gt;">')
  for (const empty of [undefined, null, 42, '', '   ', '<meta name="a" content="b">'.repeat(2000)]) assert.equal(sanitizeHeadHTML(empty), '')
  assert.equal(sanitizeHeadHTML('<meta name="a" content="b">'.repeat(100)).split('\n').length, 64, 'at most 64 tags')
})

test('Go sanitizes head tags again and the hook is one Edzet fires', () => {
  const html = read('../../internal/export/html.go')
  assert.match(html, /sanitizedHead\s*=\s*SanitizeHeadHTML\(headHTML\)/)
  assert.match(html, /HeadTags:\s+template\.HTML\(sanitizedHead\)/)
  const policy = html.indexOf('Content-Security-Policy'), slot = html.indexOf('{{if .HeadTags}}')
  assert.ok(policy > 0 && slot > policy && slot < html.indexOf('</head>'), 'plugin head tags come after the page policy, inside the head')
  assert.match(read('../../internal/desktop/exports.go'), /HeadHTML: headHTML/)
  assert.match(read('../src/lib/plugins/hooks.ts'), /'html:css', 'html:head', 'export:before'/)
})
