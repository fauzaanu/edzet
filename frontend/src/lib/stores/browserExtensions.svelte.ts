import { errorMessage } from '../api/errors'
import type {
  BrowserExtensionRecord,
  DetachedElectronBridge,
  OpenBrowserExtensionOptionsResult,
  TriggerBrowserExtensionResult,
} from '../core/detachedBridge'

function defaultElectronBridge(): DetachedElectronBridge | undefined {
  if (typeof globalThis === 'undefined') return undefined
  return (globalThis as unknown as { __edzetElectron?: DetachedElectronBridge }).__edzetElectron
}

export class BrowserExtensionsStore {
  private readonly resolveBridge: () => DetachedElectronBridge | undefined
  private unsubChanged: (() => void) | null = null
  private subscriberCount = 0

  extensions = $state.raw<readonly BrowserExtensionRecord[]>([])
  loading = $state(false)
  installing = $state(false)
  busyIds = $state.raw<ReadonlySet<string>>(new Set())
  error = $state('')

  constructor(resolveBridge: () => DetachedElectronBridge | undefined = defaultElectronBridge) {
    this.resolveBridge = resolveBridge
  }

  private getBridge(): DetachedElectronBridge | undefined {
    return this.resolveBridge()
  }

  get available(): boolean {
    return typeof this.getBridge()?.listBrowserExtensions === 'function'
  }

  get enabledExtensions(): readonly BrowserExtensionRecord[] {
    return this.extensions.filter(item => item.enabled)
  }

  isBusy(id: string): boolean {
    return this.busyIds.has(id)
  }

  clearError(): void {
    this.error = ''
  }

  /** Injects fixture records for headless testing or preview environments. */
  setFixtureExtensions(items: readonly BrowserExtensionRecord[]): void {
    this.extensions = [...items]
    this.error = ''
  }

  start(): () => void {
    this.subscriberCount += 1
    if (this.subscriberCount === 1) {
      const bridge = this.getBridge()
      if (typeof bridge?.onBrowserExtensionsChanged === 'function') {
        this.unsubChanged = bridge.onBrowserExtensionsChanged(items => {
          this.extensions = Array.isArray(items) ? [...items] : []
        })
      }
      if (typeof bridge?.listBrowserExtensions === 'function') {
        void this.refresh()
      }
    }
    let active = true
    return () => {
      if (!active) return
      active = false
      this.subscriberCount = Math.max(0, this.subscriberCount - 1)
      if (this.subscriberCount === 0) {
        this.stop()
      }
    }
  }

  stop(): void {
    this.subscriberCount = 0
    if (this.unsubChanged) {
      try { this.unsubChanged() } catch { /* ignore */ }
      this.unsubChanged = null
    }
  }

  private upsert(record: BrowserExtensionRecord): void {
    const idx = this.extensions.findIndex(item => item.id === record.id)
    if (idx >= 0) {
      const next = [...this.extensions]
      next[idx] = record
      this.extensions = next
    } else {
      this.extensions = [...this.extensions, record]
    }
  }

  private async withBusy<T>(id: string, fn: () => Promise<T>): Promise<T> {
    const next = new Set(this.busyIds)
    next.add(id)
    this.busyIds = next
    try {
      return await fn()
    } finally {
      const updated = new Set(this.busyIds)
      updated.delete(id)
      this.busyIds = updated
    }
  }

  async refresh(): Promise<readonly BrowserExtensionRecord[]> {
    const bridge = this.getBridge()
    if (typeof bridge?.listBrowserExtensions !== 'function') {
      return this.extensions
    }
    this.loading = true
    this.error = ''
    try {
      const items = await bridge.listBrowserExtensions()
      this.extensions = Array.isArray(items) ? [...items] : []
      return this.extensions
    } catch (cause) {
      this.error = errorMessage(cause)
      return this.extensions
    } finally {
      this.loading = false
    }
  }

  async installFromStore(idOrUrl: string): Promise<BrowserExtensionRecord | null> {
    const clean = idOrUrl.trim()
    if (!clean) return null
    const bridge = this.getBridge()
    if (typeof bridge?.installBrowserExtensionFromStore !== 'function') {
      return null
    }
    this.installing = true
    this.error = ''
    try {
      const record = await bridge.installBrowserExtensionFromStore(clean)
      if (record) this.upsert(record)
      return record ?? null
    } catch (cause) {
      this.error = errorMessage(cause)
      return null
    } finally {
      this.installing = false
    }
  }

  async installUnpacked(): Promise<BrowserExtensionRecord | null> {
    const bridge = this.getBridge()
    if (typeof bridge?.installBrowserExtensionUnpacked !== 'function') {
      return null
    }
    this.installing = true
    this.error = ''
    try {
      const record = await bridge.installBrowserExtensionUnpacked()
      if (record) this.upsert(record)
      return record ?? null
    } catch (cause) {
      this.error = errorMessage(cause)
      return null
    } finally {
      this.installing = false
    }
  }

  async installCrx(): Promise<BrowserExtensionRecord | null> {
    const bridge = this.getBridge()
    if (typeof bridge?.installBrowserExtensionCrx !== 'function') {
      return null
    }
    this.installing = true
    this.error = ''
    try {
      const record = await bridge.installBrowserExtensionCrx()
      if (record) this.upsert(record)
      return record ?? null
    } catch (cause) {
      this.error = errorMessage(cause)
      return null
    } finally {
      this.installing = false
    }
  }

  async setEnabled(id: string, enabled: boolean): Promise<BrowserExtensionRecord | null> {
    const bridge = this.getBridge()
    if (typeof bridge?.setBrowserExtensionEnabled !== 'function') {
      return null
    }
    this.error = ''
    return this.withBusy(id, async () => {
      try {
        const record = await bridge.setBrowserExtensionEnabled!(id, enabled)
        if (record) this.upsert(record)
        return record ?? null
      } catch (cause) {
        this.error = errorMessage(cause)
        return null
      }
    })
  }

  async setAllowAiChat(id: string, allow: boolean): Promise<BrowserExtensionRecord | null> {
    const bridge = this.getBridge()
    if (typeof bridge?.setBrowserExtensionAllowAiChat !== 'function') {
      return null
    }
    this.error = ''
    return this.withBusy(id, async () => {
      try {
        const record = await bridge.setBrowserExtensionAllowAiChat!(id, allow)
        if (record) this.upsert(record)
        return record ?? null
      } catch (cause) {
        this.error = errorMessage(cause)
        return null
      }
    })
  }

  async remove(id: string): Promise<boolean> {
    const bridge = this.getBridge()
    if (typeof bridge?.removeBrowserExtension !== 'function') {
      return false
    }
    this.error = ''
    return this.withBusy(id, async () => {
      try {
        const result = await bridge.removeBrowserExtension!(id)
        if (result?.ok) {
          this.extensions = this.extensions.filter(item => item.id !== id)
          return true
        }
        return false
      } catch (cause) {
        this.error = errorMessage(cause)
        return false
      }
    })
  }

  async trigger(id: string): Promise<TriggerBrowserExtensionResult | null> {
    const bridge = this.getBridge()
    if (typeof bridge?.triggerBrowserExtension !== 'function') {
      return null
    }
    this.error = ''
    return this.withBusy(id, async () => {
      try {
        return await bridge.triggerBrowserExtension!(id)
      } catch (cause) {
        this.error = errorMessage(cause)
        return null
      }
    })
  }

  async openOptions(id: string): Promise<OpenBrowserExtensionOptionsResult | null> {
    const bridge = this.getBridge()
    if (typeof bridge?.openBrowserExtensionOptions !== 'function') {
      return null
    }
    this.error = ''
    return this.withBusy(id, async () => {
      try {
        return await bridge.openBrowserExtensionOptions!(id)
      } catch (cause) {
        this.error = errorMessage(cause)
        return null
      }
    })
  }
}

export const browserExtensions = new BrowserExtensionsStore()
