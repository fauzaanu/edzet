// Headless unit tests for Chat focus priority guards (issue #166).
// Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const store = new Map()
globalThis.localStorage ??= {
  getItem: key => store.get(key) ?? null,
  setItem: (key, value) => store.set(key, String(value)),
  removeItem: key => store.delete(key),
}

let server, chatFocus, layout, DesignEditor
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chat-focus', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    plugins: [svelte()],
  })
  chatFocus = await server.ssrLoadModule('/src/lib/ai/chatFocus.ts')
  ;({ layout } = await server.ssrLoadModule('/src/lib/stores/layout.svelte.ts'))
  ;({ DesignEditor } = await server.ssrLoadModule('/src/lib/design/design.svelte.ts'))
})
after(() => server?.close())

class FakeNode {
  constructor({ id = '', tag = 'div', parent = null, hidden = false, inert = false, classes = [], attrs = {} } = {}) {
    this.id = id
    this.tagName = tag.toUpperCase()
    this.parentElement = parent
    this.hidden = hidden
    this.inert = inert
    this.classes = new Set(classes)
    this.attrs = { ...attrs }
    this.isConnected = true
    this.focusCalls = 0
    this.blurCalls = 0
    this.selectionStart = null
    this.selectionEnd = null
    this.selectionDirection = 'none'
    this._listeners = new Map()
  }

  hasAttribute(name) {
    if (name === 'hidden') return this.hidden
    if (name === 'inert') return this.inert
    return Object.prototype.hasOwnProperty.call(this.attrs, name)
  }

  contains(other) {
    let cur = other
    while (cur) {
      if (cur === this) return true
      cur = cur.parentElement
    }
    return false
  }

  matchesSimple(part) {
    if (part === '#bottom-chat') return this.id === 'bottom-chat'
    if (part === '[data-chat-pane]') return this.hasAttribute('data-chat-pane')
    if (part === '[data-right-panel]') return this.hasAttribute('data-right-panel')
    if (part === '[hidden]') return this.hidden
    if (part === '[inert]') return this.inert
    if (part === 'textarea') return this.tagName === 'TEXTAREA'
    if (part === 'input') return this.tagName === 'INPUT'
    if (part === 'select') return this.tagName === 'SELECT'
    if (part === '[contenteditable=""]' || part === '[contenteditable="true"]') return this.attrs.contenteditable === 'true'
    if (part.startsWith('.')) return this.classes.has(part.slice(1))
    return false
  }

  matches(selector) {
    for (const raw of selector.split(',').map(s => s.trim())) {
      const tokens = raw.split(/\s+/).filter(Boolean)
      if (tokens.length === 1) {
        if (this.matchesSimple(tokens[0])) return true
      } else if (tokens.length === 2) {
        if (this.matchesSimple(tokens[1])) {
          let ancestor = this.parentElement
          while (ancestor) {
            if (ancestor.matchesSimple(tokens[0])) return true
            ancestor = ancestor.parentElement
          }
        }
      }
    }
    return false
  }

  closest(selector) {
    let cur = this
    while (cur) {
      if (cur.matches(selector)) return cur
      cur = cur.parentElement
    }
    return null
  }

  addEventListener(type, fn, capture = false) {
    const key = `${type}:${Boolean(capture)}`
    if (!this._listeners.has(key)) this._listeners.set(key, new Set())
    this._listeners.get(key).add(fn)
  }

  removeEventListener(type, fn, capture = false) {
    const key = `${type}:${Boolean(capture)}`
    this._listeners.get(key)?.delete(fn)
  }

  listenerCount(type, capture = true) {
    return this._listeners.get(`${type}:${Boolean(capture)}`)?.size ?? 0
  }

  dispatchCapture(type, event = {}) {
    const path = []
    let cur = this
    while (cur) {
      path.unshift(cur)
      cur = cur.parentElement
    }
    const ev = { type, target: this, ...event }
    for (const node of path) {
      for (const fn of [...(node._listeners.get(`${type}:true`) ?? [])]) {
        fn(ev)
      }
    }
  }

  focus() {
    this.focusCalls++
    globalThis.document.activeElement = this
    this.dispatchCapture('focusin')
  }

  blur() {
    this.blurCalls++
    if (globalThis.document.activeElement === this) {
      globalThis.document.activeElement = null
    }
  }

  setSelectionRange(start, end, dir = 'none') {
    this.selectionStart = start
    this.selectionEnd = end
    this.selectionDirection = dir
  }
}

class FakeTextArea extends FakeNode {
  constructor(opts = {}) { super({ ...opts, tag: 'textarea' }) }
}
class FakeInput extends FakeNode {
  constructor(opts = {}) { super({ ...opts, tag: 'input' }) }
}
class FakeSelect extends FakeNode {
  constructor(opts = {}) { super({ ...opts, tag: 'select' }) }
}

function withFakeDOM(fn) {
  const prev = {
    document: globalThis.document,
    Node: globalThis.Node,
    Element: globalThis.Element,
    HTMLElement: globalThis.HTMLElement,
    HTMLTextAreaElement: globalThis.HTMLTextAreaElement,
    HTMLInputElement: globalThis.HTMLInputElement,
    HTMLSelectElement: globalThis.HTMLSelectElement,
  }
  const docListeners = new Map()
  globalThis.Node = FakeNode
  globalThis.Element = FakeNode
  globalThis.HTMLElement = FakeNode
  globalThis.HTMLTextAreaElement = FakeTextArea
  globalThis.HTMLInputElement = FakeInput
  globalThis.HTMLSelectElement = FakeSelect
  globalThis.document = {
    activeElement: null,
    addEventListener(type, fn, capture = false) {
      const key = `${type}:${Boolean(capture)}`
      if (!docListeners.has(key)) docListeners.set(key, new Set())
      docListeners.get(key).add(fn)
    },
    removeEventListener(type, fn, capture = false) {
      const key = `${type}:${Boolean(capture)}`
      docListeners.get(key)?.delete(fn)
    },
    listenerCount(type, capture = true) {
      return docListeners.get(`${type}:${Boolean(capture)}`)?.size ?? 0
    },
    dispatchCapture(type, target) {
      const ev = { type, target }
      for (const fn of [...(docListeners.get(`${type}:true`) ?? [])]) fn(ev)
    },
  }
  const restore = () => { Object.assign(globalThis, prev) }
  try {
    const out = fn()
    if (out && typeof out.then === 'function') {
      return out.finally(restore)
    }
    restore()
    return out
  } catch (err) {
    restore()
    throw err
  }
}

test('isFocusInChat matches [data-chat-pane] only and excludes [data-right-panel] panels inside #bottom-chat', () => withFakeDOM(() => {
  const sidebar = new FakeNode({ id: 'bottom-chat', tag: 'section' })
  const resizeHandle = new FakeNode({ tag: 'div', parent: sidebar })
  const rightPanel = new FakeNode({ tag: 'div', parent: sidebar, attrs: { 'data-right-panel': '' } })
  const inspector = new FakeNode({ tag: 'div', parent: rightPanel, classes: ['inspector'] })
  const inspectorInput = new FakeInput({ parent: inspector })
  const rightFilesBtn = new FakeNode({ tag: 'button', parent: rightPanel })

  const chatPane = new FakeNode({ tag: 'div', parent: sidebar, attrs: { 'data-chat-pane': '' } })
  const subagentView = new FakeNode({ tag: 'div', parent: chatPane })
  const subagentBtn = new FakeNode({ tag: 'button', parent: subagentView })
  const innerChatView = new FakeNode({ tag: 'div', parent: chatPane })
  const prompt = new FakeTextArea({ parent: innerChatView })
  prompt.selectionStart = 5
  prompt.selectionEnd = 5
  const chatBtn = new FakeNode({ tag: 'button', parent: innerChatView })
  const gridInput = new FakeInput()

  // Active Chat composer is in chat and typing.
  globalThis.document.activeElement = prompt
  assert.equal(chatFocus.isFocusInChat(), true)
  assert.equal(chatFocus.isTypingInChat(), true)
  assert.equal(chatFocus.focusUnlessInChat(gridInput), false)
  assert.equal(gridInput.focusCalls, 0)
  assert.equal(globalThis.document.activeElement, prompt)

  // Non-editable Chat button is in chat, not typing.
  globalThis.document.activeElement = chatBtn
  assert.equal(chatFocus.isFocusInChat(), true)
  assert.equal(chatFocus.isTypingInChat(), false)

  // Right-docked panels inside #bottom-chat MUST NOT count as Chat!
  globalThis.document.activeElement = inspectorInput
  assert.equal(chatFocus.isFocusInChat(), false)
  assert.equal(chatFocus.isTypingInChat(), false)
  assert.equal(chatFocus.focusUnlessInChat(gridInput), true)
  assert.equal(gridInput.focusCalls, 1)

  globalThis.document.activeElement = rightFilesBtn
  assert.equal(chatFocus.isFocusInChat(), false)

  // Resize separator inside #bottom-chat outside [data-chat-pane] is not Chat.
  globalThis.document.activeElement = resizeHandle
  assert.equal(chatFocus.isFocusInChat(), false)

  // Inner hidden/inert wrapper (e.g. SubagentInspector open) hides composer from Chat detection
  // while keeping visible SubagentInspector controls inside [data-chat-pane] as in-chat.
  innerChatView.hidden = true
  innerChatView.inert = true
  assert.equal(chatFocus.isFocusInChat(prompt), false)
  assert.equal(chatFocus.isFocusInChat(subagentBtn), true)
  innerChatView.hidden = false
  innerChatView.inert = false

  // Hidden/inert chat pane or hidden #bottom-chat sidebar returns false.
  chatPane.inert = true
  assert.equal(chatFocus.isFocusInChat(prompt), false)
  chatPane.inert = false
  sidebar.hidden = true
  assert.equal(chatFocus.isFocusInChat(prompt), false)
  sidebar.hidden = false
}))

test('DesignEditor.flush() blurs .inspector inputs in [data-right-panel] while preserving Chat composer focus', () => withFakeDOM(async () => {
  const sidebar = new FakeNode({ id: 'bottom-chat', tag: 'section' })
  const rightPanel = new FakeNode({ tag: 'div', parent: sidebar, attrs: { 'data-right-panel': '' } })
  const inspector = new FakeNode({ tag: 'div', parent: rightPanel, classes: ['inspector'] })
  const inspectorInput = new FakeInput({ parent: inspector })
  const chatPane = new FakeNode({ tag: 'div', parent: sidebar, attrs: { 'data-chat-pane': '' } })
  const prompt = new FakeTextArea({ parent: chatPane })
  const designCanvas = new FakeNode({ tag: 'div', classes: ['design'] })
  const stageText = new FakeTextArea({ parent: designCanvas })

  const d = new DesignEditor('design-1')

  // Focused input inside Design Inspector (#bottom-chat > [data-right-panel] > .inspector) MUST blur on flush().
  globalThis.document.activeElement = inspectorInput
  await d.flush()
  assert.equal(inspectorInput.blurCalls, 1)

  // Focused textarea on Design canvas (.design) MUST blur on flush().
  globalThis.document.activeElement = stageText
  await d.flush()
  assert.equal(stageText.blurCalls, 1)

  // Focused Chat composer inside #bottom-chat > [data-chat-pane] MUST NOT blur on flush().
  globalThis.document.activeElement = prompt
  await d.flush()
  assert.equal(prompt.blurCalls, 0)
  assert.equal(globalThis.document.activeElement, prompt)
}))

test('preserveChatFocusInContainer blocks sync and async programmatic focus steals while allowing user interaction', () => withFakeDOM(async () => {
  const sidebar = new FakeNode({ id: 'bottom-chat', tag: 'section' })
  const chatPane = new FakeNode({ tag: 'div', parent: sidebar, attrs: { 'data-chat-pane': '' } })
  const prompt = new FakeTextArea({ parent: chatPane })
  prompt.selectionStart = 2
  prompt.selectionEnd = 7

  const container = new FakeNode({ tag: 'div' })
  const pluginInput = new FakeInput({ parent: container })

  // 1. Async Promise-returning mount (like VaultFileEditor.mount) calling .focus() after await is blocked and restored.
  globalThis.document.activeElement = prompt
  await chatFocus.preserveChatFocusInContainer(container, async () => {
    // Simulate user typing more text while async mount is pending (caret moves to 11).
    prompt.selectionStart = 11
    prompt.selectionEnd = 11
    await new Promise(r => setTimeout(r, 15))
    pluginInput.focus()
  })
  assert.equal(globalThis.document.activeElement, prompt)
  assert.equal(prompt.selectionStart, 11)
  assert.equal(prompt.selectionEnd, 11)
  assert.equal(container.listenerCount('focusin', true), 0)
  assert.equal(globalThis.document.listenerCount('pointerdown', true), 0)

  // 2. RenderCleanup with `.ready` Promise (like renderDocumentView / renderPanel / mountSettingsTab).
  globalThis.document.activeElement = prompt
  prompt.selectionStart = 4
  prompt.selectionEnd = 4
  let resolveReady
  const cleanup = chatFocus.preserveChatFocusInContainer(container, () => {
    const dispose = () => {}
    dispose.ready = new Promise(resolve => { resolveReady = resolve })
    return dispose
  })
  assert.equal(container.listenerCount('focusin', true), 1)
  pluginInput.focus()
  assert.equal(globalThis.document.activeElement, prompt)
  assert.equal(prompt.selectionStart, 4)
  resolveReady()
  await cleanup.ready
  assert.equal(container.listenerCount('focusin', true), 0)
  assert.equal(globalThis.document.listenerCount('pointerdown', true), 0)

  // 3. Explicit user pointerdown inside container cancels the guard immediately so manual clicks work!
  globalThis.document.activeElement = prompt
  let resolveSlow
  const slowPromise = chatFocus.preserveChatFocusInContainer(container, () => new Promise(resolve => {
    resolveSlow = resolve
  }))
  assert.equal(container.listenerCount('focusin', true), 1)
  pluginInput.dispatchCapture('pointerdown')
  assert.equal(container.listenerCount('focusin', true), 0)
  pluginInput.focus()
  assert.equal(globalThis.document.activeElement, pluginInput)
  resolveSlow()
  await slowPromise
  assert.equal(globalThis.document.activeElement, pluginInput)

  // 4. Explicit user keydown inside container also cancels the guard immediately.
  globalThis.document.activeElement = prompt
  let resolveKey
  const keyPromise = chatFocus.preserveChatFocusInContainer(container, () => new Promise(resolve => {
    resolveKey = resolve
  }))
  pluginInput.dispatchCapture('keydown')
  pluginInput.focus()
  assert.equal(globalThis.document.activeElement, pluginInput)
  resolveKey()
  await keyPromise
  assert.equal(globalThis.document.activeElement, pluginInput)

  // 5. AbortSignal immediately tears down all listeners on unmount.
  globalThis.document.activeElement = prompt
  const abort = new AbortController()
  let resolveAborted
  const abortedPromise = chatFocus.preserveChatFocusInContainer(container, () => new Promise(resolve => {
    resolveAborted = resolve
  }), abort.signal)
  assert.equal(container.listenerCount('focusin', true), 1)
  abort.abort()
  assert.equal(container.listenerCount('focusin', true), 0)
  assert.equal(globalThis.document.listenerCount('pointerdown', true), 0)
  resolveAborted()
  await abortedPromise
}))

test('layout.setCompactPanels preserves open Chat when preserveRight is true', () => {
  layout.rightActive = 'chat'
  layout.rightOpen = true
  layout.setCompactPanels(false, false)
  assert.equal(layout.rightOpen, true)

  // Entering compact browser mode while focused in Chat keeps Chat open.
  layout.setCompactPanels(true, true, true)
  assert.equal(layout.visible('files'), false)
  assert.equal(layout.rightOpen, true)

  // Leaving compact mode restores normal state cleanly.
  layout.setCompactPanels(false, false)
  assert.equal(layout.rightOpen, true)

  // Entering compact mode when NOT focused in Chat collapses overlay Chat as before.
  layout.setCompactPanels(true, true, false)
  assert.equal(layout.rightOpen, false)
  layout.setCompactPanels(false, false)
})
