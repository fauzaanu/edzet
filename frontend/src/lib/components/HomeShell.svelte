<script lang="ts">
  import type { Snippet } from 'svelte'
  import { FolderOpen } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { providers, type HarnessId } from '../ai/providers'
  import { ai, type HarnessUsage, type QuotaWindow } from '../api/ai'
  import { bindingQuota, clampPercent, periodName, untilReset } from '../ai/quota'
  import { greeting } from '../edited'
  import { assistant } from '../stores/assistant.svelte'
  import { layout } from '../stores/layout.svelte'
  import { studio } from '../stores/workspace.svelte'
  import Popover from './Popover.svelte'
  import ProviderIcon from './ProviderIcon.svelte'

  /**
   * The page every workspace Home shares: greeting, vault line, the sections a
   * mode adds, and a quiet footer with the vault path and AI readiness.
   */
  let { count, noun, onopenSetup, children }: {
    /** How many items of this mode the vault holds. */
    count: number
    /** Singular and plural name of those items, e.g. `['document', 'documents']`. */
    noun: [string, string]
    /** Opens AI setup. Without it the readiness strip is left out. */
    onopenSetup?: (harnessId?: string) => void
    /** The mode's sections. `columns` is how many recent cards fit one row; `now` ticks each minute. */
    children: Snippet<[{ columns: number; now: number }]>
  } = $props()

  const number = new Intl.NumberFormat('en')
  const percent = new Intl.NumberFormat('en', { style: 'percent' })

  // One row of recent cards: as many as fit at a steady thumbnail width.
  let contentWidth = $state(0)
  const columns = $derived(Math.min(8, Math.max(2, Math.floor((contentWidth - 20) / 260) || 3)))
  const checking = $derived(!assistant.harnesses && !assistant.detectionError)
  const vaultName = $derived(studio.folder?.name || studio.project?.name || '')

  let now = $state(Date.now())
  let usage = $state<HarnessUsage[]>()

  // Keeps "Edited 5 min ago" and the greeting current while Home stays open.
  $effect(() => {
    const timer = setInterval(() => { now = Date.now() }, 60_000)
    return () => clearInterval(timer)
  })

  /** Splits a path so CSS can truncate the middle and keep the vault name visible. */
  const path = $derived.by(() => {
    const full = studio.folder?.path ?? ''
    const cut = Math.max(full.lastIndexOf('/'), full.lastIndexOf('\\'))
    return cut > 0 ? { head: full.slice(0, cut + 1), tail: full.slice(cut + 1) } : { head: '', tail: full }
  })

  $effect(() => {
    usage = undefined
    if (!onopenSetup || !assistant.harnesses?.some(harness => harness.available)) return
    let current = true
    void ai.GetUsage().then(result => {
      if (current) usage = result ?? []
    }, () => {
      if (current) usage = []
    })
    return () => { current = false }
  })

  function usageValue(window: QuotaWindow) {
    if (window.paused) return t('quotaPaused')
    const reset = untilReset(window.resetAt, now)
    return percent.format(clampPercent(window.leftPercent) / 100) + ' ' + t('quotaLeft') + (reset ? ' · ' + reset : '')
  }

  function usageEntry(item: typeof providers[number]) {
    return usage?.find(value => value.harness === item.token || value.harness === item.id)
  }

  type Readiness = { tone: 'ready' | 'busy' | 'full' | 'off'; summary: string }

  function readiness(item: typeof providers[number]): Readiness {
    const isAPI = item.id === 'openrouter'
    if (!assistant.available(item.id)) {
      if (checking) return { tone: 'off', summary: 'Checking…' }
      if (assistant.detectionError) return { tone: 'off', summary: 'Unavailable' }
      return { tone: 'off', summary: isAPI ? 'Not configured · Add API key' : 'Not installed · Click for setup' }
    }
    const entry = usageEntry(item)
    const window = entry && bindingQuota(entry)
    if (!entry) return { tone: 'ready', summary: 'Ready' }
    if (!window || window.paused) return { tone: 'ready', summary: 'Ready · quota ' + t('quotaUnavailable').toLowerCase() }
    const left = clampPercent(window.leftPercent)
    return { tone: left <= 0 ? 'full' : left <= 20 ? 'busy' : 'ready', summary: `${percent.format(left / 100)} of ${window.period} left` }
  }
</script>

{#snippet usageStat(window: QuotaWindow)}
  <div>
    <dt>{#if window.group}<bdi dir="auto">{window.group}</bdi> · {/if}{periodName(window.period)}</dt>
    <dd><bdi>{usageValue(window)}</bdi></dd>
  </div>
{/snippet}

{#snippet providerMark(id: HarnessId, label: string, tone: Readiness['tone'])}
  <span class="provider-mark" class:off={tone === 'off'}>
    <ProviderIcon provider={id} size={15} />
    <span class="provider-name">{label}</span>
  </span>
{/snippet}

<div class="start-screen" class:comfortable={layout.comfortable} data-import-zone>
  <div class="start-content" bind:clientWidth={contentWidth}>
    {#if studio.loading}
      <p class="loading" role="status">{t('openingWorkspace')}</p>
    {:else}
      <header class="greeting">
        <h1>{greeting(now)}</h1>
        {#if vaultName}
          <p><bdi dir="auto">{vaultName}</bdi> · {number.format(count)} {count === 1 ? noun[0] : noun[1]}</p>
        {/if}
      </header>
      {@render children({ columns, now })}
    {/if}

    <footer class="home-footer">
      <div class="vault">
        {#if studio.folder}
          <span class="vault-path" dir="ltr" title={studio.folder.path}>
            <span class="path-head">{path.head}</span><span class="path-tail">{path.tail}</span>
          </span>
        {/if}
        <button class="ghost sm" type="button" disabled={studio.switching} onclick={() => void studio.openFolder()}
          title="Open another vault folder">
          <FolderOpen size={14} strokeWidth={1.75} />{t('openFolder')}
        </button>
      </div>

      {#if onopenSetup}
        <div class="providers" role="group" aria-label={t('aiUsage')}>
          {#each providers as item (item.id)}
            {@const state = readiness(item)}
            {@const tip = item.label + ' · ' + state.summary}
            {@const entry = usageEntry(item)}
            {#if assistant.available(item.id)}
              {@const isAPI = item.id === 'openrouter'}
              <Popover label={tip} title={tip} triggerClass="provider ghost sm" width="17rem">
                {#snippet trigger()}{@render providerMark(item.id, item.label, state.tone)}{/snippet}
                {#snippet children(close)}
                  <div class="provider-details">
                    <strong>{item.label}</strong>
                    {#if entry}
                      <dl>
                        {#if entry.plan}
                          <div><dt>{t('plan')}</dt><dd><bdi>{entry.plan === 'Local CLI' ? t('localCLI') : entry.plan}</bdi></dd></div>
                        {/if}
                        {#each entry.quota ?? [] as window ((window.group ?? '') + window.period)}{@render usageStat(window)}{:else}
                          <div><dt>{t('quotaTitle')}</dt><dd title={entry.unavailable}>{t('quotaUnavailable')}</dd></div>
                        {/each}
                      </dl>
                    {:else}
                      <small role="status">{usage ? 'Ready' : t('checking')}</small>
                    {/if}
                    <button class="ghost sm" type="button" onclick={() => { close(); onopenSetup(item.id) }}>
                      {t(isAPI ? 'apiKey' : 'defaultModelSetting')}
                    </button>
                  </div>
                {/snippet}
              </Popover>
            {:else}
              <button class="provider ghost sm" type="button" title={tip} aria-label={tip}
                disabled={checking} onclick={() => onopenSetup(item.id)}>
                {@render providerMark(item.id, item.label, state.tone)}
              </button>
            {/if}
          {/each}
        </div>
      {/if}
    </footer>
  </div>
</div>

<style>
  .start-screen {
    container-type: inline-size;
    flex: 1 0 auto;
    display: flex;
    min-block-size: 100%;
    background: var(--frame);
  }
  .start-content {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 40px;
    inline-size: 100%;
    padding: 32px clamp(20px, 3cqi, 32px) 20px;
  }
  /* Comfortable view: the same page in a centred column. */
  .comfortable .start-content { max-inline-size: 920px; margin-inline: auto; padding-block-start: 48px; }
  .loading { margin: 0; color: var(--muted); font-size: var(--fs-13); }

  .greeting { display: grid; gap: 4px; margin-block-end: -8px; }
  .greeting h1 {
    margin: 0;
    color: var(--ink);
    font-size: var(--fs-22);
    font-weight: 600;
    letter-spacing: -.015em;
    line-height: 1.25;
  }
  .greeting p {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-13);
    font-variant-numeric: tabular-nums;
  }

  /* Quiet footer: vault on the left, AI readiness on the right. */
  .home-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    margin-block-start: auto;
    padding-block-start: 14px;
    border-block-start: 1px solid var(--line);
    color: var(--quiet);
    font-size: var(--fs-12);
  }
  .vault { display: flex; align-items: center; gap: 4px; min-inline-size: 0; }
  .vault-path { display: flex; min-inline-size: 0; overflow: hidden; white-space: nowrap; }
  .path-head { flex: 0 1 auto; min-inline-size: 1.5em; overflow: hidden; text-overflow: ellipsis; }
  .path-tail { flex: none; color: var(--muted); }
  .vault button { flex: none; color: var(--muted); font-size: var(--fs-12); }
  .vault button:hover:not(:disabled) { color: var(--ink); }
  .providers { display: flex; align-items: center; flex: none; gap: 2px; margin-inline-end: -4px; }
  .providers :global(.provider) { color: var(--muted); }
  /* Readiness reads from the mark and name: full strength when ready, dimmed when not. */
  .provider-mark { display: inline-flex; align-items: center; gap: 5px; font-size: var(--fs-12); }
  .provider-mark.off { opacity: .45; }
  .providers :global(.provider:disabled .provider-mark) { opacity: .6; }

  .provider-details { display: grid; gap: 8px; padding: 6px; font-size: var(--fs-13); }
  .provider-details strong { font-weight: 600; }
  .provider-details small { color: var(--muted); }
  .provider-details dl, .provider-details dd { margin: 0; }
  .provider-details dl { display: grid; gap: 6px; }
  .provider-details dl div { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
  .provider-details dt { color: var(--muted); }
  .provider-details dd { font-variant-numeric: tabular-nums; }
  .provider-details button { justify-self: start; margin-inline-start: -6px; }

  @container (max-width: 520px) {
    .home-footer { flex-wrap: wrap; }
  }
  @container (max-width: 760px) {
    .provider-name { display: none; }
  }
</style>
