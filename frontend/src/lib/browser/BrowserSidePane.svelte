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
  import BrowserFindBar from './BrowserFindBar.svelte'
  import BrowserSetup from './BrowserSetup.svelte'
  import BrowserToolbar from './BrowserToolbar.svelte'
  import BrowserSidebar from './BrowserSidebar.svelte'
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
  let dragStartX = 0
  let dragStartWidth = 0

  onMount(() => {
    store.setSurfaceMode('side-pane')
    return () => {
      if (store.surfaceMode === 'side-pane') {
        store.setSurfaceMode('hidden')
      }
    }
  })

  function startResize(event: PointerEvent) {
    if (event.button !== 0) return
    dragging = true
    dragStartX = event.clientX
    const measuredWidth = paneEl ? Math.round(paneEl.getBoundingClientRect().width) : 0
    dragStartWidth = measuredWidth > 0 ? measuredWidth : store.sidePaneWidth
    ;(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId)
    event.preventDefault()
  }

  function moveResize(event: PointerEvent) {
    if (!dragging) return
    const delta = dragStartX - event.clientX
    store.setSidePaneWidth(dragStartWidth + delta)
  }

  function endResize(event: PointerEvent) {
    if (!dragging) return
    dragging = false
    const el = event.currentTarget as HTMLElement
    if (el.hasPointerCapture?.(event.pointerId)) {
      el.releasePointerCapture(event.pointerId)
    }
    store.requestBoundsSync()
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
      {/if}
      {#if store.findOpen}
        <BrowserFindBar {store} />
      {/if}
      {#if store.sidePaneTrailOpen}
        <section class="inline-drawer sidebar-drawer" aria-label="Pages and browser tools">
          {#key store.activeFile?.id}
            <BrowserSidebar {store} compact />
          {/key}
        </section>
      {:else if store.commentsPanelOpen}
        <section class="inline-drawer" aria-label="Page notes">
          <BrowserAnnotationsPopover {store} docked onclose={() => store.closeCommentsPanel()} />
        </section>
      {/if}
      <BrowserViewport {store} />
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
    inset-inline-start: -3px;
    inline-size: 6px;
    z-index: 3;
    cursor: col-resize;
    background: transparent;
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

  .inline-drawer.sidebar-drawer { flex-basis: 46%; }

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
