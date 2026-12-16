<script lang="ts">
  import { onDestroy, tick } from 'svelte'
  import {
    Check, ChevronDown, ChevronRight, Ellipsis, FilePlus2, Globe, GripHorizontal,
    LocateFixed, Minus, Plus, Search, X,
  } from '@lucide/svelte'
  import type { BrowserStore } from '../stores/browser.svelte'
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
  let frame: HTMLDivElement
  let rail: HTMLDivElement
  let flyout = $state<HTMLDivElement>()
  let width = $state(0)
  let height = $state(0)
  let railHeight = $state(0)
  let flyHeight = $state(0)
  let position = $state({ x: 0, y: 12, bottom: false })
  let mode = $state<'tools' | 'search' | null>(null)
  let preview = $state('')
  let anchor = $state(0)
  let saved = $state('')
  let timer: ReturnType<typeof setTimeout>
  let opener: HTMLButtonElement | undefined
  let drag: { id: number; x: number; y: number; moved: boolean } | undefined
  let ignoreClick = false

  const railWidth = $derived(expanded ? 72 : 40)
  const rangeX = $derived(Math.max(0, width - railWidth - 16))
  const rangeY = $derived(Math.max(0, height - railHeight - 16))
  const left = $derived(8 + Math.round(position.x * rangeX))
  // Keep the handle still as agent tabs arrive. Only the bottom snap tracks height.
  const top = $derived(8 + (position.bottom ? rangeY : Math.min(rangeY, Math.round(position.y))))
  const right = $derived(left + railWidth)
  const opensRight = $derived(width - right >= left)
  const space = $derived((opensRight ? width - right : left) - 8)
  const replace = $derived(!!mode && space < 188)
  const flyWidth = $derived(replace ? width - 16 : Math.min(space, mode ? 282 : 228))
  const flyLeft = $derived(replace ? 8 : opensRight ? right : left - flyWidth)
  const flyTop = $derived(Math.max(8, Math.min(height - flyHeight - 8, top + anchor - 30)))
  const item = $derived(preview ? rows.find(r => r.node.id === preview) : undefined)

  $effect(() => {
    try {
      const p = JSON.parse(localStorage.getItem(key) ?? 'null')
      if (p && Number.isFinite(p.x) && Number.isFinite(p.y)) {
        position = { x: clamp(p.x), y: Math.max(0, p.y), bottom: p.bottom === true }
      }
    } catch { /* Storage is optional. */ }
  })
  $effect(() => {
    if (!expanded) { mode = null; preview = '' }
  })
  $effect(() => {
    // Position-only changes do not trigger ResizeObserver.
    void [left, top, railHeight, expanded, flyout, flyTop, flyLeft, flyWidth, flyHeight]
    onchange()
  })
  $effect(() => {
    if (expanded && railHeight && activeId) {
      rail.querySelector('[aria-current="page"]')?.scrollIntoView({ block: 'nearest' })
    }
  })
  onDestroy(() => clearTimeout(timer))

  function clamp(n: number) { return Math.max(0, Math.min(1, n)) }
  function persist() {
    try { localStorage.setItem(key, JSON.stringify(position)) } catch { /* Private storage. */ }
  }
  function begin(e: PointerEvent) {
    if (e.button !== 0) return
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
    if (!ignoreClick || !e.detail) store.toggleTrailPanel(compact ? 'side-pane' : 'workspace')
    ignoreClick = false
  }
  function dismiss(restore = true) {
    mode = null
    preview = ''
    if (restore) void tick().then(() => {
      opener?.focus({ preventScroll: true })
      // Returning focus from an action must not reopen the dismissed card.
      preview = ''
    })
  }
  function locate(button: HTMLButtonElement) {
    opener = button
    anchor = button.getBoundingClientRect().top - rail.getBoundingClientRect().top
  }
  async function open(next: 'tools' | 'search', button: HTMLButtonElement) {
    if (mode === next) return dismiss()
    locate(button)
    preview = ''
    mode = next
    await tick()
    flyout?.querySelector<HTMLElement>(next === 'search' ? 'input' : '.tools button:not(:disabled)')?.focus()
  }
  function inspect(id: string, button: HTMLButtonElement) {
    if (mode || drag) return
    clearTimeout(timer)
    if (preview === id) return
    locate(button)
    preview = id
    saved = ''
  }
  function leave() {
    clearTimeout(timer)
    timer = setTimeout(() => {
      if (!frame.querySelector('.bubble:focus-visible, .flyout:focus-within')) preview = ''
    }, 180)
  }
  function pages() { return rail.querySelectorAll<HTMLButtonElement>('[data-trail-node]') }
  async function reveal() {
    if (active) store.expandAncestorsOf(active.id)
    await tick()
    rail.querySelector<HTMLButtonElement>('[aria-current="page"]')?.focus()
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
      case 'F2':
        inspect(row.node.id, pages()[index])
        void tick().then(() => flyout?.querySelector('button')?.focus())
        break
      default: return
    }
    e.preventDefault()
    if (e.key !== 'F2') pages()[index]?.focus()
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
<div class="bubble-layer" role="group" aria-label="Pages" dir="ltr" bind:this={frame}
  bind:clientWidth={width} bind:clientHeight={height}
  onkeydown={e => {
    if (e.key === 'Escape' && !e.defaultPrevented && !e.isComposing && (mode || preview)) {
      e.preventDefault()
      dismiss()
    }
  }}
  onfocusout={leave} onpointerleave={leave}>
  <div class="rail" class:dot={!expanded} bind:this={rail} bind:offsetHeight={railHeight}
    style:left="{left}px" style:top="{top}px" style:width="{railWidth}px"
    style:visibility={replace ? 'hidden' : 'visible'} data-browser-cutout={replace ? undefined : 20}>
    <button class="ghost grip" onpointerdown={begin} onpointermove={move} onlostpointercapture={finish}
      onkeydown={reposition} onclick={toggle} aria-expanded={expanded}
      aria-label={expanded ? 'Move or collapse pages' : 'Expand pages'}
      title={expanded ? 'Drag or use arrows to move · Click to collapse' : 'Expand pages · Drag to move'}>
      {#if expanded}<GripHorizontal size={17} />{:else}{@render favicon(active)}{/if}
    </button>
    {#if expanded}
      <div class="pair">
        <button class="ghost" aria-label="Search pages" title="Search pages" aria-expanded={mode === 'search'}
          onclick={e => open('search', e.currentTarget)}><Search size={15}/></button>
        <button class="ghost" aria-label="New branch" title="New branch (Cmd/Ctrl+T)"
          onclick={() => void store.addNewTrailBranch()}><Plus size={17}/></button>
      </div>
      <div class="tree" data-browser-trail-panel onscroll={() => {
        if (opener?.matches(':focus-visible')) locate(opener)
        else preview = ''
      }}>
        {#each rows as row, i (row.node.id)}
          {@const info = formatTrailTitleAndSite(row.node.title, row.node.url)}
          <button class="ghost bubble" class:root={row.depth === 0} data-trail-node={row.node.id}
            style:margin-left="{Math.min(4,row.depth)*6 + 3}px"
            title={space <= 92 ? [info.title, info.site].join(' · ') : undefined}
            aria-label={[info.title, info.site].filter(Boolean).join(' · ')}
            aria-current={row.node.id === active?.id ? 'page' : undefined}
            aria-expanded={row.children.length ? !store.isTrailNodeCollapsed(row.node.id) : undefined}
            onpointermove={e => inspect(row.node.id, e.currentTarget)} onpointerleave={leave}
            aria-keyshortcuts="F2" onfocus={e => inspect(row.node.id, e.currentTarget)} onkeydown={e => navigate(e,i)}
            onclick={() => { mode = null; void store.switchTrailNode(row.node.id) }}>
            {@render favicon(row.node)}
            {#if row.children.length}
              <span>{#if store.isTrailNodeCollapsed(row.node.id)}<ChevronRight size={11}/>{:else}<ChevronDown size={11}/>{/if}</span>
            {/if}
          </button>
        {/each}
      </div>
      <div class="pair">
        {#if hidden}
          <button class="ghost" title="Reveal active tab" aria-label="Reveal active tab" onclick={reveal}><LocateFixed size={15}/></button>
        {:else}
          <button class="ghost" title="Collapse pages" aria-label="Collapse pages" onclick={toggle}><Minus size={15}/></button>
        {/if}
        <button class="ghost" title="Browser tools" aria-label="Browser tools" aria-expanded={mode === 'tools'}
          onclick={e => open('tools', e.currentTarget)}><Ellipsis size={17}/></button>
      </div>
    {/if}
  </div>
  {#if expanded && (mode || (item && space > 92))}
    <div class="flyout" bind:this={flyout} bind:offsetHeight={flyHeight} data-browser-cutout="14"
      style:left="{flyLeft}px" style:top="{flyTop}px" style:width="{flyWidth}px"
      onpointerenter={() => clearTimeout(timer)} onpointerleave={leave} role="group" aria-label="Page options">
      {#if mode}
        <div class="heading">{mode === 'tools' ? 'Browser tools' : 'Search pages'}
          <button class="ghost" aria-label="Close" onclick={() => dismiss()}><X size={14}/></button>
        </div>
        <BrowserSidebar {mode} {store} {compact} {onswitchsurface} ondismiss={() => dismiss()} />
      {:else if item}
        {@const node = item.node}
        {@const info = formatTrailTitleAndSite(node.title, node.url)}
        <div class="details">
          <strong dir="auto">{info.title}</strong>
          <small dir="auto">{info.site}</small>
          <div class="actions">
            {#if item.children.length}
              <button class="ghost" aria-expanded={!store.isTrailNodeCollapsed(node.id)}
                onclick={() => store.toggleTrailNodeCollapsed(node.id)}>
                {store.isTrailNodeCollapsed(node.id) ? 'Expand' : 'Fold'} {item.children.length}
              </button>
            {/if}
            <button class="ghost" title="Save page as standalone browser file" aria-label="Save page"
              onclick={async () => { if (await store.extractTrailNode(node.id)) saved = node.id }}>
              {#if saved === node.id}<Check size={14}/>{:else}<FilePlus2 size={14}/>{/if}
            </button>
            <button class="ghost" title="Close page" aria-label="Close page"
              onclick={() => void store.closeTrailNode(node.id)}><X size={14}/></button>
          </div>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .bubble-layer { position:absolute; inset:0; pointer-events:none; z-index:2; }
  .rail, .flyout {
    position:absolute; pointer-events:auto; display:flex; flex-direction:column;
    max-height:calc(100% - 16px); overflow:auto; overscroll-behavior:contain;
    background:var(--chrome); color:var(--ink); border-radius:20px;
    box-shadow:inset 0 0 0 1px var(--line), 0 3px 14px #0002;
    scrollbar-width:none; padding:4px;
  }
  .rail { align-items:center; }
  .rail.dot { height:40px; padding:0; }
  .rail button.ghost, .flyout button.ghost {
    flex:none; min-block-size:0; padding:0; width:29px; height:28px;
    border-radius:50%; font-size:var(--fs-11); color:var(--ink);
  }
  .rail button.grip { width:44px; height:20px; color:var(--muted); cursor:grab; touch-action:none; }
  .rail button.grip:active { cursor:grabbing; }
  .rail.dot button.grip { width:40px; height:40px; }
  .pair, .actions, .heading { display:flex; align-items:center; flex:none; justify-content:space-between; }
  .pair { width:60px; }
  .pair button[aria-expanded=true] { background:var(--pill); }
  .tree {
    width:100%; min-height:43px; overflow:auto; scrollbar-width:none; overscroll-behavior:contain;
    padding:4px 0; margin:3px 0; border-block:1px solid var(--line);
  }
  .tree button.bubble {
    display:flex; position:relative; width:34px; height:34px; background:var(--paper);
    box-shadow:inset 0 0 0 1px var(--line), 0 1px 2px #0001;
  }
  .bubble + .bubble { margin-top:4px; }
  .bubble + .bubble.root { margin-top:11px; }
  .bubble span {
    position:absolute; bottom:0; right:-2px; background:var(--surface);
    border-radius:50%; display:flex; padding:1px; box-shadow:0 0 0 1px var(--line);
  }
  .rail img { border-radius:4px; }
  .tree button[aria-current=page], .rail.dot {
    box-shadow:inset 0 0 0 1.6px light-dark(#218461,#60c69b);
  }
  .rail button:focus-visible, .flyout button:focus-visible { outline:2px solid var(--accent); outline-offset:-3px; }
  .flyout { border-radius:14px; padding:1px; }
  .heading { padding:3px 6px 0 12px; font-size:var(--fs-12); font-weight:600; }
  .details { padding:9px 11px 5px; font-size:var(--fs-13); }
  .details strong, .details small { display:block; white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
  .details small { color:var(--muted); margin-top:3px; }
  .actions { margin-top:5px; justify-content:flex-end; flex-wrap:wrap; }
  .actions button[aria-expanded] { margin-right:auto; width:auto; padding:0 6px; border-radius:10px; }
</style>
