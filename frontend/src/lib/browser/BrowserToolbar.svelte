<script lang="ts">
  import {
    ArrowLeft,
    ArrowRight,
    Bot,
    GitBranch,
    Globe,
    Hand,
    Lock,
    Maximize2,
    MessageSquare,
    MessageSquarePlus,
    PanelRight,
    RotateCw,
    Search,
    Shield,
    ShieldOff,
    SlidersHorizontal,
    X,
  } from '@lucide/svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let {
    store = browserStore,
    surface = 'workspace',
    compact = false,
    showSurfaceSwitch = true,
    onswitchsurface,
  }: {
    store?: BrowserStore
    surface?: 'workspace' | 'side-pane'
    compact?: boolean
    showSurfaceSwitch?: boolean
    onswitchsurface?: () => void
  } = $props()

  let addressEl: HTMLInputElement | undefined
  let editingAddress = $state(false)
  let addressDraft = $state('')

  const activeTab = $derived(store.activeTab)
  const activeUrl = $derived(activeTab?.url ?? store.activeTrailNode?.url ?? '')
  const isSecure = $derived(activeUrl.startsWith('https://'))
  const displayUrl = $derived.by(() => {
    const raw = activeUrl.trim()
    if (!raw || raw === 'about:blank') return ''
    return raw.replace(/^https?:\/\//i, '').replace(/\/$/, '')
  })

  const hasFile = $derived(Boolean(store.activeFile))
  const trailOpen = $derived(surface === 'side-pane' ? store.sidePaneTrailOpen : store.workspaceTrailOpen)
  const trailCount = $derived(hasFile ? store.flatTrailItems.length : store.tabs.length)
  const noteCount = $derived(store.activeNodeAnnotations.length)
  const totalNoteCount = $derived(store.allAnnotations.length)
  const unanchoredCount = $derived(store.unanchoredCount)
  const pinActive = $derived(store.pinModeActive)

  const adBlockEnabled = $derived(store.settings.adBlockEnabled && store.adBlockStatus.enabled)
  const adBlockPaused = $derived(store.effectiveAdBlockPaused)
  const blockedCount = $derived(store.effectiveBlockedCount)
  const adBlockActive = $derived(adBlockEnabled && !adBlockPaused)

  const zoomPercent = $derived(Math.round((activeTab?.zoomFactor ?? store.settings.defaultZoom ?? 1) * 100))
  const aiDriving = $derived(store.aiDrivingActiveTab)
  const canHandBack = $derived(store.canHandBackActiveTab)

  export function focusAddressBar() {
    addressDraft = activeUrl
    editingAddress = true
    addressEl?.focus({ preventScroll: true })
    addressEl?.select()
  }

  function submitAddress(event: SubmitEvent) {
    event.preventDefault()
    const target = addressDraft.trim()
    editingAddress = false
    addressEl?.blur()
    if (target) void store.navigate(target)
  }

  function handlePinToggle() {
    if (pinActive) void store.cancelPinMode()
    else void store.startPinMode()
  }

  function switchSurface() {
    if (onswitchsurface) {
      onswitchsurface()
      return
    }
    if (surface === 'workspace') store.openSidePane()
    else store.popToWorkspaceTab()
  }
</script>

<div class="browser-toolbar-wrap" class:compact>
  <div class="browser-toolbar" role="toolbar" aria-label="Browser navigation">
    <div class="nav-group">
      <button
        type="button"
        class="ghost sm icon nav-btn"
        disabled={!activeTab?.canGoBack}
        aria-label="Back"
        title="Back (Cmd/Ctrl+[)"
        onclick={() => void store.goBack()}
      >
        <ArrowLeft size={14} strokeWidth={1.75} />
      </button>

      <button
        type="button"
        class="ghost sm icon nav-btn"
        disabled={!activeTab?.canGoForward}
        aria-label="Forward"
        title="Forward (Cmd/Ctrl+])"
        onclick={() => void store.goForward()}
      >
        <ArrowRight size={14} strokeWidth={1.75} />
      </button>

      {#if activeTab?.loading}
        <button
          type="button"
          class="ghost sm icon nav-btn"
          aria-label="Stop loading"
          title="Stop loading (Escape)"
          onclick={() => void store.stopLoading()}
        >
          <X size={14} strokeWidth={1.75} />
        </button>
      {:else}
        <button
          type="button"
          class="ghost sm icon nav-btn"
          disabled={!activeTab}
          aria-label="Reload"
          title="Reload (Cmd/Ctrl+R)"
          onclick={event => void store.reload(event.shiftKey)}
        >
          <RotateCw size={14} strokeWidth={1.75} />
        </button>
      {/if}
    </div>

    <button
      type="button"
      class={compact ? 'ghost sm trail-trigger compact-trigger' : 'ghost sm trail-trigger'}
      aria-pressed={trailOpen}
      aria-expanded={trailOpen}
      aria-label={hasFile ? `Trail (${trailCount})` : `Tabs (${trailCount})`}
      title={hasFile ? `Toggle trails panel (${trailCount})` : `Toggle tabs panel (${trailCount})`}
      onclick={() => store.toggleTrailPanel(surface)}
    >
      <GitBranch size={13} strokeWidth={1.8} />
      {#if !compact}
        <span class="trigger-text">{hasFile ? 'Trail' : 'Tabs'}</span>
      {/if}
      <span class="trigger-count">{trailCount}</span>
    </button>

    <form class="address-form" onsubmit={submitAddress}>
      <span class="origin-icon" class:secure={isSecure} aria-hidden="true" title={isSecure ? 'HTTPS connection' : 'Page address'}>
        {#if isSecure}
          <Lock size={12} strokeWidth={1.85} />
        {:else}
          <Globe size={12} strokeWidth={1.85} />
        {/if}
      </span>
      <input
        bind:this={addressEl}
        type="text"
        dir="auto"
        class="address-input"
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
        placeholder="Search or enter URL"
        aria-label="Address or search"
        value={editingAddress ? addressDraft : displayUrl}
        onfocus={event => {
          addressDraft = activeUrl
          editingAddress = true
          event.currentTarget.select()
        }}
        oninput={event => { addressDraft = event.currentTarget.value }}
        onblur={() => { editingAddress = false }}
        onkeydown={event => {
          if (event.key === 'Escape' && !event.defaultPrevented && !event.isComposing && event.keyCode !== 229) {
            event.preventDefault()
            addressDraft = activeUrl
            editingAddress = false
            addressEl?.blur()
          }
        }}
      />
    </form>

    {#if !compact && (aiDriving || canHandBack)}
      <div class="ai-inline" role="status" aria-live="polite">
        {#if aiDriving}
          <span class="ai-pill" title={activeTab?.agentLabel ? `${activeTab.agentLabel} is driving this tab` : 'AI is driving this tab'}>
            <Bot size={13} strokeWidth={1.75} />
            <span>AI driving</span>
          </span>
          <button
            type="button"
            class="primary sm"
            title="Pause AI input and control this tab yourself"
            onclick={() => void store.takeControl()}
          >
            <Hand size={13} strokeWidth={1.75} />Take Control
          </button>
        {:else if canHandBack}
          <button
            type="button"
            class="sm"
            title="Return control of this tab to the AI agent"
            onclick={() => void store.handBack()}
          >
            <Bot size={13} strokeWidth={1.75} />Hand Back
          </button>
        {/if}
      </div>
    {/if}

    <div class="tools-group">
      <div class="pin-split" class:active={pinActive}>
        <button
          type="button"
          class={compact ? 'ghost sm icon pin-btn' : 'ghost sm pin-btn'}
          disabled={!activeTab}
          aria-pressed={pinActive}
          aria-label={pinActive ? 'Cancel pin mode' : 'Pin note to page element'}
          title={pinActive ? 'Click any element to pin a note (Esc to cancel)' : 'Pin a note to any page element (Cmd/Ctrl+Shift+M)'}
          onclick={handlePinToggle}
        >
          <MessageSquarePlus size={14} strokeWidth={1.75} />
          {#if !compact}
            <span class="trigger-text">Pin</span>
          {/if}
        </button>

        <button
          type="button"
          class={compact ? 'ghost sm notes-trigger compact-trigger' : 'ghost sm notes-trigger'}
          aria-pressed={store.commentsPanelOpen}
          aria-expanded={store.commentsPanelOpen}
          aria-label={unanchoredCount > 0 ? `Notes (${noteCount}, ${unanchoredCount} unanchored)` : `Notes (${noteCount})`}
          title={unanchoredCount > 0
            ? `Toggle notes panel (${noteCount} on this page · ${unanchoredCount} unanchored)`
            : `Toggle notes panel (${noteCount} on this page, ${totalNoteCount} in trail)`}
          onclick={() => store.toggleCommentsPanel()}
        >
          <MessageSquare size={13} strokeWidth={1.75} />
          {#if noteCount > 0 || totalNoteCount > 0}
            <span class="trigger-count">{noteCount}</span>
          {/if}
          {#if !compact && unanchoredCount > 0}
            <span class="unanchored-tag">· {unanchoredCount} unanchored</span>
          {/if}
        </button>
      </div>

      <button
        type="button"
        class={blockedCount > 0 && adBlockActive ? 'ghost sm shield-trigger has-count' : 'ghost sm icon shield-trigger'}
        aria-pressed={store.activeToolbarBar === 'adblock'}
        aria-expanded={store.activeToolbarBar === 'adblock'}
        aria-label={adBlockActive ? `Ad blocker active (${blockedCount} blocked)` : 'Ad blocker paused or off'}
        title={adBlockActive ? `Ad Blocker: ${blockedCount} blocked on this page` : 'Ad Blocker'}
        onclick={() => store.toggleToolbarBar('adblock')}
      >
        {#if adBlockActive}
          <Shield size={14} strokeWidth={1.75} />
          {#if blockedCount > 0}
            <span class="trigger-count">{blockedCount}</span>
          {/if}
        {:else}
          <ShieldOff size={14} strokeWidth={1.75} />
        {/if}
      </button>

      <button
        type="button"
        class={zoomPercent !== 100 && !compact ? 'ghost sm zoom-trigger' : 'ghost sm icon tool-btn'}
        aria-pressed={store.activeToolbarBar === 'view'}
        aria-expanded={store.activeToolbarBar === 'view'}
        aria-label="Zoom, appearance, and viewport"
        title={`View options (${zoomPercent}%)`}
        onclick={() => store.toggleToolbarBar('view')}
      >
        <SlidersHorizontal size={14} strokeWidth={1.75} />
        {#if zoomPercent !== 100 && !compact}
          <span class="zoom-readout">{zoomPercent}%</span>
        {/if}
      </button>

      <button
        type="button"
        class="ghost sm icon tool-btn"
        disabled={!activeTab}
        aria-pressed={store.findOpen}
        aria-label="Find in page"
        title="Find in page (Cmd/Ctrl+F)"
        onclick={() => {
          if (store.findOpen) void store.closeFind()
          else store.openFind()
        }}
      >
        <Search size={14} strokeWidth={1.75} />
      </button>

      {#if showSurfaceSwitch}
        <button
          type="button"
          class="ghost sm icon tool-btn"
          aria-label={surface === 'workspace' ? 'Dock to side pane' : 'Open in full tab'}
          title={surface === 'workspace' ? 'Dock to side pane' : 'Open in full tab'}
          onclick={switchSurface}
        >
          {#if surface === 'workspace'}
            <PanelRight size={14} strokeWidth={1.75} />
          {:else}
            <Maximize2 size={14} strokeWidth={1.75} />
          {/if}
        </button>
      {/if}
    </div>
  </div>

  {#if compact && (aiDriving || canHandBack)}
    <div class="ai-banner" role="status" aria-live="polite">
      {#if aiDriving}
        <span class="ai-pill">
          <Bot size={13} strokeWidth={1.75} />
          <span>AI driving</span>
        </span>
        <button
          type="button"
          class="primary sm"
          title="Pause AI input and control this tab yourself"
          onclick={() => void store.takeControl()}
        >
          <Hand size={13} strokeWidth={1.75} />Take Control
        </button>
      {:else if canHandBack}
        <span class="ai-note">You took control of this AI tab.</span>
        <button
          type="button"
          class="sm"
          title="Return control of this tab to the AI agent"
          onclick={() => void store.handBack()}
        >
          <Bot size={13} strokeWidth={1.75} />Hand Back
        </button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .browser-toolbar-wrap {
    flex: none;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    border-block-end: 1px solid var(--line);
    min-inline-size: 0;
  }

  .browser-toolbar {
    display: flex;
    align-items: center;
    flex-wrap: nowrap;
    gap: 5px;
    min-block-size: 40px;
    padding: 4px 8px;
    min-inline-size: 0;
    overflow: hidden;
  }
  .compact .browser-toolbar {
    gap: 3px;
    min-block-size: 36px;
    padding: 3px 5px;
  }

  .nav-group,
  .tools-group,
  .ai-inline {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .ai-inline {
    gap: 5px;
  }
  .compact .nav-group,
  .compact .tools-group {
    gap: 1px;
  }

  .compact .nav-btn,
  .compact .tool-btn,
  .compact .pin-btn,
  .compact .shield-trigger:not(.has-count) {
    inline-size: 24px;
    min-block-size: 26px;
  }

  .trail-trigger {
    flex: none;
    min-block-size: 28px;
    padding: 2px 8px;
    gap: 5px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .trail-trigger:hover:not(:disabled) {
    background: var(--hover);
  }
  .trail-trigger[aria-pressed='true'] {
    background: var(--selection);
    color: var(--accent);
  }
  .trail-trigger[aria-pressed='true'] .trigger-count {
    color: var(--accent);
  }
  .trail-trigger.compact-trigger {
    min-block-size: 26px;
    padding: 2px 6px;
    gap: 3px;
  }

  .trigger-text {
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .trigger-count {
    font-size: var(--fs-11);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }

  .address-form {
    flex: 1 1 60px;
    min-inline-size: 56px;
    display: flex;
    align-items: center;
    gap: 5px;
    block-size: 28px;
    padding-inline: 8px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--surface);
    transition: border-color 120ms var(--ease), background-color 120ms var(--ease);
  }
  .compact .address-form {
    block-size: 26px;
    padding-inline: 6px;
    gap: 4px;
  }
  .address-form:focus-within {
    border-color: var(--focus-ring);
    background: var(--paper);
  }

  .origin-icon {
    flex: none;
    display: inline-flex;
    color: var(--muted);
  }
  .origin-icon.secure {
    color: var(--success);
  }

  .address-input {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    font-size: var(--fs-13);
    color: var(--ink);
  }
  .compact .address-input {
    font-size: var(--fs-12);
  }
  .address-input:focus-visible,
  .address-input:hover {
    border-color: transparent;
  }

  .pin-split {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 1px;
    border-radius: var(--r-control);
    background: transparent;
  }
  .pin-split.active {
    background: var(--selection);
  }

  .pin-btn {
    min-block-size: 28px;
    padding: 2px 7px;
    gap: 4px;
  }
  .compact .pin-btn {
    padding: 0;
  }

  .notes-trigger {
    flex: none;
    min-block-size: 28px;
    padding: 2px 6px;
    gap: 4px;
    font-size: var(--fs-12);
  }
  .notes-trigger.compact-trigger {
    min-block-size: 26px;
    padding: 2px 5px;
    gap: 3px;
  }
  .notes-trigger[aria-pressed='true'],
  .shield-trigger[aria-pressed='true'],
  .zoom-trigger[aria-pressed='true'],
  .tool-btn[aria-pressed='true'] {
    background: var(--selection);
    color: var(--accent);
  }
  .notes-trigger[aria-pressed='true'] .trigger-count,
  .shield-trigger[aria-pressed='true'] .trigger-count {
    color: var(--accent);
  }

  .unanchored-tag {
    font-size: var(--fs-11);
    font-weight: 600;
    color: var(--warning);
    white-space: nowrap;
  }

  .shield-trigger.has-count {
    min-block-size: 28px;
    padding: 2px 6px;
    gap: 3px;
  }
  .compact .shield-trigger.has-count {
    min-block-size: 26px;
    padding: 2px 5px;
  }

  .ai-pill {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-block-size: var(--h-compact);
    padding: 0 9px;
    border-radius: 999px;
    background: var(--accent-tint);
    color: var(--accent);
    font-size: var(--fs-12);
    font-weight: 600;
    white-space: nowrap;
  }

  .ai-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 5px 8px;
    background: color-mix(in srgb, var(--accent-tint) 55%, var(--chrome));
    border-block-start: 1px solid var(--line);
  }
  .ai-note {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-12);
    color: var(--muted);
  }

  .zoom-trigger {
    padding-inline: 7px;
  }
  .zoom-readout {
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
  }
</style>
