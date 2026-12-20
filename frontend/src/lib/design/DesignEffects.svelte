<script lang="ts">
  import { ArrowLeftRight, RotateCcw, X } from '@lucide/svelte'
  import { onDestroy } from 'svelte'
  import type { DesignEditor } from './design.svelte'
  import type { Effects, Layer } from './types'
  import { controls, duotones, grades, pickerHex } from './effects'

  let { d, layer }: { d: DesignEditor; layer: Layer } = $props()
  const disabled = $derived(d.locked || layer.locked)
  const effects = $derived(layer.effects ?? {})
  const duo = $derived(effects.duotone)
  const enabled = $derived(!!duo && duo.enabled !== false)
  const shadow = $derived(duo?.shadow || duo?.dark || '#102838')
  const highlight = $derived(duo?.highlight || duo?.light || '#f9ebae')
  const grade = $derived(effects.colorGrade ?? {})
  const tones = [
    ['shadows', 'Shadows'],
    ['midtones', 'Midtones'],
    ['highlights', 'Highlights'],
  ] as const
  const modified = $derived(controls.some(([k, , , , , v]) => (effects[k] ?? v) !== v))
  let scrubbing = $state<{ key: string; value: number }>()
  function clearPreview() {
    scrubbing = undefined
    d.effectPreview = undefined
  }
  onDestroy(clearPreview)
  function update(patch: Partial<Effects>) {
    clearPreview()
    void d.patchEffects(layer.id, patch)
  }
</script>

{#snippet slider(
  label: string,
  key: string,
  value: number,
  min: number,
  max: number,
  step: number,
  initial: number,
  patch: (v: number) => Partial<Effects>,
)}
  {@const shown = scrubbing?.key === key ? scrubbing.value : value}
  <div class="slider">
    <label>
      {label}
      <input
        type="range"
        {min}
        {max}
        {step}
        value={shown}
        oninput={(e) => {
          const value = e.currentTarget.valueAsNumber
          scrubbing = { key, value }
          d.effectPreview = { id: layer.id, effects: { ...effects, ...patch(value) } }
        }}
        onpointercancel={clearPreview}
        onchange={(e) => update(patch(e.currentTarget.valueAsNumber))}
      />
    </label>
    <span>{Number(shown.toFixed(2))}</span>
    {#if shown !== initial}
      <button
        class="ghost reset"
        aria-label={'Reset ' + label}
        title={'Reset ' + label}
        onclick={() => update(patch(initial))}
      >
        <RotateCcw size={13} />
      </button>
    {/if}
  </div>
{/snippet}

<details>
  <summary>Adjustments<small>{modified ? 'Modified' : 'Tone & color'}</small></summary>
  <fieldset {disabled}>
    {#each controls as [key, label, min, max, step, initial]}
      {@render slider(label, key, effects[key] ?? initial, min, max, step, initial, (v) => ({
        [key]: v === initial ? undefined : v,
      }))}
    {/each}
    <button
      class="ghost"
      disabled={!modified}
      onclick={() => update(Object.fromEntries(controls.map(([k]) => [k, undefined])))}
    >
      Reset All
    </button>
  </fieldset>
</details>
<details>
  <summary>Duotone<small>{enabled ? 'On' : 'Off'}</small></summary>
  <fieldset {disabled}>
    <label class="toggle">
      <input
        type="checkbox"
        role="switch"
        checked={enabled}
        onchange={() => update({ duotone: { ...duo, shadow, highlight, enabled: !enabled } })}
      />Enable duotone
    </label>
    <div class="swatches">
      {#each duotones as [name, dark, light]}
        <button
          title={name}
          aria-label={name}
          aria-pressed={enabled && dark === shadow && light === highlight}
          style:background={'linear-gradient(125deg,' + dark + ' 48%,' + light + ' 52%)'}
          onclick={() => update({ duotone: { ...duo, enabled: true, shadow: dark, highlight: light } })}
        ></button>
      {/each}
    </div>
    <div class="colors">
      <label>
        Shadow<input
          type="color"
          value={pickerHex(shadow)}
          onchange={(e) =>
            update({ duotone: { ...duo, enabled: true, shadow: e.currentTarget.value, highlight } })}
        />
      </label>
      <button
        class="ghost"
        title="Swap colors"
        aria-label="Swap colors"
        onclick={() => update({ duotone: { ...duo, enabled: true, shadow: highlight, highlight: shadow } })}
      >
        <ArrowLeftRight size={15} />
      </button>
      <label>
        Highlight<input
          type="color"
          value={pickerHex(highlight)}
          onchange={(e) =>
            update({ duotone: { ...duo, enabled: true, shadow, highlight: e.currentTarget.value } })}
        />
      </label>
    </div>
    {@render slider('Intensity', 'duotone', duo?.intensity ?? 1, 0, 1, 0.01, 1, (intensity) => ({
      duotone: { ...duo, enabled: true, shadow, highlight, intensity },
    }))}
  </fieldset>
</details>
<details>
  <summary>
    Color Grading<small>
      {grades.find(([id]) => id === grade.preset)?.[1] || (tones.some(([k]) => grade[k]) ? 'Custom' : 'Off')}
    </small>
  </summary>
  <fieldset {disabled}>
    <div class="presets">
      {#each grades as [preset, name, shadows, midtones, highlights]}
        <button
          aria-pressed={preset === grade.preset}
          onclick={() =>
            update({
              colorGrade: {
                ...grade,
                preset,
                shadows,
                midtones,
                highlights,
                intensity: preset === 'noir' ? 1 : (grade.intensity ?? 0.65),
              },
            })}
        >
          <span style:background={'linear-gradient(90deg,' + [shadows, midtones, highlights].join(',') + ')'}
          ></span>{name}
        </button>
      {/each}
    </div>
    {#each tones as [key, name]}
      {@const change = (value?: string) => update({ colorGrade: { ...grade, preset: undefined, [key]: value } })}
      <div class="tone">
        <label>
          {name}<input
            type="color"
            value={pickerHex(grade[key] || '#808080')}
            class:empty={!grade[key]}
            onchange={(e) => change(e.currentTarget.value)}
          />
        </label>
        <button
          class="ghost reset"
          disabled={!grade[key]}
          title={'Clear ' + name}
          aria-label={'Clear ' + name}
          onclick={() => change()}
        >
          <X size={14} />
        </button>
      </div>
    {/each}
    {@render slider('Intensity', 'grade', grade.intensity ?? 1, 0, 1, 0.01, 1, (intensity) => ({
      colorGrade: { ...grade, intensity },
    }))}
    <button class="ghost" disabled={!effects.colorGrade} onclick={() => update({ colorGrade: undefined })}>
      Clear grade
    </button>
  </fieldset>
</details>

<style>
  fieldset {
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    padding: 0;
    margin: 0;
    border: 0;
    gap: 7px;
  }
  button,
  label,
  .slider {
    font-size: 12px;
  }
  label,
  .slider,
  .colors,
  .tone {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  label {
    flex: 1;
    color: var(--muted);
  }
  .slider {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 32px 22px;
    gap: 4px;
    min-height: 23px;
  }
  .slider label {
    display: grid;
    grid-template-columns: 78px minmax(0, 1fr);
  }
  .slider span {
    text-align: end;
    font-variant-numeric: tabular-nums;
  }
  input[type='range'] {
    width: 100%;
    min-width: 0;
    margin: 0;
    padding: 0;
    accent-color: var(--accent-solid);
  }
  .reset {
    padding: 2px;
    min-inline-size: 22px;
    min-block-size: 22px;
  }
  .colors {
    align-items: end;
  }
  .colors label {
    align-items: stretch;
    flex-direction: column;
  }
  input[type='color'] {
    padding: 2px;
    width: 100%;
    min-width: 0;
    height: 28px;
  }
  .tone label {
    justify-content: space-between;
  }
  .tone input {
    width: 43%;
  }
  .empty {
    opacity: 0.45;
  }
  .swatches,
  .presets {
    display: grid;
    gap: 5px;
    grid-template-columns: repeat(7, minmax(0, 1fr));
  }
  .swatches button {
    min-width: 0;
    padding: 0;
    height: 28px;
  }
  .swatches button:is([aria-pressed='true'], :focus-visible) {
    border-bottom: 4px solid var(--accent);
  }
  .presets {
    grid-template-columns: repeat(auto-fit, minmax(110px, 1fr));
  }
  .presets button {
    display: block;
    padding: 5px;
    font-size: 11px;
    white-space: normal;
  }
  .presets span {
    display: block;
    height: 10px;
    border-radius: 3px;
    margin-bottom: 4px;
  }
  .presets [aria-pressed='true'] {
    background: var(--selection);
    color: var(--accent);
  }
</style>
