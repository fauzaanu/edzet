<script lang="ts">
  import { Check, Pipette, RotateCcw } from '@lucide/svelte'
  import { accentPalette, accentPresets, defaultAccent } from '../accent'
  import { settings } from '../stores/settings.svelte'

  let { preference = 'accentColor', label = 'Accent color' }: {
    preference?: 'accentColor' | 'activeProjectColor' | 'inactiveProjectColor'
    label?: string
  } = $props()
  const cardPresets = [
    ['Blue', '#e7f0ff'], ['Violet', '#f0e9ff'], ['Rose', '#ffe9ee'],
    ['Amber', '#fff0da'], ['Green', '#e1f3ea'], ['Gray', '#f1f2f4'],
  ] as const
  const card = $derived(preference !== 'accentColor')
  const presets = $derived(card ? cardPresets : accentPresets)
  const fallback = $derived(card ? '' : defaultAccent)
  const reset = $derived(card ? 'Use theme color' : 'Reset to blue')
  const current = $derived(settings.appearance[preference].toLowerCase())
  const custom = $derived(!!current && !presets.some(([, hex]) => current === hex))

  function choose(color: string) {
    if (!settings.saving && color !== current) void settings.save({ [preference]: color })
  }
</script>

<div class="accents" role="group" aria-label={label}>
  {#each presets as [name, hex]}
    <button type="button" class="swatch" aria-label={name} title={name} aria-pressed={current === hex}
      aria-disabled={settings.saving} onclick={() => choose(hex)}>
      <span class="sample" style:background={hex} style:color={card ? '#111' : 'white'}>
        {#if current === hex}<Check size={13} strokeWidth={3} />{/if}
      </span>
    </button>
  {/each}
  <label class="custom" class:selected={custom} style:--custom-ink={accentPalette(current).ink} title={current ? 'Custom color · ' + current : 'Custom color'}>
    {#if custom}
      <span class="sample" style:background={current}><Pipette size={13} strokeWidth={2.5} /></span>
    {:else}
      <Pipette size={15} />
    {/if}
    <input type="color" value={current || '#ffffff'} aria-label={'Custom ' + label.toLowerCase() + (card ? ' color' : '')} disabled={settings.saving}
      onchange={event => choose(event.currentTarget.value)} />
  </label>
  <button type="button" class="ghost icon sm" title={reset} aria-label={reset}
    disabled={settings.saving || current === fallback} onclick={() => choose(fallback)}>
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
