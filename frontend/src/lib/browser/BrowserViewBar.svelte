<script lang="ts">
  import {
    Maximize2,
    Monitor,
    Moon,
    Settings,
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
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let {
    store = browserStore,
    compact = false,
  }: {
    store?: BrowserStore
    compact?: boolean
  } = $props()

  const activeTab = $derived(store.activeTab)
  const zoomPercent = $derived(Math.round((activeTab?.zoomFactor ?? store.settings.defaultZoom ?? 1) * 100))
  const activeAppearance = $derived<BrowserAppearance>(
    activeTab?.appearance ?? store.settings.defaultAppearance ?? 'system',
  )
  const activeViewport = $derived<BrowserViewportPreset>(
    activeTab?.viewportPreset ?? store.settings.defaultViewportPreset ?? 'responsive',
  )

  const appearanceChoices: readonly { id: BrowserAppearance; label: string }[] = [
    { id: 'system', label: 'System' },
    { id: 'light', label: 'Light' },
    { id: 'dark', label: 'Dark' },
  ]

  const viewportChoices: readonly { id: BrowserViewportPreset; label: string }[] = [
    { id: 'responsive', label: 'Responsive' },
    { id: 'mobile', label: 'Mobile' },
    { id: 'tablet', label: 'Tablet' },
    { id: 'desktop', label: 'Desktop' },
  ]

  function handleOpenSettings() {
    store.closeToolbarBar()
    store.openSettings()
  }
</script>

<div
  class="option-bar view-bar"
  class:compact
  role="region"
  aria-label="View options"
  data-browser-view-bar
>
  <div class="bar-groups">
    <div class="bar-group" role="group" aria-label="Zoom">
      <span class="group-label">Zoom</span>
      <div class="segment-group">
        <button
          type="button"
          class="ghost sm icon seg-icon"
          disabled={!activeTab || (activeTab.zoomFactor ?? 1) <= MIN_BROWSER_ZOOM}
          aria-label="Zoom out"
          title="Zoom out (Cmd/Ctrl+-)"
          onclick={() => void store.zoomOut()}
        >
          <ZoomOut size={13} strokeWidth={1.8} />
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
          class="ghost sm icon seg-icon"
          disabled={!activeTab || (activeTab.zoomFactor ?? 1) >= MAX_BROWSER_ZOOM}
          aria-label="Zoom in"
          title="Zoom in (Cmd/Ctrl++)"
          onclick={() => void store.zoomIn()}
        >
          <ZoomIn size={13} strokeWidth={1.8} />
        </button>
      </div>
    </div>

    <div class="bar-group" role="group" aria-label="Page appearance">
      <span class="group-label">Appearance</span>
      <div class="segment-group">
        {#each appearanceChoices as choice (choice.id)}
          <button
            type="button"
            class="ghost sm seg-btn"
            disabled={!activeTab}
            title={choice.label}
            aria-label={choice.label}
            aria-pressed={activeAppearance === choice.id}
            onclick={() => void store.setAppearance(choice.id)}
          >
            {#if choice.id === 'light'}
              <Sun size={12} strokeWidth={1.8} />
            {:else if choice.id === 'dark'}
              <Moon size={12} strokeWidth={1.8} />
            {:else}
              <Monitor size={12} strokeWidth={1.8} />
            {/if}
            <span>{choice.label}</span>
          </button>
        {/each}
      </div>
    </div>

    <div class="bar-group" role="group" aria-label="Viewport preset">
      <span class="group-label">Viewport</span>
      <div class="segment-group">
        {#each viewportChoices as preset (preset.id)}
          <button
            type="button"
            class="ghost sm seg-btn"
            disabled={!activeTab}
            title={preset.label}
            aria-label={preset.label}
            aria-pressed={activeViewport === preset.id}
            onclick={() => void store.setViewport(preset.id)}
          >
            {#if preset.id === 'desktop'}
              <Monitor size={12} strokeWidth={1.8} />
            {:else if preset.id === 'tablet'}
              <Tablet size={12} strokeWidth={1.8} />
            {:else if preset.id === 'mobile'}
              <Smartphone size={12} strokeWidth={1.8} />
            {:else}
              <Maximize2 size={12} strokeWidth={1.8} />
            {/if}
            <span>{preset.label}</span>
          </button>
        {/each}
      </div>
    </div>
  </div>

  <div class="bar-tail">
    <button
      type="button"
      class="ghost sm icon tail-btn"
      aria-label="Browser settings"
      title="Browser settings"
      onclick={handleOpenSettings}
    >
      <Settings size={13} strokeWidth={1.75} />
    </button>
    <button
      type="button"
      class="ghost sm icon tail-btn"
      aria-label="Close view options bar"
      title="Close (Escape)"
      onclick={() => store.closeToolbarBar()}
    >
      <X size={13} strokeWidth={1.85} />
    </button>
  </div>
</div>

<style>
  .view-bar {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-block-size: 36px;
    padding: 4px 10px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
    min-inline-size: 0;
  }
  .view-bar.compact {
    align-items: flex-start;
    padding: 5px 8px;
    gap: 6px;
  }

  .bar-groups {
    container-type: inline-size;
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px 12px;
  }

  .bar-group {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-inline-size: 100%;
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

  .seg-icon {
    flex: none;
    inline-size: 24px;
    min-block-size: 22px;
    padding: 0;
    border-radius: 5px;
  }

  .zoom-reset {
    flex: none;
    min-block-size: 22px;
    min-inline-size: 42px;
    padding: 0 6px;
    border-radius: 5px;
    font-size: var(--fs-11);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: var(--ink);
  }

  .seg-btn {
    flex: none;
    min-block-size: 22px;
    padding: 1px 7px;
    gap: 4px;
    border-radius: 5px;
    font-size: var(--fs-11);
    color: var(--muted);
  }
  .seg-btn[aria-pressed='true'] {
    background: var(--paper);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }

  .bar-tail {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }

  .tail-btn {
    flex: none;
    inline-size: 26px;
    min-block-size: 26px;
    color: var(--muted);
  }
  .tail-btn:hover:not(:disabled) {
    color: var(--ink);
  }
  @container (max-width: 385px) {
    .seg-btn span {
      display: none;
    }
    .bar-group {
      inline-size: 100%;
      justify-content: space-between;
    }
    .segment-group .seg-btn {
      padding-inline: 6px;
    }
  }
</style>
