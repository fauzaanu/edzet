// Headless checks for the unified workspace: which item a mode opens, the
// per-folder memory of the last opened item, the file-kind badges, and the
// top bar and sidebar that replaced the Home pages. Run with: npm test
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { test } from 'node:test'
import {
  BROWSER_WORKSPACE_MODE, isBrowserKind, kindBadge, kindInMode, kindName, lastOpened,
  modeForDocumentKind, modeForKind, newItemLabels, pickForMode, rememberOpened,
} from '../src/lib/modeOpen.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
const exists = path => existsSync(new URL(path, import.meta.url))
const memory = () => {
  const data = new Map()
  return { getItem: key => data.get(key) ?? null, setItem: (key, value) => { data.set(key, value) }, data }
}
const documents = [
  { id: 'note-old', kind: 'note', updatedAt: '2026-01-01T00:00:00Z' },
  { id: 'essay-new', kind: 'essay', updatedAt: '2026-03-01T00:00:00Z' },
  { id: 'deck-old', kind: 'presentation', updatedAt: '2026-01-05T00:00:00Z' },
  { id: 'deck-new', kind: 'presentation', updatedAt: '2026-02-05T00:00:00Z' },
]

test('every kind belongs to one mode', () => {
  assert.equal(modeForKind('presentation'), 'presentations')
  assert.equal(modeForKind('spreadsheet'), 'spreadsheets')
  for (const kind of ['note', 'essay', 'article', 'letter', 'story', 'custom', undefined, '']) assert.equal(modeForKind(kind), 'documents')
  assert.equal(kindInMode('spreadsheet', 'spreadsheets'), true)
  assert.equal(kindInMode('spreadsheet', 'documents'), false)
  // Browser files belong to the bundled Browser plugin workspace mode, never Docs.
  assert.equal(isBrowserKind('browser'), true)
  assert.equal(isBrowserKind('note'), false)
  assert.equal(isBrowserKind(undefined), false)
  assert.equal(modeForDocumentKind('browser'), BROWSER_WORKSPACE_MODE)
  assert.equal(modeForDocumentKind('browser', 'plugin:browser:tab:custom'), 'plugin:browser:tab:custom')
  assert.equal(modeForDocumentKind('presentation'), 'presentations')
  assert.equal(modeForDocumentKind('spreadsheet'), 'spreadsheets')
  assert.equal(modeForDocumentKind('note'), 'documents')
  assert.equal(kindInMode('browser', BROWSER_WORKSPACE_MODE), true)
  assert.equal(kindInMode('browser', 'documents'), false)
  assert.equal(kindInMode('browser', 'presentations'), false)
  assert.equal(kindInMode('browser', 'spreadsheets'), false)
  assert.equal(kindInMode('note', BROWSER_WORKSPACE_MODE), false)
})

test('a mode opens its last-used item, else its most recently updated one, else nothing', () => {
  assert.equal(pickForMode(documents, 'documents'), 'essay-new')
  assert.equal(pickForMode(documents, 'presentations'), 'deck-new')
  assert.equal(pickForMode(documents, 'presentations', 'deck-old'), 'deck-old', 'the last-used deck wins over a newer one')
  assert.equal(pickForMode(documents, 'documents', 'deck-old'), 'essay-new', 'an item of another mode is never opened')
  assert.equal(pickForMode(documents, 'documents', 'deleted'), 'essay-new', 'a deleted item falls back to the newest')
  assert.equal(pickForMode(documents, 'spreadsheets'), null, 'an empty mode opens nothing and creates nothing')
  assert.equal(pickForMode([], 'documents', 'anything'), null)
  assert.equal(pickForMode([{ id: 'undated', kind: 'note' }], 'documents'), 'undated')
  // Browser files are never picked in Docs mode and are picked cleanly in Browser mode.
  const withBrowser = [
    ...documents,
    { id: 'web-old', kind: 'browser', updatedAt: '2026-04-01T00:00:00Z' },
    { id: 'web-new', kind: 'browser', updatedAt: '2026-05-01T00:00:00Z' },
  ]
  assert.equal(pickForMode(withBrowser, 'documents'), 'essay-new', 'Docs never picks a newer browser file')
  assert.equal(pickForMode(withBrowser, 'documents', 'web-new'), 'essay-new', 'Docs ignores a browser lastId')
  assert.equal(pickForMode([{ id: 'web-only', kind: 'browser', updatedAt: '2026-05-01T00:00:00Z' }], 'documents'), null)
  assert.equal(pickForMode(withBrowser, BROWSER_WORKSPACE_MODE), 'web-new')
  assert.equal(pickForMode(withBrowser, BROWSER_WORKSPACE_MODE, 'web-old'), 'web-old')
  assert.equal(pickForMode(withBrowser, BROWSER_WORKSPACE_MODE, 'essay-new'), 'web-new')
  assert.equal(pickForMode(documents, BROWSER_WORKSPACE_MODE), null)
  assert.equal(pickForMode(withBrowser, 'plugin:other:tab:view', 'web-new'), null)
})

test('the last opened item is kept per folder and mode', () => {
  const storage = memory()
  assert.equal(lastOpened('/vault', 'documents', storage), null)
  rememberOpened('/vault', 'documents', 'a', storage)
  rememberOpened('/vault', 'presentations', 'deck', storage)
  rememberOpened('/other', 'documents', 'b', storage)
  assert.equal(lastOpened('/vault', 'documents', storage), 'a')
  assert.equal(lastOpened('/vault', 'presentations', storage), 'deck')
  assert.equal(lastOpened('/vault', 'spreadsheets', storage), null)
  assert.equal(lastOpened('/other', 'documents', storage), 'b')
  rememberOpened('/vault', 'documents', 'c', storage)
  assert.equal(lastOpened('/vault', 'documents', storage), 'c')
  assert.deepEqual([...storage.data.keys()], ['edzet.last-opened'])
  // Only the most recent folders are kept, and bad storage never throws.
  for (let index = 0; index < 60; index++) rememberOpened('/many/' + index, 'documents', 'x', storage)
  assert.equal(Object.keys(JSON.parse(storage.data.get('edzet.last-opened'))).length, 40)
  assert.equal(lastOpened('/vault', 'documents', storage), null)
  assert.equal(lastOpened('/many/59', 'documents', storage), 'x')
  storage.data.set('edzet.last-opened', '{not json')
  assert.equal(lastOpened('/vault', 'documents', storage), null)
  assert.doesNotThrow(() => rememberOpened('/vault', 'documents', 'a', { getItem: () => { throw new Error('blocked') }, setItem: () => { throw new Error('blocked') } }))
  assert.doesNotThrow(() => rememberOpened('/vault', 'documents', 'a', undefined))
})

test('file rows carry doc, ppt and sheet badges', () => {
  assert.equal(kindBadge('presentation'), 'ppt')
  assert.equal(kindBadge('spreadsheet'), 'sheet')
  assert.equal(kindBadge('browser'), 'web')
  for (const kind of ['note', 'essay', 'article', 'letter', 'story', 'custom', undefined]) assert.equal(kindBadge(kind), 'doc')
  assert.deepEqual(
    [kindName('note'), kindName('presentation'), kindName('spreadsheet'), kindName('browser')],
    ['Document', 'Presentation', 'Spreadsheet', 'Browser'],
  )

  const tree = read('../src/lib/components/DocumentTree.svelte')
  assert.match(tree, /<span class="kind-badge" data-kind=\{kindBadge\(document\.kind\)\}[^>]*>\{kindBadge\(document\.kind\)\}<\/span>/)
  // Tree rows and search results both render it.
  assert.equal(tree.match(/\{@render kind\(document\)\}/g).length, 2)
  // A fixed trailing column that reads left to right beside a Dhivehi or English title, hidden under the hover actions.
  const rule = tree.match(/\.kind-badge \{[^}]*\}/)[0]
  for (const part of ['flex: none;', 'margin-inline-start: auto;', 'direction: ltr;', 'color: var(--muted);']) assert.ok(rule.includes(part), part)
  assert.match(tree, /\.ft-row:is\(:hover, \.menu-open, :focus-within\) \.kind-badge \{ visibility: hidden; \}/)
  assert.match(tree, /<bdi class="ft-label" dir="auto">/)
  assert.doesNotMatch(rule, /border-radius: 50%|background: var\(--(success|danger|warning)/, 'a text badge, never a coloured dot')
})

test('the folder card plus offers every kind and creates exactly what it names', () => {
  const tree = read('../src/lib/components/DocumentTree.svelte')
  const menu = tree.slice(tree.indexOf('triggerClass="ghost icon card-new"'), tree.indexOf('{#each plugins.importers as importer'))
  const rows = [...menu.matchAll(/onclick=\{\(\) => \{ close\(\); void inCard\(card, ([^}]*)\) \}\}>\s*<\w+[^>]*\/><span>([^<]+)<\/span>/g)].map(match => [match[2], match[1]])
  assert.deepEqual(rows, [
    ['Document', "() => createInTree('document')"],
    ['Presentation', "() => createInTree('presentation')"],
    ['Spreadsheet', "() => createInTree('spreadsheet')"],
    ['Browser', '() => createBrowserInTree(null)'],
    ['Folder', "() => createInTree('folder')"],
    ['Import', 'onimport'],
  ])
  // The creator names its item by type alone; the current mode never changes it.
  const create = read('../src/lib/api/createItem.ts')
  assert.doesNotMatch(create, /workspaceMode/)
  assert.match(create, /if \(type === 'spreadsheet'\)[^]*?createSpreadsheet[^]*?if \(type === 'presentation'\)[^]*?createPresentation[^]*?DocumentKind\.DocumentNote/)
  assert.match(tree, /const created = await createItem\(type, projectId, parent,/)
})

test('Home is gone and each mode opens onto the workspace canvas', () => {
  for (const gone of ['components/StartScreen', 'components/HomeShell', 'components/HomeSection', 'components/RecentGrid',
    'presentations/PresentationStart', 'spreadsheets/SpreadsheetHome', 'modals/Style', 'ai/AIWorkBanner']) {
    assert.equal(exists(`../src/lib/${gone}.svelte`), false, gone + ' is deleted')
  }
  assert.equal(exists('../src/lib/editor/registers.ts'), false)
  const app = read('../src/App.svelte')
  const masthead = read('../src/lib/components/Masthead.svelte')
  assert.doesNotMatch(app + masthead, /goHome|onhome|House|startScreen|onworkspace|vault-switcher/)
  // Launch, a folder switch and a mode switch all open the mode's pick; an empty mode shows the blank canvas.
  assert.match(app, /pickForMode\(modeDocuments, mode, vaultPath \? lastOpened\(vaultPath, mode\) : null\)/)
  assert.match(app, /rememberOpened\(vaultPath, modeForKind\(kind\), id\)/)
  assert.match(app, /void studio\.selectDocument\(modeTarget\(mode\)\)/)
  assert.match(app, /\{:else if !studio\.loading && !studio\.switching && !pendingOpen\}\s*<!--[^>]*-->\s*<EmptyCanvas mode=\{workspaceMode\.core\}/)
  // The blank canvas has one primary action per state and creates only on a click.
  const empty = read('../src/lib/components/EmptyCanvas.svelte')
  assert.equal(empty.match(/<button /g).length, 2)
  assert.match(empty, /class="primary lg"[^>]*onclick=\{\(\) => void create\(\)\}>\s*<Plus[^>]*\/>\{newItemLabels\[mode\]\}/)
  assert.match(empty, /onclick=\{\(\) => void studio\.openFolder\(\)\}>\s*<FolderOpen[^>]*\/>Open folder/)
  assert.doesNotMatch(empty, /\$effect|onMount/, 'nothing is created on a mode switch')
  assert.deepEqual(newItemLabels, { documents: 'New document', presentations: 'New presentation', spreadsheets: 'New spreadsheet' })
})

test('the mode switch leads the Files sidebar and the top bar centres the file name in every mode', () => {
  const masthead = read('../src/lib/components/Masthead.svelte')
  const css = read('../src/app.css')
  const modes = read('../src/lib/components/ModeSwitch.svelte') + read('../src/lib/stores/mode.svelte.ts')
  // The Files sidebar leads with the mode switch; the top bar shows the reopen button and a compact switch only while Files is collapsed.
  assert.match(masthead, /<div class="masthead-lead">\s*\{#if !layout\.visible\('files'\)\}[^]*?id="files-toggle"[^]*?<ModeSwitch onchange=\{onmode\} compact inactive=\{studioOpen\} \/>\s*\{\/if\}\s*<\/div>/)
  assert.equal(masthead.match(/<ModeSwitch /g).length, 1, 'no full mode bar in the top bar')
  assert.match(read('../src/App.svelte'), /\{#snippet modeLead\(\)\}<ModeSwitch onchange=\{changeMode\} fill inactive=\{!!studioView\} \/>\{\/snippet\}/)
  assert.match(read('../src/App.svelte'), /lead=\{item\.id === 'files' \? modeLead : undefined\}/)
  assert.equal(masthead.match(/id="files-toggle"/g).length, 1)
  assert.match(modes, /label: 'Docs'[^]*label: 'Slides'[^]*label: 'Sheets'/)
  assert.match(modes, /title=\{mode\.name\} aria-label=\{mode\.name\}/)
  // Three balanced columns, the title for documents, presentations and spreadsheets, and no folder name.
  assert.match(css, /grid-template-columns: minmax\(max-content, 1fr\) minmax\(72px, auto\) minmax\(min-content, 1fr\);/)
  assert.match(masthead, /const titleShown = \$derived\(\(textOpen \|\| deck \|\| sheet\) && !studioOpen/)
  assert.match(masthead, /<bdi class="file-title" dir="auto" title=\{fileTitle\}>\{fileTitle\}<\/bdi>/)
  assert.doesNotMatch(masthead, /studio\.folder|breadcrumb|crumb/)
  // The name truncates and is never hidden on a narrow bar.
  assert.match(css, /\.masthead-title \.file-title \{[^}]*text-overflow: ellipsis;/)
  for (const block of css.matchAll(/@(?:container masthead|media) \(max-width: 680px\) \{[^]*?\n\}/g)) {
    assert.doesNotMatch(block[0], /file-title[^{]*\{[^}]*display: none|masthead-title[^{]*\{[^}]*display: none/)
  }
  // The spreadsheet reports its save state to the bar and keeps no title row of its own.
  const sheet = read('../src/lib/spreadsheets/SpreadsheetView.svelte')
  assert.doesNotMatch(sheet, /<h1|title-row|save-failed|save-status/)
  assert.match(sheet, /sheetStatus\.report\(documentId, \{ dirty, saving, error: saveError, conflict \}/)
  // The status strip no longer repeats the save error.
  assert.doesNotMatch(read('../src/lib/components/Status.svelte') + css, /status-alert/)
})

test('the Files sidebar owns its collapse button and a shortcut', () => {
  const heading = read('../src/lib/components/FolderCardsHeading.svelte')
  const app = read('../src/App.svelte')
  const dock = read('../src/lib/components/DockPanel.svelte')
  assert.match(heading, /<span class="cards-title">\{t\('files'\)\}<\/span>/)
  assert.match(heading, /<button id="files-collapse"[^>]*aria-label="Hide files" title="Hide files \(⌘\\ \/ Ctrl\+\\\)"/)
  assert.match(heading, /document\.getElementById\('files-toggle'\)\?\.focus/)
  assert.match(read('../src/lib/components/DocumentTree.svelte'), /<ul class="cards" aria-label=\{t\('files'\)\}>/)
  assert.match(app, /event\.code === 'Backslash'\) && mod && !event\.shiftKey && !event\.altKey && !panel\) \{\s*event\.preventDefault\(\)\s*if \(!event\.repeat\) void toggleFiles\(\)/)
  assert.match(dock, /\{#if id !== 'files'\}/, 'no second close control beside the collapse button')
  assert.doesNotMatch(dock, /masthead-actions > button:last-of-type/)
  assert.doesNotMatch(read('../src/lib/i18n.svelte.ts'), /folders:|stylesAndRegisters|documentRegister|startScreen|showWorkspace/)
})

test('one square AI indicator with the provider logo lives in a glowing top bar', () => {
  const indicator = read('../src/lib/ai/AIIndicator.svelte')
  const masthead = read('../src/lib/components/Masthead.svelte')
  assert.match(masthead, /\{#if aiActive\}\s*<AIIndicator documentId=\{aiDocument\} projectId=\{studio\.projectId\}/)
  for (const path of ['../src/App.svelte', '../src/lib/presentations/PresentationWorkspace.svelte', '../src/lib/spreadsheets/SpreadsheetView.svelte']) {
    assert.doesNotMatch(read(path), /ai-lock|AIWorkBanner|AIIndicator/, path + ' draws no indicator of its own')
  }
  // No "AI working" words: the provider logo with its orbit and wave, spoken labels for screen readers.
  assert.doesNotMatch(indicator + masthead, /AI working/)
  assert.doesNotMatch(indicator, /class="ai-label"/)
  assert.match(indicator, /<ProviderIcon provider=\{runs\[0\]\.harness as HarnessId\}/)
  assert.match(indicator, /role="status" aria-label=\{spoken\}/)
  assert.match(indicator, /<span class="ai-wave" aria-hidden="true">/)
  assert.match(indicator, /@media \(prefers-reduced-motion: reduce\) \{[^]*?animation: none;/)
  // The whole top bar glows while a run holds the open item; never printed, still under reduced motion.
  assert.match(masthead, /const aiActive = \$derived\(!studioOpen && presence\.working\(aiDocument, studio\.projectId\)\.length > 0\)/)
  assert.match(indicator, /const runs = \$derived\(presence\.working\(documentId, projectId\)\)/)
  assert.match(masthead, /<header class="masthead" class:ai-active=\{aiActive\}>\s*\{#if aiActive\}<span class="masthead-glow" aria-hidden="true"><\/span>\{\/if\}/)
  const css = read('../src/app.css')
  assert.match(css, /@media print \{\s*\.masthead-glow \{ display: none; \}/)
  assert.match(css, /@media \(prefers-reduced-motion: reduce\) \{\s*\.masthead-glow, \.masthead-glow::after \{ animation: none; \}/)
  assert.equal(indicator.match(/border-radius: 0;/g).length, 1, 'the indicator is square')
  assert.doesNotMatch(indicator, /border-radius: (?!0;)/)
  assert.match(indicator, /@media print \{ \.ai-indicator \{ display: none; \} \}/)
  // No Stop in the top bar: runs stop from the chat composer or the inline slip.
  assert.doesNotMatch(indicator, /<button|ai-stop|Stop<|assistant\.stop|lucide/)
})

test('a finished publish dismisses itself and writing styles are gone from every surface', () => {
  const app = read('../src/App.svelte')
  assert.match(app, /if \(job\?\.status !== 'done'\) return\s*const timer = setTimeout\(\(\) => \{ if \(plugins\.activePublish === job\) plugins\.dismissPublish\(\) \}, 4000\)/)
  const sources = ['../src/App.svelte', '../src/lib/popovers/MoreOptions.svelte', '../src/lib/stores/workspace.svelte.ts',
    '../src/lib/stores/editor.svelte.ts', '../src/lib/editor/InlineSlip.svelte', '../src/lib/editor/inlineActions.ts',
    '../src/lib/plugins/runtime.svelte.ts', '../src/lib/plugins/permissions.ts',
    '../src/lib/plugins/types.ts', '../src/lib/modals/Templates.svelte', '../src/lib/components/DocumentTree.svelte']
  for (const path of sources) {
    assert.doesNotMatch(read(path), /StyleProfile|ListStyles|listStyles|Register\.|registers\b|toneInstruction|supportsRegister|panel === 'style'|studio\.styles/, path)
  }
})

test('slides, documents and cells share typographic defaults', () => {
  const slides = read('../src/lib/presentations/render.ts')
  const canvas = read('../src/lib/presentations/SlideCanvas.svelte')
  const css = read('../src/app.css')
  const grid = read('../src/lib/spreadsheets/Grid.svelte')
  assert.doesNotMatch(slides + canvas, /line-height: 1\.25;/)
  assert.match(slides, /\.ez-slide \{[^}]*line-height: 1\.48; letter-spacing: -0\.005em;/)
  assert.match(slides, /\.ez-p:dir\(rtl\), \[dir="rtl"\] \.ez-p \{ line-height: 1\.65; letter-spacing: 0; \}/)
  assert.match(slides, /\.ez-h1, \.ez-h2, \.ez-h3, \.ez-title \.ez-p \{[^}]*letter-spacing: -0\.02em; text-wrap: balance; \}/)
  assert.match(slides, /\.ez-h1 \{[^}]*line-height: 1\.18; \} \.ez-h2 \{[^}]*line-height: 1\.2; \} \.ez-h3 \{[^}]*line-height: 1\.24; \}/)
  // Thaana headings never track, and the heading rule comes after the body rule it must outrank.
  const thaanaHeadings = slides.indexOf(':is(.ez-h1, .ez-h2, .ez-h3, .ez-h4, .ez-h5, .ez-h6, .ez-title .ez-p):dir(rtl)')
  assert.ok(thaanaHeadings > slides.indexOf('.ez-p:dir(rtl)'))
  assert.match(slides.slice(thaanaHeadings), /^[^{]*\{ line-height: 1\.5; letter-spacing: 0; \}/)
  // The slide editor matches the rendered slide.
  assert.match(canvas, /\.text-edit \{[^}]*line-height: 1\.48;\s*letter-spacing: -0\.005em;/)
  assert.match(canvas, /\.text-edit:dir\(rtl\) \{ line-height: 1\.65; letter-spacing: 0; \}/)
  assert.match(read('../src/lib/presentations/PresentMode.svelte'), /\.notes-text \{[^}]*line-height: 1\.6; \}/)
  assert.match(css, /\.markdown-content :is\(h1, h2, h3, h4, h5, h6\):is\(:dir\(rtl\), :lang\(dv\)\) \{ letter-spacing: 0; line-height: 1\.5; \}/)
  assert.match(css, /\.writing-body :is\(\.writing-input, \.markdown-content\):is\(:dir\(rtl\), :lang\(dv\)\) \{ letter-spacing: 0; \}/)
  assert.match(grid, /\.cell \{[^}]*line-height: 1\.35;\s*font-variant-numeric: tabular-nums;/)
})
