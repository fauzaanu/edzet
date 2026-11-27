<script lang="ts">
  import { onMount } from 'svelte'
  import InlineReview from './lib/ai/InlineReview.svelte'
  import SidebarChat from './lib/ai/SidebarChat.svelte'
  import type { InlineSelection } from './lib/api/ai'
  import { readSelection } from './lib/editor/selection'
  import Setup from './lib/modals/Setup.svelte'
  import { chat as assistant } from './lib/stores/chat.svelte'
  import { DocumentKind } from './lib/api/workspace'
  import DocumentTree from './lib/components/DocumentTree.svelte'
  import Masthead, { type Panel } from './lib/components/Masthead.svelte'
  import Modal from './lib/components/Modal.svelte'
  import Status from './lib/components/Status.svelte'
  import EssayView from './lib/editor/EssayView.svelte'
  import LetterView from './lib/editor/LetterView.svelte'
  import NoteView from './lib/editor/NoteView.svelte'
  import StoryView from './lib/editor/StoryView.svelte'
  import Conflict from './lib/modals/Conflict.svelte'
  import Export from './lib/modals/Export.svelte'
  import Glossary from './lib/modals/Glossary.svelte'
  import References from './lib/modals/References.svelte'
  import Revision from './lib/modals/Revision.svelte'
  import Settings from './lib/modals/Settings.svelte'
  import Style from './lib/modals/Style.svelte'
  import Templates from './lib/modals/Templates.svelte'
  import Typography from './lib/modals/Typography.svelte'
  import { editor } from './lib/stores/editor.svelte'
  import { settings } from './lib/stores/settings.svelte'
  import { studio } from './lib/stores/workspace.svelte'

  let panel = $state<Panel | 'conflict' | null>(null)
  let tree = $state(true)
  let chat = $state(false)
  let inline = $state<{ documentId: string; sectionId: string; selection: InlineSelection | null } | null>(null)
  let scope = $derived(studio.projectId ? {
    projectId: studio.projectId,
    documentId: editor.draft?.document.projectId === studio.projectId ? editor.draft.document.id : '',
  } : null)
  const titles = {
    project: 'Workspace', typography: 'Typography', style: 'Register', glossary: 'Glossary',
    references: 'References', templates: 'Templates', export: 'Export', revision: 'Revision history',
    settings: 'Settings', setup: 'Setup', conflict: 'Review changes',
  }
  const labels: Partial<Record<DocumentKind, string>> = {
    [DocumentKind.DocumentLetter]: 'ސިޓީ',
    [DocumentKind.DocumentStory]: 'ވާހަކަ',
    [DocumentKind.DocumentEssay]: 'މަޒުމޫނު',
    [DocumentKind.DocumentArticle]: 'ލިޔުން',
    [DocumentKind.DocumentNote]: 'ނޯޓު',
  }

  onMount(() => {
    const disconnectWorkspace = studio.connect()
    const disconnectAI = assistant.connect()
    void assistant.detect()
    return () => { disconnectAI(); disconnectWorkspace() }
  })

  function openInline() {
    const documentId = editor.draft?.document.id
    if (!documentId) return
    const textarea = document.querySelector<HTMLTextAreaElement>('.canvas .thaana-canvas')
    const selected = textarea ? readSelection(textarea) : null
    const selection = selected && selected.start !== selected.end
      ? { start: selected.start, end: selected.end, text: selected.text } : null
    inline = { documentId, sectionId: editor.sectionId ?? '', selection }
  }
  const close = () => { panel = null }

  function shortcuts(event: KeyboardEvent) {
    if (event.key.toLowerCase() === 's' && (event.metaKey || event.ctrlKey) && editor.draft) {
      event.preventDefault()
      void editor.flush()
    }
  }
</script>

<svelte:window onkeydown={shortcuts} />

<div class="app" lang="en" dir="ltr" data-theme={settings.preferences.theme}
  style:--writing-font={settings.fontStack}
  style:--writing-size={settings.preferences.fontSize + 'px'}
  style:--writing-leading={String(settings.preferences.lineHeight)}>
  <Masthead {tree} {chat} ontree={() => { tree = !tree }} onchat={() => { chat = !chat }}
    active={!!editor.draft} onopen={value => { panel = value }} />

  <div class="workspace" class:with-tree={tree} class:with-chat={chat}>
    {#if tree}
      <aside class="sidebar" aria-label="Workspace">
        <DocumentTree />
      </aside>
    {/if}

    <main class="writing-pane">
      {#if studio.error}
        <div class="workspace-error">
          <p role="alert">{studio.error}</p>
          <button onclick={() => { studio.error = ''; void studio.refresh() }}>Retry</button>
        </div>
      {/if}
      {#if editor.draft}
        {@const document = editor.draft.document}
        {#key document.id}
          <fieldset class="canvas" disabled={editor.locked || studio.switching} aria-label="Document">
            <div class="document-heading">
              <div class="canvas-tools">
                <button title="Review an AI writing action" aria-label="AI writing actions" type="button" onclick={openInline}>AI</button>
                <span class="document-kind" lang="dv" dir="rtl">{labels[document.kind]}</span>
              </div>
              <input class="document-title" aria-label="Document title" lang="dv" dir="auto" value={document.title}
                placeholder="ސުރުޚީ" oninput={event => editor.editDocument({ title: event.currentTarget.value })} />
            </div>
            {#if document.kind === DocumentKind.DocumentLetter}<LetterView />
            {:else if document.kind === DocumentKind.DocumentStory}<StoryView />
            {:else if document.kind === DocumentKind.DocumentEssay || document.kind === DocumentKind.DocumentArticle}<EssayView />
            {:else}<NoteView />{/if}
          </fieldset>
        {/key}
        <Status onreview={() => { panel = 'conflict' }} />
      {:else}
        <div class="empty-canvas">
          {#if studio.loading}
            <p role="status">Opening workspace…</p>
          {:else}
            <p>{studio.project ? 'Select or create a document.' : 'Create a project to start writing.'}</p>
            <button class="primary" onclick={() => { panel = 'project' }}>Workspace</button>
          {/if}
        </div>
      {/if}
    </main>

    {#if chat}
      <aside class="chat-panel" aria-label="Chat">
        <SidebarChat {scope} onclose={() => { chat = false }} onsetup={() => { panel = 'setup' }} />
      </aside>
    {/if}
  </div>

  {#if inline}
    <InlineReview {...inline} onclose={() => { inline = null }} />
  {/if}

  {#if panel}
    <Modal title={titles[panel]} onclose={close}>
      {#if panel === 'project'}<DocumentTree onselected={close} />
      {:else if panel === 'typography'}<Typography ondone={close} />
      {:else if panel === 'style'}<Style />
      {:else if panel === 'glossary'}<Glossary />
      {:else if panel === 'references'}<References />
      {:else if panel === 'templates'}<Templates ondone={close} />
      {:else if panel === 'export'}<Export />
      {:else if panel === 'revision'}<Revision />
      {:else if panel === 'settings'}<Settings ondone={close} />
      {:else if panel === 'setup'}<Setup />
      {:else}<Conflict ondone={close} />{/if}
    </Modal>
  {/if}
</div>

<style>
  .canvas-tools { display: flex; align-items: center; justify-content: space-between; gap: 6px; }
  .canvas-tools .document-kind { align-self: center; }
</style>
