<script lang="ts">
  import {
    AlertTriangle,
    BookMarked,
    BookPlus,
    Check,
    CircleAlert,
    Copy,
    FileUp,
    Globe,
    Info,
    ListEnd,
    LoaderCircle,
    Pencil,
    Plus,
    Quote,
    Search,
    ShieldCheck,
    Trash2,
  } from '@lucide/svelte'
  import { Clipboard, Events } from '../core/runtime'
  import { onMount } from 'svelte'
  import {
    addReference,
    auditDocumentCitations,
    checkDocumentPhraseOverlap,
    exportReferences,
    extractDocumentExactPhrases,
    getDocumentCitations,
    importReferences,
    OVERLAP_SCOPE_DISCLAIMER,
    removeReference,
    setCitationStyle,
    updateReference,
    type AuditFinding,
    type AuditReport,
    type DocumentCitations,
    type ExactPhraseQuery,
    type ExportReferenceFormat,
    type OverlapMatch,
    type OverlapReport,
    type ReferenceFormat,
  } from '../api/citations'
  import { errorMessage } from '../api/errors'
  import {
    allStyles,
    formatDocument,
    refDir,
    type Reference,
    type StyleID,
  } from '../citations'
  import { filterCitationReferences } from '../editor/CitationSuggester.svelte'
  import ReferenceModal from '../modals/ReferenceModal.svelte'
  import { editorBridge } from '../plugins/editorBridge'
  import { editor } from '../stores/editor.svelte'

  type PanelTab = 'references' | 'integrity'

  let {
    docIdOverride,
    docVersionOverride,
    docBodyOverride,
    initialTab = 'references',
    initialData = null,
    initialAudit = null,
    initialOverlap = null,
    initialPhrases = null,
    onInsertCitation,
    onJumpToLine,
  }: {
    docIdOverride?: string
    docVersionOverride?: number
    docBodyOverride?: string
    initialTab?: PanelTab
    initialData?: DocumentCitations | null
    initialAudit?: AuditReport | null
    initialOverlap?: OverlapReport | null
    initialPhrases?: ExactPhraseQuery[] | null
    onInsertCitation?: (citeSyntax: string, key: string) => void
    onJumpToLine?: (line: number) => void
  } = $props()

  const STYLES = allStyles()

  const docId = $derived(docIdOverride ?? editor.draft?.document.id ?? '')
  const docVersion = $derived(docVersionOverride ?? editor.draft?.document.version ?? 0)
  const docBody = $derived(docBodyOverride ?? editor.draft?.document.body ?? '')
  const openKind = $derived(editor.draft?.document.kind)
  const isTextDoc = $derived(
    docIdOverride !== undefined ||
      (Boolean(editor.draft) &&
        openKind !== 'presentation' &&
        openKind !== 'spreadsheet' &&
        openKind !== 'design' &&
        openKind !== 'canvas' &&
        openKind !== 'browser'),
  )

  let tab = $state<PanelTab>('references')
  let data = $state.raw<DocumentCitations | null>(null)
  let loading = $state(false)
  let saving = $state(false)
  let search = $state('')
  let errorText = $state('')
  let noticeText = $state('')

  // Modal state
  let modalOpen = $state(false)
  let modalTab = $state<'manual' | 'import'>('manual')
  let editingRef = $state<Reference | null>(null)
  let modalError = $state('')
  let confirmDeleteKey = $state('')
  let copiedKey = $state('')

  // Integrity & Overlap state
  let audit = $state.raw<AuditReport | null>(null)
  let auditing = $state(false)
  let overlap = $state.raw<OverlapReport | null>(null)
  let checkingOverlap = $state(false)
  let phrases = $state.raw<ExactPhraseQuery[] | null>(null)
  let extractingPhrases = $state(false)
  let copiedPhraseIdx = $state(-1)

  let loadedDocId = ''
  let loadSeq = 0

  $effect(() => {
    tab = initialTab
  })

  $effect(() => {
    if (initialData) data = initialData
  })

  $effect(() => {
    if (initialAudit) audit = initialAudit
  })

  $effect(() => {
    if (initialOverlap) overlap = initialOverlap
  })

  $effect(() => {
    if (initialPhrases) phrases = initialPhrases
  })

  const refs = $derived(data?.library.items ?? [])
  const activeStyle = $derived<StyleID>(data?.style ?? 'apa7')
  const activeLocale = $derived(data?.locale ?? 'auto')
  const citeCounts = $derived(data?.citeCounts ?? {})
  const filteredRefs = $derived(filterCitationReferences(refs, search))

  // Compute instant client-side fallback preview if backend previews are missing for any ref.
  const computedPreviews = $derived.by(() => {
    const out: Record<string, { text: string; dir: 'ltr' | 'rtl'; number?: number }> = {}
    for (const ref of refs) {
      const fromServer = data?.previews?.[ref.id]
      if (fromServer?.text) {
        out[ref.id] = {
          text: fromServer.text,
          dir: fromServer.dir === 'rtl' ? 'rtl' : 'ltr',
          number: fromServer.number,
        }
        continue
      }
      const res = formatDocument(
        { version: 1, items: [ref] },
        [{ raw: `[@${ref.id}]`, start: 0, end: ref.id.length + 3, items: [{ key: ref.id }] }],
        { style: activeStyle, locale: activeLocale === 'dv' ? 'dv' : 'auto' },
      )
      const entry = res.bibliography[0]
      out[ref.id] = {
        text: entry?.text || ref.title || ref.id,
        dir: entry?.dir === 'rtl' || refDir(ref) === 'rtl' ? 'rtl' : 'ltr',
        number: entry?.number,
      }
    }
    return out
  })

  const groupedFindings = $derived.by(() => {
    const list = audit?.findings ?? []
    return {
      errors: list.filter(f => f.severity === 'error'),
      warnings: list.filter(f => f.severity === 'warning'),
      info: list.filter(f => f.severity === 'info'),
    }
  })

  async function loadCitations(targetId = docId) {
    if (!targetId || !isTextDoc) {
      data = null
      return
    }
    if (initialData && targetId === initialData.documentId && !loadedDocId) {
      loadedDocId = targetId
      data = initialData
      return
    }
    const seq = ++loadSeq
    loading = true
    errorText = ''
    try {
      const res = await getDocumentCitations(targetId)
      if (seq !== loadSeq || targetId !== docId) return
      loadedDocId = targetId
      data = res
    } catch (err) {
      if (seq !== loadSeq) return
      errorText = errorMessage(err) || 'Could not load document citations'
    } finally {
      if (seq === loadSeq) loading = false
    }
  }

  $effect(() => {
    const id = docId
    const ver = docVersion
    if (!id || !isTextDoc) {
      loadedDocId = ''
      data = null
      return
    }
    if (initialData && id === initialData.documentId) {
      data = initialData
      return
    }
    void ver
    void loadCitations(id)
  })

  onMount(() => {
    if (initialData) return
    const off = Events.On('workspace:changed', ev => {
      const payload = ev?.data as { documentIds?: string[] } | undefined
      if (docId && payload?.documentIds?.includes(docId)) {
        void loadCitations(docId)
      }
    })
    return () => off()
  })

  function effectiveVersion(): number {
    return Math.max(docVersion, data?.version ?? 0)
  }

  function showNotice(msg: string) {
    noticeText = msg
    setTimeout(() => {
      if (noticeText === msg) noticeText = ''
    }, 2400)
  }

  async function handleStyleChange(nextStyle: StyleID) {
    if (!docId || saving) return
    saving = true
    errorText = ''
    try {
      data = await setCitationStyle(docId, effectiveVersion(), nextStyle, activeLocale, false)
      showNotice(`Style set to ${STYLES.find(s => s.id === nextStyle)?.shortLabel ?? nextStyle}`)
    } catch (err) {
      errorText = errorMessage(err) || 'Could not update citation style'
    } finally {
      saving = false
    }
  }

  async function handleInsertBibliography() {
    if (!docId || saving) return
    saving = true
    errorText = ''
    try {
      data = await setCitationStyle(docId, effectiveVersion(), activeStyle, activeLocale, true)
      showNotice('Bibliography block ready')
    } catch (err) {
      errorText = errorMessage(err) || 'Could not insert bibliography block'
    } finally {
      saving = false
    }
  }

  function openAddModal() {
    editingRef = null
    modalTab = 'manual'
    modalError = ''
    modalOpen = true
  }

  function openImportModal() {
    editingRef = null
    modalTab = 'import'
    modalError = ''
    modalOpen = true
  }

  function openEditModal(ref: Reference) {
    editingRef = ref
    modalTab = 'manual'
    modalError = ''
    modalOpen = true
  }

  async function handleSaveManual(ref: Reference, editingKey: string | null) {
    if (!docId) return
    saving = true
    modalError = ''
    try {
      if (editingKey) {
        data = await updateReference(docId, effectiveVersion(), editingKey, ref)
        showNotice(`Updated @${ref.id || editingKey}`)
      } else {
        const res = await addReference(docId, effectiveVersion(), ref)
        data = res.citations
        showNotice(res.duplicate ? `Already exists as @${res.existingId}` : `Added @${res.reference.id}`)
      }
      modalOpen = false
    } catch (err) {
      modalError = errorMessage(err) || 'Could not save reference'
    } finally {
      saving = false
    }
  }

  async function handleImportRaw(format: ReferenceFormat, raw: string) {
    if (!docId) return
    saving = true
    modalError = ''
    try {
      const res = await importReferences(docId, effectiveVersion(), format, raw)
      data = res.citations
      modalOpen = false
      const skippedPart = res.skipped.length ? `, ${res.skipped.length} duplicate(s) skipped` : ''
      showNotice(`Imported ${res.added.length} reference${res.added.length === 1 ? '' : 's'}${skippedPart}`)
    } catch (err) {
      modalError = errorMessage(err) || 'Could not import references'
    } finally {
      saving = false
    }
  }

  async function handleExport(format: ExportReferenceFormat): Promise<string> {
    if (!docId) return ''
    return exportReferences(docId, format)
  }

  async function handleDelete(key: string, force: boolean) {
    if (!docId || saving) return
    const count = citeCounts[key] ?? 0
    if (count > 0 && !force && confirmDeleteKey !== key) {
      confirmDeleteKey = key
      return
    }
    saving = true
    errorText = ''
    try {
      data = await removeReference(docId, effectiveVersion(), key, count > 0)
      confirmDeleteKey = ''
      showNotice(`Removed @${key}`)
    } catch (err) {
      errorText = errorMessage(err) || 'Could not remove reference'
    } finally {
      saving = false
    }
  }

  function insertCiteKey(key: string) {
    const syntax = `[@${key}]`
    if (onInsertCitation) {
      onInsertCitation(syntax, key)
      showNotice(`Inserted ${syntax}`)
      return
    }
    const bridge = editorBridge.current
    if (bridge && bridge.documentId === docId) {
      const sel = bridge.getSelection()
      const start = sel?.start ?? docBody.length
      const end = sel?.end ?? docBody.length
      if (bridge.replaceRange(start, end, syntax)) {
        showNotice(`Inserted ${syntax}`)
        return
      }
    }
    void copyText(syntax, `insert:${key}`)
    showNotice(`Copied ${syntax}`)
  }

  async function copyText(text: string, token: string) {
    try {
      await Clipboard.SetText(text)
    } catch {
      await navigator.clipboard?.writeText(text)
    }
    copiedKey = token
    setTimeout(() => {
      if (copiedKey === token) copiedKey = ''
    }, 1600)
  }

  function jumpToLine(line?: number) {
    if (!line || line < 1) return
    if (onJumpToLine) {
      onJumpToLine(line)
      return
    }
    const bridge = editorBridge.current
    if (!bridge || bridge.documentId !== docId || !bridge.scrollToOffset) return
    const lines = docBody.split('\n')
    let offset = 0
    const limit = Math.min(line - 1, lines.length)
    for (let i = 0; i < limit; i++) {
      offset += (lines[i]?.length ?? 0) + 1
    }
    bridge.scrollToOffset(offset)
  }

  async function runAudit() {
    if (!docId || auditing) return
    auditing = true
    errorText = ''
    try {
      audit = await auditDocumentCitations(docId)
    } catch (err) {
      errorText = errorMessage(err) || 'Could not run citation audit'
    } finally {
      auditing = false
    }
  }

  async function runOverlapCheck() {
    if (!docId || checkingOverlap) return
    checkingOverlap = true
    errorText = ''
    try {
      overlap = await checkDocumentPhraseOverlap({ documentId: docId })
    } catch (err) {
      errorText = errorMessage(err) || 'Could not check local source overlap'
    } finally {
      checkingOverlap = false
    }
  }

  async function runExtractPhrases() {
    if (!docId || extractingPhrases) return
    extractingPhrases = true
    errorText = ''
    try {
      phrases = await extractDocumentExactPhrases(docId, 8)
    } catch (err) {
      errorText = errorMessage(err) || 'Could not extract verification phrases'
    } finally {
      extractingPhrases = false
    }
  }

  async function copyPhraseQuery(query: string, idx: number) {
    try {
      await Clipboard.SetText(query)
    } catch {
      await navigator.clipboard?.writeText(query)
    }
    copiedPhraseIdx = idx
    setTimeout(() => {
      if (copiedPhraseIdx === idx) copiedPhraseIdx = -1
    }, 1600)
  }

  function provenanceLabel(ref: Reference): string {
    if (ref.edzet?.trailDocId) return 'Browser Trail'
    if (ref.edzet?.assetPath) return 'Vault Asset'
    if (ref.edzet?.verifiedAt) return 'Verified'
    return ''
  }

  function overlapLabel(match: OverlapMatch): string {
    switch (match.status) {
      case 'VERBATIM_UNCITED':
        return 'Uncited Verbatim'
      case 'UNQUOTED_CITED':
        return 'Unquoted Copy'
      case 'QUOTED_VERIFIED':
        return 'Verified Quote'
      default:
        return match.status
    }
  }

  function sourceKindLabel(kind: string): string {
    switch (kind) {
      case 'vault_doc':
        return 'Vault Doc'
      case 'browser_trail':
        return 'Browser Trail'
      case 'vault_pdf':
        return 'Vault Asset'
      default:
        return kind
    }
  }

  function findingTitle(finding: AuditFinding): string {
    return finding.code.replaceAll('_', ' ')
  }
</script>

<section class="citations-panel" dir="ltr" lang="en" aria-label="Citations and Academic Integrity">
  {#if !isTextDoc || !docId}
    <div class="empty-doc">
      <BookMarked size={22} strokeWidth={1.6} aria-hidden="true" />
      <p>Open a document to manage citations, bibliographies, and integrity checks.</p>
    </div>
  {:else}
    <header class="panel-header">
      <div class="style-row">
        <label class="sr-only" for="citation-style-select">Citation style</label>
        <select
          id="citation-style-select"
          class="style-select"
          aria-label="Citation style"
          value={activeStyle}
          disabled={saving}
          onchange={event => void handleStyleChange(event.currentTarget.value as StyleID)}
        >
          {#each STYLES as item (item.id)}
            <option value={item.id}>{item.label}</option>
          {/each}
        </select>
      </div>

      <div class="action-row">
        <button type="button" class="sm" title="Add reference manually" onclick={openAddModal}>
          <Plus size={14} strokeWidth={1.75} />Add
        </button>
        <button type="button" class="ghost sm" title="Import BibTeX, RIS, or CSL-JSON" onclick={openImportModal}>
          <FileUp size={14} strokeWidth={1.75} />Import
        </button>
        <button
          type="button"
          class="ghost sm"
          title="Insert bibliography block into document"
          disabled={saving}
          onclick={() => void handleInsertBibliography()}
        >
          <ListEnd size={14} strokeWidth={1.75} />Bibliography
        </button>
      </div>

      <div class="tab-bar" role="tablist" aria-label="Citations views">
        <button
          type="button"
          role="tab"
          class="tab-btn"
          aria-selected={tab === 'references'}
          onclick={() => { tab = 'references' }}
        >
          <span>References</span>
          <span class="tab-count">{refs.length}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="tab-btn"
          aria-selected={tab === 'integrity'}
          onclick={() => { tab = 'integrity' }}
        >
          <span>Integrity &amp; Overlap</span>
          {#if audit && (audit.summary.errors + audit.summary.warnings) > 0}
            <span class="tab-count">{audit.summary.errors + audit.summary.warnings}</span>
          {/if}
        </button>
      </div>
    </header>

    {#if errorText}
      <div class="notice error" role="alert">{errorText}</div>
    {:else if noticeText}
      <div class="notice ok" role="status">{noticeText}</div>
    {/if}

    {#if tab === 'references'}
      <div class="search-bar">
        <div class="search-wrap">
          <Search size={14} strokeWidth={1.75} aria-hidden="true" />
          <input
            type="search"
            class="search-input"
            dir="auto"
            placeholder="Filter by key, author, title…"
            aria-label="Filter references"
            bind:value={search}
          />
        </div>
      </div>

      <div class="refs-scroll panel-scroll">
        {#if loading && !data}
          <div class="empty-list">
            <LoaderCircle size={16} class="spin" aria-hidden="true" />
            <span>Loading references…</span>
          </div>
        {:else if filteredRefs.length === 0}
          <div class="empty-list">
            <BookPlus size={20} strokeWidth={1.6} aria-hidden="true" />
            <p>{refs.length === 0 ? 'No references yet. Add a verified source or import BibTeX/RIS.' : 'No references match your search.'}</p>
            {#if refs.length === 0}
              <div class="empty-actions">
                <button type="button" class="sm" onclick={openAddModal}><Plus size={14} strokeWidth={1.75} />Add</button>
                <button type="button" class="ghost sm" onclick={openImportModal}><FileUp size={14} strokeWidth={1.75} />Import</button>
              </div>
            {/if}
          </div>
        {:else}
          <div class="ref-list">
            {#each filteredRefs as ref (ref.id)}
              {@const count = citeCounts[ref.id] ?? 0}
              {@const preview = computedPreviews[ref.id]}
              {@const prov = provenanceLabel(ref)}
              <article class="ref-card">
                <div class="ref-card-head">
                  <span class="citekey">@{ref.id}</span>
                  <div class="ref-badges">
                    {#if prov}
                      <span class="badge prov" title="Verified source provenance">
                        <Globe size={11} strokeWidth={1.75} aria-hidden="true" />{prov}
                      </span>
                    {/if}
                    <span class="badge" class:uncited={count === 0}>
                      {count > 0 ? `${count} ${count === 1 ? 'cite' : 'cites'}` : 'Uncited'}
                    </span>
                  </div>
                </div>

                <p class="ref-preview" dir={preview?.dir ?? 'auto'} data-selectable>
                  {preview?.text ?? ref.title}
                </p>

                {#if confirmDeleteKey === ref.id}
                  <div class="confirm-row">
                    <span>Cited {count}× — remove anyway?</span>
                    <div class="confirm-btns">
                      <button type="button" class="ghost sm danger" onclick={() => void handleDelete(ref.id, true)}>Remove</button>
                      <button type="button" class="ghost sm" onclick={() => { confirmDeleteKey = '' }}>Cancel</button>
                    </div>
                  </div>
                {:else}
                  <div class="ref-actions">
                    <button
                      type="button"
                      class="ghost sm"
                      title={`Insert [@${ref.id}]`}
                      onclick={() => insertCiteKey(ref.id)}
                    >
                      <Quote size={13} strokeWidth={1.75} />Insert
                    </button>
                    <button
                      type="button"
                      class="ghost sm icon"
                      aria-label={`Edit ${ref.id}`}
                      title="Edit reference"
                      onclick={() => openEditModal(ref)}
                    >
                      <Pencil size={13} strokeWidth={1.75} />
                    </button>
                    <button
                      type="button"
                      class="ghost sm icon"
                      aria-label={`Copy formatted ${ref.id}`}
                      title="Copy formatted reference"
                      onclick={() => void copyText(preview?.text ?? ref.title, `copy:${ref.id}`)}
                    >
                      {#if copiedKey === `copy:${ref.id}`}
                        <Check size={13} strokeWidth={1.75} />
                      {:else}
                        <Copy size={13} strokeWidth={1.75} />
                      {/if}
                    </button>
                    <button
                      type="button"
                      class="ghost sm icon danger"
                      aria-label={`Delete ${ref.id}`}
                      title="Delete reference"
                      onclick={() => void handleDelete(ref.id, false)}
                    >
                      <Trash2 size={13} strokeWidth={1.75} />
                    </button>
                  </div>
                {/if}
              </article>
            {/each}
          </div>
        {/if}
      </div>
    {:else}
      <div class="panel-scroll">
        <div class="integrity-stack">
          <!-- Citation Audit Section -->
          <section class="integrity-card">
            <div class="section-head">
              <h3>Citation Audit</h3>
              <button type="button" class="sm" disabled={auditing} onclick={() => void runAudit()}>
                {#if auditing}
                  <LoaderCircle size={13} class="spin" />Auditing…
                {:else}
                  Run Audit
                {/if}
              </button>
            </div>

            {#if audit}
              <div class="metrics-row">
                <span class="metric" class:has-issue={audit.summary.errors > 0}>{audit.summary.errors} {audit.summary.errors === 1 ? 'error' : 'errors'}</span>
                <span class="metric" class:has-warn={audit.summary.warnings > 0}>{audit.summary.warnings} {audit.summary.warnings === 1 ? 'warning' : 'warnings'}</span>
                <span class="metric">{audit.summary.info} info</span>
              </div>

              {#if audit.findings.length === 0}
                <p class="clean-note">
                  <ShieldCheck size={14} strokeWidth={1.75} aria-hidden="true" />
                  No citation issues detected across {audit.summary.totalCitations} citations.
                </p>
              {:else}
                {#each [
                  { key: 'errors', label: 'Errors', items: groupedFindings.errors },
                  { key: 'warnings', label: 'Warnings', items: groupedFindings.warnings },
                  { key: 'info', label: 'Advisory & Info', items: groupedFindings.info },
                ] as group (group.key)}
                  {#if group.items.length > 0}
                    <div class="finding-group">
                      <h4 class="group-label">{group.label} ({group.items.length})</h4>
                      <div class="finding-list">
                        {#each group.items as f, idx (f.code + ':' + (f.citeKey ?? '') + ':' + (f.line ?? idx))}
                          <div class="finding-item" data-severity={f.severity}>
                            <div class="finding-top">
                              <span class="finding-code">
                                {#if f.severity === 'error'}
                                  <CircleAlert size={13} strokeWidth={1.75} aria-hidden="true" />
                                {:else if f.severity === 'warning'}
                                  <AlertTriangle size={13} strokeWidth={1.75} aria-hidden="true" />
                                {:else}
                                  <Info size={13} strokeWidth={1.75} aria-hidden="true" />
                                {/if}
                                <span>{findingTitle(f)}</span>
                              </span>
                              {#if f.line}
                                <button
                                  type="button"
                                  class="ghost sm line-jump"
                                  title={`Jump to line ${f.line}`}
                                  onclick={() => jumpToLine(f.line)}
                                >Line {f.line}</button>
                              {:else if f.citeKey}
                                <span class="citekey">@{f.citeKey}</span>
                              {/if}
                            </div>
                            <p class="finding-msg" dir="auto">{f.message}</p>
                            {#if f.suggestedFix}
                              <p class="finding-fix" dir="auto">{f.suggestedFix}</p>
                            {/if}
                          </div>
                        {/each}
                      </div>
                    </div>
                  {/if}
                {/each}
              {/if}
            {:else}
              <p class="muted-note">
                Checks orphan citations, uncited references, missing style fields, malformed DOIs, quote locators, and Browser Trail quote fidelity.
              </p>
            {/if}
          </section>

          <!-- Local Source Overlap Section -->
          <section class="integrity-card">
            <div class="section-head">
              <h3>Local Source Overlap</h3>
            </div>

            <div class="scope-banner" role="note">
              <Info size={14} strokeWidth={1.75} aria-hidden="true" />
              <span>{overlap?.scopeDisclaimer || OVERLAP_SCOPE_DISCLAIMER}</span>
            </div>

            <div class="overlap-actions">
              <button type="button" class="sm" disabled={checkingOverlap} onclick={() => void runOverlapCheck()}>
                {#if checkingOverlap}
                  <LoaderCircle size={13} class="spin" />Checking…
                {:else}
                  Check Overlap
                {/if}
              </button>
              <button
                type="button"
                class="ghost sm"
                disabled={extractingPhrases}
                title="Extract verbatim phrases for manual web verification"
                onclick={() => void runExtractPhrases()}
              >
                {#if extractingPhrases}
                  <LoaderCircle size={13} class="spin" />Extracting…
                {:else}
                  Web Check Phrases
                {/if}
              </button>
            </div>

            {#if overlap}
              <div class="metrics-row">
                <span class="metric">{overlap.sourcesScanned} local sources</span>
                <span class="metric" class:has-issue={overlap.highCount > 0}>{overlap.highCount} uncited</span>
                <span class="metric" class:has-warn={overlap.mediumCount > 0}>{overlap.mediumCount} unquoted</span>
                <span class="metric">{overlap.verifiedCount} verified</span>
              </div>

              {#if overlap.matches.length === 0}
                <p class="clean-note">
                  <ShieldCheck size={14} strokeWidth={1.75} aria-hidden="true" />
                  No exact-phrase overlaps found across local sources.
                </p>
              {:else}
                <div class="overlap-list">
                  {#each overlap.matches as m, idx (m.sourceId + ':' + m.line + ':' + m.startOffset + ':' + idx)}
                    <article class="overlap-item" data-status={m.status}>
                      <div class="finding-top">
                        <span class="status-tag" data-status={m.status}>{overlapLabel(m)}</span>
                        {#if m.line}
                          <button
                            type="button"
                            class="ghost sm line-jump"
                            title={`Jump to line ${m.line}`}
                            onclick={() => jumpToLine(m.line)}
                          >Line {m.line}</button>
                        {/if}
                      </div>
                      <blockquote class="matched-quote" dir="auto" data-selectable>{m.matchedText}</blockquote>
                      <div class="overlap-meta">
                        <span class="source-chip">{sourceKindLabel(m.sourceKind)}</span>
                        <span class="source-title" dir="auto">{m.sourceTitle}</span>
                        <span class="word-count">{m.wordCount}w</span>
                      </div>
                    </article>
                  {/each}
                </div>
              {/if}
            {/if}

            {#if phrases !== null}
              <div class="phrases-block">
                <h4 class="group-label">Web Check Phrases ({phrases.length})</h4>
                {#if phrases.length === 0}
                  <p class="muted-note">No uncited prose candidates long enough for exact-phrase search.</p>
                {:else}
                  <div class="phrase-list">
                    {#each phrases as item, idx (item.query + ':' + item.line)}
                      <div class="phrase-row">
                        <div class="phrase-main">
                          <code class="phrase-query" dir="auto" data-selectable>{item.query}</code>
                          <span class="phrase-meta">Line {item.line} · {item.wordCount} words</span>
                        </div>
                        <button
                          type="button"
                          class="ghost sm icon"
                          aria-label="Copy exact phrase query"
                          title="Copy search query"
                          onclick={() => void copyPhraseQuery(item.query, idx)}
                        >
                          {#if copiedPhraseIdx === idx}
                            <Check size={13} strokeWidth={1.75} />
                          {:else}
                            <Copy size={13} strokeWidth={1.75} />
                          {/if}
                        </button>
                      </div>
                    {/each}
                  </div>
                {/if}
              </div>
            {/if}
          </section>
        </div>
      </div>
    {/if}
  {/if}
</section>

<ReferenceModal
  open={modalOpen}
  initialTab={modalTab}
  {editingRef}
  {activeStyle}
  {activeLocale}
  existingRefs={refs}
  busy={saving}
  errorMessage={modalError}
  onSaveManual={handleSaveManual}
  onImportRaw={handleImportRaw}
  onExport={handleExport}
  onClose={() => { modalOpen = false; modalError = '' }}
/>

<style>
  .citations-panel {
    flex: 1 1 0;
    display: flex;
    flex-direction: column;
    block-size: 100%;
    max-block-size: 100%;
    min-block-size: 0;
    min-inline-size: 0;
    overflow: hidden;
    background: var(--chrome);
    color: var(--ink);
    font-family: var(--ui-font, inherit);
    font-size: var(--fs-13);
  }

  .sr-only {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  .panel-header {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px 12px 0;
    border-block-end: 1px solid var(--line);
    background: var(--chrome);
  }

  .style-row {
    display: flex;
    min-inline-size: 0;
  }
  .style-select {
    inline-size: 100%;
    min-inline-size: 0;
    font-size: var(--fs-13);
    color: var(--ink);
    border-color: var(--line);
    background: var(--paper);
  }
  .style-select:focus-visible { outline: none; border-color: var(--field-line); }

  .action-row {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }

  .tab-bar {
    display: flex;
    gap: 4px;
    margin-block-start: 2px;
  }
  .tab-btn {
    flex: 1 1 0;
    min-inline-size: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    padding: 7px 6px;
    min-block-size: 32px;
    border: 0;
    border-radius: 0;
    border-block-end: 2px solid transparent;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .tab-btn:is(:focus, :focus-visible) { outline: none; color: var(--ink); }
  .tab-btn[aria-selected='true'] {
    color: var(--ink);
    border-block-end-color: var(--accent);
  }
  .tab-count {
    padding: 0 5px;
    border-radius: 99px;
    background: var(--pill);
    color: var(--muted);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
  }

  .notice {
    flex: none;
    margin: 8px 12px 0;
    padding: 6px 10px;
    border-radius: var(--r-control);
    font-size: var(--fs-12);
  }
  .notice.ok {
    background: var(--selection);
    color: var(--accent);
  }
  .notice.error {
    background: color-mix(in srgb, var(--danger, #c43e3e) 10%, var(--paper));
    color: var(--danger, #c43e3e);
  }

  .search-bar {
    flex: none;
    position: relative;
    z-index: 1;
    padding: 10px 12px;
    border-block-end: 1px solid var(--line);
    background: var(--chrome);
  }
  .search-wrap {
    display: flex;
    align-items: center;
    gap: 7px;
    padding-inline: 9px;
    min-block-size: 32px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--paper);
    color: var(--muted);
    transition: border-color 120ms var(--ease);
  }
  .search-wrap:focus-within {
    border-color: color-mix(in srgb, var(--accent) 55%, var(--field-line));
  }
  .search-wrap :global(svg) { flex: none; }
  .search-input {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 30px;
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
  }
  .search-input:focus-visible { outline: none; border-color: transparent; }

  .panel-scroll {
    flex: 1 1 0;
    min-block-size: 0;
    min-inline-size: 0;
    overflow-y: auto;
    overflow-x: hidden;
    overscroll-behavior: contain;
    padding: 10px 12px 16px;
  }

  .ref-list,
  .integrity-stack,
  .finding-list,
  .overlap-list,
  .phrase-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-inline-size: 0;
  }

  .ref-card,
  .integrity-card {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px 11px;
    border-radius: var(--r-card);
    background: var(--paper);
    border: 1px solid var(--line);
    min-inline-size: 0;
  }

  .ref-card-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    flex-wrap: wrap;
    min-inline-size: 0;
  }
  .citekey {
    flex: none;
    max-inline-size: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 1px 6px;
    border-radius: 5px;
    background: var(--pill);
    color: var(--accent);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  .ref-badges {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-wrap: wrap;
  }
  .badge {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 6px;
    border-radius: 5px;
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
  }
  .badge.uncited { color: var(--muted); }
  .badge.prov {
    background: var(--selection);
    color: var(--accent);
  }

  .ref-preview {
    margin: 0;
    color: var(--ink);
    font-size: var(--fs-12);
    line-height: 1.5;
    overflow-wrap: anywhere;
  }

  .ref-actions {
    display: flex;
    align-items: center;
    gap: 4px;
    padding-block-start: 4px;
    border-block-start: 1px solid var(--line);
  }
  .ref-actions > :first-child { margin-inline-end: auto; }

  .confirm-row {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding-block-start: 6px;
    border-block-start: 1px solid var(--line);
    font-size: var(--fs-12);
    color: var(--danger, #c43e3e);
  }
  .confirm-btns { display: flex; gap: 6px; }

  .section-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .section-head h3 {
    margin: 0;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }

  .scope-banner {
    display: flex;
    align-items: flex-start;
    gap: 7px;
    padding: 8px 9px;
    border-radius: var(--r-control);
    background: var(--surface);
    border: 1px solid var(--line);
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .scope-banner :global(svg) { flex: none; margin-block-start: 2px; color: var(--accent); }

  .overlap-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }

  .metrics-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }
  .metric {
    padding: 2px 7px;
    border-radius: 5px;
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
  }
  .metric.has-issue {
    background: color-mix(in srgb, var(--danger, #c43e3e) 12%, var(--paper));
    color: var(--danger, #c43e3e);
    font-weight: 500;
  }
  .metric.has-warn {
    background: color-mix(in srgb, var(--accent) 12%, var(--paper));
    color: var(--ink);
    font-weight: 500;
  }

  .finding-group,
  .phrases-block {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .group-label {
    margin: 2px 0 0;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.03em;
  }

  .finding-item,
  .overlap-item {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding: 8px 9px;
    border-radius: var(--r-control);
    background: var(--chrome);
    border: 1px solid var(--line);
    min-inline-size: 0;
  }
  .finding-item[data-severity='error'] {
    border-inline-start: 3px solid var(--danger, #c43e3e);
  }
  .finding-item[data-severity='warning'] {
    border-inline-start: 3px solid var(--accent);
  }
  .finding-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }
  .finding-code {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: var(--fs-12);
    font-weight: 600;
    text-transform: capitalize;
    color: var(--ink);
  }
  .finding-item[data-severity='error'] .finding-code { color: var(--danger, #c43e3e); }
  .finding-item[data-severity='warning'] .finding-code { color: var(--accent); }
  .finding-item[data-severity='info'] .finding-code { color: var(--muted); }

  .line-jump {
    flex: none;
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--accent);
  }
  .finding-msg {
    margin: 0;
    color: var(--ink);
    font-size: var(--fs-12);
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .finding-fix {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-11);
    line-height: 1.4;
    overflow-wrap: anywhere;
  }

  .status-tag {
    display: inline-flex;
    align-items: center;
    padding: 2px 7px;
    border-radius: 5px;
    font-size: var(--fs-11);
    font-weight: 600;
  }
  .status-tag[data-status='VERBATIM_UNCITED'] {
    background: color-mix(in srgb, var(--danger, #c43e3e) 14%, var(--paper));
    color: var(--danger, #c43e3e);
  }
  .status-tag[data-status='UNQUOTED_CITED'] {
    background: color-mix(in srgb, var(--accent) 14%, var(--paper));
    color: var(--ink);
  }
  .status-tag[data-status='QUOTED_VERIFIED'] {
    background: var(--selection);
    color: var(--accent);
  }

  .matched-quote {
    margin: 0;
    padding: 5px 8px;
    border-inline-start: 2px solid var(--field-line);
    background: var(--paper);
    border-radius: 0 var(--r-chip) var(--r-chip) 0;
    color: var(--ink);
    font-size: var(--fs-12);
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .overlap-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
    font-size: var(--fs-11);
    color: var(--muted);
  }
  .source-chip {
    flex: none;
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--pill);
    color: var(--ink);
  }
  .source-title {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .word-count { flex: none; font-variant-numeric: tabular-nums; }

  .phrase-row {
    flex: none;
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 6px;
    padding: 7px 8px;
    border-radius: var(--r-control);
    background: var(--chrome);
    border: 1px solid var(--line);
  }
  .phrase-main {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  .phrase-query {
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--ink);
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .phrase-meta {
    color: var(--muted);
    font-size: var(--fs-11);
  }

  .clean-note {
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0;
    color: var(--accent);
    font-size: var(--fs-12);
  }
  .muted-note {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
  }

  .empty-doc,
  .empty-list {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    padding: 28px 16px;
    text-align: center;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .empty-doc p,
  .empty-list p {
    margin: 0;
    max-inline-size: 26ch;
    line-height: 1.45;
  }
  .empty-actions { display: flex; gap: 6px; margin-block-start: 4px; }

  :global(.spin) { animation: cit-spin 900ms linear infinite; }
  @keyframes cit-spin { to { rotate: 360deg; } }
</style>
