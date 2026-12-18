<script lang="ts">
  import {
    ArrowLeft,
    ArrowRight,
    Compass,
    Crop,
    Globe,
    Lock,
    PanelLeft,
    RotateCw,
    VectorSquare,
    X,
  } from '@lucide/svelte'
  import { sendToCanvas } from '../canvas/sendToCanvas.svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let {
    store = browserStore,
    sidebarOpen,
    ontoggle,
    compact = false,
  }: {
    store?: BrowserStore
    sidebarOpen: boolean
    ontoggle: () => void
    compact?: boolean
  } = $props()

  let addressEl: HTMLInputElement | undefined
  let editingAddress = $state(false)
  let addressDraft = $state('')

  const activeTab = $derived(store.activeTab)
  const activeUrl = $derived(activeTab?.url ?? store.activeTrailNode?.url ?? '')
  const activeEngineId = $derived(store.activeTabEngine)
  const activeEngineLabel = $derived(store.engineDisplayName(activeEngineId) || 'Chromium')
  const showEngineToggle = $derived(store.engines.length > 1 && Boolean(activeTab))
  const isSecure = $derived(activeUrl.startsWith('https://'))
  const displayUrl = $derived.by(() => {
    const raw = activeUrl.trim()
    if (!raw || raw === 'about:blank') return ''
    return raw.replace(/^https?:\/\//i, '').replace(/\/$/, '')
  })

  function selectAddress() {
    if (!addressEl) return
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

  let sendingToCanvas = $state(false)

  $effect(() => {
    const clip = store.pendingElementClip
    if (!clip) return
    const consumed = store.consumePendingElementClip()
    if (!consumed) return
    sendToCanvas.open([{
      cardKind: 'url',
      url: consumed.url,
      title: consumed.title,
      imageWidth: consumed.width,
      imageHeight: consumed.height,
      target: {
        ...(consumed.browserDocId ? { browserDocId: consumed.browserDocId } : {}),
        ...(consumed.trailNodeId ? { trailNodeId: consumed.trailNodeId } : {}),
        ...(consumed.faviconUrl ? { faviconUrl: consumed.faviconUrl } : {}),
        snapshotAsset: consumed.assetPath,
        capturedAt: consumed.capturedAt,
        ...(consumed.selector ? { selector: consumed.selector } : {}),
        ...(consumed.elementLabel ? { elementLabel: consumed.elementLabel } : {}),
      },
    }])
  })

  async function addCurrentTabToCanvas() {
    if (sendingToCanvas) return
    const url = activeUrl.trim()
    if (!url || url === 'about:blank') return
    sendingToCanvas = true
    try {
      let snap = ''
      let imageWidth: number | undefined
      let imageHeight: number | undefined
      let capturedAt = new Date().toISOString()
      if (activeTab) {
        const shot = await store.saveTabScreenshotToVault(activeTab.id, { format: 'png' })
        if (shot?.assetPath) {
          snap = shot.assetPath
          imageWidth = shot.width
          imageHeight = shot.height
          if (shot.capturedAt) capturedAt = shot.capturedAt
        } else {
          snap = await store.saveTabSnapshotToVault(activeTab.id)
        }
      }
      const title = activeTab?.title || store.activeTrailNode?.title || url
      const docId = store.activeFile?.id || activeTab?.documentId || ''
      const nodeId = store.activeTrailNode?.id || ''
      const faviconUrl = activeTab?.faviconUrl || ''
      sendToCanvas.open([{
        cardKind: 'url',
        url,
        title,
        ...(imageWidth && imageHeight ? { imageWidth, imageHeight } : {}),
        target: {
          ...(docId ? { browserDocId: docId } : {}),
          ...(nodeId ? { trailNodeId: nodeId } : {}),
          ...(faviconUrl ? { faviconUrl } : {}),
          ...(snap ? { snapshotAsset: snap, capturedAt } : {}),
        },
      }])
    } finally {
      sendingToCanvas = false
    }
  }
</script>

<div class="browser-toolbar-wrap" class:compact>
  <div class="browser-toolbar" role="toolbar" aria-label="Browser navigation">
    <button
      type="button"
      class="ghost sm icon sidebar-toggle"
      aria-expanded={sidebarOpen}
      aria-label="Browser sidebar"
      title={sidebarOpen ? 'Collapse pages' : 'Show pages and browser tools'}
      onclick={ontoggle}
    >
      <PanelLeft size={16} strokeWidth={1.75} />
    </button>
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

    {#if showEngineToggle}
      <button
        type="button"
        class="ghost sm engine-toggle"
        aria-expanded={store.activeToolbarBar === 'engine'}
        aria-label={`Switch browser engine (${activeEngineLabel})`}
        title="Switch browser engine"
        onclick={() => store.toggleToolbarBar('engine')}
      >
        {#if activeEngineId === 'webkit'}
          <Compass size={13} strokeWidth={1.8} />
        {:else}
          <Globe size={13} strokeWidth={1.8} />
        {/if}
        <span class="engine-label">{activeEngineLabel}</span>
      </button>
    {/if}

    {#if activeUrl && activeUrl !== 'about:blank'}
      <button
        type="button"
        class="ghost sm icon clip-btn"
        class:active={store.clipModeActive}
        disabled={store.clippingElement || !activeTab}
        aria-pressed={store.clipModeActive}
        aria-label={store.clipModeActive ? 'Cancel element clip' : 'Clip element to Canvas'}
        title={store.clipModeActive ? 'Cancel element clip (Esc)' : 'Clip an element to Canvas…'}
        onclick={() => void store.startClipElementMode()}
      >
        <Crop size={14} strokeWidth={1.75} />
      </button>
      <button
        type="button"
        class="ghost sm icon"
        disabled={sendingToCanvas}
        aria-label="Add current tab to Canvas"
        title="Capture page to Canvas…"
        onclick={() => void addCurrentTabToCanvas()}
      >
        <VectorSquare size={14} strokeWidth={1.75} />
      </button>
    {/if}

    {#if store.pinModeActive && !store.clipModeActive && !sidebarOpen}
      <button class="ghost sm icon" title="Cancel pin mode (Esc)" aria-label="Cancel pin mode" onclick={() => void store.cancelPinMode()}>
        <X size={14} />
      </button>
    {/if}
  </div>
</div>

<style>
  .browser-toolbar-wrap {
    flex: none;
    container-type: inline-size;
    background: var(--paper);
    border-block-end: 1px solid var(--line);
    min-inline-size: 0;
  }

  .browser-toolbar-wrap:not(.compact) {
    display: grid;
    block-size: var(--h-workspace-header);
  }

  .browser-toolbar,
  .nav-group {
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .browser-toolbar {
    padding: 6px 8px;
  }
  .sidebar-toggle {
    margin-inline-end: 4px;
  }
  .sidebar-toggle[aria-expanded='true'] {
    color: var(--accent);
    background: var(--selection);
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

  .engine-toggle {
    flex: none;
    gap: 4px;
    padding-inline: 7px;
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .engine-toggle:hover:not(:disabled) {
    color: var(--ink);
  }
  .engine-toggle[aria-expanded='true'],
  .clip-btn.active {
    color: var(--accent);
    background: var(--selection);
  }

  @container (max-width: 530px) {
    .browser-toolbar {
      padding: 4px;
    }
    .browser-toolbar button.sm:not(.engine-toggle) {
      inline-size: 26px;
      padding-inline: 0;
    }
    .nav-group {
      gap: 0;
    }
  }
  @container (max-width: 390px) {
    .engine-toggle {
      inline-size: 26px;
      padding-inline: 0;
    }
    .engine-label {
      display: none;
    }
  }
</style>
