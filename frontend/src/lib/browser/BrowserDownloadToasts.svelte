<script lang="ts">
  import { onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { studio } from '../stores/workspace.svelte'
  import { lazy } from '../lazy.svelte'
  import { onBrowserDownload, type BrowserDownload } from './downloads'

  let { platform, enabled = true }: { platform: string; enabled?: boolean } = $props()
  const toast = lazy(() => import('../components/ExportToast.svelte'))
  let downloads = $state.raw<BrowserDownload[]>([])

  onMount(() => onBrowserDownload(download => {
    if (!enabled) return
    downloads = [...downloads, download]
    void toast.load().catch(cause => { studio.error = errorMessage(cause) })
  }))
</script>

{#if toast.component}
  {#each downloads.slice(0, 3) as download (download)}
    <toast.component file={download} {platform}
      onclose={() => { downloads = downloads.filter(item => item !== download) }} />
  {/each}
{/if}
