<script lang="ts">
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { library, record } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  let templateId = $state('')
  let title = $state('')
  let folder = $state('')
  let customName = $state('')
  let busy = $state(false)
  let error = $state('')
  let { ondone, oncreated }: { ondone: () => void; oncreated: (id: string) => void } = $props()
  let template = $derived(studio.templates.find(item => item.id === templateId))

  async function apply(event: SubmitEvent) {
    event.preventDefault()
    if (!studio.projectId || !template || busy) return
    const projectId = studio.projectId
    const folderId = folder || null
    const explicitTitle = title.trim()
    busy = true
    error = ''
    try {
      if (!await editor.flush()) {
        error = editor.error || t('resolveFirst')
        return
      }
      const document = await library.ApplyTemplate({ templateId: template.id, projectId, folderId,
        title: explicitTitle || template.content?.title || template.name,
        position: Math.max(-1, ...studio.documents.filter(item => item.folderId === folderId).map(item => item.position)) + 1 })
      await studio.selectDocument(document.id)
      if (editor.draft?.document.id === document.id) {
        if (explicitTitle) ondone()
        else oncreated(document.id)
      } else error = studio.error || t('documentCreated')
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  async function saveTemplate(event: SubmitEvent) {
    event.preventDefault()
    if (!editor.draft || !studio.projectId || !customName.trim() || busy) return
    const draft = $state.snapshot(editor.draft)
    const { kind, title, body } = draft.document
    busy = true
    error = ''
    try {
      const item = await library.CreateTemplate({ ...record(), projectId: studio.projectId, name: customName.trim(), kind,
        content: { kind, title, body, styleId: null, letter: draft.letter, outline: draft.outline, sections: draft.sections } })
      await studio.refresh()
      templateId = item.id
      customName = ''
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

{#if !studio.project}<p>{t('projectForTemplates')}</p>{/if}
<form class="form" onsubmit={apply}>
  <label>{t('template')}
    <select lang="dv" dir="auto" bind:value={templateId} required>
      <option value="" disabled>{t('chooseTemplate')}</option>
      {#each studio.templates as item (item.id)}
        <option value={item.id}>{item.name} · {item.kind}{item.projectId ? " " + t('projectSuffix') : ''}</option>
      {/each}
    </select>
  </label>
  {#if template?.content?.body}<p class="text-preview" lang="dv" dir="auto">{template.content.body}</p>{/if}
  <label>{t('documentTitle')} <input lang="dv" dir="auto" bind:value={title} placeholder={template?.name ?? ''} /></label>
  <label>{t('folder')}
    <select dir="auto" bind:value={folder}>
      <option value="">{t('projectRoot')}</option>
      {#each studio.folders as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
    </select>
  </label>
  <button class="primary" disabled={!studio.project || !template || busy}>{t('create')}</button>
</form>
{#if studio.project && editor.draft?.document.projectId === studio.projectId}
  <form class="form separated" onsubmit={saveTemplate}>
    <label>{t('saveDraftAsTemplate')}
      <input lang="dv" dir="auto" required bind:value={customName} placeholder={t('templateName')} />
    </label>
    <button disabled={busy || !customName.trim()}>{t('saveTemplate')}</button>
  </form>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}
