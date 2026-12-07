import { providers, type HarnessId } from '../ai/providers'
import {
  dhivehiFit,
  effortForLevel,
  favoriteKey,
  findEntryAndLevel,
  groupProviderModels,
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
} from '../ai/modelPicker'
import { assistant } from './assistant.svelte'

class ModelPickerStore {
  favorites = $state<Set<string>>(loadFavorites())
  thinkingLevels = $state<Record<string, ThinkingLevel>>(loadThinkingMap())

  entriesFor(harness: HarnessId): ModelEntry[] {
    return groupProviderModels(harness, assistant.modelChoices(harness))
  }

  entriesByHarness(): Partial<Record<HarnessId, ModelEntry[]>> {
    const map: Partial<Record<HarnessId, ModelEntry[]>> = {}
    for (const provider of providers) {
      map[provider.id] = this.entriesFor(provider.id)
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

  activeSelection() {
    const harness = assistant.defaultProvider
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
    const rawModelId = assistant.selectedModel(harness)
    const saved = findEntryAndLevel(entries, rawModelId)
    const entry = saved.entry
    const thinkingLevel = entry
      ? entry.hasExplicitVariants
        ? saved.level
        : pickInitialLevel(entry, this.getThinkingLevel(harness, entry.baseId))
      : ('low' as ThinkingLevel)

    const modelLabel = entry?.label ?? (rawModelId || 'Default')
    const effortLabel = entry?.levels.includes(thinkingLevel) ? THINKING_LABELS[thinkingLevel] : ''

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
