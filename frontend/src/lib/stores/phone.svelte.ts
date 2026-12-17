import { RemoteService } from '../../../bindings/edzet/internal/desktop'

/** One paired phone. Poll only while sharing and keep the QR image in
 * the mounted Phone pane, never in saved preferences or event payloads. */
class Phone {
  state = $state('checking')
  project = $state('')
  error = $state('')
  busy = $state(false)
  usingRelay = $state(false)
  remaining = $state(0)
  pairing = $state(false)
  paired = $derived(this.state === 'connected' || this.state === 'paired' || this.state === 'disconnected')
  active = $derived(this.state === 'waiting' || this.paired)
  restoreError = $derived(this.state === 'disconnected' && !!this.error)
  label = $derived(this.restoreError ? 'Phone unavailable'
    : this.state === 'connected' ? 'Phone connected'
    : this.state === 'paired' ? 'Phone offline'
    : this.state === 'disconnected' ? 'Phone reconnecting'
    : this.state === 'waiting' ? 'Show pairing code' : 'Connect phone')

  private renderCode?: (image: string) => void
  private timer?: ReturnType<typeof setTimeout>
  private revision = 0

  watch() {
    void this.refresh()
    return () => {
      clearTimeout(this.timer)
      this.revision++
      this.busy = false
    }
  }

  show(renderCode: (image: string) => void) {
    this.renderCode = renderCode
    void this.refresh()
    return () => {
      this.renderCode = undefined
      this.pairing = false
    }
  }

  async refresh() {
    if (!this.busy) await this.update('status')
  }

  connect(relay = '') {
    if (this.active || this.busy || this.state === 'checking' || this.state === 'disabled') return
    this.pairing = true
    void this.update('start', relay)
  }

  stop() {
    if (!this.busy) void this.update('stop')
  }

  private async update(action: 'start' | 'stop' | 'status', relay = '') {
    clearTimeout(this.timer)
    const revision = ++this.revision
    this.busy = action !== 'status'
    if (this.busy) {
      this.error = ''
      this.renderCode?.('')
    }
    try {
      const status = await (action === 'start' ? RemoteService.Start(relay)
        : action === 'stop' ? RemoteService.Stop() : RemoteService.Status())
      if (revision !== this.revision) return
      this.state = status.state
      this.usingRelay = status.relay
      if (status.state === 'waiting' && this.renderCode) this.pairing = true
      if (status.state !== 'waiting' && status.state !== 'connected') this.pairing = false
      this.project = status.project
      this.error = status.error
      this.remaining = Math.max(0, Math.ceil((status.expiresAt - Date.now()) / 1000))
      this.renderCode?.(status.state === 'waiting' && this.remaining && status.qr?.startsWith('data:image/png;base64,') ? status.qr : '')
    } catch {
      if (revision !== this.revision) return
      this.renderCode?.('')
      if (!this.active) this.state = 'error'
      this.error = 'Could not confirm phone sharing. Check the connection and try again.'
    } finally {
      if (revision === this.revision) {
        this.busy = false
        if (this.active) {
          const delay = this.renderCode || this.state === 'waiting' ? 1000 : 3000
          this.timer = setTimeout(() => void this.update('status'), delay)
        }
      }
    }
  }
}

export const phone = new Phone()
