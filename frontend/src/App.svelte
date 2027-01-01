<script lang="ts">
  import { Button, IconButton, PanelFrame, type Choice } from './lib/ui'
  import { chromeShader } from './lib/ui/chromeShader'
  import { Tooltip as BitsTooltip } from 'bits-ui'
  import { t } from './lib/i18n.svelte'
  import type { ScriptRuntimeStatus } from '../bindings/edzet/internal/spreadsheets/models'
  import ImportNotice from './lib/components/ImportNotice.svelte'
  import { onMount, tick, untrack, type Component, type Snippet } from 'svelte'
  import { Activity, ArrowLeft, FileDown, FileText, FolderTree, Globe, History, BookMarked, ListTree, MessageSquare, Palette, PanelLeft, PanelLeftOpen, PanelRightClose, PanelRightOpen, PenTool, Presentation, Puzzle, Sheet, SlidersHorizontal, ShieldAlert, VectorSquare, X } from '@lucide/svelte'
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
  import BottomChat, { type RightStackedItem } from './lib/ai/BottomChat.svelte'
  import { appearance } from './lib/appearance/index.svelte'
  import { BROWSER_COMFORT_MIN, CHAT_MIN_WIDTH, shouldCompactChat } from './lib/ai/chatLayout'
  import { focusUnlessInChat, isFocusInChat, preserveChatFocusInContainer } from './lib/ai/chatFocus'
  import WorkingAgentIndicator from './lib/ai/WorkingAgentIndicator.svelte'
  import { chatThreads } from './lib/stores/chatThreads.svelte'
  import { assistant } from './lib/stores/assistant.svelte'
  import ContextMenu from './lib/components/ContextMenu.svelte'
  import ControlsPanel from './lib/components/ControlsPanel.svelte'
  import { EXPORT_CHANNEL, type ExportBoard, type ExportMessage } from './lib/canvas/detachedExport'
  import { flushDockedBoard } from './lib/canvas/dockedBoards'
  import DockedFilePanel from './lib/components/DockedFilePanel.svelte'
  import DockPanel from './lib/components/DockPanel.svelte'
  import EdgePanelHost from './lib/components/EdgePanelHost.svelte'
  import PanelLayoutMenu from './lib/components/PanelLayoutMenu.svelte'
  import RowSplitter from './lib/components/RowSplitter.svelte'
  import ToolPanelBody from './lib/components/ToolPanelBody.svelte'
  import UsagePanel from './lib/components/UsagePanel.svelte'
  import DocumentTree from './lib/components/DocumentTree.svelte'
  import FolderCardsHeading from './lib/components/FolderCardsHeading.svelte'
  import { exportPlatform } from './lib/api/exports'
  import Masthead, { type Panel } from './lib/components/Masthead.svelte'
  import WinTitleBar from './lib/components/WinTitleBar.svelte'
  import { syncNativeTheme, winTitleBarHeight } from './lib/core/winChrome'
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
  import BrowserDownloadToasts from './lib/browser/BrowserDownloadToasts.svelte'
  import PluginToasts from './lib/components/PluginToasts.svelte'
  import PluginModalHost from './lib/components/PluginModalHost.svelte'
  import { voice } from './lib/voice/voiceController.svelte'
  import { coreReady } from './lib/core/capability'
  import {
    dockDetachedPanelBack,
    listDetachedPanelWindows,
    openDetachedPanelWindow,
    subscribeDetachedPanelChanges,
  } from './lib/core/detachedBridge'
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
  import { dhivehiFeature, DHIVEHI_PANEL_KEY, isDhivehiPanelKey } from './lib/dhivehi/feature.svelte'
  import { dhivehi } from './lib/stores/dhivehi.svelte'
  import { editor } from './lib/stores/editor.svelte'
  import {
    filePanelDocId,
    filePanelId,
    isDetachablePanelId,
    isFilePanelId,
    isPanelId,
    isWorkspaceTool,
    layout,
    minPanelWidth,
    type DetachablePanelId,
    type EdgeHostPanelId,
    type FilePanelId,
    type HorizontalHostZone,
    type HostZone,
    type LeftExtraId,
    type LeftSlotId,
    type PanelId,
    type RightView,
    type StackPosition,
    type WorkspaceTool,
  } from './lib/stores/layout.svelte'
  import { settings } from './lib/stores/settings.svelte'
  import { phone } from './lib/stores/phone.svelte'
  import { workspace, type Document } from './lib/api/workspace'
  import { studio } from './lib/stores/workspace.svelte'
  import UpdateButton from './lib/updater/UpdateButton.svelte'
  import { updates } from './lib/updater/updates.svelte'
  import { isPluginMode, kindInMode, modeForKind, workspaceMode, type WorkspaceMode } from './lib/stores/mode.svelte'
  import { BROWSER_WORKSPACE_MODE, isBrowserKind, lastOpened, pickForMode, rememberOpened } from './lib/modeOpen'
  import { connectAppearance, connectSchedules, connectSkills, leavesStudioView, modeChange, studioViewTitle, toggleStudioView, type SettingsSection, type StudioViewId } from './lib/studioView'

  // Electron's native theme is app-wide. Only the main window sets it, once preferences are ready.
  const theme = $derived(settings.appearance.theme)
  $effect(() => {
    if (settings.loaded) syncNativeTheme(theme)
  })

  /** The rail and sidebar header label for a right-side panel. */
  function filePanelDocument(id: FilePanelId) {
    const docId = filePanelDocId(id)
    return studio.documents.find(doc => doc.id === docId)
  }
  function fileIconForKind(kind: string | undefined) {
    if (kind === 'canvas') return VectorSquare
    if (kind === 'spreadsheet') return Sheet
    if (kind === 'presentation') return Presentation
    if (kind === 'design') return PenTool
    if (kind && isBrowserKind(kind)) return Globe
    return FileText
  }
  function railPanel(id: PanelId) {
    return plugins.panels.find(panel => panel.dockId === id)
  }
  function railIndicator(id: PanelId) {
    const panel = railPanel(id)
    if (panel && isRecorderPanelKey(panel.key) && hideActivityBar) {
      return { title: panel.title, icon: 'Video', tone: 'default', active: false, badgeText: '', tooltip: '' }
    }
    return panel
  }
  function railLabel(id: PanelId) {
    if (isFilePanelId(id)) return filePanelDocument(id)?.title || 'Document'
    if (id === 'files') return 'Projects'
    if (id === 'usage') return t('usageTitle')
    if (id === 'controls') return t('controlsPanel')
    if (id === 'outline') return t('outlinePanel')
    if (id === 'citations') return t('citationsPanel')
    return railPanel(id)?.title ?? id
  }
  function railTooltip(id: PanelId) {
    if (isFilePanelId(id)) return railLabel(id)
    if (id === 'citations') return 'Citations & Academic Integrity'
    if (id === 'usage') return 'AI Provider Usage & Quotas'
    if (id === 'controls') return 'Workspace Controls & Panels'
    const pluginPanel = railIndicator(id)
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
    if (isFilePanelId(id)) return fileIconForKind(filePanelDocument(id)?.kind)
    if (id === 'files') return FolderTree
    if (id === 'usage') return Activity
    if (id === 'controls') return SlidersHorizontal
    if (id === 'outline') return ListTree
    if (id === 'citations') return BookMarked
    return resolvePluginIcon(railIndicator(id)?.icon, 'PanelRight')
  }
  function edgePanelLabel(id: EdgeHostPanelId) {
    if (id === 'chat') return 'Chat'
    if (id === 'browser') return 'Browser'
    if (id === 'history') return 'History'
    if (id === 'export') return 'Export'
    if (id === 'appearance') return 'Appearance'
    if (id === 'canvas-options') return 'Canvas Options'
    if (id === 'plugin-menu') return 'Plugin Actions'
    return railLabel(id)
  }
  function edgePanelIcon(id: EdgeHostPanelId) {
    if (id === 'chat') return MessageSquare
    if (id === 'browser') return Globe
    if (id === 'history') return History
    if (id === 'export') return FileDown
    if (id === 'appearance') return Palette
    if (id === 'canvas-options') return SlidersHorizontal
    if (id === 'plugin-menu') return Puzzle
    return railIcon(id)
  }
  type DragSource =
    | { kind: 'left'; id: LeftSlotId }
    | { kind: 'right'; id: RightView }
    | { kind: 'edge'; id: EdgeHostPanelId; edge: HorizontalHostZone }
    | { kind: 'browser'; id: 'browser' }
  type DropRect = { x: number; y: number; w: number; h: number }
  type Drop2D =
    | { kind: 'left-col'; target?: PanelId; after?: boolean; rect: DropRect; label: string }
    | { kind: 'left-unstack-tool'; rect: DropRect; label: string }
    | { kind: 'left-stack'; target: LeftSlotId; position: StackPosition; rect: DropRect; label: string }
    | { kind: 'right-stack'; anchor?: RightView; position: StackPosition; rect: DropRect; label: string }
    | { kind: 'right-dock'; rect: DropRect; label: string }
    | { kind: 'bottom-edge'; index?: number; rect: DropRect; label: string }
    | { kind: 'top-edge'; index?: number; rect: DropRect; label: string }
  let toolsExpanded = $state(false)
  const toolWidth = $derived(toolsExpanded ? 164 : 40)
  const railWidth = $derived(2 * appearance.value('rail-width'))
  // Chat opens beside the workspace by default; a window too narrow for it starts with chat closed instead of covered.
  layout.rightOpen = !shouldCompactChat(window.innerWidth,
    layout.active.filter(item => item.visible && item.side === 'left' && item.id !== 'outline')
      .reduce((width, dock) => width + dock.width, untrack(() => toolWidth) + untrack(() => railWidth)))
  // Chat and right-side panels share one full-height right sidebar; chat is open while it is part of the visible stack.
  const chatOpen = $derived(layout.rightOpen && layout.rightStack.includes('chat') && !layout.isDetached('chat'))
  // One full-canvas utility view (Plugins, Settings) at a time, shown in the main content area.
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
  let workspaceRegionEl: HTMLDivElement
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
  let dragging = $state<DragSource | null>(null)
  let drop = $state<Drop2D | null>(null)
  // A plugin's workspace tab or page fills the canvas in place of the open item, which stays open beneath it.
  const pluginTab = $derived(workspaceMode.pluginTab ? plugins.workspaceTabs.find(tab => tab.key === workspaceMode.current) : undefined)
  // Only left docks sit beside the canvas; right-side panels show inside the right sidebar, and bottom/top panels sit in horizontal edge hosts.
  const dictionaryAvailable = $derived(Boolean(dhivehiFeature.panel))
  const leftPanels = $derived(layout.active.filter(item =>
    item.side === 'left' &&
    (!isDhivehiPanelKey(item.id) || dictionaryAvailable) &&
    layout.edgeZoneOf(item.id) === null &&
    !layout.isDetached(item.id) &&
    ((item.id !== 'outline' && item.id !== 'citations') || (editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas && !pluginTab)),
  ))
  let windowWidth = $state(window.innerWidth)
  let workspaceHeight = $state(0)
  const browserWorkspace = $derived(browserFeature.enabled && browserFeature.workspaceTabOpen && !studioView)
  const browserInHost = $derived(
    layout.edgeZoneOf('browser') !== null ||
    layout.rightStack.includes('browser') ||
    layout.leftExtras.includes('browser') ||
    layout.isDetached('browser'),
  )
  function isEdgePanelAvailable(id: EdgeHostPanelId): boolean {
    if (layout.isDetached(id)) return false
    if (id === 'browser') return browserFeature.enabled
    if (isDhivehiPanelKey(id)) return dictionaryAvailable
    if (isPanelId(id) && id.startsWith('plugin:')) return Boolean(railPanel(id))
    return true
  }
  const visibleBottomPanels = $derived(layout.bottomPanels.filter(isEdgePanelAvailable))
  const visibleBottomRatios = $derived(
    visibleBottomPanels.length === layout.bottomPanels.length
      ? layout.bottomRatios
      : visibleBottomPanels.map(() => 1 / Math.max(1, visibleBottomPanels.length)),
  )
  const visibleTopPanels = $derived(layout.topPanels.filter(isEdgePanelAvailable))
  const visibleTopRatios = $derived(
    visibleTopPanels.length === layout.topPanels.length
      ? layout.topRatios
      : visibleTopPanels.map(() => 1 / Math.max(1, visibleTopPanels.length)),
  )
  const leftExtras = $derived(layout.leftExtras.filter(isEdgePanelAvailable))
  const leftRailItems = $derived<(PanelId | LeftExtraId)[]>([
    'files', 'usage',
    ...leftPanels.map(item => item.id).filter(id => id !== 'files' && id !== 'usage' && id !== 'controls'),
    ...leftExtras,
  ])
  const controlsOpen = $derived(layout.visible('controls'))
  const controlsTitle = $derived.by(() => {
    const parts = [t('controlsPanel')]
    if (phone.state === 'connected') parts.push('Phone connected')
    else if (phone.state === 'disconnected') parts.push('Phone offline')
    if (updates.visible) parts.push('Update available')
    return parts.join(' · ')
  })

  const standaloneToolWidth = $derived(layout.tool && !layout.toolStacked ? layout.toolWidth : 0)
  const preferredLeft = $derived(layout.leftColumns(leftPanels.filter(item => layout.leftRequested(item)), leftExtras))
  const otherLeftWidth = $derived(preferredLeft.reduce((sum, column) =>
    sum + (column.hasFiles ? 0 : column.width), standaloneToolWidth))
  const docks = $derived(leftPanels.filter(item => layout.visible(item.id)).map(item => {
    const available = windowWidth - railWidth
    const limit = browserWorkspace && item.id === 'files' ? available - toolWidth - otherLeftWidth - 320 : available
    return { ...item, width: Math.min(item.width, Math.max(minPanelWidth, limit)) }
  }))
  const leftColumns = $derived(layout.leftColumns(docks, leftExtras))
  // Chat remains available on the rail even with all other panels hidden.
  const railPanels = $derived(layout.railPanels.filter(panel => !isDhivehiPanelKey(panel.id) || dictionaryAvailable))
  const visibleRightOrder = $derived.by(() => {
    const allowed = layout.rightStack.filter(view => {
      if (isDetachablePanelId(view) && layout.isDetached(view)) return false
      if (view === 'chat') return true
      if (view === 'design') return designActive
      if (view === 'browser') return browserFeature.enabled
      if (isWorkspaceTool(view)) return true
      return railPanels.some(item => item.id === view)
    })
    return allowed
  })
  const visibleRightRatios = $derived(
    visibleRightOrder.length === layout.rightStack.length
      ? layout.rightRatios
      : visibleRightOrder.map(() => 1 / Math.max(1, visibleRightOrder.length)),
  )
  // Guarantees strictly one live BrowserViewport owns native WebContentsView bounds at any time.
  const activeBrowserSurface = $derived.by<'workspace' | 'top' | 'bottom' | 'left' | 'right' | 'center-split' | 'none'>(() => {
    if (!browserFeature.enabled || layout.isDetached('browser')) return 'none'
    if (browserWorkspace) return 'workspace'
    if (visibleTopPanels.includes('browser')) return 'top'
    if (visibleBottomPanels.includes('browser')) return 'bottom'
    if (layout.leftSlotVisible('browser')) return 'left'
    if (layout.rightOpen && visibleRightOrder.includes('browser')) return 'right'
    if (browserStore.sidePaneOpen && !pluginTab && !studioView && !browserInHost) return 'center-split'
    return 'none'
  })
  const showBrowserSidePane = $derived(activeBrowserSurface === 'center-split')
  const rightPanelView = $derived(
    layout.rightOpen && visibleRightOrder.length > 0 && visibleRightOrder[0] !== 'chat' && visibleRightOrder[0] !== 'design'
      ? visibleRightOrder[0]
      : undefined,
  )
  const rightPanel = $derived(rightPanelView && isPanelId(rightPanelView) ? railPanels.find(item => item.id === rightPanelView) : undefined)
  const rightHasFiles = $derived(layout.rightOpen && visibleRightOrder.includes('files'))
  const contextualTools = $derived(!studioView && (browserWorkspace || (!pluginTab && !!editor.draft)))
  const visibleToolWidth = $derived(contextualTools && !rightHasFiles ? toolWidth : 0)
  const rightToolWidth = $derived(contextualTools && rightHasFiles ? toolWidth : 0)
  const visibleLeftSlots = $derived<LeftSlotId[]>([
    ...leftColumns.flatMap(column => column.slotIds),
    ...(standaloneToolWidth ? ['tools' as const] : []),
  ])
  const leftOpen = $derived(visibleLeftSlots.length > 0)
  const dockWidth = $derived(leftColumns.reduce((width, col) => width + col.width, visibleToolWidth + standaloneToolWidth) + railWidth + rightToolWidth)
  // Budget from preferred panels, independent of the temporary visibility overrides.
  $effect.pre(() => {
    const preferredFilesWidth = preferredLeft.find(column => column.hasFiles)?.width ?? 0
    const preferredToolsWidth = contextualTools ? toolWidth : 0
    const preferredLeftWidth = otherLeftWidth + preferredFilesWidth + preferredToolsWidth
    const preserveRight = isFocusInChat() || untrack(() => layout.rightOpen && layout.rightActive !== 'chat')
    if (!browserWorkspace) {
      const reserve = layout.centerSplitOrientation === 'vertical' ? 300 : showBrowserSidePane ? 600 : 300
      const needsRoom = (layout.tool && !layout.toolStacked) || (showBrowserSidePane && layout.centerSplitOrientation === 'horizontal')
      const compactFiles = windowWidth <= 560 || (needsRoom && windowWidth - preferredLeftWidth - railWidth < reserve)
      const budget = preferredLeftWidth - (compactFiles ? preferredFilesWidth : 0) + railWidth
      const browserHorizontalReserve = showBrowserSidePane && layout.centerSplitOrientation === 'horizontal' ? 320 : 0
      layout.setCompactPanels(compactFiles, shouldCompactChat(windowWidth, budget + browserHorizontalReserve), preserveRight)
      return
    }
    const remaining = windowWidth - railWidth - preferredLeftWidth - (layout.rightRequested ? CHAT_MIN_WIDTH : 0)
    const compactFiles = remaining < BROWSER_COMFORT_MIN
    const budgetDocks = preferredLeftWidth - (compactFiles ? preferredFilesWidth : 0) + railWidth
    layout.setCompactPanels(compactFiles, shouldCompactChat(windowWidth, budgetDocks), preserveRight)
  })
  // Reserve both rails and the minimum open Chat width before sizing the canvas.
  const remainingWidth = $derived(windowWidth - dockWidth - (layout.rightOpen && visibleRightOrder.length ? CHAT_MIN_WIDTH : 0))
  const canvasMinWidth = $derived(showBrowserSidePane && layout.centerSplitOrientation === 'horizontal'
    ? 600 : Math.min(320, Math.max(240, remainingWidth)))
  const workspaceMinWidth = $derived(dockWidth - railWidth - rightToolWidth + canvasMinWidth)
  const workspaceItems = $derived([
    ...leftColumns.map(column => ({ id: 'col:' + column.key, column })),
    { id: 'canvas' as const, column: undefined },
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
    const activeTextId = dhivehiFeature.enabled && textDocumentOpen ? (openDocument ?? '') : ''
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
    layoutOptions?: readonly Choice<string>[]
    onlayoutaction?: (action: string) => void
    onclose?: () => void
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

  function openDictionary() {
    if (!dictionaryAvailable) return
    if (layout.isDetached(DHIVEHI_PANEL_KEY)) focusOrDockDetached(DHIVEHI_PANEL_KEY)
    else layout.open(DHIVEHI_PANEL_KEY)
  }

  const recorderEnabled = $derived(recorderFeature.enabled)
  const hideActivityBar = $derived(recorderStore.state.hideFloatingHud &&
    (recorderStore.state.state === 'recording' || recorderStore.state.state === 'paused'))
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
    layout.closeBrowserPanel()
    changeMode(browserFeature.workspaceTab?.mode ?? BROWSER_TAB_MODE)
  }

  async function openBrowserFile(docId: string, { automatic = false } = {}) {
    if (automatic && !presence.followEnabled) return
    if (!automatic) {
      markUserNavigation()
      mainDocumentClosed = false
    }
    const navSeq = userNavSeq
    if (!browserFeature.enabled) {
      await studio.selectDocument(docId, automatic ? () => presence.followEnabled && navSeq === userNavSeq : undefined)
      return
    }
    studioView = null
    layout.closeBrowserPanel()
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
    mainDocumentClosed = false
    studioView = null
    layout.closeBrowserPanel()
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
    layout.closeBrowserPanel()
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
    if (studioView === 'settings') studioView = null
    else openSettings()
  }

  function openPlugins() {
    markUserNavigation()
    studioView = 'plugins'
  }

  function openPhone() {
    openSettings('phone')
  }

  function openBrowserSettings() {
    if (browserFeature.enabled) plugins.openPluginSettings(BROWSER_PLUGIN, 'browser')
  }

  function toggleBrowserSidePane() {
    if (!browserFeature.enabled) return
    if (layout.isDetached('browser')) {
      focusOrDockDetached('browser', true)
      return
    }
    if (layout.edgeZoneOf('browser') !== null) {
      layout.removeFromEdge('browser')
      browserStore.closeSidePane()
      return
    }
    if (layout.leftExtras.includes('browser')) {
      if (!layout.leftSlotVisible('browser')) { layout.selectLeft('browser'); return }
      layout.removeLeftExtra('browser')
      browserStore.closeSidePane()
      return
    }
    if (layout.rightStack.includes('browser')) {
      if (layout.rightOpen) {
        layout.closeRightView('browser')
        browserStore.closeSidePane()
      } else {
        layout.rightOpen = true
      }
      return
    }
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
  // the Browser workspace tab, cover it with a studio view, or have no active browser host.
  $effect(() => {
    if (!browserFeature.enabled) return
    if (!browserWorkspace && browserStore.surfaceMode === 'workspace') {
      untrack(() => browserStore.setSurfaceMode(activeBrowserSurface === 'none' ? 'hidden' : 'side-pane', { syncSidePaneOpen: false }))
    } else if (activeBrowserSurface === 'none' && browserStore.surfaceMode !== 'hidden') {
      untrack(() => browserStore.setSurfaceMode('hidden', { syncSidePaneOpen: false }))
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
  const hasBrowserOverlay = $derived(hasActiveAppOverlay({
    panel,
    paletteOpen,
    updateModalOpen: updates.modalOpen,
    pageStylesOpen,
    contextMenuOpen: contextMenu.occludesBrowser,
    pluginModalOpen,
    chatOverlayOpen: false,
  }))
  $effect(() => {
    if (!browserFeature.enabled || !hasBrowserOverlay) return
    return untrack(() => browserStore.pushOverlay())
  })
  $effect(() => {
    void [
      plugins.safeMode.active,
      plugins.toasts.length,
      Boolean(plugins.activePublish),
      Boolean(exported),
      dockWidth,
      layout.rightOpen,
      layout.centerSplitOrientation,
      layout.centerSplitSwapped,
      layout.centerSplitRatio,
      layout.leftGroups,
      layout.leftExtras,
      layout.rightStack,
      layout.bottomPanels,
      layout.bottomRatios,
      layout.bottomHeight,
      layout.topPanels,
      layout.topRatios,
      layout.topHeight,
      layout.detachedPanels,
    ]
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
    blocked: () => blockingOverlay || !!document.querySelector('dialog[open], [aria-modal="true"]'),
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
  const settingsView = lazy(() => import('./lib/components/SettingsView.svelte'))
  const dictionaryPanel = lazy(() => import('./lib/components/DictionaryPanel.svelte'))
  const citationsPanel = lazy(() => import('./lib/components/CitationsPanel.svelte'))
  const commandPalette = lazy(() => import('./lib/components/CommandPalette.svelte'))
  const pageStyles = lazy(() => import('./lib/modals/PageStyles.svelte'))
  let settingsPanel = $state<{ revealAppearance(control: string): Promise<void>; revealSkills(name?: string): Promise<void>; revealSchedules(id?: string): Promise<void> }>()
  function showAppearance() {
    void masthead?.revealAppearance('')
  }

  onMount(() => connectSchedules(async id => {
    await settingsView.load()
    openSettings('schedules')
    await tick()
    await settingsPanel?.revealSchedules(id)
  }))

  onMount(() => connectSkills(async name => {
    await settingsView.load()
    openSettings('skills')
    await tick()
    await settingsPanel?.revealSkills(name)
  }))

  onMount(() => connectAppearance({
    async open(control) {
      if (!presence.followEnabled) return
      if (studioView === 'settings' && settingsSection === 'appearance') {
        await settingsPanel?.revealAppearance(control ?? '')
      } else {
        await masthead?.revealAppearance(control ?? '')
      }
    },
    async close() {
      if (!presence.followEnabled) return
      if (layout.tool === 'appearance') layout.selectTool(null)
      await tick()
    },
  }))

  const studioComponents = { settings: settingsView, plugins: pluginsView } satisfies Record<StudioViewId, unknown>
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
    flush(): Promise<boolean>
    exportState(): ExportBoard
    exportPanel(): Snippet<[() => void]>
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
  const inspectorOpen = $derived(designActive && layout.rightOpen && layout.rightStack.includes('design'))
  function inspectDesign() { if (!inspectorOpen) layout.selectRight('design') }
  $effect(() => {
    if (isDesign) void designView.load().catch(loadFailed)
    if (inspectorOpen) void inspectorView.load().catch(loadFailed)
    if (!designActive && layout.rightStack.includes('design')) layout.closeRightView('design')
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
  let exportChannel = $state.raw<BroadcastChannel>()
  function activeExportBoard(): ExportBoard | null {
    if (!isCanvas || !openDocument) return null
    const board = canvasWorkspace?.exportState()
    return board?.id === openDocument ? board : { id: openDocument, version: 0, ready: false, selection: [], theme: 'light' }
  }
  onMount(() => {
    if (typeof BroadcastChannel === 'undefined') return
    const channel = new BroadcastChannel(EXPORT_CHANNEL)
    exportChannel = channel
    channel.onmessage = async ({ data }: MessageEvent<ExportMessage>) => {
      if (data.type === 'query') channel.postMessage({ type: 'state', board: activeExportBoard() })
      if (data.type !== 'flush') return
      const board = canvasWorkspace
      const ok = board && activeExportBoard()?.id === data.id && await board.flush().catch(() => false)
      if (exportChannel === channel) channel.postMessage({
        type: 'saved', request: data.request, board: ok && board === canvasWorkspace ? activeExportBoard() : null,
      })
    }
    return () => { exportChannel = undefined; channel.close() }
  })
  $effect(() => {
    if (layout.isDetached('export')) exportChannel?.postMessage({ type: 'state', board: activeExportBoard() })
  })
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
    const docked = (browserStore.sidePaneOpen || (browserInHost && !layout.isDetached('browser'))) && browserStore.installed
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
  const modeDocuments = $derived(studio.projectId ? studio.documents.filter(item => item.projectId === studio.projectId && !layout.isFileDocked(item.id)) : [])
  const modeTarget = (mode: WorkspaceMode) => pickForMode(modeDocuments, mode, vaultPath ? lastOpened(vaultPath, mode) : null)
  /** Recently opened main-workspace document IDs so docking the current file hands off to the previous different file cleanly. */
  let recentMainDocIds: string[] = []
  $effect(() => {
    const id = openDocument
    if (!id) return
    recentMainDocIds = [id, ...recentMainDocIds.filter(item => item !== id)].slice(0, 12)
  })
  // Prune stale `file:<docId>` panels when their underlying document is deleted or no longer in the active vault.
  $effect(() => {
    if (studio.loading || studio.switching || !studio.projectId) return
    if (!layout.dockedFileIds.length) return
    const valid = new Set(studio.documents.map(item => item.id))
    untrack(() => {
      const removed = layout.pruneFilePanels(valid)
      for (const id of removed) {
        void dockDetachedPanelBack(id).catch(() => undefined)
      }
    })
  })
  /** The last pick that was tried, so one that cannot open is not tried in a loop. */
  let triedOpen = $state('')
  /** Explicit user-initiated main-area close state: prevents auto-open from immediately reopening another file. */
  let mainDocumentClosed = $state(false)
  let lastProjectForClose = ''
  $effect(() => {
    const project = studio.projectId ?? ''
    if (project && project !== lastProjectForClose) {
      lastProjectForClose = project
      mainDocumentClosed = false
    }
  })
  $effect(() => {
    if (openDocument || fileEditors.active) {
      mainDocumentClosed = false
    }
  })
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
    if (mainDocumentClosed) return null
    if (fileEditors.active || editor.draft || studio.loading || !studio.projectId) return null
    // Plugin tabs (Browser, Recorder) own their own surfaces; never auto-load a doc into editor.draft behind them or behind Settings/Plugins.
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
    if (!isPluginMode(mode)) mainDocumentClosed = false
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
    if (showBrowserSidePane || (browserInHost && !layout.isDetached('browser'))) {
      void browserSidePaneView.load().then(async () => {
        await tick()
        workspaceSurface?.querySelector('.browser-pane-slot')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
      }).catch(loadFailed)
    }
  })
  $effect(() => {
    const hasRecorder =
      visibleRightOrder.some(id => isRecorderPanelKey(id)) ||
      docks.some(dock => isRecorderPanelKey(dock.id)) ||
      visibleBottomPanels.some(id => isRecorderPanelKey(id)) ||
      visibleTopPanels.some(id => isRecorderPanelKey(id))
    if (recorderEnabled && hasRecorder) {
      void recorderSidebarView.load().catch(loadFailed)
    }
  })
  $effect(() => {
    if (dictionaryAvailable && (
      (layout.rightOpen && visibleRightOrder.includes(DHIVEHI_PANEL_KEY)) ||
      docks.some(dock => isDhivehiPanelKey(dock.id)) ||
      visibleBottomPanels.includes(DHIVEHI_PANEL_KEY) ||
      visibleTopPanels.includes(DHIVEHI_PANEL_KEY)
    )) {
      void dictionaryPanel.load().catch(loadFailed)
    }
  })
  $effect(() => {
    layout.setCitationsRail(Boolean(editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas && !pluginTab))
  })
  $effect(() => {
    if (
      visibleRightOrder.includes('citations') ||
      docks.some(dock => dock.id === 'citations') ||
      visibleBottomPanels.includes('citations') ||
      visibleTopPanels.includes('citations')
    ) {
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
    void listDetachedPanelWindows().then(ids => {
      if (!unmounted && ids.length > 0) layout.syncDetachedPanels(ids)
    }).catch(() => undefined)
    const disconnectDetached = subscribeDetachedPanelChanges(event => {
      if (!isDetachablePanelId(event.panelId)) return
      if (event.action === 'opened') {
        layout.detachPanel(event.panelId)
      } else {
        if (isFilePanelId(event.panelId)) {
          const docId = filePanelDocId(event.panelId)
          if (studio.projectId && !studio.loading && !studio.documents.some(doc => doc.id === docId)) {
            layout.closeFilePanel(event.panelId)
            return
          }
        }
        layout.dockBack(event.panelId)
        if (event.panelId === 'browser' && browserFeature.enabled) {
          browserStore.requestBoundsSync()
        }
      }
    })
    return () => {
      unmounted = true
      disconnectDetached()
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
      openPlugins()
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
    mainDocumentClosed = false
    close()
    await tick()
    await livePreview?.focusStart()
  }

  const canCloseMainContent = $derived(
    Boolean(editor.draft || fileEditors.active || pluginTab),
  )

  function closeMainPluginTab() {
    markUserNavigation()
    const activeTab = pluginTab
    if (!editor.draft && !fileEditors.active) {
      mainDocumentClosed = true
    }
    if (activeTab) {
      if (!plugins.closeTab(activeTab.key)) {
        workspaceMode.set(workspaceMode.core)
      }
    } else if (isPluginMode(workspaceMode.current)) {
      workspaceMode.set(workspaceMode.core)
    }
  }

  async function closeMainDocument() {
    markUserNavigation()
    if (browserWorkspace) {
      if (browserStore.activeFile) {
        await browserStore.flushActiveFileSave()
        if (browserStore.fileErrors[browserStore.activeFile.id]) return
      }
      if (editor.draft || fileEditors.active) {
        if (!await editor.flush()) return
      }
      mainDocumentClosed = true
      browserStore.clearActiveFile()
      browserStore.setSurfaceMode(
        activeBrowserSurface === 'center-split' ? 'side-pane' : 'hidden',
        { syncSidePaneOpen: false },
      )
      if (pluginTab) plugins.closeTab(pluginTab.key)
      else if (isPluginMode(workspaceMode.current)) workspaceMode.set(workspaceMode.core)
      if (plugins.activeDocumentViewId) plugins.openDocumentView(null)
      if (fileEditors.active) fileEditors.close()
      if (editor.draft) await editor.open(null)
      return
    }

    if (pluginTab) {
      closeMainPluginTab()
      return
    }

    if (fileEditors.active) {
      if (!await editor.flush()) return
      mainDocumentClosed = true
      fileEditors.close()
      return
    }

    if (editor.draft) {
      if (!await editor.flush()) return
      mainDocumentClosed = true
      if (plugins.activeDocumentViewId) plugins.openDocumentView(null)
      await editor.open(null)
    }
  }

  function toolDisplayLabel(tool: WorkspaceTool) {
    if (tool === 'appearance') return 'Appearance'
    if (tool === 'history') return 'History'
    if (tool === 'canvas-options') return 'Canvas Options'
    if (tool === 'plugin-menu') return 'Plugin Actions'
    return 'Export'
  }

  function rightViewLabel(view: RightView) {
    if (view === 'chat') return 'Chat'
    if (view === 'design') return 'Design Inspector'
    return edgePanelLabel(view)
  }

  function rightViewIcon(view: RightView) {
    if (view === 'design') return SlidersHorizontal
    return edgePanelIcon(view)
  }

  function popOutPanel(id: DetachablePanelId) {
    layout.detachPanel(id)
    if (id === 'browser' && browserFeature.enabled) {
      browserStore.closeSidePane()
    }
    void openDetachedPanelWindow(id, edgePanelLabel(id)).catch(cause => {
      studio.error = errorMessage(cause)
      layout.dockBack(id)
    })
    if (browserFeature.enabled) browserStore.requestBoundsSync()
  }

  function focusOrDockDetached(id: DetachablePanelId, dockBackNow = false) {
    if (dockBackNow) {
      layout.dockBack(id)
      void dockDetachedPanelBack(id).catch(() => undefined)
      if (browserFeature.enabled) browserStore.requestBoundsSync()
      return
    }
    void openDetachedPanelWindow(id, edgePanelLabel(id)).catch(cause => {
      studio.error = errorMessage(cause)
    })
  }

  function appendFourEdgeOptions(
    options: Choice<string>[],
    currentZone: HostZone | 'center',
    canPopOut = true,
  ) {
    const edgeChoices: { id: string; label: string; zone: HostZone }[] = [
      { id: 'dock:left', label: 'Dock to left', zone: 'left' },
      { id: 'dock:right', label: 'Dock to right', zone: 'right' },
      { id: 'dock:bottom', label: 'Dock to bottom', zone: 'bottom' },
      { id: 'dock:top', label: 'Dock to top', zone: 'top' },
    ]
    let firstEdge = options.length > 0
    for (const choice of edgeChoices) {
      if (choice.zone === currentZone) continue
      options.push({ id: choice.id, label: choice.label, ...(firstEdge ? { separatorBefore: true } : {}) })
      firstEdge = false
    }
    if (canPopOut) {
      options.push({ id: 'pop-out', label: 'Pop out to window', separatorBefore: true })
    }
  }

  function handleSharedDockAction(panelId: DetachablePanelId | null, action: string): boolean {
    if (!panelId) return false
    if (action === 'dock:left') {
      layout.dockPanel(panelId, 'left')
      if (panelId === 'browser') browserStore.closeSidePane()
      return true
    }
    if (action === 'dock:right') {
      layout.dockPanel(panelId, 'right')
      if (panelId === 'browser') browserStore.closeSidePane()
      return true
    }
    if (action === 'dock:bottom') {
      layout.dockPanel(panelId, 'bottom')
      if (panelId === 'browser') browserStore.closeSidePane()
      return true
    }
    if (action === 'dock:top') {
      layout.dockPanel(panelId, 'top')
      if (panelId === 'browser') browserStore.closeSidePane()
      return true
    }
    if (action === 'pop-out') {
      popOutPanel(panelId)
      return true
    }
    return false
  }

  function leftStackOptions(source: LeftSlotId): Choice<string>[] {
    return visibleLeftSlots.flatMap(target => target === source || target === 'tools' ? [] : [{
      id: 'stack-below:' + target,
      label: 'Stack below ' + edgePanelLabel(target),
    }])
  }

  function leftLayoutOptions(slotId: LeftSlotId): Choice<string>[] {
    if (slotId === 'browser') return browserPanelLayoutOptions('left')
    if (isFilePanelId(slotId)) return filePanelLayoutOptions('left', slotId)
    const options: Choice<string>[] = []
    const group = layout.leftGroupOf(slotId)
    const activeGroupItems = group
      ? group.items.filter(item => layout.leftSlotVisible(item))
      : []
    const isStacked = activeGroupItems.length >= 2

    if (isStacked) {
      const idx = activeGroupItems.indexOf(slotId)
      if (idx > 0) options.push({ id: 'move-up', label: 'Move up' })
      if (idx >= 0 && idx < activeGroupItems.length - 1) options.push({ id: 'move-down', label: 'Move down' })
      options.push({ id: 'unstack', label: 'Unstack to column' })
    }

    // Visible left panels already share this stack or have a “Stack below” choice.
    if (slotId === 'files' && !layout.leftSlotVisible('usage') && !layout.isDetached('usage')) {
      options.push({ id: 'open-stack-left:usage', label: 'Stack Usage below' })
    } else if (slotId === 'usage' && !layout.leftSlotVisible('files') && !layout.isDetached('files')) {
      options.push({ id: 'open-stack-left:files', label: 'Stack Projects above' })
    }
    if (!isStacked) {
      options.push(...leftStackOptions(slotId))
      if (slotId !== 'tools' && layout.tool && !layout.toolStacked) {
        options.push({ id: 'stack-tool-below', label: 'Stack ' + toolDisplayLabel(layout.tool) + ' below' })
      }
      if (slotId === 'files' && !layout.tool) {
        if (textDocumentOpen || isCanvas) options.push({ id: 'open-stack-tool:export', label: 'Stack Export below' })
        if (editor.draft) options.push({ id: 'open-stack-tool:history', label: 'Stack History below' })
        options.push({ id: 'open-stack-tool:appearance', label: 'Stack Appearance below' })
      }
    }
    if (slotId !== 'tools' && slotId !== 'files') {
      options.push({ id: 'stack-right', label: 'Stack in right sidebar' })
    }
    const resolvedId: DetachablePanelId | null = slotId === 'tools' ? layout.tool : slotId
    appendFourEdgeOptions(options, 'left', Boolean(resolvedId))
    return options
  }

  function runLeftLayoutAction(slotId: LeftSlotId, action: string) {
    if (slotId === 'browser') {
      runBrowserPanelLayoutAction('left', action)
      return
    }
    if (isFilePanelId(slotId)) {
      runFilePanelLayoutAction('left', slotId, action)
      return
    }
    const resolvedId: DetachablePanelId | null = slotId === 'tools' ? layout.tool : slotId
    if (handleSharedDockAction(resolvedId, action)) {
      if (browserFeature.enabled) browserStore.requestBoundsSync()
      return
    }
    if (action === 'move-up') {
      layout.moveLeftInStack(slotId, -1)
    } else if (action === 'move-down') {
      layout.moveLeftInStack(slotId, 1)
    } else if (action === 'unstack') {
      layout.unstackLeft(slotId)
    } else if (action === 'open-stack-left:usage') {
      layout.stackLeft('usage', slotId, 'bottom')
    } else if (action === 'open-stack-left:files') {
      layout.stackLeft('files', slotId, 'top')
    } else if (action === 'stack-tool-below') {
      layout.stackLeft('tools', slotId, 'bottom')
    } else if (action.startsWith('open-stack-tool:')) {
      const tool = action.slice('open-stack-tool:'.length) as WorkspaceTool
      if (layout.tool !== tool) layout.selectTool(tool)
      layout.stackLeft('tools', slotId, 'bottom')
    } else if (action.startsWith('stack-below:')) {
      const target = action.slice('stack-below:'.length) as LeftSlotId
      layout.stackLeft(slotId, target, 'bottom')
    } else if (action === 'stack-right' && slotId !== 'tools') {
      layout.stackRight(slotId, 'top')
    }
    if (browserFeature.enabled) browserStore.requestBoundsSync()
  }

  function rightLayoutOptions(view: RightView): Choice<string>[] {
    if (view === 'browser') return browserPanelLayoutOptions('right')
    if (isFilePanelId(view)) return filePanelLayoutOptions('right', view)
    const options: Choice<string>[] = []
    const order = visibleRightOrder
    const idx = order.indexOf(view)
    if (order.length > 1) {
      if (idx > 0) options.push({ id: 'move-up', label: 'Move up' })
      if (idx >= 0 && idx < order.length - 1) options.push({ id: 'move-down', label: 'Move down' })
      options.push({ id: 'solo', label: 'Expand to full height' })
    }
    const candidates: RightView[] = []
    if (!order.includes('chat') && !layout.isDetached('chat') && layout.edgeZoneOf('chat') === null && !layout.leftExtras.includes('chat')) {
      candidates.push('chat')
    }
    if (designActive && !order.includes('design')) candidates.push('design')
    for (const item of railPanels) {
      if (!order.includes(item.id) && !layout.isDetached(item.id)) candidates.push(item.id)
    }
    if (textDocumentOpen && layout.isRight('outline') && !order.includes('outline') && !candidates.includes('outline') && !layout.isDetached('outline')) {
      candidates.push('outline')
    }
    if (layout.panelZone('usage') === 'right' && !order.includes('usage') && !candidates.includes('usage')) {
      candidates.push('usage')
    }
    for (const candidate of candidates) {
      options.push({ id: 'stack:' + candidate, label: 'Stack with ' + rightViewLabel(candidate) })
    }
    if (view !== 'chat' && view !== 'design' && isPanelId(view)) {
      if (layout.visible('files') && !layout.isRight('files') && layout.edgeZoneOf('files') === null) {
        options.push({ id: 'stack-left:files', label: 'Stack below Projects' })
      }
    }
    if (view !== 'design') {
      appendFourEdgeOptions(options, 'right', true)
    }
    return options
  }

  function runRightLayoutAction(view: RightView, action: string) {
    if (view === 'browser') {
      runBrowserPanelLayoutAction('right', action)
      return
    }
    if (isFilePanelId(view)) {
      runFilePanelLayoutAction('right', view, action)
      return
    }
    if (view !== 'design' && handleSharedDockAction(view, action)) {
      if (browserFeature.enabled) browserStore.requestBoundsSync()
      return
    }
    if (action === 'move-up') {
      layout.moveRightView(view, -1)
    } else if (action === 'move-down') {
      layout.moveRightView(view, 1)
    } else if (action === 'solo') {
      layout.soloRightView(view)
    } else if (action.startsWith('stack:')) {
      const target = action.slice('stack:'.length) as RightView
      layout.stackRight(target)
    } else if (action === 'move-left' && view !== 'design') {
      layout.dockPanel(view, 'left')
    } else if (action === 'stack-left:files' && isPanelId(view)) {
      layout.stackLeft(view, 'files', 'bottom')
    }
    if (browserFeature.enabled) browserStore.requestBoundsSync()
  }

  function edgeLayoutOptions(edge: HorizontalHostZone, id: EdgeHostPanelId): Choice<string>[] {
    if (id === 'browser') return browserPanelLayoutOptions(edge)
    if (isFilePanelId(id)) return filePanelLayoutOptions(edge, id)
    const options: Choice<string>[] = []
    const panels = edge === 'bottom' ? visibleBottomPanels : visibleTopPanels
    const idx = panels.indexOf(id)
    if (panels.length > 1) {
      if (idx > 0) options.push({ id: 'move-edge-left', label: 'Move left' })
      if (idx >= 0 && idx < panels.length - 1) options.push({ id: 'move-edge-right', label: 'Move right' })
    }
    appendFourEdgeOptions(options, edge, true)
    return options
  }

  function runEdgeLayoutAction(edge: HorizontalHostZone, id: EdgeHostPanelId, action: string) {
    if (id === 'browser') {
      runBrowserPanelLayoutAction(edge, action)
      return
    }
    if (isFilePanelId(id)) {
      runFilePanelLayoutAction(edge, id, action)
      return
    }
    if (handleSharedDockAction(id, action)) {
      if (browserFeature.enabled) browserStore.requestBoundsSync()
      return
    }
    if (action === 'move-edge-left') {
      layout.moveInEdge(edge, id, -1)
    } else if (action === 'move-edge-right') {
      layout.moveInEdge(edge, id, 1)
    }
    if (browserFeature.enabled) browserStore.requestBoundsSync()
  }

  function browserWorkspaceLayoutOptions(): Choice<string>[] {
    return [
      { id: 'stack-right-chat', label: 'Stack above Chat' },
      { id: 'dock:right', label: 'Dock in Right Panel' },
      { id: 'dock:left', label: 'Dock in Left Panel' },
      { id: 'dock:top', label: 'Dock in Top Panel' },
      { id: 'dock:bottom', label: 'Dock in Bottom Panel' },
      { id: 'center-split', label: 'Center Split', separatorBefore: true },
      { id: 'pop-out', label: 'Detach Window', separatorBefore: true },
    ]
  }

  function runBrowserWorkspaceLayoutAction(action: string) {
    if (!browserFeature.enabled) return
    studioView = null
    if (action === 'center-split') {
      layout.closeBrowserPanel()
      if (browserFeature.workspaceTabOpen) changeMode(workspaceMode.core)
      browserStore.openSidePane()
      browserStore.requestBoundsSync()
      return
    }
    if (action === 'pop-out') {
      if (browserFeature.workspaceTabOpen) changeMode(workspaceMode.core)
      popOutPanel('browser')
      return
    }
    // Keep the live Chromium tab open while handing off seamlessly from workspace to panel host.
    browserStore.setSurfaceMode('side-pane', { syncSidePaneOpen: false })
    if (browserFeature.workspaceTabOpen) changeMode(workspaceMode.core)
    if (action === 'stack-right-chat') {
      layout.stackRight('browser', 'top', 'chat')
    } else {
      handleSharedDockAction('browser', action)
    }
    browserStore.requestBoundsSync()
  }

  function browserPanelLayoutOptions(host: HostZone | 'center'): Choice<string>[] {
    const options: Choice<string>[] = []
    if (host === 'left') {
      const group = layout.leftGroupOf('browser')
      const activeGroupItems = group
        ? group.items.filter(item => layout.leftSlotVisible(item))
        : []
      if (activeGroupItems.length >= 2) {
        const idx = activeGroupItems.indexOf('browser')
        if (idx > 0) options.push({ id: 'move-up', label: 'Move up' })
        if (idx >= 0 && idx < activeGroupItems.length - 1) options.push({ id: 'move-down', label: 'Move down' })
        options.push({ id: 'unstack', label: 'Unstack to column' })
      } else {
        options.push(...leftStackOptions('browser'))
      }
    } else if (host === 'right') {
      const order = visibleRightOrder
      const idx = order.indexOf('browser')
      if (order.length > 1) {
        if (idx > 0) options.push({ id: 'move-up', label: 'Move up' })
        if (idx >= 0 && idx < order.length - 1) options.push({ id: 'move-down', label: 'Move down' })
        options.push({ id: 'solo', label: 'Expand to full height' })
      }
      if (!order.includes('chat') && !layout.isDetached('chat') && layout.edgeZoneOf('chat') === null && !layout.leftExtras.includes('chat')) {
        options.push({ id: 'stack:chat', label: 'Stack with Chat' })
      }
      for (const item of railPanels) {
        if (!order.includes(item.id) && !layout.isDetached(item.id)) {
          options.push({ id: 'stack:' + item.id, label: 'Stack with ' + rightViewLabel(item.id) })
        }
      }
    } else if (host === 'top' || host === 'bottom') {
      const panels = host === 'bottom' ? visibleBottomPanels : visibleTopPanels
      const idx = panels.indexOf('browser')
      if (panels.length > 1) {
        if (idx > 0) options.push({ id: 'move-edge-left', label: 'Move left' })
        if (idx >= 0 && idx < panels.length - 1) options.push({ id: 'move-edge-right', label: 'Move right' })
      }
    }

    const edgeChoices: { id: string; label: string }[] = []
    if (host !== 'left') edgeChoices.push({ id: 'dock:left', label: 'Move Left' })
    if (host !== 'right') {
      edgeChoices.push({ id: 'dock:right', label: 'Move Right' })
      edgeChoices.push({ id: 'stack-right-chat', label: 'Stack in Right' })
    }
    if (host !== 'top') edgeChoices.push({ id: 'dock:top', label: 'Move Top' })
    if (host !== 'bottom') edgeChoices.push({ id: 'dock:bottom', label: 'Move Bottom' })
    if (host !== 'center') edgeChoices.push({ id: 'center-split', label: 'Center Split' })
    edgeChoices.forEach((choice, idx) => {
      options.push({ ...choice, ...(idx === 0 && options.length > 0 ? { separatorBefore: true } : {}) })
    })

    options.push({ id: 'pop-out', label: 'Detach Window', separatorBefore: true })
    options.push({ id: 'expand-main', label: 'Expand to Main Workspace', separatorBefore: true })
    options.push({ id: 'close-panel', label: 'Close' })
    return options
  }

  function runBrowserPanelLayoutAction(host: HostZone | 'center', action: string) {
    if (action === 'expand-main') {
      layout.closeBrowserPanel()
      browserStore.popToWorkspaceTab()
      return
    }
    if (action === 'close-panel') {
      layout.closeBrowserPanel()
      browserStore.closeSidePane()
      return
    }
    if (action === 'center-split') {
      layout.closeBrowserPanel()
      studioView = null
      browserStore.openSidePane()
      browserStore.requestBoundsSync()
      return
    }
    if (action === 'stack-right-chat') {
      browserStore.closeSidePane()
      layout.stackRight('browser', 'top', 'chat')
      browserStore.requestBoundsSync()
      return
    }
    if (handleSharedDockAction('browser', action)) {
      if (browserFeature.enabled) browserStore.requestBoundsSync()
      return
    }
    if (host === 'left') {
      if (action === 'move-up') layout.moveLeftInStack('browser', -1)
      else if (action === 'move-down') layout.moveLeftInStack('browser', 1)
      else if (action === 'unstack') layout.unstackLeft('browser')
      else if (action.startsWith('stack-below:')) {
        const target = action.slice('stack-below:'.length) as LeftSlotId
        layout.stackLeft('browser', target, 'bottom')
      }
    } else if (host === 'right') {
      if (action === 'move-up') layout.moveRightView('browser', -1)
      else if (action === 'move-down') layout.moveRightView('browser', 1)
      else if (action === 'solo') layout.soloRightView('browser')
      else if (action.startsWith('stack:')) {
        const target = action.slice('stack:'.length) as RightView
        layout.stackRight(target)
      }
    } else if (host === 'top' || host === 'bottom') {
      if (action === 'move-edge-left') layout.moveInEdge(host, 'browser', -1)
      else if (action === 'move-edge-right') layout.moveInEdge(host, 'browser', 1)
    }
    if (browserFeature.enabled) browserStore.requestBoundsSync()
  }

  function browserSidePaneLayoutOptions(): Choice<string>[] {
    return browserPanelLayoutOptions('center')
  }

  function runBrowserSidePaneLayoutAction(action: string) {
    runBrowserPanelLayoutAction('center', action)
  }

  // --- Universal File-to-Panel Multitasking ---

  const mainFileDockable = $derived(
    Boolean(editor.draft && !pluginTab && !studioView && !fileEditors.active),
  )

  function mainFileLayoutOptions(): Choice<string>[] {
    if (!mainFileDockable) return []
    return [
      { id: 'dock:right', label: 'Dock in Right Panel' },
      { id: 'stack-right-chat', label: 'Stack in Right' },
      { id: 'dock:left', label: 'Dock in Left Panel' },
      { id: 'dock:top', label: 'Dock in Top Panel' },
      { id: 'dock:bottom', label: 'Dock in Bottom Panel' },
      { id: 'pop-out', label: 'Detach Window', separatorBefore: true },
    ]
  }

  function pickFallbackMainDoc(excludingId: string): string | null {
    const validIds = new Set(
      studio.documents
        .filter(item => item.id !== excludingId && !isBrowserKind(item.kind) && !layout.isFileDocked(item.id))
        .map(item => item.id),
    )
    for (const candidate of recentMainDocIds) {
      if (validIds.has(candidate)) return candidate
    }
    return null
  }

  async function routeBrowserFileToPanel(docId: string, action: string) {
    if (!browserFeature.enabled) return
    await browserStore.openBrowserFile(docId)
    browserStore.setSurfaceMode('side-pane', { syncSidePaneOpen: false })
    if (browserFeature.workspaceTabOpen) changeMode(workspaceMode.core)
    if (action === 'pop-out') {
      popOutPanel('browser')
    } else if (action === 'stack-right-chat') {
      layout.stackRight('browser', 'top', 'chat')
    } else if (action === 'dock:left') {
      layout.dockPanel('browser', 'left')
    } else if (action === 'dock:top') {
      layout.dockPanel('browser', 'top')
    } else if (action === 'dock:bottom') {
      layout.dockPanel('browser', 'bottom')
    } else {
      layout.dockPanel('browser', 'right')
    }
    browserStore.requestBoundsSync()
  }

  async function runMainFileLayoutAction(action: string) {
    const current = editor.draft?.document
    if (!current) return
    if (!await editor.flush()) return
    const docId = current.id
    const docTitle = current.title || 'Document'
    const docKind = current.kind

    if (isBrowserKind(docKind) && browserFeature.enabled) {
      await routeBrowserFileToPanel(docId, action)
      return
    }

    const panelId = filePanelId(docId)
    if (action === 'pop-out') {
      layout.dockFileToPanel(docId, 'detached')
    } else if (action === 'stack-right-chat') {
      layout.dockFileToPanel(docId, 'right', { stack: true })
    } else if (action === 'dock:left') {
      layout.dockFileToPanel(docId, 'left')
    } else if (action === 'dock:top') {
      layout.dockFileToPanel(docId, 'top')
    } else if (action === 'dock:bottom') {
      layout.dockFileToPanel(docId, 'bottom')
    } else {
      layout.dockFileToPanel(docId, 'right')
    }

    const fallbackId = pickFallbackMainDoc(docId)
    if (fallbackId) {
      await studio.selectDocument(fallbackId)
    } else {
      await editor.open(null)
    }

    if (action === 'pop-out') {
      void openDetachedPanelWindow(panelId, docTitle).catch(cause => {
        studio.error = errorMessage(cause)
        layout.dockBack(panelId)
      })
    }
    if (browserFeature.enabled) browserStore.requestBoundsSync()
  }

  async function openFileInPanel(doc: Document, target: 'right' | 'detached') {
    if (isBrowserKind(doc.kind) && browserFeature.enabled) {
      await routeBrowserFileToPanel(doc.id, target === 'detached' ? 'pop-out' : 'dock:right')
      return
    }
    if (editor.draft?.document.id === doc.id) {
      await runMainFileLayoutAction(target === 'detached' ? 'pop-out' : 'dock:right')
      return
    }
    const panelId = filePanelId(doc.id)
    if (target === 'detached') {
      layout.dockFileToPanel(doc.id, 'detached')
      void openDetachedPanelWindow(panelId, doc.title || 'Document').catch(cause => {
        studio.error = errorMessage(cause)
        layout.dockBack(panelId)
      })
    } else {
      layout.dockFileToPanel(doc.id, 'right')
    }
    if (browserFeature.enabled) browserStore.requestBoundsSync()
  }

  function focusDockedFile(docId: string) {
    let panelId: FilePanelId
    try {
      panelId = filePanelId(docId)
    } catch {
      return
    }
    if (layout.isDetached(panelId)) {
      focusOrDockDetached(panelId, false)
      return
    }
    const zone = layout.panelZone(panelId)
    if (zone === 'right') {
      if (!layout.rightOpen || !layout.rightStack.includes(panelId)) {
        layout.selectRight(panelId)
      }
    } else if (zone === 'left') {
      if (!layout.visible(panelId)) layout.open(panelId)
    }
    void tick().then(() => {
      const el = document.querySelector<HTMLElement>(`[data-docked-file="${CSS.escape(docId)}"]`)
      el?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    })
  }

  async function expandFileToMain(docId: string) {
    let panelId: FilePanelId
    try {
      panelId = filePanelId(docId)
    } catch {
      return
    }
    const wasDetached = layout.isDetached(panelId)
    layout.closeFilePanel(panelId)
    if (wasDetached) {
      void dockDetachedPanelBack(panelId).catch(() => undefined)
    }
    markUserNavigation()
    studioView = null
    const listed = studio.documents.find(item => item.id === docId)
    if (listed && isBrowserKind(listed.kind) && browserFeature.enabled) {
      await openBrowserFile(docId)
      return
    }
    await studio.selectDocument(docId)
    if (browserFeature.enabled) browserStore.requestBoundsSync()
  }

  function filePanelLayoutOptions(host: HostZone, id: FilePanelId): Choice<string>[] {
    const options: Choice<string>[] = [
      { id: 'expand-main', label: 'Expand to Main Workspace' },
    ]
    if (host === 'left') {
      const group = layout.leftGroupOf(id)
      const activeGroupItems = group
        ? group.items.filter(item => layout.leftSlotVisible(item))
        : []
      if (activeGroupItems.length >= 2) {
        const idx = activeGroupItems.indexOf(id)
        if (idx > 0) options.push({ id: 'move-up', label: 'Move up', separatorBefore: true })
        if (idx >= 0 && idx < activeGroupItems.length - 1) options.push({ id: 'move-down', label: 'Move down' })
        options.push({ id: 'unstack', label: 'Unstack to column' })
      } else {
        options.push(...leftStackOptions(id).map((option, index) => ({ ...option, separatorBefore: index === 0 })))
      }
    } else if (host === 'right') {
      const order = visibleRightOrder
      const idx = order.indexOf(id)
      if (order.length > 1) {
        if (idx > 0) options.push({ id: 'move-up', label: 'Move up', separatorBefore: true })
        if (idx >= 0 && idx < order.length - 1) options.push({ id: 'move-down', label: 'Move down' })
        options.push({ id: 'solo', label: 'Expand to full height' })
      }
      if (!order.includes('chat') && !layout.isDetached('chat') && layout.edgeZoneOf('chat') === null && !layout.leftExtras.includes('chat')) {
        options.push({ id: 'stack:chat', label: 'Stack with Chat', separatorBefore: order.length <= 1 })
      }
    } else if (host === 'top' || host === 'bottom') {
      const panels = host === 'bottom' ? visibleBottomPanels : visibleTopPanels
      const idx = panels.indexOf(id)
      if (panels.length > 1) {
        if (idx > 0) options.push({ id: 'move-edge-left', label: 'Move left', separatorBefore: true })
        if (idx >= 0 && idx < panels.length - 1) options.push({ id: 'move-edge-right', label: 'Move right' })
      }
    }

    const moves: { id: string; label: string }[] = []
    if (host !== 'left') moves.push({ id: 'dock:left', label: 'Move Left' })
    if (host !== 'right') {
      moves.push({ id: 'dock:right', label: 'Move Right' })
      moves.push({ id: 'stack-right-chat', label: 'Stack in Right' })
    }
    if (host !== 'top') moves.push({ id: 'dock:top', label: 'Move Top' })
    if (host !== 'bottom') moves.push({ id: 'dock:bottom', label: 'Move Bottom' })
    moves.forEach((choice, idx) => {
      options.push({ ...choice, ...(idx === 0 ? { separatorBefore: true } : {}) })
    })

    options.push({ id: 'pop-out', label: 'Detach Window', separatorBefore: true })
    options.push({ id: 'close-panel', label: 'Close', separatorBefore: true })
    return options
  }

  async function runFilePanelLayoutAction(host: HostZone, id: FilePanelId, action: string) {
    const docId = filePanelDocId(id)
    if (!await flushDockedBoard(docId)) return
    if (action === 'expand-main') {
      void expandFileToMain(docId)
      return
    }
    if (action === 'close-panel') {
      layout.closeFilePanel(id)
      if (browserFeature.enabled) browserStore.requestBoundsSync()
      return
    }
    if (action === 'stack-right-chat') {
      layout.stackRight(id, 'top', 'chat')
      if (browserFeature.enabled) browserStore.requestBoundsSync()
      return
    }
    if (handleSharedDockAction(id, action)) {
      if (browserFeature.enabled) browserStore.requestBoundsSync()
      return
    }
    if (host === 'left') {
      if (action === 'move-up') layout.moveLeftInStack(id, -1)
      else if (action === 'move-down') layout.moveLeftInStack(id, 1)
      else if (action === 'unstack') layout.unstackLeft(id)
      else if (action.startsWith('stack-below:')) {
        const target = action.slice('stack-below:'.length) as LeftSlotId
        layout.stackLeft(id, target, 'bottom')
      }
    } else if (host === 'right') {
      if (action === 'move-up') layout.moveRightView(id, -1)
      else if (action === 'move-down') layout.moveRightView(id, 1)
      else if (action === 'solo') layout.soloRightView(id)
      else if (action.startsWith('stack:')) {
        const target = action.slice('stack:'.length) as RightView
        layout.stackRight(target)
      }
    } else if (host === 'top' || host === 'bottom') {
      if (action === 'move-edge-left') layout.moveInEdge(host, id, -1)
      else if (action === 'move-edge-right') layout.moveInEdge(host, id, 1)
    }
    if (browserFeature.enabled) browserStore.requestBoundsSync()
  }

  const rightStackedItems = $derived.by<RightStackedItem[]>(() => {
    if (visibleRightOrder.length <= 1) return []
    const items: RightStackedItem[] = []
    visibleRightOrder.forEach((view, index) => {
      if (view === 'chat') return
      const ratio = visibleRightRatios[index] ?? 0.5
      items.push({
        id: view,
        index,
        ratio,
        title: rightViewLabel(view),
        icon: rightViewIcon(view),
        layoutOptions: rightLayoutOptions(view),
        onlayoutaction: action => runRightLayoutAction(view, action),
        onclose: () => layout.closeRightView(view),
      })
    })
    return items
  })

  function startDrag(id: LeftSlotId, event: DragEvent) {
    if (!event.dataTransfer) return
    event.dataTransfer.setData('application/x-edzet-panel', id)
    event.dataTransfer.effectAllowed = 'move'
    dragging = { kind: 'left', id }
  }

  function startRightDrag(view: RightView, event: DragEvent) {
    if (!event.dataTransfer) return
    event.dataTransfer.setData('application/x-edzet-panel', view)
    event.dataTransfer.effectAllowed = 'move'
    dragging = { kind: 'right', id: view }
  }

  function startEdgeDrag(edge: HorizontalHostZone, id: EdgeHostPanelId, event: DragEvent) {
    if (!event.dataTransfer) return
    event.dataTransfer.setData('application/x-edzet-panel', id)
    event.dataTransfer.effectAllowed = 'move'
    dragging = { kind: 'edge', id, edge }
  }

  function startBrowserDrag(event: DragEvent) {
    if (!event.dataTransfer) return
    event.dataTransfer.setData('application/x-edzet-panel', 'browser')
    event.dataTransfer.effectAllowed = 'move'
    dragging = { kind: 'browser', id: 'browser' }
  }

  function resolveDraggedEdgePanel(source: DragSource): DetachablePanelId | null {
    if (source.kind === 'left') {
      return source.id === 'tools' ? layout.tool : source.id
    }
    if (source.kind === 'right') {
      return source.id === 'design' ? null : source.id
    }
    return source.id
  }

  function endDrag() {
    dragging = null
    drop = null
  }

  function relativeRect(rect: DOMRect, origin: DOMRect): DropRect {
    return {
      x: Math.round(rect.left - origin.left),
      y: Math.round(rect.top - origin.top),
      w: Math.round(rect.width),
      h: Math.round(rect.height),
    }
  }

  function locateDrop(event: DragEvent): Drop2D | null {
    if (!dragging || !(event.target instanceof Element) || !workspaceRegionEl) return null
    const origin = workspaceRegionEl.getBoundingClientRect()
    const x = event.clientX
    const y = event.clientY
    const draggedId = dragging.id
    const resolvedPanel = resolveDraggedEdgePanel(dragging)
    const isToolDrag = dragging.kind === 'left' && draggedId === 'tools'
    const isDesignDrag = dragging.kind === 'right' && draggedId === 'design'
    const isLeftStackable =
      dragging.kind === 'left' ||
      resolvedPanel === 'browser' || resolvedPanel === 'chat' ||
      (resolvedPanel !== null && isPanelId(resolvedPanel))

    // 0. Hovering an existing Bottom or Top panel host cell (horizontal side-by-side docking).
    const edgeCell = event.target.closest<HTMLElement>('[data-edge-panel]')
    if (edgeCell && resolvedPanel && !isDesignDrag) {
      const targetZone = edgeCell.dataset.edgeZone as HorizontalHostZone | undefined
      const targetPanel = edgeCell.dataset.edgePanel as EdgeHostPanelId | undefined
      const targetIndex = Number(edgeCell.dataset.edgeIndex ?? 0)
      if (targetZone && targetPanel && targetPanel !== resolvedPanel) {
        const rect = edgeCell.getBoundingClientRect()
        const box = relativeRect(rect, origin)
        const relX = (x - rect.left) / Math.max(1, rect.width)
        const after = relX >= 0.5
        const half = Math.round(box.w / 2)
        return {
          kind: targetZone === 'bottom' ? 'bottom-edge' : 'top-edge',
          index: targetIndex + (after ? 1 : 0),
          rect: {
            x: after ? box.x + half : box.x + 2,
            y: box.y + 2,
            w: Math.max(24, half - 2),
            h: Math.max(24, box.h - 4),
          },
          label: targetZone === 'bottom' ? 'Dock to bottom' : 'Dock to top',
        }
      }
    }

    // 1. Hovering a right sidebar pane (top/bottom vertical stacking).
    const rightPane = event.target.closest<HTMLElement>('[data-right-pane], #bottom-chat')
    if (rightPane && (resolvedPanel !== null || isDesignDrag)) {
      const rect = rightPane.getBoundingClientRect()
      const anchor = rightPane.dataset.rightPane as RightView | undefined
      if (anchor && anchor === (resolvedPanel ?? draggedId)) return null
      const box = relativeRect(rect, origin)
      const relY = (y - rect.top) / Math.max(1, rect.height)
      const position: StackPosition = relY < 0.5 ? 'top' : 'bottom'
      const half = Math.round(box.h / 2)
      return {
        kind: 'right-stack',
        anchor,
        position,
        rect: { x: box.x + 2, y: position === 'top' ? box.y + 2 : box.y + half, w: Math.max(24, box.w - 4), h: Math.max(24, half - 2) },
        label: position === 'top' ? 'Stack above' : 'Stack below',
      }
    }

    // Dropping on an edge rail joins its stack, or starts a column if collapsed.
    const leftRail = event.target.closest<HTMLElement>('.left-rail')
    if (leftRail && resolvedPanel && isLeftStackable) {
      const box = relativeRect(leftRail.getBoundingClientRect(), origin)
      const rect = { x: box.x + box.w, y: box.y + 4, w: 40, h: Math.max(40, box.h - 8) }
      const target = visibleLeftSlots.filter(id => id !== draggedId).at(-1)
      return target
        ? { kind: 'left-stack', target, position: 'bottom', rect, label: 'Stack left' }
        : { kind: 'left-col', rect, label: 'Dock left' }
    }

    const railEl = event.target.closest<HTMLElement>('.right-rail')
    if (railEl && (resolvedPanel !== null || isDesignDrag)) {
      const box = relativeRect(railEl.getBoundingClientRect(), origin)
      return {
        kind: 'right-dock',
        rect: { x: Math.max(0, box.x - 44), y: box.y + 4, w: 40, h: Math.max(40, box.h - 8) },
        label: layout.rightOpen ? 'Stack right' : 'Dock right',
      }
    }

    // 3. Hovering a left dock panel or workspace tool (top/bottom stack OR left/right column).
    const leftTarget = event.target.closest<HTMLElement>('[data-left-slot]')
    if (leftTarget && isLeftStackable) {
      const slotId = leftTarget.dataset.leftSlot as LeftSlotId | undefined
      if (!slotId || slotId === draggedId) return null
      const rect = leftTarget.getBoundingClientRect()
      const box = relativeRect(rect, origin)
      const relY = (y - rect.top) / Math.max(1, rect.height)
      const relX = (x - rect.left) / Math.max(1, rect.width)
      if (relY < 0.35 || (isToolDrag && relY < 0.5)) {
        return {
          kind: 'left-stack',
          target: slotId,
          position: 'top',
          rect: { x: box.x + 2, y: box.y + 2, w: Math.max(24, box.w - 4), h: Math.max(24, Math.round(box.h / 2) - 2) },
          label: 'Stack above',
        }
      }
      if (relY > 0.65 || isToolDrag) {
        const half = Math.round(box.h / 2)
        return {
          kind: 'left-stack',
          target: slotId,
          position: 'bottom',
          rect: { x: box.x + 2, y: box.y + half, w: Math.max(24, box.w - 4), h: Math.max(24, box.h - half - 2) },
          label: 'Stack below',
        }
      }
      if (isPanelId(slotId)) {
        const after = relX >= 0.5
        return {
          kind: 'left-col',
          target: slotId,
          after,
          rect: { x: after ? box.x + box.w - 22 : box.x - 10, y: box.y + 4, w: 32, h: Math.max(40, box.h - 8) },
          label: 'New column',
        }
      }
    }

    // 4. Hovering the center canvas stage (dock to Bottom, Top, Left column, or Right sidebar).
    const canvasEl = event.target.closest<HTMLElement>('.canvas-column')
    if (canvasEl) {
      const rect = canvasEl.getBoundingClientRect()
      const box = relativeRect(rect, origin)
      const relX = (x - rect.left) / Math.max(1, rect.width)
      const relY = (y - rect.top) / Math.max(1, rect.height)
      if (resolvedPanel && !isDesignDrag) {
        if (relY >= 0.78) {
          const stripH = Math.min(96, Math.max(48, Math.round(box.h * 0.2)))
          return {
            kind: 'bottom-edge',
            rect: { x: box.x + 4, y: box.y + box.h - stripH - 4, w: Math.max(48, box.w - 8), h: stripH },
            label: 'Dock to bottom',
          }
        }
        if (relY <= 0.18) {
          const stripH = Math.min(96, Math.max(48, Math.round(box.h * 0.18)))
          return {
            kind: 'top-edge',
            rect: { x: box.x + 4, y: box.y + 4, w: Math.max(48, box.w - 8), h: stripH },
            label: 'Dock to top',
          }
        }
      }
      if (isToolDrag) {
        if (!layout.toolStacked) return null
        return {
          kind: 'left-unstack-tool',
          rect: { x: box.x + 4, y: box.y + 4, w: 48, h: Math.max(40, box.h - 8) },
          label: 'Unstack column',
        }
      }
      if (!isDesignDrag && relX < 0.45) {
        return {
          kind: 'left-col',
          rect: { x: box.x + 4, y: box.y + 4, w: 48, h: Math.max(40, box.h - 8) },
          label: 'Dock left column',
        }
      }
      if (relX >= 0.55) {
        return {
          kind: 'right-dock',
          rect: { x: box.x + box.w - 52, y: box.y + 4, w: 48, h: Math.max(40, box.h - 8) },
          label: layout.rightOpen ? 'Stack right' : 'Dock right',
        }
      }
    }

    return null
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

  async function dropPanel(event: DragEvent) {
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
    const source = dragging
    const resolvedPanel = resolveDraggedEdgePanel(source)
    if (destination && isFilePanelId(resolvedPanel) && !await flushDockedBoard(filePanelDocId(resolvedPanel))) {
      endDrag()
      return
    }
    if (destination) {
      if (destination.kind === 'bottom-edge' && resolvedPanel) {
        layout.dockToEdge(resolvedPanel, 'bottom', destination.index)
        if (resolvedPanel === 'browser') browserStore.closeSidePane()
      } else if (destination.kind === 'top-edge' && resolvedPanel) {
        layout.dockToEdge(resolvedPanel, 'top', destination.index)
        if (resolvedPanel === 'browser') browserStore.closeSidePane()
      } else if (destination.kind === 'left-unstack-tool') {
        layout.unstackLeft('tools')
      } else if (destination.kind === 'left-stack') {
        if (source.kind === 'left') {
          layout.stackLeft(source.id, destination.target, destination.position)
        } else if (resolvedPanel === 'browser') {
          layout.stackLeft('browser', destination.target, destination.position)
          browserStore.closeSidePane()
        } else if (resolvedPanel && (isPanelId(resolvedPanel) || resolvedPanel === 'chat')) {
          layout.stackLeft(resolvedPanel, destination.target, destination.position)
        }
      } else if (destination.kind === 'left-col') {
        if (resolvedPanel && isPanelId(resolvedPanel)) {
          layout.dock(resolvedPanel, 'left', destination.target, destination.after)
          layout.open(resolvedPanel)
        } else if (resolvedPanel) {
          layout.dockPanel(resolvedPanel, 'left')
          if (resolvedPanel === 'browser') browserStore.closeSidePane()
        }
      } else if (destination.kind === 'right-stack') {
        const rightTarget: RightView | null = source.kind === 'right' ? source.id : resolvedPanel
        if (rightTarget) {
          layout.stackRight(rightTarget, destination.position, destination.anchor)
          if (rightTarget === 'browser') browserStore.closeSidePane()
        }
      } else if (destination.kind === 'right-dock') {
        const rightTarget: RightView | null = source.kind === 'right' ? source.id : resolvedPanel
        if (rightTarget) {
          if (layout.rightOpen) layout.stackRight(rightTarget, 'bottom')
          else if (rightTarget === 'design') layout.selectRight('design')
          else layout.dockPanel(rightTarget, 'right')
          if (rightTarget === 'browser') browserStore.closeSidePane()
        }
      }
      if (browserFeature.enabled) browserStore.requestBoundsSync()
    }
    endDrag()
  }

  function toggleChat() {
    if (layout.isDetached('chat')) {
      focusOrDockDetached('chat', false)
      return
    }
    if (layout.edgeZoneOf('chat') !== null || layout.leftExtras.includes('chat')) {
      layout.dockPanel('chat', 'right')
      void chat?.focusComposer()
      return
    }
    if (chatOpen && !layout.isRightStacked) {
      layout.rightOpen = false
      const target = chatReturnFocus?.isConnected ? chatReturnFocus : document.getElementById('chat-toggle')
      target?.focus({ preventScroll: true })
    } else if (chatOpen && layout.isRightStacked) {
      layout.closeRightView('chat')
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

  function toggleUtilityPanel(id: 'files' | 'usage' | 'controls') {
    if (layout.isDetached(id)) focusOrDockDetached(id)
    else if (windowWidth <= 560 && !layout.visible(id) && layout.panelZone(id) === 'left') selectLeftPanel(id, false)
    else layout.toggle(id)
  }

  function openFromControls(action: () => void) {
    if (windowWidth <= 560 && layout.leftSlotVisible('controls')) layout.close('controls')
    action()
  }

  function toggleLeftSidebar() {
    if (!leftOpen && windowWidth <= 560) layout.rightOpen = false
    layout.setLeftOpen(!leftOpen)
  }

  function selectLeftPanel(id: PanelId | LeftExtraId, stack: boolean) {
    const zone = layout.panelZone(id)
    if (zone === 'detached') {
      focusOrDockDetached(id, stack)
    } else if (zone === 'left') {
      if (windowWidth <= 560) layout.rightOpen = false
      layout.selectLeft(id, stack, visibleLeftSlots)
    } else if (isPanelId(id)) {
      layout.toggle(id)
    }
  }

  /** Collapses or reopens the Files sidebar and keeps keyboard focus on its toggle. */
  async function toggleFiles() {
    const closing = layout.visible('files')
    const inside = closing && !!document.activeElement?.closest('[data-dock="files"]')
    toggleUtilityPanel('files')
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
    if (dictionaryAvailable && mod && event.shiftKey && !event.altKey && (event.key.toLowerCase() === 'd' || event.code === 'KeyD')) {
      event.preventDefault()
      if (!event.repeat) openDictionary()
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
        <Button variant="ghost" size="sm" title={'Return to the ' + back.toLowerCase() + ' (Esc)'} onclick={() => void closePluginView()}>
          {back}
        </Button>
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

<BitsTooltip.Provider delayDuration={350}>
<div class="app" lang="en" dir="ltr" data-theme={theme}
  style:--accent-light={settings.accent.light}
  style:--accent-dark={settings.accent.dark}
  style:--accent-fill={settings.accent.fill}
  style:--ui-font={settings.uiFontStack}
  style:--writing-font={settings.fontStack}
  style:--writing-size={settings.appearance.fontSize + 'px'}
  style:--writing-leading={String(settings.appearance.lineHeight)}>
  {#if winTitleBarHeight}
    <WinTitleBar title={studio.folder?.name || studio.project?.name} />
  {/if}
  <div
    class="workspace-region"
    role="presentation"
    bind:this={workspaceRegionEl}
    bind:clientHeight={workspaceHeight}
    ondragover={dragOver}
    ondrop={dropPanel}
    ondragleave={event => {
      if (!(event.relatedTarget instanceof Node) || !workspaceRegionEl.contains(event.relatedTarget)) drop = null
    }}
  >
    <AppearanceRequests />
    <DesignRenderRequests />
    <Masthead {shell} bind:toolsExpanded {toolWidth} bind:this={masthead} {toolsOpen} {studioView} studioViewTitle={studioViewTitle(studioView)}
      ontogglebrowser={toggleBrowserSidePane}
      active={!!editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas && !pluginTab}
      deck={isPresentation && !pluginTab} sheet={isSpreadsheet && !pluginTab} canvas={isCanvas && !pluginTab} design={isDesign && !pluginTab} page={mastheadPage}
      canvasExport={canvasWorkspace?.exportPanel()}
      onreview={() => { panel = 'conflict' }}
      onmailmerge={() => { if (editor.draft && !isPresentation && !isSpreadsheet && !isDesign && !isCanvas) panel = 'mailmerge' }}
      onopen={value => { panel = value }} onexported={file => { exported = file }}
      toolLayoutOptions={leftLayoutOptions('tools')}
      ontoollayout={action => runLeftLayoutAction('tools', action)}
      ontooldrag={startDrag}
      ontooldragend={endDrag} />
    {#if drop}
      <div
        class="drop-preview"
        aria-hidden="true"
        style:inset-inline-start={drop.rect.x + 'px'}
        style:inset-block-start={drop.rect.y + 'px'}
        style:inline-size={drop.rect.w + 'px'}
        style:block-size={drop.rect.h + 'px'}
      >
        <span class="drop-preview-label">{drop.label}</span>
      </div>
    {/if}
    <canvas class="panel-chrome" width="768" height="88" hidden aria-hidden="true" use:chromeShader></canvas>
  </div>

  {#if !hideActivityBar}
    <WorkingAgentIndicator projectId={studio.projectId} workspaceName={studio.folder?.name || studio.project?.name}
      projectName={id => studio.cards.find(card => card.projectId === id)?.name || 'Other project'}
      documentName={id => studio.documents.find(doc => doc.id === id)?.title}
      onfocusagent={focusAgent} />
  {/if}

  {#snippet shell(workspaceTools: Snippet, toolDock: Snippet<[boolean?, (PanelId | 'tools')?]>, heading: Snippet)}
    <nav class="left-rail" aria-label="Left sidebar">
      <PanelFrame />
      <div class="rail-header">
        <IconButton class="rail-toggle"
          label={leftOpen ? 'Hide left sidebar' : 'Show left sidebar'}
          title={leftOpen ? 'Hide left sidebar' : 'Show left sidebar'}
          aria-expanded={leftOpen}
          onclick={toggleLeftSidebar}>
          {#if leftOpen}<PanelLeft size={15} strokeWidth={1.75} />{:else}<PanelLeftOpen size={15} strokeWidth={1.75} />{/if}
        </IconButton>
      </div>
      {#each leftRailItems as id (id)}
        {@const Icon = edgePanelIcon(id)}
        {@const pluginPanel = isPanelId(id) ? railIndicator(id) : undefined}
        {@const detached = layout.isDetached(id)}
        {@const active = isPanelId(id) ? layout.visible(id) : layout.leftSlotVisible(id)}
        {@const name = isPanelId(id) ? railAriaLabel(id) : edgePanelLabel(id)}
        <Button variant="plain" class={['rail-button', { active, detached, 'indicator-active': Boolean(pluginPanel?.active) }]}
          id={id === 'files' ? 'files-toggle' : id === 'usage' ? 'usage-rail-toggle' : undefined}
          data-panel={id} data-tone={pluginPanel?.tone} data-detached={detached ? 'true' : undefined}
          aria-label={name} aria-pressed={active}
          title={detached ? name + ' (detached window) · Click to focus · Shift+Click to dock back'
            : layout.panelZone(id) === 'left' ? name + ' · Click to open · Shift+click to stack' : name}
          draggable={!detached} ondragstart={event => startDrag(id, event)} ondragend={endDrag}
          onclick={event => selectLeftPanel(id, event.shiftKey)}>
          <Icon size={17} strokeWidth={1.75} />
        </Button>
      {/each}
      <UpdateButton {updates} />
      <Button variant="plain" class="rail-button" id="controls-toggle"
        title={controlsTitle} aria-label={t('controlsPanel')} aria-pressed={controlsOpen}
        onclick={() => toggleUtilityPanel('controls')}>
        <SlidersHorizontal size={17} strokeWidth={1.75} />
      </Button>
    </nav>
    <!-- Docks, the centre column and chat. Studio views show inside the centre column, never over the sidebars. -->
    <div class="workspace-scroll" dir="ltr">
      <div class="workspace" role="presentation" style:min-inline-size={workspaceMinWidth + 'px'} bind:this={workspaceSurface}>
        {#each workspaceItems as entry (entry.id)}
          {#if entry.id === 'canvas'}
            {#if contextualTools && !rightHasFiles && !leftColumns.some(column => column.hasFiles)}
              {@render workspaceTools()}
            {/if}
            {@render toolDock()}
            <div class="canvas-column" data-recorder-zone="workspace">
              {#if visibleTopPanels.length > 0}
                <EdgePanelHost {workspaceHeight}
                  edge="top"
                  panels={visibleTopPanels}
                  ratios={visibleTopRatios}
                  height={layout.topHeight}
                  panelTitle={edgePanelLabel}
                  panelIcon={edgePanelIcon}
                  panelHeading={id => (id === 'files' ? vaultHeading : undefined)}
                  layoutOptions={id => edgeLayoutOptions('top', id)}
                  onlayoutaction={(id, action) => runEdgeLayoutAction('top', id, action)}
                  onclose={id => layout.removeFromEdge(id, 'top')}
                  ondragstart={(id, event) => startEdgeDrag('top', id, event)}
                  ondragend={endDrag}
                  onheightresize={(nextHeight, persist) => {
                    layout.setEdgeHeight('top', nextHeight, workspaceHeight, persist)
                    if (browserFeature.enabled) browserStore.requestBoundsSync()
                  }}
                  onheightreset={() => {
                    layout.resetEdgeHeight('top')
                    if (browserFeature.enabled) browserStore.requestBoundsSync()
                  }}
                  onsplitresize={(dividerIndex, firstRatio, persist) => {
                    layout.setEdgeSplitRatio('top', dividerIndex, firstRatio, persist)
                    if (browserFeature.enabled) browserStore.requestBoundsSync()
                  }}
                  onsplitreset={() => {
                    layout.resetEdgeSplitRatios('top')
                    if (browserFeature.enabled) browserStore.requestBoundsSync()
                  }}
                  renderBody={edgePanelBody}
                />
              {/if}
              <div class="canvas-stage">
                {#if studioView || pluginTab}
                  <PanelFrame />
                  {#if !studioView && (!hostWorkspaceTab || isRecorderTabKey(hostWorkspaceTab.key))}
                    <header class="document-header">
                      <span class="document-header-spacer" aria-hidden="true"></span>
                      <div class="document-header-center">{@render heading()}</div>
                      <div class="document-header-actions">
                        <IconButton
                          size="sm"
                          class="document-close-btn"
                          label="Close"
                          title="Close"
                          data-main-close="plugin-tab"
                          onclick={() => closeMainPluginTab()}
                        >
                          <X size={14} strokeWidth={1.75} />
                        </IconButton>
                      </div>
                    </header>
                  {/if}
                {/if}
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
                    {/if}
                  </div>
                {/if}
                {#if pluginTab && !hostWorkspaceTab}<div class="tab-slot" hidden={!!studioView} inert={!!studioView}><PluginWorkspacePage tab={pluginTab} /></div>{/if}
                {#if hostWorkspaceTab && !studioView}
                  {@const HostTab = hostWorkspaceTabs[hostWorkspaceTab.key].component}
                  {@const isBrowserHostTab = hostWorkspaceTab.key === BROWSER_TAB_KEY || hostWorkspaceTab.key === BROWSER_TAB_MODE}
                  {#if HostTab}<div class="tab-slot"><HostTab onswitchtosidepane={dockBrowserToSidePane} onopensidebar={() => layout.open(RECORDER_PANEL_KEY)} layoutOptions={isBrowserHostTab ? browserWorkspaceLayoutOptions() : undefined} onlayoutaction={isBrowserHostTab ? runBrowserWorkspaceLayoutAction : undefined} onclose={isBrowserHostTab ? () => void closeMainDocument() : undefined} /></div>{/if}
                {/if}
                <!-- The open item stays mounted under a plugin page or studio view, so it keeps its state and unsaved edits. -->
                <div
                  class="canvas-workspace"
                  class:split-vertical={showBrowserSidePane && layout.centerSplitOrientation === 'vertical'}
                  class:split-swapped={showBrowserSidePane && layout.centerSplitSwapped}
                  style:--doc-flex={showBrowserSidePane && layout.centerSplitOrientation === 'vertical'
                    ? `${layout.centerSplitSwapped ? 1 - layout.centerSplitRatio : layout.centerSplitRatio} 1 0`
                    : undefined}
                  style:--browser-flex={showBrowserSidePane && layout.centerSplitOrientation === 'vertical'
                    ? `${layout.centerSplitSwapped ? layout.centerSplitRatio : 1 - layout.centerSplitRatio} 1 0`
                    : undefined}
                  hidden={!!pluginTab || !!studioView}
                  inert={!!pluginTab || !!studioView}
                >
                  <div class="canvas-primary">
                    <PanelFrame />
                    {#if !studioView && !pluginTab}
                      {#if canCloseMainContent}
                        <header class="document-header">
                          <span class="document-header-spacer" aria-hidden="true"></span>
                          <div class="document-header-center">{@render heading()}</div>
                          <div class="document-header-actions">
                            {#if mainFileDockable}
                              <PanelLayoutMenu
                                label="File layout"
                                options={mainFileLayoutOptions()}
                                onselect={action => void runMainFileLayoutAction(action)}
                              />
                            {/if}
                            {#if canCloseMainContent}
                              <IconButton
                                size="sm"
                                class="document-close-btn"
                                label="Close"
                                title="Close"
                                data-main-close="document"
                                onclick={() => void closeMainDocument()}
                              >
                                <X size={14} strokeWidth={1.75} />
                              </IconButton>
                            {/if}
                          </div>
                        </header>
                      {/if}
                    {/if}
                    {#if fileEditors.active}
                      {#key fileEditors.active}
                        <PluginFileEditorHost session={fileEditors.active} onplugins={() => { studioView = 'plugins' }} />
                      {/key}
                    {:else}
                    {#if showReturnToCanvas && canvasStatus.returnToCanvas}
                      {@const back = canvasStatus.returnToCanvas}
                      <div class="canvas-return-bar" role="region" aria-label="Return to canvas">
                        <Button variant="plain" class="canvas-return-pill" title={'Return to ' + back.canvasTitle}
                          disabled={studio.switching} onclick={() => void returnToCanvasBoard()}>
                          <ArrowLeft size={14} strokeWidth={1.85} aria-hidden="true" />
                          <span>Back to <bdi dir="auto">{back.canvasTitle}</bdi></span>
                        </Button>
                        <IconButton class="canvas-return-dismiss" label="Dismiss return to canvas" title="Dismiss"
                          onclick={() => canvasStatus.clearReturnToCanvas()}>
                          <X size={13} strokeWidth={1.85} aria-hidden="true" />
                        </IconButton>
                      </div>
                    {/if}
                    {#if editor.draft && studio.importNoticeId === editor.draft.document.id}
                      <ImportNotice kind={editor.draft.document.kind} onclose={() => { studio.importNoticeId = '' }} />
                    {/if}
                    <main class="writing-pane" class:seamless={canShowTools && !editor.pagesView && !editor.pageMode}
                      class:deck-pane={isPresentation} class:grid-pane={isSpreadsheet} class:canvas-pane={isCanvas || isDesign} bind:this={writingSurface} dir="ltr"
                      hidden={!!pluginTab || !!studioView} inert={!!pluginTab || !!studioView}>
                  {#if studio.error}
                    <div class="workspace-error">
                      <p role="alert">{studio.error}</p>
                      <Button variant="ghost" onclick={() => { studio.error = ''; void studio.refresh() }}>{t('retry')}</Button>
                    </div>
                  {/if}
                  {#if studio.importError}
                    <div class="workspace-error">
                      <p role="alert" dir="auto">{studio.importError}</p>
                      <Button variant="ghost" onclick={() => { studio.importError = '' }}>{t('close')}</Button>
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
                            <designView.component bind:this={designWorkspace} documentId={document.id}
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
                              onexported={file => { exported = file }}
                              onexport={!studioView && !pluginTab ? () => masthead?.showCanvasExport() : undefined}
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
                              disabled={editor.pagesView || editor.locked || studio.switching || aiLocked} onoutline={docks.some(dock => dock.id === 'outline') || visibleRightOrder.includes('outline') || visibleBottomPanels.includes('outline') || visibleTopPanels.includes('outline') ? updateOutline : undefined}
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
                    {#if layout.centerSplitOrientation === 'vertical'}
                      <RowSplitter
                        label="Resize document and browser split"
                        ratio={layout.centerSplitRatio}
                        onresize={(nextRatio, persist) => {
                          layout.setCenterSplitRatio(nextRatio, persist)
                          browserStore.requestBoundsSync()
                        }}
                        onreset={() => {
                          layout.resetCenterSplitRatio()
                          browserStore.requestBoundsSync()
                        }}
                      />
                    {/if}
                    <div
                      class="browser-pane-slot"
                      class:vertical={layout.centerSplitOrientation === 'vertical'}
                      style:--browser-pane-width={`${browserStore.sidePaneWidth}px`}
                    >
                      <browserSidePaneView.component
                        orientation={layout.centerSplitOrientation}
                        swapped={layout.centerSplitSwapped}
                        layoutOptions={browserSidePaneLayoutOptions()}
                        onlayoutaction={runBrowserSidePaneLayoutAction}
                        ondragstart={startBrowserDrag}
                        ondragend={endDrag}
                        ontoggleorientation={() => {
                          layout.toggleCenterSplitOrientation()
                          browserStore.requestBoundsSync()
                        }}
                        onswap={() => {
                          layout.swapCenterSplit()
                          browserStore.requestBoundsSync()
                        }}
                        onpoptotab={() => browserStore.popToWorkspaceTab()}
                        onclose={() => browserStore.closeSidePane()}
                      />
                    </div>
                  {/if}
                </div>
                {#if plugins.safeMode.active}
                  <div class="safe-mode" data-browser-cutout="10" role="status">
                    <ShieldAlert size={15} aria-hidden="true" />
                    <span class="safe-mode-label">Safe Mode</span>
                    <span class="safe-mode-text">
                      {plugins.safeMode.reason === 'crash_guard' ? 'Edzet did not start cleanly twice. Added plugins are paused.' : 'Added plugins are paused.'}
                    </span>
                    <Button variant="ghost" size="sm" title="Review plugins in Plugins Studio" onclick={() => { studioView = 'plugins' }}>Open Plugins</Button>
                    <Button variant="ghost" size="sm" title="Resume the paused plugins now" disabled={leavingSafeMode} onclick={() => void exitSafeMode()}>Exit Safe Mode</Button>
                  </div>
                {/if}
                <div class="canvas-notices-anchor">
                  <div class="canvas-notices">
                    <PluginToasts />
                    <BrowserDownloadToasts {platform} enabled={!layout.isDetached('browser')} />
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
                          <Button variant="ghost" size="sm" title="Cancel publishing" onclick={() => job.cancel()}>Cancel</Button>
                        {:else}
                          <IconButton size="sm" label="Dismiss" title="Dismiss" onclick={() => plugins.dismissPublish()}>
                            <X size={14} strokeWidth={1.75} />
                          </IconButton>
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
              {#if visibleBottomPanels.length > 0}
                <EdgePanelHost {workspaceHeight}
                  edge="bottom"
                  panels={visibleBottomPanels}
                  ratios={visibleBottomRatios}
                  height={layout.bottomHeight}
                  panelTitle={edgePanelLabel}
                  panelIcon={edgePanelIcon}
                  panelHeading={id => (id === 'files' ? vaultHeading : undefined)}
                  layoutOptions={id => edgeLayoutOptions('bottom', id)}
                  onlayoutaction={(id, action) => runEdgeLayoutAction('bottom', id, action)}
                  onclose={id => layout.removeFromEdge(id, 'bottom')}
                  ondragstart={(id, event) => startEdgeDrag('bottom', id, event)}
                  ondragend={endDrag}
                  onheightresize={(nextHeight, persist) => {
                    layout.setEdgeHeight('bottom', nextHeight, workspaceHeight, persist)
                    if (browserFeature.enabled) browserStore.requestBoundsSync()
                  }}
                  onheightreset={() => {
                    layout.resetEdgeHeight('bottom')
                    if (browserFeature.enabled) browserStore.requestBoundsSync()
                  }}
                  onsplitresize={(dividerIndex, firstRatio, persist) => {
                    layout.setEdgeSplitRatio('bottom', dividerIndex, firstRatio, persist)
                    if (browserFeature.enabled) browserStore.requestBoundsSync()
                  }}
                  onsplitreset={() => {
                    layout.resetEdgeSplitRatios('bottom')
                    if (browserFeature.enabled) browserStore.requestBoundsSync()
                  }}
                  renderBody={edgePanelBody}
                />
              {/if}
            </div>
          {:else if entry.column}
            {@const column = entry.column}
            {#if column.slots.length === 1 && column.slots[0].kind === 'panel'}
              {@const item = column.slots[0].panel}
              {@const pluginPanel = plugins.panels.find(panel => panel.dockId === item.id)}
              <div class="dock-slot" data-recorder-zone="sidebar">
                <DockPanel id={item.id} side={item.side} width={item.width} label={isFilePanelId(item.id) ? railLabel(item.id) : pluginPanel?.title}
                  selfHeader={isFilePanelId(item.id)}
                  heading={item.id === 'files' ? vaultHeading : undefined}
                  layoutOptions={leftLayoutOptions(item.id)}
                  onlayoutaction={action => runLeftLayoutAction(item.id, action)}
                  ondrag={startDrag} ondragend={endDrag}>
                  {@render leftPanelBody(item, pluginPanel)}
                </DockPanel>
                {#if contextualTools && item.id === 'files'}{@render workspaceTools()}{/if}
              </div>
            {:else}
              <div class="dock-slot" data-recorder-zone="sidebar">
                <div class="dock-column" style:inline-size={column.width + 'px'}>
                  {#each column.slots as slot, slotIndex (column.slotIds[slotIndex])}
                    {#if slotIndex > 0 && column.groupAnchor}
                      <RowSplitter
                        label="Resize stacked left panels"
                        ratio={column.ratios[slotIndex - 1] ?? 0.5}
                        pairSum={(column.ratios[slotIndex - 1] ?? 0.5) + (column.ratios[slotIndex] ?? 0.5)}
                        onresize={(nextFirst, persist) => layout.setLeftSplitRatio(column.groupAnchor!, column.slotIds, slotIndex - 1, nextFirst, persist)}
                        onreset={() => layout.resetLeftSplitRatio(column.groupAnchor!)}
                      />
                    {/if}
                    <div class="dock-cell" class:not-first={slotIndex > 0} style:flex={`${column.ratios[slotIndex] ?? 0.5} 1 0`}>
                      {#if slot.kind === 'tool'}
                        {@render toolDock(true, column.primaryId)}
                      {:else if slot.kind === 'chat'}
                        <div class="dock-extra-cell" data-left-slot="chat" data-left-extra="chat">
                          <PanelFrame />
                          <BottomChat open sidebarOpen embedded onclose={() => layout.removeLeftExtra('chat')}
                            onsetup={openSetup} chatLayoutOptions={leftLayoutOptions('chat')}
                            onchatlayoutaction={action => runLeftLayoutAction('chat', action)}
                            ondragstart={(_view, event) => startDrag('chat', event)} ondragend={endDrag} />
                        </div>
                      {:else if slot.kind === 'browser'}
                        <div class="dock-extra-cell" data-left-slot="browser" data-left-extra="browser">
                          <PanelFrame />
                          {#if activeBrowserSurface === 'left' && browserSidePaneView.component}
                            <browserSidePaneView.component
                              embedded
                              layoutOptions={leftLayoutOptions('browser')}
                              onlayoutaction={action => runLeftLayoutAction('browser', action)}
                              ondragstart={event => startDrag('browser', event)}
                              ondragend={endDrag}
                              onpoptotab={() => {
                                layout.removeLeftExtra('browser')
                                openBrowserWorkspaceTab()
                              }}
                              onclose={() => {
                                layout.removeLeftExtra('browser')
                                browserStore.closeSidePane()
                              }}
                            />
                          {/if}
                        </div>
                      {:else}
                        {@const item = slot.panel}
                        {@const pluginPanel = plugins.panels.find(panel => panel.dockId === item.id)}
                        <DockPanel id={item.id} side={item.side} width={column.width} stacked resizeId={column.primaryId}
                          selfHeader={isFilePanelId(item.id)}
                          label={isFilePanelId(item.id) ? railLabel(item.id) : pluginPanel?.title}
                          heading={item.id === 'files' ? vaultHeading : undefined}
                          layoutOptions={leftLayoutOptions(item.id)}
                          onlayoutaction={action => runLeftLayoutAction(item.id, action)}
                          ondrag={startDrag} ondragend={endDrag}>
                          {@render leftPanelBody(item, pluginPanel)}
                        </DockPanel>
                      {/if}
                    </div>
                  {/each}
                </div>
                {#if contextualTools && column.hasFiles}{@render workspaceTools()}{/if}
              </div>
            {/if}
          {/if}
        {/each}
      </div>
    </div>

    <!-- One full-height right sidebar: Chat, a right-side panel, or 2+ stacked vertically at the same width.
         Chat stays mounted while collapsed or covered, keeping active turns and subscriptions alive. -->
    <div class="chat-sidebar" data-recorder-zone="chat" class:open={layout.rightOpen && visibleRightOrder.length > 0}>
      {#if contextualTools && rightHasFiles}{@render workspaceTools()}{/if}
      <BottomChat bind:this={chat} open={chatOpen} sidebarOpen={layout.rightOpen && visibleRightOrder.length > 0}
        canvasWidth={browserWorkspace || showBrowserSidePane ? BROWSER_COMFORT_MIN : undefined} reservedWidth={dockWidth}
        onremote={() => { if (!chatOpen) layout.selectRight('chat') }} onclose={toggleChat} onsetup={openSetup}
        panel={inspectorOpen || rightPanelView ? rightView : undefined} panelTitle={inspectorOpen ? 'Design Inspector' : rightPanelView ? rightViewLabel(rightPanelView) : ''}
        panelHeading={rightPanel?.id === 'files' || rightHasFiles ? vaultHeading : undefined}
        panelIcon={inspectorOpen ? SlidersHorizontal : rightPanelView ? rightViewIcon(rightPanelView) : undefined}
        onpanelclose={() => { if (inspectorOpen) layout.closeRightView('design'); else if (rightPanelView) layout.closeRightView(rightPanelView) }}
        panelLayoutOptions={inspectorOpen ? rightLayoutOptions('design') : rightPanelView ? rightLayoutOptions(rightPanelView) : undefined}
        onpanellayoutaction={action => { if (inspectorOpen) runRightLayoutAction('design', action); else if (rightPanelView) runRightLayoutAction(rightPanelView, action) }}
        chatLayoutOptions={rightLayoutOptions('chat')}
        onchatlayoutaction={action => runRightLayoutAction('chat', action)}
        rightOrder={visibleRightOrder}
        rightRatios={visibleRightRatios}
        stackedPanels={rightStackedItems}
        renderPanel={rightViewFor}
        ondragstart={startRightDrag}
        ondragend={endDrag}
        onsplitresize={(dividerIndex, firstRatio, persist) => layout.setRightSplitRatio(dividerIndex, firstRatio, persist)}
        onsplitreset={() => layout.resetRightSplitRatios()} />
    </div>
    <nav class="right-rail" aria-label="Right sidebar">
      <PanelFrame />
      <div class="rail-header">
        <IconButton class="rail-toggle"
          label={layout.rightOpen ? 'Hide right sidebar' : 'Show right sidebar'}
          title={layout.rightOpen ? 'Hide right sidebar' : 'Show right sidebar'}
          aria-expanded={layout.rightOpen}
          onclick={() => { if (!visibleRightOrder.length) toggleChat(); else layout.rightOpen = !layout.rightOpen }}>
          {#if layout.rightOpen}<PanelRightClose size={15} strokeWidth={1.75} />{:else}<PanelRightOpen size={15} strokeWidth={1.75} />{/if}
        </IconButton>
      </div>
      <Button variant="plain" class={['rail-button', { active: chatOpen, detached: layout.isDetached('chat') }]} id="chat-toggle" aria-controls="bottom-chat" aria-expanded={chatOpen} title="Chat" aria-label="Chat" aria-pressed={chatOpen}
        data-detached={layout.isDetached('chat') ? 'true' : undefined}
        onclick={event => {
          if (layout.isDetached('chat')) {
            focusOrDockDetached('chat', event.shiftKey)
            return
          }
          if (event.shiftKey) layout.toggleRightStack('chat')
          else toggleChat()
        }}
        oncontextmenu={event => {
          if (!layout.isDetached('chat')) return
          contextMenu.open(event, [
            { label: 'Focus Chat window', run: () => focusOrDockDetached('chat', false) },
            { label: 'Dock back to main window', run: () => focusOrDockDetached('chat', true) },
          ])
        }}>
        <MessageSquare size={17} strokeWidth={1.75} />
      </Button>
      {#if designActive}
        <Button variant="plain" class={['rail-button', { active: inspectorOpen }]} title="Design Inspector · Shift+Click to stack" aria-label="Design Inspector"
          aria-pressed={inspectorOpen} onclick={event => event.shiftKey ? layout.toggleRightStack('design') : layout.selectRight('design')}><SlidersHorizontal size={17} strokeWidth={1.75}/></Button>
      {/if}
      {#if browserFeature.enabled && (layout.rightStack.includes('browser') || layout.isDetached('browser'))}
        {@const browserDetached = layout.isDetached('browser')}
        {@const browserRightActive = !browserDetached && layout.rightOpen && visibleRightOrder.includes('browser')}
        <Button variant="plain" class={['rail-button', { active: browserRightActive, detached: browserDetached }]}
          data-detached={browserDetached ? 'true' : undefined}
          title={browserDetached ? 'Browser (detached window) · Click to focus · Shift+Click to dock back' : 'Browser · Shift+Click to stack'}
          aria-label="Browser"
          aria-pressed={browserRightActive}
          onclick={event => {
            if (browserDetached) {
              focusOrDockDetached('browser', event.shiftKey)
              return
            }
            if (event.shiftKey) layout.toggleRightStack('browser')
            else layout.selectRight('browser')
          }}
          oncontextmenu={event => {
            if (!browserDetached) return
            contextMenu.open(event, [
              { label: 'Focus Browser window', run: () => focusOrDockDetached('browser', false) },
              { label: 'Dock back to main window', run: () => focusOrDockDetached('browser', true) },
            ])
          }}>
          <Globe size={17} strokeWidth={1.75} />
        </Button>
      {/if}
      {#each railPanels as item (item.id)}
        {@const Icon = railIcon(item.id)}
        {@const pluginPanel = railIndicator(item.id)}
        {@const detached = layout.isDetached(item.id)}
        <Button variant="plain" class={['rail-button', { active: !detached && layout.rightOpen && visibleRightOrder.includes(item.id), detached, 'indicator-active': Boolean(pluginPanel?.active) }]}
          data-tone={pluginPanel?.tone}
          data-detached={detached ? 'true' : undefined}
          title={detached ? railTooltip(item.id) + ' (detached window) · Click to focus · Shift+Click to dock back' : railTooltip(item.id) + ' · Shift+Click to stack'}
          aria-label={railAriaLabel(item.id)}
          aria-pressed={layout.rightOpen && visibleRightOrder.includes(item.id)}
          onclick={event => {
            if (detached) {
              focusOrDockDetached(item.id, event.shiftKey)
              return
            }
            if (event.shiftKey) layout.toggleRightStack(item.id)
            else layout.selectRight(item.id)
          }}
          oncontextmenu={event => {
            if (!detached) return
            contextMenu.open(event, [
              { label: 'Focus ' + railLabel(item.id) + ' window', run: () => focusOrDockDetached(item.id, false) },
              { label: 'Dock back to main window', run: () => focusOrDockDetached(item.id, true) },
            ])
          }}>
          <Icon size={17} strokeWidth={1.75} />
        </Button>
      {/each}
    </nav>
  {/snippet}

  {#snippet projectFiles()}
    <DocumentTree onmode={changeMode} onreview={() => { panel = 'conflict' }} viewActive={!!studioView} onselectitem={() => {
        markUserNavigation()
        mainDocumentClosed = false
        studioView = null
        if (windowWidth <= 560 && layout.leftSlotVisible('files')) layout.setLeftOpen(false)
      }}
      onselectbrowser={id => void openBrowserFile(id)}
      oncreatebrowser={folderId => void createBrowserFileInVault(folderId)}
      onopeninpanel={(doc, target) => void openFileInPanel(doc, target)}
      isDockedFile={docId => layout.isFileDocked(docId)}
      onfocusdockedfile={docId => focusDockedFile(docId)}
      onexportcanvas={() => canvasWorkspace?.openExport()}
      ontemplates={() => { panel = 'templates' }}
      onimport={() => void importDocuments()} onexported={file => { exported = file }} />
  {/snippet}

  {#snippet controlsHub()}
    <ControlsPanel
      outline={textDocumentOpen && !studioView}
      {studioView}
      activeText={textDocumentOpen && !studioView}
      canvasOpen={isCanvas && !pluginTab && !studioView}
      {toolsOpen}
      onselect={value => { panel = value }}
      ontogglepanel={toggleUtilityPanel}
      onopenappearance={() => openFromControls(showAppearance)}
      ontogglesettings={() => openFromControls(toggleSettings)}
      onphone={() => openFromControls(openPhone)}
      ontoggleplugins={() => openFromControls(() => toggleStudio('plugins'))}
      ontogglebrowser={toggleBrowserSidePane}
      oncanvasundo={() => canvasWorkspace?.undo()}
      oncanvasredo={() => canvasWorkspace?.redo()}
    />
  {/snippet}

  {#snippet leftPanelBody(item: { id: PanelId }, pluginPanel: ReturnType<typeof railPanel>)}
    {#if item.id === 'files'}
      {@render projectFiles()}
    {:else if item.id === 'usage'}
      <UsagePanel />
    {:else if item.id === 'controls'}
      {@render controlsHub()}
    {:else if item.id === 'outline'}
      <OutlinePanel headings={outlineHeadings} onjump={start => void jumpToHeading(start)} />
    {:else if item.id === 'citations'}
      {#if citationsPanel.component}<citationsPanel.component onJumpToLine={jumpToCitation} onInsertCitation={insertCitation} />{/if}
    {:else if isFilePanelId(item.id)}
      {@const fileId = item.id}
      <DockedFilePanel
        documentId={filePanelDocId(fileId)}
        hostEdge="left"
        layoutOptions={filePanelLayoutOptions('left', fileId)}
        onlayoutaction={action => runFilePanelLayoutAction('left', fileId, action)}
        onexpand={docId => void expandFileToMain(docId)}
        onclose={() => layout.closeFilePanel(fileId)}
        onrouteBrowser={docId => {
          layout.closeFilePanel(fileId)
          void routeBrowserFileToPanel(docId, 'dock:left')
        }}
        ondragstart={event => startDrag(fileId, event)}
        ondragend={endDrag}
        onexported={file => { exported = file }}
        onsetup={openSetup}
        onopenlink={action => void openCanvasLink(action)}
      />
    {:else if dhivehiFeature.enabled && isDhivehiPanelKey(pluginPanel?.key)}
      {#if dictionaryPanel.component}<dictionaryPanel.component />{/if}
    {:else if recorderEnabled && isRecorderPanelKey(pluginPanel?.key)}
      {#if recorderSidebarView.component}<recorderSidebarView.component onopenstudio={openRecorderStudioTab} />{/if}
    {:else if pluginPanel}
      {#key pluginPanel}<PluginPanel panel={pluginPanel} />{/key}
    {/if}
  {/snippet}

  {#snippet rightViewFor(view: RightView)}
    {@const matchedPlugin = isPanelId(view) ? railPanel(view) : undefined}
    {#if view === 'design'}
      {#if inspectorView.component && designWorkspace}<inspectorView.component d={designWorkspace.controller()} />{/if}
    {:else if view === 'files'}
      {@render projectFiles()}
    {:else if view === 'usage'}
      <UsagePanel />
    {:else if view === 'controls'}
      {@render controlsHub()}
    {:else if view === 'outline'}
      <OutlinePanel headings={outlineHeadings} onjump={start => void jumpToHeading(start)} />
    {:else if view === 'citations'}
      {#if citationsPanel.component}<citationsPanel.component onJumpToLine={jumpToCitation} onInsertCitation={insertCitation} />{/if}
    {:else if view === 'history' || view === 'export' || view === 'appearance' || view === 'canvas-options' || view === 'plugin-menu'}
      <ToolPanelBody tool={view} canvasExport={canvasWorkspace?.exportPanel()} onclose={() => layout.closeRightView(view)} onexported={file => { exported = file }} />
    {:else if view === 'browser'}
      {#if activeBrowserSurface === 'right' && browserSidePaneView.component}
        <browserSidePaneView.component
          embedded
          layoutOptions={rightLayoutOptions('browser')}
          onlayoutaction={action => runRightLayoutAction('browser', action)}
          ondragstart={event => startRightDrag('browser', event)}
          ondragend={endDrag}
          onpoptotab={() => {
            layout.closeRightView('browser')
            openBrowserWorkspaceTab()
          }}
          onclose={() => {
            layout.closeRightView('browser')
            browserStore.closeSidePane()
          }}
        />
      {/if}
    {:else if isFilePanelId(view)}
      <DockedFilePanel
        documentId={filePanelDocId(view)}
        hostEdge="right"
        layoutOptions={filePanelLayoutOptions('right', view)}
        onlayoutaction={action => runFilePanelLayoutAction('right', view, action)}
        onexpand={docId => void expandFileToMain(docId)}
        onclose={() => layout.closeFilePanel(view)}
        onrouteBrowser={docId => {
          layout.closeFilePanel(view)
          void routeBrowserFileToPanel(docId, 'dock:right')
        }}
        ondragstart={event => startRightDrag(view, event)}
        ondragend={endDrag}
        onexported={file => { exported = file }}
        onsetup={openSetup}
        onopenlink={action => void openCanvasLink(action)}
      />
    {:else if dhivehiFeature.enabled && isDhivehiPanelKey(matchedPlugin?.key)}
      {#if dictionaryPanel.component}<dictionaryPanel.component />{/if}
    {:else if recorderEnabled && isRecorderPanelKey(matchedPlugin?.key)}
      {#if recorderSidebarView.component}<recorderSidebarView.component onopenstudio={openRecorderStudioTab} />{/if}
    {:else if matchedPlugin}
      {#key matchedPlugin}<PluginPanel panel={matchedPlugin} />{/key}
    {/if}
  {/snippet}

  {#snippet edgePanelBody(id: EdgeHostPanelId)}
    {@const hostEdge = layout.edgeZoneOf(id) ?? 'bottom'}
    {@const matchedPlugin = isPanelId(id) ? railPanel(id) : undefined}
    {#if id === 'files'}
      {@render projectFiles()}
    {:else if id === 'usage'}
      <UsagePanel />
    {:else if id === 'controls'}
      {@render controlsHub()}
    {:else if id === 'outline'}
      <OutlinePanel headings={outlineHeadings} onjump={start => void jumpToHeading(start)} />
    {:else if id === 'citations'}
      {#if citationsPanel.component}<citationsPanel.component onJumpToLine={jumpToCitation} onInsertCitation={insertCitation} />{/if}
    {:else if id === 'history' || id === 'export' || id === 'appearance' || id === 'canvas-options' || id === 'plugin-menu'}
      <ToolPanelBody tool={id} canvasExport={canvasWorkspace?.exportPanel()} onclose={() => layout.removeFromEdge(id, hostEdge)} onexported={file => { exported = file }} />
    {:else if id === 'chat'}
      <BottomChat
        open={true}
        sidebarOpen={true}
        embedded
        onclose={() => layout.removeFromEdge('chat', hostEdge)}
        onsetup={openSetup}
        chatLayoutOptions={edgeLayoutOptions(hostEdge, 'chat')}
        onchatlayoutaction={action => runEdgeLayoutAction(hostEdge, 'chat', action)}
        ondragstart={(_view, event) => startEdgeDrag(hostEdge, 'chat', event)}
        ondragend={endDrag}
      />
    {:else if id === 'browser'}
      {#if activeBrowserSurface === hostEdge && browserSidePaneView.component}
        <browserSidePaneView.component
          embedded
          layoutOptions={edgeLayoutOptions(hostEdge, 'browser')}
          onlayoutaction={action => runEdgeLayoutAction(hostEdge, 'browser', action)}
          ondragstart={event => startEdgeDrag(hostEdge, 'browser', event)}
          ondragend={endDrag}
          onpoptotab={() => {
            layout.removeFromEdge('browser', hostEdge)
            openBrowserWorkspaceTab()
          }}
          onclose={() => {
            layout.removeFromEdge('browser', hostEdge)
            browserStore.closeSidePane()
          }}
        />
      {/if}
    {:else if isFilePanelId(id)}
      <DockedFilePanel
        documentId={filePanelDocId(id)}
        {hostEdge}
        layoutOptions={filePanelLayoutOptions(hostEdge, id)}
        onlayoutaction={action => runFilePanelLayoutAction(hostEdge, id, action)}
        onexpand={docId => void expandFileToMain(docId)}
        onclose={() => layout.closeFilePanel(id)}
        onrouteBrowser={docId => {
          layout.closeFilePanel(id)
          void routeBrowserFileToPanel(docId, hostEdge === 'top' ? 'dock:top' : 'dock:bottom')
        }}
        ondragstart={event => startEdgeDrag(hostEdge, id, event)}
        ondragend={endDrag}
        onexported={file => { exported = file }}
        onsetup={openSetup}
        onopenlink={action => void openCanvasLink(action)}
      />
    {:else if dhivehiFeature.enabled && isDhivehiPanelKey(matchedPlugin?.key)}
      {#if dictionaryPanel.component}<dictionaryPanel.component />{/if}
    {:else if recorderEnabled && isRecorderPanelKey(matchedPlugin?.key)}
      {#if recorderSidebarView.component}<recorderSidebarView.component onopenstudio={openRecorderStudioTab} />{/if}
    {:else if matchedPlugin}
      {#key matchedPlugin}<PluginPanel panel={matchedPlugin} />{/key}
    {/if}
  {/snippet}

  {#snippet rightView()}
    {#if inspectorOpen}
      {@render rightViewFor('design')}
    {:else if rightPanelView}
      {@render rightViewFor(rightPanelView)}
    {/if}
  {/snippet}
  {#snippet vaultHeading()}
    {@const filesEdge = layout.edgeZoneOf('files')}
    <FolderCardsHeading
      layoutOptions={filesEdge ? edgeLayoutOptions(filesEdge, 'files') : layout.isRight('files') ? rightLayoutOptions('files') : leftLayoutOptions('files')}
      onlayoutaction={action => {
        if (filesEdge) runEdgeLayoutAction(filesEdge, 'files', action)
        else if (layout.isRight('files')) runRightLayoutAction('files', action)
        else runLeftLayoutAction('files', action)
      }}
    />
  {/snippet}
  <ContextMenu />
  <SendToCanvasModal onopencanvas={(canvasId, objectId) => void openCanvasFromToast(canvasId, objectId)} />

  <PluginModalHost />
  {#if paletteOpen && commandPalette.component}
    <commandPalette.component open={paletteOpen} onclose={() => { paletteOpen = false }}
      onopenappearance={showAppearance}
      onopenusage={() => toggleUtilityPanel('usage')}
      onopencontrols={() => layout.toggle('controls')}
      onopenplugins={openPlugins}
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
</BitsTooltip.Provider>

<style>
  /* Full-height docks, canvas and chat. */
  .workspace-region { position: relative; display: flex; min-inline-size: 0; min-block-size: 0; block-size: 100%; }
  .workspace-scroll { flex: 1; min-inline-size: 0; block-size: 100%; overflow-x: auto; overflow-y: hidden; }
  .chat-sidebar { flex: none; display: flex; min-block-size: 0; max-inline-size: calc(100% - 2 * var(--appearance-rail-width, 40px)); }
  .chat-sidebar:not(.open) { display: none; }
  .document-header {
    flex: none;
    display: grid;
    grid-template-columns: minmax(32px, 1fr) minmax(0, auto) minmax(32px, 1fr);
    align-items: center;
    gap: 8px;
    block-size: var(--h-workspace-header);
    min-inline-size: 0;
    padding-inline: 12px 8px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }
  .document-header-center {
    min-inline-size: 0;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .document-header-actions {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 2px;
    min-inline-size: 32px;
  }
  .document-header-actions :global(.panel-layout-btn) {
    inline-size: var(--h-compact);
    min-block-size: var(--h-compact);
    padding: 0;
    border-radius: var(--r-chip);
    color: var(--muted);
  }
  .document-header-actions :global(.panel-layout-btn:hover) {
    background: var(--hover);
    color: var(--ink);
  }
  @media print { .document-header { display: none; } }
  /* The far-right rail switches the right sidebar between Chat and right-side panels. */
  :is(.left-rail, .right-rail) {
    position: relative;
    flex: none;
    z-index: var(--z-rail);
    display: flex;
    flex-direction: column;
    align-items: center;
    overflow-y: auto;
    scrollbar-width: none;
    inline-size: var(--appearance-rail-width, 40px);
    block-size: 100%;
    gap: max(6px, var(--ui-row-gap));
    padding-block: 0 6px;
    background: var(--chrome);
    border: 0;
  }
  .left-rail { border-inline-end: 1px solid var(--line); }
  .right-rail { border-inline-start: 1px solid var(--line); }
  .left-rail :global(#controls-toggle) {
    margin-block-start: auto;
    position: sticky;
    inset-block-end: 0;
    font-size: var(--fs-12);
  }
  .left-rail :global(.action-label) { display: none; }
  .left-rail :global(.labelled) { inline-size: 100%; padding-inline: 0; }
  :is(.left-rail, .right-rail) > .rail-header {
    position: sticky;
    inset-block-start: 0;
    z-index: var(--z-sticky);
    margin-block-end: 3px;
  }
  :is(.left-rail, .right-rail) :global(.rail-button) {
    position: relative;
    flex: none;
    display: grid;
    place-items: center;
    inline-size: min(32px, 100%);
    aspect-ratio: 1;
    min-block-size: 0;
    padding: 0;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--muted);
  }
  :is(.left-rail, .right-rail) :global(.rail-button:hover) { background: var(--hover); color: var(--ink); }
  :is(.left-rail, .right-rail) :global(.rail-button:active) { background: var(--pressed); }
  :is(.left-rail, .right-rail) :global(.rail-button[data-tone='danger']:where([aria-pressed='false'])) {
    color: var(--danger);
    background: color-mix(in srgb, var(--danger) 14%, transparent);
  }
  :is(.left-rail, .right-rail) :global(.rail-button[data-tone='danger']:where([aria-pressed='false']):hover) {
    background: color-mix(in srgb, var(--danger) 20%, transparent);
  }
  :is(.left-rail, .right-rail) :global(.rail-button[data-tone='accent']:where([aria-pressed='false'])) {
    color: var(--accent);
    background: var(--selection);
  }
  :is(.left-rail, .right-rail) :global(.rail-button[data-tone='accent']:where([aria-pressed='false']):hover) {
    background: color-mix(in srgb, var(--accent-solid) 18%, transparent);
  }
  :is(.left-rail, .right-rail) :global(.rail-button.indicator-active svg) {
    animation: rail-indicator-pulse 1.8s ease-in-out infinite;
  }
  @keyframes rail-indicator-pulse {
    0%, 100% { opacity: 1; }
    50% { opacity: 0.45; }
  }
  @media (prefers-reduced-motion: reduce) {
    :is(.left-rail, .right-rail) :global(.rail-button.indicator-active svg) { animation: none; }
  }
  @media print { :is(.left-rail, .right-rail) { display: none; } }
  .workspace { display: flex; inline-size: 100%; block-size: 100%; }

  /* The canvas column holds the desk and the status strip. */
  .canvas-column { flex: 1 1 0; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column; }
  .canvas-stage { position: relative; isolation: isolate; flex: 1; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column;
    container-type: inline-size; container-name: canvas; }
  /* Plugins, Settings and any later studio view: the main content area under the top bar, between the sidebars. */
  .studio-stage { flex: 1; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column; background: var(--frame); }
  .tab-slot { display: contents; }
  .tab-slot[hidden] { display: none; }
  .canvas-workspace { position: relative; flex: 1; min-inline-size: 0; min-block-size: 0; display: flex; }
  .canvas-workspace.split-swapped:not(.split-vertical) { flex-direction: row-reverse; }
  .canvas-workspace.split-vertical { flex-direction: column; }
  .canvas-workspace.split-vertical.split-swapped { flex-direction: column-reverse; }
  .canvas-workspace[hidden] { display: none; }
  .canvas-primary { position: relative; flex: 1 1 0; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column; }
  .canvas-workspace.split-vertical > .canvas-primary { flex: var(--doc-flex, 1 1 0); min-block-size: 140px; }
  .canvas-workspace.split-vertical.split-swapped > .canvas-primary { margin-block-start: -1px; }
  .browser-pane-slot {
    flex: none;
    display: flex;
    inline-size: min(var(--browser-pane-width, 460px), 55%, calc(100% - 280px));
    min-inline-size: 320px;
    min-block-size: 0;
  }
  .browser-pane-slot.vertical {
    flex: var(--browser-flex, 1 1 0);
    inline-size: 100%;
    min-inline-size: 0;
    min-block-size: 140px;
  }
  .canvas-workspace.split-vertical:not(.split-swapped) > .browser-pane-slot.vertical { margin-block-start: -1px; }
  .writing-pane { flex: 1; min-block-size: 0; overflow-wrap: anywhere; }
  .writing-pane.deck-pane { display: flex; flex-direction: column; min-block-size: 0; overflow: hidden; }
  .writing-pane.grid-pane { overflow: hidden; }
  .writing-pane.canvas-pane { display: flex; flex-direction: column; min-block-size: 0; overflow: hidden; }

  .canvas-return-bar {
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
    padding-block: 6px 0; padding-inline: 12px;
  }
  .canvas-return-bar :global(.canvas-return-pill) {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-inline-size: min(26rem, calc(100% - 36px));
    min-block-size: 28px;
    padding: 0 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-full);
    background: var(--pill);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
  }
  .canvas-return-bar :global(.canvas-return-pill span) {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .canvas-return-bar :global(.canvas-return-pill:hover:enabled) { background: var(--hover); }
  .canvas-return-bar :global(.canvas-return-pill:focus-visible) { outline: none; background: var(--selection); color: var(--accent); }
  .canvas-return-bar :global(.canvas-return-dismiss) {
    flex: none;
    inline-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border-radius: var(--r-full);
    color: var(--muted);
  }
  .canvas-return-bar :global(.canvas-return-dismiss:hover:enabled) { color: var(--ink); }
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
    border-radius: var(--ui-popup-radius); background: var(--paper); box-shadow: var(--raise-edge); }
  .plugin-view.replace { min-block-size: calc(100% - 32px); }
  .doc-stage.split .plugin-view { position: sticky; top: 16px; max-block-size: calc(100vh - var(--win-titlebar-h, 0px) - 140px); }
  /* A narrow canvas (docks or chat open) stacks the plugin view under the document. */
  @container canvas (max-width: 760px) {
    .doc-stage.split { grid-template-columns: minmax(0, 1fr); }
    .doc-stage.split .plugin-view { position: static; max-block-size: none; }
  }
  .plugin-view-bar { display: flex; align-items: center; gap: 8px; padding: 6px 10px; border-block-end: 1px solid var(--line);
    font-size: var(--fs-13); color: var(--muted); }
  .plugin-view-title { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .plugin-view-host { flex: 1; min-block-size: 0; overflow: auto; outline: none; }
  .plugin-view-error { margin: 10px; padding: 8px 10px; border-radius: var(--r-control); background: var(--danger-tint); color: var(--danger); }
  @media print { .plugin-view { display: none; } }

  .canvas-notices-anchor { position: relative; flex: none; inline-size: 100%; block-size: 0; z-index: var(--z-rail); pointer-events: none; }
  .canvas-notices {
    position: absolute;
    inset-block-end: 12px;
    inset-inline: 12px;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    pointer-events: none;
  }
  .canvas-stage:has(:global(.canvas-workspace .status-strip)) .canvas-notices { inset-block-end: 48px; }
  .canvas-stage:has(.canvas-workspace:not([hidden]) :global(.studio-status)) .canvas-notices { inset-block-end: 40px; }
  .canvas-stage:has(.canvas-workspace:not([hidden]) :global(#document-tools)) .canvas-notices { inset-block-end: 82px; }
  .publish-strip { position: relative; flex: none; pointer-events: auto;
    display: flex; align-items: center; gap: 10px; max-inline-size: min(560px, 100%); padding-block: 6px; padding-inline: 12px 6px;
    border-radius: var(--ui-popup-radius); background: var(--surface); box-shadow: var(--raise-1); font-size: var(--fs-13); }
  .publish-label { font-weight: 600; }
  .safe-mode { position: absolute; z-index: var(--z-rail); inset-block-start: 12px; inset-inline: 12px; margin-inline: auto; inline-size: fit-content;
    display: flex; align-items: center; gap: 8px; max-inline-size: min(640px, calc(100% - 24px)); padding-block: 5px; padding-inline: 10px 6px;
    border-radius: var(--ui-popup-radius); background: var(--surface); box-shadow: var(--raise-1); font-size: var(--fs-13); }
  .safe-mode :global(svg) { flex: none; }
  .safe-mode-label { flex: none; font-weight: 600; }
  .safe-mode-text { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); }
  .safe-mode :global(button) { flex: none; }
  @media (max-width: 720px) { .safe-mode-text { display: none; } }
  @media print { .safe-mode, .canvas-notices-anchor { display: none; } }
  .publish-state, .publish-url { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); }

  .dock-slot { display: contents; }
  .dock-column {
    position: relative;
    flex: none;
    display: flex;
    flex-direction: column;
    block-size: 100%;
    min-inline-size: 0;
    min-block-size: 0;
  }
  .dock-cell {
    position: relative;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 120px;
  }
  .dock-cell.not-first { margin-block-start: -1px; }
  .dock-extra-cell {
    position: relative;
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--chrome);
    overflow: hidden;
  }
  :is(.left-rail, .right-rail) :global(.rail-button.detached) {
    color: var(--accent);
    background: var(--accent-tint);
  }
  :is(.left-rail, .right-rail) :global(.rail-button.detached:hover) {
    background: var(--selection);
  }

  .drop-preview {
    position: absolute;
    z-index: var(--z-rail);
    pointer-events: none;
    display: grid;
    place-items: center;
    border: 1.5px solid var(--chrome-bezel);
    border-radius: var(--r-chip);
    background: var(--selection);
    box-shadow: var(--ui-chrome-shadow);
  }
  .drop-preview-label {
    padding: 3px 10px;
    border: 1px solid var(--chrome-bezel);
    border-radius: var(--r-full);
    background: var(--elevated);
    color: var(--ink);
    box-shadow: var(--raise-1);
    font-size: var(--fs-11);
    font-weight: 600;
    white-space: nowrap;
  }
  .modal-loading { margin: 0; padding: 24px 0; color: var(--muted); font-size: var(--fs-13); text-align: center; }
</style>
