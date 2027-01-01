<script lang="ts">
  import { Button, IconButton } from '../ui'
  import { Check, ExternalLink, FolderOpen, X } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import { openExportedFile, revealExportedFile } from '../api/exports'
  import { browserFeature } from '../browser/feature.svelte'
  import { t } from '../i18n.svelte'
  import { browserStore } from '../stores/browser.svelte'

  let { file, platform, onclose }: {
    file: { path: string; filename: string }; platform: string; onclose: () => void
  } = $props()

  let toast: HTMLDivElement
  let visibilityState = $state<DocumentVisibilityState>()
  let hovering = $state(false)
  let focused = $state(false)
  let busy = $state(false)
  let failed = $state(false)
  let previousFocus: HTMLElement | null = null
  let remaining = 9000
  const saved = $derived(t('exportSaved').split('{filename}'))
  const revealTitle = $derived(t(platform === 'darwin' ? 'showInFinder' : platform === 'windows' ? 'showInExplorer' : 'showInFiles'))

  $effect(() => {
    if (!browserFeature.enabled) return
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
    if (event.key === 'Escape' && !event.defaultPrevented && !event.isComposing &&
        !document.querySelector('dialog:modal, :popover-open')) dismiss()
  }

  async function launch(action: (path: string) => PromiseLike<void>) {
    if (busy) return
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

<div class="toast" bind:this={toast} data-browser-cutout="12" role="group" aria-label={t('export')}
  onpointerenter={() => { hovering = true }} onpointerleave={() => { hovering = false }}
  onfocusin={event => {
    if (!focused) previousFocus = event.relatedTarget instanceof HTMLElement ? event.relatedTarget : null
    focused = true
  }}
  onfocusout={event => { focused = event.relatedTarget instanceof Node && toast.contains(event.relatedTarget) }}>
  <div class="summary" role="status">
    <span class="check" aria-hidden="true"><Check size={15} strokeWidth={2.25} /></span>
    <p title={file.filename}>{saved[0]}<bdi>{file.filename}</bdi>{saved[1]}</p>
  </div>
  <IconButton class="dismiss" onclick={dismiss} title={t('dismissExport')} label={t('dismissExport')}>
    <X size={15} strokeWidth={1.75} />
  </IconButton>
  {#if file.path}
    <p class="path" data-selectable dir="ltr">{file.path}</p>
    <div class="actions">
      <Button variant="primary" size="sm" aria-disabled={busy} onclick={() => void launch(openExportedFile)}>
        <ExternalLink size={14} />{t('openExport')}
      </Button>
      <Button size="sm" aria-disabled={busy} title={revealTitle} aria-label={revealTitle}
        onclick={() => void launch(revealExportedFile)}>
        <FolderOpen size={15} /><span lang="en">{revealTitle}</span>
      </Button>
    </div>
  {/if}
  {#if failed}<p class="error" role="alert">{t('exportActionFailed')}</p>{/if}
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
  .toast :global(.dismiss) { inline-size: 28px; min-block-size: 28px; color: var(--quiet); }
  .path { grid-column: 1 / -1; padding-inline-start: 34px; overflow-wrap: anywhere; color: var(--muted); font-size: var(--fs-12); }
  .actions { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 6px; padding-inline-start: 34px; }
  .actions :global(button[aria-disabled="true"]) { background: var(--surface); color: var(--quiet); box-shadow: none; cursor: default; }
  .error { grid-column: 1 / -1; padding-inline-start: 34px; }
</style>
