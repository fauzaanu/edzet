<script lang="ts">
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
  let { ondone }: { ondone: () => void } = $props()
  let template = $derived(studio.templates.find(item => item.id === templateId))

  async function apply(event: SubmitEvent) {
    event.preventDefault()
    if (!studio.projectId || !template || busy) return
    const projectId = studio.projectId
    const folderId = folder || null
    busy = true
    error = ''
    try {
      if (!await editor.flush()) {
        error = editor.error || 'ފުރަތަމަ ލިޔުމުގެ ތަފާތު ހައްލުކުރޭ.'
        return
      }
      const document = await library.ApplyTemplate({ templateId: template.id, projectId, folderId,
        title: title.trim() || template.content?.title || template.name,
        position: Math.max(-1, ...studio.documents.filter(item => item.folderId === folderId).map(item => item.position)) + 1 })
      await studio.selectDocument(document.id)
      if (editor.draft?.document.id === document.id) ondone()
      else error = studio.error || 'ލިޔުން ހެދިއްޖެ. މަސައްކަތު ޖާގައިން ހުޅުވާ.'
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

{#if !studio.project}<p>ނަމޫނާ ބޭނުންކުރުމަށް ޕްރޮޖެކްޓެއް ހަދާ.</p>{/if}
<form class="form" onsubmit={apply}>
  <label>ނަމޫނާ
    <select lang="dv" dir="auto" bind:value={templateId} required>
      <option value="" disabled>ނަމޫނާއެއް ޚިޔާރުކުރޭ</option>
      {#each studio.templates as item (item.id)}
        <option value={item.id}>{item.name} · {item.kind}{item.projectId ? ' · ޕްރޮޖެކްޓް' : ''}</option>
      {/each}
    </select>
  </label>
  {#if template?.content?.body}<p class="text-preview" lang="dv" dir="auto">{template.content.body}</p>{/if}
  <label>ލިޔުމުގެ ސުރުޚީ <input lang="dv" dir="auto" bind:value={title} placeholder={template?.name ?? ''} /></label>
  <label>ފޯލްޑަރ
    <select dir="auto" bind:value={folder}>
      <option value="">ޕްރޮޖެކްޓްގެ މައި ޖާގަ</option>
      {#each studio.folders as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
    </select>
  </label>
  <button class="primary" disabled={!studio.project || !template || busy}>ހަދާ</button>
</form>
{#if studio.project && editor.draft?.document.projectId === studio.projectId}
  <form class="form separated" onsubmit={saveTemplate}>
    <label>މި ޑްރާފްޓް ޕްރޮޖެކްޓް ނަމޫނާއަކަށް ރައްކާކުރޭ
      <input lang="dv" dir="auto" required bind:value={customName} placeholder="ނަމޫނާގެ ނަން" />
    </label>
    <button disabled={busy || !customName.trim()}>ނަމޫނާ ރައްކާކުރޭ</button>
  </form>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}
