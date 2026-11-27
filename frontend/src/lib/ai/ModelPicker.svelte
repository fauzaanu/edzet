<script lang="ts">
  import { chat } from '../stores/chat.svelte'
  import { harnesses, type HarnessId } from './chatStorage'

  let { disabled = false }: { disabled?: boolean } = $props()
  let selected = $derived(chat.selectedModel(chat.harness))
  let models = $derived(chat.models[chat.harness] ?? [])
  let available = $derived(chat.harnesses?.some(item => item.id === chat.harness && item.available) ?? false)

  $effect(() => { if (available) void chat.discover(chat.harness) })

  function shortLabel(label: string) {
    return label.trim().split(/\s+/).slice(0, 3).join(' ')
  }
</script>

<div class="picker">
  <select aria-label="AI harness" title="Choose a local AI harness" {disabled} value={chat.harness}
    onchange={event => { chat.harness = event.currentTarget.value as HarnessId }}>
    {#each harnesses as harness (harness.id)}
      {@const detected = chat.harnesses?.some(item => item.id === harness.id && item.available)}
      <option value={harness.id} title={harness.label + (chat.harnesses ? detected ? ' · Installed' : ' · Unavailable' : '')}>
        {harness.label}
      </option>
    {/each}
  </select>
  <select aria-label="AI model" title={selected || 'Use the CLI default model'}
    {disabled} value={selected}
    onchange={event => chat.setModel(chat.harness, event.currentTarget.value)}>
    <option value="">Default</option>
    {#each models as model (model.id)}
      <option value={model.id} title={model.id}>{shortLabel(model.label)}</option>
    {/each}
  </select>
</div>

<style>
  .picker { display: flex; align-items: center; min-inline-size: 0; gap: 3px; }
  .picker select {
    min-block-size: 26px;
    min-inline-size: 0;
    border: 0;
    border-radius: 6px;
    background-color: transparent;
    color: var(--quiet);
    text-overflow: ellipsis;
    font-size: 12px;
    padding: 2px 20px 2px 6px;
  }
  .picker select:hover:not(:disabled) { background-color: var(--hover); }
</style>
