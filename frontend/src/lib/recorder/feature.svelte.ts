import { plugins } from '../plugins/runtime.svelte'
import { workspaceMode, type PluginWorkspaceMode } from '../stores/mode.svelte'

export const RECORDER_PLUGIN = 'recorder'
export const RECORDER_PANEL_KEY = 'plugin:recorder:controls'

export function isRecorderPanelKey(key: string | null | undefined): boolean {
  return key === RECORDER_PANEL_KEY
}

/** The registry key of the Recorder workspace tab registered by the bundled plugin. */
export const RECORDER_TAB_KEY = RECORDER_PLUGIN + ':tab:studio'
/** The workspace mode key (`plugin:recorder:tab:studio`) assigned by the plugin runtime. */
export const RECORDER_TAB_MODE = (`plugin:${RECORDER_TAB_KEY}`) as PluginWorkspaceMode
/** Custom window event dispatched by the bundled plugin's command palette commands. */
export const RECORDER_COMMAND_EVENT = 'edzet:recorder-command'
/** Custom window event emitted by recorderStore when live recording state changes. */
export const RECORDER_STATE_EVENT = 'edzet:recorder-state'
/** Custom window event dispatched by the recorder plugin to request the current state. */
export const RECORDER_STATE_REQUEST_EVENT = 'edzet:recorder-state-request'

/** Whether a workspace mode or tab key identifies the bundled Recorder tab. */
export function isRecorderTabKey(key: string | null | undefined): boolean {
  return key === RECORDER_TAB_KEY || key === RECORDER_TAB_MODE
}

/** Whether a plugin registry has the Recorder plugin enabled and loadable. */
export function recorderEnabledIn(list: readonly { id: string; enabled: boolean; error?: string }[]): boolean {
  return list.some(plugin => plugin.id === RECORDER_PLUGIN && plugin.enabled && !plugin.error)
}

class RecorderFeature {
  /** Follows the plugin registry so host chrome reacts when the plugin is toggled. */
  get enabled(): boolean {
    return recorderEnabledIn(plugins.list)
  }

  /** The workspace tab entry registered by the Recorder plugin, while loaded. */
  get workspaceTab() {
    return plugins.workspaceTabs.find(tab => isRecorderTabKey(tab.key))
  }

  /** Whether the Recorder workspace tab is currently active. */
  get workspaceTabOpen(): boolean {
    return isRecorderTabKey(workspaceMode.current)
  }
}

export const recorderFeature = new RecorderFeature()
