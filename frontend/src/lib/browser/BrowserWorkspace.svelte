<script lang="ts">
  import { onMount } from 'svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import BrowserFindBar from './BrowserFindBar.svelte'
  import BrowserSetup from './BrowserSetup.svelte'
  import BrowserTabStrip from './BrowserTabStrip.svelte'
  import BrowserToolbar from './BrowserToolbar.svelte'
  import BrowserViewport from './BrowserViewport.svelte'

  let { store = browserStore, onswitchtosidepane }: {
    store?: BrowserStore
    onswitchtosidepane?: () => void
  } = $props()

  let toolbar = $state<{ focusAddressBar?: () => void }>()

  onMount(() => {
    store.setSurfaceMode('workspace')
    return () => {
      if (store.surfaceMode === 'workspace') {
        store.setSurfaceMode(store.sidePaneOpen ? 'side-pane' : 'hidden')
      }
    }
  })

  function handleKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || store.overlaySuppressed) return
    store.handleKeydown(event, {
      focusAddressBar: () => toolbar?.focusAddressBar?.(),
    })
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section
  class="browser-workspace"
  aria-label="Browser workspace"
  data-browser-surface="workspace"
  onkeydown={handleKeydown}
>
  {#if !store.installed}
    <BrowserSetup {store} />
  {:else}
    <BrowserTabStrip {store} />
    <BrowserToolbar
      bind:this={toolbar}
      {store}
      surface="workspace"
      onswitchsurface={onswitchtosidepane}
    />
    {#if store.findOpen}
      <BrowserFindBar {store} />
    {/if}
    <BrowserViewport {store} />
  {/if}
</section>

<style>
  .browser-workspace {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    overflow: hidden;
  }
  @media print {
    .browser-workspace {
      display: none;
    }
  }
</style>
