// OpenRouter Voice: bundled cloud speech-to-text plugin built strictly on the public Plugin 3.0 API.
import { createClient, DEFAULT_MODEL } from './client.js'
import { LANGUAGES, normalizeLanguage } from './prompts.js'
import { settingsTab } from './settings.js'

// OpenRouter monochrome mark (matches bundled openrouter plugin).
export const ICON =
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor" fill-rule="evenodd"><path d="M18.654 3.87a5.087 5.087 0 110 10.174L23.7 19.09c.64.641.187 1.737-.72 1.737H8.48a8.479 8.479 0 010-16.958h10.175zM8.479 7.26a5.087 5.087 0 100 10.176 5.087 5.087 0 000-10.175z"/></svg>'

let teardown = null

export function activate(api) {
  const client = createClient(api)
  const disposers = []
  let stopped = false
  let defaultModel = DEFAULT_MODEL
  let currentDefaultLanguage = 'auto'
  let providerDisposer = null
  let registeredDefaultModel = ''
  let registeredDefaultLanguage = ''
  let lastBaseUrl = undefined

  const providerKey = api.plugin.id + ':voice:openrouter'

  function isVoiceActive() {
    try {
      const state = api.voice.getState()
      return !!state?.active && state.providerKey === providerKey
    } catch {
      return false
    }
  }

  function registerProvider() {
    return api.voice.registerProvider({
      id: 'openrouter',
      name: 'OpenRouter Voice',
      description: 'Cloud speech-to-text via OpenRouter audio LLMs and STT models.',
      icon: 'Mic',
      iconSvg: ICON,
      monochrome: true,
      settingsTab: 'settings',
      local: false,
      defaultModel,
      defaultLanguage: currentDefaultLanguage,
      languages: LANGUAGES.map(({ code, label }) => ({ code, label })),
      // Local Keychain check only: zero network calls at startup.
      async status() {
        return (await api.secrets.has('apiKey'))
          ? { ready: true, message: 'Ready' }
          : { ready: false, needsSetup: true, message: 'Add an API key' }
      },
      listModels: client.listModels,
      transcribe: client.transcribe,
    })
  }

  function syncProvider({ force = false } = {}) {
    if (stopped) return
    if (
      providerDisposer &&
      !force &&
      registeredDefaultModel === defaultModel &&
      registeredDefaultLanguage === currentDefaultLanguage
    ) return
    // Never interrupt an active dictation session.
    if (providerDisposer && isVoiceActive()) return
    const prev = providerDisposer
    providerDisposer = null
    if (prev) {
      try { prev() } catch { /* Ignore dispose errors during re-registration. */ }
    }
    registeredDefaultModel = defaultModel
    registeredDefaultLanguage = currentDefaultLanguage
    providerDisposer = registerProvider()
  }

  async function syncFromStorage({ forgetCatalog = false, forceRegister = false } = {}) {
    client.forgetConfig?.()
    if (forgetCatalog) client.forget()
    try {
      const saved = (await api.storage.get({ scope: 'global' })) ?? {}
      const nextBaseUrl = typeof saved.baseUrl === 'string' ? saved.baseUrl.trim() : ''
      if (lastBaseUrl !== undefined && nextBaseUrl !== lastBaseUrl && !forgetCatalog) {
        client.forget()
      }
      lastBaseUrl = nextBaseUrl
      const next = typeof saved.defaultModel === 'string' && saved.defaultModel.trim()
        ? saved.defaultModel.trim()
        : DEFAULT_MODEL
      if (/^[A-Za-z0-9._:/@+-]{1,200}$/.test(next)) defaultModel = next
      currentDefaultLanguage = normalizeLanguage(saved.defaultLanguage)
    } catch {
      // Keep current defaults if storage read fails.
    }
    syncProvider({ force: forceRegister })
  }

  const refresh = opts => syncFromStorage(opts)
  const flushDeferredSync = () => {
    syncProvider()
    Promise.resolve()
      .then(() => syncProvider())
      .then(() => undefined)
      .then(() => undefined)
      .then(() => syncProvider())
  }

  syncProvider({ force: true })
  void syncFromStorage({ forgetCatalog: false, forceRegister: false })

  disposers.push(api.settings.onChange(() => {
    void syncFromStorage({ forgetCatalog: false, forceRegister: false })
  }))
  disposers.push(api.hooks.addAction('voice:stop', flushDeferredSync))
  disposers.push(api.hooks.addAction('voice:transcript', flushDeferredSync))
  disposers.push(api.ui.registerSettingsTab(settingsTab(api, client, refresh)))

  teardown = () => {
    stopped = true
    if (providerDisposer) {
      try { providerDisposer() } catch { /* Edzet cleans up remaining registrations. */ }
      providerDisposer = null
    }
    for (const dispose of disposers.splice(0).reverse()) {
      try { dispose() } catch { /* Edzet cleans up remaining registrations. */ }
    }
  }
}

export function deactivate() {
  teardown?.()
  teardown = null
}
