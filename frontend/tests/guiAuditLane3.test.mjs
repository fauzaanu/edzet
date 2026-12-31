// Regression tests for GitHub issue #167 — Implementation Lane 3:
// Domain 3 (#1–#17) + Domain 1 #1 (ThaanaEditor unmount cleanup).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
const read = (rel) => readFileSync(new URL(rel, import.meta.url), 'utf8')

Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: { getItem: () => null, setItem: () => undefined, removeItem: () => undefined },
})

let server
let pageStylePatch
let staticPreview
let tableModel
let mergeFields
let docmodel
let renderSvelte
let SnapshotPreviewComponent

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    plugins: [],
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-lane3', import.meta.url)),
    optimizeDeps: { noDiscovery: true },
  })
  pageStylePatch = await server.ssrLoadModule('/src/lib/editor/pageStylePatch.ts')
  staticPreview = await server.ssrLoadModule('/src/lib/history/staticPreview.ts')
  tableModel = await server.ssrLoadModule('/src/lib/editor/tableModel.ts')
  mergeFields = await server.ssrLoadModule('/src/lib/editor/mergeFields.ts')
  docmodel = await server.ssrLoadModule('/src/lib/docmodel/index.ts')
  const svelteServer = await server.ssrLoadModule('svelte/server')
  renderSvelte = svelteServer.render
  SnapshotPreviewComponent = (await server.ssrLoadModule('/src/lib/components/SnapshotPreview.svelte')).default
})

after(async () => {
  await server?.close()
})

// ---------------------------------------------------------------------------
// Domain 1 #1: ThaanaEditor unmount clears stale Script Hygiene & outline state
// ---------------------------------------------------------------------------
test('D1#1: ThaanaEditor unmount clears dhivehi document issues, outline, and active overlays', () => {
  const src = read('../src/lib/editor/ThaanaEditor.svelte')
  const cleanupMatch = src.match(/onMount\(\(\) => \{[\s\S]*?return \(\) => \{([\s\S]*?)\n    \}\n  \}\)/)
  assert.ok(cleanupMatch, 'ThaanaEditor onMount cleanup found')
  const cleanup = cleanupMatch[1]
  assert.match(cleanup, /dhivehiCheckSeq\+\+/)
  assert.match(cleanup, /dhivehi\.clearDocumentIssues\(\)/)
  assert.match(cleanup, /lastOutlineEmitted = null/)
  assert.match(cleanup, /onoutline\?\.\(\[\]\)/)
  assert.match(cleanup, /format = null/)
  assert.match(cleanup, /dropSlip\(\)/)
})

// ---------------------------------------------------------------------------
// Domain 3 #1: Canvas revisions render Preview & Changes in SnapshotPreview
// ---------------------------------------------------------------------------
test('D3#1: SnapshotPreview renders Canvas preview (counts, samples, corrupt) and Canvas diff', () => {
  const preview = {
    revision: { id: 'r1', documentId: 'doc-c', version: 2, createdAt: '2026-12-29T10:00:00Z', source: 'user', kind: 'manual' },
    kind: 'canvas',
    title: 'Moodboard',
    body: '',
    canvas: {
      schemaVersion: 1,
      objectCount: 3,
      countsByType: { note: 2, frame: 1 },
      samples: ['Launch plan', 'Hero frame'],
    },
  }
  const diff = {
    documentId: 'doc-c',
    kind: 'canvas',
    fromRevisionId: 'r1',
    toRevisionId: '',
    titleChanged: false,
    fromTitle: 'Moodboard',
    toTitle: 'Moodboard',
    directionChanged: false,
    layoutChanged: false,
    cssChanged: false,
    canvas: {
      fromObjectCount: 2,
      toObjectCount: 3,
      addedCount: 1,
      removedCount: 0,
      modifiedCount: 1,
      unchangedCount: 1,
      items: [
        { id: 'n1', type: 'note', status: 'added', summary: 'New sticky note' },
        { id: 'f1', type: 'frame', status: 'modified', summary: 'Hero frame' },
      ],
    },
  }

  const { body: previewHtml } = renderSvelte(SnapshotPreviewComponent, {
    props: { preloadedPreview: preview, preloadedDiff: diff, initialTab: 'preview' },
  })
  assert.match(previewHtml, /3 objects/)
  assert.match(previewHtml, /2 note/)
  assert.match(previewHtml, /1 frame/)
  assert.match(previewHtml, /Launch plan/)
  assert.doesNotMatch(previewHtml, /Empty document/)

  const { body: changesHtml } = renderSvelte(SnapshotPreviewComponent, {
    props: { preloadedPreview: preview, preloadedDiff: diff, initialTab: 'changes' },
  })
  assert.match(changesHtml, /\+1 added/)
  assert.match(changesHtml, /~1 modified/)
  assert.match(changesHtml, /2 → 3 objects/)
  assert.match(changesHtml, /New sticky note/)
  assert.match(changesHtml, /1 unchanged object/)
  assert.doesNotMatch(changesHtml, /No differences from the current text/)
})

// ---------------------------------------------------------------------------
// Domain 3 #2 & #7a: Templates restricts Save current & refreshes on open
// ---------------------------------------------------------------------------
test('D3#2 & #7a: Templates filters non-templateable kinds, awaits flush, and refreshes templates on open', () => {
  const src = read('../src/lib/modals/Templates.svelte')
  assert.match(src, /DocumentKind\.DocumentSpreadsheet/)
  assert.match(src, /DocumentKind\.DocumentDesign/)
  assert.match(src, /DocumentKind\.DocumentCanvas/)
  assert.match(src, /DocumentKind\.DocumentBrowser/)
  assert.match(src, /!NON_TEMPLATEABLE_KINDS\.has\(editor\.draft\.document\.kind\)/)
  assert.match(src, /await editor\.flush\(\)/)
  assert.match(src, /studio\.refresh\(undefined,\s*\{\s*shell:\s*false,\s*tree:\s*'none',\s*library:\s*true\s*\}\)/)
})

// ---------------------------------------------------------------------------
// Domain 3 #3: manual CSS saves are independent of inline AI runs.
// ---------------------------------------------------------------------------
test('D3#3: HTMLDesign saves only reviewed CSS against the same document version', () => {
  const src = read('../src/lib/htmlDesign/HTMLDesign.svelte')
  assert.doesNotMatch(src, /ApplyInlineAction|startInline|command-bar|designWithAI|describeDesign/)
  assert.match(src, /preview\?\.css === draftCss && preview\?\.version === version/)
  assert.match(src, /current.id !== documentId \|\| current.version !== reviewedVersion\) return\s*const result = await writing.UpdateDocument/)
})

test('HTML Design rail cleanup cannot detach a newer document’s actions', async () => {
  const { htmlDesign } = await server.ssrLoadModule('/src/lib/htmlDesign/feature.svelte.ts')
  const detachFirst = htmlDesign.attachRail({ expanded: false })
  const next = { expanded: true }
  const detachNext = htmlDesign.attachRail(next)
  detachFirst()
  assert.equal(htmlDesign.rail, next)
  detachNext()
  assert.equal(htmlDesign.rail, null)
})

test('HTML Design starts with no in-document prompt or editor', async () => {
  const { default: HTMLDesign } = await server.ssrLoadModule('/src/lib/htmlDesign/HTMLDesign.svelte')
  const { body } = renderSvelte(HTMLDesign, { props: { visible: true, documentId: 'preview' } })
  assert.match(body, /aria-label="HTML Design Preview"/)
  assert.doesNotMatch(body, /<form|<button|<input|<textarea/)
})

// ---------------------------------------------------------------------------
// Domain 3 #4 & #11: PageStyles Normal/Type cascade, Clear/Inherit, fontPatch, Columns max=4
// ---------------------------------------------------------------------------
test('D3#4: pageStylePatch routes Styles->Normal into defaults, clears shadowed Normal keys, and prunes empty font', () => {
  // 1. Editing Styles -> Normal writes to defaults and clears shadowed keys from styles.Normal
  const fromNormal = pageStylePatch.buildNamedStyleLayoutPatch(
    'Normal',
    {},
    { Normal: { size: '16pt', color: '#ff0000' } },
    { size: '11pt' },
  )
  assert.deepEqual(fromNormal.defaults, { size: '11pt' })
  assert.deepEqual(fromNormal.styles, { Normal: { size: null } })

  // 2. Editing Type clears matching shadowed key in styles.Normal (and prunes Normal + styles when emptied)
  const fromType = pageStylePatch.buildDefaultsLayoutPatch(
    { size: '11pt' },
    { Normal: { color: '#ff0000' } },
    { color: '#222222' },
  )
  assert.deepEqual(fromType.defaults, { color: '#222222' })
  assert.equal(fromType.styles, null)

  // 3. Clearing the last font slot prunes font to null (no `{ font: {} }`) and empties defaults -> null
  const setFont = pageStylePatch.buildFontPatch({}, 'dhivehi', 'Faruma')
  const defaultsAfterSet = docmodel.mergePatch({}, setFont)
  assert.deepEqual(defaultsAfterSet, { font: { dhivehi: 'Faruma' } })
  const clearFont = pageStylePatch.buildFontPatch(defaultsAfterSet, 'dhivehi', '')
  assert.equal(clearFont.font, null)
  const patchAfterClear = pageStylePatch.buildDefaultsLayoutPatch(defaultsAfterSet, {}, clearFont)
  assert.equal(patchAfterClear.defaults, null)

  // 4. Empty nested containers `{ font: {} }` are not counted as overrides in StyleProfilePicker
  assert.equal(pageStylePatch.hasStyleOverrides({ font: {} }), false)
  assert.equal(pageStylePatch.hasStyleOverrides({ font: { dhivehi: 'Faruma' } }), true)
  assert.equal(pageStylePatch.hasAnyStyleOverrides({ Heading1: { font: {} } }), false)

  // 5. Resetting Normal clears Normal style props while keeping global tabWidth/digits
  const resetPatch = pageStylePatch.buildResetNormalLayoutPatch(
    { size: '14pt', tabWidth: '10mm' },
    { Normal: { color: '#123456' } },
  )
  assert.deepEqual(resetPatch.defaults, { size: null })
  assert.equal(resetPatch.styles, null)
})

test('D3#4 & #11: PageStyles clamps columns count to 4 and preserves existing font loading props', () => {
  const src = read('../src/lib/modals/PageStyles.svelte')
  const pickerSrc = read('../src/lib/modals/StyleProfilePicker.svelte')
  assert.match(src, /num\('Count', columns\.count, 1, 1, 4, 1/)
  assert.doesNotMatch(src, /num\('Count', columns\.count, 1, 1, 6, 1/)
  assert.match(src, /fontsLoading = false, onOpenFonts/)
  assert.match(src, /docOwnStyle/)
  assert.match(src, /fallbackStyle/)
  assert.match(pickerSrc, /hasStyleOverrides\(defaults\)/)
})

// ---------------------------------------------------------------------------
// Domain 3 #5 & #15: MailMerge filterValue clearing, listSpreadsheets error, headerRowInput
// ---------------------------------------------------------------------------
test('D3#5 & #15: MailMerge clears filterValue with filterColumn/sheet change, surfaces spreadsheet errors, and keeps raw headerRow input', () => {
  const src = read('../src/lib/modals/MailMerge.svelte')
  assert.match(src, /function changeSheet\(nextSheet: string\)[\s\S]*?filterColumn = ''[\s\S]*?filterValue = ''/)
  assert.match(src, /if \(!filterColumn\) filterValue = ''/)
  assert.match(src, /\.\.\.\(filterColumn && filterValue\.trim\(\) \? \{ filterValue: filterValue\.trim\(\) \} : \{\}\)/)
  assert.match(src, /spreadsheetsError = listRes\.status === 'rejected' \? errorMessage\(listRes\.reason\) : ''/)
  assert.match(src, /Could not load spreadsheets: \{spreadsheetsError\}/)
  assert.match(src, /let headerRowInput = \$state\('1'\)/)
  assert.match(src, /value=\{headerRowInput\}/)
  assert.match(src, /onblur=\{commitHeaderRow\}/)
})

// ---------------------------------------------------------------------------
// Domain 3 #6: Conflict.svelte / SnapshotPreview static mode-aware previews
// ---------------------------------------------------------------------------
test('D3#6: SnapshotPreview renders static Presentation, Canvas, Spreadsheet, and Design snapshots', () => {
  const deckBody = '# Slide One\n\nHello deck\n\n---\n\n# Slide Two\n\nSecond body\n'
  const { body: slideHtml } = renderSvelte(SnapshotPreviewComponent, {
    props: {
      snapshot: { kind: 'presentation', title: 'Pitch', body: deckBody },
      compare: false,
    },
  })
  assert.match(slideHtml, /Slide 1 of 2/)
  assert.match(slideHtml, /Slide One/)
  assert.match(slideHtml, /Slide Two/)

  const canvasBody = '```edzet-canvas\n{"version":1,"objects":[{"id":"n1","type":"note","x":0,"y":0,"width":100,"height":60,"text":"Sticky idea"}]}\n```'
  const canvasPrev = staticPreview.buildStaticCanvasPreview(canvasBody)
  assert.equal(canvasPrev.objectCount, 1)
  assert.equal(canvasPrev.countsByType.note, 1)
  assert.deepEqual(canvasPrev.samples, ['Sticky idea'])
  const { body: canvasHtml } = renderSvelte(SnapshotPreviewComponent, {
    props: { snapshot: { kind: 'canvas', title: 'Board', body: canvasBody }, compare: false },
  })
  assert.match(canvasHtml, /1 object/)
  assert.match(canvasHtml, /Sticky idea/)

  const wbBody = '<!-- edzet:workbook {"sheets":[{"name":"Sales","rtl":false}]} -->\n## Sales\nA1\tItem\nB1\t100\n'
  const wbPrev = staticPreview.buildStaticWorkbookPreview(wbBody)
  assert.equal(wbPrev.sheetCount, 1)
  assert.equal(wbPrev.sheets[0].name, 'Sales')
  assert.deepEqual(wbPrev.sheets[0].previewRows, [['Item', '100']])
  const { body: sheetHtml } = renderSvelte(SnapshotPreviewComponent, {
    props: { snapshot: { kind: 'spreadsheet', title: 'Ledger', body: wbBody }, compare: false },
  })
  assert.match(sheetHtml, /Sales/)
  assert.match(sheetHtml, /Item/)

  const designBody = '```edzet-design\n{"artboard":{"width":1080,"height":1080},"layers":[{"id":"l1","kind":"text","content":"Poster headline"}]}\n```'
  const designPrev = staticPreview.buildStaticDesignPreview(designBody)
  assert.equal(designPrev.width, 1080)
  assert.equal(designPrev.layerCount, 1)
  assert.equal(designPrev.text, 'Poster headline')
  const { body: designHtml } = renderSvelte(SnapshotPreviewComponent, {
    props: { snapshot: { kind: 'design', title: 'Poster', body: designBody }, compare: false },
  })
  assert.match(designHtml, /1080 × 1080 · 1 layers/)
  assert.match(designHtml, /Poster headline/)
})

// ---------------------------------------------------------------------------
// Domain 3 #7b: MailMerge config notification invalidates merge-field cache
// ---------------------------------------------------------------------------
test('D3#7b: mergeFields notifies listeners on MailMerge config change and ThaanaEditor invalidates cache', () => {
  const seen = []
  const off = mergeFields.onMergeConfigChanged((docId) => seen.push(docId))
  mergeFields.notifyMergeConfigChanged('doc-42')
  off()
  mergeFields.notifyMergeConfigChanged('doc-99')
  assert.deepEqual(seen, ['doc-42'])

  const mmSrc = read('../src/lib/modals/MailMerge.svelte')
  const edSrc = read('../src/lib/editor/ThaanaEditor.svelte')
  assert.match(mmSrc, /notifyMergeConfigChanged\(documentId\)/)
  assert.match(edSrc, /onMergeConfigChanged\(/)
  assert.match(edSrc, /invalidateBoundSheetHeaders\(\)/)
  assert.match(edSrc, /BOUND_SHEET_TTL_MS/)
})

// ---------------------------------------------------------------------------
// Domain 3 #8 & #16b: FormatPopover selection saveStyle, Paragraph Shading, Bold clear
// ---------------------------------------------------------------------------
test('D3#8 & #16b: FormatPopover & ThaanaEditor isolate selection character styles, route Paragraph Shading to block, and clear weight on Bold toggle off', () => {
  const edSrc = read('../src/lib/editor/ThaanaEditor.svelte')
  const fpSrc = read('../src/lib/editor/FormatPopover.svelte')

  // Selection saveStyle excludes paragraphKeys and sets type: 'character' on creation
  assert.match(edSrc, /const selection = format\.mode === 'selection'[\s\S]*?\(!selection \|\| !paragraphKeys\.has\(key\)\)/)
  assert.match(edSrc, /type: 'character'/)
  assert.match(edSrc, /function applyBlockFormat\(patch: AttrPatch\)/)
  assert.match(edSrc, /blockProps=\{formatBlockAttrs\}/)
  assert.match(edSrc, /onApplyBlock=\{patch => applyBlockFormat\(patch\)\}/)
  // Preserves font-loading edits
  assert.match(edSrc, /void settings\.loadSystemFonts\(\)/)
  assert.match(edSrc, /fontsLoading=\{settings\.fontsLoading\}/)

  // Paragraph options Shading uses blockProps + onApplyBlock
  assert.match(fpSrc, /@render swatches\('bg', 'Fill color', FILL_COLORS, blockProps \?\? currentProps, onApplyBlock \?\? onApply\)/)
  // Bold toggle off clears both bold and weight
  assert.match(fpSrc, /onApply\(bold \? \{ bold: null, weight: null \} : \{ bold: true \}\)/)
  // Preserves font-loading edits
  assert.match(fpSrc, /fontsLoading = false, disabled = false,\s*\n\s*onOpenFonts/)
})

// ---------------------------------------------------------------------------
// Domain 3 #9: StarterCards hides Edit/Delete for plugin: templates
// ---------------------------------------------------------------------------
test('D3#9: StarterCards hides Edit and Delete controls for read-only plugin templates', () => {
  const src = read('../src/lib/components/StarterCards.svelte')
  assert.match(src, /const isReadOnlyTemplate = \(template: Template\) => template\.id\.startsWith\('plugin:'\)/)
  assert.match(src, /if \(isReadOnlyTemplate\(template\)\) \{\s*\n\s*contextMenu\.open\(event, \[useItem\]\)/)
  assert.match(src, /\{#if template && !isReadOnlyTemplate\(template\)\}/)
})

// ---------------------------------------------------------------------------
// Domain 3 #10: Export pipeline awaits ensureMathEngine & SnapshotPreview re-renders on ready
// ---------------------------------------------------------------------------
test('D3#10: Export pipeline awaits Temml for rich math docs and SnapshotPreview subscribes to onMathEngineReady', () => {
  const pipeSrc = read('../src/lib/export/pipeline.ts')
  const snapSrc = read('../src/lib/components/SnapshotPreview.svelte')
  assert.match(pipeSrc, /import \{ ensureMathEngine \} from '\.\.\/docmodel\/math'/)
  assert.match(pipeSrc, /if \(rich && prepared\.markdown\.includes\('\$'\)\) \{\s*\n\s*await ensureMathEngine\(\)/)
  assert.match(snapSrc, /onMathEngineReady\(\(\) =>/)
  assert.match(snapSrc, /\{#key mathVersion\}/)
})

// ---------------------------------------------------------------------------
// Domain 3 #12: Reading view / disabled dismisses InlineSlip & guards hidden shortcuts
// ---------------------------------------------------------------------------
test('D3#12: ThaanaEditor dismisses non-busy InlineSlip on disabled and InlineSlip guards hidden shortcuts', () => {
  const edSrc = read('../src/lib/editor/ThaanaEditor.svelte')
  const slipSrc = read('../src/lib/editor/InlineSlip.svelte')
  assert.match(edSrc, /if \(!disabled\) return[\s\S]*?if \(slip && !slipBusy\) dropSlip\(\)/)
  assert.match(slipSrc, /function isVisible\(\): boolean/)
  assert.match(slipSrc, /root\.closest\('\[hidden\]'\)/)
  assert.match(slipSrc, /if \(!isVisible\(\) \|\| event\.defaultPrevented/)
})

// ---------------------------------------------------------------------------
// Domain 3 #13: /ez:figure PickMedia error & async race guards
// ---------------------------------------------------------------------------
test('D3#13: ThaanaEditor insertRich guards PickMedia errors, re-entry, and document mutations', () => {
  const edSrc = read('../src/lib/editor/ThaanaEditor.svelte')
  assert.match(edSrc, /if \(command\.token === 'figure'\) \{[\s\S]*?if \(importingMedia \|\| disabled \|\| composing \|\| slip\) return[\s\S]*?importingMedia = true[\s\S]*?catch \{[\s\S]*?mediaError = 'mediaImportError'[\s\S]*?finally \{[\s\S]*?importingMedia = false[\s\S]*?documentId !== startDocId \|\| body !== startBody/)
})

// ---------------------------------------------------------------------------
// Domain 3 #14: SourceEditor attaches caret reader for Redo cursor restoration
// ---------------------------------------------------------------------------
test('D3#14: SourceEditor attaches editor caret reader on mount', () => {
  const src = read('../src/lib/editor/SourceEditor.svelte')
  assert.match(src, /onMount\(\(\) => editor\.attachCaretReader\(/)
  assert.match(src, /caretStart: field\.selectionStart,\s*caretEnd: field\.selectionEnd/)
})

// ---------------------------------------------------------------------------
// Domain 3 #16a: TableEditor / tableModel guards invalid width input
// ---------------------------------------------------------------------------
test('D3#16a: tableModel.setWidth ignores NaN/Infinity/out-of-bounds and never emits NaN%', () => {
  const model = tableModel.parseTable('| A | B |\n| --- | --- |\n| 1 | 2 |')
  assert.ok(model)
  assert.equal(tableModel.setWidth(model, 0, Number.NaN), model)
  assert.equal(tableModel.setWidth(model, 0, Number.POSITIVE_INFINITY), model)
  assert.equal(tableModel.setWidth(model, -1, 40), model)
  assert.equal(tableModel.setWidth(model, 5, 40), model)
  const valid = tableModel.setWidth(model, 0, 60)
  assert.match(tableModel.serializeTable(valid), /widths="60%,50%"/)
  assert.doesNotMatch(tableModel.serializeTable(valid), /NaN/)

  const teSrc = read('../src/lib/editor/TableEditor.svelte')
  assert.match(teSrc, /!Number\.isFinite\(parsed\)/)
})

// ---------------------------------------------------------------------------
// Domain 3 #17: PluginHoverCard sets flex: none on .card-body direct children
// ---------------------------------------------------------------------------
test('D3#17: PluginHoverCard sets flex: none on scrollable .card-body children for WKWebView', () => {
  const src = read('../src/lib/editor/PluginHoverCard.svelte')
  assert.match(src, /\.card-body > \* \{\s*flex: none;\s*min-inline-size: 0;\s*\}/)
})
