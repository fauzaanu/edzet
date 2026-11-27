<script lang="ts">
  import { RefreshCw } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { ai, type HarnessUsage, type UsageWindow } from '../api/ai'
  import { i18n, t } from '../i18n.svelte'

  let usage = $state<HarnessUsage[]>([])
  let loading = $state(true)
  let failed = $state(false)
  const refreshLabel = $derived(t('refresh') + ' · ' + t('aiUsage'))
  const count = $derived(new Intl.NumberFormat(i18n.language))
  const percent = $derived(new Intl.NumberFormat(i18n.language, { style: 'percent' }))

  async function refresh() {
    loading = true
    failed = false
    try {
      const entries = await ai.GetUsage()
      usage = entries?.filter(entry => entry.available) ?? []
    } catch {
      failed = true
    } finally {
      loading = false
    }
  }

  onMount(() => { void refresh() })
</script>

{#snippet metric(window: UsageWindow, period: string, label: string)}
  {@const quota = window.usedPercent}
  {@const width = Math.max(0, Math.min(100, quota ?? window.localRuns * 10))}
  {@const value = quota == null ? count.format(window.localRuns) : percent.format(width / 100)}
  {@const details = [
    label,
    quota == null ? undefined : t('cliQuota') + ' ' + value,
    t('localRuns') + ' ' + count.format(window.localRuns),
    t('localEstTokens') + ' ' + count.format(window.localEstTokens),
    window.resetAt ? t('quotaReset') + ' ' + new Date(window.resetAt).toLocaleString(i18n.language) : undefined,
  ].filter(Boolean).join(' · ')}
  <span class="usage-metric" title={details}>
    <span>{period}</span>
    <span class="usage-track" aria-hidden="true">
      <span class="usage-fill" class:high={quota != null && width >= 85} class:local={quota == null}
        style:width={width + '%'}></span>
    </span>
    <span>{value}</span>
  </span>
{/snippet}

<section class="sidebar-usage" dir="ltr" aria-label={t('aiUsage')}>
  <div class="usage-header">
    <span>Usage</span>
    <button class="ghost icon usage-refresh" type="button" aria-label={refreshLabel} title={refreshLabel}
      disabled={loading} onclick={() => void refresh()}>
      <RefreshCw size={12} aria-hidden="true" />
    </button>
  </div>
  <div class="usage-summary" aria-live="polite" aria-busy={loading}>
    {#if failed}<div class="usage-status">{t('usageError')}</div>{/if}
    {#if !usage.length && !failed}
      <div class="usage-status">{loading ? t('checking') : 'No CLI'}</div>
    {/if}
    {#each usage as entry (entry.harness)}
      {@const plan = entry.plan.trim()}
      <div class="usage-row">
        <span class="usage-provider">
          <bdi title={entry.label}>{entry.harness === 'agy' ? 'agy' : entry.label}</bdi>
          {#if plan && plan !== 'Local CLI'}<bdi class="usage-plan" title={plan}>{plan}</bdi>{/if}
        </span>
        <span class="usage-metrics">
          {@render metric(entry.fiveHour, '5h', t('fiveHour'))}
          {@render metric(entry.weekly, '7d', t('weekly'))}
        </span>
      </div>
    {/each}
  </div>
</section>

<style>
  .sidebar-usage {
    display: grid;
    gap: 2px;
    flex: none;
    margin-block-start: auto;
    border-block-start: 1px solid var(--bezel);
    padding: 3px 2px 0;
    color: var(--muted);
    font-size: .6875rem;
    line-height: 16px;
  }
  .usage-header, .usage-provider { display: flex; align-items: center; gap: 5px; }
  .usage-header { justify-content: space-between; color: var(--quiet); }
  .usage-summary { max-block-size: 140px; overflow: auto; }
  .usage-row + .usage-row { margin-block-start: 3px; }
  .usage-provider { font-weight: 500; }
  .usage-provider bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .usage-plan {
    border: 1px solid var(--bezel);
    border-radius: 999px;
    padding-inline: 5px;
    color: var(--quiet);
    font-size: .625rem;
    font-weight: 400;
    line-height: 13px;
  }
  .usage-metrics {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
    font-variant-numeric: tabular-nums;
  }
  .usage-metric {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: 4px;
    white-space: nowrap;
  }
  .usage-track, .usage-fill { height: 5px; border-radius: 999px; }
  .usage-track {
    overflow: hidden;
    background: light-dark(rgba(55, 53, 47, .10), rgba(255, 255, 255, .12));
  }
  .usage-fill { display: block; background: light-dark(#617f9b, #8aa8c3); }
  .usage-fill.high { background: light-dark(#b75a6e, #db8394); }
  .usage-fill.local { background: light-dark(#8d98a5, #8593a3); }
  .usage-status { color: var(--quiet); }
  button.usage-refresh { inline-size: 24px; min-block-size: 24px; }
</style>
