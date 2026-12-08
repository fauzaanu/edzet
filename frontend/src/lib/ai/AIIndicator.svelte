<script lang="ts">
  // The one "AI writing · Stop" indicator, in the top bar for documents,
  // presentations and spreadsheets alike: provider logo, two words and a Stop
  // that unlocks the item. Square corners; never printed.
  import { Square } from '@lucide/svelte'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { presence } from '../stores/presence.svelte'
  import type { HarnessId } from './providers'

  let { documentId, noun = 'document' }: { documentId: string | undefined; noun?: string } = $props()

  const runs = $derived(presence.locking(documentId))
  const activity = $derived.by(() => {
    const glow = presence.glow(documentId)
    const modes = [glow.page, ...glow.blocks.values(), ...(documentId ? presence.items(documentId).map(item => item.mode) : [])]
    return modes.includes('write') ? 'write' : modes.includes('read') ? 'read' : null
  })
  const label = $derived(activity === 'write' ? 'AI writing' : activity === 'read' ? 'AI reading' : 'AI working')

  function stop() {
    for (const run of runs) void assistant.stop(run.id)
  }
</script>

{#if runs.length}
  <div class="ai-indicator" role="status" lang="en" dir="ltr"
    title={'The AI is working on this ' + noun + '. Editing returns when it finishes or you stop it.'}>
    <ProviderIcon provider={runs[0].harness as HarnessId} size={14} />
    <span class="ai-label">{label}</span>
    <button type="button" class="ai-stop" onclick={stop} title="Stop the AI" aria-label="Stop the AI and edit again">
      <Square size={10} strokeWidth={2.4} fill="currentColor" aria-hidden="true" />Stop
    </button>
  </div>
{/if}

<style>
  .ai-indicator {
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: 7px;
    block-size: 26px;
    padding-inline: 8px 2px;
    border: 1px solid rgb(16 185 129 / 55%);
    border-radius: 0;
    background: color-mix(in srgb, var(--paper) 90%, #10b981);
    color: light-dark(#047857, #6ee7b7);
    font-size: var(--fs-12);
    font-weight: 600;
    white-space: nowrap;
  }
  .ai-indicator .ai-stop {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-block-size: 20px;
    block-size: 20px;
    padding: 0 7px;
    border: 1px solid currentColor;
    border-radius: 0;
    background: transparent;
    color: inherit;
    font-size: var(--fs-12);
    font-weight: 600;
  }
  .ai-indicator .ai-stop:hover:not(:disabled) { background: color-mix(in srgb, currentColor 14%, transparent); color: inherit; }
  @container masthead (max-width: 760px) {
    .ai-label { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); }
  }
  @media print { .ai-indicator { display: none; } }
</style>
