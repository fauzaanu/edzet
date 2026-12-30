<script lang="ts">
  import { PanelFrame, Button, IconButton } from '../ui'
  import {
    Eye,
    EyeOff,
    FileText,
    MapPin,
    MessageSquarePlus,
    StickyNote,
    Trash2,
    TriangleAlert,
    VectorSquare,
    X,
  } from '@lucide/svelte'
  import { sendToCanvas } from '../canvas/sendToCanvas.svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import type { AnnotationColor, BrowserAnnotation } from './trail'

  let {
    store = browserStore,
    docked = true,
    onclose,
  }: {
    store?: BrowserStore
    docked?: boolean
    onclose?: () => void
  } = $props()

  let scope = $state<'page' | 'trail'>('page')

  const scopedAnnotations = $derived<BrowserAnnotation[]>(
    scope === 'page' ? store.activeNodeAnnotations : store.allAnnotations,
  )
  const unanchoredNotes = $derived(scopedAnnotations.filter(ann => Boolean(ann.unanchored)))
  const regularNotes = $derived(scopedAnnotations.filter(ann => !ann.unanchored))
  const pinsVisible = $derived(store.pinsVisible)
  const pinActive = $derived(store.pinModeActive)
  const nodeTitles = $derived.by(() => {
    const map = new Map<string, string>()
    for (const node of store.activeFile?.nodes ?? []) {
      map.set(node.id, node.title || node.url || node.id)
    }
    return map
  })

  function colorCss(color?: AnnotationColor | string): string {
    switch (color) {
      case 'blue': return 'var(--accent-solid)'
      case 'green': return 'var(--success)'
      case 'rose': return 'var(--danger)'
      case 'violet': return '#7c3aed'
      default: return 'var(--warning)'
    }
  }

  function quotePreview(ann: BrowserAnnotation): string {
    if (ann.quote) return ann.quote
    if (ann.exact) return ann.exact
    if (ann.elementLabel) return `Element: ${ann.elementLabel}`
    return ''
  }

  async function handleRepin(annId: string) {
    await store.startPinMode(annId)
  }

  async function handleFocus(annId: string) {
    await store.focusAnnotation(annId)
  }

  async function handleStartPin() {
    if (pinActive) await store.cancelPinMode()
    else await store.startPinMode()
  }

  function sendAnnotationToCanvas(ann: BrowserAnnotation) {
    const docId = store.activeFile?.id || ''
    const node = store.activeFile?.nodes?.find(n => n.id === ann.node)
    const excerpt = quotePreview(ann) || ann.body || ''
    const title = node?.title || store.activeFile?.title || 'Browser note'
    sendToCanvas.open([{
      cardKind: docId ? 'browser' : 'url',
      docId: docId || undefined,
      url: node?.url || store.activeTab?.url || undefined,
      title,
      description: ann.body && ann.body !== excerpt ? ann.body : undefined,
      target: {
        ...(docId ? { browserDocId: docId } : {}),
        ...(ann.node ? { trailNodeId: ann.node } : {}),
        annotationId: ann.id,
        ...(excerpt ? { excerpt } : {}),
        ...(ann.color ? { anchorColor: ann.color } : {}),
      },
    }])
  }
</script>

<div class="ann-panel" class:docked data-browser-annotations-panel>
  {#if docked}<PanelFrame />{/if}
  <div class="ann-top">
    <span class="ann-heading">Notes</span>
    <div class="ann-top-actions">
      {#if store.activeTab && store.activeFile}
        <Button
          size="sm" class="top-btn" variant={pinActive ? 'primary' : 'ghost'}
          aria-pressed={pinActive}
          title={pinActive ? 'Click any element on the live page to pin (Esc to cancel)' : 'Pin a note to any element on the live page'}
          onclick={() => void handleStartPin()}
        >
          <MessageSquarePlus size={13} strokeWidth={1.85} />
          <span>{pinActive ? 'Cancel pin' : 'Pin note'}</span>
        </Button>
      {/if}
      {#if onclose}
        <IconButton
          size="sm" class="close-btn"
          label="Close notes panel"
          title="Close notes panel"
          onclick={onclose}
        >
          <X size={13} strokeWidth={1.85} />
        </IconButton>
      {/if}
    </div>
  </div>

  <div class="ann-header">
    <div class="scope-switch" role="group" aria-label="Annotation scope">
      <Button
        variant="ghost" size="sm" class="scope-btn"
        aria-pressed={scope === 'page'}
        onclick={() => { scope = 'page' }}
      >This page</Button>
      <Button
        variant="ghost" size="sm" class="scope-btn"
        aria-pressed={scope === 'trail'}
        onclick={() => { scope = 'trail' }}
      >Whole trail</Button>
    </div>

    <Button
      variant="ghost" size="sm" class="quiet-btn"
      aria-pressed={!pinsVisible}
      aria-label={pinsVisible ? 'Hide pins' : 'Show pins'}
      title={pinsVisible ? 'Hide pin markers on pages' : 'Show pin markers on pages'}
      onclick={() => void store.toggleHidePins()}
    >
      {#if pinsVisible}
        <EyeOff size={13} strokeWidth={1.75} />
        <span>Hide pins</span>
      {:else}
        <Eye size={13} strokeWidth={1.75} />
        <span>Show pins</span>
      {/if}
    </Button>
  </div>

  <div class="ann-scroll">
    {#if unanchoredNotes.length > 0}
      <section class="unanchored-section" aria-label="Page changed — unanchored">
        <div class="section-banner">
          <TriangleAlert size={13} strokeWidth={1.9} aria-hidden="true" />
          <span class="section-title">Page changed — unanchored</span>
          <span class="section-count">{unanchoredNotes.length}</span>
        </div>

        <ul class="ann-list" role="list">
          {#each unanchoredNotes as ann (ann.id)}
            {@const quote = quotePreview(ann)}
            {@const pageTitle = nodeTitles.get(ann.node)}
            <li class="ann-card unanchored" style:--note-color={colorCss(ann.color)}>
              {#if scope === 'trail' && pageTitle}
                <div class="ann-page" dir="auto">{pageTitle}</div>
              {/if}
              {#if quote}
                <blockquote class="ann-quote" dir="auto" data-selectable>{quote}</blockquote>
              {/if}
              {#if ann.body}
                <p class="ann-body" dir="auto" data-selectable>{ann.body}</p>
              {/if}
              <div class="unanchored-actions">
                <Button
                  variant="primary" size="sm" class="action-chip"
                  title="Pick a new element on the live page for this note"
                  onclick={() => void handleRepin(ann.id)}
                >
                  <MapPin size={12} strokeWidth={1.9} />
                  <span>Re-pin</span>
                </Button>
                <Button
                  size="sm" class="action-chip"
                  title="Keep this note attached to the page without an element pin"
                  onclick={() => void store.keepAsPageNote(ann.id)}
                >
                  <StickyNote size={12} strokeWidth={1.75} />
                  <span>Keep as page note</span>
                </Button>
                <Button
                  variant="danger" size="sm" class="action-chip"
                  title="Delete note"
                  onclick={() => void store.deleteAnnotation(ann.id)}
                >
                  <Trash2 size={12} strokeWidth={1.75} />
                  <span>Delete</span>
                </Button>
              </div>
            </li>
          {/each}
        </ul>
      </section>
    {/if}

    {#if regularNotes.length > 0}
      <section class="notes-section" aria-label="Saved notes">
        {#if unanchoredNotes.length > 0}
          <div class="section-label">Anchored &amp; page notes</div>
        {/if}
        <ul class="ann-list" role="list">
          {#each regularNotes as ann (ann.id)}
            {@const quote = quotePreview(ann)}
            {@const pageTitle = nodeTitles.get(ann.node)}
            <li class="ann-card" style:--note-color={colorCss(ann.color)}>
              <div class="ann-card-row">
                <Button
                  variant="ghost" class="ann-jump"
                  title={ann.pageLevel ? 'Open page note' : 'Scroll live page to pinned element'}
                  onclick={() => void handleFocus(ann.id)}
                >
                  <span class="ann-meta">
                    {#if ann.pageLevel}
                      <span class="ann-kind"><FileText size={11} strokeWidth={1.75} aria-hidden="true" />Page note</span>
                    {:else if ann.elementLabel && !ann.quote}
                      <span class="ann-kind"><MapPin size={11} strokeWidth={1.75} aria-hidden="true" />{ann.elementLabel}</span>
                    {:else}
                      <span class="ann-kind"><MapPin size={11} strokeWidth={1.75} aria-hidden="true" />Jump to pin</span>
                    {/if}
                    {#if scope === 'trail' && pageTitle}
                      <bdi class="ann-page-inline" dir="auto">{pageTitle}</bdi>
                    {/if}
                  </span>
                </Button>

                <IconButton
                  class="ann-delete"
                  title="Send note to Canvas"
                  label="Send note to Canvas"
                  onclick={() => sendAnnotationToCanvas(ann)}
                >
                  <VectorSquare size={12} strokeWidth={1.75} />
                </IconButton>
                <IconButton
                  class="ann-delete"
                  title="Delete note"
                  label="Delete note"
                  onclick={() => void store.deleteAnnotation(ann.id)}
                >
                  <Trash2 size={12} strokeWidth={1.75} />
                </IconButton>
              </div>
              {#if quote && !(ann.elementLabel && !ann.quote)}
                <blockquote class="ann-quote" dir="auto" data-selectable>{quote}</blockquote>
              {/if}
              {#if ann.body}
                <p class="ann-body" dir="auto" data-selectable>{ann.body}</p>
              {/if}
            </li>
          {/each}
        </ul>
      </section>
    {/if}

    {#if scopedAnnotations.length === 0}
      <div class="ann-empty">
        <p>
          {scope === 'page'
            ? 'No notes on this page yet. Pin a note to any element or highlight text on the live page.'
            : 'No notes saved in this browser trail yet.'}
        </p>
        {#if store.activeTab && store.activeFile}
          <Button
            variant="primary" size="sm"
            onclick={() => void handleStartPin()}
          >
            <MessageSquarePlus size={13} strokeWidth={1.9} />
            <span>Pin note</span>
          </Button>
        {/if}
      </div>
    {/if}
  </div>
</div>

<style>
  .ann-panel {
    position: relative;
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    container-type: inline-size;
    background: var(--paper);
  }

  .docked .ann-top { block-size: var(--h-workspace-header); flex-wrap: nowrap; }
  .ann-top {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 4px 6px;
    min-inline-size: 0;
    padding-block: 7px 6px; padding-inline: 10px 8px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }

  .ann-heading {
    min-inline-size: 0;
    font-size: var(--fs-11);
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--quiet);
  }

  .ann-top-actions {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }

  .ann-panel :global(.top-btn) {
    inline-size: 7.75em;
    min-block-size: 24px;
    padding: 2px 8px;
    font-size: var(--fs-12);
    gap: 4px;
  }

  .ann-panel :global(.close-btn) {
    flex: none;
    inline-size: 24px;
    min-block-size: 24px;
    color: var(--muted);
  }

  .ann-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 6px 8px;
    min-inline-size: 0;
    padding: 7px 10px;
    border-block-end: 1px solid var(--line);
  }

  .scope-switch {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    max-inline-size: 100%;
    min-inline-size: 0;
    gap: var(--ui-row-gap) 2px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--surface);
  }

  .ann-panel :global(.scope-btn) {
    flex: none;
    min-block-size: 24px;
    padding: 2px 8px;
    font-size: var(--fs-12);
    border-radius: var(--r-chip);
    color: var(--muted);
  }
  .ann-panel :global(.scope-btn[aria-pressed='true']) {
    background: var(--paper);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }

  .ann-panel :global(.quiet-btn) {
    inline-size: 7.5em;
    flex: none;
    margin-inline-start: auto;
    min-block-size: 26px;
    padding: 2px 7px;
    font-size: var(--fs-12);
    color: var(--muted);
    gap: 5px;
  }

  @container (max-width: 300px) {
    .ann-panel :global(.quiet-btn) { inline-size: var(--h-compact); }
    .ann-panel :global(.quiet-btn span) { display: none; }
  }

  .ann-scroll {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 8px 10px 10px;
  }
  .ann-panel:not(.docked) .ann-scroll {
    max-block-size: 480px;
  }

  .unanchored-section,
  .notes-section {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .section-banner {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 8px;
    border-radius: var(--r-chip);
    background: var(--warning-tint);
    color: var(--warning);
    font-size: var(--fs-12);
    font-weight: 600;
  }

  .section-title {
    flex: 1 1 auto;
    min-inline-size: 0;
  }

  .section-count {
    flex: none;
    font-variant-numeric: tabular-nums;
  }

  .section-label {
    flex: none;
    padding-inline: 2px;
    font-size: var(--fs-11);
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--quiet);
  }

  .ann-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: max(6px, var(--ui-row-gap));
  }

  .ann-card {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 9px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    border-inline-start: 3px solid var(--note-color, var(--warning));
    background: var(--paper);
  }

  .ann-card.unanchored {
    background: color-mix(in srgb, var(--warning-tint) 35%, var(--paper));
    border-color: color-mix(in srgb, var(--warning) 28%, var(--line));
  }

  .ann-card-row {
    display: flex;
    align-items: center;
    gap: 4px;
    min-inline-size: 0;
  }

  .ann-panel :global(.ann-jump) {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: row;
    align-items: center;
    justify-content: flex-start;
    gap: 4px;
    padding: 1px 0;
    text-align: start;
    white-space: normal;
    background: transparent;
    border-radius: var(--r-paper);
  }
  .ann-panel :global(.ann-jump:hover:not(:disabled)) {
    background: transparent;
  }
  .ann-panel :global(.ann-jump:hover:not(:disabled) .ann-kind) {
    color: var(--ink);
  }

  .ann-meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    min-inline-size: 0;
    gap: 6px;
  }
  .ann-meta:empty {
    display: none;
  }

  .ann-kind {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 6px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
  }

  .ann-page,
  .ann-page-inline {
    min-inline-size: 0;
    max-inline-size: 100%;
    font-size: var(--fs-11);
    color: var(--quiet);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ann-quote {
    margin: 0;
    padding: 4px 7px;
    border-radius: var(--r-option);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
    word-break: break-word;
  }

  .ann-body {
    margin: 0;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 400;
    line-height: 1.45;
    word-break: break-word;
  }

  .unanchored-actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 4px;
    padding-block-start: 2px;
  }

  .ann-panel :global(.action-chip) {
    min-block-size: 24px;
    padding: 2px 8px;
    font-size: var(--fs-11);
    gap: 4px;
  }

  .ann-panel :global(.ann-delete) {
    flex: none;
    inline-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border-radius: var(--r-chip);
    color: var(--quiet);
  }
  .ann-panel :global(.ann-delete:hover:not(:disabled)) {
    color: var(--danger);
    background: var(--danger-tint);
  }

  .ann-empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    padding: 18px 12px;
    text-align: center;
  }
  .ann-empty p {
    margin: 0;
    font-size: var(--fs-12);
    line-height: 1.45;
    color: var(--muted);
  }
</style>
