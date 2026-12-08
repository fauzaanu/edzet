<script lang="ts">
  import { CircleAlert, CircleCheck, Download, LoaderCircle, RefreshCw } from '@lucide/svelte'
  import { blockedNote, phaseOf, statusText } from './state'
  import type { Updates } from './store.svelte'

  let { updates }: { updates: Updates } = $props()
  const phase = $derived(phaseOf(updates.status))
  const Icon = $derived(phase === 'error' ? CircleAlert : phase === 'up_to_date' || phase === 'ready_to_restart' ? CircleCheck
    : phase === 'checking' || phase === 'verifying' ? LoaderCircle : phase === 'idle' ? RefreshCw : Download)
  const note = $derived(blockedNote(updates.status))
</script>

<p class="status" class:failed={phase === 'error'} role="status">
  <Icon size={15} strokeWidth={1.75} aria-hidden="true" /><span>{statusText(updates.status)}</span>
</p>
{#if note}<p class="note">{note}</p>{/if}
{#if updates.failure}<p class="error" role="alert">{updates.failure}</p>{/if}

<style>
  .status { display: flex; align-items: flex-start; gap: 8px; font-size: var(--fs-13); overflow-wrap: anywhere; }
  .status :global(svg) { flex: none; margin-block-start: 2px; }
  .status.failed { color: var(--danger); }
  .note { color: var(--muted); font-size: var(--fs-12); overflow-wrap: anywhere; }
  .error { font-size: var(--fs-13); overflow-wrap: anywhere; }
</style>
