<script lang="ts">
  import { Button, IconButton, Input } from '../ui'
  import { onDestroy, onMount, tick, untrack } from 'svelte'
  import {
    Check,
    ChevronDown,
    ChevronRight,
    ChevronUp,
    FilePlus2,
    Globe,
    Grip,
    LocateFixed,
    Plus,
    Search,
    X,
  } from '@lucide/svelte'
  import type {
    BrowserBubblesOverlayAction,
    BrowserBubblesOverlayNode,
    BrowserBubblesOverlayState,
  } from '../core/detachedBridge'
  import type { BrowserStore } from '../stores/browser.svelte'
  import { contextMenu, type MenuEntry } from '../stores/contextMenu.svelte'
  import { formatTrailTitleAndSite } from './trail'

  export interface BubblesTightRect {
    x: number
    y: number
    width: number
    height: number
  }

  let {
    store,
    overlayState,
    compact = false,
    offsetX = 0,
    offsetY = 0,
    onchange,
    onaction,
    onboundschange,
  }: {
    store?: BrowserStore
    overlayState?: BrowserBubblesOverlayState | null
    compact?: boolean
    offsetX?: number
    offsetY?: number
    onchange?: () => void
    onaction?: (action: BrowserBubblesOverlayAction) => void
    onboundschange?: (rect: BubblesTightRect | null) => void
  } = $props()

  const isOverlayMode = $derived(overlayState !== undefined)
  const isCompact = $derived(isOverlayMode ? Boolean(overlayState?.compact) : compact)
  const key = $derived('edzet.browser.bubbles.' + (isCompact ? 'pane' : 'workspace'))

  const expanded = $derived.by(() => {
    if (isOverlayMode) return Boolean(overlayState?.visible)
    if (!store) return false
    return isCompact ? store.sidePaneTrailOpen : store.workspaceTrailOpen
  })

  const rows = $derived.by<readonly BrowserBubblesOverlayNode[]>(() => {
    if (isOverlayMode) return overlayState?.visibleItems ?? []
    if (!store) return []
    const activeNodeId = store.activeTrailNode?.id ?? null
    return store.visibleTrailItems.map(item => ({
      id: item.node.id,
      parentId: item.node.parentId ?? null,
      depth: item.depth,
      title: item.node.title || '',
      url: item.node.url || '',
      faviconUrl: store.trailNodeFavicon(item.node) || undefined,
      childCount: item.children.length,
      collapsed: store.isTrailNodeCollapsed(item.node.id),
      active: item.node.id === activeNodeId,
    }))
  })

  const flatRows = $derived.by<readonly BrowserBubblesOverlayNode[]>(() => {
    if (isOverlayMode) return overlayState?.flatItems ?? []
    if (!store) return []
    const activeNodeId = store.activeTrailNode?.id ?? null
    return store.flatTrailItems.map(item => ({
      id: item.node.id,
      parentId: item.node.parentId ?? null,
      depth: item.depth,
      title: item.node.title || '',
      url: item.node.url || '',
      faviconUrl: store.trailNodeFavicon(item.node) || undefined,
      childCount: item.children.length,
      collapsed: store.isTrailNodeCollapsed(item.node.id),
      active: item.node.id === activeNodeId,
    }))
  })

  const activeId = $derived.by(() => {
    if (isOverlayMode) return overlayState?.activeNodeId ?? null
    return store?.activeTrailNode?.id ?? null
  })

  const tabId = $derived.by(() => {
    if (isOverlayMode) return overlayState?.activeTabId ?? null
    return store?.activeTab?.id ?? null
  })

  const canSavePage = $derived.by(() => {
    if (isOverlayMode) return Boolean(overlayState?.canSavePage)
    return Boolean(store?.activeFile)
  })

  const hiddenActive = $derived(Boolean(activeId && !rows.some(row => row.id === activeId)))

  let failed = $state.raw(new Set<string>())
  let layerEl = $state<HTMLDivElement>()
  let rail = $state<HTMLDivElement>()
  let flyout = $state<HTMLDivElement>()
  let searchInput = $state<HTMLInputElement>()
  let domWidth = $state(0)
  let domHeight = $state(0)
  let railHeight = $state(0)
  let flyHeight = $state(0)
  let position = $state({ x: 0, y: 12, bottom: false })
  let searchOpen = $state(false)
  let searchQuery = $state('')
  let offset = $state(0)
  let saved = $state('')
  let savedTimer: ReturnType<typeof setTimeout> | undefined
  let ignoreClickTimer: ReturnType<typeof setTimeout> | undefined
  let opener: HTMLButtonElement | undefined
  let drag = $state.raw<{ id: number; x: number; y: number; moved: boolean }>()
  let revealed = $state(true)
  let ignoreClick = false

  const width = $derived(isOverlayMode ? (overlayState?.viewportRect?.width ?? 0) : domWidth)
  const height = $derived(isOverlayMode ? (overlayState?.viewportRect?.height ?? 0) : domHeight)

  // Keep whole cards in view. Cap at 16 visible cards for crisp readability.
  const capacity = $derived(height ? Math.max(1, Math.min(16, Math.floor((height - 42) / 52))) : 16)
  const last = $derived(Math.max(0, rows.length - capacity))
  const start = $derived(Math.min(last, offset))
  const visible = $derived(rows.slice(start, start + capacity))
  const step = $derived(width < 400 ? 10 : 14)
  const indent = $derived(Math.min(4, Math.max(0, ...visible.map(r => r.depth))) * step)

  const searchMatches = $derived.by(() => {
    const q = searchQuery.trim().toLowerCase()
    if (!q) return flatRows
    return flatRows.filter(row => {
      const info = formatTrailTitleAndSite(row.title, row.url)
      return (
        info.title.toLowerCase().includes(q) ||
        info.site.toLowerCase().includes(q) ||
        row.url.toLowerCase().includes(q)
      )
    })
  })

  $effect(() => {
    revealed = true
    void [activeId, tabId]
    if (!expanded) return
    const timer = setTimeout(() => { revealed = false }, 2000)
    return () => clearTimeout(timer)
  })

  const railWidth = $derived(
    Math.min(Math.max(0, width - 16), (width < 480 ? 226 : 238) + indent),
  )
  const rangeX = $derived(Math.max(0, width - railWidth - 16))
  const rangeY = $derived(Math.max(0, height - railHeight - 16))
  const left = $derived(8 + Math.round(position.x * rangeX))
  // Keep the handle still as agent tabs arrive. Only the bottom snap tracks height.
  const top = $derived(8 + (position.bottom ? rangeY : Math.min(rangeY, Math.round(position.y))))
  const right = $derived(left + railWidth)
  const opensRight = $derived(width - right >= left)
  const space = $derived((opensRight ? width - right : left) - 16)
  const replace = $derived(searchOpen && space < 188)
  const flyWidth = $derived(replace ? Math.max(0, width - 16) : Math.min(space, 282))
  const flyLeft = $derived(replace ? 8 : opensRight ? right + 8 : left - flyWidth - 8)
  const flyTop = $derived(Math.max(8, Math.min(Math.max(8, height - flyHeight - 8), top)))

  $effect(() => {
    try {
      const p = JSON.parse(localStorage.getItem(key) ?? 'null')
      if (p && Number.isFinite(p.x) && Number.isFinite(p.y)) {
        position = { x: clamp(p.x), y: Math.max(0, p.y), bottom: p.bottom === true }
      }
    } catch { /* Storage is optional. */ }
  })

  $effect(() => {
    if (!expanded) {
      searchOpen = false
      searchQuery = ''
    }
  })

  $effect(() => {
    if (!expanded || !searchOpen) return
    const onOutside = (e: Event) => {
      const target = e.target as Node | null
      if (target && (flyout?.contains(target) || (target instanceof Element && target.closest('[data-bubble-flyout-trigger]')))) return
      dismissSearch(false)
    }
    const onWindowBlur = () => dismissSearch(false)
    document.addEventListener('pointerdown', onOutside, true)
    document.addEventListener('focusin', onOutside, true)
    window.addEventListener('blur', onWindowBlur)
    return () => {
      document.removeEventListener('pointerdown', onOutside, true)
      document.removeEventListener('focusin', onOutside, true)
      window.removeEventListener('blur', onWindowBlur)
    }
  })

  function computeTightBounds(): BubblesTightRect | null {
    if (!expanded || width <= 0 || height <= 0) return null
    // During pointer drag, expand the overlay across the full viewport so dragging
    // never exits the hit box; on pointer release it snaps right back to tight bounds.
    if (drag) {
      return { x: 0, y: 0, width: Math.round(width), height: Math.round(height) }
    }

    const boxes: Array<{ x1: number; y1: number; x2: number; y2: number }> = []
    if (!replace && rail) {
      const rw = rail.offsetWidth || railWidth
      const rh = rail.offsetHeight || railHeight
      if (rw > 0 && rh > 0) {
        boxes.push({ x1: left, y1: top, x2: left + rw, y2: top + rh })
      }
    }
    if (searchOpen && flyout) {
      const fw = flyout.offsetWidth || flyWidth
      const fh = flyout.offsetHeight || flyHeight
      if (fw > 0 && fh > 0) {
        boxes.push({ x1: flyLeft, y1: flyTop, x2: flyLeft + fw, y2: flyTop + fh })
      }
    }

    if (boxes.length === 0) {
      if (railWidth > 0) {
        const estimatedHeight = Math.max(36, Math.min(height - 16, 30 + (visible.length ? 8 + visible.length * 44 : 0)))
        boxes.push({ x1: left, y1: top, x2: left + railWidth, y2: top + estimatedHeight })
      } else {
        return null
      }
    }

    const pad = 2
    const minX = Math.max(0, Math.floor(Math.min(...boxes.map(b => b.x1)) - pad))
    const minY = Math.max(0, Math.floor(Math.min(...boxes.map(b => b.y1)) - pad))
    const maxX = Math.min(Math.round(width), Math.ceil(Math.max(...boxes.map(b => b.x2)) + pad))
    const maxY = Math.min(Math.round(height), Math.ceil(Math.max(...boxes.map(b => b.y2)) + pad))
    const w = Math.max(0, maxX - minX)
    const h = Math.max(0, maxY - minY)
    if (w <= 0 || h <= 0) return null
    return { x: minX, y: minY, width: w, height: h }
  }

  function emitBoundsChange() {
    onchange?.()
    if (onboundschange) {
      onboundschange(computeTightBounds())
    }
  }

  $effect(() => {
    void [
      left,
      top,
      railHeight,
      railWidth,
      expanded,
      visible,
      step,
      hiddenActive,
      searchOpen,
      flyout,
      flyTop,
      flyLeft,
      flyWidth,
      flyHeight,
      width,
      height,
      drag,
    ]
    emitBoundsChange()
  })

  onMount(() => {
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => emitBoundsChange()) : null
    const mo = typeof MutationObserver !== 'undefined' ? new MutationObserver(() => emitBoundsChange()) : null
    if (layerEl) {
      ro?.observe(layerEl)
      mo?.observe(layerEl, { childList: true, subtree: true, attributes: true, attributeFilter: ['style', 'class'] })
    }
    return () => {
      ro?.disconnect()
      mo?.disconnect()
    }
  })

  $effect(() => {
    const r = rail
    const f = flyout
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(() => emitBoundsChange())
    if (r) ro.observe(r)
    if (f) ro.observe(f)
    return () => ro.disconnect()
  })

  onDestroy(() => {
    clearTimeout(savedTimer)
    clearTimeout(ignoreClickTimer)
    onchange?.()
    onboundschange?.(null)
  })

  function dispatchAction(action: BrowserBubblesOverlayAction) {
    if (onaction) {
      onaction(action)
      return
    }
    if (!store) return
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
        if (action.nodeId) {
          void store.extractTrailNode(action.nodeId).then(ok => {
            if (ok && action.nodeId) markSaved(action.nodeId)
          })
        }
        break
      case 'togglePanel':
        store.toggleTrailPanel(isCompact ? 'side-pane' : 'workspace')
        break
    }
  }

  function markSaved(id: string) {
    saved = id
    clearTimeout(savedTimer)
    savedTimer = setTimeout(() => { saved = '' }, 1800)
  }

  function show(index: number) {
    if (index < 0) return
    if (index < start) offset = index
    else if (index >= start + capacity) offset = index - capacity + 1
  }

  $effect(() => {
    const selected = rows.findIndex(row => row.id === activeId)
    if (expanded && capacity) untrack(() => show(selected))
  })

  function scrollByRows(delta: number) {
    offset = Math.max(0, Math.min(last, start + delta))
  }

  let wheelDistance = 0
  function wheel(e: WheelEvent) {
    if (!last || e.ctrlKey || !e.deltaY) return
    const delta = e.deltaY * (e.deltaMode === 0 ? 1 : 40)
    if (Math.sign(delta) !== Math.sign(wheelDistance)) wheelDistance = 0
    wheelDistance += delta
    if (Math.abs(wheelDistance) >= 40) {
      scrollByRows(Math.sign(wheelDistance))
      wheelDistance = 0
    }
  }

  function clamp(n: number) { return Math.max(0, Math.min(1, n)) }

  function persist() {
    try { localStorage.setItem(key, JSON.stringify(position)) } catch { /* Private storage. */ }
  }

  function begin(e: PointerEvent) {
    if (e.button !== 0) return
    clearTimeout(ignoreClickTimer)
    ignoreClick = false
    dismissSearch(false)
    drag = { id: e.pointerId, x: e.clientX, y: e.clientY, moved: false }
    const handle = e.currentTarget as HTMLElement
    handle.setPointerCapture(e.pointerId)
  }

  function move(e: PointerEvent) {
    if (!drag || drag.id !== e.pointerId) return
    const dx = e.clientX - drag.x, dy = e.clientY - drag.y
    if (!drag.moved && Math.hypot(dx, dy) < 3) return
    drag.moved = true
    position = {
      x: clamp(position.x + dx / (rangeX || 1)),
      y: Math.max(0, Math.min(rangeY, top - 8 + dy)),
      bottom: false,
    }
    drag.x = e.clientX
    drag.y = e.clientY
  }

  function finish(e: PointerEvent) {
    if (!drag || drag.id !== e.pointerId) return
    ignoreClick = drag.moved
    drag = undefined
    if (!ignoreClick) return
    clearTimeout(ignoreClickTimer)
    ignoreClickTimer = setTimeout(() => { ignoreClick = false }, 0)
    const snap = (n: number, span: number) => n * span < 22 ? 0 : (1 - n) * span < 22 ? 1 : n
    position = {
      x: snap(position.x, rangeX),
      y: position.y < 22 ? 0 : position.y,
      bottom: position.y >= 22 && rangeY - position.y < 22,
    }
    persist()
  }

  function reposition(e: KeyboardEvent) {
    if (!['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'].includes(e.key)) return
    e.preventDefault()
    const stepFrac = e.shiftKey ? 1 : 0.08
    if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
      const dy = (e.key === 'ArrowUp' ? -stepFrac : stepFrac) * rangeY
      position.y = Math.max(0, Math.min(rangeY, top - 8 + dy))
      position.bottom = position.y === rangeY && rangeY > 0
    } else {
      position.x = clamp(position.x + (e.key === 'ArrowLeft' ? -stepFrac : stepFrac))
    }
    persist()
  }

  function toggle(e: MouseEvent) {
    clearTimeout(ignoreClickTimer)
    if (!ignoreClick || !e.detail) dispatchAction({ type: 'togglePanel' })
    ignoreClick = false
  }

  function dismissSearch(restore = true) {
    if (!searchOpen) return
    searchOpen = false
    searchQuery = ''
    if (restore) void tick().then(() => opener?.focus({ preventScroll: true }))
  }

  async function toggleSearch(button: HTMLButtonElement) {
    if (searchOpen) {
      dismissSearch()
      return
    }
    opener = button
    searchOpen = true
    await tick()
    searchInput?.focus({ preventScroll: true })
  }

  async function focusPage(index: number) {
    if (!rows[index]) return
    show(index)
    await tick()
    rail?.querySelectorAll<HTMLButtonElement>('[data-trail-node]')[index - start]?.focus()
  }

  async function reveal() {
    if (activeId) dispatchAction({ type: 'expandAncestors', nodeId: activeId })
    await tick()
    await focusPage(rows.findIndex(row => row.id === activeId))
  }

  function savePage(nodeId: string) {
    if (onaction) {
      onaction({ type: 'extractNode', nodeId })
      markSaved(nodeId)
      return
    }
    dispatchAction({ type: 'extractNode', nodeId })
  }

  function openNodeMenu(event: MouseEvent, node: BrowserBubblesOverlayNode) {
    // In the tight native overlay view, inline card actions handle save/close directly without clipping.
    if (isOverlayMode) return
    const entries: MenuEntry[] = []
    if (canSavePage) {
      entries.push({
        label: 'Save page',
        icon: FilePlus2,
        run: () => savePage(node.id),
      })
    }
    entries.push({
      label: 'Close page',
      icon: X,
      danger: true,
      run: () => dispatchAction({ type: 'closeNode', nodeId: node.id }),
    })
    contextMenu.open(event, entries)
  }

  function navigate(e: KeyboardEvent, index: number) {
    if (e.altKey || e.metaKey || e.ctrlKey) return
    const row = rows[index]
    if (!row) return
    switch (e.key) {
      case 'Home': index = 0; break
      case 'End': index = rows.length - 1; break
      case 'ArrowUp': index--; break
      case 'ArrowDown': index++; break
      case 'ArrowLeft':
      case 'ArrowRight': {
        const expand = e.key === 'ArrowRight'
        if (row.childCount > 0 && expand === row.collapsed) {
          dispatchAction({ type: 'toggleCollapse', nodeId: row.id })
        } else if (expand && row.childCount > 0) {
          index++
        } else if (!expand) {
          index = rows.findIndex(r => r.id === row.parentId)
        }
        break
      }
      case 'F2': {
        const button = e.currentTarget as HTMLElement
        button.parentElement?.querySelector<HTMLButtonElement>('.actions button')?.focus()
        break
      }
      default: return
    }
    e.preventDefault()
    if (e.key !== 'F2') void focusPage(index)
  }

  function handleSearchKeydown(event: KeyboardEvent) {
    if (event.isComposing || event.defaultPrevented) return
    if (event.key === 'Escape') {
      event.preventDefault()
      if (searchQuery) {
        searchQuery = ''
      } else {
        dismissSearch()
      }
    } else if (event.key === 'Enter' && searchMatches.length > 0) {
      event.preventDefault()
      const first = searchMatches[0]
      if (first) {
        dismissSearch(false)
        dispatchAction({ type: 'switch', nodeId: first.id })
      }
    }
  }
</script>

{#snippet favicon(src: string | undefined)}
  {#if src && !failed.has(src) && /^(https?:|data:image\/)/i.test(src)}
    <img src={src} alt="" loading="lazy" referrerpolicy="no-referrer" width="17" height="17"
      onerror={() => { failed = new Set(failed).add(src) }} />
  {:else}
    <Globe size={16} strokeWidth={1.65} />
  {/if}
{/snippet}

{#if expanded}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    bind:this={layerEl}
    class="bubble-layer"
    class:overlay-mode={isOverlayMode}
    role="group"
    aria-label="Pages"
    data-browser-bubbles
    dir="ltr"
    style:inline-size={isOverlayMode && width > 0 ? `${width}px` : undefined}
    style:block-size={isOverlayMode && height > 0 ? `${height}px` : undefined}
    style:inset-inline-start={isOverlayMode ? `${-offsetX}px` : undefined}
    style:inset-block-start={isOverlayMode ? `${-offsetY}px` : undefined}
    bind:clientWidth={domWidth}
    bind:clientHeight={domHeight}
    onkeydown={e => {
      if (e.key !== 'Escape' || e.defaultPrevented || e.isComposing) return
      if (searchOpen) dismissSearch()
      else (e.target as HTMLElement).closest('.card')?.querySelector<HTMLButtonElement>('[data-trail-node]')?.focus()
    }}
  >
    <div
      class="rail"
      class:idle={!revealed && !drag && !searchOpen && !!activeId}
      bind:this={rail}
      bind:offsetHeight={railHeight}
      style:inset-inline-start="{left}px"
      style:inset-block-start="{top}px"
      style:inline-size="{railWidth}px"
      style:visibility={replace ? 'hidden' : 'visible'}
      onwheel={wheel}
    >
      <div class="controls" data-browser-cutout={replace ? undefined : 15}>
        <Button
          variant="plain"
          class="grip"
          onpointerdown={begin}
          onpointermove={move}
          onlostpointercapture={finish}
          onkeydown={reposition}
          onclick={toggle}
          aria-expanded={expanded}
          aria-label="Move or collapse pages"
          title="Drag or use arrows to move · Click to collapse"
        >
          <Grip size={17} />
        </Button>
        <Button
          variant="plain"
          aria-label="Search pages"
          title="Search pages"
          aria-expanded={searchOpen}
          data-bubble-flyout-trigger
          onclick={e => void toggleSearch(e.currentTarget)}
        >
          <Search size={15} />
        </Button>
        <Button
          variant="plain"
          aria-label="New branch"
          title="New branch (Cmd/Ctrl+T)"
          onclick={() => dispatchAction({ type: 'addBranch' })}
        >
          <Plus size={17} />
        </Button>
        {#if hiddenActive}
          <Button variant="plain" title="Reveal active tab" aria-label="Reveal active tab" onclick={() => void reveal()}>
            <LocateFixed size={15} />
          </Button>
        {/if}
        {#if last}
          <Button variant="plain" title="Previous pages" aria-label="Previous pages" disabled={!start} onclick={() => scrollByRows(-capacity)}>
            <ChevronUp size={15} />
          </Button>
          <Button variant="plain" title="Next pages" aria-label="Next pages" disabled={start === last} onclick={() => scrollByRows(capacity)}>
            <ChevronDown size={15} />
          </Button>
        {/if}
      </div>

      <div class="tree" data-browser-trail-panel>
        {#each visible as row, i (row.id)}
          {@const info = formatTrailTitleAndSite(row.title, row.url)}
          {@const label = [info.title, info.site].filter(Boolean).join(' · ')}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div
            class="card"
            class:root={!row.depth}
            class:active={row.id === activeId}
            data-browser-cutout={replace ? undefined : 13}
            style:margin-inline-start="{Math.min(4, row.depth) * step}px"
            style:inline-size="calc(100% - {indent}px)"
            oncontextmenu={e => openNodeMenu(e, row)}
          >
            <Button
              variant="plain"
              class="page"
              data-trail-node={row.id}
              title={label}
              aria-label={label}
              aria-current={row.id === activeId ? 'page' : undefined}
              aria-expanded={row.childCount > 0 ? !row.collapsed : undefined}
              aria-keyshortcuts="F2"
              onkeydown={e => navigate(e, start + i)}
              onclick={() => {
                searchOpen = false
                dispatchAction({ type: 'switch', nodeId: row.id })
              }}
            >
              {@render favicon(row.faviconUrl)}
              <span class="page-title" dir="auto">{info.title}</span>
            </Button>
            <div class="actions">
              {#if canSavePage}
                <Button
                  variant="plain"
                  title="Save page as standalone browser file"
                  aria-label="Save page"
                  onclick={() => savePage(row.id)}
                >
                  {#if saved === row.id}<Check size={14} />{:else}<FilePlus2 size={14} />{/if}
                </Button>
              {/if}
              <Button
                variant="plain"
                title="Close page"
                aria-label="Close page"
                onclick={() => dispatchAction({ type: 'closeNode', nodeId: row.id })}
              >
                <X size={14} />
              </Button>
            </div>
            {#if row.childCount > 0}
              <Button
                variant="plain"
                class="fold"
                aria-expanded={!row.collapsed}
                title={row.collapsed ? 'Expand branch' : 'Fold branch'}
                aria-label={row.collapsed ? 'Expand branch' : 'Fold branch'}
                onclick={() => dispatchAction({ type: 'toggleCollapse', nodeId: row.id })}
              >
                {#if row.collapsed}<ChevronRight size={14} />{:else}<ChevronDown size={14} />{/if}
              </Button>
            {/if}
          </div>
        {/each}
      </div>
    </div>

    {#if searchOpen}
      <div
        class="flyout"
        bind:this={flyout}
        bind:offsetHeight={flyHeight}
        data-browser-cutout="14"
        style:inset-inline-start="{flyLeft}px"
        style:inset-block-start="{flyTop}px"
        style:inline-size="{flyWidth}px"
        role="group"
        aria-label="Search pages"
      >
        <div class="heading">
          <span>Search pages</span>
          <IconButton size="sm" label="Close search" title="Close" onclick={() => dismissSearch()}>
            <X size={14} />
          </IconButton>
        </div>
        <div class="search-field">
          <Search size={13} aria-hidden="true" />
          <Input
            bind:ref={searchInput}
            bind:value={searchQuery}
            onkeydown={handleSearchKeydown}
            dir="auto"
            class="search-input"
            placeholder="Filter open pages…"
            aria-label="Search pages"
          />
          {#if searchQuery}
            <IconButton size="sm" label="Clear search" onclick={() => { searchQuery = ''; searchInput?.focus() }}>
              <X size={13} />
            </IconButton>
          {/if}
        </div>
        <div class="search-results" role="list" aria-label="Matching pages">
          {#if searchMatches.length === 0}
            <p class="search-empty" role="status">No matching pages</p>
          {:else}
            {#each searchMatches as match (match.id)}
              {@const info = formatTrailTitleAndSite(match.title, match.url)}
              <Button
                variant="ghost"
                class="search-row"
                aria-current={match.id === activeId ? 'page' : undefined}
                onclick={() => {
                  dismissSearch(false)
                  dispatchAction({ type: 'switch', nodeId: match.id })
                }}
              >
                {@render favicon(match.faviconUrl)}
                <span class="search-row-text">
                  <span class="search-row-title" dir="auto">{info.title}</span>
                  {#if info.site}<span class="search-row-site" dir="auto">{info.site}</span>{/if}
                </span>
              </Button>
            {/each}
          {/if}
        </div>
      </div>
    {/if}
  </div>
{/if}

<style>
  .bubble-layer {
    position: absolute;
    inset: 0;
    pointer-events: none;
    z-index: var(--z-dock);
    color: var(--ink);
  }
  .bubble-layer.overlay-mode {
    position: fixed;
    inset: auto;
  }
  .rail, .flyout {
    position: absolute;
    display: flex;
    flex-direction: column;
  }
  .controls, .card, .flyout {
    display: flex;
    pointer-events: auto;
    background: var(--paper);
    --ui-cutout-shadow: inset 0 0 0 1px var(--line);
    box-shadow: var(--ui-cutout-shadow);
  }
  /* Translucent rounded bubble cards with sheen and inset glow. */
  .controls, .card {
    align-items: center;
    background-color: color-mix(in srgb, var(--paper) 91%, transparent);
    background-image: linear-gradient(
      125deg,
      color-mix(in srgb, var(--control-white) 21%, transparent),
      transparent 42%,
      color-mix(in srgb, var(--ai-teal) 8%, transparent)
    );
    -webkit-backdrop-filter: blur(18px) saturate(130%);
    backdrop-filter: blur(18px) saturate(130%);
    box-shadow: var(--ui-cutout-shadow), var(--sheen);
  }
  .controls {
    align-self: flex-start;
    max-inline-size: 100%;
    block-size: 30px;
    padding: 2px 4px;
    border-radius: var(--r-full);
  }
  .rail :global(button.plain) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-block-size: 0;
    min-inline-size: 0;
    inline-size: 27px;
    block-size: 26px;
    padding: 0;
    border-radius: var(--r-circle);
    color: var(--muted);
  }
  .rail :global(button.plain:hover:enabled:not(.page)) {
    background: var(--hover);
  }
  .controls :global(button.grip) {
    cursor: grab;
    touch-action: none;
    inline-size: 32px;
  }
  .controls :global(button.grip:active) {
    cursor: grabbing;
  }
  .controls :global(button[aria-expanded='true']:not(.grip)) {
    background: var(--pill);
  }
  .tree {
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
    margin-block-start: 8px;
  }
  .card {
    block-size: 40px;
    border-radius: calc(var(--r-card) + 1px);
    padding-block: 0;
    padding-inline: 0 6px;
    overflow: hidden;
  }
  .card + .card.root {
    margin-block-start: 8px;
  }
  .card.active {
    background-color: color-mix(in srgb, var(--paper) 90%, var(--chrome-phosphor));
    --ui-page-glow-shadow: inset 0 0 0 1px var(--chrome-bezel),
      inset 0 0 14px color-mix(in srgb, var(--chrome-phosphor) 16%, transparent),
      var(--sheen);
    box-shadow: var(--ui-page-glow-shadow);
  }
  /* Pointer clicks can leave focus on a page after the pointer leaves.
     Only keyboard focus should hold the reveal open. */
  @media (prefers-contrast: no-preference) and (forced-colors: none) {
    .rail.idle:not(:hover, :has(:focus-visible)) .card:not(.active) {
      background-color: color-mix(in srgb, var(--muted) 20%, transparent);
      box-shadow: var(--ui-cutout-shadow), var(--sheen);
      & :global(button) { opacity: .28; }
      @media (prefers-reduced-motion: no-preference) {
        transition: background-color 650ms ease, box-shadow 650ms ease;
        & :global(button) { transition: opacity 650ms ease; }
      }
    }
  }
  @media (prefers-contrast: more), (forced-colors: active) {
    .card, .controls { background: var(--paper); border: 1px solid currentColor; }
    .card.active { border-width: 2px; }
  }
  .card :global(button.page) {
    flex: 1 1 auto;
    min-inline-size: 0;
    justify-content: flex-start;
    block-size: 100%;
    gap: 9px;
    padding-block: 0;
    padding-inline: 12px 5px;
    border-radius: calc(var(--r-card) + 1px);
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
    background: transparent;
  }
  .card:not(.active):hover {
    background-color: color-mix(in srgb, var(--paper) 94%, var(--ink));
  }
  .card :global(.page .page-title) {
    flex: 1 1 auto;
    min-inline-size: 0;
    text-align: start;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .rail img,
  .flyout img {
    flex: none;
    border-radius: var(--r-paper);
  }
  .actions {
    display: flex;
    flex: none;
    opacity: 0;
    pointer-events: none;
  }
  .card:is(:hover, :has(:focus-visible)) .actions {
    opacity: 1;
    pointer-events: auto;
  }
  .actions :global(button),
  .card :global(button.fold) {
    flex: none;
  }
  .flyout {
    max-block-size: calc(100% - 16px);
    overflow: hidden;
    background: var(--chrome);
    border-radius: var(--r-modal);
    padding: 6px;
    gap: 6px;
  }
  .heading {
    display: flex;
    align-items: center;
    flex: none;
    justify-content: space-between;
    padding-inline: 6px 2px;
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }
  .search-field {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    block-size: 30px;
    padding-inline: 10px 4px;
    border-radius: var(--r-full);
    background: var(--surface);
    color: var(--muted);
  }
  .search-field:focus-within {
    background: var(--paper);
  }
  .search-field :global(.search-input) {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    padding: 0;
    border: 0;
    background: transparent;
    font-size: var(--fs-12);
    color: var(--ink);
  }
  .search-field :global(.search-input:focus-visible),
  .search-field :global(.search-input:hover) {
    border-color: transparent;
    outline: none;
    box-shadow: none;
  }
  .search-results {
    flex: 1 1 auto;
    min-block-size: 0;
    max-block-size: 260px;
    overflow-y: auto;
    overscroll-behavior: contain;
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
  }
  .search-empty {
    margin: 8px 0;
    text-align: center;
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .search-results :global(.search-row) {
    flex: none;
    inline-size: 100%;
    justify-content: flex-start;
    gap: 8px;
    padding: 6px 8px;
    border-radius: var(--r-control);
    text-align: start;
    font-weight: 450;
    color: var(--ink);
  }
  .search-results :global(.search-row[aria-current='page']) {
    background: var(--selection);
    color: var(--accent);
  }
  .search-row-text {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .search-row-title,
  .search-row-site {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .search-row-title {
    font-size: var(--fs-12);
    color: var(--ink);
  }
  .search-row-site {
    font-size: var(--fs-11);
    color: var(--muted);
  }
</style>
