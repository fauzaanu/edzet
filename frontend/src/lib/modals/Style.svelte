<script lang="ts">
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { library, record, Register, type StyleProfile } from '../api/workspace'
  import { studio } from '../stores/workspace.svelte'

  import { registerLabel, registerNames } from '../editor/registers'
  import RegisterPicker from './RegisterPicker.svelte'

  let editing = $state(false)
  let profile = $state<StyleProfile | null>(null)
  let name = $state('')
  let register = $state(Register.RegisterOrdinary)
  let instructions = $state('')
  let scope = $state('')
  let busy = $state(false)
  let error = $state('')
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
</script>

<div class="toolbar">
  <label class="sr-only" for="profile-edit">{t('profileToEdit')}</label>
  <select id="profile-edit" dir="auto" value={profile?.id ?? ''} disabled={busy}
    onchange={event => {
      const item = studio.styles.find(entry => entry.id === event.currentTarget.value)
      if (item) edit(item)
    }}>
    <option value="" disabled>{t('editProfile')}</option>
    {#each studio.styles as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
  </select>
  <button disabled={busy} onclick={() => edit(null)}>{t('newProfile')}</button>
</div>
{#if editing}
  <form class="form" onsubmit={save}>
    <label>{t('name')} <input lang="dv" dir="auto" required bind:value={name} /></label>
    <label>{t('register')}
      <select bind:value={register}>
        {#each Object.entries(registerNames) as [value, names]}<option {value}>{registerLabel(names)}</option>{/each}
      </select>
    </label>
    <label>{t('scope')}
      <select bind:value={scope} disabled={!!profile}>
        <option value="">{t('shared')}</option>
        {#if studio.project}<option value={studio.project.id}>{t('workspacePrefix')} {studio.project.name}</option>{/if}
      </select>
    </label>
    <label>{t('writingInstructions')} <textarea rows="4" lang="dv" dir="auto" bind:value={instructions}></textarea></label>
    <button class="primary" disabled={busy || !name.trim()}>{t('save')}</button>
  </form>
{/if}
{#if error}<p role="alert" class="error">{error}</p>{/if}

<RegisterPicker />
