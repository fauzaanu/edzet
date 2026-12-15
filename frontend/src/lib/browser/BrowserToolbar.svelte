<script lang="ts">
  import {
    ArrowLeft,
    ArrowRight,
    Bot,
    Check,
    EyeOff,
    Globe,
    Hand,
    Lock,
    Maximize2,
    Monitor,
    Moon,
    PanelRight,
    RotateCw,
    Search,
    SlidersHorizontal,
    Smartphone,
    Sun,
    Tablet,
    User,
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
  const activeUrl = $derived(activeTab?.url ?? '')
  const isSecure = $derived(activeUrl.startsWith('https://'))
  const zoomPercent = $derived(Math.round((activeTab?.zoomFactor ?? store.settings.defaultZoom ?? 1) * 100))
  const activeAppearance = $derived<BrowserAppearance>(activeTab?.appearance ?? store.settings.defaultAppearance ?? 'system')
  const activeViewport = $derived<BrowserViewportPreset>(activeTab?.viewportPreset ?? store.settings.defaultViewportPreset ?? 'responsive')
  const activeProfile = $derived(store.activeProfile)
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

  function submitAddress(event: SubmitEvent) {
    event.preventDefault()
    const target = addressDraft.trim()
    editingAddress = false
    addressEl?.blur()
    if (target) void store.navigate(target)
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
        class="ghost sm icon"
        disabled={!activeTab?.canGoBack}
        aria-label="Back"
        title="Back (Cmd/Ctrl+[)"
        onclick={() => void store.goBack()}
      >
        <ArrowLeft size={14} strokeWidth={1.75} />
      </button>

      <button
        type="button"
        class="ghost sm icon"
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
          class="ghost sm icon"
          aria-label="Stop loading"
          title="Stop loading (Escape)"
          onclick={() => void store.stopLoading()}
        >
          <X size={14} strokeWidth={1.75} />
        </button>
      {:else}
        <button
          type="button"
          class="ghost sm icon"
          disabled={!activeTab}
          aria-label="Reload"
          title="Reload (Cmd/Ctrl+R)"
          onclick={event => void store.reload(event.shiftKey)}
        >
          <RotateCw size={14} strokeWidth={1.75} />
        </button>
      {/if}
    </div>

    <form class="address-form" onsubmit={submitAddress}>
      <span class="origin-icon" class:secure={isSecure} aria-hidden="true" title={isSecure ? 'HTTPS connection' : 'Page address'}>
        {#if isSecure}
          <Lock size={13} strokeWidth={1.75} />
        {:else}
          <Globe size={13} strokeWidth={1.75} />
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
        value={editingAddress ? addressDraft : activeUrl}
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
      <Popover
        label="Browser profile"
        title={`Profile: ${activeProfile.name}`}
        triggerClass={compact ? 'ghost sm icon' : 'ghost sm profile-trigger'}
        width="15rem"
      >
        {#snippet trigger()}
          {#if activeProfile.kind === 'incognito'}
            <EyeOff size={14} strokeWidth={1.75} />
          {:else}
            <User size={14} strokeWidth={1.75} />
          {/if}
          {#if !compact}
            <span class="profile-label" dir="auto">{activeProfile.name}</span>
          {/if}
        {/snippet}
        {#snippet children(close)}
          <div class="menu" use:holdOverlay>
            <div class="menu-heading">Open tab in profile</div>
            <div class="menu-scroll">
              <div class="menu-list">
                {#each store.profiles as profile (profile.id)}
                  {@const current = profile.id === activeProfile.id}
                  <button
                    type="button"
                    class="ghost sm menu-item"
                    aria-pressed={current}
                    onclick={() => {
                      void store.openTab({ profileId: profile.id, activate: true })
                      close()
                    }}
                  >
                    {#if profile.kind === 'incognito'}
                      <EyeOff size={14} strokeWidth={1.75} />
                    {:else}
                      <User size={14} strokeWidth={1.75} />
                    {/if}
                    <span class="menu-item-label" dir="auto">{profile.name}</span>
                    {#if current}
                      <Check size={13} strokeWidth={1.75} />
                    {/if}
                  </button>
                {/each}
              </div>
            </div>
          </div>
        {/snippet}
      </Popover>

      <Popover
        label="Zoom, appearance, and viewport"
        title={`View options (${zoomPercent}%)`}
        triggerClass={zoomPercent !== 100 && !compact ? 'ghost sm zoom-trigger' : 'ghost sm icon'}
        width="17rem"
      >
        {#snippet trigger()}
          <SlidersHorizontal size={14} strokeWidth={1.75} />
          {#if zoomPercent !== 100 && !compact}
            <span class="zoom-readout">{zoomPercent}%</span>
          {/if}
        {/snippet}
        {#snippet children(_close)}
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
          </div>
        {/snippet}
      </Popover>

      <button
        type="button"
        class="ghost sm icon"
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
          class="ghost sm icon"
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
  }

  .browser-toolbar {
    display: flex;
    align-items: center;
    flex-wrap: nowrap;
    gap: 6px;
    min-block-size: 40px;
    padding: 4px 8px;
    min-inline-size: 0;
  }
  .compact .browser-toolbar {
    gap: 4px;
    min-block-size: 36px;
    padding: 3px 6px;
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
    gap: 6px;
  }

  .address-form {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 6px;
    block-size: 30px;
    padding-inline: 8px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--surface);
    transition: border-color 120ms var(--ease), background-color 120ms var(--ease);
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
  .address-input:focus-visible,
  .address-input:hover {
    border-color: transparent;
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

  :global(button.profile-trigger) {
    max-inline-size: 132px;
    padding-inline: 8px;
  }
  .profile-label {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-12);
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
  .menu-scroll {
    max-block-size: 220px;
    overflow-y: auto;
  }
  .menu-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .menu-item {
    flex: none;
    inline-size: 100%;
    justify-content: flex-start;
    padding-inline: 8px;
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
