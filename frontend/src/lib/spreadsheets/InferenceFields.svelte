<script lang="ts">
  import type { Snippet } from 'svelte'
  import { X } from '@lucide/svelte'
  import {
    defaultInferenceAdjust,
    getInferenceTestMeta,
    INFERENCE_MAX_RESAMPLES,
    INFERENCE_MIN_RESAMPLES,
    INFERENCE_TEST_LIST,
    inferenceAdjustments,
    inferenceAlternatives,
    inferenceRoleContract,
    NON_CAUSAL_DISCLOSURE,
    type InferenceTest,
  } from './analysisInference'
  import type { AnalysisSpec } from './analysis'

  let {
    values = $bindable(),
    groups = $bindable(),
    inference = $bindable(),
    fields,
    assigned,
    label,
    options,
  }: {
    values: AnalysisSpec['values']
    groups: AnalysisSpec['groups']
    inference: NonNullable<AnalysisSpec['inference']>
    fields: readonly string[]
    assigned: readonly string[]
    label: (field: string) => string
    options: Snippet<[current?: string, distinct?: boolean]>
  } = $props()

  const test = $derived((inference.test || 'welch_t') as InferenceTest)
  const meta = $derived(getInferenceTestMeta(test))
  const contract = $derived(inferenceRoleContract(test))

  // Track preferred layout for tests that allow both Long (group column) and Wide (multiple value columns).
  let layoutPref = $state<'long' | 'wide'>('long')
  $effect(() => {
    if (contract.mode === 'categorical') return
    if ((groups?.length ?? 0) > 0) layoutPref = 'long'
    else if ((values?.length ?? 0) >= 2) layoutPref = 'wide'
  })

  const isLong = $derived(contract.mode !== 'categorical' && layoutPref === 'long')
  const pairId = $derived(inference.pairId ?? '')

  function changeTest(nextTest: InferenceTest) {
    const nextMeta = getInferenceTestMeta(nextTest)
    const nextContract = inferenceRoleContract(nextTest)
    inference.test = nextTest
    if (!nextMeta.supportsOneSided) {
      inference.alternative = 'two.sided'
    }
    if (!nextMeta.supportsPairId) {
      inference.pairId = ''
    }
    if (nextMeta.supportsPostHoc && inference.postHoc == null) {
      inference.postHoc = true
    }
    if (!nextMeta.supportsResampling) {
      inference.resamples = 0
      inference.seed = 0
    }
    if (nextContract.mode === 'categorical') {
      if ((values?.length ?? 0) > 2) values = values!.slice(0, 2)
      if ((groups?.length ?? 0) > 4) groups = groups!.slice(0, 4)
    } else if ((groups?.length ?? 0) > 1) {
      groups = groups!.slice(0, 1)
    }
    if (nextTest === 'anova' && (!inference.adjust || inference.adjust === 'none')) {
      inference.adjust = 'holm'
    } else if (nextTest !== 'anova') {
      inference.adjust = defaultInferenceAdjust(nextTest, values?.length ?? 0, groups?.length ?? 0)
    }
  }

  function setLayout(nextLayout: 'long' | 'wide') {
    layoutPref = nextLayout
    if (nextLayout === 'wide') {
      groups = []
      if (contract.wideValuesMax === 2 && (values?.length ?? 0) > 2) {
        values = values!.slice(0, 2)
      }
    } else {
      if ((groups?.length ?? 0) === 0) {
        const candidate = fields.find(f => !assigned.includes(f))
        if (candidate) groups = [candidate]
      }
    }
  }

  function setPairValue(index: 0 | 1, field: string) {
    const first = values?.[0] ?? ''
    const second = values?.[1] ?? ''
    values = index === 0 ? (second ? [field, second] : [field]) : [first, field]
  }

  function swapPairValues() {
    if (values?.length === 2) values = [values[1], values[0]]
  }

  function addValue(select: HTMLSelectElement) {
    if (select.value) values = [...(values ?? []), select.value]
    select.value = ''
  }

  function removeValue(idx: number) {
    values = (values ?? []).filter((_, i) => i !== idx)
  }

  function addStratum(select: HTMLSelectElement) {
    if (select.value) groups = [...(groups ?? []), select.value]
    select.value = ''
  }

  function removeStratum(idx: number) {
    groups = (groups ?? []).filter((_, i) => i !== idx)
  }

  function setSingleGroup(field: string) {
    groups = field ? [field] : []
  }

  function setResamples(raw: string) {
    if (!raw.trim()) {
      inference.resamples = 0
      inference.seed = 0
      return
    }
    const parsed = Math.trunc(Number(raw))
    inference.resamples = Number.isFinite(parsed) ? parsed : 0
    if (!inference.resamples) inference.seed = 0
  }

  function setSeed(raw: string) {
    if (!raw.trim()) {
      inference.seed = 0
      return
    }
    const parsed = Math.trunc(Number(raw))
    inference.seed = Number.isFinite(parsed) && parsed >= 0 ? parsed : 0
  }
</script>

<div class="inference-fields">
  <label>
    Hypothesis test
    <select aria-label="Hypothesis test" value={test} onchange={e => changeTest(e.currentTarget.value as InferenceTest)}>
      {#each INFERENCE_TEST_LIST as item (item.id)}
        <option value={item.id}>{item.label}</option>
      {/each}
    </select>
  </label>
  <p class="desc">{meta.description}</p>

  {#if contract.mode !== 'categorical'}
    <div class="layout-switch" role="group" aria-label="Data layout">
      <button
        type="button"
        class="ghost sm"
        aria-pressed={isLong}
        onclick={() => setLayout('long')}
      >Long (Group col)</button>
      <button
        type="button"
        class="ghost sm"
        aria-pressed={!isLong}
        onclick={() => setLayout('wide')}
      >Wide (Columns)</button>
    </div>
  {/if}

  <p class="hint">{contract.summary}</p>

  {#if contract.mode === 'categorical'}
    {@const rowCat = values?.[0] ?? ''}
    {@const colCat = values?.[1] ?? ''}
    <label>
      Row category
      <select aria-label="Row category" value={rowCat} onchange={e => setPairValue(0, e.currentTarget.value)}>
        <option value="" disabled>Choose a field…</option>
        {@render options(rowCat)}
      </select>
    </label>
    <label>
      Column category
      <select aria-label="Column category" value={colCat} disabled={!rowCat} onchange={e => setPairValue(1, e.currentTarget.value)}>
        <option value="" disabled>Choose a field…</option>
        {@render options(colCat)}
      </select>
    </label>
    {#if values?.length === 2}
      <button type="button" class="ghost sm swap" onclick={swapPairValues}>Swap categories</button>
    {/if}

    <div class="role">
      <label>
        Strata (optional, 0–4)
        <select aria-label="Strata" disabled={(groups?.length ?? 0) >= 4} onchange={e => addStratum(e.currentTarget)}>
          <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add stratum…'}</option>
          {@render options()}
        </select>
      </label>
      {#each groups ?? [] as field, i (field)}
        <div class="chosen">
          <span dir="auto">{label(field)}</span>
          <button type="button" class="icon ghost" title={'Remove ' + field} aria-label={'Remove ' + field + ' from strata'} onclick={() => removeStratum(i)}>
            <X size={13} strokeWidth={1.75} />
          </button>
        </div>
      {/each}
    </div>
  {:else if isLong}
    {@const groupField = groups?.[0] ?? ''}
    <label>
      {contract.mode === 'paired' ? 'Condition group (2 levels)' : contract.mode === 'anova' ? 'Group column (2+ levels)' : 'Group column (2 levels)'}
      <select aria-label="Group column" value={groupField} onchange={e => setSingleGroup(e.currentTarget.value)}>
        <option value="">Choose a group column…</option>
        {@render options(groupField)}
      </select>
    </label>

    {#if meta.supportsPairId}
      <label>
        Pair ID (required)
        <select aria-label="Pair ID" value={pairId} onchange={e => { inference.pairId = e.currentTarget.value }}>
          <option value="">Choose pair ID column…</option>
          {@render options(pairId)}
        </select>
      </label>
    {/if}

    <div class="role">
      <label>
        Outcome values (1–16)
        <select aria-label="Outcome values" disabled={(values?.length ?? 0) >= 16} onchange={e => addValue(e.currentTarget)}>
          <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add outcome…'}</option>
          {@render options()}
        </select>
      </label>
      {#each values ?? [] as field, i (field)}
        <div class="chosen">
          <span dir="auto">{label(field)}</span>
          <button type="button" class="icon ghost" title={'Remove ' + field} aria-label={'Remove ' + field + ' from outcomes'} onclick={() => removeValue(i)}>
            <X size={13} strokeWidth={1.75} />
          </button>
        </div>
      {/each}
    </div>
  {:else if contract.mode === 'anova'}
    <div class="role">
      <label>
        Group value columns (2–16)
        <select aria-label="Group value columns" disabled={(values?.length ?? 0) >= 16} onchange={e => addValue(e.currentTarget)}>
          <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add group column…'}</option>
          {@render options()}
        </select>
      </label>
      {#each values ?? [] as field, i (field)}
        <div class="chosen">
          <span dir="auto">{label(field)}</span>
          <button type="button" class="icon ghost" title={'Remove ' + field} aria-label={'Remove ' + field + ' from group columns'} onclick={() => removeValue(i)}>
            <X size={13} strokeWidth={1.75} />
          </button>
        </div>
      {/each}
    </div>
  {:else}
    {@const v1 = values?.[0] ?? ''}
    {@const v2 = values?.[1] ?? ''}
    <label>
      {contract.mode === 'paired' ? 'First condition (Before / A)' : 'Sample 1'}
      <select aria-label="Sample 1" value={v1} onchange={e => setPairValue(0, e.currentTarget.value)}>
        <option value="" disabled>Choose a field…</option>
        {@render options(v1)}
      </select>
    </label>
    <label>
      {contract.mode === 'paired' ? 'Second condition (After / B)' : 'Sample 2'}
      <select aria-label="Sample 2" value={v2} disabled={!v1} onchange={e => setPairValue(1, e.currentTarget.value)}>
        <option value="" disabled>Choose a field…</option>
        {@render options(v2)}
      </select>
    </label>
    {#if values?.length === 2}
      <button type="button" class="ghost sm swap" onclick={swapPairValues}>Swap columns</button>
    {/if}
    {#if meta.supportsPairId}
      <label>
        Pair ID (optional validation)
        <select aria-label="Pair ID" value={pairId} onchange={e => { inference.pairId = e.currentTarget.value }}>
          <option value="">None (row order)</option>
          {@render options(pairId)}
        </select>
      </label>
    {/if}
  {/if}

  <div class="pair">
    <label>
      Alternative
      <select
        aria-label="Alternative hypothesis"
        disabled={!meta.supportsOneSided}
        value={meta.supportsOneSided ? (inference.alternative || 'two.sided') : 'two.sided'}
        onchange={e => { inference.alternative = e.currentTarget.value }}
      >
        {#each Object.entries(inferenceAlternatives) as [key, name] (key)}
          <option value={key}>{name}</option>
        {/each}
      </select>
    </label>
    <label>
      Alpha (α)
      <input
        dir="ltr"
        type="number"
        min="0.0001"
        max="0.9999"
        step="0.01"
        aria-label="Significance level alpha"
        bind:value={inference.alpha}
      />
    </label>
  </div>

  <label>
    Multiple-testing adjustment
    <select aria-label="Multiple-testing adjustment" value={inference.adjust || 'none'} onchange={e => { inference.adjust = e.currentTarget.value }}>
      {#each Object.entries(inferenceAdjustments) as [key, name] (key)}
        <option value={key}>{name}</option>
      {/each}
    </select>
  </label>

  {#if meta.supportsPostHoc}
    <label class="choice">
      <input
        type="checkbox"
        checked={inference.postHoc ?? true}
        onchange={e => { inference.postHoc = e.currentTarget.checked }}
      />
      Pairwise Welch post-hoc contrasts
    </label>
  {/if}

  {#if meta.supportsResampling}
    <details class="resampling" open={(inference.resamples ?? 0) > 0}>
      <summary>Seeded permutation &amp; bootstrap</summary>
      <div class="pair">
        <label>
          Resamples
          <input
            dir="ltr"
            type="number"
            min="0"
            max={INFERENCE_MAX_RESAMPLES}
            step="100"
            placeholder="0 (off)"
            aria-label="Resamples"
            value={inference.resamples || ''}
            oninput={e => setResamples(e.currentTarget.value)}
          />
        </label>
        <label>
          Seed
          <input
            dir="ltr"
            type="number"
            min="0"
            step="1"
            placeholder="0"
            aria-label="Random seed"
            disabled={!inference.resamples}
            value={inference.seed || ''}
            oninput={e => setSeed(e.currentTarget.value)}
          />
        </label>
      </div>
      <p class="hint">Set resamples to 0 (off) or {INFERENCE_MIN_RESAMPLES}–{INFERENCE_MAX_RESAMPLES}. Uses deterministic PCG64.</p>
    </details>
  {/if}

  <p class="disclosure">{NON_CAUSAL_DISCLOSURE}</p>
</div>

<style>
  .inference-fields, .role, label { display: grid; min-inline-size: 0; gap: 5px; }
  .inference-fields { gap: 10px; }
  label, p { color: var(--muted); font-size: var(--fs-12); }
  p { margin: 0; line-height: 1.45; }
  .desc { color: var(--ink); }
  .disclosure { padding: 7px 9px; border-radius: var(--r-control); background: var(--surface); border: 1px solid var(--line); color: var(--muted); font-size: var(--fs-11); line-height: 1.45; }
  input:not([type="checkbox"]), select { inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control); border-color: var(--bezel); }
  .layout-switch { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 4px; padding: 3px; border-radius: var(--r-control); background: var(--surface); }
  .layout-switch button { min-block-size: var(--h-compact); padding: 4px 8px; font-size: var(--fs-12); border-radius: var(--r-chip); color: var(--muted); }
  .layout-switch button[aria-pressed='true'] { background: var(--paper); color: var(--ink); font-weight: 600; box-shadow: var(--raise-1); }
  .layout-switch button:focus-visible, .swap:focus-visible, summary:focus-visible { background: var(--selection); color: var(--accent); text-decoration: underline; }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px; align-items: end; }
  .chosen { display: flex; gap: 6px; align-items: center; padding-inline: 7px 2px; min-inline-size: 0; border-radius: var(--r-control); background: var(--surface); font-size: var(--fs-12); color: var(--ink); }
  .chosen span { flex: 1; overflow-wrap: anywhere; }
  .choice { display: flex; align-items: center; gap: 6px; color: var(--ink); font-size: var(--fs-12); }
  .choice input { inline-size: auto; min-block-size: 0; }
  .swap { justify-self: start; }
  .resampling { min-inline-size: 0; }
  .resampling summary { cursor: pointer; color: var(--accent); font-size: var(--fs-12); font-weight: 500; margin-block-end: 6px; }
  .resampling .hint { margin-block-start: 6px; }
</style>
