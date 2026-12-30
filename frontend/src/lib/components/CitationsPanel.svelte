<script lang="ts">
  import CopyLabel from './CopyLabel.svelte'
  import { Button, Input, Select } from '../ui'
  import {
    AlertTriangle,
    BookMarked,
    ArrowUpRight,
    ChevronRight,
    Check,
    CircleAlert,
    Copy,
    FileUp,
    ExternalLink,
    Info,
    ListEnd,
    RefreshCw,
    Pencil,
    Plus,
    Quote,
    Search,
    Undo2,
    Trash2,
  } from '@lucide/svelte'
  import { Browser, Clipboard, Events } from '../core/runtime'
  import { onMount, tick, untrack } from 'svelte'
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
    type AuditReport,
    type DocumentCitations,
    type ExactPhraseQuery,
    type OverlapMatch,
    type OverlapReport,
    type ReferenceFormat,
  } from '../api/citations'
  import { errorMessage } from '../api/errors'
  import {
    allStyles,
    formatDocument,
    type Reference,
    type StyleID,
  } from '../citations'
  import { filterCitationReferences } from '../editor/CitationSuggester.svelte'
  import ReferenceModal from '../modals/ReferenceModal.svelte'
  import { editorBridge } from '../plugins/editorBridge'
  import { editor } from '../stores/editor.svelte'

  import {
    auditStale, citationState, filterRows, issueRows, locateFinding, verifiedReference,
    type Issue, type PanelTab, type SeverityFilter,
  } from '../stores/citationsState.svelte'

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
    onInsertCitation?: (citeSyntax: string, key: string) => void | Promise<boolean>
    onJumpToLine?: (line: number) => void | Promise<boolean>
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

  const session = $derived(citationState(docId, initialTab))
  const snapshot = $derived(session.value)
  const tab = $derived(snapshot.tab)
  const audit = $derived(snapshot.auditReport)
  const overlap = $derived(snapshot.overlapReport)
  let data = $state.raw<DocumentCitations | null>(null)
  let loading = $state(false)
  let saving = $state(false)
  let search = $state('')
  let errorText = $state('')
  let noticeText = $state('')
  let modalOpen = $state(false)
  let modalTab = $state<'manual' | 'import'>('manual')
  let editingRef = $state.raw<Reference | null>(null)
  let focusField = $state('')
  let initialKey = $state('')
  let modalError = $state('')
  let confirmDeleteKey = $state('')
  let copiedKey = $state('')
  let expanded = $state(false)
  let phrases = $state.raw<ExactPhraseQuery[] | null>(null)
  let extractingPhrases = $state(false)
  let attempted = $state(false)
  let loadSeq = 0
  let scroller = $state<HTMLDivElement>()
  let searchBox = $state<HTMLInputElement>()
  const version = $derived(Math.max(docVersion, data?.version ?? 0))
  const stale = $derived(auditStale(snapshot, version) || (!!audit && docIdOverride === undefined && editor.dirty))

  const refs = $derived(data?.library.items ?? [])
  const activeStyle = $derived<StyleID>(data?.style ?? 'apa7')
  const activeLocale = $derived(data?.locale ?? 'auto')
  const citeCounts = $derived(data?.citeCounts ?? {})
  const filteredRefs = $derived(filterCitationReferences(refs, search))

  // Compute instant client-side fallback preview if backend previews are missing for any ref.
  const computedPreviews = $derived.by(() => {
    const out = new Map<string, string>()
    for (const ref of refs) {
      const fromServer = data?.previews?.[ref.id]
      if (fromServer?.text) {
        out.set(ref.id, fromServer.text)
        continue
      }
      const res = formatDocument(
        { version: 1, items: [ref] },
        [{ raw: `[@${ref.id}]`, start: 0, end: ref.id.length + 3, items: [{ key: ref.id }] }],
        { style: activeStyle, locale: activeLocale === 'dv' ? 'dv' : 'auto' },
      )
      out.set(ref.id, res.bibliography[0]?.text || ref.title || ref.id)
    }
    return out
  })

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

  const refIndex = $derived(new Map(refs.map(ref => [ref.id, ref])))
  const filters = [
    ['all', 'All'], ['error', 'Errors'], ['warning', 'Warnings'], ['info', 'Info'], ['ignored', 'Ignored'],
  ] as const
  const rows = $derived(issueRows([
    ...(audit?.findings ?? []),
    ...(overlap?.matches ?? []).map((match): Issue => ({
      code: match.status, message: overlapLabel(match), line: match.line, excerpt: match.matchedText,
      severity: match.severity === 'high' ? 'error' : 'warning', match,
    })),
  ]))
  const active = $derived(filterRows(rows, snapshot.dismissed, 'all'))
  const closed = $derived(rows.filter(row => snapshot.dismissed[row.id]))
  const filtered = $derived(filterRows(rows, snapshot.dismissed, snapshot.filter))
  const rank = { error: 0, warning: 1, info: 2 }
  const auditRows = $derived(filtered.filter(row => !row.issue.match)
    .sort((a, b) => rank[a.issue.severity] - rank[b.issue.severity]))
  const matches = $derived(snapshot.filter === 'all'
    ? rows.filter(({ id, issue }) => issue.match && !snapshot.dismissed[id])
    : filtered.filter(row => row.issue.match))

  const fieldLabels: Record<string, string> = {
    issued: 'year', 'container-title': 'container title', 'publisher-place': 'publisher place',
  }
  const titles: Record<string, string> = {
    orphan_citation: 'Unknown citation', uncited_reference: 'Uncited reference',
    malformed_doi: 'Invalid DOI', duplicate_reference: 'Possible duplicate',
    missing_quote_locator: 'Missing quote locator', quote_mismatch: 'Quote mismatch',
    unverified_source: 'Unverified source', uncited_claim: 'Uncited claim',
  }

  function fieldLabel(f: Issue) {
    return f.code === 'malformed_doi' ? 'DOI' : fieldLabels[f.field ?? ''] ?? f.field ?? 'field'
  }

  function issueTitle(f: Issue) {
    return f.code === 'missing_field' ? 'Missing ' + fieldLabel(f) : titles[f.code] ?? f.message
  }

  $effect.pre(() => {
    const current = session
    untrack(() => {
      loadSeq++
      data = initialData?.documentId === docId ? initialData : null
      if (initialAudit && !current.value.auditReport) current.update({ auditReport: initialAudit, auditedVersion: docVersion })
      if (initialOverlap && !current.value.overlapReport) current.update({ overlapReport: initialOverlap, overlapVersion: docVersion })
      phrases = initialPhrases
      loading = attempted = expanded = modalOpen = saving = extractingPhrases = false
      search = confirmDeleteKey = errorText = noticeText = ''
      if (scroller) scroller.scrollTop = 0
    })
  })

  async function loadCitations(id: string) {
    const seq = ++loadSeq
    loading = true
    try {
      const result = await getDocumentCitations(id)
      if (seq === loadSeq && id === docId && result.version >= (data?.version ?? 0)) data = result
    } catch (err) {
      if (seq === loadSeq) errorText = errorMessage(err)
    } finally {
      if (seq === loadSeq) loading = false
    }
  }

  $effect(() => {
    void docVersion
    if (docId && isTextDoc && !initialData) void loadCitations(docId)
  })

  onMount(() => {
    if (initialData) return
    return Events.On('workspace:changed', ev => {
      const payload = ev?.data as { documentIds?: string[] } | undefined
      if (docId && payload?.documentIds?.includes(docId)) void loadCitations(docId)
    })
  })

  $effect(() => {
    if (tab === 'integrity' && !audit && !attempted && data && (refs.length || Object.keys(citeCounts).length || docBody.includes('[@'))) {
      attempted = true
      untrack(() => void runAudit())
    }
  })

  function showNotice(message: string) {
    noticeText = message
    setTimeout(() => { if (noticeText === message) noticeText = '' }, 2200)
  }

  async function savedVersion(id: string) {
    if (docIdOverride === undefined && !await editor.flush()) throw new Error('Save this document before checking citations.')
    if (id !== docId) throw new Error('Document changed.')
    return version
  }

  async function runAudit(force = false) {
    const target = session
    if (target.auditing && !force) return
    const request = ++target.auditSequence
    target.auditing = true
    errorText = ''
    try {
      const auditedVersion = await savedVersion(target.documentId)
      const auditReport = await auditDocumentCitations(target.documentId)
      if (request === target.auditSequence) target.update({ auditReport, auditedVersion, auditedAt: new Date().toISOString() })
    } catch (err) {
      if (target === session && request === target.auditSequence) errorText = errorMessage(err)
    } finally {
      if (request === target.auditSequence) target.auditing = false
    }
  }

  async function runOverlapCheck() {
    const target = session
    target.checkingOverlap = true
    errorText = ''
    try {
      const overlapVersion = await savedVersion(target.documentId)
      const overlapReport = await checkDocumentPhraseOverlap({ documentId: target.documentId })
      target.update({ overlapReport, overlapVersion, overlapAt: new Date().toISOString() })
    } catch (err) {
      if (target === session) errorText = errorMessage(err)
    } finally {
      target.checkingOverlap = false
    }
  }

  async function extractPhrases() {
    const id = docId
    extractingPhrases = true
    errorText = ''
    try {
      await savedVersion(id)
      const result = await extractDocumentExactPhrases(id, 8)
      if (id === docId) phrases = result
    } catch (err) {
      if (id === docId) errorText = errorMessage(err)
    } finally {
      if (id === docId) extractingPhrases = false
    }
  }

  function openReference(key = '', field = '', mode: 'manual' | 'import' = 'manual') {
    editingRef = refIndex.get(key) ?? null
    initialKey = key
    modalTab = mode
    focusField = field || 'title'
    modalError = ''
    modalOpen = true
  }

  function editFinding(f: Issue) {
    openReference(f.citeKey, f.code === 'malformed_doi' ? 'DOI' : f.field)
  }

  async function mutate(action: (id: string, v: number) => Promise<DocumentCitations>, message: string | (() => string)) {
    if (saving) return
    const target = session
    saving = true
    errorText = modalError = ''
    try {
      const v = await savedVersion(target.documentId)
      const result = await action(target.documentId, v)
      if (target !== session) return
      data = result
      modalOpen = false
      confirmDeleteKey = ''
      showNotice(typeof message === 'string' ? message : message())
      if (audit || tab === 'integrity') void runAudit(true)
    } catch (err) {
      if (target !== session) return
      if (modalOpen) modalError = errorMessage(err)
      else errorText = errorMessage(err)
    } finally {
      if (target === session) saving = false
    }
  }

  function saveManual(ref: Reference, editingKey: string | null) {
    return mutate(async (id, v) => {
      if (editingKey) return updateReference(id, v, editingKey, ref)
      const result = await addReference(id, v, ref)
      if (result.duplicate) throw new Error('Already in the library as @' + result.existingId)
      return result.citations
    }, editingKey ? 'Reference updated' : 'Reference added')
  }

  function importRaw(format: ReferenceFormat, raw: string) {
    let summary = ''
    return mutate(async (id, v) => {
      const result = await importReferences(id, v, format, raw)
      summary = 'Imported ' + result.added.length + (result.skipped.length ? ' · Skipped ' + result.skipped.length + ' duplicates' : '')
      return result.citations
    }, () => summary)
  }

  function changeStyle(style: StyleID, bibliography = false) {
    void mutate((id, v) => setCitationStyle(id, v, style, activeLocale, bibliography),
      bibliography ? 'Bibliography ready' : 'Citation style updated')
  }

  function markVerified(ref: Reference) {
    void mutate((id, v) => updateReference(id, v, ref.id, verifiedReference(ref)), 'Source verified')
  }

  async function insertCiteKey(key: string) {
    const id = docId
    const syntax = '[@' + key + ']'
    let ok: boolean | void
    if (onInsertCitation) ok = await onInsertCitation(syntax, key)
    else {
      const bridge = editorBridge.current
      const at = bridge?.getSelection()?.end ?? docBody.length
      ok = bridge?.documentId === id && bridge.replaceRange(at, at, syntax)
    }
    if (id !== docId) return
    if (ok === false) {
      errorText = 'Citation could not be inserted. Select an editable paragraph and try again.'
      return
    }
    showNotice('Inserted ' + syntax)
    if (audit) void runAudit(true)
  }

  async function jump(line: number, choose = false) {
    const id = docId
    const ok = line > 0 ? await onJumpToLine?.(line) : false
    if (id !== docId) return
    if (!onJumpToLine || ok === false) {
      errorText = 'Could not reach this line. Check the editor and re-run the audit.'
      return
    }
    errorText = ''
    if (choose) {
      search = ''
      session.update({ tab: 'references' })
      await tick()
      searchBox?.focus()
    }
  }

  function visitFinding(f: Issue, choose = false) {
    if (!f.line) return editFinding(f)
    const outdated = f.match ? snapshot.overlapVersion !== version || editor.dirty : stale
    return jump(outdated ? locateFinding(docBody, f) ?? 0 : f.line, choose)
  }

  function visitReference(ref: Reference) {
    const line = locateFinding(docBody, { citeKey: ref.id })
    if (line) void jump(line)
    else openReference(ref.id)
  }

  async function copyText(text: string, token: string) {
    try {
      if (!await Clipboard.SetText(text)) throw new Error('Could not copy to the clipboard.')
      copiedKey = token
      setTimeout(() => { if (copiedKey === token) copiedKey = '' }, 1600)
    } catch (err) {
      errorText = errorMessage(err)
    }
  }

  function openURL(url: string) {
    if (!/^https?:\/\//i.test(url.trim())) {
      errorText = 'Edit the source to provide an HTTP or HTTPS address.'
      return
    }
    void Browser.OpenURL(url.trim()).catch(err => { errorText = errorMessage(err) })
  }

  function selectFilter(filter: SeverityFilter) {
    session.update({ filter })
    if (scroller) scroller.scrollTop = 0
  }
</script>

{#snippet removeControl(key: string, label: boolean)}
  {#if confirmDeleteKey === key}
    <span class="confirm">
      {(citeCounts[key] ?? 0) > 0 ? 'Cited in text. Remove?' : 'Remove?'}
      <Button variant="plain" class="danger" disabled={saving}
        onclick={() => mutate((id, v) => removeReference(id, v, key, !!citeCounts[key]), 'Reference removed')}>Remove</Button>
      <Button variant="plain" onclick={() => { confirmDeleteKey = '' }}>Cancel</Button>
    </span>
  {:else}
    <Button variant="plain" title={'Remove @' + key} aria-label={'Remove @' + key} onclick={() => { confirmDeleteKey = key }}>
      {#if label}Remove{:else}<Trash2 size={14} />{/if}
    </Button>
  {/if}
{/snippet}

{#snippet finding(f: Issue, id: string)}
  {@const ref = f.citeKey ? refIndex.get(f.citeKey) : undefined}
  {@const decision = snapshot.dismissed[id]}
  {@const context = f.excerpt || ref?.title || f.message}
  {@const location = f.line ? 'Jump to line ' + f.line : 'Edit @' + f.citeKey}
  {@const visit = () => visitFinding(f)}
  <article class="entry" data-severity={f.severity}>
    <div class="heading">
      <Button variant="plain" class="subject" title={location} onclick={visit}>
        {#if f.match?.status === 'QUOTED_VERIFIED'}<Check size={15} />
        {:else if f.severity === 'error'}<CircleAlert size={15} />
        {:else if f.severity === 'warning'}<AlertTriangle size={15} />
        {:else}<Info size={15} />{/if}
        {issueTitle(f)}
      </Button>
      {#if f.citeKey}
        <Button variant="plain" class="key" title={(ref ? 'Edit @' : 'Add @') + f.citeKey} disabled={loading && !data}
          onclick={() => editFinding(f)}>@{f.citeKey}</Button>
      {/if}
      {#if f.line}
        <Button variant="plain" class="location" title={location} onclick={visit}>Line {f.line}<ArrowUpRight size={12} /></Button>
      {/if}
    </div>
    <Button variant="plain" class="excerpt {f.match ? 'quote' : ''}" title={location} dir="auto" data-selectable onclick={visit}>{context}</Button>
    {#if f.match}
      <p>{sourceKindLabel(f.match.sourceKind)} · <bdi dir="auto">{f.match.sourceTitle}</bdi> · {f.match.wordCount} words</p>
    {:else if f.code === 'duplicate_reference'}
      <p dir="auto">{f.message}</p>
    {:else if f.code === 'malformed_doi' && ref?.DOI}
      <p dir="auto">{ref.DOI}</p>
    {/if}
    <div class="actions">
      {#if decision}
        <span>{decision.status === 'resolved' ? 'Resolved' : 'Ignored'}</span>
        <Button variant="plain" class="action end" onclick={() => session.decide(id)}><Undo2 size={13} />Restore</Button>
      {:else}
        {#if f.code === 'uncited_reference' && ref}
          <Button variant="plain" class="action" onclick={() => insertCiteKey(ref.id)}>Insert [@{ref.id}]</Button>
          {@render removeControl(ref.id, true)}
        {:else if f.code === 'unverified_source' && ref}
          <Button variant="plain" class="action" disabled={saving} onclick={() => markVerified(ref)}>Mark verified</Button>
          {#if ref.URL}
            <Button variant="plain" onclick={() => openURL(ref.URL!)}>Open URL<ExternalLink size={11} /></Button>
          {/if}
        {:else if f.match || f.code === 'uncited_claim' || f.code === 'quote_mismatch' || f.code === 'missing_quote_locator'}
          <Button variant="plain" class="action" onclick={visit}>Jump</Button>
          {#if !f.match && f.line}
            <Button variant="plain" title="Choose a reference for this paragraph" onclick={() => visitFinding(f, true)}>Insert cite</Button>
          {/if}
        {:else if f.citeKey}
          <Button variant="plain" class="action" title={(ref ? 'Edit @' : 'Add @') + f.citeKey} disabled={loading && !data}
            onclick={() => editFinding(f)}>
            {#if !ref}Add @{f.citeKey}
            {:else if f.field || f.code === 'malformed_doi'}Edit {fieldLabel(f)}
            {:else}Edit @{f.citeKey}{/if}
          </Button>
          {#if f.line}<Button variant="plain" onclick={visit}>Jump</Button>{/if}
        {/if}
        <Button variant="plain" class="end" onclick={() => session.decide(id, 'ignored')}>Ignore</Button>
        <Button variant="plain" class="resolve" title="Mark resolved" aria-label="Mark resolved" onclick={() => session.decide(id, 'resolved')}><Check size={15} /></Button>
      {/if}
    </div>
  </article>
{/snippet}

<section class="citations-panel" dir="ltr" lang="en" aria-label="Citations and Academic Integrity">
  {#if !isTextDoc || !docId}
    <div class="empty"><BookMarked size={20} />Open a document to manage citations.</div>
  {:else}
    <header>
      <div class="toolbar">
        <Select class="style-select" label="Citation style" title={STYLES.find(item => item.id === activeStyle)?.label}
          value={activeStyle} disabled={saving} onchange={e => changeStyle(e.currentTarget.value as StyleID)}>
          {#each STYLES as item (item.id)}
            <option value={item.id}>{item.shortLabel}</option>
          {/each}
        </Select>
        <Button variant="plain" title="Add reference" onclick={() => openReference()}><Plus size={14} />Add</Button>
        <Button variant="plain" title="Import or export references" onclick={() => openReference('', '', 'import')}><FileUp size={14} />Import</Button>
        <Button variant="plain" title="Insert bibliography block" disabled={saving} onclick={() => changeStyle(activeStyle, true)}>
          <ListEnd size={14} />Bibliography
        </Button>
      </div>
      <nav aria-label="Citations views">
        <Button variant="plain" aria-pressed={tab === 'references'} onclick={() => session.update({ tab: 'references' })}>References <span>{refs.length}</span></Button>
        <Button variant="plain" aria-pressed={tab === 'integrity'} onclick={() => session.update({ tab: 'integrity' })}>
          Integrity {#if audit || overlap}<span>{active.length}</span>{/if}
        </Button>
      </nav>
    </header>

    {#if errorText}
      <div class="notice error" role="alert">{errorText}<Button variant="plain" onclick={() => { errorText = '' }}>Dismiss</Button></div>
    {:else if noticeText}
      <div class="notice" role="status">{noticeText}</div>
    {/if}

    {#if tab === 'references'}
      <div class="search-bar">
        <label><Search size={15} />
          <Input type="search" dir="auto" placeholder="Search key, author or title" aria-label="Filter references"
            bind:ref={searchBox} bind:value={search} />
        </label>
      </div>
      <div class="refs-scroll panel-scroll">
        {#each filteredRefs as ref (ref.id)}
          {@const count = citeCounts[ref.id] ?? 0}
          {@const preview = computedPreviews.get(ref.id) || ref.title}
          {@const provenance = provenanceLabel(ref)}
          <article class="entry reference">
            <div class="heading">
              <Button variant="plain" class="key" title={'Edit @' + ref.id} onclick={() => openReference(ref.id)}>@{ref.id}</Button>
              <span class="end">{provenance}</span>
              {#if count}
                <Button variant="plain" title="Jump to first citation" onclick={() => visitReference(ref)}>{count} {count === 1 ? 'cite' : 'cites'}<ArrowUpRight size={12} /></Button>
              {:else}<span>Uncited</span>{/if}
            </div>
            <Button variant="plain" class="excerpt" dir="auto" data-selectable title={count ? 'Jump to first citation' : 'Edit reference'}
              onclick={() => visitReference(ref)}>{preview}</Button>
            <div class="actions">
              <Button variant="plain" class="action" title={'Insert [@' + ref.id + ']'} onclick={() => insertCiteKey(ref.id)}><Quote size={13} />Insert</Button>
              <Button variant="plain" class="end" title="Edit reference" aria-label={'Edit @' + ref.id} onclick={() => openReference(ref.id)}><Pencil size={14} /></Button>
              <Button variant="plain" title="Copy formatted reference" aria-label={'Copy formatted ' + ref.id} onclick={() => copyText(preview, ref.id)}>
                {#if copiedKey === ref.id}<Check size={14} />{:else}<Copy size={14} />{/if}
              </Button>
              {@render removeControl(ref.id, false)}
            </div>
          </article>
        {:else}
          <div class="empty">{loading ? 'Loading references…' : refs.length ? 'No matching references.' : 'Add or import your first reference.'}</div>
        {/each}
      </div>
    {:else}
      <div class="audit-header">
        <div class="heading">
          <h3>Citation audit</h3>
          {#if !stale}
            <Button variant="plain" class="end" disabled={session.auditing} onclick={() => runAudit()}>
              <RefreshCw size={12} />{session.auditing ? 'Checking…' : audit ? 'Re-run' : 'Run audit'}
            </Button>
          {/if}
        </div>
        {#if stale}
          <div class="stale">Document edited since last audit ·
            <Button variant="plain" class="action" disabled={session.auditing} onclick={() => runAudit()}>{session.auditing ? 'Checking…' : 'Re-run'}</Button>
          </div>
        {/if}
        {#if audit || overlap}
          <div class="filters">
            {#each filters as [value, label] (value)}
              <Button variant="plain" aria-pressed={snapshot.filter === value} onclick={() => selectFilter(value)}>
                {label} {filterRows(rows, snapshot.dismissed, value).length}
              </Button>
            {/each}
          </div>
        {/if}
      </div>
      <div class="panel-scroll" bind:this={scroller}>
        {#if snapshot.filter !== 'ignored'}
          {#each auditRows as { issue, id } (id)}
            {@render finding(issue, id)}
          {:else}
            {#if !audit}
              <p class="empty">{session.auditing ? 'Checking citations…' : 'Check references, quotations and uncited claims offline.'}</p>
            {:else if !filtered.length}
              <p class="empty">{snapshot.filter === 'all' ? 'No active issues.' : 'No issues match this filter.'}</p>
            {/if}
          {/each}

          <section class="secondary">
            <div class="heading">
              <h3>Local Source Overlap</h3>
              <Button variant="plain" class="action end" disabled={session.checkingOverlap} onclick={runOverlapCheck}>
                {session.checkingOverlap ? 'Checking…' : overlap ? 'Re-check' : 'Check'}
              </Button>
            </div>
            <p>{overlap?.scopeDisclaimer || OVERLAP_SCOPE_DISCLAIMER}</p>
            {#if overlap}
              <p>{overlap.sourcesScanned} local sources · {overlap.verifiedCount} verified
                {#if snapshot.overlapVersion !== version} · Document edited{/if}</p>
              {#each matches as { issue, id } (id)}
                {@render finding(issue, id)}
              {:else}
                <p>No matching spans.</p>
              {/each}
            {/if}
          </section>

          <section class="secondary">
            <div class="heading">
              <h3>Web Check Phrases</h3>
              <Button variant="plain" class="action end" disabled={extractingPhrases} onclick={extractPhrases}>
                {extractingPhrases ? 'Extracting…' : phrases ? 'Refresh' : 'Extract'}
              </Button>
            </div>
            <p>Only Search sends a phrase to the web.</p>
            {#if phrases}
              {#each phrases as item, i (i)}
                <article class="entry">
                  <Button variant="plain" class="excerpt" dir="auto" data-selectable onclick={() => jump(item.line)}>{item.query}</Button>
                  <div class="actions">
                    <Button variant="plain" onclick={() => jump(item.line)}>Line {item.line}<ArrowUpRight size={12} /></Button>
                    <Button variant="plain" class="end" aria-label="Copy phrase" onclick={() => copyText(item.query, 'phrase:' + i)}>
                      <CopyLabel size={13} copied={copiedKey === 'phrase:' + i} />
                    </Button>
                    <Button variant="plain" title="Search Google in your browser" onclick={() => openURL('https://www.google.com/search?q=' + encodeURIComponent(item.query))}>
                      <ExternalLink size={13} />Search
                    </Button>
                  </div>
                </article>
              {:else}<p>No phrases found.</p>{/each}
            {/if}
          </section>
        {/if}

        {#if snapshot.filter === 'ignored' || closed.length}
          {@const ignored = snapshot.filter === 'ignored'}
          <section class="secondary">
            <div class="heading">
              {#if ignored}
                <h3>Ignored ({filtered.length})</h3>
              {:else}
                <Button variant="plain" class="subject" aria-expanded={expanded} onclick={() => { expanded = !expanded }}>
                  <ChevronRight size={14} />Resolved / Ignored ({closed.length})
                </Button>
              {/if}
              {#if ignored ? filtered.length : closed.length}
                <Button variant="plain" class="action end" onclick={() => session.restoreAll(ignored)}>Restore all</Button>
              {/if}
            </div>
            {#if ignored || expanded}
              {#each ignored ? filtered : closed as { issue, id } (id)}
                {@render finding(issue, id)}
              {:else}<p>No ignored issues.</p>{/each}
            {/if}
          </section>
        {/if}
      </div>
    {/if}
  {/if}
</section>

<ReferenceModal open={modalOpen} initialTab={modalTab} {editingRef} {initialKey} {focusField}
  {activeStyle} {activeLocale} existingRefs={refs} busy={saving} errorMessage={modalError}
  onSaveManual={saveManual} onImportRaw={importRaw} onExport={format => exportReferences(docId, format)}
  onClose={() => { modalOpen = false; modalError = '' }} />

<style>
  .citations-panel {
    display: flex;
    flex: 1 1 0;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    overflow: hidden;
    background: var(--chrome);
    color: var(--ink);
    font-size: var(--fs-12);
    line-height: 1.5;
    font-variant-numeric: tabular-nums;
    container-type: inline-size;
  }
  .citations-panel :global(button.ui-button) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: transparent;
    border: none;
    padding: 3px 6px;
    min-block-size: 25px;
    gap: 4px;
    max-inline-size: 100%;
    border-radius: var(--r-chip);
    color: var(--muted);
    font-size: inherit;
    white-space: normal;
    overflow-wrap: anywhere;
    cursor: pointer;
  }
  .citations-panel :global(button.ui-button:is(:hover, :focus-visible):enabled) {
    outline: none;
    background: var(--hover);
    color: var(--ink);
  }
  .citations-panel :global(button.ui-button:disabled) { cursor: default; }
  .citations-panel :global(button.ui-button.action) { color: var(--accent); font-weight: 600; }
  .citations-panel :global(button.ui-button.danger), .error { color: var(--danger); }
  .toolbar, .heading, .actions, nav, .filters, .notice, .confirm, .stale {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 4px;
    min-inline-size: 0;
  }
  .citations-panel :global(.end), .citations-panel :global(.location) { margin-inline-start: auto; }
  header { flex: none; padding: 10px 12px 0; }
  .toolbar { gap: 2px; margin-block-end: 10px; }
  .toolbar :global(button) { padding-inline: 5px; min-block-size: 29px; color: var(--ink); white-space: nowrap; }
  .toolbar :global(.style-select) {
    flex: 1 1 70px;
    min-inline-size: 70px;
    inline-size: 0;
    min-block-size: 29px;
    font-size: var(--fs-12);
    padding: 3px 5px;
    margin-inline-end: 3px;
    border-color: var(--line);
    background-color: var(--paper);
    color: var(--ink);
    text-overflow: ellipsis;
    cursor: pointer;
  }
  .toolbar :global(.style-select:focus-visible) { outline: none; border-color: var(--accent); }
  nav { padding: 3px; background: var(--pill); border-radius: var(--r-control); }
  nav :global(button.ui-button) { flex: 1; gap: 7px; min-block-size: 27px; justify-content: center; }
  nav :global(button.ui-button[aria-pressed='true']) {
    background: var(--elevated);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }
  nav span { color: var(--muted); font-size: var(--fs-11); font-weight: 500; }
  .notice { padding: 6px 14px; overflow-wrap: anywhere; justify-content: space-between; }
  .search-bar {
    flex: none;
    padding: 11px 12px;
    border-block-end: 1px solid var(--line);
  }
  .search-bar label {
    display: flex;
    align-items: center;
    padding-inline: 9px;
    background: var(--paper);
    border: 1px solid var(--line);
    border-radius: var(--r-control);
  }
  .search-bar label:focus-within { border-color: var(--accent); }
  .search-bar :global(input[type='search']) {
    flex: 1;
    min-inline-size: 0;
    min-block-size: var(--h-compact);
    padding: 0;
    border: 0;
    font-size: var(--fs-13);
    color: var(--ink);
    background: transparent;
    outline: none;
    box-shadow: none;
  }
  .panel-scroll {
    flex: 1 1 0;
    min-block-size: 0;
    min-inline-size: 0;
    overflow-y: auto;
    overflow-x: hidden;
    overscroll-behavior: contain;
    padding-block-end: 20px;
  }
  .audit-header { flex: none; padding: 12px 14px 10px; border-block-end: 1px solid var(--line); }
  h3 { font-size: var(--fs-13); font-weight: 600; color: var(--ink); margin: 0; }
  .stale { color: var(--muted); margin-block: 2px; }
  .filters { margin: 6px -3px 0; gap: 2px; justify-content: space-between; }
  .filters :global(button) {
    font-size: var(--fs-11);
    white-space: nowrap;
    padding-inline: 7px;
    border-radius: var(--r-pill);
    min-block-size: 24px;
    background: var(--surface);
  }
  .filters :global(button[aria-pressed='true']) { color: var(--accent); background: var(--selection); }
  .entry { flex: none; padding: 12px 15px 10px; }
  .entry + .entry { margin-block-start: var(--ui-row-gap); }
  .entry + .entry, .secondary { border-block-start: 1px solid var(--line); }
  .entry:hover { background: color-mix(in srgb, var(--paper) 55%, transparent); }
  .heading { color: var(--muted); gap: 6px; }
  .heading :global(.subject) {
    justify-content: flex-start;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 600;
    text-align: start;
    gap: 6px;
    padding-inline: 3px;
    margin-inline-start: -3px;
  }
  .heading :global(.subject svg) { color: var(--muted); }
  .heading :global(.subject[aria-expanded='true'] svg) { transform: rotate(90deg); }
  [data-severity='error'] .heading :global(.subject svg) { color: var(--danger); }
  .heading :global(.key) {
    padding: 2px 5px;
    min-block-size: 20px;
    color: var(--accent);
    background: var(--surface);
    font: 500 var(--fs-11)/1.45 var(--mono-font);
  }
  .heading :global(.location), .reference .heading { font-size: var(--fs-11); }
  .heading :global(.location) { padding-inline: 4px; margin-inline-end: -4px; white-space: nowrap; }
  .entry :global(.excerpt) {
    display: block;
    text-align: start;
    inline-size: 100%;
    padding: 3px 0;
    line-height: 1.55;
    font-weight: 400;
  }
  .entry :global(.excerpt:is(:hover, :focus-visible):enabled) { background: transparent; color: var(--accent); }
  .entry :global(.excerpt:dir(rtl)) { font-size: var(--fs-15); line-height: 1.85; }
  .entry :global(button.ui-button.quote) { display: block; text-align: start; color: var(--ink); padding: 5px 8px; border-radius: var(--r-control); background: var(--surface); }
  .entry :global(button.ui-button.quote:is(:hover, :focus-visible):enabled) { background: var(--selection); color: var(--ink); }
  .reference :global(.excerpt) { color: var(--ink); }
  .actions { margin: 4px -6px 0; gap: 2px; color: var(--muted); }
  .actions :global(button) { min-block-size: 26px; }
  .actions :global(.resolve) { color: var(--quiet); }
  .reference:not(:hover, :focus-within) .actions :global(button:not(.action, .danger)) { color: var(--quiet); }
  .confirm { margin-inline-start: auto; }
  .secondary { padding: 14px 15px; }
  .secondary .entry { margin-inline: -15px; padding-block-end: 5px; }
  .secondary .entry + .entry { margin-block-start: 6px; }
  p { margin: 4px 0 0; color: var(--muted); overflow-wrap: anywhere; }
  .empty { padding: 24px 20px; display: flex; justify-content: center; gap: 8px; text-align: center; color: var(--muted); }

  @container (max-width: 365px) {
    .toolbar :global(button) { font-size: var(--fs-11); padding-inline: 4px; }
    .filters :global(button) { padding-inline: 5px; }
  }
</style>
