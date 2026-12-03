<script lang="ts">
  import { Check, FileText, FileUp, FolderOpen, Minus, Trash2, X } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import type { Document } from '../api/workspace'
  import { writing } from '../api/writing'
  import { contextMenu } from '../stores/contextMenu.svelte'
  import Modal from './Modal.svelte'
  import { t, uiLanguage } from '../i18n.svelte'
  import { providers } from '../ai/providers'
  import { ai, type HarnessUsage, type UsageWindow } from '../api/ai'
  import { assistant } from '../stores/assistant.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { stripMarkdownPreview } from '../markdown'
  import Popover from './Popover.svelte'
  import StarterCards from './StarterCards.svelte'

  let { onopenSetup, oncreated, onimport }: {
    onopenSetup: (harnessId?: string) => void
    oncreated: () => void
    onimport: () => void
  } = $props()
  const recent = $derived([...studio.documents].sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt)).slice(0, 3))
  const date = $derived(new Intl.DateTimeFormat(uiLanguage, { month: 'short', day: 'numeric' }))
  const number = $derived(new Intl.NumberFormat(uiLanguage))
  const percent = $derived(new Intl.NumberFormat(uiLanguage, { style: 'percent' }))
  const checking = $derived(!assistant.harnesses && !assistant.detectionError)
  let usage = $state<HarnessUsage[]>()
  let deleting = $state<Document | null>(null)
  let busy = $state(false)
  let deleteError = $state('')

  function cardMenu(event: MouseEvent, item: Document) {
    contextMenu.open(event, [
      { label: 'Open', icon: FileText, disabled: studio.switching, run: () => studio.selectDocument(item.id) },
      'divider',
      { label: t('delete'), icon: Trash2, danger: true, run: () => { deleteError = ''; deleting = item } },
    ])
  }

  async function confirmDelete() {
    const item = deleting
    if (!item || busy) return
    busy = true
    deleteError = ''
    try {
      await writing.DeleteDocument(item.id, item.version)
      await studio.refresh()
      deleting = null
    } catch (cause) {
      deleteError = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  $effect(() => {
    usage = undefined
    if (!assistant.harnesses?.some(harness => harness.available)) return
    let current = true
    void ai.GetUsage().then(result => {
      if (current) usage = result ?? []
    }, () => {
      if (current) usage = []
    })
    return () => { current = false }
  })

  function usageValue(window: UsageWindow) {
    return window.usedPercent == null
      ? number.format(window.localRuns)
      : percent.format(window.usedPercent / 100)
  }
</script>

{#snippet usageStat(window: UsageWindow, label: string)}
  <div>
    <dt>{label} · {t(window.usedPercent == null ? 'localRuns' : 'cliQuota')}</dt>
    <dd><bdi>{usageValue(window)}</bdi></dd>
  </div>
{/snippet}

{#if deleting}
  <Modal title={t('deleteItem')} onclose={() => { if (!busy) deleting = null }}>
    <p><bdi>{deleting.title || t('untitled')}</bdi> · {t('confirmDelete')}</p>
    <div class="toolbar">
      <button disabled={busy} onclick={() => { deleting = null }}>{t('cancel')}</button>
      <button class="danger" disabled={busy} onclick={() => void confirmDelete()}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</button>
    </div>
    {#if deleteError}<p role="alert" class="error">{deleteError}</p>{/if}
  </Modal>
{/if}

<div class="start-screen" data-import-zone>
  <div class="start-content">
    {#if studio.loading}
      <p role="status">{t('openingWorkspace')}</p>
    {:else}
      {#if recent.length}
        <section>
          <h2>{t('continueWriting')}</h2>
          <div class="recent-grid">
            {#each recent as item (item.id)}
              {@const preview = stripMarkdownPreview(item.body, 400)}
              <button type="button" class="recent-card" disabled={studio.switching}
                onclick={() => void studio.selectDocument(item.id)} oncontextmenu={event => cardMenu(event, item)}>
                <FileText size={18} strokeWidth={1.65} />
                <strong dir="auto">{item.title || t('untitled')}</strong>
                {#if preview}<span dir="auto">{preview}</span>{/if}
                {#if Number.isFinite(Date.parse(item.updatedAt))}
                  <time datetime={item.updatedAt}>{date.format(new Date(item.updatedAt))}</time>
                {/if}
              </button>
            {/each}
          </div>
        </section>
      {/if}
      <section>
        <div class="start-heading">
          <h2>{t('startDocument')}</h2>
          <button type="button" class="ghost heading-action" disabled={studio.switching || !studio.folder} onclick={onimport}>
            <FileUp size={14} strokeWidth={1.75} />{t('importDocument')}
          </button>
        </div>
        <StarterCards blank {oncreated} />
      </section>
    {/if}

    <div class="start-status">
      <div class="status-row" role="group" aria-label={t('aiUsage')}>
        {#each providers as item (item.id)}
          {@const isAPI = item.id === 'openrouter'}
          {@const entry = usage?.find(value => value.harness === item.token || value.harness === item.id)}
          {#if assistant.available(item.id)}
            {@const label = item.label + ' · ' + t(isAPI ? 'configured' : 'installed') + ' · ' + t('aiUsage')}
            {@const summary = entry ? t('fiveHour') + ' / ' + t('weekly') : label}
            <Popover {label} title={summary} triggerClass="provider ghost" width="17rem">
              {#snippet trigger()}
                <span class="ready"><Check size={15} aria-hidden="true" /></span>
                <bdi>{item.label}</bdi>
                {#if entry}
                  <bdi class="stat" dir="ltr" aria-hidden="true">{usageValue(entry.fiveHour)} / {usageValue(entry.weekly)}</bdi>
                {/if}
              {/snippet}
              {#snippet children(close)}
                <div class="provider-details">
                  {#if entry}
                    <dl>
                      {#if entry.plan}
                        <div><dt>{t('plan')}</dt><dd><bdi>{entry.plan === 'Local CLI' ? t('localCLI') : entry.plan}</bdi></dd></div>
                      {/if}
                      {@render usageStat(entry.fiveHour, t('fiveHour'))}
                      {@render usageStat(entry.weekly, t('weekly'))}
                    </dl>
                  {:else}
                    <small role="status">{t(usage ? 'unavailable' : 'checking')}</small>
                  {/if}
                  <button class="ghost" type="button" onclick={() => { close(); onopenSetup(item.id) }}>
                    {t(isAPI ? 'apiKey' : 'defaultModelSetting')}
                  </button>
                </div>
              {/snippet}
            </Popover>
          {:else}
            {@const hint = checking ? t('checking')
              : assistant.detectionError ? t('unavailable')
              : isAPI ? t('notConfigured') + ' · ' + t('apiKey')
              : 'Not installed — click for install instructions'}
            <button class="provider ghost" type="button" title={hint} aria-label={item.label + ' · ' + hint}
              disabled={checking} onclick={() => onopenSetup(item.id)}>
              {#if checking || assistant.detectionError}
                <Minus size={15} aria-hidden="true" />
              {:else}
                <span class="missing"><X size={15} aria-hidden="true" /></span>
              {/if}
              <bdi>{item.label}</bdi>
            </button>
          {/if}
        {/each}
      </div>
      <div class="status-row folder-row">
        {#if studio.folder}<bdi class="folder-path" title={studio.folder.path}>{studio.folder.path}</bdi>{/if}
        <button class="ghost" type="button" disabled={studio.switching} onclick={() => void studio.openFolder()}>
          <FolderOpen size={14} strokeWidth={1.75} />{t('openFolder')}
        </button>
      </div>
    </div>
  </div>
</div>

<style>
  .start-screen { container-type: inline-size; min-block-size: 100%; background: var(--paper); }
  .start-content {
    display: grid;
    gap: 36px;
    max-inline-size: 1040px;
    margin-inline: auto;
    padding: clamp(28px, 6cqi, 72px) clamp(20px, 5cqi, 56px) 40px;
  }
  section { display: grid; gap: 14px; }
  .start-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  h2 { font-size: .9375rem; font-weight: 650; letter-spacing: -.01em; color: var(--ink); }
  .heading-action { min-block-size: 28px; padding-inline: 8px 10px; color: var(--muted); font-size: .8125rem; }
  .recent-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
  .recent-card {
    display: grid;
    grid-template-rows: auto auto 1fr auto;
    align-content: start;
    justify-content: stretch;
    justify-items: stretch;
    gap: 6px;
    min-block-size: 148px;
    min-inline-size: 0;
    white-space: normal;
    padding: 16px 16px 14px;
    text-align: start;
    background: var(--elevated);
    border: 1px solid var(--bezel);
    border-radius: 12px;
    box-shadow: var(--raise-1);
    font-weight: 400;
    transition: transform 140ms ease-out, box-shadow 140ms ease-out, border-color 140ms ease-out;
  }
  .recent-card:hover:not(:disabled) { background: var(--elevated); border-color: var(--field-line); box-shadow: var(--raise-2); transform: translateY(-1px); }
  .recent-card :global(svg) { color: var(--quiet); margin-block-end: 4px; }
  .recent-card strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: .9375rem;
    font-weight: 600;
    color: var(--ink);
  }
  .recent-card span {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow-wrap: anywhere;
    color: var(--muted);
    font-size: .8125rem;
    line-height: 1.6;
  }
  .recent-card span:dir(rtl) { font-family: var(--writing-font); font-size: .9375rem; }
  time { color: var(--quiet); font-size: .75rem; font-variant-numeric: tabular-nums; }
  .start-status {
    overflow: hidden;
    background: var(--chrome);
    border: 1px solid var(--bezel);
    border-radius: 12px;
  }
  .status-row { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 8px; padding: 10px 12px; }
  .status-row + .status-row { border-block-start: 1px solid var(--line); }
  .folder-row { padding-block: 6px; }
  .folder-row button { margin-inline-start: auto; min-block-size: 28px; padding-inline: 8px 10px; color: var(--muted); font-size: .8125rem; }
  .ready, .missing { display: inline-flex; }
  .ready { color: var(--success); }
  .missing { color: var(--quiet); }
  .stat { color: var(--muted); font-size: .75rem; font-variant-numeric: tabular-nums; }
  .provider-details { display: grid; gap: 6px; padding: 6px; font-size: .8125rem; }
  .provider-details dl, .provider-details dd { margin: 0; }
  .provider-details dl { display: grid; gap: 6px; }
  .provider-details dl div { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
  .provider-details dt { color: var(--muted); }
  .provider-details button { justify-self: start; }
  .folder-path {
    flex: 1 1 120px;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--quiet);
    font-size: .75rem;
    font-family: ui-monospace, "SF Mono", Menlo, monospace;
  }
  @container (max-width: 560px) { .recent-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @media (prefers-reduced-motion: reduce) { .recent-card { transition: none; } }
</style>
