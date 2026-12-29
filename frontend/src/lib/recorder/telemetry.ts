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

function focus(target: EventTarget | null, x?: number): Pick<MarkerInput, 'zone' | 'rect'> {
  const el = target instanceof Element ? target : document.activeElement
  const box = el?.getBoundingClientRect()
  const w = Math.max(1, window.innerWidth)
  const h = Math.max(1, window.innerHeight)
  const left = clamp((box?.left ?? 0) / w)
  const top = clamp((box?.top ?? 0) / h)
  const right = clamp((box?.right ?? w) / w)
  const bottom = clamp((box?.bottom ?? h) / h)
  return { zone: zoneFor(el, x ?? (left + right) / 2), rect: [left, top, right - left, bottom - top] }
}

export function startTelemetry(
  takeId: string,
  syncClock: () => Promise<number>,
  sendBatch: (id: string, batch: MarkerInput[]) => Promise<void>,
) {
  const started = performance.now()
  let offset: number | undefined
  let inFlight = Promise.resolve()
  let pending: MarkerInput[] = []
  let typing: ReturnType<typeof focus> | undefined
  let idle: number | undefined
  const nowNs = () => Math.round(performance.now() * 1e6)

  async function sync() {
    const sent = performance.now()
    try {
      const hostNs = await syncClock()
      offset = hostNs - Math.round((sent + performance.now()) / 2 * 1e6)
    } catch { /* Use ingestion time until the next successful ping. */ }
  }

  function emit(marker: MarkerInput) {
    pending.push({ src: 'fe', hostTimeNs: nowNs(), ...marker })
  }
  function mark(marker: MarkerInput) {
    emit({ ...focus(document.activeElement), ...marker })
  }
  function endTyping() {
    if (typing) emit({ type: 'typing_end', ...typing })
    typing = undefined
  }
  function input(event: Event) {
    const el = event.target
    if (!(el instanceof HTMLElement) || !(el.isContentEditable || el.matches('textarea, input, [role="textbox"]'))) return
    if (!typing) {
      typing = focus(el)
      emit({ type: 'typing_start', ...typing })
    }
    clearTimeout(idle)
    idle = window.setTimeout(endTyping, 1000)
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
    const button = target?.closest('[data-recorder-label], button, [role="tab"]')
    let label: string | undefined
    if (button && !target?.closest(userContent) && !button.querySelector(userContent)) {
      const explicit = button.getAttribute('data-recorder-label')?.trim()
      const chrome = (button.getAttribute('aria-label') || button.textContent)?.trim()
      label = explicit || (chrome && chromeLabels.has(chrome) ? chrome : undefined)
    }
    emit({ type: 'click', ...focus(button ?? event.target, x), x, y, label: label && label.length <= 32 ? label : undefined })
  }

  function flush(finalMediaStartMs?: number) {
    if (!pending.length) return inFlight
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
    inFlight = inFlight.then(() => sendBatch(takeId, batch)).catch(() => {
      // A native stop may already have closed this take.
    })
    return inFlight
  }

  current = mark
  void sync()
  const ping = window.setInterval(sync, 15000)
  const timer = window.setInterval(flush, 500)
  const options = { passive: true, capture: true }
  window.addEventListener('pointermove', cursor, options)
  window.addEventListener('wheel', cursor, options)
  window.addEventListener('keydown', input, options)
  window.addEventListener('input', input, options)
  window.addEventListener('click', click, options)
  return function stop(finalMediaStartMs?: number) {
    if (current === mark) current = undefined
    window.removeEventListener('pointermove', cursor, options)
    window.removeEventListener('wheel', cursor, options)
    window.removeEventListener('keydown', input, options)
    window.removeEventListener('input', input, options)
    window.removeEventListener('click', click, options)
    clearInterval(ping)
    clearInterval(timer)
    clearTimeout(idle)
    endTyping()
    return flush(finalMediaStartMs)
  }
}
