<script lang="ts">
  import { Button, IconButton } from '../ui'
  import { Check, CircleAlert, ExternalLink, FolderOpen, X } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import { openExportedFile, revealExportedFile } from '../api/exports'
  import { openVaultFile, revealVaultFile } from '../api/workspace'
  import type { BrowserDownload } from '../browser/downloads'
  import { studio } from '../stores/workspace.svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { t } from '../i18n.svelte'
  import { browserStore } from '../stores/browser.svelte'

  let { file, platform, onclose }: {
    file: { path: string; filename: string } | BrowserDownload; platform: string; onclose: () => void
  } = $props()

  const detailId = $props.id()
  let toast: HTMLDivElement
  let visibilityState = $state<DocumentVisibilityState>()
  let hovering = $state(false)
  let focused = $state(false)
  let busy = $state(false)
  let failed = $state(false)
  let previousFocus: HTMLElement | null = null
  let remaining = 9000
  const download = $derived('kind' in file ? file : undefined)
  const failure = $derived(download?.kind === 'failed' ? download : undefined)
  const saved = $derived(t(download ? 'downloadSaved' : 'exportSaved').split('{filename}'))
  // Downloads belong to the vault. Never open a namesake after switching folders.
  const canLaunch = $derived.by(() => {
    if (!('kind' in file)) return !!file.path
    if (file.kind === 'failed' || !file.fullPath || !studio.folder || studio.switching) return false
    const folder = studio.folder.path.replaceAll('\\', '/').replace(/\/$/, '')
    return file.fullPath.replaceAll('\\', '/') === folder + '/' + file.path
  })
  const revealTitle = $derived(t(platform === 'darwin' ? 'showInFinder' : platform === 'windows' ? 'showInExplorer' : 'showInFiles'))

  $effect(() => {
    if (!browserFeature.enabled) return
    void canLaunch
    void failed
    untrack(() => browserStore.requestBoundsSync())
    return () => untrack(() => browserStore.requestBoundsSync())
  })

  $effect(() => {
    if (visibilityState !== 'visible' || hovering || focused || busy) return
    const started = performance.now()
    const timer = setTimeout(onclose, remaining)
    return () => {
      clearTimeout(timer)
      remaining = Math.max(0, remaining - (performance.now() - started))
    }
  })

  function dismiss() {
    if (toast.contains(document.activeElement)) previousFocus?.focus()
    onclose()
  }

  function shortcuts(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing ||
        document.querySelector('dialog:modal, :popover-open')) return
    const activeToast = document.activeElement?.closest('.toast')
    if (activeToast && activeToast !== toast) return
    event.preventDefault()
    dismiss()
  }

  async function launch(action: (path: string) => PromiseLike<void>) {
    if (busy || !canLaunch || !('path' in file)) return
    busy = true
    failed = false
    try {
      await action(file.path)
    } catch {
      failed = true
    } finally {
      busy = false
    }
  }
</script>

<svelte:document bind:visibilityState />
<svelte:window onkeydown={shortcuts} />

<div class="toast" bind:this={toast} data-browser-cutout="12" role="group" aria-label={download ? 'Browser download' : t('export')}
  onpointerenter={() => { hovering = true }} onpointerleave={() => { hovering = false }}
  onfocusin={event => {
    if (!focused) previousFocus = event.relatedTarget instanceof HTMLElement ? event.relatedTarget : null
    focused = true
  }}
  onfocusout={event => { focused = event.relatedTarget instanceof Node && toast.contains(event.relatedTarget) }}>
  <div class="summary" role={failure ? 'alert' : 'status'} aria-describedby={download ? detailId : undefined}>
    {#if failure}
      <span class="check warning" aria-hidden="true"><CircleAlert size={16} /></span>
      <p>{failure.blocked ? 'Download blocked' : 'Download failed'}</p>
    {:else}
      <span class="check" aria-hidden="true"><Check size={15} strokeWidth={2.25} /></span>
      <p title={file.filename}>{saved[0]}<bdi>{file.filename}</bdi>{saved[1]}</p>
    {/if}
  </div>
  <IconButton class="dismiss" onclick={dismiss} title={t('dismissExport')} label={t('dismissExport')}>
    <X size={15} strokeWidth={1.75} />
  </IconButton>
  {#if failure}
    <p id={detailId} class="path" data-selectable>
      {#if failure.filename}<bdi>{failure.filename}</bdi>{' · '}{/if}<bdi>{failure.reason}</bdi>
    </p>
  {:else if 'path' in file && file.path}
    <p id={detailId} class="path" data-selectable dir="ltr">
      {file.path}{#if download?.kind === 'downloaded' && download.size}<span class="size">{' · ' + download.size}</span>{/if}
    </p>
  {/if}
  {#if canLaunch}
    <div class="actions">
      <Button variant="primary" size="sm" aria-disabled={busy} onclick={() => void launch(download ? openVaultFile : openExportedFile)}>
        <ExternalLink size={14} />{t('openExport')}
      </Button>
      <Button size="sm" aria-disabled={busy} title={revealTitle} aria-label={revealTitle}
        onclick={() => void launch(download ? revealVaultFile : revealExportedFile)}>
        <FolderOpen size={15} /><span lang="en">{revealTitle}</span>
      </Button>
    </div>
  {/if}
  {#if failed}<p class="error" role="alert">{download ? 'Could not access the downloaded file in Assets.' : t('exportActionFailed')}</p>{/if}
</div>

<style>
  .toast {
    position: relative;
    flex: none;
    align-self: flex-end;
    pointer-events: auto;
    inline-size: max-content;
    min-inline-size: min(18rem, 100%);
    max-inline-size: min(24rem, 100%);
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 8px;
    padding-block: 10px 12px;
    padding-inline: 12px 8px;
    background: var(--elevated);
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    font-size: var(--fs-13);
  }
  @media (prefers-reduced-motion: no-preference) {
    .toast { animation: toast-in 160ms var(--ease); }
    .actions :global(button svg) { transition: transform 120ms var(--ease); }
    .actions :global(button:active:not(:focus-visible, [aria-disabled="true"]) svg) { transform: scale(.92); }
  }
  @keyframes toast-in {
    from { opacity: 0; translate: 0 4px; }
  }
  .summary { display: flex; align-items: center; gap: 10px; min-inline-size: 0; font-weight: 500; }
  .summary p { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .check {
    display: grid;
    place-items: center;
    flex: none;
    inline-size: 24px;
    block-size: 24px;
    border-radius: var(--r-circle);
    background: var(--success-tint);
    color: var(--success);
  }
  .warning { background: var(--danger-tint); color: var(--danger); }
  .size { white-space: nowrap; }
  .path { max-block-size: 6lh; overflow-y: auto; }
  .toast :global(.dismiss) { inline-size: 28px; min-block-size: 28px; color: var(--quiet); }
  .path { grid-column: 1 / -1; padding-inline-start: 34px; overflow-wrap: anywhere; color: var(--muted); font-size: var(--fs-12); }
  .actions { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 6px; padding-inline-start: 34px; }
  .actions :global(button[aria-disabled="true"]) { background: var(--surface); color: var(--quiet); box-shadow: none; cursor: default; }
  .error { grid-column: 1 / -1; padding-inline-start: 34px; }
</style>
