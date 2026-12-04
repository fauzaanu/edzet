<script module lang="ts">
  import type { Revision } from '../api/workspace'

  /**
   * The revision most recently opened from this popover. SnapshotPreview reads
   * it for its meta line when its host does not pass a `revision` prop.
   */
  export const previewing = $state<{ revision: Revision | null }>({ revision: null })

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
  import { Camera, RotateCcw } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { t, uiLanguage } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { onpreview }: { onpreview?: (revision: Revision) => void } = $props()

  let label = $state('')
  let busy = $state(false)
  let error = $state('')
  let status = $state('')
  let loading = $state(true)
  let now = $state(Date.now())
  // Newest first, whatever order the service returns.
  let revisions = $derived([...editor.revisions].sort((a, b) =>
    Date.parse(b.createdAt) - Date.parse(a.createdAt) || b.version - a.version))

  onMount(() => {
    void editor.listRevisions().catch(cause => { error = errorMessage(cause) }).finally(() => { loading = false })
    const timer = setInterval(() => { now = Date.now() }, 60_000)
    return () => clearInterval(timer)
  })

  async function run(operation: () => Promise<boolean>, success: 'snapshotSaved' | 'revisionRestored') {
    if (busy || editor.locked || studio.switching) return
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

  function open(item: Revision) {
    if (!onpreview) return
    previewing.revision = item
    onpreview(item)
  }
</script>

<form class="snapshot-form" onsubmit={save}>
  <input class="snapshot-name" lang="dv" dir="auto" aria-label={t('snapshotName')}
    placeholder={t('snapshotName')} bind:value={label} />
  <button class="sm" type="submit" aria-disabled={busy || editor.locked} title={t('saveSnapshot')}>
    <Camera size={14} strokeWidth={1.75} />{t('save')}
  </button>
</form>
{#if status}<p class="popover-note" role="status">{status}</p>{/if}
{#if error}<p class="popover-note error" role="alert">{error}</p>{/if}
<hr class="popover-divider" />
{#if loading}
  <p class="popover-note muted" role="status">{t('loadingHistory')}</p>
{:else if !revisions.length && !error}
  <p class="popover-note muted">{t('noRevisions')}</p>
{:else}
  <ul class="revisions" aria-label={t('revisions')}>
    {#each revisions as item (item.id)}
      {@const name = item.label || t('version') + ' ' + item.version}
      {@const date = revisionDate(item.createdAt, uiLanguage)}
      {@const source = revisionSource(item.source)}
      <li class="revision">
        <button type="button" class="revision-open" disabled={busy} title={'Preview · ' + date}
          aria-label={'Preview · ' + name + ' · ' + date + ' · ' + source.label}
          onclick={() => open(item)}>
          <bdi class="revision-name">{name}</bdi>
          <span class="revision-meta">
            <time datetime={item.createdAt}>{relativeTime(item.createdAt, now, uiLanguage)}</time>
            <span class={['pill', 'source', source.tone]}>{source.label}</span>
          </span>
        </button>
        <button type="button" class="ghost icon sm revision-restore" aria-disabled={busy || editor.locked}
          title={t('restore')} aria-label={t('restore') + ' · ' + name + ' · ' + date}
          onclick={() => void run(() => editor.restore(item.id), 'revisionRestored')}>
          <RotateCcw size={14} strokeWidth={1.75} />
        </button>
      </li>
    {/each}
  </ul>
{/if}

<style>
  .snapshot-form { display: flex; align-items: center; gap: 6px; padding: 2px; }
  .snapshot-name { flex: 1; min-inline-size: 0; min-block-size: 32px; font-size: var(--fs-13); }
  .snapshot-form button { min-block-size: 32px; }
  .muted { color: var(--quiet); }
  .revisions { display: grid; gap: 1px; margin: 0; padding: 0; list-style: none; }
  .revision { position: relative; display: flex; align-items: center; border-radius: var(--r-control); }
  .revision:hover, .revision:focus-within { background: var(--hover); }
  .revision-open {
    flex: 1;
    min-inline-size: 0;
    display: grid;
    justify-content: stretch;
    justify-items: start;
    gap: 2px;
    min-block-size: 44px;
    padding: 6px 40px 6px 8px;
    border-radius: var(--r-control);
    background: transparent;
    text-align: start;
    white-space: normal;
    font-weight: 400;
  }
  .revision-open:hover:not(:disabled) { background: transparent; }
  .revision-open:focus-visible { outline-offset: -2px; }
  .revision-name {
    max-inline-size: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
  }
  .revision-meta { display: flex; align-items: center; gap: 6px; color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .pill.source { block-size: 18px; padding-inline: 6px; font-size: 11px; }
  .pill.source.mcp { background: light-dark(rgb(114 81 165 / 11%), rgb(197 169 255 / 14%)); color: light-dark(#6741a8, #c5a9ff); }
  .revision-restore {
    position: absolute;
    inset-inline-end: 6px;
    color: var(--muted);
    opacity: 0;
    transition: opacity 120ms var(--ease);
  }
  .revision:hover .revision-restore, .revision:focus-within .revision-restore { opacity: 1; }
  .revision-restore:hover:not(:disabled) { color: var(--ink); background: var(--elevated); }
  @media (hover: none) { .revision-restore { opacity: 1; } }
  @media (prefers-reduced-motion: reduce) { .revision-restore { transition: none; } }
</style>
