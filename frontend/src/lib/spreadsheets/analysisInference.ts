// Statistical hypothesis testing metadata, normalization, formatting, and
// forest-plot SVG layout builder mirroring internal/spreadsheets/analysis_inference.go.
import type {
  AnalysisRow,
  InferenceOptions,
  InferenceResult,
} from '../../../bindings/edzet/internal/spreadsheets/models'
import { numberText } from './formula'

export type { InferenceOptions, InferenceResult }

export type InferenceTest =
  | 'welch_t'
  | 'student_t'
  | 'paired_t'
  | 'mann_whitney'
  | 'wilcoxon_signed'
  | 'anova'
  | 'chi_square'
  | 'fisher_exact'

export type InferenceAlternative = 'two.sided' | 'less' | 'greater'
export type InferenceAdjust = 'none' | 'holm' | 'bh'
export type InferenceCategory = 'two_sample' | 'paired' | 'multi_group' | 'categorical'

export const INFERENCE_MIN_RESAMPLES = 100
export const INFERENCE_MAX_RESAMPLES = 10000

export interface InferenceTestMeta {
  id: InferenceTest
  label: string
  shortLabel: string
  category: InferenceCategory
  description: string
  supportsOneSided: boolean
  supportsPairId: boolean
  supportsPostHoc: boolean
  supportsResampling: boolean
  categorical: boolean
}

export const INFERENCE_TEST_LIST: readonly InferenceTestMeta[] = [
  {
    id: 'welch_t',
    label: 'Welch two-sample t-test',
    shortLabel: 'Welch t',
    category: 'two_sample',
    description: 'Compares two group means without assuming equal variances (Welch–Satterthwaite df).',
    supportsOneSided: true,
    supportsPairId: false,
    supportsPostHoc: false,
    supportsResampling: true,
    categorical: false,
  },
  {
    id: 'student_t',
    label: 'Student two-sample t-test',
    shortLabel: 'Student t',
    category: 'two_sample',
    description: 'Compares two group means assuming equal within-group variance (pooled df).',
    supportsOneSided: true,
    supportsPairId: false,
    supportsPostHoc: false,
    supportsResampling: true,
    categorical: false,
  },
  {
    id: 'paired_t',
    label: 'Paired t-test',
    shortLabel: 'Paired t',
    category: 'paired',
    description: 'Tests mean paired difference across matched observations (df = n − 1).',
    supportsOneSided: true,
    supportsPairId: true,
    supportsPostHoc: false,
    supportsResampling: true,
    categorical: false,
  },
  {
    id: 'mann_whitney',
    label: 'Mann–Whitney U (rank-sum)',
    shortLabel: 'Mann–Whitney U',
    category: 'two_sample',
    description: 'Nonparametric rank-sum comparison with Hodges–Lehmann shift estimate.',
    supportsOneSided: true,
    supportsPairId: false,
    supportsPostHoc: false,
    supportsResampling: true,
    categorical: false,
  },
  {
    id: 'wilcoxon_signed',
    label: 'Wilcoxon signed-rank',
    shortLabel: 'Wilcoxon signed',
    category: 'paired',
    description: 'Nonparametric paired test on signed ranks with Walsh pseudomedian shift.',
    supportsOneSided: true,
    supportsPairId: true,
    supportsPostHoc: false,
    supportsResampling: true,
    categorical: false,
  },
  {
    id: 'anova',
    label: 'One-way ANOVA',
    shortLabel: 'One-way ANOVA',
    category: 'multi_group',
    description: 'Omnibus F-test across 2+ groups with optional pairwise Welch post-hoc contrasts.',
    supportsOneSided: false,
    supportsPairId: false,
    supportsPostHoc: true,
    supportsResampling: true,
    categorical: false,
  },
  {
    id: 'chi_square',
    label: 'Chi-square test of independence',
    shortLabel: 'Chi-square',
    category: 'categorical',
    description: 'Pearson χ² independence test on two categorical columns with sparse-cell diagnostics.',
    supportsOneSided: false,
    supportsPairId: false,
    supportsPostHoc: false,
    supportsResampling: true,
    categorical: true,
  },
  {
    id: 'fisher_exact',
    label: 'Fisher exact test (2×2)',
    shortLabel: 'Fisher exact',
    category: 'categorical',
    description: 'Exact hypergeometric test on a 2×2 table computed on log scale.',
    supportsOneSided: true,
    supportsPairId: false,
    supportsPostHoc: false,
    supportsResampling: false,
    categorical: true,
  },
]

export const inferenceTests: Record<InferenceTest, string> = Object.fromEntries(
  INFERENCE_TEST_LIST.map(t => [t.id, t.label]),
) as Record<InferenceTest, string>

export const inferenceAlternatives: Record<InferenceAlternative, string> = {
  'two.sided': 'Two-sided (≠)',
  less: 'Less (<)',
  greater: 'Greater (>)',
}

export const inferenceAdjustments: Record<InferenceAdjust, string> = {
  none: 'None',
  holm: 'Holm',
  bh: 'Benjamini–Hochberg',
}

export const INFERENCE_EFFECT_LABELS: Record<string, string> = {
  meanDifference: 'Mean diff',
  meanPairedDifference: 'Paired mean diff',
  hodgesLehmannShift: 'Hodges–Lehmann shift',
  pseudomedian: 'Pseudomedian',
  etaSquared: 'η²',
  cramersV: 'Cramér’s V',
  oddsRatio: 'Odds ratio',
}

export const INFERENCE_APPROX_LABELS: Record<string, string> = {
  exact: 'Exact',
  welch_satterthwaite: 'Welch–Satterthwaite',
  normal_continuity_tie_corrected: 'Normal approx (continuity & ties)',
  chi_square_asymptotic: 'Asymptotic χ²',
  exact_hypergeometric: 'Exact hypergeometric',
}

export const NON_CAUSAL_DISCLOSURE =
  'Hypothesis tests evaluate statistical compatibility under stated assumptions and do not establish causality. Interpret p-values alongside effect sizes, intervals, and study design.'

export function isInferenceTest(value: string | undefined | null): value is InferenceTest {
  return !!value && Object.hasOwn(inferenceTests, value)
}

export function getInferenceTestMeta(test: string | undefined | null): InferenceTestMeta {
  return INFERENCE_TEST_LIST.find(t => t.id === test) ?? INFERENCE_TEST_LIST[0]
}

export function defaultInferenceAdjust(test: string, valuesCount: number, groupsCount: number): InferenceAdjust {
  if (test === 'anova' || (valuesCount > 1 && groupsCount >= 1)) return 'holm'
  return 'none'
}

export function hydrateInferenceOptions(raw?: InferenceOptions | null): InferenceOptions {
  const test: InferenceTest = isInferenceTest(raw?.test) ? raw.test : 'welch_t'
  const meta = getInferenceTestMeta(test)
  const alternative: InferenceAlternative =
    meta.supportsOneSided && (raw?.alternative === 'less' || raw?.alternative === 'greater')
      ? raw.alternative
      : 'two.sided'
  const adjust: InferenceAdjust =
    raw?.adjust === 'holm' || raw?.adjust === 'bh' || raw?.adjust === 'none'
      ? raw.adjust
      : test === 'anova'
        ? 'holm'
        : 'none'
  const alpha = typeof raw?.alpha === 'number' && Number.isFinite(raw.alpha) && raw.alpha > 0 && raw.alpha < 1 ? raw.alpha : 0.05
  return {
    test,
    alternative,
    adjust,
    alpha,
    pairId: raw?.pairId ?? '',
    postHoc: raw?.postHoc ?? true,
    resamples: raw?.resamples ?? 0,
    seed: raw?.seed ?? 0,
  }
}

/**
 * Produces the canonical InferenceOptions sent to the Go backend and hashed in
 * recipeKey(), matching normalizeInference() in analysis_inference.go.
 */
export function normalizeInferenceOptions(
  raw: InferenceOptions | null | undefined,
  valuesCount: number,
  groupsCount: number,
): InferenceOptions {
  const test = raw?.test ?? 'welch_t'
  const meta = getInferenceTestMeta(test)
  const alternative = raw?.alternative || 'two.sided'
  const alpha = raw?.alpha === undefined || raw.alpha === 0 ? 0.05 : raw.alpha
  const adjust = raw?.adjust || defaultInferenceAdjust(test, valuesCount, groupsCount)
  const out: InferenceOptions = {
    test,
    alternative: meta.supportsOneSided ? alternative : 'two.sided',
    adjust,
    alpha,
  }
  if (meta.supportsPairId && raw?.pairId?.trim()) {
    out.pairId = raw.pairId.trim()
  }
  if (meta.supportsPostHoc) {
    out.postHoc = raw?.postHoc ?? true
  }
  const resamples = raw?.resamples ?? 0
  if (meta.supportsResampling && resamples !== 0) {
    out.resamples = resamples
    if (raw?.seed) out.seed = raw.seed
  }
  return out
}

/** Describes the exact backend input contract for each test family. */
export interface InferenceRoleContract {
  mode: 'long_or_wide' | 'paired' | 'anova' | 'categorical'
  allowLong: boolean
  allowWide: boolean
  wideValuesMin: number
  wideValuesMax: number
  longValuesMin: number
  longValuesMax: number
  maxGroups: number
  pairIdRequiredInLong: boolean
  pairIdOptionalInWide: boolean
  summary: string
}

export function inferenceRoleContract(test: InferenceTest): InferenceRoleContract {
  switch (test) {
    case 'welch_t':
    case 'student_t':
    case 'mann_whitney':
      return {
        mode: 'long_or_wide',
        allowLong: true,
        allowWide: true,
        wideValuesMin: 2,
        wideValuesMax: 2,
        longValuesMin: 1,
        longValuesMax: 16,
        maxGroups: 1,
        pairIdRequiredInLong: false,
        pairIdOptionalInWide: false,
        summary: 'Use 1 two-level Group column + 1–16 numeric Value columns (long), or 2 numeric Value columns with no Group (wide).',
      }
    case 'paired_t':
    case 'wilcoxon_signed':
      return {
        mode: 'paired',
        allowLong: true,
        allowWide: true,
        wideValuesMin: 2,
        wideValuesMax: 2,
        longValuesMin: 1,
        longValuesMax: 16,
        maxGroups: 1,
        pairIdRequiredInLong: true,
        pairIdOptionalInWide: true,
        summary: 'Use 2 matched numeric columns (wide, optional Pair ID), or 1 condition Group + Pair ID + 1–16 numeric Value columns (long).',
      }
    case 'anova':
      return {
        mode: 'anova',
        allowLong: true,
        allowWide: true,
        wideValuesMin: 2,
        wideValuesMax: 16,
        longValuesMin: 1,
        longValuesMax: 16,
        maxGroups: 1,
        pairIdRequiredInLong: false,
        pairIdOptionalInWide: false,
        summary: 'Use 1 Group column + 1–16 numeric Value columns (long), or 2–16 numeric group columns with no Group (wide).',
      }
    case 'chi_square':
    case 'fisher_exact':
      return {
        mode: 'categorical',
        allowLong: false,
        allowWide: false,
        wideValuesMin: 2,
        wideValuesMax: 2,
        longValuesMin: 2,
        longValuesMax: 2,
        maxGroups: 4,
        pairIdRequiredInLong: false,
        pairIdOptionalInWide: false,
        summary:
          test === 'fisher_exact'
            ? 'Choose 2 binary categorical columns (2×2 table) and 0–4 optional strata columns.'
            : 'Choose 2 categorical columns (row & column) and 0–4 optional strata columns.',
      }
  }
}

// ----------------------------------------------------------------- Formatting

export function formatInferenceNumber(v: number | null | undefined, full = false): string {
  if (v == null || !Number.isFinite(v)) return '—'
  if (full) return String(v)
  if (v === 0) return '0'
  const abs = Math.abs(v)
  if (abs >= 1e6 || abs < 1e-4) return v.toExponential(3)
  return numberText(Number(v.toPrecision(5)))
}

export function formatPValue(p: number | null | undefined, full = false): string {
  if (p == null || !Number.isFinite(p)) return '—'
  if (full) return String(p)
  if (p === 0) return '< 1e-300'
  if (p < 1e-4) return p.toExponential(2)
  return Number(p.toPrecision(4)).toString()
}

export function formatLogP(logP: number | null | undefined, full = false): string {
  if (logP == null || !Number.isFinite(logP)) return '—'
  if (full) return String(logP)
  return Number(logP.toFixed(3)).toString()
}

export function formatDF(df1?: number | null, df2?: number | null, full = false): string {
  if (df1 == null || !Number.isFinite(df1)) return '—'
  const fmt = (n: number) => (full ? String(n) : Number.isInteger(n) ? String(n) : Number(n.toFixed(2)).toString())
  if (df2 != null && Number.isFinite(df2)) return `${fmt(df1)}, ${fmt(df2)}`
  return fmt(df1)
}

export function formatCI(
  lo: number | null | undefined,
  hi: number | null | undefined,
  alternative = 'two.sided',
  full = false,
): string {
  const hasLo = lo != null && Number.isFinite(lo)
  const hasHi = hi != null && Number.isFinite(hi)
  if (!hasLo && !hasHi) return '—'
  if (hasLo && hasHi) return `[${formatInferenceNumber(lo, full)}, ${formatInferenceNumber(hi, full)}]`
  if (hasLo && alternative === 'greater') return `[${formatInferenceNumber(lo, full)}, ∞)`
  if (hasHi && alternative === 'less') return `(−∞, ${formatInferenceNumber(hi, full)}]`
  return `[${hasLo ? formatInferenceNumber(lo, full) : '−∞'}, ${hasHi ? formatInferenceNumber(hi, full) : '∞'}]`
}

export function effectLabel(effectName?: string): string {
  if (!effectName) return 'Effect'
  return Object.hasOwn(INFERENCE_EFFECT_LABELS, effectName) ? INFERENCE_EFFECT_LABELS[effectName] : effectName
}

export function approximationLabel(approx?: string): string {
  if (!approx) return ''
  return Object.hasOwn(INFERENCE_APPROX_LABELS, approx) ? INFERENCE_APPROX_LABELS[approx] : approx.replaceAll('_', ' ')
}

export function cleanCategoryToken(raw: string): string {
  if (!raw) return ''
  return raw
    .replace(/\b(?:text|number|bool):/g, '')
    .replace(/\bempty:/g, '(Blank)')
}

export function statisticSymbol(name?: string): string {
  if (!name) return ''
  if (name === 'chi2') return 'χ²'
  if (name === 'oddsRatio') return 'OR'
  return name
}

export function inferenceRowLabel(row: AnalysisRow): string {
  if (row.metric === 'anova_contrast' && row.other) {
    return `${row.field} · ${cleanCategoryToken(row.other)}`
  }
  if (row.other) {
    return `${row.field} · ${cleanCategoryToken(row.other)}`
  }
  if (row.group?.length) {
    return `${row.field} · ${row.group.map(cleanCategoryToken).join(' / ')}`
  }
  return row.field
}

// --------------------------------------------------- Forest-plot SVG geometry

export interface ForestPlotRow {
  rowIndex: number
  label: string
  sublabel: string
  effectName: string
  effect: number
  lower: number | null
  upper: number | null
  isBootstrap: boolean
  oneSided: 'none' | 'greater' | 'less'
  xEffect: number
  xLower: number | null
  xUpper: number | null
  y: number
  pValue: number | null
  adjustedP: number | null
  significant: boolean
}

export interface ForestPlotTick {
  value: number
  x: number
  label: string
}

export interface ForestPlotScene {
  width: number
  height: number
  plot: { left: number; top: number; width: number; height: number }
  nullValue: number
  nullX: number
  logScale: boolean
  domainMin: number
  domainMax: number
  confidenceLabel: string
  effectAxisLabel: string
  ticks: ForestPlotTick[]
  rows: ForestPlotRow[]
}

function niceTicks(min: number, max: number, count = 5): number[] {
  const span = max - min
  if (!(span > 0) || !Number.isFinite(span)) return [min]
  const raw = span / count
  const mag = Math.pow(10, Math.floor(Math.log10(raw)))
  const step = [1, 2, 2.5, 5, 10].map(m => m * mag).find(s => s >= raw) ?? raw
  const start = Math.ceil(min / step - 1e-9) * step
  const ticks: number[] = []
  for (let v = start; ticks.length < 10 && v <= max + step * 1e-6; v += step) {
    const clean = Math.abs(v) < step * 1e-9 ? 0 : Number(v.toPrecision(10))
    ticks.push(clean)
  }
  return ticks.length ? ticks : [min, max]
}

/**
 * Builds an accessible SVG forest-plot layout of effect estimates and (1-alpha)
 * confidence intervals (or bootstrap CIs / odds ratio points), always keeping
 * the null-effect vertical reference line (0 or odds ratio 1) inside the domain.
 */
export function buildForestPlotScene(
  rows: readonly AnalysisRow[],
  fallbackAlpha = 0.05,
): ForestPlotScene | null {
  interface Candidate {
    rowIndex: number
    label: string
    sublabel: string
    effectName: string
    effect: number
    lower: number | null
    upper: number | null
    isBootstrap: boolean
    oneSided: 'none' | 'greater' | 'less'
    pValue: number | null
    adjustedP: number | null
    alpha: number
  }

  const candidates: Candidate[] = []
  for (let i = 0; i < rows.length; i++) {
    const row = rows[i]
    const inf = row.inference
    if (!inf || inf.effect == null || !Number.isFinite(inf.effect)) continue
    const hasAnalyticCI =
      (inf.ciLower != null && Number.isFinite(inf.ciLower)) ||
      (inf.ciUpper != null && Number.isFinite(inf.ciUpper))
    const hasBootstrapCI =
      !hasAnalyticCI &&
      ((inf.bootstrapLower != null && Number.isFinite(inf.bootstrapLower)) ||
        (inf.bootstrapUpper != null && Number.isFinite(inf.bootstrapUpper)))
    const isOddsRatioPoint = inf.effectName === 'oddsRatio' && inf.effect >= 0

    if (!hasAnalyticCI && !hasBootstrapCI && !isOddsRatioPoint) continue

    const lo = hasAnalyticCI ? (inf.ciLower ?? null) : hasBootstrapCI ? (inf.bootstrapLower ?? null) : null
    const hi = hasAnalyticCI ? (inf.ciUpper ?? null) : hasBootstrapCI ? (inf.bootstrapUpper ?? null) : null
    const oneSided: 'none' | 'greater' | 'less' =
      lo != null && hi == null ? 'greater' : hi != null && lo == null ? 'less' : 'none'

    const sublabel =
      row.metric === 'anova_contrast'
        ? 'Welch contrast'
        : hasBootstrapCI
          ? `${effectLabel(inf.effectName)} (bootstrap)`
          : effectLabel(inf.effectName)

    candidates.push({
      rowIndex: i,
      label: inferenceRowLabel(row),
      sublabel,
      effectName: inf.effectName ?? '',
      effect: inf.effect,
      lower: lo != null && Number.isFinite(lo) ? lo : null,
      upper: hi != null && Number.isFinite(hi) ? hi : null,
      isBootstrap: hasBootstrapCI,
      oneSided,
      pValue: inf.pValue ?? null,
      adjustedP: inf.adjustedP ?? null,
      alpha: inf.alpha > 0 && inf.alpha < 1 ? inf.alpha : fallbackAlpha,
    })
  }

  if (!candidates.length) return null

  const allOddsRatio = candidates.every(c => c.effectName === 'oddsRatio')
  const nullValue = allOddsRatio ? 1 : 0
  const allPositive = allOddsRatio && candidates.every(c => c.effect > 0 && (c.lower == null || c.lower > 0) && (c.upper == null || c.upper > 0))
  const vals: number[] = [nullValue]
  for (const c of candidates) {
    vals.push(c.effect)
    if (c.lower != null) vals.push(c.lower)
    if (c.upper != null) vals.push(c.upper)
  }
  const rawMin = Math.min(...vals)
  const rawMax = Math.max(...vals)
  const logScale = allPositive && rawMax / Math.max(1e-9, rawMin) >= 10

  const toDomain = (v: number) => (logScale ? Math.log10(v) : v)
  let dMin = toDomain(rawMin)
  let dMax = toDomain(rawMax)
  if (dMax - dMin < 1e-9) {
    const pad = logScale ? 0.5 : Math.max(1, Math.abs(dMin) * 0.25)
    dMin -= pad
    dMax += pad
  } else {
    const pad = (dMax - dMin) * 0.14
    dMin -= pad
    dMax += pad
  }

  const width = 560
  const rowHeight = 36
  const plotLeft = 176
  const plotRight = 24
  const plotTop = 26
  const plotBottom = 38
  const plotWidth = width - plotLeft - plotRight
  const plotHeight = Math.max(rowHeight, candidates.length * rowHeight)
  const height = plotTop + plotHeight + plotBottom

  const mapX = (v: number) => {
    const dv = toDomain(v)
    const ratio = (dv - dMin) / (dMax - dMin)
    return plotLeft + Math.max(0, Math.min(1, ratio)) * plotWidth
  }

  const nullX = mapX(nullValue)
  const tickValues = logScale
    ? niceTicks(dMin, dMax, 4).map(exp => Math.pow(10, exp))
    : niceTicks(dMin, dMax, 5)
  const ticks: ForestPlotTick[] = tickValues.map(value => ({
    value,
    x: mapX(value),
    label: formatInferenceNumber(value),
  }))

  const alpha = candidates[0].alpha
  const pct = Number(((1 - alpha) * 100).toPrecision(4))
  const effectAxisLabel = allOddsRatio
    ? `Odds ratio (null = 1${logScale ? ', log₁₀ scale' : ''})`
    : `${effectLabel(candidates[0].effectName)} (null = 0)`

  const plotRows: ForestPlotRow[] = candidates.map((c, idx) => {
    const y = plotTop + (idx + 0.5) * rowHeight
    const xEffect = mapX(c.effect)
    const xLower = c.lower != null ? mapX(c.lower) : c.oneSided === 'less' ? plotLeft : null
    const xUpper = c.upper != null ? mapX(c.upper) : c.oneSided === 'greater' ? plotLeft + plotWidth : null
    const effP = c.adjustedP ?? c.pValue
    return {
      rowIndex: c.rowIndex,
      label: c.label,
      sublabel: c.sublabel,
      effectName: c.effectName,
      effect: c.effect,
      lower: c.lower,
      upper: c.upper,
      isBootstrap: c.isBootstrap,
      oneSided: c.oneSided,
      xEffect,
      xLower,
      xUpper,
      y,
      pValue: c.pValue,
      adjustedP: c.adjustedP,
      significant: effP != null && effP < c.alpha,
    }
  })

  return {
    width,
    height,
    plot: { left: plotLeft, top: plotTop, width: plotWidth, height: plotHeight },
    nullValue,
    nullX,
    logScale,
    domainMin: logScale ? Math.pow(10, dMin) : dMin,
    domainMax: logScale ? Math.pow(10, dMax) : dMax,
    confidenceLabel: `${pct}% CI`,
    effectAxisLabel,
    ticks,
    rows: plotRows,
  }
}
