import type { Model } from '../api/ai'
import { apiProviders, isLocalProvider, providers, type HarnessId } from './providers'

export type ThinkingLevel = 'low' | 'medium' | 'high' | 'extra' | 'max'
/** A model's level variants, plus `default` for its bare ID without a level suffix. */
export type VariantKey = ThinkingLevel | 'default'

export const THINKING_LEVEL_ORDER: readonly ThinkingLevel[] = ['low', 'medium', 'high', 'extra', 'max']

/** The provider reasoning effort each Thinking Level sends to the backend. */
export const LEVEL_EFFORT: Record<ThinkingLevel, string> = {
  low: 'low',
  medium: 'medium',
  high: 'high',
  extra: 'xhigh',
  max: 'max',
}

export const THINKING_LABELS: Record<ThinkingLevel, string> = {
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  extra: 'Extra',
  max: 'Max',
}

export interface ModelVariant {
  id: string
  label: string
}

export interface ModelEntry {
  harness: HarnessId
  baseId: string
  label: string
  shortLabel: string
  rawModelId: string
  isDefault: boolean
  hasExplicitVariants: boolean
  variants: Partial<Record<VariantKey, ModelVariant>>
  levels: ThinkingLevel[]
  /** Reasoning efforts the provider accepts for a model without effort variants. */
  efforts: string[]
}

const FAVORITES_STORAGE_KEY = 'edzet.model-favorites.v1'
const THINKING_STORAGE_KEY = 'edzet.model-thinking.v1'

const VARIANT_ID_PATTERN = /^(.*?)[-_](low|medium|high|extra|xhigh|max)$/i
const VARIANT_LABEL_PATTERN = /\s*(?:\((low|medium|high|extra|xhigh|extra\s*high|max)\)|[-–—]\s*(low|medium|high|extra|xhigh|extra\s*high|max)|\b(low|medium|high|extra|xhigh|max))$/i

function normalizeLevelToken(token: string): ThinkingLevel | null {
  const clean = token.toLowerCase().replace(/\s+/g, '')
  if (clean === 'low') return 'low'
  if (clean === 'medium') return 'medium'
  if (clean === 'high') return 'high'
  if (clean === 'extra' || clean === 'xhigh' || clean === 'extrahigh') return 'extra'
  if (clean === 'max') return 'max'
  return null
}

/**
 * Extracts an explicit thinking-level suffix (such as `-low`, `-medium`, `-high`,
 * `-extra`, `-xhigh`) from a raw model ID and its display label.
 */
export function parseVariantId(
  id: string,
  label: string,
): { baseId: string; baseLabel: string; level: ThinkingLevel | null } {
  const trimmedId = id.trim()
  const trimmedLabel = (label || trimmedId).trim()
  if (!trimmedId) return { baseId: '', baseLabel: trimmedLabel || 'Default', level: null }

  const match = VARIANT_ID_PATTERN.exec(trimmedId)
  if (!match || !match[1]) {
    return { baseId: trimmedId, baseLabel: trimmedLabel, level: null }
  }

  const level = normalizeLevelToken(match[2])
  if (!level) {
    return { baseId: trimmedId, baseLabel: trimmedLabel, level: null }
  }

  const baseId = match[1]
  let baseLabel = trimmedLabel
  const labelMatch = VARIANT_LABEL_PATTERN.exec(trimmedLabel)
  if (labelMatch) {
    const matchedToken = labelMatch[1] || labelMatch[2] || labelMatch[3] || ''
    if (normalizeLevelToken(matchedToken) === level) {
      baseLabel = trimmedLabel.slice(0, labelMatch.index).trim() || baseId
    }
  } else if (trimmedLabel === trimmedId) {
    baseLabel = baseId
  }

  return { baseId, baseLabel, level }
}

/** Produces a concise header label for the Thinking Level column. */
export function shortModelName(label: string, baseId = ''): string {
  const clean = (label || baseId || 'Default').trim()
  if (!baseId && clean.toLowerCase() === 'default') return 'Default'
  // A provider's own name leads some of its labels ("Acme Auto"): drop it.
  for (const provider of providers) {
    const prefix = provider.label + ' '
    if (clean.length > prefix.length && clean.toLowerCase().startsWith(prefix.toLowerCase())) return clean.slice(prefix.length).trim()
  }
  const withoutVendor = clean.replace(/^(?:Gemini|Claude|OpenAI|Google|Anthropic)\s+/i, '').trim()
  if (withoutVendor) return withoutVendor
  if (clean.includes('/')) {
    const slug = clean.split('/').at(-1)?.trim()
    if (slug) return slug
  }
  return clean
}

/**
 * Lists the Thinking Levels a model without effort variants really supports:
 * only the levels whose effort the provider reports for that model. A model
 * with no reported efforts offers no Thinking Level at all.
 */
export function levelsForEfforts(efforts: readonly string[] | null | undefined): ThinkingLevel[] {
  return THINKING_LEVEL_ORDER.filter(level => efforts?.includes(LEVEL_EFFORT[level]))
}

/**
 * The effort to send with a run. Every model that takes levels gets one; it is
 * empty only for the Default model, for models whose ID already carries the
 * level, and for models without levels.
 */
export function effortForLevel(entry: ModelEntry | undefined, level: ThinkingLevel): string {
  if (!entry || entry.isDefault || entry.hasExplicitVariants) return ''
  const effort = LEVEL_EFFORT[level]
  return entry.levels.includes(level) && entry.efforts.includes(effort) ? effort : ''
}

/**
 * Normalizes and groups discovered models for a single harness so explicit level
 * variants (like `gemini-4-hydrogen-low` / `-high`) collapse into one selectable
 * model row with Thinking Level options.
 */
export function groupProviderModels(harness: HarnessId, models: readonly Model[]): ModelEntry[] {
  const entries: ModelEntry[] = []
  const byBaseId = new Map<string, ModelEntry>()

  const hasDefault = models.some(model => model.id === '')
  if (!hasDefault) {
    entries.push({
      harness,
      baseId: '',
      label: 'Default',
      shortLabel: 'Default',
      rawModelId: '',
      isDefault: true,
      hasExplicitVariants: false,
      variants: {},
      levels: [],
      efforts: [],
    })
  }

  for (const model of models) {
    if (model.imageOnly) continue
    if (model.id === '') {
      entries.push({
        harness,
        baseId: '',
        label: model.label?.trim() || 'Default',
        shortLabel: 'Default',
        rawModelId: '',
        isDefault: true,
        hasExplicitVariants: false,
        variants: {},
        levels: [],
        efforts: [],
      })
      continue
    }

    const { baseId, baseLabel, level } = parseVariantId(model.id, model.label)
    let entry = byBaseId.get(baseId)
    if (!entry) {
      entry = {
        harness,
        baseId,
        label: baseLabel,
        shortLabel: shortModelName(baseLabel, baseId),
        rawModelId: model.id,
        isDefault: false,
        hasExplicitVariants: level !== null,
        variants: {},
        levels: [],
        efforts: [],
      }
      byBaseId.set(baseId, entry)
      entries.push(entry)
    }

    if (level) {
      entry.hasExplicitVariants = true
      if (!entry.variants[level]) {
        entry.variants[level] = { id: model.id, label: model.label || model.id }
      }
    } else {
      entry.label = model.label?.trim() || entry.label
      entry.shortLabel = shortModelName(entry.label, baseId)
      entry.rawModelId = model.id
      entry.variants.default = { id: model.id, label: model.label || model.id }
      entry.efforts = [...(model.efforts ?? [])]
    }
  }

  for (const entry of entries) {
    if (entry.isDefault) continue
    if (entry.hasExplicitVariants) {
      const present = THINKING_LEVEL_ORDER.filter(level => Boolean(entry.variants[level]))
      entry.levels = present
      entry.rawModelId = resolveRawModelId(entry, pickInitialLevel(entry))
    } else {
      entry.levels = levelsForEfforts(entry.efforts)
    }
  }

  return entries
}

/**
 * The level a run uses: the user's saved pick when the model offers it,
 * otherwise Low, or the model's lowest level when it has no Low.
 */
export function pickInitialLevel(entry: ModelEntry, savedLevel?: ThinkingLevel): ThinkingLevel {
  if (savedLevel && entry.levels.includes(savedLevel)) return savedLevel
  if (entry.levels.includes('low')) return 'low'
  return entry.levels[0] ?? 'low'
}

/**
 * Resolves the exact raw model ID to send to the Go backend for a given entry
 * and thinking level without mutating non-variant IDs.
 */
export function resolveRawModelId(entry: ModelEntry, level: ThinkingLevel): string {
  if (entry.isDefault) return ''
  if (entry.hasExplicitVariants) {
    const exact = entry.variants[level] ?? entry.variants[pickInitialLevel(entry)]
    return exact?.id ?? entry.variants.default?.id ?? entry.rawModelId
  }
  return entry.rawModelId
}

/**
 * Finds the grouped ModelEntry and active ThinkingLevel matching a raw model ID
 * currently persisted in the assistant store.
 */
export function findEntryAndLevel(
  entries: readonly ModelEntry[],
  rawModelId: string,
  savedLevel?: ThinkingLevel,
): { entry: ModelEntry | undefined; level: ThinkingLevel } {
  if (!rawModelId) {
    const def = entries.find(item => item.isDefault) ?? entries[0]
    return { entry: def, level: def ? pickInitialLevel(def, savedLevel) : 'low' }
  }

  for (const entry of entries) {
    if (entry.hasExplicitVariants) {
      for (const level of THINKING_LEVEL_ORDER) {
        if (entry.variants[level]?.id === rawModelId) {
          return { entry, level }
        }
      }
    }
    if (entry.rawModelId === rawModelId || entry.baseId === rawModelId) {
      return { entry, level: pickInitialLevel(entry, savedLevel) }
    }
  }

  return { entry: undefined, level: savedLevel ?? 'low' }
}

export interface DhivehiFit {
  /** Every Gemini and Claude model, from any provider, writes Dhivehi well. */
  great: boolean
  /** `best` is Gemini Hydrogen at Low thinking; `cheapest` is Claude Haiku. */
  rank: 'best' | 'cheapest' | ''
}

/**
 * Marks the models that are great at Dhivehi: all Gemini and Claude models,
 * whichever provider offers them (Claude Code models are all Claude). Claude
 * Haiku is the cheapest of them and Gemini Hydrogen, at Low thinking, is the
 * best overall.
 */
export function dhivehiFit(entry: Pick<ModelEntry, 'harness' | 'baseId' | 'label' | 'isDefault'>): DhivehiFit {
  if (entry.isDefault) return { great: false, rank: '' }
  const text = `${entry.baseId} ${entry.label}`.toLowerCase()
  const gemini = /\bgemini\b/.test(text)
  const claude = entry.harness === 'claude' || /\bclaude\b/.test(text)
  if (!gemini && !claude) return { great: false, rank: '' }
  if (gemini && /hydrogen/.test(text)) return { great: true, rank: 'best' }
  if (claude && /haiku/.test(text)) return { great: true, rank: 'cheapest' }
  return { great: true, rank: '' }
}

export function favoriteKey(harness: HarnessId, baseId: string): string {
  return `${harness}:${baseId}`
}

export function thinkingKey(harness: HarnessId, baseId: string): string {
  return `${harness}:${baseId}`
}

function providerLabel(harness: HarnessId): string {
  return providers.find(item => item.id === harness)?.label ?? harness
}

/** Words a writer may type for what a model is good at, next to its names. */
function fitWords(entry: ModelEntry): string {
  const fit = dhivehiFit(entry)
  if (!fit.great) return ''
  return 'dhivehi thaana ދިވެހި ތާނަ' + (fit.rank === 'best' ? ' best' : fit.rank === 'cheapest' ? ' cheapest cheap' : '')
}

function searchTerms(query: string): string[] {
  return query.trim().toLowerCase().split(/\s+/).filter(Boolean)
}

function matchesQuery(entry: ModelEntry, terms: string[]): boolean {
  if (terms.length === 0) return true
  const haystack = `${entry.label} ${entry.baseId} ${entry.rawModelId} ${providerLabel(entry.harness)} ${entry.harness} ${fitWords(entry)}`.toLowerCase()
  return terms.every(term => haystack.includes(term))
}

export type EntriesByHarness = Partial<Record<HarnessId, readonly ModelEntry[]>>

/** What a writer wants from a model, answered before any provider or model list. */
export type WriterPickId = 'best' | 'cheapest' | 'quota'

export interface WriterPick {
  id: WriterPickId
  title: string
  /** The model this pick resolves to among the ready providers. */
  entry?: ModelEntry
  /** Providers that would offer this pick, when no ready provider does. */
  needs: HarnessId[]
  /** The Thinking Level the pick sets; the best overall pick uses Low when available. */
  level?: ThinkingLevel
  /** Quota left for the pick's provider, when its CLI reports one. */
  left?: number
}

export interface WriterPickOptions {
  availableHarnesses: ReadonlySet<HarnessId>
  /** Percent of quota left per provider, only where the CLI reports it. */
  quotaLeft?: Partial<Record<HarnessId, number>>
  /** The saved raw model ID per provider, for picks that keep the writer's model. */
  savedModels?: Partial<Record<HarnessId, string>>
}

export const WRITER_PICK_TITLES: Record<WriterPickId, string> = {
  best: 'Best overall',
  cheapest: 'Cheapest good',
  quota: 'Most quota left',
}

/** A provider with this little quota left is passed over when another offers the same pick. */
const NEARLY_OUT = 5

/**
 * Providers that could offer a pick: the CLI that ships the model family
 * (Antigravity for Gemini, Claude Code for Claude), then every API provider in
 * list order, since those serve models from any vendor.
 */
function pickSources(id: 'best' | 'cheapest'): HarnessId[] {
  const cli = id === 'best' ? 'antigravity' : 'claude'
  return [cli, ...apiProviders().map(item => item.id).filter(harness => !isLocalProvider(harness))]
}

/**
 * Resolves the writer's picks to real models. Best overall and Cheapest good
 * follow `dhivehiFit` and take the first ready provider that still has quota.
 * Most quota left appears once two ready providers report quota, and keeps the
 * model the writer last used there. A pick no ready provider offers names the
 * providers to set up; one that cannot be resolved at all is left out.
 */
export function writerPicks(entriesByHarness: EntriesByHarness, options: WriterPickOptions): WriterPick[] {
  const quotaLeft = options.quotaLeft ?? {}
  const ready = providers.map(item => item.id).filter(id => options.availableHarnesses.has(id))
  const picks: WriterPick[] = []

  for (const id of ['best', 'cheapest'] as const) {
    const candidates = ready.flatMap(harness => {
      const entry = (entriesByHarness[harness] ?? []).find(item => dhivehiFit(item).rank === id)
      return entry ? [entry] : []
    })
    const entry = candidates.find(item => (quotaLeft[item.harness] ?? 100) > NEARLY_OUT) ?? candidates[0]
    if (entry) {
      picks.push({
        id, title: WRITER_PICK_TITLES[id], entry, needs: [],
        level: id === 'best' && entry.levels.includes('low') ? 'low' : undefined,
        left: quotaLeft[entry.harness],
      })
      continue
    }
    const needs = pickSources(id).filter(harness => !options.availableHarnesses.has(harness))
    if (needs.length) picks.push({ id, title: WRITER_PICK_TITLES[id], needs })
  }

  const reported = ready.filter(harness => quotaLeft[harness] != null)
  if (reported.length > 1) {
    const harness = reported.reduce((most, item) => quotaLeft[item]! > quotaLeft[most]! ? item : most)
    const entry = findEntryAndLevel(entriesByHarness[harness] ?? [], options.savedModels?.[harness] ?? '').entry
      ?? entriesByHarness[harness]?.find(item => item.isDefault)
    if (entry) picks.push({ id: 'quota', title: WRITER_PICK_TITLES.quota, entry, needs: [], left: quotaLeft[harness] })
  }
  return picks
}

export type PickerRow =
  | { kind: 'pick'; key: string; pick: WriterPick }
  | { kind: 'model'; key: string; entry: ModelEntry }
  /** Opens the rest of a long provider list. */
  | { kind: 'more'; key: string; harness: HarnessId; hidden: number }

export interface PickerSection {
  id: 'picks' | 'pinned' | HarnessId
  rows: PickerRow[]
}

/** The filter chips under the search: a concept, or one provider. */
export type PickerConceptFilter = 'all' | 'picks' | 'dhivehi' | 'pinned'
export type PickerFilter = PickerConceptFilter | HarnessId

export const PICKER_CONCEPT_FILTERS: readonly { id: PickerConceptFilter; label: string; title: string }[] = [
  { id: 'all', label: 'All', title: 'Picks, pinned models and every provider' },
  { id: 'picks', label: 'Picks', title: `${WRITER_PICK_TITLES.best}, ${WRITER_PICK_TITLES.cheapest} and ${WRITER_PICK_TITLES.quota}` },
  { id: 'pinned', label: 'Pinned', title: 'The models you pinned' },
]

export interface PickerSectionOptions {
  query: string
  /** Narrows the list to a concept or one provider. A search still applies inside it. */
  filter?: PickerFilter
  favorites: ReadonlySet<string>
  availableHarnesses: ReadonlySet<HarnessId>
  picks: readonly WriterPick[]
  /** Providers whose whole model list is open. */
  expanded?: ReadonlySet<HarnessId>
  /** `harness:baseId` of the model in use, always kept in a short list. */
  activeKey?: string
  /** How many models a long provider list shows before "All models". */
  shortList?: number
}

/** The models a long provider list shows first: Default, the one in use, then Dhivehi and pinned ones. */
function shortListed(list: readonly ModelEntry[], options: PickerSectionOptions): ModelEntry[] {
  const limit = options.shortList ?? 6
  if (list.length <= limit + 2) return [...list]
  const weight = (entry: ModelEntry) => {
    const key = favoriteKey(entry.harness, entry.baseId)
    if (entry.isDefault || key === options.activeKey) return 0
    const fit = dhivehiFit(entry)
    if (fit.rank) return 1
    return fit.great || options.favorites.has(key) ? 2 : 3
  }
  const kept = new Set(list
    .map((entry, index) => ({ entry, index, weight: weight(entry) }))
    .sort((a, b) => a.weight - b.weight || a.index - b.index)
    .slice(0, limit)
    .map(item => item.entry))
  return list.filter(entry => kept.has(entry))
}

/**
 * Lays the picker out as one list: the writer's picks, pinned models, then
 * every provider (ready ones first) with its models. A long provider list is
 * shortened until opened, and a search runs across every provider's whole
 * list, so every model stays reachable. A provider that is not set up keeps
 * its section, with no rows, so it can offer setup.
 */
export function pickerSections(entriesByHarness: EntriesByHarness, options: PickerSectionOptions): PickerSection[] {
  const terms = searchTerms(options.query)
  const sections: PickerSection[] = []
  const ordered = [
    ...providers.filter(item => options.availableHarnesses.has(item.id)),
    ...providers.filter(item => !options.availableHarnesses.has(item.id)),
  ].map(item => item.id)
  const modelRow = (section: string, entry: ModelEntry): PickerRow =>
    ({ kind: 'model', key: `${section}|${favoriteKey(entry.harness, entry.baseId)}`, entry })

  const filter = options.filter ?? 'all'
  const picks = filter !== 'all' && filter !== 'picks' ? [] : options.picks.filter(pick => {
    if (!terms.length) return true
    const { entry, title } = pick
    const haystack = (entry ? `${title} ${entry.label} ${providerLabel(entry.harness)} ${fitWords(entry)}` : title).toLowerCase()
    return terms.every(term => haystack.includes(term))
  })
  if (picks.length) {
    sections.push({ id: 'picks', rows: picks.map(pick => ({ kind: 'pick', key: `picks|${pick.id}`, pick })) })
  }
  if (filter === 'picks') return sections

  // The Pinned chip keeps its list through a search; the full list drops it while searching.
  if (filter === 'pinned' || (filter === 'all' && !terms.length)) {
    const pinned = ordered.flatMap(harness => (entriesByHarness[harness] ?? [])
      .filter(entry => options.favorites.has(favoriteKey(entry.harness, entry.baseId)))
      .filter(entry => !terms.length || matchesQuery(entry, terms)))
    if (pinned.length) sections.push({ id: 'pinned', rows: pinned.map(entry => modelRow('pinned', entry)) })
  }
  if (filter === 'pinned') return sections

  if (filter === 'dhivehi') {
    // Every model great at Dhivehi, from every provider, with nothing held back.
    for (const harness of ordered) {
      const matches = (entriesByHarness[harness] ?? []).filter(entry => !entry.isDefault && dhivehiFit(entry).great)
        .filter(entry => !terms.length || matchesQuery(entry, terms))
      if (matches.length) sections.push({ id: harness, rows: matches.map(entry => modelRow(harness, entry)) })
    }
    return sections
  }

  for (const harness of ordered) {
    if (filter !== 'all' && filter !== harness) continue
    const ready = options.availableHarnesses.has(harness)
    const list = entriesByHarness[harness] ?? []
    // One provider's chip opens its whole list.
    if (filter === harness && ready && !terms.length) {
      sections.push({ id: harness, rows: list.map(entry => modelRow(harness, entry)) })
      continue
    }
    if (terms.length) {
      const matches = list.filter(entry => matchesQuery(entry, terms))
      if (matches.length) sections.push({ id: harness, rows: matches.map(entry => modelRow(harness, entry)) })
      continue
    }
    if (!ready) {
      sections.push({ id: harness, rows: [] })
      continue
    }
    const shown = options.expanded?.has(harness) ? [...list] : shortListed(list, options)
    const rows = shown.map(entry => modelRow(harness, entry))
    if (shown.length < list.length) {
      rows.push({ kind: 'more', key: `${harness}|more`, harness, hidden: list.length - shown.length })
    }
    sections.push({ id: harness, rows })
  }
  return sections
}

function getStorage(storage?: Pick<Storage, 'getItem' | 'setItem'>): Pick<Storage, 'getItem' | 'setItem'> | undefined {
  if (storage) return storage
  return typeof localStorage !== 'undefined' ? localStorage : undefined
}

export function loadFavorites(storage?: Pick<Storage, 'getItem' | 'setItem'>): Set<string> {
  try {
    const store = getStorage(storage)
    const parsed: unknown = JSON.parse(store?.getItem(FAVORITES_STORAGE_KEY) ?? 'null')
    if (!Array.isArray(parsed)) return new Set()
    return new Set(parsed.filter((item): item is string => typeof item === 'string' && item.includes(':')))
  } catch {
    return new Set()
  }
}

export function saveFavorites(favorites: ReadonlySet<string>, storage?: Pick<Storage, 'getItem' | 'setItem'>): void {
  try {
    getStorage(storage)?.setItem(FAVORITES_STORAGE_KEY, JSON.stringify([...favorites]))
  } catch {
    /* Keep favorites in memory when storage is unavailable. */
  }
}

export function loadThinkingMap(storage?: Pick<Storage, 'getItem' | 'setItem'>): Record<string, ThinkingLevel> {
  try {
    const store = getStorage(storage)
    const parsed: unknown = JSON.parse(store?.getItem(THINKING_STORAGE_KEY) ?? 'null')
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {}
    const clean: Record<string, ThinkingLevel> = {}
    for (const [key, value] of Object.entries(parsed)) {
      if (typeof value === 'string' && (THINKING_LEVEL_ORDER as readonly string[]).includes(value)) {
        clean[key] = value as ThinkingLevel
      }
    }
    return clean
  } catch {
    return {}
  }
}

export function saveThinkingMap(
  map: Readonly<Record<string, ThinkingLevel>>,
  storage?: Pick<Storage, 'getItem' | 'setItem'>,
): void {
  try {
    getStorage(storage)?.setItem(THINKING_STORAGE_KEY, JSON.stringify(map))
  } catch {
    /* Keep thinking levels in memory when storage is unavailable. */
  }
}

export function isMacPlatform(): boolean {
  if (typeof navigator === 'undefined') return true
  const platform = (navigator as { userAgentData?: { platform?: string } }).userAgentData?.platform ?? navigator.platform ?? ''
  return /mac|iphone|ipad|ipod/i.test(platform) || /mac os x/i.test(navigator.userAgent ?? '')
}

export function shortcutLabel(index: number, mac = isMacPlatform()): string {
  if (index < 0 || index > 8) return ''
  return mac ? `⌘${index + 1}` : `Ctrl+${index + 1}`
}

export type PickerKeyEvent = {
  key: string
  metaKey?: boolean
  ctrlKey?: boolean
  altKey?: boolean
  shiftKey?: boolean
  isComposing?: boolean
}

export type PickerKeyAction =
  | { type: 'close' }
  | { type: 'moveHighlight'; nextIndex: number }
  | { type: 'selectHighlighted' }
  | { type: 'selectIndex'; index: number }

/**
 * Resolves keyboard navigation and shortcut actions inside the open ModelPicker
 * popover (`Escape`, `ArrowUp`, `ArrowDown`, `Enter`, `⌘1`–`⌘9` / `Ctrl+1`–`9`).
 */
export function resolvePickerKeyAction(
  event: PickerKeyEvent,
  context: {
    highlightedIndex: number
    visibleCount: number
    mac: boolean
    /** Enter picks the highlighted row only from the search field or the list, never from another control. */
    inSearchOrList: boolean
  },
): PickerKeyAction | null {
  if (event.isComposing) return null

  if (event.key === 'Escape') {
    return { type: 'close' }
  }

  const hasShortcutMod = context.mac
    ? Boolean(event.metaKey || event.ctrlKey)
    : Boolean(event.ctrlKey || event.metaKey)
  if (hasShortcutMod && !event.altKey && !event.shiftKey && /^[1-9]$/.test(event.key)) {
    const index = Number(event.key) - 1
    if (index < context.visibleCount) {
      return { type: 'selectIndex', index }
    }
    return null
  }

  if (event.key === 'ArrowDown' && context.visibleCount > 0) {
    return {
      type: 'moveHighlight',
      nextIndex: (context.highlightedIndex + 1) % context.visibleCount,
    }
  }

  if (event.key === 'ArrowUp' && context.visibleCount > 0) {
    return {
      type: 'moveHighlight',
      nextIndex: (context.highlightedIndex - 1 + context.visibleCount) % context.visibleCount,
    }
  }

  if (event.key === 'Enter' && context.inSearchOrList && context.visibleCount > 0) {
    return { type: 'selectHighlighted' }
  }

  return null
}
