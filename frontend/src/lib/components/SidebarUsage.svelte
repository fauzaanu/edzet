<script module lang="ts">
  /**
   * `sidebar`: a compact footer, one quota line per CLI; click opens the detail popover.
   * `compact`: the same quota lines with no footer chrome, for inline summaries.
   * `inline`: the full detail view (every window, plans, resets, refresh) laid out in place.
   */
  export type UsageMode = 'sidebar' | 'compact' | 'inline'
</script>

<script lang="ts">
  import { RefreshCw, RotateCw } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { ai, type HarnessUsage, type QuotaWindow } from '../api/ai'
  import { bindingQuota, clampPercent, periodName, quotaGroups, quotaSummary, quotaTone, untilReset, usageHarness, usageName } from '../ai/quota'
  import { t, uiLanguage } from '../i18n.svelte'
  import { providers } from '../ai/providers'
  import Popover from './Popover.svelte'
  import ProviderIcon from './ProviderIcon.svelte'

  let { mode = 'sidebar' }: { mode?: UsageMode } = $props()

  let usage = $state<HarnessUsage[]>([])
  let loading = $state(true)
  let failed = $state(false)
  let now = $state(Date.now())
  const refreshLabel = $derived(t('refresh') + ' · ' + t('quotaTitle'))
  // Names and marks come from the provider list, so plugin providers show theirs.
  const name = (entry: HarnessUsage) => usageName(entry, providers)

  async function refresh() {
    loading = true
    failed = false
    try {
      const entries = await ai.GetUsage()
      usage = entries?.filter(entry => entry.available) ?? []
      now = Date.now()
    } catch {
      failed = true
    } finally {
      loading = false
    }
  }

  onMount(() => {
    void refresh()
    // Keeps reset countdowns current without asking the CLIs again.
    const timer = setInterval(() => { now = Date.now() }, 60_000)
    return () => clearInterval(timer)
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
    {#if !window.paused}<span class="bar-fill" style:inline-size={left(window) + '%'}></span>{/if}
  </span>
{/snippet}

{#snippet brand(entry: HarnessUsage, size: number)}
  {@const harness = usageHarness(entry, providers)}
  {#if harness}<ProviderIcon provider={harness} {size} />{/if}
{/snippet}

{#snippet line(entry: HarnessUsage)}
  {@const window = bindingQuota(entry)}
  {@const tone = window && !window.paused ? quotaTone(window.leftPercent) : 'none'}
  <span class="line" data-tone={tone}>
    <span class="brand">{@render brand(entry, 13)}</span>
    <span class="line-name" dir="auto">{name(entry)}</span>
    {#if window}
      {@render bar(window, name(entry) + ' · ' + periodName(window.period))}
      <span class="line-value">{window.paused ? '—' : left(window) + '%'}</span>
      <span class="line-period">{window.period}</span>
    {:else}
      <span class="line-value line-unavailable">{t('quotaUnavailable')}</span>
    {/if}
  </span>
{/snippet}

{#snippet status()}
  {#if failed}<p class="status" role="alert">{t('usageError')}</p>
  {:else if !usage.length}<p class="status">{loading ? t('checking') : 'No CLI detected'}</p>{/if}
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

{#snippet details(withHeader: boolean)}
  <div class="details">
    {#if withHeader}
      <header class="details-header">
        <span class="details-title">{t('quotaTitle')}</span>
        <button class="ghost icon sm" type="button" aria-label={refreshLabel} title={refreshLabel}
          disabled={loading} onclick={() => void refresh()}>
          <RefreshCw size={14} strokeWidth={1.75} aria-hidden="true" class={loading ? 'spinning' : undefined} />
        </button>
      </header>
    {/if}
    <div aria-live="polite" aria-busy={loading}>{@render status()}</div>
    {#each usage as entry (entry.harness)}
      {@const plan = entry.plan.trim()}
      {@const asOf = observed(entry)}
      <section class="provider" aria-label={name(entry)}>
        <div class="provider-head">
          <span class="brand">{@render brand(entry, 15)}</span>
          <span class="provider-name" dir="auto" title={entry.label}>{name(entry)}</span>
          {#if plan}<span class="pill" dir="auto" title={plan} class:accent={plan !== 'Local CLI' && plan !== 'API'}>{plan}</span>{/if}
        </div>
        {#if entry.quota?.length}
          {#each quotaGroups(entry) as { group, windows } (group)}
            {#if group}<span class="group-name" dir="auto">{group}</span>{/if}
            {#each windows as window (window.period)}{@render windowRow(window)}{/each}
          {/each}
          {#if asOf}<span class="window-meta">{asOf}</span>{/if}
        {:else}
          <p class="unavailable"><span class="window-value">{t('quotaUnavailable')}</span>
            {#if entry.unavailable}<span class="window-meta" dir="auto">{entry.unavailable}</span>{/if}</p>
        {/if}
      </section>
    {/each}
  </div>
{/snippet}

{#if mode === 'inline'}
  <div class="usage-inline">{@render details(true)}</div>
{:else if mode === 'compact'}
  <div class="usage-compact" aria-label={t('quotaTitle')} role="group">
    {@render status()}
    {#each usage as entry (entry.harness)}<span title={quotaSummary(entry, now)}>{@render line(entry)}</span>{/each}
  </div>
{:else}
  <section class="sidebar-usage" aria-label={t('quotaTitle')}>
    {#if usage.length}
      <Popover label={t('quotaTitle')} title={t('quotaTitle') + '\n' + usage.map(entry => name(entry) + ': ' + quotaSummary(entry, now)).join('\n')}
        triggerClass="ghost usage-trigger" width="21rem">
        {#snippet trigger()}
          {#each usage as entry (entry.harness)}{@render line(entry)}{/each}
        {/snippet}
        {#snippet children()}{@render details(true)}{/snippet}
      </Popover>
    {:else}
      <div class="footer-status">{@render status()}</div>
    {/if}
  </section>
{/if}

<style>
  /* Footer: keeps its full height so no meter row clips; the file tree scrolls above it. */
  .sidebar-usage {
    flex: none;
    display: flex;
    flex-direction: column;
    padding: 5px 8px;
    border-block-start: 1px solid var(--line);
    font-variant-numeric: tabular-nums;
  }
  .sidebar-usage :global(.usage-trigger) {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-content: stretch;
    align-content: start;
    gap: 2px;
    inline-size: 100%;
    block-size: auto;
    min-block-size: 0;
    padding: 6px;
    border: 0;
    border-radius: var(--r-control);
    font-size: var(--fs-12);
    font-weight: 400;
  }
  .sidebar-usage :global(.usage-trigger:hover) { background: var(--hover); }
  .sidebar-usage :global(.usage-trigger[aria-expanded="true"]:enabled) {
    background: var(--surface);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .footer-status { padding: 4px 6px; }

  /* The detail popover sits on the elevated surface, not glass. */
  .sidebar-usage :global([popover]) {
    padding: 0;
    background: var(--elevated);
    backdrop-filter: none;
    border: 0;
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    max-inline-size: calc(100vw - 24px);
    max-block-size: calc(100vh - 32px);
    overflow-y: auto;
  }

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
  .line-unavailable { grid-column: 3 / -1; font-size: var(--fs-11); }

  .brand { display: inline-grid; place-items: center; flex: none; color: var(--ink); }

  /* 4px solid meter, no hatch. */
  .bar {
    position: relative;
    display: block;
    overflow: hidden;
    block-size: 4px;
    border-radius: 999px;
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

  .usage-compact { display: grid; gap: 4px; font-variant-numeric: tabular-nums; }

  .details {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-auto-rows: max-content;
    align-content: start;
    padding: 0 14px;
    font-variant-numeric: tabular-nums;
  }
  .usage-inline .details { padding: 0; }
  .details-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    min-block-size: 42px;
    border-block-end: 1px solid var(--line);
  }
  .details-title { color: var(--ink); font-size: 14px; font-weight: 600; }
  .details-header button { color: var(--quiet); }
  .details-header button:hover:not(:disabled) { color: var(--ink); }
  .details-header :global(.spinning) { animation: spin 900ms linear infinite; }
  .provider { display: grid; grid-template-columns: minmax(0, 1fr); gap: 9px; padding-block: 12px; }
  .provider + .provider { border-block-start: 1px solid var(--line); }
  .provider-head { display: flex; align-items: center; gap: 8px; min-inline-size: 0; }
  .provider-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .provider-head .pill {
    display: block;
    margin-inline-start: auto;
    max-inline-size: 55%;
    overflow: hidden;
    text-overflow: ellipsis;
    line-height: 20px;
    border-radius: 999px;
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
  .status { padding: 2px 0; color: var(--quiet); font-size: var(--fs-12); }

  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .bar-fill { transition: none; }
    .details-header :global(.spinning) { animation: none; }
  }
</style>
