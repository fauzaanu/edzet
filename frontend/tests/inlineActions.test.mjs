// Headless checks for the inline action slip: which actions are offered, when
// the slash and the shortcut open it, the word diff behind per-change keep and
// revert, and the rules that keep focus boxes and margin marks off the page.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import {
  actionOptions, changeCount, defaultTranslation, diffWords, insertPadding, isActionsShortcut, jobLabel,
  locateSelection, mostlyRewritten, resultText, scopeLabel, shortLabel, slashOpensActions, trimScope,
  verbLabels, verbRequest,
} from '../src/lib/editor/inlineActions.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
const languages = [{ name: 'English', native: 'English' }, { name: 'Dhivehi', native: 'ދިވެހި' }, { name: 'French', native: 'Français' }]
const blocks = [{ token: 'h1', label: 'Heading 1' }, { token: 'table', label: 'Table' }, { token: 'word-count', label: 'Word count' }]
const options = (overrides = {}) => actionOptions({
  query: '', kind: 'paragraph', text: 'The ferry leaves at seven.', last: null, design: false, image: true, languages, blocks, ...overrides,
})
const ids = list => list.map(option => option.id)

test('a slash opens the actions only on an empty line, never mid-sentence or during composition', () => {
  assert.equal(slashOpensActions('', 0, 0, false), true)
  assert.equal(slashOpensActions('First line\n', 11, 11, false), true)
  assert.equal(slashOpensActions('First line\n   \nlast', 13, 13, false), true)
  assert.equal(slashOpensActions('and/or', 3, 3, false), false)
  assert.equal(slashOpensActions('a path ', 7, 7, false), false)
  assert.equal(slashOpensActions('މާލެ ', 5, 5, false), false)
  assert.equal(slashOpensActions('', 0, 0, true), false, 'an IME composition keeps the slash')
  assert.equal(slashOpensActions('\n', 0, 1, false), false, 'a selection is replaced, not hijacked')
})

test('the shortcut works from any layout and stays out of IME composition', () => {
  const key = (overrides = {}) => ({ key: 'k', code: 'KeyK', metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, ...overrides })
  assert.equal(isActionsShortcut(key()), true)
  assert.equal(isActionsShortcut(key({ metaKey: false, ctrlKey: true })), true)
  assert.equal(isActionsShortcut(key({ key: 'ކ' })), true, 'a Thaana layout reports its own letter')
  assert.equal(isActionsShortcut(key({ shiftKey: true })), false, 'Shift+K inserts a link')
  assert.equal(isActionsShortcut(key({ metaKey: false })), false)
  assert.equal(isActionsShortcut(key({ isComposing: true })), false)
  assert.equal(isActionsShortcut(key({ keyCode: 229 })), false)
})

test('text gets the editing actions, with Again first once an action has run', () => {
  assert.deepEqual(ids(options()), ['polish', 'grammar', 'translate', 'continue'])
  const again = options({ last: { verb: 'polish', label: 'Polish', instruction: '', language: '' } })
  assert.deepEqual(ids(again), ['again', 'polish', 'grammar', 'translate', 'continue'])
  assert.equal(again[0].label, 'Again: Polish')
  assert.equal(options({ last: { verb: 'draft', label: 'Draft', instruction: 'x', language: '' } })[0].id, 'polish',
    'a draft cannot repeat on existing text')
})

test('the ask line filters actions and takes a free instruction', () => {
  assert.deepEqual(ids(options({ query: 'gra' })), ['grammar', 'ask', 'insert'])
  const free = options({ query: 'make it shorter' })
  assert.deepEqual(ids(free), ['ask', 'insert'])
  assert.equal(free[0].instruction, 'make it shorter')
  assert.equal(free[0].hint, '“make it shorter”')
})

test('translation defaults to the other language and accepts a named one', () => {
  assert.equal(defaultTranslation('The ferry leaves at seven.'), 'Dhivehi')
  assert.equal(defaultTranslation('މާލޭގެ މަގުތައް 2026'), 'English')
  assert.equal(options({ text: 'މާލޭގެ މަގުތައް' }).find(option => option.id === 'translate').language, 'English')
  assert.equal(options({ query: 'fre' }).find(option => option.id === 'to-French').language, 'French')
  assert.equal(options({ query: 'to japanese' }).find(option => option.id === 'to-custom').language, 'japanese')
})

test('an empty line offers writing actions, Markdown blocks and plugin commands', () => {
  assert.deepEqual(ids(options({ kind: 'line', text: '' })),
    ['continue', 'draft', 'image', 'block-h1', 'block-table', 'block-word-count'])
  assert.deepEqual(ids(options({ kind: 'line', text: '', image: false })).slice(0, 2), ['continue', 'draft'])
  const typed = options({ kind: 'line', text: '', query: 'a paragraph about fishing' })
  assert.deepEqual(ids(typed), ['draft-free', 'image-free'])
  assert.equal(typed[0].instruction, 'a paragraph about fishing')
  assert.deepEqual(ids(options({ kind: 'line', text: '', query: '/h' })), ['block-h1'])
  assert.deepEqual(ids(options({ kind: 'line', text: '', query: 'tab' })), ['draft-free', 'image-free', 'block-table'])
  assert.equal(options({ kind: 'line', text: '', query: 'dra' }).find(option => option.id === 'draft').needsPrompt, true)
  assert.deepEqual(options({ query: '/h1' }), [], 'blocks are inserted on an empty line only')
})

test('HTML Design is offered only while its plugin is on', () => {
  assert.equal(ids(options()).includes('design'), false)
  assert.equal(ids(options({ design: true })).includes('design'), true)
  assert.equal(ids(options({ kind: 'line', text: '', design: true })).includes('design'), true)
  assert.equal(ids(options({ kind: 'line', text: '', query: 'des' })).includes('design'), false)
})

test('each action maps to an existing read-only inline action', () => {
  assert.deepEqual(verbRequest('polish', 'paragraph', ''), { action: 'polish', instruction: '' })
  assert.deepEqual(verbRequest('grammar', 'selection', '', 'Use a formal tone.'), { action: 'grammar', instruction: 'Use a formal tone.' })
  assert.deepEqual(verbRequest('ask', 'selection', ' shorter ', 'Use a formal tone.'),
    { action: 'rewrite', instruction: 'shorter\nUse a formal tone.' })
  assert.equal(verbRequest('translate', 'paragraph', '', 'Use a formal tone.').action, 'translate')
  assert.equal(verbRequest('continue', 'paragraph', '').action, 'continue')
  assert.equal(verbRequest('continue', 'line', '').action, 'insert')
  assert.equal(verbRequest('draft', 'line', 'a note').action, 'insert')
  assert.equal(verbRequest('insert', 'paragraph', 'a note').action, 'insert')
  assert.deepEqual(verbRequest('image', 'line', ' a reef ', 'ignored'), { action: 'imagine', instruction: 'a reef' })
})

test('scopes are trimmed, labelled and found in their Markdown source', () => {
  assert.deepEqual(trimScope('  two words \n', 0, 13), { start: 2, end: 11, text: 'two words' })
  assert.equal(scopeLabel('selection', 'two words'), 'Selection · 2 words')
  assert.equal(scopeLabel('selection', 'މާލެ'), 'Selection · 1 word')
  assert.equal(scopeLabel('paragraph', 'x'), 'Paragraph')
  assert.equal(scopeLabel('line', ''), 'New line')
  assert.deepEqual(locateSelection('A **bold** move', 'move'), { start: 11, end: 15 })
  assert.equal(locateSelection('again and again', 'again'), null, 'an ambiguous selection falls back to the paragraph')
  assert.equal(locateSelection('A **bold** move', 'bold move'), null)
  assert.equal(jobLabel('Ask', ' shorter ', 'Formal'), 'Ask · “shorter” · Formal')
  assert.equal(jobLabel('Polish', '', ''), 'Polish')
})

test('the diff groups edits into changes that are kept or reverted one by one', () => {
  const before = 'The ferry is usually really very full of people. We sat at the back, because of the fact that the breeze is better.'
  const after = 'The ferry is usually packed. We sat at the back, because the breeze is better.'
  const segments = diffWords(before, after)
  assert.equal(changeCount(segments), 2)
  assert.equal(resultText(segments, [true, true]), after)
  assert.equal(resultText(segments, [false, false]), before)
  assert.equal(resultText(segments, [true, false]),
    'The ferry is usually packed. We sat at the back, because of the fact that the breeze is better.')
  assert.equal(mostlyRewritten(segments), false)
})

test('the diff keeps Thaana text intact and treats a continuation as one added change', () => {
  const before = 'މާލޭގެ މަގުތައް ހެނދުނު ވަރަށް ބާރަށް ހަލަބޮލިވެއެވެ.'
  const after = 'މާލޭގެ މަގުތައް ހެނދުނު ވަރަށް ހަލަބޮލިވެއެވެ.'
  const segments = diffWords(before, after)
  assert.equal(changeCount(segments), 1)
  assert.equal(resultText(segments, [true]), after)
  assert.equal(resultText(segments, [false]), before)
  const continued = diffWords('One line.', 'One line. And another.')
  assert.deepEqual(continued.at(-1), { del: '', ins: ' And another.' })
  assert.equal(mostlyRewritten(continued), false)
  assert.deepEqual(diffWords('same', 'same'), [{ text: 'same' }])
  assert.equal(mostlyRewritten(diffWords('The ferry leaves at seven.', 'ފެރީ ފުރަނީ ހަތެއް ޖަހާއިރު.')), true,
    'a translation reads as a whole, not as a diff')
})

test('inserted text becomes a block of its own unless it lands mid-sentence', () => {
  assert.deepEqual(insertPadding('', 0), { before: '', after: '' })
  assert.deepEqual(insertPadding('First.', 6), { before: '\n\n', after: '' })
  assert.deepEqual(insertPadding('First.\n\nLast.', 6), { before: '\n\n', after: '' })
  assert.deepEqual(insertPadding('First.\n\nLast.', 8), { before: '', after: '\n\n' })
  assert.deepEqual(insertPadding('First.\nLast.', 7), { before: '', after: '\n\n' })
  assert.deepEqual(insertPadding('A long sentence.', 6), { before: '', after: '' })
})

test('no focus box is drawn around text in any state', () => {
  const editor = read('../src/lib/editor/ThaanaEditor.svelte')
  const slip = read('../src/lib/editor/InlineSlip.svelte')
  // Focusable text containers override the global keyboard ring with a margin rule.
  assert.match(editor, /\.writing-preview:is\(:focus, :focus-visible\) \{ outline: none; \}/)
  assert.match(editor, /\.writing-append:is\(:focus, :focus-visible\) \{ outline: none; \}/)
  assert.match(editor, /\.change:is\(:focus, :focus-visible\) \{ outline: none; \}/)
  assert.match(editor, /\.writing-preview:focus-visible \{[^}]*box-shadow: inset 2px 0 0 var\(--focus-ring\)/)
  assert.doesNotMatch(editor, /class="[^"]*(?:writing-target|target-text)[^"]*"[^>]*tabindex/, 'the text under a slip never takes focus')
  // Fields inside the slip show focus on their container, and the slip itself is never focusable.
  assert.match(slip, /\.ask input:is\(:focus, :focus-visible, :hover\) \{ outline: none; border: 0; box-shadow: none; \}/)
  assert.match(slip, /\.proposed textarea:is\(:focus, :focus-visible, :hover\) \{ outline: none; border: 0; box-shadow: none; \}/)
  assert.doesNotMatch(slip, /<section class="inline-slip"[^>]*tabindex/)
  assert.doesNotMatch(slip, /contenteditable/)
  assert.match(slip, /\.dial \{[^}]*border: 0;/, 'the register fieldset has no default frame')
  // Real controls keep a deliberate keyboard ring.
  assert.match(slip, /\.dial input:focus-visible \+ span \{ outline: 2px solid var\(--focus-ring\)/)
  assert.match(slip, /\.ask:focus-within \{ box-shadow: var\(--slip-ring\); \}/)
})

test('margin marks stay out of print, follow the page direction and use no dots', () => {
  const editor = read('../src/lib/editor/ThaanaEditor.svelte')
  const slip = read('../src/lib/editor/InlineSlip.svelte')
  assert.match(editor, /@media print \{ \.margin-mark, \.ai-glow::before, \.ai-glow::after \{ display: none; \} \}/)
  assert.match(slip, /@media print \{\s*\.inline-slip \{ display: none; \}/)
  assert.match(editor, /\.writing-body\[dir='rtl'\] \.margin-mark \{ left: auto; right: -20px; \}/)
  assert.match(editor, /class="margin-mark"[^>]*tabindex="-1"/)
  for (const source of [editor, slip]) {
    assert.doesNotMatch(source, /border-radius: 50%|class="[^"]*\bdot\b/, 'state is never a coloured dot')
  }
  assert.match(slip, /<div class="slip-body" lang="en" dir="ltr">/)
  assert.match(slip, /<input bind:value=\{query\}[^>]*dir="auto"/)
  assert.match(slip, /<textarea bind:value=\{proposed\} dir="auto"/)
})

test('labels stay within three words', () => {
  const slip = read('../src/lib/editor/InlineSlip.svelte')
  const labels = [...Object.values(verbLabels), 'Again: Polish', 'To English', 'Try Claude Code', 'Try Antigravity']
  for (const match of slip.matchAll(/>([A-Za-z][A-Za-z ]*)<\/button>/g)) labels.push(match[1])
  assert.ok(labels.includes('Ask again') && labels.includes('Edit request') && labels.includes('Done'))
  for (const label of labels) assert.ok(shortLabel(label), label + ' is longer than three words')
})
