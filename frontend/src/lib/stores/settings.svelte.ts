import { errorMessage } from '../api/errors'
import { SettingKey, workspace, type Setting } from '../api/workspace'

export const fonts = ['MV Faseyha', 'Faruma', 'Noto Sans Thaana', 'system-ui']
const defaults = {
  [SettingKey.SettingFontFamily]: fonts[0],
  [SettingKey.SettingFontSize]: 20,
  [SettingKey.SettingLineHeight]: 1.8,
  [SettingKey.SettingPhoneticTyping]: false,
  [SettingKey.SettingTheme]: 'system',
  [SettingKey.SettingDefaultHarness]: 'codex',
}
export type Preferences = typeof defaults
export type Preference = keyof Preferences

class Settings {
  private values = $state<Partial<Record<Preference, Setting>>>({})
  preferences = $derived.by(() => {
    const preferences = { ...defaults }
    for (const [key, setting] of Object.entries(this.values)) {
      Object.assign(preferences, { [key]: setting.value })
    }
    return preferences
  })
  fontStack = $derived([...new Set([this.preferences.fontFamily, ...fonts])].map(font =>
    font === 'system-ui' ? font : '"' + font + '"').join(', ') + ', sans-serif')
  error = $state('')
  saving = $state(false)

  has(key: string) {
    return Object.hasOwn(defaults, key)
  }

  private merge(rows: Setting[]) {
    for (const row of rows) {
      const key = row.key as Preference
      if (this.has(key) && row.version >= (this.values[key]?.version ?? 0)) this.values[key] = row
    }
  }

  async load() {
    try {
      this.merge(await workspace.GetSettings() ?? [])
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  versions() {
    return Object.fromEntries(Object.entries(this.values).map(([key, row]) => [key, row.version]))
  }

  async save(patch: Partial<Preferences>, versions = this.versions()) {
    if (this.saving) return false
    this.saving = true
    this.error = ''
    try {
      const updates = Object.entries(patch).map(([key, value]) => ({
        key: key as SettingKey, value, version: versions[key] ?? 0,
      }))
      if (updates.length) this.merge(await workspace.UpdateSettings(updates) ?? [])
      return true
    } catch (cause) {
      this.error = errorMessage(cause)
      await this.load()
      return false
    } finally {
      this.saving = false
    }
  }
}

export const settings = new Settings()
