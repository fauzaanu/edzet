<script lang="ts">
  import {
    AudioLines,
    ExternalLink,
    FileText,
    Film,
    Globe,
    Image as ImageIcon,
    Link2,
    Loader,
    Presentation,
    RefreshCw,
    Table2,
    Trash,
    TriangleExclamationPoint,
    X,
  } from '@lucide/svelte'
  import SlideView from '../presentations/SlideView.svelte'
  import { encodeMediaPath } from '../media'
  import {
    listCardTargets,
    type CardTargetOptions,
    type DesktopCardPreview,
  } from './api'
  import { isThaanaText } from './geometry'
  import type { CardObject, CardTarget } from './types'

  interface Props {
    card: CardObject
    preview: DesktopCardPreview | undefined
    readOnly?: boolean
    mediaVersion?: number
    onupdatetarget: (target: CardTarget) => void
    onopenlink: () => void
    onopenmedia: () => void
    onrelink: () => void
    onretry: () => void
    onremove: () => void
    onclose: () => void
  }

  let {
    card,
    preview,
    readOnly = false,
    mediaVersion = 0,
    onupdatetarget,
    onopenlink,
    onopenmedia,
    onrelink,
    onretry,
    onremove,
    onclose,
  }: Props = $props()

  let panelEl = $state<HTMLElement | null>(null)
  let targets = $state<CardTargetOptions | null>(null)
  let loadingTargets = $state(false)
  let sheetNameDraft = $state('')
  let rangeDraft = $state('')

  const status = $derived(preview?.status ?? 'loading')

  async function loadTargets(docId: string) {
    loadingTargets = true
    try {
      const res = await listCardTargets(docId)
      if (card.docId === docId) targets = res
    } catch {
      if (card.docId === docId) targets = null
    } finally {
      if (card.docId === docId) loadingTargets = false
    }
  }

  $effect(() => {
    sheetNameDraft = card.target?.sheetName ?? preview?.spreadsheet?.sheetName ?? ''
    rangeDraft = card.target?.rangeRef ?? preview?.spreadsheet?.rangeRef ?? ''
  })

  $effect(() => {
    const docId = card.docId
    if (!docId || status === 'missing_source' || card.cardKind === 'media' || card.cardKind === 'url') {
      targets = null
      return
    }
    void loadTargets(docId)
  })

  const resolvedSlide = $derived.by(() => {
    const deck = preview?.presentationDeck
    if (!deck || deck.slides.length === 0) return null
    const id = preview?.presentation?.resolvedSlideId || card.target?.slideId
    if (id) {
      const found = deck.slides.find(s => s.id === id)
      if (found) return found
    }
    const idx = preview?.presentation?.slideIndex ?? 0
    return deck.slides[idx] ?? deck.slides[0]
  })

  function mediaSrc(): string {
    const base =
      preview?.media?.mediaUrl ||
      (card.asset ? `/edzet-media/${encodeMediaPath(card.asset)}` : '')
    if (!base) return ''
    return mediaVersion > 0 ? `${base}${base.includes('?') ? '&' : '?'}v=${mediaVersion}` : base
  }

  function applySlideChoice(value: string) {
    if (!value) {
      onupdatetarget({ mode: 'cover' })
      return
    }
    const slide = targets?.slides?.find(s => s.id === value)
    onupdatetarget({
      mode: 'slide',
      slideId: value,
      slideTitle: slide?.title || undefined,
    })
  }

  function applyHeadingChoice(slug: string) {
    if (!slug) {
      onupdatetarget({ mode: 'start' })
      return
    }
    const heading = targets?.headings?.find(h => h.slug === slug)
    onupdatetarget({
      mode: 'heading',
      headingSlug: slug,
      headingText: heading?.text || undefined,
    })
  }

  function applySheetTarget() {
    onupdatetarget({
      sheetName: sheetNameDraft || undefined,
      rangeRef: rangeDraft.trim() || undefined,
    })
  }

  function handleSheetSelect(name: string) {
    sheetNameDraft = name
    const sheet = targets?.sheets?.find(s => s.name === name)
    if (sheet?.usedRange) rangeDraft = sheet.usedRange
    applySheetTarget()
  }

  function handleWindowKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && panelEl && event.target instanceof Node && panelEl.contains(event.target)) {
      event.preventDefault()
      event.stopPropagation()
      onclose()
    }
  }
</script>

<svelte:window onkeydown={handleWindowKeydown} />

<aside
  bind:this={panelEl}
  class="inspector-panel"
  dir="ltr"
  aria-label="Card inspector"
>
  <header class="insp-header">
    <div class="insp-title-wrap">
      <span class="insp-icon" aria-hidden="true">
        {#if card.cardKind === 'presentation'}
          <Presentation size={15} strokeWidth={1.75} />
        {:else if card.cardKind === 'spreadsheet'}
          <Table2 size={15} strokeWidth={1.75} />
        {:else if card.cardKind === 'media'}
          {#if (preview?.media?.mediaKind ?? card.target?.mediaKind) === 'audio'}
            <AudioLines size={15} strokeWidth={1.75} />
          {:else if (preview?.media?.mediaKind ?? card.target?.mediaKind) === 'video'}
            <Film size={15} strokeWidth={1.75} />
          {:else}
            <ImageIcon size={15} strokeWidth={1.75} />
          {/if}
        {:else if card.cardKind === 'url'}
          <Globe size={15} strokeWidth={1.75} />
        {:else}
          <FileText size={15} strokeWidth={1.75} />
        {/if}
      </span>
      <h3
        class="insp-title"
        dir="auto"
        lang={isThaanaText(card.title || preview?.title || '') ? 'dv' : undefined}
      >
        {preview?.title || card.title || 'Linked card'}
      </h3>
    </div>
    <button
      type="button"
      class="insp-icon-btn"
      aria-label="Close inspector"
      title="Close (I)"
      onclick={onclose}
    >
      <X size={15} strokeWidth={1.75} />
    </button>
  </header>

  <div class="insp-scroll">
    {#if status === 'loading'}
      <div class="insp-state">
        <Loader size={16} strokeWidth={1.75} class="spin" />
        <span>Loading preview…</span>
      </div>
    {:else if status === 'missing_source'}
      <div class="insp-warning">
        <TriangleExclamationPoint size={16} strokeWidth={1.75} />
        <div class="insp-warning-copy">
          <strong>Source not found</strong>
          <p>{preview?.errorMessage || 'The linked file was moved or deleted from this vault.'}</p>
        </div>
      </div>
      <div class="insp-broken-actions">
        <button type="button" class="secondary sm" onclick={onretry}>
          <RefreshCw size={13} strokeWidth={1.75} />
          <span>Retry</span>
        </button>
        {#if !readOnly}
          <button type="button" class="secondary sm" onclick={onrelink}>
            <Link2 size={13} strokeWidth={1.75} />
            <span>Relink</span>
          </button>
          <button type="button" class="danger sm" onclick={onremove}>
            <Trash size={13} strokeWidth={1.75} />
            <span>Remove</span>
          </button>
        {/if}
      </div>
    {:else if status === 'missing_target'}
      <div class="insp-warning">
        <TriangleExclamationPoint size={16} strokeWidth={1.75} />
        <div class="insp-warning-copy">
          <strong>Target not found</strong>
          <p>{preview?.errorMessage || 'The linked slide, heading, or sheet range could not be found.'}</p>
        </div>
      </div>
    {:else if status === 'unavailable'}
      <div class="insp-warning">
        <TriangleExclamationPoint size={16} strokeWidth={1.75} />
        <div class="insp-warning-copy">
          <strong>Preview unavailable</strong>
          <p>{preview?.errorMessage || 'This card cannot be previewed here.'}</p>
        </div>
      </div>
    {/if}

    {#if status === 'ok'}
      <section class="insp-preview">
        {#if card.cardKind === 'presentation' && preview?.presentation}
          <div class="preview-meta">
            <span>Slide {(preview.presentation.slideIndex ?? 0) + 1} of {preview.presentation.slideCount}</span>
            {#if preview.presentation.slideTitle}
              <span dir="auto">{preview.presentation.slideTitle}</span>
            {/if}
          </div>
          {#if preview.presentationDeck && resolvedSlide}
            <div class="slide-frame">
              <SlideView
                deck={preview.presentationDeck}
                slide={resolvedSlide}
                width={284}
                media="static"
                {mediaVersion}
              />
            </div>
          {/if}
        {:else if card.cardKind === 'document' && preview?.document}
          {#if preview.document.heading}
            <div
              class="doc-heading"
              dir="auto"
              lang={isThaanaText(preview.document.heading) ? 'dv' : undefined}
              data-selectable
            >
              {preview.document.heading}
            </div>
          {/if}
          <p
            class="doc-excerpt"
            dir={preview.document.direction ?? 'auto'}
            lang={isThaanaText(preview.document.excerpt || '') ? 'dv' : undefined}
            data-selectable
          >
            {preview.document.excerpt || 'Empty document'}
          </p>
        {:else if card.cardKind === 'spreadsheet' && preview?.spreadsheet}
          {@const sp = preview.spreadsheet}
          <div class="preview-meta">
            <span>{sp.sheetName}</span>
            <span>{sp.rangeRef}</span>
          </div>
          <div class="sheet-scroll">
            <table class="mini-sheet" dir={sp.rtl ? 'rtl' : 'ltr'}>
              <thead>
                <tr>
                  <th class="corner-th"></th>
                  {#each sp.colLabels as col}
                    <th>{col}</th>
                  {/each}
                </tr>
              </thead>
              <tbody>
                {#each sp.cells as row, rIdx}
                  <tr>
                    <th class="row-th">{sp.rowLabels[rIdx] ?? rIdx + 1}</th>
                    {#each row as cell}
                      <td class:numeric={cell.numeric} class:formula={cell.formula} data-selectable>
                        {cell.display}
                      </td>
                    {/each}
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
          {#if sp.truncated}
            <span class="trunc-note">Showing bounded preview of range.</span>
          {/if}
        {:else if card.cardKind === 'media' && preview?.media}
          {@const mk = preview.media.mediaKind}
          {#if mk === 'image' && mediaSrc()}
            <div class="media-preview-box">
              <img src={mediaSrc()} alt={preview.media.filename} draggable="false" />
            </div>
          {:else}
            <div class="media-preview-placeholder">
              {#if mk === 'audio'}
                <AudioLines size={24} strokeWidth={1.5} />
              {:else}
                <Film size={24} strokeWidth={1.5} />
              {/if}
              <span dir="auto" data-selectable>{preview.media.filename}</span>
            </div>
          {/if}
        {:else if card.cardKind === 'url'}
          <div class="url-box" data-selectable>
            <div class="url-host">{preview?.url?.host || 'External link'}</div>
            <div class="url-full">{preview?.url?.url || card.url || ''}</div>
            <p class="url-note">Links on the canvas stay inert and are never fetched automatically.</p>
          </div>
        {/if}
      </section>
    {/if}

    {#if !readOnly && card.docId && status !== 'missing_source' && (card.cardKind === 'presentation' || card.cardKind === 'document' || card.cardKind === 'spreadsheet')}
      <section class="target-section">
        <div class="section-label">Linked target</div>
        {#if loadingTargets}
          <div class="insp-state small">
            <Loader size={13} strokeWidth={1.75} class="spin" />
            <span>Loading targets…</span>
          </div>
        {:else if card.cardKind === 'presentation'}
          <select
            class="insp-select"
            aria-label="Pinned slide"
            value={card.target?.mode === 'slide' ? (card.target?.slideId ?? '') : ''}
            onchange={(e) => applySlideChoice(e.currentTarget.value)}
          >
            <option value="">Cover slide</option>
            {#each targets?.slides ?? [] as slide (slide.id)}
              <option value={slide.id}>
                Slide {slide.index + 1}{slide.title ? ` — ${slide.title}` : ''}
              </option>
            {/each}
          </select>
        {:else if card.cardKind === 'document'}
          <select
            class="insp-select"
            aria-label="Linked heading"
            value={card.target?.mode === 'heading' ? (card.target?.headingSlug ?? '') : ''}
            onchange={(e) => applyHeadingChoice(e.currentTarget.value)}
          >
            <option value="">Document start</option>
            {#each targets?.headings ?? [] as heading (heading.slug + ':' + heading.line)}
              <option value={heading.slug}>{heading.text}</option>
            {/each}
          </select>
        {:else if card.cardKind === 'spreadsheet'}
          <div class="sheet-controls">
            {#if targets?.sheets && targets.sheets.length > 0}
              <select
                class="insp-select"
                aria-label="Sheet tab"
                value={sheetNameDraft}
                onchange={(e) => handleSheetSelect(e.currentTarget.value)}
              >
                {#each targets.sheets as sh (sh.name)}
                  <option value={sh.name}>{sh.name}</option>
                {/each}
              </select>
            {/if}
            <div class="range-row">
              <input
                type="text"
                class="range-input"
                aria-label="Cell range"
                placeholder="B3:D6"
                bind:value={rangeDraft}
                onkeydown={(e) => { if (e.key === 'Enter') applySheetTarget() }}
              />
              <button type="button" class="secondary sm" onclick={applySheetTarget}>Apply</button>
            </div>
          </div>
        {/if}
      </section>
    {/if}
  </div>

  <footer class="insp-footer">
    {#if card.cardKind === 'media' && status === 'ok'}
      <button type="button" class="primary sm" onclick={onopenmedia}>
        <ExternalLink size={13} strokeWidth={1.75} />
        <span>Open viewer</span>
      </button>
    {:else if card.docId && status !== 'missing_source'}
      <button type="button" class="primary sm" onclick={onopenlink}>
        <ExternalLink size={13} strokeWidth={1.75} />
        <span>Open source</span>
      </button>
    {/if}
    {#if !readOnly && card.cardKind !== 'url'}
      <button type="button" class="secondary sm" onclick={onrelink}>
        <Link2 size={13} strokeWidth={1.75} />
        <span>Relink</span>
      </button>
    {/if}
  </footer>
</aside>

<style>
  .inspector-panel {
    position: absolute;
    inset-block-start: 14px;
    inset-block-end: 50px;
    inset-inline-end: 14px;
    inline-size: 320px;
    max-inline-size: calc(100% - 28px);
    display: flex;
    flex-direction: column;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    z-index: 26;
    overflow: hidden;
  }

  .insp-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 10px 10px 10px 14px;
    border-block-end: 1px solid var(--line);
  }

  .insp-title-wrap {
    display: flex;
    align-items: center;
    gap: 7px;
    min-inline-size: 0;
  }

  .insp-icon {
    flex: none;
    display: inline-flex;
    color: var(--muted);
  }

  .insp-title {
    margin: 0;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .insp-icon-btn {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 26px;
    block-size: 26px;
    min-block-size: 26px;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    white-space: nowrap;
  }

  .insp-icon-btn:hover {
    background: var(--hover);
    color: var(--ink);
  }

  .insp-scroll {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    padding: 14px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .insp-state {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 16px 8px;
    font-size: var(--fs-13);
    color: var(--muted);
  }

  .insp-state.small {
    padding: 6px 0;
    font-size: var(--fs-12);
  }

  .insp-warning {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--warning-tint);
    font-size: var(--fs-12);
    color: var(--ink);
  }

  .insp-warning :global(svg) {
    flex: none;
    color: var(--warning);
    margin-block-start: 2px;
  }

  .insp-warning-copy strong {
    display: block;
    font-weight: 600;
  }

  .insp-warning-copy p {
    margin: 2px 0 0;
    color: var(--muted);
    line-height: 1.4;
  }

  .insp-broken-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .insp-preview {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .preview-meta {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: var(--fs-11);
    color: var(--quiet);
  }

  .slide-frame {
    border-radius: var(--r-control);
    overflow: hidden;
    border: 1px solid var(--line);
    background: var(--surface);
  }

  .doc-heading {
    font-size: var(--fs-15);
    font-weight: 600;
    color: var(--ink);
    line-height: 1.35;
  }

  .doc-excerpt {
    margin: 0;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--paper);
    border: 1px solid var(--line);
    font-size: var(--fs-13);
    line-height: 1.6;
    color: var(--ink);
    white-space: pre-wrap;
    word-break: break-word;
    max-block-size: 220px;
    overflow-y: auto;
  }

  .sheet-scroll {
    max-block-size: 210px;
    overflow: auto;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
  }

  .mini-sheet {
    border-collapse: collapse;
    inline-size: 100%;
    font-size: var(--fs-11);
  }

  .mini-sheet th,
  .mini-sheet td {
    border: 1px solid var(--line);
    padding: 4px 7px;
    white-space: nowrap;
  }

  .mini-sheet th {
    background: var(--chrome);
    color: var(--quiet);
    font-weight: 500;
    text-align: center;
  }

  .mini-sheet td {
    color: var(--ink);
  }

  .mini-sheet td.numeric {
    text-align: end;
    font-variant-numeric: tabular-nums;
  }

  .mini-sheet td.formula {
    background: var(--accent-tint);
  }

  .trunc-note {
    font-size: var(--fs-11);
    color: var(--quiet);
  }

  .media-preview-box {
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--surface);
    padding: 8px;
    display: flex;
    justify-content: center;
  }

  .media-preview-box img {
    max-inline-size: 100%;
    max-block-size: 190px;
    object-fit: contain;
    border-radius: var(--r-chip);
  }

  .media-preview-placeholder {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    padding: 20px 12px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-12);
    text-align: center;
    word-break: break-word;
  }

  .url-box {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--surface);
    border: 1px solid var(--line);
  }

  .url-host {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }

  .url-full {
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--muted);
    word-break: break-all;
  }

  .url-note {
    margin: 0;
    font-size: var(--fs-11);
    color: var(--quiet);
  }

  .target-section {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding-block-start: 10px;
    border-block-start: 1px solid var(--line);
  }

  .section-label {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--muted);
  }

  .insp-select {
    inline-size: 100%;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background-color: var(--paper);
    color: var(--ink);
    font-size: var(--fs-12);
  }

  .sheet-controls {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .range-row {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .range-input {
    flex: 1 1 auto;
    min-inline-size: 0;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    font-size: var(--fs-12);
    font-family: var(--mono-font);
  }

  .insp-footer {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 14px;
    border-block-start: 1px solid var(--line);
    background: var(--chrome);
  }

  :global(.spin) {
    animation: canvas-spin 1s linear infinite;
  }

  @keyframes canvas-spin {
    to { transform: rotate(360deg); }
  }
</style>
