import { isMap, parseDocument } from 'yaml'
import type { SkillInfo } from '../api/skills'

export function slug(text: string) {
  return text.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-/, '').slice(0, 64).replace(/-$/, '')
}

export function forkName(name: string, items: SkillInfo[]) {
  const taken = new Set(items.map(s => s.name))
  for (let i = 1; ; i++) {
    const suffix = i === 1 ? '-copy' : '-copy-' + i
    const candidate = slug(name).slice(0, 64 - suffix.length) + suffix
    if (!taken.has(candidate)) return candidate
  }
}

export function filterSkills(items: SkillInfo[], query: string, source: string, status: string) {
  const needle = query.trim().toLowerCase()
  return items.filter(s => (!source || s.source === source) && (!status || s.enabled === (status === 'enabled'))
    && [s.name, s.description, s.owner ?? '', ...(s.defaultFor ?? [])].some(v => v.toLowerCase().includes(needle)))
}

export interface SkillDraft {
  name: string
  description: string
  license: string
  compatibility: string
  tools: string
  defaultFor: string[]
  body: string
}

function parseHeader(raw: string) {
  const parts = /^---\n([\s\S]*?)\n---(?:\n|$)([\s\S]*)$/.exec(raw.replaceAll('\r\n', '\n'))
  if (!parts) throw new Error('Surround the YAML header with --- lines.')
  const doc = parseDocument(parts[1])
  if (doc.errors.length) throw doc.errors[0]
  if (!isMap(doc.contents)) throw new Error('Expected a YAML mapping.')
  return { doc, body: parts[2].replace(/^\n/, '') }
}

export function readDraft(raw: string): SkillDraft {
  if (!raw) return { name: '', description: '', license: '', compatibility: '', tools: '', defaultFor: [], body: '' }
  const { doc, body } = parseHeader(raw)
  const header = doc.toJS({ maxAliasCount: 25 })
  const tools = header['allowed-tools']
  return {
    name: String(header.name ?? ''), description: String(header.description ?? ''),
    license: String(header.license ?? ''), compatibility: String(header.compatibility ?? ''),
    tools: Array.isArray(tools) ? tools.join(', ') : String(tools ?? '').trim().split(/\s+/).join(', '),
    defaultFor: String(header.metadata?.['edzet-default-for'] ?? '').split(',').map(v => v.trim().toLowerCase()).filter(Boolean),
    body,
  }
}

// Patch the parsed document instead of recreating its frontmatter. This
// preserves custom YAML, comments and tool arguments containing spaces.
export function writeDraft(draft: SkillDraft, original: string) {
  const previous = readDraft(original)
  const doc = original ? parseHeader(original).doc : parseDocument('{}')
  if (!original && isMap(doc.contents)) doc.contents.flow = false
  for (const key of ['name', 'description', 'license', 'compatibility'] as const) {
    if (original && previous[key] === draft[key]) continue
    if (draft[key] || key === 'name' || key === 'description') doc.set(key, draft[key])
    else doc.delete(key)
  }
  if (draft.tools !== previous.tools) {
    const tools = draft.tools.split(',').map(item => item.trim()).filter(Boolean)
    if (tools.length) doc.set('allowed-tools', tools)
    else doc.delete('allowed-tools')
  }
  if (draft.defaultFor.join(',') !== previous.defaultFor.join(',')) {
    const key = ['metadata', 'edzet-default-for']
    if (draft.defaultFor.length) doc.setIn(key, draft.defaultFor.join(', '))
    else doc.deleteIn(key)
  }
  return '---\n' + doc.toString({ lineWidth: 0 }) + '---\n\n' + draft.body
}
