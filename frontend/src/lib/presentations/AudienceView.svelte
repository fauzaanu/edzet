<script lang="ts">
  import { onMount } from 'svelte'
  import { dimensions, parse, type Deck } from './deck'
  import { openShowChannel } from './presenter'
  import SlideView from './SlideView.svelte'

  // The audience window of a show: slides only, kept in step with the
  // presenter view over BroadcastChannel. It never shows notes.
  let deck = $state<Deck | null>(null)
  let source = ''
  let index = $state(0)
  let blank = $state<'' | 'black' | 'white'>('')
  let ended = $state(false)
  let width = $state(0)
  let height = $state(0)
  const size = $derived(deck ? dimensions(deck.settings.size) : [1280, 720])
  const fit = $derived(Math.max(40, Math.min(width, height * size[0] / size[1])))

  onMount(() => {
    const channel = openShowChannel(message => {
      if (message.type === 'end') { ended = true; return }
      if (message.type !== 'state') return
      if (message.body !== source) {
        try {
          deck = parse(message.body)
          source = message.body
        } catch { return }
      }
      ended = false
      index = message.index
      blank = message.blank
    })
    channel?.postMessage({ type: 'hello' })
    const keys = (event: KeyboardEvent) => { if (event.key === 'f') void document.documentElement.requestFullscreen?.().catch(() => undefined) }
    window.addEventListener('keydown', keys)
    return () => {
      window.removeEventListener('keydown', keys)
      channel?.close()
    }
  })
</script>

<svelte:head><title>Edzet audience</title></svelte:head>

<main class="app audience" lang="en" dir="ltr" bind:clientWidth={width} bind:clientHeight={height}>
  {#if deck && deck.slides[index] && !ended}
    <SlideView {deck} slide={deck.slides[index]} width={fit} media="live" label={`Slide ${index + 1}`} />
  {:else}
    <p>{ended ? 'The show has ended.' : 'Waiting for the presenter. Press F for full screen.'}</p>
  {/if}
  {#if blank}<div class="blank {blank}"></div>{/if}
</main>

<style>
  .app.audience { color-scheme: dark; position: fixed; inset: 0; display: grid; place-items: center; background: var(--shade); color: var(--muted); overflow: hidden; }
  .blank { position: absolute; inset: 0; }
  .blank.black { background: var(--shade); }
  .blank.white { background: var(--control-white); }
</style>
