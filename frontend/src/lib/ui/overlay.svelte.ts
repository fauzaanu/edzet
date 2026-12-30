import { untrack } from 'svelte'
import { browserFeature } from '../browser/feature.svelte'
import { browserStore } from '../stores/browser.svelte'

// Native browser views must yield while floating UI covers the workspace.
export function useOverlay(isOpen: () => boolean) {
  $effect(() => {
    if (isOpen() && browserFeature.enabled) return untrack(() => browserStore.pushOverlay())
  })
}
