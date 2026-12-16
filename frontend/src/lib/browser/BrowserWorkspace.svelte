<script lang="ts">
  import { ArrowRight, Globe, Plus } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import {
    browserStore,
    MAX_COMMENTS_PANEL_WIDTH,
    MAX_TRAIL_PANEL_WIDTH,
    MIN_COMMENTS_PANEL_WIDTH,
    MIN_TRAIL_PANEL_WIDTH,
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

  let {
    store = browserStore,
    onswitchtosidepane,
    oncreatefile,
  }: {
    store?: BrowserStore
    onswitchtosidepane?: () => void
    oncreatefile?: (initialUrl?: string) => void | Promise<void>
  } = $props()

  let toolbar = $state<{ focusAddressBar?: () => void }>()
  let width = $state(0)
  const stacked = $derived(width > 0 && width <= 625)
  const sidebarOpen = $derived(store.workspaceTrailOpen && !(stacked && store.commentsPanelOpen))

  function toggleSidebar() {
    if (stacked && store.commentsPanelOpen) {
      store.closeCommentsPanel()
      if (store.workspaceTrailOpen) return
    }
    store.toggleTrailPanel('workspace')
  }

  let quickUrl = $state('')
  let creating = $state(false)

  let trailAsideEl = $state<HTMLElement | undefined>()
  let commentsAsideEl = $state<HTMLElement | undefined>()
  let draggingPanel = $state<'trail' | 'comments' | null>(null)
  let activeDrag: {
    panel: 'trail' | 'comments'
    pointerId: number
    handleEl: HTMLElement
    startX: number
    startWidth: number
  } | null = null

  function handleWindowPointerMove(event: PointerEvent) {
    if (!activeDrag || event.pointerId !== activeDrag.pointerId) return
    const delta = event.clientX - activeDrag.startX
    if (activeDrag.panel === 'trail') {
      store.setTrailPanelWidth(activeDrag.startWidth + delta)
    } else {
      store.setCommentsPanelWidth(activeDrag.startWidth - delta)
    }
  }

  function finishPanelResize(pointerId?: number) {
    if (!activeDrag) return
    if (pointerId !== undefined && activeDrag.pointerId !== pointerId) return
    const drag = activeDrag
    activeDrag = null
    draggingPanel = null
    if (typeof window !== 'undefined') {
      window.removeEventListener('pointermove', handleWindowPointerMove)
      window.removeEventListener('pointerup', handleWindowPointerUp)
      window.removeEventListener('pointercancel', handleWindowPointerUp)
    }
    if (drag.handleEl.hasPointerCapture?.(drag.pointerId)) {
      drag.handleEl.releasePointerCapture(drag.pointerId)
    }
    store.requestBoundsSync()
  }

  function handleWindowPointerUp(event: PointerEvent) {
    finishPanelResize(event.pointerId)
  }

  function startPanelResize(panel: 'trail' | 'comments', event: PointerEvent) {
    if (event.button !== 0) return
    finishPanelResize()
    const handleEl = event.currentTarget as HTMLElement
    const panelEl = panel === 'trail' ? trailAsideEl : commentsAsideEl
    const measuredWidth = panelEl ? Math.round(panelEl.getBoundingClientRect().width) : 0
    const startWidth = measuredWidth > 0
      ? measuredWidth
      : (panel === 'trail' ? store.trailPanelWidth : store.commentsPanelWidth)

    activeDrag = {
      panel,
      pointerId: event.pointerId,
      handleEl,
      startX: event.clientX,
      startWidth,
    }
    draggingPanel = panel
    handleEl.setPointerCapture?.(event.pointerId)
    if (typeof window !== 'undefined') {
      window.addEventListener('pointermove', handleWindowPointerMove)
      window.addEventListener('pointerup', handleWindowPointerUp)
      window.addEventListener('pointercancel', handleWindowPointerUp)
    }
    event.preventDefault()
  }

  function resetPanelWidth(panel: 'trail' | 'comments') {
    if (panel === 'trail') store.resetTrailPanelWidth()
    else store.resetCommentsPanelWidth()
    store.requestBoundsSync()
  }

  function resizePanelByKey(panel: 'trail' | 'comments', event: KeyboardEvent) {
    const step = 16
    if (event.key === 'ArrowLeft') {
      event.preventDefault()
      if (panel === 'trail') store.setTrailPanelWidth(store.trailPanelWidth - step)
      else store.setCommentsPanelWidth(store.commentsPanelWidth + step)
      store.requestBoundsSync()
    } else if (event.key === 'ArrowRight') {
      event.preventDefault()
      if (panel === 'trail') store.setTrailPanelWidth(store.trailPanelWidth + step)
      else store.setCommentsPanelWidth(store.commentsPanelWidth - step)
      store.requestBoundsSync()
    }
  }

  onMount(() => {
    store.setSurfaceMode('workspace')
    return () => {
      finishPanelResize()
      if (store.surfaceMode === 'workspace') {
        store.setSurfaceMode(store.sidePaneOpen ? 'side-pane' : 'hidden')
      }
    }
  })

  async function createBrowserWorkspace(initialUrl?: string) {
    if (creating) return
    creating = true
    try {
      const cleanUrl = initialUrl?.trim() || undefined
      if (oncreatefile) {
        await oncreatefile(cleanUrl)
      } else {
        await store.createBrowserFile({
          title: 'Untitled browser',
          ...(cleanUrl ? { initialUrl: cleanUrl } : {}),
        })
      }
      quickUrl = ''
    } finally {
      creating = false
    }
  }

  function handleQuickOpen(event: SubmitEvent) {
    event.preventDefault()
    void createBrowserWorkspace(quickUrl)
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || store.overlaySuppressed) return
    store.handleKeydown(event, {
      focusAddressBar: () => toolbar?.focusAddressBar?.(),
    })
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section
  class="browser-workspace"
  bind:clientWidth={width}
  aria-label="Browser workspace"
  data-browser-surface="workspace"
  onkeydown={handleKeydown}
>
  {#if !store.installed}
    <BrowserSetup {store} />
  {:else if !store.activeFile && !(store.agentProjectId && store.activeTab)}
    <div class="browser-empty" data-browser-empty>
      <span class="empty-icon" aria-hidden="true">
        <Globe size={24} strokeWidth={1.5} />
      </span>
      <p class="empty-note">No browser workspace in this folder yet.</p>
      <button
        type="button"
        class="primary lg empty-cta"
        disabled={creating || store.fileLoading}
        onclick={() => void createBrowserWorkspace()}
      >
        <Plus size={16} strokeWidth={1.9} aria-hidden="true" />
        <span>New browser</span>
      </button>

      <form class="quick-url-form" onsubmit={handleQuickOpen}>
        <input
          type="text"
          dir="auto"
          class="quick-url-input"
          placeholder="Or enter a URL to start researching…"
          aria-label="Start a new browser file at URL"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          bind:value={quickUrl}
        />
        <button
          type="submit"
          class="sm icon quick-url-submit"
          disabled={creating || !quickUrl.trim()}
          aria-label="Open URL in new browser file"
          title="Open URL in new browser file"
        >
          <ArrowRight size={14} strokeWidth={1.85} />
        </button>
      </form>

      {#if store.error}
        <p class="error empty-error" role="alert" dir="auto">{store.error}</p>
      {/if}
    </div>
  {:else}
    <BrowserToolbar
      bind:this={toolbar}
      {store}
      {sidebarOpen}
      ontoggle={toggleSidebar}
    />
    {#if store.activeToolbarBar === 'adblock'}
      <BrowserAdBlockBar {store} />
    {:else if store.activeToolbarBar === 'view'}
      <BrowserViewBar {store} />
    {/if}
    {#if store.findOpen}
      <BrowserFindBar {store} />
    {/if}
    <div class="browser-stage" class:stacked class:resizing={draggingPanel !== null}>
      {#if sidebarOpen}
        <aside
          bind:this={trailAsideEl}
          class="docked-panel docked-left"
          class:dragging={draggingPanel === 'trail'}
          style:--trail-panel-width={`${store.trailPanelWidth}px`}
          aria-label="Pages and browser tools"
        >
          {#key store.activeFile?.id}
            <BrowserSidebar {store} onswitchsurface={onswitchtosidepane} />
          {/key}
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
          <div
            class="panel-resize-handle handle-end"
            role="separator"
            aria-orientation="vertical"
            aria-label="Resize browser sidebar"
            aria-valuemin={MIN_TRAIL_PANEL_WIDTH}
            aria-valuemax={MAX_TRAIL_PANEL_WIDTH}
            aria-valuenow={store.trailPanelWidth}
            tabindex="0"
            data-resize-handle="trail"
            onpointerdown={event => startPanelResize('trail', event)}
            ondblclick={() => resetPanelWidth('trail')}
            onkeydown={event => resizePanelByKey('trail', event)}
          ></div>
        </aside>
      {/if}
      <BrowserViewport {store} />
      {#if store.commentsPanelOpen}
        <aside
          bind:this={commentsAsideEl}
          class="docked-panel docked-right"
          class:dragging={draggingPanel === 'comments'}
          style:--comments-panel-width={`${store.commentsPanelWidth}px`}
          aria-label="Page notes"
        >
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
          <div
            class="panel-resize-handle handle-start"
            role="separator"
            aria-orientation="vertical"
            aria-label="Resize notes panel"
            aria-valuemin={MIN_COMMENTS_PANEL_WIDTH}
            aria-valuemax={MAX_COMMENTS_PANEL_WIDTH}
            aria-valuenow={store.commentsPanelWidth}
            tabindex="0"
            data-resize-handle="comments"
            onpointerdown={event => startPanelResize('comments', event)}
            ondblclick={() => resetPanelWidth('comments')}
            onkeydown={event => resizePanelByKey('comments', event)}
          ></div>
          <BrowserAnnotationsPopover {store} docked onclose={() => store.closeCommentsPanel()} />
        </aside>
      {/if}
    </div>
  {/if}
</section>

<style>
  .browser-workspace {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    overflow: hidden;
  }

  .browser-stage {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: row;
    overflow: hidden;
  }
  .browser-stage.resizing {
    cursor: col-resize;
    user-select: none;
  }

  .docked-panel {
    position: relative;
    flex: none;
    max-inline-size: 55%;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    overflow: hidden;
  }

  .docked-left {
    inline-size: var(--trail-panel-width, 280px);
    background: var(--chrome);
    border-inline-end: 1px solid var(--line);
  }

  .docked-right {
    inline-size: var(--comments-panel-width, 320px);
    border-inline-start: 1px solid var(--line);
  }

  .browser-stage:has(.docked-left):has(.docked-right) .docked-panel {
    max-inline-size: 37%;
  }

  /* Keep a usable native viewport even when the workspace sits between two panes. */
  .browser-stage.stacked {
    flex-direction: column;
  }
  .stacked .docked-panel {
    order: -1;
    inline-size: 100%;
    max-inline-size: none;
    block-size: 46%;
    border-inline: 0;
    border-block-end: 1px solid var(--line);
  }
  .stacked .panel-resize-handle { display: none; }

  .panel-resize-handle {
    position: absolute;
    inset-block: 0;
    inline-size: 6px;
    z-index: 4;
    cursor: col-resize;
    background: transparent;
    touch-action: none;
    transition: background-color 120ms var(--ease);
  }
  .panel-resize-handle.handle-end {
    inset-inline-end: 0;
  }
  .panel-resize-handle.handle-start {
    inset-inline-start: 0;
  }
  .panel-resize-handle::after {
    content: '';
    position: absolute;
    inset-block: 0;
    inline-size: 2px;
    background: transparent;
    transition: background-color 120ms var(--ease);
  }
  .panel-resize-handle.handle-end::after {
    inset-inline-end: 0;
  }
  .panel-resize-handle.handle-start::after {
    inset-inline-start: 0;
  }
  .panel-resize-handle:hover,
  .panel-resize-handle:focus-visible,
  .docked-panel.dragging .panel-resize-handle {
    background: var(--accent-tint);
    outline: none;
  }
  .panel-resize-handle:hover::after,
  .panel-resize-handle:focus-visible::after,
  .docked-panel.dragging .panel-resize-handle::after {
    background: var(--accent);
  }

  .browser-empty {
    flex: 1 1 auto;
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 14px;
    padding: 24px;
    text-align: center;
    background: var(--frame);
  }

  .empty-icon {
    display: grid;
    place-items: center;
    inline-size: 48px;
    block-size: 48px;
    border-radius: var(--r-card);
    background: var(--chrome);
    color: var(--muted);
    box-shadow: var(--raise-1);
  }

  .empty-note {
    margin: 0;
    color: var(--ink);
    font-size: var(--fs-15);
    font-weight: 500;
  }

  .empty-cta {
    gap: 6px;
    font-size: var(--fs-13);
    font-weight: 600;
  }

  .quick-url-form {
    display: flex;
    align-items: center;
    gap: 6px;
    inline-size: min(340px, 100%);
    margin-block-start: 4px;
    padding: 3px 4px 3px 10px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--paper);
    box-shadow: var(--raise-1);
  }
  .quick-url-form:focus-within {
    border-color: var(--focus-ring);
  }

  .quick-url-input {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 28px;
    padding: 0;
    border: 0;
    background: transparent;
    font-size: var(--fs-13);
    color: var(--ink);
  }
  .quick-url-input:focus-visible,
  .quick-url-input:hover {
    border-color: transparent;
    outline: none;
    box-shadow: none;
  }

  .quick-url-submit {
    flex: none;
  }

  .empty-error {
    margin: 0;
    max-inline-size: 28rem;
    font-size: var(--fs-13);
    overflow-wrap: anywhere;
  }

  @media print {
    .browser-workspace {
      display: none;
    }
  }
</style>
