<script lang="ts">
  import StableText from '../ui/StableText.svelte'
  import { Button, IconButton } from '../ui'
  import { Settings, Shield, ShieldCheck, ShieldOff, X } from '@lucide/svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let {
    store = browserStore,
    compact = false,
  }: {
    store?: BrowserStore
    compact?: boolean
  } = $props()

  const enabled = $derived(store.settings.adBlockEnabled && store.adBlockStatus.enabled)
  const paused = $derived(store.effectiveAdBlockPaused)
  const host = $derived(store.effectiveAdBlockHost)
  const blockedCount = $derived(store.effectiveBlockedCount)
  const hasSite = $derived(Boolean(host && !host.startsWith('about:')))
  const active = $derived(enabled && !paused)

  const statusText = $derived.by(() => {
    if (!enabled) return 'Off'
    if (paused) return 'Paused'
    return 'Active'
  })

  async function handleToggleSite() {
    if (!hasSite) return
    await store.toggleAdBlockSite(host)
  }

  async function handleEnableGlobal() {
    await store.setAdBlockEnabled(true)
  }

  function handleOpenSettings() {
    store.closeToolbarBar()
    store.openSettings()
  }
</script>

<div
  class="option-bar adblock-bar"
  class:compact
  role="region"
  aria-label="Ad blocker controls"
  data-browser-adblock-bar
>
  <div class="bar-info">
    <span class="shield-icon" class:active aria-hidden="true">
      {#if active}
        <ShieldCheck size={14} strokeWidth={1.85} />
      {:else}
        <ShieldOff size={14} strokeWidth={1.85} />
      {/if}
    </span>
    <span class="host-label" dir="ltr">{hasSite ? host : 'Ad Blocker'}</span>
    <span class="status-pill" class:active><StableText text={statusText} reserve={['Off', 'Active', 'Paused']} /></span>
    <span class="blocked-count">{blockedCount.toLocaleString()} blocked</span>
  </div>

  <div class="bar-actions">
    {#if !enabled}
      <Button
        variant="primary" size="sm" class="bar-btn"
        onclick={() => void handleEnableGlobal()}
      >
        <Shield size={12} strokeWidth={1.9} />
        <span>Enable</span>
      </Button>
    {:else if hasSite}
      <Button
        size="sm" class="bar-btn" variant={paused ? 'primary' : 'secondary'}
        aria-label={paused ? `Resume on ${host}` : `Pause on ${host}`}
        title={paused ? `Resume ad blocker on ${host}` : `Pause ad blocker on ${host}`}
        onclick={() => void handleToggleSite()}
      >
        {#if paused}
          <ShieldCheck size={12} strokeWidth={1.9} />
        {:else}
          <ShieldOff size={12} strokeWidth={1.85} />
        {/if}
        <span class="btn-truncate"><StableText text={paused ? 'Resume' : 'Pause'} reserve={['Resume', 'Pause']} /> on {host}</span>
      </Button>
    {/if}

    <Button
      variant="ghost" size="sm" class="bar-btn settings-btn"
      title="Open Browser settings"
      onclick={handleOpenSettings}
    >
      <Settings size={12} strokeWidth={1.75} />
      <span>Settings</span>
    </Button>

    <IconButton
      size="sm" class="close-btn"
      label="Close ad blocker bar"
      title="Close (Escape)"
      onclick={() => store.closeToolbarBar()}
    >
      <X size={13} strokeWidth={1.85} />
    </IconButton>
  </div>
</div>

<style>
  .adblock-bar {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
    min-block-size: 36px;
    padding: 4px 10px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
    min-inline-size: 0;
  }
  .adblock-bar.compact {
    padding: 4px 8px;
    gap: 6px;
  }

  .bar-info {
    flex: 1 1 255px;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 7px;
  }

  .shield-icon {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 22px;
    block-size: 22px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
  }
  .shield-icon.active {
    background: var(--success-tint);
    color: var(--success);
  }

  .host-label {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }

  .status-pill {
    flex: none;
    padding: 1px 6px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    white-space: nowrap;
  }
  .status-pill.active {
    background: var(--success-tint);
    color: var(--success);
  }

  .blocked-count {
    flex: none;
    font-size: var(--fs-12);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .bar-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
    min-inline-size: 0;
    max-inline-size: 100%;
  }

  .adblock-bar :global(.bar-btn) {
    flex: none;
    min-block-size: 26px;
    padding: 2px 8px;
    gap: 4px;
    font-size: var(--fs-12);
    max-inline-size: 210px;
  }

  .adblock-bar :global(.bar-btn:not(.settings-btn)) {
    flex-shrink: 1;
    min-inline-size: 0;
  }

  .btn-truncate {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .adblock-bar :global(.settings-btn) {
    color: var(--muted);
  }
  .adblock-bar :global(.settings-btn:hover:not(:disabled)) {
    color: var(--ink);
  }

  .adblock-bar :global(.close-btn) {
    flex: none;
    inline-size: 26px;
    min-block-size: 26px;
  }
</style>
