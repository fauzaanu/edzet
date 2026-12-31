<script lang="ts">
  import { winTitleBarHeight } from '../core/winChrome'
  // The list a plugin suggester opens under the caret. Focus stays in the
  // writing canvas, which handles the arrow keys, Enter, Tab and Escape and
  // points at the active option with aria-activedescendant.
  import { untrack } from 'svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import type { SuggestionItem } from '../plugins/types'
  import { browserStore } from '../stores/browser.svelte'
  import { showInTopLayer, type CaretAnchor } from './slash'

  let { id, items, active, anchor, rtl = false, onpick, onactive }: {
    /** The listbox id. Option ids are this id, a hyphen and the index. */
    id: string
    items: SuggestionItem[]
    active: number
    anchor: CaretAnchor
    /** Whether the block being typed runs right to left, so the list opens toward its text. */
    rtl?: boolean
    onpick: (index: number) => void
    onactive: (index: number) => void
  } = $props()

  let list = $state<HTMLDivElement>()
  let width = $state(0)
  let height = $state(0)
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)
  const left = $derived(Math.max(8, Math.min(rtl ? anchor.x - width : anchor.x, viewportWidth - width - 8)))
  const top = $derived(anchor.bottom + height + 14 <= viewportHeight || anchor.top < winTitleBarHeight + height + 14
    ? Math.min(anchor.bottom + 6, Math.max(winTitleBarHeight + 8, viewportHeight - height - 8)) : anchor.top - height - 6)

  $effect(() => {
    if (!browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    list?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
    void active
  })
</script>

<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight} />

<div class="plugin-suggester" {id} role="listbox" aria-label="Suggestions" dir="ltr" lang="en" popover="manual" use:showInTopLayer
  bind:this={list} bind:offsetWidth={width} bind:offsetHeight={height} style:inset-inline-start={left + 'px'} style:top={top + 'px'}>
  {#each items as item, index (index)}
    {@const Icon = item.icon ? resolvePluginIcon(item.icon) : null}
    <!-- The canvas keeps focus and handles the keys; the pointer picks directly. -->
    <div class="option" id={id + '-' + index} role="option" tabindex="-1" aria-selected={index === active}
      onpointerdown={event => event.preventDefault()} onpointermove={() => { if (index !== active) onactive(index) }}
      onclick={() => onpick(index)} onkeydown={event => { if (event.key === 'Enter' && !event.isComposing) onpick(index) }}>
      {#if Icon}<Icon size={14} strokeWidth={1.75} aria-hidden="true" />{/if}
      <span class="label" dir="auto">{item.label}</span>
      {#if item.detail}<span class="detail" dir="auto">{item.detail}</span>{/if}
    </div>
  {/each}
</div>

<style>
  .plugin-suggester {
    position: fixed;
    inset: auto;
    margin: 0;
    inline-size: max-content;
    min-inline-size: 160px;
    max-inline-size: min(320px, calc(100vw - 16px));
    max-block-size: min(264px, calc(100vh - var(--win-titlebar-h, 0px) - 16px));
    padding: 4px;
    overflow-y: auto;
    border: 0;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    color: var(--ink);
    font-family: var(--ui-font, inherit);
    font-size: var(--fs-13);
    line-height: 1.4;
  }
  .plugin-suggester:popover-open { display: block; }
  .option + .option { margin-block-start: var(--ui-row-gap); }
  .option {
    display: flex;
    align-items: center;
    gap: 8px;
    min-block-size: 28px;
    padding: 3px 8px;
    border-radius: var(--r-control);
    cursor: pointer;
  }
  .option:is(:focus, :focus-visible) { outline: none; }
  .option[aria-selected='true'] { background: var(--hover); }
  .option :global(svg) { flex: none; color: var(--muted); }
  .label { flex: 1 1 auto; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; text-align: start; }
  .detail { flex: 0 1 auto; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--quiet); font-size: var(--fs-12); }
  @media print { .plugin-suggester { display: none; } }
</style>
