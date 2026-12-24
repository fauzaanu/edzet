// Chat focus priority: while keyboard focus is inside the AI chat sidebar
// (especially typing in the composer to steer or queue a message), programmatic
// workspace updates (live-follow file switches, spreadsheet/canvas/view mounts,
// browser updates, settings reveals, and design flushes) must never steal focus
// or blur the chat input.

const CHAT_SIDEBAR_SELECTOR = '#bottom-chat'
const CHAT_ROOT_SELECTOR = '#bottom-chat [data-chat-pane]'
const RIGHT_PANEL_SELECTOR = '[data-right-panel]'
const EDITABLE_SELECTOR = 'textarea, input, [contenteditable=""], [contenteditable="true"]'

function currentActiveElement(active?: Element | null): Element | null {
  if (active !== undefined) return active
  return typeof document !== 'undefined' ? document.activeElement : null
}

function isHiddenOrInert(node: Element): boolean {
  if (typeof HTMLElement !== 'undefined' && node instanceof HTMLElement && (node.hidden || node.inert)) {
    return true
  }
  if (typeof node.hasAttribute === 'function' && (node.hasAttribute('hidden') || node.hasAttribute('inert'))) {
    return true
  }
  return typeof node.matches === 'function' && node.matches('[hidden], [inert]')
}

function isPromiseLike(value: unknown): value is PromiseLike<unknown> {
  return (
    value !== null &&
    (typeof value === 'object' || typeof value === 'function') &&
    typeof (value as PromiseLike<unknown>).then === 'function'
  )
}

function pendingReadyPromise(value: unknown): PromiseLike<unknown> | null {
  if (isPromiseLike(value)) return value
  if (
    value !== null &&
    (typeof value === 'object' || typeof value === 'function') &&
    'ready' in value &&
    isPromiseLike((value as { ready?: unknown }).ready)
  ) {
    return (value as { ready: PromiseLike<unknown> }).ready
  }
  return null
}

/** Returns true when keyboard focus is currently inside the open Chat pane (excluding right-docked panels). */
export function isFocusInChat(active?: Element | null): boolean {
  const el = currentActiveElement(active)
  if (!el || typeof el.closest !== 'function') return false
  if (el.closest(RIGHT_PANEL_SELECTOR)) return false
  const pane = el.closest(CHAT_ROOT_SELECTOR)
  if (!pane) return false
  const sidebar = pane.closest(CHAT_SIDEBAR_SELECTOR)
  if (!sidebar) return false
  if (isHiddenOrInert(sidebar) || isHiddenOrInert(pane)) return false
  const hiddenAncestor = el.closest('[hidden], [inert]')
  if (hiddenAncestor && (hiddenAncestor === sidebar || sidebar.contains(hiddenAncestor))) return false
  return true
}

/** Returns true when keyboard focus is in an editable control inside Chat (e.g. composer). */
export function isTypingInChat(active?: Element | null): boolean {
  const el = currentActiveElement(active)
  if (!isFocusInChat(el)) return false
  return Boolean(el?.closest(EDITABLE_SELECTOR))
}

/**
 * Focuses `target` unless keyboard focus is currently inside Chat.
 * Returns true if focus was applied, false if skipped to preserve Chat focus.
 */
export function focusUnlessInChat(
  target: HTMLElement | null | undefined,
  options?: FocusOptions,
): boolean {
  if (!target || isFocusInChat()) return false
  target.focus(options)
  return true
}

export interface ChatFocusSnapshot {
  element: HTMLElement
  selectionStart: number | null
  selectionEnd: number | null
  selectionDirection: 'forward' | 'backward' | 'none' | null
}

/** Captures the active Chat element and caret/selection if focus is currently in Chat. */
export function captureChatFocus(): ChatFocusSnapshot | null {
  const el = currentActiveElement()
  if (typeof HTMLElement === 'undefined' || !(el instanceof HTMLElement) || !isFocusInChat(el)) return null
  if (
    (typeof HTMLTextAreaElement !== 'undefined' && el instanceof HTMLTextAreaElement) ||
    (typeof HTMLInputElement !== 'undefined' && el instanceof HTMLInputElement)
  ) {
    return {
      element: el,
      selectionStart: el.selectionStart,
      selectionEnd: el.selectionEnd,
      selectionDirection: el.selectionDirection,
    }
  }
  return {
    element: el,
    selectionStart: null,
    selectionEnd: null,
    selectionDirection: null,
  }
}

/**
 * Restores a previously captured Chat focus snapshot if focus left Chat
 * unexpectedly during a programmatic action (e.g. a plugin mount calling focus()).
 */
export function restoreChatFocusIfLost(snapshot: ChatFocusSnapshot | null): boolean {
  if (!snapshot) return false
  const { element } = snapshot
  if (!element.isConnected || !isFocusInChat(element)) return false
  if (isFocusInChat()) return false
  const isTextControl =
    (typeof HTMLTextAreaElement !== 'undefined' && element instanceof HTMLTextAreaElement) ||
    (typeof HTMLInputElement !== 'undefined' && element instanceof HTMLInputElement)
  const start = isTextControl && element.selectionStart !== null ? element.selectionStart : snapshot.selectionStart
  const end = isTextControl && element.selectionEnd !== null ? element.selectionEnd : snapshot.selectionEnd
  const direction = isTextControl && element.selectionDirection !== null ? element.selectionDirection : snapshot.selectionDirection
  element.focus({ preventScroll: true })
  if (isTextControl && start !== null && end !== null && document.activeElement === element) {
    try {
      element.setSelectionRange(start, end, direction ?? undefined)
    } catch {
      // Ignore selection restoration errors on unsupported input types.
    }
  }
  return document.activeElement === element
}

/**
 * Runs a synchronous programmatic action while protecting active Chat focus
 * (e.g. mounting a plugin view/page that might call `.focus()` internally).
 */
export function preserveChatFocus<T>(fn: () => T): T {
  const snapshot = captureChatFocus()
  try {
    return fn()
  } finally {
    restoreChatFocusIfLost(snapshot)
  }
}

/**
 * Runs a sync or async plugin mount/render/update targeting `container` while
 * protecting active Chat focus for the full duration of `fn()` and any returned
 * Promise or `result.ready` Promise.
 *
 * Attaches a temporary capturing `focusin` guard on `container` so programmatic
 * `.focus()` calls inside the container immediately restore Chat focus, while
 * cancelling the guard the moment the user explicitly interacts via
 * `pointerdown`/`mousedown`/`keydown` inside `container` (or clicks outside Chat).
 */
export function preserveChatFocusInContainer<T>(
  container: EventTarget | null | undefined,
  fn: () => T,
  signal?: AbortSignal,
): T {
  const snapshot = captureChatFocus()
  if (!snapshot || signal?.aborted) return fn()

  let active = true
  let restoring = false

  const restoreIfActive = () => {
    if (!active || restoring || isFocusInChat()) return
    restoring = true
    try {
      restoreChatFocusIfLost(snapshot)
    } finally {
      restoring = false
    }
  }

  const onUserInteraction = () => {
    stop()
  }

  const onContainerFocusIn = () => {
    restoreIfActive()
  }

  const onDocumentPointerDown = (event: Event) => {
    if (!active) return
    if (typeof Node !== 'undefined' && container instanceof Node && !container.isConnected) {
      stop()
      return
    }
    const target = event.target
    if (typeof Element !== 'undefined' && target instanceof Element && !isFocusInChat(target)) {
      stop()
    }
  }

  const stop = () => {
    if (!active) return
    active = false
    if (container && typeof container.removeEventListener === 'function') {
      container.removeEventListener('focusin', onContainerFocusIn, true)
      container.removeEventListener('pointerdown', onUserInteraction, true)
      container.removeEventListener('mousedown', onUserInteraction, true)
      container.removeEventListener('keydown', onUserInteraction, true)
    }
    if (typeof document !== 'undefined' && typeof document.removeEventListener === 'function') {
      document.removeEventListener('pointerdown', onDocumentPointerDown, true)
    }
    signal?.removeEventListener('abort', stop)
  }

  if (container && typeof container.addEventListener === 'function') {
    container.addEventListener('focusin', onContainerFocusIn, true)
    container.addEventListener('pointerdown', onUserInteraction, true)
    container.addEventListener('mousedown', onUserInteraction, true)
    container.addEventListener('keydown', onUserInteraction, true)
  }
  if (typeof document !== 'undefined' && typeof document.addEventListener === 'function') {
    document.addEventListener('pointerdown', onDocumentPointerDown, true)
  }
  signal?.addEventListener('abort', stop, { once: true })

  let result: T
  try {
    result = fn()
  } catch (cause) {
    restoreIfActive()
    stop()
    throw cause
  }

  const pending = pendingReadyPromise(result)
  if (!pending) {
    restoreIfActive()
    stop()
    return result
  }

  restoreIfActive()
  if (isPromiseLike(result)) {
    return Promise.resolve(result).finally(() => {
      restoreIfActive()
      stop()
    }) as T
  }

  const finish = () => {
    restoreIfActive()
    stop()
  }
  Promise.resolve(pending).then(finish, finish)
  return result
}
