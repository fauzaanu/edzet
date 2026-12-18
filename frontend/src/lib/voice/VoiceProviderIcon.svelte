<script lang="ts">
  import { resolvePluginIcon } from '../plugins/icons'
  import type { RegisteredVoiceProvider } from '../plugins/voiceBridge'

  let { provider, size = 15 }: { provider: RegisteredVoiceProvider | null; size?: number } = $props()
  const Icon = $derived(resolvePluginIcon(provider?.icon, 'Mic'))
</script>

<span aria-hidden="true" style:width={size + 'px'} style:height={size + 'px'}>
  {#if provider?.iconSvg}
    {@html provider.iconSvg}
  {:else}
    <Icon {size} strokeWidth={1.85} />
  {/if}
</span>

<style>
  span { display: inline-flex; flex: none; }
  span :global(svg) { inline-size: 100%; block-size: 100%; }
</style>
