<script lang="ts">
  import { onMount } from 'svelte'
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
  const titles = {
    project: 'Workspace', typography: 'Typography', style: 'Register', glossary: 'Glossary',
    references: 'References', templates: 'Templates', export: 'Export', revision: 'Revision history',
    settings: 'Settings', conflict: 'Review changes',
  }
  const labels: Partial<Record<DocumentKind, string>> = {
    [DocumentKind.DocumentLetter]: 'ސިޓީ',
    [DocumentKind.DocumentStory]: 'ވާހަކަ',
    [DocumentKind.DocumentEssay]: 'މަޒުމޫނު',
    [DocumentKind.DocumentArticle]: 'ލިޔުން',
    [DocumentKind.DocumentNote]: 'ނޯޓު',
  }

  onMount(() => studio.connect())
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
              <span class="document-kind" lang="dv" dir="rtl">{labels[document.kind]}</span>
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

    <aside class="chat-panel" aria-label="Chat" hidden={!chat}>
      <header>
        <h2>Chat</h2>
        <button class="icon" title="Close chat" aria-label="Close chat" onclick={() => { chat = false }}>×</button>
      </header>
      <p>{editor.draft ? 'Chat is unavailable in this build.' : 'Open a document to use chat.'}</p>
    </aside>
  </div>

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
      {:else}<Conflict ondone={close} />{/if}
    </Modal>
  {/if}
</div>
