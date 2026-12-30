<script lang="ts">
  import { Button, Checkbox, IconButton, Input, Select } from '../ui'
  import { tick, type Snippet } from 'svelte'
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

  let pendingValue = $state('')
  async function addValue(field: string) {
    if (!field) return
    values = [...(values ?? []), field]
    await tick()
    pendingValue = ''
  }

  function removeValue(idx: number) {
    values = (values ?? []).filter((_, i) => i !== idx)
  }

  let pendingStratum = $state('')
  async function addStratum(field: string) {
    if (!field) return
    groups = [...(groups ?? []), field]
    await tick()
    pendingStratum = ''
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
    <Select aria-label="Hypothesis test" value={test} onchange={e => changeTest(e.currentTarget.value as InferenceTest)}>
      {#each INFERENCE_TEST_LIST as item (item.id)}
        <option value={item.id}>{item.label}</option>
      {/each}
    </Select>
  </label>
  <p class="desc">{meta.description}</p>

  {#if contract.mode !== 'categorical'}
    <div class="layout-switch" role="group" aria-label="Data layout">
      <Button variant="ghost" size="sm"
        aria-pressed={isLong}
        onclick={() => setLayout('long')}
      >Long (Group col)</Button>
      <Button variant="ghost" size="sm"
        aria-pressed={!isLong}
        onclick={() => setLayout('wide')}
      >Wide (Columns)</Button>
    </div>
  {/if}

  <p class="hint">{contract.summary}</p>

  {#if contract.mode === 'categorical'}
    {@const rowCat = values?.[0] ?? ''}
    {@const colCat = values?.[1] ?? ''}
    <label>
      Row category
      <Select aria-label="Row category" value={rowCat} onchange={e => setPairValue(0, e.currentTarget.value)}>
        <option value="" disabled>Choose a field…</option>
        {@render options(rowCat)}
      </Select>
    </label>
    <label>
      Column category
      <Select aria-label="Column category" value={colCat} disabled={!rowCat} onchange={e => setPairValue(1, e.currentTarget.value)}>
        <option value="" disabled>Choose a field…</option>
        {@render options(colCat)}
      </Select>
    </label>
    {#if values?.length === 2}
      <Button variant="ghost" size="sm" class="swap" onclick={swapPairValues}>Swap categories</Button>
    {/if}

    <div class="role">
      <label>
        Strata (optional, 0–4)
        <Select aria-label="Strata" bind:value={pendingStratum} disabled={(groups?.length ?? 0) >= 4} onchange={e => addStratum(e.currentTarget.value)}>
          <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add stratum…'}</option>
          {@render options()}
        </Select>
      </label>
      {#each groups ?? [] as field, i (field)}
        <div class="chosen">
          <span dir="auto">{label(field)}</span>
          <IconButton title={'Remove ' + field} label={'Remove ' + field + ' from strata'} onclick={() => removeStratum(i)}>
            <X size={13} strokeWidth={1.75} />
          </IconButton>
        </div>
      {/each}
    </div>
  {:else if isLong}
    {@const groupField = groups?.[0] ?? ''}
    <label>
      {contract.mode === 'paired' ? 'Condition group (2 levels)' : contract.mode === 'anova' ? 'Group column (2+ levels)' : 'Group column (2 levels)'}
      <Select aria-label="Group column" value={groupField} onchange={e => setSingleGroup(e.currentTarget.value)}>
        <option value="">Choose a group column…</option>
        {@render options(groupField)}
      </Select>
    </label>

    {#if meta.supportsPairId}
      <label>
        Pair ID (required)
        <Select aria-label="Pair ID" value={pairId} onchange={e => { inference.pairId = e.currentTarget.value }}>
          <option value="">Choose pair ID column…</option>
          {@render options(pairId)}
        </Select>
      </label>
    {/if}

    <div class="role">
      <label>
        Outcome values (1–16)
        <Select aria-label="Outcome values" bind:value={pendingValue} disabled={(values?.length ?? 0) >= 16} onchange={e => addValue(e.currentTarget.value)}>
          <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add outcome…'}</option>
          {@render options()}
        </Select>
      </label>
      {#each values ?? [] as field, i (field)}
        <div class="chosen">
          <span dir="auto">{label(field)}</span>
          <IconButton title={'Remove ' + field} label={'Remove ' + field + ' from outcomes'} onclick={() => removeValue(i)}>
            <X size={13} strokeWidth={1.75} />
          </IconButton>
        </div>
      {/each}
    </div>
  {:else if contract.mode === 'anova'}
    <div class="role">
      <label>
        Group value columns (2–16)
        <Select aria-label="Group value columns" bind:value={pendingValue} disabled={(values?.length ?? 0) >= 16} onchange={e => addValue(e.currentTarget.value)}>
          <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add group column…'}</option>
          {@render options()}
        </Select>
      </label>
      {#each values ?? [] as field, i (field)}
        <div class="chosen">
          <span dir="auto">{label(field)}</span>
          <IconButton title={'Remove ' + field} label={'Remove ' + field + ' from group columns'} onclick={() => removeValue(i)}>
            <X size={13} strokeWidth={1.75} />
          </IconButton>
        </div>
      {/each}
    </div>
  {:else}
    {@const v1 = values?.[0] ?? ''}
    {@const v2 = values?.[1] ?? ''}
    <label>
      {contract.mode === 'paired' ? 'First condition (Before / A)' : 'Sample 1'}
      <Select aria-label="Sample 1" value={v1} onchange={e => setPairValue(0, e.currentTarget.value)}>
        <option value="" disabled>Choose a field…</option>
        {@render options(v1)}
      </Select>
    </label>
    <label>
      {contract.mode === 'paired' ? 'Second condition (After / B)' : 'Sample 2'}
      <Select aria-label="Sample 2" value={v2} disabled={!v1} onchange={e => setPairValue(1, e.currentTarget.value)}>
        <option value="" disabled>Choose a field…</option>
        {@render options(v2)}
      </Select>
    </label>
    {#if values?.length === 2}
      <Button variant="ghost" size="sm" class="swap" onclick={swapPairValues}>Swap columns</Button>
    {/if}
    {#if meta.supportsPairId}
      <label>
        Pair ID (optional validation)
        <Select aria-label="Pair ID" value={pairId} onchange={e => { inference.pairId = e.currentTarget.value }}>
          <option value="">None (row order)</option>
          {@render options(pairId)}
        </Select>
      </label>
    {/if}
  {/if}

  <div class="pair">
    <label>
      Alternative
      <Select
        aria-label="Alternative hypothesis"
        disabled={!meta.supportsOneSided}
        value={meta.supportsOneSided ? (inference.alternative || 'two.sided') : 'two.sided'}
        onchange={e => { inference.alternative = e.currentTarget.value }}
      >
        {#each Object.entries(inferenceAlternatives) as [key, name] (key)}
          <option value={key}>{name}</option>
        {/each}
      </Select>
    </label>
    <label>
      Alpha (α)
      <Input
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
    <Select aria-label="Multiple-testing adjustment" value={inference.adjust || 'none'} onchange={e => { inference.adjust = e.currentTarget.value }}>
      {#each Object.entries(inferenceAdjustments) as [key, name] (key)}
        <option value={key}>{name}</option>
      {/each}
    </Select>
  </label>

  {#if meta.supportsPostHoc}
    <label class="choice">
      <Checkbox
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
          <Input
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
          <Input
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
  .inference-fields :global(input:not([type="checkbox"])), .inference-fields :global(select) { inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control); border-color: var(--bezel); }
  .layout-switch { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 4px; padding: 3px; border-radius: var(--r-control); background: var(--surface); }
  .layout-switch :global(button) { min-block-size: var(--h-compact); padding: 4px 8px; font-size: var(--fs-12); border-radius: var(--r-chip); color: var(--muted); }
  .layout-switch :global(button[aria-pressed='true']) { background: var(--paper); color: var(--ink); font-weight: 600; box-shadow: var(--raise-1); }
  .layout-switch :global(button:focus-visible), .inference-fields :global(.swap:focus-visible), summary:focus-visible { background: var(--selection); color: var(--accent); text-decoration: underline; }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px; align-items: end; }
  .chosen { display: flex; gap: 6px; align-items: center; padding-inline: 7px 2px; min-inline-size: 0; border-radius: var(--r-control); background: var(--surface); font-size: var(--fs-12); color: var(--ink); }
  .chosen span { flex: 1; overflow-wrap: anywhere; }
  .choice { display: flex; align-items: center; gap: 6px; color: var(--ink); font-size: var(--fs-12); }
  .choice :global(input) { inline-size: auto; min-block-size: 0; }
  .inference-fields :global(.swap) { justify-self: start; }
  .resampling { min-inline-size: 0; }
  .resampling summary { cursor: pointer; color: var(--accent); font-size: var(--fs-12); font-weight: 500; margin-block-end: 6px; }
  .resampling .hint { margin-block-start: 6px; }
</style>
