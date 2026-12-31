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
const languages = [{ id: 'en', name: 'English', native: 'English' }, { id: 'dv', name: 'Dhivehi', native: 'ދިވެހި' }, { id: 'fr', name: 'French', native: 'Français' }]
const blocks = [{ token: 'h1', label: 'Heading 1' }, { token: 'table', label: 'Table' }, { token: 'word-count', label: 'Word count' }]
const options = (overrides = {}) => actionOptions({
  query: '', kind: 'paragraph', text: 'The ferry leaves at seven.', last: null, design: false, image: true, dhivehiEnabled: true, languages, blocks, ...overrides,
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

test('without the Dhivehi plugin Translate offers a language choice and keeps explicit languages available', () => {
  const translate = options({ dhivehiEnabled: false }).find(option => option.id === 'translate')
  assert.equal(translate.language, '')
  assert.equal(translate.hint, 'Choose a language')
  assert.deepEqual(options({ dhivehiEnabled: false, query: 'to ' }).filter(item => item.language).map(item => item.language),
    ['English', 'French'])
  assert.equal(options({ dhivehiEnabled: false, query: 'to Dhivehi' }).find(item => item.language)?.language, 'Dhivehi')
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

test('HTML Design reaches the slip as its plugin inline action, not a built-in option', () => {
  const design = { key: 'html-design:inline:design', pluginId: 'html-design', id: 'design', label: 'Design',
    hint: 'Open HTML Design', icon: 'Palette', scope: 'both', run: () => null }
  const found = options({ pluginActions: [design] }).filter(option => option.label === 'Design')
  assert.deepEqual(found.map(option => [option.id, option.kind]), [['html-design:inline:design', 'plugin']])
  const line = options({ kind: 'line', text: '', query: 'des', pluginActions: [design] })
  assert.deepEqual(line.filter(option => option.label === 'Design').map(option => option.id), ['html-design:inline:design'])
  assert.equal(options({ pluginActions: [] }).some(option => option.label === 'Design'), false)
})

test('each action maps to an existing read-only inline action', () => {
  assert.deepEqual(verbRequest('polish', 'paragraph', ''), { action: 'polish', instruction: '' })
  assert.deepEqual(verbRequest('grammar', 'selection', ''), { action: 'grammar', instruction: '' })
  assert.deepEqual(verbRequest('ask', 'selection', ' shorter '), { action: 'rewrite', instruction: 'shorter' })
  assert.equal(verbRequest('translate', 'paragraph', '').action, 'translate')
  assert.equal(verbRequest('continue', 'paragraph', '').action, 'continue')
  assert.equal(verbRequest('continue', 'line', '').action, 'insert')
  assert.equal(verbRequest('draft', 'line', 'a note').action, 'insert')
  assert.equal(verbRequest('insert', 'paragraph', 'a note').action, 'insert')
  assert.deepEqual(verbRequest('image', 'line', ' a reef '), { action: 'imagine', instruction: 'a reef' })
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
  assert.equal(jobLabel('Ask', ' shorter '), 'Ask · “shorter”')
  assert.equal(jobLabel('Polish', ''), 'Polish')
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
  // Focusable text containers use a soft fill for keyboard focus.
  assert.match(editor, /\.writing-preview:is\(:focus, :focus-visible\) \{ outline: none; \}/)
  assert.match(editor, /\.writing-body :global\(\.writing-append:is\(:focus, :focus-visible\)\) \{ outline: none; \}/)
  assert.match(editor, /\.change:is\(:focus, :focus-visible\) \{ outline: none; \}/)
  assert.match(editor, /\.writing-preview:focus-visible \{[^}]*background: var\(--accent-tint\);/)
  assert.doesNotMatch(editor, /background: linear-gradient\(var\(--accent[^;]+2px 100%/)
  assert.doesNotMatch(editor, /class="[^"]*(?:writing-target|target-text)[^"]*"[^>]*tabindex/, 'the text under a slip never takes focus')
  // Fields inside the slip show focus on their container, and the slip itself is never focusable.
  assert.match(slip, /\.ask > :global\(input:is\(:focus, :focus-visible, :hover\)\) \{ outline: none; border: 0; box-shadow: none; \}/)
  assert.match(slip, /\.proposed > :global\(textarea:is\(:focus, :focus-visible, :hover\)\) \{ outline: none; border: 0; box-shadow: none; \}/)
  assert.doesNotMatch(slip, /<section class="inline-slip"[^>]*tabindex/)
  assert.doesNotMatch(slip, /contenteditable/)
  // The field's container shows focus with a soft fill.
  assert.match(slip, /\.ask \{[^}]*border-block-end: 1px solid var\(--line\);/)
  assert.match(slip, /\.ask:focus-within \{ background: var\(--hover\); \}/)
})

test('margin marks stay out of print, follow the page direction and use no dots', () => {
  const editor = read('../src/lib/editor/ThaanaEditor.svelte')
  const slip = read('../src/lib/editor/InlineSlip.svelte')
  assert.match(editor, /@media print \{ \.writing-body :global\(\.margin-mark\), \.ai-glow::before, \.ai-glow::after \{ display: none; \} \}/)
  assert.match(slip, /@media print \{\s*\.inline-slip \{ display: none; \}/)
  assert.match(editor, /\.writing-body :global\(\.margin-mark\) \{[^}]*inset-inline-start: -20px;/)
  assert.match(editor, /<Button\b[^>]*class=\{\['margin-mark',[^>]*tabindex=\{-1\}/)
  assert.match(editor, /:global\(\.margin-mark\) \{[^}]*opacity: 0;/)
  assert.match(editor, /:hover > :global\(\.margin-mark:enabled\),/)
  assert.match(editor, /:focus-within > :global\(\.margin-mark:enabled\) \{ opacity: 1;/)
  assert.doesNotMatch(editor, /\.margin-mark\.selected[^{}]*\{[^}]*opacity: 1;/, 'a previous selection must not leave a second pen visible')
  for (const source of [editor, slip]) {
    assert.doesNotMatch(source, /border-radius: 50%|class="[^"]*\bdot\b/, 'state is never a coloured dot')
  }
  assert.match(slip, /<div class="slip-body" lang="en" dir="ltr">/)
  assert.match(slip, /<Input bind:value=\{query\}[^>]*dir="auto"/)
  assert.match(slip, /<Textarea bind:value=\{proposed\} dir="auto"/)
})

test('labels stay within three words', () => {
  const slip = read('../src/lib/editor/InlineSlip.svelte')
  const labels = [...Object.values(verbLabels), 'Again: Polish', 'To English', 'Try Claude Code', 'Try Antigravity']
  for (const match of slip.matchAll(/>([A-Za-z][A-Za-z ]*)<\/Button>/g)) labels.push(match[1])
  assert.ok(labels.includes('Ask again') && labels.includes('Edit request'))
  for (const label of labels) assert.ok(shortLabel(label), label + ' is longer than three words')
})

// The comparison as it was before unchanged words at both ends were set aside:
// the whole of both texts goes through the table.
function diffWholeText(before, after) {
  const a = before.match(/\s+|\S+/g) ?? []
  const b = after.match(/\s+|\S+/g) ?? []
  if (before === after) return before ? [{ text: before }] : []
  const width = b.length + 1
  const table = new Uint32Array((a.length + 1) * width)
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      table[i * width + j] = a[i] === b[j] ? table[(i + 1) * width + j + 1] + 1
        : Math.max(table[(i + 1) * width + j], table[i * width + j + 1])
    }
  }
  const raw = []
  const push = (text, del, ins) => {
    const last = raw.at(-1)
    if (text) {
      if (last && !('del' in last)) last.text += text
      else raw.push({ text })
    } else if (last && 'del' in last) { last.del += del; last.ins += ins }
    else raw.push({ del, ins })
  }
  let i = 0, j = 0
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) { push(a[i], '', ''); i++; j++ }
    else if (j < b.length && (i === a.length || table[i * width + j + 1] >= table[(i + 1) * width + j])) { push('', '', b[j]); j++ }
    else { push('', a[i], ''); i++ }
  }
  const words = text => text.trim() ? text.trim().split(/\s+/).length : 0
  const joined = []
  for (let index = 0; index < raw.length; index++) {
    const segment = raw[index], previous = joined.at(-1), next = raw[index + 1]
    const change = item => !!item && 'del' in item
    const sameKind = change(previous) && change(next) && ((!previous.ins && !next.ins) || (!previous.del && !next.del))
    if (!change(segment) && (!segment.text.trim() || (sameKind && words(segment.text) === 1)) && change(previous) && change(next)) {
      previous.del += segment.text + next.del
      previous.ins += segment.text + next.ins
      index++
    } else joined.push({ ...segment })
  }
  return joined
}

const both = segments => [
  resultText(segments, segments.filter(item => 'del' in item).map(() => false)),
  resultText(segments, segments.filter(item => 'del' in item).map(() => true)),
]
const english = count => Array.from({ length: count }, (_, i) => `word${i % 97}`).join(' ') + '.'
const dhivehi = count => Array.from({ length: count }, (_, i) => ['ދިވެހި', 'ބަހުން', 'ލިޔެފައިވާ', 'ވާހަކަ', 'ފެރީ', 'މާލެ', 'ރަށް'][i % 7] + (i % 13 ? '' : '،')).join(' ') + '.'

test('unchanged words at both ends are set aside and the diff stays exact', () => {
  const cases = [
    ['The ferry leaves at seven.', 'The ferry departs at seven sharp.'],
    ['One line.', 'One line. And another.'],
    ['a b a', 'a'], ['a', 'a b a'], ['x a', 'a x a'], ['a b', 'a c a b'], ['a a a', 'a a'], ['a b c', 'c b a'],
    ['', 'new text'], ['old text', ''], ['same  spacing', 'same spacing'], [' lead', 'lead '],
    ['މާލެއަށް ފެރީ ފުރަނީ ހަތެއް ޖަހާއިރު.', 'މާލެއަށް ލޯންޗު ފުރަނީ އަށެއް ޖަހާއިރު.'],
    ['Line one\n\nLine two', 'Line one\n\nLine 2\n\nLine three'],
  ]
  // A seeded generator: sentences over a small vocabulary, so alignment ties are common.
  let seed = 7
  const random = max => (seed = (seed * 1103515245 + 12345) & 0x7fffffff) % max
  const vocabulary = ['a', 'b', 'c', 'the', 'ފެރީ', 'މާލެ', 'x.', 'and']
  const sentence = () => Array.from({ length: random(12) }, () => vocabulary[random(vocabulary.length)]).join(random(5) ? ' ' : '  ')
  for (let i = 0; i < 1500; i++) {
    const shared = sentence(), end = sentence()
    cases.push([[shared, sentence(), end].join(' '), [shared, sentence(), end].join(' ')])
    cases.push([sentence(), sentence()])
  }
  let same = 0
  for (const [before, after] of cases) {
    const segments = diffWords(before, after)
    assert.deepEqual(both(segments), [before, after], JSON.stringify([before, after]))
    const whole = diffWholeText(before, after)
    assert.equal(changeCount(segments) <= changeCount(whole) + 1, true, JSON.stringify([before, after]))
    if (JSON.stringify(segments) === JSON.stringify(whole)) same++
    for (const segment of segments) {
      assert.ok('del' in segment ? segment.del || segment.ins : segment.text, 'no empty segment')
    }
  }
  assert.deepEqual(diffWords(cases[0][0], cases[0][1]), diffWholeText(cases[0][0], cases[0][1]))
  // Where two alignments are equally short, the one drawn can differ. On this
  // vocabulary, built to tie often, most diffs are still the very same.
  assert.ok(same / cases.length > 0.8, `${same} of ${cases.length} diffs are the same as comparing the whole text`)
  for (const [before, after] of cases.slice(0, 14)) {
    assert.equal(changeCount(diffWords(before, after)), changeCount(diffWholeText(before, after)), JSON.stringify([before, after]))
  }
})

test('a small edit in a very long text is still shown word by word', () => {
  for (const [name, make, from, to] of [
    ['English', english, 'word50 word51', 'word50 changed word51'],
    ['Dhivehi', dhivehi, 'ފެރީ މާލެ ރަށް ދިވެހި', 'ފެރީ ހުޅުމާލެ ރަށް ދިވެހި'],
  ]) {
    const before = make(6000)
    assert.ok(before.match(/\S+/g).length > 2000)
    const at = before.indexOf(from, Math.floor(before.length / 2))
    assert.ok(at > 0, name)
    const after = before.slice(0, at) + to + before.slice(at + from.length)
    // Comparing the whole of both texts is past the size the table allows.
    assert.ok((before.match(/\s+|\S+/g).length) ** 2 > 4_000_000)
    const started = performance.now()
    const segments = diffWords(before, after)
    const took = performance.now() - started
    assert.deepEqual(both(segments), [before, after], name)
    assert.equal(changeCount(segments), 1, name + ': one change, not the whole text')
    assert.equal(segments.length, 3, name)
    const change = segments.find(item => 'del' in item)
    assert.ok(change.ins.length < 40 && change.del.length < 40, `${name}: the change is the edited words: ${JSON.stringify(change)}`)
    assert.equal(mostlyRewritten(segments), false)
    // A bound on the work, not a benchmark: comparing the whole of both
    // texts takes far longer, and a loaded CI runner must still pass.
    assert.ok(took < 2000, `${name}: ${took.toFixed(1)} ms`)
  }
  // Two edits some way apart: the stretch between them is compared, the ends are not.
  const words = english(6000).split(' ')
  const edited = [...words]
  edited[3000] = 'first'
  edited[3400] = 'second'
  const segments = diffWords(words.join(' '), edited.join(' '))
  assert.deepEqual(both(segments), [words.join(' '), edited.join(' ')])
  assert.deepEqual(segments.filter(item => 'del' in item), [{ del: words[3000], ins: 'first' }, { del: words[3400], ins: 'second' }])
  // Edits too far apart for the table fall back to one change between them, with the ends left alone.
  edited[5900] = 'third'
  const coarse = diffWords(words.join(' '), edited.join(' '))
  assert.deepEqual(both(coarse), [words.join(' '), edited.join(' ')])
  assert.equal(changeCount(coarse), 1)
  assert.equal(coarse[0].text, words.slice(0, 3000).join(' ') + ' ')
  assert.equal(coarse[2].text, ' ' + words.slice(5901).join(' '))
})

test('pure insertions, pure deletions and full rewrites in long text', () => {
  const text = dhivehi(5000)
  const middle = text.indexOf(' ', Math.floor(text.length / 2))
  const added = ' އިތުރު ބަހެއް and two words'
  const inserted = diffWords(text, text.slice(0, middle) + added + text.slice(middle))
  assert.deepEqual(both(inserted), [text, text.slice(0, middle) + added + text.slice(middle)])
  assert.equal(changeCount(inserted), 1)
  const insertion = inserted.find(item => 'del' in item)
  assert.equal(insertion.del, '')
  assert.equal(insertion.ins.trim(), added.trim())

  const cut = text.indexOf(' ', middle + 200)
  const deleted = diffWords(text, text.slice(0, middle) + text.slice(cut))
  assert.deepEqual(both(deleted), [text, text.slice(0, middle) + text.slice(cut)])
  assert.equal(changeCount(deleted), 1)
  assert.equal(deleted.find(item => 'del' in item).ins, '')

  assert.deepEqual(diffWords(text, text + ' More.'), [{ text }, { del: '', ins: ' More.' }])
  assert.deepEqual(diffWords('Start. ' + text, text), [{ del: 'Start. ', ins: '' }, { text }])
  assert.deepEqual(diffWords('', text), [{ del: '', ins: text }])
  assert.deepEqual(diffWords(text, ''), [{ del: text, ins: '' }])
  assert.deepEqual(diffWords(text, text), [{ text }])

  // Nothing in common: a long full rewrite stays one change and reads as a rewrite.
  const other = english(5000)
  const rewritten = diffWords(text, other)
  assert.deepEqual(both(rewritten), [text, other])
  assert.equal(changeCount(rewritten), 1)
  assert.equal(mostlyRewritten(rewritten), true)
  // A rewrite that keeps only its first and last words keeps them out of the change.
  const framed = diffWords('Opening ' + text + ' closing', 'Opening ' + other + ' closing')
  assert.deepEqual(both(framed), ['Opening ' + text + ' closing', 'Opening ' + other + ' closing'])
  assert.deepEqual(framed[0], { text: 'Opening ' })
  assert.deepEqual(framed.at(-1), { text: ' closing' })
  assert.equal(mostlyRewritten(framed), true)
  // A short full rewrite goes through the table as before.
  assert.deepEqual(diffWords('The ferry leaves.', 'ފެރީ ފުރަނީ.'), diffWholeText('The ferry leaves.', 'ފެރީ ފުރަނީ.'))
})

test('the slip is one compact bar per state and closes itself', () => {
  const slip = read('../src/lib/editor/InlineSlip.svelte')
  const store = read('../src/lib/stores/editor.svelte.ts')
  const editor = read('../src/lib/editor/ThaanaEditor.svelte')
  // Ask: scope chip, field, model trigger and one close in a single row, with no register dial or key-hint footer.
  assert.match(slip, /<div class="ask">\s*<span class="chip scope">[^]*?<Input bind:value=\{query\}[^]*?<ModelPicker variant="slip"[^]*?\{@render close\('Close'\)\}\s*<\/div>/)
  assert.doesNotMatch(slip, /class="dial"|registers|Register<|class="keys"|<kbd|class="row head"|class="row foot"/)
  // Thinking: a thin progress line over one strip with the provider, a live status, a call count and Stop.
  assert.match(slip, /<div class="bar" aria-hidden="true"><\/div>\s*<div class="row strip">[^]*?<ProviderIcon[^]*?class="status" role="log"[^]*?calls\.length[^]*?\{t\('stop'\)\}/)
  assert.doesNotMatch(slip, /class="log"|class="calls"/)
  // Review and preview share one bar: a kept chip, Apply, Retry, the adjust field and a single close.
  assert.match(slip, /\{@render bar\(kept \+ '\/' \+ review\.kept\.length \+ ' kept'\)\}/)
  assert.match(slip, /\{@render bar\(previewNote\)\}/)
  assert.equal(slip.match(/\{#snippet bar\(/g).length, 1)
  assert.doesNotMatch(slip, /Click a change in the text|Nothing was changed|t\('discard'\)|>Done</)
  // An accepted apply closes at once, for AI results and for a plugin's own.
  assert.match(slip, /if \(!applied\) return fail\('Not applied'[^]*?onclose\(true, true\)/)
  assert.match(slip, /async function applyLocal[^]*?if \(!disposed\) onclose\(true, true\)/)
  assert.match(slip, /if \(!text\.trim\(\)\) return onclose\(false, true\)/)
  // "No changes suggested" clears itself instead of stranding a bar.
  assert.match(slip, /if \(mode !== 'none'\) return\s*const timer = setTimeout\(\(\) => \{ if \(!disposed\) onclose\(false, true\) \}, 1800\)/)
  // A same-text version bump during a run is adopted, so the apply is not blocked by a false conflict.
  assert.match(store, /if \(remote && this\.inlinePaused && !this\.conflict && !documentChanged\(remote\.document, base\.document\)\) \{\s*this\.accept\(remote, base\)\s*return/)
  // Closing clears the slip state first and resumes autosave.
  assert.match(editor, /async function closeSlip[^]*?dropSlip\(\)[^]*?documentEditor\.resumeAfterInline\(\)[^]*?if \(!refocus \|\| slip\) return/)
})
