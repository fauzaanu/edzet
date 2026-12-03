<script lang="ts">
  import { Plus } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { library, record, Register, workspace, type StyleProfile } from '../api/workspace'
  import { registers, tone } from '../editor/registers'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  let editing = $state(false)
  let profile = $state<StyleProfile | null>(null)
  let name = $state('')
  let register = $state(Register.RegisterOrdinary)
  let instructions = $state('')
  let scope = $state('')
  let busy = $state(false)
  let error = $state('')

  const document = $derived(editor.draft?.document.projectId === studio.projectId ? editor.draft?.document : undefined)
  const defaultProfile = $derived(studio.styles.find(item => item.id === studio.project?.defaultStyleId))
  const locked = $derived(busy || studio.switching || editor.locked || editor.inlinePaused)

  function edit(item: StyleProfile | null) {
    editing = true
    profile = item
    name = item?.name ?? ''
    register = item?.register ?? Register.RegisterOrdinary
    instructions = item?.instructions ?? ''
    scope = item?.projectId ?? ''
    error = ''
  }

  async function save(event: SubmitEvent) {
    event.preventDefault()
    busy = true
    error = ''
    try {
      const item = { ...(profile ?? record()), name: name.trim(), register, instructions, projectId: scope || null }
      if (profile) await library.UpdateStyle(item, profile.version)
      else await library.CreateStyle(item)
      await studio.refresh()
      editing = false
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  async function chooseDefault(input: HTMLSelectElement) {
    const id = input.value
    const project = studio.project
    if (locked || !project || (project.defaultStyleId ?? '') === id) return
    busy = true
    error = ''
    try {
      await workspace.UpdateProject({ ...project, defaultStyleId: id || null }, project.version)
      await studio.refresh()
    } catch (cause) {
      input.value = project.defaultStyleId ?? ''
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

{#snippet profiles()}
  {#each studio.styles as item (item.id)}
    {@const style = tone(item.register)}
    <option value={item.id}>{item.name}{style ? ' · ' + style.label : ''}</option>
  {/each}
{/snippet}

{#if studio.project}
  <section class="settings-section" aria-labelledby="style-defaults">
    <h3 id="style-defaults">Defaults</h3>
    <div class="two-columns">
      <label>{t('workspaceDefault')}
        <select dir="auto" disabled={locked} value={studio.project.defaultStyleId ?? ''}
          onchange={event => void chooseDefault(event.currentTarget)}>
          <option value="">{t('noProfile')}</option>
          {@render profiles()}
        </select>
      </label>
      {#if document}
        <label>{t('documentRegister')}
          <select dir="auto" disabled={locked} value={document.styleId ?? ''}
            onchange={event => editor.editDocument({ styleId: event.currentTarget.value || null })}>
            <option value="">{t('useWorkspaceDefault')} · {defaultProfile?.name ?? t('noProfile')}</option>
            {@render profiles()}
          </select>
        </label>
      {/if}
    </div>
  </section>
{/if}

<section class="settings-section" aria-labelledby="style-profiles">
  <div class="section-heading">
    <h3 id="style-profiles">Profiles</h3>
    <button type="button" class="ghost" disabled={busy} onclick={() => edit(null)}><Plus size={14} strokeWidth={1.75} />{t('newProfile')}</button>
  </div>
  <label>{t('profileToEdit')}
    <select dir="auto" value={profile?.id ?? ''} disabled={busy}
      onchange={event => {
        const item = studio.styles.find(entry => entry.id === event.currentTarget.value)
        if (item) edit(item)
      }}>
      <option value="" disabled>{t('editProfile')}</option>
      {#each studio.styles as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
    </select>
  </label>
  {#if editing}
    <form class="form profile-form" onsubmit={save}>
      <div class="two-columns">
        <label>{t('name')} <input dir="auto" required bind:value={name} /></label>
        <label>{t('register')}
          <select bind:value={register}>
            {#each registers as item (item.id)}<option value={item.id}>{item.label}</option>{/each}
          </select>
        </label>
      </div>
      <label>{t('scope')}
        <select bind:value={scope} disabled={!!profile}>
          <option value="">{t('shared')}</option>
          {#if studio.project}<option value={studio.project.id}>{t('workspacePrefix')} {studio.project.name}</option>{/if}
        </select>
      </label>
      <label>{t('writingInstructions')} <textarea rows="4" dir="auto" bind:value={instructions}></textarea></label>
      <button class="primary" disabled={busy || !name.trim()}>{t('save')}</button>
    </form>
  {/if}
</section>
{#if error}<p role="alert" class="error">{error}</p>{/if}

<style>
  .profile-form { padding-block-start: 4px; }
</style>
