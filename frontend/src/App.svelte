<script lang="ts">
  import { BookOpen, Columns2, Eye, Files, Keyboard, LibraryBig, PenLine, Settings2, Tags, Terminal } from '@lucide/svelte'
  import { onMount, tick } from 'svelte'
  import InlineReview, { inlineActions, type InlineAction } from './lib/ai/InlineReview.svelte'
  import ChatResize from './lib/components/ChatResize.svelte'
  import { registerLabels } from './lib/editor/registers'
  import SidebarChat from './lib/ai/SidebarChat.svelte'
  import type { InlineSelection } from './lib/api/ai'
  import { writingView } from './lib/editor/viewMode.svelte'
  import { readSelection } from './lib/editor/selection'
  import Setup from './lib/modals/Setup.svelte'
  import { chat as assistant } from './lib/stores/chat.svelte'
  import { DocumentKind, Register } from './lib/api/workspace'
  import ContentTypePicker from './lib/components/ContentTypePicker.svelte'
  import DocumentTree from './lib/components/DocumentTree.svelte'
  import Masthead, { type Panel } from './lib/components/Masthead.svelte'
  import Modal from './lib/components/Modal.svelte'
  import Status from './lib/components/Status.svelte'
  import EssayView from './lib/editor/EssayView.svelte'
  import LetterView from './lib/editor/LetterView.svelte'
  import NoteView from './lib/editor/NoteView.svelte'
  import StoryView from './lib/editor/StoryView.svelte'
  import ContentTypes from './lib/modals/ContentTypes.svelte'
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
  let instantRenameId = $state<string>()
  let initialContentTypeId = $state<string>()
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
  const titles = {
    project: 'މަސައްކަތު ޖާގަ', typography: 'އަކުރުގެ ސިފަ', style: 'ބަހުރުވަ', glossary: 'ބަސްފޮތް',
    references: 'މަރުޖިޢު', templates: 'ނަމޫނާތައް', export: 'އެކްސްޕޯޓް', revision: 'ބަދަލުތަކުގެ ތާރީޚު',
    contentTypes: 'ލިޔުމުގެ ބާވަތްތައް', settings: 'ސެޓިންގްސް', setup: 'ސެޓަޕް', more: 'އިތުރު އާލާތްތައް', conflict: 'ބަދަލުތައް މުރާޖަޢާ',
  }
  const writingModes = [
    { mode: 'edit', icon: PenLine, label: 'ލިޔޭ', title: 'ލިޔުމަށް ބަދަލުކުރޭ' },
    { mode: 'preview', icon: Eye, label: 'ދައްކާ', title: 'މާކްޑައުން ބަލާލާ' },
    { mode: 'split', icon: Columns2, label: 'ދެބައި', title: 'ލިޔުމާއި ދައްކާ ގޮތް އެކުގައި' },
  ] as const
  const moreTools = [
    { id: 'contentTypes', label: 'ބާވަތްތައް', icon: Tags },
    { id: 'templates', label: 'ނަމޫނާތައް', icon: Files },
    { id: 'glossary', label: 'ބަސްފޮތް', icon: BookOpen },
    { id: 'references', label: 'މަރުޖިޢު', icon: LibraryBig },
    { id: 'settings', label: 'ސެޓިންގްސް', icon: Settings2 },
    { id: 'setup', label: 'ސެޓަޕް', icon: Terminal },
  ] as const

  onMount(() => {
    try {
      const stored = Number(localStorage.getItem(chatWidthKey))
      if (Number.isFinite(stored) && stored >= 280 && stored <= 560) preferredChatWidth = stored
    } catch { /* Chat remains resizable without storage. */ }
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
    if (!await settings.save({ phoneticTyping: !settings.preferences.phoneticTyping })) {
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
    inline = { documentId, sectionId: editor.sectionId ?? '', selection, initialAction }
  }
  const close = () => { panel = null; initialContentTypeId = undefined }

  async function focusNewTitle() {
    instantRenameId = editor.draft?.document.id
    close()
    await tick()
    const title = document.querySelector<HTMLInputElement>('.document-title')
    title?.focus()
    title?.select()
  }

  function finishInstantRename(input: HTMLInputElement, cancel = false) {
    if (!instantRenameId) return
    const active = editor.draft?.document
    const pending = instantRenameId
    instantRenameId = undefined
    if (active?.id !== pending) return
    const title = input.value.trim()
    if (cancel || !title) input.value = active.title
    else editor.editDocument({ title })
  }

  async function shortcuts(event: KeyboardEvent) {
    if (event.key.toLowerCase() === 'e' && (event.metaKey || event.ctrlKey) &&
        !event.altKey && !event.shiftKey && !event.isComposing && editor.draft &&
        !panel && !inline && !editor.locked && !studio.switching) {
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

<div class="app" lang="dv" dir="rtl" data-theme={settings.preferences.theme}
  style:--writing-font={settings.fontStack}
  style:--writing-size={settings.preferences.fontSize + 'px'}
  style:--writing-leading={String(settings.preferences.lineHeight)}>
  <Masthead {tree} {chat} ontree={() => { tree = !tree }} onchat={() => { chat = !chat }}
    active={!!editor.draft} onopen={value => { panel = value }} />

  <div class="workspace" class:with-tree={tree} class:with-chat={chat} style:--chat-width={chatWidth + 'px'}>
    {#if tree}
      <aside class="sidebar" aria-label="މަސައްކަތު ޖާގަ">
        <DocumentTree />
      </aside>
    {/if}

    <main class="writing-pane">
      {#if studio.error}
        <div class="workspace-error">
          <p role="alert">{studio.error}</p>
          <button onclick={() => { studio.error = ''; void studio.refresh() }}>އަލުން މަސައްކަތްކުރޭ</button>
        </div>
      {/if}
      {#if editor.draft}
        {@const document = editor.draft.document}
        {#key document.id}
          {@const styleId = document.styleId ?? studio.project?.defaultStyleId}
          {@const register = studio.styles.find(item => item.id === styleId)?.register}
          <fieldset class="canvas" disabled={editor.locked || studio.switching} aria-label="ލިޔުން">
            <div class="document-heading">
              <input class="document-title" aria-label="ލިޔުމުގެ ސުރުޚީ" lang="dv" dir="auto" value={document.title}
                placeholder="ސުރުޚީ" oninput={event => {
                  if (instantRenameId !== document.id) editor.editDocument({ title: event.currentTarget.value })
                }} onblur={event => {
                  if (instantRenameId === document.id) finishInstantRename(event.currentTarget)
                }} onkeydown={event => {
                  if (instantRenameId !== document.id || event.isComposing || (event.key !== 'Enter' && event.key !== 'Escape')) return
                  event.preventDefault()
                  finishInstantRename(event.currentTarget, event.key === 'Escape')
                }} />
              <div class="canvas-tools">
                <ContentTypePicker {document} onmanage={id => { initialContentTypeId = id; panel = 'contentTypes' }} />
                <button class="ghost" type="button" title="ލިޔުމުގެ ބަހުރުވަ ބަދަލުކުރޭ" onclick={() => { panel = 'style' }}>
                  <span lang="dv" dir="rtl">{(register && registerLabels[register]) || registerLabels[Register.RegisterOrdinary]}</span>
                </button>
                <button class="ghost" type="button" title="މުޅި ޖާގައިގައި ލެޓިން-ތާނަ ޓައިޕްކުރުން"
                  aria-pressed={settings.preferences.phoneticTyping} disabled={settings.saving} onclick={() => void togglePhonetic()}>
                  <Keyboard size={15} strokeWidth={1.75} /> ފޮނެޓިކް
                </button>
                <div class="writing-modes" role="group" aria-label="ލިޔުން ދައްކާ ގޮތް">
                  {#each writingModes as { mode, icon: Icon, label, title }}
                    <button class="ghost" type="button" {title} aria-pressed={writingView.mode === mode}
                      onclick={() => { writingView.mode = mode }}>
                      <Icon size={14} strokeWidth={1.75} /> {label}
                    </button>
                  {/each}
                </div>
                <div class="inline-actions" lang="en" dir="ltr" role="group" aria-label="AI writing tools">
                  {#each inlineActions as action}
                    <button class="ghost" type="button" title={action.title} onclick={() => openInline(action.id)}>
                      {action.label}
                    </button>
                  {/each}
                </div>
              </div>
              {#if phoneticError}<p class="error" role="alert">{phoneticError}</p>{/if}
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
            <p role="status">މަސައްކަތު ޖާގަ ހުޅުވަނީ…</p>
          {:else}
            <p>{studio.project ? 'ލިޔުމެއް ޚިޔާރުކުރޭ ނުވަތަ އައު ލިޔުމެއް ހަދާ.' : 'ލިޔަން ފެށުމަށް ޕްރޮޖެކްޓެއް ހަދާ.'}</p>
            <button class="primary" onclick={() => { panel = 'project' }}>މަސައްކަތު ޖާގަ</button>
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

  {#if panel === 'contentTypes'}
    <ContentTypes onclose={close} initialId={initialContentTypeId} />
  {:else if panel}
    <Modal title={titles[panel]} onclose={close}>
      {#if panel === 'project'}<DocumentTree onselected={close} oncreated={() => void focusNewTitle()} />
      {:else if panel === 'typography'}<Typography ondone={close} />
      {:else if panel === 'style'}<Style />
      {:else if panel === 'glossary'}<Glossary />
      {:else if panel === 'references'}<References />
      {:else if panel === 'templates'}<Templates ondone={close} />
      {:else if panel === 'export'}<Export />
      {:else if panel === 'revision'}<Revision />
      {:else if panel === 'more'}
        <div class="toolbar">
          {#each moreTools as tool}
            <button class="ghost" onclick={event => {
              event.currentTarget.closest('dialog')?.querySelector<HTMLElement>('.dialog-heading button')?.focus()
              panel = tool.id
            }}>
              <tool.icon size={16} strokeWidth={1.75} />{tool.label}
            </button>
          {/each}
        </div>
      {:else if panel === 'settings'}<Settings ondone={close} />
      {:else if panel === 'setup'}<Setup />
      {:else}<Conflict ondone={close} />{/if}
    </Modal>
  {/if}
</div>
