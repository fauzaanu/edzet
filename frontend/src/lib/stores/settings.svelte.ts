import { errorMessage } from '../api/errors'
import { SettingKey, workspace, type Setting } from '../api/workspace'
import { fonts, fontStack, uiFontStack, validFontName } from '../editor/fonts.svelte'

const defaults = {
  [SettingKey.SettingFontFamily]: fonts[0],
  [SettingKey.SettingUIFontFamily]: 'system-ui',
  [SettingKey.SettingCustomFonts]: [] as string[],
  [SettingKey.SettingFontSize]: 20,
  [SettingKey.SettingLineHeight]: 1.85,
  [SettingKey.SettingTheme]: 'light',
  [SettingKey.SettingDefaultHarness]: 'codex',
  [SettingKey.SettingAutoCheckUpdates]: true,
}
export type Preferences = typeof defaults

// Cache the interface font in localStorage for instant paint before SQLite loads.
const uiFontKey = 'edzet.ui-font'

function savedUIFont() {
  try {
    const value = localStorage.getItem(uiFontKey)
    if (value && validFontName(value)) return value
  } catch { /* The default works without storage. */ }
  return defaults[SettingKey.SettingUIFontFamily]
}

function cacheUIFont(font: string) {
  try { localStorage.setItem(uiFontKey, font) } catch { /* Keep the choice for this session. */ }
}
export type Preference = keyof Preferences

class Settings {
  private values = $state<Partial<Record<Preference, Setting>>>({})
  private cachedUIFont = $state(savedUIFont())
  preferences = $derived.by(() => {
    const preferences = { ...defaults, [SettingKey.SettingUIFontFamily]: this.cachedUIFont }
    for (const [key, setting] of Object.entries(this.values)) {
      Object.assign(preferences, { [key]: setting.value })
    }
    return preferences
  })
  private pending = $state<Partial<Preferences>>({})
  appearance = $derived({ ...this.preferences, ...this.pending })
  fontStack = $derived(fontStack(this.appearance.fontFamily))
  uiFont = $derived(validFontName(this.appearance.uiFontFamily) ? this.appearance.uiFontFamily : this.cachedUIFont)
  uiFontStack = $derived(uiFontStack(this.uiFont))
  error = $state('')
  saving = $state(false)

  setUIFont(font: string) {
    if (!validFontName(font)) return Promise.resolve(false)
    this.cachedUIFont = font
    cacheUIFont(font)
    return this.save({ [SettingKey.SettingUIFontFamily]: font })
  }

  has(key: string) {
    return Object.hasOwn(defaults, key)
  }

  private merge(rows: Setting[]) {
    for (const row of rows) {
      const key = row.key as Preference
      if (this.has(key) && row.version >= (this.values[key]?.version ?? 0)) {
        this.values[key] = row
        if (key === SettingKey.SettingUIFontFamily && typeof row.value === 'string' && validFontName(row.value)) {
          this.cachedUIFont = row.value
          cacheUIFont(row.value)
        }
      }
    }
  }

  async load() {
    try {
      this.merge(await workspace.GetSettings() ?? [])
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async save(patch: Partial<Preferences>) {
    if (this.saving) return false
    this.saving = true
    this.error = ''
    this.pending = patch
    try {
      const updates = Object.entries(patch).map(([key, value]) => ({
        key: key as SettingKey, value, version: this.values[key as Preference]?.version ?? 0,
      }))
      if (updates.length) this.merge(await workspace.UpdateSettings(updates) ?? [])
      return true
    } catch (cause) {
      this.error = errorMessage(cause)
      await this.load()
      return false
    } finally {
      this.pending = {}
      this.saving = false
    }
  }
}

export const settings = new Settings()
