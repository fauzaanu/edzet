<script lang="ts">
  import { IconButton, Input } from '../ui'
  import {
    ArrowLeft,
    ArrowRight,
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

  let addressEl = $state<HTMLInputElement>()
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
    <IconButton
      size="sm" class="sidebar-toggle"
      aria-expanded={sidebarOpen}
      label="Browser sidebar"
      title={sidebarOpen ? 'Collapse pages' : 'Show pages and browser tools'}
      onclick={ontoggle}
    >
      <PanelLeft size={16} strokeWidth={1.75} />
    </IconButton>
    <div class="nav-group">
      <IconButton
        size="sm" class="nav-btn"
        disabled={!activeTab?.canGoBack}
        label="Back"
        title="Back (Cmd/Ctrl+[)"
        onclick={() => void store.goBack()}
      >
        <ArrowLeft size={14} strokeWidth={1.75} />
      </IconButton>

      <IconButton
        size="sm" class="nav-btn"
        disabled={!activeTab?.canGoForward}
        label="Forward"
        title="Forward (Cmd/Ctrl+])"
        onclick={() => void store.goForward()}
      >
        <ArrowRight size={14} strokeWidth={1.75} />
      </IconButton>

      {#if activeTab?.loading}
        <IconButton
          size="sm" class="nav-btn"
          label="Stop loading"
          title="Stop loading (Escape)"
          onclick={() => void store.stopLoading()}
        >
          <X size={14} strokeWidth={1.75} />
        </IconButton>
      {:else}
        <IconButton
          size="sm" class="nav-btn"
          disabled={!activeTab}
          label="Reload"
          title="Reload (Cmd/Ctrl+R)"
          onclick={event => void store.reload(event.shiftKey)}
        >
          <RotateCw size={14} strokeWidth={1.75} />
        </IconButton>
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
      <Input
        bind:ref={addressEl}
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

    {#if activeUrl && activeUrl !== 'about:blank'}
      <IconButton
        size="sm" class={['clip-btn', { active: store.clipModeActive }]}
        disabled={store.clippingElement || !activeTab}
        aria-pressed={store.clipModeActive}
        label={store.clipModeActive ? 'Cancel element clip' : 'Clip element to Canvas'}
        title={store.clipModeActive ? 'Cancel element clip (Esc)' : 'Clip an element to Canvas…'}
        onclick={() => void store.startClipElementMode()}
      >
        <Crop size={14} strokeWidth={1.75} />
      </IconButton>
      <IconButton
        size="sm"
        disabled={sendingToCanvas}
        label="Add current tab to Canvas"
        title="Capture page to Canvas…"
        onclick={() => void addCurrentTabToCanvas()}
      >
        <VectorSquare size={14} strokeWidth={1.75} />
      </IconButton>
    {/if}

    {#if store.pinModeActive && !store.clipModeActive && !sidebarOpen}
      <IconButton size="sm" title="Cancel pin mode (Esc)" label="Cancel pin mode" onclick={() => void store.cancelPinMode()}>
        <X size={14} />
      </IconButton>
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
    box-sizing: border-box;
  }

  .browser-toolbar,
  .nav-group {
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .browser-toolbar {
    min-inline-size: 0;
    overflow: hidden;
    padding: 6px 8px;
  }
  .nav-group,
  .browser-toolbar > :global(button),
  .nav-group > :global(button) {
    flex: none;
  }
  .browser-toolbar :global(.sidebar-toggle) {
    margin-inline-end: 4px;
  }
  .browser-toolbar :global(.sidebar-toggle[aria-expanded='true']) {
    color: var(--accent);
    background: var(--selection);
  }

  .address-form {
    flex: 1 1 60px;
    margin: 0 4px;
    min-inline-size: 40px;
    display: flex;
    align-items: center;
    gap: 5px;
    block-size: 28px;
    padding-inline: 8px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--surface);
    overflow: hidden;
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

  .address-form :global(.address-input) {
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
  .compact :global(.address-input) {
    font-size: var(--fs-12);
  }
  .address-form :global(.address-input:focus-visible),
  .address-form :global(.address-input:hover:not(:disabled)) {
    border-color: transparent;
  }

  .browser-toolbar :global(.clip-btn.active) {
    color: var(--accent);
    background: var(--selection);
  }

  @container (max-width: 530px) {
    .browser-toolbar {
      padding: 4px;
    }
    .browser-toolbar :global(button.sm) {
      inline-size: 26px;
      padding-inline: 0;
    }
    .nav-group {
      gap: 0;
    }
  }
</style>
