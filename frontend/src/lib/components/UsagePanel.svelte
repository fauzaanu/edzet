<script module lang="ts">
  // Share display preferences across usage views. Never persist reports or balances.
  const visibilityKey = 'edzet:usage:hidden'
  function loadHidden(): string[] {
    try {
      const stored = JSON.parse(localStorage.getItem(visibilityKey) ?? '[]')
      if (Array.isArray(stored)) return stored.filter(id => typeof id === 'string')
    } catch { /* Storage is optional. */ }
    return []
  }
  let hidden = $state.raw(loadHidden())

  function setHidden(id: string, hide: boolean) {
    hidden = hide ? [...hidden, id] : hidden.filter(item => item !== id)
    try { localStorage.setItem(visibilityKey, JSON.stringify(hidden)) } catch { /* Session only. */ }
  }
</script>

<script lang="ts">
  import { Button, IconButton } from '../ui'
  import { Eye, EyeOff, RefreshCw, RotateCw } from '@lucide/svelte'
  import { onMount, tick } from 'svelte'
  import { type HarnessUsage, type QuotaWindow } from '../api/ai'
  import { clampPercent, periodName, quotaGroups, quotaTone, untilReset, usageBalance, usageHarness, usageName } from '../ai/quota'
  import { t, uiLanguage } from '../i18n.svelte'
  import { onProvidersSynced, providers } from '../ai/providers'
  import { refreshUsage } from '../ai/refresh'
  import { creditReports, refreshCredits } from '../plugins/credits.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { sharedUsage } from '../stores/modelPicker.svelte'
  import ProviderIcon from './ProviderIcon.svelte'

  let detailList = $state<HTMLDivElement>()
  const usage = $derived([...sharedUsage.entries, ...creditReports])
  const visible = $derived(usage.filter(entry => !hidden.includes(entry.harness)))
  const concealed = $derived(usage.filter(entry => hidden.includes(entry.harness)))
  let refreshing = $state(false)
  let refreshFailed = $state(false)
  const loading = $derived(refreshing || sharedUsage.loading || (!sharedUsage.updatedAt && !sharedUsage.failed && !refreshFailed))
  const failed = $derived(sharedUsage.failed || refreshFailed)
  let now = $state(Date.now())
  const refreshLabel = $derived(t('refresh') + ' · ' + t('usageTitle'))
  const name = (entry: HarnessUsage) => usageName(entry, providers)

  async function changeVisibility(event: MouseEvent, id: string, hide: boolean) {
    setHidden(id, hide)
    if (event.detail === 0) {
      await tick()
      detailList?.querySelector<HTMLButtonElement>(`button[data-provider="${CSS.escape(id)}"]`)?.focus()
    }
  }

  async function refresh(force = false) {
    if (force) {
      refreshing = true
      refreshFailed = false
      try {
        await refreshUsage()
        await sharedUsage.load(true)
      } catch {
        refreshFailed = true
      } finally {
        refreshing = false
        now = Date.now()
      }
      return
    }
    refreshFailed = false
    await sharedUsage.load(false)
    now = Date.now()
  }

  onMount(() => {
    let mounted = true
    void refresh(false)
    const timer = setInterval(() => { now = Date.now() }, 60_000)
    const unsubscribe = onProvidersSynced(() => {
      void assistant.whenHarnessesReady().finally(() => {
        if (mounted) void refresh(true)
      })
    })
    return () => {
      mounted = false
      clearInterval(timer)
      unsubscribe()
    }
  })

  const left = (window: QuotaWindow) => clampPercent(window.leftPercent)
  const leftText = (window: QuotaWindow) => window.paused ? t('quotaPaused') : left(window) + '% ' + t('quotaLeft')

  function observed(entry: HarnessUsage) {
    const at = entry.observedAt ? Date.parse(entry.observedAt) : NaN
    if (entry.harness !== 'claude' || !Number.isFinite(at)) return ''
    return t('quotaAsOfRun') + ' · ' + new Date(at).toLocaleString(uiLanguage, { dateStyle: 'medium', timeStyle: 'short' })
  }

  const providerCount = $derived(visible.length === 1 ? '1 provider' : `${visible.length} providers`)
</script>

{#snippet bar(window: QuotaWindow, label: string)}
  {@const tone = !window.paused ? quotaTone(window.leftPercent) : 'none'}
  <span class="bar" data-tone={tone} role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100}
    aria-valuenow={left(window)} aria-valuetext={leftText(window)}>
    {#if !window.paused}<span class="bar-fill" style:inline-size={`${left(window)}%`}></span>{/if}
  </span>
{/snippet}

{#snippet brand(entry: HarnessUsage, size: number)}
  {@const harness = usageHarness(entry, providers)}
  <ProviderIcon provider={harness ?? entry.harness} {size} />
{/snippet}

{#snippet windowRow(window: QuotaWindow)}
  {@const reset = untilReset(window.resetAt, now)}
  {@const tone = window.paused ? 'none' : quotaTone(window.leftPercent)}
  {@const label = periodName(window.period)}
  <div class="window" data-tone={tone}
    title={[label, leftText(window), window.resetAt ? t('quotaReset') + ' ' + new Date(window.resetAt).toLocaleString(uiLanguage) : ''].filter(Boolean).join(' · ')}>
    <div class="window-head">
      <span class="window-period">{label}</span>
      <span class="window-value">{leftText(window)}</span>
      {#if reset}<span class="window-reset" aria-label={t('quotaReset') + ' ' + reset}><RotateCw size={11} strokeWidth={2} aria-hidden="true" />{reset}</span>{/if}
    </div>
    {@render bar(window, (window.group ? window.group + ' · ' : '') + label)}
  </div>
{/snippet}

<section class="usage-panel-root" aria-label={t('usageTitle')} data-usage-panel>
  <div class="usage-toolbar">
    <span class="usage-meta" aria-live="polite" aria-busy={loading}>{!usage.length ? 'Providers' : loading ? t('checking') : providerCount}</span>
    <IconButton size="sm" label={refreshLabel} title={refreshLabel}
      disabled={loading} onclick={() => { void refreshCredits(); void refresh(true) }}>
      <RefreshCw size={14} strokeWidth={1.75} aria-hidden="true" class={loading ? 'spinning' : undefined} />
    </IconButton>
  </div>

  <div class="usage-scroll" bind:this={detailList}>
    <div class="usage-list" aria-live="polite" aria-busy={loading}>
      {#if failed}
        <p class="status error" role="alert">{t('usageError')}</p>
      {:else if !usage.length}
        <p class="status">{loading ? t('checking') : t('usageEmpty')}</p>
      {:else if !visible.length}
        <p class="status">{t('usageAllHidden')}</p>
      {/if}

      {#each visible as entry (entry.harness)}
        {@const balance = usageBalance(entry)}
        {@const hide = t('usageHide') + ' ' + name(entry)}
        {@const plan = entry.plan.trim()}
        {@const asOf = observed(entry)}
        <section class="provider-item" data-provider={entry.harness} aria-label={name(entry)}>
          <div class="provider-head">
            <div class="provider-info">
              <span class="brand">{@render brand(entry, 15)}</span>
              <span class="provider-name" dir="auto" title={entry.label}>{name(entry)}</span>
              {#if plan}<span class="pill" dir="auto" title={plan} class:accent={plan !== 'Local CLI' && plan !== 'API'}>{plan}</span>{/if}
            </div>
            <IconButton size="sm" class="hide" label={hide} title={hide}
              data-provider={entry.harness} onclick={event => changeVisibility(event, entry.harness, true)}>
              <EyeOff size={14} aria-hidden="true" />
            </IconButton>
          </div>
          {#if balance}
            <div class="balance"><span>{t('usageBalanceLabel')}</span><span class="credit" dir="ltr">{balance}</span></div>
          {:else if entry.permissionsUnavailable}
            <p class="unavailable">{t('usagePermissionsUnavailable')}</p>
          {/if}
          {#if entry.quota?.length}
            {#each quotaGroups(entry) as { group, windows } (group)}
              {#if group}<span class="group-name" dir="auto">{group}</span>{/if}
              {#each windows as window (window.period)}{@render windowRow(window)}{/each}
            {/each}
            {#if asOf}<span class="window-meta">{asOf}</span>{/if}
          {:else if !balance && !entry.permissionsUnavailable}
            <p class="unavailable">
              <span class="window-value">{t('quotaUnavailable')}</span>
              {#if entry.unavailable}<span class="window-meta" dir="auto">{entry.unavailable}</span>{/if}
            </p>
          {/if}
        </section>
      {/each}

      {#if concealed.length}
        <section class="hidden-providers ui-row-stack" aria-label={t('usageHidden')}>
          <h4>{t('usageHidden')}</h4>
          {#each concealed as entry (entry.harness)}
            <Button variant="ghost" class="restore" aria-label={t('usageShow') + ' ' + name(entry)}
              data-provider={entry.harness} onclick={event => changeVisibility(event, entry.harness, false)}>
              {@render brand(entry, 13)}
              <span class="line-name" dir="auto">{name(entry)}</span>
              <Eye size={13} aria-hidden="true" />
              <span>{t('usageShow')}</span>
            </Button>
          {/each}
        </section>
      {/if}
    </div>
  </div>
</section>

<style>
  .usage-panel-root {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 0;
    font-variant-numeric: tabular-nums;
    container-type: inline-size;
  }

  .usage-toolbar {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-block-size: 34px;
    padding-block: 5px;
    padding-inline: 8px 4px;
    border-block-end: 1px solid var(--line);
  }
  .usage-meta {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .usage-toolbar :global(button) { color: var(--quiet); }
  .usage-toolbar :global(button:hover:not(:disabled)) { color: var(--ink); }
  .usage-toolbar :global(.spinning) { animation: spin 900ms linear infinite; }

  .usage-scroll {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 8px 2px 6px;
  }

  .usage-list {
    display: flex;
    flex-direction: column;
    gap: max(var(--ui-row-gap), var(--ui-spacing));
    min-inline-size: 0;
  }

  .provider-item {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 8px 12px 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
  }

  .provider-head {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
  }
  .provider-info {
    display: flex;
    flex: 1;
    min-inline-size: 0;
    min-block-size: var(--h-compact);
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 6px;
  }
  .brand {
    display: inline-grid;
    place-items: center;
    flex: none;
    color: var(--ink);
  }
  .provider-name {
    min-inline-size: 0;
    max-inline-size: 100%;
    overflow-wrap: anywhere;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 600;
  }
  .provider-head :global(.hide) {
    flex: none;
    margin-inline-start: auto;
    color: var(--muted);
  }
  .provider-head :global(.hide:hover) { color: var(--ink); }
  .provider-head .pill {
    display: inline-block;
    max-inline-size: 100%;
    overflow-wrap: anywhere;
    padding: 1px 7px;
    border-radius: var(--r-full);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    line-height: 1.4;
  }
  .provider-head .pill.accent {
    background: var(--selection);
    color: var(--accent);
  }

  .balance {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    justify-content: space-between;
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .credit {
    color: var(--ink);
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .window {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .window-head {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 2px 8px;
    font-size: var(--fs-12);
  }
  .window-period {
    min-inline-size: 5em;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .window-value {
    color: var(--ink);
    font-weight: 500;
  }
  .window[data-tone="warning"] .window-value { color: var(--warning); }
  .window[data-tone="danger"] .window-value { color: var(--danger); }
  .window-reset {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-inline-start: auto;
    color: var(--muted);
  }
  @container (max-width: 230px) {
    .provider-item { padding-inline: 8px; }
    .window-head { gap: 2px 5px; }
    .window-period { min-inline-size: 3.5em; }
    .window-reset { font-size: var(--fs-11); }
  }
  .window-meta {
    overflow-wrap: anywhere;
    color: var(--muted);
    font-size: var(--fs-11);
  }
  .group-name {
    margin-block-end: -4px;
    overflow-wrap: anywhere;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 600;
  }

  .bar {
    position: relative;
    display: block;
    overflow: hidden;
    block-size: 5px;
    border-radius: var(--r-full);
    background: var(--bezel);
  }
  .bar-fill {
    position: absolute;
    inset-block: 0;
    inset-inline-start: 0;
    border-radius: inherit;
    background: var(--accent-solid);
    transition: inline-size 140ms var(--ease);
  }
  .bar[data-tone="warning"] .bar-fill { background: var(--warning); }
  .bar[data-tone="danger"] .bar-fill { background: var(--danger); }

  .unavailable {
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin: 0;
    font-size: var(--fs-12);
    color: var(--muted);
  }

  .hidden-providers {
    margin-block-start: 6px;
    padding-block-start: 6px;
    border-block-start: 1px solid var(--line);
  }
  .hidden-providers h4 {
    margin: 0;
    padding: 4px 6px;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 600;
  }
  .hidden-providers :global(.restore) {
    inline-size: 100%;
    justify-content: flex-start;
    padding: 5px 8px;
    gap: 6px;
    color: var(--accent);
    font-size: var(--fs-12);
  }
  .line-name {
    flex: 1;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ink);
    text-align: start;
  }

  .status {
    margin: 0;
    padding: 20px 12px;
    text-align: center;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .status.error { color: var(--danger); }

  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .bar-fill { transition: none; }
    .usage-toolbar :global(.spinning) { animation: none; }
  }
</style>
