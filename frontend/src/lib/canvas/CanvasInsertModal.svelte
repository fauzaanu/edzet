<script lang="ts">
  import { Button, Checkbox, FileInput, Input, Radio, SegmentedControl, Select } from '../ui'
  import { onDestroy, untrack } from 'svelte'
  import {
    AudioLines,
    PenTool,
    Check,
    FileText,
    Film,
    Globe,
    Image as ImageIcon,
    Link2,
    Loader,
    Presentation,
    Search,
    Table2,
    TriangleExclamationPoint,
    Upload,
  } from '@lucide/svelte'
  import * as WorkspaceService from '../../../bindings/edzet/internal/desktop/workspaceservice'
  import type { BrowserTab } from '../api/browser'
  import { errorMessage } from '../api/errors'
  import { listMedia } from '../api/presentations'
  import { DocumentKind, type Document, type MediaItem } from '../api/workspace'
  import Modal from '../components/Modal.svelte'
  import { encodeMediaPath, mediaKind as detectMediaKind } from '../media'
  import { browserStore } from '../stores/browser.svelte'
  import { studio } from '../stores/workspace.svelte'
  import {
    importJSONCanvas,
    listCardTargets,
    type CardTargetOptions,
    type JSONCanvasImportData,
  } from './api'
  import { normalizeSafeCardUrl } from './codec'
  import { isThaanaText } from './geometry'
  import type { CardTarget } from './types'

  export type InsertTab = 'design' | 'document' | 'presentation' | 'spreadsheet' | 'browser' | 'media' | 'import'

  export interface InsertCardPayload {
    cardKind: 'design' | 'document' | 'presentation' | 'spreadsheet' | 'media' | 'url' | 'browser'
    docId?: string
    asset?: string
    url?: string
    description?: string
    title: string
    target?: CardTarget
  }

  interface Props {
    projectId: string
    folderId?: string | null
    currentDocumentId?: string
    mode?: 'insert' | 'relink'
    initialTab?: InsertTab
    onclose: () => void
    oninsert: (item: InsertCardPayload) => void
    oninsertmany?: (items: InsertCardPayload[]) => void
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
    oninsertmany,
    onimported,
  }: Props = $props()

  let activeTab = $state<InsertTab>('document')
  let search = $state('')
  let mediaItems = $state<MediaItem[]>([])
  let loadingMedia = $state(false)
  let mediaAttempted = $state(false)
  let mediaError = $state('')
  let uploadingMedia = $state(false)
  let mediaUploadEl = $state<HTMLInputElement>()

  // Modal lifecycle and async selection guards
  let closed = false
  let disposed = false
  let selectRequestId = 0
  let fileRequestId = 0
  let mediaRequestId = 0

  function invalidateSelection() {
    selectRequestId++
    capturingTab = false
    loadingTargets = false
  }

  onDestroy(() => {
    closed = true
    disposed = true
    selectRequestId++
  })

  function closeModal() {
    if (closed) return
    closed = true
    selectRequestId++
    onclose()
  }

  // Selected document / media / browser tab before confirming insert
  let selectedDocId = $state<string | null>(null)
  let selectedMediaPath = $state<string | null>(null)
  let browserSubMode = $state<'tabs' | 'trails' | 'url'>('tabs')
  let selectedBrowserTabId = $state<string | null>(null)
  let selectedTrailNodeId = $state('')
  let selectedAnnotationId = $state('')
  let manualUrl = $state('')
  let manualTitle = $state('')
  let manualDesc = $state('')
  let capturingTab = $state(false)

  // Target options for selected document
  let targetOptions = $state<CardTargetOptions | null>(null)
  let loadingTargets = $state(false)
  let targetMode = $state<'default' | 'slide' | 'heading'>('default')
  let selectedSlideIds = $state<string[]>([])
  let selectedHeadingSlug = $state('')
  let sheetInsertMode = $state<'range' | 'chart'>('range')
  let selectedSheetName = $state('')
  let rangeRef = $state('')
  let selectedChartId = $state('')

  // JSON Canvas import state
  let importTitle = $state('')
  let importFilename = $state('')
  let importRaw = $state('')
  let importing = $state(false)
  let importError = $state('')
  let importResult = $state<JSONCanvasImportData | null>(null)
  let fileInputEl = $state<HTMLInputElement>()

  $effect(() => {
    activeTab = mode === 'relink' && initialTab === 'import' ? 'document' : initialTab
    if (initialTab === 'browser' && browserStore.tabs.length === 0) {
      const hasTrailFiles = studio.documents.some(d => d.kind === DocumentKind.DocumentBrowser)
      browserSubMode = hasTrailFiles ? 'trails' : 'url'
    }
  })

  function isPlainDocument(doc: Document): boolean {
    return (
      doc.kind !== DocumentKind.DocumentPresentation &&
      doc.kind !== DocumentKind.DocumentSpreadsheet &&
      doc.kind !== DocumentKind.DocumentCanvas &&
      doc.kind !== DocumentKind.DocumentDesign &&
      doc.kind !== DocumentKind.DocumentBrowser
    )
  }

  const filteredDocs = $derived.by(() => {
    const q = search.trim().toLowerCase()
    return studio.documents.filter(doc => {
      if (doc.id === currentDocumentId) return false
      if (doc.kind === DocumentKind.DocumentCanvas) return false
      if (activeTab === 'design' && doc.kind !== DocumentKind.DocumentDesign) return false
      if (activeTab === 'document' && !isPlainDocument(doc)) return false
      if (activeTab === 'presentation' && doc.kind !== DocumentKind.DocumentPresentation) return false
      if (activeTab === 'spreadsheet' && doc.kind !== DocumentKind.DocumentSpreadsheet) return false
      if (activeTab === 'browser' && doc.kind !== DocumentKind.DocumentBrowser) return false
      if (q && !(doc.title || '').toLowerCase().includes(q)) return false
      return true
    })
  })

  const filteredTabs = $derived.by(() => {
    const q = search.trim().toLowerCase()
    return browserStore.tabs.filter(tab => {
      if (!q) return true
      return (
        (tab.title || '').toLowerCase().includes(q) ||
        (tab.url || '').toLowerCase().includes(q)
      )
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

  const selectedBrowserTab = $derived<BrowserTab | null>(
    selectedBrowserTabId ? browserStore.tabs.find(t => t.id === selectedBrowserTabId) ?? null : null,
  )

  async function ensureMediaLoaded(force = false) {
    if ((!force && (loadingMedia || mediaAttempted)) || closed || disposed) return
    const requestId = ++mediaRequestId
    loadingMedia = true
    mediaAttempted = true
    mediaError = ''
    try {
      const items = await listMedia()
      if (closed || disposed || requestId !== mediaRequestId) return
      mediaItems = items
    } catch (cause) {
      if (closed || disposed || requestId !== mediaRequestId) return
      mediaError = errorMessage(cause)
    } finally {
      if (!closed && !disposed && requestId === mediaRequestId) loadingMedia = false
    }
  }

  $effect(() => {
    if (activeTab === 'media' && !mediaAttempted && !loadingMedia) {
      untrack(() => void ensureMediaLoaded())
    }
  })

  async function selectDocument(doc: Document): Promise<boolean> {
    const reqId = ++selectRequestId
    selectedDocId = doc.id
    selectedMediaPath = null
    selectedBrowserTabId = null
    targetOptions = null
    targetMode = 'default'
    selectedSlideIds = []
    selectedHeadingSlug = ''
    sheetInsertMode = 'range'
    selectedSheetName = ''
    rangeRef = ''
    selectedChartId = ''
    selectedTrailNodeId = ''
    selectedAnnotationId = ''
    if (doc.kind === DocumentKind.DocumentDesign) {
      loadingTargets = false
      return true
    }
    loadingTargets = true
    try {
      const opts = await listCardTargets(doc.id)
      if (closed || disposed || selectRequestId !== reqId || selectedDocId !== doc.id) return false
      targetOptions = opts
      if (opts.sheets && opts.sheets.length > 0) {
        selectedSheetName = opts.sheets[0].name
        rangeRef = opts.sheets[0].usedRange || 'A1:E10'
      }
      if (opts.charts && opts.charts.length > 0) {
        selectedChartId = opts.charts[0].id
      }
      return true
    } catch {
      if (closed || disposed || selectRequestId !== reqId || selectedDocId !== doc.id) return false
      targetOptions = null
      return true
    } finally {
      if (!disposed && selectRequestId === reqId && selectedDocId === doc.id) loadingTargets = false
    }
  }

  async function confirmDocumentInsert(doc: Document) {
    const isCurrent = await selectDocument(doc)
    if (!isCurrent || closed || disposed) return
    if (activeTab === 'media' || activeTab === 'import') return
    if (selectedDocId !== doc.id) return
    await handleConfirmInsert()
  }

  function selectMedia(item: MediaItem) {
    selectRequestId++
    selectedMediaPath = item.path
    selectedDocId = null
    selectedBrowserTabId = null
    targetOptions = null
    loadingTargets = false
  }

  function switchTab(tab: InsertTab) {
    invalidateSelection()
    fileRequestId++
    importing = false
    activeTab = tab
    selectedDocId = null
    selectedMediaPath = null
    selectedBrowserTabId = null
    targetOptions = null
    loadingTargets = false
    if (tab === 'browser') {
      if (browserStore.tabs.length > 0) browserSubMode = 'tabs'
      else if (studio.documents.some(d => d.kind === DocumentKind.DocumentBrowser)) browserSubMode = 'trails'
      else browserSubMode = 'url'
    }
  }

  function toggleSlideSelection(slideId: string) {
    if (mode === 'relink') {
      targetMode = 'slide'
      selectedSlideIds = [slideId]
      return
    }
    if (selectedSlideIds.includes(slideId)) {
      selectedSlideIds = selectedSlideIds.filter(id => id !== slideId)
      if (selectedSlideIds.length === 0) targetMode = 'default'
    } else {
      targetMode = 'slide'
      selectedSlideIds = [...selectedSlideIds, slideId]
    }
  }

  function selectAllSlides() {
    const all = (targetOptions?.slides ?? []).map(s => s.id)
    if (all.length === 0) return
    targetMode = 'slide'
    selectedSlideIds = all
  }

  function buildTargetForDoc(doc: Document): CardTarget | undefined {
    if (doc.kind === DocumentKind.DocumentDesign) return undefined
    if (doc.kind === DocumentKind.DocumentPresentation) {
      if (targetMode === 'slide' && selectedSlideIds.length > 0) {
        const sid = selectedSlideIds[0]
        const slide = targetOptions?.slides?.find(s => s.id === sid)
        return {
          mode: 'slide',
          slideId: sid,
          slideTitle: slide?.title || undefined,
        }
      }
      return { mode: 'cover' }
    }
    if (doc.kind === DocumentKind.DocumentSpreadsheet) {
      if (sheetInsertMode === 'chart' && selectedChartId) {
        const ch = targetOptions?.charts?.find(c => c.id === selectedChartId)
        return {
          mode: 'chart',
          sheetName: ch?.sheetName || selectedSheetName || undefined,
          chartId: selectedChartId,
          rangeRef: ch?.range || undefined,
        }
      }
      if (selectedSheetName) {
        return {
          mode: 'range',
          sheetName: selectedSheetName,
          rangeRef: rangeRef.trim() || undefined,
        }
      }
      return undefined
    }
    if (doc.kind === DocumentKind.DocumentBrowser) {
      const ann = targetOptions?.annotations?.find(a => a.id === selectedAnnotationId)
      const nodeId = selectedTrailNodeId || ann?.nodeId || ''
      return {
        browserDocId: doc.id,
        ...(nodeId ? { trailNodeId: nodeId } : {}),
        ...(ann ? {
          annotationId: ann.id,
          excerpt: ann.quote || ann.body || undefined,
          anchorColor: ann.color || undefined,
        } : {}),
      }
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

  function normalizeManualUrl(raw: string): string {
    return normalizeSafeCardUrl(raw)
  }

  async function handleConfirmInsert() {
    if (closed || disposed || capturingTab) return

    if (activeTab === 'browser') {
      if (browserSubMode === 'tabs' && selectedBrowserTab) {
        const tab = { ...selectedBrowserTab }
        const requestId = ++selectRequestId
        capturingTab = true
        try {
          const snapAsset = await browserStore.saveTabSnapshotToVault(tab.id)
          if (closed || disposed || requestId !== selectRequestId ||
              selectedBrowserTab?.id !== tab.id || selectedBrowserTab.url !== tab.url) return
          const tabUrl = tab.url || ''
          let fallbackTitle = tab.title || tabUrl || 'Browser tab'
          if (!tab.title && tabUrl) {
            try { fallbackTitle = new URL(tabUrl).host } catch { /* keep */ }
          }
          oninsert({
            cardKind: 'url',
            url: tabUrl,
            title: fallbackTitle,
            target: {
              ...(tab.documentId ? { browserDocId: tab.documentId } : {}),
              ...(tab.faviconUrl ? { faviconUrl: tab.faviconUrl } : {}),
              ...(snapAsset ? { snapshotAsset: snapAsset, capturedAt: new Date().toISOString() } : {}),
            },
          })
          closeModal()
        } finally {
          if (!disposed && requestId === selectRequestId) capturingTab = false
        }
        return
      }

      if (browserSubMode === 'url') {
        const cleanUrl = normalizeManualUrl(manualUrl)
        if (!cleanUrl) return
        let hostTitle = manualTitle.trim()
        if (!hostTitle) {
          try { hostTitle = new URL(cleanUrl).host || cleanUrl } catch { hostTitle = cleanUrl }
        }
        oninsert({
          cardKind: 'url',
          url: cleanUrl,
          title: hostTitle,
          description: manualDesc.trim() || undefined,
        })
        closeModal()
        return
      }
    }

    if (selectedDoc) {
      if (
        selectedDoc.kind === DocumentKind.DocumentPresentation &&
        mode === 'insert' &&
        targetMode === 'slide' &&
        selectedSlideIds.length > 1 &&
        oninsertmany
      ) {
        const slides = targetOptions?.slides ?? []
        const items: InsertCardPayload[] = selectedSlideIds.map(sid => {
          const slide = slides.find(s => s.id === sid)
          return {
            cardKind: 'presentation',
            docId: selectedDoc.id,
            title: slide?.title || selectedDoc.title || 'Untitled',
            target: {
              mode: 'slide',
              slideId: sid,
              slideTitle: slide?.title || undefined,
            },
          }
        })
        oninsertmany(items)
        closeModal()
        return
      }

      const cardKind: InsertCardPayload['cardKind'] =
        selectedDoc.kind === DocumentKind.DocumentDesign ? 'design' : selectedDoc.kind === DocumentKind.DocumentPresentation
          ? 'presentation'
          : selectedDoc.kind === DocumentKind.DocumentSpreadsheet
            ? 'spreadsheet'
            : selectedDoc.kind === DocumentKind.DocumentBrowser
              ? 'browser'
              : 'document'

      let cardUrl: string | undefined
      let cardTitle = selectedDoc.title || 'Untitled'
      if (cardKind === 'browser') {
        const node = targetOptions?.trailNodes?.find(n => n.id === selectedTrailNodeId)
          ?? targetOptions?.trailNodes?.find(n => n.active)
          ?? targetOptions?.trailNodes?.[0]
        if (node?.url) cardUrl = node.url
        if (selectedTrailNodeId && node?.title) cardTitle = node.title
      }

      oninsert({
        cardKind,
        docId: selectedDoc.id,
        url: cardUrl,
        title: cardTitle,
        target: buildTargetForDoc(selectedDoc),
      })
      closeModal()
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
      closeModal()
    }
  }

  function handleSheetChange(name: string) {
    selectedSheetName = name
    const sheet = targetOptions?.sheets?.find(s => s.name === name)
    if (sheet?.usedRange) rangeRef = sheet.usedRange
  }

  async function readBase64(file: File): Promise<string> {
    const buf = new Uint8Array(await file.arrayBuffer())
    let binary = ''
    for (let i = 0; i < buf.length; i += 0x8000) {
      binary += String.fromCharCode(...buf.subarray(i, i + 0x8000))
    }
    return btoa(binary)
  }

  async function handleMediaUpload(event: Event) {
    const input = event.currentTarget as HTMLInputElement
    const file = input.files?.[0]
    input.value = ''
    if (!file || uploadingMedia) return
    const requestId = ++selectRequestId
    uploadingMedia = true
    mediaError = ''
    try {
      const b64 = await readBase64(file)
      if (closed || disposed || requestId !== selectRequestId) return
      const importedPath = await WorkspaceService.ImportMediaBytes(file.name, b64)
      if (closed || disposed || requestId !== selectRequestId) return
      await ensureMediaLoaded(true)
      if (closed || disposed || requestId !== selectRequestId) return
      const match = mediaItems.find(m => m.path === importedPath || `assets/${m.name}` === importedPath)
      if (match) {
        selectMedia(match)
      }
    } catch (cause) {
      if (!closed && !disposed && requestId === selectRequestId) mediaError = errorMessage(cause)
    } finally {
      if (!disposed) uploadingMedia = false
    }
  }

  async function handleFileSelected(event: Event) {
    const input = event.currentTarget as HTMLInputElement
    const file = input.files?.[0]
    if (!file) return
    const requestId = ++fileRequestId
    const previousTitle = importFilename.replace(/\.(canvas|json)$/i, '')
    importRaw = ''
    importing = false
    importError = ''
    importResult = null
    importFilename = file.name
    if (!importTitle.trim() || importTitle === previousTitle) {
      importTitle = file.name.replace(/\.(canvas|json)$/i, '') || 'Imported canvas'
    }
    try {
      const raw = await file.text()
      if (closed || disposed || requestId !== fileRequestId) return
      importRaw = raw
    } catch (cause) {
      if (closed || disposed || requestId !== fileRequestId) return
      importError = errorMessage(cause)
      importRaw = ''
    }
  }

  async function handleImportJSONCanvas() {
    if (!importRaw.trim() || importing) return
    const requestId = ++fileRequestId
    importing = true
    importError = ''
    try {
      const title = importTitle.trim() || 'Imported canvas'
      const res = await importJSONCanvas(projectId, folderId ?? null, title, importRaw)
      if (closed || disposed || requestId !== fileRequestId) return
      importResult = res
      const hasNotes =
        res.warnings.length > 0 ||
        res.unresolvedPaths.length > 0 ||
        res.danglingEdges.length > 0
      if (!hasNotes) {
        onimported?.(res.document.id)
        closeModal()
      }
    } catch (cause) {
      if (!closed && !disposed && requestId === fileRequestId) importError = errorMessage(cause)
    } finally {
      if (!closed && !disposed && requestId === fileRequestId) importing = false
    }
  }

  function openImportedBoard() {
    if (!importResult) return
    onimported?.(importResult.document.id)
    closeModal()
  }

  const normalizedManualUrl = $derived(manualUrl.trim() ? normalizeManualUrl(manualUrl) : '')
  const manualUrlInvalid = $derived(manualUrl.trim().length > 0 && normalizedManualUrl.length === 0)

  const canConfirm = $derived.by(() => {
    if (activeTab === 'import' || capturingTab) return false
    if (activeTab === 'browser') {
      if (browserSubMode === 'tabs') return selectedBrowserTab !== null
      if (browserSubMode === 'url') return normalizedManualUrl.length > 0
      return selectedDoc !== null
    }
    return selectedDoc !== null || selectedMedia !== null
  })

  const confirmLabel = $derived.by(() => {
    if (capturingTab) return 'Capturing…'
    if (mode === 'relink') return 'Relink card'
    if (
      selectedDoc?.kind === DocumentKind.DocumentPresentation &&
      targetMode === 'slide' &&
      selectedSlideIds.length > 1
    ) {
      return `Place ${selectedSlideIds.length} slides`
    }
    return 'Place on canvas'
  })
</script>

<Modal
  title={mode === 'relink' ? 'Relink canvas card' : 'Insert onto canvas'}
  size="wide"
  flush
  onclose={closeModal}
>
  <div class="insert-layout" dir="ltr">
    <div class="tab-bar" role="tablist" aria-label="Insert category">
      <Button
        variant="plain" class="tab-btn"
        role="tab"
        aria-selected={activeTab === 'document'}
        onclick={() => switchTab('document')}
      >
        <FileText size={14} strokeWidth={1.75} />
        <span>Documents</span>
      </Button>
      <Button variant="plain" class="tab-btn" role="tab" aria-selected={activeTab === 'design'} onclick={() => switchTab('design')}>
        <PenTool size={14} strokeWidth={1.75}/><span>Designs</span>
      </Button>
      <Button
        variant="plain" class="tab-btn"
        role="tab"
        aria-selected={activeTab === 'presentation'}
        onclick={() => switchTab('presentation')}
      >
        <Presentation size={14} strokeWidth={1.75} />
        <span>Presentations</span>
      </Button>
      <Button
        variant="plain" class="tab-btn"
        role="tab"
        aria-selected={activeTab === 'spreadsheet'}
        onclick={() => switchTab('spreadsheet')}
      >
        <Table2 size={14} strokeWidth={1.75} />
        <span>Spreadsheets</span>
      </Button>
      <Button
        variant="plain" class="tab-btn"
        role="tab"
        aria-selected={activeTab === 'browser'}
        onclick={() => switchTab('browser')}
      >
        <Globe size={14} strokeWidth={1.75} />
        <span>Browser / Web</span>
      </Button>
      <Button
        variant="plain" class="tab-btn"
        role="tab"
        aria-selected={activeTab === 'media'}
        onclick={() => switchTab('media')}
      >
        <ImageIcon size={14} strokeWidth={1.75} />
        <span>Vault Media</span>
      </Button>
      {#if mode === 'insert'}
        <Button
          variant="plain" class="tab-btn import-tab"
          role="tab"
          aria-selected={activeTab === 'import'}
          onclick={() => switchTab('import')}
        >
          <Upload size={14} strokeWidth={1.75} />
          <span>Import .canvas</span>
        </Button>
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
            <Input
              type="text"
              placeholder="Imported board title"
              bind:value={importTitle}
              dir="auto"
            />
          </label>

          <div class="file-picker-row">
            <FileInput
              bind:ref={fileInputEl}
              class="hidden-file-input"
              accept=".canvas,.json"
              onchange={handleFileSelected}
            />
            <Button
              onclick={() => fileInputEl?.click()}
            >
              <Upload size={14} strokeWidth={1.75} />
              <span>{importFilename ? 'Choose another file' : 'Choose .canvas file'}</span>
            </Button>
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
    {:else if activeTab === 'browser'}
      <div class="browser-pane">
        <div class="browser-subtabs" role="tablist" aria-label="Browser source">
          <Button
            variant="plain" class="subtab-btn"
            role="tab"
            aria-selected={browserSubMode === 'tabs'}
            onclick={() => { invalidateSelection(); browserSubMode = 'tabs'; selectedDocId = null }}
          >
            <span>Open Tabs ({browserStore.tabs.length})</span>
          </Button>
          <Button
            variant="plain" class="subtab-btn"
            role="tab"
            aria-selected={browserSubMode === 'trails'}
            onclick={() => { invalidateSelection(); browserSubMode = 'trails'; selectedBrowserTabId = null }}
          >
            <span>Browser Trails ({filteredDocs.length})</span>
          </Button>
          <Button
            variant="plain" class="subtab-btn"
            role="tab"
            aria-selected={browserSubMode === 'url'}
            onclick={() => { invalidateSelection(); browserSubMode = 'url'; selectedDocId = null; selectedBrowserTabId = null }}
          >
            <span>Web URL</span>
          </Button>
        </div>

        {#if browserSubMode === 'url'}
          <div class="url-form-pane">
            <label class="field-label">
              <span>Web URL</span>
              <Input
                type="url"
                placeholder="https://example.com/article"
                aria-invalid={manualUrlInvalid}
                bind:value={manualUrl}
                onkeydown={(e) => { if (e.key === 'Enter' && normalizedManualUrl) void handleConfirmInsert() }}
              />
              {#if manualUrlInvalid}
                <span class="field-error" role="alert">Enter a valid http:// or https:// URL.</span>
              {/if}
            </label>
            <label class="field-label">
              <span>Title (optional)</span>
              <Input
                type="text"
                dir="auto"
                placeholder="Card title"
                bind:value={manualTitle}
              />
            </label>
            <label class="field-label">
              <span>Description or note (optional)</span>
              <Input
                type="text"
                dir="auto"
                placeholder="Short summary or excerpt"
                bind:value={manualDesc}
              />
            </label>
            <p class="muted-note">
              Links placed on the canvas stay strictly inert and are never fetched automatically. Open them in the Browser pane whenever you choose.
            </p>
          </div>
        {:else}
          <div class="picker-body">
            <div class="picker-left">
              <div class="search-bar">
                <Search size={14} strokeWidth={1.75} class="search-icon" />
                <Input
                  type="search"
                  class="search-field"
                  placeholder={browserSubMode === 'tabs' ? 'Filter open tabs…' : 'Search browser trails…'}
                  bind:value={search}
                />
              </div>
              <div class="picker-scroll">
                {#if browserSubMode === 'tabs'}
                  {#if filteredTabs.length === 0}
                    <div class="empty-msg">No open browser tabs right now.</div>
                  {:else}
                    <ul class="doc-list">
                      {#each filteredTabs as tab (tab.id)}
                        <li class="doc-item">
                          <Button
                            variant="plain" class={['doc-row', { selected: selectedBrowserTabId === tab.id }]}
                            onclick={() => { invalidateSelection(); selectedBrowserTabId = tab.id }}
                            ondblclick={() => { invalidateSelection(); selectedBrowserTabId = tab.id; void handleConfirmInsert() }}
                          >
                            <span class="doc-icon" aria-hidden="true">
                              {#if tab.faviconUrl}
                                <img class="row-favicon" src={tab.faviconUrl} alt="" width="14" height="14" />
                              {:else}
                                <Globe size={15} strokeWidth={1.75} />
                              {/if}
                            </span>
                            <span class="doc-title" dir="auto">
                              {tab.title || tab.url || 'Untitled tab'}
                            </span>
                          </Button>
                        </li>
                      {/each}
                    </ul>
                  {/if}
                {:else if filteredDocs.length === 0}
                  <div class="empty-msg">No Browser Trail files in this project.</div>
                {:else}
                  <ul class="doc-list">
                    {#each filteredDocs as doc (doc.id)}
                      <li class="doc-item">
                        <Button
                          variant="plain" class={['doc-row', { selected: selectedDocId === doc.id }]}
                          onclick={() => void selectDocument(doc)}
                          ondblclick={() => void confirmDocumentInsert(doc)}
                        >
                          <span class="doc-icon" aria-hidden="true">
                            <Globe size={15} strokeWidth={1.75} />
                          </span>
                          <span
                            class="doc-title"
                            dir="auto"
                            lang={isThaanaText(doc.title || '') ? 'dv' : undefined}
                          >
                            {doc.title || 'Untitled'}
                          </span>
                        </Button>
                      </li>
                    {/each}
                  </ul>
                {/if}
              </div>
            </div>

            <div class="picker-right">
              {#if browserSubMode === 'tabs' && selectedBrowserTab}
                <div class="target-header">
                  <strong dir="auto">{selectedBrowserTab.title || 'Open tab'}</strong>
                  <span class="target-hint" data-selectable>{selectedBrowserTab.url}</span>
                </div>
                <p class="muted-note">
                  Captures a local JPEG snapshot into vault <code>assets/</code> when the browser view is ready, and links the card back to this tab.
                </p>
              {:else if browserSubMode === 'trails' && selectedDoc}
                <div class="target-header">
                  <strong dir="auto">{selectedDoc.title || 'Browser trail'}</strong>
                  <span class="target-hint">Optional page or annotation target</span>
                </div>
                {#if loadingTargets}
                  <div class="empty-msg">
                    <Loader size={15} strokeWidth={1.75} class="spin" />
                    <span>Loading trail…</span>
                  </div>
                {:else}
                  <div class="target-options">
                    <label class="target-radio">
                      <Radio
                        name="trail-target"
                        checked={!selectedTrailNodeId && !selectedAnnotationId}
                        onchange={() => { selectedTrailNodeId = ''; selectedAnnotationId = '' }}
                      />
                      <span>Whole trail (active page)</span>
                    </label>
                    {#if targetOptions?.trailNodes && targetOptions.trailNodes.length > 0}
                      <div class="target-list-scroll">
                        <ul class="target-list">
                          {#each targetOptions.trailNodes as node (node.id)}
                            <li class="target-list-row">
                              <label class="target-radio">
                                <Radio
                                  name="trail-target"
                                  checked={selectedTrailNodeId === node.id && !selectedAnnotationId}
                                  onchange={() => { selectedTrailNodeId = node.id; selectedAnnotationId = '' }}
                                />
                                <span dir="auto">{node.title || node.url}</span>
                              </label>
                            </li>
                          {/each}
                        </ul>
                      </div>
                    {/if}
                    {#if targetOptions?.annotations && targetOptions.annotations.length > 0}
                      <div class="target-hint">Annotations ({targetOptions.annotations.length})</div>
                      <div class="target-list-scroll">
                        <ul class="target-list">
                          {#each targetOptions.annotations as ann (ann.id)}
                            <li class="target-list-row">
                              <label class="target-radio">
                                <Radio
                                  name="trail-target"
                                  checked={selectedAnnotationId === ann.id}
                                  onchange={() => { selectedAnnotationId = ann.id; selectedTrailNodeId = ann.nodeId }}
                                />
                                <span dir="auto">{ann.quote || ann.body || 'Annotation'}</span>
                              </label>
                            </li>
                          {/each}
                        </ul>
                      </div>
                    {/if}
                  </div>
                {/if}
              {:else}
                <div class="empty-msg">
                  {browserSubMode === 'tabs'
                    ? 'Select an open browser tab to capture and link onto the canvas.'
                    : 'Select a Browser Trail file to link its pages or annotations.'}
                </div>
              {/if}
            </div>
          </div>
        {/if}
      </div>
    {:else}
      <div class="picker-body">
        <div class="picker-left">
          <div class="search-bar">
            <Search size={14} strokeWidth={1.75} class="search-icon" />
            <Input
              type="search"
              class="search-field"
              placeholder={activeTab === 'media' ? 'Search vault media…' : 'Search vault files…'}
              bind:value={search}
            />
            {#if activeTab === 'media'}
              <FileInput
                bind:ref={mediaUploadEl}
                class="hidden-file-input"
                accept="image/*,audio/*,video/*"
                onchange={handleMediaUpload}
              />
              <Button
                size="sm" class="upload-inline-btn"
                disabled={uploadingMedia}
                onclick={() => mediaUploadEl?.click()}
              >
                <Upload size={13} strokeWidth={1.75} />
                <span>{uploadingMedia ? 'Uploading…' : 'Upload…'}</span>
              </Button>
            {/if}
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
                    <Button
                      variant="plain" class={['media-card-btn', { selected: isSel }]}
                      onclick={() => selectMedia(item)}
                      ondblclick={() => { selectMedia(item); void handleConfirmInsert() }}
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
                    </Button>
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
                    <Button
                      variant="plain" class={['doc-row', { selected: isSel }]}
                      onclick={() => void selectDocument(doc)}
                      ondblclick={() => { void confirmDocumentInsert(doc) }}
                    >
                      <span class="doc-icon" aria-hidden="true">
                        {#if doc.kind === DocumentKind.DocumentDesign}<PenTool size={15}/>
                        {:else if doc.kind === DocumentKind.DocumentPresentation}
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
                    </Button>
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
              <span class="target-hint">{selectedDoc.kind === DocumentKind.DocumentDesign ? 'Design' : 'Optional initial target'}</span>
            </div>

            {#if loadingTargets}
              <div class="empty-msg">
                <Loader size={15} strokeWidth={1.75} class="spin" />
                <span>Loading targets…</span>
              </div>
            {:else if selectedDoc.kind === DocumentKind.DocumentDesign}
              <p class="empty-msg">The card updates when you edit the design.</p>
            {:else if selectedDoc.kind === DocumentKind.DocumentPresentation}
              <div class="target-options">
                <div class="slide-pick-header">
                  <label class="target-radio">
                    <Radio
                      name="slide-target-cover"
                      checked={targetMode === 'default' && selectedSlideIds.length === 0}
                      onchange={() => { targetMode = 'default'; selectedSlideIds = [] }}
                    />
                    <span>Cover slide</span>
                  </label>
                  {#if mode === 'insert' && (targetOptions?.slides?.length ?? 0) > 1}
                    <Button variant="plain" class="link-btn" onclick={selectAllSlides}>
                      Select all ({targetOptions?.slides?.length})
                    </Button>
                  {/if}
                </div>
                {#if targetOptions?.slides && targetOptions.slides.length > 0}
                  <div class="target-list-scroll">
                    <ul class="target-list">
                      {#each targetOptions.slides as slide (slide.id)}
                        {@const checked = targetMode === 'slide' && selectedSlideIds.includes(slide.id)}
                        <li class="target-list-row">
                          <label class="target-radio">
                            {#if mode === 'relink'}
                              <Radio name="slide-target" {checked} onchange={() => toggleSlideSelection(slide.id)} />
                            {:else}
                              <Checkbox name="slide-target" {checked} onchange={() => toggleSlideSelection(slide.id)} />
                            {/if}
                            <span dir="auto" lang={isThaanaText(slide.title || '') ? 'dv' : undefined}>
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
                {#if targetOptions?.charts && targetOptions.charts.length > 0}
                  <SegmentedControl
                    label="Spreadsheet card type"
                    value={sheetInsertMode}
                    options={[
                      { id: 'range', label: 'Table / Range' },
                      { id: 'chart', label: `Chart (${targetOptions.charts.length})` },
                    ] as const}
                    onchange={(next) => { sheetInsertMode = next }}
                  />
                {/if}

                {#if sheetInsertMode === 'chart' && targetOptions?.charts && targetOptions.charts.length > 0}
                  <div class="target-list-scroll">
                    <ul class="target-list">
                      {#each targetOptions.charts as ch (ch.id)}
                        <li class="target-list-row">
                          <label class="target-radio">
                            <Radio
                              name="chart-target"
                              checked={selectedChartId === ch.id}
                              onchange={() => { selectedChartId = ch.id }}
                            />
                            <span dir="auto">
                              {ch.title || `${ch.type.toUpperCase()} chart`} · {ch.sheetName}!{ch.range}
                            </span>
                          </label>
                        </li>
                      {/each}
                    </ul>
                  </div>
                {:else if targetOptions?.sheets && targetOptions.sheets.length > 0}
                  <label class="field-label">
                    <span>Sheet tab</span>
                    <Select
                      value={selectedSheetName}
                      onchange={(e) => handleSheetChange(e.currentTarget.value)}
                    >
                      {#each targetOptions.sheets as sheet (sheet.name)}
                        <option value={sheet.name}>{sheet.name}</option>
                      {/each}
                    </Select>
                  </label>
                  <label class="field-label">
                    <span>Range (e.g. B3:D6)</span>
                    <Input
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
                  <Radio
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
                            <Radio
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
      <Button onclick={closeModal} disabled={importing}>Cancel</Button>
      {#if importResult}
        <Button variant="primary" onclick={openImportedBoard}>Open imported board</Button>
      {:else}
        <Button
          variant="primary"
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
        </Button>
      {/if}
    {:else}
      <Button onclick={closeModal}>Cancel</Button>
      <Button
        variant="primary"
        onclick={() => void handleConfirmInsert()}
        disabled={!canConfirm}
      >
        {#if capturingTab}
          <Loader size={14} strokeWidth={1.75} class="spin" />
        {:else if activeTab === 'browser' && browserSubMode === 'url'}
          <Link2 size={14} strokeWidth={1.75} />
        {/if}
        <span>{confirmLabel}</span>
      </Button>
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
    flex-wrap: wrap;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 8px 14px;
    border-block-end: 1px solid var(--line);
    background: var(--chrome);
    overflow-x: auto;
  }

  .insert-layout :global(.tab-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    min-block-size: 30px;
    padding: 4px 5px;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-13);
    font-weight: 500;
    white-space: nowrap;
  }

  .insert-layout :global(.tab-btn:hover:enabled) {
    background: var(--hover);
    color: var(--ink);
  }

  .insert-layout :global(.tab-btn[aria-selected="true"]) {
    background: var(--selection);
    color: var(--accent);
  }

  .insert-layout :global(.import-tab) {
    margin-inline-start: auto;
  }

  .browser-pane {
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .browser-subtabs {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 8px 14px;
    border-block-end: 1px solid var(--line);
    background: var(--surface);
  }

  .insert-layout :global(.subtab-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-block-size: 26px;
    block-size: 26px;
    padding: 0 10px;
    border: 1px solid transparent;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
  }

  .insert-layout :global(.subtab-btn:hover:enabled) {
    background: var(--hover);
    color: var(--ink);
  }

  .insert-layout :global(.subtab-btn[aria-selected="true"]) {
    background: var(--elevated);
    border-color: var(--bezel);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }

  .url-form-pane {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    padding: 18px 20px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    max-inline-size: 520px;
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
    gap: 8px;
    padding: 10px 12px;
    border-block-end: 1px solid var(--line);
  }

  .search-bar :global(.search-icon) {
    position: absolute;
    inset-inline-start: 22px;
    color: var(--quiet);
    pointer-events: none;
  }

  .insert-layout :global(.search-field) {
    flex: 1 1 auto;
    min-inline-size: 0;
    inline-size: 100%;
    padding-block: 6px;
    padding-inline: 30px 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    font-size: var(--fs-13);
  }

  .insert-layout :global(.upload-inline-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    white-space: nowrap;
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
    gap: var(--ui-row-gap);
  }

  .doc-item {
    flex: none;
  }

  .insert-layout :global(.doc-row) {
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

  .insert-layout :global(.doc-row:hover:enabled) {
    background: var(--hover);
  }

  .insert-layout :global(.doc-row.selected) {
    background: var(--selection);
    color: var(--accent);
  }

  .doc-icon {
    flex: none;
    display: inline-flex;
    color: var(--muted);
  }

  .row-favicon {
    inline-size: 14px;
    block-size: 14px;
    border-radius: var(--r-link);
    object-fit: contain;
  }

  .insert-layout :global(.doc-row.selected .doc-icon) {
    color: var(--accent);
  }

  .field-error {
    color: var(--danger);
    font-size: var(--fs-12);
    line-height: 1.35;
  }

  .doc-title {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .media-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(112px, 1fr));
    gap: 8px;
    align-content: start;
    grid-auto-rows: max-content;
  }

  .insert-layout :global(.media-card-btn) {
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

  .insert-layout :global(.media-card-btn:hover:enabled) {
    border-color: var(--field-line);
    background: var(--hover);
  }

  .insert-layout :global(.media-card-btn.selected) {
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
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .target-options {
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-block-size: 0;
    flex: 1 1 auto;
  }

  .slide-pick-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .insert-layout :global(.link-btn) {
    flex: none;
    padding: 2px 6px;
    min-block-size: 22px;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--accent);
    font-size: var(--fs-11);
    font-weight: 500;
  }

  .insert-layout :global(.link-btn:hover:enabled) {
    background: var(--hover);
  }

  .target-options :global(.ui-choices) {
    inline-size: 100%;
    border: 1px solid var(--line);
  }

  .target-options :global(.ui-choices > button) {
    flex: 1;
    padding-inline: var(--ui-spacing);
    font-size: var(--fs-12);
  }

  .target-list-scroll {
    flex: 1 1 auto;
    min-block-size: 0;
    max-block-size: 220px;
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
    gap: var(--ui-row-gap);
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

  .field-label :global(input),
  .field-label :global(select) {
    inline-size: 100%;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--ink);
    padding: 6px 9px;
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

  .empty-msg.error {
    color: var(--danger);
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

  .insert-layout :global(.hidden-file-input) {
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
