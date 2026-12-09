<script lang="ts">
  import type { Subagent } from '../api/chat'
  import type { Activity } from '../stores/assistant.svelte'
  import MCPActivity from './MCPActivity.svelte'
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
    /** Sub-agent tasks this turn started, shown as cards under its activity. */
    subagents?: readonly Subagent[]
  } = $props()

  const entries = $derived(groupActivity(items))
</script>

{#if live || items.length || subagents.length}
  <div class="activity">
    {#each entries as entry (entry.key)}
      {#if entry.kind === 'group'}<ToolGroup calls={entry.calls} />
      {:else if entry.kind === 'call'}<MCPActivity call={entry.item} />
      {:else}<Thinking text={entry.item.text} live={live && entry.index === items.length - 1}
        duration={durations[entry.index] ?? undefined} onmeasure={seconds => onmeasure?.(entry.index, seconds)} />{/if}
    {/each}
    {#if live && !items.length}<Thinking text="" live />{/if}
    {#each subagents as task (task.taskId)}<SubagentCard {task} />{/each}
  </div>
{/if}

<style>
  .activity { display: grid; justify-items: start; gap: 4px; min-inline-size: 0; }
  .activity > :global(*) { max-inline-size: 100%; }
  .activity > :global(.thinking) { justify-self: stretch; }
  .activity > :global(.subagent) { margin-block-start: 2px; }
</style>
