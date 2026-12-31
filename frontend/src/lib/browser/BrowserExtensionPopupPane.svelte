<script lang="ts">
  import { IconButton, PanelFrame } from '../ui'
  import { ArrowUpRight, Puzzle, Settings, X } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import {
    browserExtensions,
    type BrowserExtensionsStore,
  } from '../stores/browserExtensions.svelte'

  let {
    store = browserExtensions,
    browser = browserStore,
    compact = false,
  }: {
    store?: BrowserExtensionsStore
    browser?: BrowserStore
    compact?: boolean
  } = $props()

  let paneEl = $state<HTMLElement>()
  let anchorEl = $state<HTMLDivElement>()
  let rafId: number | null = null
  let lastBoundsKey = ''

  const popup = $derived(store.popupState)
  const matchedExtension = $derived(
    popup.extensionId ? store.extensions.find(ext => ext.id === popup.extensionId) : undefined,
  )
  const displayName = $derived(popup.name || matchedExtension?.name || 'Extension')
  const displayIcon = $derived(popup.iconDataUrl || matchedExtension?.iconDataUrl || '')
  const hasOptions = $derived(Boolean(matchedExtension?.optionsPage))

  function measureAnchorRect(): { x: number; y: number; width: number; height: number } {
    if (!anchorEl || !popup.open || browser.overlaySuppressed) {
      return { x: 0, y: 0, width: 0, height: 0 }
    }
    const rect = anchorEl.getBoundingClientRect()
    let left = rect.left
    let top = rect.top
    let right = rect.right
    let bottom = rect.bottom

    if (typeof window !== 'undefined') {
      if (window.innerWidth > 0) {
        left = Math.max(left, 0)
        right = Math.min(right, window.innerWidth)
      }
      if (window.innerHeight > 0) {
        top = Math.max(top, 0)
        bottom = Math.min(bottom, window.innerHeight)
      }
    }

    const x = Math.max(0, Math.ceil(left - 0.05))
    const y = Math.max(0, Math.ceil(top - 0.05))
    const width = Math.max(0, Math.floor(right + 0.05) - x)
    const height = Math.max(0, Math.floor(bottom + 0.05) - y)
    return { x, y, width, height }
  }

  function pushPopupBounds(force = false) {
    const rect = measureAnchorRect()
    const key = `${rect.x},${rect.y},${rect.width},${rect.height}`
    if (!force && key === lastBoundsKey) return
    lastBoundsKey = key
    void store.setPopupBounds(rect)
  }

  function schedulePushBounds() {
    if (typeof requestAnimationFrame === 'undefined') {
      pushPopupBounds()
      return
    }
    if (rafId !== null) return
    rafId = requestAnimationFrame(() => {
      rafId = null
      pushPopupBounds()
    })
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && !event.defaultPrevented && !event.isComposing && event.keyCode !== 229) {
      event.preventDefault()
      void store.closePopup()
    }
  }

  onMount(() => {
    pushPopupBounds(true)
    const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(schedulePushBounds) : null
    if (observer && anchorEl) observer.observe(anchorEl)
    if (observer && paneEl) observer.observe(paneEl)
    const workspace = paneEl?.closest('.workspace-region') ?? paneEl?.closest('.workspace')
    if (observer && workspace) observer.observe(workspace)

    const mutationObserver = typeof MutationObserver !== 'undefined'
      ? new MutationObserver(schedulePushBounds)
      : null
    if (mutationObserver && workspace) {
      mutationObserver.observe(workspace, {
        childList: true,
        attributes: true,
        attributeFilter: ['class', 'style', 'hidden'],
      })
    }

    const onVisibility = () => {
      if (!document.hidden) schedulePushBounds()
    }
    window.addEventListener('resize', schedulePushBounds)
    window.addEventListener('scroll', schedulePushBounds, { capture: true, passive: true })
    window.addEventListener('focus', schedulePushBounds)
    document.addEventListener('visibilitychange', onVisibility)

    return () => {
      if (rafId !== null && typeof cancelAnimationFrame !== 'undefined') {
        cancelAnimationFrame(rafId)
        rafId = null
      }
      observer?.disconnect()
      mutationObserver?.disconnect()
      window.removeEventListener('resize', schedulePushBounds)
      window.removeEventListener('scroll', schedulePushBounds, true)
      window.removeEventListener('focus', schedulePushBounds)
      document.removeEventListener('visibilitychange', onVisibility)
      // Hide/zero native extensionPopupView cleanly on unmount.
      void store.setPopupBounds({ x: 0, y: 0, width: 0, height: 0 })
    }
  })

  $effect(() => {
    void [popup.open, popup.extensionId, browser.overlaySuppressed, browser.boundsSyncTick, anchorEl]
    schedulePushBounds()
  })
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<aside
  bind:this={paneEl}
  class="extension-popup-pane"
  class:compact
  aria-label={`${displayName} extension popup`}
  data-extension-popup-pane={popup.extensionId || 'active'}
  onkeydown={handleKeydown}
>
  <PanelFrame />
  <header class="popup-header">
    <div class="popup-heading">
      {#if displayIcon}
        <img class="popup-icon" src={displayIcon} alt="" width="16" height="16" />
      {:else}
        <Puzzle size={14} strokeWidth={1.8} aria-hidden="true" />
      {/if}
      <h2 dir="auto" title={displayName}>{displayName}</h2>
    </div>
    <div class="popup-actions">
      {#if popup.extensionId}
        <IconButton
          size="sm"
          label="Open in tab"
          title="Open in tab"
          data-extension-popup-action="open-in-tab"
          onclick={() => {
            if (popup.extensionId) void store.openInTab(popup.extensionId)
          }}
        >
          <ArrowUpRight size={14} strokeWidth={1.8} aria-hidden="true" />
        </IconButton>
      {/if}
      {#if popup.extensionId && hasOptions}
        <IconButton
          size="sm"
          label="Extension options"
          title="Options"
          data-extension-popup-action="options"
          onclick={() => {
            if (popup.extensionId) void store.openOptions(popup.extensionId)
          }}
        >
          <Settings size={13} strokeWidth={1.8} aria-hidden="true" />
        </IconButton>
      {/if}
      <IconButton
        size="sm"
        label="Close extension popup"
        title="Close (Escape)"
        data-extension-popup-action="close"
        onclick={() => void store.closePopup()}
      >
        <X size={14} strokeWidth={1.8} aria-hidden="true" />
      </IconButton>
    </div>
  </header>

  <div class="popup-body">
    <div
      bind:this={anchorEl}
      class="extension-popup-anchor"
      data-extension-popup-anchor
      aria-label={`${displayName} viewport`}
    ></div>
  </div>
</aside>

<style>
  .extension-popup-pane {
    position: relative;
    flex: none;
    inline-size: 380px;
    max-inline-size: 55%;
    min-inline-size: 280px;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    border-inline-start: 1px solid var(--line);
    overflow: hidden;
  }

  .extension-popup-pane.compact {
    inline-size: min(380px, 52%);
    min-inline-size: 240px;
  }

  .popup-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    block-size: var(--h-workspace-header);
    min-block-size: var(--h-workspace-header);
    padding-inline: 12px 6px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }

  .popup-heading {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 7px;
  }

  .popup-heading :global(svg),
  .popup-icon {
    flex: none;
  }

  .popup-icon {
    inline-size: 16px;
    block-size: 16px;
    object-fit: contain;
    border-radius: var(--r-mark);
    display: block;
  }

  .popup-heading h2 {
    margin: 0;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }

  .popup-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
  }

  .popup-body {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    background: var(--paper);
    overflow: hidden;
  }

  .extension-popup-anchor {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    inline-size: 100%;
    block-size: 100%;
  }
</style>
