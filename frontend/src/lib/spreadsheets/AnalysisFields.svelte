<script lang="ts">
  import { Button, Checkbox, IconButton, Input, Select } from '../ui'
  import { tick } from 'svelte'
  import ModelFields from './ModelFields.svelte'
  import { lazy } from '../lazy.svelte'
  import { X } from '@lucide/svelte'

  const forecastFields = lazy(() => import('./ForecastFields.svelte'))
  const inferenceFields = lazy(() => import('./InferenceFields.svelte'))
  const specialistFields = lazy(() => import('./SpecialistFields.svelte'))
  import type { SheetController } from './controller.svelte'
  import { measures, methods, type AnalysisSpec } from './analysis'
  import { hydrateForecastOptions } from './analysisForecast'
  import { hydrateInferenceOptions } from './analysisInference'
  import { hydrateMixedOptions, hydrateMultivariateOptions, hydrateSurvivalOptions, isSpecialistMethod } from './analysisSpecialist'
  import { columnIndex, columnName, parseRange, rangeCols, rangeRef } from './refs'

  let { ctl, draft = $bindable() }: { ctl: SheetController; draft: AnalysisSpec } = $props()
  const range = $derived(parseRange(draft.range))
  const regression = $derived(draft.method === 'regression')
  const model = $derived(draft.method === 'model')
  const forecast = $derived(draft.method === 'forecast')
  const hypothesis = $derived(draft.method === 'hypothesis')
  const specialist = $derived(isSpecialistMethod(draft.method))
  $effect(() => {
    if (forecast) void forecastFields.load()
    else if (hypothesis) void inferenceFields.load()
    else if (specialist) void specialistFields.load()
  })
  const crosstab = $derived(draft.method === 'crosstab')
  const pivot = $derived(draft.method === 'pivot')
  const summary = $derived(draft.method === 'summary')
  const weighted = $derived(summary || crosstab || draft.method === 'correlation')
  let from = $state('')
  // Keep native option lists bounded, including on a whole-row selection.
  const wide = $derived(range && rangeCols(range) > 128)
  const fields = $derived.by(() => {
    if (!range) return []
    const start = wide ? Math.max(range.start.col, columnIndex(from)) : range.start.col
    return Array.from({ length: Math.min(128, range.end.col - start + 1) }, (_, i) => columnName(start + i))
  })
  function label(field: string) {
    const col = columnIndex(field)
    if (!range || col < range.start.col || col > range.end.col || draft.headers === 'none') return field
    const name = ctl.display({ row: range.start.row, col })
    return name ? field + ' · ' + name.slice(0, 60) : field
  }
  type Role = 'values' | 'groups' | 'columns'
  const assigned = $derived([
    ...(draft.values ?? []),
    ...(model || forecast || draft.method === 'multivariate' || (draft.method === 'survival' && draft.survival?.task === 'cox') ? [] : draft.groups ?? []),
    ...(pivot ? draft.columns ?? [] : []),
    weighted ? draft.weight : '',
    model ? draft.model?.offset : '',
    hypothesis ? draft.inference?.pairId : '',
    draft.method === 'multivariate' && draft.multivariate?.task === 'classify' ? draft.multivariate.groupFold : '',
    draft.method === 'survival' ? draft.survival?.time : '',
    draft.method === 'survival' ? draft.survival?.event : '',
    draft.method === 'mixed' ? draft.mixed?.group : '',
  ].filter((f): f is string => !!f))
  const pending = $state<Record<Role, string>>({ values: '', groups: '', columns: '' })
  async function add(role: Role, field: string) {
    if (!field) return
    draft[role] = [...(draft[role] ?? []), field]
    // Restore the prompt after Select has reconciled the remaining options.
    await tick()
    pending[role] = ''
  }
  function changeMethod(method: string) {
    draft.method = method
    if (method === 'forecast') {
      draft.forecast = hydrateForecastOptions(draft.forecast)
      if ((draft.values?.length ?? 0) > 2) draft.values = draft.values!.slice(0, 2)
      return
    }
    if (method === 'hypothesis') {
      draft.inference = hydrateInferenceOptions(draft.inference)
      return
    }
    if (method === 'multivariate') {
      draft.multivariate = hydrateMultivariateOptions(draft.multivariate)
      draft.groups = []
      return
    }
    if (method === 'survival') {
      draft.survival = hydrateSurvivalOptions(draft.survival)
      if (draft.survival.task === 'kaplan_meier') {
        draft.values = []
        if ((draft.groups?.length ?? 0) > 1) draft.groups = draft.groups!.slice(0, 1)
      } else {
        draft.groups = []
      }
      return
    }
    if (method === 'mixed') {
      draft.mixed = hydrateMixedOptions(draft.mixed, draft.groups)
      if (draft.mixed.group && !draft.groups?.length) draft.groups = [draft.mixed.group]
      else if ((draft.groups?.length ?? 0) > 1) draft.groups = draft.groups!.slice(0, 1)
      return
    }
    if (method !== 'model' || !draft.model) return
    const predictors = draft.values?.slice(1) ?? []
    const m = draft.model
    m.factors = Object.fromEntries(Object.entries(m.factors ?? {}).filter(([field]) => predictors.includes(field)))
    m.interactions = m.interactions?.filter(p => predictors.includes(p.left) && predictors.includes(p.right))
    if (m.offset && draft.values?.includes(m.offset)) m.offset = ''
  }
  function usedRange() {
    draft.range = rangeRef({ start: { row: 0, col: 0 }, end: { row: Math.max(0, ctl.used.rows - 1), col: Math.max(0, ctl.used.cols - 1) } })
  }
</script>

{#snippet options(current = '', distinct = true)}
  {#if current && !fields.includes(current)}<option value={current}>{label(current)}</option>{/if}
  {#each fields as field}
    {#if !distinct || current === field || !assigned.includes(field)}
      <option value={field}>{label(field)}</option>
    {/if}
  {/each}
{/snippet}

{#snippet roles(role: Role, title: string)}
  <div class="role">
    <label>{title}
      <Select aria-label={title} bind:value={pending[role]}
        disabled={(draft[role]?.length ?? 0) >= (role === 'values' ? 16 : 4)} onchange={e => add(role, e.currentTarget.value)}>
        <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add field…'}</option>
        {@render options()}
      </Select>
    </label>
    {#each draft[role] ?? [] as field, i}
      <div class="chosen">
        <span dir="auto">{label(field)}</span>
        {#if pivot && role !== 'values'}
          <Select aria-label={'Date grouping for ' + field} value={draft.dateBins?.[field] ?? ''}
            onchange={e => draft.dateBins = { ...draft.dateBins, [field]: e.currentTarget.value }}>
            <option value="">Exact</option><option value="year">Year</option><option value="quarter">Quarter</option><option value="month">Month</option>
            <option value="week">Week</option><option value="day">Day</option>
          </Select>
        {/if}
        <IconButton title={'Remove ' + field} label={'Remove ' + field + ' from ' + title}
          onclick={() => draft[role] = draft[role]?.filter((_, index) => index !== i) ?? []}><X size={13} strokeWidth={1.75} /></IconButton>
      </div>
    {/each}
  </div>
{/snippet}

<div class="fields">
  <label>Method
    <Select aria-label="Method" value={draft.method} onchange={e => changeMethod(e.currentTarget.value)}>
      {#each Object.entries(methods) as [method, label]}<option value={method}>{label}</option>{/each}
    </Select>
  </label>
  <div class="pair">
    <label>Range <Input dir="ltr" bind:value={draft.range} /></label>
    <Button variant="ghost" size="sm" onclick={usedRange}>Use all data</Button>
  </div>
  <label>Headers
    <Select aria-label="Headers" bind:value={draft.headers}>
      <option value="auto">Detect automatically</option><option value="first">First row</option><option value="none">None</option>
    </Select>
  </label>
  {#if wide}<label>Show up to 128 fields starting at<Input maxlength={3} placeholder={columnName(range!.start.col)} bind:value={from} /></label>{/if}
  {#if model && draft.model}
    <ModelFields bind:values={draft.values} bind:model={draft.model} {label} {options} />
  {:else if forecast && draft.forecast}
    {#if forecastFields.component}
      {@const ForecastFields = forecastFields.component}
      <ForecastFields bind:values={draft.values} bind:forecast={draft.forecast} {options} />
    {:else}
      <p role="status">Loading forecast options…</p>
    {/if}
  {:else if hypothesis && draft.inference}
    {#if inferenceFields.component}
      {@const InferenceFields = inferenceFields.component}
      <InferenceFields bind:values={draft.values} bind:groups={draft.groups} bind:inference={draft.inference} {fields} {assigned} {label} {options} />
    {:else}
      <p role="status">Loading inference options…</p>
    {/if}
  {:else if specialist && draft.multivariate && draft.survival && draft.mixed}
    {#if specialistFields.component}
      {@const SpecialistFields = specialistFields.component}
      <SpecialistFields
        method={draft.method as 'multivariate' | 'survival' | 'mixed'}
        bind:values={draft.values}
        bind:groups={draft.groups}
        bind:multivariate={draft.multivariate}
        bind:survival={draft.survival}
        bind:mixed={draft.mixed}
        {fields}
        {assigned}
        {label}
        {options}
      />
    {:else}
      <p role="status">Loading model options…</p>
    {/if}
  {:else if (regression || crosstab) && (draft.values?.length ?? 0) <= 2}
    {#each crosstab ? ['Row category', 'Column category'] : ['Predictor X', 'Outcome Y'] as role, i}
      {@const field = draft.values?.[i] ?? ''}
      <label>{role}
        <Select aria-label={role} value={field} disabled={i === 1 && !draft.values?.[0]}
          onchange={e => draft.values = i === 0 ? [e.currentTarget.value, ...(draft.values ?? []).slice(1)] : [draft.values![0], e.currentTarget.value]}>
          <option value="" disabled>Choose a field…</option>{@render options(field)}
        </Select>
      </label>
    {/each}
    {#if draft.values?.length === 2}
      <Button variant="ghost" size="sm" onclick={() => draft.values = draft.values!.slice().reverse()}>{crosstab ? 'Swap categories' : 'Swap X/Y'}</Button>
    {/if}
  {:else}
    {@render roles('values', 'Values')}
  {/if}
  {#if !model && !forecast && !hypothesis && !specialist}{@render roles('groups', pivot ? 'Rows' : 'Group by')}{/if}
  {#if weighted}
    <div class:pair={summary}>
      <label>Frequency weight
        <Select aria-label="Frequency weight" bind:value={draft.weight}><option value="">None</option>{@render options(draft.weight)}</Select>
      </label>
      {#if summary}<label>Quantile <Input type="number" step="any" min="0" max="1" bind:value={draft.quantile} /></label>{/if}
    </div>
    {#if summary}<p>Type 7 quantiles. Median absolute deviation uses a factor of 1.4826.</p>{/if}
    {#if draft.weight}<p>Weights must be nonnegative whole numbers. {summary ? 'Zero weights are reported separately.' : 'Zero weights are excluded.'} Counts refer to included rows.</p>{/if}
    {#if crosstab}
      <p>Frequencies include observed combinations and totals within each group. Blank and error categories are excluded.</p>
    {:else if !summary}
      <p>Each pair uses rows with numbers in both fields. Missing values are excluded separately for each pair.</p>
    {/if}
  {:else if pivot}
    {@render roles('columns', 'Columns')}
    <fieldset><legend>Measures</legend>
      {#each Object.entries(measures) as [value, name]}
        <label class="choice"><Checkbox checked={draft.measures?.includes(value)}
          onchange={e => draft.measures = e.currentTarget.checked ? [...(draft.measures ?? []), value] : draft.measures?.filter(m => m !== value)} />{name}</label>
      {/each}
    </fieldset>
    <label>Show as
      <Select aria-label="Show as" bind:value={draft.showAs}>
        <option value="value">Value</option><option value="percent">Percent of grand total</option><option value="running">Running total</option>
      </Select>
    </label>
    <div class="pair">
      <label>Sort
        <Select aria-label="Sort" bind:value={draft.sort}>
          <option value="source">Source order</option><option value="ascending">Ascending</option><option value="descending">Descending</option>
        </Select>
      </label>
      <label>Top groups<Input type="number" min="1" max="1023" placeholder="All" bind:value={draft.top} /></label>
    </div>
    {#if draft.top || draft.sort !== 'source'}<p>Rank by {draft.measures?.[0]} of {draft.values?.[0]} across columns.{draft.top ? ' Remaining groups appear under Other.' : ''}</p>{/if}
    <label class="choice"><Checkbox checked={!!draft.totals} onchange={e => draft.totals = e.currentTarget.checked} />Subtotals and grand totals</label>
    <details open={!!draft.calculations?.length}>
      <summary>Calculated fields</summary>
      <p>Combine two fields before aggregation.</p>
      {#each draft.calculations ?? [] as calc, i}
        <div class="pair">
          <label>Name <Input dir="auto" aria-label={'Calculation ' + (i + 1)} bind:value={calc.name} /></label>
          <Button variant="ghost" size="sm" onclick={() => draft.calculations = draft.calculations?.filter((_, j) => j !== i)}>Remove</Button>
        </div>
        <div class="expression">
          <Select aria-label={'Left field ' + (i + 1)} bind:value={calc.left}>{@render options(calc.left, false)}</Select>
          <Select aria-label={'Operator ' + (i + 1)} bind:value={calc.op}>{#each ['+', '-', '*', '/'] as op}<option>{op}</option>{/each}</Select>
          <Select aria-label={'Right field ' + (i + 1)} bind:value={calc.right}>{@render options(calc.right, false)}</Select>
        </div>
      {/each}
      <Button variant="ghost" size="sm" disabled={!fields.length || (draft.calculations?.length ?? 0) >= 8}
        onclick={() => draft.calculations = [...(draft.calculations ?? []), { name: '', left: fields[0], op: '+', right: fields[1] ?? fields[0] }]}>Add calculation</Button>
    </details>
  {:else if regression}
    <p>Ordinary least squares fits Y = intercept + slope × X within each group. Only rows with numeric X and Y are included. No weights or automatic outlier removal.</p>
    <p>Tests and 95% confidence intervals assume a linear mean, fixed X and independent normal errors with equal variance. Coefficient p-values are two-sided and unadjusted. ln(p) uses the natural logarithm.</p>
  {/if}
</div>

<style>
  .fields, .role, label { display: grid; min-inline-size: 0; gap: 5px; }
  .fields { gap: 12px; }
  label, legend, p { color: var(--muted); font-size: var(--fs-12); }
  p { margin: 0; line-height: 1.45; }
  label :global(input:not([type="checkbox"])), label :global(select), .expression :global(select), .chosen :global(select) { inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control); border-color: var(--bezel); }
  .pair, .expression { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr); gap: 6px; align-items: end; }
  .expression { grid-template-columns: minmax(0, 1fr) 3.5rem minmax(0, 1fr); margin-block: 6px; }
  .chosen, .choice, fieldset { display: flex; gap: 6px; align-items: center; }
  .chosen { padding-inline: 7px 2px; min-inline-size: 0; border-radius: var(--r-control); background: var(--surface); font-size: var(--fs-12); }
  .chosen span { flex: 1; overflow-wrap: anywhere; }
  .chosen :global(select) { inline-size: 6rem; }
  fieldset { margin: 0; padding: 0; border: 0; flex-wrap: wrap; }
  legend { padding: 0; margin-block-end: 5px; }
  .choice { color: inherit; }
  summary { color: var(--accent); font-size: var(--fs-13); cursor: pointer; margin-block-end: 6px; }
  .fields :global(button:focus-visible), summary:focus-visible { text-decoration: underline; }
</style>
