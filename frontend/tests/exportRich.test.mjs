// The export pipeline renders rich (dialect-2 or laid-out) documents with the
// TypeScript docmodel when a plugin changes the Markdown, keeping the hook
// names and payloads. Classic documents keep the classic renderer. Headless.
import assert from 'node:assert/strict'
import { after, before, beforeEach, test } from 'node:test'
import { documentRecord, manifest, startHarness } from './pluginHarness.mjs'

let h, pipeline
let sent = []
const seen = []

before(async () => {
  h = await startHarness('export-rich')
  pipeline = await h.load('/src/lib/export/pipeline.ts')
  Object.assign(h.backend.handlers, {
    'exportservice.ExportDocumentRendered': (...args) => { sent.push(args); return { cancelled: false, path: '/out/x', filename: 'x' } },
    'exportservice.ExportDocument': (...args) => { sent.push(args); return { cancelled: false, path: '/out/x', filename: 'x' } },
  })
  h.backend.documents.set('rich', documentRecord('rich', { title: 'Rich', direction: 'rtl',
    body: '# Heading {#top}\n\nTOKEN paragraph.\n\n::: callout {type=note}\nInside.\n:::\n',
    layout: { dialect: 2, page: { size: 'A5' } } }))
  h.backend.documents.set('classic', documentRecord('classic', { title: 'Classic', body: 'TOKEN classic.', direction: 'auto' }))
  h.sources['html-design'] = { 'index.js': 'export function activate() {}' }
  h.sources.marker = { 'index.js': `
    export function activate(api) {
      api.hooks.addFilter('markdown:beforeRender', (source, context) => { globalThis.__seen.push(['before', context.purpose, context.format]); return source.replace('TOKEN', 'swapped') })
      api.hooks.addFilter('markdown:afterRender', (html, context) => { globalThis.__seen.push(['after', typeof context.source]); return html })
    }` }
  globalThis.__seen = seen
})
after(() => h?.server.close())
beforeEach(() => { sent = []; seen.length = 0 })

test('richDocument follows Go: dialect 2 or any layout', () => {
  assert.equal(pipeline.richDocument(null), false)
  assert.equal(pipeline.richDocument({}), false)
  assert.equal(pipeline.richDocument({ dialect: 2 }), true)
  assert.equal(pipeline.richDocument({ page: { size: 'A4' } }), true)
})

test('a rich document renders through the docmodel with the same hooks', async () => {
  await h.use(manifest('html-design'), manifest('marker'))
  await pipeline.exportDocumentUnified({ id: 'rich' }, 'html')
  const html = sent[0][2]
  assert.match(html, /class="ez-doc"/)
  assert.match(html, /swapped paragraph\./)
  assert.match(html, /ez-callout/)
  assert.match(html, /id="ez-top"/)
  assert.deepEqual(seen, [['before', 'export', 'html'], ['after', 'string']])

  sent = []
  await pipeline.exportDocumentUnified({ id: 'classic' }, 'html')
  assert.doesNotMatch(sent[0][2], /ez-doc/)
  assert.match(sent[0][2], /swapped classic\./)
})

test('renderRich renders bands only when asked', () => {
  const layout = { dialect: 2, headers: { default: { center: 'Top band' } } }
  assert.match(pipeline.renderRich('Body', layout, { direction: 'ltr', bands: true }), /Top band/)
  assert.doesNotMatch(pipeline.renderRich('Body', layout, { direction: 'ltr' }), /Top band/)
})
