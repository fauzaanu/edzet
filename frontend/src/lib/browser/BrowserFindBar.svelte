<script lang="ts">
  import { ChevronDown, ChevronUp, Search, X } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { focusUnlessInChat } from '../ai/chatFocus'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let { store = browserStore }: { store?: BrowserStore } = $props()

  let inputEl: HTMLInputElement | undefined

  onMount(() => {
    if (focusUnlessInChat(inputEl, { preventScroll: true })) inputEl?.select()
  })

  const matchLabel = $derived.by(() => {
    if (!store.findQuery) return ''
    if (store.findMatches <= 0) return '0 / 0'
    return `${store.findActiveOrdinal} / ${store.findMatches}`
  })

  function handleKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || event.isComposing || event.keyCode === 229) return
    if (event.key === 'Escape') {
      event.preventDefault()
      void store.closeFind()
    } else if (event.key === 'Enter') {
      event.preventDefault()
      if (event.shiftKey) void store.findPrevious()
      else void store.findNext()
    }
  }
</script>

<div class="find-bar" role="search" aria-label="Find in page">
  <span class="find-icon" aria-hidden="true">
    <Search size={13} strokeWidth={1.75} />
  </span>
  <input
    bind:this={inputEl}
    type="text"
    dir="auto"
    class="find-input"
    placeholder="Find in page"
    aria-label="Find in page"
    value={store.findQuery}
    oninput={event => void store.setFindQuery(event.currentTarget.value)}
    onkeydown={handleKeydown}
  />

  {#if matchLabel}
    <span class="match-count" class:empty={store.findMatches === 0} aria-live="polite">{matchLabel}</span>
  {/if}

  <button
    type="button"
    class="ghost sm case-toggle"
    aria-pressed={store.findMatchCase}
    aria-label="Match case"
    title="Match case"
    onclick={() => void store.toggleFindMatchCase()}
  >Aa</button>

  <button
    type="button"
    class="ghost sm icon"
    disabled={!store.findQuery || store.findMatches === 0}
    aria-label="Previous match"
    title="Previous match (Shift+Enter)"
    onclick={() => void store.findPrevious()}
  >
    <ChevronUp size={14} strokeWidth={1.75} />
  </button>

  <button
    type="button"
    class="ghost sm icon"
    disabled={!store.findQuery || store.findMatches === 0}
    aria-label="Next match"
    title="Next match (Enter)"
    onclick={() => void store.findNext()}
  >
    <ChevronDown size={14} strokeWidth={1.75} />
  </button>

  <button
    type="button"
    class="ghost sm icon"
    aria-label="Close find bar"
    title="Close (Escape)"
    onclick={() => void store.closeFind()}
  >
    <X size={14} strokeWidth={1.75} />
  </button>
</div>

<style>
  .find-bar {
    flex: none;
    min-inline-size: 0;
    overflow: hidden;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 5px 10px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }
  .find-bar > button {
    flex: none;
  }
  .find-icon {
    flex: none;
    display: inline-flex;
    color: var(--muted);
  }
  .find-input {
    flex: 1 1 180px;
    min-inline-size: 0;
    min-block-size: var(--h-compact);
    block-size: var(--h-compact);
    padding: 2px 8px;
    font-size: var(--fs-13);
    background: var(--paper);
    border-color: var(--line);
  }
  .match-count {
    flex: none;
    padding-inline: 6px;
    font-size: var(--fs-12);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .match-count.empty {
    color: var(--danger);
  }
  .case-toggle {
    flex: none;
    min-inline-size: 28px;
    padding-inline: 6px;
    font-size: var(--fs-12);
    font-weight: 600;
  }
</style>
