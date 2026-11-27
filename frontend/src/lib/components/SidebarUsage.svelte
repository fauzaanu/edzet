<script lang="ts">
  import { RefreshCw } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { ai, type HarnessUsage, type UsageWindow } from '../api/ai'
  import { i18n, t } from '../i18n.svelte'

  let usage = $state<HarnessUsage[]>([])
  let loading = $state(true)
  let failed = $state(false)
  const refreshLabel = $derived(t('refresh') + ' · ' + t('aiUsage'))
  const count = $derived(new Intl.NumberFormat(i18n.language, { notation: 'compact' }))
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
  <span title={label + ' · ' + t(quota == null ? 'localRuns' : 'cliQuota')}>
    {period}: {quota == null ? count.format(window.localRuns) : percent.format(quota / 100)}
  </span>
{/snippet}

<section class="sidebar-usage" aria-label={t('aiUsage')}>
  <div class="usage-summary" aria-live="polite" aria-busy={loading}>
    {#if failed}<div class="usage-status">{t('usageError')}</div>{/if}
    {#if !usage.length && !failed}
      <div class="usage-status">{loading ? t('checking') : 'No CLI'}</div>
    {/if}
    {#each usage as entry (entry.harness)}
      {@const plan = entry.plan === 'Local CLI' ? t('localCLI') : entry.plan}
      <div class="usage-row">
        <span class="usage-provider">
          <bdi title={entry.label}>{entry.harness === 'agy' ? 'agy' : entry.label}</bdi>
          {#if plan}<bdi class="usage-plan" title={plan}>{plan}</bdi>{/if}
        </span>
        <span class="usage-metrics" dir="ltr">
          {@render metric(entry.fiveHour, '5h', t('fiveHour'))}
          <span aria-hidden="true">·</span>
          {@render metric(entry.weekly, '7d', t('weekly'))}
        </span>
      </div>
    {/each}
  </div>
  <button class="ghost icon usage-refresh" type="button" aria-label={refreshLabel} title={refreshLabel}
    disabled={loading} onclick={() => void refresh()}>
    <RefreshCw size={12} aria-hidden="true" />
  </button>
</section>

<style>
  .sidebar-usage {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: start;
    gap: 4px;
    flex: none;
    margin-block-start: auto;
    border-block-start: 1px solid var(--bezel);
    padding: 4px 2px 0;
    color: var(--muted);
    font-size: .6875rem;
    line-height: 16px;
  }
  .usage-summary { max-block-size: 88px; overflow: auto; }
  .usage-row, .usage-provider { display: flex; align-items: baseline; gap: 4px; }
  .usage-row { justify-content: space-between; }
  .usage-provider { min-inline-size: 0; }
  .usage-provider bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .usage-provider bdi:first-child { flex-shrink: 0; }
  .usage-plan { color: var(--quiet); font-size: .625rem; }
  .usage-metrics { flex: none; white-space: nowrap; font-variant-numeric: tabular-nums; }
  .usage-status { color: var(--quiet); }
  button.usage-refresh { inline-size: 24px; min-block-size: 24px; }
</style>
