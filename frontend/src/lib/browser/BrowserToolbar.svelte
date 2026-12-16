<script lang="ts">
  import {
    ArrowLeft,
    ArrowRight,
    Ellipsis,
    GitBranch,
    Globe,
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

  const toolsId = $props.id()
  let toolsButton: HTMLButtonElement | undefined
  const toolsOpen = $derived(store.activeToolbarBar === 'tools')

  function dismissTools() {
    store.closeToolbarBar()
    toolsButton?.focus({ preventScroll: true })
  }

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

  function selectAddress() {
    if (!addressEl) return
    if (toolsOpen) store.closeToolbarBar()
    addressDraft = activeUrl
    editingAddress = true
    // Select the complete URL, including the scheme hidden while unfocused.
    addressEl.value = addressDraft
    addressEl.select()
  }

  export function focusAddressBar() {
    if (addressEl === document.activeElement) selectAddress()
    else addressEl?.focus({ preventScroll: true })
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
    dismissTools()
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
      class="ghost sm trail-trigger"
      aria-pressed={trailOpen}
      aria-expanded={trailOpen}
      aria-label={hasFile ? `Trail (${trailCount})` : `Tabs (${trailCount})`}
      title={hasFile ? `Toggle trails panel (${trailCount})` : `Toggle tabs panel (${trailCount})`}
      onclick={() => store.toggleTrailPanel(surface)}
    >
      <GitBranch size={13} strokeWidth={1.8} />
      <span>{hasFile ? 'Trail' : 'Tabs'}</span>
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
        onfocus={selectAddress}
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

    <button
      type="button"
      class="ghost sm pin-btn"
      disabled={!activeTab}
      aria-pressed={pinActive}
      aria-label={pinActive ? 'Cancel pin mode' : 'Pin note to page element'}
      title={pinActive ? 'Click any element to pin a note (Esc to cancel)' : 'Pin a note to any page element (Cmd/Ctrl+Shift+M)'}
      onclick={handlePinToggle}
    >
      <MessageSquarePlus size={15} strokeWidth={1.75} />
      <span>{pinActive ? 'Cancel' : 'Pin'}</span>
    </button>

    <button
      type="button"
      bind:this={toolsButton}
      class="ghost sm icon tools-button"
      aria-label="Browser tools"
      title="Browser tools"
      aria-controls={toolsOpen ? toolsId : undefined}
      aria-expanded={toolsOpen}
      onclick={() => store.toggleToolbarBar('tools')}
    >
      <Ellipsis size={16} />
    </button>
  </div>

  <!-- Keep tools in flow so the native browser surface stays visible and interactive. -->
  {#if toolsOpen}
    <div
      id={toolsId}
      tabindex="-1"
      class="tools"
      role="toolbar"
      aria-label="Browser tools"
      onkeydown={event => {
        if (event.key === 'Escape' && !event.isComposing) {
          event.preventDefault()
          dismissTools()
        }
      }}
    >
      <button
        type="button"
        class="ghost sm"
        aria-pressed={store.commentsPanelOpen}
        title={`${noteCount} on this page, ${totalNoteCount} in trail, ${unanchoredCount} unanchored`}
        onclick={() => {
          dismissTools()
          store.toggleCommentsPanel()
        }}
      >
        <MessageSquare size={14} strokeWidth={1.75} />
        Notes
        {#if totalNoteCount > 0}<span>{totalNoteCount}</span>{/if}
      </button>
      <button
        type="button"
        class="ghost sm"
        disabled={!activeTab}
        aria-pressed={store.findOpen}
        aria-label="Find in page"
        title="Find in page (Cmd/Ctrl+F)"
        onclick={() => {
          dismissTools()
          if (store.findOpen) void store.closeFind()
          else store.openFind()
        }}
      >
        <Search size={14} strokeWidth={1.75} />
        Find
      </button>
      <button
        type="button"
        class="ghost sm"
        title="Zoom, appearance, and viewport"
        onclick={() => {
          toolsButton?.focus({ preventScroll: true })
          store.toggleToolbarBar('view')
        }}
      >
        <SlidersHorizontal size={14} strokeWidth={1.75} />
        View <span>{zoomPercent}%</span>
      </button>
      <button
        type="button"
        class="ghost sm"
        title={adBlockActive ? `${blockedCount} blocked on this page` : 'Ad blocker paused or off'}
        onclick={() => {
          toolsButton?.focus({ preventScroll: true })
          store.toggleToolbarBar('adblock')
        }}
      >
        {#if adBlockActive}
          <Shield size={14} strokeWidth={1.75} />
        {:else}
          <ShieldOff size={14} strokeWidth={1.75} />
        {/if}
        Ad blocker
        <span>{adBlockActive ? blockedCount : adBlockEnabled ? 'Paused' : 'Off'}</span>
      </button>
      {#if showSurfaceSwitch}
        <button
          type="button"
          class="ghost sm"
          title={surface === 'workspace' ? 'Dock to side pane' : 'Open in full tab'}
          onclick={switchSurface}
        >
          {#if surface === 'workspace'}
            <PanelRight size={14} strokeWidth={1.75} />
            Dock
          {:else}
            <Maximize2 size={14} strokeWidth={1.75} />
            Full tab
          {/if}
        </button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .browser-toolbar-wrap {
    flex: none;
    container-type: inline-size;
    background: var(--paper);
    border-block-end: 1px solid var(--line);
    min-inline-size: 0;
  }

  .browser-toolbar,
  .nav-group,
  .tools {
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .browser-toolbar {
    padding: 6px 8px;
  }
  .browser-toolbar button,
  .tools button {
    flex: none;
    gap: 5px;
    font-size: var(--fs-12);
    border-radius: var(--r-chip);
  }
  .browser-toolbar button:not(.icon),
  .tools button {
    padding-inline: 7px;
  }
  .tools-button[aria-expanded='true'] {
    color: var(--accent);
    background: var(--selection);
  }
  .tools {
    flex-wrap: wrap;
    justify-content: flex-end;
    padding: 0 8px 5px;
  }
  .tools span {
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }

  .address-form {
    flex: 1 1 60px;
    margin: 0 4px;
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

  .address-form .address-input {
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
  .address-form .address-input:focus-visible,
  .address-form .address-input:hover:not(:disabled) {
    border-color: transparent;
  }

  @container (max-width: 530px) {
    .browser-toolbar {
      padding: 4px;
    }
    .browser-toolbar button.sm {
      inline-size: 26px;
      padding-inline: 0;
    }
    .browser-toolbar button span {
      display: none;
    }
    .nav-group {
      gap: 0;
    }
    .tools {
      padding-inline: 4px;
      justify-content: flex-start;
    }
    .tools button.sm {
      padding-inline: 5px;
      gap: 3px;
    }
  }
  @container (max-width: 365px) {
    .compact .tools button.sm {
      flex: 1 1 45%;
      justify-content: flex-start;
      gap: 6px;
    }
  }
</style>
