// No native browser overlay or skills service is available in a standalone page.
export const browserFeature = { enabled: false }
export const browserStore = { pushOverlay() {} }

export const dhivehi = 'ދިވެހި ލިޔުން'
export const skills = ['Copy editing', dhivehi, 'Citations', 'Translation', 'Layout', 'Summaries']
export const skillsManager = $state({
  available: [] as { name: string; source: string; description: string }[],
  start() {},
  refresh() {},
})
export function skillSourceLabel(skill: { source: string }) { return skill.source }

export const studio = $state({ open: false })
export function openSkills() { studio.open = true }
