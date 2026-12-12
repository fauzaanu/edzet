<script lang="ts">
  // The card a plugin or Dhivehi hover provider shows beside the pointer.
  // When actions are present it becomes interactive so the pointer can move in
  // to click a quick fix, Copy, or Add to dictionary.
  import type { PlacedHoverCard } from '../plugins/runtime.svelte'
  import { showInTopLayer } from './slash'

  let {
    id,
    card,
    x,
    y,
    onpointerenter,
    onpointerleave,
  }: {
    id: string
    /** Its HTML was sanitized by the plugin runtime. */
    card: PlacedHoverCard
    /** The pointer, in viewport coordinates. */
    x: number
    y: number
    onpointerenter?: () => void
    onpointerleave?: () => void
  } = $props()

  let width = $state(0)
  let height = $state(0)
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)
  const interactive = $derived(Boolean(card.actions?.length))
  const left = $derived(Math.max(8, Math.min(x - width / 2, viewportWidth - width - 8)))
  // Below the pointer, or above it when there is no room below.
  const top = $derived(y + 12 + height <= viewportHeight - 8 || y - 10 - height < 8 ? y + 12 : y - 10 - height)
</script>

<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight} />

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
  class="plugin-hover-card"
  class:interactive
  {id}
  role={interactive ? 'dialog' : 'tooltip'}
  aria-label={interactive ? (card.title || 'Dictionary lookup') : undefined}
  dir="ltr"
  lang="en"
  popover="manual"
  use:showInTopLayer
  bind:offsetWidth={width}
  bind:offsetHeight={height}
  style:left={left + 'px'}
  style:top={Math.max(8, top) + 'px'}
  onpointerenter={() => onpointerenter?.()}
  onpointerleave={() => onpointerleave?.()}
  onpointerdown={event => { if (interactive) event.stopPropagation() }}
>
  <div class="card-body">
    {#if card.title}<strong dir="auto">{card.title}</strong>{/if}
    {#if card.text}<p dir="auto">{card.text}</p>{/if}
    {#if card.html}<div class="card-html" dir="auto">{@html card.html}</div>{/if}
  </div>
  {#if card.actions?.length}
    <div class="card-actions" dir="ltr">
      {#each card.actions as action}
        <button
          type="button"
          class="hover-action"
          class:primary={action.kind === 'primary'}
          dir="auto"
          onclick={() => void action.run()}
        >
          {action.label}
        </button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .plugin-hover-card {
    position: fixed;
    inset: auto;
    margin: 0;
    inline-size: max-content;
    max-inline-size: min(360px, calc(100vw - 16px));
    max-block-size: min(320px, calc(100vh - 16px));
    padding: 10px 12px;
    overflow: hidden;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    color: var(--ink);
    font-family: var(--ui-font, inherit);
    font-size: var(--fs-13);
    line-height: 1.45;
    pointer-events: none;
    user-select: none;
  }
  .plugin-hover-card.interactive {
    pointer-events: auto;
  }
  .plugin-hover-card:popover-open {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .card-body {
    display: flex;
    flex-direction: column;
    gap: 4px;
    overflow-y: auto;
    min-block-size: 0;
    user-select: text;
  }
  strong {
    font-weight: 600;
    text-align: start;
    overflow-wrap: anywhere;
  }
  p {
    margin: 0;
    text-align: start;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .card-html {
    text-align: start;
    overflow-wrap: anywhere;
  }
  .card-html :global(:is(img, video, svg)) {
    max-inline-size: 100%;
    block-size: auto;
  }
  .card-html :global(:first-child) { margin-block-start: 0; }
  .card-html :global(:last-child) { margin-block-end: 0; }
  .card-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    padding-block-start: 7px;
    border-block-start: 1px solid var(--line);
    flex: none;
  }
  .hover-action {
    min-block-size: 24px;
    padding: 3px 9px;
    border: 1px solid var(--line);
    border-radius: var(--r-pill, 999px);
    background: var(--pill);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    line-height: 1.25;
    cursor: pointer;
    outline: none;
  }
  .hover-action:hover {
    background: var(--surface);
    border-color: var(--muted);
  }
  .hover-action.primary {
    background: var(--primary, var(--accent-solid));
    border-color: var(--primary, var(--accent-solid));
    color: var(--on-accent, #fff);
  }
  .hover-action.primary:hover {
    filter: brightness(0.95);
  }
  .hover-action:focus-visible {
    box-shadow: 0 0 0 2px var(--line);
  }
  @media print { .plugin-hover-card { display: none; } }
</style>
