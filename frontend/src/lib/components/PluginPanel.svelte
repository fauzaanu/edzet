<script lang="ts">
  import { errorMessage } from '../api/errors'
  import { plugins, type PanelEntry } from '../plugins/runtime.svelte'

  // Hosts the content a plugin draws for its dock panel.
  let { panel }: { panel: PanelEntry } = $props()
  let host: HTMLDivElement
  let error = $state('')

  $effect(() => {
    const entry = panel
    const container = host
    let cleanup: (() => void) | undefined
    error = ''
    try {
      cleanup = plugins.renderPanel(entry, container)
    } catch (cause) {
      error = errorMessage(cause)
    }
    return () => {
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
