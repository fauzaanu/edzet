<script lang="ts">
  import { Globe, Maximize2, X } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import {
    browserStore,
    MAX_SIDE_PANE_WIDTH,
    MIN_SIDE_PANE_WIDTH,
    type BrowserStore,
  } from '../stores/browser.svelte'
  import BrowserAdBlockBar from './BrowserAdBlockBar.svelte'
  import BrowserAnnotationsPopover from './BrowserAnnotationsPopover.svelte'
  import BrowserCompatBanner from './BrowserCompatBanner.svelte'
  import BrowserEngineBar from './BrowserEngineBar.svelte'
  import BrowserFindBar from './BrowserFindBar.svelte'
  import BrowserSetup from './BrowserSetup.svelte'
  import BrowserToolbar from './BrowserToolbar.svelte'
  import BrowserViewBar from './BrowserViewBar.svelte'
  import BrowserViewport from './BrowserViewport.svelte'

  let { store = browserStore, onpoptotab, onclose }: {
    store?: BrowserStore
    onpoptotab?: () => void
    onclose?: () => void
  } = $props()

  let paneEl: HTMLElement | undefined
  let toolbar = $state<{ focusAddressBar?: () => void }>()
  let dragging = $state(false)
  let activeDrag: {
    pointerId: number
    handleEl: HTMLElement
    startX: number
    startWidth: number
  } | null = null

  function handleWindowBlur() {
    finishResize()
  }

  function finishResize(pointerId?: number) {
    if (!activeDrag) return
    if (pointerId !== undefined && activeDrag.pointerId !== pointerId) return
    const drag = activeDrag
    activeDrag = null
    dragging = false
    if (typeof window !== 'undefined') {
      window.removeEventListener('blur', handleWindowBlur)
    }
    if (drag.handleEl.hasPointerCapture?.(drag.pointerId)) {
      drag.handleEl.releasePointerCapture(drag.pointerId)
    }
    store.requestBoundsSync()
  }

  onMount(() => {
    store.setSurfaceMode('side-pane')
    return () => {
      finishResize()
      if (store.surfaceMode === 'side-pane') {
        store.setSurfaceMode('hidden')
      }
    }
  })

  function startResize(event: PointerEvent) {
    if (event.button !== 0) return
    finishResize()
    const handleEl = event.currentTarget as HTMLElement
    const measuredWidth = paneEl ? Math.round(paneEl.getBoundingClientRect().width) : 0
    const startWidth = measuredWidth > 0 ? measuredWidth : store.sidePaneWidth
    activeDrag = {
      pointerId: event.pointerId,
      handleEl,
      startX: event.clientX,
      startWidth,
    }
    dragging = true
    handleEl.setPointerCapture?.(event.pointerId)
    if (typeof window !== 'undefined') {
      window.addEventListener('blur', handleWindowBlur)
    }
    event.preventDefault()
  }

  function moveResize(event: PointerEvent) {
    if (!activeDrag || event.pointerId !== activeDrag.pointerId) return
    const delta = activeDrag.startX - event.clientX
    store.setSidePaneWidth(activeDrag.startWidth + delta)
  }

  function endResize(event: PointerEvent) {
    finishResize(event.pointerId)
  }

  function resizeByKey(event: KeyboardEvent) {
    if (event.key === 'ArrowLeft') {
      event.preventDefault()
      store.setSidePaneWidth(store.sidePaneWidth + 24)
      store.requestBoundsSync()
    } else if (event.key === 'ArrowRight') {
      event.preventDefault()
      store.setSidePaneWidth(store.sidePaneWidth - 24)
      store.requestBoundsSync()
    }
  }

  function popToTab() {
    if (onpoptotab) onpoptotab()
    else store.popToWorkspaceTab()
  }

  function closePane() {
    if (onclose) onclose()
    else store.closeSidePane()
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || store.overlaySuppressed) return
    store.handleKeydown(event, {
      focusAddressBar: () => toolbar?.focusAddressBar?.(),
    })
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<aside
  bind:this={paneEl}
  class="browser-side-pane"
  class:dragging
  style:--browser-pane-width={`${store.sidePaneWidth}px`}
  aria-label="Browser side pane"
  data-browser-surface="side-pane"
  onkeydown={handleKeydown}
>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    class="resize-handle"
    role="separator"
    aria-orientation="vertical"
    aria-label="Resize browser side pane"
    aria-valuemin={MIN_SIDE_PANE_WIDTH}
    aria-valuemax={MAX_SIDE_PANE_WIDTH}
    aria-valuenow={store.sidePaneWidth}
    tabindex="0"
    onpointerdown={startResize}
    onpointermove={moveResize}
    onpointerup={endResize}
    onpointercancel={endResize}
    onlostpointercapture={endResize}
    onkeydown={resizeByKey}
  ></div>

  <div class="pane-inner">
    <header class="pane-header">
      <div class="pane-title">
        <Globe size={14} strokeWidth={1.75} />
        <span>Browser</span>
      </div>
      <div class="pane-actions">
        <button
          type="button"
          class="ghost sm icon"
          aria-label="Open in full tab"
          title="Open in full tab"
          onclick={popToTab}
        >
          <Maximize2 size={13} strokeWidth={1.75} />
        </button>
        <button
          type="button"
          class="ghost sm icon"
          aria-label="Close browser side pane"
          title="Close side pane"
          onclick={closePane}
        >
          <X size={14} strokeWidth={1.75} />
        </button>
      </div>
    </header>

    {#if !store.installed}
      <BrowserSetup {store} compact />
    {:else if !store.activeFile}
      <div class="file-status">
        <p role="status">{store.error || 'Opening browser file…'}</p>
        {#if store.error}
          <button type="button" class="ghost sm" onclick={() => void store.ensureFile()}>Try again</button>
        {/if}
      </div>
    {:else}
      <BrowserToolbar
        bind:this={toolbar}
        {store}
        sidebarOpen={store.sidePaneTrailOpen}
        ontoggle={() => store.toggleTrailPanel('side-pane')}
        compact
      />
      {#if store.activeToolbarBar === 'adblock'}
        <BrowserAdBlockBar {store} compact />
      {:else if store.activeToolbarBar === 'view'}
        <BrowserViewBar {store} compact />
      {:else if store.activeToolbarBar === 'engine'}
        <BrowserEngineBar {store} compact />
      {/if}
      <BrowserCompatBanner {store} compact />
      {#if store.findOpen}
        <BrowserFindBar {store} />
      {/if}
      {#if store.commentsPanelOpen}
        <section class="inline-drawer" aria-label="Page notes">
          <BrowserAnnotationsPopover {store} docked onclose={() => store.closeCommentsPanel()} />
        </section>
      {/if}
      <BrowserViewport {store} compact />
    {/if}
  </div>
</aside>

<style>
  .browser-side-pane {
    position: relative;
    flex: 1 1 auto;
    inline-size: min(var(--browser-pane-width), 100%);
    min-inline-size: 0;
    block-size: 100%;
    display: flex;
    background: var(--paper);
    border-inline-start: 1px solid var(--line);
    overflow: hidden;
  }

  .resize-handle {
    position: absolute;
    inset-block: 0;
    inset-inline-start: 0;
    inline-size: 6px;
    z-index: 3;
    cursor: col-resize;
    background: transparent;
    touch-action: none;
    transition: background-color 120ms var(--ease);
  }
  .resize-handle:hover,
  .resize-handle:focus-visible,
  .browser-side-pane.dragging .resize-handle {
    background: var(--accent-tint);
  }

  .pane-inner {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .file-status {
    margin: auto;
    padding: 16px;
    text-align: center;
    font-size: var(--fs-13);
    overflow-wrap: anywhere;
  }

  .pane-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-block-size: 36px;
    padding: 3px 6px 3px 10px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }
  .pane-title {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }
  .pane-actions {
    display: flex;
    align-items: center;
    gap: 2px;
  }


  .inline-drawer {
    flex: 0 1 auto;
    max-block-size: 46%;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
    overflow: hidden;
  }

  @media print {
    .browser-side-pane {
      display: none;
    }
  }
</style>
