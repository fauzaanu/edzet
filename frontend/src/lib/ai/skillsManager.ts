// Pure helpers for the per-chat skills selection. A selection of `null` loads
// every available skill, `[]` loads none and a list loads only those names.

export type SkillSelection = string[] | null

export interface NamedSkill {
  name: string
}

function names(available: readonly NamedSkill[]) {
  return available.map(skill => skill.name)
}

/** Every available skill: the default selection. */
export function allSkills(): SkillSelection {
  return null
}

/** No skills for this chat. */
export function noSkills(): SkillSelection {
  return []
}

/** Names of the available skills loaded by a selection, in available order. */
export function loadedSkills(available: readonly NamedSkill[], selection: SkillSelection | undefined): string[] {
  const all = names(available)
  if (selection == null) return all
  const chosen = new Set(selection)
  return all.filter(name => chosen.has(name))
}

/** Drops names that are no longer available, keeping `null` and `[]` as they are. */
export function pruneSelection(selection: SkillSelection | undefined, available: readonly NamedSkill[]): SkillSelection {
  if (selection == null) return null
  const known = new Set(names(available))
  return selection.filter(name => known.has(name))
}

/** Toggles one skill. Loading every available skill again returns `null`. */
export function toggleSkill(selection: SkillSelection | undefined, name: string, available: readonly NamedSkill[]): SkillSelection {
  const all = names(available)
  if (!all.includes(name)) return selection ?? null
  const loaded = new Set(loadedSkills(available, selection))
  if (loaded.has(name)) loaded.delete(name)
  else loaded.add(name)
  const next = all.filter(skill => loaded.has(skill))
  return next.length === all.length ? null : next
}

/** The `ChatRequest.skillNames` value for a selection. */
export function skillsRequestField(selection: SkillSelection | undefined, available: readonly NamedSkill[]): string[] | null {
  if (selection == null) return null
  return loadedSkills(available, selection)
}

/** Manual sends only the checked skills; Auto lets the AI read enabled skills on demand. */
export type SkillMode = 'manual' | 'auto'

export const DEFAULT_SKILL_MODE: SkillMode = 'manual'

/** A brand-new Manual chat starts with no skills checked. */
export function defaultManualSkills(): SkillSelection {
  return []
}

/** Anything other than `'auto'` is Manual. */
export function normalizeSkillMode(value: unknown): SkillMode {
  return value === 'auto' ? 'auto' : 'manual'
}

/**
 * The `ChatRequest.skillMode` and `skillNames` values. Auto sends `null` so every
 * enabled skill is discoverable. Manual always sends a list: `undefined` means a
 * new chat (none), while a saved legacy `null` keeps every available skill.
 */
export function skillsRequest(
  mode: SkillMode,
  selection: SkillSelection | undefined,
  available: readonly NamedSkill[],
): { skillMode: SkillMode; skillNames: string[] | null } {
  if (mode === 'auto') return { skillMode: 'auto', skillNames: null }
  return { skillMode: 'manual', skillNames: loadedSkills(available, selection === undefined ? [] : selection) }
}

export const validSkillName = /^[a-z0-9][a-z0-9-]{0,63}$/
export const nameHint = 'Use 1–64 lowercase letters, digits or hyphens. Start with a letter or digit.'
