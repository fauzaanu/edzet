// OpenRouter as an Edzet AI provider, built only on the public plugin API.
import { createClient, DEFAULT_MODEL } from './client.js'
import { settingsTab } from './settings.js'

// OpenRouter's mark, the same drawing as openrouter.svg.
export const ICON = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor" fill-rule="evenodd"><path d="M18.654 3.87a5.087 5.087 0 110 10.174L23.7 19.09c.64.641.187 1.737-.72 1.737H8.48a8.479 8.479 0 010-16.958h10.175zM8.479 7.26a5.087 5.087 0 100 10.176 5.087 5.087 0 000-10.175z"/></svg>'

let disposers = []

export function activate(api) {
  const client = createClient(api)
  let unregister = null
  const register = () => api.ai.registerProvider({
    id: 'openrouter',
    name: 'OpenRouter',
    description: 'Pay-as-you-go models with your own API key.',
    iconSvg: ICON,
    monochrome: true,
    settingsTab: 'openrouter-settings',
    defaultModel: DEFAULT_MODEL,
    async status() {
      return (await api.secrets.has('apiKey')) ? { configured: true } : { configured: false, message: 'Add an API key' }
    },
    listModels: client.listModels,
    quota: client.quota,
    run: client.run,
    generateImage: client.generateImage,
  })
  /** Registering again makes Edzet ask for the setup state and the models again. */
  const refresh = () => {
    client.forget()
    unregister?.()
    unregister = register()
  }
  unregister = register()
  disposers.push(() => unregister?.())
  disposers.push(api.settings.onChange(refresh))
  disposers.push(api.ui.registerSettingsTab(settingsTab(api, client, refresh)))
}

export function deactivate() {
  for (const dispose of disposers.splice(0)) dispose()
}
