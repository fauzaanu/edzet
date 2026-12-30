<script lang="ts">
  import { Button } from '../ui'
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
  <Button variant="ghost" class="footer-start" title="Open the release on GitHub" onclick={() => updates.viewRelease()}>
    <ExternalLink size={14} strokeWidth={1.75} />View release
  </Button>
  {#if installing(updates.status)}
    <Button onclick={() => void updates.cancel()}>Cancel</Button>
  {:else if phase === 'ready_to_restart'}
    <Button onclick={() => updates.close()}>Later</Button>
    <Button variant="primary" onclick={() => void updates.restart()}>
      <RotateCw size={14} strokeWidth={1.75} />Restart now
    </Button>
  {:else}
    <Button title="Do not offer this version again" onclick={() => updates.skip()}>Skip version</Button>
    <Button onclick={() => updates.later()}>Later</Button>
    {#if canInstall(updates.status)}
      <Button variant="primary" onclick={() => void updates.install()}>
        <Download size={14} strokeWidth={1.75} />Install update
      </Button>
    {/if}
  {/if}
{/snippet}
