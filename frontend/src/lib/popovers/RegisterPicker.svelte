<script lang="ts">
  import { Check, SlidersHorizontal } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { Register, workspace } from '../api/workspace'
  import { registerLabels } from '../editor/registers'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import Popover from '../components/Popover.svelte'

  let { onmanage }: { onmanage: () => void } = $props()
  const active = $derived(editor.draft?.document.projectId === studio.projectId ? editor.draft?.document : undefined)
  const defaultProfile = $derived(studio.styles.find(item => item.id === studio.project?.defaultStyleId))
  const current = $derived(studio.styles.find(item => item.id === active?.styleId) ?? defaultProfile)
  const label = $derived(t(registerLabels[current?.register ?? Register.RegisterOrdinary] ?? 'ordinaryRegister'))

  let editingDefault = $state(false)
  let busy = $state(false)
  let error = $state('')
  const projectScope = $derived(!active || editingDefault)
  const selection = $derived((projectScope ? defaultProfile?.id : active?.styleId) ?? '')

  async function choose(id: string, close: () => void) {
    if (busy || studio.switching || editor.locked) return
    if (!projectScope) {
      if (id !== selection) editor.editDocument({ styleId: id || null })
      close()
      return
    }
    const project = studio.project
    if (!project || selection === id) return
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

  function changeScope(project: boolean) {
    if (busy) return
    editingDefault = project
    error = ''
  }
</script>

<Popover label={active ? t('changeRegister') : t('workspaceRegister')} disabled={studio.switching} width="19rem">
  {#snippet trigger()}{active ? label : t('register')}{/snippet}
  {#snippet children(close)}
    {#if active}
      <div class="register-scope" role="group" aria-label={t('scope')}>
        <button type="button" class="ghost" aria-pressed={!projectScope} aria-disabled={busy}
          onclick={() => changeScope(false)}>{t('documentRegister')}</button>
        <button type="button" class="ghost" aria-pressed={projectScope} aria-disabled={busy}
          onclick={() => changeScope(true)}>{t('workspaceDefault')}</button>
      </div>
    {/if}
    {#if studio.project}
      <button type="button" class="ghost popover-row" aria-pressed={!selection} aria-disabled={busy}
        onclick={() => void choose('', close)}>
        <span class="profile">
          {t(projectScope ? 'noProfile' : 'useWorkspaceDefault')}
          {#if !projectScope}<small><bdi>{defaultProfile?.name ?? t('noProfile')}</bdi></small>{/if}
        </span>
        {#if !selection}<Check size={15} />{/if}
      </button>
      {#each studio.styles as item (item.id)}
        <button type="button" class="ghost popover-row" aria-pressed={selection === item.id} aria-disabled={busy}
          onclick={() => void choose(item.id, close)}>
          <span class="profile">
            <bdi>{item.name}</bdi>
            {#if registerLabels[item.register]}<small>{t(registerLabels[item.register]!)}</small>{/if}
          </span>
          {#if selection === item.id}<Check size={15} />{/if}
        </button>
      {/each}
    {/if}
    {#if error}<p class="popover-note error" role="alert">{error}</p>{/if}
    <hr class="popover-divider" />
    <button type="button" class="ghost popover-row" onclick={() => {
      close()
      onmanage()
    }}><SlidersHorizontal size={15} />{t('manageStyles')}</button>
  {/snippet}
</Popover>

<style>
  .register-scope { display: flex; flex-wrap: wrap; gap: 3px; padding: 3px 3px 6px; }
  .register-scope button { flex: 1; white-space: normal; padding-inline: 5px; }
  .profile { display: grid; flex: 1; min-inline-size: 0; gap: 1px; overflow-wrap: anywhere; }
  small { color: var(--muted); }
</style>
