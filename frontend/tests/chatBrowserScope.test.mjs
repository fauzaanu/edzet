// Project chat identity stays stable while each turn follows the visible file.
// Run with: npm test --prefix frontend
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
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
let chatThreadsMod

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chatBrowserScope', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [{
      name: 'chat-project-fixture',
      transform(_, id) {
        if (!id.endsWith('/desktop/chatservice.ts')) return
        return `
          export const ListThreads = async request => {
            if (!request.allDocuments || request.documentId || request.includeSubagents) throw Error('not a project query')
            return { items: [{ id: 'legacy', projectId: request.projectId, documentId: 'doc', relation: 'chat' }] }
          }
          export const ListMessages = async id => ({ items: globalThis.timelineFixture?.[id]?.messages ?? [] })
          export const ListSubagents = async id => globalThis.timelineFixture?.[id]?.tasks ?? []
          export const CreateThread = async request => ({...request, id: 'project-thread', relation: 'chat'})
        `
      },
    }],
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
  chatThreadsMod = await load('/src/lib/stores/chatThreads.svelte.ts')
})

after(async () => {
  await server?.close()
})

test('project chat persists across files while each turn targets the visible editor, including Browser', async () => {
  const { resolveChatScope } = chatScopeMod
  const { chatThreads, scopeKey } = chatThreadsMod
  const projectId = 'test-project'
  const doc = { id: 'doc', projectId, kind: 'note' }
  const web = { id: 'web', projectId }
  const resolve = (browserModeActive, editorDocument, activeBrowserFile) =>
    resolveChatScope({ projectId, browserModeActive, editorDocument, activeBrowserFile })
  const start = resolve(false, doc, web).scope
  await chatThreads.loadScope(start)
  assert.equal(chatThreads.activeThread(start)?.id, 'legacy', 'document threads remain accessible')
  for (const [turn, kind, id] of [
    [resolve(true, doc, web), 'browser', 'web'],
    [resolve(true, doc, null), 'vault', ''],
    [resolve(false, { ...doc, id: 'deck', kind: 'presentation' }), 'presentation', 'deck'],
    [resolve(false, { ...doc, id: 'grid', kind: 'spreadsheet' }), 'spreadsheet', 'grid'],
    [resolve(false, doc), 'document', 'doc'],
    [resolve(false, { ...doc, projectId: 'old' }), 'vault', ''],
    [resolve(true, doc, { ...web, projectId: 'old' }), 'vault', ''],
  ]) {
    assert.equal(turn.kind, kind)
    assert.deepEqual(turn.scope, { projectId, documentId: id })
    assert.equal(scopeKey(turn.scope), scopeKey(start))
    assert.equal(chatThreads.activeThread(turn.scope)?.id, 'legacy')
  }
  assert.equal(chatThreads.activeThread({ ...start, projectId: 'another-project' }), undefined)
  chatThreads.newChat(start)
  await chatThreads.updateSettings(start, { skills: ['chosen'] })
  assert.deepEqual(chatThreads.settings(resolve(true, doc, web).scope).skills, ['chosen'])
  const created = await chatThreads.ensureThread(resolve(true, doc, web).scope, { harness: 'codex', model: '', effort: '' })
  assert.equal(created.documentId, '')
  assert.equal(created.projectId, projectId)
  assert.equal(chatThreads.activeThread(start)?.id, created.id)
  assert.deepEqual(chatThreads.threadsFor(start).map(item => item.id).sort(), ['legacy', 'project-thread'])
  chatThreads.setActive(chatThreads.threads.legacy)
  assert.equal(chatThreads.activeThread(resolve(true, doc, web).scope)?.id, 'legacy')
})

test('a new project renders an editable chat composer before its first file or thread', () => {
  const folder = studioStore.folder
  const docs = studioStore.documents
  const draft = editorStore.draft
  try {
    studioStore.folder = { path: '/tmp/empty', name: 'Empty', workspace: { id: 'empty', name: 'Empty' } }
    studioStore.documents = []
    editorStore.draft = null
    const { body } = render(BottomChat, { props: { open: true, onclose() {}, onsetup() {} } })
    const input = body.match(/<textarea[^>]*aria-label="Chat message"[^>]*>/)?.[0]
    assert.ok(input, 'composer is available on the first render')
    assert.match(input, /Ask about this project/)
    assert.match(body, /without opening a file/)
    assert.doesNotMatch(input, /disabled|readonly/)
  } finally {
    studioStore.folder = folder
    studioStore.documents = docs
    editorStore.draft = draft
  }
})

test('Composer shelf identifies the project and current file in Docs, Browser and empty Browser mode', () => {
  const prevList = pluginsStore.list
  const prevMode = workspaceModeStore.current
  const prevFolder = studioStore.folder
  const prevDocs = studioStore.documents
  const prevDraft = editorStore.draft
  const prevBrowserFile = browserStore.activeFile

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

    const renderChat = () => render(BottomChat, { props: { open: true, onclose() {}, onsetup() {} } }).body
    const checkShelf = file => {
      const html = renderChat()
      const header = html.match(/<header[^>]*class="chat-header[^]*?<\/header>/)?.[0]
      assert.ok(header)
      assert.doesNotMatch(header, /data-scope-kind|edzet_docs/)
      assert.match(html, /<form[^>]*class="composer[^]*aria-label="Message scope"[^]*<textarea/)
      assert.doesNotMatch(html, /scope-separator/)
      assert.match(html, /data-scope-kind="project"/)
      assert.match(html, /<bdi[^>]*dir="auto"[^>]*>edzet_docs<\/bdi>/)
      assert.match(html, /Ask about this project/)
      if (file) {
        assert.match(html, /data-scope-kind="file"[^>]*aria-pressed="false"/)
        assert.ok(html.includes('>' + file.title + '</bdi>'))
      } else assert.doesNotMatch(html, /data-scope-kind="file"/)
      for (const other of [staleDoc, browserDoc]) {
        if (other !== file) assert.ok(!html.includes(other.title))
      }
    }
    checkShelf(browserDoc)
    browserStore.activeFile = null
    checkShelf(null)
    workspaceModeStore.set('documents')
    checkShelf(staleDoc)
    workspaceModeStore.set(browserFeatureMod.BROWSER_TAB_MODE)
    const historyHtml = render(ChatHistory, {
      props: { projectId: 'proj-1', activeThreadId: '', onclose() {}, onopen() {}, onnew() {} },
    }).body
    assert.match(historyHtml, /Search chats/)
    assert.doesNotMatch(historyHtml, /This browser|This document|All in folder/)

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
  }
})

test('switching chats and reopening stored turns keeps cards in their own parent and wake runs', async () => {
  const { chatThreads } = chatThreadsMod
  const projectId = 'timeline-project'
  const folder = studioStore.folder
  const thread = { projectId, id: 'timeline', documentId: '', relation: 'chat' }
  const message = (seq, runId, title, origin = '') => ({
    seq, id: runId, runId, role: 'assistant', text: title, origin, harness: 'codex',
    activity: JSON.stringify([
      { kind: 'mcp', callId: 'delegate-' + runId, toolName: 'edzet_delegate_task', status: 'Done' },
      { kind: 'mcp', callId: 'later-' + runId, toolName: 'edzet_get_document', status: 'Done' },
    ]),
  })
  const task = (parentRunId, title) => ({
    parentRunId, title, taskId: parentRunId, parentThreadId: thread.id, childThreadId: 'child-' + parentRunId,
    status: 'done', harness: 'codex', role: 'review', createdAt: '2026-01-01T10:00:00Z',
  })
  const tasks = [task('wake', 'Review edits'), task('first', 'Check references')]
  globalThis.timelineFixture = {
    timeline: { messages: [message(2, 'wake', 'Final reply', 'wake'), message(1, 'first', 'Initial reply')], tasks },
  }
  try {
    studioStore.folder = { name: 'Sample', workspace: { id: projectId } }
    // Only the most recent child reported a change while this chat was hidden.
    chatThreads.subagents.timeline = [tasks[0]]
    const show = async next => {
      chatThreads.setActive(next)
      await new Promise(resolve => setImmediate(resolve))
      return render(BottomChat, { props: { open: true, onclose() {}, onsetup() {} } }).body
    }
    const check = body => {
      assert.match(body, /Check references.*Show 1 tool call.*Initial reply.*After sub-agents.*Review edits.*Show 1 tool call.*Final reply/s)
      assert.equal(body.match(/data-subagent=/g)?.length, 2)
    }
    check(await show(thread))
    assert.doesNotMatch(await show({ ...thread, id: 'different' }), /Check references|Review edits/)
    delete chatThreads.messages.timeline
    delete chatThreads.subagents.timeline
    check(await show(thread))
  } finally {
    studioStore.folder = folder
    delete globalThis.timelineFixture
  }
})

test('composer Send button stays available while switching files or while sub-agents are running after a wake turn settles', async () => {
  const { chatThreads } = chatThreadsMod
  const { assistant } = await server.ssrLoadModule('/src/lib/stores/assistant.svelte.ts')
  const folder = studioStore.folder
  const prevSwitching = studioStore.switching
  const projectId = 'composer-send-project'
  const thread = { projectId, id: 'wake-thread', documentId: '', relation: 'chat', harness: 'codex', model: 'gpt-5', subagentsEnabled: true }
  try {
    studioStore.folder = { path: '/tmp/composer', name: 'Composer', workspace: { id: projectId, name: 'Composer' } }
    chatThreads.setActive(thread)
    // Simulate a settled wake run still lingering in chatThreads.runs alongside active parallel subagents and a file switch.
    assistant.runs['settled-wake'] = {
      id: 'settled-wake', remote: false, sequence: 1, status: 'done', text: 'Done', sessionId: '',
      thinking: '', activity: [], error: '', connectionError: '', stopRequested: false, settled: true,
    }
    chatThreads.runs[thread.id] = 'settled-wake'
    chatThreads.subagents[thread.id] = [
      {
        taskId: 'sub-1', parentThreadId: thread.id, childThreadId: 'c1', parentRunId: 'settled-wake', childRunId: 'cr1',
        role: 'general', mode: 'async', title: 'Research one', task: 'Work', harness: 'codex', model: '', effort: '',
        status: 'running', workState: 'working', summary: '', resultTruncated: false, error: '', delivered: false,
        createdAt: '2026-01-01T10:00:00Z',
      },
      {
        taskId: 'sub-2', parentThreadId: thread.id, childThreadId: 'c2', parentRunId: 'settled-wake', childRunId: 'cr2',
        role: 'general', mode: 'async', title: 'Research two', task: 'Work', harness: 'codex', model: '', effort: '',
        status: 'running', workState: 'working', summary: '', resultTruncated: false, error: '', delivered: false,
        createdAt: '2026-01-01T10:00:01Z',
      },
    ]
    studioStore.switching = true
    const { body } = render(BottomChat, { props: { open: true, onclose() {}, onsetup() {} } })
    assert.match(body, /aria-label="Send"/, 'Send button renders when the parent run is settled instead of disappearing')
    assert.doesNotMatch(body, /aria-label="Stop"/, 'settled wake run does not render a stale Stop button')
    // Composer controls must not stay disabled once the parent run has settled.
    assert.match(body, /aria-label="Chat options"/)
    assert.doesNotMatch(body, /aria-label="Chat options"[^>]*disabled/)
    assert.match(body, /aria-label="Cancel all running sub-agents"/)
    assert.match(body, /aria-label="Cancel sub-agent Research one"/)
  } finally {
    delete chatThreads.runs[thread.id]
    delete chatThreads.subagents[thread.id]
    delete assistant.runs['settled-wake']
    studioStore.folder = folder
    studioStore.switching = prevSwitching
  }
})
