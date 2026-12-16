<script lang="ts">
  import {
    Check,
    ChevronDown,
    ChevronRight,
    FilePlus2,
    Globe,
    MessageSquare,
    Plus,
    X,
  } from '@lucide/svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import { formatTrailTitleAndSite } from './trail'

  let {
    store = browserStore,
    docked = true,
    onclose,
  }: {
    store?: BrowserStore
    docked?: boolean
    onclose?: () => void
  } = $props()

  let savedNodeId = $state<string | null>(null)
  let savedTimer: ReturnType<typeof setTimeout> | null = null
  let failedFavicons = $state.raw<ReadonlySet<string>>(new Set())

  const hasFile = $derived(Boolean(store.activeFile))
  const visibleItems = $derived(store.visibleTrailItems)
  const rawTabs = $derived(store.tabs)

  function markFaviconFailed(url: string) {
    if (!url || failedFavicons.has(url)) return
    const next = new Set(failedFavicons)
    next.add(url)
    failedFavicons = next
  }

  function handleToggleCollapse(event: MouseEvent, nodeId: string) {
    event.stopPropagation()
    store.toggleTrailNodeCollapsed(nodeId)
  }

  async function handleNewBranch() {
    if (hasFile) {
      await store.addNewTrailBranch()
    } else {
      await store.openTab({ activate: true })
    }
    if (!docked) onclose?.()
  }

  async function handleSelectNode(nodeId: string) {
    await store.switchTrailNode(nodeId)
    if (!docked) onclose?.()
  }

  async function handleExtractNode(event: MouseEvent, nodeId: string) {
    event.stopPropagation()
    const extracted = await store.extractTrailNode(nodeId)
    if (extracted) {
      savedNodeId = nodeId
      if (savedTimer) clearTimeout(savedTimer)
      savedTimer = setTimeout(() => {
        if (savedNodeId === nodeId) savedNodeId = null
      }, 1800)
    }
  }

  async function handleCloseNode(event: MouseEvent, nodeId: string) {
    event.stopPropagation()
    await store.closeTrailNode(nodeId)
  }

  async function handleSelectTab(tabId: string) {
    await store.activateTab(tabId)
    if (!docked) onclose?.()
  }

  async function handleCloseTab(event: MouseEvent, tabId: string) {
    event.stopPropagation()
    await store.closeTab(tabId)
  }
</script>

<div class="trail-panel" class:docked data-browser-trail-panel>
  <div class="trail-header">
    <span class="trail-heading">{hasFile ? 'Trails' : 'Tabs'}</span>
    <div class="trail-header-actions">
      <button
        type="button"
        class="ghost icon header-btn"
        aria-label={hasFile ? 'New branch' : 'New tab'}
        title={hasFile ? 'New branch (Cmd/Ctrl+T)' : 'New tab (Cmd/Ctrl+T)'}
        onclick={() => void handleNewBranch()}
      >
        <Plus size={14} strokeWidth={1.85} />
      </button>
      {#if onclose}
        <button
          type="button"
          class="ghost icon header-btn"
          aria-label="Collapse trails panel"
          title="Collapse trails panel"
          onclick={onclose}
        >
          <X size={13} strokeWidth={1.85} />
        </button>
      {/if}
    </div>
  </div>

  <div class="trail-scroll">
    {#if hasFile}
      {#if visibleItems.length === 0}
        <div class="trail-empty">
          <p>No pages in this trail yet.</p>
        </div>
      {:else}
        <ul class="trail-list" role="list" aria-label="Trail pages">
          {#each visibleItems as item (item.node.id)}
            {@const active = item.node.active}
            {@const hasChildren = item.children.length > 0}
            {@const collapsed = hasChildren && store.isTrailNodeCollapsed(item.node.id)}
            {@const formatted = formatTrailTitleAndSite(item.node.title, item.node.url)}
            {@const favicon = store.trailNodeFavicon(item.node)}
            {@const showFavicon = Boolean(favicon && !failedFavicons.has(favicon))}
            {@const clampedDepth = Math.min(item.depth, 6)}
            <li
              class="trail-row"
              class:active
              class:just-saved={savedNodeId === item.node.id}
              style:--depth={clampedDepth}
              data-trail-node={item.node.id}
              data-trail-depth={clampedDepth}
            >
              {#if hasChildren}
                <button
                  type="button"
                  class="ghost tree-toggle"
                  aria-label={collapsed ? `Expand ${formatted.title}` : `Collapse ${formatted.title}`}
                  aria-expanded={!collapsed}
                  title={collapsed ? 'Expand branch' : 'Collapse branch'}
                  onclick={event => handleToggleCollapse(event, item.node.id)}
                >
                  {#if collapsed}
                    <ChevronRight size={12} strokeWidth={1.9} />
                  {:else}
                    <ChevronDown size={12} strokeWidth={1.9} />
                  {/if}
                </button>
              {:else}
                <span class="tree-leaf" aria-hidden="true">
                  <svg class="leaf-dot" width="6" height="6" viewBox="0 0 6 6">
                    <circle cx="3" cy="3" r="1.25" fill="currentColor" />
                  </svg>
                </span>
              {/if}

              <button
                type="button"
                class="ghost trail-select"
                aria-current={active ? 'page' : undefined}
                title={item.node.url ? `${item.node.title || formatted.title} — ${item.node.url}` : formatted.title}
                onclick={() => void handleSelectNode(item.node.id)}
              >
                <span class="site-icon" aria-hidden="true">
                  {#if showFavicon}
                    {#key favicon}
                      <img
                        class="favicon"
                        src={favicon}
                        alt=""
                        onerror={event => markFaviconFailed(event.currentTarget.getAttribute('src') || favicon)}
                      />
                    {/key}
                  {:else}
                    <Globe size={14} strokeWidth={1.65} />
                  {/if}
                </span>

                <span class="trail-label">
                  <span class="trail-title" dir="auto">{formatted.title}</span>{#if formatted.site}<span class="trail-site" dir="auto">{formatted.site}</span>{/if}
                </span>

                {#if item.annotationCount > 0}
                  <span
                    class="note-badge"
                    class:has-unanchored={item.unanchoredCount > 0}
                    title={item.unanchoredCount > 0
                      ? `${item.annotationCount} notes (${item.unanchoredCount} unanchored)`
                      : `${item.annotationCount} ${item.annotationCount === 1 ? 'note' : 'notes'}`}
                  >
                    <MessageSquare size={11} strokeWidth={1.85} aria-hidden="true" />
                    <span>{item.annotationCount}</span>
                  </span>
                {/if}
              </button>

              <div class="row-actions">
                <button
                  type="button"
                  class="ghost icon row-btn"
                  class:saved={savedNodeId === item.node.id}
                  title={savedNodeId === item.node.id ? 'Saved as standalone browser file' : 'Save page as standalone browser file'}
                  aria-label={`Save ${formatted.title} as standalone browser file`}
                  onclick={event => void handleExtractNode(event, item.node.id)}
                >
                  {#if savedNodeId === item.node.id}
                    <Check size={12.5} strokeWidth={2} />
                  {:else}
                    <FilePlus2 size={12.5} strokeWidth={1.75} />
                  {/if}
                </button>
                <button
                  type="button"
                  class="ghost icon row-btn close-btn"
                  title="Close page"
                  aria-label={`Close ${formatted.title}`}
                  onclick={event => void handleCloseNode(event, item.node.id)}
                >
                  <X size={13} strokeWidth={1.85} />
                </button>
              </div>
            </li>
          {/each}
        </ul>
      {/if}
    {:else if rawTabs.length === 0}
      <div class="trail-empty">
        <p>No open tabs yet.</p>
      </div>
    {:else}
      <ul class="trail-list" role="list" aria-label="Open tabs">
        {#each rawTabs as tab (tab.id)}
          {@const active = tab.id === store.activeTab?.id}
          {@const formatted = formatTrailTitleAndSite(tab.title, tab.url)}
          {@const favicon = tab.faviconUrl?.trim() || ''}
          {@const showFavicon = Boolean(favicon && !failedFavicons.has(favicon))}
          <li class="trail-row" class:active style:--depth={0}>
            <span class="tree-leaf" aria-hidden="true">
              <svg class="leaf-dot" width="6" height="6" viewBox="0 0 6 6">
                <circle cx="3" cy="3" r="1.25" fill="currentColor" />
              </svg>
            </span>

            <button
              type="button"
              class="ghost trail-select"
              aria-current={active ? 'page' : undefined}
              title={tab.url ? `${tab.title || formatted.title} — ${tab.url}` : formatted.title}
              onclick={() => void handleSelectTab(tab.id)}
            >
              <span class="site-icon" aria-hidden="true">
                {#if showFavicon}
                  {#key favicon}
                    <img
                      class="favicon"
                      src={favicon}
                      alt=""
                      onerror={event => markFaviconFailed(event.currentTarget.getAttribute('src') || favicon)}
                    />
                  {/key}
                {:else}
                  <Globe size={14} strokeWidth={1.65} />
                {/if}
              </span>

              <span class="trail-label">
                <span class="trail-title" dir="auto">{formatted.title}</span>{#if formatted.site}<span class="trail-site" dir="auto">{formatted.site}</span>{/if}
              </span>
            </button>

            <div class="row-actions">
              <button
                type="button"
                class="ghost icon row-btn close-btn"
                title="Close tab"
                aria-label={`Close ${formatted.title}`}
                onclick={event => void handleCloseTab(event, tab.id)}
              >
                <X size={13} strokeWidth={1.85} />
              </button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  </div>
</div>

<style>
  .trail-panel {
    --trail-row-hover: light-dark(rgb(27 29 33 / 4.5%), rgb(239 241 245 / 6.5%));
    --trail-row-active: light-dark(rgb(27 29 33 / 8%), rgb(239 241 245 / 12%));
    --trail-fade-hover: light-dark(#edeff2, #27292e);
    --trail-fade-active: light-dark(#e5e7ea, #33353a);

    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--chrome);
  }

  .trail-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    min-block-size: 32px;
    padding: 4px 6px 4px 12px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }

  .trail-heading {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--muted);
    letter-spacing: -0.005em;
  }

  .trail-header-actions {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }

  .header-btn {
    flex: none;
    inline-size: 24px;
    block-size: 24px;
    min-block-size: 0;
    padding: 0;
    border-radius: 6px;
    color: var(--muted);
  }
  .header-btn:hover:not(:disabled) {
    color: var(--ink);
    background: var(--hover);
  }

  .trail-scroll {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    overflow-x: hidden;
    overscroll-behavior: contain;
    padding-block: 6px;
  }
  .trail-panel:not(.docked) .trail-scroll {
    max-block-size: 320px;
  }

  .trail-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .trail-row {
    position: relative;
    flex: none;
    display: flex;
    align-items: center;
    gap: 3px;
    block-size: 28px;
    min-block-size: 28px;
    margin-inline: 6px;
    padding-inline-start: calc(6px + var(--depth, 0) * 16px);
    padding-inline-end: 6px;
    border-radius: 6px;
    background: transparent;
    transition: background-color 110ms var(--ease);
  }

  .trail-row:hover {
    background: var(--trail-row-hover);
  }

  .trail-row.active {
    background: var(--trail-row-active);
  }

  .trail-row:has(.trail-select:focus-visible) {
    box-shadow: inset 0 0 0 1px var(--focus-ring);
  }

  .tree-toggle,
  .tree-leaf {
    position: relative;
    z-index: 1;
    flex: none;
    inline-size: 16px;
    block-size: 16px;
    min-inline-size: 0;
    min-block-size: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0;
    border: 0;
    border-radius: 4px;
    background: transparent;
  }

  .tree-toggle {
    color: var(--quiet);
  }
  .tree-toggle:hover:not(:disabled) {
    color: var(--ink);
    background: var(--hover);
  }

  .tree-leaf {
    color: var(--muted);
    pointer-events: none;
  }
  .leaf-dot {
    opacity: 0.45;
  }

  .trail-select {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 6px;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    text-align: start;
    font-weight: 400;
  }
  .trail-select::after {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 0;
    border-radius: 6px;
  }
  .trail-select:hover:not(:disabled),
  .trail-select:active:not(:disabled) {
    background: transparent;
  }
  .trail-select:focus-visible {
    outline: none;
  }

  .site-icon {
    position: relative;
    z-index: 1;
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 16px;
    block-size: 16px;
    color: var(--muted);
    pointer-events: none;
  }

  .favicon {
    inline-size: 15px;
    block-size: 15px;
    border-radius: 3px;
    object-fit: contain;
    display: block;
  }

  .trail-label {
    position: relative;
    z-index: 1;
    display: block;
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    color: var(--quiet);
    font-size: var(--fs-13);
    line-height: 1.35;
    pointer-events: none;
  }

  .trail-title {
    color: var(--ink);
    font-weight: 450;
    unicode-bidi: isolate;
  }
  .trail-row.active .trail-title {
    font-weight: 500;
  }

  .trail-site {
    margin-inline-start: 6px;
    color: var(--quiet);
    font-weight: 400;
    unicode-bidi: isolate;
  }

  .note-badge {
    position: relative;
    z-index: 1;
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 3px;
    padding-inline: 4px;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
    line-height: 1;
    pointer-events: none;
    transition: opacity 90ms var(--ease);
  }
  .note-badge.has-unanchored {
    color: var(--warning);
  }

  .row-actions {
    position: absolute;
    inset-block: 0;
    inset-inline-end: 2px;
    z-index: 2;
    display: inline-flex;
    align-items: center;
    gap: 1px;
    padding-inline-start: 18px;
    padding-inline-end: 2px;
    border-radius: 0 6px 6px 0;
    background: linear-gradient(to right, transparent, var(--trail-fade-hover) 16px);
    opacity: 0;
    pointer-events: none;
    transition: opacity 100ms var(--ease);
  }

  .trail-row.active .row-actions {
    background: linear-gradient(to right, transparent, var(--trail-fade-active) 16px);
  }

  .trail-row:hover .row-actions,
  .trail-row:has(.trail-select:focus-visible) .row-actions,
  .trail-row:has(.row-btn:focus-visible) .row-actions,
  .trail-row.just-saved .row-actions {
    opacity: 1;
    pointer-events: auto;
  }

  .trail-row:hover .note-badge,
  .trail-row:has(.trail-select:focus-visible) .note-badge,
  .trail-row:has(.row-btn:focus-visible) .note-badge,
  .trail-row.just-saved .note-badge {
    opacity: 0;
  }

  .row-btn {
    flex: none;
    inline-size: 22px;
    block-size: 22px;
    min-inline-size: 0;
    min-block-size: 0;
    padding: 0;
    border: 0;
    border-radius: 5px;
    color: var(--muted);
    background: transparent;
  }
  .row-btn:hover:not(:disabled) {
    background: var(--pressed);
    color: var(--ink);
  }
  .row-btn.saved {
    color: var(--success);
  }
  .row-btn.close-btn:hover:not(:disabled) {
    color: var(--danger);
    background: var(--danger-tint);
  }

  .trail-empty {
    padding: 18px 12px;
    text-align: center;
  }
  .trail-empty p {
    margin: 0;
    font-size: var(--fs-12);
    color: var(--muted);
  }
</style>
