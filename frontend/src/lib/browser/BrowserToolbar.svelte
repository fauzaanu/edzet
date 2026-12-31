<script lang="ts">
  import { IconButton, Input, type Choice } from '../ui'
  import {
    ArrowLeft,
    ArrowRight,
    Globe,
    Lock,
    Puzzle,
    RefreshCw,
    X,
  } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import PanelLayoutMenu from '../components/PanelLayoutMenu.svelte'
  import { sendToCanvas } from '../canvas/sendToCanvas.svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import { browserExtensions } from '../stores/browserExtensions.svelte'

  let {
    store = browserStore,
    sidebarOpen = false,
    ontoggle: _ontoggle,
    compact = false,
    layoutOptions,
    onlayoutaction,
    onclose,
  }: {
    store?: BrowserStore
    sidebarOpen?: boolean
    ontoggle?: () => void
    compact?: boolean
    layoutOptions?: readonly Choice<string>[]
    onlayoutaction?: (action: string) => void
    onclose?: () => void
  } = $props()

  onMount(() => browserExtensions.start())

  let toolbarWidth = $state(Infinity)
  // Leave room for navigation, the address field, overflow and the layout menu.
  const maxToolbarExtensions = $derived(
    toolbarWidth < 300 ? 1 : compact || toolbarWidth < 400 ? 3 : 5,
  )
  // While managing extensions keep disabled actions in their slots so switches
  // cannot resize the address field or move adjacent actions.
  const toolbarExtensions = $derived(store.extensionsPanelOpen
    ? browserExtensions.extensions
    : browserExtensions.enabledExtensions)
  const visibleExtensions = $derived(toolbarExtensions.slice(0, maxToolbarExtensions))
  const overflowExtensionCount = $derived(toolbarExtensions.length - visibleExtensions.length)

  let addressEl = $state<HTMLInputElement>()
  let editingAddress = $state(false)
  let addressDraft = $state('')

  const canCancelPin = $derived(store.pinModeActive && !store.clipModeActive && !sidebarOpen)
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
</script>

<div class="browser-toolbar-wrap" class:compact bind:clientWidth={toolbarWidth}>
  <div class="browser-toolbar" role="toolbar" aria-label="Browser navigation">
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
          <RefreshCw size={14} strokeWidth={1.75} />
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
      <IconButton size="sm" class="cancel-pin" disabled={!canCancelPin}
        title="Cancel pin mode (Esc)" label="Cancel pin mode" onclick={() => void store.cancelPinMode()}>
        <X size={14} />
      </IconButton>
    </form>

    {#if visibleExtensions.length > 0}
      <div class="ext-toolbar-group" role="group" aria-label="Browser extension actions">
        {#each visibleExtensions as ext (ext.id)}
          <IconButton
            size="sm"
            class="ext-action-btn"
            label={ext.name}
            title={ext.name}
            aria-pressed={browserExtensions.popupState.open && browserExtensions.popupState.extensionId === ext.id}
            disabled={!ext.enabled || browserExtensions.isBusy(ext.id)}
            data-extension-action={ext.id}
            onclick={() => void browserExtensions.togglePopup(ext.id)}
          >
            {#if ext.iconDataUrl}
              <img class="ext-action-icon" src={ext.iconDataUrl} alt="" />
            {:else}
              <Puzzle size={13} strokeWidth={1.75} aria-hidden="true" />
            {/if}
          </IconButton>
        {/each}
        {#if overflowExtensionCount > 0}
          <IconButton
            size="sm"
            class="ext-overflow-btn"
            label={`More extensions (+${overflowExtensionCount})`}
            title={`View all extensions (+${overflowExtensionCount} more)`}
            aria-pressed={store.extensionsPanelOpen}
            onclick={() => store.openExtensionsPanel()}
          >
            <span class="ext-overflow-count">+{overflowExtensionCount}</span>
          </IconButton>
        {/if}
      </div>
    {/if}

    {#if (layoutOptions?.length && onlayoutaction) || onclose}
      <div class="toolbar-end">
        {#if layoutOptions?.length && onlayoutaction}
          <PanelLayoutMenu label="Move browser to panel" options={layoutOptions} onselect={onlayoutaction} />
        {/if}
        {#if onclose}
          <IconButton
            size="sm"
            class="toolbar-close-btn"
            label="Close"
            title="Close"
            data-main-close="browser"
            onclick={onclose}
          >
            <X size={14} strokeWidth={1.75} />
          </IconButton>
        {/if}
      </div>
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
  .address-form :global(.cancel-pin) {
    flex: none;
    inline-size: 20px;
    min-block-size: 20px;
    padding: 0;
  }
  .address-form :global(.cancel-pin:disabled) { visibility: hidden; }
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

  .ext-toolbar-group,
  .toolbar-end {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .ext-action-icon {
    inline-size: 16px;
    block-size: 16px;
    object-fit: contain;
    display: block;
    border-radius: var(--r-mark);
  }
  .ext-toolbar-group :global(button:disabled .ext-action-icon) { opacity: .45; }
  .ext-overflow-count {
    font-size: var(--fs-11);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: var(--muted);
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
