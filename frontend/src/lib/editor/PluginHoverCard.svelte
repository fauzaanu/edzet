<script lang="ts">
  // The card a plugin hover provider shows beside the pointer. It is a
  // tooltip: it takes no focus and no pointer, and its text follows its own
  // direction, so a Dhivehi preview reads right to left.
  import type { PlacedHoverCard } from '../plugins/runtime.svelte'
  import { showInTopLayer } from './slash'

  let { id, card, x, y }: {
    id: string
    /** Its HTML was sanitized by the plugin runtime. */
    card: PlacedHoverCard
    /** The pointer, in viewport coordinates. */
    x: number
    y: number
  } = $props()

  let width = $state(0)
  let height = $state(0)
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)
  const left = $derived(Math.max(8, Math.min(x - width / 2, viewportWidth - width - 8)))
  // Below the pointer, or above it when there is no room below.
  const top = $derived(y + 18 + height <= viewportHeight - 8 || y - 12 - height < 8 ? y + 18 : y - 12 - height)
</script>

<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight} />

<div class="plugin-hover-card" {id} role="tooltip" dir="ltr" lang="en" popover="manual" use:showInTopLayer
  bind:offsetWidth={width} bind:offsetHeight={height} style:left={left + 'px'} style:top={Math.max(8, top) + 'px'}>
  {#if card.title}<strong dir="auto">{card.title}</strong>{/if}
  {#if card.text}<p dir="auto">{card.text}</p>{/if}
  {#if card.html}<div class="card-html" dir="auto">{@html card.html}</div>{/if}
</div>

<style>
  .plugin-hover-card {
    position: fixed;
    inset: auto;
    margin: 0;
    inline-size: max-content;
    max-inline-size: min(340px, calc(100vw - 16px));
    max-block-size: min(280px, calc(100vh - 16px));
    padding: 10px 12px;
    overflow: hidden;
    border: 0;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    color: var(--ink);
    font-family: var(--ui-font, inherit);
    font-size: var(--fs-13);
    line-height: 1.45;
    pointer-events: none;
  }
  .plugin-hover-card:popover-open { display: grid; gap: 4px; }
  strong { font-weight: 600; text-align: start; overflow-wrap: anywhere; }
  p { margin: 0; text-align: start; white-space: pre-wrap; overflow-wrap: anywhere; }
  .card-html { text-align: start; overflow-wrap: anywhere; }
  .card-html :global(:is(img, video, svg)) { max-inline-size: 100%; block-size: auto; }
  .card-html :global(:first-child) { margin-block-start: 0; }
  .card-html :global(:last-child) { margin-block-end: 0; }
  @media print { .plugin-hover-card { display: none; } }
</style>
