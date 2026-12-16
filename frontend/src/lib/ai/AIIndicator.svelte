<script lang="ts">
  // The one AI indicator, in the file status strip for documents, presentations and
  // spreadsheets alike: the working provider's logo in a square frame with an
  // emerald sweep orbiting it, a short live wave and a spoken activity for the
  // item. No words beside the logo: the status strip glows while a run holds
  // the item, and screen readers hear who is doing what. Sharp corners; never printed.
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { presence } from '../stores/presence.svelte'
  import { providers, type HarnessId } from './providers'

  let { documentId, projectId, noun = 'document' }: { documentId: string | undefined; projectId?: string | null; noun?: string } = $props()

  // Lit for the whole run: while it holds the open item, works in the open folder or thinks between calls.
  const runs = $derived(presence.working(documentId, projectId))
  const activity = $derived.by(() => {
    const glow = presence.glow(documentId)
    const modes = [glow.page, ...glow.blocks.values(), ...(documentId ? presence.items(documentId).map(item => item.mode) : [])]
    return modes.includes('write') ? 'write' : modes.includes('read') ? 'read' : null
  })
  const harness = $derived(runs[0]?.harness as HarnessId | undefined)
  const providerName = $derived(providers.find(provider => provider.id === harness)?.label ?? 'The AI')
  const verb = $derived(activity === 'write' ? 'is writing' : activity === 'read' ? 'is reading' : 'is working on')
  const spoken = $derived(providerName + ' ' + verb + (documentId ? ' this ' + noun : ' in this folder'))
</script>

{#if runs.length}
  <div class="ai-indicator" role="status" aria-label={spoken} lang="en" dir="ltr" data-activity={activity ?? 'work'}
    title={spoken + '. Editing returns when it finishes or you stop it in the chat.'}>
    <span class="ai-logo" aria-hidden="true">
      <span class="ai-logo-mark"><ProviderIcon provider={runs[0].harness as HarnessId} size={13} /></span>
    </span>
    <span class="ai-wave" aria-hidden="true"><i></i><i></i><i></i></span>
    <span class="sr-only">{spoken}</span>
  </div>
{/if}

<style>
  .ai-indicator {
    --ai-emerald: #10b981;
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: 7px;
    block-size: 26px;
    padding-inline: 3px 7px;
    border: 1px solid rgb(16 185 129 / 55%);
    border-radius: 0;
    background: color-mix(in srgb, var(--paper) 88%, var(--ai-emerald));
    color: light-dark(#047857, #6ee7b7);
    font-size: var(--fs-12);
    font-weight: 600;
    white-space: nowrap;
  }
  /* A square frame round the provider logo; an emerald sweep orbits its edge. */
  .ai-logo {
    position: relative;
    display: grid;
    place-items: center;
    inline-size: 20px;
    block-size: 20px;
    overflow: hidden;
    isolation: isolate;
  }
  .ai-logo::before {
    content: '';
    position: absolute;
    z-index: -2;
    inset: -60%;
    background: conic-gradient(from 0deg, transparent 0 58%, rgb(16 185 129 / 35%) 70%, #34d399 86%, #a7f3d0 92%, transparent 96%);
    animation: ai-orbit 1.8s linear infinite;
  }
  .ai-logo::after {
    content: '';
    position: absolute;
    z-index: -1;
    inset: 1.5px;
    background: var(--paper);
  }
  .ai-logo-mark { display: grid; place-items: center; animation: ai-breathe 2.4s ease-in-out infinite; }
  /* Three short bars: a live wave while the run works, quicker when it writes. */
  .ai-wave { display: inline-flex; align-items: center; gap: 2px; block-size: 12px; }
  .ai-wave i {
    display: block;
    inline-size: 2px;
    block-size: 100%;
    background: currentColor;
    transform-origin: center;
    animation: ai-wave 1.1s ease-in-out infinite;
  }
  .ai-wave i:nth-child(2) { animation-delay: -.75s; }
  .ai-wave i:nth-child(3) { animation-delay: -.4s; }
  .ai-indicator[data-activity='write'] .ai-wave i { animation-duration: .75s; }
  .ai-indicator[data-activity='write'] .ai-logo::before { animation-duration: 1.2s; }
  @keyframes ai-orbit { to { rotate: 360deg; } }
  @keyframes ai-wave { 0%, 100% { scale: 1 .3; opacity: .55; } 50% { scale: 1 1; opacity: 1; } }
  @keyframes ai-breathe { 0%, 100% { scale: 1; } 50% { scale: .9; } }
  @media (prefers-reduced-motion: reduce) {
    .ai-logo::before { animation: none; background: conic-gradient(#34d399 0 100%); }
    .ai-logo-mark, .ai-wave i { animation: none; }
    .ai-wave i { scale: 1 .6; }
  }
  @media print { .ai-indicator { display: none; } }
</style>
