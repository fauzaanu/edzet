<script lang="ts">
  import { Button, IconButton, Input, PanelFrame, type Choice } from '../ui'
  import { ArrowRight, Globe, Plus, X } from '@lucide/svelte'
  import { onMount, untrack } from 'svelte'
  import { innerWidth } from 'svelte/reactivity/window'
  import {
    browserStore,
    MAX_COMMENTS_PANEL_WIDTH,
    MIN_COMMENTS_PANEL_WIDTH,
    type BrowserStore,
  } from '../stores/browser.svelte'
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
    onswitchtosidepane,
    layoutOptions,
    onlayoutaction,
    onclose,
  }: {
    store?: BrowserStore
    onswitchtosidepane?: () => void
    layoutOptions?: readonly Choice<string>[]
    onlayoutaction?: (action: string) => void
    onclose?: () => void
  } = $props()

  let toolbar = $state<{ focusAddressBar?: () => void }>()
  let width = $state(0)
  const rightDockedOpen = $derived(store.commentsPanelOpen || store.extensionsPanelOpen)
  const extensionPopupOpen = $derived(browserExtensions.popupState.open)
  // Measure the whole workspace. Opening a dock must never change its own breakpoint.
  $effect(() => {
    store.narrowWorkspace = (width > 0 && width < 800) || (innerWidth.current ?? Infinity) <= 1100
  })
  const stacked = $derived(width > 0 && width <= 625)
  $effect(() => {
    void extensionPopupOpen
    untrack(() => store.requestBoundsSync())
  })
  let quickUrl = $state('')
  let creating = $state(false)

  let commentsAsideEl = $state<HTMLElement | undefined>()
  let draggingPanel = $state(false)
  let activeDrag: {
    pointerId: number
    handleEl: HTMLElement
    startX: number
    startWidth: number
  } | null = null

  function handleWindowPointerMove(event: PointerEvent) {
    if (!activeDrag || event.pointerId !== activeDrag.pointerId) return
    const delta = event.clientX - activeDrag.startX
    store.setCommentsPanelWidth(activeDrag.startWidth - delta)
  }

  function finishPanelResize(pointerId?: number) {
    if (!activeDrag) return
    if (pointerId !== undefined && activeDrag.pointerId !== pointerId) return
    const drag = activeDrag
    activeDrag = null
    draggingPanel = false
    if (typeof window !== 'undefined') {
      window.removeEventListener('pointermove', handleWindowPointerMove)
      window.removeEventListener('pointerup', handleWindowPointerUp)
      window.removeEventListener('pointercancel', handleWindowPointerUp)
      window.removeEventListener('blur', handleWindowBlur)
    }
    if (drag.handleEl.hasPointerCapture?.(drag.pointerId)) {
      drag.handleEl.releasePointerCapture(drag.pointerId)
    }
    store.requestBoundsSync()
  }

  function handleWindowPointerUp(event: PointerEvent) {
    finishPanelResize(event.pointerId)
  }

  function handleWindowBlur() {
    finishPanelResize()
  }

  function startPanelResize(event: PointerEvent) {
    if (event.button !== 0) return
    finishPanelResize()
    const handleEl = event.currentTarget as HTMLElement
    const startWidth = commentsAsideEl?.offsetWidth || store.commentsPanelWidth
    activeDrag = {
      pointerId: event.pointerId,
      handleEl,
      startX: event.clientX,
      startWidth,
    }
    draggingPanel = true
    handleEl.setPointerCapture?.(event.pointerId)
    if (typeof window !== 'undefined') {
      window.addEventListener('pointermove', handleWindowPointerMove)
      window.addEventListener('pointerup', handleWindowPointerUp)
      window.addEventListener('pointercancel', handleWindowPointerUp)
      window.addEventListener('blur', handleWindowBlur)
    }
    event.preventDefault()
  }

  function resizePanelByKey(event: KeyboardEvent) {
    if (!['ArrowLeft', 'ArrowRight'].includes(event.key)) return
    event.preventDefault()
    store.setCommentsPanelWidth(store.commentsPanelWidth + (event.key === 'ArrowLeft' ? 16 : -16))
    store.requestBoundsSync()
  }

  onMount(() => {
    store.setSurfaceMode('workspace')
    return () => {
      finishPanelResize()
      store.narrowWorkspace = false
      if (store.surfaceMode === 'workspace') {
        store.setSurfaceMode(store.sidePaneOpen ? 'side-pane' : 'hidden', { syncSidePaneOpen: false })
      }
    }
  })

  async function createBrowserWorkspace(initialUrl?: string) {
    if (creating || store.fileLoading) return
    creating = true
    try {
      const cleanUrl = initialUrl?.trim() || undefined
      if (!await store.ensureFile()) return
      if (cleanUrl) await store.navigate(cleanUrl)
      else if (!store.activeTab) await store.openTab()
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
  class="browser-workspace" class:stacked class:resizing={draggingPanel}
  bind:clientWidth={width}
  aria-label="Browser workspace"
  data-browser-surface="workspace"
  onkeydown={handleKeydown}
>
  {#if !store.activeFile}
    <div class="browser-empty-wrap">
      {#if onclose}
        <header class="browser-empty-header">
          <PanelFrame />
          <span class="empty-header-title">Browser</span>
          <IconButton
            size="sm"
            label="Close"
            title="Close"
            data-main-close="browser"
            onclick={onclose}
          >
            <X size={14} strokeWidth={1.75} />
          </IconButton>
        </header>
      {/if}
      <div class="browser-empty" data-browser-empty>
      <span class="empty-icon" aria-hidden="true">
        <Globe size={24} strokeWidth={1.5} />
      </span>
      <p class="empty-note">No browser workspace in this folder yet.</p>
      <Button
        variant="primary" size="lg" class="empty-cta"
        disabled={creating || store.fileLoading}
        onclick={() => void createBrowserWorkspace()}
      >
        <Plus size={16} strokeWidth={1.9} aria-hidden="true" />
        <span>New browser</span>
      </Button>

      <form class="quick-url-form" onsubmit={handleQuickOpen}>
        <Input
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
        <IconButton
          type="submit"
          variant="secondary" size="sm" class="quick-url-submit"
          disabled={creating || store.fileLoading || !quickUrl.trim()}
          label="Open URL in new browser file"
          title="Open URL in new browser file"
        >
          <ArrowRight size={14} strokeWidth={1.85} />
        </IconButton>
      </form>

      {#if store.error}
        <p class="error empty-error" role="alert" dir="auto">{store.error}</p>
      {/if}
      </div>
    </div>
  {:else}
    <div class="browser-main">
      <BrowserToolbar
        bind:this={toolbar}
        {store}
        sidebarOpen={store.workspaceTrailOpen}
        ontoggle={() => store.toggleTrailPanel('workspace')}
        {layoutOptions}
        {onlayoutaction}
        {onclose}
      />
      {#if store.activeToolbarBar === 'adblock'}
        <BrowserAdBlockBar {store} />
      {:else if store.activeToolbarBar === 'view'}
        <BrowserViewBar {store} />
      {/if}
      {#if store.findOpen}
        <BrowserFindBar {store} />
      {/if}
      <div class="browser-stage">
        <BrowserViewport {store} />
        {#if extensionPopupOpen}
          <BrowserExtensionPopupPane browser={store} />
        {/if}
      </div>
    </div>
    {#if rightDockedOpen}
      <aside
        bind:this={commentsAsideEl}
        class="docked-panel docked-right"
        class:dragging={draggingPanel}
        style:--comments-panel-width={`${store.commentsPanelWidth}px`}
        aria-label={store.extensionsPanelOpen ? 'Browser extensions' : 'Page notes'}
      >
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
        <div
          class="panel-resize-handle handle-start"
          role="separator"
          aria-orientation="vertical"
          aria-label={store.extensionsPanelOpen ? 'Resize extensions panel' : 'Resize notes panel'}
          aria-valuemin={MIN_COMMENTS_PANEL_WIDTH}
          aria-valuemax={MAX_COMMENTS_PANEL_WIDTH}
          aria-valuenow={store.commentsPanelWidth}
          tabindex="0"
          data-resize-handle={store.extensionsPanelOpen ? 'extensions' : 'comments'}
          onpointerdown={event => startPanelResize(event)}
          onlostpointercapture={event => finishPanelResize(event.pointerId)}
          ondblclick={() => store.resetCommentsPanelWidth()}
          onkeydown={event => resizePanelByKey(event)}
        ></div>
        {#if store.extensionsPanelOpen}
          <BrowserExtensionsPanel onclose={() => store.closeExtensionsPanel()} />
        {:else}
          <BrowserAnnotationsPopover {store} docked onclose={() => store.closeCommentsPanel()} />
        {/if}
      </aside>
    {/if}
  {/if}
</section>

<style>
  .browser-workspace, .browser-main {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    overflow: hidden;
  }

  .browser-workspace { flex-direction: row; }
  .browser-main { flex: 1; padding-block-end: 1px; }
  .browser-stage {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: row;
    overflow: hidden;
  }
  .browser-workspace.resizing {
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

  .docked-right {
    inline-size: var(--comments-panel-width, 320px);
    border-inline-start: 1px solid var(--line);
  }

  /* Keep a usable native viewport even when the workspace sits between two panes. */
  .browser-workspace.stacked {
    flex-direction: column;
  }
  .stacked .docked-panel {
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
    z-index: var(--z-chat);
    cursor: col-resize;
    background: transparent;
    touch-action: none;
    transition: background-color 120ms var(--ease);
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

  .browser-empty-wrap {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .browser-empty-header {
    position: relative;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    block-size: var(--h-workspace-header);
    padding-inline: 12px 8px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }

  .empty-header-title {
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }

  .browser-empty {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    overflow: auto;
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

  .browser-empty :global(.empty-cta) {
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
    padding-block: 3px; padding-inline: 10px 4px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--paper);
    box-shadow: var(--raise-1);
  }

  .quick-url-form :global(.quick-url-input) {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 28px;
    padding: 0;
    border: 0;
    background: transparent;
    font-size: var(--fs-13);
    color: var(--ink);
  }
  .quick-url-form :global(.quick-url-input:focus-visible),
  .quick-url-form :global(.quick-url-input:hover) {
    border-color: transparent;
    outline: none;
    box-shadow: none;
  }

  .quick-url-form :global(.quick-url-submit) {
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
