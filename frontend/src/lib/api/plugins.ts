import { Events } from '@wailsio/runtime'
import { PluginService } from '../../../bindings/fusedocs/internal/desktop'
import { SourceKind, type Plugin, type Tool } from '../../../bindings/fusedocs/internal/plugins/models'

export { PluginService as pluginService, SourceKind }
export type { Plugin as PluginInfo, Tool as PluginToolInfo }

/** What changed in the registry: an operation such as enable, create or reload, and the plugin it touched. */
export interface PluginsChange { operation?: string; pluginId?: string }

/** A request from an MCP client to run a tool that a plugin registered. */
export interface PluginToolCall { callId: string; pluginId: string; name: string; arguments?: Record<string, unknown> | null }

export function onPluginsChanged(listener: (change: PluginsChange) => void) {
  return Events.On('plugins:changed', event => listener((event?.data ?? {}) as PluginsChange))
}

export function onPluginToolCall(listener: (call: PluginToolCall) => void) {
  return Events.On('plugins:tool_call', event => listener(event.data as PluginToolCall))
}
