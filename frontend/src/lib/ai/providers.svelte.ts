// The AI providers Edzet can run: the three local CLIs, then every other
// harness Go lists (the built-in OpenRouter until it moves into its plugin,
// and plugin providers in registration order). `providerList` is reactive and
// refreshed from `ListHarnesses`, so a provider a plugin registers shows up
// live in the picker, Setup and the quota footer.
import type { Harness } from '../api/ai'

export const localProviders = [
  { id: 'antigravity', token: 'agy', label: 'Antigravity',
    install: 'https://antigravity.google/docs/cli-getting-started', login: null },
  { id: 'codex', token: 'codex', label: 'Codex',
    install: 'https://developers.openai.com/codex/cli', login: 'codex login' },
  { id: 'claude', token: 'claude', label: 'Claude Code',
    install: 'https://code.claude.com/docs/en/setup', login: 'claude auth login' },
] as const

/** Any harness id: a built-in CLI or a provider Go lists. */
export type HarnessId = string
export type AIChoice = { harness: HarnessId; model: string }

export interface ProviderInfo {
  id: HarnessId
  label: string
  source: 'builtin' | 'plugin'
  pluginId?: string
  description?: string
  settingsTab?: string
  icon?: string
  iconSvg?: string
  monochrome?: boolean
  image?: boolean
  /** The provider keeps no session, so chat sends it the earlier messages. */
  history?: boolean
  /** What a plugin provider says about its setup. */
  status?: string
}

const localIds: ReadonlySet<string> = new Set(localProviders.map(item => item.id))
export const isLocalProvider = (id: string) => localIds.has(id)

// Shown before Go answers: the CLIs and the built-in OpenRouter, so saved
// choices stay valid while the list loads.
const initial: ProviderInfo[] = [
  ...localProviders.map(({ id, label }) => ({ id, label, source: 'builtin' as const })),
  { id: 'openrouter', label: 'OpenRouter', source: 'builtin', history: true, image: true },
]

export const providerList = $state<ProviderInfo[]>(initial.map(item => ({ ...item })))
/** The same list, under its older name. */
export const providers = providerList

const text = (value: unknown, limit: number) => typeof value === 'string' ? value.slice(0, limit) : undefined

/** Replaces the provider list from `ListHarnesses`: the CLIs in fixed order, then Go's order. */
export function setProviderList(harnesses: readonly Harness[] | null | undefined): void {
  const next: ProviderInfo[] = localProviders.map(({ id, label }) => {
    const reported = harnesses?.find(item => item.id === id)
    return { id, label, source: 'builtin' as const, image: reported?.image }
  })
  const seen = new Set<string>(localIds)
  for (const harness of harnesses ?? []) {
    if (!harness?.id || seen.has(harness.id) || harness.id === 'agy') continue
    seen.add(harness.id)
    const plugin = harness.source === 'plugin'
    next.push({
      id: harness.id,
      label: text(harness.name, 40) || text(harness.label, 40) || harness.id,
      source: plugin ? 'plugin' : 'builtin',
      pluginId: text(harness.pluginId, 64) || undefined,
      description: text(harness.description, 200) || undefined,
      settingsTab: text(harness.settingsTab, 64) || undefined,
      icon: text(harness.icon, 64) || undefined,
      iconSvg: text(harness.iconSvg, 64 * 1024) || undefined,
      monochrome: harness.monochrome === true,
      image: harness.image === true,
      history: harness.history === true,
      status: text(harness.status, 200) || undefined,
    })
  }
  providerList.splice(0, providerList.length, ...next)
}

export function providerById(id: HarnessId | undefined | null): ProviderInfo | undefined {
  return id ? providerList.find(item => item.id === id) : undefined
}

export function providerLabel(id: HarnessId): string {
  return providerById(id)?.label ?? id
}

/** Image generation: Codex, Antigravity, then every other provider that can make images. */
export function imageProviderList(): ProviderInfo[] {
  const builtins = ['codex', 'antigravity'].flatMap(id => providerList.filter(item => item.id === id))
  return [...builtins, ...providerList.filter(item => !localIds.has(item.id) && item.image)]
}

/** Providers that serve other vendors' models through an API rather than a local CLI. */
export function apiProviders(): ProviderInfo[] {
  return providerList.filter(item => !localIds.has(item.id))
}

const syncListeners = new Set<() => void>()
/** Runs `listener` after the plugin runtime syncs its providers to Go. */
export function onProvidersSynced(listener: () => void): () => void {
  syncListeners.add(listener)
  return () => void syncListeners.delete(listener)
}
export function notifyProvidersSynced(): void {
  for (const listener of [...syncListeners]) {
    try { listener() } catch { /* One listener never stops the others. */ }
  }
}
