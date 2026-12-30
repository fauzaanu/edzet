<script lang="ts">
  import { Button, IconButton, Input, Textarea } from '../ui'
  import { FilePlus, Pencil, Trash2 } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { DocumentKind, library, record, type Template } from '../api/workspace'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { contextMenu } from '../stores/contextMenu.svelte'
  import { deleteAnchor, type DeleteAnchor } from './deleteAnchor'
  import Modal from './Modal.svelte'
  import StarterStrip, { type StarterItem } from './StarterStrip.svelte'

  /** Portrait mini-paper proportions shared by every template tile. */
  const TILE_RATIO = '132 / 170'

  let { blank = false, layout = 'grid', oncreated }: {
    /** Lead the gallery with a "Blank document" tile. */
    blank?: boolean
    /** `row`: one horizontally scrolling strip (Home). `grid`: wrapping gallery (Templates dialog). */
    layout?: 'row' | 'grid'
    oncreated: () => void
  } = $props()
  let busy = $state(false)
  let error = $state('')
  let editing = $state<Template | null>(null)
  let pending = $state.raw<{ template: Template; anchor?: DeleteAnchor } | null>(null)
  let name = $state('')
  let body = $state('')
  let editError = $state('')

  $effect(() => {
    const projectId = studio.projectId
    if (projectId) void studio.ensureTemplates(projectId)
  })

  const isReadOnlyTemplate = (template: Template) => template.id.startsWith('plugin:')

  function edit(template: Template) {
    if (isReadOnlyTemplate(template)) return
    editing = template
    name = template.name
    body = template.content?.body ?? ''
    editError = ''
  }

  function askDelete(template: Template, anchor?: DeleteAnchor) {
    if (isReadOnlyTemplate(template)) return
    editError = ''
    pending = { template, anchor }
  }

  function templateMenu(event: MouseEvent, template: Template) {
    const useItem = { label: 'Use template', icon: FilePlus, disabled: busy || studio.switching, run: () => create(template) }
    if (isReadOnlyTemplate(template)) {
      contextMenu.open(event, [useItem])
      return
    }
    contextMenu.open(event, [
      useItem,
      { label: 'Edit', icon: Pencil, disabled: busy, run: () => edit(template) },
      'divider',
      { label: t('delete'), icon: Trash2, danger: true, disabled: busy, run: anchor => askDelete(template, anchor) },
    ])
  }

  async function change(operation: () => Promise<unknown>) {
    if (busy) return
    busy = true
    editError = ''
    try {
      await operation()
      await studio.refresh()
      editing = null
      pending = null
    } catch (cause) {
      editError = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  function save(event: SubmitEvent) {
    event.preventDefault()
    const template = editing
    if (!template || !name.trim()) return
    void change(() => library.UpdateTemplate({ ...template, name: name.trim(), content: { ...template.content, body } }, template.version))
  }

  function remove() {
    const template = pending?.template
    if (template) void change(() => library.DeleteTemplate(template.id, template.version))
  }

  type Tile = StarterItem & { template?: Template }
  const items = $derived<Tile[]>([
    ...(blank ? [{ id: 'blank', name: 'Blank document', hint: 'Create an empty document', blank: true }] : []),
    ...studio.templates.map(template => ({ id: 'template:' + template.id, name: template.name,
      hint: 'New document from ' + template.name, body: template.content?.body ?? '', template })),
  ])

  async function create(template?: Template) {
    const projectId = studio.projectId
    if (!projectId || studio.switching || busy) return
    const active = editor.draft?.document
    const folderId = active?.projectId === projectId ? active.folderId : null
    const position = Math.max(-1, ...studio.documents.filter(item => item.folderId === folderId).map(item => item.position)) + 1
    busy = true
    error = ''
    try {
      if (!await editor.flush()) {
        error = editor.error || t('resolveFirst')
        return
      }
      if (studio.projectId !== projectId || studio.switching) return
      const document = template
        ? await library.ApplyTemplate({ templateId: template.id, projectId, folderId, position,
            title: template.content?.title || template.name })
        : await writing.CreateDocument({ ...record(), projectId, folderId, position,
            title: t('untitled'), kind: DocumentKind.DocumentNote, body: '', customTypeId: null, styleId: null })
      if (studio.projectId !== projectId) return
      await studio.selectDocument(document.id)
      if (editor.draft?.document.id === document.id) oncreated()
      else error = studio.error || editor.error || t('documentCreated')
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

{#if !studio.project}
  <p class="templates-empty">{t('folderForTemplates')}</p>
{:else}
  <StarterStrip {items} {layout} ratio={TILE_RATIO} label="Templates" {busy} disabled={busy || studio.switching}
    onpick={item => void create(item.template)} onmenu={(event, item) => { if (item.template) templateMenu(event, item.template) }}>
    {#snippet actions(item)}
      {@const template = item.template}
      {#if template && !isReadOnlyTemplate(template)}
        <IconButton variant="secondary" disabled={busy} title="Edit template"
          label={'Edit template · ' + template.name} onclick={() => edit(template)}><Pencil size={13} strokeWidth={1.75} /></IconButton>
        {#if layout === 'grid'}
          <IconButton variant="secondary" class="tile-delete" disabled={busy} title="Delete template"
            label={'Delete template · ' + template.name} onclick={event => askDelete(template, deleteAnchor(event, event.currentTarget))}><Trash2 size={13} strokeWidth={1.75} /></IconButton>
        {/if}
      {/if}
    {/snippet}
  </StarterStrip>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if editing}
  <Modal title="Edit template" onclose={() => { if (!busy) editing = null }}>
    <form class="form" onsubmit={save}>
      <label>{t('name')} <Input dir="auto" required bind:value={name} /></label>
      <label>Starting text <Textarea rows={8} dir="auto" bind:value={body} /></label>
      <div class="toolbar">
        <Button variant="ghost" class="danger-text" disabled={busy} onclick={event => { if (editing) askDelete(editing, deleteAnchor(event, event.currentTarget)) }}>
          <Trash2 size={14} strokeWidth={1.75} /> {t('delete')}
        </Button>
        <span class="toolbar-gap"></span>
        <Button disabled={busy} onclick={() => { editing = null }}>{t('cancel')}</Button>
        <Button variant="primary" type="submit" disabled={busy || !name.trim()}>{t('save')}</Button>
      </div>
    </form>
    {#if editError && !pending}<p class="error" role="alert">{editError}</p>{/if}
  </Modal>
{/if}

{#if pending}
  <Modal title="Delete template" deleteFrom={pending.anchor} onclose={() => { if (!busy) pending = null }}>
    <p><bdi>{pending.template.name}</bdi> · {t('confirmDelete')}</p>
    <p class="setting-hint">Documents made from this template are kept.</p>
    {#if editError}<p class="error" role="alert">{editError}</p>{/if}
    {#snippet footer()}
      <Button disabled={busy} onclick={() => { pending = null }}>{t('cancel')}</Button>
      <Button variant="danger" disabled={busy} onclick={remove}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</Button>
    {/snippet}
  </Modal>
{/if}

<style>
  .templates-empty { margin: 0; color: var(--muted); font-size: var(--fs-13); }
  .toolbar-gap { flex: 1; }
  .toolbar :global(.danger-text) { color: var(--danger); }
</style>
