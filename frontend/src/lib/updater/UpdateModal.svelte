<script lang="ts">
  import { Download, ExternalLink, RotateCw } from '@lucide/svelte'
  import Modal from '../components/Modal.svelte'
  import ReleaseDetails from './ReleaseDetails.svelte'
  import StatusLine from './StatusLine.svelte'
  import { canInstall, installing, phaseOf } from './state'
  import type { Updates } from './store.svelte'

  let { updates }: { updates: Updates } = $props()
  const phase = $derived(phaseOf(updates.status))
</script>

<Modal title="Update Edzet" onclose={() => updates.close()} footer={actions}>
  <StatusLine {updates} />
  <ReleaseDetails {updates} />
</Modal>

{#snippet actions()}
  <button type="button" class="ghost footer-start" title="Open the release on GitHub" onclick={() => updates.viewRelease()}>
    <ExternalLink size={14} strokeWidth={1.75} />View release
  </button>
  {#if installing(updates.status)}
    <button type="button" onclick={() => void updates.cancel()}>Cancel</button>
  {:else if phase === 'ready_to_restart'}
    <button type="button" onclick={() => updates.close()}>Later</button>
    <button type="button" class="primary" onclick={() => void updates.restart()}>
      <RotateCw size={14} strokeWidth={1.75} />Restart now
    </button>
  {:else}
    <button type="button" title="Do not offer this version again" onclick={() => updates.skip()}>Skip version</button>
    <button type="button" onclick={() => updates.later()}>Later</button>
    {#if canInstall(updates.status)}
      <button type="button" class="primary" onclick={() => void updates.install()}>
        <Download size={14} strokeWidth={1.75} />Install update
      </button>
    {/if}
  {/if}
{/snippet}
