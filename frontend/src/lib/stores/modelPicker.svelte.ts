import { ai, type HarnessUsage, type QuotaWindow } from '../api/ai'
import { providers, type HarnessId } from '../ai/providers'
import { bindingQuota, clampPercent, usageHarness } from '../ai/quota'
import {
  dhivehiFit,
  effortForLevel,
  favoriteKey,
  findEntryAndLevel,
  groupProviderModels,
  levelsForEfforts,
  loadFavorites,
  loadThinkingMap,
  pickInitialLevel,
  resolveRawModelId,
  saveFavorites,
  saveThinkingMap,
  THINKING_LABELS,
  thinkingKey,
  type ModelEntry,
  type ThinkingLevel,
  type WriterPick,
  writerPicks,
} from '../ai/modelPicker'
import { assistant } from './assistant.svelte'

const USAGE_TTL_MS = 60_000

class SharedUsageStore {
  entries = $state.raw<HarnessUsage[]>([])
  loading = $state(false)
  failed = $state(false)
  updatedAt = $state(0)
  private requestSeq = 0
  private inFlight?: Promise<HarnessUsage[]>

  /** Fetches available CLI usage with in-flight deduplication and a 60s TTL. */
  load(force = false): Promise<HarnessUsage[]> {
    if (!force && this.inFlight) return this.inFlight
    if (!force && this.updatedAt && Date.now() - this.updatedAt < USAGE_TTL_MS) {
      return Promise.resolve(this.entries)
    }
    const seq = ++this.requestSeq
    this.loading = true
    this.failed = false
    const pending = (async () => {
      try {
        const list = (await ai.GetUsage() ?? []).filter(entry => entry.available)
        if (seq === this.requestSeq) {
          this.entries = list
          this.updatedAt = Date.now()
        }
        return this.entries
      } catch {
        if (seq === this.requestSeq) this.failed = true
        return this.entries
      } finally {
        if (seq === this.requestSeq) {
          this.loading = false
          this.inFlight = undefined
        }
      }
    })()
    this.inFlight = pending
    return pending
  }
}

export const sharedUsage = new SharedUsageStore()

class ModelPickerStore {
  favorites = $state.raw<Set<string>>(loadFavorites())
  thinkingLevels = $state.raw<Record<string, ThinkingLevel>>(loadThinkingMap())
  /** Quota left as each CLI reports it; shared with SidebarUsage. */
  get usage(): HarnessUsage[] {
    return sharedUsage.entries
  }
  set usage(next: HarnessUsage[]) {
    sharedUsage.entries = next
    sharedUsage.updatedAt = Date.now()
  }

  /** Asks the CLIs for quota left, at most once a minute unless forced. */
  loadUsage(force = false) {
    return sharedUsage.load(force).then(() => undefined)
  }

  /** The window that limits a provider right now, when its CLI reports one. */
  quotaFor(harness: HarnessId): { usage: HarnessUsage; window: QuotaWindow; left: number } | undefined {
    const usage = this.usage.find(entry => usageHarness(entry, providers) === harness)
    const window = usage && bindingQuota(usage)
    if (!usage || !window || window.paused) return undefined
    return { usage, window, left: clampPercent(window.leftPercent) }
  }

  /** The writer's picks, resolved against the ready providers, their models and quota. */
  picks(entries = this.entriesByHarness()): WriterPick[] {
    const quotaLeft: Partial<Record<HarnessId, number>> = {}
    for (const provider of providers) {
      const quota = this.quotaFor(provider.id)
      if (quota) quotaLeft[provider.id] = quota.left
    }
    return writerPicks(entries, {
      availableHarnesses: new Set(providers.filter(item => assistant.available(item.id)).map(item => item.id)),
      quotaLeft,
      savedModels: assistant.preference.models,
    })
  }

  entriesFor(harness: HarnessId): ModelEntry[] {
    // modelChoices also includes saved IDs that discovery no longer returns.
    return groupProviderModels(harness, assistant.models[harness] ?? [])
  }

  entriesByHarness(): Partial<Record<HarnessId, ModelEntry[]>> {
    const map: Partial<Record<HarnessId, ModelEntry[]>> = {}
    for (const provider of providers) {
      if (assistant.available(provider.id)) map[provider.id] = this.entriesFor(provider.id)
    }
    return map
  }

  isFavorite(harness: HarnessId, baseId: string): boolean {
    return this.favorites.has(favoriteKey(harness, baseId))
  }

  toggleFavorite(harness: HarnessId, baseId: string): boolean {
    const key = favoriteKey(harness, baseId)
    const next = new Set(this.favorites)
    let added = false
    if (next.has(key)) {
      next.delete(key)
    } else {
      next.add(key)
      added = true
    }
    this.favorites = next
    saveFavorites(next)
    return added
  }

  getThinkingLevel(harness: HarnessId, baseId: string): ThinkingLevel | undefined {
    return this.thinkingLevels[thinkingKey(harness, baseId)]
  }

  effectiveThinkingLevel(entry: ModelEntry): ThinkingLevel {
    const rawModelId = assistant.selectedModel(entry.harness)
    if (entry.hasExplicitVariants) {
      const matched = findEntryAndLevel([entry], rawModelId, this.getThinkingLevel(entry.harness, entry.baseId))
      if (matched.entry) return matched.level
    }
    return pickInitialLevel(entry, this.getThinkingLevel(entry.harness, entry.baseId))
  }

  setThinkingLevel(harness: HarnessId, baseId: string, level: ThinkingLevel): void {
    const key = thinkingKey(harness, baseId)
    const next = { ...this.thinkingLevels }
    next[key] = level
    this.thinkingLevels = next
    saveThinkingMap(next)
  }

  selectEntry(entry: ModelEntry, explicitLevel?: ThinkingLevel): void {
    // Gemini Hydrogen is the best Dhivehi model at Low thinking, so picking it uses Low.
    if (!explicitLevel && dhivehiFit(entry).rank === 'best') explicitLevel = 'low'
    const saved = this.getThinkingLevel(entry.harness, entry.baseId)
    const level = pickInitialLevel(entry, explicitLevel ?? saved)
    const rawModelId = resolveRawModelId(entry, level)
    this.setThinkingLevel(entry.harness, entry.baseId, level)
    assistant.rememberChoice({ harness: entry.harness, model: rawModelId })
    if (assistant.available(entry.harness)) {
      void assistant.discover(entry.harness)
    }
  }

  applyThinkingLevel(entry: ModelEntry, level: ThinkingLevel): void {
    const valid = entry.levels.includes(level) ? level : pickInitialLevel(entry, level)
    this.setThinkingLevel(entry.harness, entry.baseId, valid)
    const rawModelId = resolveRawModelId(entry, valid)
    if (assistant.available(entry.harness) || entry.harness === assistant.defaultProvider) {
      assistant.rememberChoice({ harness: entry.harness, model: rawModelId })
    } else {
      assistant.setModel(entry.harness, rawModelId)
    }
  }

  /** The reasoning effort to send for a harness and raw model ID: the picked level, Low until the user picks another, or '' for models without levels. */
  effortFor(harness: HarnessId, rawModelId: string): string {
    const entries = this.entriesFor(harness)
    const { entry } = findEntryAndLevel(entries, rawModelId)
    if (!entry || entry.hasExplicitVariants) return ''
    return effortForLevel(entry, pickInitialLevel(entry, this.getThinkingLevel(harness, entry.baseId)))
  }

  // A phone turn displays its own choice without changing desktop defaults.
  activeSelection(running?: { harness: string; model: string; effort: string }) {
    const harness = running?.harness ?? assistant.defaultProvider
    const provider = harness ? providers.find(item => item.id === harness) : undefined
    if (!harness || !provider) {
      return {
        provider: undefined,
        harness: undefined,
        entry: undefined,
        rawModelId: '',
        thinkingLevel: 'low' as ThinkingLevel,
        modelLabel: '',
        effortLabel: '',
      }
    }

    const entries = this.entriesFor(harness)
    const rawModelId = running?.model ?? assistant.selectedModel(harness)
    const saved = findEntryAndLevel(entries, rawModelId)
    const entry = saved.entry
    const requested = running && levelsForEfforts([running.effort])[0]
    const thinkingLevel = requested ?? (entry
      ? entry.hasExplicitVariants
        ? saved.level
        : pickInitialLevel(entry, this.getThinkingLevel(harness, entry.baseId))
      : ('low' as ThinkingLevel))

    const modelLabel = entry?.label ?? (rawModelId || 'Default')
    const effortLabel = requested || entry?.levels.includes(thinkingLevel) ? THINKING_LABELS[thinkingLevel] : ''

    return {
      provider,
      harness,
      entry,
      rawModelId,
      thinkingLevel,
      modelLabel,
      effortLabel,
    }
  }
}

export const modelPicker = new ModelPickerStore()
