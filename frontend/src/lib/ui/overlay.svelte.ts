import { untrack } from 'svelte'
import { browserFeature } from '../browser/feature.svelte'
import { browserStore } from '../stores/browser.svelte'

// Native browser views must yield while floating UI covers the workspace.
export function useOverlay(isOpen: () => boolean) {
  $effect(() => {
    if (isOpen() && browserFeature.enabled) return untrack(() => browserStore.pushOverlay())
  })
}

// Keep inherited tokens and the nearest native top layer. A trigger can
// mount before showModal/showPopover, so include the host during setup.
export function portalTarget(trigger: HTMLElement | null) {
  return trigger?.closest<HTMLElement>('dialog, [popover], .app') ?? '.app'
}
