<script lang="ts">
  import {
    ArrowLeft,
    ArrowRight,
    Bot,
    ChevronDown,
    GitBranch,
    Globe,
    Hand,
    Lock,
    Maximize2,
    MessageSquare,
    MessageSquarePlus,
    Monitor,
    Moon,
    PanelRight,
    RotateCw,
    Search,
    Settings,
    Shield,
    ShieldOff,
    SlidersHorizontal,
    Smartphone,
    Sun,
    Tablet,
    X,
    ZoomIn,
    ZoomOut,
  } from '@lucide/svelte'
  import {
    MAX_BROWSER_ZOOM,
    MIN_BROWSER_ZOOM,
    type BrowserAppearance,
    type BrowserViewportPreset,
  } from '../api/browser'
  import Popover from '../components/Popover.svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import BrowserAdBlockPopover from './BrowserAdBlockPopover.svelte'
  import BrowserAnnotationsPopover from './BrowserAnnotationsPopover.svelte'
  import BrowserTrailPopover from './BrowserTrailPopover.svelte'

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
  let openPopoverCount = 0

  const activeTab = $derived(store.activeTab)
  const activeUrl = $derived(activeTab?.url ?? store.activeTrailNode?.url ?? '')
  const isSecure = $derived(activeUrl.startsWith('https://'))
  const displayUrl = $derived.by(() => {
    const raw = activeUrl.trim()
    if (!raw || raw === 'about:blank') return ''
    return raw.replace(/^https?:\/\//i, '').replace(/\/$/, '')
  })

  const hasFile = $derived(Boolean(store.activeFile))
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
  const activeAppearance = $derived<BrowserAppearance>(activeTab?.appearance ?? store.settings.defaultAppearance ?? 'system')
  const activeViewport = $derived<BrowserViewportPreset>(activeTab?.viewportPreset ?? store.settings.defaultViewportPreset ?? 'responsive')
  const aiDriving = $derived(store.aiDrivingActiveTab)
  const canHandBack = $derived(store.canHandBackActiveTab)

  const appearanceChoices: readonly { id: BrowserAppearance; label: string }[] = [
    { id: 'system', label: 'System' },
    { id: 'light', label: 'Light' },
    { id: 'dark', label: 'Dark' },
  ]

  const viewportChoices: readonly { id: BrowserViewportPreset; label: string }[] = [
    { id: 'desktop', label: 'Desktop' },
    { id: 'tablet', label: 'Tablet' },
    { id: 'mobile', label: 'Mobile' },
    { id: 'responsive', label: 'Responsive' },
  ]

  export function focusAddressBar() {
    addressDraft = activeUrl
    editingAddress = true
    addressEl?.focus({ preventScroll: true })
    addressEl?.select()
  }

  function holdOverlay(_node: HTMLElement) {
    const release = store.pushOverlay()
    return { destroy: release }
  }

  function onPopoverOpen() {
    openPopoverCount += 1
    store.setToolbarPopoverOpen(true)
  }

  function onPopoverClose() {
    openPopoverCount = Math.max(0, openPopoverCount - 1)
    if (openPopoverCount === 0) store.setToolbarPopoverOpen(false)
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

    <Popover
      label={hasFile ? `Trail (${trailCount})` : `Tabs (${trailCount})`}
      title={hasFile ? `Switch pages in trail (${trailCount})` : `Open tabs (${trailCount})`}
      triggerClass={compact ? 'ghost sm trail-trigger compact-trigger' : 'ghost sm trail-trigger'}
      width="25rem"
      onopen={onPopoverOpen}
      onclose={onPopoverClose}
    >
      {#snippet trigger()}
        <GitBranch size={13} strokeWidth={1.8} />
        {#if !compact}
          <span class="trigger-text">{hasFile ? 'Trail' : 'Tabs'}</span>
        {/if}
        <span class="trigger-count">{trailCount}</span>
        <ChevronDown size={12} strokeWidth={1.9} />
      {/snippet}
      {#snippet children(close)}
        <div use:holdOverlay>
          <BrowserTrailPopover {store} onclose={close} />
        </div>
      {/snippet}
    </Popover>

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

        <Popover
          label={unanchoredCount > 0 ? `Notes (${noteCount}, ${unanchoredCount} unanchored)` : `Notes (${noteCount})`}
          title={unanchoredCount > 0
            ? `${noteCount} notes on this page · ${unanchoredCount} unanchored`
            : `${noteCount} notes on this page (${totalNoteCount} in trail)`}
          triggerClass={compact ? 'ghost sm notes-trigger compact-trigger' : 'ghost sm notes-trigger'}
          width="24.5rem"
          onopen={onPopoverOpen}
          onclose={onPopoverClose}
        >
          {#snippet trigger()}
            <MessageSquare size={13} strokeWidth={1.75} />
            {#if noteCount > 0 || totalNoteCount > 0}
              <span class="trigger-count">{noteCount}</span>
            {/if}
            {#if !compact && unanchoredCount > 0}
              <span class="unanchored-tag">· {unanchoredCount} unanchored</span>
            {/if}
            <ChevronDown size={11} strokeWidth={1.9} />
          {/snippet}
          {#snippet children(close)}
            <div use:holdOverlay>
              <BrowserAnnotationsPopover {store} onclose={close} />
            </div>
          {/snippet}
        </Popover>
      </div>

      <Popover
        label={adBlockActive ? `Ad blocker active (${blockedCount} blocked)` : 'Ad blocker paused or off'}
        title={adBlockActive ? `Ad Blocker: ${blockedCount} blocked on this page` : 'Ad Blocker'}
        triggerClass={blockedCount > 0 && adBlockActive ? 'ghost sm shield-trigger has-count' : 'ghost sm icon shield-trigger'}
        width="17rem"
        onopen={() => {
          onPopoverOpen()
          void store.refreshAdBlockStatus()
        }}
        onclose={onPopoverClose}
      >
        {#snippet trigger()}
          {#if adBlockActive}
            <Shield size={14} strokeWidth={1.75} />
            {#if blockedCount > 0}
              <span class="trigger-count">{blockedCount}</span>
            {/if}
          {:else}
            <ShieldOff size={14} strokeWidth={1.75} />
          {/if}
        {/snippet}
        {#snippet children(close)}
          <div use:holdOverlay>
            <BrowserAdBlockPopover {store} onclose={close} />
          </div>
        {/snippet}
      </Popover>

      <Popover
        label="Zoom, appearance, and viewport"
        title={`View options (${zoomPercent}%)`}
        triggerClass={zoomPercent !== 100 && !compact ? 'ghost sm zoom-trigger' : 'ghost sm icon'}
        width="17rem"
        onopen={onPopoverOpen}
        onclose={onPopoverClose}
      >
        {#snippet trigger()}
          <SlidersHorizontal size={14} strokeWidth={1.75} />
          {#if zoomPercent !== 100 && !compact}
            <span class="zoom-readout">{zoomPercent}%</span>
          {/if}
        {/snippet}
        {#snippet children(close)}
          <div class="menu" use:holdOverlay>
            <div class="menu-section">
              <div class="menu-heading">Zoom</div>
              <div class="zoom-row">
                <button
                  type="button"
                  class="sm icon"
                  disabled={!activeTab || (activeTab.zoomFactor ?? 1) <= MIN_BROWSER_ZOOM}
                  aria-label="Zoom out"
                  title="Zoom out (Cmd/Ctrl+-)"
                  onclick={() => void store.zoomOut()}
                >
                  <ZoomOut size={14} strokeWidth={1.75} />
                </button>
                <button
                  type="button"
                  class="ghost sm zoom-reset"
                  disabled={!activeTab}
                  title="Reset zoom (Cmd/Ctrl+0)"
                  onclick={() => void store.resetZoom()}
                >{zoomPercent}%</button>
                <button
                  type="button"
                  class="sm icon"
                  disabled={!activeTab || (activeTab.zoomFactor ?? 1) >= MAX_BROWSER_ZOOM}
                  aria-label="Zoom in"
                  title="Zoom in (Cmd/Ctrl++)"
                  onclick={() => void store.zoomIn()}
                >
                  <ZoomIn size={14} strokeWidth={1.75} />
                </button>
              </div>
            </div>

            <div class="menu-section">
              <div class="menu-heading">Appearance</div>
              <div class="segment-row" role="group" aria-label="Page appearance">
                {#each appearanceChoices as choice (choice.id)}
                  <button
                    type="button"
                    class="ghost sm segment"
                    disabled={!activeTab}
                    aria-pressed={activeAppearance === choice.id}
                    onclick={() => void store.setAppearance(choice.id)}
                  >
                    {#if choice.id === 'light'}
                      <Sun size={13} strokeWidth={1.75} />
                    {:else if choice.id === 'dark'}
                      <Moon size={13} strokeWidth={1.75} />
                    {:else}
                      <Monitor size={13} strokeWidth={1.75} />
                    {/if}
                    <span>{choice.label}</span>
                  </button>
                {/each}
              </div>
            </div>

            <div class="menu-section">
              <div class="menu-heading">Viewport</div>
              <div class="viewport-grid" role="group" aria-label="Viewport preset">
                {#each viewportChoices as preset (preset.id)}
                  <button
                    type="button"
                    class="ghost sm menu-item"
                    disabled={!activeTab}
                    aria-pressed={activeViewport === preset.id}
                    onclick={() => void store.setViewport(preset.id)}
                  >
                    {#if preset.id === 'desktop'}
                      <Monitor size={13} strokeWidth={1.75} />
                    {:else if preset.id === 'tablet'}
                      <Tablet size={13} strokeWidth={1.75} />
                    {:else if preset.id === 'mobile'}
                      <Smartphone size={13} strokeWidth={1.75} />
                    {:else}
                      <Maximize2 size={13} strokeWidth={1.75} />
                    {/if}
                    <span class="menu-item-label">{preset.label}</span>
                  </button>
                {/each}
              </div>
            </div>

            <div class="menu-footer">
              <button
                type="button"
                class="ghost sm menu-item settings-item"
                onclick={() => {
                  close()
                  store.openSettings()
                }}
              >
                <Settings size={13} strokeWidth={1.75} />
                <span class="menu-item-label">Browser settings</span>
              </button>
            </div>
          </div>
        {/snippet}
      </Popover>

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

  .compact :global(.nav-btn),
  .compact :global(.tool-btn),
  .compact :global(.pin-btn),
  .compact :global(.shield-trigger:not(.has-count)) {
    inline-size: 24px;
    min-block-size: 26px;
  }

  :global(button.trail-trigger) {
    flex: none;
    min-block-size: 28px;
    padding: 2px 8px;
    gap: 4px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  :global(button.trail-trigger:hover:not(:disabled)) {
    background: var(--hover);
  }
  :global(button.trail-trigger.compact-trigger) {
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

  :global(button.notes-trigger) {
    flex: none;
    min-block-size: 28px;
    padding: 2px 6px;
    gap: 4px;
    font-size: var(--fs-12);
  }
  :global(button.notes-trigger.compact-trigger) {
    min-block-size: 26px;
    padding: 2px 4px;
    gap: 2px;
  }

  .unanchored-tag {
    font-size: var(--fs-11);
    font-weight: 600;
    color: var(--warning);
    white-space: nowrap;
  }

  :global(button.shield-trigger.has-count) {
    min-block-size: 28px;
    padding: 2px 6px;
    gap: 3px;
  }
  .compact :global(button.shield-trigger.has-count) {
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

  :global(button.zoom-trigger) {
    padding-inline: 7px;
  }
  .zoom-readout {
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
  }

  .menu {
    display: grid;
    gap: 10px;
    padding: 6px;
  }
  .menu-section {
    display: grid;
    gap: 6px;
  }
  .menu-heading {
    padding-inline: 4px;
    font-size: var(--fs-11);
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--quiet);
  }
  .menu-footer {
    padding-block-start: 6px;
    border-block-start: 1px solid var(--line);
  }
  .menu-item {
    flex: none;
    inline-size: 100%;
    justify-content: flex-start;
    padding-inline: 8px;
  }
  .settings-item {
    color: var(--muted);
  }
  .settings-item:hover:not(:disabled) {
    color: var(--ink);
  }
  .menu-item-label {
    flex: 1 1 auto;
    min-inline-size: 0;
    text-align: start;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .zoom-row {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .zoom-reset {
    flex: 1 1 auto;
    font-variant-numeric: tabular-nums;
  }

  .segment-row {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 4px;
    align-content: start;
    grid-auto-rows: max-content;
  }
  .segment {
    padding-inline: 6px;
    font-size: var(--fs-12);
  }

  .viewport-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 4px;
    align-content: start;
    grid-auto-rows: max-content;
  }
</style>
