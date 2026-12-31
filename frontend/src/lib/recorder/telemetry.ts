import { observeLayout, paneFor, normalizedRect } from './layout'
import type { MarkerInput } from './types'

let current: ((marker: MarkerInput) => void) | undefined

export function recordViewSwitch(label: string) {
  current?.({ type: 'view_switch', label })
}

export function recordManualMarker(label: string) {
  current?.({ type: 'manual_marker', label })
}

const clamp = (v: number) => Math.max(0, Math.min(1, v))
const chat = '[data-chat-pane], .chat-sidebar, .chat-pane, .ai-panel'

// Buttons can also contain filenames and user-supplied tab titles.
const chromeLabels = new Set([
  'Save', 'Open', 'Close', 'Undo', 'Redo', 'Copy', 'Paste', 'Settings', 'Search',
  'Files', 'Docs', 'Slides', 'Sheets', 'Chat', 'Send', 'Plugins', 'Browser',
  'Pause', 'Resume', 'Stop Recording', 'Drop Marker', 'Open Studio', 'Open Recorder Sidebar',
])
const userContent = '[contenteditable], .ProseMirror, .cm-editor, textarea, input, [dir="auto"], bdi'

function zoneFor(el: Element | null, center: number): MarkerInput['zone'] {
  const region = el?.closest(`[data-recorder-zone], ${chat}, aside, .sidebar, main`)
  const explicit = region?.getAttribute('data-recorder-zone')
  return explicit === 'chat' || explicit === 'sidebar' || explicit === 'workspace' ? explicit
    : region?.matches(chat) ? 'chat' : region?.matches('aside, .sidebar') ? 'sidebar'
    : region ? 'workspace' : center < 0.22 ? 'sidebar' : center > 0.72 ? 'chat' : 'workspace'
}

function point(event: MouseEvent) {
  return {
    x: clamp(event.clientX / Math.max(1, window.innerWidth)),
    y: clamp(event.clientY / Math.max(1, window.innerHeight)),
  }
}

function focus(target: EventTarget | null, x?: number): Pick<MarkerInput, 'zone' | 'rect' | 'pane' | 'targetRect' | 'focusKind'> {
  const el = typeof Element !== 'undefined' && target instanceof Element
    ? target
    : (typeof document !== 'undefined' ? document.activeElement : null)
  const box = el?.getBoundingClientRect()
  const w = Math.max(1, (typeof window !== 'undefined' && window.innerWidth) || 1)
  const h = Math.max(1, (typeof window !== 'undefined' && window.innerHeight) || 1)
  const left = clamp((box?.left ?? 0) / w)
  const top = clamp((box?.top ?? 0) / h)
  const right = clamp((box?.right ?? w) / w)
  const bottom = clamp((box?.bottom ?? h) / h)
  const zone = zoneFor(el, x ?? (left + right) / 2)
  const container = el?.closest('.composer, form, dialog, [role="dialog"], video, figure, article')
  const rect = container && normalizedRect(container.getBoundingClientRect(), w, h)
  const targetRect = normalizedRect({ left, top, right, bottom }, 1, 1)
  const pane = paneFor(el, zone)
  if (!rect || !container) return { zone, pane, rect:targetRect }
  const focusKind = container.matches('.composer') ? 'composer' : container.matches('form') ? 'form'
    : container.matches('dialog, [role="dialog"]') ? 'dialog' : container.matches('article') ? 'card' : 'media'
  return { zone, pane, rect, targetRect, focusKind }
}

const maxPendingMarkers = 2000

export function startTelemetry(
  takeId: string,
  syncClock: () => Promise<number>,
  sendBatch: (id: string, batch: MarkerInput[]) => Promise<void>,
) {
  const started = performance.now()
  let offset: number | undefined
  let inFlight: Promise<void> = Promise.resolve()
  let sending = false
  let stopped = false
  let pending: MarkerInput[] = []
  let typing: ReturnType<typeof focus> | undefined
  let idle: ReturnType<typeof setTimeout> | undefined
  const nowNs = () => Math.round(performance.now() * 1e6)

  async function sync() {
    if (stopped) return
    const sent = performance.now()
    try {
      const hostNs = await syncClock()
      offset = hostNs - Math.round((sent + performance.now()) / 2 * 1e6)
    } catch { /* Use ingestion time until the next successful ping. */ }
  }

  function emit(marker: MarkerInput) {
    if (stopped) return
    if (pending.length >= maxPendingMarkers) {
      const cursorIdx = pending.findIndex(item => item.type === 'cursor')
      pending.splice(cursorIdx >= 0 ? cursorIdx : 0, 1)
    }
    pending.push({ src: 'fe', hostTimeNs: nowNs(), ...marker })
  }
  function mark(marker: MarkerInput) {
    emit({ ...focus(typeof document !== 'undefined' ? document.activeElement : null), ...marker })
  }
  function endTyping() {
    clearTimeout(idle)
    if (typing) emit({ type: 'typing_end', ...typing })
    typing = undefined
  }
  function keydown(event: KeyboardEvent) {
    if (event.key === 'Enter' && !event.isComposing) endTyping()
  }
  function blur() { endTyping(); emit({ type: 'app_blur' }) }
  function refocus() { emit({ type: 'app_focus' }) }
  function input(event: Event) {
    if (typeof InputEvent !== 'undefined' && event instanceof InputEvent && ['insertParagraph', 'insertLineBreak'].includes(event.inputType)) return endTyping()
    const el = event.target
    if (typeof HTMLElement === 'undefined' || !(el instanceof HTMLElement) || !(el.isContentEditable || el.matches('textarea, input:is([type=text], [type=search], [type=url], [type=email], [type=tel], [type=number], :not([type])), [role="textbox"]'))) return
    if (typing && typing.pane !== paneFor(el, typing.zone)) endTyping()
    if (!typing) {
      typing = focus(el)
      emit({ type: 'typing_start', ...typing })
    }
    clearTimeout(idle)
    idle = setTimeout(endTyping, 1800)
  }
  let lastCursor: { x: number; y: number } | undefined
  let lastMoveAt = -Infinity
  let lastWheelAt = -Infinity

  function cursor(event: PointerEvent | WheelEvent) {
    const now = performance.now()
    const wheel = event.type === 'wheel'
    if (wheel ? now - lastWheelAt < 250 : now - lastMoveAt < 100) return
    const { x, y } = point(event)
    if (!wheel && lastCursor && Math.hypot(x - lastCursor.x, y - lastCursor.y) < 0.012) return
    if (wheel) lastWheelAt = now
    else lastMoveAt = now
    lastCursor = { x, y }
    const zone = zoneFor(event.target instanceof Element ? event.target : null, x)
    emit({ type: 'cursor', zone, x, y })
  }

  function click(event: MouseEvent) {
    const { x, y } = point(event)
    const target = event.target instanceof Element ? event.target : null
    if (target?.closest('[data-recorder-hud]')) return
    const button = target?.closest('[data-recorder-label], button, [role="tab"]')
    let label: string | undefined
    if (button && !target?.closest(userContent) && !button.querySelector(userContent)) {
      const explicit = button.getAttribute('data-recorder-label')?.trim()
      const chrome = (button.getAttribute('aria-label') || button.textContent)?.trim()
      label = explicit || (chrome && chromeLabels.has(chrome) ? chrome : undefined)
    }
    emit({ type: 'click', ...focus(button ?? event.target, x), x, y, label: label && label.length <= 32 ? label : undefined })
  }

  function prepareBatch(finalMediaStartMs?: number): MarkerInput[] {
    const batch = pending
    pending = []
    for (const marker of batch) {
      // Native stops close the host clock mapping before the last batch arrives.
      if (finalMediaStartMs !== undefined) {
        marker.tMs = Math.max(0, Math.round(finalMediaStartMs + marker.hostTimeNs! / 1e6 - started))
      }
      if (offset === undefined) delete marker.hostTimeNs
      else marker.hostTimeNs = marker.hostTimeNs! + offset
    }
    return batch
  }

  function flush(finalMediaStartMs?: number, force = false) {
    if (!pending.length) return inFlight
    // Coalesce pending markers while a batch is already in flight so a slow RPC
    // under heavy AI agent activity cannot build an unbounded sequential queue.
    if (sending && !force) return inFlight
    const batch = prepareBatch(finalMediaStartMs)
    sending = true
    const run = async () => {
      try {
        await sendBatch(takeId, batch)
      } catch {
        // A native stop may already have closed this take.
      } finally {
        sending = false
      }
    }
    inFlight = inFlight.then(run, run)
    return inFlight
  }

  current = mark
  void sync()
  const ping = setInterval(sync, 15000)
  const timer = setInterval(() => { void flush() }, 500)
  ;(ping as { unref?: () => void })?.unref?.()
  ;(timer as { unref?: () => void })?.unref?.()
  const options = { passive: true, capture: true }
  const hasWindowListeners = typeof window !== 'undefined' && typeof window.addEventListener === 'function'
  const stopLayout = hasWindowListeners && typeof ResizeObserver !== 'undefined' && typeof document !== 'undefined'
    ? observeLayout(layoutRects => emit({ type: 'layout_rects', layoutRects })) : undefined
  if (hasWindowListeners) {
    window.addEventListener('pointermove', cursor, options)
    window.addEventListener('wheel', cursor, options)
    window.addEventListener('keydown', keydown, options)
    window.addEventListener('focusout', endTyping, options)
    window.addEventListener('submit', endTyping, options)
    window.addEventListener('blur', blur)
    window.addEventListener('focus', refocus)
    window.addEventListener('input', input, options)
    window.addEventListener('click', click, options)
  }
  return function stop(finalMediaStartMs?: number) {
    if (stopped) return inFlight
    stopLayout?.()
    if (current === mark) current = undefined
    if (hasWindowListeners) {
      window.removeEventListener('pointermove', cursor, options)
      window.removeEventListener('wheel', cursor, options)
      window.removeEventListener('keydown', keydown, options)
      window.removeEventListener('focusout', endTyping, options)
      window.removeEventListener('submit', endTyping, options)
      window.removeEventListener('blur', blur)
      window.removeEventListener('focus', refocus)
      window.removeEventListener('input', input, options)
      window.removeEventListener('click', click, options)
    }
    clearInterval(ping)
    clearInterval(timer)
    clearTimeout(idle)
    endTyping()
    stopped = true
    return flush(finalMediaStartMs, true)
  }
}
