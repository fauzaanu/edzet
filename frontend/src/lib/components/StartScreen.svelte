<script lang="ts">
  import { Check, FileText, FileUp, FolderOpen, Minus, X } from '@lucide/svelte'
  import { i18n, t } from '../i18n.svelte'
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
  const date = $derived(new Intl.DateTimeFormat(i18n.language, { month: 'short', day: 'numeric' }))
  const number = $derived(new Intl.NumberFormat(i18n.language))
  const percent = $derived(new Intl.NumberFormat(i18n.language, { style: 'percent' }))
  const checking = $derived(!assistant.harnesses && !assistant.detectionError)
  let usage = $state<HarnessUsage[]>()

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
                onclick={() => void studio.selectDocument(item.id)}>
                <FileText size={20} strokeWidth={1.65} />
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
          <button type="button" disabled={studio.switching || !studio.folder} onclick={onimport}>
            <FileUp size={15} />{t('importDocument')}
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
              : i18n.language === 'en' ? 'Not installed — click for install instructions'
              : t('missing') + ' · ' + t('installCLI')}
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
          <FolderOpen size={15} />{t('openFolder')}
        </button>
      </div>
    </div>
  </div>
</div>

<style>
  .start-screen { container-type: inline-size; min-block-size: 100%; }
  .start-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  .start-content {
    display: grid;
    gap: 32px;
    max-inline-size: 1120px;
    margin-inline: auto;
    padding: clamp(20px, 5cqi, 60px);
  }
  section { display: grid; gap: 12px; }
  h2 { font-size: 1.2rem; font-weight: 650; }
  .recent-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
  .recent-card {
    display: grid;
    align-content: start;
    justify-content: stretch;
    justify-items: start;
    gap: 6px;
    min-inline-size: 0;
    white-space: normal;
    padding: 14px;
    text-align: start;
    background: var(--glass);
    border: 1px solid var(--bezel);
    border-radius: 8px;
    box-shadow: var(--sheen);
  }
  .recent-card strong { overflow-wrap: anywhere; font-size: 1.02rem; }
  .recent-card span {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow-wrap: anywhere;
  }
  .recent-card span, time, .recent-card :global(svg) { color: var(--muted); }
  .recent-card span { font-size: .94rem; line-height: 1.65; }
  time { font-size: .875rem; }
  .start-status { background: var(--glass); border: 1px solid var(--bezel); border-radius: 8px; box-shadow: var(--sheen); }
  .status-row { display: flex; align-items: center; flex-wrap: wrap; gap: 5px 10px; padding: 5px 8px; }
  .status-row + .status-row { border-block-start: 1px solid var(--bezel); }
  .folder-row button { margin-inline-start: auto; }
  .status-row :global(button.provider) {
    min-block-size: 28px;
    gap: 5px;
    padding-inline: 8px;
    border: 1px solid var(--bezel);
    border-radius: 999px;
    font-size: .8125rem;
  }
  .ready, .missing { display: inline-flex; }
  .ready { color: light-dark(#27734f, #68bd92); }
  .missing { color: var(--muted); }
  .stat { color: var(--muted); font-size: .75rem; font-variant-numeric: tabular-nums; }
  .provider-details { display: grid; gap: 6px; padding: 5px; font-size: .8125rem; }
  .provider-details dl, .provider-details dd { margin: 0; }
  .provider-details dl { display: grid; gap: 5px; }
  .provider-details dl div { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
  .provider-details dt { color: var(--muted); }
  .provider-details button { justify-self: start; }
  .folder-path {
    flex: 1 1 120px;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-size: .8125rem;
  }
  @container (max-width: 470px) { .recent-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
