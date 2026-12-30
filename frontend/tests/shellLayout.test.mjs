// Headless checks for the desktop shell: full-height sidebars with the top bar
// over the centre column only, chat open by default, project summaries, and the tabbed Sheets and Slides toolbars.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { shouldOverlayChat } from '../src/lib/ai/chatLayout.ts'
import { loadFileView, saveFileView } from '../src/lib/components/fileView.ts'
import { loadTab, saveTab, scrollEdges, tabStep } from '../src/lib/components/toolbarTabs.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

test('Projects owns workspace tools and the canvas starts at the window top', () => {
  const app = read('../src/App.svelte')
  const css = read('../src/app.css')
  // One grid row for the whole window: no 44px row across the sidebars.
  assert.match(css, /\.app \{[^]*?grid-template-rows: minmax\(0, 1fr\);/)
  assert.doesNotMatch(css, /grid-template-rows: (?:44px|var\(--h-workspace-header\)) minmax\(0, 1fr\)/)
  assert.match(css, /--h-workspace-header: 44px;/)
  assert.match(css, /\.masthead \{[^}]*block-size: var\(--h-workspace-header\);/)
  // The fallback row appears only when Projects is hidden.
  assert.equal(app.match(/<Masthead /g).length, 1)
  assert.match(app, /<div class="canvas-column"[^>]*>\s*\{#if !layout.visible\('files'\)\}\{@render workspaceTools\(\)\}\{\/if\}\s*<div class="canvas-stage" style:--overlay-chat-inset=[^>]+>/)
  assert.match(app, /<\/DockPanel>\s*\{#if item.id === 'files'\}\{@render workspaceTools\(\)\}/)
  assert.match(app, /\{#if rightPanel\?\.id === 'files'\}\{@render workspaceTools\(\)\}/)
  assert.match(app, /let toolsExpanded = \$state\(false\)/)
  assert.match(css, /\.docked \.masthead-actions \{[^}]*overflow-y: auto;/)
  assert.doesNotMatch(read('../src/lib/components/DocumentTree.svelte'), /\{@render footer\(\)\}/)
  assert.match(app, /\.workspace-region \{[^}]*block-size: 100%;/)
  // Studio views (Plugins, Benchmark) fill the canvas stage; nothing overlays the sidebars.
  assert.doesNotMatch(app, /plugins-layer/)
  assert.match(app, /<div class="canvas-stage" style:--overlay-chat-inset=[^>]+>\s*<WorkingAgentIndicator\b[^]*?\/>\s*<!--[^]*?-->\s*\{#if studioView\}\s*<div class="studio-stage">/)
  // Both dock headers align with the browser across the full workspace.
  assert.match(read('../src/lib/browser/BrowserToolbar.svelte'), /\.browser-toolbar-wrap:not\(\.compact\) \{[^}]*block-size: var\(--h-workspace-header\);/)
  assert.match(read('../src/lib/components/DockPanel.svelte'), /\.dock-header \{[^}]*min-block-size: var\(--h-workspace-header\);/)
  assert.match(read('../src/lib/ai/BottomChat.svelte'), /grid-template-rows: var\(--h-workspace-header\) minmax\(0, 1fr\) auto;/)
  // The Files toggle, its shortcut and the Chat toggle stay in place.
  const masthead = read('../src/lib/components/Masthead.svelte')
  assert.equal(masthead.match(/id="files-toggle"/g).length, 1)
  assert.doesNotMatch(masthead, /chat-toggle|ontogglechat/)
  assert.match(masthead, /onclick=\{ontogglesettings\}/)
  assert.match(app, /id="chat-toggle"[^>]*aria-expanded=\{chatOpen\}/)
  assert.match(app, /if \(!event\.repeat\) void toggleFiles\(\)/)
})

test('Appearance owns file browser positioning on both sides', () => {
  const basics = read('../src/lib/components/AppearanceBasics.svelte')
  assert.match(basics, /File browser position/)
  assert.match(basics, /layout\.dock\('files', side\)\s+layout\.open\('files'\)/)
  const dock = read('../src/lib/components/DockPanel.svelte')
  const header = dock.slice(dock.indexOf('class="dock-header"'), dock.indexOf('class="dock-content"'))
  assert.match(header, /\{#if id !== 'files'\}[^]*?dockLeft[^]*?dockRight[^]*?\{\/if\}/)
  assert.doesNotMatch(read('../src/App.svelte'), /t\('dock(?:Left|Right)'\)/)
})

test('the active project always shows its files and only inactive headers switch projects', () => {
  const tree = read('../src/lib/components/DocumentTree.svelte')
  assert.match(tree, /\{#if card.active\}\s*<div class="card-title" role="heading"[^>]*aria-current="location"/)
  assert.match(tree, /\{:else\}\s*<Button variant="plain" class="ft-item card-title"[^]*?onclick=\{\(\) => switchTo\(card\)\}/)
  assert.match(tree, /\{#if card.active && studio.project\}[^]*?<FileListPane/)
  assert.doesNotMatch(tree, /other-projects|Other projects/)
})

test('chat opens by default beside the workspace on desktop widths', () => {
  const app = read('../src/App.svelte')
  assert.match(app, /layout\.rightOpen = !shouldOverlayChat\(window\.innerWidth,/)
  // Startup chat visibility must include railWidth so it never disagrees with chatOverlay at 1080px.
  assert.match(app, /layout\.rightOpen = !shouldOverlayChat\(window\.innerWidth,[^;]*untrack\(\(\) => visibleToolWidth\) \+ untrack\(\(\) => railWidth\)\)\)/)
  // Files (244px) open with chat docked leaves a comfortable canvas on common desktop widths.
  for (const width of [1080, 1280, 1366, 1440, 1680]) assert.equal(shouldOverlayChat(width, 244), false, `${width} opens chat`)
  // With default left docks + vertical tools + right rail (244 + 44 + 40 = 328px), 1080px overlays (starts closed) while 1280px+ docks.
  assert.equal(shouldOverlayChat(1080, 244 + 44 + 40), true, '1080px with full chrome starts with overlay chat closed')
  for (const width of [1280, 1366, 1440, 1680]) assert.equal(shouldOverlayChat(width, 244 + 44 + 40), false, `${width} with full chrome docks chat`)
  // Narrow windows start with chat closed instead of covering the canvas.
  for (const width of [720, 900]) assert.equal(shouldOverlayChat(width, 244), true, `${width} keeps chat closed`)
})

test('shell layout aligns docked vertical tools, empty canvas under overlay chat, and pane overflow', () => {
  const app = read('../src/App.svelte')
  const masthead = read('../src/lib/components/Masthead.svelte')
  const dock = read('../src/lib/components/DockPanel.svelte')
  const tree = read('../src/lib/components/DocumentTree.svelte')
  const pane = read('../src/lib/components/FileListPane.svelte')

  // Compact panel budgeting uses preferred panel widths (no circular dependency on chatOverlay) and folds overlay chat when resizing narrow.
  assert.match(app, /const preferredFilesWidth = filesPanel\?\.visible \? filesPanel\.width : 0/)
  assert.doesNotMatch(app, /layout\.setCompactPanels\(remaining < BROWSER_COMFORT_MIN, chatOverlay/)
  assert.match(app, /\.workspace-scroll \{[^}]*overflow-x: auto; overflow-y: hidden;/)
  assert.match(app, /\.writing-pane:has\(> :global\(\.empty-canvas\)\) \{ padding-inline-end: var\(--overlay-chat-inset, 0px\); \}/)

  // Docked Masthead buttons (including Browser and plugin triggers) align identically collapsed and expanded.
  assert.match(masthead, /\.masthead\.docked \.masthead-group > :global\(button\.labelled:has\(svg\)\)/)
  assert.match(masthead, /\.masthead\.docked\.expanded \.masthead-group > :global\(button\.labelled:has\(svg\)\)/)

  // DockPanel header stays locked to --h-workspace-header and shrinks cleanly horizontally.
  assert.match(dock, /\.dock-header \{[^}]*block-size: var\(--h-workspace-header\);/)
  assert.match(dock, /onpointercancel=\{finishResize\}/)

  // DocumentTree and FileListPane prevent horizontal blow-out on narrow sidebars.
  assert.match(tree, /\.card-head :global\(\.card-title > span\) \{ min-inline-size: 0; \}/)
  assert.match(pane, /overflow-x: hidden;\s*overflow-y: auto;/)
})

test('no-follow mode isolates user file navigation from background agent runs', () => {
  const app = read('../src/App.svelte')
  const tree = read('../src/lib/components/DocumentTree.svelte')

  // pendingOpen never steals focus into plugin tabs (Browser/Recorder), studio views, or agent-created files in No-Follow mode.
  assert.match(app, /if \(studioView \|\| isPluginMode\(workspaceMode\.current\)\) return null/)
  assert.match(app, /if \(!presence\.followEnabled && visibleProject === studio\.projectId && presence\.workingProjects\(\)\.has\(studio\.projectId\)\) return null/)

  // Automatic follow guards presence.followEnabled and userNavSeq before clearing studioView, switching to Browser, or changing mode.
  assert.match(app, /async function openFollowed\(documentId: string, projectId: string, automatic = false\) \{\s*if \(automatic && !presence\.followEnabled\) return/)
  assert.match(app, /if \(isBrowserKind\(listed\.kind\)\) return openBrowserFile\(documentId, \{ automatic \}\)/)
  assert.match(app, /if \(sameDoc && isPluginMode\(workspaceMode\.current\)\) return/)
  assert.match(app, /if \(alreadyEmptyHere && !presence\.followEnabled && presence\.workingProjects\(\)\.has\(projectId\)\) return/)
  assert.match(app, /connectAppearance\(\{\s*async open\(control\) \{\s*if \(!presence\.followEnabled\) return/)
  assert.match(app, /async close\(\) \{\s*if \(!presence\.followEnabled\) return/)

  // DocumentTree queues rapid clicks during studio.switching and surfaces conflicts/errors instead of silently dropping navigation.
  assert.match(tree, /function requestSelect\(id: string\)/)
  assert.match(tree, /if \(studio\.switching\) \{\s*queuedSelectId = id\s*queuedFolderPath = ''/)
  assert.match(tree, /if \(queuedSelectId \|\| queuedFolderPath\) return/)
  assert.match(tree, /if \(editor\.conflict\) onreview\(\)/)
})

test('the Files view shows project counts by default and restores only valid preferences', () => {
  const defaults = { focus: false, compact: false, summary: true }
  const data = new Map()
  globalThis.localStorage = { getItem: key => data.get(key) ?? null, setItem: (key, value) => { data.set(key, value) } }
  try {
    assert.deepEqual(loadFileView(), defaults)
    const changed = { focus: true, compact: true, summary: false }
    saveFileView(changed)
    assert.deepEqual(loadFileView(), changed)
    data.set('edzet.files-view', '{"compact":true,"summary":"false","types":false,"details":42}')
    assert.deepEqual(loadFileView(), { ...defaults, compact: true })
    data.set('edzet.files-view', '{')
    assert.deepEqual(loadFileView(), defaults)
    globalThis.localStorage = { getItem() { throw new Error('blocked') }, setItem() { throw new Error('blocked') } }
    saveFileView(changed)
    assert.deepEqual(loadFileView(), defaults)
  } finally {
    delete globalThis.localStorage
  }
})

test('only the active project has a monogram and Add menu, inactive projects show a switch and file total', () => {
  const tree = read('../src/lib/components/DocumentTree.svelte')
  const head = tree.slice(tree.indexOf('<div class="card-head">'), tree.indexOf('{#if card.active && studio.project}'))
  assert.match(head, /\{#if card.missing\}[^]*?folderMissing[^]*?\{:else if card.active && view.summary/)
  assert.match(head, /\{#if card.active\}[^]*?class="monogram"[^]*?class="card-side"[^]*?<Popover label=\{'Add to '/)
  assert.match(head, /\{:else\}\s*<Button variant="plain" class="ft-item card-title"[^]*?<ArrowLeftRight[^]*?view.summary && !card.missing[^]*?class="tab-count"[^]*?>\{count\}/)
  assert.match(head, /<Popover label=\{'Add to '/)
  assert.doesNotMatch(head, /moreButton|<Plus /)
  assert.match(head, /triggerClass="ghost card-new"[^]*trigger\(\)\}Add/)
})

test('tab strips move with the arrow keys and remember the last tab', () => {
  const ids = ['home', 'insert', 'data', 'view']
  assert.equal(tabStep(ids, 'home', 'ArrowRight'), 'insert')
  assert.equal(tabStep(ids, 'view', 'ArrowRight'), 'home')
  assert.equal(tabStep(ids, 'home', 'ArrowLeft'), 'view')
  assert.equal(tabStep(ids, 'data', 'Home'), 'home')
  assert.equal(tabStep(ids, 'home', 'End'), 'view')
  assert.equal(tabStep(ids, 'home', 'Enter'), null)
  assert.equal(tabStep([], 'home', 'ArrowRight'), null)
  const data = new Map()
  globalThis.localStorage = { getItem: key => data.get(key) ?? null, setItem: (key, value) => { data.set(key, value) } }
  try {
    assert.equal(loadTab('sheets', ids), 'home')
    saveTab('sheets', 'data')
    assert.equal(loadTab('sheets', ids), 'data')
    // A tab that no longer exists (Insert outside the slide editor) falls back to the first.
    saveTab('slides', 'insert')
    assert.equal(loadTab('slides', ['home', 'design']), 'home')
    globalThis.localStorage = { getItem() { throw new Error('blocked') }, setItem() { throw new Error('blocked') } }
    assert.equal(loadTab('sheets', ids), 'home')
    assert.doesNotThrow(() => saveTab('sheets', 'view'))
  } finally {
    delete globalThis.localStorage
  }
  assert.deepEqual(scrollEdges(0, 300, 300), { start: false, end: false })
  assert.deepEqual(scrollEdges(0, 300, 600), { start: false, end: true })
  assert.deepEqual(scrollEdges(150, 300, 600), { start: true, end: true })
  assert.deepEqual(scrollEdges(300, 300, 600), { start: true, end: false })
})

test('the tabbed toolbar is an accessible single row that never wraps', () => {
  const tabs = read('../src/lib/components/ToolbarTabs.svelte')
  assert.match(tabs, /role="tablist" aria-label=\{label\}/)
  assert.match(tabs, /role="tab" id=\{uid \+ '-tab-' \+ tab\.id\} data-tab=\{tab\.id\}\s*aria-selected=\{tab\.id === active\} aria-controls=\{uid \+ '-panel'\} tabindex=\{tab\.id === active \? 0 : -1\}/)
  assert.match(tabs, /role="tabpanel" id=\{uid \+ '-panel'\} aria-labelledby=\{uid \+ '-tab-' \+ active\}/)
  assert.match(tabs, /<div class="tt-row" role="toolbar"/)
  assert.match(tabs, /\.tt-row \{[^}]*flex-wrap: nowrap;/)
  assert.match(tabs, /\.tt-strip \{[^}]*overflow-x: auto;/)
  assert.match(tabs, /@media print \{ \.tabbed-toolbar \{ display: none; \} \}/)
})

test('Sheets groups every tool into Home, Insert, Data and View tabs', () => {
  const toolbar = read('../src/lib/spreadsheets/Toolbar.svelte')
  assert.match(toolbar, /<ToolbarTabs label="Spreadsheet tools" storageKey="sheets" tabs=\{TABS\}/)
  assert.match(toolbar, /id: 'home', label: 'Home'[^]*id: 'insert', label: 'Insert'[^]*id: 'data', label: 'Data'[^]*id: 'view', label: 'View'/)
  const section = (from, to) => toolbar.slice(toolbar.indexOf(from), to ? toolbar.indexOf(to) : undefined)
  const home = section("{#if tab === 'home'}", "{:else if tab === 'insert'}")
  const insert = section("{:else if tab === 'insert'}", "{:else if tab === 'data'}")
  const data = section("{:else if tab === 'data'}", '{:else}\n      <Popover label="Freeze"')
  const view = section('{:else}\n      <Popover label="Freeze"', '</ToolbarTabs>')
  for (const name of ['Number format', 'Fewer decimal places', 'More decimal places', 'Bold', 'Italic', 'Underline', 'Text colour', 'Fill colour',
    'Clear colours', 'Align to the start', 'Align centre', 'Align to the end', 'Wrap text', 'label="Borders"']) assert.ok(home.includes(name), 'Home: ' + name)
  for (const name of ['label="Rows and columns"', 'Insert chart', 'Summary by group']) assert.ok(insert.includes(name), 'Insert: ' + name)
  for (const name of ['Sort ascending', 'Sort descending', 'aria-label="Filter"', 'Data validation', 'Conditional formatting']) assert.ok(data.includes(name), 'Data: ' + name)
  for (const name of ['label="Freeze"', 'Right to left', 'label="Export"', 'Keyboard shortcuts']) assert.ok(view.includes(name), 'View: ' + name)
  // Undo, Redo and Find stay on every tab.
  assert.match(toolbar, /\{#snippet lead\(\)\}[^]*<IconButton\b[^>]*label="Undo"[^]*<IconButton\b[^>]*label="Redo"[^]*\{\/snippet\}/)
  assert.match(toolbar, /\{#snippet trail\(\)\}[^]*<IconButton\b[^>]*label="Find and replace"[^]*\{\/snippet\}/)
  // The number format keeps room for its chevron.
  assert.match(toolbar, /:global\(\.sheet-toolbar select\) \{ padding-inline: 8px 26px; background-position: right 13px center, right 9px center; \}/)
  // Labels stay at one word or two.
  for (const [, label] of toolbar.matchAll(/<span class="tt-label">([^<]+)<\/span>/g)) assert.ok(label.split(/\s+/).length <= 3, label)
})

test('Slides uses the same tabbed toolbar and its format bar never wraps', () => {
  const deck = read('../src/lib/presentations/PresentationWorkspace.svelte')
  assert.match(deck, /<ToolbarTabs label="Presentation tools" storageKey="slides" tabs=\{toolbarTabs\} class="deck-toolbar">/)
  assert.match(deck, /id: 'home', label: 'Home'[^]*deckEditor\.view === 'edit' \? \[\{ id: 'insert', label: 'Insert'[^]*id: 'design', label: 'Design'/)
  assert.match(deck, /\{#snippet trail\(\)\}\s*<div class="deck-views">\s*<SegmentedControl label="Deck view" options=\{views\} value=\{deckEditor\.view\}[^]*label="Present"[^]*label="Export"[^]*\{\/snippet\}/)
  for (const name of ['Insert text box', 'Insert image', 'Insert shape', 'Insert table', 'Insert chart', 'Insert audio or video',
    'label="Masters"', 'label="Transition"', 'Duplicate slide', 'Delete slide', 'label="New slide"']) assert.ok(deck.includes(name), name)
  assert.match(deck, /\.format-bar \{[^}]*flex-wrap: nowrap;[^}]*overflow-x: auto;/)
  assert.doesNotMatch(deck, /<div class="deck-toolbar" role="toolbar"/)
})
