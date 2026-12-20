<script lang="ts">
  import { ArrowLeft, Copy, Trash2 } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { skillsService, skillSourceLabel, type SkillDetail, type SkillInfo } from '../api/skills'
  import { nameHint, validSkillName } from '../ai/skillsManager'
  import { forkName, readDraft, slug, writeDraft } from '../ai/skillWriter'
  import SkillKinds from './SkillKinds.svelte'
  import SkillPreview from './SkillPreview.svelte'
  import SkillFiles from './SkillFiles.svelte'

  let { initial, items, onchanged, onback }: {
    initial: SkillDetail | null
    items: SkillInfo[]
    onchanged: (next?: SkillDetail) => void
    onback: () => void
  } = $props()
  const editable = $derived(!initial || initial.skill.editable)
  const original = $derived(readDraft(initial?.raw ?? ''))
  let draft = $state(untrack(() => structuredClone(original)))
  let raw = $state(untrack(() => initial?.raw ?? ''))
  let mode = $state(untrack(() => editable ? 'Write' : 'Preview'))
  let files = $state<ReturnType<typeof SkillFiles>>()
  let confirm = $state('')
  let busy = $state(false)
  let error = $state('')
  let message = $state('')
  const isRaw = $derived(mode === 'Raw SKILL.md')
  const parsed = $derived.by(() => {
    if (!isRaw || !editable) return { value: draft, error: '' }
    try { return { value: readDraft(raw), error: '' } }
    catch (cause) { return { value: null, error: errorMessage(cause) } }
  })
  const name = $derived(parsed.value?.name ?? '')
  const invalid = $derived(initial ? name !== initial.skill.name : !validSkillName.test(name))
  const duplicate = $derived(!initial && items.some(item => item.editable && item.name === name))
  const summary = $derived(parsed.value?.description.trim() ?? '')
  const tooLong = $derived(new TextEncoder().encode(summary).length > 1024)
  const instructions = $derived(isRaw ? raw : draft.body)
  const words = $derived(instructions.match(/\S+/gu)?.length ?? 0)
  const dirty = $derived(editable && (isRaw ? raw !== (initial?.raw ?? '') :
    JSON.stringify(draft) !== JSON.stringify(original) || raw !== (initial?.raw ?? '')))

  function changeMode(next: string) {
    if (next === mode) return
    error = ''
    try {
      if (editable && next === 'Raw SKILL.md') {
        if (!raw || JSON.stringify(draft) !== JSON.stringify(readDraft(raw))) raw = writeDraft(draft, raw)
      } else if (editable && isRaw) {
        if (!parsed.value) return
        draft = parsed.value
      }
      mode = next
    } catch (cause) { error = errorMessage(cause) }
  }

  function back() {
    if (files?.guardClose()) return
    if (dirty) confirm = 'discard'
    else onback()
  }

  export function dismiss() {
    if (busy || files?.dismiss()) return true
    if (confirm) confirm = ''
    else back()
    return true
  }

  async function run(action: () => Promise<void>) {
    if (busy) return
    busy = true
    message = error = confirm = ''
    try { await action() }
    catch (cause) { error = errorMessage(cause) }
    finally { busy = false }
  }

  function save() {
    void run(async () => {
      const input = { name, raw: isRaw ? raw : writeDraft(draft, raw) }
      const result = await (initial ? skillsService.UpdateSkill(input) : skillsService.CreateSkill(input))
      draft = readDraft(result.raw)
      raw = result.raw
      onchanged(result)
      message = 'Saved'
    })
  }

  function fork(source: string) {
    void run(async () => onchanged(await skillsService.ForkSkill(source, forkName(source, items))))
  }

  function remove(name: string) {
    void run(async () => { await skillsService.DeleteSkill(name); onchanged() })
  }
</script>

<div class="writer">
  <div class="row">
    <button class="ghost icon sm" disabled={busy} aria-label="Back to skills" title="Back to skills" onclick={back}><ArrowLeft size={16} /></button>
    <h2>{initial ? editable ? 'Skill Writer' : initial.skill.name : 'New Skill'}</h2>
    <span class="pill">{initial ? skillSourceLabel(initial.skill) : 'User · Global'}</span>
    <div class="actions">
      {#if editable}
        {#if message && !dirty}<span role="status">{message}</span>{/if}
        {#if initial}
          <button class="ghost sm danger" disabled={busy} onclick={() => { confirm = 'delete' }}><Trash2 size={14} />Delete</button>
        {/if}
        <button class="primary" disabled={busy || invalid || !summary || tooLong || duplicate || !dirty} onclick={save}>{initial ? 'Save changes' : 'Create skill'}</button>
      {:else if initial}
        <button class="primary" disabled={busy} onclick={() => initial && fork(initial.skill.name)}><Copy size={15} />Fork to User Skill</button>
      {/if}
    </div>
  </div>
  {#if confirm}
    <div class="row confirm" role="alert">
      <strong>{confirm === 'delete' ? 'Delete this skill and all its files?' : 'Discard unsaved changes?'}</strong>
      <button class="sm" onclick={() => { confirm = '' }}>Cancel</button>
      <button class="danger sm" onclick={() => confirm === 'delete' && initial ? remove(initial.skill.name) : onback()}>{confirm === 'delete' ? 'Delete skill' : 'Discard'}</button>
    </div>
  {/if}
  {#if error || parsed.error}<p class="error" role="alert">{error || parsed.error}</p>{/if}

  {#if editable && !isRaw}
    <fieldset disabled={busy}>
      <div class="fields main">
        <label>Name
          <input bind:value={draft.name} readonly={!!initial} dir="ltr" spellcheck="false" placeholder="my-writing-skill" aria-invalid={!!name && invalid} />
        </label>
        <label>Description
          <input dir="auto" bind:value={draft.description} placeholder="When should AI use this skill?" />
        </label>
      </div>
      {#if !initial && draft.name && invalid && slug(draft.name)}
        <div><button class="sm" onclick={() => { draft.name = slug(draft.name) }}>Use {slug(draft.name)}</button></div>
      {/if}
      <SkillKinds bind:kinds={draft.defaultFor} />
      <div class="fields">
        <label>License<input dir="auto" bind:value={draft.license} placeholder="Optional" /></label>
        <label>Compatibility<input dir="auto" bind:value={draft.compatibility} placeholder="Requirements" /></label>
        <label>Allowed tools<input dir="auto" bind:value={draft.tools} placeholder="Comma-separated" /></label>
      </div>
    </fieldset>
  {:else if !editable && initial}
    <p dir="auto">{initial.skill.description}</p>
    <p class="muted">Read-only · Fork to edit a global copy.</p>
  {/if}
  {#if editable && !parsed.error}
    {#if invalid && (name || initial)}<p class="error">{initial ? 'Keep the existing skill name in the header.' : nameHint}</p>{/if}
    {#if duplicate}<p class="error">A user skill with this name already exists.</p>{/if}
    {#if tooLong}<p class="error">Keep the description within 1,024 UTF-8 bytes.</p>{/if}
  {/if}

  <div class="row">
    <div class="modes" role="group" aria-label="Editor mode">
      {#each editable ? ['Write', 'Split', 'Preview', 'Raw SKILL.md'] : ['Preview', 'Raw SKILL.md'] as option}
        <button class="sm" aria-pressed={mode === option} disabled={busy} onclick={() => changeMode(option)}>{option}</button>
      {/each}
    </div>
    <span class="muted">{words} {words === 1 ? 'word' : 'words'} · {Array.from(instructions).length} characters</span>
  </div>
  <div class="editor" class:split={mode === 'Split'}>
    {#if isRaw && editable}
      <textarea rows="20" aria-label="Raw SKILL.md" spellcheck="false" dir="auto" bind:value={raw} readonly={busy}></textarea>
    {:else}
      {#if mode === 'Write' || mode === 'Split'}
        <textarea rows="10" aria-label="Instructions" dir="auto" bind:value={draft.body} readonly={busy}
          placeholder="Write Markdown instructions for the AI…"></textarea>
      {/if}
      {#if mode !== 'Write'}
        <SkillPreview text={instructions} raw={isRaw} />
      {/if}
    {/if}
  </div>
  {#if initial}<SkillFiles bind:this={files} detail={initial} />{:else}<p class="muted">Create the skill to add companion files.</p>{/if}
</div>

<style>
  .writer { display: flex; flex-direction: column; gap: 13px; }
  .row, .actions, .modes { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .actions { margin-inline-start: auto; }
  .row { justify-content: space-between; }
  h2 { margin-inline-end: 2px; font-size: 18px; letter-spacing: -.015em; }
  .writer .pill { block-size: auto; min-block-size: 20px; white-space: normal; }
  .confirm { padding: 10px 14px; background: var(--danger-tint); border-radius: var(--r-control); }
  strong { margin-inline-end: auto; }
  fieldset { min-inline-size: 0; display: flex; flex-direction: column; gap: 14px; padding: 16px; margin: 0; background: var(--paper); border: 0; border-radius: var(--r-card); box-shadow: var(--raise-1); }
  .fields, .editor { display: grid; gap: 12px; align-content: start; grid-auto-rows: max-content; grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .main { grid-template-columns: minmax(0, 1fr) minmax(0, 2fr); }
  input, label { min-inline-size: 0; inline-size: 100%; }
  .modes { gap: 2px; }
  .modes button { padding-inline: 10px; }
  .muted { color: var(--muted); font-size: var(--fs-12); }
  .editor { grid-template-columns: minmax(0, 1fr); background: var(--paper); border-radius: var(--r-card); box-shadow: var(--raise-1); }
  .editor.split { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1px; background: var(--line); }
  textarea { font-family: var(--mono-font); font-size: var(--fs-13); line-height: 1.65; padding: 14px; background: var(--paper); min-block-size: 220px; }
  .editor textarea:focus-visible { border-color: transparent; background-color: color-mix(in srgb, var(--paper) 97%, var(--accent)); }
  .editor :global(article) { min-block-size: 220px; }
  .editor.split :global(article) { max-block-size: 50vh; }
  @container preferences (max-width: 510px) {
    .fields, .editor.split { grid-template-columns: minmax(0, 1fr); }
  }
</style>
