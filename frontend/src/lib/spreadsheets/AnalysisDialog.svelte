<script lang="ts">
  import { Button, Select } from '../ui'
  import { onDestroy, tick, untrack } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { RunAnalysis, GetAnalysis, ReadAnalysisVisual } from '../../../bindings/edzet/internal/desktop/spreadsheetservice'
  import { analysisLimit, analysisProblem, analysisSpec, changeAnalysis, maxRecipes, methods, newRecipe, recipeKey, supported,
    validatePage, type AnalysisPage, type AnalysisResult, type AnalysisSpec } from './analysis'
  import { hydrateForecastOptions, loadForecastHorizons, mergeForecastPage, type ForecastPanelState } from './analysisForecast'
  import { hydrateInferenceOptions } from './analysisInference'
  import { hydrateMixedOptions, hydrateMultivariateOptions, hydrateSurvivalOptions } from './analysisSpecialist'
  import { loadAnalysisVisual, visualGroups, type VisualGroup, type VisualPanelState } from './analysisMatrix'
  import { clampRange, sheetsOf } from './workbook'
  import { parseRange } from './refs'
  import type { SheetController } from './controller.svelte'
  import AnalysisFields from './AnalysisFields.svelte'
  import AnalysisResults from './AnalysisResults.svelte'

  let { ctl, documentId, version, save, saveError, conflict, ondone }: {
    ctl: SheetController; documentId: string; version: number; save: () => Promise<boolean>
    saveError: string; conflict: boolean; ondone: () => void
  } = $props()
  const sheet = untrack(() => ctl.sheet)
  const index = untrack(() => ctl.sheetIndex)
  const revision = untrack(() => ctl.revision)
  const seed = untrack(() => clampRange(sheet, ctl.range))
  const recipes = sheet.analyses ?? []
  const stale = $derived(conflict || ctl.locked || revision !== ctl.revision || ctl.sheet !== sheet)
  let initial = $state.raw<AnalysisSpec>()
  function fields(spec?: AnalysisSpec): AnalysisSpec {
    const value = spec ? structuredClone(spec) : newRecipe(seed)
    return { ...value, model: value.model ?? { family: 'linear' }, forecast: hydrateForecastOptions(value.forecast),
      inference: hydrateInferenceOptions(value.inference),
      multivariate: hydrateMultivariateOptions(value.multivariate),
      survival: hydrateSurvivalOptions(value.survival),
      mixed: hydrateMixedOptions(value.mixed, value.groups),
      headers: value.headers || 'auto', quantile: value.quantile || 0.5,
      measures: value.measures?.length ? value.measures : ['sum'], showAs: value.showAs || 'value', sort: value.sort || 'source' }
  }
  let draft = $state(fields())
  const atLimit = $derived(!initial && recipes.length >= maxRecipes)
  const readonly = $derived(initial && !supported(initial))
  const spec = $derived(analysisSpec(draft))
  const key = $derived(recipeKey(spec))
  const pristine = $derived(initial && key === recipeKey(initial))
  const problem = $derived(draft.method === 'summary' && draft.quantile == null ? 'Enter a quantile above 0 and at most 1.' : analysisProblem(spec))
  let response = $state.raw<{ data: AnalysisResult; key: string; page: AnalysisPage }>()
  const current = $derived(!stale && response?.key === key && response.data.version === version ? response : undefined)
  let busy = $state(false)
  let error = $state('')
  let errorKey = $state('')
  let operation: ReturnType<typeof RunAnalysis> | undefined
  let request = 0
  let results: HTMLElement

  type TrackedVisual = VisualPanelState & { hash: string; version: number }
  let visualState = $state.raw<TrackedVisual>()
  let visualOp: { cancel?: () => unknown } | undefined
  let visualRequest = 0
  const activeVisual = $derived(
    current && current.page.resultIndex === undefined && visualState &&
    visualState.hash === current.data.previewHash && visualState.version === current.data.version
      ? visualState
      : undefined,
  )

  type TrackedForecast = ForecastPanelState & { hash: string; version: number }
  let forecastState = $state.raw<TrackedForecast>()
  let forecastOp: { cancel?: () => unknown } | undefined
  let forecastRequest = 0
  const activeForecast = $derived(
    current && current.data.spec.method === 'forecast' && current.page.resultIndex === undefined && forecastState &&
    forecastState.hash === current.data.previewHash && forecastState.version === current.data.version
      ? forecastState
      : undefined,
  )

  function cancelVisual(clear = true) {
    visualRequest++
    void visualOp?.cancel?.()
    visualOp = undefined
    if (clear || (visualState && !visualState.data)) visualState = undefined
  }

  function cancelForecast(clear = true) {
    forecastRequest++
    void forecastOp?.cancel?.()
    forecastOp = undefined
    if (clear || (forecastState && !forecastState.rows)) forecastState = undefined
  }

  function cancel() {
    request++
    void operation?.cancel()
    operation = undefined
    busy = false
    cancelVisual(true)
    cancelForecast(true)
  }
  onDestroy(cancel)

  async function loadVisual(data: AnalysisResult, group: VisualGroup) {
    cancelVisual(false)
    const ticket = ++visualRequest
    const base: TrackedVisual = {
      hash: data.previewHash,
      version: data.version,
      groupKey: group.key,
      index: group.index,
      loading: true,
      loaded: 0,
      total: 0,
      error: '',
    }
    visualState = base
    try {
      const merged = await loadAnalysisVisual(data, group.index, ReadAnalysisVisual, {
        expectedGroup: group.group,
        isCancelled: () => ticket !== visualRequest || stale || current?.data.previewHash !== data.previewHash ||
          current?.data.version !== data.version || current?.page.resultIndex !== undefined,
        onOperation: op => {
          if (ticket === visualRequest) visualOp = op
        },
        onProgress: (loaded, total) => {
          if (ticket === visualRequest && visualState?.loading) {
            visualState = { ...visualState, loaded, total }
          }
        },
      })
      if (!merged || ticket !== visualRequest || stale || current?.data.previewHash !== data.previewHash ||
        current?.data.version !== data.version || current?.page.resultIndex !== undefined) return
      visualState = {
        hash: data.previewHash,
        version: data.version,
        groupKey: group.key,
        index: group.index,
        data: merged,
        loading: false,
        loaded: merged.sourceRows?.length ?? 0,
        total: merged.total,
        error: '',
      }
    } catch (cause) {
      if (ticket === visualRequest && !stale && current?.data.previewHash === data.previewHash &&
        current?.data.version === data.version && current?.page.resultIndex === undefined) {
        visualState = { ...base, loading: false, error: errorMessage(cause) }
      }
    } finally {
      if (ticket === visualRequest) visualOp = undefined
    }
  }

  function selectVisualGroup(group: VisualGroup) {
    if (!current || current.page.resultIndex !== undefined || stale || busy) return
    if (visualState && visualState.hash === current.data.previewHash && visualState.version === current.data.version &&
      visualState.groupKey === group.key && (visualState.loading || visualState.data)) {
      return
    }
    void loadVisual(current.data, group)
  }

  function stopVisual() {
    if (!visualState?.loading) return
    visualRequest++
    void visualOp?.cancel?.()
    visualOp = undefined
    visualState = { ...visualState, loading: false, error: 'Chart loading stopped.' }
  }

  function retryVisual() {
    if (!current || current.page.resultIndex !== undefined || stale || busy) return
    const available = visualGroups(current.data)
    if (!available.length) return
    const chosen = (visualState && available.find(item => item.key === visualState!.groupKey)) ?? available[0]
    void loadVisual(current.data, chosen)
  }

  $effect(() => {
    const target = current
    if (busy || !target || target.page.resultIndex !== undefined) {
      cancelVisual(false)
      return
    }
    const available = visualGroups(target.data)
    if (!available.length) {
      cancelVisual(true)
      return
    }
    const prev = untrack(() => visualState)
    if (prev && prev.hash === target.data.previewHash && prev.version === target.data.version &&
      available.some(item => item.key === prev.groupKey)) {
      return
    }
    void loadVisual(target.data, available[0])
  })

  async function loadForecast(data: AnalysisResult, savedId?: string) {
    cancelForecast(false)
    const ticket = ++forecastRequest
    const initialLoaded = data.offset === 0 ? (data.results?.length ?? 0) : 0
    const base: TrackedForecast = {
      hash: data.previewHash,
      version: data.version,
      loading: true,
      loaded: initialLoaded,
      total: data.total,
      error: '',
    }
    forecastState = base
    try {
      const snapshotSpec = $state.snapshot(data.spec)
      const rows = await loadForecastHorizons(
        data,
        (offset, limit) => savedId
          ? GetAnalysis({ id: data.id, sheet: data.sheet, version: data.version, analysisId: savedId, offset, limit })
          : RunAnalysis({ id: data.id, sheet: data.sheet, version: data.version, spec: snapshotSpec, offset, limit }),
        {
          limit: analysisLimit,
          isCancelled: () => ticket !== forecastRequest || stale || current?.data.previewHash !== data.previewHash ||
            current?.data.version !== data.version || current?.page.resultIndex !== undefined,
          onOperation: op => {
            if (ticket === forecastRequest) forecastOp = op
          },
          onProgress: (loaded, total) => {
            if (ticket === forecastRequest && forecastState?.loading) {
              forecastState = { ...forecastState, loaded, total }
            }
          },
        },
      )
      if (!rows || ticket !== forecastRequest || stale || current?.data.previewHash !== data.previewHash ||
        current?.data.version !== data.version || current?.page.resultIndex !== undefined) return
      forecastState = {
        hash: data.previewHash,
        version: data.version,
        rows,
        loading: false,
        loaded: rows.length,
        total: data.total,
        error: '',
      }
    } catch (cause) {
      if (ticket === forecastRequest && !stale && current?.data.previewHash === data.previewHash &&
        current?.data.version === data.version && current?.page.resultIndex === undefined) {
        forecastState = { ...base, loading: false, error: errorMessage(cause) }
      }
    } finally {
      if (ticket === forecastRequest) forecastOp = undefined
    }
  }

  function stopForecast() {
    if (!forecastState?.loading) return
    forecastRequest++
    void forecastOp?.cancel?.()
    forecastOp = undefined
    forecastState = { ...forecastState, loading: false, error: 'Forecast loading stopped.' }
  }

  function retryForecast() {
    if (!current || current.data.spec.method !== 'forecast' || current.page.resultIndex !== undefined || stale || busy) return
    void loadForecast(current.data, pristine ? initial?.id : undefined)
  }

  $effect(() => {
    const target = current
    if (busy || !target || target.page.resultIndex !== undefined || target.data.spec.method !== 'forecast') {
      cancelForecast(false)
      return
    }
    const prev = untrack(() => forecastState)
    if (prev && prev.hash === target.data.previewHash && prev.version === target.data.version) {
      return
    }
    if (target.data.offset === 0 && (target.data.results?.length ?? 0) === target.data.total) {
      try {
        const rows = mergeForecastPage(target.data, target.data, [])
        forecastState = {
          hash: target.data.previewHash,
          version: target.data.version,
          rows,
          loading: false,
          loaded: rows.length,
          total: target.data.total,
          error: '',
        }
        return
      } catch (cause) {
        forecastState = {
          hash: target.data.previewHash,
          version: target.data.version,
          loading: false,
          loaded: 0,
          total: target.data.total,
          error: errorMessage(cause),
        }
        return
      }
    }
    void loadForecast(target.data, pristine ? initial?.id : undefined)
  })

  function reset(value?: AnalysisSpec) {
    cancel()
    response = undefined
    error = ''
    initial = value
    draft = fields(value)
  }

  async function preview(page: AnalysisPage = { offset: 0 }, more = false) {
    if (busy || stale || readonly || problem || (more && !current)) return
    cancelVisual(!more)
    cancelForecast(!more)
    const ticket = ++request
    const requested = key
    const savedId = pristine ? initial?.id : undefined
    const hash = more ? current?.data.previewHash : undefined
    busy = true
    error = ''
    if (!more) response = undefined
    try {
      if (!await save()) throw new Error(saveError || 'Save this sheet before previewing.')
      await tick()
      if (ticket !== request || requested !== key || stale || ctl.editing) return
      const target = { id: documentId, sheet: sheet.name, version, limit: analysisLimit, ...page }
      operation = savedId ? GetAnalysis({ ...target, analysisId: savedId }) : RunAnalysis({ ...target, spec: $state.snapshot(spec) })
      const data = await operation
      if (ticket !== request || requested !== key || stale) return
      validatePage(data, { ...target, version, key: requested, hash })
      response = { data, key: requested, page }
      busy = false
      await tick()
      if (ticket === request) {
        results?.focus({ preventScroll: true })
        results?.scrollIntoView({ block: 'start' })
      }
    } catch (cause) {
      if (ticket === request) {
        cancelVisual(true)
        cancelForecast(true)
        response = undefined
        errorKey = requested
        error = errorMessage(cause)
      }
    } finally {
      if (ticket === request) {
        busy = false
        operation = undefined
      }
    }
  }

  function apply(remove = false) {
    if (readonly || busy || stale || (remove ? !initial : !current || atLimit || problem)) return
    const next = remove ? undefined : current?.data.spec
    if (ctl.change(wb => changeAnalysis(sheetsOf(wb)[index], initial, next))) ondone()
    else {
      response = undefined
      errorKey = key
      error = 'The recipe changed. Reopen the analysis to refresh it.'
    }
  }

  function jump(row: number) {
    if (!current || busy || !current.data.sourceRows?.includes(row)) return
    const range = parseRange(current.data.spec.range)
    if (!range) return
    if (ctl.hiddenRows.has(row - 1)) ctl.toggleFilter()
    ctl.showSheet(index, { start: { ...range.start, row: row - 1 }, end: { ...range.end, row: row - 1 } })
    ondone()
  }
</script>

<div class="analysis">
  <div class="editor">
    <label><span>Recipe on <bdi>{sheet.name}</bdi></span>
      <Select aria-label="Recipe" value={initial?.id ?? ''} onchange={e => reset(recipes.find(s => s.id === e.currentTarget.value))}>
        <option value="">New analysis</option>
        {#each recipes as item, i}
          {@const fieldList = item.values?.length ? item.values.join(', ') : [item.survival?.time, item.survival?.event].filter(Boolean).join(', ')}
          <option value={item.id}>{i + 1} · {supported(item) ? methods[item.method as keyof typeof methods] : 'Unsupported'} · {item.range} · {fieldList}</option>
        {/each}
      </Select>
    </label>
    {#if readonly}
      <p role="alert">This recipe requires a newer version of Edzet. It is read-only.</p>
    {:else}
      {#key draft.id}
        <AnalysisFields {ctl} bind:draft />
      {/key}
    {/if}
  </div>
  <div class="results" tabindex="-1" bind:this={results}>
    {#if stale}
      <p role="alert">The sheet changed or is locked. Reopen the analysis when editing is available.</p>
    {:else if readonly}
      <p data-selectable>{initial?.method} · {initial?.range}</p>
    {:else if busy}
      <p role="status">Calculating on this device…</p>
      <Button variant="ghost" size="sm" onclick={cancel}>Stop</Button>
    {:else if current}
      <AnalysisResults result={current.data} page={current.page} {ctl}
        visual={activeVisual} onvisualgroup={selectVisualGroup} onvisualstop={stopVisual} onvisualretry={retryVisual}
        forecast={activeForecast} onforecaststop={stopForecast} onforecastretry={retryForecast}
        onpage={p => preview(p, true)} onjump={jump} />
    {:else}
      <h3>{initial ? 'Refresh results' : 'Preview results'}</h3>
      <p>Preview saves pending sheet edits and calculates locally. Saving the recipe keeps the settings on this sheet. Results are recalculated when you run it again.</p>
      <p>All rows in the range are included, even when hidden by a filter.</p>
    {/if}
  </div>
</div>
<div class="toolbar">
  {#if initial && !readonly}<Button variant="danger" class="ghost" disabled={stale || busy} onclick={() => apply(true)}>Delete recipe</Button>{/if}
  {#if !readonly}
    {#if !stale && !busy && (problem || (errorKey === key && error) || atLimit)}
      <span role="alert">{problem || (errorKey === key && error) || 'This sheet has 64 recipes. Edit or delete one to save another.'}</span>
    {/if}
    <Button variant="ghost" onclick={() => reset(initial)}>Reset</Button>
    <Button variant={current ? 'secondary' : 'primary'} disabled={!!problem || stale || busy} onclick={() => preview()}>{pristine ? 'Rerun' : 'Preview'}</Button>
    <Button variant={current ? 'primary' : 'secondary'} disabled={!current || busy || atLimit || !!problem} onclick={() => apply()}>{initial ? 'Save changes' : 'Save recipe'}</Button>
  {/if}
</div>

<style>
  .analysis { display: grid; grid-template-columns: minmax(0, 273px) minmax(0, 1fr); gap: 20px; align-items: start; padding-block-end: 18px; }
  .editor { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
  label { color: var(--muted); font-size: var(--fs-12); overflow-wrap: anywhere; }
  label :global(select) { inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); margin-block-start: 5px; }
  .results { padding: 14px; border-radius: var(--r-card); background: var(--paper); border: 1px solid var(--line); overflow-wrap: anywhere; min-inline-size: 0; }
  h3 { margin: 0; font-size: var(--fs-14); }
  p { margin: 6px 0; font-size: var(--fs-13); color: var(--muted); line-height: 1.5; }
  [role="alert"] { color: var(--warning); font-size: var(--fs-12); }
  .toolbar span { flex: 1 1 12rem; overflow-wrap: anywhere; max-block-size: 5rem; overflow: auto; }
  @media (min-width: 821px) { .results { position: sticky; inset-block-start: 0; } }
  .toolbar:empty { display: none; }
  .toolbar :global(.danger) { margin-inline-end: auto; }
  .results :global(button:focus-visible), .toolbar :global(button:focus-visible) { text-decoration: underline; }
  @media (max-width: 820px) { .analysis { grid-template-columns: minmax(0, 1fr); } }
</style>
