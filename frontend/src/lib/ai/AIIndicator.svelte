<script lang="ts">
  import { presence, type PresenceRun } from '../stores/presence.svelte'
  import { providers, type HarnessId } from './providers'

  let { documentId, run, noun, inner = false }: { inner?: boolean; documentId: string; run: PresenceRun; noun: string } = $props()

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
<span class="file-glow" aria-hidden="true" class:inner></span>

<style>
  .file-glow, .file-glow::before, .file-glow::after {
    position: absolute;
    inset: 0;
    border-radius: inherit;
    pointer-events: none;
  }
  .file-glow { z-index: var(--z-sticky); }
  /* Keep the rim stationary. Only the diffuse light outside the card changes. */
  .file-glow::before {
    content: '';
    padding: 1px;
    background: var(--ai-rim);
    opacity: 0.55;
    -webkit-mask: linear-gradient(var(--shade) 0 0) content-box, linear-gradient(var(--shade) 0 0);
    -webkit-mask-composite: xor;
    mask: linear-gradient(var(--shade) 0 0) content-box, linear-gradient(var(--shade) 0 0);
    mask-composite: exclude;
  }
  .file-glow::after {
    content: '';
    --ui-halo-shadow: 0 0 6px var(--ai-halo);
    box-shadow: var(--ui-halo-shadow);
    opacity: 0.16;
  }
  @media (prefers-reduced-motion: no-preference) {
    .file-glow::after { animation: halo 6s ease-in-out infinite; }
  }
  @keyframes halo {
    0%, 100% { opacity: 0.12; }
    50% { opacity: 0.24; }
  }
  .file-glow.inner {
    --z-inner-glow: -1;
    z-index: var(--z-inner-glow);
    overflow: hidden;
    border: 1px solid color-mix(in srgb, var(--ai-green) 50%, transparent);
    --ui-inner-glow-shadow: inset 0 0 15px color-mix(in srgb, var(--ai-halo) 25%, transparent),
      inset 0 0 5px color-mix(in srgb, var(--ai-teal) 16%, transparent);
    box-shadow: var(--ui-inner-glow-shadow);
  }
  .file-glow.inner::before {
    content: '';
    position: absolute;
    inset: -20% -35%;
    padding: 0;
    border-radius: 0;
    -webkit-mask: none;
    mask: none;
    background:
      radial-gradient(ellipse at 22% 18%, color-mix(in srgb, var(--ai-halo) 34%, transparent), transparent 46%),
      radial-gradient(ellipse at 78% 86%, color-mix(in srgb, var(--ai-teal) 32%, transparent), transparent 45%),
      radial-gradient(ellipse at 44% 88%, color-mix(in srgb, var(--ai-lime) 19%, transparent), transparent 36%);
    opacity: 0.88;
    transform: translate3d(-10%, 0, 0);
    will-change: transform, opacity;
  }
  .file-glow.inner::after { content: none; }
  @media (prefers-reduced-motion: no-preference) {
    .file-glow.inner::before { animation: aurora 7s ease-in-out infinite alternate; }
  }
  @keyframes aurora {
    to {
      transform: translate3d(12%, 0, 0);
      opacity: 1;
    }
  }
  @media print { .file-glow { display: none; } }
</style>
