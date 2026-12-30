<script lang="ts">
  import { dimensions, type Deck, type ResolvedTheme, type Slide } from './deck'
  import { ensureSlideCSS, renderSlide, type MediaMode } from './render'

  let { deck, slide, width, media = 'static', ids = false, label, mediaVersion = 0, resolvedTheme }: {
    deck: Deck
    slide: Slide
    /** Rendered width in CSS pixels; the slide scales to fit. */
    width: number
    media?: MediaMode
    ids?: boolean
    label?: string
    /** Changes when vault media changes so images reload. */
    mediaVersion?: number
    /** Pre-resolved theme hoisted by the workspace to avoid recomputing per thumbnail. */
    resolvedTheme?: ResolvedTheme
  } = $props()

  ensureSlideCSS()
  const size = $derived(dimensions(deck.settings.size))
  const scale = $derived(Math.max(0.01, width / size[0]))
  const markup = $derived(renderSlide(deck, slide, { media, ids, mediaVersion }, resolvedTheme))
</script>

<div class="slide-view" role="img" aria-label={label} style:inline-size={width + 'px'} style:block-size={size[1] * scale + 'px'}>
  <div class="slide-scale" style:transform={`scale(${scale})`}>{@html markup}</div>
</div>

<style>
  .slide-view { position: relative; overflow: hidden; flex: none; }
  .slide-scale { position: absolute; inset-block-start: 0; inset-inline-start: 0; transform-origin: 0 0; }
  /* Slides are always laid out left to right; text inside sets its own direction. */
  .slide-scale { direction: ltr; }
</style>
