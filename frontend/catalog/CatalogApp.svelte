<script lang="ts">
  import { Tooltip as BitsTooltip } from 'bits-ui'
  import { Check, FileCode, Link, Monitor, Smartphone } from '@lucide/svelte'
  import { Badge, Button, EmptyState, IconButton, Modal, PanelHeader } from '$lib/ui'
  import { accentPalette } from '$lib/accent'
  import { semanticCssValues } from '$lib/appearance/tokens'
  import { accents, blockSpec, groups, imageUrl, native, overview, readRoute, routeUrl, type Page } from './catalog'
  import { readProps } from './props'
  import Sidebar from './components/Sidebar.svelte'
  import Toolbar from './components/Toolbar.svelte'
  import References from './components/References.svelte'
  import Foundations from './components/Foundations.svelte'
  import BlockPreview from './components/BlockPreview.svelte'
  import Playground from './components/Playground.svelte'

  let route = $state(readRoute())
  const page = $derived(route.page)
  const block = $derived(blockSpec(page))
  const entry = $derived(native.get(page))
  const category = $derived(Object.entries(groups).find(([, items]) => items.some(id => id === page))?.[0])
  const seed = $derived(accents.find(item => item.id === route.accent)!.seed)
  const palette = $derived(seed ? accentPalette(seed) : { light: 'var(--muted)', dark: 'var(--muted)', fill: 'var(--muted)' })
  let browsing = $state(false)
  let copied = $state(false)
  let manualLink = $state('')
  let reset = $state(0)
  let sources = $state<References>()
  let main: HTMLElement
  let timer: ReturnType<typeof setTimeout>

  $effect(() => {
    for (const [id, value] of Object.entries(route.appearance)) {
      for (const [property, css] of Object.entries(semanticCssValues(id, value))) {
        document.documentElement.style.setProperty(property, css)
      }
    }
  })
  $effect(() => {
    const url = routeUrl(route)
    if (url.href !== location.href) history.replaceState(null, '', url)
  })
  $effect(() => {
    document.title = (overview[page] ?? page) + ' · Edzet Design System'
    main.scrollTop = 0
    copied = false
  })

  function navigate(next: Page) {
    browsing = false
    if (page !== next) {
      route.page = next
      route.props = readProps()
      history.pushState(null, '', routeUrl(route))
    }
  }
  function restore() {
    route = readRoute()
    browsing = false
  }
  async function copyLink() {
    try {
      await navigator.clipboard.writeText(location.href)
      copied = true
      clearTimeout(timer)
      timer = setTimeout(() => copied = false, 1600)
    } catch {
      manualLink = location.href
    }
  }
</script>

<svelte:window onpopstate={restore} onhashchange={restore} />

<BitsTooltip.Provider delayDuration={300}>
  <div class="app" style:color-scheme={route.theme} style:--accent-light={palette.light}
    style:--accent-dark={palette.dark} style:--accent-fill={palette.fill}>
    <aside><Sidebar {page} {navigate} /></aside>
    <div class="workspace">
      <Toolbar bind:route browse={() => browsing = true} />
      <main bind:this={main}>
        <div class="content">
          <div class="title">
            <div><p>{category}</p><h1>{overview[page] ?? page}</h1></div>
            <Button variant="ghost" size="sm" onclick={copyLink}>
              {#if copied}<Check size={15} />Copied{:else}<Link size={15} />Copy link{/if}
            </Button>
          </div>
          {#if overview[page] && page !== 'Typography'}
            <Foundations {page} {navigate} />
          {:else}
            <div class="stage" class:parity={route.view === 'parity' && !!entry}>
              {#if route.view === 'mobile' || (route.view === 'parity' && entry)}
                <article>
                  <PanelHeader title="Mobile / Android native">
                    <Smartphone size={16} />
                    {#if entry}
                      <Badge>{entry.widthDp} dp · 3×</Badge>
                      <IconButton size="xs" label="View Android source" title={entry.androidSource}
                        onclick={() => sources?.showAndroid()}><FileCode size={15} /></IconButton>
                    {/if}
                  </PanelHeader>
                  <div class="native">
                    {#if entry}
                      <img src={imageUrl(entry[route.theme])} width={entry.widthDp}
                        alt={entry.label + ' · Android native · ' + route.theme} />
                    {:else}
                      <EmptyState message="Desktop-only — no Android native equivalent required" />
                    {/if}
                  </div>
                </article>
              {/if}
              <article hidden={route.view === 'mobile'}>
                <PanelHeader title="Desktop / Web"><Monitor size={16} /><Badge tone="success">Live Svelte</Badge></PanelHeader>
                {#key page + reset}
                  {#if block && page !== 'ChatOptions'}
                    <BlockPreview {page} {navigate} rtl={route.rtl} bind:values={route.props} />
                  {:else}
                    <Playground {page} rtl={route.rtl} bind:values={route.props} onreset={() => { route.props = readProps(); reset++ }} />
                  {/if}
                {/key}
              </article>
            </div>
            {#if block}
              <section class="composition">
                <h2>Composed of</h2>
                {#each block.controls as control}
                  <Button size="sm" onclick={() => navigate(control)}>{control}</Button>
                {/each}
              </section>
            {/if}
            {#key page}<References {page} bind:this={sources} />{/key}
          {/if}
        </div>
      </main>
    </div>
    {#if browsing}
      <Modal title="Browse components" onclose={() => browsing = false}>
        <div class="drawer"><Sidebar {page} {navigate} /></div>
      </Modal>
    {/if}
    {#if manualLink}
      <Modal title="Copy link" onclose={() => manualLink = ''}><code>{manualLink}</code></Modal>
    {/if}
  </div>
</BitsTooltip.Provider>

<style>
  .app { block-size: 100dvh; --writing-font: "Faruma", var(--ui-font); }
  aside { display: none; background: var(--chrome); border-inline-end: 1px solid var(--line); }
  .drawer { block-size: min(65vh, 42rem); }
  .workspace { container: workspace / inline-size; display: flex; flex-direction: column; min-inline-size: 0; }
  main { flex: 1; min-block-size: 0; overflow: auto; }
  .content {
    max-inline-size: 1240px; margin-inline: auto; padding: clamp(12px, 3cqi, 36px);
    display: flex; flex-direction: column; gap: calc(var(--ui-spacing) * 2.5);
  }
  .composition { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ui-spacing); }
  .composition h2 { font-size: var(--fs-13); margin-inline-end: var(--ui-spacing); }
  .composition :global(button) { border-radius: var(--r-full); }
  .title { display: flex; align-items: center; justify-content: space-between; gap: var(--ui-spacing); flex-wrap: wrap; }
  .title p { font-size: var(--fs-13); color: var(--muted); }
  h1 { font-size: var(--fs-28); line-height: 1.3; letter-spacing: -.025em; font-weight: 650; overflow-wrap: anywhere; }
  .stage { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-section); }
  article[hidden] { display: none; }
  article {
    display: flex; flex-direction: column; min-inline-size: 0; background: var(--paper);
    border-radius: var(--r-card); box-shadow: var(--paper-shadow);
  }
  article > :global(.ui-header) {
    padding-inline: var(--space-section); min-block-size: var(--h-workspace-header);
    border-block-end: 1px solid var(--line); padding-block: var(--ui-spacing);
  }
  article > :global(.ui-header > svg) { order: -1; color: var(--muted); }
  .native {
    display: grid; grid-template-columns: minmax(0, 1fr); flex: 1; justify-items: center; align-content: center;
    border-end-start-radius: inherit; border-end-end-radius: inherit;
    padding: var(--space-section) var(--ui-spacing); min-block-size: 13rem;
    background: radial-gradient(var(--line) 1px, transparent 1px) center / var(--space-section) var(--space-section) var(--chrome);
  }
  img { display: block; max-inline-size: 100%; block-size: auto; box-shadow: var(--raise-1); }
  code { overflow-wrap: anywhere; }
  @media (min-width: 900px) {
    .app { grid-template-columns: min(31vw, 17rem) minmax(0, 1fr); }
    aside { display: block; min-block-size: 0; }
  }
  @container workspace (min-width: 720px) {
    .parity { grid-template-columns: minmax(0, 1fr) minmax(0, 1.13fr); }
  }
</style>
