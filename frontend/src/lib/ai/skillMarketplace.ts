import type { RemoteSkill } from '../api/skills'

export const categories = ['All', 'Writing & Language', 'Web Research', 'Docs & Reports', 'Sheets & Data', 'Presentations', 'Business & Office']
export const topics = ['Web research', 'Writing', 'Spreadsheets', 'Data analysis', 'Presentations', 'Academic']

const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })

export function formatInstalls(count = 0) {
  return compact.format(count).replace('K', 'k') + (count === 1 ? ' install' : ' installs')
}

export function filterCatalog(skills: RemoteSkill[], query: string, category: string) {
  const needle = query.trim().toLowerCase()
  return skills.filter(skill => {
    // The directory ranks semantic matches, including results without the literal query.
    if (skill.kind === 'directory') return true
    if (category !== 'All' && skill.category !== category) return false
    return [skill.name, skill.title, skill.description, skill.path, skill.license, skill.category]
      .some(value => value?.toLowerCase().includes(needle))
  })
}
