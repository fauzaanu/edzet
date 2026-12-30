<script lang="ts">
  import { t } from './lib/i18n.svelte'
  import type { ScriptRuntimeStatus } from '../bindings/edzet/internal/spreadsheets/models'
  import ImportNotice from './lib/components/ImportNotice.svelte'
  import { onMount, tick, untrack, type Component } from 'svelte'
  import { ArrowLeft, FolderOpen, BookMarked, BookOpen, ListTree, MessageSquare, SlidersHorizontal, ShieldAlert, X } from '@lucide/svelte'
  import { fileEditors } from './lib/plugins/fileEditors.svelte'
  import PluginFileEditorHost from './lib/components/PluginFileEditorHost.svelte'
  import { resolvePluginIcon } from './lib/plugins/icons'
  import { editorBridge } from './lib/plugins/editorBridge'
  import { canvasStatus } from './lib/canvas/canvasStatus.svelte'
  import { createItem } from './lib/api/createItem'
  import { sendToCanvas } from './lib/canvas/sendToCanvas.svelte'
  import SendToCanvasModal from './lib/canvas/SendToCanvasModal.svelte'
  import { presence, type FollowRequest } from './lib/stores/presence.svelte'
  import { Events } from './lib/core/runtime'
  import { listenRemoteModelPreferences } from './lib/remoteModelPreferences'
  import { listenRemoteSidebar } from './lib/remoteSidebar'
  import { listenRemoteNavigation } from './lib/remoteNavigation'
  import { itemKind, type ItemKind } from './lib/ai/presence'
  import BottomChat from './lib/ai/BottomChat.svelte'
  import { appearance } from './lib/appearance/index.svelte'
  import { BROWSER_COMFORT_MIN, CHAT_MIN_WIDTH, shouldOverlayChat } from './lib/ai/chatLayout'
  import { focusUnlessInChat, isFocusInChat, isTypingInChat, preserveChatFocusInContainer } from './lib/ai/chatFocus'
  import WorkingAgentIndicator from './lib/ai/WorkingAgentIndicator.svelte'
  import { chatThreads } from './lib/stores/chatThreads.svelte'
  import { assistant } from './lib/stores/assistant.svelte'
  import ContextMenu from './lib/components/ContextMenu.svelte'
  import DockPanel from './lib/components/DockPanel.svelte'
  import DocumentTree from './lib/components/DocumentTree.svelte'
  import FolderCardsHeading from './lib/components/FolderCardsHeading.svelte'
  import { exportPlatform } from './lib/api/exports'
  import Masthead, { type Panel } from './lib/components/Masthead.svelte'
  import Modal from './lib/components/Modal.svelte'
  import OutlinePanel from './lib/components/OutlinePanel.svelte'
  import EmptyCanvas from './lib/components/EmptyCanvas.svelte'
  import Status from './lib/components/Status.svelte'
  import { loadTab, saveTab } from './lib/components/toolbarTabs'
  import { HTML_DESIGN_VIEW, type HostViewProps } from './lib/htmlDesign/feature.svelte'
  import { RECORDER_COMMAND_EVENT, RECORDER_PANEL_KEY, RECORDER_TAB_KEY, RECORDER_TAB_MODE, isRecorderPanelKey, isRecorderTabKey, recorderFeature } from './lib/recorder/feature.svelte'
  import { recorderStore } from './lib/recorder/store.svelte'
  import { recordViewSwitch } from './lib/recorder/telemetry'
  import { BROWSER_COMMAND_EVENT, BROWSER_PLUGIN, BROWSER_TAB_KEY, BROWSER_TAB_MODE, browserFeature } from './lib/browser/feature.svelte'
  import { handleBrowserCommand, hasActiveAppOverlay, isBrowserPinShortcut, routeBrowserShortcut, type BrowserCommandDetail } from './lib/browser/host'
  import { browserStore } from './lib/stores/browser.svelte'
  import { contextMenu } from './lib/stores/contextMenu.svelte'
  import PluginPanel from './lib/components/PluginPanel.svelte'
  import PluginWorkspacePage from './lib/components/PluginWorkspacePage.svelte'
  import DesignRenderRequests from './lib/design/DesignRenderRequests.svelte'
  import AppearanceRequests from './lib/appearance/AppearanceRequests.svelte'
  import PluginToasts from './lib/components/PluginToasts.svelte'
  import PluginModalHost from './lib/components/PluginModalHost.svelte'
  import { voice } from './lib/voice/voiceController.svelte'
  import { coreReady } from './lib/core/capability'
  import { plugins, type DocumentViewEntry } from './lib/plugins/runtime.svelte'
  import { chat as chatService } from './lib/api/chat'
  import { hooks, pluginDocument, type PluginDocument } from './lib/plugins/core.svelte'
  import ThaanaEditor from './lib/editor/ThaanaEditor.svelte'
  import SourceEditor from './lib/editor/SourceEditor.svelte'
  import PagePreview from './lib/editor/PagePreview.svelte'
  import { normalizeDocumentDirection } from './lib/editor/direction'
  import { errorMessage } from './lib/api/errors'
  import { lazy, type Lazy } from './lib/lazy.svelte'
  import { markdownOutline, type OutlineHeading } from './lib/markdown'
  import { dhivehi } from './lib/stores/dhivehi.svelte'
  import { editor } from './lib/stores/editor.svelte'
  import { layout, minPanelWidth, type DockSide, type PanelId } from './lib/stores/layout.svelte'
  import { settings } from './lib/stores/settings.svelte'
  import { phone } from './lib/stores/phone.svelte'
  import { workspace } from './lib/api/workspace'
  import { studio } from './lib/stores/workspace.svelte'
  import { updates } from './lib/updater/updates.svelte'
  import { isPluginMode, kindInMode, modeForKind, workspaceMode, type WorkspaceMode } from './lib/stores/mode.svelte'
  import { BROWSER_WORKSPACE_MODE, isBrowserKind, lastOpened, pickForMode, rememberOpened } from './lib/modeOpen'
  import { connectAppearance, connectSchedules, connectSkills, leavesStudioView, modeChange, studioViewTitle, toggleStudioView, type SettingsSection, type StudioViewId } from './lib/studioView'

  layout.enableDictionaryRail()
  /** The rail and sidebar header label for a right-side panel. */
  function railPanel(id: PanelId) {
    return plugins.panels.find(panel => panel.dockId === id)
  }
  function railLabel(id: PanelId) {
    if (id === 'files') return 'Projects'
    if (id === 'outline') return t('outlinePanel')
    if (id === 'dictionary') return t('dhivehiDictionary')
    if (id === 'citations') return t('citationsPanel')
    return railPanel(id)?.title ?? id
  }
  function railTooltip(id: PanelId) {
    if (id === 'dictionary') return 'Radheef & Spell Check'
    if (id === 'citations') return 'Citations & Academic Integrity'
    const pluginPanel = railPanel(id)
    if (pluginPanel) {
      if (pluginPanel.tooltip) return pluginPanel.tooltip
      return pluginPanel.badgeText ? `${pluginPanel.title} — ${pluginPanel.badgeText}` : pluginPanel.title
    }
    return railLabel(id)
  }
  function railAriaLabel(id: PanelId) {
    const pluginPanel = railPanel(id)
    if (pluginPanel) return railTooltip(id)
    return railLabel(id)
  }
  function railIcon(id: PanelId) {
    if (id === 'files') return FolderOpen
    if (id === 'outline') return ListTree
    if (id === 'dictionary') return BookOpen
    if (id === 'citations') return BookMarked
    return resolvePluginIcon(railPanel(id)?.icon, 'PanelRight')
  }
  type Drop = { side: DockSide; target?: PanelId; after?: boolean; offset: number }
  let toolsExpanded = $state(false)
  const toolWidth = $derived(toolsExpanded ? 164 : 44)
  const visibleToolWidth = $derived(layout.visible('files') && !layout.isRight('files') ? toolWidth : 0)
  const railWidth = $derived(appearance.value('rail-width'))
  // Chat opens beside the workspace by default; a window too narrow for it starts with chat closed instead of covered.
  layout.rightOpen = !shouldOverlayChat(window.innerWidth,
    layout.active.filter(item => item.visible && item.side === 'left' && item.id !== 'outline')
      .reduce((width, dock) => width + dock.width, untrack(() => visibleToolWidth) + untrack(() => railWidth)))
  // Chat and right-side panels share one full-height right sidebar; chat is open while it is that sidebar's view.
  const chatOpen = $derived(layout.rightOpen && layout.rightActive === 'chat')
  // One full-canvas utility view (Plugins, Benchmark, Settings) at a time, shown in the main content area.
  let studioView = $state<StudioViewId | null>(null)
  let userNavSeq = 0
  function markUserNavigation() { userNavSeq++ }
  const toggleStudio = (id: StudioViewId) => {
    markUserNavigation()
    studioView = toggleStudioView(studioView, id)
  }
  let paletteOpen = $state(false)
  let viewError = $state('')
  let chat = $state<ReturnType<typeof BottomChat>>()
  let chatReturnFocus: HTMLElement | null = null
  let panel = $state<Panel | 'conflict' | 'mailmerge' | null>(null)
  let settingsSection = $state<SettingsSection>('appearance')
  let setupFocusHarness = $state<string>()
  let exported = $state.raw<{ path: string; filename: string } | null>(null)
  let platform = $state('')
  let workspaceSurface: HTMLDivElement
  let writingSurface = $state<HTMLElement>()
  let masthead = $state<ReturnType<typeof Masthead>>()
  let documentTools = $state(loadTab('document-tools', ['hidden', 'visible']) === 'visible')
  function toggleDocumentTools() {
    documentTools = !documentTools
    saveTab('document-tools', documentTools ? 'visible' : 'hidden')
  }
  let livePreview = $state<ReturnType<typeof ThaanaEditor>>()
  let headings = $state.raw<OutlineHeading[]>([])
  const positionKey = 'edzet.reading-positions'
  const positions = new Map<string, number>()
  let visibleDocument: string | undefined
  let dragging = $state<PanelId | null>(null)
  let drop = $state<Drop | null>(null)
  // A plugin's workspace tab or page fills the canvas in place of the open item, which stays open beneath it.
  const pluginTab = $derived(workspaceMode.pluginTab ? plugins.workspaceTabs.find(tab => tab.key === workspaceMode.current) : undefined)
  // Only left docks sit beside the canvas; right-side panels show inside the right sidebar in place of Chat.
  const leftPanels = $derived(layout.active.filter(item => item.side === 'left' && ((item.id !== 'outline' && item.id !== 'citations') || (editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas && !pluginTab))))
  let windowWidth = $state(window.innerWidth)
  const browserWorkspace = $derived(browserFeature.enabled && browserFeature.workspaceTabOpen && !studioView)
  const otherLeftWidth = $derived(leftPanels.reduce((sum, panel) =>
    sum + (panel.visible && panel.id !== 'files' ? panel.width : 0), 0))
  const docks = $derived(leftPanels.filter(item => layout.visible(item.id)).map(item => {
    if (!browserWorkspace || item.id !== 'files') return item
    return { ...item, width: Math.min(item.width, Math.max(minPanelWidth, windowWidth - railWidth - toolWidth - otherLeftWidth - 320)) }
  }))
  // Chat remains available on the rail even with all other panels hidden.
  const railPanels = $derived(layout.railPanels)
  const rightPanel = $derived(layout.rightOpen && layout.rightActive !== 'chat' ? railPanels.find(item => item.id === layout.rightActive) : undefined)
  const rightPluginPanel = $derived(rightPanel ? plugins.panels.find(panel => panel.dockId === rightPanel.id) : undefined)
  const rightToolWidth = $derived(rightPanel?.id === 'files' ? toolWidth : 0)
  const dockWidth = $derived(docks.reduce((width, dock) => width + dock.width, visibleToolWidth) + railWidth + rightToolWidth)
  // Chat floats over the workspace when the docks would leave the canvas too little room beside it.
  const chatOverlay = $derived(shouldOverlayChat(windowWidth, dockWidth))
  // Budget from preferred panels, independent of the temporary visibility overrides.
  $effect.pre(() => {
    const filesPanel = leftPanels.find(panel => panel.id === 'files')
    const preferredFilesWidth = filesPanel?.visible ? filesPanel.width : 0
    const preferredToolsWidth = preferredFilesWidth ? toolWidth : 0
    const preferredLeftWidth = otherLeftWidth + preferredFilesWidth + preferredToolsWidth
    const preserveRight = isFocusInChat() || untrack(() => layout.rightOpen && layout.rightActive !== 'chat')
    if (!browserWorkspace) {
      layout.setCompactPanels(false, shouldOverlayChat(windowWidth, preferredLeftWidth + railWidth), preserveRight)
      return
    }
    const remaining = windowWidth - railWidth - preferredLeftWidth - (layout.rightRequested ? CHAT_MIN_WIDTH : 0)
    const compactFiles = remaining < BROWSER_COMFORT_MIN
    const budgetDocks = otherLeftWidth + (compactFiles ? 0 : preferredFilesWidth + preferredToolsWidth) + railWidth
    layout.setCompactPanels(compactFiles, shouldOverlayChat(windowWidth, budgetDocks), preserveRight)
  })
  // The canvas keeps 320px where the window allows it, and never forces a scroll the docks alone would not.
  const canvasMinWidth = $derived(Math.min(320, Math.max(240, windowWidth - dockWidth)))
  // The rail sits outside the scrolling workspace.
  const workspaceMinWidth = $derived(dockWidth - railWidth - rightToolWidth + canvasMinWidth)
  const workspaceItems = $derived([
    ...docks,
    { id: 'canvas' as const },
  ])
  // AI presence on the open document: the runs holding it read-only and its glow.
  const openDocument = $derived(editor.draft?.document.id)
  const aiLocks = $derived(presence.locking(openDocument))
  const aiLocked = $derived(aiLocks.length > 0)
  const aiGlow = $derived(presence.glow(openDocument))
  // A presentation opens in the slide workspace, a spreadsheet in the grid,
  // and a canvas in the infinite board workspace instead of the writing canvas.
  const isPresentation = $derived(editor.draft?.document.kind === 'presentation')
  const isSpreadsheet = $derived(editor.draft?.document.kind === 'spreadsheet')
  const isDesign = $derived(editor.draft?.document.kind === 'design')
  const isCanvas = $derived(editor.draft?.document.kind === 'canvas')
  const textDocumentOpen = $derived(Boolean(editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas && !pluginTab))
  const thaanaEditorMounted = $derived(textDocumentOpen && (editor.view !== 'source' || aiLocked))
  const outlineHeadings = $derived.by(() => {
    if (!textDocumentOpen || !editor.draft) return []
    return thaanaEditorMounted ? headings : markdownOutline(editor.draft.document.body)
  })

  $effect(() => {
    const activeTextId = textDocumentOpen ? (openDocument ?? '') : ''
    const mounted = thaanaEditorMounted
    untrack(() => {
      dhivehi.setActiveDocument(activeTextId)
      if (!activeTextId || !mounted) dhivehi.clearDocumentIssues()
    })
  })

  let lastOutlineDocId: string | undefined
  $effect.pre(() => {
    const id = textDocumentOpen ? openDocument : undefined
    const mounted = thaanaEditorMounted
    if (id !== lastOutlineDocId || !mounted) {
      lastOutlineDocId = id
      headings = []
    }
  })

  // A plugin document view shows in place of the editor or beside it.
  const activePluginView = $derived(plugins.documentViews.find(view => view.key === plugins.activeDocumentViewId))
  const pluginDoc = $derived(editor.draft ? pluginDocument(editor.draft.document) : null)
  const replacing = $derived(!!activePluginView && activePluginView.mode === 'replace')
  // In Slides, Sheets and Canvas a view shows only when it names that mode; one that names none belongs to Docs.
  const itemView = $derived(activePluginView && (isPresentation || isSpreadsheet || isDesign || isCanvas) &&
    plugins.offeredIn(activePluginView, isPresentation ? 'presentations' : isSpreadsheet ? 'spreadsheets' : isDesign ? 'designs' : 'canvases') ? activePluginView : undefined)
  /**
   * Host-mounted document views, by view key: Edzet components that take the
   * page while a plugin's view of that key is open. Each receives
   * HostViewProps and stays mounted (hidden) while the plugin is loaded, so
   * unsaved work in it survives switching back to the editor.
   */
  const hostViews: Record<string, Lazy<Component<HostViewProps>>> = {
    [HTML_DESIGN_VIEW]: lazy(() => import('./lib/htmlDesign/HTMLDesign.svelte')),
  }
  // A host-mounted view shows in place of the plugin's own render.
  const hostEntries = $derived(plugins.documentViews.filter(view => view.key in hostViews))
  const hostView = $derived(activePluginView && activePluginView.key in hostViews ? activePluginView : undefined)
  const statusMounted = $derived(!!editor.draft && !pluginTab && !studioView)
  const canShowTools = $derived(statusMounted && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas && !hostView && !replacing)
  const toolsOpen = $derived(canShowTools && documentTools)

  /**
   * Host-mounted workspace tabs, by registry key: Edzet Svelte components that
   * render in place of a plugin's fallback workspace DOM container.
   */
  const recorderSidebarView = lazy(() => import('./lib/recorder/RecorderSidebarPanel.svelte'))
  const recorderStudioView = lazy(() => import('./lib/recorder/RecorderStudio.svelte'))
  const browserWorkspaceView = lazy(() => import('./lib/browser/BrowserWorkspace.svelte'))
  const browserSidePaneView = lazy(() => import('./lib/browser/BrowserSidePane.svelte'))
  const hostWorkspaceTabs: Record<string, Lazy<Component<{
    onswitchtosidepane?: () => void
    onopensidebar?: () => void
  }>>> = {
    [RECORDER_TAB_KEY]: recorderStudioView,
    [RECORDER_TAB_MODE]: recorderStudioView,
    [BROWSER_TAB_KEY]: browserWorkspaceView,
    [BROWSER_TAB_MODE]: browserWorkspaceView,
  }
  const hostWorkspaceTab = $derived(
    pluginTab && pluginTab.key in hostWorkspaceTabs &&
      (isRecorderTabKey(pluginTab.key) ? recorderFeature.enabled : browserFeature.enabled) ? pluginTab : undefined,
  )
  const mastheadPage = $derived(
    isRecorderTabKey(hostWorkspaceTab?.key) ? 'Recorder' : hostWorkspaceTab
      ? (browserStore.activeFileTitle || pluginTab?.title || 'Browser')
      : (pluginTab?.title ?? ''),
  )
  const showBrowserSidePane = $derived(
    browserFeature.enabled && browserStore.sidePaneOpen && !pluginTab && !studioView,
  )

  let triedBrowserOpen = $state('')

  function openRecorderStudioTab() {
    if (!recorderFeature.enabled) return
    studioView = null
    changeMode(RECORDER_TAB_MODE)
  }

  async function stopAndOpenRecorder() {
    if (await recorderStore.stopRecording()) openRecorderStudioTab()
  }

  async function onRecorderCommand(event: Event) {
    const detail = (event as CustomEvent<{ action: string; label?: string }>).detail
    switch (detail?.action) {
      case 'open-studio': openRecorderStudioTab(); break
      case 'open-panel': layout.open(RECORDER_PANEL_KEY); break
      case 'start-recording': await recorderStore.startRecording(); break
      case 'pause-recording': await recorderStore.pauseRecording(); break
      case 'resume-recording': await recorderStore.resumeRecording(); break
      case 'stop-recording': await stopAndOpenRecorder(); break
      case 'drop-marker': await recorderStore.dropManualMarker(detail.label ?? ''); break
      case 'plugin-deactivated': break
    }
  }

  const recorderEnabled = $derived(recorderFeature.enabled)
  $effect(() => {
    if (!recorderEnabled) return
    untrack(() => void recorderStore.init())
    window.addEventListener(RECORDER_COMMAND_EVENT, onRecorderCommand)
    return () => {
      window.removeEventListener(RECORDER_COMMAND_EVENT, onRecorderCommand)
      untrack(() => recorderStore.dispose())
    }
  })

  $effect(() => {
    const mode = workspaceMode.current
    recordViewSwitch(studioView ?? mode)
  })

  function openBrowserWorkspaceTab() {
    if (!browserFeature.enabled) return
    markUserNavigation()
    studioView = null
    changeMode(browserFeature.workspaceTab?.mode ?? BROWSER_TAB_MODE)
  }

  async function openBrowserFile(docId: string, { automatic = false } = {}) {
    if (automatic && !presence.followEnabled) return
    if (!automatic) markUserNavigation()
    const navSeq = userNavSeq
    if (!browserFeature.enabled) {
      await studio.selectDocument(docId, automatic ? () => presence.followEnabled && navSeq === userNavSeq : undefined)
      return
    }
    studioView = null
    if (fileEditors.active && !await editor.open(null)) return
    if (navSeq !== userNavSeq || (automatic && !presence.followEnabled)) return
    const targetMode = browserFeature.workspaceTab?.mode ?? BROWSER_TAB_MODE
    if (workspaceMode.current !== targetMode) workspaceMode.set(targetMode)
    const opened = await browserStore.openBrowserFile(docId, { followAgent: automatic })
    if (navSeq !== userNavSeq || (automatic && !presence.followEnabled)) return
    if (opened && vaultPath) {
      triedBrowserOpen = ''
      rememberOpened(vaultPath, BROWSER_WORKSPACE_MODE, opened.id)
    }
  }

  async function createBrowserFileInVault(folderId: string | null = null) {
    const projectId = studio.projectId
    if (!projectId || !browserFeature.enabled) return
    studioView = null
    const siblings = studio.documents.filter(item => item.folderId === folderId)
    const taken = new Set(siblings.map(item => item.title))
    let title = 'Untitled browser'
    for (let index = 2; taken.has(title); index++) title = `Untitled browser ${index}`
    if (fileEditors.active && !await editor.open(null)) return
    const targetMode = browserFeature.workspaceTab?.mode ?? BROWSER_TAB_MODE
    if (workspaceMode.current !== targetMode) workspaceMode.set(targetMode)
    const created = await browserStore.createBrowserFile({
      projectId,
      folderId,
      title,
    })
    if (created) {
      triedBrowserOpen = ''
      if (vaultPath) rememberOpened(vaultPath, BROWSER_WORKSPACE_MODE, created.id)
      await studio.refresh()
    }
  }

  function dockBrowserToSidePane() {
    if (!browserFeature.enabled) return
    studioView = null
    if (browserFeature.workspaceTabOpen) changeMode(workspaceMode.core)
    browserStore.openSidePane()
  }

  function openSettings(section: SettingsSection = 'appearance') {
    markUserNavigation()
    settingsSection = section
    studioView = 'settings'
  }

  function toggleSettings() {
    markUserNavigation()
    beforeAppearance = undefined
    if (studioView === 'settings') studioView = null
    else openSettings()
  }

  function openPhone() {
    openSettings('phone')
  }

  function openBrowserSettings() {
    if (browserFeature.enabled) openSettings('browser')
  }

  function toggleBrowserSidePane() {
    if (!browserFeature.enabled) return
    if (browserFeature.workspaceTabOpen && !studioView) {
      dockBrowserToSidePane()
      return
    }
    if (!browserStore.sidePaneOpen) studioView = null
    browserStore.toggleSidePane()
  }

  // Sync BrowserStore lifecycle and host hooks with the bundled browser plugin's enabled state.
  let browserWasEnabled = false
  $effect(() => {
    const enabled = browserFeature.enabled
    untrack(() => {
      if (enabled) {
        browserWasEnabled = true
        browserStore.setHostHooks({
          onOpenWorkspaceTab: openBrowserWorkspaceTab,
          currentProject: () => studio.switching ? '' : studio.projectId ?? '',
          onAgentPage: projectId => {
            if (!presence.followEnabled || !browserFeature.enabled || studio.switching || projectId !== studio.projectId) return false
            // A plugin mode leaves the original editor draft and chat target intact.
            openBrowserWorkspaceTab()
            return true
          },
          onOpenSettings: openBrowserSettings,
          onFilesChanged: () => studio.refresh(),
        })
        browserStore.start()
      } else if (browserWasEnabled) {
        browserWasEnabled = false
        void browserStore.teardownForPluginDisable()
      }
    })
  })

  // Ensure the native Chromium child view is immediately hidden whenever we leave
  // the Browser workspace tab or cover it with a studio view.
  $effect(() => {
    if (!browserFeature.enabled) return
    if (!browserWorkspace && browserStore.surfaceMode === 'workspace') {
      untrack(() => browserStore.setSurfaceMode(browserStore.sidePaneOpen ? 'side-pane' : 'hidden'))
    }
  })

  // Keep the native Chromium child view suppressed whenever any top-level Edzet overlay is open.
  const pageStylesOpen = $derived(Boolean(editor.pageSetup && editor.draft && !editor.locked && !aiLocked))
  const pluginModalOpen = $derived(Boolean(plugins.activeModal || plugins.activeConfirm || plugins.activeQuickPick))
  const blockingOverlay = $derived(hasActiveAppOverlay({
    panel,
    paletteOpen,
    updateModalOpen: updates.modalOpen,
    pageStylesOpen,
    contextMenuOpen: Boolean(contextMenu.current),
    pluginModalOpen,
    chatOverlayOpen: false,
  }))
  const hasTopOverlay = $derived(blockingOverlay || (chatOverlay && layout.rightOpen))
  const hasBrowserOverlay = $derived(hasActiveAppOverlay({
    panel,
    paletteOpen,
    updateModalOpen: updates.modalOpen,
    pageStylesOpen,
    contextMenuOpen: contextMenu.occludesBrowser,
    pluginModalOpen,
    chatOverlayOpen: chatOverlay && layout.rightOpen,
  }))
  $effect(() => {
    if (!browserFeature.enabled || !hasBrowserOverlay) return
    return untrack(() => browserStore.pushOverlay())
  })
  $effect(() => {
    void [plugins.safeMode.active, plugins.toasts.length, Boolean(plugins.activePublish), Boolean(exported)]
    if (!browserFeature.enabled) return
    untrack(() => browserStore.requestBoundsSync())
  })

  // Closing the document, or the plugin unloading or hiding its view, returns to the editor.
  $effect(() => {
    if (!plugins.activeDocumentViewId) return
    if (!editor.draft || !activePluginView || !plugins.isVisible(activePluginView)) {
      untrack(() => plugins.openDocumentView(null))
    }
  })
  $effect(() => {
    void plugins.activeDocumentViewId
    viewError = ''
  })

  /** Mounts a plugin view and keeps it updated with the document. */
  function mountView(node: HTMLElement, params: { entry: DocumentViewEntry; doc: PluginDocument }) {
    let entry = params.entry
    let cleanup: (() => void) | undefined
    let mountAbort: AbortController | undefined
    const mount = (doc: PluginDocument) => {
      viewError = ''
      mountAbort?.abort()
      mountAbort = new AbortController()
      try {
        const result = preserveChatFocusInContainer(
          node,
          () => plugins.renderDocumentView(entry, node, doc),
          mountAbort.signal,
        )
        cleanup = result
        result?.ready?.catch(cause => { viewError = errorMessage(cause) })
      } catch (cause) {
        viewError = errorMessage(cause)
      }
    }
    const unmount = () => {
      mountAbort?.abort()
      mountAbort = undefined
      try { cleanup?.() } catch (cause) { console.error(cause) }
      cleanup = undefined
      node.replaceChildren()
    }
    mount(params.doc)
    if (entry.mode === 'replace') void tick().then(() => focusUnlessInChat(node, { preventScroll: true }))
    return {
      update(next: { entry: DocumentViewEntry; doc: PluginDocument }) {
        if (next.entry !== entry) {
          unmount()
          entry = next.entry
          mount(next.doc)
        } else {
          preserveChatFocusInContainer(
            node,
            () => plugins.updateDocumentView(entry, next.doc),
            mountAbort?.signal,
          )
        }
      },
      destroy: unmount,
    }
  }

  async function closePluginView() {
    plugins.openDocumentView(null)
    await tick()
    await livePreview?.focusStart()
  }

  // Save typed text before the AI works on the document, so nothing is lost
  // and the AI's write does not conflict with unsaved edits.
  $effect(() => {
    if (aiLocked) untrack(() => void editor.flush())
  })

  // Subscribe independently of the chat view, including owner-transport calls.
  onMount(() => Events.On('workspace:tool', event => {
    if (!event.sender && event.data?.scope) presence.follow(event.data, studio.projectId)
  }))
  let followOffer = $state<{ documentId: string; title: string; kind: ItemKind; created: boolean; projectId: string } | null>(null)
  let lastOpenId: string | undefined
  $effect(() => {
    if (!presence.followEnabled) {
      followOffer = null
      return
    }
    const request = presence.request
    if (!request || studio.switching || studio.loading) return
    if (request.projectId !== studio.projectId) {
      untrack(() => presence.settle(request.key))
      return
    }
    // Only open an item in this project's live tree. A newly created file
    // may arrive a little later in the batched workspace:changed refresh.
    const listed = studio.documents.find(item => item.id === request.documentId && item.projectId === request.projectId)
    if (!listed) {
      const timer = setTimeout(() => presence.settle(request.key), 5000)
      return () => clearTimeout(timer)
    }
    untrack(() => void follow(request, listed.title, listed.kind))
  })

  async function follow(request: FollowRequest, title: string, kind: string) {
    presence.settle(request.key)
    if (!presence.followEnabled) return
    const navSeq = userNavSeq
    const { documentId, projectId, created } = request
    if (editor.inlinePaused && documentId !== openDocument) {
      followOffer = { documentId, title, kind: itemKind(kind), created, projectId }
      return
    }
    await openFollowed(documentId, projectId, true)
    if (!presence.followEnabled || navSeq !== userNavSeq || projectId !== studio.projectId || documentId !== openDocument || isBrowserKind(kind)) return
    if (request.design && hostEntries.some(entry => entry.key === HTML_DESIGN_VIEW)) {
      plugins.openDocumentView(HTML_DESIGN_VIEW)
    } else if (presence.blockRequest?.key === request.key || hostView || replacing) {
      if (editor.pagesView) editor.view = 'editing'
      if (hostView || replacing) plugins.openDocumentView(null)
    }
  }

  $effect(() => {
    const threads = new Map(Object.entries(chatThreads.runs).map(([thread, run]) => [run, thread]))
    for (const tasks of Object.values(chatThreads.subagents)) {
      for (const task of tasks) if (task.childRunId) threads.set(task.childRunId, task.childThreadId)
    }
    for (const [id, thread] of threads) {
      const run = presence.runs[id]
      if (!run || !thread) continue
      run.threadId = thread
      if (run.latestTarget) run.latestTarget.threadId = thread
    }
  })

  // Keep the normal folder restore from racing an explicit navigation.
  let navigatingAgent = $state(false)
  async function switchProject(projectId: string) {
    if (projectId && projectId !== studio.projectId) {
      const card = studio.cards.find(card => card.projectId === projectId && !card.missing)
      if (!card) {
        studio.error = 'Project unavailable'
        return false
      }
      await studio.openFolder(card.path)
    }
    return !studio.switching && projectId === studio.projectId
  }

  async function onOpenChatThread(projectId: string, threadId: string) {
    try {
      if (!await switchProject(projectId)) return
      const thread = await chatService.GetThread(threadId)
      if (thread.projectId !== projectId || studio.projectId !== projectId) return
      chatThreads.setActive(thread)
      studioView = null
      if (!chatOpen) layout.selectRight('chat')
    } catch (cause) { studio.error = errorMessage(cause) }
  }

  async function focusAgent(runId?: string, automatic = false) {
    if (navigatingAgent) return
    navigatingAgent = true
    try {
      await revealAgent(runId, automatic)
    } catch (cause) { studio.error = errorMessage(cause) }
    finally { navigatingAgent = false }
  }

  async function revealAgent(runId: string | undefined, automatic: boolean) {
    if (automatic && !presence.followEnabled) return
    const navSeq = userNavSeq
    const runs = presence.activeRuns()
    const run = runId ? runs.find(item => item.id === runId)
      : runs.find(item => item.projectId === studio.projectId) ?? runs[0]
    if (!run || (run.projectId !== studio.projectId && !await switchProject(run.projectId))) return
    if (automatic && (!presence.followEnabled || navSeq !== userNavSeq)) return
    const target = presence.latestTargetForRun(run.id)
    const id = target?.browserDocumentId || target?.documentId || (!run.threadId ? run.documentId : undefined)
    studioView = null
    if (run.threadId && (!id || (!automatic && run.isSubagent))) {
      await onOpenChatThread(run.projectId, run.threadId)
    }
    if (!id || studio.projectId !== run.projectId) return
    if (automatic && (!presence.followEnabled || navSeq !== userNavSeq)) return
    if (!studio.documents.some(doc => doc.id === id)) await studio.refresh()
    if (automatic && (!presence.followEnabled || navSeq !== userNavSeq)) return
    await openFollowed(id, run.projectId, automatic)
    if (studio.projectId !== run.projectId || !target || (automatic && (!presence.followEnabled || navSeq !== userNavSeq))) return
    if (target.browserDocumentId) {
      if (target.tabId && browserStore.activeFile?.id === id) {
        if (!browserStore.tabs.some(tab => tab.id === target.tabId)) await browserStore.refreshTabs()
        if ((!automatic || (presence.followEnabled && navSeq === userNavSeq)) && browserStore.activeFile?.id === id
            && browserStore.tabs.some(tab => tab.id === target.tabId && tab.projectId === run.projectId && tab.documentId === id)) {
          await browserStore.activateTab(target.tabId)
        }
      }
      return
    }
    if (openDocument !== id) return
    if (target.toolName.endsWith('_document_design') && hostEntries.some(entry => entry.key === HTML_DESIGN_VIEW)) {
      plugins.openDocumentView(HTML_DESIGN_VIEW)
      return
    }
    if (hostView || replacing) plugins.openDocumentView(null)
    if (target.item) presence.revealItem(run.projectId, id, target.item)
    if (target.refs || target.index !== undefined) {
      if (editor.pagesView) editor.view = 'editing'
      presence.revealBlocks(target)
    }
  }

  async function openFollowed(documentId: string, projectId: string, automatic = false) {
    if (automatic && !presence.followEnabled) return
    const navSeq = userNavSeq
    followOffer = null
    if (projectId !== studio.projectId) return
    const listed = studio.documents.find(item => item.id === documentId && item.projectId === projectId)
    if (!listed) return
    if (automatic && (!presence.followEnabled || navSeq !== userNavSeq)) return
    studioView = null
    if (isBrowserKind(listed.kind)) return openBrowserFile(documentId, { automatic })
    // The browser can cover the same draft. Reveal it even on a repeated
    // read or edit of the turn's original document. Switching files uses
    // editor.open's save/conflict guards, including slide and grid saves.
    if (openDocument === documentId) {
      if (!automatic || (presence.followEnabled && navSeq === userNavSeq)) workspaceMode.set(modeForKind(listed.kind))
    } else {
      await studio.selectDocument(documentId, automatic ? () => presence.followEnabled && navSeq === userNavSeq && studio.projectId === projectId : undefined)
    }
  }

  // Restore the phone indicator even when Settings hasn't been opened.
  onMount(() => phone.watch())
  onMount(listenRemoteSidebar)
  onMount(listenRemoteModelPreferences)
  onMount(() => listenRemoteNavigation({
    flushBrowser: async () => {
      const id = browserStore.activeFile?.id
      if (!id) return
      await browserStore.flushActiveFileSave()
      if (browserStore.fileErrors[id]) throw new Error('Browser changes could not be saved.')
    },
    browser: async (id, canReveal) => {
      const ready = () => browserFeature.enabled && browserFeature.workspaceTab && browserStore.installed && !browserStore.fileLoading
      if (!ready()) return false
      await browserWorkspaceView.load()
      if (!await canReveal() || !ready()) return false
      const opened = await browserStore.openBrowserFile(id)
      const selected = () => ready() && browserStore.activeFile?.id === id && !browserStore.error
      if (!opened || !selected() || !await canReveal() || !selected()) return false
      studioView = null
      followOffer = null
      workspaceMode.set(BROWSER_TAB_MODE)
      await tick()
      if (!browserWorkspace || !hostWorkspaceTab || !selected()) return false
      if (vaultPath) {
        triedBrowserOpen = ''
        rememberOpened(vaultPath, BROWSER_WORKSPACE_MODE, id)
      }
      return true
    },
    // A tap can arrive before the next pairing status poll. Only a confirmed
    // connection dismisses the QR pane. Other dialogs still block navigation.
    finishPairing: async () => {
      if (studioView !== 'settings' || settingsSection !== 'phone' || phone.state !== 'waiting') return
      await phone.refresh()
      await tick()
    },
    // A nested editor dialog or a slide show also owns the workspace.
    blocked: prepareChat => (prepareChat ? blockingOverlay : hasTopOverlay) || !!document.querySelector('dialog[open], [aria-modal="true"]'),
    reveal: async () => {
      studioView = null
      followOffer = null
      if (editor.pagesView) editor.view = 'editing'
      if (hostView || replacing) plugins.openDocumentView(null)
      if (isPresentation) await deckView.load()
      if (isSpreadsheet) await spreadsheetView.load()
      if (isCanvas) await canvasView.load()
      if (isDesign) await designView.load()
      await tick()
      if (isSpreadsheet) return !!await sheetWorkspace?.ready()
      if (isCanvas) {
        if (!canvasWorkspace) return false
        await canvasWorkspace.ready()
        return true
      }
      return true
    },
    focusCanvasObject: (objectId: string) => {
      canvasWorkspace?.focusObject(objectId)
    },
    visible: () => !studioView && !pluginTab && !hostView && !replacing && !editor.pagesView,
  }))

  // Opening another file leaves a studio view.
  $effect(() => {
    const id = openDocument
    untrack(() => {
      if (leavesStudioView(lastOpenId, id)) studioView = null
      if (id) lastOpenId = id
    })
  })

  // Dialogs and full views load on first use, so the writing shell starts without them.
  const dialogs = {
    templates: lazy(() => import('./lib/modals/Templates.svelte')),
    setup: lazy(() => import('./lib/modals/Setup.svelte')),
    mcp: lazy(() => import('./lib/modals/MCPSetupModal.svelte')),
    conflict: lazy(() => import('./lib/modals/Conflict.svelte')),
    mailmerge: lazy(() => import('./lib/modals/MailMerge.svelte')),
  }
  const pluginsView = lazy(() => import('./lib/components/PluginsView.svelte'))
  const benchmarkView = lazy(() => import('./lib/components/BenchmarkView.svelte'))
  const settingsView = lazy(() => import('./lib/components/SettingsView.svelte'))
  const dictionaryPanel = lazy(() => import('./lib/components/DictionaryPanel.svelte'))
  const citationsPanel = lazy(() => import('./lib/components/CitationsPanel.svelte'))
  const commandPalette = lazy(() => import('./lib/components/CommandPalette.svelte'))
  const pageStyles = lazy(() => import('./lib/modals/PageStyles.svelte'))
  let settingsPanel = $state<{ revealAppearance(control: string): Promise<void>; revealSkills(name?: string): Promise<void>; revealSchedules(id?: string): Promise<void> }>()
  // An agent can inspect several controls before requesting the underlying workspace.
  let beforeAppearance: { view: StudioViewId | null; section: SettingsSection } | undefined
  function showAppearance() {
    if (studioView !== 'settings' || settingsSection !== 'appearance') {
      beforeAppearance = { view: studioView, section: settingsSection }
    }
    openSettings('appearance')
  }

  onMount(() => connectSchedules(async id => {
    await settingsView.load()
    if (chatOverlay && chatOpen && !isTypingInChat()) layout.rightOpen = false
    openSettings('schedules')
    await tick()
    await settingsPanel?.revealSchedules(id)
  }))

  onMount(() => connectSkills(async name => {
    await settingsView.load()
    if (chatOverlay && chatOpen && !isTypingInChat()) layout.rightOpen = false
    openSettings('skills')
    await tick()
    await settingsPanel?.revealSkills(name)
  }))

  onMount(() => connectAppearance({
    async open(control) {
      if (!presence.followEnabled) return
      await settingsView.load()
      showAppearance()
      await tick()
      if (control) await settingsPanel?.revealAppearance(control)
    },
    async close() {
      if (!presence.followEnabled) return
      if (studioView === 'settings' && settingsSection === 'appearance') {
        studioView = beforeAppearance?.view ?? null
        settingsSection = beforeAppearance?.section ?? 'appearance'
      }
      beforeAppearance = undefined
      await tick()
    },
  }))

  const studioComponents = { settings: settingsView, plugins: pluginsView, benchmark: benchmarkView } satisfies Record<StudioViewId, unknown>
  const followToast = lazy(() => import('./lib/ai/FollowToast.svelte'))
  // Toasts load on first use, so the writing shell starts without them.
  const exportToast = lazy(() => import('./lib/components/ExportToast.svelte'))
  $effect(() => {
    if (exported) void exportToast.load().catch(loadFailed)
  })
  $effect(() => {
    if (followOffer) void followToast.load().catch(loadFailed)
  })
  type CanvasLinkAction = {
    cardKind: 'design' | 'presentation' | 'document' | 'spreadsheet'
    docId: string
    slideId?: string
    headingSlug?: string
    headingText?: string
    sheetName?: string
    rangeRef?: string
    chartId?: string
  }
  type CanvasWorkspaceHandle = {
    ready(): Promise<void>
    hasObject?(objectId: string): boolean
    focusObject(objectId: string): boolean | void
    openExport(): void
    openInsert?(tab?: string): void
    fitAll?(): void
    toggleObjectList?(): void
    undo(): void
    redo(): void
  }
  const deckView = lazy(() => import('./lib/presentations/PresentationWorkspace.svelte'))
  const spreadsheetView = lazy(() => import('./lib/spreadsheets/SpreadsheetView.svelte'))
  const designView = lazy(() => import('./lib/design/DesignWorkspace.svelte'))
  const inspectorView = lazy(() => import('./lib/design/DesignInspector.svelte'))
  let designWorkspace = $state<{controller(): import('./lib/design/design.svelte').DesignEditor; focusLayer(id:string): boolean}>()
  const designActive = $derived(isDesign && !pluginTab && !studioView && !browserWorkspace)
  const inspectorOpen = $derived(designActive && layout.rightOpen && layout.rightActive === 'design')
  function inspectDesign() { if (!inspectorOpen) layout.selectRight('design') }
  $effect(() => {
    if (isDesign) void designView.load().catch(loadFailed)
    if (inspectorOpen) void inspectorView.load().catch(loadFailed)
    if (!designActive && layout.rightActive === 'design') layout.rightActive = 'chat'
  })
  let designFocusKey = ''
  $effect(() => {
    const focus = presence.focus(openDocument)
    if (!presence.followEnabled && !focus?.manual) return
    const layer = focus?.item.layerId
    if (isDesign && designWorkspace && layer && focus.key !== designFocusKey) {
      designFocusKey = focus.key
      untrack(() => designWorkspace?.focusLayer(layer))
    }
  })
  const canvasView = lazy(() => import('./lib/canvas/CanvasWorkspace.svelte'))
  let sheetWorkspace = $state<{
    ready(): Promise<boolean>
    handleRuntimeStatusChange(status: ScriptRuntimeStatus): void
  }>()
  let canvasWorkspace = $state<CanvasWorkspaceHandle>()
  $effect(() => {
    if (isSpreadsheet) void spreadsheetView.load().catch(loadFailed)
  })
  $effect(() => {
    if (isPresentation) void deckView.load().catch(loadFailed)
  })
  $effect(() => {
    if (isCanvas) void canvasView.load().catch(loadFailed)
  })

  // Live main-view following for canvas MCP calls: focus the targeted object or frame once it exists in the reloaded board.
  const openCanvasListedVersion = $derived(
    isCanvas && openDocument
      ? studio.documents.find(d => d.id === openDocument)?.version ?? 0
      : 0,
  )
  let followedCanvasFocusKey = ''
  $effect(() => {
    if (!isCanvas || !openDocument || !canvasWorkspace) return
    void openCanvasListedVersion
    const focus = presence.focus(openDocument)
    if (!presence.followEnabled && !focus?.manual) return
    const targetId = focus?.item.objectId || focus?.item.frameId
    if (!focus || !targetId || focus.key === followedCanvasFocusKey) return
    const focusKey = focus.key
    const docId = openDocument
    untrack(() => {
      const workspaceRef = canvasWorkspace
      void workspaceRef?.ready().then(async () => {
        if (editor.draft?.document.id !== docId || (!presence.followEnabled && !focus.manual)) return
        if (workspaceRef.focusObject(targetId) === true) {
          followedCanvasFocusKey = focusKey
          return
        }
        // Retry briefly if the board is reloading after listedVersion changed.
        await new Promise<void>(resolve => setTimeout(resolve, 120))
        if ((presence.followEnabled || focus.manual) && editor.draft?.document.id === docId && workspaceRef.focusObject(targetId) === true) {
          followedCanvasFocusKey = focusKey
        }
      })
    })
  })

  async function createNewCanvasFromCommand() {
    if (!studio.projectId || studio.switching) return
    if (!await editor.flush()) return
    studioView = null
    try {
      const siblings = studio.documents.filter(item => item.folderId === null)
      const created = await createItem('canvas', studio.projectId, null, siblings)
      await studio.refresh()
      await studio.selectDocument(created.id)
    } catch (cause) {
      studio.error = errorMessage(cause)
    }
  }

  function addCurrentFileToCanvas() {
    const doc = editor.draft?.document
    if (!doc || doc.kind === 'canvas') return
    const cardKind = doc.kind === 'design' ? 'design' :
      doc.kind === 'presentation'
        ? 'presentation'
        : doc.kind === 'spreadsheet'
          ? 'spreadsheet'
          : doc.kind === 'browser'
            ? 'browser'
            : 'document'
    sendToCanvas.open([{
      cardKind,
      docId: doc.id,
      title: doc.title || 'Untitled',
      target: cardKind === 'presentation'
        ? { mode: 'cover' }
        : cardKind === 'document'
          ? { mode: 'start' }
          : cardKind === 'browser'
            ? { browserDocId: doc.id }
            : undefined,
    }])
  }

  async function openCanvasFromToast(canvasId: string, objectId?: string) {
    if (!canvasId || studio.switching) return
    if (!await editor.flush()) return
    studioView = null
    if (objectId) canvasStatus.requestFocusObject(canvasId, objectId)
    await studio.selectDocument(canvasId)
    if (objectId && editor.draft?.document.id === canvasId) {
      await tick()
      void canvasWorkspace?.ready().then(() => {
        canvasWorkspace?.focusObject(objectId)
      })
    }
  }

  const showReturnToCanvas = $derived(
    !!canvasStatus.returnToCanvas &&
    editor.draft?.document.id !== canvasStatus.returnToCanvas.canvasId &&
    !pluginTab &&
    !studioView,
  )

  let lastCanvasVault = ''
  $effect(() => {
    const path = vaultPath
    untrack(() => {
      if (lastCanvasVault && path !== lastCanvasVault) {
        canvasStatus.clearReturnToCanvas()
      }
      lastCanvasVault = path
    })
  })

  function openCanvasHistory() {
    document.querySelector<HTMLButtonElement>('.quick-history')?.click()
  }

  async function openCanvasLink(action: CanvasLinkAction) {
    if (!action.docId || studio.switching) return
    const projectId = studio.projectId
    if (!projectId) return
    if (!await editor.flush()) return
    studioView = null
    if (action.cardKind === 'presentation' && action.slideId) {
      presence.revealItem(projectId, action.docId, { slideId: action.slideId })
    } else if (action.cardKind === 'spreadsheet' && (action.sheetName || action.rangeRef || action.chartId)) {
      presence.revealItem(projectId, action.docId, {
        ...(action.sheetName && { sheet: action.sheetName }),
        ...(action.rangeRef && { range: action.rangeRef }),
        ...(action.chartId && { chartId: action.chartId }),
      })
    }
    await studio.selectDocument(action.docId)
    if (editor.draft?.document.id !== action.docId) return
    if (action.cardKind === 'document' && (action.headingText || action.headingSlug)) {
      const heading = action.headingText || action.headingSlug || ''
      await tick()
      if (editor.pagesView) editor.view = 'editing'
      await tick()
      if (!editorBridge.current?.scrollToHeading?.(heading)) {
        await new Promise<void>(resolve => requestAnimationFrame(() => resolve()))
        if (editor.draft?.document.id === action.docId) {
          editorBridge.current?.scrollToHeading?.(heading)
        }
      }
    }
  }

  async function returnToCanvasBoard() {
    const target = canvasStatus.returnToCanvas
    if (!target || studio.switching) return
    if (!await editor.flush()) return
    const armed = canvasStatus.prepareReturnToCanvas()
    if (!armed) return
    studioView = null
    await studio.selectDocument(armed.canvasId)
  }

  async function handleCanvasImported(docId: string) {
    if (!docId) return
    await studio.refresh()
    await studio.selectDocument(docId)
  }
  // The mode follows the open document. Derived, so a reload of the same
  // document never undoes a mode just chosen while it closes, and a subtype
  // change on a hidden draft never yanks the user out of Browser or Recorder.
  const openKind = $derived(editor.draft?.document.kind)
  let lastSyncedDocId: string | undefined
  $effect(() => {
    const kind = openKind
    // Opening another item from the Files sidebar also leaves a plugin tab for that item's mode.
    const docId = openDocument
    if (!kind) {
      lastSyncedDocId = undefined
      return
    }
    const sameDoc = docId === lastSyncedDocId
    lastSyncedDocId = docId
    untrack(() => {
      if (sameDoc && isPluginMode(workspaceMode.current)) return
      if (isBrowserKind(kind) && browserFeature.enabled && docId) {
        void openBrowserFile(docId)
        return
      }
      if (!kindInMode(kind, workspaceMode.current)) workspaceMode.set(modeForKind(kind))
    })
  })
  // Keep BrowserStore's active file synchronized with vault switches, renames, deletes, and Browser mode entry.
  let browserAutoOpenKey = ''
  $effect(() => {
    const enabled = browserFeature.enabled
    const inBrowserMode = browserFeature.workspaceTabOpen
    const docked = browserStore.sidePaneOpen && browserStore.installed
    const projectId = studio.projectId
    const docs = studio.documents
    const loading = studio.loading
    const active = browserStore.activeFile
    const agentProjectId = browserStore.agentProjectId
    const path = vaultPath
    if (!enabled) return
    untrack(() => {
      if (agentProjectId && agentProjectId !== projectId) browserStore.agentProjectId = ''
      if (active && projectId && active.projectId !== projectId) {
        browserStore.clearActiveFile()
        triedBrowserOpen = ''
        browserAutoOpenKey = ''
        return
      }
      if (active && !loading && projectId === active.projectId) {
        const listed = docs.find(item => item.id === active.id)
        if (!listed) {
          browserStore.clearActiveFile()
          triedBrowserOpen = ''
        } else {
          if (listed.title && listed.title !== active.title) {
            browserStore.syncActiveFileTitle(listed.title)
          }
          if (listed.version > active.version) {
            void browserStore.reconcileActiveFile(listed.version, projectId)
          }
        }
      }
      if (!inBrowserMode && !docked) {
        browserAutoOpenKey = ''
        return
      }
      if ((inBrowserMode || docked) && !loading && projectId && !browserStore.activeFile && !browserStore.fileLoading) {
        if (agentProjectId === projectId && !docked) return
        const entryKey = `${projectId}|${inBrowserMode ? 1 : 0}|${docked ? 1 : 0}`
        const alreadyEmptyHere = browserAutoOpenKey === entryKey
        browserAutoOpenKey = entryKey
        // In No-Follow mode, an agent creating a browser file in the background must not hijack an empty Browser view.
        if (alreadyEmptyHere && !presence.followEnabled && presence.workingProjects().has(projectId)) return
        const targetId = pickForMode(
          docs.filter(item => item.projectId === projectId),
          BROWSER_WORKSPACE_MODE,
          path ? lastOpened(path, BROWSER_WORKSPACE_MODE) : null,
        )
        const attempt = path + '|' + targetId
        if (!targetId && docked && attempt !== triedBrowserOpen) {
          triedBrowserOpen = attempt
          void browserStore.ensureFile()
        }
        if (targetId && attempt !== triedBrowserOpen) {
          triedBrowserOpen = attempt
          void browserStore.openBrowserFile(targetId).then(loaded => {
            if (loaded && path) {
              triedBrowserOpen = ''
              rememberOpened(path, BROWSER_WORKSPACE_MODE, loaded.id)
            }
          })
        }
      }
    })
  })
  // A plugin tab opened by the plugin itself comes forward like one the user clicked.
  $effect(() => {
    if (isPluginMode(workspaceMode.current)) untrack(() => { studioView = null })
  })

  // A document of a plugin's kind opens in that kind's preferred view, until
  // the writer returns to the editor for that document.
  const preferredView = $derived(editor.draft ? plugins.preferredViewFor(editor.draft.document.kind) : null)
  const keptInEditor = new Set<string>()
  let autoView: { id: string; key: string } | null = null
  $effect(() => {
    const id = openDocument
    const view = preferredView
    untrack(() => {
      if (!id) return
      if (!view) {
        // A view opened for the last document's kind does not follow into another kind.
        if (autoView && autoView.id !== id) {
          if (plugins.activeDocumentViewId === autoView.key) plugins.openDocumentView(null)
          autoView = null
        }
        return
      }
      if (autoView?.id === id || keptInEditor.has(id) || !plugins.isVisible(view)) return
      autoView = { id, key: view.key }
      plugins.openDocumentView(view.key)
    })
  })
  $effect(() => {
    const id = openDocument
    const key = plugins.activeDocumentViewId
    untrack(() => { if (id && !key && autoView?.id === id) keptInEditor.add(id) })
  })

  // Every mode opens straight onto its canvas: the item last opened in it for
  // this folder, otherwise its most recently updated one. Nothing is created.
  const vaultPath = $derived(studio.folder?.path ?? '')
  const modeDocuments = $derived(studio.projectId ? studio.documents.filter(item => item.projectId === studio.projectId) : [])
  const modeTarget = (mode: WorkspaceMode) => pickForMode(modeDocuments, mode, vaultPath ? lastOpened(vaultPath, mode) : null)
  /** The last pick that was tried, so one that cannot open is not tried in a loop. */
  let triedOpen = $state('')
  $effect(() => {
    const project = studio.projectId
    const declared = plugins.list.some(plugin => plugin.fileFormats?.length)
    // Registration changes can transfer ownership of a displayed suffix.
    void fileEditors.entries
    return untrack(() => fileEditors.watch(declared && project ? project : '', message => { studio.error = message }))
  })
  /** The item about to open in an empty workspace, which holds back the blank canvas. */
  let visibleProject = $state<string | null>(null)
  const pendingOpen = $derived.by(() => {
    if (fileEditors.active || editor.draft || studio.loading || !studio.projectId) return null
    // Plugin tabs (Browser, Recorder) own their own surfaces; never auto-load a doc into editor.draft behind them or behind Settings/Plugins/Benchmark.
    if (studioView || isPluginMode(workspaceMode.current)) return null
    // In No-Follow mode, an agent creating files in the current project must not auto-open them onto an empty canvas.
    if (!presence.followEnabled && visibleProject === studio.projectId && presence.workingProjects().has(studio.projectId)) return null
    const id = modeTarget(workspaceMode.current)
    return id && vaultPath + '|' + workspaceMode.current + '|' + id !== triedOpen ? id : null
  })
  // When a project becomes visible, pick up its ongoing work even if the
  // last dispatch arrived while it was in the background.
  $effect(() => {
    if (studio.switching || studio.loading) return
    const project = studio.projectId
    if (visibleProject === project) return
    visibleProject = project
    untrack(() => {
      if (!project || !presence.followEnabled || navigatingAgent || studioView) return
      const target = presence.latestTargetForProject(project)
      if (target?.documentId) void focusAgent(target.runId, true)
    })
  })
  // Launch, a folder switch and a closed or deleted item all land here.
  $effect(() => {
    const id = pendingOpen
    if (!id || studio.switching || navigatingAgent) return
    untrack(() => {
      const attempt = vaultPath + '|' + workspaceMode.current + '|' + id
      void studio.selectDocument(id).then(() => { if (editor.draft?.document.id !== id) triedOpen = attempt })
    })
  })
  // Remember what is open per folder and mode, for the next launch or switch.
  $effect(() => {
    const open = editor.draft?.document
    if (!open || !vaultPath || open.projectId !== studio.projectId || !kindInMode(open.kind, workspaceMode.current)) return
    const id = open.id, kind = open.kind
    untrack(() => {
      triedOpen = ''
      rememberOpened(vaultPath, modeForKind(kind), id)
    })
  })

  /** Switching mode opens that mode's item in place of the open one, saving it first. */
  function changeMode(mode: WorkspaceMode) {
    markUserNavigation()
    // Any mode tab leaves a studio view, the mode already underneath it included.
    const change = modeChange(workspaceMode.current, mode)
    studioView = change.view
    if (fileEditors.active && !isPluginMode(mode)) {
      void studio.selectDocument(modeTarget(mode)).then(() => {
        if (!fileEditors.active && !editor.draft) workspaceMode.set(mode)
      })
      return
    }
    if (!change.switchMode) return
    workspaceMode.set(mode)
    // A plugin tab shows its own page and leaves the open item as it is.
    if (isPluginMode(mode)) return
    triedOpen = ''
    if (editor.draft && !kindInMode(editor.draft.document.kind, mode)) void studio.selectDocument(modeTarget(mode))
  }
  const updateModal = lazy(() => import('./lib/updater/UpdateModal.svelte'))
  const loadFailed = (cause: unknown) => { studio.error = errorMessage(cause) }
  $effect(() => {
    const requested = panel
    if (requested) void dialogs[requested].load().catch(cause => {
      if (panel === requested) panel = null
      loadFailed(cause)
    })
  })
  $effect(() => {
    if (updates.modalOpen) void updateModal.load().catch(cause => {
      if (updates.modalOpen) updates.close()
      loadFailed(cause)
    })
  })
  $effect(() => {
    if (studioView) void studioComponents[studioView].load().catch(loadFailed)
  })
  $effect(() => {
    if (hostView) void hostViews[hostView.key].load().catch(loadFailed)
  })
  $effect(() => {
    if (hostWorkspaceTab) void hostWorkspaceTabs[hostWorkspaceTab.key].load().catch(loadFailed)
  })
  $effect(() => {
    if (showBrowserSidePane) void browserSidePaneView.load().catch(loadFailed)
  })
  $effect(() => {
    if (recorderEnabled && (isRecorderPanelKey(rightPanel?.id) || docks.some(dock => isRecorderPanelKey(dock.id)))) {
      void recorderSidebarView.load().catch(loadFailed)
    }
  })
  $effect(() => {
    if (rightPanel?.id === 'dictionary' || docks.some(dock => dock.id === 'dictionary')) {
      void dictionaryPanel.load().catch(loadFailed)
    }
  })
  $effect(() => {
    layout.setCitationsRail(Boolean(editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas && !pluginTab))
  })
  $effect(() => {
    if (rightPanel?.id === 'citations' || docks.some(dock => dock.id === 'citations')) {
      void citationsPanel.load().catch(loadFailed)
    }
  })
  $effect(() => {
    if (paletteOpen) void commandPalette.load().catch(cause => {
      paletteOpen = false
      loadFailed(cause)
    })
  })
  $effect(() => {
    if (pageStylesOpen) {
      untrack(() => void settings.loadSystemFonts())
      void pageStyles.load().catch(cause => {
        editor.pageSetup = null
        loadFailed(cause)
      })
    }
  })

  const titles = $derived({
    templates: t('templates'), setup: t('aiSetup'), mcp: t('connectViaMCP'), conflict: t('reviewChanges'),
    mailmerge: 'Mail Merge',
  })

  function savePosition() {
    if (!visibleDocument || !writingSurface || hostView) return
    positions.delete(visibleDocument)
    positions.set(visibleDocument, writingSurface.scrollTop)
    try { localStorage.setItem(positionKey, JSON.stringify([...positions].slice(-40))) } catch { /* Keep session positions. */ }
  }

  $effect.pre(() => {
    const id = editor.draft?.document.id
    if (id === visibleDocument) return
    savePosition()
    visibleDocument = id
    if (untrack(() => hostView)) untrack(() => plugins.openDocumentView(null))
    void tick().then(() => {
      if (id === visibleDocument && writingSurface) writingSurface.scrollTop = id ? positions.get(id) ?? 0 : 0
    })
  })

  onMount(() => {
    try {
      const entries: unknown = JSON.parse(localStorage.getItem(positionKey) ?? 'null')
      if (Array.isArray(entries)) {
        for (const entry of entries.slice(-40)) {
          if (Array.isArray(entry) && typeof entry[0] === 'string' && Number.isFinite(entry[1])) {
            positions.set(entry[0], entry[1])
          }
        }
      }
    } catch { /* New reading positions will replace invalid storage. */ }
    window.addEventListener('pagehide', savePosition)
    const openPalette = () => { paletteOpen = true }
    window.addEventListener('edzet:command-palette', openPalette)
    const onBrowserCommand = (event: Event) => {
      const detail = (event as CustomEvent<BrowserCommandDetail>).detail
      handleBrowserCommand(browserStore, detail, {
        isEnabled: () => browserFeature.enabled,
        isWorkspaceTabOpen: () => browserFeature.workspaceTabOpen && !studioView,
        openWorkspaceTab: openBrowserWorkspaceTab,
        dockToSidePane: dockBrowserToSidePane,
        openSettings: openBrowserSettings,
        leaveStudioView: () => { studioView = null },
      })
    }
    window.addEventListener(BROWSER_COMMAND_EVENT, onBrowserCommand)
    void exportPlatform().then(value => { platform = value }).catch(() => undefined)
    const disconnectFileClose = Events.On('plugin-file:close', async () => {
      const current = fileEditors.active
      const saved = await editor.flush().catch(() => false) && fileEditors.active === current && !current?.dirty
      if (saved) fileEditors.close()
      else {
        studioView = null
        workspaceMode.set('documents')
      }
      await workspace.FinishPluginFileClose(saved)
    })
    const disconnectWorkspace = studio.connect()
    const disconnectAI = assistant.connect()
    void assistant.detect()
    // No plugin code is fetched before this window holds the core capability:
    // by then its one redemption is spent, so a plugin can never redeem it.
    let unmounted = false
    let disconnectPlugins = () => {}
    const removeReady = hooks.addAction('app:ready', () => chatService.SchedulesReady())
    void coreReady.then(() => { if (!unmounted) disconnectPlugins = plugins.start() }, () => undefined)
    const disconnectUpdates = updates.start()
    const disconnectVoice = voice.connect()
    return () => {
      unmounted = true
      disconnectVoice()
      disconnectUpdates()
      window.removeEventListener('pagehide', savePosition)
      window.removeEventListener('edzet:command-palette', openPalette)
      window.removeEventListener(BROWSER_COMMAND_EVENT, onBrowserCommand)
      browserStore.stop()
      removeReady()
      disconnectPlugins()
      disconnectAI()
      disconnectFileClose()
      disconnectWorkspace()
    }
  })

  let leavingSafeMode = $state(false)
  async function exitSafeMode() {
    leavingSafeMode = true
    try {
      await plugins.exitSafeMode()
    } catch (cause) {
      console.error('[plugins] could not leave Safe Mode', cause)
      studio.error = errorMessage(cause)
    } finally {
      leavingSafeMode = false
    }
  }

  const close = () => {
    panel = null
    setupFocusHarness = undefined
  }
  // Setup's "Set up" on a plugin provider opens that plugin's settings.
  $effect(() => {
    const request = plugins.settingsRequest
    if (!request) return
    untrack(() => {
      if (panel === 'setup') close()
      if (request.pluginId === BROWSER_PLUGIN) {
        plugins.settingsRequest = null
        openBrowserSettings()
      } else {
        // PluginSettingsHost consumes the request after opening the requested custom tab.
        openSettings('plugins')
      }
    })
  })
  $effect(() => {
    if (panel === 'mailmerge' && (!editor.draft || isPresentation || isSpreadsheet || isDesign || isCanvas)) panel = null
  })
  function openSetup(harnessId?: string) {
    setupFocusHarness = harnessId
    panel = 'setup'
  }
  const updateOutline = (value: OutlineHeading[]) => { headings = value }

  // Opening a host-mounted view (its masthead button or an inline action) saves
  // the reading position and pending edits; closing it restores the position.
  let wasHostView = false
  $effect.pre(() => {
    const open = !!hostView
    if (open === wasHostView) return
    wasHostView = open
    if (open) {
      // Runs before the sheet hides, so its scroll position is still there.
      untrack(() => {
        if (visibleDocument && writingSurface) positions.set(visibleDocument, writingSurface.scrollTop)
        void editor.flush()
      })
      return
    }
    const id = untrack(() => visibleDocument)
    void tick().then(() => {
      if (id && id === visibleDocument && writingSurface) writingSurface.scrollTop = positions.get(id) ?? 0
    })
  })

  async function revealCitationEditor() {
    if (!textDocumentOpen || aiLocked || studio.switching) return false
    const id = openDocument
    studioView = null
    if (hostView || replacing) plugins.openDocumentView(null)
    editor.view = 'editing'
    await tick()
    return id === openDocument && !!livePreview
  }

  async function jumpToCitation(line: number) {
    if (!await revealCitationEditor()) return false
    return livePreview?.highlightCitationLine(line) ?? false
  }

  async function insertCitation(syntax: string) {
    const source = editor.view === 'source' ? writingSurface?.querySelector<HTMLTextAreaElement>('textarea.source') : null
    const caret = source?.selectionEnd
    if (!await revealCitationEditor()) return false
    const bridge = editorBridge.current
    if (!bridge || bridge.documentId !== openDocument) return false
    const at = caret ?? bridge.getSelection()?.end ?? editor.draft?.document.body.length ?? 0
    return bridge.replaceRange(at, at, syntax)
  }

  async function jumpToHeading(start: number) {
    if (!textDocumentOpen) return
    if (hostView) plugins.openDocumentView(null)
    if (editor.view !== 'editing') editor.view = 'editing'
    await tick()
    await livePreview?.focusBlock(start)
  }

  async function created() {
    close()
    await tick()
    await livePreview?.focusStart()
  }

  function startDrag(id: PanelId, event: DragEvent) {
    if (!event.dataTransfer) return
    event.dataTransfer.setData('application/x-edzet-panel', id)
    event.dataTransfer.effectAllowed = 'move'
    dragging = id
  }

  function endDrag() {
    dragging = null
    drop = null
  }

  function locateDrop(event: DragEvent): Drop | null {
    if (!(event.target instanceof Element)) return null
    const surface = workspaceSurface.getBoundingClientRect()
    const target = event.target.closest<HTMLElement>('[data-dock]')
    const x = event.clientX
    if (target?.dataset.side) {
      if (target.dataset.dock === dragging) return null
      const rect = target.getBoundingClientRect()
      const after = x > (rect.left + rect.right) / 2
      return { target: target.dataset.dock as PanelId, side: target.dataset.side as DockSide,
        after, offset: (after ? rect.right : rect.left) - surface.left }
    }
    if (!writingSurface) return null
    const canvas = writingSurface.getBoundingClientRect()
    const side = x < (canvas.left + canvas.right) / 2 ? 'left' : 'right'
    return { side, offset: (side === 'left' ? surface.left + 7 : surface.right - 7) - surface.left }
  }

  async function importDocuments(files?: File[], folderId = '') {
    if (await studio.importDocuments(files, folderId)) await created()
  }

  function importTarget(event: DragEvent) {
    if (!event.dataTransfer?.types.includes('Files') || !(event.target instanceof Element)) return null
    return event.target.closest('[data-import-zone], [data-dock="files"]')
  }

  function dragOver(event: DragEvent) {
    if (importTarget(event)) {
      event.preventDefault()
      if (event.dataTransfer) event.dataTransfer.dropEffect = studio.switching || !studio.folder ? 'none' : 'copy'
      return
    }
    if (!dragging) return
    drop = locateDrop(event)
    if (!drop) return
    event.preventDefault()
    if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
  }

  function dropPanel(event: DragEvent) {
    if (importTarget(event)) {
      event.preventDefault()
      const folder = (event.target as Element).closest<HTMLElement>('[data-import-folder]')
      const files = Array.from(event.dataTransfer?.files ?? [])
      if (files.length) void importDocuments(files, folder?.dataset.importFolder)
      return
    }
    if (!dragging) return
    event.preventDefault()
    const destination = locateDrop(event)
    if (destination) layout.dock(dragging, destination.side, destination.target, destination.after)
    endDrag()
  }

  function toggleChat() {
    if (chatOpen) {
      layout.rightOpen = false
      const target = chatReturnFocus?.isConnected ? chatReturnFocus : document.getElementById('chat-toggle')
      target?.focus({ preventScroll: true })
    } else {
      chatReturnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
      layout.selectRight('chat')
      void chat?.focusComposer()
    }
  }

  /** Opens chat with the start of a request to build a plugin, ready for the user to finish. */
  async function buildPlugin() {
    if (!chatOpen) {
      chatReturnFocus = document.getElementById('plugins-toggle')
      layout.selectRight('chat')
    }
    await chat?.prime(t('pluginBuildPrompt'))
  }

  /** Collapses or reopens the Files sidebar and keeps keyboard focus on its toggle. */
  async function toggleFiles() {
    const closing = layout.visible('files')
    const inside = closing && !!document.activeElement?.closest('[data-dock="files"]')
    layout.toggle('files')
    if (!inside) return
    await tick()
    document.getElementById('files-toggle')?.focus({ preventScroll: true })
  }

  // A finished publish clears itself; a failed one stays until dismissed.
  $effect(() => {
    const job = plugins.activePublish
    if (job?.status !== 'done') return
    const timer = setTimeout(() => { if (plugins.activePublish === job) plugins.dismissPublish() }, 4000)
    return () => clearTimeout(timer)
  })

  let holdToTalkActive = false
  let chatSidebarWidth = $state(0)
  let canvasNoticesWidth = $state(0)
  const overlayChatInset = $derived(
    chatOverlay && layout.rightOpen && canvasNoticesWidth - chatSidebarWidth >= 260
      ? chatSidebarWidth
      : 0,
  )

  $effect(() => {
    if (voice.phase === 'idle') holdToTalkActive = false
  })

  async function chatVoice(action: 'toggle' | 'hold' | 'stop' | 'picker') {
    if (!chatOpen) {
      chatReturnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
      layout.selectRight('chat')
    }
    await chat?.revealVoiceComposer()
    if (action === 'hold' && !holdToTalkActive) return
    chat?.runVoiceCommand(action)
  }

  function releaseHoldToTalk() {
    if (!holdToTalkActive) return
    holdToTalkActive = false
    if (voice.phase === 'listening') void voice.stop('user')
    else if (voice.phase === 'preparing') voice.cancel('cancel')
  }

  function shortcuts(event: KeyboardEvent) {
    if (event.defaultPrevented || event.isComposing || event.keyCode === 229) return
    if (event.key === 'Escape' && voice.active && !document.querySelector('dialog:modal, :popover-open')) {
      event.preventDefault()
      event.stopPropagation()
      holdToTalkActive = false
      voice.cancel('cancel')
      return
    }
    const mod = event.metaKey || event.ctrlKey
    const target = event.target instanceof Element ? event.target : null
    const typing = !!target?.closest('input, textarea, select, [contenteditable=""], [contenteditable="true"]')
    const inDialog = !!target?.closest('dialog, [role="dialog"]')
    const browserActive = Boolean(browserWorkspace || target?.closest('[data-browser-surface]'))
    const browserOverlayOpen = paletteOpen || Boolean(panel) || inDialog || browserStore.overlaySuppressed
    if (browserFeature.enabled && browserActive && !browserOverlayOpen && !studioView && isBrowserPinShortcut(event)) {
      if (routeBrowserShortcut(browserStore, event, {
        enabled: browserFeature.enabled,
        active: browserActive,
        overlayOpen: browserOverlayOpen,
        studioViewOpen: Boolean(studioView),
        typing,
      })) {
        return
      }
    }
    if (recorderEnabled && event.metaKey && event.shiftKey && !event.ctrlKey && !event.altKey &&
        event.code === 'KeyR' && !inDialog && !paletteOpen) {
      event.preventDefault()
      if (event.repeat || !recorderStore.stateReady) return
      const phase = recorderStore.state.state
      if (phase === 'idle' && recorderStore.capabilities?.supported) void recorderStore.startRecording()
      else if (phase === 'recording' || phase === 'paused') void stopAndOpenRecorder()
      return
    }
    if (mod && event.shiftKey && !event.altKey && (event.code === 'KeyM' || event.key.toLowerCase() === 'm') && voice.available) {
      event.preventDefault()
      if (!event.repeat) {
        if (voice.holdToTalk && !voice.active) {
          holdToTalkActive = true
          void chatVoice('hold')
        } else {
          void chatVoice('toggle')
        }
      }
      return
    }
    if (mod && event.shiftKey && !event.altKey && (event.key.toLowerCase() === 'p' || event.code === 'KeyP')) {
      event.preventDefault()
      if (!event.repeat) paletteOpen = !paletteOpen
      return
    }
    if (mod && event.shiftKey && !event.altKey && (event.key.toLowerCase() === 'b' || event.code === 'KeyB')) {
      event.preventDefault()
      if (!event.repeat) toggleStudio('benchmark')
      return
    }
    if (mod && event.shiftKey && !event.altKey && (event.key.toLowerCase() === 'd' || event.code === 'KeyD')) {
      event.preventDefault()
      if (!event.repeat) layout.selectRight('dictionary')
      return
    }
    if (event.key.toLowerCase() === 'l' && (event.metaKey || event.ctrlKey) && !event.shiftKey &&
        !event.altKey && !event.isComposing && !panel) {
      event.preventDefault()
      if (!event.repeat) toggleChat()
      return
    }
    if ((event.key === '\\' || event.code === 'Backslash') && mod && !event.shiftKey && !event.altKey && !panel) {
      event.preventDefault()
      if (!event.repeat) void toggleFiles()
      return
    }
    if (event.key.toLowerCase() === 's' && (event.metaKey || event.ctrlKey)) {
      if (browserWorkspace && browserStore.activeFile) {
        event.preventDefault()
        void browserStore.saveActiveFileNow()
        return
      }
      if (fileEditors.active || editor.draft) {
        event.preventDefault()
        void editor.flush()
        return
      }
    }
    // Text fields and dialogs keep plain keys; plugin shortcuts need a modifier there.
    if (routeBrowserShortcut(browserStore, event, {
      enabled: browserFeature.enabled,
      active: browserActive,
      overlayOpen: browserOverlayOpen,
      studioViewOpen: Boolean(studioView),
      typing,
    })) {
      return
    }
    if (paletteOpen || panel || (!mod && !event.altKey && (typing || inDialog))) return
    if (plugins.handleKeyboardEvent(event)) event.preventDefault()
  }

  function handleKeyup(event: KeyboardEvent) {
    if (!holdToTalkActive) return
    if (event.code === 'KeyM' || event.key.toLowerCase() === 'm' || event.key === 'Meta' || event.key === 'Control' || event.key === 'Shift') {
      releaseHoldToTalk()
    }
  }
</script>

{#snippet pluginViewSection(back: string)}
  {#if activePluginView && pluginDoc && !hostView}
    <section class="plugin-view" class:replace={replacing} aria-label={activePluginView.label}>
      <div class="plugin-view-bar">
        <span class="plugin-view-title" dir="auto">{activePluginView.label}</span>
        <button type="button" class="ghost sm" title={'Return to the ' + back.toLowerCase() + ' (Esc)'} onclick={() => void closePluginView()}>
          {back}
        </button>
      </div>
      {#if viewError}<p class="plugin-view-error" role="alert" dir="auto">{viewError}</p>{/if}
      {#key activePluginView.key}
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions (Escape inside the view returns to the open item.) -->
        <div class="plugin-view-host" tabindex="-1" role="region" aria-label={activePluginView.label}
          use:mountView={{ entry: activePluginView, doc: pluginDoc }}
          onkeydown={event => {
            if (event.key === 'Escape' && !event.defaultPrevented && replacing) {
              event.preventDefault()
              void closePluginView()
            }
          }}></div>
      {/key}
    </section>
  {/if}
{/snippet}

<svelte:window onfocus={() => { if (recorderEnabled) void recorderStore.syncState() }} bind:innerWidth={windowWidth} onkeydown={shortcuts} onkeyup={handleKeyup} onblur={releaseHoldToTalk} oncontextmenu={event => {
  if (contextMenu.current && !(event.target instanceof Element && event.target.closest('.context-menu'))) {
    contextMenu.close(false)
  }
  // Text fields keep the native editing menu; other surfaces offer their own menus.
  if (!(event.target instanceof Element) || !event.target.closest('input, textarea, [contenteditable="true"]')) event.preventDefault()
}} />

<div class="app" lang="en" dir="ltr" data-theme={settings.appearance.theme}
  style:--accent-light={settings.accent.light}
  style:--accent-dark={settings.accent.dark}
  style:--accent-fill={settings.accent.fill}
  style:--ui-font={settings.uiFontStack}
  style:--writing-font={settings.fontStack}
  style:--writing-size={settings.appearance.fontSize + 'px'}
  style:--writing-leading={String(settings.appearance.lineHeight)}>
  <div class="workspace-region">
    <AppearanceRequests />
    <DesignRenderRequests />
    <!-- Docks, the centre column and chat. Studio views show inside the centre column, never over the sidebars. -->
    <div class="workspace-scroll" dir="ltr">
      <div class="workspace" role="presentation" style:min-inline-size={workspaceMinWidth + 'px'} bind:this={workspaceSurface} ondragover={dragOver} ondrop={dropPanel}
        ondragleave={event => {
          if (!(event.relatedTarget instanceof Node) || !workspaceSurface.contains(event.relatedTarget)) drop = null
        }}>
        {#each workspaceItems as item (item.id)}
          {#if item.id === 'canvas'}
            <!-- Keep access to file tools when Projects is hidden. -->
            <div class="canvas-column" data-recorder-zone="workspace">
              {#if !layout.visible('files')}{@render workspaceTools()}{/if}
              <div class="canvas-stage" style:--overlay-chat-inset={overlayChatInset + 'px'}>
                <WorkingAgentIndicator projectId={studio.projectId}
                  projectName={id => studio.cards.find(card => card.projectId === id)?.name || 'Other project'}
                  documentName={id => studio.documents.find(doc => doc.id === id)?.title}
                  onfocusagent={focusAgent} />
                <!-- A studio view fills the main content area; both sidebars stay in reach beside it. -->
                {#if studioView}
                  <div class="studio-stage">
                    {#if studioView === 'plugins'}
                      {#if pluginsView.component}
                        <pluginsView.component onclose={() => { studioView = null }} onbuild={() => void buildPlugin()} />
                      {/if}
                    {:else if studioView === 'settings'}
                      {#if settingsView.component}
                        <settingsView.component bind:this={settingsPanel} bind:section={settingsSection} {onOpenChatThread}
                          onruntimeschange={status => sheetWorkspace?.handleRuntimeStatusChange(status)}
                          onclose={() => { studioView = null }} />
                      {/if}
                    {:else if studioView === 'benchmark'}
                      {#if benchmarkView.component}<benchmarkView.component onclose={() => { studioView = null }} />{/if}
                    {/if}
                  </div>
                {/if}
                {#if pluginTab && !hostWorkspaceTab}<div class="tab-slot" hidden={!!studioView} inert={!!studioView}><PluginWorkspacePage tab={pluginTab} /></div>{/if}
                {#if hostWorkspaceTab && !studioView}
                  {@const HostTab = hostWorkspaceTabs[hostWorkspaceTab.key].component}
                  {#if HostTab}<div class="tab-slot"><HostTab onswitchtosidepane={dockBrowserToSidePane} onopensidebar={() => layout.open(RECORDER_PANEL_KEY)} /></div>{/if}
                {/if}
                <!-- The open item stays mounted under a plugin page or studio view, so it keeps its state and unsaved edits. -->
                <div class="canvas-workspace" hidden={!!pluginTab || !!studioView} inert={!!pluginTab || !!studioView}>
                  <div class="canvas-primary">
                    {#if fileEditors.active}
                      {#key fileEditors.active}
                        <PluginFileEditorHost session={fileEditors.active} onplugins={() => { studioView = 'plugins' }} />
                      {/key}
                    {:else}
                    {#if showReturnToCanvas && canvasStatus.returnToCanvas}
                      {@const back = canvasStatus.returnToCanvas}
                      <div class="canvas-return-bar" role="region" aria-label="Return to canvas">
                        <button type="button" class="canvas-return-pill" title={'Return to ' + back.canvasTitle}
                          disabled={studio.switching} onclick={() => void returnToCanvasBoard()}>
                          <ArrowLeft size={14} strokeWidth={1.85} aria-hidden="true" />
                          <span>Back to <bdi dir="auto">{back.canvasTitle}</bdi></span>
                        </button>
                        <button type="button" class="ghost icon canvas-return-dismiss" aria-label="Dismiss return to canvas" title="Dismiss"
                          onclick={() => canvasStatus.clearReturnToCanvas()}>
                          <X size={13} strokeWidth={1.85} aria-hidden="true" />
                        </button>
                      </div>
                    {/if}
                    {#if editor.draft && studio.importNoticeId === editor.draft.document.id}
                      <ImportNotice kind={editor.draft.document.kind} onclose={() => { studio.importNoticeId = '' }} />
                    {/if}
                    <main class="writing-pane" class:deck-pane={isPresentation} class:grid-pane={isSpreadsheet} class:canvas-pane={isCanvas || isDesign} bind:this={writingSurface} dir="ltr"
                      hidden={!!pluginTab || !!studioView} inert={!!pluginTab || !!studioView}>
                  {#if studio.error}
                    <div class="workspace-error">
                      <p role="alert">{studio.error}</p>
                      <button class="ghost" onclick={() => { studio.error = ''; void studio.refresh() }}>{t('retry')}</button>
                    </div>
                  {/if}
                  {#if studio.importError}
                    <div class="workspace-error">
                      <p role="alert" dir="auto">{studio.importError}</p>
                      <button class="ghost" onclick={() => { studio.importError = '' }}>{t('close')}</button>
                    </div>
                  {/if}
                  {#if editor.draft && isPresentation}
                    {@const document = editor.draft.document}
                    {#key document.id}
                      <!-- A plugin view may sit beside the deck or in its place; without one the wrappers take no part in the layout. -->
                      <div class="item-stage" class:split={itemView?.mode === 'split'}>
                        <div class="item-host" hidden={itemView?.mode === 'replace'}>
                          {#if deckView.component}
                            <deckView.component {document} disabled={editor.locked || studio.switching || aiLocked}
                              onreview={() => { panel = 'conflict' }} mediaVersion={studio.mediaRevision}
                              onsetup={openSetup} onexported={(file: { path: string; filename: string }) => { exported = file }} />
                          {/if}
                        </div>
                        {#if itemView}{@render pluginViewSection('Slides')}{/if}
                      </div>
                    {/key}
                  {:else if editor.draft && isSpreadsheet}
                    {@const document = editor.draft.document}
                    {#key document.id}
                      <div class="item-stage" class:split={itemView?.mode === 'split'}>
                        <div class="item-host" hidden={itemView?.mode === 'replace'}>
                          {#if spreadsheetView.component}
                            <spreadsheetView.component bind:this={sheetWorkspace} documentId={document.id} title={document.title} version={document.version}
                              locked={aiLocked || editor.locked || studio.switching} onexported={file => { exported = file }} />
                          {/if}
                        </div>
                        {#if itemView}{@render pluginViewSection('Sheets')}{/if}
                      </div>
                    {/key}
                  {:else if editor.draft && isDesign}
                    {@const document = editor.draft.document}
                    {#key document.id}
                      <div class="item-stage" class:split={itemView?.mode === 'split'}>
                        <div class="item-host" hidden={itemView?.mode === 'replace'}>
                          {#if designView.component}
                            <designView.component bind:this={designWorkspace} documentId={document.id} inset={overlayChatInset}
                              listedVersion={studio.documents.find(doc => doc.id === document.id)?.version ?? document.version}
                              mediaVersion={studio.mediaRevision} readOnly={aiLocked || editor.locked || studio.switching}
                              onhistory={openCanvasHistory} oninspect={inspectDesign} onexported={file => { exported = file }} />
                          {/if}
                        </div>
                        {#if itemView}{@render pluginViewSection('Design')}{/if}
                      </div>
                    {/key}
                  {:else if editor.draft && isCanvas}
                    {@const document = editor.draft.document}
                    {#key document.id}
                      <div class="item-stage" class:split={itemView?.mode === 'split'}>
                        <div class="item-host" hidden={itemView?.mode === 'replace'}>
                          {#if canvasView.component}
                            <canvasView.component
                              bind:this={canvasWorkspace}
                              documentId={document.id}
                              title={document.title}
                              listedVersion={document.version}
                              {vaultPath}
                              mediaVersion={studio.mediaRevision}
                              readOnly={aiLocked || editor.locked || studio.switching}
                              onhistory={openCanvasHistory}
                              onopenlink={(action: CanvasLinkAction) => void openCanvasLink(action)}
                              onimported={(docId: string) => void handleCanvasImported(docId)}
                            />
                          {/if}
                        </div>
                        {#if itemView}{@render pluginViewSection('Canvas')}{/if}
                      </div>
                    {/key}
                  {:else if editor.draft}
                    {@const document = editor.draft.document}
                    {#key document.id}
                      <div class="doc-stage" class:split={activePluginView?.mode === 'split'} class:reading={editor.pagesView && !hostView && !replacing}>
                      <article class="sheet" class:ai-frame={aiLocked || !!aiGlow.page} data-ai={aiGlow.page ?? 'work'}
                        hidden={!!hostView || replacing || editor.pagesView} aria-busy={aiLocked}>
                        <fieldset class="canvas" disabled={editor.locked || studio.switching || aiLocked} aria-label={t('document')}>
                          {#if editor.view === 'source' && !aiLocked}
                            <SourceEditor value={document.body} disabled={editor.locked || studio.switching || aiLocked} />
                          {:else}
                            <ThaanaEditor bind:this={livePreview} {toolsOpen} documentId={document.id} documentVersion={document.version} title={document.title} value={document.body}
                              layout={document.layout}
                              direction={normalizeDocumentDirection(document.direction)}
                              disabled={editor.pagesView || editor.locked || studio.switching || aiLocked} onoutline={docks.some(dock => dock.id === 'outline') || rightPanel?.id === 'outline' ? updateOutline : undefined}
                              oninput={(body, meta) => editor.editDocument({ body }, meta)} onsetup={openSetup} />
                          {/if}
                        </fieldset>
                      </article>
                      {#if editor.pagesView && !hostView && !replacing}
                        <PagePreview documentId={document.id} documentVersion={document.version} body={document.body} layout={document.layout} title={document.title}
                          direction={normalizeDocumentDirection(document.direction)} htmlCss={document.htmlCss ?? ''}
                          baseFonts={{ dhivehiFont: settings.appearance.dhivehiFontFamily, englishFont: settings.appearance.englishFontFamily, lineHeight: settings.appearance.lineHeight }} />
                      {/if}
                      {@render pluginViewSection('Editor')}
                      </div>
                      {#each hostEntries as entry (entry.key)}
                        {@const HostView = hostViews[entry.key].component}
                        {#if HostView}<HostView documentId={document.id} visible={hostView === entry} onsetup={openSetup} />{/if}
                      {/each}
                    {/key}
                  {:else if !studio.loading && !studio.switching && !pendingOpen}
                    <!-- A mode with nothing in it yet: the same shell, one action. -->
                    <EmptyCanvas mode={workspaceMode.core} oncreated={() => void created()} ontemplates={() => { panel = 'templates' }} />
                  {/if}
                    </main>
                    <!-- Docs always has its status strip. Slides, Sheets and Canvas get one only for plugin items that ask for them. -->
                    {#if editor.draft && !pluginTab && !studioView}
                      <Status mode={isPresentation ? 'presentations' : isSpreadsheet ? 'spreadsheets' : isDesign ? 'designs' : isCanvas ? 'canvases' : 'documents'}
                        {toolsOpen} ontoggletools={canShowTools ? toggleDocumentTools : undefined}
                        exportMenu={masthead?.documentExport()} formatting={livePreview?.formattingControls()} actions={masthead?.documentControls()} />
                    {/if}
                    {/if}
                  </div>
                  {#if showBrowserSidePane && browserSidePaneView.component}
                    <div class="browser-pane-slot" style:--browser-pane-width={`${browserStore.sidePaneWidth}px`}>
                      <browserSidePaneView.component
                        onpoptotab={() => browserStore.popToWorkspaceTab()}
                        onclose={() => browserStore.closeSidePane()}
                      />
                    </div>
                  {/if}
                </div>
                {#if plugins.safeMode.active}
                  <div class="safe-mode" data-browser-cutout="10" role="status" style:--overlay-chat-inset={overlayChatInset + 'px'}>
                    <ShieldAlert size={15} aria-hidden="true" />
                    <span class="safe-mode-label">Safe Mode</span>
                    <span class="safe-mode-text">
                      {plugins.safeMode.reason === 'crash_guard' ? 'Edzet did not start cleanly twice. Added plugins are paused.' : 'Added plugins are paused.'}
                    </span>
                    <button type="button" class="ghost sm" title="Review plugins in Plugins Studio" onclick={() => { studioView = 'plugins' }}>Open Plugins</button>
                    <button type="button" class="ghost sm" title="Resume the paused plugins now" disabled={leavingSafeMode} onclick={() => void exitSafeMode()}>Exit Safe Mode</button>
                  </div>
                {/if}
                <div class="canvas-notices-anchor" bind:clientWidth={canvasNoticesWidth} style:--overlay-chat-inset={overlayChatInset + 'px'}>
                  <div class="canvas-notices">
                    <PluginToasts />
                    {#if exported && exportToast.component}
                      {#key exported}
                        <exportToast.component file={exported} {platform} onclose={() => { exported = null }} />
                      {/key}
                    {/if}
                    {#if plugins.activePublish}
                      {@const job = plugins.activePublish}
                      <div class="publish-strip" data-browser-cutout="10" role="status" aria-live="polite">
                        <span class="publish-label" dir="auto">{job.label}</span>
                        <span class="publish-state" dir="auto">
                          {job.status === 'running' ? (job.message || 'Publishing') + (job.fraction !== null ? ' · ' + Math.round(job.fraction * 100) + '%' : '')
                            : job.status === 'done' ? job.message || 'Published' : job.status === 'failed' ? job.message || 'Publishing failed' : 'Cancelled'}
                        </span>
                        {#if job.status === 'done' && job.url}<span class="publish-url" dir="ltr" title={job.url}>{job.url}</span>{/if}
                        {#if job.status === 'running'}
                          <button type="button" class="ghost sm" title="Cancel publishing" onclick={() => job.cancel()}>Cancel</button>
                        {:else}
                          <button type="button" class="ghost sm icon" aria-label="Dismiss" title="Dismiss" onclick={() => plugins.dismissPublish()}>
                            <X size={14} strokeWidth={1.75} />
                          </button>
                        {/if}
                      </div>
                    {/if}
                  </div>
                </div>
                {#if followOffer && followOffer.projectId === studio.projectId && followToast.component}
                  {@const offer = followOffer}
                  <followToast.component title={offer.title} kind={offer.kind} created={offer.created}
                    onopen={() => void openFollowed(offer.documentId, offer.projectId)} onclose={() => { followOffer = null }} />
                {/if}
              </div>
            </div>
          {:else}
            {@const pluginPanel = plugins.panels.find(panel => panel.dockId === item.id)}
            <div class="dock-slot" data-recorder-zone="sidebar">
              <DockPanel id={item.id} side={item.side} width={item.width} label={pluginPanel?.title}
                heading={item.id === 'files' ? vaultHeading : undefined} ondrag={startDrag} ondragend={endDrag}>
                {#if item.id === 'files'}
                  {@render projectFiles()}
                {:else if item.id === 'outline'}
                  <OutlinePanel headings={outlineHeadings} onjump={start => void jumpToHeading(start)} />
                {:else if item.id === 'dictionary'}
                  {#if dictionaryPanel.component}<dictionaryPanel.component />{/if}
                {:else if item.id === 'citations'}
                  {#if citationsPanel.component}<citationsPanel.component onJumpToLine={jumpToCitation} onInsertCitation={insertCitation} />{/if}
                {:else if recorderEnabled && isRecorderPanelKey(pluginPanel?.key)}
                  {#if recorderSidebarView.component}<recorderSidebarView.component onopenstudio={openRecorderStudioTab} />{/if}
                {:else if pluginPanel}
                  {#key pluginPanel}<PluginPanel panel={pluginPanel} />{/key}
                {/if}
              </DockPanel>
              {#if item.id === 'files'}{@render workspaceTools()}{/if}
            </div>
          {/if}
        {/each}

        {#if drop}<div class="dock-indicator" style:left={drop.offset + 'px'} aria-hidden="true"></div>{/if}
      </div>
    </div>

    <!-- One full-height right sidebar: Chat, or a right-side panel in its place at the same width.
         Chat stays mounted while collapsed or covered, keeping active turns and subscriptions alive. -->
    <div class="chat-sidebar" data-recorder-zone="chat" class:open={layout.rightOpen} class:overlay={chatOverlay} bind:clientWidth={chatSidebarWidth} style:--rail-width={railWidth + 'px'}>
      {#if rightPanel?.id === 'files'}{@render workspaceTools()}{/if}
      <BottomChat bind:this={chat} open={chatOpen} sidebarOpen={layout.rightOpen}
        canvasWidth={browserWorkspace ? BROWSER_COMFORT_MIN : undefined} reservedWidth={chatOverlay ? railWidth + rightToolWidth : dockWidth} overlay={chatOverlay}
        onremote={() => { if (!chatOpen) layout.selectRight('chat') }} onclose={toggleChat} onsetup={openSetup}
        panel={inspectorOpen || rightPanel ? rightView : undefined} panelTitle={inspectorOpen ? 'Design Inspector' : rightPanel ? railLabel(rightPanel.id) : ''}
        panelHeading={rightPanel?.id === 'files' ? vaultHeading : undefined}
        panelIcon={inspectorOpen ? SlidersHorizontal : rightPanel ? railIcon(rightPanel.id) : undefined}
        onpanelclose={() => { if (inspectorOpen) layout.selectRight('design'); else if (rightPanel) layout.selectRight(rightPanel.id) }} />
    </div>
    <nav class="right-rail" aria-label="Right sidebar">
      <button id="chat-toggle" type="button" class="rail-button" aria-controls="bottom-chat" aria-expanded={chatOpen} title="Chat" aria-label="Chat" aria-pressed={chatOpen}
        onclick={toggleChat}>
        <MessageSquare size={17} strokeWidth={1.75} />
      </button>
      {#if designActive}
        <button type="button" class="rail-button" title="Design Inspector" aria-label="Design Inspector"
          aria-pressed={inspectorOpen} onclick={() => layout.selectRight('design')}><SlidersHorizontal size={17} strokeWidth={1.75}/></button>
      {/if}
      {#each railPanels as item (item.id)}
        {@const Icon = railIcon(item.id)}
        {@const pluginPanel = railPanel(item.id)}
        <button type="button" class="rail-button" class:indicator-active={Boolean(pluginPanel?.active)}
          data-tone={pluginPanel?.tone} title={railTooltip(item.id)} aria-label={railAriaLabel(item.id)}
          aria-pressed={layout.rightOpen && layout.rightActive === item.id} onclick={() => layout.selectRight(item.id)}>
          <Icon size={17} strokeWidth={1.75} />
        </button>
      {/each}
    </nav>
  </div>

  {#snippet workspaceTools()}
    <Masthead bind:toolsExpanded {toolWidth} onphone={openPhone} bind:this={masthead} {toolsOpen} {studioView} studioViewTitle={studioViewTitle(studioView)} ontoggleplugins={() => toggleStudio('plugins')}
      ontogglesettings={toggleSettings}
      ontogglebenchmark={() => toggleStudio('benchmark')} ontogglebrowser={toggleBrowserSidePane}
      active={!!editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas && !pluginTab}
      deck={isPresentation && !pluginTab} sheet={isSpreadsheet && !pluginTab} canvas={isCanvas && !pluginTab} design={isDesign && !pluginTab} page={mastheadPage}
      oncanvasexport={() => canvasWorkspace?.openExport()}
      oncanvasundo={() => canvasWorkspace?.undo()}
      oncanvasredo={() => canvasWorkspace?.redo()}
      onreview={() => { panel = 'conflict' }}
      onmailmerge={() => { if (editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas) panel = 'mailmerge' }}
      onopen={value => { panel = value }} onexported={file => { exported = file }} />
  {/snippet}
  {#snippet projectFiles()}
    <DocumentTree onmode={changeMode} onreview={() => { panel = 'conflict' }} viewActive={!!studioView} onselectitem={() => { markUserNavigation(); studioView = null }}
      onselectbrowser={id => void openBrowserFile(id)}
      oncreatebrowser={folderId => void createBrowserFileInVault(folderId)}
      onexportcanvas={() => canvasWorkspace?.openExport()}
      ontemplates={() => { panel = 'templates' }}
      onimport={() => void importDocuments()} onexported={file => { exported = file }} />
  {/snippet}

  {#snippet rightView()}
    {#if inspectorOpen}
      {#if inspectorView.component && designWorkspace}<inspectorView.component d={designWorkspace.controller()} />{/if}
    {:else if rightPanel?.id === 'files'}
      {@render projectFiles()}
    {:else if rightPanel?.id === 'outline'}
      <OutlinePanel headings={outlineHeadings} onjump={start => void jumpToHeading(start)} />
    {:else if rightPanel?.id === 'dictionary'}
      {#if dictionaryPanel.component}<dictionaryPanel.component />{/if}
    {:else if rightPanel?.id === 'citations'}
      {#if citationsPanel.component}<citationsPanel.component onJumpToLine={jumpToCitation} onInsertCitation={insertCitation} />{/if}
    {:else if recorderEnabled && isRecorderPanelKey(rightPluginPanel?.key)}
      {#if recorderSidebarView.component}<recorderSidebarView.component onopenstudio={openRecorderStudioTab} />{/if}
    {:else if rightPluginPanel}
      {#key rightPluginPanel}<PluginPanel panel={rightPluginPanel} />{/key}
    {/if}
  {/snippet}
  {#snippet vaultHeading()}<FolderCardsHeading />{/snippet}
  <ContextMenu />
  <SendToCanvasModal onopencanvas={(canvasId, objectId) => void openCanvasFromToast(canvasId, objectId)} />

  <PluginModalHost />
  {#if paletteOpen && commandPalette.component}
    <commandPalette.component open={paletteOpen} onclose={() => { paletteOpen = false }}
      onopenappearance={showAppearance}
      onopenbenchmark={() => toggleStudio('benchmark')}
      onopendictionary={() => layout.open('dictionary')}
      onopentemplates={studio.project ? () => { panel = 'templates' } : undefined}
      onnewcanvas={studio.projectId ? () => void createNewCanvasFromCommand() : undefined}
      oncanvasinsert={isCanvas && canvasWorkspace ? () => canvasWorkspace?.openInsert?.() : undefined}
      oncanvasexport={isCanvas && canvasWorkspace ? () => canvasWorkspace?.openExport() : undefined}
      oncanvasfit={isCanvas && canvasWorkspace ? () => canvasWorkspace?.fitAll?.() : undefined}
      oncanvasobjects={isCanvas && canvasWorkspace ? () => canvasWorkspace?.toggleObjectList?.() : undefined}
      onaddtocanvas={editor.draft && !isCanvas ? addCurrentFileToCanvas : undefined}
      onvoicedictate={voice.available ? () => void chatVoice('toggle') : undefined}
      onvoicestop={voice.active ? () => void chatVoice('stop') : undefined}
      onvoicepicker={voice.available ? () => void chatVoice('picker') : undefined} />
  {/if}

  {#if pageStylesOpen && editor.pageSetup && editor.draft && pageStyles.component}
    <pageStyles.component open direction={editor.draft.document.direction} body={editor.draft.document.body} initialTab={editor.pageSetup} layout={editor.draft.document.layout ?? null} systemFonts={settings.systemFonts} fontsLoading={settings.fontsLoading}
      onOpenFonts={() => void settings.loadSystemFonts()}
      onPatchLayout={patch => { editor.patchLayout(patch) }} onApplyPreset={name => { editor.applyPreset(name) }}
      onClose={() => { editor.pageSetup = null }} />
  {/if}

  {#if updates.modalOpen && updateModal.component}<updateModal.component {updates} />{/if}

  {#if panel}
    <Modal title={titles[panel]} onclose={close}>
      {#if panel === 'templates'}{#if dialogs.templates.component}<dialogs.templates.component oncreated={() => void created()} />{:else}<p class="modal-loading" role="status">Loading…</p>{/if}
      {:else if panel === 'setup'}{#if dialogs.setup.component}<dialogs.setup.component focusHarness={setupFocusHarness}
          onopenplugins={() => { close(); studioView = 'plugins' }} />{:else}<p class="modal-loading" role="status">Loading…</p>{/if}
      {:else if panel === 'mcp'}{#if dialogs.mcp.component}<dialogs.mcp.component />{:else}<p class="modal-loading" role="status">Loading…</p>{/if}
      {:else if panel === 'mailmerge' && editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas}
        {#if dialogs.mailmerge.component}
          <dialogs.mailmerge.component
            documentId={editor.draft.document.id}
            documentTitle={editor.draft.document.title}
            documentVersion={editor.draft.document.version}
            projectId={editor.draft.document.projectId}
            onconfigured={() => { if (editor.draft) void editor.reconcile(editor.draft.document.id) }}
            onclose={close}
          />
        {:else}<p class="modal-loading" role="status">Loading…</p>{/if}
      {:else if dialogs.conflict.component}<dialogs.conflict.component ondone={close} />
      {:else}<p class="modal-loading" role="status">Loading…</p>{/if}
    </Modal>
  {/if}
</div>

<style>
  /* Full-height docks, canvas and chat. */
  .workspace-region { position: relative; display: flex; min-inline-size: 0; min-block-size: 0; block-size: 100%; }
  .workspace-scroll { flex: 1; min-inline-size: 0; block-size: 100%; overflow-x: auto; overflow-y: hidden; }
  .chat-sidebar { flex: none; display: flex; min-block-size: 0; max-inline-size: 100%; }
  .chat-sidebar:not(.open) { display: none; }
  /* Narrow windows, or docks that leave the canvas too little room: chat overlays the workspace instead of squeezing it. */
  .chat-sidebar.overlay { position: absolute; z-index: 4; inset-block: 0; inset-inline-end: var(--rail-width, 0px); max-inline-size: calc(100% - var(--rail-width, 0px)); box-shadow: var(--raise-popover); }
  @media (max-width: 900px) {
    .chat-sidebar { position: absolute; z-index: 4; inset-block: 0; inset-inline-end: var(--rail-width, 0px); max-inline-size: calc(100% - var(--rail-width, 0px)); box-shadow: var(--raise-popover); }
  }
  /* The far-right rail switches the right sidebar between Chat and right-side panels. */
  .right-rail {
    flex: none;
    z-index: 5;
    display: flex;
    flex-direction: column;
    align-items: center;
    overflow-y: auto;
    scrollbar-width: none;
    inline-size: var(--appearance-rail-width, 40px);
    block-size: 100%;
    padding-block: calc((var(--h-workspace-header) - var(--h-primary)) / 2);
    background: var(--chrome);
    border-inline-start: 1px solid var(--line);
  }
  .rail-button {
    position: relative;
    flex: none;
    display: grid;
    place-items: center;
    inline-size: 100%;
    block-size: var(--h-primary);
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: var(--muted);
  }
  .rail-button:hover { background: var(--hover); color: var(--ink); }
  .rail-button[aria-pressed='true'] { background: transparent; color: var(--accent); }
  .rail-button[aria-pressed='true']:hover { background: var(--hover); }
  .rail-button:active { background: var(--pressed); }
  .rail-button[aria-pressed='true']::before {
    content: '';
    position: absolute;
    inset-block: 7px;
    inset-inline-start: 0;
    inline-size: 2px;
    background: var(--accent);
  }
  .rail-button[data-tone='danger'] {
    color: var(--danger);
    background: color-mix(in srgb, var(--danger) 14%, transparent);
  }
  .rail-button[data-tone='danger']:hover {
    color: var(--danger);
    background: color-mix(in srgb, var(--danger) 20%, transparent);
  }
  .rail-button[data-tone='danger'][aria-pressed='true'] {
    color: var(--danger);
    background: color-mix(in srgb, var(--danger) 14%, transparent);
  }
  .rail-button[data-tone='danger'][aria-pressed='true']::before {
    background: var(--danger);
  }
  .rail-button[data-tone='accent'] {
    color: var(--accent);
    background: var(--selection);
  }
  .rail-button[data-tone='accent']:hover {
    color: var(--accent);
    background: color-mix(in srgb, var(--accent-solid) 18%, transparent);
  }
  .rail-button[data-tone='accent'][aria-pressed='true'] {
    color: var(--accent);
    background: var(--selection);
  }
  .rail-button.indicator-active :global(svg) {
    animation: rail-indicator-pulse 1.8s ease-in-out infinite;
  }
  @keyframes rail-indicator-pulse {
    0%, 100% { opacity: 1; }
    50% { opacity: 0.45; }
  }
  @media (prefers-reduced-motion: reduce) {
    .rail-button.indicator-active :global(svg) { animation: none; }
  }
  @media print { .right-rail { display: none; } }
  .workspace { display: flex; inline-size: 100%; block-size: 100%; }

  /* The canvas column holds the desk and the status strip. */
  .canvas-column { flex: 1 1 0; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column; }
  .canvas-stage { position: relative; isolation: isolate; flex: 1; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column;
    container-type: inline-size; container-name: canvas; }
  /* Plugins, Benchmark and any later studio view: the main content area under the top bar, between the sidebars. */
  .studio-stage { flex: 1; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column; background: var(--frame); }
  .tab-slot { display: contents; }
  .tab-slot[hidden] { display: none; }
  .canvas-workspace { position: relative; flex: 1; min-inline-size: 0; min-block-size: 0; display: flex; }
  .canvas-workspace[hidden] { display: none; }
  .canvas-primary { flex: 1 1 0; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column; }
  .browser-pane-slot {
    flex: none;
    display: flex;
    inline-size: min(var(--browser-pane-width, 460px), 55%, calc(100% - 280px));
    min-inline-size: min(300px, 100%);
    min-block-size: 0;
  }
  @container canvas (max-width: 680px) {
    .browser-pane-slot {
      position: absolute;
      inset-block: 0;
      inset-inline-end: 0;
      z-index: 3;
      inline-size: min(var(--browser-pane-width, 460px), 100%);
      max-inline-size: 100%;
      box-shadow: var(--raise-popover);
    }
  }
  .writing-pane { flex: 1; min-block-size: 0; overflow-wrap: anywhere; }
  .writing-pane:has(> :global(.empty-canvas)) { padding-inline-end: var(--overlay-chat-inset, 0px); }
  .writing-pane.deck-pane { display: flex; flex-direction: column; min-block-size: 0; overflow: hidden; }
  .writing-pane.grid-pane { overflow: hidden; }
  .writing-pane.canvas-pane { display: flex; flex-direction: column; min-block-size: 0; overflow: hidden; }

  .canvas-return-bar {
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 6px calc(12px + var(--overlay-chat-inset, 0px)) 0 12px;
  }
  .canvas-return-pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-inline-size: min(26rem, calc(100% - 36px));
    min-block-size: 28px;
    padding: 0 10px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--pill);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
  }
  .canvas-return-pill span {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .canvas-return-pill:hover:enabled { background: var(--hover); }
  .canvas-return-pill:focus-visible { outline: none; background: var(--selection); color: var(--accent); }
  .canvas-return-dismiss {
    flex: none;
    inline-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border-radius: 999px;
    color: var(--muted);
  }
  .canvas-return-dismiss:hover:enabled { color: var(--ink); }
  @media print { .canvas-return-bar { display: none; } }

  .sheet.ai-frame { position: relative; }
  .sheet.ai-frame::after { border-radius: inherit; }

  /* Plugin document views, in place of the editor or beside it. */
  .doc-stage { display: contents; }
  /* Reading view hosts a sandboxed srcdoc iframe: keep a real flex box (not display: contents)
     so Chromium never detaches the subframe layout tree on srcdoc updates, and fill split views. */
  .doc-stage.reading:not(.split) { flex: 1 1 auto; display: flex; flex-direction: column; min-inline-size: 0; min-block-size: 0; }
  .doc-stage.split.reading { flex: 1 1 auto; min-block-size: 0; block-size: 100%; align-items: stretch; }
  /* The deck and the grid lay themselves out in the pane. Their wrappers only
     matter while a plugin view is open beside them or in their place. */
  .item-stage, .item-host { display: contents; }
  .item-host[hidden] { display: none; }
  .item-stage.split { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); flex: 1; min-block-size: 0; block-size: 100%; }
  .item-stage.split > .item-host { display: flex; flex-direction: column; min-inline-size: 0; min-block-size: 0; overflow: hidden; }
  .item-stage > .plugin-view { flex: 1; min-block-size: 0; }
  .item-stage.split > .plugin-view { max-block-size: calc(100% - 32px); overflow: hidden; }
  @media (max-width: 900px) {
    .item-stage.split { grid-template-columns: minmax(0, 1fr); grid-template-rows: minmax(0, 1fr) minmax(0, 1fr); }
  }
  .doc-stage.split { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 16px; align-items: start; }
  @media (max-width: 900px) { .doc-stage.split { grid-template-columns: minmax(0, 1fr); } }
  .plugin-view { display: flex; flex-direction: column; min-inline-size: 0; min-block-size: 240px; margin: 16px;
    border-radius: 10px; background: var(--paper); box-shadow: 0 0 0 1px var(--line); }
  .plugin-view.replace { min-block-size: calc(100% - 32px); }
  .doc-stage.split .plugin-view { position: sticky; top: 16px; max-block-size: calc(100vh - 140px); }
  /* A narrow canvas (docks or chat open) stacks the plugin view under the document. */
  @container canvas (max-width: 760px) {
    .doc-stage.split { grid-template-columns: minmax(0, 1fr); }
    .doc-stage.split .plugin-view { position: static; max-block-size: none; }
  }
  .plugin-view-bar { display: flex; align-items: center; gap: 8px; padding: 6px 10px; border-block-end: 1px solid var(--line);
    font-size: var(--fs-13); color: var(--muted); }
  .plugin-view-title { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .plugin-view-host { flex: 1; min-block-size: 0; overflow: auto; outline: none; }
  .plugin-view-error { margin: 10px; padding: 8px 10px; border-radius: 8px; background: var(--danger-tint); color: var(--danger); }
  @media print { .plugin-view { display: none; } }

  .canvas-notices-anchor { position: relative; flex: none; inline-size: 100%; block-size: 0; z-index: 5; pointer-events: none; }
  .canvas-notices {
    position: absolute;
    inset-block-end: 12px;
    inset-inline: 12px calc(12px + var(--overlay-chat-inset, 0px));
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    pointer-events: none;
  }
  .canvas-stage:has(.canvas-workspace:not([hidden]) :global(.studio-status)) .canvas-notices { inset-block-end: 40px; }
  .canvas-stage:has(.canvas-workspace:not([hidden]) :global(#document-tools)) .canvas-notices { inset-block-end: 82px; }
  .publish-strip { position: relative; flex: none; pointer-events: auto;
    display: flex; align-items: center; gap: 10px; max-inline-size: min(560px, 100%); padding: 6px 6px 6px 12px;
    border-radius: 10px; background: var(--surface); box-shadow: var(--raise-1), 0 0 0 1px var(--line); font-size: var(--fs-13); }
  .publish-label { font-weight: 600; }
  .safe-mode { position: absolute; z-index: 5; inset-block-start: 12px; inset-inline: 12px calc(12px + var(--overlay-chat-inset, 0px)); margin-inline: auto; inline-size: fit-content;
    display: flex; align-items: center; gap: 8px; max-inline-size: min(640px, calc(100% - 24px - var(--overlay-chat-inset, 0px))); padding: 5px 6px 5px 10px;
    border-radius: 10px; background: var(--surface); box-shadow: var(--raise-1), 0 0 0 1px var(--line); font-size: var(--fs-13); }
  .canvas-stage:has(> :global(.agent-space)) .safe-mode { inset-block-start: 62px; }
  .safe-mode :global(svg) { flex: none; }
  .safe-mode-label { flex: none; font-weight: 600; }
  .safe-mode-text { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); }
  .safe-mode button { flex: none; }
  @media (max-width: 720px) { .safe-mode-text { display: none; } }
  @media print { .safe-mode, .canvas-notices-anchor { display: none; } }
  .publish-state, .publish-url { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); }

  /* DockPanel owns its chrome tone and inner hairline. */
  .dock-slot { display: contents; }

  .dock-indicator {
    position: absolute;
    z-index: 2;
    inset-block: 6px;
    inline-size: 14px;
    transform: translateX(-50%);
    pointer-events: none;
    border: 1px solid var(--accent);
    border-radius: 6px;
    background: var(--selection);
  }
  .modal-loading { margin: 0; padding: 24px 0; color: var(--muted); font-size: var(--fs-13); text-align: center; }
</style>
