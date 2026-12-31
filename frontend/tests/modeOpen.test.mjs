// Headless checks for the unified workspace: which item a mode opens, the
// per-folder memory of the last opened item, the file-kind badges, and the
// top bar and sidebar that replaced the Home pages. Run with: npm test
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { test } from 'node:test'
import {
  BROWSER_WORKSPACE_MODE, isBrowserKind, kindBadge, kindInMode, kindName, lastOpened,
  modeForDocumentKind, modeForKind, newItemLabels, pickForMode, projectFile, rememberOpened,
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
  assert.equal(modeForKind('canvas'), 'canvases')
  for (const kind of ['note', 'essay', 'article', 'letter', 'story', 'custom', undefined, '']) assert.equal(modeForKind(kind), 'documents')
  assert.equal(kindInMode('spreadsheet', 'spreadsheets'), true)
  assert.equal(kindInMode('spreadsheet', 'documents'), false)
  assert.equal(kindInMode('canvas', 'canvases'), true)
  assert.equal(kindInMode('canvas', 'documents'), false)
  // Browser files belong to the bundled Browser plugin workspace mode, never Docs.
  assert.equal(isBrowserKind('browser'), true)
  assert.equal(isBrowserKind('note'), false)
  assert.equal(isBrowserKind(undefined), false)
  assert.equal(modeForDocumentKind('browser'), BROWSER_WORKSPACE_MODE)
  assert.equal(modeForDocumentKind('browser', 'plugin:browser:tab:custom'), 'plugin:browser:tab:custom')
  assert.equal(modeForDocumentKind('presentation'), 'presentations')
  assert.equal(modeForDocumentKind('spreadsheet'), 'spreadsheets')
  assert.equal(modeForDocumentKind('canvas'), 'canvases')
  assert.equal(modeForDocumentKind('note'), 'documents')
  assert.equal(kindInMode('browser', BROWSER_WORKSPACE_MODE), true)
  assert.equal(kindInMode('browser', 'documents'), false)
  assert.equal(kindInMode('browser', 'presentations'), false)
  assert.equal(kindInMode('browser', 'spreadsheets'), false)
  assert.equal(kindInMode('browser', 'canvases'), false)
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

test('project switches restore the exact file across types, falling back locally after deletion', () => {
  const storage = memory()
  const files = [{ id: 'doc', kind: 'note', updatedAt: '2026-01-01' }, { id: 'slides', kind: 'presentation', updatedAt: '2026-02-01' }, { id: 'web', kind: 'browser', updatedAt: '2026-03-01' }]
  rememberOpened('/work', 'documents', 'doc', storage)
  rememberOpened('/other', 'presentations', 'slides', storage)
  assert.equal(projectFile('/work', files, true, storage).id, 'doc')
  assert.equal(projectFile('/other', files, true, storage).id, 'slides')
  assert.equal(projectFile('/work', files.slice(1), true, storage).id, 'web')
  assert.equal(projectFile('/work', files.slice(1), false, storage).id, 'slides')
  assert.equal(projectFile('/empty', [], true, storage), undefined)
})

test('compact file rows keep type, name and browser tab count in projects and search', () => {
  assert.equal(kindBadge('presentation'), 'ppt')
  assert.equal(kindBadge('spreadsheet'), 'sheet')
  assert.equal(kindBadge('canvas'), 'canvas')
  assert.equal(kindBadge('browser'), 'web')
  for (const kind of ['note', 'essay', 'article', 'letter', 'story', 'custom', undefined]) assert.equal(kindBadge(kind), 'doc')
  assert.deepEqual(
    [kindName('note'), kindName('presentation'), kindName('spreadsheet'), kindName('canvas'), kindName('browser')],
    ['Document', 'Presentation', 'Spreadsheet', 'Canvas', 'Browser'],
  )

  const tree = read('../src/lib/components/DocumentTree.svelte')
  const row = tree.slice(tree.indexOf('{#snippet fileCard('), tree.indexOf('{#snippet documents('))
  assert.match(row, /class="type-icon"[^]*<Icon [^]*class="ft-label"[^]*class="tab-count"/)
  assert.match(row, /browserStore.activeFile.nodes.length : cachedBrowserPages/)
  assert.doesNotMatch(row, /class="quick"|class="metric"|class="language"|FileSaveStatus/)
  assert.match(tree, /<FileSaveStatus [^>]*errorsOnly/)
  assert.match(tree, /<bdi class="ft-label" dir="auto">/)
  assert.match(tree, /@render fileCard\(hit\.item, true, hit\.snippet(?:, hit\.objectId)?\)/)
})

test('the New file menu offers every kind and creates exactly what it names', () => {
  const tree = read('../src/lib/components/DocumentTree.svelte')
  const menu = tree.slice(tree.indexOf('triggerClass="ghost card-new"'), tree.indexOf('{#each plugins.importers as importer'))
  const rows = [...menu.matchAll(/onclick=\{\(\) => \{ close\(\); void inCard\(card, ([^}]*)\) \}\}>\s*<\w+[^>]*\/><span>([^<]+)<\/span>/g)].map(match => [match[2], match[1]])
  assert.deepEqual(rows, [
    ['Document', "() => createInTree('document')"],
    ['Presentation', "() => createInTree('presentation')"],
    ['Spreadsheet', "() => createInTree('spreadsheet')"],
    ['Canvas', "() => createInTree('canvas')"],
    ['Design', "() => createInTree('design')"],
    ['Browser', '() => createBrowserInTree(null)'],
    ['Folder', "() => createInTree('folder')"],
    ['Import', 'onimport'],
  ])
  // The creator names its item by type alone; the current mode never changes it.
  const create = read('../src/lib/api/createItem.ts')
  assert.doesNotMatch(create, /workspaceMode/)
  assert.match(create, /if \(type === 'spreadsheet'\)[^]*?createSpreadsheet[^]*?if \(type === 'presentation'\)[^]*?createPresentation[^]*?if \(type === 'canvas'\)[^]*?createCanvas[^]*?DocumentKind\.DocumentNote/)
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
  // The blank canvas has one primary action per state (plus From template in documents) and creates only on a click.
  const empty = read('../src/lib/components/EmptyCanvas.svelte')
  assert.equal(empty.match(/<Button /g).length, 3)
  assert.match(empty, /<Button variant="primary" size="lg"[^>]*onclick=\{\(\) => void create\(\)\}>\s*<Plus[^>]*\/>\{newItemLabels\[mode\]\}/)
  assert.match(empty, /\{#if mode === 'documents' && ontemplates\}[^]*?<Button size="lg"[^>]*onclick=\{ontemplates\}>\s*<LayoutTemplate[^>]*\/>From template/)
  assert.match(empty, /onclick=\{\(\) => void studio\.openFolder\(\)\}>\s*<FolderOpen[^>]*\/>Open folder/)
  assert.doesNotMatch(empty, /\$effect|onMount/, 'nothing is created on a mode switch')
  assert.deepEqual(newItemLabels, { documents: 'New document', presentations: 'New presentation', spreadsheets: 'New spreadsheet', canvases: 'New canvas', designs: 'New design' })
})

test('files determine the editor without a global mode switch', () => {
  const masthead = read('../src/lib/components/Masthead.svelte')
  const css = read('../src/app.css')
  assert.doesNotMatch(masthead + read('../src/App.svelte'), /ModeSwitch|modeLead/)
  assert.doesNotMatch(masthead, /files-toggle|masthead-lead/)
  assert.match(read('../src/App.svelte'), /class="left-rail"[^]*?'files-toggle'/)
  assert.match(css, /\.masthead\.docked \{[^}]*flex-direction: column;/)
  assert.match(masthead, /const titleShown = \$derived\(\(textOpen \|\| deck \|\| sheet \|\| canvas \|\| design\) && !studioOpen/)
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
  assert.match(heading, /<span class="cards-title">Projects<\/span>/)
  assert.match(heading, /<IconButton\b[^>]*id="files-collapse"[^>]*label="Hide files" title="Hide files \(⌘\\ \/ Ctrl\+\\\)"/)
  assert.match(heading, /document\.getElementById\('files-toggle'\)\?\.focus/)
  assert.match(read('../src/lib/components/DocumentTree.svelte'), /<ul class="cards" aria-label=\{t\('files'\)\}>/)
  assert.match(app, /event\.code === 'Backslash'\) && mod && !event\.shiftKey && !event\.altKey && !panel\) \{\s*event\.preventDefault\(\)\s*if \(!event\.repeat\) void toggleFiles\(\)/)
  assert.match(dock, /\{#if id !== 'files'\}/, 'no second close control beside the collapse button')
  assert.doesNotMatch(dock, /masthead-actions > button:last-of-type/)
  assert.doesNotMatch(read('../src/lib/i18n.svelte.ts'), /folders:|stylesAndRegisters|documentRegister|startScreen|showWorkspace/)
})

test('each working file has a steady rim and announces its provider even with the dock hidden', () => {
  const indicator = read('../src/lib/ai/AIIndicator.svelte')
  const masthead = read('../src/lib/components/Masthead.svelte')
  const tree = read('../src/lib/components/DocumentTree.svelte')
  assert.match(tree, /<AIIndicator run=\{working\} documentId=\{document.id\}/)
  assert.match(masthead, /!layout\.visible\('files'\) && aiDocument[^]*<div class="masthead-title"[^]*<AIIndicator documentId=\{aiDocument\}/)
  for (const path of ['../src/App.svelte', '../src/lib/presentations/PresentationWorkspace.svelte', '../src/lib/spreadsheets/SpreadsheetView.svelte']) {
    assert.doesNotMatch(read(path), /ai-lock|AIWorkBanner|AIIndicator/, path + ' draws no indicator of its own')
  }
  assert.doesNotMatch(indicator, /ProviderIcon|ai-logo|ai-wave|progressbar|ai-orbit/)
  assert.match(indicator, /class="sr-only" role="status"[^>]*>\{spoken\}/)
  assert.match(indicator, /providerName \+ ' ' \+ verb/)
  assert.match(indicator, /<span class="file-glow" aria-hidden="true"/)
  assert.doesNotMatch(indicator, /stroke-dash|pathLength|animation: trace/)
  assert.match(indicator, /@media \(prefers-reduced-motion: no-preference\) \{\s*\.file-glow::after \{ animation: halo/)
  assert.match(indicator, /@media print \{ \.file-glow \{ display: none; \} \}/)
  assert.doesNotMatch(tree + masthead, /<span class="file-glow"/)
  assert.doesNotMatch(tree, /<ProviderIcon|working.startedAt/)
  assert.match(tree, /<AIIndicator [^>]*inner/)
  // No Stop in the top bar: runs stop from the chat composer or the inline slip.
  assert.doesNotMatch(indicator, /<button|ai-stop|Stop<|assistant\.stop|lucide/)
})

test('a finished publish dismisses itself and writing styles are gone from every surface', () => {
  const app = read('../src/App.svelte')
  assert.match(app, /if \(job\?\.status !== 'done'\) return\s*const timer = setTimeout\(\(\) => \{ if \(plugins\.activePublish === job\) plugins\.dismissPublish\(\) \}, 4000\)/)
  const sources = ['../src/App.svelte', '../src/lib/components/ControlsPanel.svelte', '../src/lib/stores/workspace.svelte.ts',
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
  assert.match(canvas, /\.stage > :global\(\.text-edit\) \{[^}]*line-height: 1\.48;\s*letter-spacing: -0\.005em;/)
  assert.match(canvas, /\.stage > :global\(\.text-edit:dir\(rtl\)\) \{ line-height: 1\.65; letter-spacing: 0; \}/)
  assert.match(read('../src/lib/presentations/PresentMode.svelte'), /\.notes-text \{[^}]*line-height: 1\.6; \}/)
  assert.match(css, /\.markdown-content :is\(h1, h2, h3, h4, h5, h6\):is\(:dir\(rtl\), :lang\(dv\)\) \{ letter-spacing: 0; line-height: 1\.5; \}/)
  assert.match(css, /\.writing-body :is\(\.writing-input, \.markdown-content\):is\(:dir\(rtl\), :lang\(dv\)\) \{ letter-spacing: 0; \}/)
  assert.match(grid, /\.cell \{[^}]*line-height: 1\.35;\s*font-variant-numeric: tabular-nums;/)
})

test('project summaries prefer live file kinds and fall back to totals after external changes', async () => {
  const { liveFileCounts, projectSummary } = await import('../src/lib/modeOpen.ts')
  const live = liveFileCounts(['note', 'custom', 'browser', 'presentation', 'spreadsheet', 'canvas'].map(kind => ({ kind })))
  const cached = { documents: 6, presentations: 0, spreadsheets: 0, browsers: 0, canvases: 0, chats: 2 }
  assert.deepEqual(projectSummary(6, cached, live), { documents: 2, presentations: 1, spreadsheets: 1, browsers: 1, canvases: 1, designs: 0, chats: 2 })
  assert.deepEqual(projectSummary(6, cached), cached)
  assert.deepEqual(projectSummary(3, cached), { files: 3, chats: 2 })
  assert.deepEqual(projectSummary(0), { files: 0, chats: undefined })
})

test('inactive file shortcuts use their own file and leave editor and live chat selection alone', () => {
  const tree = read('../src/lib/components/DocumentTree.svelte')
  const actions = tree.slice(tree.indexOf('function documentMenu('), tree.indexOf('function folderMenu('))
  assert.match(actions, /file: document, checks: false/)
  assert.match(actions, /file: document, checks: true/)
  assert.match(actions, /if \(!browser && document.kind !== 'design'\) actions.push\([^\n]*submenu: exportOptions\(document\)/)
  assert.match(actions, /running.has\(document.id\), run: anchor => askDelete\(item, anchor\)/)
  assert.doesNotMatch(actions, /select\(|DeleteDocument\(/)
  const review = read('../src/lib/components/FileReview.svelte')
  assert.match(review, /chat.ListThreads\(\{ projectId: file.projectId, documentId: file.id/)
  assert.match(review, /chat.ListMessages\(next.id/)
  assert.match(review, /writing.GetDocumentReport\(file.id\)/)
  assert.match(review, /checkPresentation\(file.id\)/)
  assert.doesNotMatch(review, /selectDocument|chatThreads|editor\.open/)
})
