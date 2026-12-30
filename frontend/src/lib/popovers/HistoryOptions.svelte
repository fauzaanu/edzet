<script module lang="ts">
  import type { RevisionSummary } from '../api/workspace'

  /**
   * The revision most recently opened from this panel. Kept for backward
   * compatibility with any SnapshotPreview host that omits explicit metadata.
   */
  export const previewing = $state<{ revision: RevisionSummary | null }>({ revision: null })

  const sources: Record<string, { label: string; tone: string }> = {
    ai: { label: 'AI', tone: 'accent' },
    user: { label: 'You', tone: '' },
    mcp: { label: 'MCP', tone: 'mcp' },
    restore: { label: 'Restore', tone: '' },
  }

  /** Human label and pill tone for a revision source enum. */
  export function revisionSource(source: string) {
    return sources[source] ?? { label: source ? source[0].toUpperCase() + source.slice(1) : 'Saved', tone: '' }
  }

  /** `Dec 2, 2:15 PM`, with the year only when it differs from this year. */
  export function revisionDate(value: string, locale?: string) {
    const date = new Date(value)
    if (Number.isNaN(date.getTime())) return ''
    const sameYear = date.getFullYear() === new Date().getFullYear()
    return date.toLocaleString(locale, {
      month: 'short', day: 'numeric', year: sameYear ? undefined : 'numeric', hour: 'numeric', minute: '2-digit',
    })
  }

  /** `Just now`, `5m ago`, `2h ago`, `3d ago`, then a short date. */
  export function relativeTime(value: string, now = Date.now(), locale?: string) {
    const at = Date.parse(value)
    if (!Number.isFinite(at)) return ''
    const minutes = Math.floor(Math.max(0, now - at) / 60_000)
    if (minutes < 1) return 'Just now'
    if (minutes < 60) return minutes + 'm ago'
    const hours = Math.floor(minutes / 60)
    if (hours < 24) return hours + 'h ago'
    const days = Math.floor(hours / 24)
    if (days < 7) return days + 'd ago'
    return new Date(at).toLocaleDateString(locale, { month: 'short', day: 'numeric' })
  }
</script>

<script lang="ts">
  import { Button, IconButton, Input, ListRow } from '../ui'
  import {
    ArrowUpCircle, Bookmark, Camera, Clock, FilePen, GitCompareArrows, Plug, RotateCcw, Sparkles, Wrench,
  } from '@lucide/svelte'
  import { onMount, untrack } from 'svelte'
  import { t, uiLanguage } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import type { HarnessId } from '../ai/providers'
  import { tabStep } from '../components/toolbarTabs'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import {
    compactModelName, filterTimeline, formatToolsBadge, groupRevisions,
    type AITurnEntry, type HistoryFilter, type RevisionBadgeIcon,
  } from '../history/timeline'
  import { editor } from '../stores/editor.svelte'
  import { historyPreview } from '../stores/historyPreview.svelte'
  import { presence } from '../stores/presence.svelte'
  import { studio } from '../stores/workspace.svelte'

  let {
    onclose,
    onpreview,
    onpreviewturn,
    items,
  }: {
    onclose?: () => void
    onpreview?: (revision: RevisionSummary) => void
    onpreviewturn?: (turn: AITurnEntry) => void
    /** Optional preloaded revisions (used in tests/previews); defaults to `editor.revisions`. */
    items?: RevisionSummary[]
  } = $props()

  let label = $state('')
  let filter = $state<HistoryFilter>('all')
  let busy = $state(false)
  let error = $state('')
  let status = $state('')
  let loading = $state(untrack(() => items === undefined))
  let now = $state(Date.now())

  const sourceList = $derived(items ?? editor.revisions)
  const aiLocked = $derived(presence.locking(editor.draft?.document.id).length > 0)
  const actionDisabled = $derived(busy || editor.locked || studio.switching || aiLocked)
  const timeline = $derived(groupRevisions(sourceList))
  const visible = $derived(filterTimeline(timeline, filter))
  const aiCount = $derived(filterTimeline(timeline, 'ai').length)
  const manualCount = $derived(filterTimeline(timeline, 'manual').length)

  const filters: readonly { id: HistoryFilter; label: string }[] = [
    { id: 'all', label: 'All' },
    { id: 'ai', label: 'AI' },
    { id: 'manual', label: 'Manual' },
  ]

  const badgeIcons: Record<RevisionBadgeIcon, typeof Bookmark> = {
    bookmark: Bookmark,
    clock: Clock,
    sparkles: Sparkles,
    plug: Plug,
    'file-edit': FilePen,
    'arrow-up': ArrowUpCircle,
    'rotate-ccw': RotateCcw,
  }

  onMount(() => {
    if (items === undefined) {
      void editor.listRevisions().catch(cause => { error = errorMessage(cause) }).finally(() => { loading = false })
    }
    const timer = setInterval(() => { now = Date.now() }, 60_000)
    return () => clearInterval(timer)
  })

  async function run(operation: () => Promise<boolean>, success: 'snapshotSaved' | 'revisionRestored') {
    if (actionDisabled) return
    busy = true
    error = status = ''
    try {
      if (await operation()) status = t(success)
      else error = editor.error || t('resolveFirst')
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  function save(event: SubmitEvent) {
    event.preventDefault()
    void run(async () => {
      if (!await editor.snapshot(label.trim())) return false
      label = ''
      return true
    }, 'snapshotSaved')
  }

  function openRevision(item: RevisionSummary) {
    previewing.revision = item
    onclose?.()
    if (onpreview) onpreview(item)
    else historyPreview.openRevision(item, 'preview')
  }

  function openTurn(turn: AITurnEntry) {
    previewing.revision = turn.before
    onclose?.()
    if (onpreviewturn) onpreviewturn(turn)
    else {
      historyPreview.openTurn({
        documentId: turn.documentId,
        fromRevisionId: turn.fromRevisionId,
        toRevisionId: turn.toRevisionId,
        runId: turn.runId,
        harness: turn.harness,
        model: turn.model,
        summary: turn.summary,
        tools: turn.tools,
        createdAt: turn.createdAt,
        subagentCount: turn.subagentCount,
      }, 'changes')
    }
  }

  function filterKey(event: KeyboardEvent) {
    const id = tabStep(filters.map(item => item.id), filter, event.key)
    const next = filters.find(tab => tab.id === id)
    if (!next || event.isComposing) return
    event.preventDefault()
    filter = next.id
    const tabs = (event.currentTarget as HTMLElement).parentElement
    tabs?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[filters.indexOf(next)]?.focus()
  }

  function countFor(id: HistoryFilter): number {
    if (id === 'all') return timeline.length
    if (id === 'ai') return aiCount
    return manualCount
  }
</script>

<div class="history-panel" lang="en" dir="ltr">
  <form class="snapshot-form" onsubmit={save}>
    <Input class="snapshot-name" lang="dv" dir="auto" label={t('snapshotName')}
      placeholder={t('snapshotName')} bind:value={label} />
    <Button size="sm" type="submit" disabled={actionDisabled} title={t('saveSnapshot')}>
      <Camera size={14} strokeWidth={1.75} />{t('save')}
    </Button>
  </form>
  {#if status}<p class="popover-note" role="status">{status}</p>{/if}
  {#if error}<p class="popover-note error" role="alert">{error}</p>{/if}
  <hr class="popover-divider" />

  {#if !loading && timeline.length > 0}
    <div class="filter-bar" role="tablist" aria-label="Filter history">
      {#each filters as tab (tab.id)}
        {@const count = countFor(tab.id)}
        <Button variant="plain" class="filter-tab" role="tab" aria-selected={filter === tab.id}
          tabindex={filter === tab.id ? 0 : -1} onkeydown={filterKey}
          onclick={() => { filter = tab.id }}>
          <span>{tab.label}</span>
          {#if count > 0}<span class="filter-count">{count}</span>{/if}
        </Button>
      {/each}
    </div>
  {/if}

  {#if loading}
    <p class="popover-note muted" role="status">{t('loadingHistory')}</p>
  {:else if !timeline.length && !error}
    <p class="popover-note muted">{t('noRevisions')}</p>
  {:else if !visible.length}
    <p class="popover-note muted">No {filter === 'ai' ? 'AI' : 'manual'} snapshots yet.</p>
  {:else}
    <!-- Dedicated scroll container wrapping the grid list (WebKit CSS rule). -->
    <div class="revisions-scroll">
      <ul class="revisions" aria-label={t('revisions')}>
        {#each visible as entry (entry.id)}
          {#if entry.kind === 'ai_turn'}
            {@const date = revisionDate(entry.createdAt, uiLanguage)}
            {@const modelName = compactModelName(entry.model, entry.harness)}
            {@const tools = formatToolsBadge(entry.tools)}
            <li class="revision ai-turn">
              <ListRow density="compact" class="revision-open turn-open" disabled={busy}
                title={'View AI changes · ' + date}
                aria-label={'View AI changes · ' + modelName + ' · ' + (entry.summary || 'AI edit') + ' · ' + date}
                onclick={() => openTurn(entry)}>
                <span class="turn-head">
                  <span class="turn-actor">
                    {#if entry.harness}
                      <ProviderIcon provider={entry.harness as HarnessId} size={14} />
                    {:else}
                      <Sparkles size={13} strokeWidth={1.85} aria-hidden="true" />
                    {/if}
                    <span class="turn-model">{modelName}</span>
                  </span>
                  <time datetime={entry.createdAt}>{relativeTime(entry.createdAt, now, uiLanguage)}</time>
                </span>
                {#if entry.summary}
                  <span class="turn-summary" dir="auto">{entry.summary}</span>
                {/if}
                <span class="turn-foot">
                  {#if tools}
                    <span class="pill source quiet" title={tools.tooltip}>
                      <Wrench size={10} strokeWidth={1.9} aria-hidden="true" />{tools.label}
                    </span>
                  {/if}
                  {#if entry.subagentCount > 0}
                    <span class="pill source accent">+{entry.subagentCount} sub-agent{entry.subagentCount === 1 ? '' : 's'}</span>
                  {/if}
                  <span class="turn-view-cue">
                    <GitCompareArrows size={11} strokeWidth={1.85} aria-hidden="true" />View changes
                  </span>
                </span>
              </ListRow>
              <IconButton size="sm" class="revision-restore" disabled={actionDisabled}
                title="Revert to before turn" label={'Revert to before turn · ' + modelName + ' · ' + date}
                onclick={() => void run(() => editor.restore(entry.revertRevisionId), 'revisionRestored')}>
                <RotateCcw size={14} strokeWidth={1.75} />
              </IconButton>
            </li>
          {:else}
            {@const item = entry.revision}
            {@const name = item.label || t('version') + ' ' + item.version}
            {@const date = revisionDate(item.createdAt, uiLanguage)}
            {@const BadgeIcon = badgeIcons[entry.badge.icon]}
            <li class="revision">
              <ListRow density="compact" class="revision-open" disabled={busy} title={'Preview · ' + date}
                aria-label={'Preview · ' + name + ' · ' + date + ' · ' + entry.badge.label}
                onclick={() => openRevision(item)}>
                <bdi class="revision-name" dir="auto">{name}</bdi>
                <span class="revision-meta">
                  <time datetime={item.createdAt}>{relativeTime(item.createdAt, now, uiLanguage)}</time>
                  <span class={['pill', 'source', entry.badge.tone]}>
                    <BadgeIcon size={10} strokeWidth={1.9} aria-hidden="true" />{entry.badge.label}
                  </span>
                </span>
              </ListRow>
              <IconButton size="sm" class="revision-restore" disabled={actionDisabled}
                title={t('restore')} label={t('restore') + ' · ' + name + ' · ' + date}
                onclick={() => void run(() => editor.restore(item.id), 'revisionRestored')}>
                <RotateCcw size={14} strokeWidth={1.75} />
              </IconButton>
            </li>
          {/if}
        {/each}
      </ul>
    </div>
  {/if}
</div>

<style>
  .history-panel { min-block-size: 0; display: flex; flex-direction: column; gap: 4px; min-inline-size: 0; }
  .snapshot-form { display: flex; align-items: center; gap: 6px; padding: 2px; }
  .snapshot-form :global(.snapshot-name) { flex: 1; min-inline-size: 0; min-block-size: 30px; font-size: var(--fs-13); }
  .snapshot-form :global(button) { flex: none; min-block-size: 30px; }
  .popover-note { margin: 2px 6px; font-size: var(--fs-12); }
  .muted { color: var(--quiet); }

  .filter-bar {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 2px;
    margin: 0 2px 4px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .filter-bar :global(.filter-tab) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-block-size: 26px;
    padding: 0 8px;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    gap: 5px;
  }
  .filter-bar :global(.filter-tab:hover:not([aria-selected="true"])) { color: var(--ink); background: var(--hover); }
  .filter-bar :global(.filter-tab[aria-selected="true"]) { background: var(--elevated); color: var(--ink); box-shadow: var(--raise-1); }
  .filter-count {
    font-size: var(--fs-11);
    color: var(--quiet);
    font-variant-numeric: tabular-nums;
  }
  :global(.filter-tab[aria-selected="true"]) .filter-count { color: var(--muted); }

  .revisions-scroll {
    overflow-y: auto;
    overscroll-behavior: contain;
    min-block-size: 0;
  }
  .revisions {
    display: grid;
    align-content: start;
    grid-auto-rows: max-content;
    gap: var(--ui-row-gap);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .revision {
    position: relative;
    flex: none;
    display: flex;
    align-items: center;
    border-radius: var(--r-control);
  }
  .revision.ai-turn {
    background: color-mix(in srgb, var(--surface) 55%, transparent);
    box-shadow: var(--raise-edge);
  }
  .revision:hover, .revision:focus-within { background: var(--hover); }
  .revision.ai-turn:hover, .revision.ai-turn:focus-within {
    background: color-mix(in srgb, var(--accent-tint) 45%, var(--hover));
  }

  .revision :global(.revision-open) {
    flex: 1;
    min-inline-size: 0;
    display: grid;
    justify-content: stretch;
    justify-items: start;
    gap: 3px;
    min-block-size: 44px;
    padding-block: 7px; padding-inline: 9px 38px;
    border-radius: var(--r-control);
    background: transparent;
    text-align: start;
    white-space: normal;
    font-weight: 400;
  }
  .revision :global(.revision-open):hover:not(:disabled) { background: transparent; }
  .revision :global(.revision-open):focus-visible { outline-offset: -2px; }

  .revision-name {
    max-inline-size: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
  }
  .revision-meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    color: var(--muted);
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
  }

  .revision :global(.turn-open) { gap: 4px; padding-block: 8px; }
  .turn-head {
    inline-size: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-inline-size: 0;
  }
  .turn-actor {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 600;
  }
  .turn-model {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .turn-head time {
    flex: none;
    color: var(--quiet);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
  }
  .turn-summary {
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    color: var(--ink);
    font-size: var(--fs-12);
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .turn-foot {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 5px;
    margin-block-start: 1px;
  }
  .turn-view-cue {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    color: var(--accent);
    font-size: var(--fs-11);
    font-weight: 500;
  }

  .pill.source {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    block-size: 18px;
    padding-inline: 6px;
    border-radius: var(--r-chip);
    background: var(--pill);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    line-height: 1;
  }
  .pill.source.quiet { background: var(--surface); color: var(--quiet); }
  .pill.source.accent { background: var(--accent-tint); color: var(--accent); }
  .pill.source.warning { background: var(--warning-tint); color: var(--warning); }
  .pill.source.mcp {
    background: var(--accent-tint);
    color: var(--accent);
  }

  .revision :global(.revision-restore) {
    position: absolute;
    inset-inline-end: 6px;
    inset-block-start: 8px;
    color: var(--muted);
    opacity: 0;
    transition: opacity 120ms var(--ease);
  }
  .revision:not(.ai-turn) :global(.revision-restore) { inset-block-start: auto; }
  .revision:hover :global(.revision-restore), .revision:focus-within :global(.revision-restore) { opacity: 1; }
  .revision :global(.revision-restore):hover:not(:disabled) { color: var(--ink); background: var(--elevated); }
  @media (hover: none) { .revision :global(.revision-restore) { opacity: 1; } }
  @media (prefers-reduced-motion: reduce) { .revision :global(.revision-restore) { transition: none; } }
</style>
