// Headless checks that the keystroke and render fast paths change nothing a
// writer can see: the dirty check matches the comparison it replaced, and a
// cached Markdown render is identical to a fresh one.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: { getItem: () => null, setItem: () => undefined, removeItem: () => undefined },
})
const stubRuntimePlugin = {
  name: 'stub-edzet-runtime',
  enforce: 'pre',
  resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
  load(id) {
    if (id === '\0edzet-runtime') return `
      export class RuntimeError extends Error {}
      export const Call = { ByName: async () => [], RuntimeError }
      export class CancellablePromise extends Promise { cancel() {} }
      export const Browser = { OpenURL: async () => undefined }
      export const Clipboard = { SetText: async () => true, Text: async () => '' }
      export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
      export const isDesktopRuntime = () => false`
  },
}

let server, markdown, documentChanged, direction
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-markdown', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin, svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  markdown = await server.ssrLoadModule('/src/lib/markdown.ts')
  direction = await server.ssrLoadModule('/src/lib/editor/direction.ts')
  documentChanged = (await server.ssrLoadModule('/src/lib/stores/editor.svelte.ts')).documentChanged
})
after(async () => { await server?.close() })

test('the dirty check matches the JSON comparison it replaced', () => {
  // The comparison the editor used before: its saved fields through JSON.stringify.
  const fields = ({ title, body, direction: value }) => ({ title, body, direction: direction.normalizeDocumentDirection(value) })
  const before = (a, b) => JSON.stringify(fields(a)) !== JSON.stringify(fields(b))
  const base = { id: 'd', version: 3, title: 'Title', body: 'Body ދިވެހި', styleId: 's1', direction: 'auto', updatedAt: 'x', position: 1 }
  const variants = [
    {}, { title: 'Title ' }, { title: '' }, { body: 'Body ދިވެހި.' }, { body: '' }, { body: 'body ދިވެހި' },
    // The retired style field is inert: it never makes a document dirty.
    { styleId: 's2' }, { styleId: null }, { styleId: undefined }, { styleId: '' },
    { direction: 'rtl' }, { direction: 'ltr' }, { direction: undefined }, { direction: '' }, { direction: 'AUTO' }, { direction: 'sideways' },
    // Fields the editor does not save never make a document dirty.
    { version: 9 }, { updatedAt: 'y' }, { position: 5 }, { id: 'other' },
    { title: 'New', body: 'New', styleId: null, direction: 'rtl' },
  ]
  for (const left of variants) {
    for (const right of variants) {
      const a = { ...base, ...left }, b = { ...base, ...right }
      assert.equal(documentChanged(a, b), before(a, b), JSON.stringify([left, right]))
    }
  }
  assert.equal(documentChanged(base, { ...base }), false)
  assert.equal(documentChanged(base, { ...base, direction: undefined }), false, 'a missing direction is auto')
  const store = readFileSync(new URL('../src/lib/stores/editor.svelte.ts', import.meta.url), 'utf8')
  assert.ok(!/JSON\.stringify/.test(store), 'no JSON.stringify left on the keystroke path')
  const long = 'x'.repeat(200_000)
  assert.equal(documentChanged({ ...base, body: long }, { ...base, body: long + 'y' }), true)
})

const samples = [
  '# Heading\n\nA paragraph with **bold**, ==marked== text and `code`.',
  'ދިވެހި ބަހުން ލިޔެފައިވާ ޕެރެގްރާފެއް.\n\nAn English paragraph follows.',
  'Mixed ދިވެހި and English in one paragraph.',
  '- one\n- two\n  - nested ދިވެހި\n\n1. first\n2. second\n\n- [x] done\n- [ ] todo',
  '> quote\n\n| Item | Count |\n| --- | --- |\n| Ferries | 4,120 |\n| Share | 18% |',
  '<script>alert(1)</script>\n\nInline <b>raw</b> & "quotes" \'single\'',
  '[safe](https://example.com) [unsafe](javascript:alert(1)) <https://example.org>',
  '![Cover](assets/cover%20art.png)\n\n![Clip](assets/clip.mp4) ![Remote](https://example.com/a.png)',
  '```js\nconst a = "<b>"\n```\n\n---\n\nLine one\nline two',
  '',
]

test('a cached render is identical to a fresh one for every direction and media mode', () => {
  for (const text of samples) {
    for (const dir of ['auto', 'rtl', 'ltr']) {
      for (const media of [false, true]) {
        markdown.clearMarkdownCache()
        const fresh = markdown.renderMarkdown(text, dir, media)
        const hit = markdown.renderMarkdown(text, dir, media)
        assert.equal(hit, fresh, `${dir}/${media}: ${text.slice(0, 30)}`)
        markdown.clearMarkdownCache()
        assert.equal(markdown.renderMarkdown(text, dir, media), fresh, 'a reused renderer renders the same')
      }
    }
  }
  // The cache key separates direction and media mode.
  markdown.clearMarkdownCache()
  const thaana = 'ދިވެހި ބަސް\n\nEnglish text'
  const auto = markdown.renderMarkdown(thaana, 'auto')
  const rtl = markdown.renderMarkdown(thaana, 'rtl')
  assert.match(auto, /<p dir="rtl">ދިވެހި ބަސް<\/p>/)
  assert.match(auto, /<p dir="ltr">English text<\/p>/)
  assert.ok(!rtl.includes('dir='), 'a fixed direction leaves blocks to the container')
  assert.notEqual(auto, rtl)
  const image = '![Cover](assets/cover.png)'
  assert.match(markdown.renderMarkdown(image, 'auto', true), /<figure class="markdown-media"><img src="\/edzet-media\/assets\/cover\.png"/)
  assert.ok(!markdown.renderMarkdown(image, 'auto', false).includes('<img'))
  // Escaping and link safety hold on a hit as on a miss.
  for (let pass = 0; pass < 2; pass++) {
    const html = markdown.renderMarkdown(samples[5] + '\n\n' + samples[6], 'auto')
    assert.ok(!html.includes('<script>') && html.includes('&lt;script&gt;'))
    assert.ok(!html.includes('javascript:'))
    assert.match(html, /<a target="_blank" rel="noopener noreferrer" href="https:\/\/example\.com">safe<\/a>/)
  }
  // A nested list after a cached render still gets one dir attribute, on the outer list.
  const list = markdown.renderMarkdown(samples[3], 'auto')
  assert.equal(markdown.renderMarkdown(samples[3], 'auto'), list)
  assert.equal((list.match(/<ul dir=/g) ?? []).length, 2)
  assert.ok(!/<li[^>]*>\s*<ul dir=/.test(list.replace(/\n/g, '')), 'nested lists carry no dir of their own')
})

test('the render cache is bounded and skips very long text', () => {
  markdown.clearMarkdownCache()
  for (let i = 0; i < 400; i++) markdown.renderMarkdown('Message number ' + i, 'auto')
  assert.equal(markdown.markdownCacheSize().entries, 256)
  // The most recent entries survive; the oldest were evicted and render again correctly.
  assert.equal(markdown.renderMarkdown('Message number 0', 'auto'), '<p dir="ltr">Message number 0</p>\n')
  assert.equal(markdown.markdownCacheSize().entries, 256)
  markdown.clearMarkdownCache()
  const long = 'word '.repeat(10_000)
  const once = markdown.renderMarkdown(long, 'auto')
  assert.equal(markdown.markdownCacheSize().entries, 0, 'text over the limit is not kept')
  assert.equal(markdown.renderMarkdown(long, 'auto'), once)
  // Many large entries stay under the character budget.
  for (let i = 0; i < 200; i++) markdown.renderMarkdown(String(i) + ' ' + 'ދިވެހި '.repeat(3000), 'auto')
  assert.ok(markdown.markdownCacheSize().characters <= 2_000_000)
  assert.ok(markdown.markdownCacheSize().entries < 200)
  markdown.clearMarkdownCache()
})

test('a parsed block renders once and matches a render of its source', () => {
  const text = 'First paragraph.\n\n## ސުރުޚީ\n\n- item ==marked==\n\n![Cover](assets/cover.png)'
  for (const block of markdown.markdownBlocks(text)) {
    for (const media of [false, true]) {
      const first = markdown.renderMarkdown(block.raw, 'auto', media, block.token)
      assert.equal(markdown.renderMarkdown(block.raw, 'auto', media, block.token), first)
      assert.equal(first, markdown.renderMarkdown(block.raw, 'auto', media), block.raw)
    }
    assert.notEqual(markdown.renderMarkdown(block.raw, 'rtl', false, block.token).includes('dir='), true)
  }
})
