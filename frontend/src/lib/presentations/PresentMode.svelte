<script lang="ts">
  import { Button, Input } from '../ui'
  import { onMount, tick, untrack } from 'svelte'
  import { fade, fly } from 'svelte/transition'
  import { ChevronLeft, ChevronRight, Monitor, Pause, Play, RotateCcw, X } from '@lucide/svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { dimensions, slideTitle, type Deck, type Transition } from './deck'
  import { ShowKeys, step } from './keys'
  import { formatDuration, openShowChannel, Stopwatch, type ShowMessage } from './presenter'
  import SlideView from './SlideView.svelte'

  export type ShowView = 'show' | 'presenter' | 'rehearse'

  let { deck, documentId, source, start = 0, view, onexit }: {
    deck: Deck
    documentId: string
    /** The stored body, sent to an audience window so it draws the same deck. */
    source: string
    start?: number
    view: ShowView
    onexit: (index: number, rehearsed?: number) => void
  } = $props()

  const hidden = $derived(deck.slides.map(slide => !!slide.hidden))
  const firstVisible = (from: number) => hidden[from] === false ? from : Math.max(0, step(hidden, from, 1))
  let index = $state(0)
  let blank = $state<'' | 'black' | 'white'>('')
  let root = $state<HTMLDivElement>()
  let stageWidth = $state(0)
  let stageHeight = $state(0)
  let jump = $state('')
  let now = $state(Date.now())
  let finished = $state(false)
  let audienceNotice = $state('')
  const watch = new Stopwatch()
  let elapsed = $state(0)
  let running = $state(false)
  const keys = new ShowKeys()
  const reduced = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
  const presenter = $derived(view !== 'show')
  const slide = $derived(deck.slides[index])
  const nextIndex = $derived(step(hidden, index, 1))
  const visibleCount = $derived(hidden.filter(item => !item).length)
  const position = $derived(hidden.slice(0, index + 1).filter(item => !item).length)
  const size = $derived(dimensions(deck.settings.size))
  const fit = (w: number, h: number) => Math.max(40, Math.min(w, h * size[0] / size[1]))
  const effective = $derived<Transition>(slide?.transition ?? deck.settings.transition)

  let channel: BroadcastChannel | null = null
  const broadcast = (message: ShowMessage) => { try { channel?.postMessage(message) } catch { /* The audience window closed. */ } }

  $effect(() => {
    if (!browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    broadcast({ type: 'state', documentId, body: source, index, blank })
  })

  onMount(() => {
    index = firstVisible(Math.max(0, Math.min(start, deck.slides.length - 1)))
    channel = openShowChannel(message => {
      if (message.type === 'hello') broadcast({ type: 'state', documentId, body: source, index, blank })
    })
    if (view === 'rehearse') watch.start()
    const clock = setInterval(() => {
      now = Date.now()
      elapsed = watch.elapsed()
      running = watch.running
    }, 250)
    if (view === 'show') void root?.requestFullscreen?.().catch(() => undefined)
    const fullscreen = () => { if (view === 'show' && !document.fullscreenElement && entered) exit() }
    let entered = false
    const mark = () => { if (document.fullscreenElement) entered = true }
    document.addEventListener('fullscreenchange', mark)
    document.addEventListener('fullscreenchange', fullscreen)
    void tick().then(() => root?.focus())
    return () => {
      clearInterval(clock)
      document.removeEventListener('fullscreenchange', mark)
      document.removeEventListener('fullscreenchange', fullscreen)
      broadcast({ type: 'end' })
      channel?.close()
      if (document.fullscreenElement) void document.exitFullscreen?.().catch(() => undefined)
    }
  })

  function go(target: number) {
    if (target < 0 || target >= deck.slides.length) return
    blank = ''
    index = target
    if (presenter && !watch.running && view === 'presenter' && !finished) watch.start()
  }

  function next() {
    if (blank) { blank = ''; return }
    const target = step(hidden, index, 1)
    if (target < 0) {
      if (view === 'show') exit()
      else finished = true
      return
    }
    go(target)
  }

  function back() {
    finished = false
    const target = step(hidden, index, -1)
    if (target >= 0) go(target)
  }

  function exit() {
    onexit(index, view === 'rehearse' ? watch.elapsed() : undefined)
  }

  function keydown(event: KeyboardEvent) {
    const target = event.target as HTMLElement
    if (target.closest('input, textarea')) {
      if (event.key === 'Escape') target.blur()
      return
    }
    const action = keys.handle(event, !!blank)
    if (!action) return
    event.preventDefault()
    event.stopPropagation()
    switch (action.type) {
      case 'next': next(); break
      case 'back': back(); break
      case 'first': go(firstVisible(0)); break
      case 'last': go(step(hidden, deck.slides.length, -1)); break
      case 'goto': go(Math.min(action.number, deck.slides.length) - 1); break
      case 'blank': blank = blank === action.color ? '' : action.color; break
      case 'unblank': blank = ''; break
      case 'exit': exit(); break
    }
  }

  // Advance timing: after a delay, or when the slide's first audio or video ends.
  $effect(() => {
    const current = index
    const advance = effective.advance
    if (finished || blank) return
    if (advance === 'delay' && (effective.delaySeconds ?? 0) > 0) {
      const timer = setTimeout(() => { if (index === current) next() }, (effective.delaySeconds ?? 0) * 1000)
      return () => clearTimeout(timer)
    }
    if (advance === 'media') {
      let media: HTMLMediaElement | null = null
      const onended = () => { if (index === current) next() }
      void tick().then(() => {
        media = root?.querySelector<HTMLMediaElement>('.show-current audio, .show-current video') ?? null
        media?.addEventListener('ended', onended)
        void media?.play().catch(() => undefined)
      })
      return () => media?.removeEventListener('ended', onended)
    }
  })

  function clickSlide(event: MouseEvent) {
    if ((event.target as HTMLElement).closest('audio, video, button, input')) return
    next()
  }

  function enter(node: Element) {
    const duration = reduced ? 0 : effective.durationMs || 450
    if (effective.type === 'fade') return fade(node, { duration })
    if (effective.type === 'slide') return fly(node, { duration, x: 120, opacity: 0 })
    return fade(node, { duration: 0 })
  }

  function openAudience() {
    const opened = window.open(location.pathname + location.search + '#edzet-audience', 'edzet-audience', 'popup,width=1280,height=720')
    audienceNotice = opened ? 'Audience window open. Move it to the second display.' : 'This window could not open another one.'
  }

  function submitJump(event: SubmitEvent) {
    event.preventDefault()
    const number = Number(jump)
    if (Number.isInteger(number) && number >= 1) go(Math.min(number, deck.slides.length) - 1)
    jump = ''
    root?.focus()
  }

  const clock = $derived(new Date(now).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }))
</script>

<div class="present" class:presenter bind:this={root} tabindex="-1" role="dialog" aria-modal="true"
  aria-label={view === 'show' ? 'Slide show' : view === 'rehearse' ? 'Rehearse' : 'Presenter view'} onkeydown={keydown}>
  {#if !presenter}
    <div class="show-stage" bind:clientWidth={stageWidth} bind:clientHeight={stageHeight} onclick={clickSlide} role="presentation">
      {#if slide}
        {#key index}
          <div class="show-current" in:enter>
            <SlideView {deck} {slide} width={fit(stageWidth, stageHeight)} media="live" label={`Slide ${position} of ${visibleCount}`} />
          </div>
        {/key}
      {/if}
      {#if blank}<div class="blank {blank}" aria-label={blank === 'black' ? 'Black screen' : 'White screen'}></div>{/if}
    </div>
  {:else}
    <header class="presenter-bar">
      <div class="timer" role="timer" aria-label="Elapsed time">
        <strong>{formatDuration(elapsed)}</strong>
        <Button variant="ghost" class="icon" title={running ? 'Pause timer' : 'Start timer'} aria-label={running ? 'Pause timer' : 'Start timer'}
          onclick={() => { watch.toggle(); running = watch.running }}>
          {#if running}<Pause size={15} />{:else}<Play size={15} />{/if}
        </Button>
        <Button variant="ghost" class="icon" title="Reset timer" aria-label="Reset timer" onclick={() => { watch.reset(); elapsed = 0 }}>
          <RotateCcw size={15} />
        </Button>
      </div>
      <span class="clock" title="Clock">{clock}</span>
      <span class="count">Slide {position} of {visibleCount}</span>
      <form class="jump" onsubmit={submitJump}>
        <Input type="number" min="1" max={deck.slides.length} bind:value={jump} placeholder="Go to" aria-label="Go to slide number" />
      </form>
      <div class="spacer"></div>
      {#if view === 'presenter'}
        <Button variant="ghost" class="labelled" title="Open slides in a second window for the audience" onclick={openAudience}>
          <Monitor size={15} />Audience
        </Button>
      {/if}
      <Button variant="ghost" class="labelled" onclick={exit} title="End (Escape)"><X size={15} />End</Button>
    </header>
    {#if audienceNotice}<p class="notice" role="status">{audienceNotice}</p>{/if}
    <div class="presenter-body">
      <section class="current-pane" bind:clientWidth={stageWidth} bind:clientHeight={stageHeight} aria-label="Current slide">
        {#if slide}
          <div class="show-current" onclick={clickSlide} role="presentation">
            <SlideView {deck} {slide} width={fit(stageWidth, stageHeight - 8)} media="live" label={`Current slide ${position}`} />
            {#if blank}<div class="blank {blank} inset"></div>{/if}
          </div>
        {/if}
        {#if finished}<p class="finished" role="status">End of show. {view === 'rehearse' ? `Total time ${formatDuration(elapsed)}.` : ''}</p>{/if}
      </section>
      <aside class="side-pane">
        <div class="next">
          <h3>Next</h3>
          {#if nextIndex >= 0}
            <SlideView {deck} slide={deck.slides[nextIndex]} width={260} label="Next slide" />
            <p class="next-title" dir="auto">{slideTitle(deck.slides[nextIndex])}</p>
          {:else}
            <p class="muted">End of show</p>
          {/if}
        </div>
        <div class="notes">
          <h3>Notes</h3>
          <div class="notes-text" dir="auto">{slide?.notes || 'No speaker notes for this slide.'}</div>
        </div>
        <div class="nav">
          <Button onclick={back} aria-label="Previous slide"><ChevronLeft size={16} />Back</Button>
          <Button variant="primary" onclick={next} aria-label="Next slide">Next<ChevronRight size={16} /></Button>
        </div>
      </aside>
    </div>
  {/if}
</div>

<style>
  .present {
    color-scheme: dark;
    position: fixed;
    z-index: var(--ui-popup-layer);
    inset: var(--win-titlebar-h, 0px) 0 0;
    display: flex;
    flex-direction: column;
    background: var(--shade);
    color: var(--control-white);
    outline: none;
  }
  .present.presenter { background: var(--frame); color: var(--ink); }
  .show-stage { position: relative; flex: 1; display: grid; place-items: center; overflow: hidden; cursor: none; }
  .show-stage:hover { cursor: default; }
  .show-current { position: relative; grid-area: 1 / 1; }
  .show-stage > .show-current { display: grid; place-items: center; }
  .blank { position: absolute; inset: 0; z-index: var(--z-dock); }
  .blank.black { background: var(--shade); }
  .blank.white { background: var(--control-white); }
  .presenter-bar { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 14px; min-inline-size: 0; padding: 8px 14px; border-bottom: 1px solid var(--line); }
  .presenter-bar :global(button) { color: inherit; }
  .timer { display: inline-flex; align-items: center; gap: 4px; }
  .timer strong { font-size: var(--fs-22); font-variant-numeric: tabular-nums; min-inline-size: 4.5ch; }
  .clock, .count { color: var(--muted); font-variant-numeric: tabular-nums; }
  .jump :global(input) { inline-size: 6rem; background: var(--hover); color: inherit; border: 0; }
  .spacer { flex: 1; }
  .notice { margin: 0; padding: 6px 14px; color: var(--muted); font-size: var(--fs-13); }
  .presenter-body { flex: 1; min-block-size: 0; min-inline-size: 0; display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 16px; padding: 16px; }
  .current-pane { min-block-size: 0; min-inline-size: 0; display: grid; place-items: center; align-content: center; gap: 12px; overflow: hidden; }
  .side-pane { min-block-size: 0; min-inline-size: 0; display: flex; flex-direction: column; gap: 16px; }
  h3 { margin: 0 0 6px; color: var(--muted); font-size: var(--fs-12); font-weight: 600; text-transform: uppercase; letter-spacing: .04em; }
  .next-title { margin: 6px 0 0; color: var(--muted); font-size: var(--fs-13); }
  .notes { flex: 1; min-block-size: 0; display: flex; flex-direction: column; }
  .notes-text { flex: 1; overflow: auto; white-space: pre-wrap; font-family: var(--writing-font); font-size: var(--fs-18); line-height: 1.6; }
  .notes-text:dir(rtl) { line-height: 1.8; letter-spacing: 0; }
  .nav { display: flex; gap: 8px; }
  .nav :global(button) { flex: 1; display: inline-flex; align-items: center; justify-content: center; gap: 4px; }
  .muted { color: var(--quiet); }
  .finished { color: var(--muted); }
  @media (max-width: 760px) {
    .presenter-body { grid-template-columns: 1fr; overflow: auto; }
  }
</style>
