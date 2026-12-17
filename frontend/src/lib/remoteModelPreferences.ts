import { Events } from '@wailsio/runtime'
import { LEVEL_EFFORT, parseVariantId, resolveRawModelId } from './ai/modelPicker'
import { assistant } from './stores/assistant.svelte'
import { modelPicker } from './stores/modelPicker.svelte'
import { studio } from './stores/workspace.svelte'

// Go supplies only eligible IDs. Return positions, never a copy of persisted
// preferences (which can include unavailable providers and stale models).
function pickerHints(harness: string, ids: string[]) {
  if (!harness) {
    const provider = assistant.preference.provider
    return provider ? { defaultProvider: ids.indexOf(provider) } : {}
  }
  const saved = Object.hasOwn(assistant.preference.models, harness)
    ? ids.indexOf(assistant.selectedModel(harness)) : undefined
  const pinned: number[] = []
  const efforts: Record<number, string> = {}
  ids.forEach((id, index) => {
    const { baseId, level } = parseVariantId(id, id)
    if (modelPicker.isFavorite(harness, baseId)) pinned.push(index)
    const thinking = id && !level && modelPicker.getThinkingLevel(harness, baseId)
    if (thinking && Object.hasOwn(LEVEL_EFFORT, thinking)) efforts[index] = LEVEL_EFFORT[thinking]
  })
  const picks: Record<string, number> = {}
  for (const { id, entry, level } of modelPicker.picks()) {
    if (entry?.harness !== harness || !['best', 'cheapest', 'quota'].includes(id)) continue
    const raw = resolveRawModelId(entry, level ?? modelPicker.effectiveThinkingLevel(entry))
    const index = ids.indexOf(raw)
    if (index >= 0) picks[id] = index
  }
  return { saved, pinned, efforts, picks }
}

export function listenRemoteModelPreferences() {
  return Events.On('remote:modelPreferences', event => {
    if (event.sender || !event.data || studio.loading || studio.switching) return
    const { requestId, projectId, harness, ids } = event.data
    if (!projectId || projectId !== studio.projectId || typeof requestId !== 'string' || !requestId
      || typeof harness !== 'string' || harness.length > 120 || !Array.isArray(ids) || ids.length > 4096
      || !ids.every(id => typeof id === 'string' && id.length <= 200)) return
    const hints = JSON.stringify(pickerHints(harness, ids))
    void Events.Emit('remote:modelPreferenceState', { requestId, projectId, harness, hints }).catch(() => {})
  })
}
