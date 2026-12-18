<script lang="ts">
  import type { Snippet } from 'svelte'
  import { X } from '@lucide/svelte'
  import { families, type AnalysisSpec } from './analysis'

  let { values = $bindable(), model = $bindable(), label, options }: {
    values: AnalysisSpec['values']
    model: NonNullable<AnalysisSpec['model']>
    label: (field: string) => string
    options: Snippet<[current?: string]>
  } = $props()
  const predictors = $derived(values?.slice(1) ?? [])
  const pairs = $derived(predictors.flatMap((left, i) => predictors.slice(i + 1).map(right => ({ left, right })))
    .filter(({ left, right }) => !model.interactions?.some(p =>
      p.left === left && p.right === right || p.left === right && p.right === left)))
  function setFactor(field: string, reference?: string) {
    const factors = { ...model.factors }
    if (reference === undefined) delete factors[field]
    else factors[field] = reference
    model.factors = factors
  }
  function remove(field: string) {
    values = values?.filter(v => v !== field) ?? []
    setFactor(field)
    model.interactions = model.interactions?.filter(p => p.left !== field && p.right !== field)
  }
</script>

<label>Family
  <select aria-label="Family" bind:value={model.family}>
    {#each Object.entries(families) as [key, name]}<option value={key}>{name}</option>{/each}
  </select>
</label>
<label>Outcome
  <select aria-label="Outcome" value={values?.[0] ?? ''} onchange={e => values = [e.currentTarget.value, ...predictors]}>
    <option value="" disabled>Choose a field…</option>{@render options(values?.[0])}
  </select>
</label>
<label>Predictors
  <select aria-label="Predictors" disabled={!values?.[0] || predictors.length >= 15}
    onchange={e => { if (e.currentTarget.value) values = [...(values ?? []), e.currentTarget.value]; e.currentTarget.value = '' }}>
    <option value="">Add predictor…</option>{@render options()}
  </select>
</label>
{#each predictors as field (field)}
  {@const factor = Object.hasOwn(model.factors ?? {}, field)}
  <div class="predictor">
    <div class="line">
      <span dir="auto">{label(field)}</span>
      <label class="choice"><input type="checkbox" checked={factor} aria-label={'Categorical ' + field}
        onchange={e => setFactor(field, e.currentTarget.checked ? '' : undefined)} />Categorical</label>
      <button class="ghost icon" type="button" aria-label={'Remove predictor ' + field} title={'Remove predictor ' + field}
        onclick={() => remove(field)}><X size={13} /></button>
    </div>
    {#if factor}
      <label>Reference label for {field}
        <input dir="auto" required placeholder="Exact unformatted value" value={model.factors?.[field] ?? ''}
          oninput={e => setFactor(field, e.currentTarget.value)} />
      </label>
    {/if}
  </div>
{/each}
{#if predictors.length >= 2}
  <label>Interactions
    <select aria-label="Interactions" disabled={!pairs.length || (model.interactions?.length ?? 0) + predictors.length >= 63}
      onchange={e => { if (e.currentTarget.value) model.interactions = [...(model.interactions ?? []), pairs[Number(e.currentTarget.value)]]; e.currentTarget.value = '' }}>
      <option value="">{pairs.length ? 'Add interaction…' : 'All pairs added'}</option>
      {#each pairs as pair, i}<option value={i}>{label(pair.left)} × {label(pair.right)}</option>{/each}
    </select>
  </label>
  {#each model.interactions ?? [] as pair, i}
    <div class="line">
      <span>{pair.left} × {pair.right}</span>
      <button class="ghost icon" type="button" aria-label={'Remove interaction ' + pair.left + ' × ' + pair.right} title="Remove interaction"
        onclick={() => model.interactions = model.interactions?.filter((_, j) => i !== j)}><X size={13} /></button>
    </div>
  {/each}
{/if}
<label>Numeric offset
  <select aria-label="Numeric offset" bind:value={model.offset}>
    <option value="">None</option>{@render options(model.offset)}
  </select>
</label>
<p>Only complete rows are used. Observations must be independent. An offset adds a numeric field with coefficient 1.</p>
{#if model.family === 'linear'}
  <p>Intervals assume a linear mean and normal errors with equal variance.</p>
{:else}
  {#if model.family === 'binomial'}
    <p>Use individual 0/1 outcomes. Log odds are linear in the terms. Separation detection is heuristic.</p>
  {:else}
    <p>Use nonnegative whole counts with variance equal to the mean. For exposure, use its natural log as the offset.</p>
  {/if}
  <p>Wald intervals assume a large sample and unit dispersion. Prediction intervals are unavailable.</p>
{/if}

<style>
  label, .predictor { display: grid; gap: 5px; min-inline-size: 0; }
  label, p { color: var(--muted); font-size: var(--fs-12); }
  p { margin: 0; line-height: 1.45; }
  input:not([type="checkbox"]), select { inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control); border-color: var(--bezel); }
  .line, .choice { display: flex; gap: 6px; align-items: center; font-size: var(--fs-12); }
  .line { padding-inline: 7px 2px; border-radius: var(--r-control); background: var(--surface); }
  span { flex: 1; overflow-wrap: anywhere; }
  button:focus-visible { background: var(--hover); }
</style>
