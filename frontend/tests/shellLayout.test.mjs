// Headless checks for the desktop shell: full-height sidebars with the top bar
// over the centre column only, chat open by default, folder card count badges
// that never shift the + button, and the tabbed Sheets and Slides toolbars.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { shouldOverlayChat } from '../src/lib/ai/chatLayout.ts'
import { loadTab, saveTab, scrollEdges, tabStep } from '../src/lib/components/toolbarTabs.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

test('sidebars run full height and the top bar spans only the centre column', () => {
  const app = read('../src/App.svelte')
  const css = read('../src/app.css')
  // One grid row for the whole window: no 44px row across the sidebars.
  assert.match(css, /\.app \{[^]*?grid-template-rows: minmax\(0, 1fr\);/)
  assert.doesNotMatch(css, /grid-template-rows: 44px minmax\(0, 1fr\)/)
  assert.match(css, /\.masthead \{[^}]*block-size: 44px;/)
  // The masthead is rendered once, inside the canvas column, before the canvas stage.
  assert.equal(app.match(/<Masthead /g).length, 1)
  assert.match(app, /<div class="canvas-column">\s*<Masthead [^]*?\/>\s*<div class="canvas-stage" inert=\{pluginsOpen\}>/)
  assert.ok(app.indexOf('<Masthead ') > app.indexOf('<div class="workspace-region">'), 'the top bar lives inside the workspace row')
  assert.match(app, /\.workspace-region \{[^}]*block-size: 100%;/)
  // Plugins cover everything under the 44px top row and stop beside chat.
  assert.match(app, /\.plugins-layer \{ position: absolute; z-index: 3; inset: 44px 0 0;/)
  assert.match(app, /style:inset-inline-end=\{\(layout\.rightOpen && !chatOverlay \? chatInlineSize : 0\) \+ railWidth \+ 'px'\}/)
  // Sidebar tops line up with the top bar: the Files lead row and the chat header are 44px.
  assert.match(read('../src/lib/components/DockPanel.svelte'), /\.dock-lead \{[^}]*min-block-size: 44px;/)
  assert.match(read('../src/lib/ai/BottomChat.svelte'), /grid-template-rows: 44px minmax\(0, 1fr\) auto;/)
  // The Files toggle, its shortcut and the Chat toggle stay in place.
  const masthead = read('../src/lib/components/Masthead.svelte')
  assert.equal(masthead.match(/id="files-toggle"/g).length, 1)
  assert.match(masthead, /id="chat-toggle"[^>]*aria-expanded=\{chatOpen\}/)
  assert.match(app, /if \(!event\.repeat\) void toggleFiles\(\)/)
})

test('the mode switch fills the top of the Files sidebar without clipping', () => {
  const modes = read('../src/lib/components/ModeSwitch.svelte')
  assert.match(modes, /class="mode-switch" class:fill class:compact role="radiogroup"/)
  assert.match(modes, /\.mode-switch\.fill :global\(button\) \{ flex: 1 1 0; justify-content: center; min-inline-size: 0;/)
  assert.match(modes, /@container dock-lead \(max-width: 220px\) \{\s*\.mode-switch\.fill \.mode-label \{ display: none; \}/)
  assert.match(modes, /\.mode-switch\.compact \.mode-label \{ display: none; \}/)
  const dock = read('../src/lib/components/DockPanel.svelte')
  assert.match(dock, /\{#if lead\}<div class="dock-lead">\{@render lead\(\)\}<\/div>\{\/if\}\s*<div class="dock-header"/)
})

test('chat opens by default beside the workspace on desktop widths', () => {
  const app = read('../src/App.svelte')
  assert.match(app, /layout\.rightOpen = !shouldOverlayChat\(window\.innerWidth,/)
  // Files (244px) open with chat docked leaves a comfortable canvas on common desktop widths.
  for (const width of [1080, 1280, 1366, 1440, 1680]) assert.equal(shouldOverlayChat(width, 244), false, `${width} opens chat`)
  // Narrow windows start with chat closed instead of covering the canvas.
  for (const width of [720, 900]) assert.equal(shouldOverlayChat(width, 244), true, `${width} keeps chat closed`)
})

test('folder cards show rounded-square count badges and + never moves on hover', () => {
  const tree = read('../src/lib/components/DocumentTree.svelte')
  // Count and More actions share one slot before +, which is always last in the card head.
  assert.match(tree, /<span class="card-slot" class:missing=\{card\.missing\}>\s*<span class="card-count" class:active=\{card\.active\}[^>]*>[^<]*<\/span>\s*<span class="card-actions">\{@render moreButton\(/)
  const head = tree.slice(tree.indexOf('<div class="card-head">'), tree.indexOf('{#if card.active && studio.project}'))
  assert.ok(head.lastIndexOf('</Popover>') > head.indexOf('card-slot'), '+ comes after the slot')
  assert.equal(head.match(/card-actions/g).length, 1, 'More actions appears once, inside the slot')
  // The slot has a fixed width and swaps by visibility, never by display, so nothing reflows.
  assert.match(tree, /\.card-slot \{[^}]*inline-size: 28px;/)
  assert.match(tree, /\.card-slot > \* \{ grid-area: 1 \/ 1; \}/)
  const hover = tree.match(/@media \(hover: hover\) \{\s*\.card-count \{ visibility: visible; \}[^]*?\n {2}\}/)
  assert.ok(hover, 'hover swaps the count and More actions')
  assert.doesNotMatch(hover[0], /display: none/)
  assert.match(hover[0], /\.card:is\(:hover, \.menu-open, :focus-within\) \.card-actions \{ visibility: visible; \}/)
  // Badges: crisp rounded squares, neutral when inactive, accent on the active card.
  assert.match(tree, /\.card-count \{[^}]*border-radius: 5px;[^}]*background: var\(--pill\);[^}]*color: var\(--muted\);[^}]*font-variant-numeric: tabular-nums;/)
  assert.match(tree, /\.card-count\.active \{ background: var\(--accent-tint\); color: var\(--accent\);/)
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
  assert.match(toolbar, /\{#snippet lead\(\)\}[^]*aria-label="Undo"[^]*aria-label="Redo"[^]*\{\/snippet\}/)
  assert.match(toolbar, /\{#snippet trail\(\)\}[^]*aria-label="Find and replace"[^]*\{\/snippet\}/)
  // The number format keeps room for its chevron.
  assert.match(toolbar, /select \{ padding-inline: 8px 26px; background-position: right 13px center, right 9px center; \}/)
  // Labels stay at one word or two.
  for (const [, label] of toolbar.matchAll(/<span class="tt-label">([^<]+)<\/span>/g)) assert.ok(label.split(/\s+/).length <= 3, label)
})

test('Slides uses the same tabbed toolbar and its format bar never wraps', () => {
  const deck = read('../src/lib/presentations/PresentationWorkspace.svelte')
  assert.match(deck, /<ToolbarTabs label="Presentation tools" storageKey="slides" tabs=\{toolbarTabs\} class="deck-toolbar">/)
  assert.match(deck, /id: 'home', label: 'Home'[^]*deckEditor\.view === 'edit' \? \[\{ id: 'insert', label: 'Insert'[^]*id: 'design', label: 'Design'/)
  assert.match(deck, /\{#snippet trail\(\)\}\s*<div class="segmented" role="radiogroup" aria-label="Deck view">[^]*label="Present"[^]*label="Export"[^]*\{\/snippet\}/)
  for (const name of ['Insert text box', 'Insert image', 'Insert shape', 'Insert table', 'Insert chart', 'Insert audio or video',
    'label="Masters"', 'label="Transition"', 'Duplicate slide', 'Delete slide', 'label="New slide"']) assert.ok(deck.includes(name), name)
  assert.match(deck, /\.format-bar \{[^}]*flex-wrap: nowrap;[^}]*overflow-x: auto;/)
  assert.doesNotMatch(deck, /<div class="deck-toolbar" role="toolbar"/)
})
