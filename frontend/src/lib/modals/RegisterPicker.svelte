<script lang="ts">
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { workspace } from '../api/workspace'
  import { registerLabels } from '../editor/registers'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  const document = $derived(editor.draft?.document.projectId === studio.projectId ? editor.draft?.document : undefined)
  const defaultProfile = $derived(studio.styles.find(item => item.id === studio.project?.defaultStyleId))

  let busy = $state(false)
  let error = $state('')
  const disabled = $derived(busy || studio.switching || editor.locked || editor.inlinePaused)

  async function chooseDefault(input: HTMLSelectElement) {
    const id = input.value
    const project = studio.project
    if (disabled || !project || (project.defaultStyleId ?? '') === id) return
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
    {@const register = registerLabels[item.register]}
    <option value={item.id}>{item.name}{register ? ' · ' + t(register) : ''}</option>
  {/each}
{/snippet}

{#if studio.project}
  <div class="form separated registers">
    <label>{t('workspaceDefault')}
      <select dir="auto" {disabled} value={studio.project.defaultStyleId ?? ''}
        onchange={event => void chooseDefault(event.currentTarget)}>
        <option value="">{t('noProfile')}</option>
        {@render profiles()}
      </select>
    </label>
    {#if document}
      <label>{t('documentRegister')}
        <select dir="auto" {disabled} value={document.styleId ?? ''}
          onchange={event => editor.editDocument({ styleId: event.currentTarget.value || null })}>
          <option value="">{t('useWorkspaceDefault')} · {defaultProfile?.name ?? t('noProfile')}</option>
          {@render profiles()}
        </select>
      </label>
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
  </div>
{/if}

<style>
  .registers { margin-block-start: 12px; }
</style>
