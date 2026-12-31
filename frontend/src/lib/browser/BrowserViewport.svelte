<script module lang="ts">
  import type { BrowserViewportRect } from '../api/browser'

  export const BROWSER_CUTOUT_SELECTOR = '[data-browser-cutout], .plugin-toast'
  export const GO_BOUNDS_SYNC_DEBOUNCE_MS = 150

  export interface CutoutElementLike {
    isConnected?: boolean
    childElementCount?: number
    matches?(selector: string): boolean
    contains?(node: Node | null): boolean
    querySelectorAll?(selector: string): Iterable<CutoutElementLike>
  }

  export interface CutoutTracker {
    readonly count: number
    syncFromRoot: () => void
    handleMutations: (mutations: readonly {
      type?: string
      target?: unknown
      addedNodes?: Iterable<unknown>
      removedNodes?: Iterable<unknown>
    }[]) => boolean
    getConnectedCutouts: <T extends CutoutElementLike = HTMLElement>() => readonly T[]
    clear: () => void
  }

  const EMPTY_CUTOUTS: readonly never[] = Object.freeze([])

  function isElementLike(node: unknown): node is CutoutElementLike {
    return Boolean(node && typeof node === 'object' && typeof (node as CutoutElementLike).matches === 'function')
  }

  export function createCutoutTracker(
    getRoot: () => CutoutElementLike | null | undefined,
  ): CutoutTracker {
    const cutouts = new Set<CutoutElementLike>()

    const addSubtree = (node: unknown): boolean => {
      if (!isElementLike(node)) return false
      let changed = false
      if (node.matches?.(BROWSER_CUTOUT_SELECTOR)) {
        if (!cutouts.has(node)) {
          cutouts.add(node)
          changed = true
        }
      }
      if ((node.childElementCount ?? 0) > 0 && typeof node.querySelectorAll === 'function') {
        for (const el of node.querySelectorAll(BROWSER_CUTOUT_SELECTOR)) {
          if (!cutouts.has(el)) {
            cutouts.add(el)
            changed = true
          }
        }
      }
      return changed
    }

    const removeSubtree = (node: unknown): boolean => {
      if (cutouts.size === 0 || !isElementLike(node)) return false
      let changed = false
      if (cutouts.delete(node)) {
        changed = true
      }
      if (cutouts.size > 0 && (node.childElementCount ?? 0) > 0 && typeof node.contains === 'function') {
        for (const tracked of Array.from(cutouts)) {
          if (node.contains(tracked as unknown as Node)) {
            cutouts.delete(tracked)
            changed = true
          }
        }
      }
      return changed
    }

    return {
      get count(): number {
        return cutouts.size
      },
      syncFromRoot(): void {
        cutouts.clear()
        const root = getRoot()
        if (!root || typeof root.querySelectorAll !== 'function') return
        if (typeof root.matches === 'function' && root.matches(BROWSER_CUTOUT_SELECTOR)) {
          cutouts.add(root)
        }
        for (const el of root.querySelectorAll(BROWSER_CUTOUT_SELECTOR)) {
          cutouts.add(el)
        }
      },
      handleMutations(mutations): boolean {
        let changed = false
        for (const m of mutations) {
          if (m.type === 'attributes') {
            const target = m.target
            if (!isElementLike(target)) continue
            if (target.matches?.(BROWSER_CUTOUT_SELECTOR)) {
              if (!cutouts.has(target)) {
                cutouts.add(target)
                changed = true
              }
            } else if (cutouts.delete(target)) {
              changed = true
            }
          } else if (m.type === 'childList') {
            if (m.addedNodes) {
              for (const node of m.addedNodes) {
                if (addSubtree(node)) changed = true
              }
            }
            if (m.removedNodes && cutouts.size > 0) {
              for (const node of m.removedNodes) {
                if (removeSubtree(node)) changed = true
              }
            }
          }
        }
        return changed
      },
      getConnectedCutouts<T extends CutoutElementLike = HTMLElement>(): readonly T[] {
        if (cutouts.size === 0) return EMPTY_CUTOUTS
        const out: T[] = []
        for (const el of Array.from(cutouts)) {
          if (el.isConnected === false) {
            cutouts.delete(el)
            continue
          }
          out.push(el as T)
        }
        return out
      },
      clear(): void {
        cutouts.clear()
      },
    }
  }

  export function isRelevantBrowserScrollTarget(
    target: unknown,
    anchor: unknown,
    cutouts: readonly CutoutElementLike[],
    env: {
      window?: unknown
      document?: unknown
      documentElement?: unknown
      body?: unknown
    } = {},
  ): boolean {
    if (!target) return false
    if (
      target === env.window ||
      target === env.document ||
      target === env.documentElement ||
      target === env.body
    ) {
      return true
    }
    const container = target as { contains?: (node: unknown) => boolean }
    if (typeof container.contains !== 'function') return false
    if (anchor && (target === anchor || container.contains(anchor))) {
      return true
    }
    for (const cutout of cutouts) {
      if (cutout.isConnected !== false && (target === cutout || container.contains(cutout))) {
        return true
      }
    }
    return false
  }

  function sameChromeCutouts(a?: number[][], b?: number[][]): boolean {
    const aLen = a?.length ?? 0
    const bLen = b?.length ?? 0
    if (aLen !== bLen) return false
    for (let i = 0; i < aLen; i++) {
      const ar = a![i]!
      const br = b![i]!
      if (ar.length !== br.length) return false
      for (let j = 0; j < ar.length; j++) {
        if (ar[j] !== br[j]) return false
      }
    }
    return true
  }

  function sameFullViewportRect(a: BrowserViewportRect | null, b: BrowserViewportRect): boolean {
    return Boolean(
      a &&
      a.x === b.x &&
      a.y === b.y &&
      a.width === b.width &&
      a.height === b.height &&
      a.dpr === b.dpr &&
      sameChromeCutouts(a.chrome, b.chrome),
    )
  }

  export interface ViewportBoundsDispatcher {
    push: (rect: BrowserViewportRect, visible: boolean) => void
    markGoSynced: (rect: BrowserViewportRect | null) => void
    invalidateDirectCache: () => void
    dispose: () => void
  }

  export function createViewportBoundsDispatcher(options: {
    getDirectSender: () =>
      | ((
          rect: { x: number; y: number; width: number; height: number; deviceScaleFactor?: number },
          visible?: boolean,
        ) => Promise<void> | void)
      | undefined
    syncGoBounds: (rect: BrowserViewportRect) => Promise<void> | void
    goDebounceMs?: number
  }): ViewportBoundsDispatcher {
    const debounceMs = options.goDebounceMs ?? GO_BOUNDS_SYNC_DEBOUNCE_MS
    let lastDirect: { x: number; y: number; width: number; height: number; visible: boolean } | null = null
    let lastGoRect: BrowserViewportRect | null = null
    let pendingGoRect: BrowserViewportRect | null = null
    let goTimer: ReturnType<typeof setTimeout> | null = null

    const clearGoTimer = () => {
      if (goTimer !== null) {
        clearTimeout(goTimer)
        goTimer = null
      }
    }

    return {
      push(rect: BrowserViewportRect, visible: boolean): void {
        const directSend = options.getDirectSender()
        if (typeof directSend === 'function') {
          if (
            !lastDirect ||
            lastDirect.x !== rect.x ||
            lastDirect.y !== rect.y ||
            lastDirect.width !== rect.width ||
            lastDirect.height !== rect.height ||
            lastDirect.visible !== visible
          ) {
            lastDirect = {
              x: rect.x,
              y: rect.y,
              width: rect.width,
              height: rect.height,
              visible,
            }
            void directSend(
              {
                x: rect.x,
                y: rect.y,
                width: rect.width,
                height: rect.height,
                deviceScaleFactor: rect.dpr,
              },
              visible,
            )
          }

          if (sameFullViewportRect(lastGoRect, rect)) {
            return
          }
          pendingGoRect = rect
          clearGoTimer()
          goTimer = setTimeout(() => {
            goTimer = null
            const next = pendingGoRect
            pendingGoRect = null
            if (!next || sameFullViewportRect(lastGoRect, next)) return
            lastGoRect = next
            void options.syncGoBounds(next)
          }, debounceMs)
          return
        }

        lastGoRect = rect
        void options.syncGoBounds(rect)
      },
      markGoSynced(rect: BrowserViewportRect | null): void {
        lastGoRect = rect
      },
      invalidateDirectCache(): void {
        lastDirect = null
      },
      dispose(): void {
        clearGoTimer()
        pendingGoRect = null
        lastDirect = null
      },
    }
  }
</script>

<script lang="ts">
  import { Button } from '../ui'
  import { Globe, Maximize2, Monitor, Plus, RotateCw, Smartphone, Tablet, TriangleAlert } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import type { BrowserViewportPreset } from '../api/browser'
  import {
    hasNativeBrowserBubblesOverlay,
    type BrowserBubblesOverlayAction,
    type BrowserBubblesOverlayNode,
    type BrowserBubblesOverlayState,
    type DetachedElectronBridge,
  } from '../core/detachedBridge'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import { settings } from '../stores/settings.svelte'
  import BrowserBubbles from './BrowserBubbles.svelte'

  let {
    store = browserStore,
    compact = false,
  }: {
    store?: BrowserStore
    compact?: boolean
  } = $props()

  function getElectronBridge(): DetachedElectronBridge | undefined {
    if (typeof globalThis === 'undefined') return undefined
    return (globalThis as unknown as { __edzetElectron?: DetachedElectronBridge }).__edzetElectron
  }

  const nativeBubblesOverlay = hasNativeBrowserBubblesOverlay()
  const bubblesExpanded = $derived(
    Boolean(store.activeFile && (compact ? store.sidePaneTrailOpen : store.workspaceTrailOpen)),
  )
  let measuredViewportRect = $state.raw<{ x: number; y: number; width: number; height: number }>({
    x: 0,
    y: 0,
    width: 0,
    height: 0,
  })

  const PRESET_METRICS: Partial<Record<BrowserViewportPreset, { label: string; width: number; height: number }>> = {
    mobile: { label: 'Mobile', width: 390, height: 844 },
    tablet: { label: 'Tablet', width: 768, height: 1024 },
    desktop: { label: 'Desktop', width: 1280, height: 800 },
  }

  let container: HTMLDivElement | undefined
  let nativeAnchor = $state<HTMLDivElement | undefined>()
  let rafId: number | null = null
  let transitionEndTimer: ReturnType<typeof setTimeout> | null = null
  let resizeSettleTimer: ReturnType<typeof setTimeout> | null = null
  const activeTransitions = new Map<Element, Set<string>>()
  const observedLayoutEls = new Set<Element>()
  let cutoutTracker: CutoutTracker | null = null

  const boundsDispatcher = createViewportBoundsDispatcher({
    getDirectSender: () => {
      const bridge = getElectronBridge()
      return typeof bridge?.setBrowserViewportBounds === 'function'
        ? bridge.setBrowserViewportBounds
        : undefined
    },
    syncGoBounds: (rect) => store.syncBounds(rect),
    goDebounceMs: GO_BOUNDS_SYNC_DEBOUNCE_MS,
  })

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
      const cutoutEls = cutoutTracker
        ? cutoutTracker.getConnectedCutouts<HTMLElement>()
        : (cutoutRoot?.querySelectorAll<HTMLElement>('[data-browser-cutout], .plugin-toast') ?? [])
      for (const el of cutoutEls) {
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
    if (rect) {
      if (
        measuredViewportRect.x !== rect.x ||
        measuredViewportRect.y !== rect.y ||
        measuredViewportRect.width !== rect.width ||
        measuredViewportRect.height !== rect.height
      ) {
        measuredViewportRect = {
          x: rect.x,
          y: rect.y,
          width: rect.width,
          height: rect.height,
        }
        window.dispatchEvent(new Event('edzet:browser-bounds'))
      }
      boundsDispatcher.push(rect, store.viewportVisible)
    }
  }

  function buildBubblesOverlayState(): BrowserBubblesOverlayState {
    const activeNodeId = store.activeTrailNode?.id ?? null
    const mapItem = (item: (typeof store.visibleTrailItems)[number]): BrowserBubblesOverlayNode => ({
      id: item.node.id,
      parentId: item.node.parentId ?? null,
      depth: item.depth,
      title: item.node.title || '',
      url: item.node.url || '',
      faviconUrl: store.trailNodeFavicon(item.node) || undefined,
      childCount: item.children.length,
      collapsed: store.isTrailNodeCollapsed(item.node.id),
      active: item.node.id === activeNodeId,
    })
    const visible = Boolean(
      bubblesExpanded &&
      store.viewportVisible &&
      !store.overlaySuppressed &&
      measuredViewportRect.width > 0 &&
      measuredViewportRect.height > 0,
    )
    return {
      visible,
      compact,
      viewportRect: measuredViewportRect,
      activeNodeId,
      activeTabId: store.activeTab?.id ?? null,
      canSavePage: Boolean(store.activeFile),
      visibleItems: visible ? store.visibleTrailItems.map(mapItem) : [],
      flatItems: visible ? store.flatTrailItems.map(mapItem) : [],
      theme: settings.appearance.theme,
      accentLight: settings.accent.light,
      accentDark: settings.accent.dark,
      accentFill: settings.accent.fill,
      uiFont: settings.uiFontStack,
    }
  }

  function handleNativeBubblesAction(action: BrowserBubblesOverlayAction) {
    switch (action.type) {
      case 'switch':
        if (action.nodeId) void store.switchTrailNode(action.nodeId)
        break
      case 'toggleCollapse':
        if (action.nodeId) store.toggleTrailNodeCollapsed(action.nodeId)
        break
      case 'expandAncestors':
        if (action.nodeId) store.expandAncestorsOf(action.nodeId)
        break
      case 'addBranch':
        void store.addNewTrailBranch()
        break
      case 'closeNode':
        if (action.nodeId) void store.closeTrailNode(action.nodeId)
        break
      case 'extractNode':
        if (action.nodeId) void store.extractTrailNode(action.nodeId)
        break
      case 'togglePanel':
        store.toggleTrailPanel(compact ? 'side-pane' : 'workspace')
        break
    }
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
    const trackerRoot = typeof document !== 'undefined' && document.body ? document.body : container
    if (typeof MutationObserver !== 'undefined' && trackerRoot) {
      cutoutTracker = createCutoutTracker(() => trackerRoot)
      cutoutTracker.syncFromRoot()
    }

    const initial = measure()
    boundsDispatcher.markGoSynced(initial)
    const detach = store.attachViewport(initial ?? undefined)

    const cutoutMutationObserver = cutoutTracker && typeof MutationObserver !== 'undefined' && trackerRoot
      ? new MutationObserver((mutations) => {
          if (cutoutTracker?.handleMutations(mutations)) {
            schedulePushBounds()
          }
        })
      : null
    if (cutoutMutationObserver && trackerRoot) {
      cutoutMutationObserver.observe(trackerRoot, {
        childList: true,
        subtree: true,
        attributes: true,
        attributeFilter: ['data-browser-cutout', 'class'],
      })
    }

    observedLayoutEls.clear()
    const observer = typeof ResizeObserver !== 'undefined'
      ? new ResizeObserver(schedulePushBounds)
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
    const onWindowScroll = (event: Event) => {
      if (!store.viewportVisible) return
      const cutouts = cutoutTracker ? cutoutTracker.getConnectedCutouts<HTMLElement>() : []
      if (
        !isRelevantBrowserScrollTarget(event.target, nativeAnchor ?? container, cutouts, {
          window,
          document,
          documentElement: document.documentElement,
          body: document.body,
        })
      ) {
        return
      }
      schedulePushBounds()
    }

    window.addEventListener('resize', scheduleResizeSettle)
    window.addEventListener('scroll', onWindowScroll, { capture: true, passive: true })
    window.addEventListener('focus', schedulePushBounds)
    document.addEventListener('visibilitychange', onVisibilityChange)
    transitionHost.addEventListener('transitionrun', onLayoutTransitionRun as EventListener, true)
    transitionHost.addEventListener('transitionend', onLayoutTransitionDone as EventListener, true)
    transitionHost.addEventListener('transitioncancel', onLayoutTransitionDone as EventListener, true)
    transitionHost.addEventListener('animationend', onAnimationEnd, true)
    window.visualViewport?.addEventListener('resize', scheduleResizeSettle)
    window.visualViewport?.addEventListener('scroll', schedulePushBounds)

    const bridge = getElectronBridge()
    const unsubBubblesAction =
      nativeBubblesOverlay && typeof bridge?.onBrowserBubblesAction === 'function'
        ? bridge.onBrowserBubblesAction(handleNativeBubblesAction)
        : () => {}

    return () => {
      unsubBubblesAction()
      if (nativeBubblesOverlay && typeof bridge?.updateBrowserBubblesOverlay === 'function') {
        void bridge.updateBrowserBubblesOverlay({
          visible: false,
          compact,
          viewportRect: { x: 0, y: 0, width: 0, height: 0 },
          activeNodeId: null,
          activeTabId: null,
          canSavePage: false,
          visibleItems: [],
          flatItems: [],
          theme: settings.appearance.theme,
          accentLight: settings.accent.light,
          accentDark: settings.accent.dark,
          accentFill: settings.accent.fill,
          uiFont: settings.uiFontStack,
        })
      }
      if (rafId !== null && typeof cancelAnimationFrame !== 'undefined') {
        cancelAnimationFrame(rafId)
        rafId = null
      }
      if (resizeSettleTimer !== null) {
        clearTimeout(resizeSettleTimer)
        resizeSettleTimer = null
      }
      boundsDispatcher.dispose()
      stopTransitionTracking()
      invalidateClipAncestors()
      observedLayoutEls.clear()
      observer?.disconnect()
      mutationObserver?.disconnect()
      cutoutMutationObserver?.disconnect()
      cutoutTracker?.clear()
      cutoutTracker = null
      window.removeEventListener('resize', scheduleResizeSettle)
      window.removeEventListener('scroll', onWindowScroll, true)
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
      store.extensionsPanelOpen, store.activeToolbarBar, store.viewportVisible, store.activeTabId,
      store.viewportPreset, activePreset, store.boundsSyncTick, nativeAnchor]
    boundsDispatcher.invalidateDirectCache()
    schedulePushBounds()
  })

  // Synchronize the transparent Electron bubblesOverlayView above the active webpage tab.
  $effect(() => {
    if (!nativeBubblesOverlay) return
    const bridge = getElectronBridge()
    if (typeof bridge?.updateBrowserBubblesOverlay !== 'function') return
    const snapshot = buildBubblesOverlayState()
    void bridge.updateBrowserBubblesOverlay(snapshot)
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
  {#if !nativeBubblesOverlay && bubblesExpanded}
    {#key store.activeFile?.id}
      <BrowserBubbles {store} {compact} onchange={schedulePushBounds} />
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
