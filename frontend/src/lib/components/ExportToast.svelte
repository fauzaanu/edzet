<script lang="ts">
  import { Check, ExternalLink, FolderOpen, X } from '@lucide/svelte'
  import { openExportedFile, revealExportedFile } from '../api/exports'
  import { t } from '../i18n.svelte'

  let { file, platform, onclose }: {
    file: { path: string; filename: string }; platform: string; onclose: () => void
  } = $props()

  let toast: HTMLDivElement
  let hovering = $state(false)
  let focused = $state(false)
  let busy = $state(false)
  let failed = $state(false)
  let previousFocus: HTMLElement | null = null
  let remaining = 9000
  const saved = $derived(t('exportSaved').split('{filename}'))
  const manager = $derived(platform === 'darwin' ? 'Finder' : platform === 'windows' ? 'Explorer' : 'Files')
  const revealTitle = $derived(t(platform === 'darwin' ? 'showInFinder' : platform === 'windows' ? 'showInExplorer' : 'showInFiles'))

  $effect(() => {
    if (hovering || focused || busy) return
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
        !document.querySelector('dialog:modal')) dismiss()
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

<svelte:window onkeydown={shortcuts} />

<div class="toast" bind:this={toast} role="group" aria-label={t('export')}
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
  <button class="icon ghost dismiss" type="button" onclick={dismiss} title={t('dismissExport')} aria-label={t('dismissExport')}>
    <X size={16} />
  </button>
  <div class="actions">
    <button class="primary" type="button" aria-disabled={busy} onclick={() => void launch(openExportedFile)}>
      <ExternalLink size={14} />{t('openExport')}
    </button>
    <button type="button" aria-disabled={busy} title={revealTitle} aria-label={revealTitle}
      onclick={() => void launch(revealExportedFile)}>
      <FolderOpen size={15} /><span lang="en">{manager}</span>
    </button>
  </div>
  {#if failed}<p class="error" role="alert">{t('exportActionFailed')}</p>{/if}
</div>

<style>
  .toast {
    position: absolute;
    z-index: 3;
    inset-block-end: 12px;
    inset-inline-end: 12px;
    inline-size: max-content;
    min-inline-size: min(17rem, calc(100% - 24px));
    max-inline-size: min(24rem, calc(100% - 24px));
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 6px 8px;
    padding: 9px;
    background: color-mix(in srgb, var(--chrome) 94%, transparent);
    border: 1px solid var(--field-line);
    border-radius: 12px;
    box-shadow: var(--glass-shadow);
    font-size: .875rem;
  }
  .summary { display: flex; align-items: center; gap: 8px; min-inline-size: 0; font-weight: 600; }
  .summary p { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .check {
    display: grid;
    place-items: center;
    flex: none;
    inline-size: 26px;
    block-size: 26px;
    border-radius: 50%;
    background: var(--pill);
  }
  .dismiss { inline-size: 28px; min-block-size: 28px; }
  .actions { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 6px; padding-inline-start: 34px; }
  .actions button { min-block-size: 30px; }
  .actions button[aria-disabled="true"] { opacity: .56; cursor: default; }
  .error { grid-column: 1 / -1; padding-inline-start: 34px; }
</style>
