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

  // Presentations gate it OFF via allowMergeField: false even on selections.
  assert.equal(
    actionOptions({ query: '', kind: 'selection', text: 'Ahmed Ali', last: null, design: false, image: false, allowMergeField: false, languages, blocks })
      .some(opt => opt.id === 'make-merge-field'),
    false,
  )
  assert.equal(
    actionOptions({ query: 'merge', kind: 'selection', text: 'Ahmed Ali', last: null, design: false, image: false, allowMergeField: false, languages, blocks })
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
  const pres = read('../src/lib/presentations/PresentationWorkspace.svelte')

  assert.match(slip, /suggestFieldOptions\(target\.scope\.text, docDir\)/)
  assert.match(slip, /replaceSelectionWithMergeField\(/)
  assert.match(slip, /mode === 'merge-field'/)
  // B7: Make Dynamic Field records an undo snapshot via editor.applyChange and is gated off in Presentations.
  const applyMergeFn = slip.match(/function applyMergeField[\s\S]*?\n  \}/)
  assert.ok(applyMergeFn, 'applyMergeField function exists')
  assert.match(applyMergeFn[0], /editor\.applyChange\(\{ body: replaced\.text \}\)/)
  assert.doesNotMatch(applyMergeFn[0], /editor\.editDocument\(/)
  assert.match(pres, /<InlineSlip[\s\S]*?allowMergeField=\{false\}/)

  assert.match(editor, /detectMergeTrigger\(canvas\.value, caret\)/)
  assert.match(editor, /extractDraftMergeFields\(/)
  assert.match(editor, /applyMergeCompletion\(/)
  assert.match(editor, /inspectMailMerge\(\{ documentId: reqDoc \}\)/)
  assert.match(editor, /mergeSuggestKey\(event\)/)
  // B3: monotonic sequence counter replaces wedgable boundSheetFetching boolean & invalidates on version change.
  assert.doesNotMatch(editor, /\bboundSheetFetching\b/)
  assert.match(editor, /boundSheetSeq/)
  assert.match(editor, /documentVersion/)
  // B5: pointer/click/selection closes or refreshes mergeSuggest, and pickMergeSuggestion guards open.from > caret.
  assert.match(editor, /onpointerup=\{handleCanvasCaretMove\}/)
  assert.match(editor, /onclick=\{handleCanvasCaretMove\}/)
  assert.match(editor, /onselect=\{handleCanvasCaretMove\}/)
  assert.match(editor, /function pickMergeSuggestion[\s\S]*?open\.from < 0 \|\| open\.from > caret[\s\S]*?detectMergeTrigger\(canvas\.value, caret\)/)
})

test('MailMerge modal enforces footer error reachability, async safety, and export close guard', () => {
  const modal = read('../src/lib/modals/MailMerge.svelte')
  const modalHost = read('../src/lib/components/Modal.svelte')

  // B1: outputActionError renders inside the exportResult branch (not unreachable after it).
  const resultBranch = modal.match(/\{:else if exportResult\}([\s\S]*?)\{:else if exportError\}/)
  assert.ok(resultBranch, 'exportResult branch precedes exportError branch')
  assert.match(resultBranch[1], /\{#if outputActionError\}[\s\S]*?role="alert"[\s\S]*?\{outputActionError\}/)

  // B2: resilient onMount uses Promise.allSettled with disposed + userInteracted guards & avoids double-inspect.
  assert.match(modal, /Promise\.allSettled\(\[\s*inspectMailMerge\(\{ documentId \}\),\s*listSpreadsheets\(projectId\),/)
  assert.match(modal, /let disposed = false/)
  assert.match(modal, /let userInteracted = false/)
  assert.match(modal, /hasLoadedDataset/)

  // B4 & B10: cancelPending helper + dataset clear + previewSeq bump on empty/error inspect.
  assert.match(modal, /function cancelPending\(\)/)
  assert.match(modal, /function clearInspectionDataset\(\)/)
  for (const handler of [
    'switchSourceKind',
    'selectSpreadsheet',
    'pickExternalFile',
    'changeSheet',
    'changeFieldMapping',
    'changeFormat',
    'stepRecord',
  ]) {
    const fnMatch = modal.match(new RegExp(`(?:async )?function ${handler}\\b[\\s\\S]*?\\n  \\}`))
    assert.ok(fnMatch, `${handler} function exists`)
    assert.match(fnMatch[0], /cancelPending\(\)/, `${handler} calls cancelPending()`)
  }

  // B8 & B9: version never downgrades, configureMailMerge runs only after non-cancelled export, modal blocks close while exporting.
  assert.match(modal, /Math\.max\(currentVersion, ver\)/)
  const runExport = modal.match(/async function runExport\(\)([\s\S]*?)function outputActionPath/)
  assert.ok(runExport, 'runExport function exists')
  const exportPos = runExport[1].indexOf('exportMailMerge(')
  const cancelledPos = runExport[1].indexOf('if (result.cancelled)')
  const configurePos = runExport[1].indexOf('configureMailMerge(')
  assert.ok(exportPos > 0 && cancelledPos > exportPos && configurePos > cancelledPos,
    'configureMailMerge runs only after exportMailMerge succeeds and !result.cancelled')

  assert.match(modal, /modal\.closable = !exporting/)
  assert.match(modal, /disabled=\{exporting\} onclick=\{\(\) => \{ if \(!exporting\) onclose\?\.\(\) \}\}/)
  assert.match(modalHost, /const canClose = \$derived\(closable && host\.closable\)/)
  assert.match(modalHost, /oncancel=\{event => \{ event\.preventDefault\(\); if \(canClose\) onclose\(\) \}\}/)
  assert.match(modalHost, /disabled=\{!canClose\}/)
})
