<script lang="ts">
  import { RefreshCw } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { ai, type HarnessUsage, type UsageWindow } from '../api/ai'
  import { i18n, t, type Message } from '../i18n.svelte'

  let usage = $state<HarnessUsage[]>([])
  let loading = $state(false)
  let failed = $state(false)
  const number = $derived(new Intl.NumberFormat(i18n.language))
  const percent = $derived(new Intl.NumberFormat(i18n.language, { style: 'percent' }))
  const date = $derived(new Intl.DateTimeFormat(i18n.language, { dateStyle: 'short', timeStyle: 'short' }))

  async function refresh() {
    if (loading) return
    loading = true
    failed = false
    try { usage = await ai.GetUsage() ?? [] }
    catch { failed = true }
    finally { loading = false }
  }

  onMount(() => { void refresh() })
</script>

{#snippet windowStats(window: UsageWindow, caption: Message)}
  <section class="window">
    <div class="metric-heading">
      <strong>{t(caption)}</strong>
      <span class="badge">{t(window.source === 'cli' ? 'cliQuota' : 'fusedocsLocal')}</span>
    </div>
    {#if window.usedPercent != null}
      <div class="quota">
        <progress max="100" value={window.usedPercent} aria-label={t(caption) + ' · ' + t('cliQuota')}></progress>
        <bdi>{percent.format(window.usedPercent / 100)}</bdi>
      </div>
    {/if}
    {#if window.resetAt}
      <div class="reset">{t('quotaReset')} <time datetime={window.resetAt}>{date.format(new Date(window.resetAt))}</time></div>
    {/if}
    <dl class="totals">
      <div><dt>{t('localRuns')}</dt><dd>{number.format(window.localRuns)}</dd></div>
      <div><dt>{t('localEstTokens')}</dt><dd>{number.format(window.localEstTokens)}</dd></div>
    </dl>
  </section>
{/snippet}

<div class="usage">
  <div class="toolbar">
    {#if loading}
      <small role="status">{t('checking')}</small>
    {:else if usage[0]}
      <small>{t('checkedAt')} <time datetime={usage[0].checkedAt}>{date.format(new Date(usage[0].checkedAt))}</time></small>
    {/if}
    <button class="ghost icon" type="button" title={t('refresh')} aria-label={t('refresh')}
      disabled={loading} onclick={() => void refresh()}><RefreshCw size={15} /></button>
  </div>
  {#if failed}<p class="error" role="alert">{t('usageError')}</p>{/if}
  {#each usage as entry (entry.harness)}
    {@const status = entry.harness === 'openrouter'
      ? t(entry.available ? 'configured' : 'notConfigured')
      : t(entry.available ? 'ready' : 'unavailable')}
    <article class="provider">
      <header>
        <span class="dot" class:ready={entry.available} role="img"
          aria-label={status} title={status}></span>
        <h3><bdi>{entry.label}{entry.harness === 'agy' ? ' (agy)' : ''}</bdi></h3>
        {#if entry.plan}
          <span class="badge plan" title={t('plan')}><bdi>{entry.plan === 'Local CLI' ? t('localCLI') : entry.plan}</bdi></span>
        {/if}
      </header>
      {@render windowStats(entry.fiveHour, 'fiveHour')}
      {@render windowStats(entry.weekly, 'weekly')}
    </article>
  {/each}
</div>

<style>
  .usage { display: grid; gap: 8px; }
  .toolbar, header, .metric-heading, .quota { display: flex; gap: 6px; align-items: center; }
  .toolbar { min-block-size: 25px; color: var(--quiet); }
  .toolbar button { margin-inline-start: auto; min-block-size: 25px; }
  .provider {
    display: grid;
    gap: 9px;
    padding: 10px;
    background: var(--glass);
    border: 1px solid var(--bezel);
    border-radius: 9px;
    box-shadow: var(--sheen);
    font-size: .8125rem;
  }
  header, .metric-heading { flex-wrap: wrap; }
  h3 { flex: 1; margin: 0; font-size: .875rem; }
  .dot { inline-size: 7px; block-size: 7px; border-radius: 50%; background: var(--field-line); }
  .dot.ready { background: var(--accent); }
  .badge { border-radius: 999px; background: var(--pill); padding: 1px 6px; color: var(--muted); font-size: .75rem; }
  .plan { border: 1px solid var(--bezel); }
  .window { display: grid; gap: 4px; padding-block-start: 7px; border-block-start: 1px solid var(--bezel); }
  .metric-heading strong { flex: 1; }
  progress { flex: 1; min-inline-size: 0; block-size: 6px; accent-color: var(--accent); }
  .quota bdi, .reset, dt { color: var(--muted); }
  dl, dd { margin: 0; }
  dl { display: flex; flex-wrap: wrap; gap: 4px 12px; }
  dd { font-variant-numeric: tabular-nums; }
</style>
