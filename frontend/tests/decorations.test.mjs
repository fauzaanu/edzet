// Plugin decorations stay on their words while the document is edited
// (src/lib/editor/decorations.ts). Offsets are UTF-16 units in logical order,
// so the same rules hold for Thaana and other right-to-left text.
// Run with: npm test
import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  alignSourceToText, anchorRange, DecorationStore, diffEdit, fenceSource, locateInNodes, remapRange, remapRanges,
  renderedOffsets, replaceFenceSource, resolveAnchor, sourceOffset,
} from '../src/lib/editor/decorations.ts'

/** Applies an edit to a body and moves a range with it, returning the words the range now covers. */
function follow(before, after, range) {
  const edit = diffEdit(before, after)
  const moved = remapRange(range, edit.start, edit.oldEnd, edit.newEnd)
  return moved ? after.slice(moved.start, moved.end) : null
}

const at = (text, word) => ({ start: text.indexOf(word), end: text.indexOf(word) + word.length })

test('diffEdit finds the one edit between two bodies', () => {
  assert.equal(diffEdit('same', 'same'), null)
  assert.deepEqual(diffEdit('one two', 'one big two'), { start: 4, oldEnd: 4, newEnd: 8 })
  assert.deepEqual(diffEdit('one big two', 'one two'), { start: 4, oldEnd: 8, newEnd: 4 })
  assert.deepEqual(diffEdit('', 'new'), { start: 0, oldEnd: 0, newEnd: 3 })
  assert.deepEqual(diffEdit('gone', ''), { start: 0, oldEnd: 4, newEnd: 0 })
  // Repeated letters: the edit is still one stretch, wherever the diff puts it.
  const edit = diffEdit('aaa', 'aaaa')
  assert.equal(edit.newEnd - edit.oldEnd, 1)
  assert.equal(edit.start, edit.oldEnd)
})

test('diffEdit never splits a surrogate pair', () => {
  // The two emoji share their high surrogate.
  const edit = diffEdit('a😀b', 'a😁b')
  assert.deepEqual(edit, { start: 1, oldEnd: 3, newEnd: 3 })
  const inserted = diffEdit('😀', '😀😀')
  assert.equal(inserted.start % 2, 0)
  assert.equal(inserted.oldEnd % 2, 0)
})

test('insertions before, after, at the edges and inside a range', () => {
  const body = 'The quick brown fox'
  const range = at(body, 'quick')
  assert.equal(follow(body, 'Oh! The quick brown fox', range), 'quick', 'text typed before shifts the range')
  assert.equal(follow(body, 'The quick brown fox jumps', range), 'quick', 'text typed after leaves it alone')
  assert.equal(follow(body, 'The very quick brown fox', range), 'quick', 'text typed at its start stays outside')
  assert.equal(follow(body, 'The quickest brown fox', range), 'quick', 'text typed at its end stays outside')
  assert.equal(follow(body, 'The quiiick brown fox', range), 'quiiick', 'text typed inside grows it')
  // A range before the edit keeps its identity, so nothing rerenders for it.
  const untouched = remapRange(range, 15, 15, 20)
  assert.equal(untouched, range)
})

test('deletions shift, shrink, clip or remove a range', () => {
  const body = 'The quick brown fox jumps'
  const range = at(body, 'brown fox')
  assert.equal(follow(body, 'quick brown fox jumps', range), 'brown fox', 'deleting before shifts it')
  assert.equal(follow(body, 'The quick brown fox', range), 'brown fox', 'deleting after leaves it')
  assert.equal(follow(body, 'The quick bn fox jumps', range), 'bn fox', 'deleting inside shrinks it')
  assert.equal(follow(body, 'The quiwn fox jumps', range), 'wn fox', 'deleting across its start clips the head')
  assert.equal(follow(body, 'The quick brownmps', range), 'brown', 'deleting across its end clips the tail')
  assert.equal(follow(body, 'The quick  jumps', range), null, 'deleting all of it removes it')
  assert.equal(follow(body, 'The jumps', range), null, 'deleting around it removes it')
  assert.equal(follow(body, 'The quick red hen jumps', range), null, 'replacing all of it removes it')
})

test('a caret decoration moves with the text and goes when its place is replaced', () => {
  const caret = { start: 10, end: 10 }
  assert.deepEqual(remapRange(caret, 0, 0, 4), { start: 14, end: 14 })
  assert.equal(remapRange(caret, 12, 12, 20), caret)
  assert.equal(remapRange(caret, 10, 10, 13), caret, 'text typed at the caret goes after it')
  assert.equal(remapRange(caret, 8, 12, 9), null)
})

test('multi-line edits keep ranges in later paragraphs on their words', () => {
  const body = '# Title\n\nFirst paragraph here.\n\nSecond paragraph with a typo.\n\n- item one\n- item two'
  const typo = at(body, 'typo')
  const item = at(body, 'item two')
  // Two new paragraphs go in above.
  const more = body.replace('First paragraph here.', 'First paragraph here.\n\nAn added paragraph.\n\nAnd another\nover two lines.')
  assert.equal(follow(body, more, typo), 'typo')
  assert.equal(follow(body, more, item), 'item two')
  // A whole paragraph, with its blank lines, is cut.
  const less = body.replace('First paragraph here.\n\n', '')
  assert.equal(follow(body, less, typo), 'typo')
  assert.equal(follow(body, less, item), 'item two')
  // A paste replaces lines that hold one of the ranges and not the other.
  const pasted = body.replace('Second paragraph with a typo.\n\n- item one', 'Rewritten.\n\nAcross lines.\n\n- item 1')
  assert.equal(follow(body, pasted, typo), null)
  assert.equal(follow(body, pasted, item), 'item two')
})

test('Thaana text: insertions, deletions and multi-line edits keep every range on its word', () => {
  const body = 'ދިވެހި ބަހުން ލިޔާ ލިޔުން\n\nދެވަނަ ޕެރެގްރާފް މިއީ ކުށެއް އޮތް ބަހެކެވެ.\n\n- އެއްވަނަ\n- ދެވަނަ'
  const word = at(body, 'ކުށެއް')
  const last = { start: body.lastIndexOf('ދެވަނަ'), end: body.length }
  assert.equal(body.slice(word.start, word.end), 'ކުށެއް')

  // Typing a word, with its vowel marks, in the first line.
  const typed = body.replace('ބަހުން', 'ބަހުން ރީތިކޮށް')
  assert.equal(follow(body, typed, word), 'ކުށެއް')
  assert.equal(follow(body, typed, last), 'ދެވަނަ')

  // Deleting a word before it on the same line, and a vowel mark inside another word.
  assert.equal(follow(body, body.replace('ޕެރެގްރާފް ', ''), word), 'ކުށެއް')
  assert.equal(follow(body, body.replace('ލިޔާ', 'ލިޔ'), word), 'ކުށެއް')

  // Typing inside the decorated word grows the range with it.
  assert.equal(follow(body, body.replace('ކުށެއް', 'ކުށްތަކެއް'), { start: word.start - 1, end: word.end + 1 }), ' ކުށްތަކެއް ')

  // A new paragraph of mixed Thaana and English above, over several lines.
  const mixed = body.replace('\n\nދެވަނަ', '\n\nMixed ދިވެހި and English\non two lines.\n\nދެވަނަ')
  assert.equal(follow(body, mixed, word), 'ކުށެއް')
  assert.equal(follow(body, mixed, last), 'ދެވަނަ')

  // The paragraph holding the word is deleted: the range goes, the list item stays.
  const cut = body.replace('ދެވަނަ ޕެރެގްރާފް މިއީ ކުށެއް އޮތް ބަހެކެވެ.\n\n', '')
  assert.equal(follow(body, cut, word), null)
  assert.equal(follow(body, cut, last), 'ދެވަނަ')

  // A quick fix applied to the moved range replaces exactly the word.
  const edit = diffEdit(body, typed)
  const moved = remapRange(word, edit.start, edit.oldEnd, edit.newEnd)
  const fixed = typed.slice(0, moved.start) + 'ކުށެއްނެތް' + typed.slice(moved.end)
  assert.equal(fixed, typed.replace('ކުށެއް', 'ކުށެއްނެތް'))
})

test('remapRanges drops removed ranges and keeps the list when nothing moved', () => {
  const ranges = [{ start: 0, end: 3, message: 'a' }, { start: 10, end: 14, message: 'b' }, { start: 20, end: 25, message: 'c' }]
  assert.equal(remapRanges(ranges, null), ranges)
  assert.equal(remapRanges(ranges, { start: 30, oldEnd: 30, newEnd: 35 }), ranges)
  const moved = remapRanges(ranges, { start: 8, oldEnd: 16, newEnd: 9 })
  assert.deepEqual(moved, [{ start: 0, end: 3, message: 'a' }, { start: 13, end: 18, message: 'c' }])
  assert.equal(moved[0], ranges[0])
})

test('the store moves every group across a run of edits until a plugin recomputes', () => {
  const store = new DecorationStore()
  let body = 'ދިވެހި spelling mistke here.\n\nAnother mistke.'
  const marks = text => [...text.matchAll(/mistke/g)].map(match => ({ start: match.index, end: match.index + 6 }))
  store.set('spell', marks(body))
  store.set('style', [{ start: 0, end: 6 }, { start: -1, end: 2 }, { start: 4, end: 3 }])
  assert.equal(store.get('style').length, 1, 'ranges that are not valid are not kept')

  const edits = [
    text => 'ފުރަތަމަ ލައިން\n\n' + text,
    text => text.replace('spelling ', ''),
    text => text.replace('here.', 'here,\nover two\nlines.'),
    text => text.replace('ދިވެހި ', 'ދިވެހި ބަސް '),
  ]
  for (const edit of edits) {
    const next = edit(body)
    assert.equal(store.change(body, next), true)
    body = next
    assert.deepEqual(store.get('spell'), marks(body), 'every mark is on its word after: ' + JSON.stringify(body))
    const [style] = store.get('style')
    assert.equal(body.slice(style.start, style.end), 'ދިވެހި')
  }
  assert.equal(store.change(body, body), false)
  assert.equal(store.all().length, 3)

  // Typing the missing letter keeps the mark on the word until the plugin
  // checks again; replacing the whole word, as a quick fix does, removes it.
  const typed = body.replace('mistke', 'mistake')
  store.change(body, typed)
  const [first, second] = store.get('spell')
  assert.equal(typed.slice(first.start, first.end), 'mistake')
  assert.equal(typed.slice(second.start, second.end), 'mistke')
  assert.equal(store.edit({ start: second.start, oldEnd: second.end, newEnd: second.start + 'mistake'.length }), true)
  assert.deepEqual(store.get('spell'), [first])
  store.set('spell', [])
  assert.deepEqual(store.get('spell'), [])
  store.clear('style')
  assert.deepEqual(store.all(), [])
})

test('a range anchored to its block is found again after the document was rearranged', () => {
  const blocks = text => [...text.matchAll(/[^\n]+/g)].map(match => ({ start: match.index, end: match.index + match[0].length, text: match[0] }))
  const body = 'ފުރަތަމަ ޕެރެގްރާފް\n\nSecond one with a mark\n\nThird'
  const anchor = anchorRange(at(body, 'mark'), blocks(body))
  assert.deepEqual(anchor, { blockText: 'Second one with a mark', offset: 18, length: 4 })
  const moved = 'Third\n\nSecond one with a mark\n\nފުރަތަމަ ޕެރެގްރާފް'
  const found = resolveAnchor(anchor, blocks(moved))
  assert.equal(moved.slice(found.start, found.end), 'mark')
  assert.equal(resolveAnchor(anchor, blocks('Second one, edited')), null)
  assert.equal(anchorRange({ start: 999, end: 1000 }, blocks(body)), null)
})

test('source offsets map onto the rendered text exactly, past Markdown syntax', () => {
  const cases = [
    ['Some **bold** and *italic* text', 'Some bold and italic text', 'bold'],
    ['Some **bold** and *italic* text', 'Some bold and italic text', 'italic'],
    ['## ދިވެހި ސުރުޚީ', 'ދިވެހި ސުރުޚީ', 'ސުރުޚީ'],
    ['a [link text](https://example.com) here', 'a link text here', 'here'],
    ['މިއީ **ބޯ** ލިޔުމެއް `code` އާއެކު', 'މިއީ ބޯ ލިޔުމެއް code އާއެކު', 'ލިޔުމެއް'],
    ['- first item\n- second item', '\nfirst item\nsecond item\n', 'second'],
    ['the same word and the same word', 'the same word and the same word', 'word'],
  ]
  for (const [source, text, word] of cases) {
    const alignment = alignSourceToText(source, text)
    // The last occurrence in the source must map to the last one in the text.
    const from = source.lastIndexOf(word)
    const found = renderedOffsets(alignment, source, text, from, from + word.length)
    assert.ok(found, word + ' in ' + source)
    assert.equal(text.slice(found.start, found.end), word)
    assert.equal(found.start, text.lastIndexOf(word))
    assert.equal(sourceOffset(alignment, found.start), from, 'and back again')
  }
  // A range that covers syntax on both sides maps to the words inside it.
  const source = 'Some **bold** text'
  const text = 'Some bold text'
  const whole = renderedOffsets(alignSourceToText(source, text), source, text, 5, 13)
  assert.equal(text.slice(whole.start, whole.end), 'bold')
  // Only syntax, or text the renderer did not produce: no range.
  assert.equal(renderedOffsets(alignSourceToText(source, text), source, text, 5, 7), null)
  assert.equal(renderedOffsets(alignSourceToText('```chart\na,b\n```', 'A chart'), '```chart\na,b\n```', 'A chart', 9, 12), null)
})

test('a text offset lands in the right node, and a range end stays in the earlier node', () => {
  const lengths = [5, 0, 4, 3]
  assert.deepEqual(locateInNodes(lengths, 0), { node: 0, offset: 0 })
  assert.deepEqual(locateInNodes(lengths, 4), { node: 0, offset: 4 })
  assert.deepEqual(locateInNodes(lengths, 5), { node: 2, offset: 0 })
  assert.deepEqual(locateInNodes(lengths, 5, true), { node: 0, offset: 5 })
  assert.deepEqual(locateInNodes(lengths, 12, true), { node: 3, offset: 3 })
  assert.equal(locateInNodes(lengths, 12), null)
  assert.equal(locateInNodes([], 0), null)
})

test('the source of a fenced block is read and replaced without touching its fence', () => {
  const raw = '```chart\nދިވެހި,10\nEnglish,4\n```'
  assert.deepEqual(fenceSource(raw), { start: 9, end: raw.length - 4, source: 'ދިވެހި,10\nEnglish,4' })
  assert.equal(replaceFenceSource(raw, 'ދިވެހި,11\nEnglish,4\n'), '```chart\nދިވެހި,11\nEnglish,4\n```')
  assert.equal(replaceFenceSource('~~~~ note\nold\n~~~~\n', 'new\r\nlines'), '~~~~ note\nnew\nlines\n~~~~\n')
  assert.equal(replaceFenceSource('```chart\n```', 'a,1'), '```chart\na,1\n```')
  assert.equal(replaceFenceSource(raw, ''), '```chart\n```')
  assert.equal(replaceFenceSource('```chart\nunclosed', 'x'), '```chart\nx\n```')
  // A line that would close the fence early is refused, as is text that is no fence.
  assert.equal(replaceFenceSource(raw, 'a\n```\nb'), null)
  assert.equal(replaceFenceSource('a paragraph', 'x'), null)
  assert.equal(fenceSource('a paragraph'), null)
  // A longer fence may hold a shorter one.
  assert.equal(replaceFenceSource('````md\nold\n````', '```js\n1\n```'), '````md\n```js\n1\n```\n````')
})
