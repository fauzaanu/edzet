import { Events } from '@wailsio/runtime'
import { PluginHostService, PluginService } from '../../../bindings/edzet/internal/desktop'
import type { SafeModeStatus } from '../../../bindings/edzet/internal/desktop/models'
import { SourceKind, type Plugin, type Tool } from '../../../bindings/edzet/internal/plugins/models'

export { PluginService as pluginService, SourceKind }
/**
 * What a plugin's API calls in Go. Every method takes the plugin instance's
 * session token first; Go reads the plugin's identity from it alone.
 */
export { PluginHostService as pluginHost }
export type { SafeModeStatus }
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

export type {
  CommitSummary, DocumentKindSpec, HeadlessToolSpec, PluginDetail, PluginFile, SettingField, SettingOption, ThemeSpec, UpdatePreview,
} from '../../../bindings/edzet/internal/plugins/models'

export type SettingsScope = 'global' | 'vault'

export const setVaultPluginEnabled = (id: string, enabled: boolean | null) => PluginService.SetVaultPluginEnabled(id, enabled)
export const previewPluginUpdate = (id: string) => PluginService.PreviewPluginUpdate(id)
export const pinPluginRef = (id: string, ref: string) => PluginService.PinPluginRef(id, ref)
export const getScopedPluginSettings = async (id: string, scope: SettingsScope = 'global') =>
  ({ ...(await PluginService.GetScopedPluginSettings(id, scope)) }) as Record<string, unknown>
export const patchPluginSettings = async (id: string, patch: Record<string, unknown>, scope: SettingsScope = 'global') =>
  ({ ...(await PluginService.PatchPluginSettings(id, patch, scope)) }) as Record<string, unknown>
export const resetPluginSettings = (id: string, scope: SettingsScope = 'global') => PluginService.ResetPluginSettings(id, scope)
export const inspectPlugin = (id: string) => PluginService.InspectPlugin(id)
export const readPluginFile = (id: string, path: string) => PluginService.ReadPluginFile(id, path)
export const writePluginFile = (id: string, path: string, content: string) => PluginService.WritePluginFile(id, path, content)
/** An empty id reloads every plugin. */
export const reloadPlugin = (id: string) => PluginService.ReloadPlugin(id)
export const listDocumentKinds = async () => (await PluginService.ListDocumentKinds()) ?? []
/** Whether third-party plugins are paused, and why. */
export const getSafeMode = () => PluginService.GetSafeMode()
/** Pauses or resumes third-party plugins at once. */
export const setSafeMode = (on: boolean) => PluginService.SetSafeMode(on)
/** Tells the startup crash guard that this boot loaded its plugins and stayed up. */
export const markBootHealthy = () => PluginService.MarkBootHealthy()
