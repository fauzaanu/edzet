/**
 * Tracks the currently active plugin masthead button whose popover actions
 * render inside the docked `plugin-menu` tool panel (zero floating popovers).
 */
class MastheadPluginMenuStore {
  activeKey = $state<string | null>(null)

  open(key: string) {
    this.activeKey = key
  }

  clear() {
    this.activeKey = null
  }
}

export const mastheadPluginMenu = new MastheadPluginMenuStore()
