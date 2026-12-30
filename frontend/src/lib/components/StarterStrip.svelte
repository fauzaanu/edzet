<script lang="ts" module>
  export interface StarterItem {
    id: string
    name: string
    /** Tooltip saying what picking the tile creates. */
    hint?: string
    /** The empty starter: shows a plus and carries the accent. */
    blank?: boolean
    /** Markdown shown as a miniature page. */
    body?: string
  }
</script>

<script lang="ts" generics="T extends StarterItem">
  import { Button } from '../ui'
  import type { Snippet } from 'svelte'
  import { Plus } from '@lucide/svelte'
  import PaperThumbnail from './PaperThumbnail.svelte'

  /**
   * The starter tiles every Home page shares: a framed miniature with its name
   * underneath. Documents show template pages, presentations show slides and
   * spreadsheets show grids, all through the same tile.
   */
  let { items, layout = 'row', ratio = '132 / 170', width = 132, disabled = false, busy = false, label, onpick, onmenu, preview, actions }: {
    items: T[]
    /** `row`: one horizontally scrolling strip (Home). `grid`: wrapping gallery (dialogs). */
    layout?: 'row' | 'grid'
    /** CSS aspect-ratio of every miniature. */
    ratio?: string
    /** Tile width in a row, in CSS pixels. */
    width?: number
    disabled?: boolean
    busy?: boolean
    /** Accessible name of the list. */
    label: string
    onpick: (item: T) => void
    onmenu?: (event: MouseEvent, item: T) => void
    /** Drawn over the miniature of a tile that is neither blank nor a Markdown page. */
    preview?: Snippet<[T]>
    /** Small buttons shown over a tile on hover and focus. */
    actions?: Snippet<[T]>
  } = $props()

  let gallery = $state<HTMLDivElement>()
  let fadeStart = $state(false)
  let fadeEnd = $state(false)

  /** Fades the strip's edges only where more tiles are scrolled out of view. */
  function measure() {
    const strip = gallery
    if (!strip || layout !== 'row') { fadeStart = fadeEnd = false; return }
    const max = strip.scrollWidth - strip.clientWidth
    const offset = Math.abs(strip.scrollLeft)
    fadeStart = offset > 2
    fadeEnd = max - offset > 2
  }

  $effect(() => {
    const strip = gallery
    void items.length
    if (!strip) return
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(strip)
    return () => observer.disconnect()
  })
</script>

<div class="gallery-frame" class:row={layout === 'row'} style:--tile={width + 'px'}
  data-fade-start={fadeStart || undefined} data-fade-end={fadeEnd || undefined}>
  <div class="gallery" bind:this={gallery} onscroll={measure} aria-busy={busy} role="list" aria-label={label}>
    {#each items as item (item.id)}
      <div class="tile" role="listitem" oncontextmenu={onmenu ? event => onmenu(event, item) : undefined}>
        <Button variant="plain" class={['tile-open', { blank: item.blank }]} {disabled} title={item.hint} onclick={() => onpick(item)}>
          <PaperThumbnail body={item.body ?? ''} {ratio} fontSize={5.6} lines={18}>
            {#if item.blank}
              <span class="plus"><Plus size={24} strokeWidth={1.6} /></span>
            {:else if preview && item.body === undefined}
              {@render preview(item)}
            {/if}
          </PaperThumbnail>
          <span class="tile-name" dir="auto">{item.name}</span>
        </Button>
        {#if actions && !item.blank}<div class="tile-actions">{@render actions(item)}</div>{/if}
      </div>
    {/each}
  </div>
</div>

<style>
  .gallery-frame { position: relative; min-inline-size: 0; }
  .gallery {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(calc(var(--tile) - 8px), 1fr));
    gap: 20px 16px;
    padding: 4px;
    margin: -4px;
  }
  .row .gallery {
    display: flex;
    gap: 16px;
    overflow-x: auto;
    overscroll-behavior-x: contain;
    scroll-snap-type: x proximity;
    scroll-padding-inline: 4px;
    /* Room for the hover lift and shadow inside the scroller's clip. */
    padding: 8px 4px 14px;
    margin: -8px -4px -14px;
    scrollbar-width: none;
  }
  .row .gallery::-webkit-scrollbar { display: none; }
  .row[data-fade-end] .gallery { -webkit-mask-image: linear-gradient(to right, #000 calc(100% - 56px), transparent); mask-image: linear-gradient(to right, #000 calc(100% - 56px), transparent); }
  .row[data-fade-start] .gallery { -webkit-mask-image: linear-gradient(to right, transparent, #000 40px); mask-image: linear-gradient(to right, transparent, #000 40px); }
  .row[data-fade-start][data-fade-end] .gallery {
    -webkit-mask-image: linear-gradient(to right, transparent, #000 40px, #000 calc(100% - 56px), transparent);
    mask-image: linear-gradient(to right, transparent, #000 40px, #000 calc(100% - 56px), transparent);
  }
  .tile { position: relative; display: grid; min-inline-size: 0; }
  .row .tile { flex: none; inline-size: var(--tile); scroll-snap-align: start; }

  /* The whole tile is one button; only the sheet moves. */
  .tile :global(.tile-open) {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    inline-size: 100%;
    gap: 10px;
    justify-items: stretch;
    align-content: start;
    min-block-size: 0;
    min-inline-size: 0;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    white-space: normal;
    text-align: start;
    font-weight: 400;
  }
  .tile :global(.tile-open:hover:not(:disabled)), .tile :global(.tile-open:active:not(:disabled)) { background: transparent; }
  .tile :global(.tile-open:focus-visible) { outline: none; }
  .tile :global(.tile-open:focus-visible) :global(.paper-thumbnail) { box-shadow: var(--raise-popover); }
  .tile:has(:global(.tile-open:hover:not(:disabled))) :global(.paper-thumbnail),
  .tile:has(:global(.tile-open:hover:not(:disabled))) .tile-actions {
    transform: translateY(-2px);
  }
  .tile:has(:global(.tile-open:hover:not(:disabled))) :global(.paper-thumbnail) { box-shadow: var(--raise-popover); }
  .tile :global(.tile-open:disabled) { color: inherit; }
  .tile :global(.tile-open:disabled) :global(.paper-thumbnail) { opacity: .7; }

  .tile-name {
    overflow: hidden;
    padding-inline: 2px;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
    line-height: 1.35;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* The blank starter is the primary way in, so it carries the accent. */
  .plus {
    display: grid;
    place-items: center;
    inline-size: 44px;
    block-size: 44px;
    border-radius: var(--r-circle);
    color: var(--accent);
    background: var(--accent-tint);
    transition: background-color 150ms var(--ease), color 150ms var(--ease), transform 150ms var(--ease);
  }
  .tile :global(.blank:hover:not(:disabled)) :global(.paper-thumbnail) {
    box-shadow: var(--raise-popover);
  }
  :global(.blank:hover:not(:disabled)) .plus { color: var(--on-accent); background: var(--accent-solid); }
  :global(.blank:disabled) .plus { color: var(--quiet); background: var(--surface); }

  .tile-actions {
    position: absolute;
    inset-block-start: 6px;
    inset-inline-end: 6px;
    display: flex;
    gap: 4px;
    transition: transform 150ms var(--ease);
  }
  .tile-actions :global(button) {
    inline-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border-radius: var(--r-chip);
    color: var(--muted);
    background: var(--elevated);
    box-shadow: var(--raise-1);
    opacity: 0;
    transition: opacity 120ms var(--ease), color 120ms var(--ease);
  }
  .tile:is(:hover, :focus-within) .tile-actions :global(button) { opacity: 1; }
  .tile-actions :global(button:hover:not(:disabled)) { color: var(--ink); background: color-mix(in srgb, var(--ink) 6%, var(--elevated)); }
  .tile-actions :global(button.tile-delete:hover:not(:disabled)) { color: var(--danger); background: color-mix(in srgb, var(--danger) 10%, var(--elevated)); }

  @media (prefers-reduced-motion: reduce) { .plus, .tile-actions, .tile-actions :global(button) { transition: none; } }
</style>
