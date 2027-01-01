<script lang="ts">
  import { Button, IconButton, PanelFrame, SegmentedControl, Textarea, type Choice } from '../ui'
  import {
    FileText,
    Globe,
    Minimize2,
    PenTool,
    Presentation,
    RefreshCw,
    Sheet,
    VectorSquare,
    X,
  } from '@lucide/svelte'
  import { onDestroy, untrack } from 'svelte'
  import { errorCode, errorMessage } from '../api/errors'
  import { type Document } from '../api/workspace'
  import { registerDockedBoard } from '../canvas/dockedBoards'
  import { writing } from '../api/writing'
  import { normalizeDocumentDirection } from '../editor/direction'
  import { lazy } from '../lazy.svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { isBrowserKind } from '../modeOpen'
  import { presence } from '../stores/presence.svelte'
  import { studio } from '../stores/workspace.svelte'
  import PanelLayoutMenu from './PanelLayoutMenu.svelte'

  export type DockedFileHostEdge = 'left' | 'right' | 'top' | 'bottom' | 'detached'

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

  let {
    documentId,
    hostEdge,
    detached = false,
    macTrafficLights = false,
    layoutOptions,
    onlayoutaction,
    onexpand,
    onclose,
    onmove,
    ondetach,
    ondockback,
    onrouteBrowser,
    ondragstart,
    ondragend,
    onexported,
    onsetup,
    onopenlink,
  }: {
    documentId: string
    hostEdge: DockedFileHostEdge
    detached?: boolean
    macTrafficLights?: boolean
    layoutOptions?: readonly Choice<string>[]
    onlayoutaction?: (action: string) => void
    onexpand?: (docId: string) => void
    onclose?: () => void
    onmove?: (target: 'left' | 'right' | 'top' | 'bottom', opts?: { stack?: boolean }) => void
    ondetach?: () => void
    ondockback?: () => void
    onrouteBrowser?: (docId: string) => void
    ondragstart?: (event: DragEvent) => void
    ondragend?: () => void
    onexported?: (file: { path: string; filename: string }) => void
    onsetup?: () => void
    onopenlink?: (action: CanvasLinkAction) => void
  } = $props()

  let canvasWorkspace = $state<{ flush(): Promise<boolean>; beforeLeave(): Promise<boolean> }>()
  $effect(() => {
    const board = canvasWorkspace
    if (board) return registerDockedBoard(documentId, board.beforeLeave)
  })

  const canvasView = lazy(() => import('../canvas/CanvasWorkspace.svelte'))
  const spreadsheetView = lazy(() => import('../spreadsheets/SpreadsheetView.svelte'))
  const presentationView = lazy(() => import('../presentations/PresentationWorkspace.svelte'))
  const designView = lazy(() => import('../design/DesignWorkspace.svelte'))

  const isDetachedHost = $derived(detached || hostEdge === 'detached')
  const listed = $derived(studio.documents.find(item => item.id === documentId))
  const aiLocked = $derived(presence.locking(documentId).length > 0)

  let doc = $state.raw<Document | null>(null)
  let loading = $state(true)
  let loadError = $state('')
  let draftBody = $state('')
  let savedBody = $state('')
  let savedVersion = $state(0)
  let saving = $state(false)
  let saveError = $state('')
  let conflict = $state(false)
  let externalUpdatePending = $state(false)
  let docMode = $state<'reading' | 'editing'>('reading')
  let childStatus = $state<{ dirty?: boolean; saving: boolean; error: string; conflict?: boolean }>({
    dirty: false,
    saving: false,
    error: '',
    conflict: false,
  })

  let loadSeq = 0
  let saveTimer: ReturnType<typeof setTimeout> | undefined
  let savePromise: Promise<boolean> | null = null
  let mountedDocId = ''
  let routedBrowserFor = ''

  const docKind = $derived(doc?.kind ?? listed?.kind ?? 'note')
  const isCanvas = $derived(docKind === 'canvas')
  const isSpreadsheet = $derived(docKind === 'spreadsheet')
  const isPresentation = $derived(docKind === 'presentation')
  const isDesign = $derived(docKind === 'design')
  const isBrowser = $derived(isBrowserKind(docKind))
  const isMarkdownDoc = $derived(!isCanvas && !isSpreadsheet && !isPresentation && !isDesign && !isBrowser)

  const displayTitle = $derived(
    listed?.title || doc?.title || (
      isSpreadsheet ? 'Untitled spreadsheet'
      : isPresentation ? 'Untitled presentation'
      : isDesign ? 'Untitled design'
      : isCanvas ? 'Untitled canvas'
      : isBrowser ? 'Browser'
      : 'Untitled'
    ),
  )

  const FileIcon = $derived.by(() => {
    if (isCanvas) return VectorSquare
    if (isSpreadsheet) return Sheet
    if (isPresentation) return Presentation
    if (isDesign) return PenTool
    if (isBrowser) return Globe
    return FileText
  })

  const dirty = $derived((isMarkdownDoc || isPresentation) && draftBody !== savedBody)

  // Keep auto direction per paragraph in mixed Thaana and English documents.
  const direction = $derived(normalizeDocumentDirection(doc?.direction))

  const statusLabel = $derived.by(() => {
    if (loading && !doc) return 'Loading…'
    if (isCanvas || isSpreadsheet || isDesign) {
      if (childStatus.conflict) return 'Conflict'
      if (childStatus.error) return 'Error'
      if (childStatus.saving) return 'Saving…'
      if (childStatus.dirty) return 'Unsaved'
      return 'Saved'
    }
    if (conflict) return 'Conflict'
    if (saveError) return 'Error'
    if (saving) return 'Saving…'
    if (dirty) return 'Unsaved'
    return 'Saved'
  })

  const docModeChoices: readonly Choice<'reading' | 'editing'>[] = [
    { id: 'reading', label: 'Read', title: 'Reading view' },
    { id: 'editing', label: 'Edit', title: 'Edit Markdown' },
  ]

  async function loadDocument(targetId: string, { silent = false } = {}) {
    const seq = ++loadSeq
    if (!silent) {
      loading = true
      loadError = ''
    }
    try {
      const fetched = await writing.GetDocument(targetId)
      if (seq !== loadSeq || targetId !== documentId) return
      doc = fetched
      draftBody = fetched.body ?? ''
      savedBody = fetched.body ?? ''
      savedVersion = fetched.version
      conflict = false
      saveError = ''
      externalUpdatePending = false
      loadError = ''
    } catch (cause) {
      if (seq !== loadSeq || targetId !== documentId) return
      if (!silent) loadError = errorMessage(cause) || 'Could not load document.'
    } finally {
      if (seq === loadSeq) loading = false
    }
  }

  async function flushSave(): Promise<boolean> {
    clearTimeout(saveTimer)
    saveTimer = undefined
    if (isCanvas) return canvasWorkspace ? canvasWorkspace.beforeLeave() : !childStatus.dirty
    if (savePromise) return await savePromise
    const currentDoc = doc
    if (!currentDoc || (!isMarkdownDoc && !isPresentation)) return true
    if (draftBody === savedBody) return true
    if (conflict || aiLocked) return false

    const bodyToSave = draftBody
    const expectedVersion = savedVersion
    const targetId = currentDoc.id
    saving = true
    saveError = ''

    const run = (async () => {
      try {
        const updated = await writing.UpdateDocument({ ...currentDoc, body: bodyToSave }, expectedVersion)
        if (targetId === documentId) {
          doc = updated
          savedBody = bodyToSave
          savedVersion = updated.version
          conflict = false
          saveError = ''
          externalUpdatePending = false
        }
        return true
      } catch (cause) {
        if (targetId === documentId) {
          if (errorCode(cause) === 'conflict') {
            conflict = true
            saveError = 'Changed outside this panel.'
          } else {
            saveError = errorMessage(cause) || 'Save failed.'
          }
        }
        return false
      } finally {
        if (targetId === documentId) saving = false
        savePromise = null
        // If user kept typing while the save was in flight, schedule one more flush.
        if (targetId === documentId && draftBody !== savedBody && !conflict && !saveError) {
          scheduleSave()
        }
      }
    })()

    savePromise = run
    return await run
  }

  function scheduleSave() {
    clearTimeout(saveTimer)
    saveTimer = setTimeout(() => {
      void flushSave()
    }, 550)
  }

  function handleBodyInput(nextBody: string) {
    if (aiLocked || conflict) return
    draftBody = nextBody
    saveError = ''
    scheduleSave()
  }

  function handleModeChange(next: 'reading' | 'editing') {
    if (next === docMode) return
    if (docMode === 'editing' && dirty) {
      void flushSave()
    }
    docMode = next
  }

  // Load whenever documentId changes.
  $effect(() => {
    const id = documentId
    if (!id || id === mountedDocId) return
    const prevId = mountedDocId
    mountedDocId = id
    untrack(() => {
      clearTimeout(saveTimer)
      if (prevId && dirty) void flushSave()
      doc = null
      draftBody = ''
      savedBody = ''
      savedVersion = 0
      conflict = false
      saveError = ''
      externalUpdatePending = false
      childStatus = { dirty: false, saving: false, error: '', conflict: false }
      void loadDocument(id)
    })
  })

  // Reconcile external document updates when studio.documents version advances.
  $effect(() => {
    const nextVer = listed?.version ?? 0
    if (!nextVer || !doc || doc.id !== documentId) return
    if (nextVer <= savedVersion) return
    if (!isMarkdownDoc && !isPresentation) return
    untrack(() => {
      if (saving) return
      if (draftBody !== savedBody) {
        externalUpdatePending = true
      } else {
        void loadDocument(documentId, { silent: true })
      }
    })
  })

  // Lazy-load the matching heavy workspace component on demand.
  $effect(() => {
    if (isCanvas) void canvasView.load().catch(cause => { loadError = errorMessage(cause) })
    else if (isSpreadsheet) void spreadsheetView.load().catch(cause => { loadError = errorMessage(cause) })
    else if (isPresentation) void presentationView.load().catch(cause => { loadError = errorMessage(cause) })
    else if (isDesign) void designView.load().catch(cause => { loadError = errorMessage(cause) })
  })

  // Smoothly route Browser files to the dedicated 'browser' panel host so we never mount two BrowserViewports.
  $effect(() => {
    if (!isBrowser || !onrouteBrowser || routedBrowserFor === documentId) return
    routedBrowserFor = documentId
    untrack(() => onrouteBrowser(documentId))
  })

  onDestroy(() => {
    clearTimeout(saveTimer)
    if (dirty && !conflict && !aiLocked) {
      void flushSave()
    }
  })

  const defaultLayoutOptions = $derived.by<Choice<string>[]>(() => {
    const items: Choice<string>[] = []
    if (onexpand) {
      items.push({ id: 'expand-main', label: 'Expand to Main Workspace' })
    }
    const moves: { id: string; label: string }[] = []
    if (hostEdge !== 'left') moves.push({ id: 'dock:left', label: 'Move Left' })
    if (hostEdge !== 'right') {
      moves.push({ id: 'dock:right', label: 'Move Right' })
      moves.push({ id: 'stack-right-chat', label: 'Stack in Right' })
    }
    if (hostEdge !== 'top') moves.push({ id: 'dock:top', label: 'Move Top' })
    if (hostEdge !== 'bottom') moves.push({ id: 'dock:bottom', label: 'Move Bottom' })
    moves.forEach((entry, idx) => {
      items.push({ ...entry, ...(idx === 0 && items.length > 0 ? { separatorBefore: true } : {}) })
    })
    if (isDetachedHost) {
      if (ondockback) items.push({ id: 'dock-back', label: 'Dock Back', separatorBefore: true })
    } else if (ondetach) {
      items.push({ id: 'pop-out', label: 'Detach Window', separatorBefore: true })
    }
    if (onclose) {
      items.push({ id: 'close-panel', label: 'Close', separatorBefore: true })
    }
    return items
  })

  const effectiveLayoutOptions = $derived(
    layoutOptions && layoutOptions.length > 0 ? layoutOptions : defaultLayoutOptions,
  )

  async function handleLayoutSelect(action: string) {
    if ((isCanvas || dirty) && !await flushSave()) return
    if (onlayoutaction) {
      onlayoutaction(action)
      return
    }
    if (action === 'expand-main') onexpand?.(documentId)
    else if (action === 'dock:left') onmove?.('left')
    else if (action === 'dock:right') onmove?.('right')
    else if (action === 'stack-right-chat') onmove?.('right', { stack: true })
    else if (action === 'dock:top') onmove?.('top')
    else if (action === 'dock:bottom') onmove?.('bottom')
    else if (action === 'pop-out') ondetach?.()
    else if (action === 'dock-back') ondockback?.()
    else if (action === 'close-panel') onclose?.()
  }

  async function handleClose() {
    if ((isCanvas || dirty) && !await flushSave()) return
    onclose?.()
  }

  async function handleDockBack() {
    if ((isCanvas || dirty) && !await flushSave()) return
    ondockback?.()
  }

  function handleEditorKeydown(event: KeyboardEvent) {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
      event.preventDefault()
      event.stopPropagation()
      if (canvasWorkspace) void canvasWorkspace.flush()
      else void flushSave()
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions (Save belongs to the focused panel.) -->
<section
  onkeydown={event => { if (isCanvas && !event.defaultPrevented && !event.isComposing) handleEditorKeydown(event) }}
  class="docked-file-panel"
  class:detached={isDetachedHost}
  data-docked-file={documentId}
  data-file-kind={docKind}
  data-host-edge={hostEdge}
  aria-label={displayTitle}
>
  <PanelFrame />
  <!-- svelte-ignore a11y_no_static_element_interactions (Draggable brushed chrome header; keyboard users use PanelLayoutMenu.) -->
  <header
    class="file-panel-header"
    class:draggable={!!ondragstart && !isDetachedHost}
    class:detached={isDetachedHost}
    class:mac-inset={isDetachedHost && macTrafficLights}
    draggable={!!ondragstart && !isDetachedHost}
    {ondragstart}
    {ondragend}
  >
    <div class="file-panel-heading">
      <FileIcon size={14} strokeWidth={1.85} aria-hidden="true" />
      <h2 dir="auto" title={displayTitle}>{displayTitle}</h2>
      <span
        class="file-panel-status"
        class:error={Boolean(saveError || childStatus.error || conflict || childStatus.conflict)}
        aria-live="polite"
      >{statusLabel}</span>
    </div>
    <div class="file-panel-actions">
      {#if isMarkdownDoc && !loadError}
        <div class="mode-switch">
          <SegmentedControl
            label="Document mode"
            options={docModeChoices}
            value={docMode}
            disabled={aiLocked}
            onchange={handleModeChange}
          />
        </div>
      {/if}
      {#if isDetachedHost && ondockback}
        <Button
          variant="ghost"
          size="sm"
          class="dock-back-btn"
          title="Dock back to main window"
          onclick={() => void handleDockBack()}
        >
          <Minimize2 size={13} strokeWidth={1.85} aria-hidden="true" />
          <span>Dock back</span>
        </Button>
      {:else if effectiveLayoutOptions.length > 0}
        <PanelLayoutMenu
          label="File panel layout"
          options={effectiveLayoutOptions}
          onselect={action => void handleLayoutSelect(action)}
        />
      {/if}
      {#if !isDetachedHost && onclose}
        <IconButton
          size="sm"
          label={'Close ' + displayTitle}
          title={'Close ' + displayTitle}
          onclick={() => void handleClose()}
        >
          <X size={14} strokeWidth={1.75} aria-hidden="true" />
        </IconButton>
      {/if}
    </div>
  </header>

  {#if (conflict || externalUpdatePending || saveError) && (isMarkdownDoc || isPresentation)}
    <div class="file-panel-notice" class:error={Boolean(conflict || saveError)} role={conflict || saveError ? 'alert' : 'status'}>
      <span class="notice-text" dir="auto">
        {#if conflict}
          This file changed outside this panel.
        {:else if saveError}
          {saveError}
        {:else}
          A newer version is available.
        {/if}
      </span>
      <div class="notice-actions">
        {#if !conflict && saveError}
          <Button variant="ghost" size="sm" onclick={() => void flushSave()}>Retry</Button>
        {/if}
        <Button variant="ghost" size="sm" onclick={() => void loadDocument(documentId)}>
          <RefreshCw size={12} strokeWidth={1.85} aria-hidden="true" />
          <span>Reload</span>
        </Button>
      </div>
    </div>
  {/if}

  <div class="file-panel-body" class:doc-surface={isMarkdownDoc}>
    {#if loadError}
      <div class="file-panel-state">
        <p class="state-error" role="alert" dir="auto">{loadError}</p>
        <Button variant="secondary" size="sm" onclick={() => void loadDocument(documentId)}>
          <RefreshCw size={13} strokeWidth={1.85} aria-hidden="true" />
          <span>Retry</span>
        </Button>
      </div>
    {:else if isBrowser}
      <div class="file-panel-state" role="status">
        <p class="state-muted">Routing Browser to the dedicated Browser panel…</p>
      </div>
    {:else if isCanvas}
      {#if canvasView.component}
        {#key documentId}
          <canvasView.component
            bind:this={canvasWorkspace}
            {onexported}
            {documentId}
            title={displayTitle}
            listedVersion={listed?.version ?? doc?.version ?? 0}
            vaultPath={studio.folder?.path ?? ''}
            mediaVersion={studio.mediaRevision}
            readOnly={aiLocked}
            standalone
            onstatuschange={next => { childStatus = next }}
            {onopenlink}
          />
        {/key}
      {:else}
        <div class="file-panel-state" role="status"><p class="state-muted">Loading Canvas…</p></div>
      {/if}
    {:else if isSpreadsheet}
      {#if spreadsheetView.component}
        {#key documentId}
          <spreadsheetView.component
            {documentId}
            title={displayTitle}
            version={listed?.version ?? doc?.version ?? 0}
            locked={aiLocked}
            standalone
            onstatuschange={next => { childStatus = next }}
            onexported={file => onexported?.(file)}
          />
        {/key}
      {:else}
        <div class="file-panel-state" role="status"><p class="state-muted">Loading Spreadsheet…</p></div>
      {/if}
    {:else if isPresentation}
      {#if doc && presentationView.component}
        {#key documentId}
          <presentationView.component
            document={doc}
            disabled={aiLocked}
            mediaVersion={studio.mediaRevision}
            standalone
            onsavebody={handleBodyInput}
            onflush={flushSave}
            onsetup={() => onsetup?.()}
            onexported={file => onexported?.(file)}
          />
        {/key}
      {:else}
        <div class="file-panel-state" role="status"><p class="state-muted">Loading Presentation…</p></div>
      {/if}
    {:else if isDesign}
      {#if designView.component}
        {#key documentId}
          <designView.component
            {documentId}
            listedVersion={listed?.version ?? doc?.version ?? 0}
            mediaVersion={studio.mediaRevision}
            readOnly={aiLocked}
            standalone
            onstatuschange={next => { childStatus = { dirty: false, saving: next.saving, error: next.error, conflict: false } }}
            onhistory={() => {}}
            oninspect={() => {}}
            onexported={file => onexported?.(file)}
          />
        {/key}
      {:else}
        <div class="file-panel-state" role="status"><p class="state-muted">Loading Design…</p></div>
      {/if}
    {:else if loading && !doc}
      <div class="file-panel-state" role="status"><p class="state-muted">Loading document…</p></div>
    {:else if docMode === 'editing'}
      <div class="doc-editor-wrap" dir="ltr">
        <Textarea
          class="doc-editor-textarea"
          dir={direction}
          aria-label={displayTitle + ' content'}
          placeholder="Start writing…"
          value={draftBody}
          disabled={aiLocked || conflict}
          oninput={event => handleBodyInput(event.currentTarget.value)}
          onkeydown={handleEditorKeydown}
          onblur={() => { if (dirty) void flushSave() }}
        />
      </div>
    {:else}
      <div class="doc-reader-scroll" data-selectable>
        {#if draftBody.trim()}
          <article class="doc-reader-article" dir={direction}>
            <MarkdownContent
              text={draftBody}
              {direction}
              vaultMedia
              layout={doc?.layout}
              title={displayTitle}
            />
          </article>
        {:else}
          <div class="file-panel-state">
            <p class="state-muted">Empty document</p>
            <Button variant="secondary" size="sm" disabled={aiLocked} onclick={() => handleModeChange('editing')}>
              Start editing
            </Button>
          </div>
        {/if}
      </div>
    {/if}
  </div>
</section>

<style>
  .docked-file-panel {
    position: relative;
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    inline-size: 100%;
    block-size: 100%;
    min-inline-size: 0;
    min-block-size: 0;
    background: var(--chrome);
    overflow: hidden;
  }

  .file-panel-header {
    container: file-header / inline-size;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    block-size: var(--h-workspace-header);
    min-block-size: var(--h-workspace-header);
    padding-inline: 12px 8px;
    border-block-end: 1px solid var(--line);
    color: var(--ink);
    user-select: none;
  }
  .file-panel-header.draggable { cursor: grab; }
  .file-panel-header.draggable:active { cursor: grabbing; }
  .file-panel-header.detached { -webkit-app-region: drag; }
  .file-panel-header.mac-inset { padding-inline-start: 78px; }
  .file-panel-header :global(button),
  .file-panel-header .mode-switch { -webkit-app-region: no-drag; }

  .file-panel-heading {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 7px;
  }
  .file-panel-heading :global(svg) {
    flex: none;
    color: var(--muted);
  }
  .file-panel-heading h2 {
    margin: 0;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-14);
    font-weight: 600;
    letter-spacing: -.01em;
  }
  .file-panel-status {
    flex: none;
    font-size: var(--fs-11);
    font-weight: 500;
    color: var(--quiet);
    white-space: nowrap;
    min-inline-size: 3.2rem;
  }
  .file-panel-status.error { color: var(--danger); }

  .file-panel-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .mode-switch {
    flex: none;
    display: flex;
    align-items: center;
  }
  .mode-switch :global(.ui-choices) {
    padding: 2px;
    gap: 2px;
  }
  .mode-switch :global(.ui-choices > button) {
    min-block-size: 24px;
    padding-inline: 8px;
    font-size: var(--fs-11);
  }
  .file-panel-actions :global(.dock-back-btn) {
    gap: 5px;
    padding-inline: 8px;
    font-size: var(--fs-12);
    font-weight: 500;
    color: var(--ink);
  }
  .file-panel-actions :global(.panel-layout-btn),
  .file-panel-actions > :global(button:not(.dock-back-btn)) {
    inline-size: var(--h-compact);
    min-block-size: var(--h-compact);
    padding: 0;
    border-radius: var(--r-chip);
    color: var(--muted);
  }
  .file-panel-actions :global(.panel-layout-btn:hover),
  .file-panel-actions > :global(button:not(.dock-back-btn):hover) {
    background: var(--hover);
    color: var(--ink);
  }

  /* Narrow stacks keep the save state below the title, clear of the mode switch. */
  @container file-header (max-width: 300px) {
    .file-panel-heading {
      display: grid;
      grid-template-columns: auto minmax(0, 1fr);
      gap: 0 6px;
      line-height: 1.25;
    }
    .file-panel-heading :global(svg) { grid-row: span 2; }
    .file-panel-status {
      min-inline-size: 0;
      overflow: hidden;
      text-overflow: ellipsis;
    }
  }
  @container file-header (max-width: 240px) {
    .file-panel-heading { grid-template-columns: minmax(0, 1fr); }
    .file-panel-heading :global(svg) { display: none; }
    .file-panel-actions { gap: 0; }
    .mode-switch :global(.ui-choices > button) { padding-inline: 5px; }
  }

  .file-panel-notice {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 12px;
    border-block-end: 1px solid var(--line);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .file-panel-notice.error {
    background: var(--danger-tint);
    color: var(--danger);
  }
  .notice-text {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .notice-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: var(--ui-row-gap);
  }

  .file-panel-body {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 0;
    overflow: hidden;
    background: var(--frame);
  }
  .file-panel-body.doc-surface {
    background: var(--paper);
  }

  .file-panel-state {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    padding: 20px 16px;
    text-align: center;
  }
  .state-muted {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-13);
  }
  .state-error {
    margin: 0;
    color: var(--danger);
    font-size: var(--fs-13);
  }

  .doc-reader-scroll {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 18px 20px 28px;
  }
  .doc-reader-article {
    max-inline-size: 46rem;
    margin-inline: auto;
    font-family: var(--writing-font);
    font-size: var(--writing-size);
    line-height: var(--writing-leading);
    color: var(--ink);
    overflow-wrap: anywhere;
  }

  .doc-editor-wrap {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 0;
    padding: 12px 14px 16px;
  }
  .doc-editor-wrap :global(.doc-editor-textarea) {
    flex: 1 1 auto;
    inline-size: 100%;
    block-size: 100%;
    min-block-size: 0;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--ink);
    font-family: var(--writing-font);
    font-size: var(--writing-size);
    line-height: var(--writing-leading);
    resize: none;
  }
  .doc-editor-wrap :global(.doc-editor-textarea:focus),
  .doc-editor-wrap :global(.doc-editor-textarea:focus-visible) {
    outline: none;
    box-shadow: none;
    border-color: var(--field-line);
  }

  @media print {
    .docked-file-panel { display: none; }
  }
</style>
