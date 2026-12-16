<script lang="ts">
  import { Check, CornerDownRight, FilePlus2, Globe, MessageSquare, Plus, X } from '@lucide/svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import { displayDomain } from './trail'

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

  const hasFile = $derived(Boolean(store.activeFile))
  const flatItems = $derived(store.flatTrailItems)
  const rawTabs = $derived(store.tabs)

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
    <span class="trail-heading">{hasFile ? 'Trail' : 'Tabs'}</span>
    <div class="trail-header-actions">
      <button
        type="button"
        class="primary sm new-branch-btn"
        title={hasFile ? 'Open a new parallel branch in this trail' : 'Open a new browser tab'}
        onclick={() => void handleNewBranch()}
      >
        <Plus size={13} strokeWidth={2} />
        <span>{hasFile ? 'New branch' : 'New tab'}</span>
      </button>
      {#if onclose}
        <button
          type="button"
          class="ghost sm icon panel-close-btn"
          aria-label="Close trail panel"
          title="Close trail panel"
          onclick={onclose}
        >
          <X size={13} strokeWidth={1.85} />
        </button>
      {/if}
    </div>
  </div>

  <div class="trail-scroll">
    {#if hasFile}
      {#if flatItems.length === 0}
        <div class="trail-empty">
          <p>No pages in this trail yet.</p>
        </div>
      {:else}
        <ul class="trail-list" role="list" aria-label="Trail pages">
          {#each flatItems as item (item.node.id)}
            {@const active = item.node.active}
            {@const domain = displayDomain(item.node.url)}
            {@const title = item.node.title || domain || 'New Page'}
            {@const clampedDepth = Math.min(item.depth, 5)}
            <li
              class="trail-row"
              class:active
              style:--trail-depth={clampedDepth}
            >
              <button
                type="button"
                class="ghost trail-select"
                aria-current={active ? 'page' : undefined}
                title={item.node.url ? `${title} — ${item.node.url}` : title}
                onclick={() => void handleSelectNode(item.node.id)}
              >
                {#if item.depth > 0}
                  <span class="branch-mark" aria-hidden="true">
                    <CornerDownRight size={11} strokeWidth={1.75} />
                  </span>
                {/if}
                <span class="site-icon" aria-hidden="true">
                  <Globe size={13} strokeWidth={1.75} />
                </span>
                <span class="row-copy">
                  <bdi class="row-title" dir="auto">{title}</bdi>
                  {#if domain && domain !== title}
                    <span class="row-domain" dir="ltr">{domain}</span>
                  {/if}
                </span>
                {#if item.annotationCount > 0}
                  <span
                    class="note-badge"
                    class:has-unanchored={item.unanchoredCount > 0}
                    title={item.unanchoredCount > 0
                      ? `${item.annotationCount} notes (${item.unanchoredCount} unanchored)`
                      : `${item.annotationCount} ${item.annotationCount === 1 ? 'note' : 'notes'}`}
                  >
                    <MessageSquare size={11} strokeWidth={1.9} aria-hidden="true" />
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
                  aria-label={`Save ${title} as standalone browser file`}
                  onclick={event => void handleExtractNode(event, item.node.id)}
                >
                  {#if savedNodeId === item.node.id}
                    <Check size={13} strokeWidth={2} />
                  {:else}
                    <FilePlus2 size={13} strokeWidth={1.75} />
                  {/if}
                </button>
                <button
                  type="button"
                  class="ghost icon row-btn close-btn"
                  title="Close page"
                  aria-label={`Close ${title}`}
                  onclick={event => void handleCloseNode(event, item.node.id)}
                >
                  <X size={13} strokeWidth={1.9} />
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
          {@const domain = displayDomain(tab.url)}
          {@const title = tab.title || domain || 'New Tab'}
          <li class="trail-row" class:active style:--trail-depth={0}>
            <button
              type="button"
              class="ghost trail-select"
              aria-current={active ? 'page' : undefined}
              title={tab.url ? `${title} — ${tab.url}` : title}
              onclick={() => void handleSelectTab(tab.id)}
            >
              <span class="site-icon" aria-hidden="true">
                {#if tab.faviconUrl}
                  <img class="favicon" src={tab.faviconUrl} alt="" />
                {:else}
                  <Globe size={13} strokeWidth={1.75} />
                {/if}
              </span>
              <span class="row-copy">
                <bdi class="row-title" dir="auto">{title}</bdi>
                {#if domain && domain !== title}
                  <span class="row-domain" dir="ltr">{domain}</span>
                {/if}
              </span>
            </button>

            <div class="row-actions">
              <button
                type="button"
                class="ghost icon row-btn close-btn"
                title="Close tab"
                aria-label={`Close ${title}`}
                onclick={event => void handleCloseTab(event, tab.id)}
              >
                <X size={13} strokeWidth={1.9} />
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
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--paper);
  }

  .trail-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    padding: 7px 8px 6px 10px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }

  .trail-heading {
    font-size: var(--fs-11);
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--quiet);
  }

  .trail-header-actions {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }

  .new-branch-btn {
    min-block-size: 24px;
    padding: 2px 8px;
    font-size: var(--fs-12);
    gap: 4px;
  }

  .panel-close-btn {
    flex: none;
    inline-size: 24px;
    min-block-size: 24px;
    color: var(--muted);
  }

  .trail-scroll {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 6px;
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
    gap: 2px;
  }

  .trail-row {
    position: relative;
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
    border-radius: var(--r-control);
    padding-inline-end: 4px;
    transition: background-color 120ms var(--ease);
  }

  .trail-row:hover {
    background: var(--hover);
  }

  .trail-row.active {
    background: var(--selection);
  }
  .trail-row.active::before {
    content: '';
    position: absolute;
    inset-block: 6px;
    inset-inline-start: 0;
    inline-size: 3px;
    border-radius: 2px;
    background: var(--accent);
  }

  .trail-select {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 34px;
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 7px;
    padding: 5px 6px 5px calc(8px + var(--trail-depth, 0) * 14px);
    text-align: start;
    white-space: normal;
    border-radius: var(--r-control);
    background: transparent;
  }
  .trail-select:hover:not(:disabled) {
    background: transparent;
  }

  .branch-mark {
    flex: none;
    display: inline-flex;
    color: var(--quiet);
  }

  .site-icon {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 16px;
    block-size: 16px;
    color: var(--muted);
  }
  .trail-row.active .site-icon {
    color: var(--accent);
  }

  .favicon {
    inline-size: 14px;
    block-size: 14px;
    border-radius: 3px;
    object-fit: contain;
  }

  .row-copy {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .row-title {
    font-size: var(--fs-13);
    font-weight: 500;
    line-height: 1.3;
    color: var(--ink);
    word-break: break-word;
  }
  .trail-row.active .row-title {
    color: var(--accent);
    font-weight: 600;
  }

  .row-domain {
    font-size: var(--fs-11);
    line-height: 1.2;
    color: var(--quiet);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .note-badge {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 3px;
    padding: 2px 6px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .note-badge.has-unanchored {
    background: var(--warning-tint);
    color: var(--warning);
  }

  .row-actions {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }

  .row-btn {
    flex: none;
    inline-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border-radius: var(--r-chip);
    color: var(--muted);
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
