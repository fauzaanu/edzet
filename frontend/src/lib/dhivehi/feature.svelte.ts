import { plugins } from '../plugins/runtime.svelte'
import { DHIVEHI_PANEL_KEY } from './panel'

export { DHIVEHI_PANEL_KEY, isDhivehiPanelKey } from './panel'
export const DHIVEHI_PLUGIN_ID = 'dhivehi-thaana'

export function dhivehiEnabledIn(list: readonly { id: string; enabled: boolean; error?: string }[]): boolean {
  return list.some(plugin => plugin.id === DHIVEHI_PLUGIN_ID && plugin.enabled && !plugin.error)
}

export const dhivehiFeature = {
  get enabled(): boolean {
    return dhivehiEnabledIn(plugins.list)
  },
  get panel() {
    return this.enabled ? plugins.panels.find(panel => panel.key === DHIVEHI_PANEL_KEY) : undefined
  },
}
