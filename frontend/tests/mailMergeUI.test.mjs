// Headless checks for Mail Merge UI wiring, editor authoring UX, and UI.md invariants.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { actionOptions } from '../src/lib/editor/inlineActions.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

const languages = [{ name: 'English', native: 'English' }, { name: 'Dhivehi', native: 'ދިވެހި' }]
const blocks = [{ token: 'h1', label: 'Heading 1' }]

test('Make Dynamic Field is offered in inline actions only on text selections', () => {
  const selection = actionOptions({
    query: '',
    kind: 'selection',
    text: 'Ahmed Ali',
    last: null,
    design: false,
    image: false,
    languages,
    blocks,
  })
  const item = selection.find(opt => opt.id === 'make-merge-field')
  assert.ok(item, 'selection offers make-merge-field')
  assert.equal(item.kind, 'merge-field')
  assert.equal(item.label, 'Make Dynamic Field')
  assert.equal(item.hint, 'Turn selection into {{field}}')

  // Filtering matches label and "merge" keywords, not unrelated queries.
  assert.ok(
    actionOptions({ query: 'dynamic', kind: 'selection', text: 'Ahmed Ali', last: null, design: false, image: false, languages, blocks })
      .some(opt => opt.id === 'make-merge-field'),
  )
  assert.ok(
    actionOptions({ query: 'merge', kind: 'selection', text: 'Ahmed Ali', last: null, design: false, image: false, languages, blocks })
      .some(opt => opt.id === 'make-merge-field'),
  )
  assert.equal(
    actionOptions({ query: 'gra', kind: 'selection', text: 'Ahmed Ali', last: null, design: false, image: false, languages, blocks })
      .some(opt => opt.id === 'make-merge-field'),
    false,
  )

  // Paragraph and empty-line scopes do not offer it.
  assert.equal(
    actionOptions({ query: '', kind: 'paragraph', text: 'A whole paragraph.', last: null, design: false, image: false, languages, blocks })
      .some(opt => opt.id === 'make-merge-field'),
    false,
  )
  assert.equal(
    actionOptions({ query: '', kind: 'line', text: '', last: null, design: false, image: false, languages, blocks })
      .some(opt => opt.id === 'make-merge-field'),
    false,
  )
})

test('MailMerge modal and export wiring follow UI.md and safety invariants', () => {
  const modal = read('../src/lib/modals/MailMerge.svelte')
  const app = read('../src/App.svelte')
  const masthead = read('../src/lib/components/Masthead.svelte')
  const exportsApi = read('../src/lib/api/exports.ts')

  // Zero disclosure chevrons or status dots.
  assert.doesNotMatch(modal, /[▸▼]/, 'no Unicode disclosure chevrons in MailMerge.svelte')
  assert.doesNotMatch(modal, /border-radius:\s*50%|class="[^"]*\bdot\b/, 'no coloured status dots')

  // Sandboxed preview iframe and dir="auto" on user-entered fields/values.
  assert.match(modal, /<iframe[\s\S]*?sandbox=""[\s\S]*?srcdoc=\{preview\.html\}/)
  assert.match(modal, /lang="en" dir="ltr"/)
  assert.match(modal, /dir="auto"/)

  // HTML Design PDF format is gated behind htmlDesign.enabled.
  assert.match(modal, /htmlDesign\.enabled[\s\S]*?ExportFormat\.ExportHTMLPDF/)

  // Lazy-loaded in App.svelte, gated to documents (not presentations or spreadsheets).
  assert.match(app, /mailmerge:\s*lazy\(\(\)\s*=>\s*import\('\.\/lib\/modals\/MailMerge\.svelte'\)\)/)
  assert.match(app, /panel === 'mailmerge' && editor\.draft && !isPresentation && !isSpreadsheet/)
  assert.match(masthead, /showMailMerge=\{active && !deck && !sheet && !!onmailmerge\}/)
  assert.match(masthead, /async function openMailMerge[\s\S]*?await editor\.flush\(\)/)

  // Typed API wrappers & progress event helper exist.
  for (const fn of [
    'inspectMailMerge',
    'previewMailMergeRecord',
    'configureMailMerge',
    'convertToMergeFields',
    'pickMailMergeSource',
    'exportMailMerge',
    'onMailMergeProgress',
  ]) {
    assert.ok(exportsApi.includes(fn), `exports.ts exports ${fn}`)
  }
})

test('Editor authoring wires Make Dynamic Field and {{ autocomplete cleanly', () => {
  const slip = read('../src/lib/editor/InlineSlip.svelte')
  const editor = read('../src/lib/editor/ThaanaEditor.svelte')

  assert.match(slip, /suggestFieldOptions\(target\.scope\.text, docDir\)/)
  assert.match(slip, /replaceSelectionWithMergeField\(/)
  assert.match(slip, /mode === 'merge-field'/)

  assert.match(editor, /detectMergeTrigger\(canvas\.value, caret\)/)
  assert.match(editor, /extractDraftMergeFields\(/)
  assert.match(editor, /applyMergeCompletion\(/)
  assert.match(editor, /inspectMailMerge\(\{ documentId: reqDoc \}\)/)
  assert.match(editor, /mergeSuggestKey\(event\)/)
})
