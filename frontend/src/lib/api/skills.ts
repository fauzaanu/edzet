import { Events } from '@wailsio/runtime'
import { SkillsService } from '../../../bindings/fusedocs/internal/desktop'
import { Source as SkillSource, type Skill, type SkillDetail, type SkillFile } from '../../../bindings/fusedocs/internal/skills/models'

export { SkillsService as skillsService, SkillSource }
export type { Skill as SkillInfo, SkillDetail, SkillFile }

export interface SkillsChange {
  operation?: string
  name?: string
}

export function onSkillsChanged(listener: (change: SkillsChange) => void) {
  return Events.On('skills:changed', event => listener((event?.data ?? {}) as SkillsChange))
}
