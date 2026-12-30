<script module lang="ts">
  /**
   * `sidebar`: a provider summary that expands in place above the workspace tools.
   * `compact`: the same quota lines with no footer chrome, for inline summaries.
   * `inline`: the full detail view (every window, plans, resets, refresh) laid out in place.
   */
  export type UsageMode = 'sidebar' | 'compact' | 'inline'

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
  import { ChevronDown, ChevronUp, Eye, EyeOff, RefreshCw, RotateCw } from '@lucide/svelte'
  import { onMount, tick } from 'svelte'
  import { type HarnessUsage, type QuotaWindow } from '../api/ai'
  import { bindingQuota, clampPercent, periodName, quotaGroups, quotaSummary, quotaTone, untilReset, usageBalance, usageHarness, usageName } from '../ai/quota'
  import { t, uiLanguage } from '../i18n.svelte'
  import { onProvidersSynced, providers } from '../ai/providers'
  import { refreshUsage } from '../ai/refresh'
  import { creditReports, refreshCredits } from '../plugins/credits.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { sharedUsage } from '../stores/modelPicker.svelte'
  import ProviderIcon from './ProviderIcon.svelte'

  let { mode = 'sidebar' }: { mode?: UsageMode } = $props()

  const usage = $derived([...sharedUsage.entries, ...creditReports])
  let expanded = $state(false)
  let trigger = $state<HTMLButtonElement>()
  let detailList = $state<HTMLDivElement>()
  const visible = $derived(usage.filter(entry => !hidden.includes(entry.harness)))
  const concealed = $derived(usage.filter(entry => hidden.includes(entry.harness)))
  let refreshing = $state(false)
  let refreshFailed = $state(false)
  const loading = $derived(refreshing || sharedUsage.loading || (!sharedUsage.updatedAt && !sharedUsage.failed && !refreshFailed))
  const failed = $derived(sharedUsage.failed || refreshFailed)
  let now = $state(Date.now())
  const refreshLabel = $derived(t('refresh') + ' · ' + t('usageTitle'))
  // Names and marks come from the provider list, so plugin providers show theirs.
  const name = (entry: HarnessUsage) => usageName(entry, providers)

  async function expand(id: string) {
    expanded = true
    trigger?.focus()
    await tick()
    detailList?.querySelector(`[data-provider="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'nearest' })
  }

  async function changeVisibility(event: MouseEvent, id: string, hide: boolean) {
    setHidden(id, hide)
    // The activated control moves between the report and the restoration list.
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
    // Keeps reset countdowns current without asking the CLIs again.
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
</script>

{#snippet bar(window: QuotaWindow, label: string)}
  {@const tone = !window.paused ? quotaTone(window.leftPercent) : 'none'}
  <span class="bar" data-tone={tone} role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100}
    aria-valuenow={left(window)} aria-valuetext={leftText(window)}>
    {#if !window.paused}<span class="bar-fill" style:transform={`scaleX(${left(window) / 100})`}></span>{/if}
  </span>
{/snippet}

{#snippet brand(entry: HarnessUsage, size: number)}
  {@const harness = usageHarness(entry, providers)}
  <ProviderIcon provider={harness ?? entry.harness} {size} />
{/snippet}

{#snippet line(entry: HarnessUsage)}
  {@const balance = usageBalance(entry)}
  {@const window = balance || entry.permissionsUnavailable ? undefined : bindingQuota(entry)}
  {@const tone = window && !window.paused ? quotaTone(window.leftPercent) : 'none'}
  <span class="line" class:plain={!window} data-tone={tone}>
    <span class="brand">{@render brand(entry, 13)}</span>
    <span class="line-name" dir="auto">{name(entry)}</span>
    {#if window}
      {@const reset = untilReset(window.resetAt, now)}
      <span class="line-period">{window.period}</span>
      {#if mode === 'sidebar'}
        <span class="reset">{#if reset && !window.paused}<RotateCw size={10} aria-hidden="true" />{reset}{/if}</span>
      {/if}
      <span class="line-value">
        {#if mode === 'sidebar' && !window.paused}
          <svg class="ring" width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
            <circle cx="8" cy="8" r="6" />
            <circle cx="8" cy="8" r="6" pathLength="100" stroke-dasharray={left(window) + ' 100'} transform="rotate(-90 8 8)" />
          </svg>
        {/if}
        {window.paused ? '—' : left(window) + '%'}
      </span>
      {#if mode === 'compact'}{@render bar(window, name(entry) + ' · ' + periodName(window.period))}{/if}
    {:else if balance}
      <span class="credit" dir="ltr">{balance}</span>
    {:else}
      <span class="line-unavailable">{entry.permissionsUnavailable ? t('usagePermissionsUnavailable') : t('quotaUnavailable')}</span>
    {/if}
  </span>
{/snippet}

{#snippet status()}
  {#if failed}<p class="status" role="alert">{t('usageError')}</p>
  {:else if !usage.length}<p class="status">{loading ? t('checking') : t('usageEmpty')}</p>
  {:else if !visible.length && !expanded && mode !== 'inline'}<p class="status">{t('usageAllHidden')}</p>{/if}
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

{#snippet refreshButton()}
  <IconButton size="sm" label={refreshLabel}
    disabled={loading} onclick={() => { void refreshCredits(); void refresh(true) }}>
    <RefreshCw size={14} strokeWidth={1.75} aria-hidden="true" class={loading ? 'spinning' : undefined} />
  </IconButton>
{/snippet}

{#snippet details()}
  <div class="details" bind:this={detailList}>
    <div aria-live="polite" aria-busy={loading}>{@render status()}</div>
    {#each visible as entry (entry.harness)}
      {@const balance = usageBalance(entry)}
      {@const hide = t('usageHide') + ' ' + name(entry)}
      {@const plan = entry.plan.trim()}
      {@const asOf = observed(entry)}
      <section class="provider" data-provider={entry.harness} aria-label={name(entry)}>
        <div class="provider-head">
          <div class="provider-info">
            <span class="brand">{@render brand(entry, 15)}</span>
            <span class="provider-name" dir="auto" title={entry.label}>{name(entry)}</span>
            {#if plan}<span class="pill" dir="auto" title={plan} class:accent={plan !== 'Local CLI' && plan !== 'API'}>{plan}</span>{/if}
          </div>
          <IconButton size="sm" class="hide" label={hide}
            data-provider={entry.harness} onclick={event => changeVisibility(event, entry.harness, true)}><EyeOff size={14} aria-hidden="true" /></IconButton>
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
          <p class="unavailable"><span class="window-value">{t('quotaUnavailable')}</span>
            {#if entry.unavailable}<span class="window-meta" dir="auto">{entry.unavailable}</span>{/if}</p>
        {/if}
      </section>
    {/each}
    {#if concealed.length}
      <section class="hidden-providers ui-row-stack" aria-label={t('usageHidden')}>
        <h4>{t('usageHidden')}</h4>
        {#each concealed as entry (entry.harness)}
          <Button variant="ghost" class="restore" aria-label={t('usageShow') + ' ' + name(entry)}
            data-provider={entry.harness} onclick={event => changeVisibility(event, entry.harness, false)}>
            {@render brand(entry, 13)}<span class="line-name" dir="auto">{name(entry)}</span>
            <Eye size={13} aria-hidden="true" />{t('usageShow')}
          </Button>
        {/each}
      </section>
    {/if}
  </div>
{/snippet}

{#if mode === 'inline'}
  <div class="usage-inline">
    <header class="details-header"><span class="details-title">{t('usageTitle')}</span>{@render refreshButton()}</header>
    {@render details()}
  </div>
{:else if mode === 'compact'}
  <div class="usage-compact" aria-label={t('usageTitle')} role="group">
    {@render status()}
    {#each visible as entry (entry.harness)}<span title={quotaSummary(entry, now)}>{@render line(entry)}</span>{/each}
  </div>
{:else}
  <section class="sidebar-usage" aria-label={t('usageTitle')}>
    <div class="usage-panel">
      <header class="details-header">
        <Button variant="ghost" class="usage-trigger" bind:ref={trigger}
          aria-label={t('usageTitle')} aria-expanded={expanded} onclick={() => expanded = !expanded}>
          {t('usageTitle')}
          {#if expanded}<ChevronDown size={14} aria-hidden="true" />{:else}<ChevronUp size={14} aria-hidden="true" />{/if}
        </Button>
        {#if expanded}{@render refreshButton()}{/if}
      </header>
      {#if expanded}
        <div class="usage-scroll">{@render details()}</div>
      {:else}
        <div class="usage-scroll summary ui-row-stack">
          {@render status()}
          {#each visible as entry (entry.harness)}
            <Button variant="ghost" class="summary-row" title={quotaSummary(entry, now)} onclick={() => expand(entry.harness)}>
              {@render line(entry)}
            </Button>
          {/each}
        </div>
      {/if}
    </div>
  </section>
{/if}

<style>
  .sidebar-usage {
    flex: 0 1 auto;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 0;
    container: usage / inline-size;
    padding: 8px;
    border-block-start: 1px solid var(--line);
    font-variant-numeric: tabular-nums;
  }
  .usage-panel {
    display: flex;
    flex-direction: column;
    flex: 0 1 auto;
    min-block-size: 0;
    max-block-size: clamp(38px, calc(100vh - 240px), 52vh);
    padding: 3px;
    background: var(--paper);
    box-shadow: var(--raise-1);
    border-radius: var(--r-control);
  }
  .usage-scroll { flex: 0 1 auto; min-block-size: 0; overflow-y: auto; overscroll-behavior: contain; }
  .summary { max-block-size: min(26vh, max(56px, calc(100vh - 290px))); }
  .summary .status { padding: 4px 7px 7px; }
  .sidebar-usage :global(.usage-trigger) {
    flex: 1;
    justify-content: space-between;
    min-block-size: 28px;
    padding-inline: 6px;
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 600;
  }
  .summary :global(.summary-row) {
    display: block;
    inline-size: 100%;
    min-block-size: 0;
    padding: 4px 6px;
    font-weight: 400;
  }
  .reset { display: flex; align-items: center; justify-content: end; gap: 3px; font-size: var(--fs-11); }
  .sidebar-usage .line { grid-template-columns: 13px minmax(0, 1fr) auto auto auto; gap: 4px 5px; }
  /* Keep a long quota period from taking the provider's entire column. */
  .sidebar-usage .line-period { max-inline-size: max(6ch, 100cqi - 254px); }
  .ring { fill: none; stroke: var(--bezel); stroke-width: 2.5; }
  .ring circle + circle { stroke: var(--accent-solid); }
  .line[data-tone="warning"] .ring circle + circle,
  .line[data-tone="danger"] .ring circle + circle { stroke: currentColor; }
  @container usage (max-width: 220px) {
    .sidebar-usage .line { grid-template-columns: 13px minmax(0, 1fr) auto auto; gap: 2px 4px; }
    .reset { grid-column: 2 / -1; grid-row: 2; }
    .reset:empty { display: none; }
    .sidebar-usage .line-unavailable { grid-column: 2 / -1; grid-row: 2; text-align: start; }
    .sidebar-usage .line .line-value { min-inline-size: 0; }
  }
  .sidebar-usage .line-value { display: flex; align-items: center; justify-content: end; gap: 5px; min-inline-size: 52px; font-weight: 600; }
  .usage-compact .line-period { order: 2; }
  .usage-compact .line-value { order: 1; }

  .line {
    display: grid;
    /* The name gives way first, so every column fits a 200px sidebar. */
    grid-template-columns: 13px minmax(0, 72px) minmax(24px, 1fr) 34px 18px;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
    min-block-size: 20px;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.35;
    white-space: nowrap;
  }
  .line-name { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; color: var(--ink); text-align: start; }
  .line-value { color: var(--ink); font-weight: 500; text-align: end; font-variant-numeric: tabular-nums; }
  .line-period { overflow: hidden; text-overflow: ellipsis; color: var(--muted); font-size: var(--fs-11); text-align: end; }
  .line[data-tone="warning"] .line-value { color: var(--warning); }
  .line[data-tone="danger"] .line-value { color: var(--danger); }
  .line[data-tone="none"] .line-value { color: var(--quiet); }
  .line.plain, .sidebar-usage .line.plain { grid-template-columns: 13px minmax(0, 1fr) fit-content(57%); gap: 5px; }
  .line-unavailable, .credit { white-space: normal; overflow-wrap: anywhere; text-align: end; }
  .line-unavailable { font-size: var(--fs-11); }
  .credit { color: var(--ink); font-weight: 600; }
  .balance { display: flex; flex-wrap: wrap; gap: 4px; justify-content: space-between; font-size: var(--fs-12); color: var(--muted); }

  .brand { display: inline-grid; place-items: center; flex: none; color: var(--ink); }

  /* 4px solid meter, no hatch. */
  .bar {
    position: relative;
    display: block;
    overflow: hidden;
    block-size: 4px;
    border-radius: var(--r-full);
    background: var(--bezel);
  }
  .bar-fill {
    position: absolute;
    inset: 0;
    border-radius: inherit;
    background: var(--accent-solid);
    transform-origin: left center;
    transition: transform 140ms var(--ease);
  }
  :global([dir="rtl"]) .bar-fill { transform-origin: right center; }
  .bar[data-tone="warning"] .bar-fill { background: var(--warning); }
  .bar[data-tone="danger"] .bar-fill { background: var(--danger); }

  .usage-compact { display: grid; gap: 4px; font-variant-numeric: tabular-nums; }

  .details {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-auto-rows: max-content;
    align-content: start;
    font-variant-numeric: tabular-nums;
  }
  .sidebar-usage .details { padding: 3px 4px 4px; }
  .sidebar-usage .details-header { flex: none; min-block-size: 0; border: 0; }
  .sidebar-usage .provider {
    padding: 7px 9px 10px;
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: var(--r-control);
  }
  .sidebar-usage .provider-name {
    max-inline-size: 100%;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .sidebar-usage .provider-head .pill {
    max-inline-size: 100%;
    block-size: auto;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .sidebar-usage .provider + .provider { margin-block-start: 7px; }
  .sidebar-usage .details .status { padding: 6px 4px; }
  .details-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    min-block-size: 42px;
    border-block-end: 1px solid var(--line);
  }
  .details-title { color: var(--ink); font-size: var(--fs-14); font-weight: 600; }
  .details-header :global(button) { color: var(--quiet); }
  .details-header :global(button:hover:not(:disabled)) { color: var(--ink); }
  .details-header :global(.spinning) { animation: spin 900ms linear infinite; }
  .provider { display: grid; grid-template-columns: minmax(0, 1fr); gap: 9px; padding-block: 12px; }
  .provider + .provider { border-block-start: 1px solid var(--line); }
  .provider-head { display: flex; align-items: start; gap: 4px; }
  .provider-info { display: flex; flex: 1; min-inline-size: 0; min-block-size: var(--h-compact); flex-wrap: wrap; align-items: center; gap: 3px 6px; }
  .provider-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .provider-head :global(.hide) { flex: none; margin-inline-start: auto; margin-inline-end: -4px; color: var(--muted); }
  .provider-head :global(.hide:hover) { color: var(--ink); }
  .provider-head .pill {
    display: block;
    max-inline-size: 55%;
    overflow: hidden;
    text-overflow: ellipsis;
    line-height: 20px;
    border-radius: var(--r-full);
  }
  .window { display: grid; gap: 4px; }
  .window-head { display: flex; align-items: baseline; flex-wrap: wrap; gap: 2px 8px; font-size: var(--fs-12); }
  .window-period { min-inline-size: 56px; color: var(--muted); overflow-wrap: anywhere; }
  .window-value { color: var(--ink); font-weight: 500; }
  .window[data-tone="warning"] .window-value { color: var(--warning); }
  .window[data-tone="danger"] .window-value { color: var(--danger); }
  .window-reset { display: inline-flex; align-items: center; gap: 4px; margin-inline-start: auto; color: var(--muted); }
  .window-meta { overflow-wrap: anywhere; color: var(--muted); font-size: var(--fs-11); }
  .group-name { margin-block-end: -6px; overflow-wrap: anywhere; color: var(--muted); font-size: var(--fs-11); font-weight: 600; }
  .unavailable { display: grid; gap: 2px; margin: 0; font-size: var(--fs-12); }
  .hidden-providers { margin-block-start: 4px; }
  .hidden-providers h4 { margin: 0; padding: 5px 4px; color: var(--muted); font-size: var(--fs-11); font-weight: 500; }
  .hidden-providers :global(.restore) { inline-size: 100%; padding: 4px; color: var(--accent); font-size: var(--fs-12); }
  :global(.restore) .line-name { flex: 1; }
  .status { margin: 0; padding: 2px 0; color: var(--quiet); font-size: var(--fs-12); }

  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .bar-fill { transition: none; }
    .details-header :global(.spinning) { animation: none; }
  }
</style>
