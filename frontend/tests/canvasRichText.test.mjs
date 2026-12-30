// Headless unit tests for Edzet Canvas rich text & auto-formatting engine
// (`frontend/src/lib/canvas/richText.ts`).
// Run with: cd frontend && node --test tests/canvasRichText.test.mjs

import assert from 'node:assert/strict'
import { after, before, describe, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
const root = fileURLToPath(new URL('..', import.meta.url))

let server
let richText

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-canvas-richtext', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  })
  richText = await server.ssrLoadModule('/src/lib/canvas/richText.ts')
})

after(async () => {
  await server?.close()
})

describe('preprocessCanvasMarkdown', () => {
  test('elevates implicit title line on multi-line plain-text notes without mutating input', () => {
    const raw = 'Q4 Product Roadmap\n\nShip offline sync and canvas polish.'
    const out = richText.preprocessCanvasMarkdown(raw, 'note')
    assert.equal(out, '### Q4 Product Roadmap\n\nShip offline sync and canvas polish.')
    assert.equal(raw, 'Q4 Product Roadmap\n\nShip offline sync and canvas polish.')

    const allCaps = 'ARCHITECTURE OVERVIEW\nAPI Gateway\nStorage Engine'
    const capsOut = richText.preprocessCanvasMarkdown(allCaps, 'note')
    assert.ok(capsOut.startsWith('### ARCHITECTURE OVERVIEW\n'))
  })

  test('leaves single-line notes, explicit Markdown headings, and sentence lines untouched', () => {
    assert.equal(richText.preprocessCanvasMarkdown('Quick reminder', 'note'), 'Quick reminder')
    assert.equal(
      richText.preprocessCanvasMarkdown('# Explicit Title\nBody line', 'note'),
      '# Explicit Title\nBody line',
    )
    assert.equal(
      richText.preprocessCanvasMarkdown('This is a full sentence.\n\nSecond paragraph.', 'note'),
      'This is a full sentence.\n\nSecond paragraph.',
    )
    assert.equal(
      richText.preprocessCanvasMarkdown('- Item one\n- Item two', 'note'),
      '- Item one\n- Item two',
    )
  })

  test('normalizes unicode bullets and formats compact Key: Value lines while skipping URLs & fences', () => {
    const raw = [
      'Sprint Checklist',
      '',
      'Owner: Aisha',
      'Website: https://example.com/docs',
      '• First task',
      '◦ Second task',
      '▪ Third task',
      '→ Fourth task',
      '```ts',
      '• not a bullet',
      'Key: untouched inside code',
      '```',
      'https://example.com/standalone',
      'mailto:team@example.com',
    ].join('\n')

    const out = richText.preprocessCanvasMarkdown(raw, 'note')
    assert.ok(out.includes('### Sprint Checklist'))
    assert.ok(out.includes('**Owner:** Aisha'))
    assert.ok(out.includes('**Website:** https://example.com/docs'))
    assert.ok(out.includes('- First task'))
    assert.ok(out.includes('- Second task'))
    assert.ok(out.includes('- Third task'))
    assert.ok(out.includes('- Fourth task'))
    assert.ok(out.includes('• not a bullet'))
    assert.ok(out.includes('Key: untouched inside code'))
    assert.ok(!out.includes('**https:**'))
    assert.ok(!out.includes('**mailto:**'))
  })
})

describe('renderCanvasRichHtml', () => {
  test('renders metadata bracket pills while preserving links, wikilinks, task boxes, and inline code', () => {
    const raw = [
      'Design Workshop',
      '[Priority: High] [Q4]',
      '[Status: Active] Ready for review',
      'See [Edzet Docs](https://edzet.com) and [[RoadmapNote]] and `[NotAPill]`',
      'Reference [1] stays plain text.',
      '- [ ] First action',
      '- [x] Completed action',
    ].join('\n')

    const html = richText.renderCanvasRichHtml(raw, { kind: 'note', dir: 'auto' })
    assert.ok(html.includes('<span class="canvas-meta-pill">Priority: High</span>'))
    assert.ok(html.includes('<span class="canvas-meta-pill">Q4</span>'))
    assert.ok(html.includes('<span class="canvas-meta-pill">Status: Active</span>'))
    assert.ok(html.includes('<a target="_blank" rel="noopener noreferrer" href="https://edzet.com">Edzet Docs</a>'))
    assert.ok(html.includes('[[RoadmapNote]]'))
    assert.ok(!html.includes('<span class="canvas-meta-pill">RoadmapNote</span>'))
    assert.ok(html.includes('<code>[NotAPill]</code>'))
    assert.ok(!html.includes('<span class="canvas-meta-pill">NotAPill</span>'))
    assert.ok(!html.includes('<span class="canvas-meta-pill">1</span>'))
    assert.ok(html.includes('data-task-index="0"'))
    assert.ok(html.includes('data-task-index="1"'))
    assert.ok(!html.includes('disabled=""'))
  })

  test('escapes raw HTML / XSS attempts and rejects remote/SSRF images', () => {
    const raw = [
      '<script>alert("xss")</script>',
      '[<img src=x onerror=alert(1)>]',
      '[Click](javascript:alert(1))',
      '![Remote](https://evil.example/tracker.png)',
      '![Traversal](../etc/passwd.png)',
      '![Safe Diagram](assets/architecture.png)',
    ].join('\n\n')

    const html = richText.renderCanvasRichHtml(raw, { kind: 'note', dir: 'auto', mediaVersion: 7 })
    assert.ok(!html.includes('<script>'))
    assert.ok(html.includes('&lt;script&gt;'))
    assert.ok(!html.includes('<img src=x'))
    assert.ok(html.includes('&lt;img src=x'))
    assert.ok(!html.includes('javascript:'))
    assert.ok(!html.includes('https://evil.example/tracker.png'))
    assert.ok(!html.includes('/etc/passwd'))
    assert.ok(html.includes('src="/edzet-media/assets/architecture.png?v=7"'))
    assert.ok(html.includes('class="canvas-img-expand"'))
  })

  test('supports Dhivehi Thaana RTL directionality alongside LTR code blocks', () => {
    const raw = 'ދިވެހި ނޯޓު\n\n- މުހިންމު ކަންކަން\n\n```js\nconst x = 1\n```'
    const html = richText.renderCanvasRichHtml(raw, { kind: 'note', dir: 'auto' })
    assert.ok(html.includes('dir="rtl"'))
    assert.ok(html.includes('<pre dir="ltr">'))
  })
})

describe('toggleMarkdownTask, extractMarkdownAssetPaths, stripMarkdownForLod', () => {
  test('toggleMarkdownTask flips target checkbox and skips fenced code blocks', () => {
    const raw = [
      '- [ ] Alpha',
      '```md',
      '- [ ] Ignored inside fence',
      '```',
      '- [x] Beta',
      '* [ ] Gamma',
    ].join('\n')

    const t0 = richText.toggleMarkdownTask(raw, 0)
    assert.ok(t0.startsWith('- [x] Alpha\n'))
    assert.ok(t0.includes('- [ ] Ignored inside fence'))

    const t1 = richText.toggleMarkdownTask(raw, 1)
    assert.ok(t1.includes('- [ ] Beta'))
    assert.ok(t1.includes('- [ ] Ignored inside fence'))

    const t2 = richText.toggleMarkdownTask(raw, 2)
    assert.ok(t2.includes('* [x] Gamma'))

    assert.equal(richText.toggleMarkdownTask(raw, 99), raw)
    assert.equal(richText.toggleMarkdownTask(raw, -1), raw)
  })

  test('extractMarkdownAssetPaths and hasMarkdownImage filter safely', () => {
    const raw = [
      '![Flow](assets/flow.png)',
      '![Space](assets/system%20map.jpg "Map")',
      '![Dup](assets/flow.png)',
      '![Remote](https://example.com/a.png)',
      '![Bad](../secret.png)',
      '~~~md',
      '![InCode](assets/hidden.png)',
      '~~~',
    ].join('\n')

    assert.deepEqual(richText.extractMarkdownAssetPaths(raw), [
      'assets/flow.png',
      'assets/system map.jpg',
    ])
    assert.equal(richText.hasMarkdownImage(raw), true)
    assert.equal(richText.hasMarkdownImage('Plain text without images'), false)
  })

  test('stripMarkdownForLod produces crisp title, body, and image flag', () => {
    const lod = richText.stripMarkdownForLod(
      '## System Architecture\n\n- **Gateway** routes traffic\n- [x] Storage ready\n![Diagram](assets/arch.png)',
    )
    assert.equal(lod.title, 'System Architecture')
    assert.ok(lod.body.includes('Gateway routes traffic'))
    assert.ok(lod.body.includes('Storage ready'))
    assert.ok(!lod.body.includes('**'))
    assert.ok(!lod.body.includes('assets/arch.png'))
    assert.equal(lod.hasImage, true)
  })
})
