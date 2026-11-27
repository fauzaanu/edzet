<script lang="ts">
  import { Check, CircleAlert, CloudUpload, Ellipsis, FileDown, History, MessageSquare, PanelRight, Type } from '@lucide/svelte'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  export type Panel = 'project' | 'typography' | 'style' | 'glossary' | 'references' | 'templates' | 'export' | 'revision' | 'settings' | 'setup' | 'more'
  let { onopen, tree, chat, ontree, onchat, active }: {
    onopen: (panel: Panel) => void
    tree: boolean
    chat: boolean
    ontree: () => void
    onchat: () => void
    active: boolean
  } = $props()
  let saveLabel = $derived(editor.conflict || editor.error ? 'Save needs attention'
    : editor.saving ? 'Saving…' : editor.dirty ? 'Unsaved changes' : 'Saved')
  const SaveIcon = $derived(editor.conflict || editor.error ? CircleAlert : editor.saving || editor.dirty ? CloudUpload : Check)
</script>

<header class="masthead">
  <button class="icon ghost" onclick={ontree} aria-label="Workspace sidebar" title="Workspace sidebar" aria-pressed={tree}>
    <PanelRight size={16} strokeWidth={1.75} />
  </button>
  <div class="breadcrumb">
    <button class="ghost" onclick={() => onopen('project')} title="Switch projects or documents" aria-label="Switch projects or documents">
      <bdi>{studio.project?.name ?? 'Dives'}</bdi>
    </button>
    {#if active}
      <span class="crumb-divider" aria-hidden="true">/</span>
      <bdi class="document-crumb">{studio.document?.title || 'Untitled'}</bdi>
    {/if}
  </div>
  <nav class="masthead-actions" aria-label="Studio tools">
    {#if active}
      <span class="save-status" title={saveLabel} role="status">
        <SaveIcon size={15} strokeWidth={1.75} />
        <span class="sr-only">{saveLabel}</span>
      </span>
    {/if}
    <button class="ghost" title="Writing register and style" onclick={() => onopen('style')}>Style</button>
    <button class="icon ghost" title="Typography" aria-label="Typography" onclick={() => onopen('typography')}>
      <Type size={16} strokeWidth={1.75} />
    </button>
    <button class="ghost" title="Save as Markdown, Word, PDF or HTML, or print" aria-label="Save or export" disabled={!active} onclick={() => onopen('export')}>
      <FileDown size={16} strokeWidth={1.75} /><span class="action-label">Export</span>
    </button>
    <button class="icon ghost" title="Revision history" aria-label="Revision history" disabled={!active} onclick={() => onopen('revision')}>
      <History size={16} strokeWidth={1.75} />
    </button>
    <button class="icon ghost" title="More studio tools" aria-label="More studio tools" onclick={() => onopen('more')}>
      <Ellipsis size={16} strokeWidth={1.75} />
    </button>
    <button class="ghost" title="Toggle chat sidebar" aria-label="Chat sidebar" onclick={onchat} aria-pressed={chat}>
      <MessageSquare size={16} strokeWidth={1.75} /><span class="action-label">Chat</span>
    </button>
  </nav>
</header>
