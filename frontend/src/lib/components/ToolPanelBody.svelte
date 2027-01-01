<script lang="ts">
  import { Button, ListRow } from '../ui'
  import { untrack, type Snippet } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { printDocument } from '../api/exports'
  import type { ExportFormat } from '../api/workspace'
  import CanvasOptionsPanel from '../canvas/CanvasOptionsPanel.svelte'
  import { exportDocumentUnified } from '../export/pipeline'
  import { t } from '../i18n.svelte'
  import { lazy } from '../lazy.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { mastheadPluginMenu } from '../plugins/mastheadMenu.svelte'
  import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'
  import { editor } from '../stores/editor.svelte'
  import type { WorkspaceTool } from '../stores/layout.svelte'
  import { settings } from '../stores/settings.svelte'
  import { studio } from '../stores/workspace.svelte'

  let {
    tool,
    onclose,
    onexported,
    canvasExport,
  }: {
    canvasExport?: Snippet<[() => void]>
    tool: WorkspaceTool
    onclose?: () => void
    onexported?: (file: { path: string; filename: string }) => void
  } = $props()

  const historyOptions = lazy(() => import('../popovers/HistoryOptions.svelte'))
  const exportOptions = lazy(() => import('../popovers/ExportOptions.svelte'))
  const appearanceSection = lazy(() => import('./AppearanceSection.svelte'))

  let loadError = $state('')
  let exportError = $state('')
  let hostEl = $state<HTMLDivElement>()

  const activePluginButton = $derived(
    mastheadPluginMenu.activeKey
      ? plugins.mastheadButtons.find(button => button.key === mastheadPluginMenu.activeKey)
      : undefined,
  )

  function ensureLoaded(target: WorkspaceTool) {
    loadError = ''
    if (target === 'history') {
      void historyOptions.load().catch(cause => { loadError = errorMessage(cause) })
    } else if (target === 'export' && !canvasExport && studio.document?.kind !== 'canvas') {
      void exportOptions.load().catch(cause => { loadError = errorMessage(cause) })
    } else if (target === 'appearance') {
      void appearanceSection.load().catch(cause => { loadError = errorMessage(cause) })
      untrack(() => void settings.loadSystemFonts())
    }
  }

  $effect(() => {
    ensureLoaded(tool)
  })

  async function runExport(format?: ExportFormat | ExportFormatEntry) {
    const id = editor.draft?.document.id ?? studio.document?.id
    if (!id || studio.switching) return
    exportError = ''
    try {
      if (format) {
        const outcome = await exportDocumentUnified({ id }, format)
        if (outcome.status === 'unsaved') exportError = editor.error || t('resolveBeforeExport')
        else if (outcome.status === 'saved') onexported?.({ path: outcome.path, filename: outcome.filename })
      } else {
        if (!await editor.flush()) {
          exportError = editor.error || t('resolveBeforeExport')
          return
        }
        await printDocument(id)
      }
    } catch (cause) {
      exportError = errorMessage(cause)
    }
  }
</script>

<div class="tool-panel-body" bind:this={hostEl}>
  {#if loadError}
    <div class="tool-error" role="alert">
      <span>{loadError}</span>
      <Button variant="ghost" size="sm" onclick={() => ensureLoaded(tool)}>Retry</Button>
    </div>
  {:else if tool === 'appearance'}
    {#if appearanceSection.component}
      <appearanceSection.component onscrolltop={() => hostEl?.parentElement?.scrollTo(0, 0)} />
    {:else}
      <p class="tool-status" role="status">Loading…</p>
    {/if}
  {:else if tool === 'history'}
    {#if studio.document?.id}
      {#key studio.document.id}
        {#if historyOptions.component}
          <historyOptions.component onclose={() => onclose?.()} />
        {:else}
          <p class="tool-status" role="status">{t('loadingHistory')}</p>
        {/if}
      {/key}
    {:else}
      <p class="tool-status">Open a document to inspect version history.</p>
    {/if}
  {:else if tool === 'canvas-options'}
    <CanvasOptionsPanel />
  {:else if tool === 'plugin-menu'}
    {#if activePluginButton}
      <div class="ui-row-stack">
        {#each plugins.popoverItems(activePluginButton) as item, index (index)}
          {@const ItemIcon = item.icon ? resolvePluginIcon(item.icon) : null}
          <ListRow density="compact" onclick={() => { plugins.runPopoverItem(activePluginButton, item); onclose?.() }}>
            {#if ItemIcon}<ItemIcon size={15} strokeWidth={1.75} />{/if}
            <span dir="auto">{item.label}</span>
          </ListRow>
        {:else}
          <p class="tool-status">No actions</p>
        {/each}
      </div>
    {:else}
      <p class="tool-status">No plugin menu selected.</p>
    {/if}
  {:else if tool === 'export' && canvasExport}
    {@render canvasExport(() => onclose?.())}
  {:else if tool === 'export' && studio.document?.kind === 'canvas'}
    <p class="tool-status" role="status">Loading Canvas export…</p>
  {:else if tool === 'export'}
    {#if exportError}
      <p class="tool-error-inline" role="alert">{exportError}</p>
    {/if}
    {#if editor.draft || studio.document}
      {#if exportOptions.component}
        <exportOptions.component
          onexport={format => void runExport(format)}
          onpluginexport={format => void runExport(format)}
        />
      {:else}
        <p class="tool-status" role="status">Loading…</p>
      {/if}
    {:else}
      <p class="tool-status">Open a document to export.</p>
    {/if}
  {/if}
</div>

<style>
  .tool-panel-body {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
  }
  .tool-status {
    margin: 0;
    padding: 8px;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .tool-error {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px;
    color: var(--danger);
    font-size: var(--fs-12);
  }
  .tool-error-inline {
    margin: 0 0 8px;
    padding: 6px 8px;
    border-radius: var(--r-chip);
    background: var(--danger-tint);
    color: var(--danger);
    font-size: var(--fs-12);
  }
</style>
