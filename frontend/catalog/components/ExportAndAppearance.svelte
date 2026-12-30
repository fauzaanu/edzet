<script lang="ts">
  import { onMount } from 'svelte'
  import { PanelHeader, SegmentedControl } from '$lib/ui'
  import ExportOptions from '$lib/popovers/ExportOptions.svelte'
  import AppearanceSection from '$lib/components/AppearanceSection.svelte'
  import { settings } from '$lib/stores/settings.svelte'
  import { choices } from '../catalog'

  let panel = $state('Export')
  let result = $state('')
  let content: HTMLDivElement
  let theme = $state('inherit')

  // Keep the standalone settings preview independent of desktop RPC and installed fonts.
  onMount(() => {
    const { save, loadSystemFonts, systemFonts, appearance } = settings
    settings.loadSystemFonts = async () => {
      settings.systemFonts = [{ family: 'Faruma', thaana: true, latin: false }, { family: 'Arial', thaana: false, latin: true }]
    }
    settings.save = async patch => {
      settings.appearance = { ...settings.appearance, ...patch }
      if (patch.theme) theme = patch.theme === 'system' ? 'light dark' : patch.theme
      return true
    }
    return () => Object.assign(settings, { save, loadSystemFonts, systemFonts, appearance })
  })
</script>

<PanelHeader title={panel}>
  <SegmentedControl label="Docked tool" options={choices(['Export', 'Appearance'])} value={panel}
    onchange={id => { panel = id; content.scrollTop = 0 }} />
</PanelHeader>
<div class="content" class:preferences={panel === 'Appearance'} bind:this={content} style:color-scheme={theme}>
  {#if panel === 'Export'}
    <ExportOptions onexport={format => result = format?.toUpperCase() ?? 'Print'} onpluginexport={format => result = format.label} />
    {#if result}<p role="status">{result} selected · Preview only</p>{/if}
  {:else}
    <AppearanceSection onscrolltop={() => content.scrollTop = 0} />
  {/if}
</div>

<style>
  .content { padding: var(--ui-spacing); max-block-size: 32rem; overflow: auto; }
  .preferences { container: preferences / inline-size; background: var(--frame); }
  p { padding: var(--ui-spacing); color: var(--accent); }
</style>
