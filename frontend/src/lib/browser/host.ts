import type { BrowserStore } from '../stores/browser.svelte'

export type BrowserCommandAction =
  | 'open-browser'
  | 'new-tab'
  | 'open-link'
  | 'toggle-side-pane'
  | 'open-settings'
  | 'plugin-deactivated'

export interface BrowserCommandDetail {
  action?: string
  url?: string
  browserDocId?: string
  trailNodeId?: string
  annotationId?: string
  openInSidePane?: boolean
}

export interface BrowserHostActions {
  isEnabled: () => boolean
  isWorkspaceTabOpen: () => boolean
  openWorkspaceTab: () => void
  dockToSidePane: () => void
  openSettings: () => void
  leaveStudioView?: () => void
}

export interface AppOverlayState {
  panel: string | null
  paletteOpen: boolean
  updateModalOpen: boolean
  pageStylesOpen: boolean
  contextMenuOpen: boolean
  pluginModalOpen: boolean
  chatOverlayOpen: boolean
}

export interface BrowserShortcutEvent {
  key: string
  code?: string
  metaKey: boolean
  ctrlKey: boolean
  altKey: boolean
  shiftKey: boolean
  isComposing?: boolean
  defaultPrevented?: boolean
  keyCode?: number
  preventDefault(): void
}

export interface BrowserShortcutContext {
  enabled: boolean
  active: boolean
  overlayOpen: boolean
  studioViewOpen: boolean
  typing: boolean
  focusAddressBar?: () => void
  startPinMode?: () => void
}

/**
 * Handles custom `edzet:browser-command` events dispatched by the bundled
 * `browser` plugin's command palette registrations.
 */
export function handleBrowserCommand(
  store: BrowserStore,
  detail: BrowserCommandDetail | null | undefined,
  actions: BrowserHostActions,
): boolean {
  const action = detail?.action
  if (!action) return false

  if (action === 'plugin-deactivated') {
    void store.teardownForPluginDisable()
    return true
  }

  if (!actions.isEnabled()) return false

  switch (action) {
    case 'open-browser':
      actions.openWorkspaceTab()
      return true

    case 'open-settings':
      actions.openSettings()
      return true

    case 'toggle-side-pane':
      if (actions.isWorkspaceTabOpen()) {
        actions.dockToSidePane()
      } else {
        if (!store.sidePaneOpen) actions.leaveStudioView?.()
        store.toggleSidePane()
      }
      return true

    case 'open-link': {
      if (detail?.openInSidePane && !actions.isWorkspaceTabOpen()) {
        actions.leaveStudioView?.()
        if (!store.sidePaneOpen) store.toggleSidePane()
      } else if (!actions.isWorkspaceTabOpen() && !store.sidePaneOpen) {
        actions.leaveStudioView?.()
        store.toggleSidePane()
      } else if (store.sidePaneOpen) {
        actions.leaveStudioView?.()
      }
      void (async () => {
        if (detail?.browserDocId) {
          await store.openBrowserFile(detail.browserDocId)
          if (detail.trailNodeId) {
            await store.switchTrailNode(detail.trailNodeId)
          }
          if (detail.annotationId) {
            await store.focusAnnotation(detail.annotationId)
          }
          return
        }
        const targetUrl = detail?.url?.trim()
        if (targetUrl) {
          let safeTarget = ''
          try {
            const parsed = new URL(targetUrl)
            if ((parsed.protocol === 'http:' || parsed.protocol === 'https:') && parsed.host) {
              safeTarget = parsed.toString()
            }
          } catch { /* ignore invalid scheme/URL */ }
          if (!safeTarget) return
          const existing = store.tabs.find(t => t.url === safeTarget)
          if (existing) {
            await store.activateTab(existing.id)
          } else if (store.installed || store.hasAnyReadyEngine) {
            await store.openTab({ url: safeTarget, activate: true })
          }
        }
      })()
      return true
    }

    case 'new-tab': {
      if (!actions.isWorkspaceTabOpen() && !store.sidePaneOpen) {
        actions.openWorkspaceTab()
      } else if (store.sidePaneOpen) {
        actions.leaveStudioView?.()
      }
      if (store.installed) {
        let safeUrl: string | undefined
        if (detail?.url) {
          try {
            const parsed = new URL(detail.url.trim())
            if ((parsed.protocol === 'http:' || parsed.protocol === 'https:') && parsed.host) {
              safeUrl = parsed.toString()
            }
          } catch { /* ignore */ }
        }
        void store.openTab({
          ...(safeUrl ? { url: safeUrl } : {}),
          activate: true,
        })
      }
      return true
    }

    default:
      return false
  }
}

/**
 * Returns true when any top-level App overlay is open and the native Chromium
 * child view must yield z-order so Edzet chrome stays visible above it.
 */
export function hasActiveAppOverlay(state: AppOverlayState): boolean {
  return Boolean(
    state.panel ||
    state.paletteOpen ||
    state.updateModalOpen ||
    state.pageStylesOpen ||
    state.contextMenuOpen ||
    state.pluginModalOpen ||
    state.chatOverlayOpen,
  )
}

/**
 * Core Edzet keyboard chords that Browser shortcuts must never intercept.
 */
export function isEdzetCoreShortcut(event: BrowserShortcutEvent): boolean {
  const mod = event.metaKey || event.ctrlKey
  if (!mod || event.altKey) return false
  const key = event.key.toLowerCase()
  const code = event.code ?? ''

  if (!event.shiftKey) {
    if (key === 's' || code === 'KeyS') return true
    if (key === 'k' || code === 'KeyK') return true
    if (key === 'p' || code === 'KeyP') return true
    if (key === '\\' || code === 'Backslash') return true
    return false
  }

  if (key === 'p' || code === 'KeyP') return true
  if (key === 'b' || code === 'KeyB') return true
  if (key === 'd' || code === 'KeyD') return true
  return false
}

/**
 * Whether the keyboard event matches the one-shot Element Pin shortcut
 * (`⌘⇧M` / `Ctrl+Shift+M`).
 */
export function isBrowserPinShortcut(event: BrowserShortcutEvent): boolean {
  const mod = event.metaKey || event.ctrlKey
  if (!mod || !event.shiftKey || event.altKey) return false
  const key = event.key.toLowerCase()
  const code = event.code ?? ''
  return key === 'm' || code === 'KeyM'
}

/**
 * Routes a global window keydown to BrowserStore when the embedded Browser is
 * active or focused, while preserving IME composition and Edzet core chords.
 */
export function routeBrowserShortcut(
  store: BrowserStore,
  event: BrowserShortcutEvent,
  context: BrowserShortcutContext,
): boolean {
  if (!context.enabled || !context.active || context.overlayOpen || context.studioViewOpen) {
    return false
  }
  if (event.defaultPrevented || event.isComposing || event.keyCode === 229) {
    return false
  }
  if (isEdzetCoreShortcut(event)) {
    return false
  }
  const mod = event.metaKey || event.ctrlKey
  if (!mod && !event.altKey && context.typing && event.key !== 'Escape') {
    return false
  }
  if (isBrowserPinShortcut(event)) {
    const storeWithPin = store as BrowserStore & { startPinMode?: () => void }
    const triggerPin = context.startPinMode ?? (
      typeof storeWithPin.startPinMode === 'function'
        ? () => storeWithPin.startPinMode?.()
        : undefined
    )
    if (triggerPin) {
      event.preventDefault()
      triggerPin()
      return true
    }
    return false
  }
  return store.handleKeydown(
    event as KeyboardEvent,
    context.focusAddressBar ? { focusAddressBar: context.focusAddressBar } : undefined,
  )
}
