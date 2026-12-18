import type { AnalysisSpec, ForecastOptions, Sheet } from '../../../bindings/edzet/internal/spreadsheets/models'
import type { AnalysisResult } from '../../../bindings/edzet/internal/app/models'
import {
  getInferenceTestMeta,
  INFERENCE_MAX_RESAMPLES,
  INFERENCE_MIN_RESAMPLES,
  inferenceAdjustments,
  inferenceAlternatives,
  inferenceTests,
  isInferenceTest,
  normalizeInferenceOptions,
} from './analysisInference'
import {
  isClusterDistance,
  isClusterLinkage,
  isMixedEstimator,
  isMultivariateTask,
  isSurvivalTask,
  isSurvivalTies,
  mixedProblem,
  multivariateProblem,
  normalizeMixedOptions,
  normalizeMultivariateOptions,
  normalizeSurvivalOptions,
  survivalProblem,
} from './analysisSpecialist'
import { columnIndex, columnName, parseRange, rangeCols, rangeRef, rangeRows, type Range } from './refs'

export type { AnalysisResult, AnalysisSpec }
export const maxRecipes = 64
export const methods = {
  summary: 'Summary',
  correlation: 'Correlation',
  regression: 'Linear regression',
  model: 'Multiple regression',
  forecast: 'Forecast',
  hypothesis: 'Hypothesis testing',
  multivariate: 'Multivariate & ML',
  survival: 'Survival analysis',
  mixed: 'Mixed effects (LMM)',
  crosstab: 'Cross tabulation',
  pivot: 'Pivot table',
}
export const families = { linear: 'Linear', binomial: 'Binomial (logit)', poisson: 'Poisson (log)' }
export const forecastModels = { naive: 'Naïve', seasonalNaive: 'Seasonal naïve', smoothing: 'Simple smoothing', arima: 'ARIMA' }
export const forecastGrains = { hour: 'Hour', day: 'Day', week: 'Week (Monday)', month: 'Month', quarter: 'Quarter', year: 'Year' }
export const forecastDuplicates = { reject: 'Reject', mean: 'Mean', sum: 'Sum' }
export const forecastGaps = { reject: 'Reject', carry: 'Carry forward' }
export const measures = { sum: 'Sum', count: 'Count', mean: 'Mean', min: 'Minimum', max: 'Maximum' }
const metrics: Record<string, string> = {
  forecast: 'Forecast',
  welch_t: 'Welch t-test', student_t: 'Student t-test', paired_t: 'Paired t-test',
  mann_whitney: 'Mann–Whitney U', wilcoxon_signed: 'Wilcoxon signed-rank',
  anova: 'One-way ANOVA', anova_contrast: 'ANOVA contrast (Welch)',
  chi_square: 'Chi-square', fisher_exact: 'Fisher exact',
  eigenvalue: 'Eigenvalue', withinSS: 'Within-cluster SS',
  rocAUC: 'ROC AUC', averagePrecision: 'Average precision',
  accuracy: 'Accuracy', precision: 'Precision', recall: 'Recall', f1: 'F1 score', brierScore: 'Brier score', foldAccuracy: 'Fold accuracy',
  medianSurvival: 'Median survival', hazardRatio: 'Hazard ratio',
  fixedEffect: 'Fixed effect', sigmaGroup: 'Group SD (σ_group)', sigmaResidual: 'Residual SD (σ_residual)', icc: 'ICC',
  coefficient: 'Coefficient', coefficientSE: 'Standard error', coefficientLower95: 'Lower 95%', coefficientUpper95: 'Upper 95%',
  rank: 'Rank', deviance: 'Deviance', dispersion: 'Dispersion', iterations: 'Iterations',
  rowTotal: 'Row total', columnTotal: 'Column total', grandTotal: 'Grand total',
  intercept: 'Intercept', interceptSE: 'Intercept standard error', interceptT: 'Intercept t', interceptP: 'Intercept p',
  interceptLogP: 'Intercept ln(p)', interceptLower95: 'Intercept lower 95%', interceptUpper95: 'Intercept upper 95%',
  slope: 'Slope', slopeSE: 'Slope standard error', slopeT: 'Slope t', slopeP: 'Slope p', slopeLogP: 'Slope ln(p)',
  slopeLower95: 'Slope lower 95%', slopeUpper95: 'Slope upper 95%', residualDF: 'Residual degrees of freedom',
  residualSE: 'Residual standard error', rSquared: 'R²', adjustedRSquared: 'Adjusted R²', fStatistic: 'F statistic', fP: 'F test p',
  ...measures, varianceSample: 'Sample variance', variancePopulation: 'Population variance',
  median: 'Median', mad: 'Scaled MAD', iqr: 'IQR', percentile: 'Percentile', missing: 'Missing',
  frequency: 'Total frequency', zeroWeight: 'Zero weight', covariance: 'Sample covariance',
  pearson: 'Pearson r', spearman: 'Spearman ρ', kendall: 'Kendall τ-b',
}

export function metricLabel(metric: string, method?: string) {
  if (method === 'model' && metric === 'pearson') return 'Pearson sum of squares'
  if (method === 'crosstab' && metric === 'frequency') return 'Frequency'
  return Object.hasOwn(metrics, metric) ? metrics[metric] : metric
}

const statuses: Record<string, string> = {
  rankDeficient: 'Constant X', insufficientDF: 'No residual degrees of freedom', constantOutcome: 'Constant Y',
  perfectFit: 'Perfect fit', leverageOne: 'Unit leverage',
  insufficient: 'Insufficient data', constant: 'Constant',
  notReached: 'Not reached', singular: 'Singular fit',
}

export function statusLabel(status: string) {
  return Object.hasOwn(statuses, status) ? statuses[status] : status.replaceAll('_', ' ')
}

export function supported(spec: AnalysisSpec) {
  return spec.schema === 1 && (!spec.engine || spec.engine === 'edzet-stats/1') && Object.hasOwn(methods, spec.method) &&
    (!spec.weightMeaning || spec.weightMeaning === 'frequency') && (!spec.quantileMethod || spec.quantileMethod === 'type7') &&
    (!spec.whiskerRule || spec.whiskerRule === '1.5iqr') &&
    (spec.method !== 'model' || !!spec.model && Object.hasOwn(families, spec.model.family)) &&
    (spec.method !== 'forecast' || !!spec.forecast &&
      Object.hasOwn(forecastModels, spec.forecast.model) &&
      Object.hasOwn(forecastGrains, spec.forecast.grain) &&
      Object.hasOwn(forecastDuplicates, spec.forecast.duplicates) &&
      Object.hasOwn(forecastGaps, spec.forecast.gaps)) &&
    (spec.method !== 'hypothesis' || !!spec.inference &&
      Object.hasOwn(inferenceTests, spec.inference.test) &&
      (!spec.inference.alternative || Object.hasOwn(inferenceAlternatives, spec.inference.alternative)) &&
      (!spec.inference.adjust || Object.hasOwn(inferenceAdjustments, spec.inference.adjust))) &&
    (spec.method !== 'multivariate' || !!spec.multivariate &&
      isMultivariateTask(spec.multivariate.task) &&
      (!spec.multivariate.distance || isClusterDistance(spec.multivariate.distance)) &&
      (!spec.multivariate.linkage || isClusterLinkage(spec.multivariate.linkage))) &&
    (spec.method !== 'survival' || !!spec.survival &&
      isSurvivalTask(spec.survival.task) &&
      (!spec.survival.ties || isSurvivalTies(spec.survival.ties))) &&
    (spec.method !== 'mixed' || (!spec.mixed || !spec.mixed.estimator || isMixedEstimator(spec.mixed.estimator)))
}

export function newRecipe(range: Range): AnalysisSpec {
  return { schema: 1, id: crypto.randomUUID(), method: 'summary', range: rangeRef(range), headers: 'auto',
    values: [columnName(range.end.col)], groups: [], quantile: 0.5 }
}

/** Keep method-specific controls when switching back, but never send them to a different analysis. */
export function analysisSpec(draft: AnalysisSpec): AnalysisSpec {
  const { schema, id, method, headers, groups, values, extra } = draft
  const range = parseRange(draft.range)
  const spec: AnalysisSpec = { schema, id, method, headers: headers || 'auto', groups, values, extra,
    range: range ? rangeRef(range) : draft.range }
  if (method === 'summary' || method === 'correlation' || method === 'crosstab') {
    spec.weight = draft.weight || undefined
    if (spec.weight) spec.weightMeaning = 'frequency'
    if (method === 'summary') {
      spec.quantile = draft.quantile ?? 0.5
      spec.quantileMethod = 'type7'
      spec.whiskerRule = '1.5iqr'
    }
  } else if (method === 'model' && draft.model) {
    spec.groups = []
    const { family, factors, interactions, offset } = draft.model
    spec.model = { family, factors: factors ?? {}, interactions: interactions ?? [], offset: offset || undefined }
  } else if (method === 'forecast') {
    spec.groups = []
    if (draft.forecast) {
      const f = draft.forecast
      const next: ForecastOptions = {
        model: f.model,
        grain: f.grain,
        duplicates: f.duplicates,
        gaps: f.gaps,
        horizon: f.horizon,
        origins: f.origins,
        step: f.step,
        lags: f.lags,
      }
      if (f.model === 'seasonalNaive') next.season = f.season
      else if (f.model === 'smoothing') next.alpha = f.alpha
      else if (f.model === 'arima') {
        next.p = f.p ?? 0
        next.d = f.d ?? 0
        next.q = f.q ?? 0
      }
      spec.forecast = next
    }
  } else if (method === 'hypothesis') {
    spec.inference = normalizeInferenceOptions(draft.inference, values?.length ?? 0, groups?.length ?? 0)
  } else if (method === 'multivariate') {
    spec.groups = []
    spec.multivariate = normalizeMultivariateOptions(draft.multivariate, values?.length ?? 0)
  } else if (method === 'survival') {
    const surv = normalizeSurvivalOptions(draft.survival)
    spec.survival = surv
    if (surv.task === 'cox') {
      spec.groups = []
    } else if (surv.task === 'kaplan_meier') {
      spec.groups = groups?.length ? [groups[0]] : []
      const matchesPair = values?.length === 2 && values[0] === surv.time && values[1] === surv.event
      spec.values = matchesPair ? values : []
    }
  } else if (method === 'mixed') {
    const groupCol = groups?.[0] || draft.mixed?.group || ''
    spec.groups = groupCol ? [groupCol] : []
    spec.mixed = normalizeMixedOptions(draft.mixed, spec.groups)
  } else if (method === 'pivot') {
    const fields = [...(groups ?? []), ...(draft.columns ?? [])]
    spec.dateBins = Object.fromEntries(Object.entries(draft.dateBins ?? {}).filter(([field, bin]) => fields.includes(field) && bin))
    spec.columns = draft.columns
    spec.measures = draft.measures ?? ['sum']
    spec.totals = draft.totals
    spec.showAs = draft.showAs || 'value'
    spec.top = draft.top || undefined
    spec.sort = draft.sort || 'source'
    spec.calculations = draft.calculations
  }
  return spec
}

export function analysisProblem(spec: AnalysisSpec) {
  const range = parseRange(spec.range)
  if (!range) return 'Enter one range on this sheet, such as A1:D20.'
  if (rangeRows(range) * rangeCols(range) > 100_000) return 'Choose a range with at most 100,000 cells.'
  if (spec.headers === 'first' && rangeRows(range) === 1) return 'Include data below the header.'
  if (spec.method === 'regression' && (spec.values?.length !== 2 || !spec.values.every(Boolean))) return 'Choose exactly one predictor X and one outcome Y.'
  if (spec.method === 'crosstab' && (spec.values?.length !== 2 || !spec.values.every(Boolean))) return 'Choose one row category and one column category.'
  if (spec.method === 'model') {
    const m = spec.model
    if (!m || !Object.hasOwn(families, m.family)) return 'Choose a model family.'
    if (!spec.values?.[0] || spec.values.length < 2 || spec.values.length > 16) return 'Choose an outcome and 1–15 predictors.'
    const predictors = spec.values.slice(1)
    for (const [field, label] of Object.entries(m.factors ?? {})) {
      if (!predictors.includes(field)) return 'Use only predictors as factors.'
      if (!label?.trim() || new TextEncoder().encode(label).length > 128) return 'Enter a reference label of 1–128 bytes for ' + field + '.'
    }
    const pairs = new Set<string>()
    for (const { left, right } of m.interactions ?? []) {
      const pair = [left, right].sort().join(':')
      if (left === right || !predictors.includes(left) || !predictors.includes(right) || pairs.has(pair)) return 'Choose unique interactions between distinct predictors.'
      pairs.add(pair)
    }
    if (pairs.size + spec.values.length > 64) return 'Reduce the model to at most 64 terms.'
  }
  if (spec.method === 'forecast') {
    const f = spec.forecast
    if (!f) return 'Configure forecast settings.'
    if (spec.values?.length !== 2 || !spec.values.every(Boolean)) return 'Choose exactly one time field and one outcome field.'
    if (spec.groups?.length || spec.weight) return 'Forecast does not support groups or weights.'
    if (!Object.hasOwn(forecastModels, f.model)) return 'Choose a forecast model.'
    if (!Object.hasOwn(forecastGrains, f.grain)) return 'Choose a calendar grain.'
    if (!Object.hasOwn(forecastDuplicates, f.duplicates)) return 'Choose a duplicate policy.'
    if (!Object.hasOwn(forecastGaps, f.gaps)) return 'Choose a gap policy.'
    if (!Number.isSafeInteger(f.horizon) || f.horizon < 1 || f.horizon > 365) return 'Choose a horizon of 1–365 periods.'
    if (!Number.isSafeInteger(f.origins) || f.origins < 1 || f.origins > 512) return 'Choose 1–512 validation origins.'
    if (!Number.isSafeInteger(f.step) || f.step < 1 || f.step > 100_000) return 'Choose a step of at least 1 period.'
    if (!Number.isSafeInteger(f.lags) || f.lags < 1 || f.lags > 256) return 'Choose 1–256 residual lags.'
    if (f.origins * f.horizon > 50_000 || f.horizon + (f.origins - 1) * f.step >= 100_000) {
      return 'Reduce validation windows to at most 50,000 pairs within 100,000 periods.'
    }
    if (f.model === 'seasonalNaive' && (!Number.isSafeInteger(f.season) || (f.season ?? 0) < 2 || (f.season ?? 0) > 50_000)) {
      return 'Choose a season length of 2–50,000 periods.'
    }
    if (f.model === 'smoothing' && !(typeof f.alpha === 'number' && Number.isFinite(f.alpha) && f.alpha > 0 && f.alpha <= 1)) {
      return 'Enter a smoothing alpha above 0 and at most 1.'
    }
    if (f.model === 'arima') {
      const p = f.p ?? 0, d = f.d ?? 0, q = f.q ?? 0
      if (![p, d, q].every(v => Number.isSafeInteger(v) && (v === 0 || v === 1))) {
        return 'Choose ARIMA orders p, d and q of 0 or 1.'
      }
    }
  }
  if (spec.method === 'hypothesis') {
    const inf = spec.inference
    if (!inf || !isInferenceTest(inf.test)) return 'Choose a hypothesis test.'
    if (spec.weight) return 'Hypothesis tests do not accept frequency weights.'
    const alt = inf.alternative || 'two.sided'
    if (!Object.hasOwn(inferenceAlternatives, alt)) return 'Choose a valid alternative hypothesis.'
    const meta = getInferenceTestMeta(inf.test)
    if (!meta.supportsOneSided && alt !== 'two.sided') {
      return `${meta.shortLabel} uses an upper-tail omnibus test; set alternative to two-sided.`
    }
    const alpha = inf.alpha ?? 0.05
    if (!(typeof alpha === 'number' && Number.isFinite(alpha) && alpha > 0 && alpha < 1)) {
      return 'Enter a significance level α strictly between 0 and 1.'
    }
    const adjust = inf.adjust || 'none'
    if (!Object.hasOwn(inferenceAdjustments, adjust)) return 'Choose a valid multiple-testing adjustment.'
    if (inf.pairId && !meta.supportsPairId) {
      return 'Pair ID is only supported for paired t-test and Wilcoxon signed-rank.'
    }
    if (inf.postHoc != null && !meta.supportsPostHoc) {
      return 'Post-hoc contrasts are only supported for one-way ANOVA.'
    }
    const resamples = inf.resamples ?? 0
    if (resamples !== 0 && (!Number.isSafeInteger(resamples) || resamples < INFERENCE_MIN_RESAMPLES || resamples > INFERENCE_MAX_RESAMPLES)) {
      return `Resamples must be 0 or an integer between ${INFERENCE_MIN_RESAMPLES} and ${INFERENCE_MAX_RESAMPLES}.`
    }
    if (resamples === 0 && (inf.seed ?? 0) !== 0) {
      return `Enter ${INFERENCE_MIN_RESAMPLES}–${INFERENCE_MAX_RESAMPLES} resamples to use a random seed.`
    }
    if ((inf.seed ?? 0) < 0 || !Number.isSafeInteger(inf.seed ?? 0)) {
      return 'Enter a nonnegative integer random seed.'
    }
    const gLen = spec.groups?.length ?? 0
    const vLen = spec.values?.length ?? 0
    if (!spec.values?.every(Boolean)) return 'Choose valid value columns.'
    if (inf.test === 'welch_t' || inf.test === 'student_t' || inf.test === 'mann_whitney') {
      const wide = gLen === 0 && vLen === 2
      const long = gLen === 1 && vLen >= 1 && vLen <= 16
      if (!wide && !long) {
        return `${meta.shortLabel} requires either 2 value columns (wide) or 1 group column and 1–16 value columns (long).`
      }
    } else if (inf.test === 'paired_t' || inf.test === 'wilcoxon_signed') {
      const wide = gLen === 0 && vLen === 2
      const long = gLen === 1 && vLen >= 1 && vLen <= 16 && !!inf.pairId
      if (!wide && !long) {
        return `${meta.shortLabel} requires either 2 matched value columns (wide) or 1 group column, 1–16 value columns, and a Pair ID column (long).`
      }
    } else if (inf.test === 'anova') {
      const long = gLen === 1 && vLen >= 1 && vLen <= 16
      const wide = gLen === 0 && vLen >= 2 && vLen <= 16
      if (!long && !wide) {
        return 'One-way ANOVA requires either 1 group column and 1–16 value columns (long) or 2–16 value columns (wide).'
      }
    } else if (inf.test === 'chi_square' || inf.test === 'fisher_exact') {
      if (vLen !== 2) {
        return `${meta.shortLabel} requires exactly 2 categorical columns.`
      }
      if (gLen > 4) {
        return `${meta.shortLabel} supports at most 4 stratification columns.`
      }
    }
  }
  if (spec.method === 'multivariate') {
    const msg = multivariateProblem(spec)
    if (msg) return msg
  }
  if (spec.method === 'survival') {
    const msg = survivalProblem(spec)
    if (msg) return msg
  }
  if (spec.method === 'mixed') {
    const msg = mixedProblem(spec)
    if (msg) return msg
  }
  if (!spec.values?.length && !(spec.method === 'survival' && spec.survival?.task === 'kaplan_meier')) return 'Choose a value field.'
  if (spec.method === 'correlation' && spec.values!.length < 2) return 'Choose at least two value fields.'
  const fields = [...(spec.values ?? []), ...(spec.groups ?? []), ...(spec.columns ?? []), ...(spec.weight ? [spec.weight] : [])]
  if (spec.model?.offset) fields.push(spec.model.offset)
  if (spec.inference?.pairId) fields.push(spec.inference.pairId)
  if (spec.multivariate?.groupFold) fields.push(spec.multivariate.groupFold)
  if (spec.survival) {
    const kmPair =
      spec.survival.task === 'kaplan_meier' &&
      spec.values?.length === 2 &&
      spec.values[0] === spec.survival.time &&
      spec.values[1] === spec.survival.event
    if (!kmPair) {
      if (spec.survival.time) fields.push(spec.survival.time)
      if (spec.survival.event) fields.push(spec.survival.event)
    }
  }
  if (spec.mixed?.group && !spec.groups?.includes(spec.mixed.group)) {
    fields.push(spec.mixed.group)
  }
  if (new Set(fields).size !== fields.length) return 'Assign each field to only one role.'
  for (const calc of spec.calculations ?? []) fields.push(calc.left, calc.right)
  for (const field of fields) {
    const col = columnIndex(field)
    if (col < range.start.col || col > range.end.col) return 'Choose a field in this range instead of ' + field + '.'
  }
  if (spec.method === 'summary' && !((spec.quantile ?? 0) > 0 && (spec.quantile ?? 0) <= 1)) return 'Enter a quantile above 0 and at most 1.'
  if (spec.method === 'pivot') {
    if (!spec.groups?.length && (spec.top || spec.sort !== 'source' || spec.showAs === 'running')) return 'Choose a row field for sorting, top groups or running totals.'
    if (!spec.measures?.length) return 'Choose at least one measure.'
    if (spec.showAs !== 'value' && spec.measures.some(m => m !== 'sum' && m !== 'count')) return 'Use sum or count for percentages and running totals.'
    if (spec.top != null && (!Number.isSafeInteger(spec.top) || spec.top < 1 || spec.top > 1023)) return 'Choose 1–1,023 top groups.'
    if (spec.calculations?.some(c => !c.name.trim())) return 'Name each calculated field.'
  }
  return ''
}

/** Called inside one controller transaction. Never recreate a missing edit or overwrite a newer recipe. */
export function changeAnalysis(sheet: Sheet, initial?: AnalysisSpec, next?: AnalysisSpec) {
  if ((!initial && !next) || (initial && !supported(initial)) || (next && !supported(next))) return false
  const recipes = sheet.analyses ?? []
  if (!initial && recipes.length >= maxRecipes) return false
  const index = recipes.findIndex(r => r.id === (initial ?? next)!.id)
  if (initial ? index < 0 || JSON.stringify(recipes[index]) !== JSON.stringify(initial) : index >= 0) return false
  if (next && initial && next.id !== initial.id) return false
  if (!next) recipes.splice(index, 1)
  else if (initial) recipes[index] = structuredClone(next)
  else recipes.push(structuredClone(next))
  sheet.analyses = recipes
  return true
}

/** Match the engine's omitted defaults across requests and saved workbook round trips. */
export function recipeKey(spec: AnalysisSpec) {
  const normalized = analysisSpec(spec)
  const { groups, values, columns, dateBins, calculations, totals, model, forecast, inference, multivariate, survival, mixed, extra: _extra, ...rest } = normalized
  const valList = values ?? []
  return JSON.stringify({
    ...rest,
    values: valList,
    model: model && [model.family, model.offset, Object.entries(model.factors ?? {}).sort(),
      model.interactions?.map(p => [p.left, p.right])],
    forecast: forecast && [forecast.model, forecast.grain, forecast.duplicates, forecast.gaps,
      forecast.horizon, forecast.origins, forecast.step, forecast.lags,
      forecast.model === 'seasonalNaive' ? forecast.season : undefined,
      forecast.model === 'smoothing' ? forecast.alpha : undefined,
      forecast.model === 'arima' ? [forecast.p ?? 0, forecast.d ?? 0, forecast.q ?? 0] : undefined],
    inference: inference && [inference.test, inference.alternative || 'two.sided', inference.adjust || 'none',
      inference.alpha || 0.05, inference.pairId || '', inference.test === 'anova' ? (inference.postHoc ?? true) : undefined,
      inference.resamples || 0, inference.resamples ? (inference.seed || 0) : 0],
    multivariate: multivariate && [
      multivariate.task,
      multivariate.center ?? true,
      !!multivariate.scale,
      multivariate.task === 'pca' ? (multivariate.components || valList.length) : undefined,
      multivariate.task === 'kmeans' || multivariate.task === 'hclust' ? (multivariate.clusters || 3) : undefined,
      multivariate.task === 'kmeans' || multivariate.task === 'hclust' ? (multivariate.distance || 'euclidean') : undefined,
      multivariate.task === 'hclust' ? (multivariate.linkage || 'average') : undefined,
      multivariate.task === 'kmeans' ? (multivariate.restarts || 10) : undefined,
      multivariate.task === 'kmeans' || multivariate.task === 'classify' ? (multivariate.seed || 1) : undefined,
      multivariate.task === 'classify' ? (multivariate.folds || 5) : undefined,
      multivariate.task === 'classify' ? (multivariate.groupFold || '') : undefined,
      multivariate.task === 'classify' ? (multivariate.positiveLabel || '') : undefined,
    ],
    survival: survival && [
      survival.task,
      survival.time || '',
      survival.event || '',
      survival.timeOrigin || '',
      survival.task === 'cox' ? (survival.ties || 'efron') : undefined,
      survival.alpha || 0.05,
    ],
    mixed: mixed && [
      mixed.estimator || 'reml',
      mixed.group || groups?.[0] || '',
      mixed.alpha || 0.05,
    ],
    groups: groups ?? [], columns: columns ?? [], totals: !!totals,
    dateBins: Object.entries(dateBins ?? {}).sort(), calculations: calculations?.map(c => [c.name, c.left, c.op, c.right]) ?? [],
  })
}

export type AnalysisPage = { offset: number; resultIndex?: number; sourceOffset?: number }
export const analysisLimit = 20
export function validatePage(result: AnalysisResult, expected: AnalysisPage & {
  id: string; sheet: string; version: number; key: string; hash?: string; limit?: number
}) {
  const { spec, profile, sourceCount = 0 } = result
  const limit = expected.limit ?? analysisLimit
  if (result.id !== expected.id || result.sheet !== expected.sheet || result.version !== expected.version ||
    !supported(spec) || recipeKey(spec) !== expected.key || !result.previewHash || !profile.fingerprint ||
    spec.sourceVersion !== result.version || spec.sourceHash !== profile.fingerprint ||
    (expected.hash && expected.hash !== result.previewHash)) {
    throw new Error('The analysis or source changed. Preview again.')
  }
  if (result.offset !== expected.offset || result.total < result.offset ||
    result.results?.length !== Math.min(limit, result.total - result.offset)) {
    throw new Error('The result page is incomplete. Preview again.')
  }
  if (spec.method === 'forecast') {
    if (!spec.forecast || result.total !== spec.forecast.horizon) {
      throw new Error('The forecast horizons are incomplete. Preview again.')
    }
    const rows = result.results ?? []
    for (let i = 0; i < rows.length; i++) {
      const row = rows[i]
      const h = row.forecast
      const horizon = result.offset + i + 1
      if (!h || h.horizon !== horizon || !h.time || row.estimate == null || !Number.isFinite(row.estimate) ||
        !Number.isFinite(h.naive) || !Number.isFinite(h.lower80) || !Number.isFinite(h.upper80) ||
        !Number.isFinite(h.lower95) || !Number.isFinite(h.upper95)) {
        throw new Error('The forecast horizons are out of order or incomplete. Preview again.')
      }
      if (horizon === 1 && (!Array.isArray(h.history) || !h.history.length || !Number.isSafeInteger(h.historyCount) || (h.historyCount ?? 0) < h.history.length)) {
        throw new Error('The forecast history is incomplete. Preview again.')
      }
    }
  }
  if (spec.method === 'hypothesis') {
    const rows = result.results ?? []
    for (const row of rows) {
      const inf = row.inference
      if (!inf || !isInferenceTest(inf.test) || !inf.statisticName) {
        throw new Error('The hypothesis test results are incomplete. Preview again.')
      }
      for (const num of [inf.effect, inf.se, inf.ciLower, inf.ciUpper, inf.statistic, inf.df1, inf.df2, inf.pValue, inf.logP, inf.adjustedP]) {
        if (num != null && !Number.isFinite(num)) {
          throw new Error('The hypothesis test results contain nonfinite values. Preview again.')
        }
      }
    }
  }
  if (spec.method === 'multivariate' && result.offset === 0) {
    const mv = result.results?.[0]?.multivariate
    if (!mv || mv.task !== spec.multivariate?.task || !Number.isSafeInteger(mv.observations) || mv.observations < 1 ||
      (mv.task === 'pca' && !mv.pca) ||
      ((mv.task === 'kmeans' || mv.task === 'hclust') && !mv.cluster) ||
      (mv.task === 'classify' && !mv.classify)) {
      throw new Error('The multivariate results are incomplete. Preview again.')
    }
  }
  if (spec.method === 'survival' && result.offset === 0) {
    const surv = result.results?.[0]?.survival
    if (!surv || surv.task !== spec.survival?.task || !Number.isSafeInteger(surv.observations) || surv.observations < 1 ||
      (surv.task === 'kaplan_meier' && !surv.strata?.length) ||
      (surv.task === 'cox' && !surv.cox)) {
      throw new Error('The survival analysis results are incomplete. Preview again.')
    }
  }
  if (spec.method === 'mixed' && result.offset === 0) {
    const mx = result.results?.[0]?.mixed
    if (!mx || !Number.isSafeInteger(mx.observations) || mx.observations < 1 || !Array.isArray(mx.fixedEffects) || !mx.fixedEffects.length) {
      throw new Error('The mixed effects results are incomplete. Preview again.')
    }
  }
  if (expected.resultIndex !== undefined) {
    const row = result.results[expected.resultIndex - result.offset]
    const sources = result.sourceRows ?? []
    const pairedLong =
      spec.method === 'hypothesis' &&
      (spec.inference?.test === 'paired_t' || spec.inference?.test === 'wilcoxon_signed') &&
      (spec.groups?.length ?? 0) === 1
    const mixedGroupMetric =
      spec.method === 'mixed' && (row?.metric === 'sigmaGroup' || row?.metric === 'icc')
    const countMatches = spec.method === 'forecast'
      ? Number.isSafeInteger(sourceCount) && sourceCount >= 1 && sourceCount <= profile.rows
      : pairedLong
        ? sourceCount === (row?.count ?? -1) * 2
        : mixedGroupMetric
          ? Number.isSafeInteger(sourceCount) && sourceCount >= (row?.count ?? 0) && sourceCount <= profile.rows
          : row?.count === sourceCount
    if (!row || !countMatches || sources.length !== Math.min(200, sourceCount - (expected.sourceOffset ?? 0)) ||
      sources.some(r => !Number.isSafeInteger(r) || r < profile.firstRow || r >= profile.firstRow + profile.rows)) {
      throw new Error('The source rows do not match this result. Preview again.')
    }
    if (spec.method === 'regression' || spec.method === 'model') {
      const diagnostics = result.diagnostics ?? []
      if (diagnostics.length !== sources.length || diagnostics.some((d, i) => d.row !== sources[i])) {
        throw new Error('The diagnostics do not match the source rows. Preview again.')
      }
    }
  }
}

export function numericFields(spec: AnalysisSpec) {
  const categorical =
    spec.method === 'crosstab' ||
    (spec.method === 'hypothesis' && (spec.inference?.test === 'chi_square' || spec.inference?.test === 'fisher_exact'))
  const rawValues =
    spec.method === 'multivariate' && spec.multivariate?.task === 'classify'
      ? (spec.values ?? []).slice(1)
      : (spec.values ?? [])
  const values = categorical ? [] : rawValues.filter(f => !Object.hasOwn(spec.model?.factors ?? {}, f))
  const survivalFields =
    spec.method === 'survival' && spec.survival
      ? [spec.survival.time, spec.survival.event].filter((f): f is string => !!f)
      : []
  return Array.from(new Set([...values, ...survivalFields, ...(spec.model?.offset ? [spec.model.offset] : []), ...(spec.weight ? [spec.weight] : []),
    ...(spec.calculations ?? []).flatMap(c => [c.left, c.right])]))
}

export function groupLabel(values: string[] | null | undefined, fields: string[] | null | undefined) {
  if (!values?.length) return 'Grand total'
  const path = values.map(v => v === 'empty:' ? '(Blank)' : v).join(' / ')
  return values.length < (fields?.length ?? 0) && values.at(-1) !== '(Other)' ? path + ' · Subtotal' : path
}
