<script lang="ts">
  import { i18n, t } from './lib/i18n.svelte'
  import { Columns2, Eye, Keyboard, PenLine } from '@lucide/svelte'
  import { onMount, tick } from 'svelte'
  import InlineReview, { inlineActions, type InlineAction } from './lib/ai/InlineReview.svelte'
  import ChatResize from './lib/components/ChatResize.svelte'
  import SidebarChat from './lib/ai/SidebarChat.svelte'
  import type { InlineSelection } from './lib/api/ai'
  import { importedFonts } from './lib/editor/fonts.svelte'
  import { writingView } from './lib/editor/viewMode.svelte'
  import { readSelection } from './lib/editor/selection'
  import Setup from './lib/modals/Setup.svelte'
  import { chat as assistant } from './lib/stores/chat.svelte'
  import DocumentTree from './lib/components/DocumentTree.svelte'
  import Masthead, { type Panel } from './lib/components/Masthead.svelte'
  import Modal from './lib/components/Modal.svelte'
  import Status from './lib/components/Status.svelte'
  import ThaanaEditor from './lib/editor/ThaanaEditor.svelte'
  import RegisterPicker from './lib/popovers/RegisterPicker.svelte'
  import Conflict from './lib/modals/Conflict.svelte'
  import Glossary from './lib/modals/Glossary.svelte'
  import References from './lib/modals/References.svelte'
  import Style from './lib/modals/Style.svelte'
  import Templates from './lib/modals/Templates.svelte'
  import { editor } from './lib/stores/editor.svelte'
  import { settings } from './lib/stores/settings.svelte'
  import { studio } from './lib/stores/workspace.svelte'

  let panel = $state<Panel | 'conflict' | null>(null)
  let instantRenameId = $state<string>()
  let sidebar = $state<HTMLElement>()
  let tree = $state(true)
  let chat = $state(false)
  const chatWidthKey = 'dives:chat-width'
  let preferredChatWidth = $state(340)
  let windowWidth = $state(window.innerWidth)
  let chatMax = $derived(Math.max(0, Math.min(560, windowWidth - (windowWidth > 960 ? (tree ? 570 : 360) : 44))))
  let chatMin = $derived(Math.min(280, chatMax))
  let chatWidth = $derived(Math.max(chatMin, Math.min(preferredChatWidth, chatMax)))
  let phoneticError = $state('')
  let inline = $state<{ documentId: string; sectionId: string; selection: InlineSelection | null; initialAction: InlineAction } | null>(null)
  let scope = $derived(studio.projectId ? {
    projectId: studio.projectId,
    documentId: editor.draft?.document.projectId === studio.projectId ? editor.draft.document.id : '',
  } : null)
  const titles = $derived({
    style: t('manageStyles'), glossary: t('glossary'), references: t('references'),
    templates: t('templates'), setup: t('aiSetup'), conflict: t('reviewChanges'),
  })
  const writingModes = $derived([
    { mode: 'edit', icon: PenLine, label: t('edit'), title: t('switchToEdit') },
    { mode: 'preview', icon: Eye, label: t('preview'), title: t('previewMarkdown') },
    { mode: 'split', icon: Columns2, label: t('split'), title: t('splitView') },
  ] as const)
  $effect(() => {
    document.documentElement.lang = i18n.language
    document.documentElement.dir = i18n.direction
  })

  onMount(() => {
    try {
      const stored = Number(localStorage.getItem(chatWidthKey))
      if (Number.isFinite(stored) && stored >= 280 && stored <= 560) preferredChatWidth = stored
    } catch { /* Chat remains resizable without storage. */ }
    void importedFonts.load().catch(() => undefined)
    const disconnectWorkspace = studio.connect()
    const disconnectAI = assistant.connect()
    void assistant.detect()
    return () => { disconnectAI(); disconnectWorkspace() }
  })

  function resizeChat(width: number) {
    preferredChatWidth = Math.round(Math.max(chatMin, Math.min(width, chatMax)))
  }

  function saveChatWidth() {
    try { localStorage.setItem(chatWidthKey, String(Math.max(280, preferredChatWidth))) }
    catch { /* The selected width remains active in memory. */ }
  }

  async function togglePhonetic() {
    phoneticError = ''
    if (!await settings.save({ phoneticTyping: !settings.appearance.phoneticTyping })) {
      phoneticError = settings.error
    }
  }

  function openInline(initialAction: InlineAction) {
    const documentId = editor.draft?.document.id
    if (!documentId) return
    const textarea = document.querySelector<HTMLTextAreaElement>('.canvas .thaana-canvas')
    const selected = textarea && writingView.mode !== 'preview' ? readSelection(textarea) : null
    const selection = selected && selected.start !== selected.end
      ? { start: selected.start, end: selected.end, text: selected.text } : null
    inline = { documentId, sectionId: '', selection, initialAction }
  }
  const close = () => { panel = null }

  async function openWorkspace() {
    tree = true
    await tick()
    sidebar?.querySelector<HTMLElement>('.tree-project select:not(:disabled), .tree-project button')?.focus()
  }

  function renameNewDocument(id: string) {
    tree = true
    instantRenameId = id
    close()
  }

  async function shortcuts(event: KeyboardEvent) {
    if (event.key.toLowerCase() === 'e' && (event.metaKey || event.ctrlKey) &&
        !event.altKey && !event.shiftKey && !event.isComposing && editor.draft &&
        !panel && !inline && !editor.locked && !studio.switching &&
        !(event.target instanceof HTMLInputElement)) {
      event.preventDefault()
      if (event.repeat) return
      writingView.mode = writingView.mode === 'preview' ? 'edit' : 'preview'
      await tick()
      document.querySelector<HTMLElement>(writingView.mode === 'edit'
        ? '.canvas .thaana-canvas' : '.writing-modes button[aria-pressed="true"]')?.focus()
    }
    if (event.key.toLowerCase() === 's' && (event.metaKey || event.ctrlKey) && editor.draft) {
      event.preventDefault()
      void editor.flush()
    }
  }
</script>

<svelte:window onkeydown={shortcuts} bind:innerWidth={windowWidth} />

<div class="app" lang={i18n.language} dir={i18n.direction} data-theme={settings.appearance.theme}
  style:--writing-font={settings.fontStack}
  style:--writing-size={settings.appearance.fontSize + 'px'}
  style:--writing-leading={String(settings.appearance.lineHeight)}>
  <Masthead {tree} {chat} ontree={() => { tree = !tree }} onchat={() => { chat = !chat }}
    active={!!editor.draft} onworkspace={() => void openWorkspace()} onopen={value => { panel = value }} />

  <div class="workspace" class:with-tree={tree} class:with-chat={chat} style:--chat-width={chatWidth + 'px'}>
    {#if tree}
      <aside class="sidebar" bind:this={sidebar} aria-label={t('workspace')}>
        <DocumentTree renameId={instantRenameId} onrenamestart={() => { instantRenameId = undefined }} />
      </aside>
    {/if}

    <main class="writing-pane">
      {#if studio.error}
        <div class="workspace-error">
          <p role="alert">{studio.error}</p>
          <button onclick={() => { studio.error = ''; void studio.refresh() }}>{t('retry')}</button>
        </div>
      {/if}
      {#if editor.draft}
        {@const document = editor.draft.document}
        {#key document.id}
          <fieldset class="canvas" disabled={editor.locked || studio.switching} aria-label={t('document')}>
            <div class="quiet-bar">
              <div class="canvas-tools">
                <RegisterPicker onmanage={() => { panel = 'style' }} />
                <button class="ghost" type="button" title={t('phoneticWorkspace')}
                  aria-pressed={settings.appearance.phoneticTyping} disabled={settings.saving} onclick={() => void togglePhonetic()}>
                  <Keyboard size={15} strokeWidth={1.75} /> {t('phonetic')}
                </button>
                <div class="writing-modes" role="group" aria-label={t('writingView')}>
                  {#each writingModes as { mode, icon: Icon, label, title }}
                    <button class="ghost" type="button" {title} aria-pressed={writingView.mode === mode}
                      onclick={() => { writingView.mode = mode }}>
                      <Icon size={14} strokeWidth={1.75} /> {label}
                    </button>
                  {/each}
                </div>
                <div class="inline-actions" role="group" aria-label={t('writingTools')}>
                  {#each inlineActions as action}
                    <button class="ghost" type="button" title={t(action.title)} onclick={() => openInline(action.id)}>
                      {t(action.label)}
                    </button>
                  {/each}
                </div>
              </div>
              {#if phoneticError}<p class="error" role="alert">{phoneticError}</p>{/if}
            </div>
            <ThaanaEditor value={document.body} oninput={body => editor.editDocument({ body })} />
          </fieldset>
        {/key}
        <Status onreview={() => { panel = 'conflict' }} />
      {:else}
        <div class="empty-canvas">
          {#if studio.loading}
            <p role="status">{t('openingWorkspace')}</p>
          {:else}
            <p>{studio.project ? t('chooseDocument') : t('createFirstProject')}</p>
            <button class="primary" onclick={() => void openWorkspace()}>{t('workspace')}</button>
          {/if}
        </div>
      {/if}
    </main>

    {#if chat}
      <aside id="workspace-chat" class="chat-panel" lang="en" aria-label="AI Chat">
        <ChatResize width={chatWidth} min={chatMin} max={chatMax} onresize={resizeChat} oncommit={saveChatWidth} />
        <SidebarChat {scope} onclose={() => { chat = false }} onsetup={() => { panel = 'setup' }} />
      </aside>
    {/if}
  </div>

  {#if inline}
    <InlineReview {...inline} onclose={() => { inline = null }} />
  {/if}

  {#if panel}
    <Modal title={titles[panel]} onclose={close}>
      {#if panel === 'style'}<Style />
      {:else if panel === 'glossary'}<Glossary />
      {:else if panel === 'references'}<References />
      {:else if panel === 'templates'}<Templates ondone={close} oncreated={renameNewDocument} />
      {:else if panel === 'setup'}<Setup />
      {:else}<Conflict ondone={close} />{/if}
    </Modal>
  {/if}
</div>
