// Browser belongs to the built-in browser plugin. Its workspace tab
// (`browser:tab:browser`) and settings page (`browser:settings:browser`) are
// registered through the generic plugin API and host-mounted by Edzet using
// BrowserWorkspace.svelte and BrowserSettings.svelte.
import { plugins } from '../plugins/runtime.svelte'
import { workspaceMode, type PluginWorkspaceMode } from '../stores/mode.svelte'

export const BROWSER_PLUGIN = 'browser'
/** The registry key of the Browser workspace tab registered by the bundled plugin. */
export const BROWSER_TAB_KEY = BROWSER_PLUGIN + ':tab:browser'
/** The workspace mode key (`plugin:browser:tab:browser`) assigned by the plugin runtime. */
export const BROWSER_TAB_MODE = (`plugin:${BROWSER_TAB_KEY}`) as PluginWorkspaceMode
/** The registry key of the Browser settings page registered by the bundled plugin. */
export const BROWSER_SETTINGS_KEY = BROWSER_PLUGIN + ':settings:browser'
/** Custom window event dispatched by the bundled plugin's command palette commands. */
export const BROWSER_COMMAND_EVENT = 'edzet:browser-command'

/** Whether a workspace mode or tab key identifies the bundled Browser tab. */
export function isBrowserTabKey(key: string | null | undefined): boolean {
  return key === BROWSER_TAB_KEY || key === BROWSER_TAB_MODE
}

/** Whether a plugin registry has the Browser plugin enabled and loadable. */
export function browserEnabledIn(list: readonly { id: string; enabled: boolean; error?: string }[]): boolean {
  return list.some(plugin => plugin.id === BROWSER_PLUGIN && plugin.enabled && !plugin.error)
}

class BrowserFeature {
  /** Follows the plugin registry so host chrome reacts when the plugin is toggled. */
  get enabled(): boolean {
    return browserEnabledIn(plugins.list)
  }

  /** The workspace tab entry registered by the Browser plugin, while loaded. */
  get workspaceTab() {
    return plugins.workspaceTabs.find(tab => isBrowserTabKey(tab.key))
  }

  /** The settings tab entry registered by the Browser plugin, while loaded. */
  get settingsTab() {
    return plugins.settingsTabs.find(tab => tab.key === BROWSER_SETTINGS_KEY)
  }

  /** Whether the Browser workspace tab is currently active. */
  get workspaceTabOpen(): boolean {
    return isBrowserTabKey(workspaceMode.current)
  }
}

export const browserFeature = new BrowserFeature()
