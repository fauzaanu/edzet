// Which mark a provider shows: a built-in brand logo for the local CLIs (and
// OpenRouter until it moves into its plugin), else the plugin's sanitized
// iconSvg, else its Lucide icon, else Bot. Pure, so the Node tests check it.
import { sanitizeIconSvg } from '../plugins/providerBridge'
import { sanitizePluginHTML } from '../plugins/sanitize'
import { PLUGIN_ICON_NAMES } from '../plugins/icons'
import type { ProviderInfo } from './providers.svelte'

export const BRAND_PROVIDERS = ['antigravity', 'codex', 'claude', 'openrouter'] as const
export type BrandProvider = (typeof BRAND_PROVIDERS)[number]

export type ProviderMark =
  | { kind: 'brand'; brand: BrandProvider }
  | { kind: 'svg'; svg: string }
  | { kind: 'lucide'; name: string }
  | { kind: 'bot' }

const lucideNames = new Set(PLUGIN_ICON_NAMES.map(name => name.toLowerCase().replace(/[^a-z0-9]/g, '')))

export function providerMark(id: string, info?: Pick<ProviderInfo, 'source' | 'iconSvg' | 'icon' | 'monochrome'>): ProviderMark {
  // A plugin cannot take a built-in brand by its id: brands are only for built-in providers.
  if ((BRAND_PROVIDERS as readonly string[]).includes(id) && info?.source !== 'plugin') return { kind: 'brand', brand: id as BrandProvider }
  const svg = sanitizeIconSvg(info?.iconSvg, sanitizePluginHTML, info?.monochrome === true)
  if (svg) return { kind: 'svg', svg }
  const name = info?.icon?.trim()
  if (name && lucideNames.has(name.toLowerCase().replace(/[^a-z0-9]/g, ''))) return { kind: 'lucide', name }
  return { kind: 'bot' }
}
