<script lang="ts">
  import type { Subagent } from '../api/chat'
  import type { Activity } from '../stores/assistant.svelte'
  import SubagentCard from './SubagentCard.svelte'
  import Thinking from './Thinking.svelte'
  import ToolGroup from './ToolGroup.svelte'
  import { groupActivity } from './toolActivity'

  let { items, live, durations = [], onmeasure, subagents = [] }: {
    items: Activity[]
    live: boolean
    /** Measured thinking seconds by activity index. */
    durations?: readonly (number | null | undefined)[]
    onmeasure?: (index: number, seconds: number) => void
    /** Sub-agent tasks this turn started, in creation order. */
    subagents?: readonly Subagent[]
  } = $props()

  const entries = $derived(groupActivity(items, subagents))
</script>

{#if live || items.length || subagents.length}
  <div class="activity">
    {#each entries as entry (entry.key)}
      {#if entry.kind === 'agents'}
        <SubagentCard tasks={entry.tasks} />
      {:else}
        <div class="activity-line">
          {#if entry.thought}
            <Thinking text={entry.thought.text} live={live && entry.index === items.length - 1}
              duration={durations[entry.index] ?? undefined} onmeasure={seconds => onmeasure?.(entry.index, seconds)} />
          {/if}
          {#if entry.calls.length}<ToolGroup calls={entry.calls} divider={!!entry.thought} />{/if}
        </div>
      {/if}
    {/each}
    {#if live && !items.length}<Thinking text="" live />{/if}
  </div>
{/if}

<style>
  .activity { display: grid; grid-template-columns: minmax(0, 1fr); gap: 4px; min-inline-size: 0; }
  .activity-line { display: flex; align-items: center; flex-wrap: wrap; min-inline-size: 0; }
  .activity > :global(.disclosure) { justify-self: start; }
</style>
