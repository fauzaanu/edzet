<script lang="ts">
  import { BookOpen, FilePlus, FileText, Mail, NotebookPen, PenLine, ScrollText } from '@lucide/svelte'
  import { stripMarkdownPreview } from '../markdown'
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { DocumentKind, library, record, type Template } from '../api/workspace'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { blank = false, oncreated }: { blank?: boolean; oncreated: () => void } = $props()
  let busy = $state(false)
  let error = $state('')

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
            title: t('newDocument'), kind: DocumentKind.DocumentNote, body: '', customTypeId: null, styleId: null })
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
        <FilePlus size={20} strokeWidth={1.65} />
        <strong>{t('blankPage')}</strong>
        <span>{t('emptyDocument')}</span>
      </button>
    {/if}
    {#each studio.templates as template (template.id)}
      {@const Icon = templateIcon(template)}
      <button class="starter-card" type="button" disabled={busy || studio.switching} onclick={() => void create(template)}>
        <Icon size={20} strokeWidth={1.65} />
        <strong dir="auto">{template.name}</strong>
        <span dir="auto">{stripMarkdownPreview(template.content?.body ?? '') || t('emptyDocument')}</span>
      </button>
    {/each}
  </div>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

<style>
  .starter-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
  .starter-card {
    display: grid;
    align-content: start;
    justify-content: stretch;
    justify-items: start;
    gap: 5px;
    min-block-size: 122px;
    min-inline-size: 0;
    white-space: normal;
    padding: 14px;
    text-align: start;
    background: var(--glass);
    backdrop-filter: blur(12px);
    border: 1px solid var(--bezel);
    border-radius: 8px;
    box-shadow: var(--sheen);
    transition: transform 120ms ease, background 120ms ease;
  }
  .starter-card :global(svg), .starter-card span { color: var(--muted); }
  .starter-card:is(:hover, :focus-visible):not(:disabled) { transform: translateY(-1px); background: var(--hover); }
  .starter-card strong, .starter-card span { overflow-wrap: anywhere; }
  .starter-card strong { font-size: 1.02rem; }
  .starter-card span {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    font-size: .94rem;
    line-height: 1.65;
  }
  @container (max-width: 470px) { .starter-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @media (prefers-reduced-motion: reduce) { .starter-card { transition: none; } }
</style>
