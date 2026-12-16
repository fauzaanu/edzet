<script lang="ts">
  import { Settings, Shield, ShieldCheck, ShieldOff } from '@lucide/svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let {
    store = browserStore,
    onclose,
  }: {
    store?: BrowserStore
    onclose?: () => void
  } = $props()

  const enabled = $derived(store.settings.adBlockEnabled && store.adBlockStatus.enabled)
  const paused = $derived(store.effectiveAdBlockPaused)
  const host = $derived(store.effectiveAdBlockHost)
  const blockedCount = $derived(store.effectiveBlockedCount)
  const ruleCount = $derived(store.adBlockStatus.ruleCount)
  const hasSite = $derived(Boolean(host && !host.startsWith('about:')))

  const statusText = $derived.by(() => {
    if (!enabled) return 'Off globally'
    if (paused) return 'Paused on site'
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
    onclose?.()
    store.openSettings()
  }
</script>

<div class="adblock-popover" data-browser-adblock-popover>
  <div class="adblock-head">
    <span class="shield-badge" class:active={enabled && !paused} aria-hidden="true">
      {#if !enabled || paused}
        <ShieldOff size={15} strokeWidth={1.8} />
      {:else}
        <ShieldCheck size={15} strokeWidth={1.8} />
      {/if}
    </span>
    <div class="head-copy">
      <span class="head-host" dir="ltr">{hasSite ? host : 'Ad Blocker'}</span>
      <span class="head-status" class:active={enabled && !paused}>{statusText}</span>
    </div>
  </div>

  <div class="metrics">
    <div class="metric-box">
      <span class="metric-value">{blockedCount.toLocaleString()}</span>
      <span class="metric-label">Blocked here</span>
    </div>
    <div class="metric-box">
      <span class="metric-value">{ruleCount.toLocaleString()}</span>
      <span class="metric-label">Filter rules</span>
    </div>
  </div>

  <div class="adblock-actions">
    {#if !enabled}
      <button
        type="button"
        class="primary sm full-btn"
        onclick={() => void handleEnableGlobal()}
      >
        <Shield size={13} strokeWidth={1.9} />
        <span>Enable Ad Blocker</span>
      </button>
    {:else if hasSite}
      <button
        type="button"
        class={paused ? 'primary sm full-btn' : 'sm full-btn'}
        onclick={() => void handleToggleSite()}
      >
        {#if paused}
          <ShieldCheck size={13} strokeWidth={1.9} />
          <span class="btn-label">Resume on {host}</span>
        {:else}
          <ShieldOff size={13} strokeWidth={1.8} />
          <span class="btn-label">Pause on {host}</span>
        {/if}
      </button>
    {/if}

    <button
      type="button"
      class="ghost sm full-btn settings-link"
      onclick={handleOpenSettings}
    >
      <Settings size={13} strokeWidth={1.75} />
      <span>Browser settings</span>
    </button>
  </div>
</div>

<style>
  .adblock-popover {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 6px;
    min-inline-size: 0;
  }

  .adblock-head {
    display: flex;
    align-items: center;
    gap: 9px;
  }

  .shield-badge {
    flex: none;
    inline-size: 30px;
    block-size: 30px;
    display: grid;
    place-items: center;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
  }
  .shield-badge.active {
    background: var(--success-tint);
    color: var(--success);
  }

  .head-copy {
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .head-host {
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .head-status {
    font-size: var(--fs-11);
    color: var(--muted);
  }
  .head-status.active {
    color: var(--success);
    font-weight: 500;
  }

  .metrics {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 6px;
    align-content: start;
    grid-auto-rows: max-content;
  }

  .metric-box {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 7px 9px;
    border-radius: var(--r-control);
    background: var(--surface);
  }

  .metric-value {
    font-size: var(--fs-15);
    font-weight: 600;
    line-height: 1.2;
    color: var(--ink);
    font-variant-numeric: tabular-nums;
  }

  .metric-label {
    font-size: var(--fs-11);
    color: var(--muted);
  }

  .adblock-actions {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .full-btn {
    inline-size: 100%;
    justify-content: flex-start;
    padding-inline: 9px;
    min-inline-size: 0;
  }

  .btn-label {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .settings-link {
    color: var(--muted);
  }
  .settings-link:hover:not(:disabled) {
    color: var(--ink);
  }
</style>
