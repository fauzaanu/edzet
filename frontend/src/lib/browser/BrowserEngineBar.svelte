<script lang="ts">
  import { Compass, Download, Globe, Settings, TriangleAlert, X } from '@lucide/svelte'
  import type { BrowserEngineID } from '../api/browser'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let {
    store = browserStore,
    compact = false,
  }: {
    store?: BrowserStore
    compact?: boolean
  } = $props()

  const activeTab = $derived(store.activeTab)
  const activeEngineId = $derived(store.activeTabEngine)
  const switching = $derived(Boolean(activeTab && store.switchingTabId === activeTab.id))
  const dirtyConfirm = $derived(store.pendingDirtyConfirm)
  const dirtyTab = $derived(
    dirtyConfirm ? store.tabs.find(t => t.id === dirtyConfirm.tabId) ?? null : null,
  )
  const dirtyOtherTab = $derived(Boolean(dirtyConfirm && dirtyConfirm.tabId !== activeTab?.id))
  const dirtySwitching = $derived(Boolean(dirtyConfirm && store.switchingTabId === dirtyConfirm.tabId))

  const currentHost = $derived.by(() => {
    const raw = (activeTab?.url ?? '').trim()
    if (!/^https?:\/\//i.test(raw)) return ''
    try {
      return new URL(raw).hostname.toLowerCase()
    } catch {
      return ''
    }
  })

  let rememberForSite = $state(false)
  let lastHostSeen = ''

  $effect(() => {
    const host = currentHost
    if (host !== lastHostSeen) {
      lastHostSeen = host
      rememberForSite = Boolean(host && store.siteEnginePreferences[host])
    }
  })

  async function selectEngine(engineId: BrowserEngineID) {
    if (!activeTab || switching || engineId === activeEngineId) return
    await store.switchTabEngine(activeTab.id, engineId, {
      remember: Boolean(currentHost && rememberForSite),
    })
  }

  function handleOpenSettings() {
    store.closeToolbarBar()
    store.openSettings()
  }
</script>

<div
  class="option-bar engine-bar"
  class:compact
  role="region"
  aria-label="Browser engine controls"
  data-browser-engine-bar
>
  <div class="engine-top">
    <div class="engine-controls">
      <span class="group-label">Engine</span>
      <div class="segment-group" role="group" aria-label="Browser engine">
        {#each store.engines as engine (engine.id)}
          {@const ready = engine.installed || engine.ready}
          {#if ready}
            <button
              type="button"
              class="ghost sm seg-btn"
              disabled={!activeTab || switching}
              aria-pressed={activeEngineId === engine.id}
              title={activeEngineId === engine.id
                ? `Active engine: ${engine.displayName}`
                : `Switch this tab to ${engine.displayName}`}
              onclick={() => void selectEngine(engine.id)}
            >
              {#if engine.id === 'webkit'}
                <Compass size={12} strokeWidth={1.8} />
              {:else}
                <Globe size={12} strokeWidth={1.8} />
              {/if}
              <span>{engine.displayName}</span>
            </button>
          {:else}
            <span class="engine-uninstalled">
              <Globe size={12} strokeWidth={1.8} />
              <span>{engine.displayName} (Not installed)</span>
              <button
                type="button"
                class="primary sm install-btn"
                disabled={store.installing || store.engineBusy}
                title={`Download ${engine.displayName}`}
                onclick={() => void store.installEngine()}
              >
                <Download size={11} strokeWidth={1.9} />
                <span>{store.installing ? 'Installing…' : 'Install'}</span>
              </button>
            </span>
          {/if}
        {/each}
      </div>

      {#if currentHost}
        <label class="remember-check" title={`Always open ${currentHost} with the chosen engine`}>
          <input type="checkbox" bind:checked={rememberForSite} disabled={switching} />
          <span class="remember-text">Remember for <span dir="ltr">{currentHost}</span></span>
        </label>
      {/if}
    </div>

    <div class="bar-tail">
      <button
        type="button"
        class="ghost sm bar-btn settings-btn"
        title="Open Browser settings"
        onclick={handleOpenSettings}
      >
        <Settings size={12} strokeWidth={1.75} />
        <span>Settings</span>
      </button>
      <button
        type="button"
        class="ghost sm icon close-btn"
        aria-label="Close engine bar"
        title="Close (Escape)"
        onclick={() => store.closeToolbarBar()}
      >
        <X size={13} strokeWidth={1.85} />
      </button>
    </div>
  </div>

  <p class="engine-notice">
    {#if switching}
      Switching browser engine…
    {:else}
      Switching reloads the page and uses separate cookies — you may need to sign in again.
    {/if}
  </p>

  {#if dirtyConfirm}
    <div class="dirty-confirm" role="alert" data-browser-dirty-confirm>
      <div class="dirty-copy">
        <TriangleAlert size={14} strokeWidth={1.85} />
        <span>
          {#if dirtyOtherTab}
            <bdi dir="auto">{dirtyTab?.title || 'Background tab'}</bdi>:
          {/if}
          {#if dirtyConfirm.dirtyFieldCount > 0}
            Unsaved form input ({dirtyConfirm.dirtyFieldCount} {dirtyConfirm.dirtyFieldCount === 1 ? 'field' : 'fields'}) will be lost on reload.
          {:else}
            Unsaved form input will be lost on reload.
          {/if}
        </span>
      </div>
      <div class="dirty-actions">
        <button
          type="button"
          class="primary sm"
          disabled={dirtySwitching}
          onclick={() => void store.confirmDirtySwitch()}
        >Switch anyway</button>
        <button
          type="button"
          class="sm"
          disabled={dirtySwitching}
          onclick={() => store.cancelDirtySwitch()}
        >Cancel</button>
      </div>
    </div>
  {/if}

  {#if store.engineSwitchError}
    <div class="engine-error" role="alert" data-browser-engine-error>
      <TriangleAlert size={14} strokeWidth={1.85} />
      <span class="error-text" dir="auto">{store.engineSwitchError}</span>
      <button
        type="button"
        class="ghost sm icon close-btn"
        aria-label="Dismiss error"
        title="Dismiss"
        onclick={() => {
          store.engineSwitchError = null
          store.requestBoundsSync()
        }}
      >
        <X size={12} strokeWidth={1.85} />
      </button>
    </div>
  {/if}
</div>

<style>
  .engine-bar {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 6px 10px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
    min-inline-size: 0;
  }
  .engine-bar.compact {
    padding: 6px 8px;
  }

  .engine-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 6px 10px;
    min-inline-size: 0;
  }

  .engine-controls {
    flex: 1 1 280px;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px 10px;
  }

  .group-label {
    flex: none;
    font-size: var(--fs-11);
    font-weight: 600;
    color: var(--quiet);
    white-space: nowrap;
  }

  .segment-group {
    min-inline-size: 0;
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--surface);
  }

  .seg-btn {
    flex: none;
    min-block-size: 24px;
    padding: 2px 8px;
    gap: 5px;
    border-radius: 6px;
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .seg-btn[aria-pressed='true'] {
    background: var(--paper);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }

  .engine-uninstalled {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding-inline: 6px 2px;
    font-size: var(--fs-11);
    color: var(--muted);
    white-space: nowrap;
  }

  .install-btn {
    flex: none;
    min-block-size: 22px;
    padding: 1px 7px;
    gap: 4px;
    font-size: var(--fs-11);
  }

  .remember-check {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
    max-inline-size: 100%;
    font-size: var(--fs-12);
    color: var(--ink);
    cursor: default;
  }
  .remember-check input {
    flex: none;
    margin: 0;
  }
  .remember-text {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .bar-tail {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-inline-start: auto;
  }

  .bar-btn {
    flex: none;
    min-block-size: 26px;
    padding: 2px 8px;
    gap: 4px;
    font-size: var(--fs-12);
  }

  .settings-btn {
    color: var(--muted);
  }
  .settings-btn:hover:not(:disabled) {
    color: var(--ink);
  }

  .close-btn {
    flex: none;
    inline-size: 26px;
    min-block-size: 26px;
  }

  .engine-notice {
    margin: 0;
    font-size: var(--fs-11);
    line-height: 1.4;
    color: var(--muted);
  }

  .dirty-confirm {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
    padding: 7px 10px;
    border-radius: var(--r-control);
    background: var(--warning-tint);
    border: 1px solid color-mix(in srgb, var(--warning) 28%, transparent);
    color: var(--ink);
  }
  .dirty-copy {
    flex: 1 1 200px;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .dirty-copy :global(svg) {
    flex: none;
    color: var(--warning);
  }
  .dirty-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .engine-error {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 6px 8px 6px 10px;
    border-radius: var(--r-control);
    background: var(--danger-tint);
    color: var(--danger);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .engine-error :global(svg) {
    flex: none;
  }
  .error-text {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow-wrap: anywhere;
  }
</style>
