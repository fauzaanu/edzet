<script lang="ts">
  import { tick } from 'svelte'
  import { ChevronLeft, Plus, RefreshCw, Trash2 } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { onSkillsChanged, SkillSource, skillsService, skillSourceLabel, type SkillDetail, type SkillInfo } from '../api/skills'
  import { t } from '../i18n.svelte'
  import { studio } from '../stores/workspace.svelte'
  import SettingsHeading from './SettingsHeading.svelte'

  // Keep drafts when the user visits another section or an agent reveals a control.
  let { active, onscrolltop }: { active: boolean; onscrolltop: () => void } = $props()

  type SkillView = 'list' | 'new' | 'detail'
  let skillItems = $state<SkillInfo[]>([])
  let skillsLoading = $state(false)
  let skillsBusy = $state(false)
  let skillsError = $state('')
  let confirmingSkill = $state<string | null>(null)
  let skillView = $state<SkillView>('list')
  let newSkillName = $state('')
  let newSkillDesc = $state('')
  let newSkillBody = $state('')
  let newSkillInput = $state<HTMLInputElement>()
  let activeSkill = $state<SkillDetail | null>(null)
  let activeSkillDraft = $state('')
  let skillsRequest = 0
  const enabledSkills = $derived(skillItems.filter(item => item.enabled).length)
  const activeInfo = $derived(activeSkill ? skillItems.find(item => item.name === activeSkill?.skill.name) ?? activeSkill.skill : null)

  $effect(() => {
    if (!active) {
      confirmingSkill = null
      return
    }
    void studio.folder?.path
    void loadSkills()
    return onSkillsChanged(() => { void loadSkills() })
  })

  export function dismiss() {
    if (!confirmingSkill) return false
    confirmingSkill = null
    return true
  }

  function skillSourceTone(source: SkillSource) {
    if (source === SkillSource.SourceUser) return 'accent'
    if (source === SkillSource.SourceVault) return 'success'
    return ''
  }

  async function loadSkills(reload = false) {
    const request = ++skillsRequest
    skillsLoading = true
    skillsError = ''
    try {
      const items = reload ? await skillsService.ReloadSkills() : await skillsService.ListSkills()
      if (request === skillsRequest) {
        skillItems = items ?? []
        if (confirmingSkill && !skillItems.some(item => item.name === confirmingSkill)) confirmingSkill = null
        if (activeSkill && !skillItems.some(item => item.name === activeSkill?.skill.name)) closeSkill()
      }
    } catch (cause) {
      if (request === skillsRequest) skillsError = errorMessage(cause)
    } finally {
      if (request === skillsRequest) skillsLoading = false
    }
  }

  async function toggleSkill(skill: SkillInfo) {
    if (skillsBusy) return
    skillsBusy = true
    skillsError = ''
    try {
      const updated = await skillsService.ToggleSkill(skill.name, !skill.enabled)
      skillItems = skillItems.map(item => item.name === updated.name ? updated : item)
      if (activeSkill?.skill.name === updated.name) {
        activeSkill = { ...activeSkill, skill: updated }
      }
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }

  async function openSkill(name: string) {
    if (skillsBusy) return
    skillsBusy = true
    skillsError = ''
    confirmingSkill = null
    try {
      const detail = await skillsService.GetSkill(name)
      activeSkill = detail
      activeSkillDraft = detail.raw
      skillView = 'detail'
      await tick()
      if (active) onscrolltop()
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }

  function closeSkill() {
    activeSkill = null
    confirmingSkill = null
    skillView = 'list'
  }

  async function openNewSkill() {
    activeSkill = null
    confirmingSkill = null
    skillsError = ''
    skillView = 'new'
    await tick()
    if (active) onscrolltop()
    if (active) newSkillInput?.focus()
  }

  async function submitNewSkill(event: SubmitEvent) {
    event.preventDefault()
    if (skillsBusy) return
    const name = newSkillName.trim().toLowerCase()
    const description = newSkillDesc.trim()
    if (!name || !description) return
    skillsBusy = true
    skillsError = ''
    try {
      const created = await skillsService.CreateSkill(name, description, newSkillBody, '')
      newSkillName = ''
      newSkillDesc = ''
      newSkillBody = ''
      activeSkill = created
      activeSkillDraft = created.raw
      skillView = 'detail'
      await loadSkills()
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }

  async function saveActiveSkill(event: SubmitEvent) {
    event.preventDefault()
    if (!activeSkill || !activeSkill.skill.editable || skillsBusy) return
    skillsBusy = true
    skillsError = ''
    try {
      const updated = await skillsService.UpdateSkill(activeSkill.skill.name, '', '', activeSkillDraft)
      activeSkill = updated
      activeSkillDraft = updated.raw
      await loadSkills()
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }

  async function deleteSkill(name: string) {
    if (skillsBusy) return
    skillsBusy = true
    skillsError = ''
    try {
      await skillsService.DeleteSkill(name)
      confirmingSkill = null
      if (activeSkill?.skill.name === name) closeSkill()
      await loadSkills()
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }
</script>

{#if active}
  {#if skillView === 'list'}
    <SettingsHeading title="Skills">
      <button type="button" class="ghost icon sm" disabled={skillsLoading || skillsBusy}
        title="Reload bundled, user and vault skills" aria-label="Reload skills"
        onclick={() => void loadSkills(true)}><RefreshCw size={13} strokeWidth={1.75} /></button>
      <button type="button" class="sm" disabled={skillsBusy} title="Create a custom SKILL.md skill"
        onclick={() => void openNewSkill()}><Plus size={14} strokeWidth={1.75} />New Skill</button>
    </SettingsHeading>
    <p class="helper">
      Agent Skills (SKILL.md) load into AI prompts only while enabled.
      {#if skillItems.length}{enabledSkills} of {skillItems.length} enabled.{/if}
    </p>
    {#if skillsLoading && !skillItems.length}
      <p class="empty" role="status">Loading skills…</p>
    {:else if !skillItems.length}
      <p class="empty">No skills discovered.</p>
    {:else}
      <ul class="skill-list" aria-label="Agent Skills">
        {#each skillItems as skill (skill.name)}
          <li class="skill-row" class:disabled={!skill.enabled}>
            <button type="button" class="skill-open" disabled={skillsBusy}
              title={skill.editable ? 'Edit SKILL.md' : 'View SKILL.md'}
              aria-label={(skill.editable ? 'Edit ' : 'View ') + skill.name}
              onclick={() => void openSkill(skill.name)}>
              <span class="skill-title">
                <span class="skill-name" dir="auto">{skill.name}</span>
                <span class={['pill', skillSourceTone(skill.source)]}>{skillSourceLabel(skill)}</span>
              </span>
              <span class="skill-desc" dir="auto">{skill.description}</span>
            </button>
            <button type="button" class="switch" role="switch" aria-checked={skill.enabled} disabled={skillsBusy}
              title={skill.enabled ? 'Disable skill' : 'Enable skill'}
              aria-label={(skill.enabled ? 'Disable ' : 'Enable ') + skill.name}
              onclick={() => void toggleSkill(skill)}></button>
          </li>
        {/each}
      </ul>
    {/if}
  {:else}
    <button type="button" class="ghost sm back" onclick={closeSkill} disabled={skillsBusy}>
      <ChevronLeft size={15} strokeWidth={1.75} />Skills
    </button>
    {#if skillView === 'new'}
      <SettingsHeading title="New Skill" />
      <p class="helper">Saved as a user skill in your Edzet app data.</p>
      <form class="skill-form" onsubmit={submitNewSkill}>
        <div class="skill-form-row">
          <label>
            <span>Skill name</span>
            <input bind:this={newSkillInput} bind:value={newSkillName} dir="ltr" spellcheck="false" autocomplete="off"
              class="mono" placeholder="my-writing-skill" pattern="[a-z0-9][a-z0-9_-]*" maxlength="64" required />
          </label>
          <label>
            <span>Description</span>
            <input bind:value={newSkillDesc} dir="auto" placeholder="Short summary shown to AI" maxlength="300" required />
          </label>
        </div>
        <label>
          <span>Instructions (Markdown)</span>
          <textarea bind:value={newSkillBody} dir="auto" rows={9} class="mono"
            placeholder="# Instructions&#10;Write clear guidelines loaded on demand."></textarea>
        </label>
        <div class="form-actions">
          <button type="button" disabled={skillsBusy} onclick={closeSkill}>{t('cancel')}</button>
          <button type="submit" class="primary" disabled={skillsBusy || !newSkillName.trim() || !newSkillDesc.trim()}>Create</button>
        </div>
      </form>
    {:else if activeSkill && activeInfo}
      <div class="detail-head">
        <div class="detail-title">
          <code class="detail-name" dir="auto">{activeSkill.skill.name}/{activeSkill.skill.filename || 'SKILL.md'}</code>
          <span class={['pill', skillSourceTone(activeInfo.source)]}>{skillSourceLabel(activeInfo)}</span>
        </div>
        <button type="button" class="switch" role="switch" aria-checked={activeInfo.enabled} disabled={skillsBusy}
          title={activeInfo.enabled ? 'Disable skill' : 'Enable skill'}
          aria-label={(activeInfo.enabled ? 'Disable ' : 'Enable ') + activeInfo.name}
          onclick={() => void toggleSkill(activeInfo)}></button>
      </div>
      {#if activeInfo.description}<p class="helper" dir="auto">{activeInfo.description}</p>{/if}
      {#if activeSkill.files?.length}
        <p class="detail-meta">{activeSkill.files.length} companion {activeSkill.files.length === 1 ? 'file' : 'files'}</p>
      {/if}
      {#if activeSkill.skill.editable}
        <form class="skill-form" onsubmit={saveActiveSkill}>
          <textarea bind:value={activeSkillDraft} dir="auto" rows={14} class="mono" aria-label="SKILL.md content"></textarea>
          <div class="form-actions">
            {#if confirmingSkill === activeSkill.skill.name}
              <span class="footer-start confirm-text" role="alert">Delete this skill?</span>
              <button type="button" disabled={skillsBusy} onclick={() => { confirmingSkill = null }}>{t('cancel')}</button>
              <button type="button" class="danger" disabled={skillsBusy}
                onclick={() => { if (activeSkill) void deleteSkill(activeSkill.skill.name) }}>
                <Trash2 size={14} strokeWidth={1.75} />{t('delete')}
              </button>
            {:else}
              <button type="button" class="ghost danger footer-start" disabled={skillsBusy} title="Delete user skill"
                onclick={() => { if (activeSkill) confirmingSkill = activeSkill.skill.name }}>
                <Trash2 size={14} strokeWidth={1.75} />{t('delete')}
              </button>
              <button type="button" disabled={skillsBusy} onclick={closeSkill}>{t('cancel')}</button>
              <button type="submit" class="primary" disabled={skillsBusy || activeSkillDraft === activeSkill.raw}>{t('save')}</button>
            {/if}
          </div>
        </form>
      {:else}
        <pre class="skill-preview" dir="auto">{activeSkill.raw}</pre>
        <p class="detail-meta">This skill is read-only.</p>
      {/if}
    {/if}
  {/if}
  {#if skillsError}<p class="error" role="alert">{skillsError}</p>{/if}
{/if}

<style>
  .helper { margin-block: 0 14px; color: var(--muted); font-size: var(--fs-13); line-height: 1.5; }
  .empty { padding: 14px 0; color: var(--quiet); font-size: var(--fs-13); }

  .skill-list {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    grid-auto-rows: max-content;
    margin: 0;
    list-style: none;
    padding: 0 14px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
  }
  .skill-row + .skill-row { border-block-start: 1px solid var(--line); }
  .skill-row {
    flex: none;
    display: flex;
    align-items: center;
    gap: 16px;
    min-inline-size: 0;
  }
  .skill-open {
    flex: 1;
    min-inline-size: 0;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-content: stretch;
    justify-items: start;
    gap: 3px;
    margin-inline: -8px 0;
    padding: 10px 8px;
    border-radius: var(--r-control);
    background: transparent;
    white-space: normal;
    text-align: start;
    font-weight: 400;
  }
  .skill-open:hover:not(:disabled) { background: var(--hover); }
  .skill-open:disabled { color: inherit; }
  .skill-row.disabled .skill-name { color: var(--muted); }
  .skill-title, .detail-title { max-inline-size: 100%; overflow-wrap: anywhere; display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; min-inline-size: 0; }
  .skill-name { font-size: var(--fs-control); font-weight: 600; color: var(--ink); overflow-wrap: anywhere; }
  .skill-desc {
    max-inline-size: 100%;
    overflow-wrap: anywhere;
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 1.45;
  }

  .back { justify-self: start; margin: -4px 0 8px -8px; padding-inline: 4px 10px; color: var(--muted); }
  .back:hover:not(:disabled) { color: var(--ink); }
  .detail-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; min-block-size: 32px; }
  .detail-name { font-size: 15px; font-weight: 600; color: var(--ink); overflow-wrap: anywhere; }
  .detail-meta { margin-block: 0 10px; color: var(--quiet); font-size: var(--fs-12); }
  .skill-form { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
  .skill-form label { min-inline-size: 0; display: grid; gap: 5px; }
  .skill-form input { inline-size: 100%; }
  .skill-form-row { display: grid; grid-template-columns: minmax(0, 13rem) minmax(0, 1fr); gap: 10px; }
  .mono { font-family: var(--mono-font); font-size: var(--fs-13); }
  .skill-form textarea { inline-size: 100%; line-height: 1.55; }
  .skill-form :is(input, textarea) { background: var(--paper); }
  .skill-preview {
    margin: 0 0 8px;
    padding: 12px 14px;
    overflow: auto;
    border-radius: var(--r-control);
    background: var(--surface);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: var(--fs-12);
    line-height: 1.55;
  }
  .form-actions { display: flex; align-items: center; justify-content: flex-end; flex-wrap: wrap; gap: 8px; }
  .form-actions .footer-start { margin-inline-end: auto; }
  .confirm-text { color: var(--danger); font-size: var(--fs-13); }
  @container preferences (max-width: 440px) {
    .skill-form-row { grid-template-columns: minmax(0, 1fr); }
  }
</style>
