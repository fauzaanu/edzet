<script lang="ts">
  import { onDestroy, tick } from 'svelte'
  import {
    Check, ChevronDown, ChevronRight, CornerDownRight, FilePlus2, GitFork, Globe, LocateFixed,
    MessageSquare, MessageSquarePlus, PanelRight, Plus, Search, Shield,
    ShieldOff, SlidersHorizontal, X,
  } from '@lucide/svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import { formatTrailTitleAndSite, trailPageRows } from './trail'

  let {
    store = browserStore,
    compact = false,
    onswitchsurface,
  }: {
    store?: BrowserStore
    compact?: boolean
    onswitchsurface?: () => void
  } = $props()

  let query = $state('')
  let search: HTMLInputElement
  let list: HTMLDivElement
  let listHeight = $state(0)
  let savedNodeId = $state('')
  let savedTimer: ReturnType<typeof setTimeout>
  let failed = $state.raw(new Set<string>())
  const hasFile = $derived(Boolean(store.activeFile))
  const filter = $derived(query.trim().toLowerCase())
  const activeId = $derived(hasFile ? store.activeTrailNode?.id : store.activeTab?.id)
  const rows = $derived.by(() => {
    if (hasFile) {
      const items = filter ? store.flatTrailItems : store.visibleTrailItems
      return trailPageRows(items, filter).map(row => ({ ...row, favicon: store.trailNodeFavicon(row.node) }))
    }
    return store.tabs
      .filter(tab => !filter || [tab.title, tab.url].some(value => value.toLowerCase().includes(filter)))
      .map(tab => ({
        node: tab, ...formatTrailTitleAndSite(tab.title, tab.url), favicon: tab.faviconUrl?.trim() || '',
        parentTitle: '', indent: 0, expandable: false, branch: false, fork: false, annotationCount: 0, unanchoredCount: 0,
      }))
  })
  const adBlockActive = $derived(store.settings.adBlockEnabled && store.adBlockStatus.enabled && !store.effectiveAdBlockPaused)
  const zoomPercent = $derived(Math.round((store.activeTab?.zoomFactor ?? store.settings.defaultZoom ?? 1) * 100))

  onDestroy(() => clearTimeout(savedTimer))

  $effect(() => {
    if (!listHeight) return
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
    if (hasFile) void store.switchTrailNode(id)
    else void store.activateTab(id)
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
        if (!hasFile || filter || !('parentId' in row.node)) return
        const expand = event.key === 'ArrowRight'
        if (row.expandable && expand === store.isTrailNodeCollapsed(row.node.id)) {
          store.toggleTrailNodeCollapsed(row.node.id)
        } else if (expand && row.expandable) target++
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
</script>

<div class="browser-sidebar" data-browser-trail-panel>
  <div class="pages-header">
    <strong>{hasFile ? 'Pages' : 'Tabs'}</strong>
    <button class="ghost sm" title={hasFile ? 'New branch (Cmd/Ctrl+T)' : 'New tab (Cmd/Ctrl+T)'}
      onclick={() => {
        query = ''
        if (hasFile) void store.addNewTrailBranch()
        else void store.openTab({ activate: true })
      }}>
      <Plus size={14} />{hasFile ? 'New branch' : 'New tab'}
    </button>
  </div>
  <div class="filter">
    <Search size={13} />
    <input bind:this={search} bind:value={query} onkeydown={handleSearch} dir="auto"
      placeholder={hasFile ? 'Search pages' : 'Search tabs'} aria-label={hasFile ? 'Search pages' : 'Search tabs'} />
    {#if query}
      <button class="ghost icon sm" aria-label="Clear search" onclick={clearSearch}><X size={13} /></button>
    {/if}
  </div>

  {#if hasFile && !filter && activeId && !rows.some(row => row.node.id === activeId)}
    <button class="ghost sm reveal" onclick={revealCurrentPage}>
      <LocateFixed size={13} />Reveal current page
    </button>
  {/if}
  <div class="pages" bind:this={list} bind:clientHeight={listHeight}>
    {#if !rows.length}
      <p role="status">{filter ? 'No matches' : hasFile ? 'No pages yet' : 'No open tabs'}</p>
    {:else}
      <ul aria-label={hasFile ? 'Trail pages' : 'Open tabs'}>
        {#each rows as row, index (row.node.id)}
          {@const id = row.node.id}
          {@const collapsed = row.expandable && store.isTrailNodeCollapsed(id)}
          <li class:active={id === activeId} class:root={hasFile && !row.parentTitle && !filter}
            style:--indent={row.indent} data-trail-node={id}>
            {#if row.expandable}
              <button class="ghost icon disclosure" aria-expanded={!collapsed}
                aria-label={(collapsed ? 'Expand ' : 'Collapse ') + row.title}
                title={collapsed ? 'Expand branch' : 'Collapse branch'}
                onclick={() => store.toggleTrailNodeCollapsed(id)}>
                {#if collapsed}<ChevronRight size={13} />{:else}<ChevronDown size={13} />{/if}
              </button>
            {:else if hasFile && !filter}
              <span class="connector">{#if row.branch}<CornerDownRight size={12} />{/if}</span>
            {/if}
            <button class="ghost trail-select" aria-current={id === activeId ? 'page' : undefined}
              title={[row.node.title || row.title, row.node.url, row.parentTitle && 'From ' + row.parentTitle].filter(Boolean).join('\n')}
              onkeydown={event => void move(event, index)} onclick={() => select(id)}>
              {#if row.favicon && !failed.has(row.favicon)}
                <img alt="" width="14" height="14" src={row.favicon} onerror={() => { failed = new Set(failed).add(row.favicon) }} />
              {:else if row.fork}
                <GitFork size={14} strokeWidth={1.65} />
              {:else}
                <Globe size={14} strokeWidth={1.65} />
              {/if}
              <span class="text" dir="auto">
                <span class="trail-title">{row.title}</span>
                {#if row.site}<span class="trail-site">{row.site}</span>{/if}
              </span>
              {#if row.annotationCount}
                <span class="note-count" class:warning={row.unanchoredCount}
                  title={row.annotationCount + ' notes, ' + row.unanchoredCount + ' unanchored'}>
                  <MessageSquare size={11} />{row.annotationCount}
                </span>
              {/if}
            </button>
            <div class="actions" class:saved={savedNodeId === id}>
              {#if hasFile}
                <button class="ghost icon sm" title={savedNodeId === id ? 'Saved as standalone browser file' : 'Save page as standalone browser file'}
                  aria-label={'Save ' + row.title + ' as standalone browser file'} onclick={() => void savePage(id)}>
                  {#if savedNodeId === id}<Check size={14} />{:else}<FilePlus2 size={14} />{/if}
                </button>
              {/if}
              <button class="ghost icon sm" title={hasFile ? 'Close page' : 'Close tab'} aria-label={'Close ' + row.title}
                onclick={() => hasFile ? void store.closeTrailNode(id) : void store.closeTab(id)}>
                <X size={14} />
              </button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  </div>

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
    {#if !compact}
      <button class="ghost sm" title="Dock to side pane" onclick={() => {
        if (onswitchsurface) onswitchsurface()
        else store.openSidePane()
      }}>
        <PanelRight size={14} />Dock
      </button>
    {/if}
  </div>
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
  .pages-header, .filter, li, .connector, .actions, .note-count {
    display: flex;
    align-items: center;
  }
  .pages-header {
    justify-content: space-between;
    padding: 5px 5px 4px 12px;
    font-size: var(--fs-13);
  }
  .pages-header button, .tools button {
    font-size: var(--fs-12);
    gap: 5px;
    padding-inline: 6px;
  }
  .filter {
    flex: none;
    margin: 0 8px 7px;
    padding-inline: 7px 2px;
    gap: 6px;
    block-size: 28px;
    background: var(--surface);
    border-radius: var(--r-control);
    color: var(--muted);
  }
  .filter:focus-within { outline: 1px solid var(--focus-ring); }
  .filter input {
    flex: 1;
    min-inline-size: 0;
    font-size: var(--fs-12);
    background: transparent;
    padding: 0;
    border: none;
    outline: none;
    box-shadow: none;
  }
  .reveal {
    flex: none;
    margin: 0 8px 4px;
    color: var(--accent);
    font-size: var(--fs-12);
    gap: 6px;
  }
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
  ul {
    list-style: none;
    padding: 0 5px 6px;
    margin: 0;
  }
  li {
    min-inline-size: 0;
    padding-inline: calc(2px + var(--indent) * 9px) 3px;
    border-inline-start: 2px solid transparent;
    color: var(--muted);
  }
  li + .root { margin-block-start: 6px; }
  li:hover, li:focus-within { background: var(--hover); }
  li.active {
    background: var(--selection);
    border-inline-start-color: var(--accent);
  }
  .disclosure.icon, .connector {
    flex: none;
    justify-content: center;
    inline-size: 17px;
    block-size: 24px;
    padding: 0;
    color: var(--muted);
  }
  .trail-select.ghost, .trail-select.ghost:hover {
    background: transparent;
    color: inherit;
    flex: 1;
    min-inline-size: 0;
    justify-content: flex-start;
    padding: 7px 4px;
    gap: 7px;
    text-align: start;
    font-weight: 400;
    white-space: normal;
    block-size: auto;
    border-radius: 0;
  }
  .trail-select :global(svg), .trail-select img { flex: none; }
  .text {
    min-inline-size: 0;
    flex: 1;
  }
  .trail-title {
    display: -webkit-box;
    line-clamp: 2;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    overflow-wrap: anywhere;
    line-height: 1.35;
    color: var(--ink);
    font-size: var(--fs-13);
  }
  .active .trail-title { font-weight: 550; }
  .trail-site {
    display: block;
    margin-block-start: 2px;
    font-size: var(--fs-11);
    color: var(--muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .note-count {
    font-size: var(--fs-11);
    gap: 3px;
  }
  .warning { color: var(--warning); }
  .actions {
    inline-size: 0;
    opacity: 0;
    overflow: hidden;
    pointer-events: none;
  }
  li:hover .actions, li:focus-within .actions, .actions.saved {
    inline-size: auto;
    opacity: 1;
    pointer-events: auto;
  }
  @media (hover: none) {
    .actions { inline-size: auto; opacity: 1; pointer-events: auto; }
  }
  .actions button.icon {
    padding: 0;
    inline-size: 22px;
    block-size: 24px;
  }
  .actions.saved button:first-child { color: var(--success); }
  .tools {
    flex: none;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 2px;
    border-block-start: 1px solid var(--line);
    padding: 6px;
  }
  .tools button {
    justify-content: flex-start;
    font-weight: 450;
    color: var(--ink);
  }
  .tools span {
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .tools button:is([aria-pressed=true], [aria-expanded=true]) {
    color: var(--accent);
    background: var(--selection);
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
