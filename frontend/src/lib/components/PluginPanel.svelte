<script lang="ts">
  import { errorMessage } from '../api/errors'
  import { preserveChatFocusInContainer } from '../ai/chatFocus'
  import { plugins, type PanelEntry, type RenderCleanup } from '../plugins/runtime.svelte'

  // Hosts the content a plugin draws for its dock panel.
  let { panel }: { panel: PanelEntry } = $props()
  let host: HTMLDivElement
  let error = $state('')

  $effect(() => {
    const entry = panel
    const container = host
    const abort = new AbortController()
    let cleanup: RenderCleanup | undefined
    let live = true
    error = ''
    try {
      cleanup = preserveChatFocusInContainer(container, () => plugins.renderPanel(entry, container), abort.signal)
    } catch (cause) {
      error = errorMessage(cause)
    }
    // An async render reports its failure through `ready`; show it here instead of leaving it unhandled.
    const ready = cleanup?.ready
    if (ready) {
      void (async () => {
        try { await ready } catch (cause) { if (live) error = errorMessage(cause) }
      })()
    }
    return () => {
      live = false
      abort.abort()
      try { cleanup?.() } catch (cause) { console.error('[plugin ' + entry.pluginId + '] panel cleanup failed', cause) }
      container.replaceChildren()
    }
  })
</script>

<div class="plugin-panel" data-plugin-panel={panel.pluginId} dir="auto" bind:this={host}></div>
{#if error}<p class="error" role="alert" dir="auto">{error}</p>{/if}

<style>
  .plugin-panel { min-inline-size: 0; padding-inline: 2px; overflow-wrap: anywhere; font-size: var(--fs-13); }
  .plugin-panel:empty { display: none; }
  .error { padding: 6px 8px; font-size: var(--fs-13); }
</style>
