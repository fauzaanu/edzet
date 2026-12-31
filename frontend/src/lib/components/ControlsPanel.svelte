<script module lang="ts">
  export type ToolPanel = 'setup'
</script>

<script lang="ts">
  import {
    Activity,
    BookMarked,
    BookOpen,
    Command,
    FileCog,
    FolderOpen,
    Globe,
    ListTree,
    MessageSquare,
    Palette,
    Plug,
    Puzzle,
    Redo2,
    Settings,
    Smartphone,
    SmartphoneNfc,
    Terminal,
    Undo2,
    WifiOff,
  } from '@lucide/svelte'
  import { Badge, ListRow } from '../ui'
  import { browserFeature } from '../browser/feature.svelte'
  import { canvasStatus } from '../canvas/canvasStatus.svelte'
  import { t } from '../i18n.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins } from '../plugins/runtime.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { editor } from '../stores/editor.svelte'
  import { layout } from '../stores/layout.svelte'
  import { phone } from '../stores/phone.svelte'
  import { presence } from '../stores/presence.svelte'
  import { studio } from '../stores/workspace.svelte'
  import type { StudioViewId } from '../studioView'

  let {
    outline = false,
    studioView = null,
    activeText = false,
    canvasOpen = false,
    toolsOpen = false,
    onselect,
    ontogglepanel = id => layout.toggle(id),
    onopenappearance,
    ontogglesettings,
    onphone,
    ontoggleplugins,
    ontogglebrowser,
    oncanvasundo,
    oncanvasredo,
    onclose,
  }: {
    outline?: boolean
    studioView?: StudioViewId | null
    activeText?: boolean
    canvasOpen?: boolean
    toolsOpen?: boolean
    onselect?: (panel: ToolPanel | 'mcp') => void
    ontogglepanel?: (id: 'files' | 'usage') => void
    onopenappearance?: () => void
    ontogglesettings?: () => void
    onphone?: () => void
    ontoggleplugins?: () => void
    ontogglebrowser?: () => void
    oncanvasundo?: () => void
    oncanvasredo?: () => void
    onclose?: () => void
  } = $props()

  const paletteKey = /mac|iphone|ipad/i.test(globalThis.navigator?.platform ?? '') ? '⇧⌘P' : 'Ctrl+Shift+P'
  const pluginItems = $derived(plugins.contextMenuFor('more'))
  const aiLocked = $derived(activeText && presence.locking(editor.draft?.document.id).length > 0)
  const editDisabled = $derived(editor.pagesView || studio.switching || editor.locked || aiLocked)

  const chatVisible = $derived(
    !layout.isDetached('chat') && (
      layout.edgeZoneOf('chat') !== null ||
      layout.leftSlotVisible('chat') ||
      (layout.rightOpen && layout.rightStack.includes('chat'))
    ),
  )

  const browserVisible = $derived(
    browserFeature.enabled && (
      browserStore.sidePaneOpen ||
      browserFeature.workspaceTabOpen ||
      layout.edgeZoneOf('browser') !== null ||
      layout.leftSlotVisible('browser') ||
      (layout.rightOpen && layout.rightStack.includes('browser')) ||
      layout.isDetached('browser')
    ),
  )

  const showTextActions = $derived(activeText && !toolsOpen)
  const showCanvasActions = $derived(canvasOpen && Boolean(oncanvasundo || oncanvasredo))
  const showContextual = $derived(showTextActions || showCanvasActions || pluginItems.length > 0)

  const phoneStatusText = $derived(
    phone.state === 'connected' ? 'Connected'
      : phone.state === 'disconnected' ? 'Offline'
        : phone.state === 'waiting' ? 'Pairing'
          : '',
  )

  function toggleChatPanel() {
    const edge = layout.edgeZoneOf('chat')
    if (edge) {
      layout.removeFromEdge('chat', edge)
      return
    }
    if (layout.leftExtras.includes('chat')) {
      if (layout.leftSlotVisible('chat')) layout.removeLeftExtra('chat')
      else layout.selectLeft('chat')
      return
    }
    if (layout.isDetached('chat')) {
      layout.dockBack('chat')
      return
    }
    layout.toggleChat()
  }

  function toggleBrowserPanel() {
    if (ontogglebrowser) {
      ontogglebrowser()
      return
    }
    if (layout.isDetached('browser')) {
      layout.dockBack('browser')
      return
    }
    const edge = layout.edgeZoneOf('browser')
    if (edge) {
      layout.removeFromEdge('browser', edge)
      return
    }
    if (layout.leftExtras.includes('browser')) {
      if (layout.leftSlotVisible('browser')) layout.removeLeftExtra('browser')
      else layout.selectLeft('browser')
      return
    }
    if (layout.rightOpen && layout.rightStack.includes('browser')) {
      layout.closeRightView('browser')
      return
    }
    if (layout.rightStack.includes('browser')) {
      layout.rightOpen = true
      return
    }
    browserStore.toggleSidePane()
  }

  function openPalette() {
    onclose?.()
    window.dispatchEvent(new CustomEvent('edzet:command-palette'))
  }
</script>

<div class="controls-panel" data-controls-panel>
  <section class="controls-section" aria-labelledby="controls-panels-heading">
    <h3 class="section-heading" id="controls-panels-heading">{t('panels')}</h3>
    <div class="ui-row-stack" role="group" aria-labelledby="controls-panels-heading">
      <ListRow
        density="compact"
        aria-pressed={layout.visible('files')}
        onclick={() => ontogglepanel('files')}
      >
        <FolderOpen size={15} strokeWidth={1.75} />
        <span class="row-label">Projects</span>
      </ListRow>

      <ListRow
        id="usage-toggle"
        density="compact"
        aria-pressed={layout.visible('usage')}
        onclick={() => ontogglepanel('usage')}
      >
        <Activity size={15} strokeWidth={1.75} />
        <span class="row-label">{t('usageTitle')}</span>
      </ListRow>

      {#if browserFeature.enabled}
        <ListRow
          density="compact"
          aria-pressed={browserVisible}
          onclick={toggleBrowserPanel}
        >
          <Globe size={15} strokeWidth={1.75} />
          <span class="row-label">Browser</span>
        </ListRow>
      {/if}

      <ListRow
        density="compact"
        aria-pressed={chatVisible}
        onclick={toggleChatPanel}
      >
        <MessageSquare size={15} strokeWidth={1.75} />
        <span class="row-label">{t('chat')}</span>
      </ListRow>

      <ListRow
        density="compact"
        aria-pressed={layout.visible('citations')}
        onclick={() => layout.toggle('citations')}
      >
        <BookMarked size={15} strokeWidth={1.75} />
        <span class="row-label">{t('citationsPanel')}</span>
      </ListRow>

      <ListRow
        density="compact"
        aria-pressed={layout.visible('dictionary')}
        onclick={() => layout.toggle('dictionary')}
      >
        <BookOpen size={15} strokeWidth={1.75} />
        <span class="row-label">{t('dhivehiDictionary')}</span>
      </ListRow>

      {#if outline}
        <ListRow
          id="outline-toggle"
          density="compact"
          aria-pressed={layout.visible('outline')}
          onclick={() => layout.toggle('outline')}
        >
          <ListTree size={15} strokeWidth={1.75} />
          <span class="row-label">{t('outlinePanel')}</span>
        </ListRow>
      {/if}

      {#each plugins.panels as panel (panel.key)}
        {@const Icon = resolvePluginIcon(panel.icon, 'PanelRight')}
        <ListRow
          density="compact"
          aria-pressed={layout.visible(panel.dockId)}
          onclick={() => layout.toggle(panel.dockId)}
        >
          <Icon size={15} strokeWidth={1.75} />
          <span class="row-label" dir="auto">{panel.title}</span>
        </ListRow>
      {/each}
    </div>
  </section>

  <section class="controls-section" aria-labelledby="controls-workspace-heading">
    <h3 class="section-heading" id="controls-workspace-heading">Workspace &amp; Devices</h3>
    <div class="ui-row-stack" role="group" aria-labelledby="controls-workspace-heading">
      <ListRow
        density="compact"
        data-tool="appearance"
        aria-pressed={layout.tool === 'appearance'}
        onclick={() => {
          if (onopenappearance) onopenappearance()
          else layout.selectTool('appearance')
        }}
      >
        <Palette size={15} strokeWidth={1.75} />
        <span class="row-label">Appearance</span>
      </ListRow>

      <ListRow
        id="settings-toggle"
        density="compact"
        aria-pressed={studioView === 'settings'}
        onclick={() => ontogglesettings?.()}
      >
        <Settings size={15} strokeWidth={1.75} />
        <span class="row-label">{t('settings')}</span>
      </ListRow>

      <ListRow
        density="compact"
        title={phone.label}
        aria-pressed={phone.active}
        disabled={phone.state === 'checking' || (studio.switching && !phone.active)}
        onclick={() => onphone?.()}
      >
        {#if phone.state === 'connected'}
          <SmartphoneNfc size={15} strokeWidth={1.75} />
        {:else if phone.state === 'disconnected'}
          <WifiOff size={15} strokeWidth={1.75} />
        {:else}
          <Smartphone size={15} strokeWidth={1.75} />
        {/if}
        <span class="row-label">Phone</span>
        {#if phoneStatusText}
          <Badge tone={phone.state === 'connected' ? 'success' : phone.state === 'disconnected' ? 'warning' : 'neutral'}>
            {phoneStatusText}
          </Badge>
        {/if}
      </ListRow>

      <ListRow
        id="plugins-toggle"
        density="compact"
        aria-pressed={studioView === 'plugins'}
        onclick={() => ontoggleplugins?.()}
      >
        <Puzzle size={15} strokeWidth={1.75} />
        <span class="row-label">{t('plugins')}</span>
      </ListRow>

      <ListRow
        density="compact"
        aria-haspopup="dialog"
        onclick={() => onselect?.('setup')}
      >
        <Terminal size={15} strokeWidth={1.75} />
        <span class="row-label">{t('aiSetup')}</span>
      </ListRow>

      <ListRow
        id="mcp-toggle"
        density="compact"
        aria-haspopup="dialog"
        onclick={() => onselect?.('mcp')}
      >
        <Plug size={15} strokeWidth={1.75} />
        <span class="row-label">{t('connectViaMCP')}</span>
      </ListRow>

      <ListRow density="compact" title="Search commands" onclick={openPalette}>
        <Command size={15} strokeWidth={1.75} />
        <span class="row-label">Command Palette</span>
        <kbd class="shortcut">{paletteKey}</kbd>
      </ListRow>
    </div>
  </section>

  {#if showContextual}
    <section class="controls-section" aria-labelledby="controls-actions-heading">
      <h3 class="section-heading" id="controls-actions-heading">Actions</h3>
      <div class="ui-row-stack" role="group" aria-labelledby="controls-actions-heading">
        {#if showTextActions}
          <ListRow density="compact" disabled={editDisabled || !editor.canUndo} onclick={() => editor.undo()}>
            <Undo2 size={15} strokeWidth={1.75} />
            <span class="row-label">Undo</span>
          </ListRow>
          <ListRow density="compact" disabled={editDisabled || !editor.canRedo} onclick={() => editor.redo()}>
            <Redo2 size={15} strokeWidth={1.75} />
            <span class="row-label">Redo</span>
          </ListRow>
          <ListRow density="compact" disabled={editDisabled} onclick={() => { editor.pageSetup = 'page' }}>
            <FileCog size={15} strokeWidth={1.75} />
            <span class="row-label">Page setup</span>
          </ListRow>
        {:else if showCanvasActions}
          <ListRow density="compact" disabled={studio.switching || !canvasStatus.canUndo} onclick={() => oncanvasundo?.()}>
            <Undo2 size={15} strokeWidth={1.75} />
            <span class="row-label">Undo</span>
          </ListRow>
          <ListRow density="compact" disabled={studio.switching || !canvasStatus.canRedo} onclick={() => oncanvasredo?.()}>
            <Redo2 size={15} strokeWidth={1.75} />
            <span class="row-label">Redo</span>
          </ListRow>
        {/if}

        {#each pluginItems as item (item.key)}
          {@const Icon = resolvePluginIcon(item.icon)}
          <ListRow density="compact" onclick={() => { onclose?.(); plugins.runContextMenuItem(item) }}>
            <Icon size={15} strokeWidth={1.75} />
            <span class="row-label" dir="auto">{item.label}</span>
          </ListRow>
        {/each}
      </div>
    </section>
  {/if}
</div>

<style>
  .controls-panel {
    flex: none;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 12px 2px;
  }

  .controls-section {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-inline-size: 0;
  }

  .controls-section + .controls-section {
    padding-block-start: 10px;
    border-block-start: 1px solid var(--line);
  }

  .section-heading {
    margin: 0;
    padding-inline: 8px;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }

  .controls-panel :global(.ui-row) {
    min-block-size: var(--h-control);
    padding-inline: 8px;
  }

  .controls-panel :global(.ui-row[aria-pressed="true"]:is(:hover, :focus-visible):enabled) {
    background: color-mix(in srgb, var(--accent-solid) 19%, transparent);
  }

  .row-label {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: start;
  }

  .shortcut {
    flex: none;
    margin-inline-start: auto;
    color: var(--quiet);
    font-family: var(--ui-font);
    font-size: var(--fs-12);
  }
</style>
