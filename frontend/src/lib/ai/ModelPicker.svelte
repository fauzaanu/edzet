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
  <select aria-label="އޭއައި ހާނަސް" title="ލޯކަލް އޭއައި ހާނަސްއެއް ޚިޔާރުކުރޭ" {disabled} value={chat.harness}
    onchange={event => { chat.harness = event.currentTarget.value as HarnessId }}>
    {#each harnesses as harness (harness.id)}
      {@const detected = chat.harnesses?.some(item => item.id === harness.id && item.available)}
      <option value={harness.id} title={harness.label + (chat.harnesses ? detected ? ' · އިންސްޓޯލްވެފައި' : ' · ލިބެން ނެތް' : '')}>
        {harness.id === 'claude' ? 'Claude' : harness.label}{chat.harnesses && !detected ? ' · ނެތް' : ''}
      </option>
    {/each}
  </select>
  <select aria-label={selected ? 'އޭއައި މޮޑެލް ' + selected : 'އޭއައި މޮޑެލް ޑީފޯލްޓް'} title={selected || 'CLI ގެ ޑީފޯލްޓް މޮޑެލް ބޭނުންކުރޭ'}
    {disabled} value={selected}
    onchange={event => chat.setModel(chat.harness, event.currentTarget.value)}>
    <option value="">ޑީފޯލްޓް</option>
    {#each models as model (model.id)}
      <option value={model.id} title={model.id}>{shortLabel(model.label)}</option>
    {/each}
  </select>
</div>

<style>
  .picker { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px; }
  select { inline-size: 100%; min-block-size: 30px; text-overflow: ellipsis; font-size: .9rem; }
</style>
