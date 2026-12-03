<script lang="ts">
  import { BookOpen, FilePlus, FileText, Mail, NotebookPen, PenLine, Pencil, ScrollText, Trash2 } from '@lucide/svelte'
  import { stripMarkdownPreview } from '../markdown'
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { DocumentKind, library, record, type Template } from '../api/workspace'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { contextMenu } from '../stores/contextMenu.svelte'
  import Modal from './Modal.svelte'

  let { blank = false, oncreated }: { blank?: boolean; oncreated: () => void } = $props()
  let busy = $state(false)
  let error = $state('')
  let editing = $state<Template | null>(null)
  let confirmDelete = $state(false)
  let name = $state('')
  let body = $state('')
  let editError = $state('')

  function edit(template: Template, remove = false) {
    editing = template
    confirmDelete = remove
    name = template.name
    body = template.content?.body ?? ''
    editError = ''
  }

  function templateMenu(event: MouseEvent, template: Template) {
    contextMenu.open(event, [
      { label: 'Use template', icon: FilePlus, disabled: busy || studio.switching, run: () => create(template) },
      { label: 'Edit', icon: Pencil, disabled: busy, run: () => edit(template) },
      'divider',
      { label: t('delete'), icon: Trash2, danger: true, disabled: busy, run: () => edit(template, true) },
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
    const template = editing
    if (template) void change(() => library.DeleteTemplate(template.id, template.version))
  }

  function templateIcon(template: Template) {
    switch (template.kind) {
      case DocumentKind.DocumentLetter: return template.content?.letter?.variant === 'personal' ? Mail : ScrollText
      case DocumentKind.DocumentStory: return BookOpen
      case DocumentKind.DocumentEssay: return PenLine
      case DocumentKind.DocumentNote: return NotebookPen
      default: return FileText
    }
  }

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
  <p>{t('folderForTemplates')}</p>
{:else}
  <div class="starter-grid" aria-busy={busy}>
    {#if blank}
      <button class="starter-card" type="button" disabled={busy || studio.switching} onclick={() => void create()}>
        <FilePlus size={18} strokeWidth={1.65} />
        <strong>{t('blankPage')}</strong>
        <span>{t('emptyDocument')}</span>
      </button>
    {/if}
    {#each studio.templates as template (template.id)}
      {@const Icon = templateIcon(template)}
      <div class="starter-slot" role="presentation" oncontextmenu={event => templateMenu(event, template)}>
        <button class="starter-card" type="button" disabled={busy || studio.switching} onclick={() => void create(template)}>
          <Icon size={18} strokeWidth={1.65} />
          <strong dir="auto">{template.name}</strong>
          <span dir="auto">{stripMarkdownPreview(template.content?.body ?? '') || t('emptyDocument')}</span>
        </button>
        <button class="icon ghost card-edit" type="button" disabled={busy} title="Edit template"
          aria-label={'Edit template · ' + template.name} onclick={() => edit(template)}><Pencil size={13} strokeWidth={1.75} /></button>
      </div>
    {/each}
  </div>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if editing}
  <Modal title={confirmDelete ? 'Delete template' : 'Edit template'} onclose={() => { if (!busy) editing = null }}>
    {#if confirmDelete}
      <p><bdi>{editing.name}</bdi> · {t('confirmDelete')}</p>
      <p class="setting-hint">Documents made from this template are kept.</p>
      <div class="toolbar">
        <button type="button" disabled={busy} onclick={() => { confirmDelete = false }}>{t('cancel')}</button>
        <button class="danger" type="button" disabled={busy} onclick={remove}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</button>
      </div>
    {:else}
      <form class="form" onsubmit={save}>
        <label>{t('name')} <input dir="auto" required bind:value={name} /></label>
        <label>Starting text <textarea rows="8" dir="auto" bind:value={body}></textarea></label>
        <div class="toolbar">
          <button class="ghost danger-text" type="button" disabled={busy} onclick={() => { confirmDelete = true }}>
            <Trash2 size={14} strokeWidth={1.75} /> {t('delete')}
          </button>
          <span class="toolbar-gap"></span>
          <button type="button" disabled={busy} onclick={() => { editing = null }}>{t('cancel')}</button>
          <button class="primary" disabled={busy || !name.trim()}>{t('save')}</button>
        </div>
      </form>
    {/if}
    {#if editError}<p class="error" role="alert">{editError}</p>{/if}
  </Modal>
{/if}

<style>
  .starter-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
  .starter-slot { position: relative; display: grid; min-inline-size: 0; }
  .card-edit {
    position: absolute;
    inset-block-start: 8px;
    inset-inline-end: 8px;
    inline-size: 26px;
    min-block-size: 26px;
    border-radius: 6px;
    color: var(--quiet);
    opacity: 0;
    transition: opacity 120ms ease-out;
  }
  .starter-slot:is(:hover, :focus-within) .card-edit { opacity: 1; }
  .card-edit:hover:not(:disabled) { color: var(--ink); background: var(--hover); }
  .toolbar-gap { flex: 1; }
  .danger-text { color: var(--danger, #b42318); }
  .starter-card {
    display: grid;
    align-content: start;
    justify-content: stretch;
    justify-items: start;
    gap: 5px;
    min-block-size: 112px;
    min-inline-size: 0;
    white-space: normal;
    padding: 16px;
    text-align: start;
    background: var(--elevated);
    border: 1px solid var(--bezel);
    border-radius: 12px;
    box-shadow: var(--raise-1);
    font-weight: 400;
    transition: transform 140ms ease-out, box-shadow 140ms ease-out, border-color 140ms ease-out;
  }
  .starter-card :global(svg) { margin-block-end: 6px; color: var(--accent); }
  .starter-card span { color: var(--muted); }
  .starter-card:hover:not(:disabled) { background: var(--elevated); border-color: var(--field-line); box-shadow: var(--raise-2); transform: translateY(-1px); }
  .starter-card strong, .starter-card span { overflow-wrap: anywhere; }
  .starter-card strong { font-size: .9375rem; font-weight: 600; color: var(--ink); }
  .starter-card span {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    font-size: .8125rem;
    line-height: 1.55;
  }
  @container (max-width: 560px) { .starter-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @media (prefers-reduced-motion: reduce) { .starter-card, .card-edit { transition: none; } }
</style>
