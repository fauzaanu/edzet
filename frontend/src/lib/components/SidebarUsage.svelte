<script module lang="ts">
  import type { HarnessUsage, UsageWindow } from '../api/ai'

  /**
   * `sidebar`: a compact footer, one meter line per provider; click opens the detail popover.
   * `compact`: the same meter lines with no footer chrome, for inline summaries.
   * `inline`: the full detail view (both windows, plans, resets, refresh) laid out in place.
   */
  export type UsageMode = 'sidebar' | 'compact' | 'inline'
  export type UsageTone = 'ok' | 'warning' | 'danger' | 'local'

  /** Quota tone: amber from 80% used, red from 95% used. */
  export function usageTone(usedPercent: number | null | undefined): UsageTone {
    if (usedPercent == null) return 'local'
    if (usedPercent >= 95) return 'danger'
    if (usedPercent >= 80) return 'warning'
    return 'ok'
  }

  /** The window closest to its limit, which is the one a writer needs to watch. */
  export function bindingWindow(entry: HarnessUsage): { window: UsageWindow; period: '5h' | '7d' } {
    const five = entry.fiveHour.usedPercent
    const week = entry.weekly.usedPercent
    if (five == null && week == null) return { window: entry.weekly, period: '7d' }
    return (week ?? -1) > (five ?? -1) ? { window: entry.weekly, period: '7d' } : { window: entry.fiveHour, period: '5h' }
  }

  export const providerNames: Record<string, string> = { codex: 'Codex', claude: 'Claude', agy: 'Antigravity', antigravity: 'Antigravity', openrouter: 'OpenRouter' }
</script>

<script lang="ts">
  import { RefreshCw, RotateCw } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { ai } from '../api/ai'
  import { t, uiLanguage } from '../i18n.svelte'
  import type { HarnessId } from '../ai/providers'
  import Popover from './Popover.svelte'
  import ProviderIcon from './ProviderIcon.svelte'

  let { mode = 'sidebar' }: { mode?: UsageMode } = $props()

  let usage = $state<HarnessUsage[]>([])
  let loading = $state(true)
  let failed = $state(false)
  let now = $state(Date.now())
  const refreshLabel = $derived(t('refresh') + ' · ' + t('aiUsage'))
  const count = new Intl.NumberFormat(uiLanguage)
  const brands: Record<string, HarnessId> = { codex: 'codex', claude: 'claude', agy: 'antigravity', antigravity: 'antigravity', openrouter: 'openrouter' }
  const name = (entry: HarnessUsage) => providerNames[entry.harness] ?? entry.label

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
    // Keeps reset countdowns current without refetching usage.
    const timer = setInterval(() => { now = Date.now() }, 60_000)
    return () => clearInterval(timer)
  })

  function untilReset(resetAt: string | undefined) {
    const at = resetAt ? Date.parse(resetAt) : NaN
    if (!Number.isFinite(at)) return ''
    const minutes = Math.max(0, Math.round((at - now) / 60_000))
    if (minutes < 60) return minutes + 'm'
    const hours = Math.floor(minutes / 60)
    if (hours < 24) return hours + 'h ' + (minutes % 60) + 'm'
    return Math.floor(hours / 24) + 'd ' + (hours % 24) + 'h'
  }

  const runs = (window: UsageWindow) => count.format(window.localRuns) + (window.localRuns === 1 ? ' run' : ' runs')
  const used = (window: UsageWindow) => Math.max(0, Math.min(100, window.usedPercent ?? 0))
  /** Local-only providers have no quota, so their bar shows recent activity instead. */
  const fill = (window: UsageWindow) => window.usedPercent == null ? Math.min(100, window.localRuns * 4) : used(window)

  function summary(entry: HarnessUsage) {
    return [entry.fiveHour, entry.weekly].map((window, index) => (index ? '7d ' : '5h ')
      + (window.usedPercent == null ? runs(window) : Math.round(used(window)) + '% used')).join(' · ')
  }
</script>

{#snippet bar(window: UsageWindow, label: string)}
  {@const tone = usageTone(window.usedPercent)}
  <span class="bar" data-tone={tone} role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100}
    aria-valuenow={Math.round(fill(window))}
    aria-valuetext={window.usedPercent == null ? runs(window) : Math.round(used(window)) + '% used'}>
    <span class="bar-fill" style:inline-size={fill(window) + '%'}></span>
  </span>
{/snippet}

{#snippet brand(entry: HarnessUsage, size: number)}
  {#if brands[entry.harness]}<ProviderIcon provider={brands[entry.harness]} {size} />{/if}
{/snippet}

{#snippet line(entry: HarnessUsage)}
  {@const { window, period } = bindingWindow(entry)}
  {@const tone = usageTone(window.usedPercent)}
  <span class="line" data-tone={tone}>
    <span class="brand">{@render brand(entry, 13)}</span>
    <span class="line-name">{name(entry)}</span>
    {@render bar(window, name(entry) + ' · ' + (period === '5h' ? t('fiveHour') : t('weekly')))}
    <span class="line-value">{window.usedPercent == null ? count.format(window.localRuns) : Math.round(used(window)) + '%'}</span>
    <span class="line-period">{window.usedPercent == null ? (window.localRuns === 1 ? 'run' : 'runs') : period}</span>
  </span>
{/snippet}

{#snippet status()}
  {#if failed}<p class="status" role="alert">{t('usageError')}</p>
  {:else if !usage.length}<p class="status">{loading ? t('checking') : 'No CLI detected'}</p>{/if}
{/snippet}

{#snippet windowRow(window: UsageWindow, label: string, period: string)}
  {@const reset = untilReset(window.resetAt)}
  {@const tone = usageTone(window.usedPercent)}
  <div class="window" data-tone={tone}
    title={[label, t('localRuns') + ' ' + count.format(window.localRuns), t('localEstTokens') + ' ' + count.format(window.localEstTokens),
      window.resetAt ? t('quotaReset') + ' ' + new Date(window.resetAt).toLocaleString(uiLanguage) : ''].filter(Boolean).join(' · ')}>
    <div class="window-head">
      <span class="window-period">{period}</span>
      <span class="window-value">{window.usedPercent == null ? runs(window) : Math.round(used(window)) + '% used'}</span>
      {#if reset}<span class="window-reset"><RotateCw size={11} strokeWidth={2} aria-hidden="true" />{reset}</span>{/if}
    </div>
    {@render bar(window, label)}
    <span class="window-meta">{count.format(window.localEstTokens)} est. tokens · {runs(window)}</span>
  </div>
{/snippet}

{#snippet details(withHeader: boolean)}
  <div class="details">
    {#if withHeader}
      <header class="details-header">
        <span class="details-title">{t('aiUsage')}</span>
        <button class="ghost icon sm" type="button" aria-label={refreshLabel} title={refreshLabel}
          disabled={loading} onclick={() => void refresh()}>
          <RefreshCw size={14} strokeWidth={1.75} aria-hidden="true" class={loading ? 'spinning' : undefined} />
        </button>
      </header>
    {/if}
    <div aria-live="polite" aria-busy={loading}>{@render status()}</div>
    {#each usage as entry (entry.harness)}
      {@const plan = entry.plan.trim()}
      <section class="provider" aria-label={name(entry)}>
        <div class="provider-head">
          <span class="brand">{@render brand(entry, 15)}</span>
          <span class="provider-name" title={entry.label}>{name(entry)}</span>
          {#if plan}<span class="pill" class:accent={plan !== 'Local CLI' && plan !== 'API'}>{plan}</span>{/if}
        </div>
        {@render windowRow(entry.fiveHour, t('fiveHour'), '5h')}
        {@render windowRow(entry.weekly, t('weekly'), '7d')}
      </section>
    {/each}
  </div>
{/snippet}

{#if mode === 'inline'}
  <div class="usage-inline">{@render details(true)}</div>
{:else if mode === 'compact'}
  <div class="usage-compact" aria-label={t('aiUsage')} role="group">
    {@render status()}
    {#each usage as entry (entry.harness)}<span title={summary(entry)}>{@render line(entry)}</span>{/each}
  </div>
{:else}
  <section class="sidebar-usage" aria-label={t('aiUsage')}>
    {#if usage.length}
      <Popover label={t('aiUsage')} title={usage.map(entry => name(entry) + ': ' + summary(entry)).join('\n')}
        triggerClass="ghost usage-trigger" width="18rem">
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
    padding: 6px;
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
    padding: 5px 6px;
    border-radius: var(--r-control);
    font-size: var(--fs-12);
    font-weight: 400;
  }
  .sidebar-usage :global(.usage-trigger[aria-expanded="true"]) { background: var(--hover); }
  .footer-status { padding: 4px 6px; }

  /* The detail popover sits on the elevated surface, not glass. */
  .sidebar-usage :global([popover]) {
    padding: 0;
    background: var(--elevated);
    backdrop-filter: none;
    border: 0;
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
  }

  .line {
    display: grid;
    grid-template-columns: 13px 72px minmax(24px, 1fr) 30px 24px;
    align-items: center;
    gap: 8px;
    min-block-size: 20px;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.35;
    white-space: nowrap;
  }
  .line-name { overflow: hidden; text-overflow: ellipsis; color: var(--ink); text-align: start; }
  .line-value { color: var(--ink); text-align: end; font-variant-numeric: tabular-nums; }
  .line-period { color: var(--quiet); font-size: var(--fs-11); text-align: start; }
  .line[data-tone="warning"] .line-value { color: var(--warning); }
  .line[data-tone="danger"] .line-value { color: var(--danger); }
  .line[data-tone="local"] .line-value { color: var(--muted); }

  .brand { display: inline-grid; place-items: center; flex: none; color: var(--ink); }

  /* 4px solid meter, no hatch. */
  .bar {
    position: relative;
    display: block;
    overflow: hidden;
    block-size: 4px;
    border-radius: 999px;
    background: light-dark(rgb(16 24 40 / 8%), rgb(255 255 255 / 9%));
  }
  .bar-fill {
    position: absolute;
    inset-block: 0;
    inset-inline-start: 0;
    border-radius: inherit;
    background: var(--accent-solid);
    transition: inline-size 300ms var(--ease);
  }
  .bar[data-tone="warning"] .bar-fill { background: var(--warning); }
  .bar[data-tone="danger"] .bar-fill { background: var(--danger); }
  .bar[data-tone="local"] .bar-fill { background: color-mix(in srgb, var(--quiet) 55%, transparent); }

  .usage-compact { display: grid; gap: 4px; font-variant-numeric: tabular-nums; }

  .details { display: grid; gap: 4px; padding: 6px 12px 12px; font-variant-numeric: tabular-nums; }
  .usage-inline .details { padding: 0; }
  .details-header { display: flex; align-items: center; justify-content: space-between; min-block-size: 32px; }
  .details-title { color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .details-header button { color: var(--quiet); }
  .details-header button:hover:not(:disabled) { color: var(--ink); }
  .details-header :global(.spinning) { animation: spin 900ms linear infinite; }
  .provider { display: grid; gap: 8px; padding-block: 10px; border-block-start: 1px solid var(--line); }
  .provider:first-of-type { border-block-start: 0; padding-block-start: 4px; }
  .provider-head { display: flex; align-items: center; gap: 8px; min-inline-size: 0; }
  .provider-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .provider-head .pill { margin-inline-start: auto; }
  .window { display: grid; gap: 5px; }
  .window-head { display: flex; align-items: baseline; gap: 8px; font-size: var(--fs-12); }
  .window-period { inline-size: 18px; color: var(--quiet); font-weight: 500; }
  .window-value { color: var(--ink); font-weight: 500; }
  .window[data-tone="warning"] .window-value { color: var(--warning); }
  .window[data-tone="danger"] .window-value { color: var(--danger); }
  .window-reset { display: inline-flex; align-items: center; gap: 4px; margin-inline-start: auto; color: var(--muted); }
  .window-meta { color: var(--quiet); font-size: var(--fs-11); }
  .status { padding: 2px 0; color: var(--quiet); font-size: var(--fs-12); }

  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .bar-fill { transition: none; }
    .details-header :global(.spinning) { animation: none; }
  }
</style>
