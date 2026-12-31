// Layout restores saved docks before the plugin runtime starts.
export const DHIVEHI_PANEL_KEY = 'plugin:dhivehi-thaana:dictionary'

export function isDhivehiPanelKey(key: string | null | undefined): boolean {
  return key === DHIVEHI_PANEL_KEY
}

export function restorePanelKey(key: unknown) {
  return key === 'dictionary' ? DHIVEHI_PANEL_KEY : key
}
