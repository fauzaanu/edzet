<script lang="ts">
  import { Globe, Maximize2, Monitor, Plus, RotateCw, Smartphone, Tablet, TriangleAlert } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { innerWidth } from 'svelte/reactivity/window'
  import type { BrowserViewportPreset, BrowserViewportRect } from '../api/browser'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  import BrowserBubbles from './BrowserBubbles.svelte'

  let { store = browserStore, compact = false, onswitchsurface }: {
    store?: BrowserStore
    compact?: boolean
    onswitchsurface?: () => void
  } = $props()

  const PRESET_METRICS: Partial<Record<BrowserViewportPreset, { label: string; width: number; height: number }>> = {
    mobile: { label: 'Mobile', width: 390, height: 844 },
    tablet: { label: 'Tablet', width: 768, height: 1024 },
    desktop: { label: 'Desktop', width: 1280, height: 800 },
  }

  let viewportWidth = $state(0)
  $effect(() => {
    if (compact) return
    // Closing Chat on a small screen should not put the tree back over the page.
    store.narrowWorkspace = viewportWidth < 800 || (innerWidth.current ?? Infinity) <= 1100
    return () => { store.narrowWorkspace = false }
  })

  let container: HTMLDivElement | undefined
  let nativeAnchor = $state<HTMLDivElement | undefined>()
  let rafId: number | null = null
  let pendingForce = false

  const activeTab = $derived(store.activeTab)
  const activePreset = $derived<BrowserViewportPreset>(activeTab?.viewportPreset ?? 'responsive')
  const emulatedPreset = $derived(
    activeTab && !activeTab.crashed && activePreset !== 'responsive'
      ? (PRESET_METRICS[activePreset] ?? null)
      : null,
  )
  const backdropUrl = $derived(store.overlaySuppressed ? store.viewportBackdropUrl : '')

  function measure(): BrowserViewportRect | null {
    const target = nativeAnchor ?? container
    if (!target) return null
    const rect = target.getBoundingClientRect()
    const chrome = Array.from(container?.querySelectorAll<HTMLElement>('[data-browser-cutout]') ?? [], el => {
      const box = el.getBoundingClientRect()
      return [box.left - rect.left, box.top - rect.top, box.width, box.height, Number(el.dataset.browserCutout)]
    })
    return {
      chrome,
      x: rect.left,
      y: rect.top,
      width: rect.width,
      height: rect.height,
      dpr: typeof window !== 'undefined' && window.devicePixelRatio > 0 ? window.devicePixelRatio : 1,
    }
  }

  function pushBounds(force = false) {
    const rect = measure()
    if (rect) void store.syncBounds(rect, { force })
  }

  function schedulePushBounds(force = false) {
    pendingForce = pendingForce || force
    if (typeof requestAnimationFrame === 'undefined') {
      const shouldForce = pendingForce
      pendingForce = false
      pushBounds(shouldForce)
      return
    }
    if (rafId !== null) return
    rafId = requestAnimationFrame(() => {
      rafId = null
      const shouldForce = pendingForce
      pendingForce = false
      pushBounds(shouldForce)
    })
  }

  onMount(() => {
    const initial = measure()
    const detach = store.attachViewport(initial ?? undefined)

    const observer = typeof ResizeObserver !== 'undefined'
      ? new ResizeObserver(() => schedulePushBounds(false))
      : null
    if (observer && container) {
      const targets = new Set<Element>([container])
      if (container.parentElement) targets.add(container.parentElement)
      const canvasWorkspace = container.closest('.canvas-workspace')
      if (canvasWorkspace) targets.add(canvasWorkspace)
      const workspace = container.closest('.workspace')
      if (workspace) targets.add(workspace)
      if (document.body) targets.add(document.body)
      if (document.documentElement) targets.add(document.documentElement)
      for (const el of targets) observer.observe(el)
    }

    const onWindowResize = () => schedulePushBounds(true)
    const onWindowScroll = () => schedulePushBounds(false)
    window.addEventListener('resize', onWindowResize)
    window.addEventListener('scroll', onWindowScroll, true)

    return () => {
      if (rafId !== null && typeof cancelAnimationFrame !== 'undefined') {
        cancelAnimationFrame(rafId)
        rafId = null
      }
      observer?.disconnect()
      window.removeEventListener('resize', onWindowResize)
      window.removeEventListener('scroll', onWindowScroll, true)
      detach()
    }
  })

  // Observe the inner native anchor directly when emulated framing toggles or resizes.
  $effect(() => {
    const anchor = nativeAnchor
    if (!anchor || typeof ResizeObserver === 'undefined') return
    const anchorObserver = new ResizeObserver(() => schedulePushBounds(false))
    anchorObserver.observe(anchor)
    return () => anchorObserver.disconnect()
  })

  // Re-measure after CSS layout settles whenever pane/tab/preset/panel/bar state changes.
  let prevTabId: string | null = null
  let prevPreset: BrowserViewportPreset | null = null
  let prevTick = 0
  let prevVisible = false
  let prevLayoutKey = ''
  $effect(() => {
    void store.sidePaneWidth
    void store.trailPanelWidth
    void store.commentsPanelWidth
    void store.surfaceMode
    const layoutKey = `${store.findOpen ? 1 : 0}:${store.workspaceTrailOpen ? 1 : 0}:${store.sidePaneTrailOpen ? 1 : 0}:${store.commentsPanelOpen ? 1 : 0}:${store.activeToolbarBar ?? ''}`
    const visible = store.viewportVisible
    const tabId = store.activeTabId
    const preset = activePreset
    const tick = store.boundsSyncTick
    void nativeAnchor

    const shouldForce =
      tabId !== prevTabId ||
      preset !== prevPreset ||
      tick !== prevTick ||
      layoutKey !== prevLayoutKey ||
      (visible && !prevVisible)
    prevTabId = tabId
    prevPreset = preset
    prevTick = tick
    prevVisible = visible
    prevLayoutKey = layoutKey
    schedulePushBounds(shouldForce)
  })
</script>

<div
  bind:this={container}
  bind:clientWidth={viewportWidth}
  class="browser-viewport"
  class:emulated={Boolean(emulatedPreset)}
  data-viewport-active={store.viewportVisible ? 'true' : 'false'}
  data-viewport-preset={activePreset}
>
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
  {:else if emulatedPreset}
    <div class="emulation-bar" role="status" aria-live="polite">
      <span class="emulation-meta">
        {#if activePreset === 'mobile'}
          <Smartphone size={12} strokeWidth={1.75} />
        {:else if activePreset === 'tablet'}
          <Tablet size={12} strokeWidth={1.75} />
        {:else}
          <Monitor size={12} strokeWidth={1.75} />
        {/if}
        <span class="emulation-label">{emulatedPreset.label}</span>
        <span class="emulation-dims">{emulatedPreset.width} × {emulatedPreset.height}</span>
      </span>
      <button
        type="button"
        class="ghost sm emulation-reset"
        title="Switch back to Responsive viewport"
        onclick={() => void store.setViewport('responsive')}
      >
        <Maximize2 size={12} strokeWidth={1.75} />Responsive
      </button>
    </div>
    <div class="emulation-stage">
      <div
        class="device-frame"
        style:--preset-width={`${emulatedPreset.width}px`}
        style:--preset-height={`${emulatedPreset.height}px`}
      >
        <!-- Native Chromium subview is positioned over this inner anchor via syncBounds. -->
        <div bind:this={nativeAnchor} class="native-placeholder" aria-hidden="true">
          {#if backdropUrl}
            <img class="viewport-backdrop" src={backdropUrl} alt="" aria-hidden="true" />
          {/if}
        </div>
      </div>
    </div>
  {:else}
    <!-- Native Chromium subview is positioned over this anchor container via syncBounds. -->
    <div bind:this={nativeAnchor} class="native-placeholder" aria-hidden="true">
      {#if backdropUrl}
        <img class="viewport-backdrop" src={backdropUrl} alt="" aria-hidden="true" />
      {/if}
    </div>
  {/if}
  {#if compact || !store.narrowWorkspace || store.workspaceTrailOpen}
    {#key store.activeFile?.id}
      <BrowserBubbles {store} {compact} {onswitchsurface} onchange={() => schedulePushBounds()} />
    {/key}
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
  .browser-viewport.emulated {
    flex-direction: column;
    background: var(--frame);
  }

  .emulation-bar {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-block-size: 28px;
    padding: 2px 8px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
    color: var(--muted);
    font-size: var(--fs-11);
  }
  .emulation-meta {
    min-inline-size: 0;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    overflow: hidden;
  }
  .emulation-label {
    font-weight: 600;
    color: var(--ink);
    white-space: nowrap;
  }
  .emulation-dims {
    color: var(--quiet);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .emulation-reset {
    flex: none;
    min-block-size: 22px;
    padding: 0 7px;
    font-size: var(--fs-11);
  }

  .emulation-stage {
    flex: 1 1 auto;
    min-block-size: 0;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 6px;
    overflow: hidden;
  }

  .device-frame {
    inline-size: min(calc(var(--preset-width) + 2px), 100%);
    block-size: min(calc(var(--preset-height) + 2px), 100%);
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    background: var(--paper);
    border: 1px solid var(--bezel);
    box-shadow: var(--paper-shadow);
    overflow: hidden;
  }

  .native-placeholder {
    position: relative;
    flex: 1 1 auto;
    min-block-size: 0;
    min-inline-size: 0;
    overflow: hidden;
  }

  .viewport-backdrop {
    position: absolute;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    object-fit: cover;
    object-position: top left;
    pointer-events: none;
    user-select: none;
    display: block;
  }

  .viewport-notice {
    flex: 1 1 auto;
    display: grid;
    place-items: center;
    padding: 20px;
    background: var(--frame);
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
