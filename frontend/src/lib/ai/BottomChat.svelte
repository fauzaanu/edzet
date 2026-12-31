<script module lang="ts">
  import type { Choice } from '../ui'
  import type { PluginIconComponent } from '../plugins/icons'
  import { isFilePanelId, type RightView } from '../stores/layout.svelte'

  export type RightStackedItem = {
    id: RightView
    index: number
    ratio: number
    title: string
    icon?: PluginIconComponent
    layoutOptions?: readonly Choice<string>[]
    onlayoutaction?: (action: string) => void
    onclose: () => void
  }
</script>

<script lang="ts">
  import { PanelFrame, Button, IconButton, Textarea } from '../ui'
  import { ArrowLeft, ArrowUp, ListPlus, Zap, AtSign, FileText, Folder, GitCompareArrows, History, Image as ImageIcon, Layers, MessageSquarePlus, Mic, Minimize2, Paperclip, PenLine, RotateCcw, SlidersHorizontal, Sparkles, Square, X } from '@lucide/svelte'
  import { onDestroy, onMount, tick, untrack, type Snippet } from 'svelte'
  import PanelLayoutMenu from '../components/PanelLayoutMenu.svelte'
  import RowSplitter from '../components/RowSplitter.svelte'
  import { ai, type ChatAttachment, type Scope } from '../api/ai'
  import type { EditableMessage, Thread } from '../api/chat'
  import { onWorkspaceChanged } from '../api/workspace'
  import { writing } from '../api/writing'
  import { groupByParentRun } from '../chat/subagentState'
  import { indexRunCheckpoints, type RunCheckpoint } from '../history/timeline'
  import { historyPreview } from '../stores/historyPreview.svelte'
  import { errorMessage } from '../api/errors'
  import { frameTask, streamText } from './frames'
  import { appearance } from '../appearance/index.svelte'
  import { maxSidebarWidth } from '../appearance/layout'
  import { CHAT_MIN_WIDTH, clampChatWidth, maxChatWidth } from './chatLayout'
  import { lazy } from '../lazy.svelte'
  import ModelPicker from '../components/ModelPicker.svelte'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import SkillsManager from '../components/SkillsManager.svelte'
  import { loadedSkills, normalizeSkillMode, skillsRequest, type SkillMode, type SkillSelection } from './skillsManager'
  import { skillsManager } from '../stores/skillsManager.svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { chatThreads, isChildThread, modelLabel, scopeKey, UNLINKED_SCOPE, type ChatEntry } from '../stores/chatThreads.svelte'
  import { editor } from '../stores/editor.svelte'
  import { modelPicker } from '../stores/modelPicker.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { resolveChatScope } from './chatScope'
  import { providers, type HarnessId } from './providers'
  import QueuedMessages from './QueuedMessages.svelte'
  import ScheduledFollowup from './ScheduledFollowup.svelte'
  import HistoryEditor from './HistoryEditor.svelte'
  import { delegationFor } from './toolActivity'
  import RunActivity from './RunActivity.svelte'
  import SubagentInspector from './SubagentInspector.svelte'
  import SubagentToggle from './SubagentToggle.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins, type ChatCommandEntry, type ContextProviderEntry } from '../plugins/runtime.svelte'
  import VoiceBar from '../voice/VoiceBar.svelte'
  import VoicePicker from '../voice/VoicePicker.svelte'
  import type { ChatVoiceTarget } from '../voice/targets'
  import { voice } from '../voice/voiceController.svelte'

  type ContextChip = { id: number; label: string; text: string }

  type FileLabel = { name: string; kind: string }
  /**
   * What is being written in one scope. The messages, provider sessions and
   * settings of a chat live in its SQLite thread (the chatThreads store).
   */
  type Composer = {
    text: string
    files: ChatAttachment[]
    pending?: boolean
    staging?: boolean
    error?: string
    /** Plugin context snippets for the next message. Never persisted. */
    contexts?: ContextChip[]
    focusedFileId?: string
  }

  let {
    open,
    onremote,
    onclose,
    onsetup,
    reservedWidth = 0,
    canvasWidth,
    sidebarOpen = open,
    panel,
    panelTitle = '',
    panelIcon,
    panelHeading,
    onpanelclose,
    panelLayoutOptions,
    onpanellayoutaction,
    chatLayoutOptions,
    onchatlayoutaction,
    rightOrder,
    rightRatios,
    stackedPanels = [],
    renderPanel,
    ondragstart,
    ondragend,
    onsplitresize,
    onsplitreset,
    embedded = false,
    detached = false,
    macTrafficLights = false,
    ondockback,
  }: {
    /** Whether Chat is the open view of the right sidebar. */
    open: boolean; onremote?: () => void; onclose: () => void; onsetup: () => void
    /** Width of the rail and adjacent docks. */
    reservedWidth?: number; canvasWidth?: number
    /** Whether the shared right sidebar is open, showing Chat or a panel. */
    sidebarOpen?: boolean
    /** A right-side panel shown in place of Chat at the same width; Chat stays mounted underneath. */
    panel?: Snippet; panelHeading?: Snippet; panelTitle?: string; panelIcon?: PluginIconComponent
    onpanelclose?: () => void
    panelLayoutOptions?: readonly Choice<string>[]
    onpanellayoutaction?: (action: string) => void
    chatLayoutOptions?: readonly Choice<string>[]
    onchatlayoutaction?: (action: string) => void
    /** Ordered views when 2+ panels are vertically stacked in the right sidebar. */
    rightOrder?: readonly RightView[]
    rightRatios?: readonly number[]
    stackedPanels?: readonly RightStackedItem[]
    renderPanel?: Snippet<[RightView]>
    ondragstart?: (view: RightView, event: DragEvent) => void
    ondragend?: () => void
    onsplitresize?: (dividerIndex: number, firstRatio: number, persist: boolean) => void
    onsplitreset?: () => void
    /** When true, fills its container (bottom/top/left host or detached window) without the sidebar resize handle. */
    embedded?: boolean
    /** True when hosted inside a detached multi-monitor OS window. */
    detached?: boolean
    /** Adds macOS traffic-light safe leading inset in a hiddenInset detached window. */
    macTrafficLights?: boolean
    ondockback?: () => void
  } = $props()

  const isStacked = $derived((rightOrder?.length ?? 1) > 1)
  const chatIndex = $derived(rightOrder ? rightOrder.indexOf('chat') : (open ? 0 : -1))
  const chatRatio = $derived(chatIndex >= 0 && rightRatios ? (rightRatios[chatIndex] ?? 1) : 1)
  const singleRightId = $derived(rightOrder?.[0])
  const fileLimit = 8
  let viewportWidth = $state(typeof window !== 'undefined' ? window.innerWidth : 1280)
  const minWidth = $derived(Math.min(CHAT_MIN_WIDTH, viewportWidth))
  const maxWidth = $derived(Math.min(maxSidebarWidth, maxChatWidth(viewportWidth, reservedWidth, canvasWidth)))
  let dragWidth = $state<number>()
  const width = $derived(clampChatWidth(dragWidth ?? appearance.value('chat-width'), viewportWidth, reservedWidth, canvasWidth))
  let resizeStart: { x: number; width: number; pointer: number } | undefined
  let resizing = $state(false)
  let prompt = $state<HTMLTextAreaElement>()
  let contextTrigger = $state<HTMLButtonElement>()
  let suggestionsEl = $state<HTMLDivElement>()
  let timeline = $state<HTMLDivElement>()
  let modelPickerRef = $state<ReturnType<typeof ModelPicker>>()
  let follow = true
  let dragging = $state(false)
  let now = $state(Date.now())

  const conversations = new Map<string, Composer>()
  const chatHistoryModal = lazy(() => import('./ChatHistory.svelte'))
  const chatOptionsModal = lazy(() => import('../components/ChatOptionsModal.svelte'))
  let historyOpen = $state(false)
  let optionsOpen = $state(false)
  let editingHistory = $state(false)
  let savingHistory = $state(false)
  let historyEditError = $state('')
  let composerWidth = $state(0)
  let modelWidth = $state(0)
  const compactComposer = $derived(composerWidth < 490)

  // The project owns the conversation. Only the context of the next turn follows the canvas.
  // Detached Chat has a project tree but no editor. Only exchange IDs and resolve
  // them against that tree so a stale selection cannot cross projects.
  let mainFile = $state.raw<Scope>()
  const browserActive = $derived(!detached && browserFeature.enabled && browserFeature.workspaceTabOpen)
  const openFile = $derived(detached
    ? studio.documents.find(file => file.projectId === mainFile?.projectId && file.id === mainFile?.documentId)
    : browserActive ? browserStore.activeFile : studio.document)
  const resolvedScope = $derived(resolveChatScope({
    browserModeActive: browserActive,
    activeBrowserFile: browserActive ? openFile : null,
    editorDocument: browserActive ? null : openFile,
    projectId: studio.projectId,
  }))

  $effect(() => {
    if ((embedded && !detached) || typeof BroadcastChannel === 'undefined') return
    let channel: BroadcastChannel
    try {
      channel = new BroadcastChannel('edzet:chat-open-file')
    } catch {
      return // Project chat still works in windows without a shared origin.
    }
    if (detached) {
      channel.onmessage = ({ data }) => {
        if (typeof data?.projectId === 'string' && typeof data.documentId === 'string') mainFile = data
      }
      channel.postMessage('request')
    } else {
      const current = resolvedScope.scope
      channel.onmessage = ({ data }) => {
        if (data === 'request') channel.postMessage(current)
      }
      channel.postMessage(current)
    }
    return () => channel.close()
  })

  const unlinkedMode = $derived(chatThreads.unlinkedActive || !resolvedScope.scope.projectId)
  const scope: Scope = $derived(unlinkedMode ? UNLINKED_SCOPE : resolvedScope.scope)
  const scopeKind = $derived(unlinkedMode ? 'vault' : resolvedScope.kind)
  const key = $derived(scopeKey(scope))
  // Make the draft available on the first render, even before project history loads.
  const conversation = $derived.by(() => {
    const existing = conversations.get(key)
    if (existing) return existing
    const draft = $state<Composer>({ text: '', files: [] })
    conversations.set(key, draft)
    return draft
  })
  const scopeState = $derived(chatThreads.scopes[key])
  const thread = $derived(chatThreads.activeThread(scope))
  const threadId = $derived(thread?.id ?? '')
  const isUnlinked = $derived(unlinkedMode || (!!thread && !thread.projectId))
  const threadMessages = $derived(threadId ? chatThreads.messages[threadId] : undefined)
  const entries = $derived(threadMessages?.items ?? [])
  const settings = $derived(chatThreads.settings(scope))
  const skillSummary = $derived(settings.skillMode === 'auto'
    ? 'Auto'
    : skillsManager.available.length
      ? `${loadedSkills(skillsManager.available, settings.skills ?? []).length}/${skillsManager.available.length}`
      : 'None')
  const optionsTitle = $derived(`Chat options — Skills ${skillSummary} · Sub-agents ${settings.subagentsEnabled ? 'On' : 'Off'}`)
  const tasksByRun = $derived(groupByParentRun(threadId ? chatThreads.subagents[threadId] ?? [] : []))
  const runId = $derived(threadId ? chatThreads.runs[threadId] ?? '' : '')
  const liveRun = $derived(runId ? assistant.runs[runId] : undefined)
  /** The run while it works: what Stop acts on. */
  const run = $derived(liveRun && !liveRun.settled ? liveRun : undefined)
  /** The run's turn stays on screen until its stored reply has arrived. */
  const shownRun = $derived(liveRun && !entries.some(entry => entry.role === 'assistant' && entry.runId === liveRun.id) ? liveRun : undefined)
  const loadingChat = $derived(!!scopeState?.loading || !!threadMessages?.loading)
  // A restored or externally selected child must never expose the composer,
  // even before its parent and delegation record have arrived.
  const directChild = $derived(thread && isChildThread(thread) ? thread : undefined)
  const selectedChild = $derived(chatThreads.threads[chatThreads.inspectedChildId])
  const child = $derived(directChild ?? (selectedChild?.projectId === scope.projectId ? selectedChild : undefined))
  $effect(() => {
    const target = directChild
    if (target && target.id !== chatThreads.inspectedChildId) {
      untrack(() => chatThreads.setActive(target))
    }
  })
  const inspected = $derived.by(() => {
    const task = chatThreads.inspected
    return task && task.parentThreadId === threadId ? task : undefined
  })
  const inspecting = $derived(!!child || !!inspected)
  const delegation = $derived.by(() => {
    if (!inspected) return
    const { parentRunId, taskId } = inspected
    const activity = shownRun?.id === parentRunId ? shownRun.activity
      : entries.find(entry => entry.role === 'assistant' && entry.runId === parentRunId)?.activity
    return delegationFor(activity ?? [], tasksByRun.get(parentRunId) ?? [], taskId)
  })
  const scopeLabel = $derived(studio.folder?.name || studio.project?.name || 'Project')
  const openFileTitle = $derived(scope.documentId ? openFile?.title || 'Untitled' : '')
  const fileFocused = $derived(!!openFileTitle && conversation.focusedFileId === scope.documentId)
  const question = $derived(fileFocused ? 'Ask about this file' : scope.projectId ? 'Ask about this project' : 'Ask a question')
  const placeholder = $derived(isUnlinked ? 'Ask across folders…' : question + '…')
  const busy = $derived((!!scopeState?.loading && !threadId) || !!chatThreads.starting[threadId] || !!conversation?.pending || !!conversation?.staging)
  const ready = $derived(!!conversation && (!!conversation.text.trim() || conversation.files.length > 0 || !!conversation.contexts?.length))
  let voicePicker = $state<ReturnType<typeof VoicePicker>>()
  const voiceBusy = $derived(!!conversation.pending || studio.switching)

  function voiceTarget(element: HTMLTextAreaElement): ChatVoiceTarget {
    const originalThread = threadId
    const draft = conversation
    return {
      kind: 'chat', element,
      canInsert: () => !voiceBusy && conversation === draft && threadId === originalThread && prompt === element,
    }
  }

  export async function revealVoiceComposer() {
    if (inspecting) await closeInspector()
    await focusComposer()
  }

  export function runVoiceCommand(action: 'toggle' | 'hold' | 'stop' | 'picker') {
    if (action === 'picker') {
      voicePicker?.open()
    } else if (voice.active) {
      if (action === 'hold') return
      if (voice.phase === 'listening') void voice.stop('user')
      else voice.cancel()
    } else if (action !== 'stop' && prompt && !voice.recovery) {
      if (voiceBusy) {
        voice.error = 'Wait for Chat to finish before dictating.'
        return
      }
      prompt.focus({ preventScroll: true })
      void voice.start(voiceTarget(prompt))
    }
  }

  function insertRecovery() {
    if (prompt && voice.retryInsertRecovery(voiceTarget(prompt))) void focusComposer()
  }

  // Plugin chat commands: `/token args` at the start of the message.
  let suggestion = $state(0)
  let suggestionsClosed = $state('')
  let contextMenu = $state(false)
  let contextBusy = $state(false)
  let chipId = 0
  const commandQuery = $derived.by(() => {
    const text = conversation?.text ?? ''
    const match = /^\/(\S*)$/.exec(text)
    return match ? match[1].toLowerCase() : null
  })
  const commandSuggestions = $derived(commandQuery === null || suggestionsClosed === conversation?.text ? []
    : plugins.chatCommands.filter(entry => entry.token.toLowerCase().startsWith(commandQuery)
      || entry.name.toLowerCase().includes(commandQuery)).slice(0, 8))
  // `@query` at the end of the message lists vault references and plugin context providers.
  const mentionQuery = $derived.by(() => {
    const match = /(?:^|\s)@([^@\n]{0,100})$/.exec(conversation?.text ?? '')
    return match ? match[1].toLowerCase() : null
  })
  const providerSuggestions = $derived(
    (mentionQuery === null || suggestionsClosed === conversation?.text) && !contextMenu ? []
      : plugins.contextProviders.filter(entry => !mentionQuery || entry.label.toLowerCase().includes(mentionQuery)
        || entry.description.toLowerCase().includes(mentionQuery)).slice(0, 8))
  const vaultSuggestions = $derived.by(() => {
    if ((mentionQuery === null || suggestionsClosed === conversation?.text) && !contextMenu) return []
    const q = (mentionQuery ?? '').trim()
    const readHint = (doc: { id: string; kind: string }) => {
      if (doc.kind === 'design') return 'Read this design with edzet_get_design using ' + JSON.stringify({ id: doc.id })
      if (doc.kind === 'canvas') return 'Read this canvas with edzet_get_canvas using ' + JSON.stringify({ id: doc.id })
      if (doc.kind === 'presentation') return 'Read this presentation with edzet_get_presentation using ' + JSON.stringify({ id: doc.id })
      if (doc.kind === 'spreadsheet') return 'Read this spreadsheet with edzet_list_sheets using ' + JSON.stringify({ documentId: doc.id })
      return 'Read this reference with edzet_get_document using ' + JSON.stringify({ id: doc.id })
    }
    const folders = studio.folders.filter(f => f.name.toLowerCase().includes(q)).slice(0, 8).map(f => ({
      key: 'folder-' + f.id, label: f.name, description: 'Folder',
      text: 'List reference files with edzet_list_documents using ' + JSON.stringify({ folderId: f.id, projectId: studio.projectId }),
    }))
    const docs = studio.documents.filter(doc => doc.title.toLowerCase().includes(q)).slice(0, 8).map(doc => ({
      key: 'doc-' + doc.id, label: doc.title, description: doc.kind + ' · .edzet',
      text: readHint(doc),
    }))
    const limit = q === '' && providerSuggestions.length > 0 ? 5 : 8
    return [...docs.slice(0, Math.max(limit - folders.length, Math.min(limit, 4))), ...folders].slice(0, limit)
  })
  const suggestions = $derived<({ kind: 'vault'; entry: typeof vaultSuggestions[number] } | { kind: 'command'; entry: ChatCommandEntry } | { kind: 'context'; entry: ContextProviderEntry })[]>(
    commandSuggestions.length ? commandSuggestions.map(entry => ({ kind: 'command' as const, entry }))
      : [...vaultSuggestions.map(entry => ({kind:'vault' as const,entry})), ...providerSuggestions.map(entry => ({ kind: 'context' as const, entry }))])
  const currentSuggestion = $derived(Math.min(suggestion, suggestions.length - 1))

  $effect(() => {
    const activeProvider = assistant.defaultProvider
    if (open && activeProvider && !assistant.models[activeProvider]) {
      void assistant.discover(activeProvider)
    }
  })

  // Keep relative timestamps fresh while the dock is visible.
  $effect(() => {
    if (!open) return
    now = Date.now()
    const timer = setInterval(() => { now = Date.now() }, 30_000)
    return () => clearInterval(timer)
  })

  const activeDocId = $derived(!detached && scopeKind !== 'browser' && scopeKind !== 'vault' ? scope.documentId : '')
  const assistantRunIds = $derived([
    ...new Set(entries.filter(entry => entry.role === 'assistant' && entry.runId).map(entry => entry.runId!)),
  ])
  let runCheckpoints = $state.raw<Map<string, RunCheckpoint>>(new Map())
  let checkpointRefresh = $state(0)
  let checkpointSeq = 0
  let revertingRunId = $state('')
  let checkpointError = $state('')

  onMount(() => {
    skillsManager.start()
    const disconnectThreads = chatThreads.connect(next => {
      if (next.projectId !== scope.projectId) return
      historyOpen = false
      follow = true
      chatThreads.setActive(next)
      onremote?.()
    })
    const disconnectWorkspace = onWorkspaceChanged(change => {
      if (activeDocId && change.documentIds?.includes(activeDocId)) {
        checkpointRefresh++
      }
    })
    return () => {
      disconnectWorkspace()
      disconnectThreads()
    }
  })

  $effect(() => {
    void activeDocId
    runCheckpoints = new Map()
    checkpointError = ''
  })

  $effect(() => {
    const docId = activeDocId
    const ids = assistantRunIds
    const live = runId
    const bump = checkpointRefresh
    void [live, bump]
    const seq = ++checkpointSeq
    if (!docId || !ids.length) {
      untrack(() => {
        if (runCheckpoints.size) runCheckpoints = new Map()
      })
      return
    }
    void writing.ListRunRevisions(docId, ids).then(list => {
      if (seq !== checkpointSeq) return
      runCheckpoints = indexRunCheckpoints(list ?? [])
    }).catch(() => {
      // Keep existing checkpoints if transient lookup fails.
    })
  })

  function openTurnDiff(message: ChatEntry, checkpoint: RunCheckpoint) {
    historyPreview.openTurn({
      documentId: checkpoint.documentId,
      fromRevisionId: checkpoint.before.id,
      toRevisionId: checkpoint.after?.id ?? '',
      runId: checkpoint.runId,
      harness: checkpoint.harness ?? message.harness,
      model: checkpoint.model ?? message.model,
      summary: checkpoint.summary,
      tools: checkpoint.tools,
      createdAt: checkpoint.after?.createdAt ?? checkpoint.before.createdAt,
      subagentCount: checkpoint.subagentCount,
    }, 'changes')
  }

  async function revertTurn(checkpoint: RunCheckpoint) {
    if (checkpoint.documentId !== activeDocId || revertingRunId || editor.locked || studio.switching) return
    revertingRunId = checkpoint.runId
    checkpointError = ''
    try {
      const ok = await editor.restore(checkpoint.before.id)
      if (ok) {
        checkpointRefresh++
      } else {
        checkpointError = editor.error || 'Could not revert document changes.'
      }
    } catch (cause) {
      checkpointError = errorMessage(cause)
    } finally {
      revertingRunId = ''
    }
  }

  $effect(() => {
    void [key, threadId]
    untrack(() => {
      editingHistory = false
      historyEditError = ''
    })
  })

  $effect(() => {
    void key
    // Only a project change resets the inspector and scroll position.
    untrack(() => {
      if (!inspecting) chatThreads.closeInspector()
      void chatThreads.loadScope(scope)
    })
    follow = true
    dragging = false
  })

  // A run that ended hands over to its stored reply. This covers every thread
  // with a live run, so a turn that finishes behind another chat is settled too.
  $effect(() => {
    for (const [id, liveId] of Object.entries(chatThreads.runs)) {
      const result = assistant.runs[liveId]
      if (result && !result.settled) continue
      untrack(() => {
        void chatThreads.finishRun(id, liveId)
      })
    }
  })

  // A streaming reply can change many times within one frame. The reply text
  // and the scroll position are brought up to date once per frame: the latest
  // text is shown, the DOM settles, then the timeline is measured and scrolled
  // a single time.
  let liveText = $state('')
  const frame = frameTask(() => {
    stream.flush()
    void tick().then(() => {
      if (timeline && follow && !inspected) timeline.scrollTop = timeline.scrollHeight
    })
  })
  const stream = streamText(text => { liveText = text }, frame.request)
  $effect(() => {
    if (historyOpen) void chatHistoryModal.load()
  })
  $effect(() => {
    if (optionsOpen) void chatOptionsModal.load()
  })

  $effect(() => {
    // The text stays up after the run ends, until its stored reply takes over.
    stream.push(shownRun?.id ?? '', shownRun?.text ?? '')
  })
  $effect(() => {
    void [key, threadId, thread?.schedule?.id, entries.length, liveText, shownRun?.activity.length, shownRun?.settled, open, inspected]
    if (open && follow && !inspected) frame.request()
  })
  onDestroy(frame.cancel)

  export async function focusComposer() {
    await tick()
    prompt?.focus({ preventScroll: true })
  }

  /** Starts a message for the user to finish. Text already in the composer is kept. */
  export async function prime(text: string) {
    await tick()
    const thread = conversation
    if (thread && !thread.pending && !thread.text.trim()) thread.text = text
    await focusComposer()
    const end = prompt?.value.length ?? 0
    prompt?.setSelectionRange(end, end)
  }

  function rememberWidth(next: number) {
    appearance.set('chat-width', Math.max(CHAT_MIN_WIDTH, Math.min(maxWidth, Math.round(next))))
  }

  function beginResize(event: PointerEvent) {
    if (event.button !== 0) return
    resizeStart = { x: event.clientX, width, pointer: event.pointerId }
    resizing = true
    if (event.currentTarget instanceof HTMLElement) event.currentTarget.setPointerCapture(event.pointerId)
  }

  $effect(() => {
    void [key, threadId, open]
    untrack(() => { contextMenu = false })
  })

  $effect(() => {
    if (!contextMenu) return
    const dismiss = (event: Event) => {
      const target = event.target
      if (!(target instanceof Node)) return
      if (suggestionsEl?.contains(target) || contextTrigger?.contains(target) || prompt?.contains(target)) return
      contextMenu = false
    }
    document.addEventListener('pointerdown', dismiss, true)
    document.addEventListener('focusin', dismiss, true)
    return () => {
      document.removeEventListener('pointerdown', dismiss, true)
      document.removeEventListener('focusin', dismiss, true)
    }
  })

  function moveResize(event: PointerEvent) {
    if (resizeStart?.pointer !== event.pointerId) return
    dragWidth = Math.max(minWidth, Math.min(maxWidth, Math.round(resizeStart.width + resizeStart.x - event.clientX)))
  }

  function endResize() {
    resizing = false
    if (!resizeStart) return
    resizeStart = undefined
    if (dragWidth !== undefined) rememberWidth(dragWidth)
    dragWidth = undefined
  }

  function resizeKey(event: KeyboardEvent) {
    const widths: Record<string, number> = { ArrowLeft: width + 16, ArrowRight: width - 16, Home: minWidth, End: maxWidth }
    if (!(event.key in widths)) return
    event.preventDefault()
    rememberWidth(widths[event.key])
  }

  function reportError(cause: unknown) {
    if (conversation) conversation.error = errorMessage(cause)
  }

  function setSkills(next: SkillSelection) {
    void chatThreads.updateSettings(scope, { skills: next }).catch(reportError)
  }

  function setSkillMode(next: SkillMode) {
    void chatThreads.updateSettings(scope, { skillMode: normalizeSkillMode(next) }).catch(reportError)
  }

  function setSubagents(next: boolean) {
    void chatThreads.updateSettings(scope, { subagentsEnabled: next }).catch(reportError)
  }

  /** Starts a new chat in the active folder (default) or unlinked when no folder is open. */
  function newChat() {
    historyOpen = false
    editingHistory = false
    historyEditError = ''
    // A turn still running in the chat before it keeps going there.
    if (!conversation || conversation.pending || conversation.staging) return
    if (chatThreads.unlinkedActive && resolvedScope.scope.projectId) {
      chatThreads.exitUnlinked()
      chatThreads.newChat(resolvedScope.scope)
    } else {
      chatThreads.newChat(scope)
    }
    conversation.text = ''
    conversation.files = []
    conversation.contexts = []
    conversation.focusedFileId = undefined
    conversation.error = ''
    follow = true
    void focusComposer()
  }

  /** Starts a new standalone unlinked chat that can work across folders. */
  function newUnlinkedChat() {
    historyOpen = false
    editingHistory = false
    historyEditError = ''
    if (conversation?.pending || conversation?.staging) return
    chatThreads.startUnlinkedChat()
    follow = true
    void focusComposer()
  }

  function returnToFolder() {
    if (!resolvedScope.scope.projectId) return
    editingHistory = false
    historyEditError = ''
    chatThreads.exitUnlinked()
    follow = true
    void focusComposer()
  }

  /** Switching conversations leaves the open file alone. */
  function openThread(next: Thread) {
    historyOpen = false
    editingHistory = false
    historyEditError = ''
    if (!next.projectId) {
      chatThreads.unlinkedActive = true
      chatThreads.setActive(next)
      follow = true
      void focusComposer()
      return
    }
    if (next.projectId !== resolvedScope.scope.projectId) return
    chatThreads.exitUnlinked()
    chatThreads.setActive(next)
    follow = true
    void focusComposer()
  }

  const editableInitial = $derived<EditableMessage[]>(
    entries.map(entry => ({
      ...(entry.local ? {} : { id: entry.id }),
      role: entry.role,
      text: entry.text,
    })),
  )

  function toggleHistoryEdit() {
    if (run || chatThreads.starting[threadId] || conversation?.pending || loadingChat) return
    historyEditError = ''
    editingHistory = !editingHistory
  }

  async function saveHistoryEdit(items: EditableMessage[]) {
    if (savingHistory || run || chatThreads.starting[threadId]) return
    savingHistory = true
    historyEditError = ''
    try {
      const harness = assistant.defaultProvider ?? ''
      const model = harness ? assistant.selectedModel(harness) : ''
      const effort = harness ? modelPicker.effortFor(harness, model) : ''
      const target = await chatThreads.ensureThread(scope, { harness, model, effort })
      await chatThreads.replaceHistory(target.id, items)
      editingHistory = false
      follow = true
      void focusComposer()
    } catch (cause) {
      historyEditError = errorMessage(cause)
    } finally {
      savingHistory = false
    }
  }

  /** Prepends the page of messages before the oldest one shown, keeping the place in the timeline. */
  async function loadEarlier() {
    if (!timeline || !threadId) return
    const before = timeline.scrollHeight
    follow = false
    if (!await chatThreads.loadOlder(threadId)) return
    await tick()
    if (timeline) timeline.scrollTop += timeline.scrollHeight - before
  }

  function focusBack(button: HTMLButtonElement) {
    button.focus({ preventScroll: true })
  }

  async function closeInspector() {
    const taskId = inspected?.taskId
    if (directChild) {
      const parent = chatThreads.threads[directChild.parentThreadId] ?? chatThreads.threadsFor(scope)[0]
      if (parent) chatThreads.setActive(parent)
      else chatThreads.newChat(scope)
    } else chatThreads.closeInspector()
    await tick()
    const row = taskId && timeline?.querySelector<HTMLButtonElement>(`[data-subagent="${CSS.escape(taskId)}"]`)
    if (row) {
      row.focus({ preventScroll: true })
      row.scrollIntoView({ block: 'nearest' })
    } else await focusComposer()
  }

  function attach(action: (thread: Composer) => Promise<void>) {
    const thread = conversation
    if (!thread || busy) return
    if (thread.files.length >= fileLimit) {
      thread.error = 'Attach up to eight files per message.'
      return
    }
    thread.staging = true
    thread.error = ''
    void action(thread).catch(cause => { thread.error = errorMessage(cause) }).finally(() => {
      thread.staging = false
    })
  }

  function addFiles(thread: Composer, pointers: ChatAttachment[]) {
    const space = fileLimit - thread.files.length
    thread.files.push(...pointers.slice(0, space))
    if (pointers.length > space) thread.error = 'Attach up to eight files per message.'
  }

  function pickFiles() {
    attach(async thread => {
      addFiles(thread, await ai.PickChatAttachments() ?? [])
    })
  }

  function stageFiles(files: File[]) {
    if (!files.length) return
    attach(async thread => {
      const space = fileLimit - thread.files.length
      for (const file of files.slice(0, space)) {
        try {
          const data = await readFile(file)
          thread.files.push(await ai.StageChatAttachmentBytes(file.name, data))
        } catch (cause) {
          thread.error = errorMessage(cause)
        }
      }
      if (files.length > space) thread.error = 'Attach up to eight files per message.'
    })
  }

  function readFile(file: File) {
    if (file.size > 16 * 1024 * 1024) return Promise.reject(new Error('Attachments must be 16 MiB or smaller.'))
    return new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result).split(',', 2)[1])
      reader.onerror = () => reject(reader.error)
      reader.onabort = () => reject(new Error('Attachment read cancelled.'))
      reader.readAsDataURL(file)
    })
  }

  function paste(event: ClipboardEvent) {
    const clipboard = event.clipboardData
    if (!clipboard) return
    const files = clipboard.files.length ? Array.from(clipboard.files)
      : Array.from(clipboard.items).flatMap(item => item.getAsFile() ?? [])
    const images = files.filter(file => file.type.startsWith('image/')).map(file => {
      if (/\.(png|jpe?g|gif|webp)$/i.test(file.name)) return file
      const ext = file.type.split('/')[1]
      return new File([file], 'screenshot.' + ext, { type: file.type })
    })
    if (!images.length) return
    event.preventDefault()
    stageFiles(images)
  }

  function dragOver(event: DragEvent) {
    if (!event.dataTransfer?.types.includes('Files')) return
    event.preventDefault()
    dragging = !!conversation && !busy
    event.dataTransfer.dropEffect = dragging ? 'copy' : 'none'
  }

  function drop(event: DragEvent) {
    const files = Array.from(event.dataTransfer?.files ?? [])
    if (!files.length) return
    event.preventDefault()
    dragging = false
    stageFiles(files)
  }

  function findCommand(text: string) {
    const match = /^\/(\S+)(?:\s+([\s\S]*))?$/.exec(text.trim())
    if (!match) return null
    const entry = plugins.chatCommands.find(item => item.token.toLowerCase() === match[1].toLowerCase())
    return entry ? { entry, args: (match[2] ?? '').trim() } : null
  }

  /** Sends the message, running a plugin chat command first when the message names one. */
  async function send(steer = false) {
    const destination = threadId
    const activeRun = run?.id ?? ''
    const thread = conversation
    if (!thread || busy) return
    const command = findCommand(thread.text)
    if (command) {
      thread.pending = true
      thread.error = ''
      let output: string | null
      try {
        output = await plugins.runChatCommand(command.entry, command.args)
      } catch (cause) {
        thread.error = '/' + command.entry.token + ': ' + errorMessage(cause)
        return
      } finally {
        thread.pending = false
      }
      thread.text = output ?? ''
      if (output === null || !output.trim()) return
    }
    if (destination === threadId && thread === conversation) await dispatch(steer, activeRun)
  }

  async function pickProvider(entry: ContextProviderEntry) {
    const thread = conversation
    if (!thread || contextBusy) return
    const query = mentionQuery ?? ''
    // The typed mention becomes the chip.
    if (mentionQuery !== null) thread.text = thread.text.replace(/@[^@\n]*$/, '')
    contextMenu = false
    contextBusy = true
    thread.error = ''
    try {
      const text = (await plugins.provideContext(entry, query)).trim()
      if (text) thread.contexts = [...(thread.contexts ?? []), { id: ++chipId, label: entry.label, text }]
      else thread.error = entry.label + ' returned no context.'
    } catch (cause) {
      thread.error = entry.label + ': ' + errorMessage(cause)
    } finally {
      contextBusy = false
      void focusComposer()
    }
  }

  function pickSuggestion(index: number) {
    const item = suggestions[index]
    const thread = conversation
    if (!item || !thread) return
    suggestion = 0
    if (item.kind === 'vault') {
      if (mentionQuery !== null) thread.text = thread.text.replace(/@[^@\n]*$/, '')
      contextMenu = false
      thread.contexts = [...(thread.contexts ?? []), { id: ++chipId, label: item.entry.label, text: item.entry.text }]
      void focusComposer()
      return
    }
    if (item.kind === 'context') return void pickProvider(item.entry)
    thread.text = '/' + item.entry.token + ' '
    void focusComposer()
  }

  async function dispatch(steer: boolean, activeRun: string) {
    const draft = conversation
    const storageKey = key
    const originalThread = threadId
    const target = scope
    // Capture the choice with the turn. The visible file can change while a save is in flight.
    const focusedFile = fileFocused ? openFileTitle : ''
    const isBrowserScope = scopeKind === 'browser' && !!target.documentId
    // Chat is project-scoped: switching documents within the same project must
    // never block sending a message (for example telling the agent to stop).
    const stillCurrent = () => key === storageKey
    if (!draft || busy) return
    if (!draft.text.trim() && !draft.files.length && !draft.contexts?.length) return
    draft.pending = true
    draft.error = ''
    try {
      if (!assistant.harnesses) await assistant.detect()
      const harness = assistant.defaultProvider
      if (!harness) {
        if (key === storageKey && open) onsetup()
        return
      }
      if (!stillCurrent()) return
      if (isBrowserScope) {
        if (browserStore.activeFile?.id === target.documentId) {
          await browserStore.flushActiveFileSave()
        }
        if (!stillCurrent()) return
      } else if (target.documentId && editor.dirty && !await editor.flush()) {
        draft.error = editor.error || 'Save the document before starting a chat turn.'
        return
      }
      // A vault chat can still write the open document: save clean pending edits first.
      if (!target.documentId) {
        if (browserFeature.enabled && browserFeature.workspaceTabOpen && browserStore.activeFile) {
          await browserStore.flushActiveFileSave()
          if (!stillCurrent()) return
        } else if (editor.draft && editor.dirty) {
          await editor.flush()
          if (!stillCurrent()) return
        }
      }
      if (!skillsManager.loaded) await skillsManager.refresh()
      if (!stillCurrent() || threadId !== originalThread || chatThreads.starting[threadId]) return
      const text = draft.text.trim()
      const contexts = $state.snapshot(draft.contexts ?? [])
      if (focusedFile) {
        contexts.unshift({
          id: ++chipId, label: focusedFile,
          text: 'Focus this request on the open file ' + JSON.stringify({ documentId: target.documentId }) + '.',
        })
      }
      const files = $state.snapshot(draft.files)
      const model = assistant.selectedModel(harness)
      const effort = modelPicker.effortFor(harness, model)
      const chosen = chatThreads.settings(target)
      // The first message of a new chat creates its stored draft.
      const stored = await chatThreads.ensureThread(target, { harness, model, effort })
      if (!stillCurrent() || stored.id !== chatThreads.activeThread(target)?.id) return
      const item = {
        id: crypto.randomUUID(), createdAt: Date.now(), text, contexts, attachments: files,
        scope: { ...target }, harness, model, effort, subagentsEnabled: chosen.subagentsEnabled,
        ...(skillsManager.loaded
          ? skillsRequest(chosen.skillMode, chosen.skills, skillsManager.available)
          : chosen.skillMode === 'auto'
            ? { skillMode: 'auto', skillNames: null }
            : { skillMode: 'manual', skillNames: Array.isArray(chosen.skills) ? chosen.skills : [] }),
      }
      const currentLiveId = (() => {
        const id = chatThreads.runs[stored.id] ?? ''
        const live = id ? assistant.runs[id] : undefined
        return live && !live.settled ? id : ''
      })()
      // A stop or failure while saving the document must never turn Queue into Send.
      if (activeRun && !steer) {
        chatThreads.enqueue(stored.id, item)
        if (!currentLiveId) chatThreads.queuePaused[stored.id] = true
      } else if (activeRun !== currentLiveId) {
        draft.error = 'The active turn changed. Try again.'
        return
      } else await chatThreads.sendMessage(stored.id, item, steer)
      draft.text = ''
      draft.files = []
      draft.contexts = []
      if (key === storageKey) follow = true
      if (typeof document !== 'undefined' && document.activeElement === document.body) {
        void focusComposer()
      }
    } catch (cause) {
      draft.error = errorMessage(cause)
    } finally {
      draft.pending = false
    }
  }

  function measureThought(index: number, seconds: number) {
    if (runId) chatThreads.measure(runId, index, seconds)
  }

  function composerKey(event: KeyboardEvent) {
    if (suggestions.length && !event.isComposing) {
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault()
        suggestion = (currentSuggestion + (event.key === 'ArrowDown' ? 1 : -1) + suggestions.length) % suggestions.length
        return
      }
      if (event.key === 'Tab' || (event.key === 'Enter' && !event.shiftKey)) {
        event.preventDefault()
        if (!event.repeat) pickSuggestion(currentSuggestion)
        return
      }
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        contextMenu = false
        suggestionsClosed = conversation?.text ?? ''
        return
      }
    }
    if (event.key !== 'Enter' || event.shiftKey || event.isComposing) return
    event.preventDefault()
    if (!event.repeat) void send(!!run && (event.metaKey || event.ctrlKey))
  }

  function windowKeydown(event: KeyboardEvent) {
    if (!open || inspecting || event.isComposing || event.altKey || event.shiftKey) return
    if ((event.metaKey || event.ctrlKey) && event.key === '/') {
      event.preventDefault()
      if (!event.repeat) modelPickerRef?.toggle()
    }
  }

  function relative(at: number | undefined, current: number): string {
    if (!at) return ''
    const seconds = Math.max(0, Math.round((current - at) / 1000))
    if (seconds < 45) return 'Just now'
    const minutes = Math.round(seconds / 60)
    if (minutes < 60) return `${minutes}m ago`
    const hours = Math.round(minutes / 60)
    if (hours < 24) return `${hours}h ago`
    const days = Math.round(hours / 24)
    if (days < 7) return `${days}d ago`
    return new Date(at).toLocaleDateString('en', { month: 'short', day: 'numeric' })
  }

  function fullTime(at: number | undefined) {
    return at ? new Date(at).toLocaleString('en', { dateStyle: 'medium', timeStyle: 'short' }) : undefined
  }
</script>

<svelte:window bind:innerWidth={viewportWidth} onkeydown={windowKeydown} />

<section id={embedded ? undefined : 'bottom-chat'} class="bottom-chat" class:embedded class:resizing class:stacked={!embedded && isStacked} aria-label={open && !isStacked ? 'AI Chat' : panelTitle || 'Sidebar'} hidden={!sidebarOpen}
  style:--chat-width={embedded ? undefined : width + 'px'}>
  {#if !embedded && !isStacked}<PanelFrame />{/if}
  {#if !embedded}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (A movable ARIA separator takes focus and arrow keys.) -->
  <div class="resize" role="separator" tabindex="0" aria-label="Sidebar width" aria-orientation="vertical"
    title="Drag to resize sidebar"
    aria-valuemin={minWidth} aria-valuemax={maxWidth} aria-valuenow={width}
    onkeydown={resizeKey} onpointerdown={beginResize} onpointermove={moveResize}
    onpointerup={endResize} onpointercancel={endResize} onlostpointercapture={endResize}></div>
  {/if}
  {#if isStacked}
    {#each stackedPanels as item (item.id)}
      {@const selfHeader = item.id === 'browser' || isFilePanelId(item.id)}
      <div
        class="right-stack-pane"
        class:not-first={item.index > 0}
        class:self-header={selfHeader}
        data-right-panel
        data-right-pane={item.id}
        style:order={item.index * 2}
        style:flex={`${item.ratio} 1 0`}
      >
        <PanelFrame />
        {#if selfHeader}
          <div class="panel-self">{@render renderPanel?.(item.id)}</div>
        {:else}
          <!-- svelte-ignore a11y_no_static_element_interactions (Draggable chrome header; keyboard users use PanelLayoutMenu.) -->
          <header
            class="chat-header"
            class:draggable={!!ondragstart}
            draggable={!!ondragstart}
            ondragstart={event => ondragstart?.(item.id, event)}
            {ondragend}
          >
            {#if item.id === 'files' && panelHeading}
              {@render panelHeading()}
            {:else}
              <div class="heading">
                {#if item.icon}{@const Icon = item.icon}<Icon size={14} strokeWidth={1.9} />{/if}
                <h2 dir="auto">{item.title}</h2>
              </div>
              <div class="header-actions">
                {#if item.layoutOptions?.length && item.onlayoutaction}
                  <PanelLayoutMenu label="Panel layout" options={item.layoutOptions} onselect={item.onlayoutaction} />
                {/if}
                <IconButton size="sm" title={'Close ' + item.title} label={'Close ' + item.title} onclick={item.onclose}>
                  <X size={16} strokeWidth={1.9} aria-hidden="true" />
                </IconButton>
              </div>
            {/if}
          </header>
          <div class="panel-body" class:projects={item.id === 'files'}>{@render renderPanel?.(item.id)}</div>
        {/if}
      </div>
    {/each}
    {#if rightOrder && rightRatios && onsplitresize && onsplitreset}
      {#each rightOrder.slice(0, -1) as _, dividerIndex (dividerIndex)}
        <RowSplitter
          label="Resize stacked right panels"
          ratio={rightRatios[dividerIndex] ?? 0.5}
          pairSum={(rightRatios[dividerIndex] ?? 0.5) + (rightRatios[dividerIndex + 1] ?? 0.5)}
          order={dividerIndex * 2 + 1}
          onresize={(nextFirst, persist) => onsplitresize(dividerIndex, nextFirst, persist)}
          onreset={onsplitreset}
        />
      {/each}
    {/if}
  {:else if panel && !open}
    {@const selfHeader = singleRightId === 'browser' || isFilePanelId(singleRightId)}
    <div class="panel-view" class:self-header={selfHeader} data-right-panel data-right-pane={singleRightId}>
      {#if selfHeader}
        <div class="panel-self">{@render panel()}</div>
      {:else}
        <!-- svelte-ignore a11y_no_static_element_interactions (Draggable chrome header; keyboard users use PanelLayoutMenu.) -->
        <header
          class="chat-header"
          class:draggable={!!ondragstart && !!singleRightId}
          draggable={!!ondragstart && !!singleRightId}
          ondragstart={event => { if (singleRightId) ondragstart?.(singleRightId, event) }}
          {ondragend}
        >
          {#if panelHeading}
            {@render panelHeading()}
          {:else}
            <div class="heading">
              {#if panelIcon}{@const Icon = panelIcon}<Icon size={14} strokeWidth={1.9} />{/if}
              <h2 dir="auto">{panelTitle}</h2>
            </div>
            <div class="header-actions">
              {#if panelLayoutOptions?.length && onpanellayoutaction}
                <PanelLayoutMenu label="Panel layout" options={panelLayoutOptions} onselect={onpanellayoutaction} />
              {/if}
              <IconButton size="sm" title="Close sidebar" label="Close sidebar" onclick={onpanelclose}>
                <X size={16} strokeWidth={1.9} aria-hidden="true" />
              </IconButton>
            </div>
          {/if}
        </header>
        <div class="panel-body" class:projects={!!panelHeading}>{@render panel()}</div>
      {/if}
    </div>
  {/if}
  <!-- Chat stays mounted while a panel shows, keeping turns, streams and drafts alive. -->
  <div
    class="chat-pane-wrapper"
    class:stacked-pane={isStacked}
    class:not-first={isStacked && chatIndex > 0}
    data-right-pane="chat"
    style:order={isStacked && chatIndex >= 0 ? chatIndex * 2 : undefined}
    style:flex={isStacked && chatIndex >= 0 ? `${chatRatio} 1 0` : undefined}
    hidden={isStacked && chatIndex < 0}
  >
  {#if isStacked && chatIndex >= 0}<PanelFrame />{/if}
  <div class="chat-view" data-chat-pane hidden={!open} inert={!open}>
  {#if inspected}
    <SubagentInspector task={inspected} parentTitle={thread?.title?.trim() || 'New chat'} {delegation} onback={closeInspector} />
  {:else if child}
    <header class="chat-header" data-subagent-thread>
      <Button variant="ghost" onclick={closeInspector} aria-label="Back to main chat"
        {@attach focusBack} onkeydown={event => { if (event.key === 'Escape') { event.stopPropagation(); void closeInspector() } }}>
        <ArrowLeft size={16} />Back
      </Button>
      <strong>Sub-agent</strong>
    </header>
    <div class="pending-child">
      <strong dir="auto">{child.title}</strong>
      <p dir="auto">{scopeState?.error || (child.parentThreadId && !chatThreads.subagents[child.parentThreadId] ? 'Loading task…' : 'Task details unavailable.')}</p>
    </div>
  {/if}
  <div class="chat-view" hidden={inspecting} inert={inspecting}>
  <!-- svelte-ignore a11y_no_static_element_interactions (Draggable chrome header; keyboard users use PanelLayoutMenu.) -->
  <header
    class="chat-header"
    class:draggable={!!ondragstart && !detached}
    class:detached
    class:mac-inset={detached && macTrafficLights}
    draggable={!!ondragstart && !detached}
    ondragstart={event => ondragstart?.('chat', event)}
    {ondragend}
  >
    <div class="heading">
      <h2>Chat</h2>
    </div>
    <div class="header-actions">
      {#if detached && ondockback}
        <Button variant="ghost" size="sm" class="dock-back-btn" aria-label="Dock back to main window" title="Dock back to main window" onclick={ondockback}>
          <Minimize2 size={13} strokeWidth={1.85} aria-hidden="true" />
          <span>Dock back</span>
        </Button>
      {:else if chatLayoutOptions?.length && onchatlayoutaction}
        <PanelLayoutMenu label="Chat panel layout" options={chatLayoutOptions} onselect={onchatlayoutaction} />
      {/if}
      <IconButton size="sm" title={editingHistory ? 'Close history editor' : 'Edit conversation history'}
        label={editingHistory ? 'Close history editor' : 'Edit conversation history'} aria-pressed={editingHistory}
        disabled={!!run || !!chatThreads.starting[threadId] || !!conversation?.pending || loadingChat}
        onclick={toggleHistoryEdit}>
        <PenLine size={15} strokeWidth={1.9} aria-hidden="true" />
      </IconButton>
      <IconButton size="sm" title="Chat history" label="Chat history" aria-haspopup="dialog"
        onpointerenter={() => void chatHistoryModal.load()} onfocus={() => void chatHistoryModal.load()}
        onclick={() => { historyOpen = true }}>
        <History size={16} strokeWidth={1.9} aria-hidden="true" />
      </IconButton>
      <IconButton size="sm" title="New chat" label="New chat"
        disabled={!!conversation?.pending || !!conversation?.staging || (!isUnlinked && !threadId && !entries.length)}
        onclick={newChat}>
        <MessageSquarePlus size={16} strokeWidth={1.9} aria-hidden="true" />
      </IconButton>
      {#if !detached}
        <IconButton size="sm" title="Close chat" label="Close chat" onclick={onclose}>
          <X size={16} strokeWidth={1.9} aria-hidden="true" />
        </IconButton>
      {/if}
    </div>
  </header>

  <!-- svelte-ignore a11y_no_noninteractive_tabindex (Keep the scrollable timeline keyboard reachable in WebKit.) -->
  <div class="timeline" bind:this={timeline} role="log" aria-label="Conversation" aria-live="off" tabindex="0"
    onscroll={() => { if (timeline) follow = timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight < 48 }}>
    {#if editingHistory}
      <HistoryEditor initial={editableInitial} saving={savingHistory} error={historyEditError}
        onsave={saveHistoryEdit} oncancel={() => { editingHistory = false; historyEditError = '' }} />
    {:else}
    <div class="thread">
      {#if !entries.length && !shownRun}
        {#if loadingChat}
          <div class="empty"><span>Loading chat…</span></div>
        {:else}
          <div class="empty">
            <Sparkles size={18} strokeWidth={1.7} aria-hidden="true" />
            <p>{isUnlinked ? 'Unlinked chat' : question}</p>
            {#if isUnlinked}
              <span>Can work across folders. Folder-linked chats are recommended.</span>
            {:else if fileFocused}
              <span>Messages will focus on <bdi dir="auto">{openFileTitle}</bdi>.</span>
            {:else if scope.documentId}
              <span>The open file is included as context for each message.</span>
            {:else if scope.projectId}
              <span>You can start chatting without opening a file.</span>
            {/if}
          </div>
        {/if}
      {/if}
      {#if threadMessages?.nextCursor}
        <Button variant="ghost" size="sm" class="earlier" title="Show older messages of this chat"
          disabled={threadMessages.loadingOlder} onclick={() => void loadEarlier()}>Load earlier</Button>
      {/if}
      {#each entries as message (message.id)}
        {#if message.role === 'user'}
          <article class="message user" aria-label="You">
            {#if message.origin === 'synthetic'}
              <span class="user-crafted" title="Human-crafted historical turn">Crafted</span>
            {/if}
            <div class="bubble" title={fullTime(message.at)}>
              {#if message.files?.length}
                <div class="files">{#each message.files as file}{@render fileLabel(file)}{/each}</div>
              {/if}
              {#if message.contexts?.length}
                <div class="files">{#each message.contexts as label}<span class="file-label context-label"><AtSign size={12} /><bdi>{label}</bdi></span>{/each}</div>
              {/if}
              {#if message.text}<p class="user-text" dir="auto">{message.text}</p>{/if}
              {#if message.error}<p class="error" dir="auto">{message.error}</p>{/if}
            </div>
            {@render messageActions(message)}
          </article>
        {:else}
          {@const started = message.runId ? tasksByRun.get(message.runId) ?? [] : []}
          <article class="message assistant" aria-label="Assistant">
            {@render identity(message.harness, modelLabel(message.harness, message.model), message.at, message.origin)}
            {#if message.activity?.length || started.length}
              <RunActivity items={message.activity ?? []} live={false} subagents={started}
                durations={message.thoughts ?? (message.runId ? chatThreads.durations[message.runId] : undefined) ?? []} />
            {/if}
            {#if message.files?.length}
              <div class="files">{#each message.files as file}{@render fileLabel(file)}{/each}</div>
            {/if}
            {#if message.text}<div class="reply"><MarkdownContent text={message.text} /></div>{/if}
            {#if message.error}<p class="error" dir="auto">{message.error}</p>{/if}
            {@render messageActions(message)}
          </article>
        {/if}
      {/each}
      {#if shownRun}
        <article class="message assistant" aria-label="Assistant" aria-busy={!shownRun.settled}>
          {@render identity(thread?.harness, modelLabel(thread?.harness, thread?.model), undefined, undefined)}
          <RunActivity items={shownRun.activity} live={!shownRun.text && !shownRun.settled} subagents={tasksByRun.get(shownRun.id) ?? []}
            durations={chatThreads.durations[shownRun.id] ?? []} onmeasure={measureThought} />
          {#if liveText}<div class="reply"><MarkdownContent text={liveText} streaming={!shownRun.settled} /></div>{/if}
          {#if shownRun.connectionError || shownRun.error}<p role="alert" class="error" dir="auto">{shownRun.connectionError || shownRun.error}</p>{/if}
        </article>
      {/if}
      {#if thread?.schedule}
        {#key thread.schedule.id}<ScheduledFollowup {thread} />{/key}
      {/if}
      {#if scopeState?.error || threadMessages?.error || checkpointError}
        <p role="alert" class="error" dir="auto">{scopeState?.error || threadMessages?.error || checkpointError}</p>
      {/if}
    </div>
    {/if}
  </div>

  {#if !editingHistory}
  {#key key}
    {#if chatThreads.queues[threadId]?.length}
      {#key threadId}<QueuedMessages {threadId} />{/key}
    {/if}
    <form class="composer" class:dragging bind:clientWidth={composerWidth} onsubmit={event => { event.preventDefault(); void send() }}
      onpaste={paste} ondragover={dragOver} ondrop={drop} ondragleave={event => {
        if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) dragging = false
      }}>
      <div class="context-shelf" role="group" aria-label="Message scope">
        {#if isUnlinked}
          {#if resolvedScope.scope.projectId}
            <Button variant="plain" class="scope" data-scope-kind="unlinked"
              title={'Unlinked chat across folders. Return to ' + scopeLabel}
              aria-label={'Unlinked chat. Return to ' + scopeLabel} onclick={returnToFolder}>
              <Layers size={14} aria-hidden="true" />Unlinked
            </Button>
          {:else}
            <span class="scope" data-scope-kind="unlinked" title="Can work across folders">
              <Layers size={14} aria-hidden="true" />Unlinked
            </span>
          {/if}
        {:else}
          <Button variant="plain" class="scope" data-scope-kind="project"
            aria-pressed={!fileFocused} aria-label={'Project, ' + scopeLabel} title={'Project · ' + scopeLabel}
            onclick={() => { conversation.focusedFileId = undefined }}>
            <Folder size={14} aria-hidden="true" /><bdi dir="auto">{scopeLabel}</bdi>
          </Button>
          {#if openFileTitle}
            <Button variant="plain" class="scope" data-scope-kind="file"
              aria-pressed={fileFocused} aria-label={'Current file, ' + openFileTitle} title={'Current file · ' + openFileTitle}
              onclick={() => { conversation.focusedFileId = scope.documentId }}>
              <FileText size={14} aria-hidden="true" /><bdi dir="auto">{openFileTitle}</bdi>
            </Button>
          {/if}
        {/if}
      </div>
      <VoiceBar oninsert={insertRecovery} />
      <div class="composer-body">
        {#if conversation.files.length}
          <div class="files">
            {#each conversation.files as file, index (file.path)}
              <div class="file-chip">
                {@render fileLabel(file)}
                <IconButton label={'Remove ' + file.name} title="Remove attachment"
                  disabled={conversation.pending} onclick={() => conversation.files.splice(index, 1)}><X size={12} /></IconButton>
              </div>
            {/each}
          </div>
        {/if}
        {#if conversation.contexts?.length}
          <div class="files">
            {#each conversation.contexts as chip (chip.id)}
              <div class="file-chip" title={chip.text.slice(0, 400)}>
                <span class="file-label"><AtSign size={13} /><bdi dir="auto">{chip.label}</bdi></span>
                <IconButton label={'Remove ' + chip.label} title="Remove context"
                  disabled={conversation.pending} onclick={() => { conversation.contexts = conversation.contexts?.filter(item => item.id !== chip.id) }}><X size={12} /></IconButton>
              </div>
            {/each}
          </div>
        {/if}
        {#if suggestions.length}
          <div class="suggestions" bind:this={suggestionsEl} role="listbox" aria-label={suggestions[0].kind === 'command' ? 'Chat commands' : 'Context'} lang="en" dir="ltr">
            {#each suggestions as item, index (item.entry.key)}
              <Button variant="plain" class="suggestion" role="option" aria-selected={index === currentSuggestion} tabindex={-1}
                onpointermove={() => { suggestion = index }} onmousedown={event => event.preventDefault()}
                onclick={() => pickSuggestion(index)}>
                {#if item.kind === 'command'}
                  <span class="token">/{item.entry.token}</span>
                  <span class="hint" dir="auto">{item.entry.description || item.entry.name}</span>
                {:else}
                  <AtSign size={13} aria-hidden="true" />
                  <span class="token" dir="auto">{item.entry.label}</span>
                  <span class="hint" dir="auto">{item.entry.description}</span>
                {/if}
              </Button>
            {/each}
          </div>
        {/if}
        <div class="grow">
          <div aria-hidden="true">{conversation.text + '\u200b'}</div>
          <Textarea data-chat-prompt bind:ref={prompt} bind:value={conversation.text} rows={1} dir="auto"
            aria-label="Chat message" {placeholder}
            onkeydown={composerKey} oninput={() => { suggestion = 0 }} readonly={conversation.pending} />
        </div>
        {#if conversation.error}<p class="error" role="alert" dir="auto">{conversation.error}</p>{/if}
      </div>
      <div class="composer-actions">
        <div class="composer-tools">
          <IconButton size="sm" class="attach" label="Attach files" title="Attach files, PDFs or screenshots"
            disabled={busy} onclick={pickFiles}>
            <Paperclip size={16} strokeWidth={1.9} aria-hidden="true" />
          </IconButton>
          {#if plugins.contextProviders.length || studio.documents.length || studio.folders.length}
            <IconButton size="sm" class="attach" bind:ref={contextTrigger} label="Add context" title="Add document, folder or plugin context (@)"
              aria-pressed={contextMenu} disabled={contextBusy || conversation.pending}
              onclick={() => { contextMenu = !contextMenu; suggestion = 0; void focusComposer() }}>
              <AtSign size={16} strokeWidth={1.9} aria-hidden="true" />
            </IconButton>
          {/if}
          <div class="model-slot" bind:clientWidth={modelWidth} class:tight={modelWidth < 245} class:small={modelWidth < 175} class:compact-model={modelWidth < 100} class:icon-model={modelWidth < 57}>
            <ModelPicker bind:this={modelPickerRef} running={run?.remote ? thread : undefined} disabled={conversation.pending || !!run} {onsetup} />
          </div>
          {#if compactComposer}
            <IconButton size="sm" class="options-trigger" label="Chat options" aria-haspopup="dialog"
              title={optionsTitle} disabled={conversation.pending || !!run}
              onpointerenter={() => void chatOptionsModal.load()} onfocus={() => void chatOptionsModal.load()}
              onclick={() => { optionsOpen = true }}>
              <SlidersHorizontal size={15} strokeWidth={1.8} aria-hidden="true" />
            </IconButton>
          {:else}
            <SkillsManager mode={settings.skillMode} selection={settings.skills} disabled={conversation.pending || !!run}
              onchange={next => setSkills(next)} onmodechange={next => setSkillMode(next)} />
            <SubagentToggle enabled={settings.subagentsEnabled} disabled={conversation.pending || !!run} onchange={setSubagents} />
          {/if}
        </div>
        <div class="composer-end">
          {#if voice.available}
            {@const listening = voice.phase === 'listening'}
            {@const micLabel = listening ? 'Stop and transcribe' : voice.active ? 'Cancel dictation' : 'Dictate chat message'}
            <div class="voice-controls" class:active={voice.active}>
              <Button variant="plain" class="voice-btn" aria-label={micLabel}
                title={voice.active ? micLabel : 'Dictate with ' + voice.activeProvider?.name + ' (⌘⇧M / Ctrl+Shift+M)'}
                disabled={!voice.active && (voiceBusy || !!voice.recovery)}
                onpointerdown={event => event.preventDefault()} onclick={() => runVoiceCommand('toggle')}>
                {#if listening}
                  <Square size={11} fill="currentColor" aria-hidden="true" />
                {:else if voice.active}
                  <X size={14} aria-hidden="true" />
                {:else}
                  <Mic size={15} strokeWidth={1.9} aria-hidden="true" />
                {/if}
              </Button>
              <VoicePicker bind:this={voicePicker} />
            </div>
          {/if}
          {#if run && ready}
            <Button type="submit" variant="plain" class="send ready" title="Queue message (Enter)" aria-label="Queue message"
              onpointerdown={event => event.preventDefault()} disabled={busy}><ListPlus size={17} /></Button>
            <Button variant="plain" class="send" title="Steer now — interrupt and send (Cmd/Ctrl+Enter)" aria-label="Steer now"
              onpointerdown={event => event.preventDefault()} disabled={busy || run.stopRequested} onclick={() => void send(true)}><Zap size={15} /></Button>
          {/if}
          {#if run}
            <Button variant="plain" class="send stop" aria-label="Stop" title="Stop response" disabled={run.stopRequested || chatThreads.starting[threadId]}
              onpointerdown={event => event.preventDefault()} onclick={() => void assistant.stop(run.id)}><Square size={12} fill="currentColor" aria-hidden="true" /></Button>
          {:else}
            <Button variant="plain" class={['send', { ready }]} type="submit" aria-label="Send" title="Send (Enter)"
              onpointerdown={event => event.preventDefault()} disabled={busy || !ready}>
              <ArrowUp size={17} strokeWidth={2.4} aria-hidden="true" />
            </Button>
          {/if}
        </div>
      </div>
    </form>
  {/key}
  {/if}
  </div>
  </div>
  </div>
</section>

{#if historyOpen && chatHistoryModal.component}
  {@const ChatHistory = chatHistoryModal.component}
  <ChatHistory projectId={resolvedScope.scope.projectId} activeThreadId={threadId} unlinked={isUnlinked} onclose={() => { historyOpen = false }}
    onopen={openThread} onnew={newChat} onnewunlinked={newUnlinkedChat} />
{/if}

{#if optionsOpen && chatOptionsModal.component}
  {@const ChatOptionsModal = chatOptionsModal.component}
  <ChatOptionsModal
    mode={settings.skillMode}
    selection={settings.skills}
    subagentsEnabled={settings.subagentsEnabled}
    showSubagents={true}
    disabled={conversation?.pending || !!run}
    onskillschange={setSkills}
    onskillmodechange={setSkillMode}
    onsubagentschange={setSubagents}
    onclose={() => { optionsOpen = false }}
  />
{/if}

{#snippet identity(harness: HarnessId | undefined, model: string | undefined, at: number | undefined, origin: string | undefined)}
  {@const label = model || (harness ? providers.find(item => item.id === harness)?.label : '') || 'Assistant'}
  <div class="identity">
    <span class="avatar" aria-hidden="true">
      {#if harness}<ProviderIcon provider={harness} size={16} />{:else}<Sparkles size={14} strokeWidth={1.9} />{/if}
    </span>
    <span class="model" dir="auto">{label}</span>
    {#if at}<time datetime={new Date(at).toISOString()} title={fullTime(at)}>{relative(at, now)}</time>{/if}
    {#if origin === 'scheduled'}<span class="woke">Scheduled</span>
    {:else if origin === 'wake'}<span class="woke" title="Edzet continued this chat when its sub-agents finished">After sub-agents</span>
    {:else if origin === 'synthetic'}<span class="woke" title="Human-crafted historical turn">Crafted</span>{/if}
  </div>
{/snippet}

{#snippet messageActions(message: ChatEntry)}
  {@const actions = message.text ? plugins.messageActions.filter(action => {
    // A message action's `when` reads the message, not the app visibility context.
    try { return !action.when || action.when({ role: message.role, text: message.text }) } catch { return false }
  }) : []}
  {@const checkpoint = message.role === 'assistant' && message.runId ? runCheckpoints.get(message.runId) : undefined}
  {#if actions.length || checkpoint}
    <div class="message-actions" lang="en" dir="ltr">
      {#if checkpoint}
        <Button variant="ghost" size="sm" class="checkpoint-chip" title="Inspect changes made in this turn"
          onclick={() => openTurnDiff(message, checkpoint)}>
          <GitCompareArrows size={12} strokeWidth={1.85} aria-hidden="true" />View changes
        </Button>
        <Button variant="ghost" size="sm" class="checkpoint-chip" title="Revert document to before this turn"
          disabled={!!revertingRunId || editor.locked || studio.switching}
          onclick={() => void revertTurn(checkpoint)}>
          <RotateCcw size={12} strokeWidth={1.85} aria-hidden="true" />{revertingRunId === checkpoint.runId ? 'Reverting…' : 'Revert'}
        </Button>
      {/if}
      {#each actions as action (action.key)}
        {@const Glyph = resolvePluginIcon(action.icon)}
        <Button variant="ghost" size="sm" title={action.label}
          onclick={() => plugins.runMessageAction(action, { role: message.role, text: message.text })}>
          <Glyph size={13} strokeWidth={1.9} aria-hidden="true" />{action.label.split(/\s+/).slice(0, 3).join(' ')}
        </Button>
      {/each}
    </div>
  {/if}
{/snippet}

{#snippet fileLabel(file: FileLabel)}
  <span class="file-label" title={file.name}>
    {#if file.kind === 'image'}<ImageIcon size={13} />{:else}<FileText size={13} />{/if}
    <bdi>{file.name}</bdi>
  </span>
{/snippet}

<style>
  .suggestions { display: flex; flex: none; flex-direction: column; gap: var(--ui-row-gap); max-block-size: min(220px, 26vh); overflow: auto; padding: 4px; border-radius: var(--r-control);
    background: var(--surface); box-shadow: var(--raise-edge); }
  .suggestions :global(.suggestion) { display: flex; flex: none; justify-content: flex-start; align-items: center; gap: 8px; min-inline-size: 0; padding: 5px 8px; border-radius: var(--r-chip);
    background: none; text-align: start; font-size: var(--fs-13); }
  .suggestions :global(.suggestion:hover) { background: var(--hover); }
  .suggestions :global(.suggestion[aria-selected='true']) { background: var(--selection); }
  .suggestions :global(.suggestion .token) { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; font-weight: 600; white-space: nowrap; }
  .suggestions :global(.suggestion .hint) { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); }
  .message-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-block-start: 4px; }
  .message.user .message-actions { justify-content: flex-end; }
  .message-actions :global(button) { display: inline-flex; align-items: center; gap: 5px; font-size: var(--fs-12); }
  .message-actions :global(.checkpoint-chip) {
    min-block-size: 24px;
    padding: 0 8px;
    border-radius: var(--r-chip);
    background: var(--surface);
    box-shadow: var(--raise-edge);
    color: var(--muted);
    font-weight: 500;
  }
  .message-actions :global(.checkpoint-chip:hover:not(:disabled)) {
    background: var(--hover);
    color: var(--ink);
  }
  .bottom-chat {
    --column: 720px;
    position: relative;
    inline-size: var(--chat-width);
    min-inline-size: 0;
    max-inline-size: min(100%, 100vw);
    block-size: 100%;
    min-block-size: 0;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: var(--h-workspace-header) minmax(0, 1fr) auto;
    padding-block-end: 12px;
    background: var(--chrome);
  }
  .bottom-chat.embedded {
    container-type: inline-size;
    inline-size: 100%;
    max-inline-size: none;
  }
  .bottom-chat.stacked {
    display: flex;
    flex-direction: column;
    padding-block-end: 0;
    overflow-y: auto;
  }
  .bottom-chat[hidden] { display: none; }
  .pending-child { padding: 16px; overflow-wrap: anywhere; }
  .pending-child p { color: var(--muted); }
  .chat-pane-wrapper { display: contents; }
  .chat-pane-wrapper[hidden] { display: none; }
  .chat-pane-wrapper.stacked-pane {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: var(--h-workspace-header) minmax(0, 1fr) auto;
    min-block-size: 206px;
    container-type: size;
    min-inline-size: 0;
    padding-block-end: 12px;
    background: var(--chrome);
    overflow: hidden;
  }
  .chat-pane-wrapper.stacked-pane.not-first,
  .right-stack-pane.not-first {
    margin-block-start: -1px;
  }
  .right-stack-pane {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: var(--h-workspace-header) minmax(0, 1fr);
    min-block-size: 120px;
    min-inline-size: 0;
    background: var(--chrome);
    overflow: hidden;
  }
  .right-stack-pane .heading :global(svg) { flex: none; color: var(--muted); }
  .right-stack-pane h2 { flex: 0 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .chat-view { display: contents; }
  .chat-view[hidden] { display: none; }
  /* A right-side panel fills the sidebar under the same 44px header. */
  .panel-view { grid-row: 1 / -1; display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: var(--h-workspace-header) minmax(0, 1fr); min-block-size: 0; min-inline-size: 0; margin-block-end: -12px; }
  .right-stack-pane.self-header,
  .panel-view.self-header {
    grid-template-rows: minmax(0, 1fr);
  }
  .panel-self {
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .panel-view .heading :global(svg) { flex: none; color: var(--muted); }
  .panel-body.projects { display: flex; flex-direction: column; padding: 0; }
  .panel-body { min-block-size: 0; overflow: auto; padding: 10px 12px; }
  .chat-header.draggable { cursor: grab; user-select: none; }
  .chat-header.draggable:active { cursor: grabbing; }
  .chat-header.detached { -webkit-app-region: drag; }
  .chat-header.detached.mac-inset { padding-inline-start: 78px; }
  .chat-header.detached :global(button) { -webkit-app-region: no-drag; }
  .header-actions :global(.dock-back-btn) {
    gap: 5px;
    padding-inline: 8px;
    font-size: var(--fs-12);
    font-weight: 500;
    color: var(--ink);
  }

  @container (max-width: 380px) {
    .chat-header.detached .header-actions :global(.dock-back-btn span) { display: none; }
  }

  /* Resize grip: a quiet 36x3 handle on a 12px hit area. */
  .resize {
    position: absolute;
    z-index: var(--z-chat);
    inset-block: 0;
    inset-inline-start: -6px;
    inline-size: 12px;
    display: grid;
    place-items: center;
    cursor: col-resize;
    touch-action: none;
  }
  .resize::after {
    content: '';
    inline-size: 3px;
    block-size: 36px;
    border-radius: var(--r-mark);
    background: var(--field-line);
    opacity: 0;
    transition: opacity 120ms var(--ease), background-color 120ms var(--ease);
  }
  .bottom-chat:hover .resize::after { opacity: .7; }
  .resize:hover::after, .resizing .resize::after { opacity: 1; background: var(--accent); }
  .resize:focus-visible { outline: none; }
  .resize:focus-visible::after { opacity: 1; background: var(--accent); }

  /* Header: opaque, 44px like the top bar beside it, title on the left, actions on the right. */
  .chat-header {
    block-size: var(--h-workspace-header);
    position: sticky;
    inset-block-start: 0;
    z-index: var(--z-sticky);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    min-inline-size: 0;
    padding-inline: 16px 8px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }
  .heading, .header-actions, .identity, .file-chip, .file-label {
    display: flex;
    align-items: center;
  }
  .heading { gap: 8px; min-inline-size: 0; }
  h2 { flex: none; margin: 0; font-size: var(--fs-control); font-weight: 600; line-height: 1.35; }
  .panel-view h2 { flex: 0 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .header-actions { flex: none; gap: 2px; }
  .header-actions :global(button) { color: var(--muted); }
  .header-actions :global(button:hover:not(:disabled)) { color: var(--ink); }
  .header-actions :global(button[aria-pressed='true']) { background: var(--selection); color: var(--accent); }
  .header-actions :global(button:last-child:not(:only-child)) { position: relative; margin-inline-start: 9px; }
  .header-actions :global(button:last-child:not(:only-child)::before) {
    content: '';
    position: absolute;
    inset-inline-start: -7px;
    inline-size: 1px;
    block-size: 16px;
    background: var(--bezel);
  }

  /* Timeline: full-width scroller, centered 720px reading column. */
  .timeline {
    min-block-size: 0;
    overflow: auto;
    overscroll-behavior: contain;
    padding-inline: 16px;
    mask-image: linear-gradient(to bottom, transparent 0, #000 16px, #000 calc(100% - 8px), transparent);
    scrollbar-width: thin;
    scrollbar-color: var(--field-line) transparent;
  }
  .timeline:focus-visible { outline-offset: -2px; }
  .thread {
    inline-size: 100%;
    max-inline-size: var(--column);
    margin-inline: auto;
    min-block-size: 100%;
    padding-block: 16px 24px;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    gap: 20px;
  }
  .thread:has(> .empty:only-child) { align-content: center; }
  .message { min-inline-size: 0; overflow-wrap: anywhere; }
  .message.user { display: flex; flex-direction: column; align-items: flex-end; gap: 3px; }
  .user-crafted {
    padding-inline-end: 4px;
    color: var(--quiet);
    font-size: var(--fs-11);
    line-height: 1.2;
  }
  .bubble {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
    min-inline-size: 0;
    max-inline-size: 80%;
    padding: 8px 14px;
    border-radius: var(--r-modal);
    border-end-end-radius: var(--r-paper);
    background: color-mix(in srgb, var(--accent-solid) 10%, var(--surface));
    box-shadow: var(--raise-edge);
    color: var(--ink);
  }
  .user-text { margin: 0; white-space: pre-wrap; font-size: calc((var(--fs-14) + var(--fs-15)) / 2); line-height: 1.55; }
  .user-text:dir(rtl) { font-family: var(--writing-font); }
  .message.assistant { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; }
  .identity { gap: 8px; min-block-size: 20px; min-inline-size: 0; color: var(--muted); font-size: var(--fs-12); }
  .avatar {
    display: inline-grid;
    place-items: center;
    flex: none;
    inline-size: 20px;
    block-size: 20px;
    color: var(--muted);
  }
  .model { min-inline-size: 0; flex: 0 1 auto; font-weight: 600; color: var(--ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .woke { flex: none; color: var(--quiet); }
  .woke::before { content: '·'; margin-inline-end: 8px; }
  .thread :global(.earlier) { justify-self: center; color: var(--muted); }
  time { flex: none; color: var(--quiet); font-variant-numeric: tabular-nums; }
  time::before { content: '·'; margin-inline-end: 8px; color: var(--quiet); }

  /* Assistant reply typography: 14.5px / 1.6 editorial body. */
  .reply { min-inline-size: 0; }
  .reply :global(.markdown-content) { font-size: calc((var(--fs-14) + var(--fs-15)) / 2); line-height: 1.6; color: var(--ink); }
  .reply :global(.markdown-content > :first-child) { margin-block-start: 0; }
  .reply :global(.markdown-content > :last-child) { margin-block-end: 0; }
  .reply :global(.markdown-content p) { margin-block: 0 .7em; }
  .reply :global(.markdown-content :is(ul, ol)) { margin-block: 0 .7em; }
  .reply :global(.markdown-content :is(h1, h2, h3, h4, h5, h6)) { margin-block: 1.1em .4em; letter-spacing: 0; }
  .reply :global(.markdown-content h1) { font-size: calc(var(--fs-normal) * 1.3); }
  .reply :global(.markdown-content h2) { font-size: calc(var(--fs-normal) * 1.18); }
  .reply :global(.markdown-content h3) { font-size: calc(var(--fs-normal) * 1.06); }
  .reply :global(.markdown-content :is(h4, h5, h6)) { font-size: var(--fs-normal); }
  .reply :global(.markdown-content :not(pre) > code) { background: var(--pill); font-size: var(--fs-code); }
  .reply :global(.markdown-content pre) { background: var(--surface); border-radius: var(--r-control); font-size: var(--fs-12-5); }

  .empty {
    display: grid;
    justify-items: center;
    gap: 4px;
    padding-block: 8px;
    color: var(--muted);
    text-align: center;
  }
  .empty :global(svg) {
    box-sizing: content-box;
    padding: 9px;
    border-radius: var(--r-card);
    background: var(--accent-tint);
    color: var(--accent);
    margin-block-end: 6px;
  }
  .empty p { margin: 0; color: var(--ink); font-size: var(--fs-control); font-weight: 500; }
  .empty span { max-inline-size: 32ch; overflow-wrap: anywhere; color: var(--muted); font-size: var(--fs-12); }

  /* Composer: one elevated 12px card with a 32px control row. */
  .composer {
    inline-size: calc(100% - 32px);
    max-inline-size: var(--column);
    max-block-size: max(112px, min(52vh, calc(100vh - 180px)));
    min-block-size: 0;
    justify-self: center;
    container-type: inline-size;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding-block: 0 8px;
    padding-inline: 12px 8px;
    border-radius: var(--r-card);
    border: 1px solid transparent;
    background: var(--elevated);
    box-shadow: var(--raise-2);
    transition: border-color 120ms var(--ease), box-shadow 120ms var(--ease);
  }
  .context-shelf {
    display: flex;
    flex: none;
    align-items: center;
    gap: 4px;
    min-inline-size: 0;
    margin-inline: -12px -8px;
    padding: 5px 7px;
    border-start-start-radius: inherit;
    border-start-end-radius: inherit;
    background: var(--surface);
    border-block-end: 1px solid var(--line);
  }
  .context-shelf :global(.scope) {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
    max-inline-size: 100%;
    block-size: 26px;
    padding-block: 0;
    padding-inline: 8px 10px;
    border: 0;
    border-radius: calc(var(--r-card) - 3px);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .context-shelf :global(.scope[data-scope-kind="project"]:not(:only-child)) {
    flex: none;
    max-inline-size: 45%;
  }
  .context-shelf :global(.scope svg) { flex: none; }
  .context-shelf bdi {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .context-shelf :global(button.scope:is(:hover, :focus-visible)) {
    background: var(--hover);
    color: var(--ink);
  }
  .context-shelf :global(.scope[aria-pressed="true"]) {
    color: var(--ink);
    background: color-mix(in srgb, var(--ai-halo) 14%, transparent);
  }
  .context-shelf :global(.scope[aria-pressed="true"] svg) { color: var(--ai-index); }
  .context-shelf :global(button.scope[aria-pressed="true"]:is(:hover, :focus-visible)) {
    background: color-mix(in srgb, var(--ai-halo) 21%, transparent);
  }
  .stacked-pane .composer { max-block-size: max(145px, 52cqh); }
  .composer-body {
    display: flex;
    flex: 0 1 auto;
    flex-direction: column;
    gap: 6px;
    min-block-size: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
  }
  .composer.dragging { border-color: var(--accent-solid); border-style: dashed; background: color-mix(in srgb, var(--selection) 60%, var(--elevated)); }
  .grow { position: relative; flex: none; min-inline-size: 0; }
  .grow div, .grow :global(textarea) {
    padding: 4px 2px 6px;
    min-block-size: max(3.25rem, 56px);
    max-block-size: min(12rem, 30vh);
    font: inherit;
    font-size: calc((var(--fs-14) + var(--fs-15)) / 2);
    line-height: 1.5;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .grow div { visibility: hidden; overflow: hidden; }
  .grow :global(textarea) {
    position: absolute;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    display: block;
    resize: none;
    border: 0;
    border-radius: 0;
    background: transparent;
  }
  .grow :global(textarea:dir(rtl)) { font-family: var(--writing-font); }
  .grow :global(textarea:hover) { border-color: transparent; }
  .grow :global(textarea:focus-visible) { outline: none; }
  .composer-actions {
    display: flex;
    flex: none;
    flex-wrap: nowrap;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    min-inline-size: 0;
    block-size: 32px;
  }
  .composer-tools {
    display: flex;
    flex: 1 1 0;
    flex-wrap: nowrap;
    min-inline-size: 0;
    align-items: center;
    justify-content: flex-start;
    gap: 6px;
  }
  /* The model's available space also changes when voice, context or skills appear.
     Keep the provider and model visible before optional detail chips. */
  .model-slot { display: flex; min-inline-size: 0; flex: 1; }
  .model-slot.tight :global(.picker-trigger:has(.quota) .trigger-effort),
  .model-slot.tight :global(.picker-trigger .trigger-fit),
  .model-slot.small :global(.picker-trigger .trigger-effort),
  .model-slot.small :global(.picker-trigger .quota) { display: none; }
  .model-slot.compact-model :global(.picker-trigger) { padding-inline: 4px; gap: 3px; }
  .model-slot.icon-model :global(.trigger-icon + .trigger-model),
  .model-slot.compact-model :global(.trigger-chevron) { display: none; }
  .model-slot.compact-model :global(.trigger-model) { font-size: var(--fs-12); }
  @container (max-inline-size: 260px) {
    .composer-tools :global(.attach.sm.icon) { inline-size: 24px; }
  }
  @container (max-inline-size: 290px) {
    .composer-tools, .composer-actions { gap: 3px; }
  }
  .composer-tools :global(.attach) { flex: none; margin-inline-start: -4px; color: var(--muted); }
  .composer-tools :global(.attach:hover:not(:disabled)) { color: var(--ink); }
  .composer-tools :global(.options-trigger) { flex: none; color: var(--muted); }
  .composer-tools :global(.options-trigger:hover:not(:disabled)) { color: var(--ink); }
  .composer-end { display: inline-flex; flex: none; align-items: center; gap: 4px; }
  .voice-controls {
    display: inline-flex;
    align-items: center;
    flex: none;
    block-size: 28px;
    border-radius: var(--r-full);
    background: var(--surface);
    border: 1px solid var(--line);
    color: var(--ink);
  }
  .voice-controls.active { background: var(--selection); color: var(--accent); }
  .voice-controls :global(.voice-btn), .voice-controls :global(.voice-picker-trigger) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-block-size: 0;
    block-size: 26px;
    inline-size: 28px;
    border-radius: var(--r-full) 0 0 var(--r-full);
    padding-block: 0; padding-inline: 2px 0;
    color: inherit;
    background: transparent;
  }
  .voice-controls :global(.voice-picker-trigger) {
    inline-size: 21px;
    border-radius: 0 var(--r-full) var(--r-full) 0;
    padding-block: 0; padding-inline: 0 3px;
    color: var(--muted);
  }
  .voice-controls :global(.voice-btn:is(:hover:enabled, :focus-visible)), .voice-controls :global(.voice-picker-trigger:is(:hover, :focus-visible, [aria-expanded="true"])) {
    background: var(--hover);
    color: var(--accent);
  }
  .composer-end :global(.send) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    align-self: center;
    inline-size: 32px;
    block-size: 32px;
    min-block-size: 0;
    padding: 0;
    border-radius: var(--r-circle);
    background: var(--surface);
    color: var(--quiet);
  }
  @container (max-inline-size: 325px) {
    .composer-actions:has(:global(.stop)):has(:global(.ready)) .composer-end { gap: 2px; }
    .composer-actions:has(:global(.stop)):has(:global(.ready)) :global(.send) { inline-size: 26px; block-size: 26px; align-self: center; min-inline-size: 0; padding: 0; }
  }
  .composer-end :global(.send:disabled) { background: var(--surface); color: var(--quiet); }
  .composer-end :global(.send.ready:not(:disabled)) {
    background: var(--accent-solid);
    color: var(--on-accent);
    box-shadow: var(--raise-1), var(--ui-primary-shadow);
  }
  .composer-end :global(.send.ready:hover:not(:disabled)) { background: color-mix(in srgb, var(--accent-solid) 90%, var(--shade)); }
  .composer-end :global(.send.stop) { background: var(--ink); color: var(--paper); }
  .composer-end :global(.send.stop:hover:not(:disabled)) { background: color-mix(in srgb, var(--ink) 85%, transparent); }
  .composer-end :global(.send.stop:disabled) { background: var(--surface); color: var(--quiet); }

  .files { display: flex; flex-wrap: wrap; gap: 4px; min-inline-size: 0; }
  .composer .files { flex: none; max-block-size: 52px; overflow: auto; padding-block: 2px 4px; }
  .file-chip, .file-label { border-radius: var(--r-chip); min-inline-size: 0; }
  .file-chip { background: var(--surface); max-inline-size: 15rem; }
  .file-label { padding: 2px 6px; gap: 5px; color: var(--muted); font-size: var(--fs-12); }
  .bubble .file-label { background: color-mix(in srgb, var(--elevated) 60%, transparent); }
  .file-label bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .file-chip :global(button) { flex: none; min-block-size: 20px; inline-size: 20px; padding: 0; }
  .error { flex: none; margin: 0; font-size: var(--fs-13); }
</style>
