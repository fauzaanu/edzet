import { onSkillsChanged, skillsService, type SkillInfo } from '../api/skills'

/** Live list of the skills a chat can load: globally enabled and owner plugin on. */
class SkillsManagerStore {
  available = $state<SkillInfo[]>([])
  loaded = $state(false)
  error = $state('')
  #stop: (() => void) | null = null
  #request = 0

  /** Loads the list once and follows `skills:changed`, including plugin toggles. */
  start() {
    if (this.#stop) return
    this.#stop = onSkillsChanged(() => void this.refresh())
    void this.refresh()
  }

  stop() {
    this.#stop?.()
    this.#stop = null
  }

  async refresh() {
    const request = ++this.#request
    try {
      const list = (await skillsService.ListSkills()) ?? []
      if (request !== this.#request) return
      this.available = list.filter(skill => skill.enabled)
      this.error = ''
    } catch (error) {
      if (request !== this.#request) return
      this.error = error instanceof Error ? error.message : String(error)
    } finally {
      if (request === this.#request) this.loaded = true
    }
  }
}

export const skillsManager = new SkillsManagerStore()
