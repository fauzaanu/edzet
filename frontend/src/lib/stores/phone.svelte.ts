import { RemoteService } from '../../../bindings/edzet/internal/desktop'
import type { StartOptions, Status } from '../../../bindings/edzet/internal/remote/models'
import { onWorkspaceChanged } from '../api/workspace'

// Optional until the desktop bindings are regenerated.
type PhoneStatus = Status & {
  lanHint?: string
  cloudflaredVersion?: string
  tunnelHealthy?: boolean
  connectedSince?: number
  lastError?: string
  savedTunnelHost?: string
  savedLocalPort?: number
}

export interface CloudflaredState {
  available: boolean
  version: string
  installHint: string
  checking: boolean
  checked: boolean
}

/** One paired phone. Poll only while sharing and keep the QR image in
 * the mounted Phone pane, never in saved preferences or event payloads.
 * Tunnel tokens are passed directly to Go and never retained on this store. */
class Phone {
  state = $state('checking')
  mode = $state('')
  project = $state('')
  endpoint = $state('')
  lanHint = $state('')
  cloudflaredVersion = $state('')
  tunnelHealthy = $state(false)
  connectedSince = $state(0)
  lastError = $state('')
  savedTunnelHost = $state('')
  savedLocalPort = $state(0)
  restarting = $state(false)
  restartError = $state('')
  localPort = $state(0)
  ephemeral = $state(false)
  error = $state('')
  ipcError = $state('')
  busy = $state(false)
  usingRelay = $state(false)
  remaining = $state(0)
  pairing = $state(false)
  cloudflared = $state<CloudflaredState>({
    available: false,
    version: '',
    installHint: '',
    checking: false,
    checked: false,
  })
  paired = $derived(this.state === 'connected' || this.state === 'paired' || this.state === 'disconnected')
  active = $derived(this.state === 'starting' || this.state === 'waiting' || this.paired)
  restoreError = $derived(this.state === 'disconnected' && !!(this.error || this.lastError))
  label = $derived(this.restoreError ? 'Phone unavailable'
    : this.state === 'connected' ? 'Phone connected'
    : this.state === 'paired' ? 'Phone offline'
    : this.state === 'disconnected' ? 'Reconnecting'
    : this.state === 'starting' ? 'Starting tunnel'
    : this.state === 'waiting' ? 'Waiting to pair' : 'Connect phone')

  private renderCode?: (image: string) => void
  private timer?: ReturnType<typeof setTimeout>
  private countdownTimer?: ReturnType<typeof setInterval>
  private expiresAt = 0
  private revision = 0

  watch() {
    void this.refresh()
    const stopWorkspace = onWorkspaceChanged(change => {
      if (!this.active) return
      if (change.operation === 'open_folder' || change.operation === 'remove_folder_card' || change.operation === 'update_project') {
        void this.refresh()
      }
    })
    return () => {
      stopWorkspace()
      clearTimeout(this.timer)
      this.stopCountdown()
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

  connectWithOptions(opts: StartOptions) {
    if (this.active || this.busy || this.state === 'checking' || this.state === 'disabled') return
    this.pairing = true
    void this.update('startOptions', '', opts)
  }

  async checkCloudflared() {
    if (this.cloudflared.checking) return
    if (typeof RemoteService.CloudflaredStatus !== 'function') {
      this.cloudflared = { available: false, version: '', installHint: '', checking: false, checked: true }
      return
    }
    this.cloudflared = { ...this.cloudflared, checking: true }
    try {
      const info = await RemoteService.CloudflaredStatus()
      this.cloudflared = {
        available: !!info.available,
        version: info.version ?? '',
        installHint: info.installHint ?? '',
        checking: false,
        checked: true,
      }
    } catch {
      this.cloudflared = { ...this.cloudflared, checking: false, checked: true }
    }
  }

  restartTunnel() {
    if (this.busy || !this.paired || this.ephemeral) return
    this.pairing = false
    return this.update('restart')
  }

  stop() {
    if (!this.busy) void this.update('stop')
  }

  private syncCountdown() {
    if (this.state === 'waiting' && this.expiresAt > 0) {
      this.remaining = Math.max(0, Math.ceil((this.expiresAt - Date.now()) / 1000))
      if (!this.countdownTimer) {
        this.countdownTimer = setInterval(() => {
          if (this.state !== 'waiting' || this.expiresAt <= 0) {
            this.stopCountdown()
            return
          }
          this.remaining = Math.max(0, Math.ceil((this.expiresAt - Date.now()) / 1000))
        }, 1000)
      }
    } else {
      this.remaining = 0
      this.stopCountdown()
    }
  }

  private stopCountdown() {
    if (this.countdownTimer) {
      clearInterval(this.countdownTimer)
      this.countdownTimer = undefined
    }
  }

  private async update(action: 'start' | 'startOptions' | 'stop' | 'restart' | 'status', relay = '', opts?: StartOptions) {
    clearTimeout(this.timer)
    const revision = ++this.revision
    this.busy = action !== 'status'
    if (this.busy) {
      this.restartError = ''
      this.ipcError = ''
      this.renderCode?.('')
    }
    try {
      const restart = Reflect.get(RemoteService, 'RestartTunnel') as (() => Promise<PhoneStatus>) | undefined
      if (action === 'restart' && typeof restart !== 'function') {
        this.restartError = 'Restart Edzet to reconnect. This version cannot restart the tunnel separately.'
        return
      }
      const status: PhoneStatus = await (action === 'restart' ? restart!()
        : action === 'start' ? RemoteService.Start(relay)
        : action === 'startOptions' ? RemoteService.StartWithOptions(opts!)
        : action === 'stop' ? RemoteService.Stop() : RemoteService.Status())
      if (revision !== this.revision) return
      this.ipcError = ''
      const expired = status.state === 'expired'
      this.mode = status.mode || (expired ? this.mode : '')
      this.usingRelay = !!status.relay
      this.endpoint = status.endpoint || (expired ? this.endpoint : '')
      this.localPort = status.localPort ?? 0
      this.lanHint = status.lanHint ?? ''
      this.cloudflaredVersion = status.cloudflaredVersion ?? ''
      this.tunnelHealthy = status.tunnelHealthy ?? false
      this.connectedSince = status.connectedSince ?? 0
      this.lastError = status.lastError ?? ''
      this.savedTunnelHost = status.savedTunnelHost ?? ''
      this.savedLocalPort = status.savedLocalPort ?? 0
      if (status.state === 'connected' && this.state !== 'connected') this.restartError = ''
      this.restarting = status.state === 'starting' && (action === 'restart' || this.restarting || this.paired)
      this.state = status.state
      this.ephemeral = !!status.ephemeral
      if (status.state === 'waiting' && this.renderCode) this.pairing = true
      if (status.state !== 'starting' && status.state !== 'waiting' && status.state !== 'connected') this.pairing = false
      this.project = status.project ?? ''
      this.error = status.error ?? ''
      this.expiresAt = status.expiresAt ?? 0
      this.syncCountdown()
      this.renderCode?.(status.state === 'waiting' && status.qr?.startsWith('data:image/png;base64,') ? status.qr : '')
    } catch {
      if (revision !== this.revision) return
      this.renderCode?.('')
      if (action === 'restart') {
        this.restartError = 'Could not restart the tunnel. Check the connection and try again.'
        return
      }
      if (!this.active) this.state = 'error'
      this.ipcError = 'Could not confirm phone sharing. Check the connection and try again.'
    } finally {
      if (revision === this.revision) {
        this.busy = false
        if (this.active) {
          const delay = this.state === 'starting' ? 500
            : (this.renderCode || this.state === 'waiting') ? 1000 : 3000
          this.timer = setTimeout(() => void this.update('status'), delay)
        }
      }
    }
  }
}

export const phone = new Phone()
