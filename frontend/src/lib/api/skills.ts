import { Events } from '@wailsio/runtime'
import { SkillsService } from '../../../bindings/edzet/internal/desktop'
import { Source as SkillSource, type Skill, type SkillDetail, type SkillFile } from '../../../bindings/edzet/internal/skills/models'

export { SkillsService as skillsService, SkillSource }
export type { Skill as SkillInfo, SkillDetail, SkillFile }

export interface SkillsChange {
  operation?: string
  name?: string
}

const sourceLabels: Record<string, string> = {
  [SkillSource.SourceBundled]: 'Bundled',
  [SkillSource.SourcePlugin]: 'Plugin',
  [SkillSource.SourceUser]: 'User · Global',
  [SkillSource.SourceVault]: 'Vault',
}

/** A short text label for where a skill comes from, such as `Plugin · html-design`. */
export function skillSourceLabel(skill: Pick<Skill, 'source' | 'owner'>): string {
  const label = sourceLabels[skill.source] ?? 'Skill'
  const owned = skill.source === SkillSource.SourcePlugin
  return owned && skill.owner ? `Plugin · ${skill.owner}` : label
}

export function onSkillsChanged(listener: (change: SkillsChange) => void) {
  return Events.On('skills:changed', event => listener((event?.data ?? {}) as SkillsChange))
}

export type { Catalog, CreateInput, UpdateInput, DocumentInput, Registry, RemotePreview, RemoteSkill } from '../../../bindings/edzet/internal/skills/models'
