// The rehearsal timer and the messages that keep an audience window in step
// with the presenter view over BroadcastChannel.

export class Stopwatch {
  private startedAt: number | null = null
  private accumulated = 0

  constructor(private now: () => number = () => Date.now()) {}

  get running() { return this.startedAt !== null }

  start() { if (this.startedAt === null) this.startedAt = this.now() }

  pause() {
    if (this.startedAt === null) return
    this.accumulated += this.now() - this.startedAt
    this.startedAt = null
  }

  toggle() { if (this.running) this.pause(); else this.start() }

  reset() {
    this.accumulated = 0
    this.startedAt = this.running ? this.now() : null
  }

  /** Elapsed milliseconds. */
  elapsed() { return this.accumulated + (this.startedAt === null ? 0 : this.now() - this.startedAt) }
}

/** Formats milliseconds as m:ss, or h:mm:ss past an hour. */
export function formatDuration(ms: number) {
  const total = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(total / 3600), m = Math.floor(total / 60) % 60, s = total % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return h ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`
}

export const SHOW_CHANNEL = 'edzet-presentation'

export type ShowMessage =
  | { type: 'state'; documentId: string; body: string; index: number; blank: '' | 'black' | 'white' }
  | { type: 'hello' }
  | { type: 'end' }

export function isShowMessage(value: unknown): value is ShowMessage {
  if (!value || typeof value !== 'object') return false
  const message = value as Record<string, unknown>
  switch (message.type) {
    case 'state':
      return typeof message.documentId === 'string' && typeof message.body === 'string' &&
        Number.isInteger(message.index) && (message.blank === '' || message.blank === 'black' || message.blank === 'white')
    case 'hello': case 'end': return true
  }
  return false
}

/** Opens the show channel, or null where BroadcastChannel is unavailable. */
export function openShowChannel(onmessage: (message: ShowMessage) => void) {
  if (typeof BroadcastChannel === 'undefined') return null
  const channel = new BroadcastChannel(SHOW_CHANNEL)
  channel.onmessage = event => { if (isShowMessage(event.data)) onmessage(event.data) }
  return channel
}
