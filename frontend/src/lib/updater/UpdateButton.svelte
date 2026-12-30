<script lang="ts">
  import { Button } from '../ui'
  import { Download, RotateCw } from '@lucide/svelte'
  import { installing, offered, phaseOf } from './state'
  import type { Updates } from './store.svelte'

  let { updates }: { updates: Updates } = $props()
  const ready = $derived(phaseOf(updates.status) === 'ready_to_restart')
  const label = $derived(ready ? 'Restart' : installing(updates.status) ? `${updates.status?.progress.percent ?? 0}%` : 'Update')
  const title = $derived(ready ? 'Restart to finish update'
    : installing(updates.status) ? 'Update downloading' : `Version ${offered(updates.status)} is available`)
</script>

{#if updates.visible}
  <Button variant="ghost" class="labelled" {title} aria-label={title} aria-haspopup="dialog" onclick={() => updates.open()}>
    {#if ready}<RotateCw size={15} strokeWidth={1.75} />{:else}<Download size={15} strokeWidth={1.75} />{/if}
    <span class="action-label">{label}</span>
  </Button>
{/if}
