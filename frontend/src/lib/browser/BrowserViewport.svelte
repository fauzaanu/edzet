<script lang="ts">
  import { Button } from '../ui'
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
  let transitionEndTimer: ReturnType<typeof setTimeout> | null = null
  let resizeSettleTimer: ReturnType<typeof setTimeout> | null = null
  const activeTransitions = new Map<Element, Set<string>>()
  const observedLayoutEls = new Set<Element>()

  type ClipAncestor = { el: Element; clipsX: boolean; clipsY: boolean }
  let clipCacheTarget: Element | null = null
  let clipAncestors: ClipAncestor[] | null = null

  const LAYOUT_TRANSITION_PROPS = new Set([
    'all',
    'width',
    'min-width',
    'max-width',
    'inline-size',
    'min-inline-size',
    'max-inline-size',
    'height',
    'min-height',
    'max-height',
    'block-size',
    'min-block-size',
    'max-block-size',
    'flex',
    'flex-basis',
    'flex-grow',
    'flex-shrink',
    'transform',
    'translate',
    'left',
    'right',
    'top',
    'bottom',
    'inset',
    'inset-inline',
    'inset-inline-start',
    'inset-inline-end',
    'inset-block',
    'inset-block-start',
    'inset-block-end',
    'margin',
    'margin-left',
    'margin-right',
    'margin-top',
    'margin-bottom',
    'padding',
    'padding-left',
    'padding-right',
    'padding-top',
    'padding-bottom',
    'grid-template-columns',
    'grid-template-rows',
  ])

  const activeTab = $derived(store.activeTab)
  const activePreset = $derived(store.activeViewportPreset)
  const emulatedPreset = $derived(
    activeTab && !activeTab.crashed && activePreset !== 'responsive'
      ? (PRESET_METRICS[activePreset] ?? null)
      : null,
  )
  const backdropUrl = $derived(store.viewportBackdropUrl)

  function invalidateClipAncestors() {
    clipAncestors = null
    clipCacheTarget = null
  }

  function getClipAncestors(target: Element): ClipAncestor[] {
    if (clipAncestors !== null && clipCacheTarget === target) {
      return clipAncestors
    }
    const result: ClipAncestor[] = []
    if (typeof getComputedStyle === 'function') {
      for (let el = target.parentElement; el; el = el.parentElement) {
        const style = getComputedStyle(el)
        const ox = style.overflowX
        const oy = style.overflowY
        const clipsX = ox === 'hidden' || ox === 'clip' || ox === 'scroll' || ox === 'auto'
        const clipsY = oy === 'hidden' || oy === 'clip' || oy === 'scroll' || oy === 'auto'
        if (clipsX || clipsY) {
          result.push({ el, clipsX, clipsY })
        }
      }
    }
    clipCacheTarget = target
    clipAncestors = result
    return result
  }

  function measure(): BrowserViewportRect | null {
    const target = nativeAnchor ?? container
    if (!target) return null
    const rect = target.getBoundingClientRect()

    let left = rect.left
    let top = rect.top
    let right = rect.right
    let bottom = rect.bottom

    // Clip against every scroll/overflow-clipping ancestor so the native
    // WebContentsView never overlaps sibling sidebars (e.g. Chat or left dock)
    // when `.workspace-scroll` overflows or scrolls horizontally.
    for (const ancestor of getClipAncestors(target)) {
      const box = ancestor.el.getBoundingClientRect()
      if (ancestor.clipsX) {
        left = Math.max(left, box.left)
        right = Math.min(right, box.right)
      }
      if (ancestor.clipsY) {
        top = Math.max(top, box.top)
        bottom = Math.min(bottom, box.bottom)
      }
    }

    if (typeof window !== 'undefined') {
      if (window.innerWidth > 0) {
        left = Math.max(left, 0)
        right = Math.min(right, window.innerWidth)
      }
      if (window.innerHeight > 0) {
        top = Math.max(top, 0)
        bottom = Math.min(bottom, window.innerHeight)
      }
    }

    // Snap fractional DOMRect edges inward so the native view never bleeds 1px
    // across adjacent toolbar or sidebar borders.
    const x = Math.max(0, Math.ceil(left - 0.05))
    const y = Math.max(0, Math.ceil(top - 0.05))
    const width = Math.max(0, Math.floor(right + 0.05) - x)
    const height = Math.max(0, Math.floor(bottom + 0.05) - y)
    const clippedRight = x + width
    const clippedBottom = y + height

    const cutoutRoot = typeof document !== 'undefined' && container?.isConnected ? document : container
    const chrome: number[][] = []
    if (width > 0 && height > 0) {
      for (const el of cutoutRoot?.querySelectorAll<HTMLElement>('[data-browser-cutout], .plugin-toast') ?? []) {
        const box = el.getBoundingClientRect()
        if (box.width <= 0 || box.height <= 0) continue
        if (box.right <= x || box.left >= clippedRight || box.bottom <= y || box.top >= clippedBottom) continue
        const parsed = el.dataset.browserCutout !== undefined ? Number(el.dataset.browserCutout) : 12
        chrome.push([
          box.left - x,
          box.top - y,
          box.width,
          box.height,
          Number.isFinite(parsed) ? parsed : 0,
        ])
      }
    }
    return {
      chrome,
      x,
      y,
      width,
      height,
      dpr: typeof window !== 'undefined' && window.devicePixelRatio > 0 ? window.devicePixelRatio : 1,
    }
  }

  function pushBounds() {
    const rect = measure()
    if (rect) void store.syncBounds(rect)
  }

  function runFrameMeasure() {
    rafId = null
    pushBounds()
    if (activeTransitions.size > 0 && store.viewportVisible && typeof requestAnimationFrame !== 'undefined') {
      rafId = requestAnimationFrame(runFrameMeasure)
    }
  }

  function schedulePushBounds() {
    if (typeof requestAnimationFrame === 'undefined') return pushBounds()
    if (rafId !== null) return
    rafId = requestAnimationFrame(runFrameMeasure)
  }

  function scheduleResizeSettle() {
    invalidateClipAncestors()
    schedulePushBounds()
    if (resizeSettleTimer !== null) clearTimeout(resizeSettleTimer)
    // macOS maximize/unmaximize/fullscreen transitions can settle a frame or two
    // after the last window resize event; re-measure to guarantee final-frame sync.
    resizeSettleTimer = setTimeout(() => {
      resizeSettleTimer = null
      invalidateClipAncestors()
      schedulePushBounds()
    }, 120)
  }

  function stopTransitionTracking() {
    activeTransitions.clear()
    if (transitionEndTimer !== null) {
      clearTimeout(transitionEndTimer)
      transitionEndTimer = null
    }
  }

  function affectsViewportLayout(target: EventTarget | null): target is Element {
    if (!(target instanceof Element)) return false
    if (observedLayoutEls.has(target)) return true
    if (target === nativeAnchor || (container && container.contains(target))) return true
    if (target.matches('[data-browser-cutout], .plugin-toast') || target.closest('[data-browser-cutout], .plugin-toast')) {
      return true
    }
    const parent = target.parentElement
    if (parent && parent.matches('.workspace, .workspace-region, .canvas-stage, .canvas-workspace, .dock-slot, .dock-column, .edge-host, .edge-host-row, .edge-host-cell, .left-extra-slot, .detached-shell')) {
      return true
    }
    return false
  }

  function onLayoutTransitionRun(event: TransitionEvent) {
    if (!store.viewportVisible || !LAYOUT_TRANSITION_PROPS.has(event.propertyName)) return
    if (!affectsViewportLayout(event.target)) return
    let props = activeTransitions.get(event.target)
    if (!props) {
      props = new Set()
      activeTransitions.set(event.target, props)
    }
    props.add(event.propertyName)
    schedulePushBounds()
    if (transitionEndTimer !== null) clearTimeout(transitionEndTimer)
    // Safety cap so a cancelled/unmounted element never leaves the rAF loop spinning.
    transitionEndTimer = setTimeout(() => {
      stopTransitionTracking()
      schedulePushBounds()
    }, 600)
  }

  function onLayoutTransitionDone(event: TransitionEvent) {
    if (!LAYOUT_TRANSITION_PROPS.has(event.propertyName)) return
    const target = event.target instanceof Element ? event.target : null
    if (target) {
      const props = activeTransitions.get(target)
      if (!props) return
      props.delete(event.propertyName)
      if (props.size === 0) activeTransitions.delete(target)
    }
    if (activeTransitions.size === 0) {
      stopTransitionTracking()
    }
    schedulePushBounds()
  }

  onMount(() => {
    if (container) {
      const initialWidth = Math.round(container.getBoundingClientRect().width)
      if (initialWidth !== viewportWidth) viewportWidth = initialWidth
    }
    const initial = measure()
    const detach = store.attachViewport(initial ?? undefined)

    observedLayoutEls.clear()
    const observer = typeof ResizeObserver !== 'undefined'
      ? new ResizeObserver(entries => {
          for (const entry of entries) {
            if (entry.target === container) {
              const nextWidth = Math.round(entry.contentRect.width)
              if (nextWidth !== viewportWidth) viewportWidth = nextWidth
            }
          }
          schedulePushBounds()
        })
      : null

    const observeEl = (el: Element | null | undefined) => {
      if (!observer || !el || observedLayoutEls.has(el)) return
      observedLayoutEls.add(el)
      observer.observe(el)
    }

    const observeLayoutTree = () => {
      if (!observer || !container) return
      // Observe every ancestor up to <html> so shifts from sidebars, banners,
      // or scroll containers always trigger a re-measure.
      for (let el: Element | null = container; el; el = el.parentElement) {
        observeEl(el)
      }
      const workspace = container.closest('.workspace')
      const region = container.closest('.workspace-region')
      const stage = container.closest('.canvas-stage')
      const canvasWorkspace = container.closest('.canvas-workspace')
      for (const root of [workspace, region, stage, canvasWorkspace]) {
        if (!root) continue
        observeEl(root)
        for (const child of root.children) {
          observeEl(child)
          // `.dock-slot` uses `display: contents`; observe its direct panel child too.
          if (child.classList.contains('dock-slot') || child.classList.contains('dock-column')) {
            for (const grandChild of child.children) observeEl(grandChild)
          }
        }
      }
      if (document.body) observeEl(document.body)
      if (document.documentElement) observeEl(document.documentElement)
    }

    observeLayoutTree()

    // Watch `.workspace` and `.workspace-region` for dynamically mounted/toggled
    // docks, chat sidebar, recorder sidebar, or agent indicator banners.
    const mutationObserver = typeof MutationObserver !== 'undefined'
      ? new MutationObserver(() => {
          invalidateClipAncestors()
          observeLayoutTree()
          schedulePushBounds()
        })
      : null
    if (mutationObserver && container) {
      const region = container.closest('.workspace-region')
      const workspace = container.closest('.workspace')
      const stage = container.closest('.canvas-stage')
      const canvasWorkspace = container.closest('.canvas-workspace')
      for (const root of new Set([region, workspace, stage, canvasWorkspace].filter(Boolean) as Element[])) {
        mutationObserver.observe(root, {
          childList: true,
          attributes: true,
          attributeFilter: ['class', 'style', 'hidden'],
        })
      }
    }

    const transitionHost = container?.closest('.workspace-region') ?? document
    const onAnimationEnd = () => schedulePushBounds()
    const onVisibilityChange = () => {
      if (!document.hidden) schedulePushBounds()
    }

    window.addEventListener('resize', scheduleResizeSettle)
    window.addEventListener('scroll', schedulePushBounds, { capture: true, passive: true })
    window.addEventListener('focus', schedulePushBounds)
    document.addEventListener('visibilitychange', onVisibilityChange)
    transitionHost.addEventListener('transitionrun', onLayoutTransitionRun as EventListener, true)
    transitionHost.addEventListener('transitionend', onLayoutTransitionDone as EventListener, true)
    transitionHost.addEventListener('transitioncancel', onLayoutTransitionDone as EventListener, true)
    transitionHost.addEventListener('animationend', onAnimationEnd, true)
    window.visualViewport?.addEventListener('resize', scheduleResizeSettle)
    window.visualViewport?.addEventListener('scroll', schedulePushBounds)

    return () => {
      if (rafId !== null && typeof cancelAnimationFrame !== 'undefined') {
        cancelAnimationFrame(rafId)
        rafId = null
      }
      if (resizeSettleTimer !== null) {
        clearTimeout(resizeSettleTimer)
        resizeSettleTimer = null
      }
      stopTransitionTracking()
      invalidateClipAncestors()
      observedLayoutEls.clear()
      observer?.disconnect()
      mutationObserver?.disconnect()
      window.removeEventListener('resize', scheduleResizeSettle)
      window.removeEventListener('scroll', schedulePushBounds, true)
      window.removeEventListener('focus', schedulePushBounds)
      document.removeEventListener('visibilitychange', onVisibilityChange)
      transitionHost.removeEventListener('transitionrun', onLayoutTransitionRun as EventListener, true)
      transitionHost.removeEventListener('transitionend', onLayoutTransitionDone as EventListener, true)
      transitionHost.removeEventListener('transitioncancel', onLayoutTransitionDone as EventListener, true)
      transitionHost.removeEventListener('animationend', onAnimationEnd, true)
      window.visualViewport?.removeEventListener('resize', scheduleResizeSettle)
      window.visualViewport?.removeEventListener('scroll', schedulePushBounds)
      detach()
    }
  })

  // Observe the inner native anchor directly when emulated framing toggles or resizes.
  $effect(() => {
    const anchor = nativeAnchor
    invalidateClipAncestors()
    if (!anchor || typeof ResizeObserver === 'undefined') return
    const anchorObserver = new ResizeObserver(schedulePushBounds)
    anchorObserver.observe(anchor)
    return () => anchorObserver.disconnect()
  })

  // Re-measure after CSS layout settles whenever pane/tab/preset/panel/bar state changes.
  $effect(() => {
    void [store.sidePaneWidth, store.trailPanelWidth, store.commentsPanelWidth, store.surfaceMode,
      store.findOpen, store.workspaceTrailOpen, store.sidePaneTrailOpen, store.commentsPanelOpen,
      store.activeToolbarBar, store.viewportVisible, store.activeTabId, store.viewportPreset, activePreset,
      store.boundsSyncTick, nativeAnchor]
    schedulePushBounds()
  })
</script>

<div
  bind:this={container}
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
          <Button variant="primary" size="sm" onclick={() => void store.reload(false, activeTab.id)}>
            <RotateCw size={14} strokeWidth={1.75} />Reload Tab
          </Button>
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
          <Button variant="primary" size="sm" onclick={() => void store.openTab()}>
            <Plus size={14} strokeWidth={1.75} />New Tab
          </Button>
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
        <span class="emulation-dims" title={`Maximum frame · ${emulatedPreset.width} × ${emulatedPreset.height}`}>· {emulatedPreset.width}px</span>
      </span>
      <Button
        variant="ghost" size="sm" class="emulation-reset"
        title="Restore Responsive desktop viewport" aria-label="Restore desktop viewport"
        onclick={() => void store.setViewportPreset('desktop')}
      >
        <Maximize2 size={12} strokeWidth={1.75} /><span>Desktop</span>
      </Button>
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
  {#if compact || store.workspaceTrailOpen || (!emulatedPreset && !store.narrowWorkspace)}
    {#key store.activeFile?.id}
      <BrowserBubbles {store} {compact} {onswitchsurface} onchange={schedulePushBounds} />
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
    --caption-height: 34px;
    container-type: inline-size;
    background: linear-gradient(var(--surface), var(--chrome));
  }

  .emulation-bar {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    block-size: var(--caption-height);
    padding-inline: 12px 8px;
    background: var(--surface);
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
    color: var(--muted);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .emulation-bar :global(.emulation-reset) {
    flex: none;
    min-block-size: 24px;
    padding: 0 7px;
    font-size: var(--fs-11);
  }

  @container (max-width: 246px) {
    .emulation-bar :global(.emulation-reset span) { display: none; }
  }
  @container (max-width: 180px) {
    .emulation-dims { display: none; }
  }

  .emulation-stage {
    flex: 1 1 auto;
    min-block-size: 0;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    padding-block: 14px;
    overflow: hidden;
  }

  .device-frame {
    /* Native bounds round both edges inward. Center on whole pixels even in an odd-width pane. */
    margin-inline-start: max(0px, round(down, (100% - var(--preset-width)) / 2, 1px));
    inline-size: min(var(--preset-width), 100%);
    block-size: min(var(--preset-height), 100%);
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    position: relative;
  }
  /* Keep the bezel outside the native bounds, including at exactly the preset width. */
  .device-frame::before {
    content: '';
    position: absolute;
    inset: -4px;
    border: 1px solid var(--chrome-bezel);
    border-radius: var(--r-chip);
    background: linear-gradient(120deg, var(--chrome-glint), var(--chrome-bezel), var(--chrome-glint));
    box-shadow: var(--paper-shadow);
  }
  .device-frame .native-placeholder { background: var(--paper); }
  .emulated :global(.bubble-layer) {
    inset-block-start: var(--caption-height);
  }
  @media (forced-colors: active) {
    .device-frame::before { border-color: CanvasText; }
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
    border-radius: var(--r-control);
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
