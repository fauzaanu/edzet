<script lang="ts">
  import { Presentation } from '@lucide/svelte'
  import PaperThumbnail from '../components/PaperThumbnail.svelte'
  import { dimensions, type Deck } from './deck'
  import SlideView from './SlideView.svelte'

  /** A deck's first slide in the same frame as every other Home thumbnail. */
  let { deck, ratio = '16 / 9', framed = true }: {
    /** The deck to show; null draws a quiet placeholder for a body that cannot be read. */
    deck: Deck | null
    ratio?: string
    /** False when the caller already supplies the frame. */
    framed?: boolean
  } = $props()

  let width = $state(0)
  let height = $state(0)
  const size = $derived(dimensions(deck?.settings.size ?? '16:9'))
  // The whole slide, as large as the frame allows.
  const fit = $derived(Math.floor(Math.min(width, height * size[0] / size[1])))
</script>

{#snippet slide()}
  <div class="fit" bind:clientWidth={width} bind:clientHeight={height}>
    {#if deck?.slides.length}
      {#if fit > 0}<SlideView {deck} slide={deck.slides[0]} width={fit} />{/if}
    {:else}
      <Presentation size={26} strokeWidth={1.5} />
    {/if}
  </div>
{/snippet}

{#if framed}<PaperThumbnail {ratio}>{@render slide()}</PaperThumbnail>{:else}{@render slide()}{/if}

<style>
  .fit {
    display: grid;
    place-items: center;
    place-self: stretch;
    color: var(--quiet);
    pointer-events: none;
    user-select: none;
  }
</style>
