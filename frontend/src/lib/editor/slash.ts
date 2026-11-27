import { providers, type AIChoice } from '../ai/providers'

export type CaretAnchor = { x: number; top: number; bottom: number }

export function popoverPosition(anchor: CaretAnchor, rtl: boolean, width: number, height: number,
  viewportWidth: number, viewportHeight: number) {
  const margin = 8
  const topEdge = Math.max(margin, Math.min(anchor.top, viewportHeight - margin))
  const bottomEdge = Math.max(topEdge, Math.min(anchor.bottom, viewportHeight - margin))
  const below = viewportHeight - bottomEdge - margin * 2
  const above = topEdge - margin * 2
  const opensBelow = below >= height || below >= above
  return {
    left: Math.max(margin, Math.min(anchor.x - (rtl ? width : 0), viewportWidth - width - margin)),
    top: opensBelow ? bottomEdge + margin + 'px' : 'auto',
    bottom: opensBelow ? 'auto' : viewportHeight - topEdge + margin + 'px',
    maxHeight: Math.max(0, opensBelow ? below : above),
  }
}

export function slashAt(value: string, caret: number) {
  const before = value.slice(caret === 0 ? 0 : value.lastIndexOf('\n', caret - 1) + 1, caret)
  const ai = /(?:^|\s)(\/ai[ \t]+[\s\S]*)$/i.exec(before)
  const command = /(?:^|\s)(\/[a-z0-9]*)$/i.exec(before)
  const match = ai ?? command
  if (!match || (value[caret] && !/\s/.test(value[caret]))) return null
  return { start: caret - match[1].length, end: caret, text: match[1], ai: !!ai }
}

export function parseAI(text: string) {
  const input = text.slice(3).trimStart()
  const first = /^\S+/.exec(input)?.[0] ?? ''
  const provider = providers.find(item => item.token === first.toLowerCase())
  if (!provider || input.length === first.length) return { input, provider: undefined, token: first }
  const modelInput = input.slice(first.length).trimStart()
  return { input: modelInput, provider, token: /^\S+/.exec(modelInput)?.[0] ?? '' }
}

export function matchingModels<T extends { id: string }>(models: readonly T[], query: string) {
  const words = query.toLowerCase().split(/[-_.:/]+/).filter(Boolean)
  function score(id: string) {
    id = (id || 'default').toLowerCase()
    if (id === query.toLowerCase()) return 0
    if (id.startsWith(query.toLowerCase())) return 1
    let offset = 0
    for (const word of words) {
      const match = id.indexOf(word, offset)
      if (match < 0) return Infinity
      offset = match + word.length
    }
    // A bare separator is not a model query.
    return words.length ? 2 + id.length : Infinity
  }
  if (!query) return [...models]
  return models.map(item => ({ item, score: score(item.id) }))
    .filter(match => Number.isFinite(match.score))
    .sort((a, b) => a.score - b.score || a.item.id.localeCompare(b.item.id))
    .map(match => match.item)
}

export type SlashRequest = AIChoice & { prompt: string }
