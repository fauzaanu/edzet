<script lang="ts">
  import { FilePlus, Pencil, Plus, Trash2 } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { DocumentKind, library, record, type Template } from '../api/workspace'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { contextMenu } from '../stores/contextMenu.svelte'
  import Modal from './Modal.svelte'
  import PaperThumbnail from './PaperThumbnail.svelte'

  /** Portrait mini-paper proportions shared by every template tile. */
  const TILE_RATIO = '132 / 170'

  let { blank = false, layout = 'grid', oncreated }: {
    /** Lead the gallery with a "Blank document" tile. */
    blank?: boolean
    /** `row`: one horizontally scrolling strip (Home). `grid`: wrapping gallery (Templates dialog). */
    layout?: 'row' | 'grid'
    oncreated: () => void
  } = $props()
  let gallery = $state<HTMLDivElement>()
  let fadeStart = $state(false)
  let fadeEnd = $state(false)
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

  /** Fades the strip's edges only where more templates are scrolled out of view. */
  function measure() {
    const strip = gallery
    if (!strip || layout !== 'row') { fadeStart = fadeEnd = false; return }
    const max = strip.scrollWidth - strip.clientWidth
    const offset = Math.abs(strip.scrollLeft)
    fadeStart = offset > 2
    fadeEnd = max - offset > 2
  }

  $effect(() => {
    const strip = gallery
    void studio.templates.length
    if (!strip) return
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(strip)
    return () => observer.disconnect()
  })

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
  <div class="gallery-frame" class:row={layout === 'row'} data-fade-start={fadeStart || undefined} data-fade-end={fadeEnd || undefined}>
    <div class="gallery" bind:this={gallery} onscroll={measure} aria-busy={busy} role="list" aria-label="Templates">
      {#if blank}
        <div class="tile" role="listitem">
          <button class="tile-open blank" type="button" disabled={busy || studio.switching}
            title="Create an empty document" onclick={() => void create()}>
            <PaperThumbnail ratio={TILE_RATIO}>
              <span class="plus"><Plus size={24} strokeWidth={1.6} /></span>
            </PaperThumbnail>
            <span class="tile-name">Blank document</span>
          </button>
        </div>
      {/if}
      {#each studio.templates as template (template.id)}
        <div class="tile" role="listitem" oncontextmenu={event => templateMenu(event, template)}>
          <button class="tile-open" type="button" disabled={busy || studio.switching}
            title={'New document from ' + template.name} onclick={() => void create(template)}>
            <PaperThumbnail body={template.content?.body ?? ''} ratio={TILE_RATIO} fontSize={5.6} lines={18} />
            <span class="tile-name" dir="auto">{template.name}</span>
          </button>
          <div class="tile-actions">
            <button class="tile-edit" type="button" disabled={busy} title="Edit template"
              aria-label={'Edit template · ' + template.name} onclick={() => edit(template)}><Pencil size={13} strokeWidth={1.75} /></button>
            {#if layout === 'grid'}
              <button class="tile-edit tile-delete" type="button" disabled={busy} title="Delete template"
                aria-label={'Delete template · ' + template.name} onclick={() => edit(template, true)}><Trash2 size={13} strokeWidth={1.75} /></button>
            {/if}
          </div>
        </div>
      {/each}
    </div>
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
  .templates-empty { margin: 0; color: var(--muted); font-size: var(--fs-13); }
  .gallery-frame { position: relative; min-inline-size: 0; }
  .gallery {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(124px, 1fr));
    gap: 20px 16px;
    padding: 4px;
    margin: -4px;
  }
  .row .gallery {
    display: flex;
    gap: 16px;
    overflow-x: auto;
    overscroll-behavior-x: contain;
    scroll-snap-type: x proximity;
    scroll-padding-inline: 4px;
    /* Room for the hover lift, shadow and focus ring inside the scroller's clip. */
    padding: 8px 4px 14px;
    margin: -8px -4px -14px;
    scrollbar-width: none;
  }
  .row .gallery::-webkit-scrollbar { display: none; }
  .row[data-fade-end] .gallery { -webkit-mask-image: linear-gradient(to right, #000 calc(100% - 56px), transparent); mask-image: linear-gradient(to right, #000 calc(100% - 56px), transparent); }
  .row[data-fade-start] .gallery { -webkit-mask-image: linear-gradient(to right, transparent, #000 40px); mask-image: linear-gradient(to right, transparent, #000 40px); }
  .row[data-fade-start][data-fade-end] .gallery {
    -webkit-mask-image: linear-gradient(to right, transparent, #000 40px, #000 calc(100% - 56px), transparent);
    mask-image: linear-gradient(to right, transparent, #000 40px, #000 calc(100% - 56px), transparent);
  }
  .tile { position: relative; display: grid; min-inline-size: 0; }
  .row .tile { flex: none; inline-size: 132px; scroll-snap-align: start; }

  /* The whole tile is one button; only the sheet moves. */
  .tile-open {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    inline-size: 100%;
    gap: 10px;
    justify-items: stretch;
    min-block-size: 0;
    min-inline-size: 0;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    white-space: normal;
    text-align: start;
    font-weight: 400;
  }
  .tile-open:hover:not(:disabled), .tile-open:active:not(:disabled) { background: transparent; }
  .tile-open:focus-visible { outline: none; }
  .tile-open:focus-visible :global(.paper-thumbnail) { outline: 2px solid var(--focus-ring); outline-offset: 3px; }
  .tile:has(.tile-open:hover:not(:disabled)) :global(.paper-thumbnail),
  .tile:has(.tile-open:hover:not(:disabled)) .tile-actions {
    transform: translateY(-2px);
  }
  .tile:has(.tile-open:hover:not(:disabled)) :global(.paper-thumbnail) { box-shadow: var(--raise-popover); }
  .tile-open:disabled { color: inherit; }
  .tile-open:disabled :global(.paper-thumbnail) { opacity: .7; }

  .tile-name {
    overflow: hidden;
    padding-inline: 2px;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
    line-height: 1.35;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* Blank document: the primary way in, so it carries the accent. */
  .plus {
    display: grid;
    place-items: center;
    inline-size: 44px;
    block-size: 44px;
    border-radius: 50%;
    color: var(--accent);
    background: var(--accent-tint);
    transition: background-color 150ms var(--ease), color 150ms var(--ease), transform 150ms var(--ease);
  }
  .blank:hover:not(:disabled) :global(.paper-thumbnail) {
    box-shadow: 0 0 0 2px var(--accent-solid), var(--raise-popover);
  }
  .blank:hover:not(:disabled) .plus { color: var(--on-accent); background: var(--accent-solid); }
  .blank:disabled .plus { color: var(--quiet); background: var(--surface); }

  .tile-actions {
    position: absolute;
    inset-block-start: 6px;
    inset-inline-end: 6px;
    display: flex;
    gap: 4px;
    transition: transform 150ms var(--ease);
  }
  .tile-edit {
    inline-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border-radius: var(--r-chip);
    color: var(--muted);
    background: var(--elevated);
    box-shadow: var(--raise-1);
    opacity: 0;
    transition: opacity 120ms var(--ease), color 120ms var(--ease);
  }
  .tile:is(:hover, :focus-within) .tile-edit { opacity: 1; }
  .tile-edit:hover:not(:disabled) { color: var(--ink); background: color-mix(in srgb, var(--ink) 6%, var(--elevated)); }
  .tile-delete:hover:not(:disabled) { color: var(--danger); background: color-mix(in srgb, var(--danger) 10%, var(--elevated)); }

  .toolbar-gap { flex: 1; }
  .danger-text { color: var(--danger); }
  @media (prefers-reduced-motion: reduce) { .plus, .tile-edit, .tile-actions { transition: none; } }
</style>
