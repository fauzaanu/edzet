<script lang="ts">
  import { presence, type PresenceRun } from '../stores/presence.svelte'
  import { providers, type HarnessId } from './providers'

  let { documentId, run, noun }: { documentId: string; run: PresenceRun; noun: string } = $props()

  const activity = $derived.by(() => {
    const glow = presence.glow(documentId)
    const modes = [glow.page, ...glow.blocks.values(), ...presence.items(documentId).map(item => item.mode)]
    return modes.includes('write') ? 'write' : modes.includes('read') ? 'read' : null
  })
  const harness = $derived(run.harness as HarnessId)
  const providerName = $derived(providers.find(provider => provider.id === harness)?.label ?? 'The AI')
  const verb = $derived(activity === 'write' ? 'is writing' : activity === 'read' ? 'is reading' : 'is working on')
  const spoken = $derived(providerName + ' ' + verb + ' this ' + noun)
</script>

<span class="sr-only" role="status" lang="en" dir="ltr">{spoken}</span>
<span class="file-glow" aria-hidden="true"></span>

<style>
  .file-glow, .file-glow::before, .file-glow::after {
    position: absolute;
    inset: 0;
    border-radius: inherit;
    pointer-events: none;
  }
  .file-glow { z-index: 1; }
  /* Keep the rim stationary. Only the diffuse light outside the card changes. */
  .file-glow::before {
    content: '';
    padding: 1px;
    background: var(--ai-rim);
    opacity: 0.55;
    -webkit-mask: linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0);
    -webkit-mask-composite: xor;
    mask: linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0);
    mask-composite: exclude;
  }
  .file-glow::after {
    content: '';
    box-shadow: 0 0 6px var(--ai-halo);
    opacity: 0.16;
  }
  @media (prefers-reduced-motion: no-preference) {
    .file-glow::after { animation: halo 6s ease-in-out infinite; }
  }
  @keyframes halo {
    0%, 100% { opacity: 0.12; }
    50% { opacity: 0.24; }
  }
  @media print { .file-glow { display: none; } }
</style>
