<script lang="ts">
  import { onDestroy, type Snippet } from 'svelte'

  let { label, children }: { label: string; children: Snippet } = $props()
  let viewport: HTMLDivElement
  let thumbEl = $state<HTMLDivElement>()
  let height = $state(0)
  let content = $state(0)
  let thumbY = 0
  let scrollRaf = 0
  let grab = 0

  // macOS can hide native scrollbars while idle. Keep the native scrolling
  // behavior and draw a persistent thumb only when the file list overflows.
  const overflow = $derived(content > height + 1 && height > 0)
  const track = $derived(Math.max(0, height - 16))
  const thumb = $derived(overflow ? Math.min(track, Math.max(24, track * height / content)) : 0)
  const travel = $derived(track - thumb)

  function syncThumb() {
    if (!overflow || !viewport) {
      thumbY = 0
      return
    }
    const range = content - height
    thumbY = range > 0 ? travel * Math.max(0, Math.min(1, viewport.scrollTop / range)) : 0
    if (thumbEl) thumbEl.style.transform = `translateY(${thumbY}px)`
  }

  function onScroll() {
    if (!overflow || scrollRaf) return
    scrollRaf = requestAnimationFrame(() => {
      scrollRaf = 0
      syncThumb()
    })
  }

  $effect(() => {
    void overflow
    void travel
    void content
    void height
    void thumbEl
    syncThumb()
  })

  onDestroy(() => {
    if (scrollRaf) cancelAnimationFrame(scrollRaf)
  })

  let activePointer: number | null = null

  function drag(event: PointerEvent & { currentTarget: HTMLDivElement }) {
    const rail = event.currentTarget
    if (activePointer !== event.pointerId || !rail.hasPointerCapture(event.pointerId) || !travel) return
    viewport.scrollTop = (event.clientY - rail.getBoundingClientRect().top - grab) * (content - height) / travel
    syncThumb()
  }

  function start(event: PointerEvent & { currentTarget: HTMLDivElement }) {
    if (event.button !== 0 || !event.isPrimary) return
    event.preventDefault()
    syncThumb()
    const rail = event.currentTarget
    const y = event.clientY - rail.getBoundingClientRect().top - thumbY
    grab = y >= 0 && y <= thumb ? y : thumb / 2
    activePointer = event.pointerId
    rail.setPointerCapture(event.pointerId)
    drag(event)
  }

  function stop(event: PointerEvent & { currentTarget: HTMLDivElement }) {
    if (activePointer !== event.pointerId) return
    activePointer = null
    grab = 0
    const rail = event.currentTarget
    if (rail.hasPointerCapture(event.pointerId)) rail.releasePointerCapture(event.pointerId)
  }
</script>

<div class="pane">
  <div class="viewport" role="region" aria-label={label} bind:this={viewport}
    bind:clientHeight={height} onscroll={onScroll}>
    {#if overflow}
      <!-- Keep the rail inside the viewport so wheel gestures over it still scroll files. -->
      <div class="anchor">
        <div class="rail" aria-hidden="true" style:height={track + 'px'}
          onpointerdown={start} onpointermove={drag}
          onpointerup={stop} onpointercancel={stop} onlostpointercapture={stop}>
          <div class="thumb" bind:this={thumbEl} style:height={thumb + 'px'}></div>
        </div>
      </div>
    {/if}
    <div class="contents" class:overflow bind:offsetHeight={content}>
      {@render children()}
    </div>
  </div>
</div>

<style>
  .pane {
    position: relative;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 46px;
    margin: 0 8px 8px;
    border: 1px solid color-mix(in srgb, var(--ink) 11%, transparent);
    border-radius: var(--r-card);
    background: var(--file-panel);
    overflow: hidden;
  }
  .viewport {
    min-inline-size: 0;
    min-block-size: 0;
    overflow-x: hidden;
    overflow-y: auto;
    overscroll-behavior: contain;
    scrollbar-width: none;
    scroll-padding-block: 5px;
  }
  .viewport::-webkit-scrollbar { display: none; }
  .contents { display: flow-root; padding: 5px 6px; container-type: inline-size; }
  .contents.overflow { padding-inline-end: 17px; }
  .anchor {
    position: sticky;
    inset-block-start: 0;
    block-size: 0;
    z-index: var(--z-sticky);
  }
  .rail {
    position: absolute;
    inset-block-start: 8px;
    inset-inline-end: 0;
    inline-size: 16px;
    touch-action: none;
    cursor: pointer;
  }
  .rail::before, .thumb {
    position: absolute;
    inset-inline: 5px;
    border-radius: var(--r-chip);
    background: color-mix(in srgb, var(--ink) 6%, transparent);
  }
  .rail::before { content: ''; inset-block: 0; }
  .thumb { background: color-mix(in srgb, var(--ink) 44%, transparent); }
  .rail:is(:hover, :active) .thumb { background: color-mix(in srgb, var(--ink) 65%, transparent); }
</style>
