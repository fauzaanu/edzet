import { errorMessage } from '../api/errors'
import type {
  BrowserExtensionRecord,
  DetachedElectronBridge,
  ExtensionPopupState,
  OpenBrowserExtensionOptionsResult,
  TriggerBrowserExtensionOptions,
  TriggerBrowserExtensionResult,
} from '../core/detachedBridge'

function defaultElectronBridge(): DetachedElectronBridge | undefined {
  if (typeof globalThis === 'undefined') return undefined
  return (globalThis as unknown as { __edzetElectron?: DetachedElectronBridge }).__edzetElectron
}

const CLOSED_POPUP: ExtensionPopupState = Object.freeze({ open: false })

export class BrowserExtensionsStore {
  private readonly resolveBridge: () => DetachedElectronBridge | undefined
  private unsubChanged: (() => void) | null = null
  private unsubPopupChanged: (() => void) | null = null
  private subscriberCount = 0

  extensions = $state.raw<readonly BrowserExtensionRecord[]>([])
  popupState = $state.raw<ExtensionPopupState>(CLOSED_POPUP)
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

  /** Injects fixture popup state for headless testing or preview environments. */
  setFixturePopupState(state: ExtensionPopupState): void {
    this.popupState = state?.open ? { ...state } : CLOSED_POPUP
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
      if (typeof bridge?.onBrowserExtensionPopupChanged === 'function') {
        this.unsubPopupChanged = bridge.onBrowserExtensionPopupChanged(state => {
          this.popupState = state?.open ? { ...state } : CLOSED_POPUP
        })
      }
      if (typeof bridge?.listBrowserExtensions === 'function') {
        void this.refresh()
      }
      if (typeof bridge?.getBrowserExtensionPopupState === 'function') {
        void bridge.getBrowserExtensionPopupState().then(state => {
          this.popupState = state?.open ? { ...state } : CLOSED_POPUP
        }).catch(() => undefined)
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
    if (this.unsubPopupChanged) {
      try { this.unsubPopupChanged() } catch { /* ignore */ }
      this.unsubPopupChanged = null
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
    if (this.installing) return null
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
    if (this.installing) return null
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
    if (this.installing) return null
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

  async trigger(
    id: string,
    options?: TriggerBrowserExtensionOptions,
  ): Promise<TriggerBrowserExtensionResult | null> {
    const bridge = this.getBridge()
    if (typeof bridge?.triggerBrowserExtension !== 'function') {
      return null
    }
    this.error = ''
    return this.withBusy(id, async () => {
      try {
        const result = await bridge.triggerBrowserExtension!(id, options)
        if (result?.popup) {
          this.popupState = result.popup.open ? { ...result.popup } : CLOSED_POPUP
        } else if (options?.openInTab && this.popupState.extensionId === id) {
          this.popupState = CLOSED_POPUP
        }
        return result
      } catch (cause) {
        this.error = errorMessage(cause)
        return null
      }
    })
  }

  async openPopup(id: string): Promise<ExtensionPopupState | null> {
    const clean = id.trim()
    if (!clean) return null
    const bridge = this.getBridge()
    if (typeof bridge?.openBrowserExtensionPopup !== 'function') {
      return null
    }
    this.error = ''
    return this.withBusy(clean, async () => {
      try {
        const state = await bridge.openBrowserExtensionPopup!(clean)
        this.popupState = state?.open ? { ...state } : CLOSED_POPUP
        return this.popupState
      } catch (cause) {
        this.error = errorMessage(cause)
        return null
      }
    })
  }

  async closePopup(): Promise<void> {
    const bridge = this.getBridge()
    this.popupState = CLOSED_POPUP
    if (typeof bridge?.closeBrowserExtensionPopup !== 'function') {
      return
    }
    try {
      await bridge.closeBrowserExtensionPopup()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async setPopupBounds(rect: {
    x: number
    y: number
    width: number
    height: number
  }): Promise<void> {
    const bridge = this.getBridge()
    if (typeof bridge?.setBrowserExtensionPopupBounds !== 'function') {
      return
    }
    try {
      await bridge.setBrowserExtensionPopupBounds(rect)
    } catch {
      // Ignore transient geometry sync races during panel close/resize.
    }
  }

  async openInTab(id: string): Promise<TriggerBrowserExtensionResult | null> {
    const clean = id.trim()
    if (!clean) return null
    const result = await this.trigger(clean, { openInTab: true })
    if (this.popupState.extensionId === clean) {
      this.popupState = CLOSED_POPUP
    }
    return result
  }

  async togglePopup(id: string): Promise<void> {
    const clean = id.trim()
    if (!clean) return
    if (this.popupState.open && this.popupState.extensionId === clean) {
      await this.closePopup()
      return
    }
    await this.trigger(clean)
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
