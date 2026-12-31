<script module lang="ts">
  import type { Name, Reference, ReferenceType } from '../citations'

  export const REFERENCE_TYPES: ReadonlyArray<{ id: ReferenceType; label: string }> = [
    { id: 'article-journal', label: 'Journal Article' },
    { id: 'book', label: 'Book' },
    { id: 'chapter', label: 'Book Chapter' },
    { id: 'paper-conference', label: 'Conference Paper' },
    { id: 'webpage', label: 'Webpage' },
    { id: 'thesis', label: 'Thesis / Dissertation' },
    { id: 'report', label: 'Report' },
    { id: 'article-newspaper', label: 'Newspaper Article' },
    { id: 'dataset', label: 'Dataset' },
    { id: 'misc', label: 'Other / Misc' },
  ]

  export function formatAuthorsInput(names?: Name[]): string {
    if (!names?.length) return ''
    return names
      .map(n => {
        if (n.literal) return n.literal
        const particle = n['non-dropping-particle'] ? n['non-dropping-particle'] + ' ' : ''
        if (n.family && n.given) return `${particle}${n.family}, ${n.given}`
        return particle + (n.family || n.given || '')
      })
      .filter(Boolean)
      .join('\n')
  }

  export function parseAuthorsInput(raw: string): Name[] {
    const entries = raw
      .split(/\n|;/)
      .map(s => s.trim())
      .filter(Boolean)
    return entries.map(entry => {
      if (entry.includes(',')) {
        const [familyPart, ...rest] = entry.split(',')
        const family = (familyPart ?? '').trim()
        const given = rest.join(',').trim()
        if (family && given) return { family, given }
        return { literal: entry }
      }
      // Single-word or institutional / Thaana multi-word fallback: split last word as family only for Latin multi-word personal names?
      // Keep comma-separated for personal names and literal for institutions/single tokens, or split last space if 2-3 Latin words.
      const parts = entry.split(/\s+/)
      if (parts.length >= 2 && parts.length <= 3 && !/[\u0780-\u07BF]/.test(entry)) {
        return {
          given: parts.slice(0, -1).join(' '),
          family: parts[parts.length - 1]!,
        }
      }
      return { literal: entry }
    })
  }
</script>

<script lang="ts">
  import { dhivehiFeature } from '../dhivehi/feature.svelte'
  import CopyLabel from '../components/CopyLabel.svelte'
  import { Button, Input, Modal, Select, Textarea } from '../ui'
  import { Download, FileUp } from '@lucide/svelte'
  import { tick } from 'svelte'
  import { Clipboard } from '../core/runtime'
  import {
    cleanDOI,
    dateYearString,
    formatBibTeX,
    formatDocument,
    formatRIS,
    generateCiteKey,
    parseBibTeX,
    parseRIS,
    type StyleID,
  } from '../citations'
  import type { ExportReferenceFormat, ReferenceFormat } from '../api/citations'

  type ModalTab = 'manual' | 'import'

  let {
    open,
    initialTab = 'manual',
    editingRef = null,
    initialKey = '',
    focusField = '',
    activeStyle = 'apa7',
    activeLocale = 'auto',
    existingRefs = [],
    busy = false,
    errorMessage = '',
    onSaveManual,
    onImportRaw,
    onExport,
    onClose,
  }: {
    open: boolean
    initialTab?: ModalTab
    editingRef?: Reference | null
    initialKey?: string
    focusField?: string
    activeStyle?: StyleID
    activeLocale?: string
    existingRefs?: readonly Reference[]
    busy?: boolean
    errorMessage?: string
    onSaveManual: (ref: Reference, editingKey: string | null) => void | Promise<void>
    onImportRaw: (format: ReferenceFormat, raw: string) => void | Promise<void>
    onExport?: (format: ExportReferenceFormat) => Promise<string>
    onClose: () => void
  } = $props()

  let tab = $state<ModalTab>('manual')
  let refId = $state('')
  let refType = $state<ReferenceType>('article-journal')
  let title = $state('')
  let authorsText = $state('')
  let yearText = $state('')
  let containerTitle = $state('')
  let volume = $state('')
  let issue = $state('')
  let page = $state('')
  let publisher = $state('')
  let publisherPlace = $state('')
  let doi = $state('')
  let url = $state('')
  let language = $state('en')
  let localError = $state('')

  // Import / Export state
  let importFormat = $state<ReferenceFormat>('auto')
  let importRaw = $state('')
  let exportFormat = $state<ExportReferenceFormat>('bibtex')
  let exportOutput = $state('')
  let copiedExport = $state(false)

  $effect(() => {
    if (!open) return
    tab = editingRef ? 'manual' : initialTab
    localError = ''
    copiedExport = false
    if (editingRef) {
      refId = editingRef.id ?? ''
      refType = (editingRef.type || 'article-journal') as ReferenceType
      title = editingRef.title ?? ''
      authorsText = formatAuthorsInput(editingRef.author)
      yearText = dateYearString(editingRef.issued) || editingRef.issued?.raw || ''
      containerTitle = editingRef['container-title'] ?? ''
      volume = editingRef.volume ?? ''
      issue = editingRef.issue ?? ''
      page = editingRef.page ?? ''
      publisher = editingRef.publisher ?? ''
      publisherPlace = editingRef['publisher-place'] ?? ''
      doi = editingRef.DOI ?? ''
      url = editingRef.URL ?? ''
      language = editingRef.language || 'auto'
    } else {
      refId = initialKey
      refType = 'article-journal'
      title = ''
      authorsText = ''
      yearText = ''
      containerTitle = ''
      volume = ''
      issue = ''
      page = ''
      publisher = ''
      publisherPlace = ''
      doi = ''
      url = ''
      language = activeLocale === 'dv' ? 'dv' : 'en'
    }
  })

  let manualForm = $state<HTMLFormElement>()
  $effect(() => {
    const form = manualForm
    const name = focusField === 'year' ? 'issued' : focusField
    if (!open || !form || !name) return
    // Wait for the native dialog's initial focus before moving to the repair field.
    void tick().then(() => {
      const field = form.elements.namedItem(name)
      if (form.isConnected && field instanceof HTMLElement) field.focus()
    })
  })

  const draftRef = $derived.by((): Reference => {
    const authors = parseAuthorsInput(authorsText)
    const trimmedYear = yearText.trim()
    const numYear = /^\d{4}$/.test(trimmedYear) ? Number(trimmedYear) : 0
    const issued = numYear > 0 ? { 'date-parts': [[numYear]] } : trimmedYear ? { raw: trimmedYear } : undefined
    // A single-field repair must retain richer CSL metadata, dates and author names.
    const original = editingRef
    const base: Reference = {
      ...original,
      id: refId.trim(),
      type: refType,
      title: title.trim(),
      author: original && authorsText === formatAuthorsInput(original.author)
        ? original.author : authors.length ? authors : undefined,
      issued: original && trimmedYear === (dateYearString(original.issued) || original.issued?.raw || '')
        ? original.issued : issued,
      'container-title': containerTitle.trim() || undefined,
      volume: volume.trim() || undefined,
      issue: issue.trim() || undefined,
      page: page.trim() || undefined,
      publisher: publisher.trim() || undefined,
      'publisher-place': publisherPlace.trim() || undefined,
      DOI: cleanDOI(doi.trim()) || undefined,
      URL: url.trim() || undefined,
      language: language && language !== 'auto' ? language : undefined,
    }
    return base
  })

  const previewKey = $derived.by(() => {
    if (draftRef.id) return draftRef.id
    const existingSet = new Set(existingRefs.map(r => r.id))
    return generateCiteKey(draftRef, existingSet)
  })

  const livePreview = $derived.by(() => {
    if (!draftRef.title && !draftRef.author?.length && !draftRef.DOI && !draftRef.URL) return null
    const sampleRef: Reference = { ...draftRef, id: previewKey }
    const formatted = formatDocument(
      { version: 1, items: [sampleRef] },
      [{ raw: `[@${previewKey}]`, start: 0, end: previewKey.length + 3, items: [{ key: previewKey }] }],
      { style: activeStyle, locale: activeLocale === 'dv' || language === 'dv' ? 'dv' : 'en' },
    )
    return formatted.bibliography[0] ?? null
  })

  const parsedImportPreview = $derived.by(() => {
    const raw = importRaw.trim()
    if (!raw) return { format: '', refs: [] as Reference[], error: '' }
    let detected = importFormat
    if (detected === 'auto') {
      if (raw.startsWith('[') || raw.startsWith('{')) detected = 'csl-json'
      else if (/^TY\s{2}-/m.test(raw)) detected = 'ris'
      else detected = 'bibtex'
    }
    try {
      if (detected === 'bibtex') {
        return { format: 'BibTeX', refs: parseBibTeX(raw), error: '' }
      }
      if (detected === 'ris') {
        return { format: 'RIS', refs: parseRIS(raw), error: '' }
      }
      const parsed = JSON.parse(raw) as unknown
      const list = Array.isArray(parsed)
        ? (parsed as Reference[])
        : parsed && typeof parsed === 'object' && Array.isArray((parsed as { items?: unknown }).items)
          ? ((parsed as { items: Reference[] }).items)
          : parsed && typeof parsed === 'object'
            ? [parsed as Reference]
            : []
      return { format: 'CSL-JSON', refs: list, error: '' }
    } catch (err) {
      return { format: detected.toUpperCase(), refs: [] as Reference[], error: err instanceof Error ? err.message : 'Invalid syntax' }
    }
  })

  const localExportPreview = $derived.by(() => {
    if (exportOutput) return exportOutput
    const items = [...existingRefs]
    if (exportFormat === 'bibtex') return formatBibTeX(items)
    if (exportFormat === 'ris') return formatRIS(items)
    return JSON.stringify(items, null, 2)
  })

  async function refreshExport(fmt: ExportReferenceFormat) {
    exportFormat = fmt
    exportOutput = ''
    if (onExport) {
      try {
        exportOutput = await onExport(fmt)
      } catch {
        exportOutput = ''
      }
    }
  }

  async function copyExport() {
    const text = localExportPreview
    if (!text) return
    try {
      await Clipboard.SetText(text)
    } catch {
      await navigator.clipboard?.writeText(text)
    }
    copiedExport = true
    setTimeout(() => { copiedExport = false }, 1800)
  }

  function downloadExport() {
    const text = localExportPreview
    if (!text) return
    const ext = exportFormat === 'bibtex' ? 'bib' : exportFormat === 'ris' ? 'ris' : 'json'
    const blob = new Blob([text], { type: 'text/plain;charset=utf-8' })
    const href = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = href
    link.download = `references.${ext}`
    link.click()
    URL.revokeObjectURL(href)
  }

  async function submitManual(event: SubmitEvent) {
    event.preventDefault()
    localError = ''
    if (!draftRef.title && !draftRef.author?.length && !draftRef.DOI && !draftRef.URL) {
      localError = 'Enter at least a title, author, DOI, or URL.'
      return
    }
    await onSaveManual(draftRef, editingRef?.id ?? null)
  }

  async function submitImport() {
    localError = ''
    if (!importRaw.trim()) {
      localError = 'Paste BibTeX, RIS, or CSL-JSON references to import.'
      return
    }
    await onImportRaw(importFormat, importRaw)
  }
</script>

{#if open}
  <Modal title={editingRef ? 'Edit Reference' : 'Add Reference'} size="wide" onclose={onClose}>
    <div class="ref-modal" dir="ltr" lang="en">
      {#if !editingRef}
        <div class="tabs" role="tablist" aria-label="Reference entry mode">
          <Button variant="ghost" size="sm"
            role="tab"
            aria-selected={tab === 'manual'}
            onclick={() => { tab = 'manual'; localError = '' }}
          >Manual Entry</Button>
          <Button variant="ghost" size="sm"
            role="tab"
            aria-selected={tab === 'import'}
            onclick={() => { tab = 'import'; localError = '' }}
          >Import / Export</Button>
        </div>
      {/if}

      {#if localError || errorMessage}
        <p class="error-banner" role="alert">{localError || errorMessage}</p>
      {/if}

      {#if tab === 'manual'}
        <form bind:this={manualForm} id="manual-ref-form" class="manual-form" onsubmit={submitManual}>
          <div class="grid two">
            <label class="field">
              <span>Type</span>
              <Select bind:value={refType}>
                {#if !REFERENCE_TYPES.some(t => t.id === refType)}<option value={refType}>{refType}</option>{/if}
                {#each REFERENCE_TYPES as item (item.id)}
                  <option value={item.id}>{item.label}</option>
                {/each}
              </Select>
            </label>
            <label class="field">
              <span>Citekey</span>
              <Input
                type="text"
                dir="ltr"
                name="id"
                bind:value={refId}
                placeholder={previewKey || 'Auto-generated'} />
            </label>
          </div>

          <label class="field">
            <span>Title</span>
            <Input
              type="text"
              dir="auto"
              name="title"
              bind:value={title}
              placeholder="Title of the source" />
          </label>

          <div class="grid authors-row">
            <label class="field">
              <span>Authors (one per line: Family, Given)</span>
              <Textarea
                rows={3}
                dir="auto"
                name="author"
                bind:value={authorsText}
                placeholder={"Smith, Jane Anne\nHassan, Amina"} />
            </label>
            <div class="side-fields">
              <label class="field">
                <span>Year</span>
                <Input type="text" dir="ltr" name="issued" bind:value={yearText} placeholder="2024" />
              </label>
              <label class="field">
                <span>Language</span>
                <Select bind:value={language}>
                  {#if !['en', 'dv', 'auto'].includes(language)}<option value={language}>{language}</option>{/if}
                  <option value="en">English (LTR)</option>
                  {#if dhivehiFeature.enabled || language === 'dv'}
                    <option value="dv">Dhivehi (RTL)</option>
                  {/if}
                  <option value="auto">Automatic</option>
                </Select>
              </label>
            </div>
          </div>

          <label class="field">
            <span>Journal / Book / Container Title</span>
            <Input
              type="text"
              dir="auto"
              name="container-title"
              bind:value={containerTitle}
              placeholder="Marine Ecology Progress Series" />
          </label>

          <div class="grid three">
            <label class="field">
              <span>Volume</span>
              <Input type="text" dir="ltr" bind:value={volume} placeholder="12" />
            </label>
            <label class="field">
              <span>Issue</span>
              <Input type="text" dir="ltr" bind:value={issue} placeholder="3" />
            </label>
            <label class="field">
              <span>Pages</span>
              <Input type="text" dir="ltr" bind:value={page} placeholder="45-52" />
            </label>
          </div>

          <div class="grid two">
            <label class="field">
              <span>Publisher</span>
              <Input type="text" dir="auto" name="publisher" bind:value={publisher} placeholder="Ocean Press" />
            </label>
            <label class="field">
              <span>Publisher Place</span>
              <Input type="text" dir="auto" name="publisher-place" bind:value={publisherPlace} placeholder="Malé" />
            </label>
          </div>

          <div class="grid two">
            <label class="field">
              <span>DOI</span>
              <Input type="text" dir="ltr" name="DOI" bind:value={doi} placeholder="10.1000/coral.2024.01" />
            </label>
            <label class="field">
              <span>URL</span>
              <Input type="url" dir="ltr" name="URL" bind:value={url} placeholder="https://example.org/study" />
            </label>
          </div>

          {#if livePreview}
            <div class="preview-card" data-selectable>
              <div class="preview-head">
                <span>Formatted preview</span>
                <span class="citekey">@{previewKey}</span>
              </div>
              <p class="preview-text" dir={livePreview.dir === 'rtl' ? 'rtl' : 'ltr'}>{livePreview.text}</p>
            </div>
          {/if}
        </form>
      {:else}
        <div class="io-stack">
          <section class="io-card">
            <div class="io-head">
              <h3>Import references</h3>
              <Select label="Import format" bind:value={importFormat}>
                <option value="auto">Auto-detect</option>
                <option value="bibtex">BibTeX</option>
                <option value="ris">RIS</option>
                <option value="csl-json">CSL-JSON</option>
              </Select>
            </div>
            <Textarea
              class="io-input"
              rows={7}
              dir="auto"
              bind:value={importRaw}
              placeholder={"@article{smith2024coral,\n  author = {Smith, Jane},\n  title = {Coral Reef Resilience},\n  journal = {Marine Ecology},\n  year = {2024}\n}"} />
            {#if importRaw.trim()}
              <div class="parse-status">
                {#if parsedImportPreview.error}
                  <span class="parse-err">{parsedImportPreview.format}: {parsedImportPreview.error}</span>
                {:else}
                  <span class="parse-ok">
                    Detected {parsedImportPreview.format} · {parsedImportPreview.refs.length}
                    {parsedImportPreview.refs.length === 1 ? 'reference' : 'references'} ready
                  </span>
                {/if}
              </div>
              {#if parsedImportPreview.refs.length > 0}
                <div class="parsed-list-scroll">
                  <ul class="parsed-list">
                    {#each parsedImportPreview.refs.slice(0, 8) as ref, idx (ref.id || idx)}
                      <li>
                        <span class="citekey">@{ref.id || 'auto'}</span>
                        <span class="parsed-title" dir="auto">{ref.title || 'Untitled'}</span>
                        <span class="parsed-year">{dateYearString(ref.issued) || 'n.d.'}</span>
                      </li>
                    {/each}
                  </ul>
                </div>
              {/if}
            {/if}
          </section>

          <section class="io-card">
            <div class="io-head">
              <h3>Export library ({existingRefs.length})</h3>
              <div class="export-controls">
                <Select
                  label="Export format"
                  value={exportFormat}
                  onchange={event => void refreshExport(event.currentTarget.value as ExportReferenceFormat)}
                >
                  <option value="bibtex">BibTeX (.bib)</option>
                  <option value="ris">RIS (.ris)</option>
                  <option value="csl-json">CSL-JSON (.json)</option>
                </Select>
                <Button variant="ghost" size="sm" disabled={!existingRefs.length} aria-label="Copy references" onclick={() => void copyExport()}>
                  <CopyLabel copied={copiedExport} />
                </Button>
                <Button variant="ghost" size="sm" disabled={!existingRefs.length} onclick={downloadExport}>
                  <Download size={14} strokeWidth={1.75} />Save
                </Button>
              </div>
            </div>
            <Textarea
              class="io-output"
              rows={5}
              readonly
              dir="ltr"
              data-selectable
              value={existingRefs.length ? localExportPreview : 'No references in this document yet.'} />
          </section>
        </div>
      {/if}
    </div>

    {#snippet footer()}
      <Button variant="ghost" onclick={onClose}>Cancel</Button>
      {#if tab === 'manual'}
        <Button variant="primary" type="submit" form="manual-ref-form" disabled={busy}>
          {busy ? 'Saving…' : editingRef ? 'Save Changes' : 'Add Reference'}
        </Button>
      {:else}
        <Button variant="primary"
          disabled={busy || !importRaw.trim() || parsedImportPreview.refs.length === 0}
          onclick={() => void submitImport()}
        >
          <FileUp size={14} strokeWidth={1.75} />
          {busy ? 'Importing…' : `Import ${parsedImportPreview.refs.length || ''}`.trim()}
        </Button>
      {/if}
    {/snippet}
  </Modal>
{/if}

<style>
  .ref-modal {
    display: flex;
    flex-direction: column;
    gap: 14px;
    min-inline-size: 0;
  }
  .tabs {
    position: sticky;
    inset-block-start: -4px;
    z-index: var(--z-sticky);
    display: flex;
    gap: 4px;
    padding: 3px;
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .tabs :global(button) { flex: 1; padding-inline: 4px; white-space: normal; color: var(--muted); }
  .tabs :global(button[aria-selected='true']) {
    background: var(--elevated);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }

  .error-banner {
    margin: 0;
    padding: 8px 12px;
    border-radius: var(--r-control);
    border: 1px solid color-mix(in srgb, var(--danger) 35%, var(--line));
    background: color-mix(in srgb, var(--danger) 8%, var(--paper));
    color: var(--danger);
    font-size: var(--fs-13);
  }

  .manual-form {
    display: flex;
    flex-direction: column;
    gap: 11px;
    min-inline-size: 0;
  }
  .grid { display: grid; gap: 10px; min-inline-size: 0; }
  .grid.two { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .grid.three { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .grid.authors-row { grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr); align-items: start; }
  .side-fields { display: flex; flex-direction: column; gap: 10px; min-inline-size: 0; }

  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-inline-size: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .field :global(:is(input, select, textarea)) {
    inline-size: 100%;
    color: var(--ink);
    border-color: var(--line);
    font-size: var(--fs-13);
    font-weight: 400;
  }
  .field:focus-within > span { color: var(--accent); }
  .field :global(:is(input, select, textarea):focus) {
    outline: none;
    border-color: var(--accent);
    background-color: color-mix(in srgb, var(--accent) 6%, var(--paper));
  }

  .preview-card {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--paper);
    border: 1px solid var(--line);
  }
  .preview-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  .preview-text {
    margin: 0;
    color: var(--ink);
    font-size: var(--fs-13);
    line-height: 1.5;
    overflow-wrap: anywhere;
  }

  .citekey {
    flex: none;
    padding: 1px 6px;
    border-radius: var(--r-option);
    background: var(--pill);
    color: var(--accent);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    font-weight: 500;
  }

  .io-stack {
    display: flex;
    flex-direction: column;
    gap: 14px;
    min-inline-size: 0;
  }
  .io-card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 12px 14px;
    border-radius: var(--r-card);
    background: var(--paper);
    border: 1px solid var(--line);
  }
  .io-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
  }
  .io-head h3 {
    margin: 0;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }
  .export-controls {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .io-card :global(.io-input),
  .io-card :global(.io-output) {
    inline-size: 100%;
    font-family: var(--mono-font);
    font-size: var(--fs-12);
    line-height: 1.45;
    color: var(--ink);
    border-color: var(--line);
  }
  .io-card :global(.io-output) {
    background: var(--chrome);
    color: var(--muted);
  }
  .parse-status {
    font-size: var(--fs-12);
  }
  .parse-ok { color: var(--accent); font-weight: 500; }
  .parse-err { color: var(--danger); }

  .parsed-list-scroll {
    max-block-size: 140px;
    overflow-y: auto;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--chrome);
    padding: 4px;
  }
  .parsed-list {
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .parsed-list li {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 6px;
    font-size: var(--fs-12);
  }
  .parsed-title {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ink);
  }
  .parsed-year {
    flex: none;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }

  @media (max-width: 540px) {
    .export-controls :global(select) { inline-size: 100%; }
    .grid.two,
    .grid.three,
    .grid.authors-row {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
