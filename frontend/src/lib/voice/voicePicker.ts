import type { VoiceProviderModel } from '../plugins/types'
import type { RegisteredVoiceProvider } from '../plugins/voiceBridge'

const previewCount = 4

/** Keep providers without a catalog selectable and the active model visible even when collapsed. */
export function voicePickerSections(
  providers: readonly RegisteredVoiceProvider[],
  catalogs: Record<string, VoiceProviderModel[]>,
  options: {
    activeKey?: string
    activeModel: string
    filter: string
    query: string
    expanded: ReadonlySet<string>
  },
) {
  const query = options.query.trim().toLowerCase()
  let index = 0
  return providers.flatMap(provider => {
    if (options.filter && options.filter !== provider.key) return []
    const active = provider.key === options.activeKey
    const modelId = active ? options.activeModel : provider.defaultModel
    let models = catalogs[provider.key] ?? []
    if (!models.length || (modelId && !models.some(model => model.id === modelId))) {
      models = [{ id: modelId, label: modelId || 'Default' }, ...models]
    }
    const matches = query ? models.filter(model =>
      [provider.name, model.label, model.id, model.description, model.sizeLabel]
        .some(value => value?.toLowerCase().includes(query)),
    ) : models
    if (!matches.length) return []

    const collapsible = !query && matches.length > previewCount
    const collapsed = collapsible && !options.expanded.has(provider.key)
    const visible = collapsed ? matches.slice(0, previewCount) : matches
    if (collapsed && active) {
      const selected = matches.findIndex(model => model.id === modelId)
      if (selected >= previewCount) visible[previewCount - 1] = matches[selected]
    }
    const rows = visible.map(model => ({ provider, model, selected: active && model.id === modelId, index: index++ }))
    return [{ provider, rows, collapsible, hidden: matches.length - visible.length }]
  })
}
