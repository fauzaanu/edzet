export const localProviders = [
  { id: 'antigravity', token: 'agy', label: 'Antigravity',
    install: 'https://antigravity.google/docs/cli-getting-started', login: null },
  { id: 'codex', token: 'codex', label: 'Codex',
    install: 'https://developers.openai.com/codex/cli', login: 'codex login' },
  { id: 'claude', token: 'claude', label: 'Claude Code',
    install: 'https://code.claude.com/docs/en/setup', login: 'claude auth login' },
] as const

export const providers = [
  ...localProviders,
  { id: 'openrouter', token: 'openrouter', label: 'OpenRouter' },
] as const

export type HarnessId = typeof providers[number]['id']
export type AIChoice = { harness: HarnessId; model: string }

const imageProviderOrder = ['codex', 'antigravity', 'openrouter'] as const
export const imageProviders = imageProviderOrder.flatMap(id => providers.filter(provider => provider.id === id))
