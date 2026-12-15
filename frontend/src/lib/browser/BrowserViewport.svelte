<script lang="ts">
  import { Globe, Layers, Plus, RotateCw, TriangleAlert } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import type { BrowserViewportRect } from '../api/browser'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let { store = browserStore }: { store?: BrowserStore } = $props()

  let container: HTMLDivElement | undefined

  function measure(): BrowserViewportRect | null {
    if (!container) return null
    const rect = container.getBoundingClientRect()
    return {
      x: rect.left,
      y: rect.top,
      width: rect.width,
      height: rect.height,
      dpr: typeof window !== 'undefined' && window.devicePixelRatio > 0 ? window.devicePixelRatio : 1,
    }
  }

  function pushBounds() {
    const rect = measure()
    if (rect) void store.syncBounds(rect)
  }

  onMount(() => {
    const initial = measure()
    void store.attachViewport(initial ?? undefined)

    const observer = typeof ResizeObserver !== 'undefined'
      ? new ResizeObserver(() => pushBounds())
      : null
    if (observer && container) observer.observe(container)

    const onWindowChange = () => pushBounds()
    window.addEventListener('resize', onWindowChange)
    window.addEventListener('scroll', onWindowChange, true)

    return () => {
      observer?.disconnect()
      window.removeEventListener('resize', onWindowChange)
      window.removeEventListener('scroll', onWindowChange, true)
      void store.detachViewport()
    }
  })

  const activeTab = $derived(store.activeTab)
</script>

<div bind:this={container} class="browser-viewport" data-viewport-active={store.viewportVisible ? 'true' : 'false'}>
  {#if activeTab?.crashed}
    <div class="viewport-notice" role="alert">
      <div class="notice-card">
        <span class="notice-icon danger" aria-hidden="true">
          <TriangleAlert size={20} strokeWidth={1.75} />
        </span>
        <h3>This page stopped responding</h3>
        <p dir="auto">
          {activeTab.crashReason || 'The browser renderer exited unexpectedly. Reloading the tab will start a fresh process.'}
        </p>
        <div class="notice-actions">
          <button type="button" class="primary sm" onclick={() => void store.reload(false, activeTab.id)}>
            <RotateCw size={14} strokeWidth={1.75} />Reload Tab
          </button>
        </div>
      </div>
    </div>
  {:else if store.overlaySuppressed}
    <div class="viewport-notice paused" role="status" aria-live="polite">
      <div class="notice-card compact">
        <span class="notice-icon muted" aria-hidden="true">
          <Layers size={18} strokeWidth={1.75} />
        </span>
        <p>Browser view paused while an Edzet menu or dialog is open.</p>
      </div>
    </div>
  {:else if !activeTab}
    <div class="viewport-notice">
      <div class="notice-card compact">
        <span class="notice-icon muted" aria-hidden="true">
          <Globe size={18} strokeWidth={1.75} />
        </span>
        <h3>No open tab</h3>
        <p>Open a tab to browse pages inside Edzet.</p>
        <div class="notice-actions">
          <button type="button" class="primary sm" onclick={() => void store.openTab()}>
            <Plus size={14} strokeWidth={1.75} />New Tab
          </button>
        </div>
      </div>
    </div>
  {:else}
    <!-- Native Chromium subview is positioned over this anchor container via syncBounds. -->
    <div class="native-placeholder" aria-hidden="true"></div>
  {/if}
</div>

<style>
  .browser-viewport {
    position: relative;
    flex: 1 1 auto;
    min-block-size: 0;
    min-inline-size: 0;
    display: flex;
    background: var(--paper);
    overflow: hidden;
  }

  .native-placeholder {
    flex: 1 1 auto;
    min-block-size: 0;
    min-inline-size: 0;
  }

  .viewport-notice {
    flex: 1 1 auto;
    display: grid;
    place-items: center;
    padding: 20px;
    background: var(--frame);
  }
  .viewport-notice.paused {
    background: color-mix(in srgb, var(--chrome) 88%, var(--frame));
  }

  .notice-card {
    inline-size: min(380px, 100%);
    display: grid;
    justify-items: center;
    gap: 10px;
    padding: 22px 20px;
    text-align: center;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--paper-shadow);
  }
  .notice-card.compact {
    padding: 16px 18px;
    gap: 8px;
  }

  .notice-icon {
    inline-size: 36px;
    block-size: 36px;
    display: grid;
    place-items: center;
    border-radius: 10px;
  }
  .notice-icon.danger {
    background: var(--danger-tint);
    color: var(--danger);
  }
  .notice-icon.muted {
    background: var(--surface);
    color: var(--muted);
  }

  .notice-card h3 {
    margin: 0;
    font-size: var(--fs-15);
    font-weight: 600;
    color: var(--ink);
  }
  .notice-card p {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-13);
    line-height: 1.5;
  }
  .notice-actions {
    margin-block-start: 4px;
    display: flex;
    justify-content: center;
    gap: 8px;
  }
</style>
