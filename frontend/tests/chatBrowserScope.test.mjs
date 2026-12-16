// Headless checks for Chat sidebar scope resolution, header icon/tooltip/copy,
// ChatHistory filter labels, and browser-file thread scoping (issue #127).
// Run with: npm test --prefix frontend
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server
let render
let chatScopeMod
let BottomChat
let ChatHistory
let browserStore
let browserFeatureMod
let editorStore
let studioStore
let pluginsStore
let workspaceModeStore
let presenceStore
let chatThreadsMod

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chatBrowserScope', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  const load = path => server.ssrLoadModule(path)
  ;({ render } = await load('svelte/server'))
  chatScopeMod = await load('/src/lib/ai/chatScope.ts')
  BottomChat = (await load('/src/lib/ai/BottomChat.svelte')).default
  ChatHistory = (await load('/src/lib/ai/ChatHistory.svelte')).default
  ;({ browserStore } = await load('/src/lib/stores/browser.svelte.ts'))
  browserFeatureMod = await load('/src/lib/browser/feature.svelte.ts')
  ;({ editor: editorStore } = await load('/src/lib/stores/editor.svelte.ts'))
  ;({ studio: studioStore } = await load('/src/lib/stores/workspace.svelte.ts'))
  ;({ plugins: pluginsStore } = await load('/src/lib/plugins/runtime.svelte.ts'))
  ;({ workspaceMode: workspaceModeStore } = await load('/src/lib/stores/mode.svelte.ts'))
  ;({ presence: presenceStore } = await load('/src/lib/stores/presence.svelte.ts'))
  chatThreadsMod = await load('/src/lib/stores/chatThreads.svelte.ts')
})

after(async () => {
  await server?.close()
})

test('resolveChatScope binds to active browser file, clears stale doc in empty Browser mode, and switches cleanly across modes', () => {
  const { resolveChatScope, chatScopeCopy, chatScopeTooltip } = chatScopeMod

  const staleDoc = { id: 'doc-stale', projectId: 'proj-1', title: 'މަސައްކަތުގެ ރިޕޯޓު', kind: 'note' }
  const browserA = { id: 'web-1', projectId: 'proj-1', title: 'Fauzaan' }
  const browserB = { id: 'web-2', projectId: 'proj-1', title: 'Maldivian Software' }
  const deckDoc = { id: 'ppt-1', projectId: 'proj-1', title: 'Pitch Deck', kind: 'presentation' }
  const sheetDoc = { id: 'sheet-1', projectId: 'proj-1', title: 'Budget', kind: 'spreadsheet' }
  const documents = [
    staleDoc,
    { ...browserA, kind: 'browser' },
    { ...browserB, kind: 'browser' },
    deckDoc,
    sheetDoc,
  ]

  // 1. Browser mode with active browser file A -> scopes to A, never stale DOC.
  const activeA = resolveChatScope({
    browserModeActive: true,
    activeBrowserFile: browserA,
    editorDocument: staleDoc,
    documents,
    projectId: 'proj-1',
  })
  assert.deepEqual(activeA.scope, { projectId: 'proj-1', documentId: 'web-1' })
  assert.equal(activeA.kind, 'browser')
  assert.equal(activeA.document?.title, 'Fauzaan')
  assert.equal(chatScopeTooltip(activeA.kind, 'Fauzaan'), 'Browser: Fauzaan')
  assert.equal(chatScopeCopy(activeA.kind).placeholder, 'Ask about this browser trail…')
  assert.equal(chatScopeCopy(activeA.kind).historyHere, 'This browser')

  // 2. Switching to browser file B updates scope & title immediately.
  const activeB = resolveChatScope({
    browserModeActive: true,
    activeBrowserFile: browserB,
    editorDocument: staleDoc,
    documents,
    projectId: 'proj-1',
  })
  assert.deepEqual(activeB.scope, { projectId: 'proj-1', documentId: 'web-2' })
  assert.equal(activeB.kind, 'browser')
  assert.equal(activeB.document?.title, 'Maldivian Software')

  // 3. Browser mode with NO active browser file (empty state) -> vault scope, NEVER stale DOC.
  const emptyBrowser = resolveChatScope({
    browserModeActive: true,
    activeBrowserFile: null,
    editorDocument: staleDoc,
    documents,
    projectId: 'proj-1',
  })
  assert.deepEqual(emptyBrowser.scope, { projectId: 'proj-1', documentId: '' })
  assert.equal(emptyBrowser.kind, 'vault')
  assert.equal(emptyBrowser.document, undefined)

  // 4. Leaving Browser mode back to Docs / Slides / Sheets binds to editorDocument with matching kind.
  const inDocs = resolveChatScope({
    browserModeActive: false,
    activeBrowserFile: browserA,
    editorDocument: staleDoc,
    documents,
    projectId: 'proj-1',
  })
  assert.deepEqual(inDocs.scope, { projectId: 'proj-1', documentId: 'doc-stale' })
  assert.equal(inDocs.kind, 'document')
  assert.equal(chatScopeTooltip(inDocs.kind, staleDoc.title), `Document: ${staleDoc.title}`)

  const inSlides = resolveChatScope({
    browserModeActive: false,
    activeBrowserFile: browserA,
    editorDocument: deckDoc,
    documents,
    projectId: 'proj-1',
  })
  assert.equal(inSlides.kind, 'presentation')
  assert.equal(chatScopeTooltip(inSlides.kind, 'Pitch Deck'), 'Presentation: Pitch Deck')
  assert.equal(chatScopeCopy(inSlides.kind).historyHere, 'This presentation')

  const inSheets = resolveChatScope({
    browserModeActive: false,
    activeBrowserFile: browserA,
    editorDocument: sheetDoc,
    documents,
    projectId: 'proj-1',
  })
  assert.equal(inSheets.kind, 'spreadsheet')
  assert.equal(chatScopeTooltip(inSheets.kind, 'Budget'), 'Spreadsheet: Budget')
  assert.equal(chatScopeCopy(inSheets.kind).historyHere, 'This spreadsheet')

  // 5. Pinned chatScope targeting a browser file keeps browser kind & title.
  const pinnedBrowser = resolveChatScope({
    pinned: { projectId: 'proj-1', documentId: 'web-2' },
    browserModeActive: false,
    activeBrowserFile: null,
    editorDocument: staleDoc,
    documents,
    projectId: 'proj-1',
  })
  assert.deepEqual(pinnedBrowser.scope, { projectId: 'proj-1', documentId: 'web-2' })
  assert.equal(pinnedBrowser.kind, 'browser')
  assert.equal(pinnedBrowser.document?.title, 'Maldivian Software')
})

test('BottomChat and ChatHistory SSR-render Globe scope pill, browser copy, and vault fallback when Browser mode is active', () => {
  const prevList = pluginsStore.list
  const prevMode = workspaceModeStore.current
  const prevFolder = studioStore.folder
  const prevDocs = studioStore.documents
  const prevDraft = editorStore.draft
  const prevBrowserFile = browserStore.activeFile
  const prevChatScope = presenceStore.chatScope

  const unregisterTab = workspaceModeStore.registerTab({
    id: browserFeatureMod.BROWSER_TAB_MODE,
    pluginId: 'browser',
    label: 'Browser',
    title: 'Browser',
    icon: 'Globe',
    slot: true,
    openOnLoad: false,
  })

  try {
    pluginsStore.list = [{ id: 'browser', name: 'Browser', enabled: true, error: '' }]
    studioStore.folder = { path: '/tmp/edzet_docs', name: 'edzet_docs', workspace: { id: 'proj-1', name: 'edzet_docs' } }
    const staleDoc = {
      id: 'doc-stale',
      projectId: 'proj-1',
      folderId: null,
      kind: 'note',
      title: 'މަސައްކަތުގެ ރިޕޯޓު 6',
      body: 'Old doc body',
      version: 1,
      position: 0,
      updatedAt: '2026-12-16T09:00:00Z',
    }
    const browserDoc = {
      id: 'web-fauzaan',
      projectId: 'proj-1',
      folderId: null,
      kind: 'browser',
      title: 'Fauzaan',
      body: '',
      version: 1,
      position: 1,
      updatedAt: '2026-12-16T10:00:00Z',
    }
    studioStore.documents = [staleDoc, browserDoc]
    editorStore.draft = { document: staleDoc, clean: staleDoc, dirty: false }
    presenceStore.chatScope = null

    // Switch into Browser mode with Fauzaan open while staleDoc remains in editor.draft underneath.
    workspaceModeStore.set(browserFeatureMod.BROWSER_TAB_MODE)
    browserStore.activeFile = {
      id: 'web-fauzaan',
      projectId: 'proj-1',
      folderId: null,
      title: 'Fauzaan',
      version: 1,
      updatedAt: '2026-12-16T10:00:00Z',
      meta: { activeNode: 'n1', zoom: 1, appearance: 'system', viewport: 'responsive' },
      nodes: [{ id: 'n1', parentId: '', title: 'Google', url: 'https://www.google.com', active: true }],
      annotations: [],
    }

    const html = render(BottomChat, {
      props: { open: true, onclose: () => {}, onsetup: () => {} },
    }).body
    assert.ok(html.includes('data-scope-kind="browser"'), 'scope pill marks browser kind')
    assert.ok(html.includes('title="Browser: Fauzaan"'), 'scope pill tooltip uses Browser prefix + active browser title')
    assert.match(html, /<bdi\b[^>]*\bdir="auto"[^>]*>Fauzaan<\/bdi>/, 'scope pill displays active browser title with dir=auto')
    assert.ok(html.includes('Ask about this browser trail'), 'empty state uses browser trail copy')
    assert.ok(!html.includes('މަސައްކަތުގެ ރިޕޯޓު 6'), 'stale DOC title must never leak into Browser chat header')

    // ChatHistory modal for browser scope shows "This browser" filter segment.
    const historyHtml = render(ChatHistory, {
      props: {
        scope: { projectId: 'proj-1', documentId: 'web-fauzaan' },
        scopeKind: 'browser',
        activeThreadId: '',
        onclose: () => {},
        onopen: () => {},
        onnew: () => {},
      },
    }).body
    assert.ok(historyHtml.includes('This browser'), 'ChatHistory uses "This browser" filter for kind: browser scope')
    assert.ok(!historyHtml.includes('>This document<'), 'ChatHistory does not label browser scope as "This document"')

    // Empty Browser mode (no activeFile) falls back to vault scope and never leaks stale DOC.
    browserStore.activeFile = null
    const emptyBrowserHtml = render(BottomChat, {
      props: { open: true, onclose: () => {}, onsetup: () => {} },
    }).body
    assert.ok(emptyBrowserHtml.includes('data-scope-kind="vault"'), 'empty Browser mode falls back to vault scope')
    assert.ok(emptyBrowserHtml.includes('title="Vault: edzet_docs"'), 'vault scope tooltip names folder')
    assert.ok(!emptyBrowserHtml.includes('މަސައްކަތުގެ ރިޕޯޓު 6'), 'stale DOC title must not leak in empty Browser mode')

    // resolveScopeKind for a folder chat in Browser mode returns 'browser', not hidden core mode.
    assert.equal(chatThreadsMod.resolveScopeKind({ projectId: 'proj-1', documentId: '' }), 'browser')
  } finally {
    unregisterTab()
    pluginsStore.list = prevList
    workspaceModeStore.set(prevMode)
    studioStore.folder = prevFolder
    studioStore.documents = prevDocs
    editorStore.draft = prevDraft
    browserStore.activeFile = prevBrowserFile
    presenceStore.chatScope = prevChatScope
  }
})
