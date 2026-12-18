<script lang="ts">
  import { onDestroy, tick } from 'svelte'
  import {
    Check, ChevronDown, ChevronRight, Compass, FilePlus2, Globe, LocateFixed,
    MessageSquare, MessageSquarePlus, PanelRight, Search, Shield,
    ShieldOff, SlidersHorizontal, VectorSquare, X,
  } from '@lucide/svelte'
  import { sendToCanvas } from '../canvas/sendToCanvas.svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import { contextMenu, type MenuEntry } from '../stores/contextMenu.svelte'
  import { trailPageRows, type TrailNode } from './trail'

  let {
    store = browserStore,
    compact = false,
    mode = 'search',
    ondismiss,
    onswitchsurface,
  }: {
    store?: BrowserStore
    compact?: boolean
    mode?: 'tools' | 'search'
    ondismiss?: () => void
    onswitchsurface?: () => void
  } = $props()

  let query = $state('')
  let search = $state<HTMLInputElement>()!
  let list = $state<HTMLDivElement>()!
  let listHeight = $state(0)
  let savedNodeId = $state('')
  let savedTimer: ReturnType<typeof setTimeout>
  let failed = $state.raw(new Set<string>())
  const filter = $derived(query.trim().toLowerCase())
  const activeId = $derived(store.activeTrailNode?.id)
  const RASTER_FAVICON_DATA_RE = /^data:image\/(?:png|jpeg|jpg|gif|webp|x-icon|vnd\.microsoft\.icon);base64,/i

  function safeFaviconUrl(raw: string | undefined): string {
    const trimmed = (raw ?? '').trim()
    if (!trimmed) return ''
    if (RASTER_FAVICON_DATA_RE.test(trimmed)) return trimmed
    try {
      const parsed = new URL(trimmed)
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return ''
      const host = parsed.hostname.toLowerCase().replace(/\.$/, '').replace(/^\[|\]$/g, '')
      if (
        !host ||
        host === 'localhost' ||
        host.endsWith('.localhost') ||
        host === '::1' ||
        host === '::' ||
        host.startsWith('127.') ||
        host.startsWith('0.') ||
        host.startsWith('::ffff:127.') ||
        host.startsWith('::ffff:7f')
      ) {
        return ''
      }
      return parsed.toString()
    } catch {
      return ''
    }
  }

  const rows = $derived.by(() => {
    const items = filter ? store.flatTrailItems : store.visibleTrailItems
    return trailPageRows(items, filter).map(row => ({ ...row, favicon: safeFaviconUrl(store.trailNodeFavicon(row.node)) }))
  })
  const groups = $derived.by(() => {
    const stacks: { id: string; start: number; pages: Array<(typeof rows)[number]> }[] = []
    rows.forEach((row, index) => {
      const stack = stacks.at(-1)
      if (stack?.id === row.rootId) stack.pages.push(row)
      else stacks.push({ id: row.rootId, start: index, pages: [row] })
    })
    return stacks
  })
  const adBlockActive = $derived(store.settings.adBlockEnabled && store.adBlockStatus.enabled && !store.effectiveAdBlockPaused)
  const zoomPercent = $derived(Math.round((store.activeTab?.zoomFactor ?? store.settings.defaultZoom ?? 1) * 100))

  onDestroy(() => clearTimeout(savedTimer))

  $effect(() => {
    if (!listHeight || !list) return
    if (filter) list.scrollTop = 0
    else if (activeId) list.querySelector('[aria-current="page"]')?.scrollIntoView({ block: 'nearest' })
  })

  async function revealCurrentPage() {
    if (!activeId) return
    store.expandAncestorsOf(activeId)
    await tick()
    list.querySelector<HTMLButtonElement>('[aria-current="page"]')?.focus()
  }

  function clearSearch() {
    query = ''
    search.focus()
  }

  function select(id: string) {
    query = ''
    void store.switchTrailNode(id)
    ondismiss?.()
  }

  function handleSearch(event: KeyboardEvent) {
    if (event.isComposing || event.defaultPrevented) return
    if (event.key === 'Escape' && query) {
      event.preventDefault()
      clearSearch()
    } else if (rows.length && event.key === 'Enter') {
      event.preventDefault()
      select(rows[0].node.id)
    } else if (event.key === 'ArrowDown') {
      event.preventDefault()
      list.querySelector<HTMLButtonElement>('.trail-select')?.focus()
    }
  }

  async function move(event: KeyboardEvent, index: number) {
    if (event.altKey || event.metaKey || event.ctrlKey || event.isComposing) return
    const row = rows[index]
    let target = index
    switch (event.key) {
      case 'ArrowUp': target--; break
      case 'ArrowDown': target++; break
      case 'Home': target = 0; break
      case 'End': target = rows.length - 1; break
      case 'ArrowLeft':
      case 'ArrowRight': {
        if (filter) return
        const expand = event.key === 'ArrowRight'
        if (row.childCount && expand === store.isTrailNodeCollapsed(row.node.id)) {
          store.toggleTrailNodeCollapsed(row.node.id)
        } else if (expand && row.childCount) target++
        else if (!expand) {
          const parent = row.node.parentId
          target = rows.findIndex(r => r.node.id === parent)
        }
        break
      }
      default: return
    }
    event.preventDefault()
    await tick()
    if (target === -1) search.focus()
    else list.querySelectorAll<HTMLButtonElement>('.trail-select')[target]?.focus()
  }

  async function savePage(id: string) {
    if (await store.extractTrailNode(id)) {
      savedNodeId = id
      clearTimeout(savedTimer)
      savedTimer = setTimeout(() => { savedNodeId = '' }, 1800)
    }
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
        label: 'Add to Canvas…',
        icon: VectorSquare,
        run: () => {
          const docId = store.activeFile?.id || ''
          sendToCanvas.open([{
            cardKind: docId ? 'browser' : 'url',
            docId: docId || undefined,
            url: node.url || undefined,
            title: node.title || node.url || 'Browser page',
            target: {
              ...(docId ? { browserDocId: docId } : {}),
              trailNodeId: node.id,
            },
          }])
        },
      })
      entries.push({
        label: 'Save page',
        icon: FilePlus2,
        run: () => void savePage(node.id),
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
</script>

<div class="browser-sidebar" data-browser-trail-panel>
  {#if mode === 'search'}
  <div class="filter">
    <Search size={13} />
    <input bind:this={search} bind:value={query} onkeydown={handleSearch} dir="auto"
      placeholder="Search pages" aria-label="Search pages" />
    {#if !filter && activeId && !rows.some(row => row.node.id === activeId)}
      <button class="ghost icon sm reveal" title="Reveal active tab" aria-label="Reveal active tab" onclick={revealCurrentPage}>
        <LocateFixed size={15} />
      </button>
    {:else if query}
      <button class="ghost icon sm" aria-label="Clear search" onclick={clearSearch}><X size={13} /></button>
    {/if}
  </div>

  <div class="pages" bind:this={list} bind:clientHeight={listHeight}>
    {#if !rows.length}
      <p role="status">{filter ? 'No matches' : 'No pages yet'}</p>
    {:else}
      <div class="stacks" role="list" aria-label="Trail pages">
        {#each groups as group (group.id)}
          <div role="listitem" class="stack" class:grouped={group.pages[0].childCount > 0}>
            {#each group.pages as row, index (row.node.id)}
              {@const id = row.node.id}
              {@const collapsed = store.isTrailNodeCollapsed(id)}
              {@const engineBadge = nonDefaultEngineLabel(id)}
              <!-- svelte-ignore a11y_no_static_element_interactions -->
              <div class="page" class:active={id === activeId} data-trail-node={id}
                draggable="true"
                ondragstart={event => {
                  if (!event.dataTransfer) return
                  const docId = store.activeFile?.id || ''
                  event.dataTransfer.setData('application/x-edzet-browser-node', JSON.stringify({
                    docId,
                    nodeId: id,
                    title: row.node.title || row.title,
                    url: row.node.url,
                    faviconUrl: row.favicon || '',
                  }))
                  event.dataTransfer.effectAllowed = 'copy'
                }}
                oncontextmenu={event => openNodeMenu(event, row.node)}>
                <button class="ghost trail-select" aria-current={id === activeId ? 'page' : undefined}
                  title={[row.node.title || row.title, row.node.url, engineBadge && `Engine: ${engineBadge}`, row.parentTitle && 'From ' + row.parentTitle].filter(Boolean).join('\n')}
                  onkeydown={event => void move(event, group.start + index)} onclick={() => select(id)}>
                  <span class="trail-title" dir="auto">{row.title}</span>
                  <span class="metadata">
                    {#if row.favicon && !failed.has(row.favicon)}
                      <img alt="" width="13" height="13" src={row.favicon} onerror={() => { failed = new Set(failed).add(row.favicon) }} />
                    {:else}
                      <Globe size={13} strokeWidth={1.65} />
                    {/if}
                    {#if row.site}<span class="trail-site" dir="auto">{row.site}</span>{/if}
                    {#if engineBadge}
                      <span class="engine-badge" data-engine-badge>{engineBadge}</span>
                    {/if}
                    {#if row.annotationCount}
                      <span class="note-count" class:warning={row.unanchoredCount}
                        title={row.annotationCount + ' notes, ' + row.unanchoredCount + ' unanchored'}>
                        <MessageSquare size={11} />{row.annotationCount}
                      </span>
                    {/if}
                  </span>
                </button>
                {#if row.childCount}
                  <button class="ghost disclosure" aria-expanded={!collapsed}
                    aria-label={(collapsed ? 'Expand ' : 'Collapse ') + row.title + ', ' + row.childCount + ' direct ' + (row.childCount === 1 ? 'child' : 'children')}
                    title={collapsed ? 'Expand branch' : 'Collapse branch'}
                    onclick={() => store.toggleTrailNodeCollapsed(id)}>
                    {row.childCount}
                    {#if collapsed}<ChevronRight size={13} />{:else}<ChevronDown size={13} />{/if}
                  </button>
                {/if}
                <div class="actions" class:saved={savedNodeId === id}>
                  {#if store.activeFile}
                    <button class="ghost icon sm" title={savedNodeId === id ? 'Saved as standalone browser file' : 'Save page as standalone browser file'}
                      aria-label={'Save ' + row.title + ' as standalone browser file'} onclick={() => void savePage(id)}>
                      {#if savedNodeId === id}<Check size={14} />{:else}<FilePlus2 size={14} />{/if}
                    </button>
                  {/if}
                  <button class="ghost icon sm" title="Close page" aria-label={'Close ' + row.title}
                    onclick={() => void store.closeTrailNode(id)}>
                    <X size={14} />
                  </button>
                </div>
              </div>
            {/each}
          </div>
        {/each}
      </div>
    {/if}
  </div>

  {:else}
  <div class="tools" role="group" aria-label="Browser tools">
    <button class="ghost sm" disabled={!store.activeTab} aria-pressed={store.pinModeActive}
      title={store.pinModeActive ? 'Cancel pin mode (Esc)' : 'Pin a note to any page element (Cmd/Ctrl+Shift+M)'}
      onclick={() => store.pinModeActive ? void store.cancelPinMode() : void store.startPinMode()}>
      <MessageSquarePlus size={14} />{store.pinModeActive ? 'Cancel pin' : 'Pin note'}
    </button>
    <button class="ghost sm" aria-pressed={store.commentsPanelOpen}
      title={store.activeNodeAnnotations.length + ' on this page, ' + store.unanchoredCount + ' unanchored'}
      onclick={() => store.toggleCommentsPanel()}>
      <MessageSquare size={14} />Notes
      {#if store.allAnnotations.length}<span>{store.allAnnotations.length}</span>{/if}
    </button>
    <button class="ghost sm" disabled={!store.activeTab} aria-pressed={store.findOpen}
      title="Find in page (Cmd/Ctrl+F)" onclick={() => store.findOpen ? void store.closeFind() : store.openFind()}>
      <Search size={14} />Find
    </button>
    <button class="ghost sm" aria-expanded={store.activeToolbarBar === 'view'} title="Zoom, appearance, and viewport"
      onclick={() => store.toggleToolbarBar('view')}>
      <SlidersHorizontal size={14} />View <span class="zoom">{zoomPercent}%</span>
    </button>
    <button class="ghost sm" aria-expanded={store.activeToolbarBar === 'adblock'}
      title={adBlockActive ? store.effectiveBlockedCount + ' blocked on this page' : 'Ad blocker paused or off'}
      onclick={() => store.toggleToolbarBar('adblock')}>
      {#if adBlockActive}<Shield size={14} />{:else}<ShieldOff size={14} />{/if}Ad blocker
    </button>
    {#if store.engines.length > 1}
      <button class="ghost sm" disabled={!store.activeTab} aria-expanded={store.activeToolbarBar === 'engine'}
        title="Switch browser engine"
        onclick={() => store.toggleToolbarBar('engine')}>
        {#if store.activeTabEngine === 'webkit'}<Compass size={14} />{:else}<Globe size={14} />{/if}Engine
      </button>
    {/if}
    {#if !compact}
      <button class="ghost sm" title="Dock to side pane" onclick={() => {
        if (onswitchsurface) onswitchsurface()
        else store.openSidePane()
      }}>
        <PanelRight size={14} />Dock
      </button>
    {/if}
  </div>
  {/if}
</div>

<style>
  .browser-sidebar {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    min-block-size: 0;
    background: var(--chrome);
    container-type: inline-size;
    overflow: auto;
  }
  .metadata, .actions, .note-count {
    display: flex;
    align-items: center;
  }
  .tools button {
    font-size: var(--fs-12);
    gap: 5px;
    padding-inline: 6px;
  }
  .filter {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) var(--h-compact);
    align-items: center;
    flex: none;
    margin: 0 8px 7px;
    padding-inline: 10px 2px;
    gap: 6px;
    block-size: 30px;
    background: var(--surface);
    border-radius: 16px;
    color: var(--muted);
  }
  .filter:focus-within { background: var(--paper); }
  .filter input {
    min-inline-size: 0;
    font-size: var(--fs-12);
    background: transparent;
    padding: 0;
    border: none;
    outline: none;
    box-shadow: none;
  }
  .filter button.reveal { color: var(--accent); }
  .pages {
    flex: 1 1 auto;
    min-block-size: 65px;
    overflow: auto;
  }
  .pages p {
    text-align: center;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .stacks {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 2px 8px 8px;
  }
  .stack {
    flex: none;
    border-radius: 14px;
    background: color-mix(in srgb, var(--surface) 62%, var(--chrome));
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .stack.grouped { padding: 4px; }
  .page {
    position: relative;
    display: flex;
    align-items: flex-start;
    color: var(--muted);
    border-radius: inherit;
  }
  .grouped .page {
    border-radius: 10px;
    margin-block-end: 3px;
  }
  .grouped .page:last-child { margin-block-end: 0; }
  .grouped .page + .page { background: var(--chrome); }
  .stack .page:hover, .stack .page:focus-within {
    background: color-mix(in srgb, var(--chrome), var(--ink) 7%);
  }
  .stack .page.active {
    background: light-dark(var(--elevated), color-mix(in srgb, var(--ink) 12%, var(--chrome)));
    box-shadow: 0 2px 5px rgb(0 0 0 / 9%);
  }
  button.disclosure {
    flex: none;
    margin: 4px 6px 0 0;
    padding: 0 5px 0 8px;
    min-block-size: 22px;
    border-radius: 20px;
    gap: 3px;
    background: color-mix(in srgb, var(--ink) 7%, transparent);
    color: var(--ink);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
  }
  .disclosure.ghost:hover:not(:disabled) { background: var(--pressed); }
  .trail-select.ghost, .trail-select.ghost:hover:not(:disabled) {
    display: block;
    background: transparent;
    color: inherit;
    flex: 1;
    min-inline-size: 0;
    padding: 7px 10px;
    text-align: start;
    font-weight: 400;
    white-space: normal;
    border-radius: inherit;
  }
  .trail-title {
    display: -webkit-box;
    line-clamp: 2;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    overflow-wrap: anywhere;
    line-height: 1.4;
    color: var(--ink);
    font-size: var(--fs-13);
  }
  .active .trail-title, .grouped .page:first-child .trail-title { font-weight: 600; }
  .metadata {
    margin-block-start: 3px;
    gap: 5px;
    font-size: var(--fs-11);
    line-height: 15px;
  }
  .trail-title:dir(rtl) + .metadata { justify-content: flex-end; }
  .metadata img { flex: none; border-radius: 3px; }
  .trail-site {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .engine-badge {
    flex: none;
    padding: 0 5px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: 10px;
    font-weight: 500;
    line-height: 15px;
    white-space: nowrap;
  }
  .note-count { gap: 3px; }
  .warning { color: var(--warning); }
  .actions {
    position: absolute;
    inset-block-end: 2px;
    inset-inline-end: 5px;
    opacity: 0;
    pointer-events: none;
  }
  .page:hover .actions, .page:focus-within .actions, .actions.saved {
    opacity: 1;
    pointer-events: auto;
  }
  .page:is(:hover, :focus-within, :has(.saved)):not(:has(.disclosure)) .metadata {
    padding-inline-end: 42px;
  }
  @media (hover: none) {
    .actions { opacity: 1; pointer-events: auto; }
    .page:not(:has(.disclosure)) .metadata { padding-inline-end: 42px; }
  }
  .actions button.icon {
    padding: 0;
    inline-size: 22px;
    min-block-size: 22px;
    block-size: 22px;
    border-radius: 7px;
  }
  .actions.saved button:first-child { color: var(--success); }
  .tools {
    flex: none;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 2px;
    background: var(--surface);
    border-radius: 14px;
    margin: 5px 8px 8px;
    padding: 4px;
  }
  .tools button {
    justify-content: flex-start;
    border-radius: 10px;
    font-weight: 450;
    color: var(--ink);
  }
  .tools span {
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .tools button:is([aria-pressed=true], [aria-expanded=true]) {
    background: var(--elevated);
    box-shadow: 0 1px 3px rgb(0 0 0 / 12%);
  }
  @container (max-width: 236px) {
    .tools .zoom { display: none; }
    .trail-title {
      line-clamp: 3;
      -webkit-line-clamp: 3;
    }
    .tools button { padding-inline: 3px; gap: 4px; }
  }
  @container (min-width: 320px) {
    .tools { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  }
</style>
