<script lang="ts">
  import { Tabs } from 'bits-ui'
  import type { Snippet } from 'svelte'
  import type { Choice } from './types'

  let { label, options, value = $bindable(), children }: {
    label: string; options: readonly Choice[]; value: string; children: Snippet<[id: string]>
  } = $props()
</script>

<Tabs.Root bind:value loop>
  <Tabs.List class="ui-tabs" aria-label={label}>
    {#each options as option (option.id)}
      <Tabs.Trigger type="button" value={option.id} disabled={option.disabled}>{option.label}</Tabs.Trigger>
    {/each}
  </Tabs.List>
  {#each options as option (option.id)}
    <Tabs.Content class="ui-tab-panel" value={option.id}>{@render children(option.id)}</Tabs.Content>
  {/each}
</Tabs.Root>
