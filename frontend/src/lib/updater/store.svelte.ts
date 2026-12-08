import type { CheckResult, Progress, Status } from '../api/updates'
import { installing, offered, phaseOf, showTrigger } from './state'

export interface UpdateAPI {
  status(): PromiseLike<Status>
  check(): PromiseLike<CheckResult>
  install(): PromiseLike<Status>
  cancel(): PromiseLike<void>
  restart(): PromiseLike<void>
  onProgress(listener: (progress: Progress) => void): () => void
  openURL(url: string): PromiseLike<void>
}

export interface UpdateHost {
  /** Saves unsaved writing; the app restarts only when it succeeds. */
  beforeRestart(): Promise<boolean>
  message(cause: unknown): string
}

const skippedKey = 'edzet.update-skipped'
export const startDelay = 5000

function readSkipped() {
  try { return localStorage.getItem(skippedKey) ?? '' } catch { return '' }
}

export class Updates {
  status = $state.raw<Status | null>(null)
  skipped = $state(readSkipped())
  postponed = $state('')
  modalOpen = $state(false)
  /** A refused action, such as installing into a read-only folder. */
  failure = $state('')
  busy = $state(false)
  visible = $derived(showTrigger(this.status, this.skipped, this.postponed))

  constructor(private api: UpdateAPI, private host: UpdateHost) {}

  /** Follows install progress and, when allowed, checks quietly after start.
   *  Being offline shows nothing: the result only appears in Settings. */
  start(delay = startDelay) {
    const off = this.api.onProgress(progress => this.progress(progress))
    const timer = setTimeout(() => void this.autoCheck(), delay)
    return () => {
      clearTimeout(timer)
      off()
    }
  }

  async autoCheck() {
    await this.refresh()
    if (this.status?.autoCheck && ['idle', 'error'].includes(phaseOf(this.status))) await this.check()
  }

  async refresh() {
    try {
      this.status = await this.api.status()
    } catch { /* The next action or progress event refreshes again. */ }
  }

  private progress(progress: Progress) {
    if (!this.status) return void this.refresh()
    this.status = { ...this.status, state: progress.stage, progress }
    // The end of an install also changes the error and the notes.
    if (!installing(this.status)) void this.refresh()
  }

  async check() {
    if (this.busy || installing(this.status)) return
    this.busy = true
    this.failure = ''
    if (this.status && phaseOf(this.status) !== 'ready_to_restart') {
      this.status = { ...this.status, state: 'checking' as Status['state'] }
    }
    try {
      const result = await this.api.check()
      // A check asked for by hand brings a postponed version back.
      if (result.updateAvailable) this.postponed = ''
    } catch (cause) {
      this.failure = this.host.message(cause)
    } finally {
      await this.refresh()
      this.busy = false
    }
  }

  async install() {
    this.failure = ''
    try {
      this.status = await this.api.install()
      // A fast install can finish before its first reply arrives.
      await this.refresh()
    } catch (cause) {
      this.failure = this.host.message(cause)
      await this.refresh()
    }
  }

  async cancel() {
    try {
      await this.api.cancel()
    } catch (cause) {
      this.failure = this.host.message(cause)
    }
  }

  async restart() {
    this.failure = ''
    try {
      if (!await this.host.beforeRestart()) {
        this.failure = 'Save your document before restarting.'
        return
      }
      await this.api.restart()
    } catch (cause) {
      this.failure = this.host.message(cause)
    }
  }

  open() { this.modalOpen = true }
  close() { this.modalOpen = false }

  later() {
    this.postponed = offered(this.status)
    this.close()
  }

  skip() {
    this.skipped = offered(this.status)
    try { localStorage.setItem(skippedKey, this.skipped) } catch { /* Keep it for this session. */ }
    this.close()
  }

  viewRelease() {
    const url = this.status?.lastCheck?.releaseUrl || `https://github.com/${this.status?.repository ?? 'fauzaanu/edzet'}/releases`
    void Promise.resolve(this.api.openURL(url)).catch(cause => { this.failure = this.host.message(cause) })
  }
}
