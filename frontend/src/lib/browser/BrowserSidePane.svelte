<script lang="ts">
  import { PanelFrame, Button, IconButton, type Choice } from '../ui'
  import { ArrowLeftRight, ArrowUpDown, Columns2, Globe, Maximize2, Minimize2, PanelLeft, Rows2, X } from '@lucide/svelte'
  import { onMount, untrack } from 'svelte'
  import PanelLayoutMenu from '../components/PanelLayoutMenu.svelte'
  import {
    browserStore,
    DEFAULT_SIDE_PANE_WIDTH,
    MAX_SIDE_PANE_WIDTH,
    MIN_SIDE_PANE_WIDTH,
    type BrowserStore,
  } from '../stores/browser.svelte'
  import type { CenterSplitOrientation } from '../stores/layout.svelte'
  import BrowserAdBlockBar from './BrowserAdBlockBar.svelte'
  import BrowserAnnotationsPopover from './BrowserAnnotationsPopover.svelte'
  import BrowserExtensionPopupPane from './BrowserExtensionPopupPane.svelte'
  import BrowserExtensionsPanel from './BrowserExtensionsPanel.svelte'
  import BrowserFindBar from './BrowserFindBar.svelte'
  import BrowserToolbar from './BrowserToolbar.svelte'
  import BrowserViewBar from './BrowserViewBar.svelte'
  import BrowserViewport from './BrowserViewport.svelte'
  import { browserExtensions } from '../stores/browserExtensions.svelte'

  let {
    store = browserStore,
    orientation = 'horizontal',
    swapped = false,
    embedded = false,
    detached = false,
    macTrafficLights = false,
    layoutOptions,
    onlayoutaction,
    ondragstart,
    ondragend,
    ontoggleorientation,
    onswap,
    onpoptotab,
    ondockback,
    onclose,
  }: {
    store?: BrowserStore
    orientation?: CenterSplitOrientation
    swapped?: boolean
    embedded?: boolean
    detached?: boolean
    macTrafficLights?: boolean
    layoutOptions?: readonly Choice<string>[]
    onlayoutaction?: (action: string) => void
    ondragstart?: (event: DragEvent) => void
    ondragend?: () => void
    ontoggleorientation?: () => void
    onswap?: () => void
    onpoptotab?: () => void
    ondockback?: () => void
    onclose?: () => void
  } = $props()

  let paneEl: HTMLElement | undefined
  let width = $state(0)
  const stacked = $derived(width > 0 && width < 440)
  const extensionPopupOpen = $derived(browserExtensions.popupState.open)
  let toolbar = $state<{ focusAddressBar?: () => void }>()
  $effect(() => {
    void extensionPopupOpen
    untrack(() => store.requestBoundsSync())
  })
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
    store.setSurfaceMode('side-pane', { syncSidePaneOpen: !embedded })
    return () => {
      finishResize()
      if (store.surfaceMode === 'side-pane') {
        store.setSurfaceMode('hidden', { syncSidePaneOpen: false })
      }
    }
  })

  // Immediately re-measure native WebContentsView bounds whenever split orientation or pane order flips.
  $effect(() => {
    void [orientation, swapped]
    untrack(() => store.requestBoundsSync())
  })

  function startResize(event: PointerEvent) {
    if (event.button !== 0 || orientation === 'vertical') return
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
    const delta = swapped
      ? event.clientX - activeDrag.startX
      : activeDrag.startX - event.clientX
    store.setSidePaneWidth(activeDrag.startWidth + delta)
  }

  function endResize(event: PointerEvent) {
    finishResize(event.pointerId)
  }

  function resetHorizontalWidth() {
    store.setSidePaneWidth(DEFAULT_SIDE_PANE_WIDTH)
    store.requestBoundsSync()
  }

  function resizeByKey(event: KeyboardEvent) {
    const sign = swapped ? -1 : 1
    if (event.key === 'ArrowLeft') {
      event.preventDefault()
      store.setSidePaneWidth(store.sidePaneWidth + 24 * sign)
      store.requestBoundsSync()
    } else if (event.key === 'ArrowRight') {
      event.preventDefault()
      store.setSidePaneWidth(store.sidePaneWidth - 24 * sign)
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
  bind:clientWidth={width}
  class="browser-side-pane"
  class:dragging
  class:embedded
  class:vertical={orientation === 'vertical'}
  style:--browser-pane-width={embedded ? undefined : `${store.sidePaneWidth}px`}
  aria-label="Browser side pane"
  data-browser-surface="side-pane"
  data-split-orientation={orientation}
  onkeydown={handleKeydown}
>
  {#if !embedded && orientation === 'horizontal'}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <div
      class="resize-handle"
      class:swapped
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize browser side pane"
      aria-valuemin={MIN_SIDE_PANE_WIDTH}
      aria-valuemax={MAX_SIDE_PANE_WIDTH}
      aria-valuenow={store.sidePaneWidth}
      title="Drag to resize · Double-click to reset"
      tabindex="0"
      onpointerdown={startResize}
      onpointermove={moveResize}
      onpointerup={endResize}
      onpointercancel={endResize}
      onlostpointercapture={endResize}
      ondblclick={resetHorizontalWidth}
      onkeydown={resizeByKey}
    ></div>
  {/if}

  {#if !embedded}<PanelFrame />{/if}
  <div class="pane-inner">
    <!-- svelte-ignore a11y_no_static_element_interactions (Draggable brushed chrome header; keyboard users use PanelLayoutMenu.) -->
    <header
      class="pane-header"
      class:draggable={!!ondragstart && !detached}
      class:detached
      class:mac-inset={detached && macTrafficLights}
      draggable={!!ondragstart && !detached}
      {ondragstart}
      {ondragend}
    >
      <div class="pane-title">
        <Globe size={14} strokeWidth={1.75} />
        <span>Browser</span>
      </div>
      <div class="pane-actions">
        {#if detached && store.activeFile}
          <IconButton size="sm" label="Pages" aria-pressed={store.sidePaneTrailOpen}
            onclick={() => store.toggleTrailPanel('side-pane')}>
            <PanelLeft size={14} />
          </IconButton>
        {/if}
        {#if detached && ondockback}
          <Button variant="ghost" size="sm" class="dock-back-btn" title="Dock back to main window" onclick={ondockback}>
            <Minimize2 size={13} strokeWidth={1.85} aria-hidden="true" />
            <span>Dock back</span>
          </Button>
        {:else if layoutOptions?.length && onlayoutaction}
          <PanelLayoutMenu label="Browser panel layout" options={layoutOptions} onselect={onlayoutaction} />
        {/if}
        {#if ontoggleorientation}
          <IconButton
            size="sm"
            label={orientation === 'vertical' ? 'Split side by side' : 'Stack vertically'}
            title={orientation === 'vertical' ? 'Split Document and Browser side by side' : 'Stack Document and Browser vertically'}
            onclick={ontoggleorientation}
          >
            {#if orientation === 'vertical'}
              <Columns2 size={13} strokeWidth={1.75} />
            {:else}
              <Rows2 size={13} strokeWidth={1.75} />
            {/if}
          </IconButton>
        {/if}
        {#if onswap}
          <IconButton
            size="sm"
            label={orientation === 'vertical' ? 'Swap top and bottom' : 'Swap left and right'}
            title={orientation === 'vertical' ? 'Swap Document and Browser top/bottom' : 'Swap Document and Browser left/right'}
            onclick={onswap}
          >
            {#if orientation === 'vertical'}
              <ArrowUpDown size={13} strokeWidth={1.75} />
            {:else}
              <ArrowLeftRight size={13} strokeWidth={1.75} />
            {/if}
          </IconButton>
        {/if}
        {#if !detached}
          <IconButton
            size="sm"
            label="Open in full tab"
            title="Open in full tab"
            onclick={popToTab}
          >
            <Maximize2 size={13} strokeWidth={1.75} />
          </IconButton>
          <IconButton
            size="sm"
            label="Close browser side pane"
            title="Close side pane"
            onclick={closePane}
          >
            <X size={14} strokeWidth={1.75} />
          </IconButton>
        {/if}
      </div>
    </header>

    {#if !store.activeFile}
      <div class="file-status">
        <p role="status">{store.error || 'Opening browser file…'}</p>
        {#if store.error}
          <Button variant="ghost" size="sm" onclick={() => void store.ensureFile()}>Try again</Button>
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
      {#if store.extensionsPanelOpen}
        <section class="inline-drawer" aria-label="Browser extensions">
          <BrowserExtensionsPanel compact onclose={() => store.closeExtensionsPanel()} />
        </section>
      {:else if store.commentsPanelOpen}
        <section class="inline-drawer" aria-label="Page notes">
          <BrowserAnnotationsPopover {store} docked onclose={() => store.closeCommentsPanel()} />
        </section>
      {/if}
      <div class="browser-stage" class:stacked>
        <BrowserViewport {store} compact />
        {#if extensionPopupOpen}
          <BrowserExtensionPopupPane browser={store} compact />
        {/if}
      </div>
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
    padding-inline: 1px;
    padding-block-end: 1px;
    overflow: hidden;
  }
  .browser-side-pane.vertical,
  .browser-side-pane.embedded {
    inline-size: 100%;
    padding: 0;
  }
  .browser-side-pane.dragging {
    cursor: col-resize;
    user-select: none;
  }

  .resize-handle {
    position: absolute;
    inset-block: 0;
    inset-inline-start: 0;
    inline-size: 6px;
    z-index: var(--z-workspace);
    cursor: col-resize;
    background: transparent;
    touch-action: none;
    transition: background-color 120ms var(--ease);
  }
  .resize-handle.swapped {
    inset-inline-start: auto;
    inset-inline-end: 0;
  }
  .resize-handle:hover,
  .resize-handle:focus-visible,
  .browser-side-pane.dragging .resize-handle {
    background: var(--bezel);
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
    min-inline-size: 0;
    block-size: var(--h-workspace-header);
    padding-block: 3px; padding-inline: 10px 6px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }
  .pane-title {
    min-inline-size: 0;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .pane-title :global(svg) {
    flex: none;
  }
  .pane-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .pane-header.draggable {
    cursor: grab;
    user-select: none;
  }
  .pane-header.draggable:active {
    cursor: grabbing;
  }
  .pane-header.detached {
    -webkit-app-region: drag;
  }
  .pane-header.detached.mac-inset {
    padding-inline-start: 78px;
  }
  .pane-header.detached :global(button) {
    -webkit-app-region: no-drag;
  }
  .pane-actions :global(.dock-back-btn) {
    gap: 5px;
    padding-inline: 8px;
    font-size: var(--fs-12);
    font-weight: 500;
    color: var(--ink);
  }


  .browser-stage {
    display: flex;
    flex: 1;
    min-inline-size: 0;
    min-block-size: 0;
  }
  .browser-stage.stacked { flex-direction: column; }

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
