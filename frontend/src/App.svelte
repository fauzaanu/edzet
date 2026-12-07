<script lang="ts">
  import { t } from './lib/i18n.svelte'
  import { onMount, tick } from 'svelte'
  import { importedFonts } from './lib/editor/fonts.svelte'
  import Setup from './lib/modals/Setup.svelte'
  import BottomChat from './lib/ai/BottomChat.svelte'
  import { assistant } from './lib/stores/assistant.svelte'
  import ContextMenu from './lib/components/ContextMenu.svelte'
  import DockPanel from './lib/components/DockPanel.svelte'
  import DocumentTree from './lib/components/DocumentTree.svelte'
  import FolderCardsHeading from './lib/components/FolderCardsHeading.svelte'
  import ExportToast from './lib/components/ExportToast.svelte'
  import { exportPlatform } from './lib/api/exports'
  import Masthead, { type Panel } from './lib/components/Masthead.svelte'
  import Modal from './lib/components/Modal.svelte'
  import OutlinePanel from './lib/components/OutlinePanel.svelte'
  import StartScreen from './lib/components/StartScreen.svelte'
  import Status from './lib/components/Status.svelte'
  import HTMLDesign from './lib/htmlDesign/HTMLDesign.svelte'
  import { htmlDesign } from './lib/htmlDesign/feature.svelte'
  import PluginPanel from './lib/components/PluginPanel.svelte'
  import PluginToasts from './lib/components/PluginToasts.svelte'
  import PluginsView from './lib/components/PluginsView.svelte'
  import { plugins } from './lib/plugins/runtime.svelte'
  import ThaanaEditor from './lib/editor/ThaanaEditor.svelte'
  import { normalizeDocumentDirection } from './lib/editor/direction'
  import Conflict from './lib/modals/Conflict.svelte'
  import Settings from './lib/modals/Settings.svelte'
  import Style from './lib/modals/Style.svelte'
  import Templates from './lib/modals/Templates.svelte'
  import type { OutlineHeading } from './lib/markdown'
  import { editor } from './lib/stores/editor.svelte'
  import { layout, type DockSide, type PanelId } from './lib/stores/layout.svelte'
  import { settings } from './lib/stores/settings.svelte'
  import { studio } from './lib/stores/workspace.svelte'

  type Drop = { side: DockSide; target?: PanelId; after?: boolean; offset: number }
  let htmlView = $state(false)
  let chatOpen = $state(false)
  let pluginsOpen = $state(false)
  let chat = $state<ReturnType<typeof BottomChat>>()
  let chatInlineSize = $state(0)
  let chatReturnFocus: HTMLElement | null = null
  let panel = $state<Panel | 'conflict' | null>(null)
  let setupFocusHarness = $state<string>()
  let exported = $state.raw<{ path: string; filename: string } | null>(null)
  let platform = $state('')
  let workspaceSurface: HTMLDivElement
  let writingSurface = $state<HTMLElement>()
  let livePreview = $state<ReturnType<typeof ThaanaEditor>>()
  let headings = $state.raw<OutlineHeading[]>([])
  const positionKey = 'edzet.reading-positions'
  const positions = new Map<string, number>()
  let visibleDocument: string | undefined
  let dragging = $state<PanelId | null>(null)
  let drop = $state<Drop | null>(null)
  const docks = $derived(layout.active.filter(item => item.visible && (item.id !== 'outline' || editor.draft)))
  const canvasMinWidth = 320
  const workspaceMinWidth = $derived(docks.reduce((width, dock) => width + dock.width, canvasMinWidth))
  const workspaceItems = $derived([
    ...docks.filter(item => item.side === 'left'),
    { id: 'canvas' as const },
    ...docks.filter(item => item.side === 'right'),
  ])
  const titles = $derived({
    settings: t('settings'), style: t('stylesAndRegisters'),
    templates: t('templates'), setup: t('aiSetup'), conflict: t('reviewChanges'),
  })

  function savePosition() {
    if (!visibleDocument || !writingSurface || htmlView) return
    positions.delete(visibleDocument)
    positions.set(visibleDocument, writingSurface.scrollTop)
    try { localStorage.setItem(positionKey, JSON.stringify([...positions].slice(-40))) } catch { /* Keep session positions. */ }
  }

  $effect.pre(() => {
    const id = editor.draft?.document.id
    if (id === visibleDocument) return
    savePosition()
    visibleDocument = id
    htmlView = false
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
    void importedFonts.load().catch(() => undefined)
    void exportPlatform().then(value => { platform = value }).catch(() => undefined)
    const disconnectWorkspace = studio.connect()
    const disconnectAI = assistant.connect()
    void assistant.detect()
    const disconnectPlugins = plugins.start()
    return () => {
      window.removeEventListener('pagehide', savePosition)
      disconnectPlugins()
      disconnectAI()
      disconnectWorkspace()
    }
  })

  const close = () => {
    panel = null
    setupFocusHarness = undefined
  }
  function openSetup(harnessId?: string) {
    setupFocusHarness = harnessId
    panel = 'setup'
  }
  const updateOutline = (value: OutlineHeading[]) => { headings = value }

  async function openWorkspace() {
    layout.show('files', true)
    await tick()
    workspaceSurface.querySelector<HTMLElement>('.document-tree .vault-switcher')?.focus()
  }

  // Turning the HTML Design plugin off closes its view.
  $effect(() => {
    if (!htmlDesign.enabled) htmlView = false
  })

  async function toggleHTML() {
    if (!htmlView && !htmlDesign.enabled) return
    if (!htmlView) {
      savePosition()
      htmlView = true
      void editor.flush()
      return
    }
    const id = visibleDocument
    htmlView = false
    await tick()
    if (id && id === visibleDocument && writingSurface) writingSurface.scrollTop = positions.get(id) ?? 0
  }

  async function jumpToHeading(start: number) {
    htmlView = false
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
      chatOpen = false
      const target = chatReturnFocus?.isConnected ? chatReturnFocus : document.getElementById('chat-toggle')
      target?.focus({ preventScroll: true })
    } else {
      chatReturnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
      chatOpen = true
      void chat?.focusComposer()
    }
  }

  /** Opens chat with the start of a request to build a plugin, ready for the user to finish. */
  async function buildPlugin() {
    if (!chatOpen) {
      chatReturnFocus = document.getElementById('plugins-toggle')
      chatOpen = true
    }
    await chat?.prime(t('pluginBuildPrompt'))
  }

  function goHome() {
    pluginsOpen = false
    void studio.selectDocument(null)
  }

  function shortcuts(event: KeyboardEvent) {
    if (event.key.toLowerCase() === 'l' && (event.metaKey || event.ctrlKey) && !event.shiftKey &&
        !event.altKey && !event.isComposing && !panel) {
      event.preventDefault()
      if (!event.repeat) toggleChat()
      return
    }
    if (event.key.toLowerCase() === 's' && (event.metaKey || event.ctrlKey) && editor.draft) {
      event.preventDefault()
      void editor.flush()
    }
  }
</script>

<svelte:window onkeydown={shortcuts} oncontextmenu={event => {
  // Text fields keep the native editing menu; other surfaces offer their own menus.
  if (!(event.target instanceof Element) || !event.target.closest('input, textarea, [contenteditable="true"]')) event.preventDefault()
}} />

<div class="app" lang="en" dir="ltr" data-theme={settings.appearance.theme}
  style:--ui-font={settings.uiFontStack}
  style:--writing-font={settings.fontStack}
  style:--writing-size={settings.appearance.fontSize + 'px'}
  style:--writing-leading={String(settings.appearance.lineHeight)}>
  <Masthead {chatOpen} {htmlView} {pluginsOpen} ontoggleplugins={() => { pluginsOpen = !pluginsOpen }}
    ontogglehtml={() => void toggleHTML()} ontogglechat={toggleChat} active={!!editor.draft} onhome={goHome}
    onreview={() => { panel = 'conflict' }}
    onworkspace={() => { pluginsOpen = false; void openWorkspace() }} onopen={value => { panel = value }} onexported={file => { exported = file }} />

  <div class="workspace-region">
    {#if exported}
      {#key exported}
        <ExportToast file={exported} {platform} onclose={() => { exported = null }} />
      {/key}
    {/if}
    <PluginToasts />
    {#if pluginsOpen}
      <!-- Plugins cover the workspace but stop beside the chat sidebar, so chat stays usable. -->
      <div class="plugins-layer" style:inset-inline-end={(chatOpen ? chatInlineSize : 0) + 'px'}>
        <PluginsView onclose={() => { pluginsOpen = false }} onbuild={() => void buildPlugin()} />
      </div>
    {/if}

    <!-- The workspace stays mounted under the Plugins view, so the editor keeps its state. -->
    <div class="workspace-scroll" dir="ltr">
      <div class="workspace" role="presentation" style:min-inline-size={workspaceMinWidth + 'px'} bind:this={workspaceSurface} ondragover={dragOver} ondrop={dropPanel}
        ondragleave={event => {
          if (!(event.relatedTarget instanceof Node) || !workspaceSurface.contains(event.relatedTarget)) drop = null
        }}>
        {#each workspaceItems as item (item.id)}
          {#if item.id === 'canvas'}
            <div class="canvas-column">
              <div class="canvas-stage" inert={pluginsOpen}>
                <main class="writing-pane" bind:this={writingSurface} dir="ltr">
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
                  {#if editor.draft}
                    {@const document = editor.draft.document}
                    {#key document.id}
                      <article class="sheet" hidden={htmlView}>
                        <fieldset class="canvas" disabled={editor.locked || studio.switching} aria-label={t('document')}>
                          <ThaanaEditor bind:this={livePreview} documentId={document.id} title={document.title} value={document.body}
                            direction={normalizeDocumentDirection(document.direction)}
                            disabled={editor.locked || studio.switching} onoutline={docks.some(dock => dock.id === 'outline') ? updateOutline : undefined}
                            oninput={body => editor.editDocument({ body })} onsetup={openSetup}
                            ondesign={htmlDesign.enabled ? () => void toggleHTML() : undefined} />
                        </fieldset>
                      </article>
                      {#if htmlDesign.enabled}
                        <HTMLDesign documentId={document.id} visible={htmlView} onsetup={openSetup} />
                      {/if}
                    {/key}
                  {:else}
                    <StartScreen oncreated={() => void created()} onopenSetup={openSetup}
                      onimport={() => void importDocuments()} ontemplates={() => { panel = 'templates' }} />
                  {/if}
                </main>
                {#if editor.draft}<Status onreview={() => { panel = 'conflict' }} />{/if}
              </div>
            </div>
          {:else}
            {@const pluginPanel = plugins.panels.find(panel => panel.dockId === item.id)}
            <div class="dock-slot" inert={pluginsOpen}>
              <DockPanel id={item.id} side={item.side} width={item.width} label={pluginPanel?.title}
                heading={item.id === 'files' ? vaultHeading : undefined} ondrag={startDrag} ondragend={endDrag}>
                {#if item.id === 'files'}
                  <DocumentTree onimport={() => void importDocuments()} onexported={file => { exported = file }} />
                {:else if item.id === 'outline'}
                  <OutlinePanel headings={editor.draft ? headings : []} onjump={start => void jumpToHeading(start)} />
                {:else if pluginPanel}
                  {#key pluginPanel}<PluginPanel panel={pluginPanel} />{/key}
                {/if}
              </DockPanel>
            </div>
          {/if}
        {/each}

        {#if drop}<div class="dock-indicator" style:left={drop.offset + 'px'} aria-hidden="true"></div>{/if}
      </div>
    </div>

    <!-- Chat is a full-height right sidebar outside the docks, so right-docked panels sit beside it.
         It stays mounted while collapsed, keeping active turns and subscriptions alive. -->
    <div class="chat-sidebar" class:open={chatOpen} bind:offsetWidth={chatInlineSize}>
      <BottomChat bind:this={chat} open={chatOpen} onclose={toggleChat} onsetup={openSetup} />
    </div>
  </div>

  {#snippet vaultHeading()}<FolderCardsHeading />{/snippet}

  <ContextMenu />

  {#if panel}
    <Modal title={titles[panel]} onclose={close}>
      {#if panel === 'settings'}<Settings />
      {:else if panel === 'style'}<Style />
      {:else if panel === 'templates'}<Templates oncreated={() => void created()} />
      {:else if panel === 'setup'}<Setup focusHarness={setupFocusHarness} />
      {:else}<Conflict ondone={close} />{/if}
    </Modal>
  {/if}
</div>

<style>
  .workspace-region { position: relative; display: flex; min-inline-size: 0; min-block-size: 0; }
  .workspace-scroll { flex: 1; min-inline-size: 0; block-size: 100%; overflow-x: auto; }
  .chat-sidebar { flex: none; display: flex; min-block-size: 0; max-inline-size: 100%; }
  .chat-sidebar:not(.open) { display: none; }
  /* Narrow windows: chat overlays the workspace instead of squeezing the canvas. */
  @media (max-width: 720px) {
    .chat-sidebar { position: absolute; z-index: 4; inset-block: 0; inset-inline-end: 0; box-shadow: var(--raise-1); }
  }
  .workspace { display: flex; inline-size: 100%; block-size: 100%; }
  .plugins-layer { position: absolute; z-index: 3; inset: 0; background: var(--frame); }

  /* The canvas column holds the desk and the status strip. */
  .canvas-column { flex: 1 0 320px; min-inline-size: 0; display: flex; flex-direction: column; }
  .canvas-stage { flex: 1; min-block-size: 0; display: flex; flex-direction: column; }
  .writing-pane { flex: 1; overflow-wrap: anywhere; }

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
</style>
