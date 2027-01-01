<script lang="ts">
  import { Button, PanelFrame } from '../ui'
  import { chromeShader } from '../ui/chromeShader'
  import { Tooltip as BitsTooltip } from 'bits-ui'
  import {
    Activity,
    BookMarked,
    FileDown,
    FolderOpen,
    Globe,
    History,
    ListTree,
    MessageSquare,
    Minimize2,
    Palette,
    Puzzle,
    SlidersHorizontal,
  } from '@lucide/svelte'
  import { onMount, untrack } from 'svelte'
  import BottomChat from '../ai/BottomChat.svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { exportPlatform } from '../api/exports'
  import { EXPORT_CHANNEL, type ExportBoard, type ExportMessage } from '../canvas/detachedExport'
  import BrowserDownloadToasts from '../browser/BrowserDownloadToasts.svelte'
  import ExportToast from './ExportToast.svelte'
  import { coreReady } from '../core/capability'
  import { dockDetachedPanelBack, isMacPlatform } from '../core/detachedBridge'
  import { t } from '../i18n.svelte'
  import { lazy } from '../lazy.svelte'
  import { markdownOutline } from '../markdown'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins } from '../plugins/runtime.svelte'
  import { dhivehiFeature, isDhivehiPanelKey } from '../dhivehi/feature.svelte'
  import { isRecorderPanelKey, recorderFeature } from '../recorder/feature.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { contextMenu } from '../stores/contextMenu.svelte'
  import { editor } from '../stores/editor.svelte'
  import { filePanelDocId, isFilePanelId, isPluginPanel, type DetachablePanelId } from '../stores/layout.svelte'
  import { settings } from '../stores/settings.svelte'
  import { studio } from '../stores/workspace.svelte'
  import ContextMenu from './ContextMenu.svelte'
  import ControlsPanel from './ControlsPanel.svelte'
  import DockedFilePanel from './DockedFilePanel.svelte'
  import DocumentTree from './DocumentTree.svelte'
  import WinTitleBar from './WinTitleBar.svelte'
  import { winTitleBarHeight } from '../core/winChrome'
  import Modal from './Modal.svelte'
  import OutlinePanel from './OutlinePanel.svelte'
  import PluginPanel from './PluginPanel.svelte'
  import ToolPanelBody from './ToolPanelBody.svelte'
  import UsagePanel from './UsagePanel.svelte'

  let { panelId }: { panelId: DetachablePanelId } = $props()

  const isMac = !winTitleBarHeight && isMacPlatform()
  const dictionaryPanel = lazy(() => import('./DictionaryPanel.svelte'))
  const citationsPanel = lazy(() => import('./CitationsPanel.svelte'))
  const browserSidePaneView = lazy(() => import('../browser/BrowserSidePane.svelte'))
  const recorderSidebarView = lazy(() => import('../recorder/RecorderSidebarPanel.svelte'))
  const setupModal = lazy(() => import('../modals/Setup.svelte'))

  const detachedExport = lazy(() => import('../canvas/DetachedCanvasExport.svelte'))
  let exportChannel = $state.raw<BroadcastChannel>()
  let activeBoard = $state.raw<ExportBoard | null>()
  let exported = $state.raw<{ path: string; filename: string } | null>(null)
  let platform = $state('')
  function onexported(file: { path: string; filename: string }) {
    exported = file
    void exportPlatform().then(value => { platform = value }).catch(() => undefined)
  }
  onMount(() => {
    if (panelId !== 'export' || typeof BroadcastChannel === 'undefined') return
    const channel = new BroadcastChannel(EXPORT_CHANNEL)
    exportChannel = channel
    channel.onmessage = ({ data }: MessageEvent<ExportMessage>) => {
      if (data.type !== 'state') return
      activeBoard = data.board
      if (activeBoard) void detachedExport.load()
    }
    channel.postMessage({ type: 'query' })
    return () => channel.close()
  })

  let setupOpen = $state(false)
  let docking = $state(false)

  const matchedPlugin = $derived(
    isPluginPanel(panelId) ? plugins.panels.find(panel => panel.dockId === panelId) : undefined,
  )

  const matchedFileDocId = $derived(isFilePanelId(panelId) ? filePanelDocId(panelId) : '')
  const matchedFileDoc = $derived(
    matchedFileDocId ? studio.documents.find(doc => doc.id === matchedFileDocId) : undefined,
  )

  const panelTitle = $derived.by(() => {
    if (isFilePanelId(panelId)) return matchedFileDoc?.title || 'Document'
    if (panelId === 'files') return 'Projects'
    if (panelId === 'usage') return t('usageTitle')
    if (panelId === 'controls') return t('controlsPanel')
    if (panelId === 'chat') return 'Chat'
    if (panelId === 'outline') return t('outlinePanel')
    if (isDhivehiPanelKey(panelId) && !dhivehiFeature.panel) return 'Plugin panel'
    if (panelId === 'citations') return t('citationsPanel')
    if (panelId === 'history') return 'History'
    if (panelId === 'export') return 'Export'
    if (panelId === 'appearance') return 'Appearance'
    if (panelId === 'canvas-options') return 'Canvas Options'
    if (panelId === 'plugin-menu') return 'Plugin Actions'
    if (panelId === 'browser') return 'Browser'
    return matchedPlugin?.title ?? panelId.slice('plugin:'.length)
  })

  const PanelIcon = $derived.by(() => {
    if (panelId === 'files') return FolderOpen
    if (panelId === 'usage') return Activity
    if (panelId === 'controls') return SlidersHorizontal
    if (panelId === 'chat') return MessageSquare
    if (panelId === 'outline') return ListTree
    if (panelId === 'citations') return BookMarked
    if (panelId === 'history') return History
    if (panelId === 'export') return FileDown
    if (panelId === 'appearance') return Palette
    if (panelId === 'canvas-options') return SlidersHorizontal
    if (panelId === 'plugin-menu') return Puzzle
    if (panelId === 'browser') return Globe
    return resolvePluginIcon(matchedPlugin?.icon, 'PanelRight')
  })

  const selfHostedHeader = $derived(panelId === 'chat' || panelId === 'browser' || isFilePanelId(panelId))

  const outlineHeadings = $derived.by(() => {
    const body = editor.draft?.document.body ?? studio.document?.body ?? ''
    return body ? markdownOutline(body) : []
  })

  $effect(() => {
    if (isDhivehiPanelKey(panelId)) {
      if (dhivehiFeature.panel) void dictionaryPanel.load()
      else if (plugins.list.length && !dhivehiFeature.enabled) untrack(() => void handleDockBack().catch(() => undefined))
    } else if (panelId === 'citations') void citationsPanel.load()
    else if (panelId === 'browser') void browserSidePaneView.load()
    else if (isPluginPanel(panelId) && recorderFeature.enabled && isRecorderPanelKey(matchedPlugin?.key)) {
      void recorderSidebarView.load()
    }
  })

  $effect(() => {
    if (setupOpen) void setupModal.load()
  })

  $effect(() => {
    if (panelId !== 'browser' || !browserFeature.enabled) return
    untrack(() => {
      browserStore.start()
      browserStore.setSurfaceMode('side-pane')
    })
    return () => {
      untrack(() => browserStore.setSurfaceMode('hidden'))
    }
  })

  onMount(() => {
    let unmounted = false
    const disconnectWorkspace = studio.connect()
    if (panelId === 'browser') void exportPlatform().then(value => { platform = value }).catch(() => undefined)
    const disconnectAI = panelId === 'chat' ? assistant.connect() : () => {}
    if (panelId === 'chat') void assistant.detect()
    let disconnectPlugins = () => {}
    if (isPluginPanel(panelId) || panelId === 'controls' || panelId === 'appearance' || panelId === 'chat' || panelId === 'browser' || panelId === 'export') {
      void coreReady.then(() => {
        if (!unmounted) disconnectPlugins = plugins.start()
      }, () => undefined)
    }
    return () => {
      unmounted = true
      disconnectPlugins()
      disconnectAI()
      disconnectWorkspace()
    }
  })

  async function handleDockBack() {
    if (docking) return
    docking = true
    try {
      await dockDetachedPanelBack(panelId)
    } finally {
      docking = false
    }
  }
</script>

<svelte:head><title>{panelTitle} — Edzet</title></svelte:head>

<svelte:window oncontextmenu={event => {
  if (contextMenu.current && !(event.target instanceof Element && event.target.closest('.context-menu'))) {
    contextMenu.close(false)
  }
  if (!(event.target instanceof Element) || !event.target.closest('input, textarea, [contenteditable="true"]')) {
    event.preventDefault()
  }
}} />

<BitsTooltip.Provider delayDuration={350}>
  <div
    class="app"
    lang="en"
    dir="ltr"
    data-theme={settings.appearance.theme}
    data-detached-panel={panelId}
    style:--accent-light={settings.accent.light}
    style:--accent-dark={settings.accent.dark}
    style:--accent-fill={settings.accent.fill}
    style:--ui-font={settings.uiFontStack}
    style:--writing-font={settings.fontStack}
    style:--writing-size={settings.appearance.fontSize + 'px'}
    style:--writing-leading={String(settings.appearance.lineHeight)}
  >
    {#if winTitleBarHeight}<WinTitleBar title={panelTitle} />{/if}
    <div class="detached-shell">
      <PanelFrame />
      {#if selfHostedHeader}
        <div class="detached-self-body">
          {#if panelId === 'chat'}
            <BottomChat
              open={true}
              sidebarOpen={true}
              embedded
              detached
              macTrafficLights={isMac}
              ondockback={() => void handleDockBack()}
              onclose={() => void handleDockBack()}
              onsetup={() => { setupOpen = true }}
            />
          {:else if panelId === 'browser'}
            {#if browserSidePaneView.component}
              <browserSidePaneView.component
                embedded
                detached
                macTrafficLights={isMac}
                ondockback={() => void handleDockBack()}
                onclose={() => void handleDockBack()}
              />
            {:else}
              <p class="detached-status" role="status">Loading Browser…</p>
            {/if}
          {:else if isFilePanelId(panelId)}
            <DockedFilePanel
              documentId={matchedFileDocId}
              hostEdge="detached"
              {onexported}
              detached
              macTrafficLights={isMac}
              ondockback={() => void handleDockBack()}
              onclose={() => void handleDockBack()}
              onsetup={() => { setupOpen = true }}
            />
          {/if}
        </div>
      {:else}
        <header class="detached-header" class:mac-inset={isMac}>
          <div class="detached-heading">
            <PanelIcon size={15} strokeWidth={1.85} aria-hidden="true" />
            <h1 dir="auto">{panelTitle}</h1>
          </div>
          <div class="detached-actions">
            <Button
              variant="ghost"
              size="sm"
              class="dock-back-btn"
              title="Dock back to main window"
              disabled={docking}
              onclick={() => void handleDockBack()}
            >
              <Minimize2 size={13} strokeWidth={1.85} aria-hidden="true" />
              <span>Dock back</span>
            </Button>
          </div>
        </header>
        <div
          class="detached-body"
          class:flush={panelId === 'files'}
          class:tool-pad={panelId === 'history' || panelId === 'export' || panelId === 'appearance' || panelId === 'canvas-options' || panelId === 'plugin-menu'}
          class:appearance-bg={panelId === 'appearance'}
        >
          {#if panelId === 'files'}
            <DocumentTree
              onmode={() => {}}
              onreview={() => {}}
              viewActive={false}
              onselectitem={() => {}}
              ontemplates={() => {}}
              onimport={() => {}}
              {onexported}
            />
          {:else if panelId === 'usage'}
            <UsagePanel />
          {:else if panelId === 'controls'}
            <ControlsPanel onselect={() => { setupOpen = true }} />
          {:else if panelId === 'outline'}
            <OutlinePanel headings={outlineHeadings} onjump={() => {}} />
          {:else if panelId === 'citations'}
            {#if citationsPanel.component}
              <citationsPanel.component onJumpToLine={async () => false} onInsertCitation={async () => false} />
            {:else}
              <p class="detached-status" role="status">Loading Citations…</p>
            {/if}
          {:else if panelId === 'export' && activeBoard && exportChannel}
            {#key activeBoard.id}
              {#if detachedExport.component}
                <detachedExport.component board={activeBoard} channel={exportChannel}
                  onclose={() => void handleDockBack()} {onexported} />
              {:else}
                <p class="detached-status" role="status">Loading Canvas export…</p>
              {/if}
            {/key}
          {:else if panelId === 'export' && activeBoard === undefined && exportChannel}
            <p class="detached-status" role="status">Connecting to the main window…</p>
          {:else if panelId === 'history' || panelId === 'export' || panelId === 'appearance' || panelId === 'canvas-options' || panelId === 'plugin-menu'}
            <ToolPanelBody tool={panelId} {onexported} onclose={() => void handleDockBack()} />
          {:else if isPluginPanel(panelId)}
            {#if isDhivehiPanelKey(panelId)}
              {#if dhivehiFeature.enabled && isDhivehiPanelKey(matchedPlugin?.key) && dictionaryPanel.component}
                <dictionaryPanel.component />
              {:else}
                <p class="detached-status" role="status">{plugins.list.length && !dhivehiFeature.enabled ? 'Plugin disabled.' : 'Loading panel…'}</p>
              {/if}
            {:else if recorderFeature.enabled && isRecorderPanelKey(matchedPlugin?.key)}
              {#if recorderSidebarView.component}
                <recorderSidebarView.component onopenstudio={() => {}} />
              {:else}
                <p class="detached-status" role="status">Loading panel…</p>
              {/if}
            {:else if matchedPlugin}
              {#key matchedPlugin}
                <PluginPanel panel={matchedPlugin} />
              {/key}
            {:else}
              <p class="detached-status" role="status">Waiting for plugin panel…</p>
            {/if}
          {/if}
        </div>
      {/if}
      <canvas class="panel-chrome" width="768" height="88" hidden aria-hidden="true" use:chromeShader></canvas>
    </div>

    {#if panelId === 'browser'}
      <div class="export-notice"><BrowserDownloadToasts {platform} /></div>
    {/if}
    {#if exported}
      {#key exported}
        <div class="export-notice">
          <ExportToast file={exported} {platform} onclose={() => { exported = null }} />
        </div>
      {/key}
    {/if}
    <ContextMenu />
    {#if setupOpen}
      <Modal title={t('aiSetup')} onclose={() => { setupOpen = false }}>
        {#if setupModal.component}
          <setupModal.component onopenplugins={() => { setupOpen = false }} />
        {:else}
          <p class="detached-status" role="status">Loading…</p>
        {/if}
      </Modal>
    {/if}
  </div>
</BitsTooltip.Provider>

<style>
  .export-notice {
    z-index: var(--z-rail);
    position: fixed;
    inset-inline: 12px;
    inset-block-end: 12px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    pointer-events: none;
  }
  .detached-shell {
    position: relative;
    display: flex;
    flex-direction: column;
    inline-size: 100%;
    block-size: 100%;
    min-inline-size: 0;
    min-block-size: 0;
    background: var(--chrome);
    overflow: hidden;
  }
  .detached-self-body {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
  }
  .detached-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    block-size: var(--h-workspace-header);
    min-block-size: var(--h-workspace-header);
    padding-inline: 14px 10px;
    border-block-end: 1px solid var(--line);
    color: var(--ink);
    -webkit-app-region: drag;
    user-select: none;
  }
  .detached-header.mac-inset {
    padding-inline-start: 78px;
  }
  .detached-header :global(button) {
    -webkit-app-region: no-drag;
  }
  .detached-heading {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .detached-heading :global(svg) {
    flex: none;
    color: var(--muted);
  }
  .detached-heading h1 {
    margin: 0;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-14);
    font-weight: 600;
    letter-spacing: -.01em;
  }
  .detached-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .detached-actions :global(.dock-back-btn) {
    gap: 5px;
    padding-inline: 8px;
    font-size: var(--fs-12);
    font-weight: 500;
    color: var(--ink);
  }
  .detached-body {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    overflow: auto;
    display: flex;
    flex-direction: column;
    padding: 0 8px 8px;
  }
  .detached-body.flush { padding: 0; }
  .detached-body.tool-pad { padding: 12px 12px 16px; }
  .detached-body.appearance-bg { container: preferences / inline-size; background: var(--frame); }
  .detached-status {
    margin: auto;
    padding: 16px;
    color: var(--muted);
    font-size: var(--fs-13);
    text-align: center;
  }
</style>
