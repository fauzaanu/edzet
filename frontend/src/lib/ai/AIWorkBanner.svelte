<script lang="ts">
  // The "AI working · Stop" control for a presentation or spreadsheet held by
  // an AI chat run: provider mark and name, and a Stop that unlocks.
  import { Square } from '@lucide/svelte'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import type { PresenceMode } from '../stores/presence.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { presence } from '../stores/presence.svelte'
  import { providers, type HarnessId } from './providers'

  let { documentId, noun = 'item' }: { documentId: string; noun?: string } = $props()

  const runs = $derived(presence.locking(documentId))
  const activity = $derived.by((): PresenceMode | null => {
    const glow = presence.glow(documentId)
    const modes = [glow.page, ...presence.items(documentId).map(item => item.mode)]
    return modes.includes('write') ? 'write' : modes.includes('read') ? 'read' : null
  })

  function stop() {
    for (const run of runs) void assistant.stop(run.id)
  }
</script>

{#if runs.length}
  <div class="ai-work" role="status" lang="en" dir="ltr"
    title={'The AI is working on this ' + noun + '. Editing returns when it finishes or you stop it.'}>
    <ProviderIcon provider={runs[0].harness as HarnessId} size={14} />
    <span>{providers.find(item => item.id === runs[0].harness)?.label ?? 'AI'} {activity === 'write' ? 'writing' : activity === 'read' ? 'reading' : 'working'}</span>
    <button type="button" class="ghost sm" onclick={stop} aria-label="Stop the AI and edit again">
      <Square size={11} strokeWidth={2.4} fill="currentColor" aria-hidden="true" />Stop
    </button>
  </div>
{/if}

<style>
  .ai-work {
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: 8px;
    block-size: 28px;
    padding-inline: 10px 4px;
    border-radius: 999px;
    background: color-mix(in srgb, var(--paper) 88%, #10b981);
    box-shadow: 0 0 0 1px rgb(16 185 129 / 45%), 0 0 18px rgb(16 185 129 / 28%);
    color: light-dark(#047857, #6ee7b7);
    font-size: var(--fs-13);
    font-weight: 600;
    white-space: nowrap;
  }
  .ai-work button { display: inline-flex; align-items: center; gap: 5px; min-block-size: 22px; padding-inline: 8px; border-radius: 999px; color: inherit; }
  @media print { .ai-work { display: none; } }
</style>
