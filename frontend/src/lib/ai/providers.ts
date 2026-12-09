// Re-exports the reactive provider list so existing imports keep working.
export {
  apiProviders, imageProviderList, isLocalProvider, localProviders, providerById, providerLabel, providerList,
  notifyProvidersSynced, onProvidersSynced, providers, setProviderList,
  type AIChoice, type HarnessId, type ProviderInfo,
} from './providers.svelte'
import { imageProviderList } from './providers.svelte'

/** Image providers, read live: iterate or call array methods as before. */
export const imageProviders = new Proxy([] as ReturnType<typeof imageProviderList>, {
  get(_target, key) {
    const list = imageProviderList()
    const value = Reflect.get(list, key)
    return typeof value === 'function' ? value.bind(list) : value
  },
})
