<script lang="ts">
  import type { Activity } from '../stores/assistant.svelte'
  import MCPActivity from './MCPActivity.svelte'
  import Thinking from './Thinking.svelte'

  let { items, live, durations = [], onmeasure }: {
    items: Activity[]
    live: boolean
    /** Measured thinking seconds by activity index. */
    durations?: readonly (number | null | undefined)[]
    onmeasure?: (index: number, seconds: number) => void
  } = $props()
</script>

{#if live || items.length}
  <div class="activity">
    {#each items as item, index}
      {#if item.kind === 'mcp' || item.kind === 'tool'}<MCPActivity call={item} />
      {:else}<Thinking text={item.text} live={live && index === items.length - 1}
        duration={durations[index] ?? undefined} onmeasure={seconds => onmeasure?.(index, seconds)} />{/if}
    {/each}
    {#if live && !items.length}<Thinking text="" live />{/if}
  </div>
{/if}

<style>
  .activity { display: grid; justify-items: start; gap: 4px; min-inline-size: 0; }
  .activity > :global(*) { max-inline-size: 100%; }
  .activity > :global(.thinking) { justify-self: stretch; }
</style>
