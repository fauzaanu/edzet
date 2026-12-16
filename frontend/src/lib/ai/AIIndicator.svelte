<script lang="ts">
  import { presence, type PresenceRun } from '../stores/presence.svelte'
  import { providers, type HarnessId } from './providers'

  let { documentId, run, noun }: { documentId: string; run: PresenceRun; noun: string } = $props()

  const gradientId = $props.id()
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

<!-- Normalized path length keeps the rounded corners at the same speed as the
     straight edges, even as the card grows, shrinks or changes density. -->
<svg class="file-glow" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id={gradientId} x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" stop-color="var(--ai-lime)" />
      <stop offset=".45" stop-color="var(--ai-green)" />
      <stop offset="1" stop-color="var(--ai-teal)" />
    </linearGradient>
  </defs>
  <rect width="100%" height="100%" rx="8" fill="none" stroke={'url(#' + gradientId + ')'}
    stroke-width="2" stroke-linecap="round" pathLength="100" />
</svg>

<style>
  .file-glow {
    position: absolute;
    inset: 1px;
    inline-size: calc(100% - 2px);
    block-size: calc(100% - 2px);
    overflow: visible;
    pointer-events: none;
    filter: drop-shadow(0 0 2px var(--ai-halo));
  }
  rect {
    stroke-dasharray: 34 66;
    animation: trace 1.35s linear infinite;
  }
  @keyframes trace { to { stroke-dashoffset: -100; } }
  @media (prefers-reduced-motion: reduce) {
    rect { animation: none; stroke-dasharray: none; }
  }
  @media print { .file-glow { display: none; } }
</style>
