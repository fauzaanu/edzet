<script lang="ts">
  import {
    AudioLines,
    Check,
    FileText,
    Film,
    Image as ImageIcon,
    Loader,
    Presentation,
    Search,
    Table2,
    TriangleExclamationPoint,
    Upload,
  } from '@lucide/svelte'
  import { DocumentKind, type Document, type MediaItem } from '../api/workspace'
  import { listMedia } from '../api/presentations'
  import { errorMessage } from '../api/errors'
  import { encodeMediaPath, mediaKind as detectMediaKind } from '../media'
  import Modal from '../components/Modal.svelte'
  import { studio } from '../stores/workspace.svelte'
  import {
    importJSONCanvas,
    listCardTargets,
    type CardTargetOptions,
    type JSONCanvasImportData,
  } from './api'
  import { isThaanaText } from './geometry'
  import type { CardTarget } from './types'

  type InsertTab = 'document' | 'presentation' | 'spreadsheet' | 'media' | 'import'

  interface Props {
    projectId: string
    folderId?: string | null
    currentDocumentId?: string
    mode?: 'insert' | 'relink'
    initialTab?: InsertTab
    onclose: () => void
    oninsert: (item: {
      cardKind: 'document' | 'presentation' | 'spreadsheet' | 'media'
      docId?: string
      asset?: string
      title: string
      target?: CardTarget
    }) => void
    onimported?: (docId: string) => void
  }

  let {
    projectId,
    folderId = null,
    currentDocumentId = '',
    mode = 'insert',
    initialTab = 'document',
    onclose,
    oninsert,
    onimported,
  }: Props = $props()

  let activeTab = $state<InsertTab>('document')
  let search = $state('')
  let mediaItems = $state<MediaItem[]>([])
  let loadingMedia = $state(false)
  let mediaError = $state('')

  // Selected document/media item before confirming insert
  let selectedDocId = $state<string | null>(null)
  let selectedMediaPath = $state<string | null>(null)

  // Target options for selected document
  let targetOptions = $state<CardTargetOptions | null>(null)
  let loadingTargets = $state(false)
  let targetMode = $state<'default' | 'slide' | 'heading'>('default')
  let selectedSlideId = $state('')
  let selectedHeadingSlug = $state('')
  let selectedSheetName = $state('')
  let rangeRef = $state('')

  // JSON Canvas import state
  let importTitle = $state('')
  let importFilename = $state('')
  let importRaw = $state('')
  let importing = $state(false)
  let importError = $state('')
  let importResult = $state<JSONCanvasImportData | null>(null)
  let fileInputEl = $state<HTMLInputElement | null>(null)

  $effect(() => {
    activeTab = mode === 'relink' && initialTab === 'import' ? 'document' : initialTab
  })

  function isPlainDocument(doc: Document): boolean {
    return (
      doc.kind !== DocumentKind.DocumentPresentation &&
      doc.kind !== DocumentKind.DocumentSpreadsheet &&
      doc.kind !== DocumentKind.DocumentCanvas &&
      doc.kind !== DocumentKind.DocumentBrowser
    )
  }

  const filteredDocs = $derived.by(() => {
    const q = search.trim().toLowerCase()
    return studio.documents.filter(doc => {
      if (doc.id === currentDocumentId) return false
      if (doc.kind === DocumentKind.DocumentCanvas || doc.kind === DocumentKind.DocumentBrowser) {
        return false
      }
      if (activeTab === 'document' && !isPlainDocument(doc)) return false
      if (activeTab === 'presentation' && doc.kind !== DocumentKind.DocumentPresentation) return false
      if (activeTab === 'spreadsheet' && doc.kind !== DocumentKind.DocumentSpreadsheet) return false
      if (q && !(doc.title || '').toLowerCase().includes(q)) return false
      return true
    })
  })

  const filteredMedia = $derived.by(() => {
    const q = search.trim().toLowerCase()
    return mediaItems.filter(item => {
      if (q && !item.name.toLowerCase().includes(q) && !item.path.toLowerCase().includes(q)) {
        return false
      }
      return true
    })
  })

  const selectedDoc = $derived(
    selectedDocId ? studio.documents.find(d => d.id === selectedDocId) ?? null : null,
  )

  const selectedMedia = $derived(
    selectedMediaPath ? mediaItems.find(m => m.path === selectedMediaPath) ?? null : null,
  )

  async function ensureMediaLoaded() {
    if (loadingMedia) return
    loadingMedia = true
    mediaError = ''
    try {
      mediaItems = await listMedia()
    } catch (cause) {
      mediaError = errorMessage(cause)
    } finally {
      loadingMedia = false
    }
  }

  $effect(() => {
    if (activeTab === 'media' && mediaItems.length === 0 && !loadingMedia) {
      void ensureMediaLoaded()
    }
  })

  async function selectDocument(doc: Document) {
    selectedDocId = doc.id
    selectedMediaPath = null
    targetOptions = null
    targetMode = 'default'
    selectedSlideId = ''
    selectedHeadingSlug = ''
    selectedSheetName = ''
    rangeRef = ''
    loadingTargets = true
    try {
      const opts = await listCardTargets(doc.id)
      if (selectedDocId !== doc.id) return
      targetOptions = opts
      if (opts.sheets && opts.sheets.length > 0) {
        selectedSheetName = opts.sheets[0].name
        rangeRef = opts.sheets[0].usedRange || 'A1:E10'
      }
    } catch {
      if (selectedDocId === doc.id) targetOptions = null
    } finally {
      if (selectedDocId === doc.id) loadingTargets = false
    }
  }

  function selectMedia(item: MediaItem) {
    selectedMediaPath = item.path
    selectedDocId = null
    targetOptions = null
  }

  function switchTab(tab: InsertTab) {
    activeTab = tab
    selectedDocId = null
    selectedMediaPath = null
    targetOptions = null
  }

  function buildTargetForDoc(doc: Document): CardTarget | undefined {
    if (doc.kind === DocumentKind.DocumentPresentation) {
      if (targetMode === 'slide' && selectedSlideId) {
        const slide = targetOptions?.slides?.find(s => s.id === selectedSlideId)
        return {
          mode: 'slide',
          slideId: selectedSlideId,
          slideTitle: slide?.title || undefined,
        }
      }
      return { mode: 'cover' }
    }
    if (doc.kind === DocumentKind.DocumentSpreadsheet) {
      if (selectedSheetName) {
        return {
          sheetName: selectedSheetName,
          rangeRef: rangeRef.trim() || undefined,
        }
      }
      return undefined
    }
    if (targetMode === 'heading' && selectedHeadingSlug) {
      const heading = targetOptions?.headings?.find(h => h.slug === selectedHeadingSlug)
      return {
        mode: 'heading',
        headingSlug: selectedHeadingSlug,
        headingText: heading?.text || undefined,
      }
    }
    return { mode: 'start' }
  }

  function handleConfirmInsert() {
    if (selectedDoc) {
      const cardKind =
        selectedDoc.kind === DocumentKind.DocumentPresentation
          ? 'presentation'
          : selectedDoc.kind === DocumentKind.DocumentSpreadsheet
            ? 'spreadsheet'
            : 'document'
      oninsert({
        cardKind,
        docId: selectedDoc.id,
        title: selectedDoc.title || 'Untitled',
        target: buildTargetForDoc(selectedDoc),
      })
      onclose()
      return
    }
    if (selectedMedia) {
      const kind = detectMediaKind(selectedMedia.name) || 'image'
      const assetPath = selectedMedia.path.startsWith('assets/')
        ? selectedMedia.path
        : `assets/${selectedMedia.name}`
      oninsert({
        cardKind: 'media',
        asset: assetPath,
        title: selectedMedia.name,
        target: { mediaKind: kind },
      })
      onclose()
    }
  }

  function handleSheetChange(name: string) {
    selectedSheetName = name
    const sheet = targetOptions?.sheets?.find(s => s.name === name)
    if (sheet?.usedRange) rangeRef = sheet.usedRange
  }

  async function handleFileSelected(event: Event) {
    const input = event.currentTarget as HTMLInputElement
    const file = input.files?.[0]
    if (!file) return
    importError = ''
    importResult = null
    importFilename = file.name
    if (!importTitle.trim()) {
      importTitle = file.name.replace(/\.(canvas|json)$/i, '') || 'Imported canvas'
    }
    try {
      importRaw = await file.text()
    } catch (cause) {
      importError = errorMessage(cause)
      importRaw = ''
    }
  }

  async function handleImportJSONCanvas() {
    if (!importRaw.trim() || importing) return
    importing = true
    importError = ''
    try {
      const title = importTitle.trim() || 'Imported canvas'
      const res = await importJSONCanvas(projectId, folderId ?? null, title, importRaw)
      importResult = res
      const hasNotes =
        res.warnings.length > 0 ||
        res.unresolvedPaths.length > 0 ||
        res.danglingEdges.length > 0
      if (!hasNotes) {
        onimported?.(res.document.id)
        onclose()
      }
    } catch (cause) {
      importError = errorMessage(cause)
    } finally {
      importing = false
    }
  }

  function openImportedBoard() {
    if (!importResult) return
    onimported?.(importResult.document.id)
    onclose()
  }

  const canConfirm = $derived(
    activeTab !== 'import' && (selectedDoc !== null || selectedMedia !== null),
  )
</script>

<Modal
  title={mode === 'relink' ? 'Relink canvas card' : 'Insert onto canvas'}
  size="wide"
  flush
  onclose={onclose}
>
  <div class="insert-layout" dir="ltr">
    <div class="tab-bar" role="tablist" aria-label="Insert category">
      <button
        type="button"
        role="tab"
        class="tab-btn"
        aria-selected={activeTab === 'document'}
        onclick={() => switchTab('document')}
      >
        <FileText size={14} strokeWidth={1.75} />
        <span>Documents</span>
      </button>
      <button
        type="button"
        role="tab"
        class="tab-btn"
        aria-selected={activeTab === 'presentation'}
        onclick={() => switchTab('presentation')}
      >
        <Presentation size={14} strokeWidth={1.75} />
        <span>Presentations</span>
      </button>
      <button
        type="button"
        role="tab"
        class="tab-btn"
        aria-selected={activeTab === 'spreadsheet'}
        onclick={() => switchTab('spreadsheet')}
      >
        <Table2 size={14} strokeWidth={1.75} />
        <span>Spreadsheets</span>
      </button>
      <button
        type="button"
        role="tab"
        class="tab-btn"
        aria-selected={activeTab === 'media'}
        onclick={() => switchTab('media')}
      >
        <ImageIcon size={14} strokeWidth={1.75} />
        <span>Vault Media</span>
      </button>
      {#if mode === 'insert'}
        <button
          type="button"
          role="tab"
          class="tab-btn import-tab"
          aria-selected={activeTab === 'import'}
          onclick={() => switchTab('import')}
        >
          <Upload size={14} strokeWidth={1.75} />
          <span>Import .canvas</span>
        </button>
      {/if}
    </div>

    {#if activeTab === 'import'}
      <div class="import-pane">
        <p class="import-desc">
          Import a JSON Canvas 1.0 (<code>.canvas</code>) file into this vault as a new native Edzet Canvas board.
        </p>

        <div class="import-fields">
          <label class="field-label">
            <span>Board title</span>
            <input
              type="text"
              placeholder="Imported board title"
              bind:value={importTitle}
              dir="auto"
            />
          </label>

          <div class="file-picker-row">
            <input
              bind:this={fileInputEl}
              type="file"
              accept=".canvas,.json"
              class="hidden-file-input"
              onchange={handleFileSelected}
            />
            <button
              type="button"
              class="secondary"
              onclick={() => fileInputEl?.click()}
            >
              <Upload size={14} strokeWidth={1.75} />
              <span>{importFilename ? 'Choose another file' : 'Choose .canvas file'}</span>
            </button>
            {#if importFilename}
              <span class="file-picked" data-selectable>{importFilename}</span>
            {/if}
          </div>
        </div>

        {#if importError}
          <div class="notice danger">
            <TriangleExclamationPoint size={15} strokeWidth={1.75} />
            <span>{importError}</span>
          </div>
        {/if}

        {#if importResult}
          <div class="import-report">
            <div class="notice success">
              <Check size={15} strokeWidth={1.75} />
              <span>Created board "{importResult.document.title}" with {importResult.warnings.length + importResult.unresolvedPaths.length + importResult.danglingEdges.length} import notes.</span>
            </div>

            {#if importResult.warnings.length > 0}
              <div class="report-group">
                <strong>Warnings</strong>
                <ul>
                  {#each importResult.warnings as w}
                    <li>{w}</li>
                  {/each}
                </ul>
              </div>
            {/if}

            {#if importResult.unresolvedPaths.length > 0}
              <div class="report-group">
                <strong>Unresolved file links ({importResult.unresolvedPaths.length})</strong>
                <ul>
                  {#each importResult.unresolvedPaths as p}
                    <li><code data-selectable>{p}</code></li>
                  {/each}
                </ul>
              </div>
            {/if}

            {#if importResult.danglingEdges.length > 0}
              <div class="report-group">
                <strong>Dangling connectors ({importResult.danglingEdges.length})</strong>
                <ul>
                  {#each importResult.danglingEdges as edge}
                    <li>{edge}</li>
                  {/each}
                </ul>
              </div>
            {/if}
          </div>
        {/if}
      </div>
    {:else}
      <div class="picker-body">
        <div class="picker-left">
          <div class="search-bar">
            <Search size={14} strokeWidth={1.75} class="search-icon" />
            <input
              type="search"
              class="search-field"
              placeholder={activeTab === 'media' ? 'Search vault media…' : 'Search vault files…'}
              bind:value={search}
            />
          </div>

          <div class="picker-scroll">
            {#if activeTab === 'media'}
              {#if loadingMedia}
                <div class="empty-msg">
                  <Loader size={16} strokeWidth={1.75} class="spin" />
                  <span>Loading vault media…</span>
                </div>
              {:else if mediaError}
                <div class="empty-msg error">{mediaError}</div>
              {:else if filteredMedia.length === 0}
                <div class="empty-msg">No media files found in vault assets.</div>
              {:else}
                <div class="media-grid">
                  {#each filteredMedia as item (item.path)}
                    {@const mKind = detectMediaKind(item.name) ?? 'image'}
                    {@const isSel = selectedMediaPath === item.path}
                    <button
                      type="button"
                      class="media-card-btn"
                      class:selected={isSel}
                      onclick={() => selectMedia(item)}
                      ondblclick={() => { selectMedia(item); handleConfirmInsert() }}
                    >
                      <span class="media-card-inner">
                        <span class="media-thumb">
                          {#if mKind === 'image'}
                            <img
                              src={`/edzet-media/${encodeMediaPath(item.path)}`}
                              alt={item.name}
                              loading="lazy"
                              draggable="false"
                            />
                          {:else if mKind === 'audio'}
                            <AudioLines size={24} strokeWidth={1.5} />
                          {:else}
                            <Film size={24} strokeWidth={1.5} />
                          {/if}
                        </span>
                        <span class="media-name" dir="auto">{item.name}</span>
                      </span>
                    </button>
                  {/each}
                </div>
              {/if}
            {:else if filteredDocs.length === 0}
              <div class="empty-msg">No matching files in this project.</div>
            {:else}
              <ul class="doc-list">
                {#each filteredDocs as doc (doc.id)}
                  {@const isSel = selectedDocId === doc.id}
                  <li class="doc-item">
                    <button
                      type="button"
                      class="doc-row"
                      class:selected={isSel}
                      onclick={() => void selectDocument(doc)}
                      ondblclick={() => { void selectDocument(doc).then(handleConfirmInsert) }}
                    >
                      <span class="doc-icon" aria-hidden="true">
                        {#if doc.kind === DocumentKind.DocumentPresentation}
                          <Presentation size={15} strokeWidth={1.75} />
                        {:else if doc.kind === DocumentKind.DocumentSpreadsheet}
                          <Table2 size={15} strokeWidth={1.75} />
                        {:else}
                          <FileText size={15} strokeWidth={1.75} />
                        {/if}
                      </span>
                      <span
                        class="doc-title"
                        dir="auto"
                        lang={isThaanaText(doc.title || '') ? 'dv' : undefined}
                      >
                        {doc.title || 'Untitled'}
                      </span>
                    </button>
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        </div>

        <div class="picker-right">
          {#if selectedDoc}
            <div class="target-header">
              <strong dir="auto" lang={isThaanaText(selectedDoc.title || '') ? 'dv' : undefined}>
                {selectedDoc.title || 'Untitled'}
              </strong>
              <span class="target-hint">Optional initial target</span>
            </div>

            {#if loadingTargets}
              <div class="empty-msg">
                <Loader size={15} strokeWidth={1.75} class="spin" />
                <span>Loading targets…</span>
              </div>
            {:else if selectedDoc.kind === DocumentKind.DocumentPresentation}
              <div class="target-options">
                <label class="target-radio">
                  <input
                    type="radio"
                    name="slide-target"
                    checked={targetMode === 'default'}
                    onchange={() => { targetMode = 'default'; selectedSlideId = '' }}
                  />
                  <span>Cover slide</span>
                </label>
                {#if targetOptions?.slides && targetOptions.slides.length > 0}
                  <div class="target-list-scroll">
                    <ul class="target-list">
                      {#each targetOptions.slides as slide (slide.id)}
                        <li class="target-list-row">
                          <label class="target-radio">
                            <input
                              type="radio"
                              name="slide-target"
                              checked={targetMode === 'slide' && selectedSlideId === slide.id}
                              onchange={() => { targetMode = 'slide'; selectedSlideId = slide.id }}
                            />
                            <span dir="auto">
                              Slide {slide.index + 1}{slide.title ? ` — ${slide.title}` : ''}
                            </span>
                          </label>
                        </li>
                      {/each}
                    </ul>
                  </div>
                {/if}
              </div>
            {:else if selectedDoc.kind === DocumentKind.DocumentSpreadsheet}
              <div class="target-options">
                {#if targetOptions?.sheets && targetOptions.sheets.length > 0}
                  <label class="field-label">
                    <span>Sheet tab</span>
                    <select
                      value={selectedSheetName}
                      onchange={(e) => handleSheetChange(e.currentTarget.value)}
                    >
                      {#each targetOptions.sheets as sheet (sheet.name)}
                        <option value={sheet.name}>{sheet.name}</option>
                      {/each}
                    </select>
                  </label>
                  <label class="field-label">
                    <span>Range (e.g. B3:D6)</span>
                    <input
                      type="text"
                      placeholder="A1:E10"
                      bind:value={rangeRef}
                    />
                  </label>
                {:else}
                  <p class="muted-note">Links to the default sheet preview.</p>
                {/if}
              </div>
            {:else}
              <div class="target-options">
                <label class="target-radio">
                  <input
                    type="radio"
                    name="doc-target"
                    checked={targetMode === 'default'}
                    onchange={() => { targetMode = 'default'; selectedHeadingSlug = '' }}
                  />
                  <span>Document start</span>
                </label>
                {#if targetOptions?.headings && targetOptions.headings.length > 0}
                  <div class="target-list-scroll">
                    <ul class="target-list">
                      {#each targetOptions.headings as heading (heading.slug + ':' + heading.line)}
                        <li class="target-list-row">
                          <label class="target-radio">
                            <input
                              type="radio"
                              name="doc-target"
                              checked={targetMode === 'heading' && selectedHeadingSlug === heading.slug}
                              onchange={() => { targetMode = 'heading'; selectedHeadingSlug = heading.slug }}
                            />
                            <span dir="auto" lang={isThaanaText(heading.text) ? 'dv' : undefined}>
                              {heading.text}
                            </span>
                          </label>
                        </li>
                      {/each}
                    </ul>
                  </div>
                {/if}
              </div>
            {/if}
          {:else if selectedMedia}
            <div class="target-header">
              <strong dir="auto">{selectedMedia.name}</strong>
              <span class="target-hint">Vault media card</span>
            </div>
            <p class="muted-note">
              Placed as a local vault media card referencing <code>{selectedMedia.path}</code>. Audio and video never autoplay on the canvas.
            </p>
          {:else}
            <div class="empty-msg">
              Select a file on the left to choose a linked card target.
            </div>
          {/if}
        </div>
      </div>
    {/if}
  </div>

  {#snippet footer()}
    {#if activeTab === 'import'}
      <button type="button" class="secondary" onclick={onclose} disabled={importing}>Cancel</button>
      {#if importResult}
        <button type="button" class="primary" onclick={openImportedBoard}>Open imported board</button>
      {:else}
        <button
          type="button"
          class="primary"
          onclick={handleImportJSONCanvas}
          disabled={!importRaw.trim() || importing}
        >
          {#if importing}
            <Loader size={14} strokeWidth={1.75} class="spin" />
            <span>Importing…</span>
          {:else}
            <Upload size={14} strokeWidth={1.75} />
            <span>Import .canvas</span>
          {/if}
        </button>
      {/if}
    {:else}
      <button type="button" class="secondary" onclick={onclose}>Cancel</button>
      <button
        type="button"
        class="primary"
        onclick={handleConfirmInsert}
        disabled={!canConfirm}
      >
        {mode === 'relink' ? 'Relink card' : 'Place on canvas'}
      </button>
    {/if}
  {/snippet}
</Modal>

<style>
  .insert-layout {
    flex: 1 1 auto;
    min-block-size: 0;
    inline-size: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .tab-bar {
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 8px 14px;
    border-block-end: 1px solid var(--line);
    background: var(--chrome);
    overflow-x: auto;
  }

  .tab-btn {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    min-block-size: 30px;
    padding: 4px 10px;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-13);
    font-weight: 500;
    white-space: nowrap;
  }

  .tab-btn:hover {
    background: var(--hover);
    color: var(--ink);
  }

  .tab-btn[aria-selected="true"] {
    background: var(--selection);
    color: var(--accent);
  }

  .import-tab {
    margin-inline-start: auto;
  }

  .picker-body {
    flex: 1 1 auto;
    min-block-size: 0;
    display: grid;
    grid-template-columns: minmax(0, 1.35fr) minmax(220px, 1fr);
    overflow: hidden;
  }

  .picker-left {
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    border-inline-end: 1px solid var(--line);
  }

  .search-bar {
    flex: none;
    position: relative;
    display: flex;
    align-items: center;
    padding: 10px 12px;
    border-block-end: 1px solid var(--line);
  }

  .search-bar :global(.search-icon) {
    position: absolute;
    inset-inline-start: 22px;
    color: var(--quiet);
    pointer-events: none;
  }

  .search-field {
    inline-size: 100%;
    padding: 6px 10px 6px 30px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    font-size: var(--fs-13);
  }

  .picker-scroll {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    padding: 8px;
  }

  .doc-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .doc-item {
    flex: none;
  }

  .doc-row {
    inline-size: 100%;
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 8px;
    min-block-size: 34px;
    padding: 6px 10px;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    text-align: start;
    white-space: nowrap;
  }

  .doc-row:hover {
    background: var(--hover);
  }

  .doc-row.selected {
    background: var(--selection);
    color: var(--accent);
  }

  .doc-icon {
    flex: none;
    display: inline-flex;
    color: var(--muted);
  }

  .doc-row.selected .doc-icon {
    color: var(--accent);
  }

  .doc-title {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  /* WKWebView rule: grid sits inside .picker-scroll, never max-block-size + overflow-y directly on grid */
  .media-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(112px, 1fr));
    gap: 8px;
    align-content: start;
    grid-auto-rows: max-content;
  }

  /* WKWebView rule: display: block on <button>, inner flex <span>, explicit block-size on thumb, no overflow: hidden on button */
  .media-card-btn {
    display: block;
    inline-size: 100%;
    min-block-size: 0;
    padding: 6px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--ink);
    text-align: start;
    white-space: normal;
  }

  .media-card-btn:hover {
    border-color: var(--field-line);
    background: var(--hover);
  }

  .media-card-btn.selected {
    border-color: var(--accent-solid);
    background: var(--selection);
  }

  .media-card-inner {
    display: flex;
    flex-direction: column;
    gap: 6px;
    inline-size: 100%;
  }

  .media-thumb {
    display: flex;
    align-items: center;
    justify-content: center;
    inline-size: 100%;
    block-size: 74px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    overflow: hidden;
  }

  .media-thumb img {
    inline-size: 100%;
    block-size: 100%;
    object-fit: cover;
  }

  .media-name {
    font-size: var(--fs-11);
    line-height: 1.3;
    word-break: break-word;
    color: var(--ink);
  }

  .picker-right {
    display: flex;
    flex-direction: column;
    gap: 12px;
    min-block-size: 0;
    padding: 14px;
    background: var(--chrome);
    overflow-y: auto;
  }

  .target-header {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .target-header strong {
    font-size: var(--fs-13);
    color: var(--ink);
  }

  .target-hint {
    font-size: var(--fs-11);
    color: var(--quiet);
  }

  .target-options {
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-block-size: 0;
    flex: 1 1 auto;
  }

  .target-list-scroll {
    flex: 1 1 auto;
    min-block-size: 0;
    max-block-size: 240px;
    overflow-y: auto;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    padding: 4px;
  }

  .target-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .target-list-row {
    flex: none;
    padding: 4px 6px;
    border-radius: var(--r-chip);
  }

  .target-list-row:hover {
    background: var(--hover);
  }

  .target-radio {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: var(--fs-12);
    color: var(--ink);
    cursor: pointer;
  }

  .field-label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--fs-12);
    color: var(--muted);
  }

  .field-label input,
  .field-label select {
    inline-size: 100%;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--ink);
  }

  .muted-note {
    margin: 0;
    font-size: var(--fs-12);
    color: var(--muted);
    line-height: 1.5;
  }

  .empty-msg {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    padding: 32px 16px;
    font-size: var(--fs-13);
    color: var(--quiet);
    text-align: center;
  }

  .import-pane {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    padding: 18px 20px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .import-desc {
    margin: 0;
    font-size: var(--fs-13);
    color: var(--muted);
  }

  .import-fields {
    display: flex;
    flex-direction: column;
    gap: 12px;
    max-inline-size: 460px;
  }

  .file-picker-row {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }

  .hidden-file-input {
    display: none;
  }

  .file-picked {
    font-size: var(--fs-12);
    color: var(--ink);
    font-family: var(--mono-font);
  }

  .notice {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    font-size: var(--fs-13);
  }

  .notice.danger {
    background: var(--danger-tint);
    color: var(--danger);
  }

  .notice.success {
    background: var(--success-tint);
    color: var(--ink);
  }

  .import-report {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .report-group {
    font-size: var(--fs-12);
    color: var(--muted);
  }

  .report-group strong {
    color: var(--ink);
  }

  .report-group ul {
    margin: 4px 0 0;
    padding-inline-start: 18px;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  :global(.spin) {
    animation: canvas-spin 1s linear infinite;
  }

  @keyframes canvas-spin {
    to { transform: rotate(360deg); }
  }
</style>
