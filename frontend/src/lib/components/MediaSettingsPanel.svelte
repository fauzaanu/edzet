<script lang="ts">
  import { Button, FileInput, IconButton } from '../ui'
  import { Film, ImageOff, Music, RefreshCw, Trash2, Upload } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { workspace, type MediaItem } from '../api/workspace'
  import { t } from '../i18n.svelte'
  import { encodeMediaPath } from '../media'
  import { hooks } from '../plugins/core.svelte'
  import { studio } from '../stores/workspace.svelte'
  import SettingsHeading from './SettingsHeading.svelte'

  let { active }: { active: boolean } = $props()
  let mediaItems = $state<MediaItem[]>([])
  let mediaLoading = $state(false)
  let mediaBusy = $state(false)
  let mediaError = $state('')
  let confirmingMedia = $state<string | null>(null)
  let confirmingCleanup = $state(false)
  let brokenThumbs = $state<Record<string, true>>({})
  let mediaRequest = 0
  const orphans = $derived(mediaItems.filter(item => item.orphan))

  // The navigation badge is available before visiting Media. Only mount thumbnails while visible.
  export function unusedCount() {
    return orphans.length
  }

  export function dismiss() {
    if (!confirmingMedia && !confirmingCleanup) return false
    confirmingMedia = null
    confirmingCleanup = false
    return true
  }

  $effect(() => {
    if (!active) {
      confirmingMedia = null
      confirmingCleanup = false
    }
  })

  $effect(() => {
    void studio.folder?.path
    mediaItems = []
    brokenThumbs = {}
    confirmingMedia = null
    confirmingCleanup = false
    void loadMedia()
  })

  let lastMediaRevision = untrack(() => studio.mediaRevision)
  $effect(() => {
    const rev = studio.mediaRevision
    if (rev === lastMediaRevision) return
    lastMediaRevision = rev
    if (studio.folder?.path) void loadMedia(true)
  })

  async function loadMedia(keepError = false) {
    const request = ++mediaRequest
    if (!studio.folder) {
      mediaItems = []
      mediaError = ''
      mediaLoading = false
      confirmingMedia = null
      confirmingCleanup = false
      return
    }
    mediaLoading = true
    if (!keepError) mediaError = ''
    try {
      const items = await workspace.ListMedia()
      if (request === mediaRequest) {
        mediaItems = items ?? []
        if (confirmingMedia && !mediaItems.some(item => item.path === confirmingMedia)) confirmingMedia = null
        if (!mediaItems.some(item => item.orphan)) confirmingCleanup = false
      }
    } catch (cause) {
      if (request === mediaRequest) mediaError = errorMessage(cause)
    } finally {
      if (request === mediaRequest) mediaLoading = false
    }
  }

  const maxMediaBytes = 16 * 1024 * 1024
  let mediaInput = $state<HTMLInputElement>()

  function base64Of(bytes: Uint8Array) {
    let binary = ''
    for (let index = 0; index < bytes.length; index += 0x8000) {
      binary += String.fromCharCode(...bytes.subarray(index, index + 0x8000))
    }
    return btoa(binary)
  }

  /** Bytes from a media:beforeImport result, or null when it gave none. */
  function bytesOf(value: unknown): Uint8Array | null {
    if (value instanceof Uint8Array) return value
    if (value instanceof ArrayBuffer) return new Uint8Array(value)
    return null
  }

  /**
   * Imports picked files into assets/. Plugins see each file through the
   * media:beforeImport filter first: they may rename or transform it, or skip
   * it by returning false, null or { reject: true }.
   */
  async function importMedia(files: File[]) {
    const vault = studio.folder?.path
    if (!vault || studio.switching || mediaBusy || !files.length) return
    mediaBusy = true
    mediaError = ''
    try {
      for (const file of files) {
        if (studio.switching || studio.folder?.path !== vault) break
        let filename = file.name
        let mimeType = file.type
        let data: Uint8Array = new Uint8Array(await file.arrayBuffer())
        if (hooks.hasFilter('media:beforeImport')) {
          const result: unknown = await hooks.applyFilters('media:beforeImport', { filename, mimeType, data })
          if (result === false || result === null) continue
          if (result && typeof result === 'object') {
            const decision = result as { reject?: unknown; filename?: unknown; mimeType?: unknown; data?: unknown }
            if (decision.reject === true) continue
            if (typeof decision.filename === 'string' && decision.filename.trim()) {
              filename = decision.filename.trim().replace(/[\\/]/g, '-').slice(0, 200)
            }
            if (typeof decision.mimeType === 'string') mimeType = decision.mimeType
            data = bytesOf(decision.data) ?? data
          }
        }
        if (data.byteLength > maxMediaBytes) throw new Error(filename + ' exceeds 16 MiB.')
        if (studio.switching || studio.folder?.path !== vault) break
        const path = await workspace.ImportMediaBytes(filename, base64Of(data))
        if (hooks.hasAction('media:afterImport')) void hooks.doAction('media:afterImport', { filename, path, mimeType })
      }
    } catch (cause) {
      mediaError = errorMessage(cause)
    } finally {
      mediaBusy = false
      if (mediaInput) mediaInput.value = ''
      await loadMedia(true)
    }
  }

  async function removeMedia(item: MediaItem) {
    if (studio.switching || mediaBusy) return
    mediaBusy = true
    mediaError = ''
    try {
      await workspace.DeleteMedia(item.path, !item.orphan)
      confirmingMedia = null
      await loadMedia(true)
    } catch (cause) {
      mediaError = errorMessage(cause)
    } finally {
      mediaBusy = false
    }
  }

  /** Deletes only unreferenced files; referenced files are never forced here. */
  async function cleanUpMedia() {
    const vault = studio.folder?.path
    if (!vault || studio.switching || mediaBusy || !orphans.length) return
    mediaBusy = true
    mediaError = ''
    try {
      for (const item of orphans) {
        if (studio.switching || studio.folder?.path !== vault) break
        await workspace.DeleteMedia(item.path, false)
      }
      confirmingCleanup = false
    } catch (cause) {
      mediaError = errorMessage(cause)
    } finally {
      await loadMedia(true)
      mediaBusy = false
    }
  }

  function formatBytes(size: number) {
    if (size < 1024) return `${size} B`
    if (size < 1024 * 1024) return `${(size / 1024).toFixed(size < 10 * 1024 ? 1 : 0)} KB`
    return `${(size / (1024 * 1024)).toFixed(1)} MB`
  }

  function mediaUsageTitle(item: MediaItem) {
    const ids = item.documentIds ?? []
    if (!ids.length) return 'Not referenced by any document'
    const names = ids.map(id => studio.documents.find(doc => doc.id === id)?.title || t('untitled'))
    return 'Used in: ' + names.join(', ')
  }

  function plural(count: number, word: string) {
    return count + ' ' + word + (count === 1 ? '' : 's')
  }

</script>

{#if active}
  <SettingsHeading title="Media">
    <FileInput bind:ref={mediaInput} multiple accept="image/*,audio/*,video/*" hidden
      onchange={event => void importMedia(Array.from(event.currentTarget.files ?? []))} />
    <Button variant="ghost" size="sm" disabled={!studio.folder || studio.switching || mediaBusy}
      title="Import media files into assets/" onclick={() => mediaInput?.click()}>
      <Upload size={13} strokeWidth={1.75} />Import
    </Button>
    <Button variant="ghost" size="sm" disabled={!studio.folder || studio.switching || mediaLoading || mediaBusy}
      title="Reload vault media" onclick={() => void loadMedia()}>
      <RefreshCw size={13} strokeWidth={1.75} />{t('refresh')}
    </Button>
  </SettingsHeading>
  <p class="helper">Images, audio and video in the vault's <code>assets/</code> folder.</p>
  {#if !studio.folder}
    <p class="empty">Open a folder to manage vault media.</p>
  {:else if mediaLoading && !mediaItems.length}
    <p class="empty" role="status">Loading media…</p>
  {:else if !mediaItems.length}
    <p class="empty">No media files in assets/.</p>
  {:else}
    <div class="summary">
      {#if confirmingCleanup}
        <span class="summary-text" role="alert">Delete {plural(orphans.length, 'unused file')}? Referenced files are kept.</span>
        <Button size="sm" disabled={mediaBusy || studio.switching} onclick={() => { confirmingCleanup = false }}>{t('cancel')}</Button>
        <Button variant="danger" size="sm" disabled={mediaBusy || studio.switching} onclick={() => void cleanUpMedia()}>
          <Trash2 size={13} strokeWidth={1.75} />{t('delete')}
        </Button>
      {:else}
        <span class="summary-text">
          {plural(mediaItems.length, 'file')} · {formatBytes(mediaItems.reduce((total, item) => total + item.size, 0))}
          {#if orphans.length}<span class="summary-warning"> · {plural(orphans.length, 'unused file')}</span>{/if}
        </span>
        {#if orphans.length}
          <Button size="sm" disabled={mediaBusy || studio.switching} title="Delete media files no document references"
            onclick={() => { confirmingCleanup = true; confirmingMedia = null }}>Clean up</Button>
        {/if}
      {/if}
    </div>
    <ul class="media-list" aria-label="Vault media">
      {#each mediaItems as item (item.path)}
        {@const refCount = item.documentIds?.length ?? 0}
        <li class="media-row">
          <span class="media-thumb" aria-hidden="true">
            {#if item.kind === 'image' && !brokenThumbs[item.path]}
              <img src={'/edzet-media/' + encodeMediaPath(item.path)} alt="" loading="lazy"
                onerror={() => { brokenThumbs[item.path] = true }} />
            {:else if item.kind === 'image'}
              <ImageOff size={16} strokeWidth={1.6} />
            {:else if item.kind === 'video'}
              <Film size={16} strokeWidth={1.6} />
            {:else}
              <Music size={16} strokeWidth={1.6} />
            {/if}
          </span>
          <span class="media-info">
            <span class="media-title">
              <bdi dir="auto" class="media-name" title={item.path}>{item.name}</bdi>
              {#if item.orphan}<span class="pill warning" title="No document references this file">Unused</span>{/if}
            </span>
            <small class="media-meta" title={mediaUsageTitle(item)}>
              {formatBytes(item.size)} · {item.kind}{#if !item.orphan} · Used in {plural(refCount, 'doc')}{/if}
            </small>
          </span>
          {#if confirmingMedia === item.path}
            <span class="row-confirm">
              <Button size="sm" disabled={mediaBusy || studio.switching} onclick={() => { confirmingMedia = null }}>{t('cancel')}</Button>
              <Button variant="danger" size="sm" disabled={mediaBusy || studio.switching}
                title={item.orphan ? 'Delete unused file' : `Used by ${refCount} document(s). Delete anyway`}
                onclick={() => void removeMedia(item)}>{item.orphan ? t('delete') : 'Delete anyway'}</Button>
            </span>
          {:else}
            <IconButton size="sm" class="row-delete" disabled={mediaBusy || studio.switching}
              title={item.orphan ? 'Delete media' : `Delete media (${mediaUsageTitle(item)})`}
              label={t('delete') + ' · ' + item.name}
              onclick={() => { confirmingMedia = item.path; confirmingCleanup = false }}>
              <Trash2 size={14} strokeWidth={1.75} />
            </IconButton>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
  {#if mediaError}<p class="error" role="alert">{mediaError}</p>{/if}
{/if}

<style>
  .helper { margin-block: 0 14px; color: var(--muted); font-size: var(--fs-13); line-height: 1.5; }
  .helper code { font-size: var(--fs-12); }
  .empty { padding: 14px 0; color: var(--quiet); font-size: var(--fs-13); }

  .media-list {
    gap: var(--ui-row-gap);
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    grid-auto-rows: max-content;
    margin: 0;
    list-style: none;
    padding: 0 14px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
  }
  .summary {
    display: flex;
    align-items: center;
    gap: 8px;
    min-block-size: 32px;
    margin-block-end: 6px;
    color: var(--muted);
    font-size: var(--fs-13);
    font-variant-numeric: tabular-nums;
  }
  .summary-text { flex: 1; min-inline-size: 0; }
  .summary-warning { color: var(--warning); }
  .media-row {
    flex: none;
    display: flex;
    align-items: center;
    gap: 12px;
    min-block-size: 52px;
    padding-block: 8px;
    min-inline-size: 0;
  }
  .media-row + .media-row { border-block-start: 1px solid var(--line); }
  .media-thumb {
    flex: none;
    inline-size: 36px;
    block-size: 36px;
    display: grid;
    place-items: center;
    overflow: hidden;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--quiet);
  }
  .media-thumb img { inline-size: 100%; block-size: 100%; object-fit: cover; display: block; }
  .media-info { flex: 1; min-inline-size: 0; display: grid; gap: 2px; }
  .media-title { display: flex; align-items: center; gap: 8px; min-inline-size: 0; }
  .media-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--fs-control); font-weight: 500; }
  .media-meta { color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .row-confirm { display: flex; align-items: center; gap: 6px; flex: none; }
  .media-row :global(.row-delete) { color: var(--quiet); }
  .media-row :global(.row-delete:hover:not(:disabled)) { color: var(--danger); background: var(--danger-tint); }
  @container preferences (max-width: 395px) {
    .summary, .media-row { flex-wrap: wrap; }
    .row-confirm { margin-inline-start: auto; }
    .media-info, .summary-text { flex-basis: 110px; }
  }
</style>
