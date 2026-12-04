<script lang="ts">
  import { Plus, Trash2 } from '@lucide/svelte'
  import { tick } from 'svelte'
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { library, record, Register, workspace, type StyleProfile } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  // Register names follow the stored values; the Thaana name sits in the tooltip.
  const registerOptions = [
    { id: Register.RegisterOrdinary, label: 'Ordinary', thaana: 'އާދައިގެ', tone: 'ordinary' },
    { id: Register.RegisterFormal, label: 'Formal', thaana: 'މާތް', tone: 'formal' },
    { id: Register.RegisterHighest, label: 'Highest', thaana: 'އެންމެ މާތް', tone: 'highest' },
    { id: Register.RegisterLiterary, label: 'Literary', thaana: 'އަދަބީ', tone: 'literary' },
  ] as const
  const registerOf = (value: Register) => registerOptions.find(item => item.id === value)

  let editing = $state(false)
  let confirmDelete = $state(false)
  let profile = $state<StyleProfile | null>(null)
  let name = $state('')
  let register = $state(Register.RegisterOrdinary)
  let instructions = $state('')
  let scope = $state('')
  let busy = $state(false)
  let error = $state('')
  let nameInput = $state<HTMLInputElement>()

  const document = $derived(editor.draft?.document.projectId === studio.projectId ? editor.draft?.document : undefined)
  const defaultProfile = $derived(studio.styles.find(item => item.id === studio.project?.defaultStyleId))
  const documentProfile = $derived(document?.styleId ? studio.styles.find(item => item.id === document.styleId) : undefined)
  const locked = $derived(busy || studio.switching || editor.locked || editor.inlinePaused)
  const profileInUse = $derived(!!profile && (studio.project?.defaultStyleId === profile.id || document?.styleId === profile.id))
  const dirty = $derived(!profile || name.trim() !== profile.name || register !== profile.register || instructions !== profile.instructions)

  async function edit(item: StyleProfile | null) {
    if (editing && profile?.id === item?.id && item) {
      close()
      return
    }
    editing = true
    confirmDelete = false
    profile = item
    name = item?.name ?? ''
    register = item?.register ?? Register.RegisterOrdinary
    instructions = item?.instructions ?? ''
    scope = item?.projectId ?? ''
    error = ''
    if (!item) {
      await tick()
      nameInput?.focus()
    }
  }

  function close() {
    editing = false
    profile = null
    confirmDelete = false
  }

  async function save(event: SubmitEvent) {
    event.preventDefault()
    if (busy || !name.trim()) return
    busy = true
    error = ''
    try {
      const item = { ...(profile ?? record()), name: name.trim(), register, instructions, projectId: scope || null }
      if (profile) await library.UpdateStyle(item, profile.version)
      else await library.CreateStyle(item)
      await studio.refresh()
      close()
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  async function remove() {
    const target = profile
    if (!target || locked) return
    busy = true
    error = ''
    try {
      if (!await editor.flush()) {
        error = editor.error || t('resolveFirst')
        return
      }
      await library.DeleteStyle(target.id, target.version)
      await studio.refresh()
      close()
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

  function preview(text: string) {
    return text.replace(/\s+/gu, ' ').trim()
  }
</script>

{#snippet registerPill(value: Register | undefined)}
  {@const option = value ? registerOf(value) : undefined}
  {#if option}
    <span class={['pill', 'register', option.tone]} title={option.label + ' · ' + option.thaana}>{option.label}</span>
  {/if}
{/snippet}

{#snippet profileOptions()}
  {#each studio.styles as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
{/snippet}

{#snippet editorForm()}
  <form class="profile-editor" onsubmit={save} aria-label={profile ? 'Edit ' + profile.name : t('newProfile')}>
    {#if confirmDelete && profile}
      <div class="delete-confirm" role="alert">
        <p><bdi>{profile.name}</bdi> · {t('confirmDelete')}</p>
        {#if profileInUse}
          <p class="helper">Workspace and document assignments that use it fall back to no profile.</p>
        {/if}
      </div>
      <div class="editor-actions">
        <button type="button" disabled={busy} onclick={() => { confirmDelete = false }}>{t('cancel')}</button>
        <button class="danger" type="button" disabled={locked} onclick={() => void remove()}>
          <Trash2 size={14} strokeWidth={1.75} />{t('delete')}
        </button>
      </div>
    {:else}
      <div class="editor-grid">
        <label>{t('name')} <input bind:this={nameInput} dir="auto" required bind:value={name} /></label>
        <label>{t('scope')}
          <select bind:value={scope} disabled={!!profile}>
            <option value="">{t('shared')}</option>
            {#if studio.project}<option value={studio.project.id}>{t('workspacePrefix')} {studio.project.name}</option>{/if}
          </select>
        </label>
      </div>
      <div class="field">
        <span class="field-label" id="style-register-label">{t('register')}</span>
        <div class="segmented" role="radiogroup" aria-labelledby="style-register-label">
          {#each registerOptions as option (option.id)}
            <button type="button" role="radio" aria-checked={register === option.id} title={option.thaana}
              class:active={register === option.id} onclick={() => { register = option.id }}>{option.label}</button>
          {/each}
        </div>
      </div>
      <label>{t('writingInstructions')}
        <textarea rows="6" dir="auto" bind:value={instructions}
          placeholder="Describe tone, sentence length, honorifics and punctuation."></textarea>
      </label>
      <div class="editor-actions">
        {#if profile}
          <button type="button" class="ghost danger footer-start" disabled={locked} onclick={() => { confirmDelete = true }}>
            <Trash2 size={14} strokeWidth={1.75} />{t('delete')}
          </button>
        {/if}
        <button type="button" disabled={busy} onclick={close}>{t('cancel')}</button>
        <button class="primary" disabled={busy || !name.trim() || !dirty}>{t('save')}</button>
      </div>
    {/if}
  </form>
{/snippet}

{#if studio.project}
  <section class="style-section" aria-labelledby="style-defaults">
    <h3 id="style-defaults" class="section-title">Defaults</h3>
    <p class="helper">AI drafts and edits follow the document style, or the workspace default when none is set.</p>
    <div class="rows">
      <label class="setting-row">
        <span class="setting-label">{t('workspaceDefault')}</span>
        <span class="control">
          <select dir="auto" disabled={locked} value={studio.project.defaultStyleId ?? ''}
            onchange={event => void chooseDefault(event.currentTarget)}>
            <option value="">{t('noProfile')}</option>
            {@render profileOptions()}
          </select>
          {@render registerPill(defaultProfile?.register)}
        </span>
      </label>
      {#if document}
        <label class="setting-row">
          <span class="setting-label">{t('documentRegister')}</span>
          <span class="control">
            <select dir="auto" disabled={locked} value={document.styleId ?? ''}
              onchange={event => editor.editDocument({ styleId: event.currentTarget.value || null })}>
              <option value="">{t('useWorkspaceDefault')}{defaultProfile ? ' · ' + defaultProfile.name : ''}</option>
              {@render profileOptions()}
            </select>
            {@render registerPill((documentProfile ?? defaultProfile)?.register)}
          </span>
        </label>
      {/if}
    </div>
  </section>
{/if}

<section class="style-section" aria-labelledby="style-profiles">
  <div class="section-head">
    <h3 id="style-profiles" class="section-title">Profiles</h3>
    <button type="button" class="sm" disabled={busy} aria-expanded={editing && !profile} onclick={() => void edit(null)}>
      <Plus size={14} strokeWidth={1.75} />{t('newProfile')}
    </button>
  </div>
  <ul class="profiles" aria-label="Style profiles">
    {#if editing && !profile}
      <li class="profile-item open">{@render editorForm()}</li>
    {/if}
    {#each studio.styles as item (item.id)}
      {@const selected = editing && profile?.id === item.id}
      <li class="profile-item" class:open={selected}>
        <button type="button" class="profile-row" aria-expanded={selected} disabled={busy} onclick={() => void edit(item)}>
          <span class="profile-line">
            <bdi class="profile-name">{item.name}</bdi>
            {@render registerPill(item.register)}
            {#if studio.project?.defaultStyleId === item.id}<span class="pill accent">Default</span>{/if}
            {#if document?.styleId === item.id}<span class="pill">This document</span>{/if}
          </span>
          <span class="profile-preview" dir="auto">{preview(item.instructions) || 'No extra instructions'}</span>
        </button>
        {#if selected}{@render editorForm()}{/if}
      </li>
    {:else}
      {#if !editing}<li class="empty">No style profiles yet.</li>{/if}
    {/each}
  </ul>
</section>
{#if error}<p role="alert" class="error">{error}</p>{/if}

<style>
  .style-section { display: grid; align-content: start; }
  .section-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-block-size: 32px; margin-block-start: 8px; }
  .section-title { margin-block: 16px 0; color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .section-head .section-title { margin-block: 0; }
  .helper { margin-block: 4px 8px; color: var(--muted); font-size: 12.5px; line-height: 1.5; }

  .rows { display: grid; }
  .setting-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 18rem);
    align-items: center;
    gap: 16px;
    min-block-size: 48px;
    padding-block: 8px;
  }
  .setting-row + .setting-row { border-block-start: 1px solid var(--line); }
  .setting-label { color: var(--ink); font-size: var(--fs-control); font-weight: 400; }
  .control { display: flex; align-items: center; gap: 8px; min-inline-size: 0; }
  .control select { flex: 1; min-inline-size: 0; }

  .pill.register.formal { background: var(--accent-tint); color: var(--accent); }
  .pill.register.highest { background: light-dark(rgb(114 81 165 / 11%), rgb(197 169 255 / 14%)); color: light-dark(#6741a8, #c5a9ff); }
  .pill.register.literary { background: light-dark(rgb(15 118 110 / 10%), rgb(125 211 200 / 13%)); color: light-dark(#0f766e, #7dd3c8); }

  .profiles { display: grid; gap: 2px; margin: 8px 0 0; padding: 0; list-style: none; }
  .profile-item { display: grid; border-radius: var(--r-control); }
  .profile-item.open { background: var(--chrome); box-shadow: inset 0 0 0 1px var(--line); }
  .profile-row {
    display: grid;
    justify-content: stretch;
    justify-items: start;
    align-content: center;
    gap: 3px;
    min-block-size: 56px;
    padding: 8px 12px;
    border-radius: var(--r-control);
    background: transparent;
    white-space: normal;
    text-align: start;
    font-weight: 400;
  }
  .profile-row:hover:not(:disabled) { background: var(--hover); }
  .profile-item.open .profile-row, .profile-item.open .profile-row:hover { background: var(--selection); }
  .profile-row:disabled { color: inherit; }
  .profile-line { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; min-inline-size: 0; }
  .profile-name { margin-inline-end: 2px; color: var(--ink); font-size: var(--fs-control); font-weight: 600; }
  .profile-preview {
    max-inline-size: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-size: 12.5px;
  }
  .empty { padding: 14px 12px; color: var(--quiet); font-size: var(--fs-13); }

  .profile-editor { display: grid; gap: 14px; padding: 14px 12px 12px; }
  .editor-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 12rem); gap: 12px; }
  .field { display: grid; gap: 6px; }
  .field-label { color: var(--muted); font-size: var(--fs-13); font-weight: 500; }
  .segmented {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .segmented button { min-block-size: 28px; padding-inline: 6px; border-radius: 6px; background: transparent; color: var(--muted); font-size: var(--fs-13); }
  .segmented button:hover:not(.active) { color: var(--ink); background: var(--hover); }
  .segmented button.active { background: var(--elevated); color: var(--ink); box-shadow: var(--raise-1); }
  .segmented button:focus-visible { outline-offset: -2px; }
  .profile-editor textarea { inline-size: 100%; }
  .editor-actions { display: flex; align-items: center; justify-content: flex-end; flex-wrap: wrap; gap: 8px; }
  .footer-start { margin-inline-end: auto; }
  .delete-confirm { display: grid; gap: 4px; color: var(--ink); font-size: var(--fs-control); }

  @media (max-width: 560px) {
    .setting-row, .editor-grid { grid-template-columns: minmax(0, 1fr); gap: 8px; }
    .segmented { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  }
</style>
