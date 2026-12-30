<script lang="ts">
  import { Button, IconButton, Input, PanelFrame } from '../ui'
  import { onDestroy, tick } from 'svelte'
  import {
    Check, ChevronDown, ChevronRight, Ellipsis, FilePlus2, Globe, LocateFixed,
    MessageSquare, MessageSquarePlus, PanelRight, Plus, Search, Shield,
    ShieldOff, SlidersHorizontal, VectorSquare, X,
  } from '@lucide/svelte'
  import { sendToCanvas } from '../canvas/sendToCanvas.svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import { contextMenu, type MenuEntry } from '../stores/contextMenu.svelte'
  import { trailPageRows, type TrailNode } from './trail'

  let {
    store = browserStore,
    compact = false,
    stacked = false,
    onswitchsurface,
  }: {
    store?: BrowserStore
    compact?: boolean
    stacked?: boolean
    onswitchsurface?: () => void
  } = $props()

  let toolsOpen = $state(false)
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
      case 'F2': {
        event.preventDefault()
        const button = event.currentTarget as HTMLElement
        button.parentElement?.querySelector<HTMLButtonElement>('.actions button')?.focus()
        return
      }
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

  function openNodeMenu(event: MouseEvent, node: TrailNode) {
    const entries: MenuEntry[] = []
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

<aside class="browser-sidebar" class:stacked data-browser-trail-panel aria-label="Pages">
  <PanelFrame />
  <header class="ui-header pages-header">
    <span>Pages</span>
    <Button variant="ghost" size="sm" class="new-tab" title="New Tab (Cmd/Ctrl+T)"
      onclick={() => { toolsOpen = false; query = ''; void store.addNewTrailBranch() }}>
      <Plus size={14} />New Tab
    </Button>
    <IconButton size="sm" label="Browser tools" aria-pressed={toolsOpen} onclick={() => toolsOpen = !toolsOpen}>
      <Ellipsis size={15} />
    </IconButton>
    <IconButton size="sm" label="Close pages panel" onclick={() => store.closeTrailPanel(compact ? 'side-pane' : 'workspace')}>
      <X size={14} />
    </IconButton>
  </header>
  {#if !toolsOpen}
  <div class="filter">
    <Search size={13} />
    <Input bind:ref={search} bind:value={query} onkeydown={handleSearch} dir="auto"
      placeholder="Search pages" aria-label="Search pages" />
    {#if !filter && activeId && !rows.some(row => row.node.id === activeId)}
      <IconButton size="sm" class="reveal" title="Reveal active tab" label="Reveal active tab" onclick={revealCurrentPage}>
        <LocateFixed size={15} />
      </IconButton>
    {:else if query}
      <IconButton size="sm" label="Clear search" onclick={clearSearch}><X size={13} /></IconButton>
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
                <Button variant="ghost" class="trail-select" aria-keyshortcuts="F2" aria-current={id === activeId ? 'page' : undefined}
                  title={[row.node.title || row.title, row.node.url, row.parentTitle && 'From ' + row.parentTitle].filter(Boolean).join('\n')}
                  onkeydown={event => void move(event, group.start + index)} onclick={() => select(id)}>
                  <span class="trail-title" dir="auto">{row.title}</span>
                  <span class="metadata">
                    {#if row.favicon && !failed.has(row.favicon)}
                      <img alt="" width="13" height="13" src={row.favicon} onerror={() => { failed = new Set(failed).add(row.favicon) }} />
                    {:else}
                      <Globe size={13} strokeWidth={1.65} />
                    {/if}
                    {#if row.site}<span class="trail-site" dir="auto">{row.site}</span>{/if}
                    {#if row.annotationCount}
                      <span class="note-count" class:warning={row.unanchoredCount}
                        title={row.annotationCount + ' notes, ' + row.unanchoredCount + ' unanchored'}>
                        <MessageSquare size={11} />{row.annotationCount}
                      </span>
                    {/if}
                  </span>
                </Button>
                {#if row.childCount}
                  <Button variant="ghost" class="disclosure" aria-expanded={!collapsed}
                    aria-label={(collapsed ? 'Expand ' : 'Collapse ') + row.title + ', ' + row.childCount + ' direct ' + (row.childCount === 1 ? 'child' : 'children')}
                    title={collapsed ? 'Expand branch' : 'Collapse branch'}
                    onclick={() => store.toggleTrailNodeCollapsed(id)}>
                    {row.childCount}
                    {#if collapsed}<ChevronRight size={13} />{:else}<ChevronDown size={13} />{/if}
                  </Button>
                {/if}
                <div class="actions" class:saved={savedNodeId === id}>
                  {#if store.activeFile}
                    <IconButton size="sm" title={savedNodeId === id ? 'Saved as standalone browser file' : 'Save page as standalone browser file'}
                      label={'Save ' + row.title + ' as standalone browser file'} onclick={() => void savePage(id)}>
                      {#if savedNodeId === id}<Check size={14} />{:else}<FilePlus2 size={14} />{/if}
                    </IconButton>
                  {/if}
                  <IconButton size="sm" title="Close page" label={'Close ' + row.title}
                    onclick={() => void store.closeTrailNode(id)}>
                    <X size={14} />
                  </IconButton>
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
    <Button variant="ghost" size="sm" disabled={!store.activeTab} aria-pressed={store.pinModeActive}
      title={store.pinModeActive ? 'Cancel pin mode (Esc)' : 'Pin a note to any page element (Cmd/Ctrl+Shift+M)'}
      onclick={() => store.pinModeActive ? void store.cancelPinMode() : void store.startPinMode()}>
      <MessageSquarePlus size={14} />{store.pinModeActive ? 'Cancel pin' : 'Pin note'}
    </Button>
    <Button variant="ghost" size="sm" aria-pressed={store.commentsPanelOpen}
      title={store.activeNodeAnnotations.length + ' on this page, ' + store.unanchoredCount + ' unanchored'}
      onclick={() => store.toggleCommentsPanel()}>
      <MessageSquare size={14} />Notes
      {#if store.allAnnotations.length}<span>{store.allAnnotations.length}</span>{/if}
    </Button>
    <Button variant="ghost" size="sm" disabled={!store.activeTab} aria-pressed={store.findOpen}
      title="Find in page (Cmd/Ctrl+F)" onclick={() => store.findOpen ? void store.closeFind() : store.openFind()}>
      <Search size={14} />Find
    </Button>
    <Button variant="ghost" size="sm" aria-expanded={store.activeToolbarBar === 'view'} title="Zoom, appearance, and viewport"
      onclick={() => store.toggleToolbarBar('view')}>
      <SlidersHorizontal size={14} />View <span class="zoom">{zoomPercent}%</span>
    </Button>
    <Button variant="ghost" size="sm" aria-expanded={store.activeToolbarBar === 'adblock'}
      title={adBlockActive ? store.effectiveBlockedCount + ' blocked on this page' : 'Ad blocker paused or off'}
      onclick={() => store.toggleToolbarBar('adblock')}>
      {#if adBlockActive}<Shield size={14} />{:else}<ShieldOff size={14} />{/if}Ad blocker
    </Button>
    {#if !compact}
      <Button variant="ghost" size="sm" title="Dock to side pane" onclick={() => {
        if (onswitchsurface) onswitchsurface()
        else store.openSidePane()
      }}>
        <PanelRight size={14} />Dock
      </Button>
    {/if}
  </div>
  {/if}
</aside>

<style>
  .browser-sidebar {
    position: relative;
    display: flex;
    flex-direction: column;
    flex: 0 0 var(--pages-width, 240px);
    min-inline-size: 0;
    min-block-size: 0;
    background: var(--chrome);
    container-type: inline-size;
    overflow: hidden;
  }
  .browser-sidebar.stacked { flex-basis: var(--browser-drawer-height, 40%); }
  .pages-header {
    flex: none;
    flex-wrap: nowrap;
    block-size: var(--h-workspace-header);
    padding-inline: 12px 7px;
    gap: 2px;
    border-block-end: 1px solid var(--line);
  }
  .pages-header > span {
    margin-inline-end: auto;
    font-size: var(--fs-11);
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--quiet);
  }
  .pages-header :global(.new-tab) { gap: 4px; padding-inline: 6px; font-size: var(--fs-12); }
  .metadata, .actions, .note-count {
    display: flex;
    align-items: center;
  }
  .tools :global(button) {
    font-size: var(--fs-12);
    gap: 5px;
    padding-inline: 6px;
  }
  .filter {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) var(--h-compact);
    align-items: center;
    flex: none;
    margin: 8px;
    padding-inline: 10px 2px;
    gap: 6px;
    block-size: 30px;
    background: var(--surface);
    border-radius: var(--r-full);
    color: var(--muted);
  }
  .filter:focus-within { background: var(--paper); }
  .filter :global(input) {
    min-inline-size: 0;
    font-size: var(--fs-12);
    background: transparent;
    padding: 0;
    border: none;
    outline: none;
    box-shadow: none;
  }
  .filter :global(button.reveal) { color: var(--accent); }
  .pages {
    flex: 1 1 auto;
    min-block-size: 0;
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
    gap: var(--ui-row-gap);
    padding: 2px 8px 8px;
  }
  .stack {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
    border-radius: var(--r-modal);
    background: color-mix(in srgb, var(--surface) 62%, var(--chrome));
    box-shadow: var(--raise-edge);
  }
  .stack.grouped { padding: 4px; }
  .page {
    position: relative;
    display: flex;
    align-items: flex-start;
    color: var(--muted);
    border-radius: inherit;
  }
  .grouped .page { border-radius: var(--r-control); }
  .grouped .page + .page { background: var(--chrome); }
  .stack .page:hover, .stack .page:focus-within {
    background: color-mix(in srgb, var(--chrome), var(--ink) 7%);
  }
  .stack .page.active {
    background: light-dark(var(--elevated), color-mix(in srgb, var(--ink) 12%, var(--chrome)));
    box-shadow: var(--raise-1);
  }
  .page :global(button.disclosure) {
    flex: none;
    margin-block: 4px 0; margin-inline: 0 6px;
    padding-block: 0; padding-inline: 8px 5px;
    min-block-size: 22px;
    border-radius: var(--r-full);
    gap: 3px;
    background: color-mix(in srgb, var(--ink) 7%, transparent);
    color: var(--ink);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
  }
  .page :global(.disclosure.ghost:hover:not(:disabled)) { background: var(--pressed); }
  .page :global(.trail-select.ghost), .page :global(.trail-select.ghost:hover:not(:disabled)) {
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
  .grouped .page:first-child .trail-title { font-weight: 600; }
  .metadata {
    margin-block-start: 3px;
    gap: 5px;
    min-inline-size: 0;
    overflow: hidden;
    font-size: var(--fs-11);
    line-height: 15px;
  }
  .trail-title:dir(rtl) + .metadata { justify-content: flex-end; }
  .metadata img,
  .metadata :global(svg) { flex: none; }
  .metadata img { border-radius: var(--r-link); }
  .trail-site {
    min-inline-size: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .note-count { flex: none; gap: 3px; white-space: nowrap; }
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
  .page:not(:has(:global(.disclosure))) .metadata {
    padding-inline-end: 42px;
  }
  @media (hover: none) {
    .actions { opacity: 1; pointer-events: auto; }
  }
  .actions :global(button.icon) {
    padding: 0;
    inline-size: 22px;
    min-block-size: 22px;
    block-size: 22px;
    border-radius: var(--r-small);
  }
  .actions.saved :global(button:first-child) { color: var(--success); }
  .tools {
    overflow: auto;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--ui-row-gap) 2px;
    background: var(--surface);
    border-radius: var(--r-modal);
    margin: 5px 8px 8px;
    padding: 4px;
  }
  .tools :global(button) {
    min-inline-size: 0;
    justify-content: flex-start;
    border-radius: var(--r-control);
    font-weight: 450;
    color: var(--ink);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .tools :global(button) :global(svg) {
    flex: none;
  }
  .tools span {
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .tools :global(button:is([aria-pressed=true], [aria-expanded=true])) {
    background: var(--elevated);
    box-shadow: var(--raise-1);
  }
  @container (max-width: 236px) {
    .tools .zoom { display: none; }
    .trail-title {
      line-clamp: 3;
      -webkit-line-clamp: 3;
    }
    .tools :global(button) { padding-inline: 3px; gap: 4px; }
  }
  @container (min-width: 320px) {
    .tools { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  }
</style>
