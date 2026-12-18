<script lang="ts">
  import { onDestroy, tick, untrack } from 'svelte'
  import {
    Check, ChevronDown, ChevronRight, ChevronUp, Compass, Ellipsis, FilePlus2, Globe, GripHorizontal,
    LocateFixed, Plus, Search, X,
  } from '@lucide/svelte'
  import type { BrowserStore } from '../stores/browser.svelte'
  import { contextMenu, type MenuEntry } from '../stores/contextMenu.svelte'
  import { formatTrailTitleAndSite, type TrailNode } from './trail'
  import BrowserSidebar from './BrowserSidebar.svelte'

  let { store, compact, onswitchsurface, onchange }: {
    store: BrowserStore
    compact: boolean
    onswitchsurface?: () => void
    onchange: () => void
  } = $props()

  const key = $derived('edzet.browser.bubbles.' + (compact ? 'pane' : 'workspace'))
  const expanded = $derived(compact ? store.sidePaneTrailOpen : store.workspaceTrailOpen)
  const active = $derived(store.activeTrailNode)
  const activeId = $derived(active?.id)
  const rows = $derived(store.visibleTrailItems)
  const hidden = $derived(active && !rows.some(row => row.node.id === active?.id))
  let failed = $state.raw(new Set<string>())
  let rail: HTMLDivElement
  let flyout = $state<HTMLDivElement>()
  let width = $state(0)
  let height = $state(0)
  let railHeight = $state(0)
  let flyHeight = $state(0)
  let position = $state({ x: 0, y: 12, bottom: false })
  let mode = $state<'tools' | 'search' | null>(null)
  let offset = $state(0)
  // Keep whole cards in view. Each occupies one native cutout, with two
  // additional slots reserved for the handle and the optional flyout.
  const capacity = $derived(height ? Math.max(1, Math.min(16, Math.floor((height - 42) / 52))) : 16)
  const last = $derived(Math.max(0, rows.length - capacity))
  const start = $derived(Math.min(last, offset))
  const visible = $derived(rows.slice(start, start + capacity))
  const step = $derived(width < 400 ? 10 : 14)
  const indent = $derived(Math.min(4, Math.max(0, ...visible.map(r => r.depth))) * step)
  let saved = $state('')
  let savedTimer: ReturnType<typeof setTimeout> | undefined
  let ignoreClickTimer: ReturnType<typeof setTimeout> | undefined
  let opener: HTMLButtonElement | undefined
  let drag = $state.raw<{ id: number; x: number; y: number; moved: boolean }>()
  let revealed = $state(true)
  // Trail selections can reuse a native tab. Agent opens can also replace
  // the native tab before its trail changes. Ignore title/loading updates.
  const tabId = $derived(store.activeTab?.id)
  $effect(() => {
    revealed = true
    void [activeId, tabId]
    if (!expanded) return
    const timer = setTimeout(() => { revealed = false }, 2000)
    return () => clearTimeout(timer)
  })
  let ignoreClick = false

  const railWidth = $derived(expanded ? Math.min(Math.max(0, width - 16), (width < 480 ? 226 : 238) + indent) : 40)
  const rangeX = $derived(Math.max(0, width - railWidth - 16))
  const rangeY = $derived(Math.max(0, height - railHeight - 16))
  const left = $derived(8 + Math.round(position.x * rangeX))
  // Keep the handle still as agent tabs arrive. Only the bottom snap tracks height.
  const top = $derived(8 + (position.bottom ? rangeY : Math.min(rangeY, Math.round(position.y))))
  const right = $derived(left + railWidth)
  const opensRight = $derived(width - right >= left)
  const space = $derived((opensRight ? width - right : left) - 16)
  const replace = $derived(!!mode && space < 188)
  const flyWidth = $derived(replace ? width - 16 : Math.min(space, 282))
  const flyLeft = $derived(replace ? 8 : opensRight ? right + 8 : left - flyWidth - 8)
  const flyTop = $derived(Math.max(8, Math.min(height - flyHeight - 8, top)))

  $effect(() => {
    try {
      const p = JSON.parse(localStorage.getItem(key) ?? 'null')
      if (p && Number.isFinite(p.x) && Number.isFinite(p.y)) {
        position = { x: clamp(p.x), y: Math.max(0, p.y), bottom: p.bottom === true }
      }
    } catch { /* Storage is optional. */ }
  })
  $effect(() => {
    if (!expanded) mode = null
  })
  $effect(() => {
    if (!expanded || !mode) return
    const onOutside = (e: Event) => {
      const target = e.target as Node | null
      if (target && (flyout?.contains(target) || (target instanceof Element && target.closest('[data-bubble-flyout-trigger]')))) return
      dismiss(false)
    }
    const onWindowBlur = () => dismiss(false)
    document.addEventListener('pointerdown', onOutside, true)
    document.addEventListener('focusin', onOutside, true)
    window.addEventListener('blur', onWindowBlur)
    return () => {
      document.removeEventListener('pointerdown', onOutside, true)
      document.removeEventListener('focusin', onOutside, true)
      window.removeEventListener('blur', onWindowBlur)
    }
  })
  $effect(() => {
    // Moving or folding a branch can change cutouts without resizing the group.
    void [left, top, railHeight, railWidth, expanded, visible, step, hidden, flyout, flyTop, flyLeft, flyWidth, flyHeight]
    onchange()
  })
  onDestroy(() => {
    clearTimeout(savedTimer)
    clearTimeout(ignoreClickTimer)
    if (rail) onchange()
  })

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
    const selected = rows.findIndex(row => row.node.id === activeId)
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
    dismiss(false)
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
    if (!['ArrowUp','ArrowDown','ArrowLeft','ArrowRight'].includes(e.key)) return
    e.preventDefault()
    const step = e.shiftKey ? 1 : 0.08
    if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
      const dy = (e.key === 'ArrowUp' ? -step : step) * rangeY
      position.y = Math.max(0, Math.min(rangeY, top - 8 + dy))
      position.bottom = position.y === rangeY && rangeY > 0
    } else {
      position.x = clamp(position.x + (e.key === 'ArrowLeft' ? -step : step))
    }
    persist()
  }
  function toggle(e: MouseEvent) {
    clearTimeout(ignoreClickTimer)
    if (!ignoreClick || !e.detail) store.toggleTrailPanel(compact ? 'side-pane' : 'workspace')
    ignoreClick = false
  }
  function dismiss(restore = true) {
    mode = null
    if (restore) void tick().then(() => opener?.focus({ preventScroll: true }))
  }
  async function open(next: 'tools' | 'search', button: HTMLButtonElement) {
    if (mode === next) return dismiss()
    opener = button
    mode = next
    await tick()
    flyout?.querySelector<HTMLElement>(next === 'search' ? 'input' : '.tools button:not(:disabled)')?.focus()
  }
  async function focusPage(index: number) {
    if (!rows[index]) return
    show(index)
    await tick()
    rail.querySelectorAll<HTMLButtonElement>('[data-trail-node]')[index - start]?.focus()
  }
  async function reveal() {
    if (active) store.expandAncestorsOf(active.id)
    await tick()
    await focusPage(rows.findIndex(row => row.node.id === activeId))
  }
  function tabForNode(nodeId: string) {
    return store.liveTabForNode(nodeId) ?? (nodeId === activeId ? store.activeTab : null)
  }

  function nonDefaultEngineLabel(nodeId: string): string {
    if (store.engines.length <= 1) return ''
    const live = tabForNode(nodeId)
    const eng = (live?.engine ?? '').trim().toLowerCase()
    const def = (store.defaultEngine || store.settings.defaultEngine || '').trim().toLowerCase()
    if (!eng || !def || eng === def) return ''
    return store.engineDisplayName(eng)
  }

  function openNodeMenu(event: MouseEvent, node: TrailNode) {
    const live = tabForNode(node.id)
    const entries: MenuEntry[] = []
    if (store.engines.length > 1 && live) {
      const currentEng = (live.engine || store.defaultEngine || '').toLowerCase()
      for (const eng of store.engines) {
        const isCurrent = eng.id.toLowerCase() === currentEng
        const ready = eng.installed || eng.ready
        entries.push({
          label: isCurrent
            ? `${eng.displayName} (Active)`
            : ready
              ? `Switch to ${eng.displayName}`
              : `${eng.displayName} (Not installed)`,
          icon: eng.id === 'webkit' ? Compass : Globe,
          disabled: isCurrent || !ready || store.switchingTabId === live.id,
          run: () => void store.switchTabEngine(live.id, eng.id),
        })
      }
      entries.push('divider')
    }
    if (store.activeFile) {
      entries.push({
        label: 'Save page',
        icon: FilePlus2,
        run: async () => { if (await store.extractTrailNode(node.id)) markSaved(node.id) },
      })
    }
    entries.push({
      label: 'Close page',
      icon: X,
      danger: true,
      run: () => void store.closeTrailNode(node.id),
    })
    contextMenu.open(event, entries)
  }

  function navigate(e: KeyboardEvent, index: number) {
    if (e.altKey || e.metaKey || e.ctrlKey) return
    const row = rows[index]
    switch (e.key) {
      case 'Home': index = 0; break
      case 'End': index = rows.length - 1; break
      case 'ArrowUp': index--; break
      case 'ArrowDown': index++; break
      case 'ArrowLeft':
      case 'ArrowRight': {
        const expand = e.key === 'ArrowRight'
        if (row.children.length && expand === store.isTrailNodeCollapsed(row.node.id)) store.toggleTrailNodeCollapsed(row.node.id)
        else if (expand && row.children.length) index++
        else if (!expand) index = rows.findIndex(r => r.node.id === row.node.parentId)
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
</script>

{#snippet favicon(node: TrailNode | null)}
  {@const src = node && store.trailNodeFavicon(node)}
  {#if src && !failed.has(src) && /^(https?:|data:image\/)/i.test(src)}
    <img src={src} alt="" loading="lazy" referrerpolicy="no-referrer" width="17" height="17"
      onerror={() => { failed = new Set(failed).add(src) }} />
  {:else}
    <Globe size={16} strokeWidth={1.65} />
  {/if}
{/snippet}

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="bubble-layer" role="group" aria-label="Pages" dir="ltr"
  bind:clientWidth={width} bind:clientHeight={height}
  onkeydown={e => {
    if (e.key !== 'Escape' || e.defaultPrevented || e.isComposing) return
    if (mode) dismiss()
    else (e.target as HTMLElement).closest('.card')?.querySelector<HTMLButtonElement>('[data-trail-node]')?.focus()
  }}>
  <div class="rail" class:idle={!revealed && !drag && !mode && !!activeId} bind:this={rail} bind:offsetHeight={railHeight}
    style:left="{left}px" style:top="{top}px" style:width="{railWidth}px"
    style:visibility={replace ? 'hidden' : 'visible'}
    onwheel={wheel}>
    <div class="controls" class:dot={!expanded} data-browser-cutout={replace ? undefined : expanded ? 15 : 20}>
      <button class="ghost grip" onpointerdown={begin} onpointermove={move} onlostpointercapture={finish}
        onkeydown={reposition} onclick={toggle} aria-expanded={expanded}
        aria-label={expanded ? 'Move or collapse pages' : 'Expand pages'}
        title={expanded ? 'Drag or use arrows to move · Click to collapse' : 'Expand pages · Drag to move'}>
        {#if expanded}<GripHorizontal size={17} />{:else}{@render favicon(active)}{/if}
      </button>
      {#if expanded}
        <button class="ghost" aria-label="Search pages" title="Search pages" aria-expanded={mode === 'search'}
          data-bubble-flyout-trigger
          onclick={e => open('search', e.currentTarget)}><Search size={15}/></button>
        <button class="ghost" aria-label="New branch" title="New branch (Cmd/Ctrl+T)"
          onclick={() => void store.addNewTrailBranch()}><Plus size={17}/></button>
        {#if hidden}
          <button class="ghost" title="Reveal active tab" aria-label="Reveal active tab" onclick={reveal}><LocateFixed size={15}/></button>
        {/if}
        {#if last}
          <button class="ghost" title="Previous pages" aria-label="Previous pages" disabled={!start} onclick={() => scrollByRows(-capacity)}><ChevronUp size={15}/></button>
          <button class="ghost" title="Next pages" aria-label="Next pages" disabled={start === last} onclick={() => scrollByRows(capacity)}><ChevronDown size={15}/></button>
        {/if}
        <button class="ghost" title="Browser tools" aria-label="Browser tools" aria-expanded={mode === 'tools'}
          data-bubble-flyout-trigger
          onclick={e => open('tools', e.currentTarget)}><Ellipsis size={17}/></button>
      {/if}
    </div>
    {#if expanded}
      <div class="tree" data-browser-trail-panel>
        {#each visible as row, i (row.node.id)}
          {@const node = row.node}
          {@const info = formatTrailTitleAndSite(node.title, node.url)}
          {@const engineBadge = nonDefaultEngineLabel(node.id)}
          {@const label = [info.title, info.site, engineBadge].filter(Boolean).join(' · ')}
          {@const folded = store.isTrailNodeCollapsed(node.id)}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div class="card" class:root={!row.depth} class:active={node.id === activeId}
            data-browser-cutout={replace ? undefined : 13}
            style:margin-left="{Math.min(4, row.depth)*step}px" style:width="calc(100% - {indent}px)"
            oncontextmenu={e => openNodeMenu(e, node)}>
            <button class="ghost page" data-trail-node={node.id} title={label} aria-label={label}
              aria-current={node.id === activeId ? 'page' : undefined}
              aria-expanded={row.children.length ? !folded : undefined}
              aria-keyshortcuts="F2" onkeydown={e => navigate(e, start + i)}
              onclick={() => { mode = null; void store.switchTrailNode(node.id) }}>
              {@render favicon(node)}
              <span class="page-title" dir="auto">{info.title}</span>
              {#if engineBadge}
                <span class="engine-badge" data-engine-badge>{engineBadge}</span>
              {/if}
            </button>
            <div class="actions">
              <button class="ghost" title="Save page as standalone browser file" aria-label="Save page"
                onclick={async () => { if (await store.extractTrailNode(node.id)) markSaved(node.id) }}>
                {#if saved === node.id}<Check size={14}/>{:else}<FilePlus2 size={14}/>{/if}
              </button>
              <button class="ghost" title="Close page" aria-label="Close page"
                onclick={() => void store.closeTrailNode(node.id)}><X size={14}/></button>
            </div>
            {#if row.children.length}
              <button class="ghost fold" aria-expanded={!folded} title={folded ? 'Expand branch' : 'Fold branch'}
                aria-label={folded ? 'Expand branch' : 'Fold branch'} onclick={() => store.toggleTrailNodeCollapsed(node.id)}>
                {#if folded}<ChevronRight size={14}/>{:else}<ChevronDown size={14}/>{/if}
              </button>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
  </div>
  {#if expanded && mode}
    <div class="flyout" bind:this={flyout} bind:offsetHeight={flyHeight} data-browser-cutout="14"
      style:left="{flyLeft}px" style:top="{flyTop}px" style:width="{flyWidth}px" role="group" aria-label="Page options">
      <div class="heading">{mode === 'tools' ? 'Browser tools' : 'Search pages'}
        <button class="ghost" aria-label="Close" onclick={() => dismiss()}><X size={14}/></button>
      </div>
      <BrowserSidebar {mode} {store} {compact} {onswitchsurface} ondismiss={() => dismiss()} />
    </div>
  {/if}
</div>

<style>
  .bubble-layer { position:absolute; inset:0; pointer-events:none; z-index:2; color:var(--ink); }
  .rail, .flyout { position:absolute; display:flex; flex-direction:column; }
  .controls, .card, .flyout {
    display:flex; pointer-events:auto; background:var(--paper);
    box-shadow:inset 0 0 0 1px var(--line);
  }
  /* Native page masks expose the app surface, never the live web page.
     Keep the sheen and glow inside each cutout. */
  .controls, .card {
    align-items:center;
    background-color:color-mix(in srgb, var(--paper) 91%, transparent);
    background-image:linear-gradient(125deg, #ffffff36, transparent 42%, #74a5ac21);
    -webkit-backdrop-filter:blur(18px) saturate(130%);
    backdrop-filter:blur(18px) saturate(130%);
    box-shadow:inset 0 0 0 1px var(--line), inset 0 2px 1px #ffffff45;
  }
  .controls { align-self:flex-start; max-width:100%; height:30px; padding:2px 4px; border-radius:15px; }
  .controls.dot { width:40px; height:40px; border-radius:50%; padding:0; }
  .rail button.ghost, .heading button.ghost {
    min-block-size:0; min-width:0; width:27px; height:26px; padding:0;
    border-radius:50%; color:var(--muted);
  }
  .controls button.grip { cursor:grab; touch-action:none; width:32px; }
  .controls button.grip:active { cursor:grabbing; }
  .dot button.grip { width:40px; height:40px; }
  .controls button[aria-expanded=true]:not(.grip) { background:var(--pill); }
  .tree { margin-top:8px; }
  .card { height:40px; border-radius:13px; padding:0 6px 0 0; overflow:hidden; }
  .card + .card { margin-top:3px; }
  .card + .card.root { margin-top:12px; }
  .card.active, .controls.dot {
    background-color:color-mix(in srgb, var(--paper) 87%, var(--ai-green));
    box-shadow:inset 0 0 0 1.5px var(--ai-green),
      inset 0 0 14px color-mix(in srgb, var(--ai-green) 48%, transparent),
      inset 0 3px 3px #ffffff60;
  }
  /* Pointer clicks can leave focus on a page after the pointer leaves.
     Only keyboard focus should hold the reveal open. */
  @media (prefers-contrast: no-preference) and (forced-colors: none) {
    .rail.idle:not(:hover,:has(:focus-visible)) .card:not(.active) {
      background-color:light-dark(#97b2bb40, #748d952b);
      box-shadow:inset 0 0 0 1px #829da833, inset 0 2px 1px #ffffff32;
      & button { opacity:.28; }
      @media (prefers-reduced-motion: no-preference) {
        transition:background-color 650ms ease, box-shadow 650ms ease;
        & button { transition:opacity 650ms ease; }
      }
    }
  }
  @media (prefers-contrast: more), (forced-colors: active) {
    .card, .controls { background:var(--paper); border:1px solid currentColor; }
    .card.active, .controls.dot { border-width:2px; }
  }
  .card button.page {
    flex:1 1 auto; min-inline-size:0; justify-content:flex-start; height:100%; gap:9px; padding:0 5px 0 12px;
    border-radius:13px; color:var(--ink); font-size:var(--fs-13); font-weight:500;
    background:transparent;
  }
  .card.active button.page { font-weight:600; }
  .card:not(.active):hover { background-color:color-mix(in srgb, var(--paper) 94%, var(--ink)); }
  .page .page-title { flex:1 1 auto; min-inline-size:0; text-align:start; white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
  .engine-badge {
    flex:0 1 auto; min-inline-size:0; max-inline-size:76px; overflow:hidden; text-overflow:ellipsis;
    padding:1px 5px; border-radius:var(--r-chip);
    background:var(--surface); color:var(--muted);
    font-size:10.5px; font-weight:500; line-height:1.35; white-space:nowrap;
  }
  .card:is(:hover,:has(:focus-visible)) .engine-badge { display:none; }
  .rail img { flex:none; border-radius:4px; }
  .actions { display:flex; flex:none; width:0; opacity:0; overflow:hidden; pointer-events:none; }
  .card:is(:hover,:has(:focus-visible)) .actions { width:auto; opacity:1; overflow:visible; pointer-events:auto; }
  .actions button, .card button.fold { flex:none; }
  .flyout {
    max-height:calc(100% - 16px); overflow:auto; overscroll-behavior:contain;
    background:var(--chrome); border-radius:14px; padding:1px;
  }
  .heading {
    display:flex; align-items:center; flex:none; justify-content:space-between;
    padding:3px 6px 0 12px; font-size:var(--fs-12); font-weight:600;
  }
</style>
