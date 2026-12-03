import { Events } from '@wailsio/runtime'
import { PluginService } from '../../../bindings/fusedocs/internal/desktop'
import { SourceKind, type Plugin } from '../../../bindings/fusedocs/internal/plugins/models'

export { PluginService as pluginService, SourceKind }
export type { Plugin as PluginInfo }

export function onPluginsChanged(listener: () => void) {
  return Events.On('plugins:changed', () => listener())
}
