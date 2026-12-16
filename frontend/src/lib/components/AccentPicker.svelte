<script lang="ts">
  import { Check, Pipette, RotateCcw } from '@lucide/svelte'
  import { accentPresets, defaultAccent } from '../accent'
  import { settings } from '../stores/settings.svelte'

  const current = $derived(settings.appearance.accentColor.toLowerCase())
  const custom = $derived(!accentPresets.some(([, hex]) => current === hex))

  function choose(accentColor: string) {
    if (!settings.saving && accentColor !== current) void settings.save({ accentColor })
  }
</script>

<div class="accents" role="group" aria-label="Accent color">
  {#each accentPresets as [name, hex]}
    <button type="button" class="swatch" aria-label={name} title={name} aria-pressed={current === hex}
      aria-disabled={settings.saving} onclick={() => choose(hex)}>
      <span class="sample" style:background={hex}>
        {#if current === hex}<Check size={13} strokeWidth={3} />{/if}
      </span>
    </button>
  {/each}
  <label class="custom" class:selected={custom} style:--custom-ink={settings.accent.ink} title={'Custom color · ' + current}>
    {#if custom}
      <span class="sample" style:background={current}><Pipette size={13} strokeWidth={2.5} /></span>
    {:else}
      <Pipette size={15} />
    {/if}
    <input type="color" value={current} aria-label="Custom accent color" disabled={settings.saving}
      onchange={event => choose(event.currentTarget.value)} />
  </label>
  <button type="button" class="ghost icon sm" title="Reset to blue" aria-label="Reset to blue"
    disabled={settings.saving || current === defaultAccent} onclick={() => choose(defaultAccent)}>
    <RotateCcw size={14} />
  </button>
</div>

<style>
  .accents { display: flex; flex-wrap: wrap; align-items: center; gap: 1px; }
  .swatch, .custom {
    display: grid;
    place-items: center;
    position: relative;
    inline-size: 27px;
    min-block-size: 28px;
    padding: 0;
    background: transparent;
    border-radius: var(--r-chip);
  }
  .swatch[aria-pressed="true"] { background: transparent; }
  .sample {
    display: grid;
    place-items: center;
    inline-size: 19px;
    block-size: 19px;
    border-radius: 50%;
    color: white;
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .swatch[aria-pressed="true"] .sample, .custom.selected .sample { box-shadow: 0 0 0 2px var(--paper), 0 0 0 3px var(--accent); }
  .custom { color: var(--muted); }
  .custom:hover { background: var(--hover); }
  .custom.selected .sample { color: var(--custom-ink); }
  .custom:focus-within { outline: 1px solid var(--focus-ring); }
  .custom input { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; margin: 0; }
  .ghost { color: var(--muted); }
</style>
