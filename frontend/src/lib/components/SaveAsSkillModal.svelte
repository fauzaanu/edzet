<script lang="ts">
  import { Button, Checkbox, Input, Textarea } from '../ui'
  import { onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { skillsService, type DocumentInput } from '../api/skills'
  import { nameHint, validSkillName } from '../ai/skillsManager'
  import { openSkills } from '../studioView'
  import Modal from './Modal.svelte'
  import SkillKinds from './SkillKinds.svelte'

  let { input, onclose }: { input: DocumentInput; onclose: () => void } = $props()
  let name = $state('')
  let description = $state('')
  let body = $state('')
  let kinds = $state<string[]>([])
  let existing = $state<string[]>([])
  let overwrite = $state(false)
  let license = $state('')
  let saved = $state('')
  let loading = $state(true)
  let saving = $state(false)
  let error = $state('')
  const tooLong = $derived(Array.from(description.trim()).length > 1024)
  const collision = $derived(existing.includes(name))
  const valid = $derived(validSkillName.test(name))

  onMount(() => {
    void Promise.all([skillsService.DocumentSkillDraft(input), skillsService.ListSkills()]).then(([draft, items]) => {
      name = draft.name
      description = draft.description ?? ''
      body = draft.body ?? ''
      existing = (items ?? []).filter(skill => skill.editable).map(skill => skill.name)
      loading = false
    }).catch(cause => { error = errorMessage(cause) })
  })

  async function save() {
    saving = true
    error = ''
    try {
      const result = await skillsService.SaveDocumentAsSkill({ ...input, name, description, license, defaultFor: kinds, overwrite: collision && overwrite })
      saved = result.skill.name
    } catch (cause) {
      error = errorMessage(cause)
      const items = await skillsService.ListSkills().catch(() => null)
      if (items) existing = items.filter(skill => skill.editable).map(skill => skill.name)
    } finally { saving = false }
  }
</script>

<Modal title={saved ? 'Skill saved' : 'Save as Skill'} {onclose} closable={!saving}>
  {#if saved}
    <p role="status"><strong dir="auto">{saved}</strong> is enabled and available in Chat across all projects.</p>
  {:else if !loading}
    <fieldset disabled={saving}>
      <p>Save a global copy of <strong dir="auto">{input.title || 'Untitled'}</strong> for use in Chat.</p>
      <label>Name<Input dir="ltr" bind:value={name} aria-invalid={!valid} spellcheck="false" oninput={() => { overwrite = false }} /></label>
      {#if !valid}<p class="error">{nameHint}</p>{/if}
      {#if collision}
        <div class="collision">
          <p>A global user skill has this name. Saving replaces its instructions.</p>
          <label><Checkbox bind:checked={overwrite} />Overwrite existing skill</label>
        </div>
      {/if}
      <label>Description<Textarea rows={2} dir="auto" bind:value={description} /></label>
      {#if tooLong}<p class="error">Keep the description within 1,024 characters.</p>{/if}
      <SkillKinds bind:kinds />
      <label>License<Input dir="auto" placeholder="Optional" bind:value={license} /></label>
      <div>Instructions preview<pre dir="auto" data-selectable>{body.slice(0, 600)}{body.length > 600 ? '…' : ''}</pre></div>
    </fieldset>
  {:else if !error}
    <p role="status">Preparing instructions…</p>
  {/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#snippet footer()}
    {#if saved}
      <Button onclick={() => { onclose(); void openSkills(saved) }}>Open in Skill Writer</Button>
      <Button variant="primary" onclick={onclose}>Done</Button>
    {:else}
      <Button disabled={saving} onclick={onclose}>Cancel</Button>
      <Button variant="primary" disabled={loading || saving || !valid || tooLong || !description.trim() || (collision && !overwrite)} onclick={save}>Save as Skill</Button>
    {/if}
  {/snippet}
</Modal>

<style>
  fieldset { min-inline-size: 0; padding: 0; margin: 0; border: 0; display: flex; flex-direction: column; gap: 14px; font-size: var(--fs-13); }
  p { overflow-wrap: anywhere; line-height: 1.55; }
  .collision { background: var(--warning-tint); border-radius: var(--r-control); padding: 10px; }
  .collision label { display: flex; align-items: center; margin-block-start: 6px; color: var(--ink); }
  pre { margin: 6px 0 0; background: var(--surface); padding: 10px; border-radius: var(--r-control); max-block-size: 120px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.6; }
</style>
