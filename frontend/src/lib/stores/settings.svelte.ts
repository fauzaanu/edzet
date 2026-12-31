import { accentPalette, defaultAccent } from '../accent'
import { errorMessage } from '../api/errors'
import { SettingKey, workspace, type Setting, type SystemFont } from '../api/workspace'
import { uiFontStack, validFontName, writingFontStack } from '../editor/fonts.svelte'

const defaults = {
  [SettingKey.SettingDhivehiFontFamily]: '',
  [SettingKey.SettingEnglishFontFamily]: '',
  [SettingKey.SettingUIFontFamily]: 'system-ui',
  [SettingKey.SettingFontSize]: 20,
  [SettingKey.SettingLineHeight]: 1.85,
  [SettingKey.SettingTheme]: 'light',
  [SettingKey.SettingAccentColor]: defaultAccent,
  [SettingKey.SettingActiveProjectColor]: '',
  [SettingKey.SettingInactiveProjectColor]: '',
  [SettingKey.SettingDefaultHarness]: 'codex',
  [SettingKey.SettingAutoCheckUpdates]: true,
  [SettingKey.SettingAIMaxToolCallsMain]: 0,
  [SettingKey.SettingAIMaxToolCallsSubagent]: 0,
  [SettingKey.SettingAIMaxToolRounds]: 128,
  [SettingKey.SettingAIMaxConcurrentSubagents]: 3,
  [SettingKey.SettingAIMaxSubagentsPerChat]: 20,
  [SettingKey.SettingAISubagentDefaultWaitMs]: 30000,
  [SettingKey.SettingAISubagentMaxWaitMs]: 45000,
  [SettingKey.SettingAIChatHistoryWindow]: 50,
  [SettingKey.SettingAIMaxScheduledChain]: 10,
  [SettingKey.SettingAIRunIdleTimeoutMinutes]: 10,
  [SettingKey.SettingAIToolTimeoutSeconds]: 50,
  [SettingKey.SettingAIAllowSkillDiscovery]: true,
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
  accent = $derived(accentPalette(this.appearance.accentColor))
  /** The writing canvas stack (`--writing-font`). */
  fontStack = $derived(writingFontStack(this.appearance.englishFontFamily, this.appearance.dhivehiFontFamily))
  uiFont = $derived(validFontName(this.appearance.uiFontFamily) ? this.appearance.uiFontFamily : this.cachedUIFont)
  uiFontStack = $derived(uiFontStack(this.uiFont))
  error = $state('')
  loaded = $state(false)
  saving = $state(false)
  systemFonts = $state.raw<SystemFont[]>([])
  fontsLoading = $state(false)
  fontsError = $state('')
  private fontsLoaded = false
  private fontsPending: Promise<void> | null = null
  private queuedPatch: Partial<Preferences> | null = null
  private queuedWaiters: Array<(ok: boolean) => void> = []

  /** Lists installed system fonts and re-checks silently so newly installed fonts appear without flicker. */
  async loadSystemFonts(refresh = false) {
    if (this.fontsPending) {
      if (!refresh) return this.fontsPending
      await this.fontsPending
    }
    const showLoading = refresh || !this.fontsLoaded
    if (showLoading) this.fontsLoading = true
    this.fontsError = ''
    const task = (async () => {
      try {
        const next = await workspace.ListSystemFonts(refresh) ?? []
        if (!sameFonts(this.systemFonts, next)) this.systemFonts = next
        this.fontsLoaded = true
      } catch (cause) {
        this.fontsError = errorMessage(cause)
      } finally {
        if (showLoading) this.fontsLoading = false
        this.fontsPending = null
      }
    })()
    this.fontsPending = task
    return task
  }

  async setUIFont(font: string) {
    if (!validFontName(font)) return false
    const ok = await this.save({ [SettingKey.SettingUIFontFamily]: font })
    if (ok) {
      this.cachedUIFont = font
      cacheUIFont(font)
    }
    return ok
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
    } finally {
      this.loaded = true
    }
  }

  async save(patch: Partial<Preferences>) {
    if (this.saving) {
      this.queuedPatch = { ...(this.queuedPatch ?? {}), ...patch }
      this.pending = { ...this.pending, ...patch }
      return new Promise<boolean>(resolve => {
        this.queuedWaiters.push(resolve)
      })
    }
    this.saving = true
    this.error = ''
    let currentPatch: Partial<Preferences> = patch
    let currentWaiters: Array<(ok: boolean) => void> = []
    let firstResult = false
    let isFirst = true
    try {
      while (true) {
        this.pending = { ...this.pending, ...currentPatch }
        let ok = true
        try {
          const updates = Object.entries(currentPatch).map(([key, value]) => ({
            key: key as SettingKey, value, version: this.values[key as Preference]?.version ?? 0,
          }))
          if (updates.length) this.merge(await workspace.UpdateSettings(updates) ?? [])
        } catch (cause) {
          ok = false
          this.error = errorMessage(cause)
          await this.load()
        }
        if (isFirst) {
          firstResult = ok
          isFirst = false
        }
        for (const resolve of currentWaiters) resolve(ok)
        if (!this.queuedPatch) break
        currentPatch = this.queuedPatch
        currentWaiters = this.queuedWaiters
        this.queuedPatch = null
        this.queuedWaiters = []
        this.pending = currentPatch
      }
      return firstResult
    } finally {
      this.pending = {}
      this.saving = false
    }
  }
}

export const settings = new Settings()

function sameFonts(a: SystemFont[], b: SystemFont[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) {
    if (a[i].family !== b[i].family || !!a[i].thaana !== !!b[i].thaana || !!a[i].latin !== !!b[i].latin) return false
  }
  return true
}
