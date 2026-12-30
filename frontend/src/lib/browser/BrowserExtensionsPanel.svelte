<script lang="ts">
  import { Badge, Button, EmptyState, IconButton, Input, PanelFrame, Switch } from '../ui'
  import {
    ArrowUpRight,
    FileArchive,
    FolderOpen,
    Puzzle,
    RefreshCw,
    Settings,
    Trash2,
    X,
  } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import type { BrowserExtensionSource } from '../core/detachedBridge'
  import {
    browserExtensions,
    type BrowserExtensionsStore,
  } from '../stores/browserExtensions.svelte'

  let {
    store = browserExtensions,
    compact = false,
    onclose,
  }: {
    store?: BrowserExtensionsStore
    compact?: boolean
    onclose?: () => void
  } = $props()

  let installInput = $state('')

  onMount(() => store.start())

  function sourceLabel(source: BrowserExtensionSource): string {
    if (source === 'webstore') return 'Web Store'
    if (source === 'crx') return 'CRX'
    return 'Unpacked'
  }

  async function handleStoreInstall(event: SubmitEvent) {
    event.preventDefault()
    const clean = installInput.trim()
    if (!clean || store.installing) return
    const installed = await store.installFromStore(clean)
    if (installed) {
      installInput = ''
    }
  }
</script>

<section
  class="extensions-panel"
  class:compact
  aria-label="Browser extensions"
  data-browser-extensions-panel
>
  <PanelFrame />
  <header class="ext-header">
    <div class="ext-heading">
      <Puzzle size={14} strokeWidth={1.85} aria-hidden="true" />
      <h2>Extensions</h2>
      {#if store.extensions.length > 0}
        <Badge tone="neutral">{store.extensions.length}</Badge>
      {/if}
    </div>
    <div class="ext-header-actions">
      <IconButton
        size="sm"
        label="Refresh extensions"
        title="Refresh extensions"
        disabled={store.loading || !store.available}
        onclick={() => void store.refresh()}
      >
        <RefreshCw size={13} strokeWidth={1.8} aria-hidden="true" />
      </IconButton>
      {#if onclose}
        <IconButton
          size="sm"
          label="Close extensions"
          title="Close extensions"
          onclick={onclose}
        >
          <X size={14} strokeWidth={1.8} aria-hidden="true" />
        </IconButton>
      {/if}
    </div>
  </header>

  <div class="ext-body">
    <div class="install-bar">
      <form class="install-form" onsubmit={handleStoreInstall}>
        <Input
          type="text"
          dir="auto"
          class="install-input"
          placeholder="Store URL or ID"
          aria-label="Chrome Web Store URL or Extension ID"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          disabled={store.installing || !store.available}
          bind:value={installInput}
        />
        <Button
          type="submit"
          variant="primary"
          size="sm"
          disabled={store.installing || !store.available || !installInput.trim()}
        >
          Install
        </Button>
      </form>

      <div class="install-actions">
        <Button
          variant="secondary"
          size="sm"
          disabled={store.installing || !store.available}
          onclick={() => void store.installUnpacked()}
        >
          <FolderOpen size={13} strokeWidth={1.8} aria-hidden="true" />
          <span>Load Unpacked</span>
        </Button>
        <Button
          variant="secondary"
          size="sm"
          disabled={store.installing || !store.available}
          onclick={() => void store.installCrx()}
        >
          <FileArchive size={13} strokeWidth={1.8} aria-hidden="true" />
          <span>Install .crx</span>
        </Button>
      </div>

      <p class="install-tip">
        Or open chromewebstore.google.com in Edzet Browser and click Add to Edzet.
      </p>
    </div>

    {#if store.error}
      <div class="ext-error" role="alert" dir="auto">
        <span>{store.error}</span>
        <IconButton size="sm" label="Dismiss error" onclick={() => store.clearError()}>
          <X size={12} strokeWidth={1.8} aria-hidden="true" />
        </IconButton>
      </div>
    {/if}

    <div class="ext-list" role="list" aria-label="Installed extensions">
      {#if store.loading && store.extensions.length === 0}
        <p class="ext-status" role="status">Loading extensions…</p>
      {:else if store.extensions.length === 0}
        <EmptyState message="No browser extensions installed yet." />
      {:else}
        {#each store.extensions as ext (ext.id)}
          {@const busy = store.isBusy(ext.id)}
          <article class="ext-item" class:disabled={!ext.enabled} role="listitem" data-extension-id={ext.id}>
            <div class="ext-top">
              <div class="ext-icon" aria-hidden="true">
                {#if ext.iconDataUrl}
                  <img src={ext.iconDataUrl} alt="" />
                {:else}
                  <Puzzle size={16} strokeWidth={1.75} />
                {/if}
              </div>
              <div class="ext-meta">
                <div class="ext-title-row">
                  <strong class="ext-name" dir="auto" title={ext.name}>{ext.name}</strong>
                  <Badge tone="neutral">v{ext.version}</Badge>
                  <Badge tone="neutral">{sourceLabel(ext.source)}</Badge>
                </div>
                {#if ext.description}
                  <p class="ext-desc" dir="auto">{ext.description}</p>
                {/if}
              </div>
            </div>

            <div class="ext-toggles">
              <div class="ext-toggle-row">
                <span class="ext-toggle-label">Enable</span>
                <Switch
                  label={`Enable ${ext.name}`}
                  checked={ext.enabled}
                  disabled={busy}
                  onchange={checked => void store.setEnabled(ext.id, checked)}
                />
              </div>
              <div class="ext-toggle-row">
                <span class="ext-toggle-label">Allow AI Chat</span>
                <Switch
                  label={`Allow AI Chat for ${ext.name}`}
                  checked={ext.allowAiChat}
                  disabled={busy}
                  onchange={checked => void store.setAllowAiChat(ext.id, checked)}
                />
              </div>
            </div>

            <div class="ext-controls">
              <Button
                variant="secondary"
                size="sm"
                disabled={busy || !ext.enabled}
                onclick={() => void store.trigger(ext.id)}
              >
                <ArrowUpRight size={13} strokeWidth={1.8} aria-hidden="true" />
                <span>Open</span>
              </Button>
              {#if ext.optionsPage}
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={busy || !ext.enabled}
                  onclick={() => void store.openOptions(ext.id)}
                >
                  <Settings size={13} strokeWidth={1.8} aria-hidden="true" />
                  <span>Options</span>
                </Button>
              {/if}
              <IconButton
                size="sm"
                class="ext-remove"
                label={`Remove ${ext.name}`}
                title={`Remove ${ext.name}`}
                disabled={busy}
                onclick={() => void store.remove(ext.id)}
              >
                <Trash2 size={13} strokeWidth={1.8} aria-hidden="true" />
              </IconButton>
            </div>
          </article>
        {/each}
      {/if}
    </div>
  </div>
</section>

<style>
  .extensions-panel {
    position: relative;
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--chrome);
    overflow: hidden;
  }

  .ext-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    block-size: var(--h-workspace-header);
    min-block-size: var(--h-workspace-header);
    padding-inline: 12px 8px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
    color: var(--ink);
  }

  .ext-heading {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 7px;
  }
  .ext-heading :global(svg) {
    flex: none;
    color: var(--muted);
  }
  .ext-heading h2 {
    margin: 0;
    font-size: var(--fs-14);
    font-weight: 600;
    letter-spacing: -0.01em;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .ext-header-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
  }

  .ext-body {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 10px;
  }

  .install-bar {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px;
    border-radius: var(--r-card);
    border: 1px solid var(--line);
    background: var(--surface);
  }

  .install-form {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
  }
  .install-form :global(.install-input) {
    flex: 1 1 auto;
    min-inline-size: 0;
    background: var(--paper);
    border-color: var(--line);
    text-overflow: ellipsis;
  }

  .install-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--ui-row-gap) 6px;
  }

  .install-tip {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
    overflow-wrap: anywhere;
  }

  .ext-error {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 10px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--danger-tint);
    color: var(--danger);
    font-size: var(--fs-12);
    overflow-wrap: anywhere;
  }

  .ext-list {
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
    min-inline-size: 0;
  }

  .ext-status {
    margin: 12px 0;
    text-align: center;
    color: var(--muted);
    font-size: var(--fs-13);
  }

  .ext-item {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px;
    border-radius: var(--r-card);
    border: 1px solid var(--line);
    background: var(--surface);
  }
  .ext-item.disabled .ext-icon {
    opacity: 0.65;
  }

  .ext-top {
    display: flex;
    align-items: flex-start;
    gap: 9px;
    min-inline-size: 0;
  }

  .ext-icon {
    flex: none;
    inline-size: 28px;
    block-size: 28px;
    display: grid;
    place-items: center;
    border-radius: var(--r-chip);
    border: 1px solid var(--line);
    background: var(--paper);
    color: var(--muted);
    overflow: hidden;
  }
  .ext-icon img {
    inline-size: 20px;
    block-size: 20px;
    object-fit: contain;
    display: block;
  }

  .ext-meta {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .ext-title-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
    min-inline-size: 0;
  }

  .ext-name {
    min-inline-size: 0;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ext-desc {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .ext-toggles {
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
    padding-block-start: 2px;
  }

  .ext-toggle-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-block-size: 26px;
  }

  .ext-toggle-label {
    font-size: var(--fs-12);
    color: var(--ink);
  }

  .ext-controls {
    display: flex;
    align-items: center;
    gap: 6px;
    padding-block-start: 2px;
  }
  .ext-controls :global(.ext-remove) {
    margin-inline-start: auto;
    color: var(--muted);
  }
  .ext-controls :global(.ext-remove:hover:not(:disabled)) {
    color: var(--danger);
  }
</style>
