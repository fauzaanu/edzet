<script module lang="ts">
  export type DiffLine = { kind: 'same' | 'add' | 'del'; text: string }
  export type DiffRow = DiffLine | { kind: 'skip'; count: number }

  const maxCells = 4_000_000

  /**
   * Line diff from `base` to `target` (LCS after trimming the shared prefix and
   * suffix). Very large edits fall back to "all removed, all added".
   */
  export function lineDiff(base: string, target: string): DiffLine[] {
    const a = base.replace(/\r\n?/g, '\n').split('\n')
    const b = target.replace(/\r\n?/g, '\n').split('\n')
    let start = 0
    while (start < a.length && start < b.length && a[start] === b[start]) start++
    let endA = a.length
    let endB = b.length
    while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) { endA--; endB-- }
    const head = a.slice(0, start).map(text => ({ kind: 'same', text }) as DiffLine)
    const tail = a.slice(endA).map(text => ({ kind: 'same', text }) as DiffLine)
    const midA = a.slice(start, endA)
    const midB = b.slice(start, endB)
    const n = midA.length
    const m = midB.length
    if (!n || !m || (n + 1) * (m + 1) > maxCells) {
      return [...head, ...midA.map(text => ({ kind: 'del', text }) as DiffLine),
        ...midB.map(text => ({ kind: 'add', text }) as DiffLine), ...tail]
    }
    const width = m + 1
    const table = new Uint32Array((n + 1) * width)
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        table[i * width + j] = midA[i] === midB[j]
          ? table[(i + 1) * width + j + 1] + 1
          : Math.max(table[(i + 1) * width + j], table[i * width + j + 1])
      }
    }
    const middle: DiffLine[] = []
    let i = 0
    let j = 0
    while (i < n && j < m) {
      if (midA[i] === midB[j]) { middle.push({ kind: 'same', text: midA[i] }); i++; j++ }
      else if (table[(i + 1) * width + j] >= table[i * width + j + 1]) middle.push({ kind: 'del', text: midA[i++] })
      else middle.push({ kind: 'add', text: midB[j++] })
    }
    while (i < n) middle.push({ kind: 'del', text: midA[i++] })
    while (j < m) middle.push({ kind: 'add', text: midB[j++] })
    return [...head, ...middle, ...tail]
  }

  /** Folds long unchanged runs down to `context` lines around each change. */
  export function foldDiff(lines: DiffLine[], context = 2): DiffRow[] {
    const rows: DiffRow[] = []
    let run: DiffLine[] = []
    const flush = (atStart: boolean, atEnd: boolean) => {
      const keepHead = atStart ? 0 : context
      const keepTail = atEnd ? 0 : context
      if (run.length > keepHead + keepTail + 1) {
        rows.push(...run.slice(0, keepHead), { kind: 'skip', count: run.length - keepHead - keepTail },
          ...run.slice(run.length - keepTail))
      } else rows.push(...run)
      run = []
    }
    let seenChange = false
    for (const line of lines) {
      if (line.kind === 'same') { run.push(line); continue }
      flush(!seenChange, false)
      seenChange = true
      rows.push(line)
    }
    flush(!seenChange, true)
    return seenChange ? rows : []
  }
</script>

<script lang="ts">
  import { t, uiLanguage } from '../i18n.svelte'
  import type { DocumentSnapshot, Revision } from '../api/workspace'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { editor } from '../stores/editor.svelte'
  import { previewing, revisionDate, revisionSource } from '../popovers/HistoryOptions.svelte'

  let {
    snapshot,
    revision,
    current,
    compare = true,
    snapshotLabel = 'Snapshot',
    currentLabel = 'Current',
  }: {
    snapshot: Pick<DocumentSnapshot, 'title' | 'body'> & Partial<Pick<DocumentSnapshot, 'direction' | 'layout'>>
    /** Revision metadata for the meta line. Falls back to the one opened from History. */
    revision?: Pick<Revision, 'version' | 'createdAt' | 'source' | 'documentId'>
    /** Text to compare with. Defaults to the open document's body. */
    current?: string
    /** Show the Preview / Changes switch. */
    compare?: boolean
    snapshotLabel?: string
    currentLabel?: string
  } = $props()

  const id = $props.id()
  let view = $state<'preview' | 'changes'>('preview')

  // Without an explicit revision, a revision preview (default compare against
  // the open document) borrows the one just opened from the History popover.
  const meta = $derived(revision ?? (compare && current === undefined && previewing.revision
    && previewing.revision.documentId === editor.draft?.document.id ? previewing.revision : undefined))
  const baseline = $derived(current ?? editor.draft?.document.body ?? '')
  const direction = $derived(snapshot.direction === 'rtl' || snapshot.direction === 'ltr' ? snapshot.direction : 'auto')
  const rows = $derived(compare && view === 'changes' ? foldDiff(lineDiff(baseline, snapshot.body ?? '')) : [])
  const counts = $derived.by(() => {
    if (!compare || view !== 'changes') return { added: 0, removed: 0 }
    let added = 0
    let removed = 0
    for (const row of rows) {
      if (row.kind === 'add') added++
      else if (row.kind === 'del') removed++
    }
    return { added, removed }
  })
</script>

<div class="snapshot-preview">
  {#if meta || compare}
    <div class="preview-bar">
      {#if meta}
        <p class="snapshot-meta">
          {t('version')} {meta.version} · {revisionDate(meta.createdAt, uiLanguage)} · {revisionSource(meta.source).label}
        </p>
      {/if}
      {#if compare}
        <div class="segmented" role="tablist" aria-label="Snapshot view">
          <button type="button" role="tab" id={id + '-preview'} aria-selected={view === 'preview'} aria-controls={id + '-panel'}
            onclick={() => { view = 'preview' }}>Preview</button>
          <button type="button" role="tab" id={id + '-changes'} aria-selected={view === 'changes'} aria-controls={id + '-panel'}
            title={'Compare with ' + currentLabel.toLowerCase()} onclick={() => { view = 'changes' }}>Changes</button>
        </div>
      {/if}
    </div>
  {/if}

  <div class="snapshot-sheet" id={id + '-panel'} role={compare ? 'tabpanel' : undefined}
    aria-labelledby={compare ? id + (view === 'preview' ? '-preview' : '-changes') : undefined}>
    {#if view === 'preview' || !compare}
      <h3 class="sheet-title" dir="auto">{snapshot.title || t('untitled')}</h3>
      {#if snapshot.body?.trim()}
        <div class="sheet-body"><MarkdownContent text={snapshot.body} {direction} layout={snapshot.layout} title={snapshot.title} /></div>
      {:else}
        <p class="empty">{t('emptyDocument')}</p>
      {/if}
    {:else if !rows.length}
      <p class="empty">No differences from the {currentLabel.toLowerCase()} text.</p>
    {:else}
      <div class="diff-legend">
        <span class="legend add">+{counts.added} {snapshotLabel} only</span>
        <span class="legend del">−{counts.removed} {currentLabel} only</span>
      </div>
      <div class="diff" role="list" aria-label="Line changes">
        {#each rows as row, index (index)}
          {#if row.kind === 'skip'}
            <div class="diff-skip" role="listitem">{row.count} unchanged {row.count === 1 ? 'line' : 'lines'}</div>
          {:else}
            <div class={['diff-line', row.kind]} role="listitem" dir="auto">
              <span class="diff-mark" aria-label={row.kind === 'add' ? snapshotLabel + ' only' : row.kind === 'del' ? currentLabel + ' only' : undefined}>
                {row.kind === 'add' ? '+' : row.kind === 'del' ? '−' : ''}
              </span>
              {#if row.kind === 'del'}<del>{row.text || ' '}</del>{:else if row.kind === 'add'}<ins>{row.text || ' '}</ins>{:else}<span>{row.text || ' '}</span>{/if}
            </div>
          {/if}
        {/each}
      </div>
    {/if}
  </div>
</div>

<style>
  .snapshot-preview { display: grid; gap: 12px; min-inline-size: 0; }
  /* The host's own raw meta line is redundant once this one renders. */
  :global(.dialog-content:has(.snapshot-meta) > .revision-meta) { display: none; }
  .preview-bar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px 12px; min-block-size: 32px; }
  .snapshot-meta { color: var(--muted); font-size: var(--fs-13); font-variant-numeric: tabular-nums; }
  .segmented {
    display: inline-grid;
    grid-auto-flow: column;
    gap: 2px;
    margin-inline-start: auto;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .segmented button {
    min-block-size: 26px;
    padding: 0 12px;
    border-radius: 6px;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-13);
  }
  .segmented button:hover:not([aria-selected="true"]) { color: var(--ink); background: var(--hover); }
  .segmented button[aria-selected="true"] { background: var(--elevated); color: var(--ink); box-shadow: var(--raise-1); }
  .segmented button:focus-visible { outline-offset: -2px; }

  /* A small sheet of paper on the elevated dialog surface. */
  .snapshot-sheet {
    min-inline-size: 0;
    max-block-size: min(52vh, 440px);
    overflow: auto;
    overscroll-behavior: contain;
    padding: 22px 26px 26px;
    border-radius: var(--r-paper);
    background: var(--paper);
    box-shadow: var(--paper-shadow), 0 0 0 1px var(--line);
  }
  .sheet-title {
    margin-block-end: 10px;
    color: var(--ink);
    font-family: var(--writing-font);
    font-size: 1.25rem;
    font-weight: 600;
    letter-spacing: -.01em;
  }
  .sheet-body {
    color: var(--ink);
    font-family: var(--writing-font);
    font-size: 15px;
    line-height: 1.65;
  }
  .sheet-body :global(.markdown-content > :first-child) { margin-block-start: 0; }
  .sheet-body :global(h1) { font-size: 1.5em; }
  .sheet-body :global(h2) { font-size: 1.25em; }
  .sheet-body :global(h3) { font-size: 1.1em; }
  .sheet-body :global(table) { font-size: .875em; }
  .empty { color: var(--quiet); font-size: var(--fs-13); }

  .diff-legend { display: flex; gap: 8px; margin-block-end: 10px; }
  .legend { padding: 1px 7px; border-radius: var(--r-chip); font-size: var(--fs-12); font-weight: 500; font-variant-numeric: tabular-nums; }
  .legend.add { background: rgb(24 128 56 / 12%); color: var(--success); }
  .legend.del { background: rgb(217 48 37 / 10%); color: var(--danger); }
  .diff { display: grid; margin-inline: -10px; font-family: var(--writing-font); font-size: 13.5px; line-height: 1.6; }
  .diff-line {
    display: grid;
    grid-template-columns: 18px minmax(0, 1fr);
    padding: 1px 10px 1px 0;
    border-radius: 4px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    unicode-bidi: plaintext;
  }
  .diff-line.same { color: var(--muted); }
  .diff-line.add { background: rgb(24 128 56 / 12%); }
  .diff-line.del { background: rgb(217 48 37 / 10%); }
  .diff-line ins { color: var(--ink); text-decoration: none; }
  .diff-line del { color: var(--muted); text-decoration: line-through; text-decoration-color: color-mix(in srgb, var(--danger) 60%, transparent); }
  .diff-mark { color: var(--quiet); text-align: center; font-family: var(--mono-font); font-size: 12px; user-select: none; }
  .diff-line.add .diff-mark { color: var(--success); }
  .diff-line.del .diff-mark { color: var(--danger); }
  .diff-skip {
    margin: 4px 10px;
    padding: 2px 0;
    border-block: 1px dashed var(--line);
    color: var(--quiet);
    font-family: var(--ui-font);
    font-size: var(--fs-12);
    text-align: center;
  }
</style>
