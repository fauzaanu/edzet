<script lang="ts">
  import { errorMessage } from '../api/errors'
  import { library, record, Register, workspace, type StyleProfile } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  const registers = [
    [Register.RegisterHighest, 'އެންމެ މާތް'],
    [Register.RegisterFormal, 'މާތް'],
    [Register.RegisterOrdinary, 'އާދައިގެ'],
    [Register.RegisterLiterary, 'އަދަބީ'],
  ] as const

  let editing = $state(false)
  let profile = $state<StyleProfile | null>(null)
  let name = $state('')
  let register = $state(Register.RegisterOrdinary)
  let instructions = $state('')
  let scope = $state('')
  let busy = $state(false)
  let error = $state('')
  let active = $derived(editor.draft?.document.projectId === studio.projectId ? editor.draft?.document : undefined)

  async function setDefault(id: string) {
    if (!studio.project) return
    const project = studio.project
    busy = true
    error = ''
    try {
      await workspace.UpdateProject({ ...project, defaultStyleId: id || null }, project.version)
      await studio.refresh()
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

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

{#if studio.project}
  <label>Project default
    <select dir="auto" disabled={busy} value={studio.project.defaultStyleId ?? ''}
      onchange={event => void setDefault(event.currentTarget.value)}>
      <option value="">No profile</option>
      {#each studio.styles as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
    </select>
  </label>
{/if}
{#if active}
  <label>Document override
    <select dir="auto" disabled={editor.locked} value={active.styleId ?? ''}
      onchange={event => editor.editDocument({ styleId: event.currentTarget.value || null })}>
      <option value="">Use project default</option>
      {#each studio.styles as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
    </select>
  </label>
{/if}
<div class="toolbar profile-tools">
  <label class="sr-only" for="profile-edit">Profile to edit</label>
  <select id="profile-edit" dir="auto" value={profile?.id ?? ''} disabled={busy}
    onchange={event => {
      const item = studio.styles.find(entry => entry.id === event.currentTarget.value)
      if (item) edit(item)
    }}>
    <option value="" disabled>Edit profile</option>
    {#each studio.styles as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
  </select>
  <button disabled={busy} onclick={() => edit(null)}>+ Profile</button>
</div>
{#if editing}
  <form class="form" onsubmit={save}>
    <label>Name <input lang="dv" dir="auto" required bind:value={name} /></label>
    <label>Register
      <select lang="dv" dir="rtl" bind:value={register}>
        {#each registers as [value, label]}<option {value}>{label}</option>{/each}
      </select>
    </label>
    <label>Scope
      <select bind:value={scope} disabled={!!profile}>
        <option value="">Shared</option>
        {#if studio.project}<option value={studio.project.id}>Project · {studio.project.name}</option>{/if}
      </select>
    </label>
    <label>Writing instructions <textarea rows="4" lang="dv" dir="auto" bind:value={instructions}></textarea></label>
    <button class="primary" disabled={busy || !name.trim()}>Save</button>
  </form>
{/if}
{#if editor.error && active}<p role="alert" class="error">{editor.error}</p>{/if}
{#if error}<p role="alert" class="error">{error}</p>{/if}
