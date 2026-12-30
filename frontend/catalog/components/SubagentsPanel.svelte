<script lang="ts">
  import { onMount } from 'svelte'
  import { CheckCircle, ChevronDown, ChevronRight, Clock } from '@lucide/svelte'
  import { Badge, ListRow, PanelHeader } from '$lib/ui'
  import ProviderIcon from '$lib/components/ProviderIcon.svelte'

  const agents = $state([
    { name: 'Check totals', provider: 'codex', model: 'GPT-5', running: true, seconds: 14, open: true,
      summary: 'Comparing the survey totals with the figures in Field notes.' },
    { name: 'Review Dhivehi', provider: 'claude', model: 'Sonnet 4', running: false, seconds: 9, open: false,
      summary: 'Reviewed the Dhivehi summary and corrected two punctuation marks.' },
  ])
  onMount(() => {
    const timer = setInterval(() => agents[0].seconds++, 1000)
    return () => clearInterval(timer)
  })
</script>

<PanelHeader title="Sub-agents"><Badge tone="accent">1 running</Badge></PanelHeader>
{#each agents as agent}
  <section>
    <ListRow aria-expanded={agent.open} onclick={() => agent.open = !agent.open}>
      <ProviderIcon provider={agent.provider} />{agent.name}<Badge>{agent.model}</Badge>
      {#if agent.open}<ChevronDown size={14} />{:else}<ChevronRight size={14} />{/if}
    </ListRow>
    <div>
      {#if agent.running}<Clock size={14} />Running{:else}<CheckCircle size={14} />Completed{/if}
      <time>{agent.seconds >= 60 ? Math.floor(agent.seconds / 60) + 'm ' : ''}{agent.seconds % 60}s</time>
    </div>
    {#if agent.open}<p>{agent.summary}</p>{/if}
  </section>
{/each}

<style>
  section { margin: var(--space-section); padding: var(--ui-spacing); border-radius: var(--r-control); background: var(--paper); box-shadow: var(--raise-edge); }
  div, p { margin: var(--ui-spacing); }
  div { display: flex; align-items: center; gap: var(--ui-spacing); color: var(--accent); }
  p, time { color: var(--muted); }
  time { margin-inline-start: auto; font-variant-numeric: tabular-nums; }
  section :global(.ui-row) { flex-wrap: wrap; }
</style>
