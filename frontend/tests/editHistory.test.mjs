// Headless tests for GitHub Issue #123 Phase 2:
// - Unified Docs undo/redo (coalescing, word/newline boundaries, cross-block,
//   layout+text+title interleaving, IME guard, external reload clear)
// - Slides DeckEditor.load clearing undo on external same-document reload
// - Sheets version syncing for snapshot/restore parity
// - History timeline grouping (AI turn pairing, sub-agent linking, filters, chat checkpoints)
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
import { DocHistory, detectTypingBoundary } from '../src/lib/editor/history.ts'
import {
  compactModelName,
  filterTimeline,
  formatToolsBadge,
  groupRevisions,
  indexRunCheckpoints,
  revisionBadge,
} from '../src/lib/history/timeline.ts'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

const state = (overrides = {}) => ({
  title: 'Untitled',
  body: '',
  layout: null,
  direction: 'auto',
  activeBlock: 0,
  caretStart: 0,
  caretEnd: 0,
  ...overrides,
})

// ---- DocHistory unit tests ----

test('DocHistory coalesces rapid typing inside 800ms and splits on word starts, newlines, pauses, and block switches', () => {
  let clock = 1000
  const history = new DocHistory(100, 800, () => clock)

  // Continuous typing of one word within 800ms merges into a single undo entry.
  let cur = state({ body: '', caretStart: 0, caretEnd: 0 })
  for (const ch of ['H', 'e', 'l', 'l', 'o', ' ']) {
    const next = state({ body: cur.body + ch, caretStart: cur.body.length + 1, caretEnd: cur.body.length + 1 })
    history.record(cur, next, { key: 'typing:insert:1' })
    cur = next
    clock += 120
  }
  assert.equal(history.undoCount, 1, 'single word + trailing space coalesces into 1 entry')

  // Starting the next word after space creates a word-start boundary.
  for (const ch of ['w', 'o', 'r', 'l', 'd']) {
    const next = state({ body: cur.body + ch, caretStart: cur.body.length + 1, caretEnd: cur.body.length + 1 })
    history.record(cur, next, { key: 'typing:insert:1' })
    cur = next
    clock += 100
  }
  assert.equal(history.undoCount, 2, 'starting new word splits undo step')

  // Inserting a newline splits both before and after.
  const withNewline = state({ body: cur.body + '\n', caretStart: cur.body.length + 1, caretEnd: cur.body.length + 1 })
  history.record(cur, withNewline, { key: 'typing:insert:1' })
  cur = withNewline
  clock += 50
  const nextLine = state({ body: cur.body + 'A', caretStart: cur.body.length + 1, caretEnd: cur.body.length + 1 })
  history.record(cur, nextLine, { key: 'typing:insert:1' })
  cur = nextLine
  assert.equal(history.undoCount, 4, 'newline splits before and after')

  // Switching blocks (different editSession key) does not destroy history and starts a fresh entry.
  const block2 = state({ body: cur.body + '!', activeBlock: 12, caretStart: cur.body.length + 1, caretEnd: cur.body.length + 1 })
  history.record(cur, block2, { key: 'typing:insert:2' })
  cur = block2
  assert.equal(history.undoCount, 5)

  // Pause > 800ms starts a fresh entry even inside the same block.
  clock += 900
  const afterPause = state({ body: cur.body + '?', activeBlock: 12, caretStart: cur.body.length + 1, caretEnd: cur.body.length + 1 })
  history.record(cur, afterPause, { key: 'typing:insert:2' })
  cur = afterPause
  assert.equal(history.undoCount, 6)

  // Unwind step by step and verify caret preservation.
  cur = history.undo(cur)
  assert.equal(cur.body, 'Hello world\nA!')
  cur = history.undo(cur)
  assert.equal(cur.body, 'Hello world\nA')
  cur = history.undo(cur)
  assert.equal(cur.body, 'Hello world\n')
  cur = history.undo(cur)
  assert.equal(cur.body, 'Hello world')
  cur = history.undo(cur)
  assert.equal(cur.body, 'Hello ')
  assert.equal(cur.caretStart, 6)
  cur = history.undo(cur)
  assert.equal(cur.body, '')
  assert.equal(cur.caretStart, 0)
  assert.equal(history.canUndo, false)
  assert.equal(history.canRedo, true)

  // Redo restores forward cleanly.
  cur = history.redo(cur)
  assert.equal(cur.body, 'Hello ')
  cur = history.redo(cur)
  assert.equal(cur.body, 'Hello world')
})

test('DocHistory interleaves text, title, direction, and layout patches as discrete steps', () => {
  let clock = 0
  const history = new DocHistory(100, 800, () => clock)
  let cur = state({ title: 'Draft', body: 'Paragraph 1', direction: 'auto', layout: null })

  // Title edit (discrete)
  const renamed = state({ ...cur, title: 'Final Report' })
  history.record(cur, renamed)
  cur = renamed

  // Layout patch (discrete, deep-cloned)
  const styled = state({ ...cur, layout: { dialect: 2, page: { size: 'A4' } } })
  history.record(cur, styled)
  // Mutating original object after record must not corrupt stack.
  styled.layout.page.size = 'MUTATED'
  cur = state({ ...cur, layout: { dialect: 2, page: { size: 'A4' } } })

  // Direction change (discrete)
  const rtl = state({ ...cur, direction: 'rtl' })
  history.record(cur, rtl)
  cur = rtl

  assert.equal(history.undoCount, 3)

  cur = history.undo(cur)
  assert.equal(cur.direction, 'auto')
  assert.deepEqual(cur.layout, { dialect: 2, page: { size: 'A4' } })

  cur = history.undo(cur)
  assert.equal(cur.layout, null)
  assert.equal(cur.title, 'Final Report')

  cur = history.undo(cur)
  assert.equal(cur.title, 'Draft')
  assert.equal(history.canUndo, false)

  // Redo replays in order.
  cur = history.redo(cur)
  assert.equal(cur.title, 'Final Report')
  cur = history.redo(cur)
  assert.deepEqual(cur.layout, { dialect: 2, page: { size: 'A4' } })
  cur = history.redo(cur)
  assert.equal(cur.direction, 'rtl')
})

test('DocHistory respects 100-entry limit and detectTypingBoundary handles edge cases', () => {
  const history = new DocHistory(100, 800)
  let cur = state({ body: '0' })
  for (let i = 1; i <= 120; i++) {
    const next = state({ body: String(i) })
    history.record(cur, next)
    cur = next
  }
  assert.equal(history.undoCount, 100)
  assert.deepEqual(detectTypingBoundary('abc', 'abc\n'), { splitBefore: true, splitAfter: true })
  assert.deepEqual(detectTypingBoundary('hello ', 'hello w'), { splitBefore: true, splitAfter: false })
  assert.deepEqual(detectTypingBoundary('hello', 'hello '), { splitBefore: false, splitAfter: false })
})

// ---- History timeline grouping & filters ----

test('groupRevisions pairs ai_before + ai_after by runId, folds child sub-agents, and supports filters', () => {
  const revisions = [
    {
      id: 'rev-1', documentId: 'doc-1', version: 1, label: 'Initial outline',
      source: 'user', kind: 'manual', createdAt: '2026-12-15T09:00:00Z',
    },
    {
      id: 'rev-2', documentId: 'doc-1', version: 2, label: 'Autosave',
      source: 'user', kind: 'auto_human', createdAt: '2026-12-15T09:10:00Z',
    },
    {
      id: 'rev-3', documentId: 'doc-1', version: 3, label: 'Before AI edit',
      source: 'ai', kind: 'ai_before', runId: 'run-A', harness: 'claude', model: 'claude-sonnet-4-5',
      summary: 'Tighten introduction and add Dhivehi summary', tools: ['edzet_edit_blocks'],
      createdAt: '2026-12-15T09:20:00Z',
    },
    {
      id: 'rev-3b', documentId: 'doc-1', version: 4, label: 'Sub-agent edit',
      source: 'ai', kind: 'ai_after', runId: 'run-sub-1', parentRunId: 'run-A',
      harness: 'claude', model: 'claude-haiku-4-5', tools: ['edzet_update_document'],
      createdAt: '2026-12-15T09:20:30Z',
    },
    {
      id: 'rev-4', documentId: 'doc-1', version: 5, label: 'After AI edit',
      source: 'ai', kind: 'ai_after', runId: 'run-A', harness: 'claude', model: 'claude-sonnet-4-5',
      summary: 'Tighten introduction and add Dhivehi summary', tools: ['edzet_edit_blocks', 'edzet_update_layout'],
      createdAt: '2026-12-15T09:21:00Z',
    },
    {
      id: 'rev-5', documentId: 'doc-1', version: 6, label: 'Before MCP edit',
      source: 'mcp', kind: 'mcp_before', createdAt: '2026-12-15T09:30:00Z',
    },
    {
      id: 'rev-6', documentId: 'doc-1', version: 7, label: 'Before AI edit',
      source: 'ai', kind: 'ai_before', runId: 'run-lone', harness: 'antigravity', model: 'google/gemini-3-pro',
      summary: 'Translate conclusion', tools: ['edzet_edit_blocks'],
      createdAt: '2026-12-15T09:40:00Z',
    },
  ]

  const grouped = groupRevisions(revisions)
  // 7 raw revisions -> 5 timeline entries (rev-3 + rev-3b + rev-4 collapse into 1 AI turn).
  assert.equal(grouped.length, 5)

  // Newest first: lone AI turn -> MCP -> paired AI turn -> Autosave -> Manual
  assert.equal(grouped[0].kind, 'ai_turn')
  assert.equal(grouped[0].runId, 'run-lone')
  assert.equal(grouped[0].fromRevisionId, 'rev-6')
  assert.equal(grouped[0].toRevisionId, '')
  assert.equal(grouped[0].revertRevisionId, 'rev-6')

  assert.equal(grouped[1].kind, 'revision')
  assert.equal(grouped[1].badge.label, 'MCP')

  assert.equal(grouped[2].kind, 'ai_turn')
  assert.equal(grouped[2].runId, 'run-A')
  assert.equal(grouped[2].fromRevisionId, 'rev-3')
  assert.equal(grouped[2].toRevisionId, 'rev-4')
  assert.equal(grouped[2].revertRevisionId, 'rev-3')
  assert.equal(grouped[2].subagentCount, 1)
  assert.deepEqual(grouped[2].tools, ['edzet_edit_blocks', 'edzet_update_document', 'edzet_update_layout'])
  assert.equal(compactModelName(grouped[0].model), 'gemini-3-pro')
  assert.deepEqual(formatToolsBadge(grouped[2].tools), {
    label: '3 tools',
    tooltip: 'edzet_edit_blocks, edzet_update_document, edzet_update_layout',
  })

  assert.equal(grouped[3].kind, 'revision')
  assert.equal(grouped[3].badge.label, 'Autosave')
  assert.equal(grouped[4].kind, 'revision')
  assert.equal(grouped[4].badge.label, 'Saved')

  // Filters
  assert.equal(filterTimeline(grouped, 'all').length, 5)
  assert.equal(filterTimeline(grouped, 'ai').length, 3, 'AI filter includes AI turns + MCP')
  assert.equal(filterTimeline(grouped, 'manual').length, 1, 'Manual filter shows only manual snapshots')
  assert.equal(filterTimeline(grouped, 'manual')[0].id, 'rev-1')

  // Chat run checkpoints index (includes child sub-agent run linked via parentRunId)
  const checkpoints = indexRunCheckpoints(revisions)
  assert.equal(checkpoints.size, 2)
  assert.equal(checkpoints.get('run-A').before.id, 'rev-3')
  assert.equal(checkpoints.get('run-A').after.id, 'rev-4')
  assert.equal(checkpoints.get('run-A').subagentCount, 1)
  assert.equal(checkpoints.get('run-lone').before.id, 'rev-6')
  assert.equal(checkpoints.get('run-lone').after, undefined)

  // Badge mapping
  assert.equal(revisionBadge({ kind: 'external_before', source: 'user' }).label, 'External')
  assert.equal(revisionBadge({ kind: 'upgrade', source: 'user' }).label, 'Upgrade')
  assert.equal(revisionBadge({ kind: 'restore_before', source: 'restore' }).label, 'Restore')
})

// ---- Editor store integration (fake backend) ----

const fakeDocs = new Map()
const fakeCalls = []

globalThis.__edzetHistoryCall = async (_service, name, ...args) => {
  fakeCalls.push({ name, args })
  if (name === 'GetDocument') return structuredClone(fakeDocs.get(args[0]))
  if (name === 'UpdateDocument') {
    const [doc, version] = args
    const stored = fakeDocs.get(doc.id)
    if (stored.version !== version) throw new Error('conflict: version mismatch')
    const updated = { ...structuredClone(doc), version: version + 1 }
    fakeDocs.set(doc.id, updated)
    return structuredClone(updated)
  }
  if (name === 'ListRevisionSummaries') return []
  if (name === 'CreateSnapshot') {
    const [req] = args
    const stored = fakeDocs.get(req.id)
    if (stored.version !== req.version) throw new Error('conflict: version mismatch')
    return { id: 'snap-1', documentId: req.id, version: req.version }
  }
  if (name === 'RestoreRevision') {
    const [req] = args
    const stored = fakeDocs.get(req.id)
    if (stored.version !== req.version) throw new Error('conflict: version mismatch')
    const restored = { ...stored, body: 'Restored body', version: stored.version + 1 }
    fakeDocs.set(req.id, restored)
    return structuredClone(restored)
  }
  return null
}

const stubRuntime = {
  name: 'stub-edzet-history',
  enforce: 'pre',
  resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-history' },
  load(id) {
    if (id === '\0edzet-history') return `
      export class RuntimeError extends Error {}
      export const Call = { ByName: (...args) => globalThis.__edzetHistoryCall(...args), RuntimeError }
      export class CancellablePromise extends Promise { cancel() {} }
      export const Browser = { OpenURL: async () => undefined }
      export const Clipboard = { SetText: async () => true, Text: async () => '' }
      export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
      export const isDesktopRuntime = () => false`
  },
}

let server, editor
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-edit-history', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntime],
    optimizeDeps: { noDiscovery: true },
  })
  editor = (await server.ssrLoadModule('/src/lib/stores/editor.svelte.ts')).editor
})
after(async () => { await server?.close() })

test('editor store preserves Docs undo across local save, clears on external reload and restore, and syncs sheet versions', async () => {
  fakeDocs.set('doc-1', {
    id: 'doc-1', version: 1, title: 'My Note', body: 'Start', kind: 'note',
    direction: 'auto', layout: null, projectId: 'p1', folderId: null, styleId: null, position: 0,
    createdAt: '2026-12-15T00:00:00Z', updatedAt: '2026-12-15T00:00:00Z', deletedAt: null,
  })
  await editor.open('doc-1')
  assert.equal(editor.canUndo, false)

  // Discrete text + layout edits
  editor.editDocument({ body: 'Start updated' }, { key: '', activeBlock: 0, beforeCaretStart: 5, beforeCaretEnd: 5 })
  assert.equal(editor.canUndo, true)
  editor.patchLayout({ page: { size: 'A4' } })

  // Local flush/autosave preserves undo stack!
  assert.equal(await editor.flush(), true)
  assert.equal(editor.canUndo, true)

  // Undo layout, then undo text
  assert.equal(editor.undo(), true)
  assert.equal(editor.draft.document.body, 'Start updated')
  assert.equal(editor.undo(), true)
  assert.equal(editor.draft.document.body, 'Start')
  assert.equal(editor.lastRestore?.caretStart, 5)
  assert.equal(editor.canRedo, true)

  // Redo and flush before external AI edit
  assert.equal(editor.redo(), true)
  assert.equal(await editor.flush(), true)
  assert.equal(editor.canUndo, true)

  // External same-document reload (AI edit) clears Docs undo/redo stack
  const remote = { ...fakeDocs.get('doc-1'), version: 9, body: 'Edited by AI' }
  fakeDocs.set('doc-1', remote)
  await editor.reconcile('doc-1', 9, 'p1')
  assert.equal(editor.draft.document.body, 'Edited by AI')
  assert.equal(editor.canUndo, false)
  assert.equal(editor.canRedo, false)

  // Spreadsheet version syncing prevents version mismatch on snapshot/restore
  fakeDocs.set('sheet-1', {
    id: 'sheet-1', version: 3, title: 'Budget', body: '{}', kind: 'spreadsheet',
    direction: 'ltr', layout: null, projectId: 'p1', folderId: null, styleId: null, position: 1,
    createdAt: '2026-12-15T00:00:00Z', updatedAt: '2026-12-15T00:00:00Z', deletedAt: null,
  })
  await editor.open('sheet-1')
  // Simulate SpreadsheetView saving directly and bumping version to 6
  const detach = editor.attach(async () => {
    fakeDocs.set('sheet-1', { ...fakeDocs.get('sheet-1'), version: 6 })
    editor.syncExternalVersion('sheet-1', 6)
    return true
  })
  try {
    assert.equal(await editor.snapshot('Before Q4 update'), true)
    assert.equal(await editor.restore('snap-1'), true)
    assert.equal(editor.draft.document.version, 7)
  } finally {
    detach()
  }
})

// ---- Structural UI contract checks ----

test('UI components wire IME guard, Masthead history for all 3 modes, WebKit scroll rules, and Chat turn checkpoints', () => {
  const thaana = read('../src/lib/editor/ThaanaEditor.svelte')
  assert.match(thaana, /event\.isComposing \|\| composing \|\| event\.keyCode === 229/)
  assert.match(thaana, /handleUndoRedoKey\(event, true\)/)
  assert.match(thaana, /handleUndoRedoKey\(event, false\)/)

  const masthead = read('../src/lib/components/Masthead.svelte')
  assert.match(masthead, /\{#if titleShown\}\s*<IconButton label=\{t\('history'\)\}/)
  assert.match(masthead, /tool === 'history'\}\s*\{#key studio\.document\?\.id\}/)
  assert.match(masthead, /aria-label="Undo"[^]*?onclick=\{\(\) => \{ close\(\); editor\.undo\(\) \}\}/)
  assert.match(masthead, /aria-label="Redo"[^]*?onclick=\{\(\) => \{ close\(\); editor\.redo\(\) \}\}/)

  const historyPopover = read('../src/lib/popovers/HistoryOptions.svelte')
  assert.match(historyPopover, /class="revisions-scroll"/)
  assert.match(historyPopover, /\.revisions\s*\{[^}]*align-content:\s*start;[^}]*grid-auto-rows:\s*max-content;/)
  assert.match(historyPopover, /\.revision\s*\{[^}]*flex:\s*none;/)

  const chat = read('../src/lib/ai/BottomChat.svelte')
  assert.match(chat, /writing\.ListRunRevisions\(docId, ids\)/)
  assert.match(chat, /View changes/)
  assert.match(chat, /Revert/)
})

test('document capsule exposes tools on demand and keeps preview read-only', async () => {
  const { render } = await server.ssrLoadModule('svelte/server')
  const { createRawSnippet } = await server.ssrLoadModule('svelte')
  const Status = (await server.ssrLoadModule('/src/lib/components/Status.svelte')).default
  const strip = (toolsOpen, mode = 'documents') => render(Status, { props: {
    mode, toolsOpen, ontoggletools() {},
    exportMenu: createRawSnippet(() => ({ render: () => '<button>Export</button>' })),
    formatting: createRawSnippet(() => ({ render: () => '<button>Format text</button>' })),
    actions: createRawSnippet(() => ({ render: () => '<button>Page setup</button>' })),
  } }).body
  const defaultStrip = strip(false)
  assert.match(defaultStrip, /Reading[^]*Editing[^]*Source[^]*aria-label="Document view"/)
  assert.match(defaultStrip, /<button[^>]*aria-label="Document view"[^>]*role="combobox"/)
  assert.equal(editor.pageMode, false)
  assert.match(strip(false), /class="capsule[^"]*"/)
  assert.match(strip(false), /title="[^"]*words? · [^"]*characters? · [^"]*"[^>]*>[0-9,]+w</)
  assert.match(strip(true), /aria-label="Page mode" aria-pressed="false"/)
  editor.togglePageMode()
  assert.match(strip(true), /aria-label="Page mode" aria-pressed="true"/)
  editor.togglePageMode()
  assert.equal(editor.pageMode, false)
  assert.match(strip(false), /aria-label="Document tools" aria-expanded="false"/)
  assert.match(strip(false), /title="Document tools, Page mode and Export"/)
  assert.doesNotMatch(strip(false), /id="document-tools"|Format text|Page setup|aria-label="Page mode"|>Export</)
  assert.match(strip(true), /id="document-tools"[^]*Format text[^]*Page setup[^]*Page mode[^]*Export/)
  assert.match(strip(true), /aria-expanded="true" aria-controls="document-tools"/)
  for (const mode of ['presentations', 'spreadsheets']) {
    assert.doesNotMatch(strip(true, mode), /Document tools|Page mode|Format text|Page setup/)
  }
  const previous = editor.view
  try {
    editor.view = 'source'
    assert.doesNotMatch(strip(true), /Format text/)
    editor.view = 'reading'
    assert.match(strip(true), /Page setup/)
    assert.doesNotMatch(strip(true), /Page mode/)
    assert.doesNotMatch(strip(true), /Format text/)
  } finally { editor.view = previous }
})

test('document typing fades the dock until 1.2s after the last input and resets on teardown', async t => {
  const { watchDocumentTyping } = await server.ssrLoadModule('/src/lib/components/Status.svelte')
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const pane = new EventTarget()
  let typing = false
  const stop = watchDocumentTyping(pane, value => { typing = value })
  function input(field) {
    pane.closest = selector => selector.split(', ').includes(field) ? pane : null
    pane.dispatchEvent(new Event('input'))
  }
  input('.workspace-error')
  assert.equal(typing, false)
  input('.writing-body')
  assert.equal(typing, true)
  t.mock.timers.tick(1000)
  input('.markdown-source')
  t.mock.timers.tick(1199)
  assert.equal(typing, true)
  t.mock.timers.tick(1)
  assert.equal(typing, false)
  input('.writing-body')
  stop()
  input('.writing-body')
  assert.equal(typing, false)
})
