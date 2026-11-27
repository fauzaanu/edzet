<script lang="ts">
  import type { Activity } from '../stores/assistant.svelte'
  import MCPActivity from './MCPActivity.svelte'
  import Thinking from './Thinking.svelte'

  let { items, live, localized = false }: { items: Activity[]; live: boolean; localized?: boolean } = $props()
</script>

{#if live || items.length}
  <div class="activity">
    {#each items as item, index}
      {#if item.kind === 'mcp'}<MCPActivity call={item} />
      {:else}<Thinking {localized} text={item.text} live={live && index === items.length - 1} />{/if}
    {/each}
    {#if live && !items.length}<Thinking {localized} text="" live />{/if}
  </div>
{/if}

<style>
  .activity { display: grid; gap: 5px; min-inline-size: 0; }
</style>
