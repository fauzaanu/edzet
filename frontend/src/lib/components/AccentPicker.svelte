<script lang="ts">
  import { Button, ColorInput, IconButton } from '../ui'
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
  const reset = $derived(card ? 'Use theme color' : 'Reset to emerald')
  const current = $derived(settings.appearance[preference].toLowerCase())
  const custom = $derived(!!current && !presets.some(([, hex]) => current === hex))

  function choose(color: string) {
    if (!settings.saving && color !== current) void settings.save({ [preference]: color })
  }
</script>

<div class="accents" role="group" aria-label={label}>
  {#each presets as [name, hex]}
    <Button variant="plain" class="swatch" aria-label={name} title={name} aria-pressed={current === hex}
      aria-disabled={settings.saving} onclick={() => choose(hex)}>
      <span class="sample" style:background={hex} style:color={card ? 'var(--shade)' : 'var(--control-white)'}>
        {#if current === hex}<Check size={13} strokeWidth={3} />{/if}
      </span>
    </Button>
  {/each}
  <label class="custom" class:selected={custom} style:--custom-ink={accentPalette(current).ink} title={current ? 'Custom color · ' + current : 'Custom color'}>
    {#if custom}
      <span class="sample" style:background={current}><Pipette size={13} strokeWidth={2.5} /></span>
    {:else}
      <Pipette size={15} />
    {/if}
    <ColorInput value={current || '#ffffff'} aria-label={'Custom ' + label.toLowerCase() + (card ? ' color' : '')} disabled={settings.saving}
      onchange={event => choose(event.currentTarget.value)} />
  </label>
  <IconButton size="sm" title={reset} label={reset}
    disabled={settings.saving || current === fallback} onclick={() => choose(fallback)}>
    <RotateCcw size={14} />
  </IconButton>
</div>

<style>
  .accents { display: flex; flex-wrap: wrap; align-items: center; gap: 1px; }
  .accents :global(.swatch), .custom {
    display: grid;
    place-items: center;
    position: relative;
    inline-size: 27px;
    min-block-size: 28px;
    padding: 0;
    background: transparent;
    border-radius: var(--r-chip);
  }
  .accents :global(.swatch[aria-pressed="true"]) { background: transparent; }
  .sample {
    display: grid;
    place-items: center;
    inline-size: 19px;
    block-size: 19px;
    border-radius: var(--r-circle);
    color: var(--control-white);
    box-shadow: var(--ui-switch-shadow);
  }
  .accents :global(.swatch[aria-pressed="true"] .sample), .custom.selected .sample { transform: scale(1.12); }
  .custom { color: var(--muted); }
  .custom:hover { background: var(--hover); }
  .custom.selected .sample { color: var(--custom-ink); }
  .custom:focus-within, .accents :global(.swatch:focus-visible) { background: var(--selection); }
  .custom :global(input) { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; margin: 0; }
  .accents :global(.ghost) { color: var(--muted); }
</style>
