<script lang="ts">
  import { Checkbox, IconButton, Input, Select } from '../ui'
  import type { Snippet } from 'svelte'
  import { X } from '@lucide/svelte'
  import type { AnalysisSpec } from './analysis'
  import {
    CLASSIFY_MAX_FOLDS,
    CLASSIFY_MAX_P,
    CLASSIFY_MIN_FOLDS,
    clusterDistances,
    clusterLinkages,
    COX_MAX_P,
    getMultivariateTaskMeta,
    getSurvivalTaskMeta,
    HCLUST_MAX_N,
    HCLUST_MAX_P,
    KMEANS_MAX_K,
    KMEANS_MAX_P,
    KMEANS_MAX_RESTARTS,
    KMEANS_MIN_K,
    KMEANS_MIN_RESTARTS,
    MIXED_MAX_PREDICTORS,
    mixedEstimators,
    MULTIVARIATE_TASK_LIST,
    PCA_MAX_P,
    SURVIVAL_TASK_LIST,
    survivalTies,
    type ClusterDistance,
    type ClusterLinkage,
    type MixedEstimator,
    type MultivariateTask,
    type SurvivalTask,
    type SurvivalTies,
  } from './analysisSpecialist'

  let {
    method,
    values = $bindable(),
    groups = $bindable(),
    multivariate = $bindable(),
    survival = $bindable(),
    mixed = $bindable(),
    fields,
    assigned,
    label,
    options,
  }: {
    method: 'multivariate' | 'survival' | 'mixed'
    values: AnalysisSpec['values']
    groups: AnalysisSpec['groups']
    multivariate: NonNullable<AnalysisSpec['multivariate']>
    survival: NonNullable<AnalysisSpec['survival']>
    mixed: NonNullable<AnalysisSpec['mixed']>
    fields: readonly string[]
    assigned: readonly string[]
    label: (field: string) => string
    options: Snippet<[current?: string, distinct?: boolean]>
  } = $props()

  const mvTask = $derived((multivariate.task || 'pca') as MultivariateTask)
  const mvMeta = $derived(getMultivariateTaskMeta(mvTask))
  const survTask = $derived((survival.task || 'kaplan_meier') as SurvivalTask)
  const survMeta = $derived(getSurvivalTaskMeta(survTask))

  const mvMaxFeatures = $derived(
    mvTask === 'pca' ? PCA_MAX_P : mvTask === 'kmeans' ? KMEANS_MAX_P : mvTask === 'hclust' ? HCLUST_MAX_P : CLASSIFY_MAX_P,
  )

  const classifyOutcome = $derived(values?.[0] ?? '')
  const classifyPredictors = $derived((values ?? []).slice(1))
  const mixedOutcome = $derived(values?.[0] ?? '')
  const mixedPredictors = $derived((values ?? []).slice(1))
  const mixedGroup = $derived(groups?.[0] || mixed.group || '')
  const kmStratum = $derived(groups?.[0] ?? '')

  function changeMvTask(nextTask: MultivariateTask) {
    multivariate.task = nextTask
    if (nextTask === 'pca') {
      multivariate.components = 0
      multivariate.groupFold = ''
      multivariate.positiveLabel = ''
    } else if (nextTask === 'kmeans') {
      multivariate.distance = 'euclidean'
      if (!multivariate.clusters) multivariate.clusters = 3
      if (!multivariate.restarts) multivariate.restarts = 10
      if (!multivariate.seed) multivariate.seed = 1
      multivariate.groupFold = ''
      multivariate.positiveLabel = ''
    } else if (nextTask === 'hclust') {
      if (!multivariate.clusters) multivariate.clusters = 3
      if (!multivariate.distance) multivariate.distance = 'euclidean'
      if (!multivariate.linkage) multivariate.linkage = 'average'
      if (multivariate.linkage === 'ward') multivariate.distance = 'euclidean'
      multivariate.groupFold = ''
      multivariate.positiveLabel = ''
    } else if (nextTask === 'classify') {
      if (!multivariate.folds) multivariate.folds = 5
      if (!multivariate.seed) multivariate.seed = 1
      if ((values?.length ?? 0) > CLASSIFY_MAX_P + 1) {
        values = values!.slice(0, CLASSIFY_MAX_P + 1)
      }
    }
  }

  function changeLinkage(next: ClusterLinkage) {
    multivariate.linkage = next
    if (next === 'ward') multivariate.distance = 'euclidean'
  }

  function changeSurvTask(nextTask: SurvivalTask) {
    survival.task = nextTask
    if (nextTask === 'kaplan_meier') {
      values = []
      if ((groups?.length ?? 0) > 1) groups = groups!.slice(0, 1)
    } else {
      groups = []
      if (!survival.ties) survival.ties = 'efron'
      // Remove time/event from covariates if they were present in values.
      values = (values ?? []).filter(f => f && f !== survival.time && f !== survival.event).slice(0, COX_MAX_P)
    }
  }

  // Capture changes on add-only choices so Select records the reset value.
  function addValue(select: HTMLSelectElement, maxLen: number) {
    if (select.value && (values?.length ?? 0) < maxLen) {
      values = [...(values ?? []), select.value]
    }
    select.value = ''
  }

  function removeValue(idx: number) {
    values = (values ?? []).filter((_, i) => i !== idx)
  }

  function setOutcomeThenPredictors(outcome: string) {
    const preds = (values ?? []).slice(1).filter(f => f && f !== outcome)
    values = outcome ? [outcome, ...preds] : preds
  }

  function addPredictor(select: HTMLSelectElement, maxPreds: number) {
    const field = select.value
    select.value = ''
    if (!field) return
    const outcome = values?.[0] ?? ''
    if (!outcome) return
    const preds = (values ?? []).slice(1)
    if (preds.length < maxPreds) {
      values = [outcome, ...preds, field]
    }
  }

  function removePredictor(predIndex: number) {
    const outcome = values?.[0] ?? ''
    const preds = (values ?? []).slice(1).filter((_, i) => i !== predIndex)
    values = outcome ? [outcome, ...preds] : preds
  }

  function setMixedGroup(field: string) {
    groups = field ? [field] : []
    mixed.group = field
  }

  function setKmStratum(field: string) {
    groups = field ? [field] : []
  }

  function setIntField(raw: string, assign: (val: number) => void, fallback = 0) {
    if (!raw.trim()) {
      assign(fallback)
      return
    }
    const parsed = Math.trunc(Number(raw))
    assign(Number.isFinite(parsed) ? parsed : fallback)
  }
</script>

<div class="specialist-fields">
  {#if method === 'multivariate'}
    <label>
      Multivariate task
      <Select aria-label="Multivariate task" value={mvTask} onchange={e => changeMvTask(e.currentTarget.value as MultivariateTask)}>
        {#each MULTIVARIATE_TASK_LIST as item (item.id)}
          <option value={item.id}>{item.label}</option>
        {/each}
      </Select>
    </label>
    <p class="desc">{mvMeta.description}</p>

    {#if mvTask === 'classify'}
      <label>
        Binary outcome
        <Select aria-label="Binary outcome" value={classifyOutcome} onchange={e => setOutcomeThenPredictors(e.currentTarget.value)}>
          <option value="" disabled>Choose outcome column…</option>
          {@render options(classifyOutcome)}
        </Select>
      </label>

      <div class="role">
        <label>
          Predictors (1–{CLASSIFY_MAX_P})
          <Select
            aria-label="Predictors"
            disabled={!classifyOutcome || classifyPredictors.length >= CLASSIFY_MAX_P}
            onchangecapture={e => addPredictor(e.currentTarget, CLASSIFY_MAX_P)}
          >
            <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add predictor…'}</option>
            {@render options()}
          </Select>
        </label>
        {#each classifyPredictors as field, i (field)}
          <div class="chosen">
            <span dir="auto">{label(field)}</span>
            <IconButton title={'Remove ' + field} label={'Remove ' + field + ' from predictors'} onclick={() => removePredictor(i)}>
              <X size={13} strokeWidth={1.75} />
            </IconButton>
          </div>
        {/each}
      </div>

      <label>
        Group-fold column (optional)
        <Select aria-label="Group-fold column" value={multivariate.groupFold ?? ''} onchange={e => { multivariate.groupFold = e.currentTarget.value }}>
          <option value="">None (stratified K-fold)</option>
          {@render options(multivariate.groupFold ?? '')}
        </Select>
      </label>

      <label>
        Positive class label (optional)
        <Input
          dir="auto"
          type="text"
          maxlength={256}
          placeholder="Auto (e.g. 1 / true)"
          aria-label="Positive class label"
          value={multivariate.positiveLabel ?? ''}
          oninput={e => { multivariate.positiveLabel = e.currentTarget.value }}
        />
      </label>

      <div class="pair">
        <label>
          CV folds ({CLASSIFY_MIN_FOLDS}–{CLASSIFY_MAX_FOLDS})
          <Input
            dir="ltr"
            type="number"
            min={CLASSIFY_MIN_FOLDS}
            max={CLASSIFY_MAX_FOLDS}
            step="1"
            aria-label="Cross-validation folds"
            value={multivariate.folds ?? 5}
            oninput={e => setIntField(e.currentTarget.value, v => { multivariate.folds = v }, 5)}
          />
        </label>
        <label>
          Seed
          <Input
            dir="ltr"
            type="number"
            min="1"
            step="1"
            aria-label="Random seed"
            value={multivariate.seed ?? 1}
            oninput={e => setIntField(e.currentTarget.value, v => { multivariate.seed = v }, 1)}
          />
        </label>
      </div>
    {:else}
      <div class="role">
        <label>
          Numeric features ({mvTask === 'pca' ? '2' : '1'}–{mvMaxFeatures})
          <Select
            aria-label="Numeric features"
            disabled={(values?.length ?? 0) >= mvMaxFeatures}
            onchangecapture={e => addValue(e.currentTarget, mvMaxFeatures)}
          >
            <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add feature…'}</option>
            {@render options()}
          </Select>
        </label>
        {#each values ?? [] as field, i (field)}
          <div class="chosen">
            <span dir="auto">{label(field)}</span>
            <IconButton title={'Remove ' + field} label={'Remove ' + field + ' from features'} onclick={() => removeValue(i)}>
              <X size={13} strokeWidth={1.75} />
            </IconButton>
          </div>
        {/each}
      </div>

      {#if mvTask === 'pca'}
        <label>
          Components (blank = all)
          <Input
            dir="ltr"
            type="number"
            min="1"
            max={Math.max(1, values?.length ?? PCA_MAX_P)}
            step="1"
            placeholder={values?.length ? `All (${values.length})` : 'All'}
            aria-label="Principal components"
            value={multivariate.components || ''}
            oninput={e => setIntField(e.currentTarget.value, v => { multivariate.components = v }, 0)}
          />
        </label>
      {:else if mvTask === 'kmeans'}
        <div class="pair">
          <label>
            Clusters (k)
            <Input
              dir="ltr"
              type="number"
              min={KMEANS_MIN_K}
              max={KMEANS_MAX_K}
              step="1"
              aria-label="Clusters"
              value={multivariate.clusters ?? 3}
              oninput={e => setIntField(e.currentTarget.value, v => { multivariate.clusters = v }, 3)}
            />
          </label>
          <label>
            Restarts ({KMEANS_MIN_RESTARTS}–{KMEANS_MAX_RESTARTS})
            <Input
              dir="ltr"
              type="number"
              min={KMEANS_MIN_RESTARTS}
              max={KMEANS_MAX_RESTARTS}
              step="1"
              aria-label="Restarts"
              value={multivariate.restarts ?? 10}
              oninput={e => setIntField(e.currentTarget.value, v => { multivariate.restarts = v }, 10)}
            />
          </label>
        </div>
        <label>
          Seed
          <Input
            dir="ltr"
            type="number"
            min="1"
            step="1"
            aria-label="Random seed"
            value={multivariate.seed ?? 1}
            oninput={e => setIntField(e.currentTarget.value, v => { multivariate.seed = v }, 1)}
          />
        </label>
      {:else if mvTask === 'hclust'}
        <div class="pair">
          <label>
            Clusters (k)
            <Input
              dir="ltr"
              type="number"
              min={KMEANS_MIN_K}
              max={KMEANS_MAX_K}
              step="1"
              aria-label="Clusters"
              value={multivariate.clusters ?? 3}
              oninput={e => setIntField(e.currentTarget.value, v => { multivariate.clusters = v }, 3)}
            />
          </label>
          <label>
            Linkage
            <Select
              aria-label="Linkage"
              value={multivariate.linkage || 'average'}
              onchange={e => changeLinkage(e.currentTarget.value as ClusterLinkage)}
            >
              {#each Object.entries(clusterLinkages) as [key, name] (key)}
                <option value={key}>{name}</option>
              {/each}
            </Select>
          </label>
        </div>
        <label>
          Distance metric
          <Select
            aria-label="Distance metric"
            value={multivariate.distance || 'euclidean'}
            disabled={multivariate.linkage === 'ward'}
            onchange={e => { multivariate.distance = e.currentTarget.value as ClusterDistance }}
          >
            {#each Object.entries(clusterDistances) as [key, name] (key)}
              <option value={key}>{name}</option>
            {/each}
          </Select>
        </label>
        <p class="hint">Agglomerative clustering supports up to {HCLUST_MAX_N.toLocaleString('en-US')} complete rows. Ward.D2 requires Euclidean distance.</p>
      {/if}
    {/if}

    <div class="checks">
      <label class="choice">
        <Checkbox
          checked={multivariate.center ?? true}
          onchange={e => { multivariate.center = e.currentTarget.checked }}
        />
        Center features{mvTask === 'classify' ? ' (inside each fold)' : ''}
      </label>
      <label class="choice">
        <Checkbox
          checked={!!multivariate.scale}
          onchange={e => { multivariate.scale = e.currentTarget.checked }}
        />
        Scale to unit SD{mvTask === 'classify' ? ' (inside each fold)' : ''}
      </label>
    </div>

  {:else if method === 'survival'}
    <label>
      Survival model
      <Select aria-label="Survival model" value={survTask} onchange={e => changeSurvTask(e.currentTarget.value as SurvivalTask)}>
        {#each SURVIVAL_TASK_LIST as item (item.id)}
          <option value={item.id}>{item.label}</option>
        {/each}
      </Select>
    </label>
    <p class="desc">{survMeta.description}</p>

    <label>
      Time column (t ≥ 0)
      <Select aria-label="Time column" value={survival.time || ''} onchange={e => { survival.time = e.currentTarget.value }}>
        <option value="" disabled>Choose time column…</option>
        {@render options(survival.time || '')}
      </Select>
    </label>

    <label>
      Event indicator (0 = censored, 1 = event)
      <Select aria-label="Event column" value={survival.event || ''} onchange={e => { survival.event = e.currentTarget.value }}>
        <option value="" disabled>Choose event column…</option>
        {@render options(survival.event || '')}
      </Select>
    </label>

    {#if survTask === 'kaplan_meier'}
      <label>
        Stratum / group (optional)
        <Select aria-label="Stratum column" value={kmStratum} onchange={e => setKmStratum(e.currentTarget.value)}>
          <option value="">None (single cohort)</option>
          {@render options(kmStratum)}
        </Select>
      </label>
    {:else}
      <div class="role">
        <label>
          Covariates (1–{COX_MAX_P})
          <Select
            aria-label="Covariates"
            disabled={(values?.length ?? 0) >= COX_MAX_P}
            onchangecapture={e => addValue(e.currentTarget, COX_MAX_P)}
          >
            <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add covariate…'}</option>
            {@render options()}
          </Select>
        </label>
        {#each values ?? [] as field, i (field)}
          <div class="chosen">
            <span dir="auto">{label(field)}</span>
            <IconButton title={'Remove ' + field} label={'Remove ' + field + ' from covariates'} onclick={() => removeValue(i)}>
              <X size={13} strokeWidth={1.75} />
            </IconButton>
          </div>
        {/each}
      </div>

      <label>
        Tie handling
        <Select
          aria-label="Tie handling"
          value={survival.ties || 'efron'}
          onchange={e => { survival.ties = e.currentTarget.value as SurvivalTies }}
        >
          {#each Object.entries(survivalTies) as [key, name] (key)}
            <option value={key}>{name}</option>
          {/each}
        </Select>
      </label>
    {/if}

    <label>
      Time origin (optional)
      <Input
        dir="auto"
        type="text"
        maxlength={256}
        placeholder="e.g. Days since enrollment"
        aria-label="Time origin"
        value={survival.timeOrigin ?? ''}
        oninput={e => { survival.timeOrigin = e.currentTarget.value }}
      />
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
        bind:value={survival.alpha}
      />
    </label>
    <p class="hint">Time must be nonnegative numeric; event must be strictly 0 (censored) or 1 (event).</p>

  {:else}
    <p class="desc">Random-intercept linear mixed model with REML/ML variance components, Satterthwaite df, BLUPs, and singular-fit checks.</p>

    <label>
      Outcome (y)
      <Select aria-label="Outcome" value={mixedOutcome} onchange={e => setOutcomeThenPredictors(e.currentTarget.value)}>
        <option value="" disabled>Choose outcome column…</option>
        {@render options(mixedOutcome)}
      </Select>
    </label>

    <label>
      Clustering group (random intercept)
      <Select aria-label="Clustering group" value={mixedGroup} onchange={e => setMixedGroup(e.currentTarget.value)}>
        <option value="" disabled>Choose group column…</option>
        {@render options(mixedGroup)}
      </Select>
    </label>

    <div class="role">
      <label>
        Fixed predictors (0–{MIXED_MAX_PREDICTORS}, optional)
        <Select
          aria-label="Fixed predictors"
          disabled={!mixedOutcome || mixedPredictors.length >= MIXED_MAX_PREDICTORS}
          onchangecapture={e => addPredictor(e.currentTarget, MIXED_MAX_PREDICTORS)}
        >
          <option value="">{fields.every(f => assigned.includes(f)) ? 'No unused fields' : 'Add predictor…'}</option>
          {@render options()}
        </Select>
      </label>
      {#each mixedPredictors as field, i (field)}
        <div class="chosen">
          <span dir="auto">{label(field)}</span>
          <IconButton title={'Remove ' + field} label={'Remove ' + field + ' from fixed predictors'} onclick={() => removePredictor(i)}>
            <X size={13} strokeWidth={1.75} />
          </IconButton>
        </div>
      {/each}
    </div>

    <div class="pair-wide">
      <label>
        Estimator
        <Select
          aria-label="Estimator"
          value={mixed.estimator || 'reml'}
          onchange={e => { mixed.estimator = e.currentTarget.value as MixedEstimator }}
        >
          {#each Object.entries(mixedEstimators) as [key, name] (key)}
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
          bind:value={mixed.alpha}
        />
      </label>
    </div>
    <p class="hint">Requires ≥ 2 groups and repeated observations in at least one group. Use ML to compare AIC/BIC across models with different fixed effects.</p>
  {/if}
</div>

<style>
  .specialist-fields, .role, label { display: grid; min-inline-size: 0; gap: 5px; }
  .specialist-fields { gap: 10px; }
  label, p { color: var(--muted); font-size: var(--fs-12); }
  p { margin: 0; line-height: 1.45; }
  .desc { color: var(--ink); }
  .hint { font-size: var(--fs-11); color: var(--muted); }
  label :global(input:not([type="checkbox"])), label :global(select) { inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control); border-color: var(--bezel); }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px; align-items: end; }
  .pair-wide { display: grid; grid-template-columns: minmax(0, 1.8fr) minmax(0, 1fr); gap: 6px; align-items: end; }
  .chosen { display: flex; gap: 6px; align-items: center; padding-inline: 7px 2px; min-inline-size: 0; border-radius: var(--r-control); background: var(--surface); font-size: var(--fs-12); color: var(--ink); }
  .chosen span { flex: 1; overflow-wrap: anywhere; }
  .checks { display: grid; gap: 6px; }
  .choice { display: flex; align-items: center; gap: 6px; color: var(--ink); font-size: var(--fs-12); }
  .choice :global(input) { inline-size: auto; min-block-size: 0; }
  .specialist-fields :global(button:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }
</style>
