<script lang="ts">
  import { Button, Input, useModal } from '../ui'
  import { LayoutTemplate } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { DocumentKind, library, record } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import StarterCards from '../components/StarterCards.svelte'

  let { oncreated }: { oncreated: () => void } = $props()

  const modal = useModal()
  let saving = $state(false)
  let busy = $state(false)
  let name = $state('')
  let error = $state('')
  let saved = $state('')
  let nameInput = $state<HTMLInputElement>()

  const NON_TEMPLATEABLE_KINDS = new Set<DocumentKind | string>([
    DocumentKind.DocumentSpreadsheet,
    DocumentKind.DocumentDesign,
    DocumentKind.DocumentCanvas,
    DocumentKind.DocumentBrowser,
  ])

  const source = $derived(
    studio.project
    && editor.draft?.document.projectId === studio.projectId
    && !NON_TEMPLATEABLE_KINDS.has(editor.draft.document.kind)
      ? editor.draft.document
      : null,
  )

  $effect(() => {
    const projectId = studio.projectId
    if (projectId) void studio.refresh(undefined, { shell: false, tree: 'none', library: true })
  })

  // The shared App modal shows `Save current` in its header while a document is open.
  $effect(() => {
    if (!modal) return
    modal.actions = source ? headerActions : undefined
    return () => { modal.actions = undefined }
  })

  function startSave() {
    if (!source) return
    name = source.title || t('untitled')
    error = ''
    saved = ''
    saving = true
    queueMicrotask(() => nameInput?.select())
  }

  /** Saves the open document's text, direction, layout and HTML design as a template. */
  async function save(event: SubmitEvent) {
    event.preventDefault()
    const label = name.trim()
    if (!source || !label || busy) return
    busy = true
    error = ''
    try {
      if (!await editor.flush()) {
        error = editor.error || t('resolveFirst')
        return
      }
      const document = editor.draft?.document
      if (!document || document.projectId !== studio.projectId || NON_TEMPLATEABLE_KINDS.has(document.kind)) {
        error = 'The open item cannot be saved as a template.'
        return
      }
      const kind = [DocumentKind.DocumentEssay, DocumentKind.DocumentArticle, DocumentKind.DocumentPresentation].includes(document.kind)
        ? document.kind
        : DocumentKind.DocumentNote
      await library.CreateTemplate({ ...record(), projectId: document.projectId, name: label, kind,
        content: { kind, title: document.title, body: document.body, htmlCss: document.htmlCss ?? null,
          direction: document.direction, layout: document.layout ?? null, sections: [] } })
      await studio.refresh()
      saving = false
      saved = label
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

{#snippet headerActions()}
  <Button size="sm" disabled={saving || busy || editor.locked}
    title="Save the open document as a template" onclick={startSave}>
    <LayoutTemplate size={14} strokeWidth={1.75} /> Save current
  </Button>
{/snippet}

<div class="templates">
  {#if saving && source}
    <form class="save-row" onsubmit={event => void save(event)}>
      <label class="save-label" for="template-name">Template name</label>
      <Input id="template-name" dir="auto" required bind:ref={nameInput} bind:value={name} disabled={busy} />
      <Button size="sm" disabled={busy} onclick={() => { saving = false }}>{t('cancel')}</Button>
      <Button variant="primary" size="sm" type="submit" disabled={busy || !name.trim()}>{t('save')}</Button>
    </form>
  {/if}
  {#if saved}<p class="saved" role="status"><bdi>{saved}</bdi> saved as a template.</p>{/if}
  {#if error}<p class="error" role="alert" dir="auto">{error}</p>{/if}
  {#if studio.project && !studio.templates.length}
    <p class="hint">No templates in this folder.</p>
  {:else}
    {#if studio.project}<p class="hint">Choose a template to start a new document.</p>{/if}
    <div class="template-cards">
      <StarterCards {oncreated} />
    </div>
  {/if}
</div>

<style>
  .templates { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; min-inline-size: 0; }
  .hint { color: var(--muted); font-size: var(--fs-13); }
  .save-row {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto auto;
    align-items: center;
    gap: 8px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--chrome);
    box-shadow: var(--raise-1);
  }
  .save-label { color: var(--ink); font-size: var(--fs-13); font-weight: 600; white-space: nowrap; }
  .save-row :global(input) { min-block-size: var(--h-control); background: var(--paper); border-color: var(--bezel); }
  .save-row :global(input):focus-visible { border-color: var(--field-line); }
  .save-row :global(button.sm) { min-block-size: var(--h-control); }
  .saved { overflow-wrap: anywhere; color: var(--success); font-size: var(--fs-13); }
  .template-cards {
    container-type: inline-size;
    padding: 16px;
    background: var(--chrome);
    border-radius: var(--r-card);
    box-shadow: var(--raise-edge);
  }
  .template-cards :global(.tile) { container-type: inline-size; }
  .template-cards :global(.paper-thumbnail) { block-size: calc(100cqi * 170 / 132); }
  .template-cards :global(.tile-name) { white-space: normal; overflow-wrap: anywhere; }
  @media (max-width: 520px) {
    .save-row { grid-template-columns: minmax(0, 1fr) auto auto; }
    .save-label, .save-row :global(input) { grid-column: 1 / -1; }
    .save-row :global(button[type="button"]) { grid-column: 2; }
  }
</style>
