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

function focus(target: EventTarget | null, x?: number): Pick<MarkerInput, 'zone' | 'rect'> {
  const el = target instanceof Element ? target : document.activeElement
  const region = el?.closest(`[data-recorder-zone], ${chat}, aside, .sidebar, main`)
  const explicit = region?.getAttribute('data-recorder-zone')
  const box = (el ?? region)?.getBoundingClientRect()
  const w = Math.max(1, window.innerWidth)
  const h = Math.max(1, window.innerHeight)
  const left = clamp((box?.left ?? 0) / w)
  const top = clamp((box?.top ?? 0) / h)
  const right = clamp((box?.right ?? w) / w)
  const bottom = clamp((box?.bottom ?? h) / h)
  const center = x ?? (left + right) / 2
  const zone = explicit === 'chat' || explicit === 'sidebar' || explicit === 'workspace' ? explicit
    : region?.matches(chat) ? 'chat' : region?.matches('aside, .sidebar') ? 'sidebar'
    : region ? 'workspace' : center < 0.22 ? 'sidebar' : center > 0.72 ? 'chat' : 'workspace'
  return { zone, rect: [left, top, right - left, bottom - top] }
}

export function startTelemetry(
  takeId: string,
  syncClock: () => Promise<number>,
  sendBatch: (id: string, batch: MarkerInput[]) => Promise<void>,
) {
  const started = performance.now()
  let offset: number | undefined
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
  function click(event: MouseEvent) {
    const x = clamp(event.clientX / Math.max(1, window.innerWidth))
    const y = clamp(event.clientY / Math.max(1, window.innerHeight))
    const button = event.target instanceof Element ? event.target.closest('button, [role="button"], [role="tab"]') : null
    const label = (button?.getAttribute('aria-label') || button?.textContent)?.trim()
    emit({ type: 'click', ...focus(button ?? event.target, x), x, y, label: label && label.length <= 32 ? label : undefined })
  }

  async function flush(finalMediaStartMs?: number) {
    if (!pending.length) return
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
    try { await sendBatch(takeId, batch) }
    catch { /* A native stop may already have closed this take. */ }
  }

  current = mark
  void sync()
  const ping = window.setInterval(sync, 15000)
  const timer = window.setInterval(flush, 500)
  const options = { passive: true, capture: true }
  window.addEventListener('keydown', input, options)
  window.addEventListener('input', input, options)
  window.addEventListener('click', click, options)
  return function stop(finalMediaStartMs?: number) {
    if (current === mark) current = undefined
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
