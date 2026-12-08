<script lang="ts">
  // Neutral marks that only tell providers apart. Edzet ships no third-party
  // logos: providers are named in plain text.
  import { Feather, Rocket, Route, SquareTerminal, Star } from '@lucide/svelte'
  import { providers, type HarnessId } from '../ai/providers'

  let {
    provider,
    size = 16,
    active = false,
    labelled = false,
  }: {
    provider: HarnessId | 'favorites'
    size?: number
    active?: boolean
    /** Names the mark, for places that show no provider name beside it. */
    labelled?: boolean
  } = $props()

  const marks: Record<HarnessId, typeof Star> = {
    antigravity: Rocket,
    codex: SquareTerminal,
    claude: Feather,
    openrouter: Route,
  }
  const Mark = $derived(provider === 'favorites' ? Star : marks[provider])
  const name = $derived(providers.find(item => item.id === provider)?.label)
</script>

{#if provider === 'favorites'}
  <Star {size} strokeWidth={1.9} fill={active ? 'currentColor' : 'none'} aria-hidden="true" />
{:else}
  <span class="mark" role={labelled ? 'img' : undefined} aria-label={labelled ? name : undefined}
    title={labelled ? name : undefined} aria-hidden={labelled ? undefined : 'true'}>
    <Mark {size} strokeWidth={1.9} aria-hidden="true" />
  </span>
{/if}

<style>
  .mark {
    display: inline-grid;
    place-items: center;
    flex: none;
  }
</style>
