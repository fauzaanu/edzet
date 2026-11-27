<script lang="ts">
  import { RotateCcw, Star, Trash2 } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { layout, panelIds, panelLabels, presetLabels, type Preset } from '../stores/layout.svelte'

  let { onapply }: { onapply: () => void } = $props()
  let name = $state('')
  const presets = Object.keys(presetLabels) as Preset[]
  const canSave = $derived(!!name.trim() && !layout.saved.some(item => item.name === name.trim()))
</script>

<div class="layout-options">
  <div class="presets" role="group" aria-label={t('layoutPresets')}>
    {#each presets as preset (preset)}
      <button class="ghost" type="button" onclick={() => { layout.applyPreset(preset); onapply() }}>
        {t(presetLabels[preset])}
      </button>
    {/each}
  </div>

  <div class="panel-toggles" role="group" aria-label={t('panels')}>
    {#each panelIds as id (id)}
      {@const visible = layout.active.some(panel => panel.id === id && panel.visible)}
      <button class="ghost" type="button" aria-pressed={visible} onclick={() => layout.show(id, !visible)}>
        {t(panelLabels[id])}
      </button>
    {/each}
  </div>

  <hr class="popover-divider" />
  <form class="save-layout" onsubmit={event => { event.preventDefault(); if (layout.save(name)) name = '' }}>
    <input bind:value={name} dir="auto" maxlength="64" aria-label={t('layoutName')} placeholder={t('layoutName')} />
    <button type="submit" disabled={!canSave}>{t('save')}</button>
  </form>
  {#each layout.saved as saved (saved.name)}
    <div class="saved-row">
      <button type="button" class="ghost saved-name" title={saved.name}
        onclick={() => { layout.applySaved(saved.name); onapply() }}><bdi>{saved.name}</bdi></button>
      <button type="button" class="icon ghost" aria-pressed={layout.startup === saved.name}
        title={t('setDefaultLayout')} aria-label={t('setDefaultLayout') + ' · ' + saved.name}
        onclick={() => layout.setDefault(saved.name)}><Star size={15} /></button>
      <button type="button" class="icon ghost" title={t('deleteLayout')} aria-label={t('deleteLayout') + ' · ' + saved.name}
        onclick={() => layout.remove(saved.name)}><Trash2 size={15} /></button>
    </div>
  {/each}
  <button class="ghost popover-row" type="button" onclick={() => { layout.reset(); onapply() }}>
    <RotateCcw size={15} />{t('resetLayout')}
  </button>
</div>

<style>
  .layout-options { display: grid; gap: 4px; }
  .presets { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 2px; }
  .presets button, .saved-name { justify-content: start; text-align: start; }
  .panel-toggles { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 2px; padding: 2px; border-radius: 9px; background: var(--pill); }
  .panel-toggles button { border-radius: 7px; }
  .save-layout, .saved-row { display: flex; gap: 3px; }
  .save-layout input, .saved-name { flex: 1; min-inline-size: 0; }
  .saved-name bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .saved-row button[aria-pressed="true"] :global(svg) { fill: currentColor; }
</style>
