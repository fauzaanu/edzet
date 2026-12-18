// Specialist statistics metadata, normalization, validation, formatting, and
// pure SVG layout builders mirroring:
//   - internal/spreadsheets/analysis_multivariate.go
//   - internal/spreadsheets/analysis_survival.go
//   - internal/spreadsheets/analysis_mixed.go
import type {
  AnalysisSpec,
  ClassifyResult,
  ClusterResult,
  CoxResult,
  DendrogramMerge,
  MixedOptions,
  MixedResult,
  MultivariateOptions,
  MultivariateResult,
  PCAResult,
  SurvivalOptions,
  SurvivalResult,
} from '../../../bindings/edzet/internal/spreadsheets/models'
import { numberText } from './formula'

export type {
  ClassifyResult,
  ClusterResult,
  CoxResult,
  MixedOptions,
  MixedResult,
  MultivariateOptions,
  MultivariateResult,
  PCAResult,
  SurvivalOptions,
  SurvivalResult,
}

export type MultivariateTask = 'pca' | 'kmeans' | 'hclust' | 'classify'
export type ClusterDistance = 'euclidean' | 'manhattan'
export type ClusterLinkage = 'average' | 'complete' | 'single' | 'ward'
export type SurvivalTask = 'kaplan_meier' | 'cox'
export type SurvivalTies = 'efron' | 'breslow'
export type MixedEstimator = 'reml' | 'ml'

export const PCA_MAX_P = 32
export const KMEANS_MAX_P = 32
export const KMEANS_MIN_K = 2
export const KMEANS_MAX_K = 20
export const KMEANS_MIN_RESTARTS = 1
export const KMEANS_MAX_RESTARTS = 50
export const HCLUST_MAX_N = 1024
export const HCLUST_MAX_P = 32
export const CLASSIFY_MAX_P = 16
export const CLASSIFY_MIN_FOLDS = 2
export const CLASSIFY_MAX_FOLDS = 10
export const COX_MAX_P = 16
export const MIXED_MAX_PREDICTORS = 16

export const multivariateTasks: Record<MultivariateTask, string> = {
  pca: 'PCA (Principal Components)',
  kmeans: 'K-Means clustering',
  hclust: 'Hierarchical clustering',
  classify: 'Binary logistic CV',
}

export const clusterDistances: Record<ClusterDistance, string> = {
  euclidean: 'Euclidean',
  manhattan: 'Manhattan',
}

export const clusterLinkages: Record<ClusterLinkage, string> = {
  average: 'Average (UPGMA)',
  complete: 'Complete',
  single: 'Single',
  ward: 'Ward.D2',
}

export const survivalTasks: Record<SurvivalTask, string> = {
  kaplan_meier: 'Kaplan–Meier + Log-Rank',
  cox: 'Cox proportional hazards',
}

export const survivalTies: Record<SurvivalTies, string> = {
  efron: 'Efron',
  breslow: 'Breslow',
}

export const mixedEstimators: Record<MixedEstimator, string> = {
  reml: 'REML (Restricted ML)',
  ml: 'ML (Maximum Likelihood)',
}

export interface MultivariateTaskMeta {
  id: MultivariateTask
  label: string
  description: string
}

export const MULTIVARIATE_TASK_LIST: readonly MultivariateTaskMeta[] = [
  {
    id: 'pca',
    label: multivariateTasks.pca,
    description: 'Jacobi symmetric eigendecomposition with scree, loadings, and bounded PC1×PC2 biplot.',
  },
  {
    id: 'kmeans',
    label: multivariateTasks.kmeans,
    description: 'Deterministic seeded K-Means++ across restarts with WCSS and silhouette diagnostics.',
  },
  {
    id: 'hclust',
    label: multivariateTasks.hclust,
    description: 'Agglomerative clustering (n ≤ 1,024) with exact Lance–Williams linkages and dendrogram.',
  },
  {
    id: 'classify',
    label: multivariateTasks.classify,
    description: 'Damped IRLS binary logistic regression with zero-leakage grouped or stratified K-fold CV.',
  },
]

export interface SurvivalTaskMeta {
  id: SurvivalTask
  label: string
  description: string
}

export const SURVIVAL_TASK_LIST: readonly SurvivalTaskMeta[] = [
  {
    id: 'kaplan_meier',
    label: survivalTasks.kaplan_meier,
    description: 'Product-limit survival curves with log-log 95% bands, censor ticks, risk table, and Mantel–Haenszel log-rank test.',
  },
  {
    id: 'cox',
    label: survivalTasks.cox,
    description: 'Cox PH partial likelihood with Hazard Ratios, Harrell’s C concordance, and Schoenfeld PH diagnostics.',
  },
]

export function isMultivariateTask(value: string | null | undefined): value is MultivariateTask {
  return !!value && Object.hasOwn(multivariateTasks, value)
}

export function isClusterDistance(value: string | null | undefined): value is ClusterDistance {
  return !!value && Object.hasOwn(clusterDistances, value)
}

export function isClusterLinkage(value: string | null | undefined): value is ClusterLinkage {
  return !!value && Object.hasOwn(clusterLinkages, value)
}

export function isSurvivalTask(value: string | null | undefined): value is SurvivalTask {
  return !!value && Object.hasOwn(survivalTasks, value)
}

export function isSurvivalTies(value: string | null | undefined): value is SurvivalTies {
  return !!value && Object.hasOwn(survivalTies, value)
}

export function isMixedEstimator(value: string | null | undefined): value is MixedEstimator {
  return !!value && Object.hasOwn(mixedEstimators, value)
}

export function getMultivariateTaskMeta(task: string | null | undefined): MultivariateTaskMeta {
  return MULTIVARIATE_TASK_LIST.find(item => item.id === task) ?? MULTIVARIATE_TASK_LIST[0]
}

export function getSurvivalTaskMeta(task: string | null | undefined): SurvivalTaskMeta {
  return SURVIVAL_TASK_LIST.find(item => item.id === task) ?? SURVIVAL_TASK_LIST[0]
}

export function isSpecialistMethod(method: string | null | undefined): method is 'multivariate' | 'survival' | 'mixed' {
  return method === 'multivariate' || method === 'survival' || method === 'mixed'
}

// ---------- Hydration & Normalization ----------

export function hydrateMultivariateOptions(raw?: MultivariateOptions | null): MultivariateOptions {
  const task = isMultivariateTask(raw?.task) ? raw.task : 'pca'
  return {
    task,
    center: raw?.center ?? true,
    scale: !!raw?.scale,
    components: raw?.components ?? 0,
    clusters: raw?.clusters || 3,
    distance: isClusterDistance(raw?.distance) ? raw.distance : 'euclidean',
    linkage: isClusterLinkage(raw?.linkage) ? raw.linkage : 'average',
    restarts: raw?.restarts || 10,
    seed: raw?.seed || 1,
    folds: raw?.folds || 5,
    groupFold: raw?.groupFold ?? '',
    positiveLabel: raw?.positiveLabel ?? '',
  }
}

export function normalizeMultivariateOptions(
  raw: MultivariateOptions | null | undefined,
  valueCount: number,
): MultivariateOptions {
  const task = raw?.task || 'pca'
  const center = raw?.center ?? true
  const scale = !!raw?.scale
  if (task === 'pca') {
    const components =
      raw?.components == null || raw.components === 0
        ? valueCount
        : raw.components
    return { task: 'pca', center, scale, components }
  }
  if (task === 'kmeans') {
    return {
      task: 'kmeans',
      center,
      scale,
      clusters: raw?.clusters == null || raw.clusters === 0 ? 3 : raw.clusters,
      distance: raw?.distance || 'euclidean',
      restarts: raw?.restarts == null || raw.restarts === 0 ? 10 : raw.restarts,
      seed: raw?.seed == null || raw.seed === 0 ? 1 : raw.seed,
    }
  }
  if (task === 'hclust') {
    return {
      task: 'hclust',
      center,
      scale,
      clusters: raw?.clusters == null || raw.clusters === 0 ? 3 : raw.clusters,
      distance: raw?.distance || 'euclidean',
      linkage: raw?.linkage || 'average',
    }
  }
  if (task === 'classify') {
    const out: MultivariateOptions = {
      task: 'classify',
      center,
      scale,
      folds: raw?.folds == null || raw.folds === 0 ? 5 : raw.folds,
      seed: raw?.seed == null || raw.seed === 0 ? 1 : raw.seed,
    }
    if (raw?.groupFold) out.groupFold = raw.groupFold
    if (raw?.positiveLabel) out.positiveLabel = raw.positiveLabel
    return out
  }
  return { task, center, scale }
}

export function hydrateSurvivalOptions(raw?: SurvivalOptions | null): SurvivalOptions {
  const task = isSurvivalTask(raw?.task) ? raw.task : 'kaplan_meier'
  return {
    task,
    time: raw?.time ?? '',
    event: raw?.event ?? '',
    timeOrigin: raw?.timeOrigin ?? '',
    ties: isSurvivalTies(raw?.ties) ? raw.ties : 'efron',
    alpha: raw?.alpha || 0.05,
  }
}

export function normalizeSurvivalOptions(raw: SurvivalOptions | null | undefined): SurvivalOptions {
  const task = raw?.task || 'kaplan_meier'
  const alpha = raw?.alpha == null || raw.alpha === 0 ? 0.05 : raw.alpha
  const out: SurvivalOptions = {
    task,
    time: raw?.time ?? '',
    event: raw?.event ?? '',
    alpha,
  }
  if (raw?.timeOrigin) out.timeOrigin = raw.timeOrigin
  if (task === 'cox') {
    out.ties = raw?.ties || 'efron'
  }
  return out
}

export function hydrateMixedOptions(raw?: MixedOptions | null, groups?: string[] | null): MixedOptions {
  return {
    estimator: isMixedEstimator(raw?.estimator) ? raw.estimator : 'reml',
    group: groups?.[0] || raw?.group || '',
    alpha: raw?.alpha || 0.05,
  }
}

export function normalizeMixedOptions(
  raw: MixedOptions | null | undefined,
  groups?: string[] | null,
): MixedOptions {
  const estimator = raw?.estimator || 'reml'
  const alpha = raw?.alpha == null || raw.alpha === 0 ? 0.05 : raw.alpha
  const group = groups?.[0] || raw?.group || ''
  return {
    estimator,
    ...(group ? { group } : {}),
    alpha,
  }
}

// ---------- Validation (mirrors Go contracts) ----------

function byteLength(text: string): number {
  return new TextEncoder().encode(text).length
}

export function multivariateProblem(spec: AnalysisSpec): string {
  const opt = spec.multivariate
  if (!opt || !isMultivariateTask(opt.task)) return 'Choose a multivariate task.'
  if (spec.groups?.length || spec.weight) return 'Multivariate analysis does not accept groups or frequency weights.'
  const vals = spec.values ?? []
  if (!vals.every(Boolean)) return 'Choose valid value columns.'
  if (opt.task === 'pca') {
    if (vals.length < 2 || vals.length > PCA_MAX_P) {
      return `PCA requires 2–${PCA_MAX_P} numeric feature columns.`
    }
    const comps = opt.components == null || opt.components === 0 ? vals.length : opt.components
    if (!Number.isSafeInteger(comps) || comps < 1 || comps > vals.length) {
      return `Choose 1–${vals.length} principal components.`
    }
    return ''
  }
  if (opt.task === 'kmeans') {
    if (vals.length < 1 || vals.length > KMEANS_MAX_P) {
      return `K-Means requires 1–${KMEANS_MAX_P} numeric feature columns.`
    }
    const k = opt.clusters == null || opt.clusters === 0 ? 3 : opt.clusters
    if (!Number.isSafeInteger(k) || k < KMEANS_MIN_K || k > KMEANS_MAX_K) {
      return `Choose ${KMEANS_MIN_K}–${KMEANS_MAX_K} clusters.`
    }
    const dist = opt.distance || 'euclidean'
    if (dist !== 'euclidean') {
      return 'K-Means minimizes squared Euclidean distance; use Hierarchical clustering for Manhattan distance.'
    }
    const restarts = opt.restarts == null || opt.restarts === 0 ? 10 : opt.restarts
    if (!Number.isSafeInteger(restarts) || restarts < KMEANS_MIN_RESTARTS || restarts > KMEANS_MAX_RESTARTS) {
      return `Choose ${KMEANS_MIN_RESTARTS}–${KMEANS_MAX_RESTARTS} random restarts.`
    }
    const seed = opt.seed ?? 1
    if (!Number.isSafeInteger(seed) || seed < 0) return 'Enter a nonnegative integer random seed.'
    return ''
  }
  if (opt.task === 'hclust') {
    if (vals.length < 1 || vals.length > HCLUST_MAX_P) {
      return `Hierarchical clustering requires 1–${HCLUST_MAX_P} numeric feature columns.`
    }
    const k = opt.clusters == null || opt.clusters === 0 ? 3 : opt.clusters
    if (!Number.isSafeInteger(k) || k < KMEANS_MIN_K || k > KMEANS_MAX_K) {
      return `Choose ${KMEANS_MIN_K}–${KMEANS_MAX_K} clusters.`
    }
    const dist = opt.distance || 'euclidean'
    if (!isClusterDistance(dist)) return 'Choose Euclidean or Manhattan distance.'
    const linkage = opt.linkage || 'average'
    if (!isClusterLinkage(linkage)) return 'Choose a valid linkage method.'
    if (linkage === 'ward' && dist !== 'euclidean') {
      return 'Ward.D2 linkage requires Euclidean distance.'
    }
    return ''
  }
  // classify
  if (vals.length < 2 || vals.length > CLASSIFY_MAX_P + 1) {
    return `Classification requires 1 binary outcome column and 1–${CLASSIFY_MAX_P} numeric predictors.`
  }
  const folds = opt.folds == null || opt.folds === 0 ? 5 : opt.folds
  if (!Number.isSafeInteger(folds) || folds < CLASSIFY_MIN_FOLDS || folds > CLASSIFY_MAX_FOLDS) {
    return `Choose ${CLASSIFY_MIN_FOLDS}–${CLASSIFY_MAX_FOLDS} cross-validation folds.`
  }
  const seed = opt.seed ?? 1
  if (!Number.isSafeInteger(seed) || seed < 0) return 'Enter a nonnegative integer random seed.'
  if (opt.positiveLabel && byteLength(opt.positiveLabel) > 256) {
    return 'Positive class label must be at most 256 bytes.'
  }
  return ''
}

export function survivalProblem(spec: AnalysisSpec): string {
  const opt = spec.survival
  if (!opt || !isSurvivalTask(opt.task)) return 'Choose a survival analysis task.'
  if (spec.weight) return 'Survival analysis does not accept frequency weights.'
  if (!opt.time || !opt.event) return 'Choose both a time column and an event indicator column (0 = censored, 1 = event).'
  if (opt.time === opt.event) return 'Time and event must be distinct columns.'
  const alpha = opt.alpha ?? 0.05
  if (!(typeof alpha === 'number' && Number.isFinite(alpha) && alpha > 0 && alpha < 1)) {
    return 'Enter a significance level α strictly between 0 and 1.'
  }
  if (opt.timeOrigin && byteLength(opt.timeOrigin) > 256) {
    return 'Time origin note must be at most 256 bytes.'
  }
  const vals = spec.values ?? []
  const grps = spec.groups ?? []
  if (opt.task === 'kaplan_meier') {
    if (grps.length > 1) return 'Kaplan–Meier accepts at most one stratification group column.'
    if (vals.length !== 0 && !(vals.length === 2 && vals[0] === opt.time && vals[1] === opt.event)) {
      return 'Kaplan–Meier uses time, event, and an optional stratum column.'
    }
    if (opt.ties) return 'Tie handling only applies to Cox proportional hazards.'
    return ''
  }
  // cox
  if (grps.length > 0) return 'Cox regression does not accept stratification groups; add covariates instead.'
  if (vals.length < 1 || vals.length > COX_MAX_P || !vals.every(Boolean)) {
    return `Cox regression requires 1–${COX_MAX_P} numeric covariate columns.`
  }
  if (vals.includes(opt.time) || vals.includes(opt.event)) {
    return 'Cox covariates must be distinct from the time and event columns.'
  }
  const ties = opt.ties || 'efron'
  if (!isSurvivalTies(ties)) return 'Choose Efron or Breslow tie handling.'
  return ''
}

export function mixedProblem(spec: AnalysisSpec): string {
  const opt = spec.mixed
  if (spec.weight) return 'Mixed effects models do not accept frequency weights.'
  const estimator = opt?.estimator || 'reml'
  if (!isMixedEstimator(estimator)) return 'Choose REML or ML estimation.'
  const alpha = opt?.alpha ?? 0.05
  if (!(typeof alpha === 'number' && Number.isFinite(alpha) && alpha > 0 && alpha < 1)) {
    return 'Enter a significance level α strictly between 0 and 1.'
  }
  const grps = spec.groups ?? []
  if (grps.length > 1) return 'Random-intercept mixed models accept exactly one clustering group column.'
  if (grps.length === 1 && opt?.group && grps[0] !== opt.group) {
    return 'Mixed model group column must match the clustering group.'
  }
  const groupCol = grps[0] || opt?.group || ''
  if (!groupCol) return 'Choose a clustering group column for random intercepts.'
  const vals = spec.values ?? []
  if (vals.length < 1 || vals.length > MIXED_MAX_PREDICTORS + 1 || !vals.every(Boolean)) {
    return `Choose an outcome column and 0–${MIXED_MAX_PREDICTORS} numeric fixed predictors.`
  }
  return ''
}

// ---------- Number & P-value Formatting ----------

export function formatStat(value: number | null | undefined, full = false, precision = 4): string {
  if (value == null || !Number.isFinite(value)) return '—'
  if (full) return numberText(value)
  if (value === 0) return '0'
  const abs = Math.abs(value)
  if (abs >= 1e6 || (abs > 0 && abs < 1e-4)) return value.toExponential(3)
  return Number(value.toPrecision(precision)).toString()
}

export function formatPct(ratio: number | null | undefined, full = false): string {
  if (ratio == null || !Number.isFinite(ratio)) return '—'
  const pct = ratio * 100
  return full ? `${numberText(pct)}%` : `${pct.toFixed(1)}%`
}

export function formatPVal(p: number | null | undefined, full = false): string {
  if (p == null || !Number.isFinite(p)) return '—'
  if (p === 0) return '< 1e-300'
  if (full) return p < 1e-6 ? p.toExponential(6) : numberText(p)
  if (p < 1e-4) return p.toExponential(2)
  if (p < 0.001) return p.toFixed(5)
  if (p < 0.01) return p.toFixed(4)
  return p.toFixed(4)
}

export function formatLogPVal(logP: number | null | undefined, full = false): string {
  if (logP == null || !Number.isFinite(logP)) return '—'
  if (full) return numberText(logP)
  if (Math.abs(logP) >= 1000) return logP.toExponential(2)
  return logP.toFixed(2)
}

export function formatInterval(lo: number | null | undefined, hi: number | null | undefined, full = false): string {
  if (lo == null && hi == null) return '—'
  const a = lo == null ? '—' : formatStat(lo, full)
  const b = hi == null ? '—' : formatStat(hi, full)
  return `[${a}, ${b}]`
}

// ---------- Shared Axis Helpers ----------

function niceTicks(minVal: number, maxVal: number, target = 5): number[] {
  if (!Number.isFinite(minVal) || !Number.isFinite(maxVal)) return [0, 1]
  if (maxVal <= minVal) return [minVal]
  const raw = (maxVal - minVal) / Math.max(1, target - 1)
  const exp = Math.floor(Math.log10(raw))
  const base = 10 ** exp
  const frac = raw / base
  const nice = frac <= 1.2 ? 1 : frac <= 2.4 ? 2 : frac <= 3.5 ? 2.5 : frac <= 6 ? 5 : 10
  const step = nice * base
  const start = Math.ceil(minVal / step - 1e-9) * step
  const ticks: number[] = []
  for (let v = start; v <= maxVal + step * 1e-6 && ticks.length < 16; v += step) {
    ticks.push(Math.abs(v) < 1e-12 ? 0 : Number(v.toPrecision(10)))
  }
  if (!ticks.length) return [minVal, maxVal]
  return ticks
}

function tickLabel(v: number): string {
  if (Math.abs(v) < 1e-12) return '0'
  const abs = Math.abs(v)
  if (abs >= 1e5 || (abs > 0 && abs < 1e-3)) return v.toExponential(1)
  return Number(v.toPrecision(3)).toString()
}

// ---------- 1. PCA Scree & Biplot SVG Builders ----------

export interface ScreeBar {
  name: string
  eigenvalue: number
  varianceRatio: number
  cumulativeVariance: number
  x: number
  barX: number
  barWidth: number
  barY: number
  barHeight: number
  cumY: number
  showLabel: boolean
}

export interface PCAScreeScene {
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  yTicks: { value: number; y: number; label: string }[]
  ref80Y: number
  bars: ScreeBar[]
  cumPath: string
}

export function buildPCAScreeScene(pca: PCAResult | null | undefined): PCAScreeScene | null {
  const comps = pca?.components ?? []
  if (!comps.length) return null
  const width = 460
  const height = 224
  const plot = { left: 46, top: 20, width: 394, height: 162 }
  const yOf = (ratio: number) => plot.top + (1 - Math.max(0, Math.min(1, ratio))) * plot.height
  const step = plot.width / comps.length
  const barWidth = Math.max(6, Math.min(34, step * 0.56))
  const labelEvery = comps.length <= 10 ? 1 : Math.ceil(comps.length / 8)

  const bars: ScreeBar[] = comps.map((c, i) => {
    const x = plot.left + step * (i + 0.5)
    const barY = yOf(c.varianceRatio)
    const barHeight = Math.max(1, plot.top + plot.height - barY)
    return {
      name: c.name,
      eigenvalue: c.eigenvalue,
      varianceRatio: c.varianceRatio,
      cumulativeVariance: c.cumulativeVariance,
      x,
      barX: x - barWidth / 2,
      barWidth,
      barHeight,
      barY,
      cumY: yOf(c.cumulativeVariance),
      showLabel: i === 0 || i === comps.length - 1 || i % labelEvery === 0,
    }
  })

  const cumPath = bars
    .map((b, i) => `${i === 0 ? 'M' : 'L'}${b.x.toFixed(1)},${b.cumY.toFixed(1)}`)
    .join(' ')

  const yTicks = [0, 0.25, 0.5, 0.75, 1].map(value => ({
    value,
    y: yOf(value),
    label: `${Math.round(value * 100)}%`,
  }))

  return {
    width,
    height,
    plot,
    yTicks,
    ref80Y: yOf(0.8),
    bars,
    cumPath,
  }
}

export interface BiplotPoint {
  row: number
  pc1: number
  pc2: number
  x: number
  y: number
}

export interface BiplotArrow {
  feature: string
  load1: number
  load2: number
  x2: number
  y2: number
  labelX: number
  labelY: number
  anchor: 'start' | 'middle' | 'end'
}

export interface PCABiplotScene {
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  hasPC2: boolean
  pc1Label: string
  pc2Label: string
  zeroX: number
  zeroY: number
  xTicks: { x: number; label: string }[]
  yTicks: { y: number; label: string }[]
  points: BiplotPoint[]
  arrows: BiplotArrow[]
}

export function buildPCABiplotScene(
  pca: PCAResult | null | undefined,
  featureNames: readonly string[] = [],
): PCABiplotScene | null {
  const comps = pca?.components ?? []
  const rawPts = pca?.biplot ?? []
  if (!comps.length || !rawPts.length) return null

  const hasPC2 = comps.length >= 2
  const width = 460
  const height = 276
  const plot = { left: 48, top: 20, width: 388, height: 214 }

  let maxAbsX = 0
  let maxAbsY = 0
  for (const pt of rawPts) {
    if (Number.isFinite(pt.pc1)) maxAbsX = Math.max(maxAbsX, Math.abs(pt.pc1))
    if (hasPC2 && Number.isFinite(pt.pc2 ?? 0)) maxAbsY = Math.max(maxAbsY, Math.abs(pt.pc2 ?? 0))
  }
  const limX = maxAbsX > 1e-12 ? maxAbsX * 1.15 : 1
  const limY = hasPC2 && maxAbsY > 1e-12 ? maxAbsY * 1.15 : 1

  const xOf = (v: number) => plot.left + ((v + limX) / (2 * limX)) * plot.width
  const yOf = (v: number) => plot.top + ((limY - v) / (2 * limY)) * plot.height
  const zeroX = xOf(0)
  const zeroY = yOf(0)

  const points: BiplotPoint[] = rawPts.map(pt => ({
    row: pt.row,
    pc1: pt.pc1,
    pc2: hasPC2 ? (pt.pc2 ?? 0) : 0,
    x: xOf(pt.pc1),
    y: hasPC2 ? yOf(pt.pc2 ?? 0) : zeroY,
  }))

  const l1 = comps[0]?.loadings ?? []
  const l2 = hasPC2 ? (comps[1]?.loadings ?? []) : []
  let maxLoad = 0
  for (let j = 0; j < l1.length; j++) {
    const mag = Math.hypot(l1[j] ?? 0, hasPC2 ? (l2[j] ?? 0) : 0)
    if (mag > maxLoad) maxLoad = mag
  }
  const arrowScale = maxLoad > 1e-12 ? 0.78 / maxLoad : 0
  const arrows: BiplotArrow[] = l1.map((v1, j) => {
    const v2 = hasPC2 ? (l2[j] ?? 0) : 0
    const dx = v1 * arrowScale * (plot.width / 2)
    const dy = -v2 * arrowScale * (plot.height / 2)
    const x2 = zeroX + dx
    const y2 = zeroY + dy
    const len = Math.hypot(dx, dy)
    const pad = len > 1e-6 ? 11 / len : 0
    const labelX = Math.max(plot.left + 8, Math.min(plot.left + plot.width - 8, x2 + dx * pad))
    const labelY = Math.max(plot.top + 11, Math.min(plot.top + plot.height - 6, y2 + dy * pad))
    const anchor: 'start' | 'middle' | 'end' = dx > 10 ? 'start' : dx < -10 ? 'end' : 'middle'
    return {
      feature: featureNames[j] ?? `F${j + 1}`,
      load1: v1,
      load2: v2,
      x2,
      y2,
      labelX,
      labelY,
      anchor,
    }
  })

  // Deterministic vertical de-collision for nearby loading labels so co-linear features stay legible.
  const order = arrows.map((_, i) => i).sort((a, b) => arrows[a].labelY - arrows[b].labelY)
  for (let pass = 0; pass < 3; pass++) {
    for (let i = 1; i < order.length; i++) {
      const prev = arrows[order[i - 1]]
      const curr = arrows[order[i]]
      if (Math.abs(prev.labelX - curr.labelX) < 58 && curr.labelY - prev.labelY < 13) {
        const push = (13 - (curr.labelY - prev.labelY)) / 2
        prev.labelY = Math.max(plot.top + 11, prev.labelY - push)
        curr.labelY = Math.min(plot.top + plot.height - 6, curr.labelY + push)
      }
    }
  }

  const xTicks = [-limX, -limX / 2, 0, limX / 2, limX].map(v => ({ x: xOf(v), label: tickLabel(v) }))
  const yTicks = hasPC2
    ? [-limY, -limY / 2, 0, limY / 2, limY].map(v => ({ y: yOf(v), label: tickLabel(v) }))
    : [{ y: zeroY, label: '0' }]

  return {
    width,
    height,
    plot,
    hasPC2,
    pc1Label: `PC1 (${formatPct(comps[0].varianceRatio)})`,
    pc2Label: hasPC2 ? `PC2 (${formatPct(comps[1].varianceRatio)})` : 'PC1 score distribution',
    zeroX,
    zeroY,
    xTicks,
    yTicks,
    points,
    arrows,
  }
}

// ---------- 2. Clustering & Dendrogram SVG Builders ----------

export interface ClusterBarRow {
  cluster: number
  label: string
  size: number
  share: number
  withinSS: number
  wcssShare: number
  silhouette: number | null
  y: number
  sizeBarWidth: number
  wcssBarWidth: number
}

export interface ClusterSummaryScene {
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  rows: ClusterBarRow[]
}

export function buildClusterSummaryScene(cluster: ClusterResult | null | undefined): ClusterSummaryScene | null {
  const list = cluster?.clusters ?? []
  if (!list.length) return null
  const width = 480
  const rowH = 30
  const top = 18
  const left = 72
  const right = 92
  const plotW = width - left - right
  const height = top + list.length * rowH + 16
  const totalSize = list.reduce((acc, c) => acc + c.size, 0) || 1
  const maxSize = Math.max(1, ...list.map(c => c.size))
  const totalWCSS = cluster?.totalWithinSS || list.reduce((acc, c) => acc + c.withinSS, 0) || 1
  const maxWCSS = Math.max(1e-12, ...list.map(c => c.withinSS))

  const rows: ClusterBarRow[] = list.map((c, i) => ({
    cluster: c.cluster,
    label: `Cluster ${c.cluster}`,
    size: c.size,
    share: c.size / totalSize,
    withinSS: c.withinSS,
    wcssShare: c.withinSS / totalWCSS,
    silhouette: c.meanSilhouette ?? null,
    y: top + i * rowH + rowH / 2,
    sizeBarWidth: Math.max(2, (c.size / maxSize) * plotW),
    wcssBarWidth: Math.max(2, (c.withinSS / maxWCSS) * plotW),
  }))

  return {
    width,
    height,
    plot: { left, top, width: plotW, height: list.length * rowH },
    rows,
  }
}

export interface DendrogramSegment {
  x1: number
  y1: number
  x2: number
  y2: number
  colorIndex: number // -1 for above cut
}

export interface MergeHeightPoint {
  step: number
  height: number
  x: number
  y: number
  aboveCut: boolean
}

export interface DendrogramScene {
  mode: 'tree' | 'heights'
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  yTicks: { y: number; label: string }[]
  cutY: number | null
  cutHeight: number | null
  segments: DendrogramSegment[]
  leafCount: number
  heights: MergeHeightPoint[]
  heightPath: string
}

export function buildDendrogramScene(
  merges: readonly DendrogramMerge[] | null | undefined,
  k: number,
  nObs: number,
): DendrogramScene | null {
  if (!merges?.length || nObs < 2) return null
  const width = 500
  const height = 236
  const plot = { left: 52, top: 20, width: 428, height: 176 }

  const maxH = Math.max(1e-9, ...merges.map(m => m.height))
  const yMax = maxH * 1.08
  const yOf = (h: number) => plot.top + (1 - Math.max(0, Math.min(1, h / yMax))) * plot.height
  const yTicks = niceTicks(0, yMax, 5).map(v => ({ y: yOf(v), label: tickLabel(v) }))

  // Cut height lies halfway between the last merge inside the k-cluster cut and the first merge joining two of those k clusters.
  const cutMergeIdx = merges.length - Math.max(1, k - 1)
  let cutHeight: number | null = null
  if (cutMergeIdx >= 0 && cutMergeIdx < merges.length) {
    const hi = merges[cutMergeIdx].height
    const lo = cutMergeIdx > 0 ? merges[cutMergeIdx - 1].height : 0
    cutHeight = 0.5 * (lo + hi)
  }
  const cutY = cutHeight != null ? yOf(cutHeight) : null

  // For n <= 48, draw full binary dendrogram tree; for larger n, draw merge-height schedule for the top 32 merges.
  if (nObs <= 48) {
    const byId = new Map<number, DendrogramMerge>()
    for (const m of merges) byId.set(m.clusterId, m)
    const rootId = merges[merges.length - 1].clusterId

    // Assign subtree color indices for the k cut roots.
    const cutRoots = new Map<number, number>()
    const rootList: number[] = []
    const collectRoots = (id: number) => {
      const m = byId.get(id)
      if (!m || m.step <= cutMergeIdx) {
        rootList.push(id)
        return
      }
      collectRoots(m.left)
      collectRoots(m.right)
    }
    collectRoots(rootId)
    rootList.forEach((id, idx) => cutRoots.set(id, idx))

    // In-order traversal to assign leaf X positions cleanly.
    const leafX = new Map<number, number>()
    let leafIdx = 0
    const assignLeaves = (id: number) => {
      const m = byId.get(id)
      if (!m) {
        const x = plot.left + ((leafIdx + 0.5) / nObs) * plot.width
        leafX.set(id, x)
        leafIdx++
        return
      }
      assignLeaves(m.left)
      assignLeaves(m.right)
    }
    assignLeaves(rootId)

    const nodeX = new Map<number, number>(leafX)
    const nodeY = new Map<number, number>()
    for (const id of leafX.keys()) nodeY.set(id, plot.top + plot.height)

    const segments: DendrogramSegment[] = []
    const propagateColor = (id: number, inherited: number): number => {
      const color = cutRoots.has(id) ? cutRoots.get(id)! : inherited
      const m = byId.get(id)
      if (!m) return color
      const leftColor = propagateColor(m.left, color)
      const rightColor = propagateColor(m.right, color)
      const lx = nodeX.get(m.left) ?? plot.left
      const rx = nodeX.get(m.right) ?? plot.left + plot.width
      const ly = nodeY.get(m.left) ?? plot.top + plot.height
      const ry = nodeY.get(m.right) ?? plot.top + plot.height
      const my = yOf(m.height)
      const mx = 0.5 * (lx + rx)
      nodeX.set(id, mx)
      nodeY.set(id, my)
      const branchColor = m.step <= cutMergeIdx ? color : -1
      segments.push(
        { x1: lx, y1: ly, x2: lx, y2: my, colorIndex: m.step <= cutMergeIdx ? leftColor : (cutRoots.has(m.left) ? leftColor : -1) },
        { x1: rx, y1: ry, x2: rx, y2: my, colorIndex: m.step <= cutMergeIdx ? rightColor : (cutRoots.has(m.right) ? rightColor : -1) },
        { x1: lx, y1: my, x2: rx, y2: my, colorIndex: branchColor },
      )
      return color
    }
    propagateColor(rootId, -1)

    return {
      mode: 'tree',
      width,
      height,
      plot,
      yTicks,
      cutY,
      cutHeight,
      segments,
      leafCount: nObs,
      heights: [],
      heightPath: '',
    }
  }

  // Merge-height view for larger n (> 48): show the final 32 merges where cluster structure emerges.
  const shown = merges.slice(-32)
  const heights: MergeHeightPoint[] = shown.map((m, i) => {
    const x = shown.length === 1 ? plot.left + plot.width / 2 : plot.left + (i / (shown.length - 1)) * plot.width
    return {
      step: m.step,
      height: m.height,
      x,
      y: yOf(m.height),
      aboveCut: m.step > cutMergeIdx,
    }
  })
  const heightPath = heights.map((pt, i) => `${i === 0 ? 'M' : 'L'}${pt.x.toFixed(1)},${pt.y.toFixed(1)}`).join(' ')
  return {
    mode: 'heights',
    width,
    height,
    plot,
    yTicks,
    cutY,
    cutHeight,
    segments: [],
    leafCount: nObs,
    heights,
    heightPath,
  }
}

// ---------- 3. Classification ROC / PR / Calibration SVG Builders ----------

export interface CurveScene {
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  linePath: string
  areaPath: string
  baselinePath: string
  ticks: { pos: number; label: string }[]
  yTicks: { pos: number; label: string }[]
}

export interface CalibrationScene {
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  diagPath: string
  linePath: string
  points: { x: number; y: number; r: number; count: number; meanPredicted: number; observedRate: number; binLabel: string }[]
  ticks: { pos: number; label: string }[]
  yTicks: { pos: number; label: string }[]
}

export interface ClassifyCurvesBundle {
  roc: CurveScene | null
  pr: CurveScene | null
  calibration: CalibrationScene | null
}

export function buildClassifyCurvesScene(cls: ClassifyResult | null | undefined): ClassifyCurvesBundle {
  const width = 276
  const height = 228
  const plot = { left: 52, top: 18, width: 204, height: 170 }
  const xOf = (v: number) => plot.left + Math.max(0, Math.min(1, v)) * plot.width
  const yOf = (v: number) => plot.top + (1 - Math.max(0, Math.min(1, v))) * plot.height
  const tickVals = [0, 0.25, 0.5, 0.75, 1]
  const ticks = tickVals.map(v => ({ pos: xOf(v), label: v === 0 ? '0' : v === 1 ? '1' : v.toFixed(2) }))
  const yTicks = tickVals.map(v => ({ pos: yOf(v), label: v === 0 ? '0' : v === 1 ? '1' : v.toFixed(2) }))

  let roc: CurveScene | null = null
  const rocPts = cls?.roc ?? []
  if (rocPts.length >= 2) {
    const coords = rocPts.map(pt => [xOf(pt.fpr), yOf(pt.tpr)] as const)
    const linePath = coords.map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`).join(' ')
    const bottomY = yOf(0).toFixed(1)
    const areaPath = `${linePath} L${coords[coords.length - 1][0].toFixed(1)},${bottomY} L${coords[0][0].toFixed(1)},${bottomY} Z`
    const baselinePath = `M${xOf(0).toFixed(1)},${yOf(0).toFixed(1)} L${xOf(1).toFixed(1)},${yOf(1).toFixed(1)}`
    roc = { width, height, plot, linePath, areaPath, baselinePath, ticks, yTicks }
  }

  let pr: CurveScene | null = null
  const prPts = cls?.pr ?? []
  if (prPts.length >= 2) {
    const coords = prPts.map(pt => [xOf(pt.recall), yOf(pt.precision)] as const)
    const linePath = coords.map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`).join(' ')
    const bottomY = yOf(0).toFixed(1)
    const areaPath = `${linePath} L${coords[coords.length - 1][0].toFixed(1)},${bottomY} L${coords[0][0].toFixed(1)},${bottomY} Z`
    const prevY = yOf(cls?.prevalence ?? 0.5).toFixed(1)
    const baselinePath = `M${xOf(0).toFixed(1)},${prevY} L${xOf(1).toFixed(1)},${prevY}`
    pr = { width, height, plot, linePath, areaPath, baselinePath, ticks, yTicks }
  }

  let calibration: CalibrationScene | null = null
  const calBins = (cls?.calibration ?? []).filter(b => b.count > 0)
  if (calBins.length >= 1) {
    const maxCnt = Math.max(1, ...calBins.map(b => b.count))
    const points = calBins.map(b => ({
      x: xOf(b.meanPredicted),
      y: yOf(b.observedRate),
      r: 3 + Math.sqrt(b.count / maxCnt) * 3.2,
      count: b.count,
      meanPredicted: b.meanPredicted,
      observedRate: b.observedRate,
      binLabel: `${(b.binLower * 100).toFixed(0)}–${(b.binUpper * 100).toFixed(0)}%`,
    }))
    const linePath = points.map((p, i) => `${i === 0 ? 'M' : 'L'}${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ')
    const diagPath = `M${xOf(0).toFixed(1)},${yOf(0).toFixed(1)} L${xOf(1).toFixed(1)},${yOf(1).toFixed(1)}`
    calibration = { width, height, plot, diagPath, linePath, points, ticks, yTicks }
  }

  return { roc, pr, calibration }
}

// ---------- 4. Kaplan-Meier Survival Curve SVG Builder ----------

export interface KMStratumCurve {
  stratum: string
  colorIndex: number
  stepPath: string
  bandPath: string
  censors: { x: number; y: number; time: number; count: number; survival: number }[]
  medianX: number | null
  median: number | null
  observations: number
  events: number
  censored: number
}

export interface KaplanMeierScene {
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  xTicks: { x: number; label: string }[]
  yTicks: { y: number; label: string }[]
  medianY: number
  maxTime: number
  curves: KMStratumCurve[]
}

export function buildKaplanMeierScene(surv: SurvivalResult | null | undefined): KaplanMeierScene | null {
  const strata = surv?.strata ?? []
  if (!strata.length) return null

  const width = 620
  const height = 286
  const plot = { left: 48, top: 20, width: 550, height: 222 }

  let maxTime = 0
  for (const st of strata) {
    for (const r of st.riskTable ?? []) {
      if (Number.isFinite(r.time) && r.time > maxTime) maxTime = r.time
    }
    for (const c of st.censorMarks ?? []) {
      if (Number.isFinite(c.time) && c.time > maxTime) maxTime = c.time
    }
  }
  const timeAxisMax = maxTime > 0 ? maxTime * 1.04 : 1
  const xOf = (t: number) => plot.left + (Math.max(0, Math.min(timeAxisMax, t)) / timeAxisMax) * plot.width
  const yOf = (s: number) => plot.top + (1 - Math.max(0, Math.min(1, s))) * plot.height

  const xTicks = niceTicks(0, maxTime > 0 ? maxTime : 1, 6).map(t => ({
    x: xOf(t),
    label: tickLabel(t),
  }))
  const yTicks = [0, 0.25, 0.5, 0.75, 1].map(s => ({
    y: yOf(s),
    label: s.toFixed(2),
  }))

  const curves: KMStratumCurve[] = strata.map((st, idx) => {
    const table = st.riskTable ?? []
    let prevS = 1.0
    let prevHi = 1.0
    let prevLo = 1.0
    const stepPts: [number, number][] = [[xOf(0), yOf(1.0)]]
    const upperPts: [number, number][] = [[xOf(0), yOf(1.0)]]
    const lowerPts: [number, number][] = [[xOf(0), yOf(1.0)]]

    for (const row of table) {
      const tx = xOf(row.time)
      const sy = yOf(row.survival)
      const hi = row.ciUpper ?? row.survival
      const lo = row.ciLower ?? row.survival
      // Right-continuous step: horizontal at previous level, then vertical jump at time t.
      stepPts.push([tx, yOf(prevS)], [tx, sy])
      upperPts.push([tx, yOf(prevHi)], [tx, yOf(hi)])
      lowerPts.push([tx, yOf(prevLo)], [tx, yOf(lo)])
      prevS = row.survival
      prevHi = hi
      prevLo = lo
    }

    const stepPath = stepPts
      .map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`)
      .join(' ')
    const bandPath =
      upperPts.length > 1
        ? `${upperPts.map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`).join(' ')} ` +
          `${lowerPts.slice().reverse().map(([x, y]) => `L${x.toFixed(1)},${y.toFixed(1)}`).join(' ')} Z`
        : ''

    const censors = (st.censorMarks ?? []).map(cm => ({
      x: xOf(cm.time),
      y: yOf(cm.survival),
      time: cm.time,
      count: cm.count,
      survival: cm.survival,
    }))

    return {
      stratum: st.stratum,
      colorIndex: idx % 8,
      stepPath,
      bandPath,
      censors,
      medianX: st.median != null && Number.isFinite(st.median) ? xOf(st.median) : null,
      median: st.median ?? null,
      observations: st.observations,
      events: st.events,
      censored: st.censored,
    }
  })

  return {
    width,
    height,
    plot,
    xTicks,
    yTicks,
    medianY: yOf(0.5),
    maxTime,
    curves,
  }
}

// ---------- 5. Cox Hazard Ratio Forest Plot SVG Builder ----------

export interface CoxForestRow {
  term: string
  hazardRatio: number
  hrLower: number
  hrUpper: number
  pValue: number
  significant: boolean
  y: number
  xHR: number
  xLower: number
  xUpper: number
  summaryText: string
}

export interface CoxForestScene {
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  nullX: number
  ticks: { x: number; label: string }[]
  rows: CoxForestRow[]
  confidenceLabel: string
}

export function buildCoxForestScene(
  cox: CoxResult | null | undefined,
  alpha = 0.05,
): CoxForestScene | null {
  const terms = cox?.terms ?? []
  if (!terms.length) return null

  const width = 620
  const rowH = 34
  const plot = { left: 132, top: 28, width: 326, height: terms.length * rowH }
  const height = plot.top + plot.height + 38

  // Plot on log(HR) scale so HR = 0.5 and HR = 2.0 are symmetric about HR = 1.
  let minLog = Math.log(0.5)
  let maxLog = Math.log(2.0)
  for (const t of terms) {
    for (const v of [t.hrLower, t.hazardRatio, t.hrUpper]) {
      if (Number.isFinite(v) && v > 0) {
        const lv = Math.log(v)
        if (lv < minLog) minLog = lv
        if (lv > maxLog) maxLog = lv
      }
    }
  }
  const pad = Math.max(0.18, (maxLog - minLog) * 0.12)
  const domMin = minLog - pad
  const domMax = maxLog + pad
  const xOfLog = (lv: number) => plot.left + ((lv - domMin) / (domMax - domMin)) * plot.width
  const xOfHR = (hr: number) => xOfLog(Math.log(Math.max(1e-12, hr)))

  const candidateHRs = [0.05, 0.1, 0.2, 0.25, 0.5, 1, 2, 4, 5, 10, 20, 50, 100]
  let tickHRs = candidateHRs.filter(v => {
    const lv = Math.log(v)
    return lv >= domMin + 0.02 && lv <= domMax - 0.02
  })
  if (!tickHRs.includes(1)) tickHRs = [1]
  if (tickHRs.length < 3) {
    tickHRs = [Math.exp(domMin * 0.8), 1, Math.exp(domMax * 0.8)]
  }
  // Thin overlapping ticks on narrow log spans.
  const ticks: { x: number; label: string }[] = []
  for (const hr of tickHRs) {
    const x = xOfHR(hr)
    if (ticks.length && Math.abs(x - ticks[ticks.length - 1].x) < 34 && hr !== 1) continue
    ticks.push({ x, label: hr === 1 ? '1' : tickLabel(hr) })
  }

  const rows: CoxForestRow[] = terms.map((t, i) => ({
    term: t.term,
    hazardRatio: t.hazardRatio,
    hrLower: t.hrLower,
    hrUpper: t.hrUpper,
    pValue: t.pValue,
    significant: Number.isFinite(t.pValue) && t.pValue < alpha,
    y: plot.top + i * rowH + rowH / 2,
    xHR: xOfHR(t.hazardRatio),
    xLower: xOfHR(t.hrLower),
    xUpper: xOfHR(t.hrUpper),
    summaryText: `${formatStat(t.hazardRatio, false, 3)} [${formatStat(t.hrLower, false, 3)}, ${formatStat(t.hrUpper, false, 3)}]`,
  }))

  const pct = Number(((1 - alpha) * 100).toPrecision(4))
  return {
    width,
    height,
    plot,
    nullX: xOfHR(1),
    ticks,
    rows,
    confidenceLabel: `${pct}% CI`,
  }
}

// ---------- 6. Mixed Effects BLUP Caterpillar SVG Builder ----------

export interface MixedBLUPRow {
  group: string
  count: number
  intercept: number
  conditionalSE: number
  ciLower: number
  ciUpper: number
  excludesZero: boolean
  y: number
  xEst: number
  xLower: number
  xUpper: number
}

export interface MixedBLUPScene {
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  zeroX: number
  ticks: { x: number; label: string }[]
  rows: MixedBLUPRow[]
  totalGroups: number
  shownGroups: number
  truncatedPlot: boolean
  isSingular: boolean
  confidenceLabel: string
}

export function buildMixedBLUPScene(mixed: MixedResult | null | undefined): MixedBLUPScene | null {
  const raw = mixed?.randomEffects ?? []
  if (!raw.length) return null

  const sorted = [...raw].sort((a, b) => a.intercept - b.intercept)
  let shown = sorted
  let truncatedPlot = false
  if (sorted.length > 24) {
    shown = [...sorted.slice(0, 12), ...sorted.slice(-12)]
    truncatedPlot = true
  }

  const width = 620
  const rowH = 26
  const plot = { left: 144, top: 26, width: 358, height: shown.length * rowH }
  const height = plot.top + plot.height + 36

  let minV = 0
  let maxV = 0
  for (const r of shown) {
    for (const v of [r.ciLower, r.intercept, r.ciUpper]) {
      if (Number.isFinite(v)) {
        if (v < minV) minV = v
        if (v > maxV) maxV = v
      }
    }
  }
  const span = maxV - minV
  const domMin = span > 1e-12 ? minV - span * 0.12 : -1
  const domMax = span > 1e-12 ? maxV + span * 0.12 : 1
  const xOf = (v: number) => plot.left + ((v - domMin) / (domMax - domMin)) * plot.width

  const ticks = niceTicks(domMin, domMax, 5).map(v => ({
    x: xOf(v),
    label: tickLabel(v),
  }))

  const rows: MixedBLUPRow[] = shown.map((r, i) => ({
    group: r.group,
    count: r.count,
    intercept: r.intercept,
    conditionalSE: r.conditionalSE,
    ciLower: r.ciLower,
    ciUpper: r.ciUpper,
    excludesZero: (r.ciLower > 0 && r.ciUpper > 0) || (r.ciLower < 0 && r.ciUpper < 0),
    y: plot.top + i * rowH + rowH / 2,
    xEst: xOf(r.intercept),
    xLower: xOf(r.ciLower),
    xUpper: xOf(r.ciUpper),
  }))

  const alpha = mixed?.alpha || 0.05
  const pct = Number(((1 - alpha) * 100).toPrecision(4))

  return {
    width,
    height,
    plot,
    zeroX: xOf(0),
    ticks,
    rows,
    totalGroups: mixed?.randomEffectsTotal ?? raw.length,
    shownGroups: shown.length,
    truncatedPlot,
    isSingular: !!mixed?.isSingular,
    confidenceLabel: `${pct}% CI`,
  }
}
