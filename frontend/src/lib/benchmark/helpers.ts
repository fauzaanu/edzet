// Pure Benchmark helpers: no Svelte runes of their own; model grouping reuses the Model Picker.

import type { Model } from '../api/ai'
import type { HarnessId } from '../ai/providers'
import {
  effortForLevel, groupProviderModels, pickInitialLevel, resolveRawModelId,
  type ModelEntry, type ThinkingLevel,
} from '../ai/modelPicker'

export type Size = 'quick' | 'standard' | 'full'
export type Task = 'mt' | 'classification' | 'ner' | 'qa' | 'ocr' | 'writing'
/** Run order of tasks; labels match the Leaderboard and Inspect filters. */
export const TASK_ORDER: readonly string[] = ['mt', 'classification', 'ner', 'qa', 'ocr', 'writing']
export const TASK_NAMES: Record<string, string> = {
  mt: 'Translation', classification: 'Classification', ner: 'NER', qa: 'QA', ocr: 'OCR', writing: 'Writing',
}
export const FENVARU_URL = 'https://github.com/muhammedjailam/fenvaru'
export const FENVARU_TASKS: readonly string[] = ['mt', 'classification', 'ner', 'qa']
export const MAX_TARGETS = 16

const EFFORT_ORDER = ['minimal', 'low', 'medium', 'high', 'xhigh', 'extra', 'max']

/** Starts at `low`, else the lowest reported level, else '' when the model has none. */
export function defaultEffort(efforts: readonly string[] | null | undefined): string {
  const list = (efforts ?? []).filter(Boolean)
  if (!list.length) return ''
  if (list.includes('low')) return 'low'
  const rank = (effort: string) => {
    const index = EFFORT_ORDER.indexOf(effort.toLowerCase())
    return index < 0 ? EFFORT_ORDER.length : index
  }
  return [...list].sort((a, b) => rank(a) - rank(b))[0]
}

export interface SizeCounts { id: string; perTask: number; writing: number; ocr?: number }

/** Items per target for one size and task selection. `available` caps a task at its dataset size. */
export function itemsPerTarget(
  size: string, tasks: readonly string[], sizes: readonly SizeCounts[],
  available: Partial<Record<string, number>> = {}, customOcrCount = 0,
): number {
  const info = sizes.find(item => item.id === size)
  if (!info) return 0
  let total = 0
  for (const task of tasks) {
    if (task === 'writing') { total += info.writing; continue }
    if (task === 'ocr') { total += (info.ocr ?? 0) + Math.max(0, customOcrCount); continue }
    const cap = available[task]
    if (size === 'full') total += cap ?? info.perTask
    else total += cap !== undefined && cap > 0 ? Math.min(info.perTask, cap) : info.perTask
  }
  return total
}

export function totalTurns(targets: number, perTarget: number): number {
  return Math.max(0, targets) * Math.max(0, perTarget)
}

export type SortKey = 'overall' | 'mt' | 'classification' | 'ner' | 'qa' | 'ocr' | 'ocrNorm' | 'ocrWord' |
  'writingHygiene' | 'thaana' | 'arena' | 'latency'

export interface ScoreRow {
  targetKey: string
  overallScore: number | null
  mtScore: number | null
  classificationScore: number | null
  nerScore: number | null
  qaScore: number | null
  ocrScore?: number | null
  ocrNormScore?: number | null
  ocrWordScore?: number | null
  writingHygiene?: number | null
  thaanaHygiene: number | null
  arenaElo: number
  arenaVotes: number
  avgLatencyMs: number
}

function sortValue(row: ScoreRow, key: SortKey): number | null {
  switch (key) {
    case 'overall': return row.overallScore
    case 'mt': return row.mtScore
    case 'classification': return row.classificationScore
    case 'ner': return row.nerScore
    case 'qa': return row.qaScore
    case 'ocr': return row.ocrScore ?? null
    case 'ocrNorm': return row.ocrNormScore ?? null
    case 'ocrWord': return row.ocrWordScore ?? null
    case 'writingHygiene': return row.writingHygiene ?? null
    case 'thaana': return row.thaanaHygiene
    case 'arena': return row.arenaVotes > 0 ? row.arenaElo : null
    case 'latency': return row.avgLatencyMs > 0 ? row.avgLatencyMs : null
  }
}

/**
 * Best first: higher scores, lower latency. Unmeasured values sink, ties fall
 * back to overall score and then the original order.
 */
export function sortScorecards<T extends ScoreRow>(rows: readonly T[], key: SortKey = 'overall'): T[] {
  const lowerIsBetter = key === 'latency'
  return rows.map((row, index) => ({ row, index })).sort((a, b) => {
    const va = sortValue(a.row, key), vb = sortValue(b.row, key)
    if (va !== vb) {
      if (va === null) return 1
      if (vb === null) return -1
      return lowerIsBetter ? va - vb : vb - va
    }
    if (key !== 'overall') {
      const oa = a.row.overallScore, ob = b.row.overallScore
      if (oa !== ob) {
        if (oa === null) return 1
        if (ob === null) return -1
        return ob - oa
      }
    }
    return a.index - b.index
  }).map(entry => entry.row)
}

export interface PairState { pairId: string; vote: string; revealed: boolean }

export const isVoted = (pair: PairState) => pair.revealed || pair.vote !== ''

export function arenaProgress(pairs: readonly PairState[]): { voted: number; total: number } {
  return { voted: pairs.filter(isVoted).length, total: pairs.length }
}

export function hasUnvoted(pairs: readonly PairState[]): boolean {
  return pairs.some(pair => !isVoted(pair))
}

/** Index of the next unvoted pair after `from` (wrapping), or -1 when all are voted. */
export function nextUnvoted(pairs: readonly PairState[], from = -1): number {
  for (let step = 1; step <= pairs.length; step++) {
    const index = (from + step + pairs.length) % pairs.length
    if (!isVoted(pairs[index])) return index
  }
  return -1
}

export function formatScore(value: number | null | undefined): string {
  return value === null || value === undefined || !Number.isFinite(value) ? '–' : value.toFixed(1)
}

export function formatLatency(ms: number | null | undefined): string {
  if (!ms || ms <= 0 || !Number.isFinite(ms)) return '–'
  if (ms < 1000) return Math.round(ms) + 'ms'
  const seconds = ms / 1000
  return (seconds < 100 ? seconds.toFixed(1) : Math.round(seconds).toString()) + 's'
}

export function formatSpeed(charsPerSec: number | null | undefined): string {
  if (!charsPerSec || charsPerSec <= 0 || !Number.isFinite(charsPerSec)) return '–'
  return (charsPerSec < 10 ? charsPerSec.toFixed(1) : Math.round(charsPerSec).toString()) + ' ch/s'
}

export function formatElapsed(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const hours = Math.floor(total / 3600), minutes = Math.floor(total / 60) % 60, seconds = total % 60
  const pad = (n: number) => n.toString().padStart(2, '0')
  return hours ? `${hours}:${pad(minutes)}:${pad(seconds)}` : `${minutes}:${pad(seconds)}`
}

export interface HygieneStats {
  thaanaRatio: number
  validFiliRatio: number
  foreignLeakCount: number
  hygieneScore: number
}

/** Ratios may come as 0–1 or 0–100. */
function percent(value: number): string {
  const scaled = value <= 1 ? value * 100 : value
  return Math.round(scaled) + '%'
}

export function hygieneSummary(stats: HygieneStats | null | undefined): string {
  if (!stats) return ''
  const leaks = stats.foreignLeakCount
  return `Thaana ${percent(stats.thaanaRatio)} · fili ${percent(stats.validFiliRatio)} · ` +
    (leaks === 1 ? '1 leak' : `${leaks} leaks`)
}

export function targetKey(target: { harness: string; model: string; effort: string }): string {
  return `${target.harness}|${target.model}|${target.effort}`
}

const ORCHESTRATOR = /orchestrator/i

/** Models a benchmark can target: no Default, no image-only models and no orchestrators. */
export function benchmarkModels(models: readonly Model[] | null | undefined): Model[] {
  return (models ?? []).filter(model => model.id.trim() !== '' && !model.imageOnly &&
    !ORCHESTRATOR.test(model.id) && !ORCHESTRATOR.test(model.label ?? ''))
}

/** One row per real model, with level variants collapsed into a Thinking Level choice. */
export function benchmarkEntries(harness: HarnessId, models: readonly Model[] | null | undefined): ModelEntry[] {
  return groupProviderModels(harness, benchmarkModels(models)).filter(entry => !entry.isDefault)
}

/** The exact model ID and effort a run sends for an entry at a Thinking Level. */
export function benchmarkTarget(entry: ModelEntry, level: ThinkingLevel): { model: string; effort: string } {
  const use = entry.levels.length ? pickInitialLevel(entry, level) : level
  return { model: resolveRawModelId(entry, use), effort: effortForLevel(entry, use) }
}

const LEVEL_LABELS: Record<string, string> = {
  minimal: 'Minimal', low: 'Low', medium: 'Medium', high: 'High', xhigh: 'Extra', extra: 'Extra', max: 'Max',
}
const LEVEL_SUFFIX = /-(minimal|low|medium|high|xhigh|extra|max)$/i
const LABEL_SUFFIX = /\s*\((minimal|low|medium|high|extra|max)\)\s*$/i

/** One clean name and Thinking Level pill for a target, from its effort or its model's level variant. */
export function targetDisplay(target: { model: string; modelLabel?: string; effort?: string }): { name: string; level: string } {
  const name = (target.modelLabel || target.model || 'Default').replace(LABEL_SUFFIX, '').trim() || 'Default'
  const raw = (target.effort || target.model.match(LEVEL_SUFFIX)?.[1] || '').toLowerCase()
  return { name, level: LEVEL_LABELS[raw] ?? (raw ? raw[0].toUpperCase() + raw.slice(1) : '') }
}

/** True when a run includes any FENVARU task, so its results carry the FENVARU credit. */
export function includesFenvaru(tasks: readonly string[] | null | undefined): boolean {
  return (tasks ?? []).some(task => FENVARU_TASKS.includes(task))
}

/** Suite names for a run's subtitle, e.g. `FENVARU · Dhivehi OCR · Writing Arena`. */
export function runSuitesLabel(tasks: readonly string[] | null | undefined, separator = ' · '): string {
  const list = tasks ?? []
  return [
    includesFenvaru(list) ? 'FENVARU' : '',
    list.includes('ocr') ? 'Dhivehi OCR' : '',
    list.includes('writing') ? 'Writing Arena' : '',
  ].filter(Boolean).join(separator)
}

/** A benchmark: FENVARU (4 tasks), Dhivehi OCR or Writing Arena. Scores never mix across suites. */
export type BenchmarkSuite = 'fenvaru' | 'ocr' | 'writing'
export const SUITE_ORDER: readonly BenchmarkSuite[] = ['fenvaru', 'ocr', 'writing']
export const SUITE_NAMES: Record<BenchmarkSuite, string> = { fenvaru: 'FENVARU', ocr: 'Dhivehi OCR', writing: 'Writing Arena' }

/** The tasks that belong to one suite. */
export function suiteTasks(suite: BenchmarkSuite): string[] {
  return suite === 'fenvaru' ? [...FENVARU_TASKS] : [suite]
}

/** The suites present in a run, in suite order. Older runs may hold several. */
export function runSuites(tasks: readonly string[] | null | undefined): BenchmarkSuite[] {
  const list = tasks ?? []
  return SUITE_ORDER.filter(suite => suiteTasks(suite).some(task => list.includes(task)))
}

/** The leaderboard's default sort for a suite. */
export function defaultSort(suite: BenchmarkSuite, arenaVisible = false): SortKey {
  if (suite === 'ocr') return 'ocr'
  if (suite === 'writing') return arenaVisible ? 'arena' : 'writingHygiene'
  return 'overall'
}
