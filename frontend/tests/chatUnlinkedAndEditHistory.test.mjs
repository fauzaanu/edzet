// Unlinked (cross-folder) chats and History Edit Mode (synthetic conversation history).
// Run with: node --test frontend/tests/chatUnlinkedAndEditHistory.test.mjs
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server
let render
let BottomChat
let ChatHistory
let HistoryEditor
let studioStore
let chatThreadsMod

before(async () => {
  globalThis.__chatMock = {
    created: [],
    listed: [],
    replaced: [],
    threads: new Map(),
    messages: new Map(),
  }

  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chatUnlinkedAndEditHistory', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte(), {
      name: 'chat-unlinked-edit-fixture',
      transform(_, id) {
        if (!id.endsWith('/desktop/chatservice.ts')) return
        return `
          export const ListThreads = async request => {
            globalThis.__chatMock.listed.push(request)
            const all = [...globalThis.__chatMock.threads.values()]
            const items = all.filter(t => request.unlinked ? !t.projectId : t.projectId === request.projectId)
            return { items }
          }
          export const GetThread = async id => {
            const t = globalThis.__chatMock.threads.get(id)
            if (!t) throw new Error('chat thread not found')
            return { ...t }
          }
          export const ListMessages = async id => ({
            items: [...(globalThis.__chatMock.messages.get(id) ?? [])].reverse(),
          })
          export const ListSubagents = async () => []
          export const CreateThread = async request => {
            globalThis.__chatMock.created.push(request)
            const id = (request.unlinked ? 'unlinked-' : 'proj-') + globalThis.__chatMock.created.length
            const thread = {
              id,
              projectId: request.unlinked ? '' : request.projectId,
              documentId: '',
              parentThreadId: '',
              relation: 'chat',
              rootThreadId: id,
              depth: 0,
              title: request.title || '',
              skillMode: request.skillMode || 'manual',
              skillNames: request.skillNames ?? [],
              subagentsEnabled: request.subagentsEnabled ?? true,
              harness: request.harness || '',
              model: request.model || '',
              effort: request.effort || '',
              messageCount: 0,
              createdAt: '2026-12-30T08:00:00Z',
              updatedAt: '2026-12-30T08:00:00Z',
            }
            globalThis.__chatMock.threads.set(id, thread)
            globalThis.__chatMock.messages.set(id, [])
            return thread
          }
          export const ReplaceHistory = async (threadID, messages) => {
            globalThis.__chatMock.replaced.push({ threadID, messages })
            const stored = (messages ?? []).map((m, idx) => ({
              id: 'syn-' + (idx + 1),
              threadId: threadID,
              seq: idx + 1,
              role: m.role,
              text: m.text,
              status: 'done',
              origin: 'synthetic',
              attachments: [],
              activity: '[]',
              thoughts: '[]',
              createdAt: '2026-12-30T08:05:00Z',
            }))
            globalThis.__chatMock.messages.set(threadID, stored)
            const existing = globalThis.__chatMock.threads.get(threadID)
            if (existing) {
              existing.messageCount = stored.length
              existing.sessions = {}
              if (!existing.title && stored.length) existing.title = stored[0].text.slice(0, 60)
            }
            return stored
          }
        `
      },
    }],
    optimizeDeps: { noDiscovery: true },
  })

  const load = path => server.ssrLoadModule(path)
  ;({ render } = await load('svelte/server'))
  BottomChat = (await load('/src/lib/ai/BottomChat.svelte')).default
  ChatHistory = (await load('/src/lib/ai/ChatHistory.svelte')).default
  HistoryEditor = (await load('/src/lib/ai/HistoryEditor.svelte')).default
  ;({ studio: studioStore } = await load('/src/lib/stores/workspace.svelte.ts'))
  chatThreadsMod = await load('/src/lib/stores/chatThreads.svelte.ts')
})

after(async () => {
  delete globalThis.__chatMock
  await server?.close()
})

test('unlinked threads persist via CreateThread/ListThreads with unlinked=true and survive folder switches', async () => {
  const { chatThreads, UNLINKED_SCOPE } = chatThreadsMod
  const prevFolder = studioStore.folder
  try {
    studioStore.folder = { path: '/tmp/folder-a', name: 'Folder A', workspace: { id: 'proj-a', name: 'Folder A' } }
    chatThreads.startUnlinkedChat()
    assert.equal(chatThreads.unlinkedActive, true)

    const thread = await chatThreads.ensureThread(UNLINKED_SCOPE, { harness: 'claude', model: 'sonnet', effort: '' })
    assert.equal(thread.projectId, '')
    assert.equal(globalThis.__chatMock.created.at(-1).unlinked, true)
    assert.equal(chatThreads.activeThread(UNLINKED_SCOPE)?.id, thread.id)

    // Unlinked chat stays active and displays muted Unlinked indicator even when switching folders.
    studioStore.folder = { path: '/tmp/folder-b', name: 'Folder B', workspace: { id: 'proj-b', name: 'Folder B' } }
    const { body } = render(BottomChat, { props: { open: true, onclose() {}, onsetup() {} } })
    assert.match(body, /data-scope-kind="unlinked"/)
    assert.match(body, /Unlinked/)
    assert.match(body, /Folder-linked chats are recommended/)
    assert.match(body, /Ask across folders/)

    // Returning to folder exits unlinked mode back to the open folder.
    chatThreads.exitUnlinked()
    const folderHtml = render(BottomChat, { props: { open: true, onclose() {}, onsetup() {} } }).body
    assert.match(folderHtml, /data-scope-kind="project"/)
    assert.match(folderHtml, /Folder B/)
  } finally {
    chatThreads.exitUnlinked()
    studioStore.folder = prevFolder
  }
})

test('ChatHistory exposes subtle Unlinked filter and New unlinked chat action without displacing New chat', () => {
  const { body } = render(ChatHistory, {
    props: {
      projectId: 'proj-a',
      activeThreadId: '',
      unlinked: false,
      onclose() {},
      onopen() {},
      onnew() {},
      onnewunlinked() {},
    },
  })
  assert.match(body, /New chat/)
  assert.match(body, /Unlinked/)
  assert.match(body, /New unlinked chat/)
  assert.match(body, /folder-linked chats are recommended/i)
})

test('replaceHistory saves synthetic turns, refreshes messages, and BottomChat labels them subtly as Crafted', async () => {
  const { chatThreads, UNLINKED_SCOPE } = chatThreadsMod
  const prevFolder = studioStore.folder
  try {
    studioStore.folder = { path: '/tmp/folder-a', name: 'Folder A', workspace: { id: 'proj-a', name: 'Folder A' } }
    chatThreads.startUnlinkedChat()
    const thread = await chatThreads.ensureThread(UNLINKED_SCOPE, { harness: 'codex', model: '', effort: '' })

    const stored = await chatThreads.replaceHistory(thread.id, [
      { role: 'user', text: 'Summarize the Q4 brief in Dhivehi.' },
      { role: 'assistant', text: 'ކުރު ޚުލާޞާ ތައްޔާރުކޮށްފިން.' },
    ])
    assert.equal(stored.length, 2)
    assert.equal(globalThis.__chatMock.replaced.at(-1).threadID, thread.id)
    assert.equal(chatThreads.messages[thread.id].items.length, 2)
    assert.equal(chatThreads.messages[thread.id].items[0].origin, 'synthetic')
    assert.equal(chatThreads.messages[thread.id].items[1].origin, 'synthetic')

    const { body } = render(BottomChat, { props: { open: true, onclose() {}, onsetup() {} } })
    assert.match(body, /aria-label="Edit conversation history"/)
    assert.match(body, /Summarize the Q4 brief in Dhivehi\./)
    assert.match(body, /ކުރު ޚުލާޞާ ތައްޔާރުކޮށްފިން\./)
    assert.equal((body.match(/>Crafted</g) ?? []).length, 2)
  } finally {
    chatThreads.exitUnlinked()
    studioStore.folder = prevFolder
  }
})

test('HistoryEditor renders editable User/Assistant turns with dir=auto, reorder/delete controls, and Add pair', () => {
  const { body } = render(HistoryEditor, {
    props: {
      initial: [
        { id: 'm1', role: 'user', text: 'First question' },
        { id: 'm2', role: 'assistant', text: 'ދިވެހި ޖަވާބު' },
      ],
      onsave() {},
      oncancel() {},
    },
  })
  assert.match(body, /Edit history/)
  assert.match(body, /reset the provider session/)
  assert.match(body, /Move turn 1 up/)
  assert.match(body, /Move turn 2 down/)
  assert.match(body, /Delete turn 1/)
  assert.match(body, /Add pair/)
  assert.match(body, /dir="auto"/)
  assert.match(body, /First question/)
  assert.match(body, /ދިވެހި ޖަވާބު/)
})
