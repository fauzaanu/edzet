// Headless checks that the editor's outline and reference links come from
// the blocks it already parsed, with the same result as parsing the document.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { Lexer } from 'marked'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, md
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-parsing', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)), configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  })
  md = await server.ssrLoadModule('/src/lib/markdown.ts')
})
after(async () => { await server?.close() })

const document = [
  '# ފުރަތަމަ ސުރުޚީ', 'ދިވެހި ބަހުން ލިޔެފައިވާ ޕެރެގްރާފެއް [ލިންކް][dv].',
  '## Second *heading* with `code`', 'A paragraph with a [reference][ref] and [another].',
  '- list item\n- second item', '### Third [linked][ref] heading', '#### Too deep for the outline',
  '> ## Quoted heading', '```\n# not a heading\n```', 'Setext heading\n===', '#', '##   ',
  '[ref]: https://example.com "Example"', '[another]: https://example.org\n[dv]: https://example.mv/ދިވެހި',
  '[ref]: https://ignored.example', 'Closing paragraph.',
].join('\n\n')

// The editor's view of a document while the block at `index` is being edited.
function parts(text, index) {
  const all = md.markdownBlocks(text)
  const block = all[index]
  return { prefix: text.slice(0, block.start), active: text.slice(block.start, block.end), suffix: text.slice(block.end), block }
}
function editorOutline(prefix, active, suffix) {
  const start = prefix.length, end = start + active.length
  const references = editorReferences(undefined, prefix, active, suffix)
  return [
    ...md.blockOutline(md.markdownBlocks(prefix, references)),
    ...(md.mayHoldHeading(active) ? md.blockOutline(md.markdownBlocks(active, references), start) : []),
    ...md.blockOutline(md.markdownBlocks(suffix, references), end),
  ]
}
const editorReferences = (previous, prefix, active, suffix) =>
  md.mergeReferences(previous, [prefix, active, suffix].map(md.markdownReferences))

test('the outline of parsed blocks matches the outline of the document', () => {
  const whole = md.markdownOutline(document)
  assert.deepEqual(whole.map(item => [item.depth, item.label]), [
    [1, 'ފުރަތަމަ ސުރުޚީ'], [2, 'Second heading with code'], [3, 'Third linked heading'], [1, '#'], [2, '##'],
  ])
  for (const item of whole) assert.ok(document.slice(item.start).startsWith('#'), 'offsets point at the heading')
  assert.deepEqual(md.blockOutline(md.markdownBlocks(document, md.markdownReferences(document))), whole)
  const count = md.markdownBlocks(document).length
  for (let index = 0; index < count; index++) {
    const { prefix, active, suffix } = parts(document, index)
    assert.deepEqual(editorOutline(prefix, active, suffix), whole, 'editing block ' + index)
  }
})

test('the outline follows headings as they are added, edited and removed', () => {
  const index = md.markdownBlocks(document).findIndex(block => block.raw.startsWith('A paragraph'))
  const { prefix, suffix } = parts(document, index)
  for (const active of ['## New ސުރުޚީ', '## New ސުރުޚީ edited', 'plain again', '', '# One\n\n## Two', '#### deep']) {
    assert.deepEqual(editorOutline(prefix, active, suffix), md.markdownOutline(prefix + active + suffix), active)
  }
  const heading = md.markdownBlocks(document).findIndex(block => block.raw.startsWith('## Second'))
  const at = parts(document, heading)
  for (const active of ['## Renamed', '# Promoted', 'No longer a heading', '']) {
    assert.deepEqual(editorOutline(at.prefix, active, at.suffix), md.markdownOutline(at.prefix + active + at.suffix), active)
  }
})

test('references read per part match one parse of the document', () => {
  const whole = new Lexer().lex(document).links
  assert.deepEqual(md.markdownReferences(document), whole)
  assert.equal(whole.ref.href, 'https://example.com', 'the first definition wins')
  const count = md.markdownBlocks(document).length
  for (let index = 0; index < count; index++) {
    const { prefix, active, suffix } = parts(document, index)
    assert.deepEqual({ ...editorReferences(undefined, prefix, active, suffix) }, { ...whole }, 'editing block ' + index)
  }
  assert.equal(md.markdownReferences('No definitions here, only [a link](https://example.com).'), undefined)
  assert.equal(md.mergeReferences(undefined, [undefined, undefined]), undefined)
})

test('references keep their identity until a definition changes', () => {
  const index = md.markdownBlocks(document).findIndex(block => block.raw.startsWith('A paragraph'))
  const { prefix, active, suffix } = parts(document, index)
  const first = editorReferences(undefined, prefix, active, suffix)
  let current = first
  // Typing in a paragraph, one character at a time.
  let typed = active
  for (const character of ' ދިވެހި and more [ref] text') {
    typed += character
    current = editorReferences(current, prefix, typed, suffix)
    assert.equal(current, first, 'typing keeps the same map')
  }
  // Adding, editing and removing a definition each give a new, correct map.
  const added = editorReferences(current, prefix, '[new]: https://new.example', suffix)
  assert.notEqual(added, first)
  assert.equal(added.new.href, 'https://new.example')
  const edited = editorReferences(added, prefix, '[new]: https://changed.example "Title"', suffix)
  assert.notEqual(edited, added)
  assert.deepEqual(edited.new, { href: 'https://changed.example', title: 'Title' })
  assert.equal(editorReferences(edited, prefix, '[new]: https://changed.example "Title"', suffix), edited)
  const removed = editorReferences(edited, prefix, typed, suffix)
  assert.notEqual(removed, edited)
  assert.equal(removed.new, undefined)
  assert.deepEqual({ ...removed }, { ...first })
  // A resolved link renders from the merged map.
  const html = md.renderMarkdown('', 'auto', false, md.markdownBlocks('See [another].', removed)[0].token)
  assert.match(html, /href="https:\/\/example\.org"/)
})

test('typing in a paragraph parses only that paragraph', () => {
  const long = Array.from({ length: 400 }, (_, i) => i % 20 ? `Paragraph ${i} ދިވެހި [ref].` : `## Heading ${i}`).join('\n\n') +
    '\n\n[ref]: https://example.com'
  const index = 205
  const { prefix, active, suffix } = parts(long, index)
  // What the editor memoizes while the text before and after stays the same.
  const before = md.markdownBlocks(prefix), afterBlocks = md.markdownBlocks(suffix)
  const fixed = [md.markdownReferences(prefix), md.markdownReferences(suffix)]
  md.blockOutline(before); md.blockOutline(afterBlocks)
  let references = md.mergeReferences(undefined, [fixed[0], md.markdownReferences(active), fixed[1]])
  const stable = references
  const lexed = []
  const lex = Lexer.prototype.lex, blockTokens = Lexer.prototype.blockTokens
  Lexer.prototype.lex = function (source) { lexed.push(source.length); return lex.call(this, source) }
  Lexer.prototype.blockTokens = function (source, ...rest) { lexed.push(source.length); return blockTokens.call(this, source, ...rest) }
  try {
    let typed = active
    for (const character of ' more ދިވެހި') {
      typed += character
      references = md.mergeReferences(references, [fixed[0], md.markdownReferences(typed), fixed[1]])
      const outline = [
        ...md.blockOutline(before),
        ...(md.mayHoldHeading(typed) ? md.blockOutline(md.markdownBlocks(typed), prefix.length) : []),
        ...md.blockOutline(afterBlocks, prefix.length + typed.length),
      ]
      assert.equal(outline.length, 20)
      md.markdownBlocks(typed, references)
    }
  } finally {
    Lexer.prototype.lex = lex
    Lexer.prototype.blockTokens = blockTokens
  }
  assert.equal(references, stable)
  assert.ok(lexed.length > 0)
  assert.ok(Math.max(...lexed) <= active.length + 20, `no parse longer than the edited paragraph (longest ${Math.max(...lexed)} of ${long.length})`)
})

test('the editor no longer parses the whole document for its outline or references', () => {
  const editor = readFileSync(new URL('../src/lib/editor/ThaanaEditor.svelte', import.meta.url), 'utf8')
  assert.ok(!editor.includes('markdownOutline('))
  assert.ok(!editor.includes('markdownReferences(body)'))
  assert.match(editor, /mergeReferences\(lastReferences, \[prefixReferences, activeReferences, suffixReferences\]\)/)
  assert.match(editor, /blockOutline\(previousBlocks\)/)
})
