<script lang="ts">
  import { RefreshCw, RotateCw } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { ai, type HarnessUsage, type UsageWindow } from '../api/ai'
  import { t, uiLanguage } from '../i18n.svelte'

  let usage = $state<HarnessUsage[]>([])
  let loading = $state(true)
  let failed = $state(false)
  let now = $state(Date.now())
  const refreshLabel = $derived(t('refresh') + ' · ' + t('aiUsage'))
  const count = new Intl.NumberFormat(uiLanguage)
  const names: Record<string, string> = { codex: 'Codex', claude: 'Claude', agy: 'Antigravity', openrouter: 'OpenRouter' }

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
</script>

<!-- Quota bars read like a battery: the fill shows what remains. Local runs fill by activity. -->
{#snippet meter(window: UsageWindow, period: string, label: string)}
  {@const quota = window.usedPercent}
  {@const used = Math.max(0, Math.min(100, quota ?? 0))}
  {@const fill = quota == null ? Math.min(100, window.localRuns * 4) : 100 - used}
  {@const value = quota == null
    ? count.format(window.localRuns) + (window.localRuns === 1 ? ' run' : ' runs')
    : Math.round(100 - used) + '% left'}
  {@const reset = untilReset(window.resetAt)}
  {@const details = [
    label,
    quota == null ? undefined : t('cliQuota') + ' ' + Math.round(used) + '% used',
    t('localRuns') + ' ' + count.format(window.localRuns),
    t('localEstTokens') + ' ' + count.format(window.localEstTokens),
    window.resetAt ? t('quotaReset') + ' ' + new Date(window.resetAt).toLocaleString(uiLanguage) : undefined,
  ].filter(Boolean).join(' · ')}
  <div class="meter" class:high={quota != null && used >= 85} class:local={quota == null} title={details}
    role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(quota == null ? fill : 100 - used)} aria-valuetext={value}>
    <span class="meter-fill" style:inline-size={fill + '%'}></span>
    <span class="meter-text">
      <span class="meter-period">{period}</span>
      <span class="meter-value">{value}</span>
      {#if reset}<span class="meter-reset"><RotateCw size={9} strokeWidth={2.25} aria-hidden="true" />{reset}</span>{/if}
    </span>
  </div>
{/snippet}

<section class="sidebar-usage" aria-label={t('aiUsage')}>
  <header class="usage-header">
    <span>Usage</span>
    <button class="ghost icon" type="button" aria-label={refreshLabel} title={refreshLabel}
      disabled={loading} onclick={() => void refresh()}>
      <RefreshCw size={12} strokeWidth={1.75} aria-hidden="true" class={loading ? 'spinning' : undefined} />
    </button>
  </header>
  <div class="usage-list" aria-live="polite" aria-busy={loading}>
    {#if failed}<p class="usage-status">{t('usageError')}</p>{/if}
    {#if !usage.length && !failed}
      <p class="usage-status">{loading ? t('checking') : 'No CLI detected'}</p>
    {/if}
    {#each usage as entry (entry.harness)}
      {@const plan = entry.plan.trim()}
      <div class="usage-provider">
        <div class="provider-heading">
          <span class="provider-dot" aria-hidden="true"></span>
          <span class="provider-name" title={entry.label}>{names[entry.harness] ?? entry.label}</span>
          {#if plan && plan !== 'Local CLI'}<span class="provider-plan" title={plan}>{plan}</span>{/if}
        </div>
        {@render meter(entry.fiveHour, '5h', t('fiveHour'))}
        {@render meter(entry.weekly, '7d', t('weekly'))}
      </div>
    {/each}
  </div>
</section>

<style>
  .sidebar-usage {
    flex: none;
    display: grid;
    gap: 6px;
    margin: 0 -6px -6px;
    padding: 8px 10px 10px;
    border-block-start: 1px solid var(--line);
    color: var(--muted);
    font-size: .75rem;
    font-variant-numeric: tabular-nums;
  }
  .usage-header { display: flex; align-items: center; justify-content: space-between; min-block-size: 22px; }
  .usage-header > span {
    color: var(--quiet);
    font-size: .6875rem;
    font-weight: 650;
    letter-spacing: .06em;
    text-transform: uppercase;
  }
  .usage-header button { inline-size: 22px; min-block-size: 22px; border-radius: 5px; color: var(--quiet); }
  .usage-header button:hover:not(:disabled) { color: var(--ink); }
  .usage-header :global(.spinning) { animation: spin 900ms linear infinite; }
  .usage-list { display: grid; gap: 12px; max-block-size: 220px; overflow: auto; scrollbar-width: none; }
  .usage-provider { display: grid; gap: 5px; }
  .provider-heading { display: flex; align-items: center; gap: 7px; min-inline-size: 0; min-block-size: 18px; }
  .provider-dot {
    flex: none;
    inline-size: 6px;
    block-size: 6px;
    border-radius: 50%;
    background: var(--success);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--success) 18%, transparent);
  }
  .provider-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink); font-size: .8125rem; font-weight: 600; }
  .provider-plan {
    flex: none;
    padding: 0 6px;
    border: 1px solid var(--bezel);
    border-radius: 999px;
    background: var(--paper);
    color: var(--muted);
    font-size: .625rem;
    font-weight: 600;
    line-height: 15px;
    letter-spacing: .02em;
  }
  .meter {
    --meter-fill: light-dark(#c9d6ea, #34465f);
    --meter-hatch: light-dark(rgb(16 24 40 / 5%), rgb(255 255 255 / 6%));
    position: relative;
    overflow: hidden;
    block-size: 18px;
    border: 1px solid var(--bezel);
    border-radius: 6px;
    background: var(--paper) repeating-linear-gradient(-45deg, transparent, transparent 4px, var(--meter-hatch) 4px, var(--meter-hatch) 5px);
  }
  .meter.high { --meter-fill: light-dark(#efc9d0, #5c3540); }
  .meter.local { --meter-fill: light-dark(#dfe3e9, #30343b); }
  .meter-fill {
    position: absolute;
    inset-block: 0;
    inset-inline-start: 0;
    border-radius: 5px;
    background: var(--meter-fill);
    box-shadow: inset -1px 0 0 light-dark(rgb(16 24 40 / 8%), rgb(255 255 255 / 8%));
    transition: inline-size 300ms ease-out;
  }
  .meter-text {
    position: relative;
    display: flex;
    align-items: center;
    gap: 6px;
    block-size: 100%;
    padding-inline: 7px 6px;
    color: var(--ink);
    font-size: .6875rem;
    line-height: 1;
    white-space: nowrap;
  }
  .meter-period { color: var(--muted); font-weight: 600; }
  .meter-value { font-weight: 550; }
  .meter.high .meter-value { color: var(--danger); }
  .meter-reset {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    margin-inline-start: auto;
    padding: 1px 5px;
    border-radius: 4px;
    background: color-mix(in srgb, var(--paper) 78%, transparent);
    color: var(--muted);
    font-size: .625rem;
    font-weight: 550;
  }
  .usage-status { color: var(--quiet); }
  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .meter-fill { transition: none; }
    .usage-header :global(.spinning) { animation: none; }
  }
</style>
