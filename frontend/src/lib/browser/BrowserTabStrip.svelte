<script lang="ts">
  import { Bot, Globe, LoaderCircle, Plus, Volume2, VolumeX, X } from '@lucide/svelte'
  import type { BrowserTab } from '../api/browser'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let { store = browserStore, compact = false }: {
    store?: BrowserStore
    compact?: boolean
  } = $props()

  let brokenFavicons = $state<Record<string, boolean>>({})

  function markFaviconBroken(url: string) {
    brokenFavicons = { ...brokenFavicons, [url]: true }
  }

  function tabLabel(tab: BrowserTab): string {
    if (tab.title?.trim()) return tab.title.trim()
    if (tab.url?.trim()) return tab.url.trim()
    return 'New Tab'
  }
</script>

<div class="tab-strip" class:compact role="tablist" aria-label="Browser tabs">
  <div class="tabs-scroll">
    {#each store.tabs as tab (tab.id)}
      {@const active = tab.id === store.activeTab?.id}
      {@const label = tabLabel(tab)}
      <div
        class="tab-item"
        class:active
        class:ai={tab.controller === 'ai'}
        role="tab"
        tabindex={active ? 0 : -1}
        aria-selected={active}
        title={tab.url ? `${label}\n${tab.url}` : label}
        onclick={() => void store.activateTab(tab.id)}
        onkeydown={event => {
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault()
            void store.activateTab(tab.id)
          }
        }}
      >
        <span class="tab-icon" aria-hidden="true">
          {#if tab.loading}
            <span class="spin"><LoaderCircle size={13} strokeWidth={1.75} /></span>
          {:else if tab.faviconUrl && !brokenFavicons[tab.faviconUrl]}
            <img
              class="favicon"
              src={tab.faviconUrl}
              alt=""
              width="14"
              height="14"
              onerror={() => tab.faviconUrl && markFaviconBroken(tab.faviconUrl)}
            />
          {:else}
            <Globe size={13} strokeWidth={1.75} />
          {/if}
        </span>

        <span class="tab-title" dir="auto">{label}</span>

        {#if tab.controller === 'ai'}
          <span class="ai-badge" title="AI is driving this tab" aria-label="AI active">
            <Bot size={12} strokeWidth={1.75} />
          </span>
        {/if}

        {#if tab.audible || tab.muted}
          <button
            type="button"
            class="ghost tab-action"
            aria-label={tab.muted ? 'Unmute tab' : 'Mute tab'}
            title={tab.muted ? 'Unmute tab' : 'Mute tab'}
            onclick={event => {
              event.stopPropagation()
              void store.toggleMute(tab.id)
            }}
          >
            {#if tab.muted}
              <VolumeX size={12} strokeWidth={1.75} />
            {:else}
              <Volume2 size={12} strokeWidth={1.75} />
            {/if}
          </button>
        {/if}

        <button
          type="button"
          class="ghost tab-action tab-close"
          aria-label={`Close ${label}`}
          title="Close tab"
          onclick={event => {
            event.stopPropagation()
            void store.closeTab(tab.id)
          }}
        >
          <X size={12} strokeWidth={1.75} />
        </button>
      </div>
    {/each}
  </div>

  <button
    type="button"
    class="ghost sm icon new-tab"
    aria-label="New tab"
    title="New tab (Cmd/Ctrl+T)"
    onclick={() => void store.openTab()}
  >
    <Plus size={14} strokeWidth={1.75} />
  </button>
</div>

<style>
  .tab-strip {
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
    min-block-size: 36px;
    padding: 4px 6px 0;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }
  .tab-strip.compact {
    min-block-size: 32px;
    padding: 3px 4px 0;
  }

  .tabs-scroll {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    align-items: flex-end;
    gap: 3px;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: none;
  }
  .tabs-scroll::-webkit-scrollbar {
    display: none;
  }

  .tab-item {
    flex: 0 1 200px;
    min-inline-size: 112px;
    max-inline-size: 220px;
    block-size: 31px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding-inline: 8px 4px;
    border-radius: var(--r-chip) var(--r-chip) 0 0;
    border: 1px solid transparent;
    border-block-end: 0;
    color: var(--muted);
    background: transparent;
    cursor: default;
    transition: background-color 120ms var(--ease), color 120ms var(--ease);
  }
  .compact .tab-item {
    min-inline-size: 92px;
    max-inline-size: 168px;
    block-size: 28px;
    padding-inline: 6px 3px;
    gap: 5px;
  }
  .tab-item:hover:not(.active) {
    background: var(--hover);
    color: var(--ink);
  }
  .tab-item.active {
    background: var(--paper);
    color: var(--ink);
    border-color: var(--line);
    box-shadow: var(--sheen);
  }
  .tab-item.ai {
    border-block-start: 2px solid var(--accent-solid);
  }
  .tab-item:focus-visible {
    outline: 1px solid var(--focus-ring);
    outline-offset: -1px;
  }

  .tab-icon {
    flex: none;
    inline-size: 14px;
    block-size: 14px;
    display: grid;
    place-items: center;
    color: var(--muted);
  }
  .tab-item.active .tab-icon {
    color: var(--ink);
  }
  .favicon {
    inline-size: 14px;
    block-size: 14px;
    border-radius: 3px;
    object-fit: contain;
  }
  .spin {
    display: inline-flex;
    color: var(--accent);
    animation: tab-spin 900ms linear infinite;
  }

  .tab-title {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-12);
    font-weight: 500;
  }

  .ai-badge {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 18px;
    block-size: 18px;
    border-radius: 5px;
    background: var(--accent-tint);
    color: var(--accent);
  }

  .tab-action {
    flex: none;
    inline-size: 20px;
    min-block-size: 20px;
    block-size: 20px;
    padding: 0;
    border-radius: 5px;
    color: var(--muted);
  }
  .tab-action:hover {
    color: var(--ink);
    background: var(--hover);
  }
  .tab-close {
    opacity: 0.72;
  }
  .tab-item:hover .tab-close,
  .tab-item.active .tab-close {
    opacity: 1;
  }

  .new-tab {
    flex: none;
    margin-block-end: 3px;
    color: var(--muted);
  }
  .new-tab:hover {
    color: var(--ink);
  }

  @keyframes tab-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .spin { animation: none; }
  }
</style>
