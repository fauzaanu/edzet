<script lang="ts">
  import { onMount } from 'svelte'
  import type {
    BrowserBubblesOverlayAction,
    BrowserBubblesOverlayState,
    DetachedElectronBridge,
  } from '../core/detachedBridge'
  import BrowserBubbles, { type BubblesTightRect } from './BrowserBubbles.svelte'

  function getBridge(): DetachedElectronBridge | undefined {
    if (typeof globalThis === 'undefined') return undefined
    return (globalThis as unknown as { __edzetElectron?: DetachedElectronBridge }).__edzetElectron
  }

  let overlayState = $state.raw<BrowserBubblesOverlayState | null>(null)
  let tightRect = $state.raw<BubblesTightRect | null>(null)
  let lastSentKey = ''

  function sendOverlayBounds(nextTight: BubblesTightRect | null, state: BrowserBubblesOverlayState | null) {
    const bridge = getBridge()
    if (typeof bridge?.setBrowserBubblesOverlayBounds !== 'function') return

    if (!state?.visible || !nextTight || nextTight.width <= 0 || nextTight.height <= 0) {
      const zeroKey = '0,0,0,0'
      if (lastSentKey === zeroKey) return
      lastSentKey = zeroKey
      void bridge.setBrowserBubblesOverlayBounds({ x: 0, y: 0, width: 0, height: 0 })
      return
    }

    const hostRect = {
      x: Math.max(0, Math.round(state.viewportRect.x + nextTight.x)),
      y: Math.max(0, Math.round(state.viewportRect.y + nextTight.y)),
      width: Math.max(0, Math.round(nextTight.width)),
      height: Math.max(0, Math.round(nextTight.height)),
    }
    const nextKey = `${hostRect.x},${hostRect.y},${hostRect.width},${hostRect.height}`
    if (lastSentKey === nextKey) return
    lastSentKey = nextKey
    void bridge.setBrowserBubblesOverlayBounds(hostRect)
  }

  function handleBoundsChange(next: BubblesTightRect | null) {
    tightRect = next
    sendOverlayBounds(next, overlayState)
  }

  function handleAction(action: BrowserBubblesOverlayAction) {
    const bridge = getBridge()
    if (typeof bridge?.sendBrowserBubblesAction === 'function') {
      void bridge.sendBrowserBubblesAction(action)
    }
  }

  $effect(() => {
    sendOverlayBounds(tightRect, overlayState)
  })

  onMount(() => {
    // Keep the overlay window surface completely transparent so the full-width webpage
    // shines cleanly around rounded bubble cards.
    document.documentElement.classList.add('bubbles-overlay-surface')
    document.body.classList.add('bubbles-overlay-surface')

    const bridge = getBridge()
    const unsub =
      typeof bridge?.onBrowserBubblesState === 'function'
        ? bridge.onBrowserBubblesState(next => {
            overlayState = next
          })
        : () => {}

    if (typeof bridge?.browserBubblesOverlayReady === 'function') {
      void bridge.browserBubblesOverlayReady()
    }

    return () => {
      unsub()
      document.documentElement.classList.remove('bubbles-overlay-surface')
      document.body.classList.remove('bubbles-overlay-surface')
    }
  })
</script>

<div
  class="app bubbles-overlay-app"
  lang="en"
  dir="ltr"
  data-theme={overlayState?.theme || 'system'}
  style:--accent-light={overlayState?.accentLight || undefined}
  style:--accent-dark={overlayState?.accentDark || undefined}
  style:--accent-fill={overlayState?.accentFill || undefined}
  style:--ui-font={overlayState?.uiFont || undefined}
>
  <BrowserBubbles
    {overlayState}
    offsetX={tightRect?.x ?? 0}
    offsetY={tightRect?.y ?? 0}
    onaction={handleAction}
    onboundschange={handleBoundsChange}
  />
</div>

<style>
  :global(html.bubbles-overlay-surface),
  :global(body.bubbles-overlay-surface),
  :global(body.bubbles-overlay-surface #app) {
    background: transparent !important;
    background-color: transparent !important;
    overflow: hidden;
  }

  .bubbles-overlay-app {
    position: fixed;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    background: transparent;
    overflow: hidden;
    pointer-events: none;
  }
</style>
