<script lang="ts">
  import { Button, IconButton, Select } from '../ui'
  import { Check, ChevronLeft, Copy, RefreshCw } from '@lucide/svelte'
  import { Clipboard } from '../core/runtime'
  import { onMount, tick } from 'svelte'
  import { t } from '../i18n.svelte'
  import { localProviders, providers, type HarnessId } from '../ai/providers'
  import { refreshUsage } from '../ai/refresh'
  import { plugins } from '../plugins/runtime.svelte'
  import { ai, type HarnessUsage } from '../api/ai'
  import { bindingQuota, clampPercent, periodName, quotaSummary, untilReset } from '../ai/quota'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { modelPicker } from '../stores/modelPicker.svelte'

  let { focusHarness, onopenplugins }: { focusHarness?: string; onopenplugins?: () => void } = $props()

  const installCommands = {
    antigravity: 'curl -fsSL https://antigravity.google/cli/install.sh | bash',
    codex: 'curl -fsSL https://chatgpt.com/codex/install.sh | sh',
    claude: 'curl -fsSL https://claude.ai/install.sh | bash',
    grok: 'curl -fsSL https://x.ai/cli/unified/install.sh | bash',
  }

  let selected = $derived(focusHarness)
  let cli = $derived(localProviders.find(provider => provider.id === selected))
  let overview = $derived(!cli)
  let heading = $state<HTMLHeadingElement>()
  let copied = $state('')
  let copyError = $state(false)
  let checking = $state(false)
  let usage = $state<HarnessUsage[]>([])
  let now = $state(Date.now())

  let modelProvider = $derived(assistant.preference.provider || assistant.defaultProvider)
  let models = $derived(modelProvider ? assistant.modelChoices(modelProvider) : [])
  let model = $derived(modelProvider ? assistant.selectedModel(modelProvider) : '')
  let autoProvider = $derived(providers.find(provider => provider.id === assistant.defaultProvider))

  $effect(() => {
    if (overview && modelProvider && assistant.available(modelProvider)) void assistant.discover(modelProvider)
  })

  async function loadUsage(force = false) {
    try {
      usage = force ? await refreshUsage() : (await ai.GetUsage() ?? [])
      if (force) void modelPicker.loadUsage(true)
      now = Date.now()
    } catch {
      usage = []
    }
  }

  async function check(refreshModels = false) {
    if (checking) return
    checking = true
    try {
      await Promise.all([assistant.detect(refreshModels), loadUsage(refreshModels)])
      if (refreshModels) {
        const target = overview ? modelProvider : cli?.id
        if (target && assistant.available(target)) {
          await assistant.discover(target, true)
        }
      }
    } finally {
      checking = false
    }
  }

  async function showProvider(provider?: HarnessId) {
    selected = provider
    copied = ''
    copyError = false
    await tick()
    heading?.focus()
  }

  async function copyCommand(command: string) {
    copied = ''
    copyError = false
    try {
      await Clipboard.SetText(command)
      copied = command
    } catch {
      copyError = true
    }
  }

  /** Providers that plugins add, with what each says about its setup. */
  const pluginProviders = $derived(providers.filter(provider => provider.source === 'plugin'))
  function pluginStatus(id: HarnessId, status?: string) {
    if (!assistant.harnesses) return t(checking ? 'checking' : 'unknown')
    return status || (assistant.available(id) ? 'Ready' : 'Not set up')
  }

  function usageFor(id: HarnessId) {
    return usage.find(entry => entry.harness === id || (id === 'antigravity' && entry.harness === 'agy'))
  }



  onMount(() => { void check() })
</script>

{#snippet statusPill(id: HarnessId)}
  {#if !assistant.harnesses}
    <span class="pill">{t(checking ? 'checking' : 'unknown')}</span>
  {:else if assistant.available(id)}
    <span class="pill success"><Check size={12} strokeWidth={2.25} aria-hidden="true" />Ready</span>
  {:else}
    <span class="pill">Not installed</span>
  {/if}
{/snippet}

{#snippet meter(entry: HarnessUsage)}
  {@const window = bindingQuota(entry)}
  {#if !window || window.paused}
    <span class="meter-text" title={quotaSummary(entry, now)}>{t('quotaUnavailable')}</span>
  {:else}
    {@const left = clampPercent(window.leftPercent)}
    {@const reset = untilReset(window.resetAt, now)}
    <span class="meter" class:warn={left <= 20} class:critical={left <= 5}
      title={periodName(window.period) + ' · ' + left + '% ' + t('quotaLeft') + (reset ? ' · resets in ' + reset : '')}>
      <span class="meter-track" role="meter" aria-label={periodName(window.period) + ' ' + t('quotaTitle').toLowerCase()} aria-valuemin={0} aria-valuemax={100} aria-valuenow={left}>
        <span class="meter-fill" style:inline-size={left + '%'}></span>
      </span>
      <span class="meter-text">{left}% {t('quotaLeft')}</span>
    </span>
  {/if}
{/snippet}

{#snippet commandRow(label: string, command: string)}
  <div class="command-group">
    <span class="field-label">{label}</span>
    <div class="command-row">
      <code dir="ltr">{command}</code>
      <IconButton size="sm" class="copy" label={'Copy ' + label}
        onclick={() => void copyCommand(command)}>
        {#if copied === command}<Check size={14} />{:else}<Copy size={14} />{/if}
      </IconButton>
    </div>
  </div>
{/snippet}

<div class="setup">
  {#if !overview}
    <Button variant="ghost" size="sm" class="back" onclick={() => void showProvider()}>
      <ChevronLeft size={15} strokeWidth={1.75} />All providers
    </Button>
  {/if}

  {#if cli}
    <div class="detail-head">
      <span class="provider-icon"><ProviderIcon provider={cli.id} size={24} /></span>
      <span class="provider-text">
        <h3 tabindex="-1" bind:this={heading}>{cli.label}</h3>
        <code dir="ltr">{cli.token}</code>
      </span>
      <span role="status">{@render statusPill(cli.id)}</span>
      <IconButton size="sm" disabled={checking} label={t('refresh')}
        onclick={() => void check(true)}><RefreshCw size={14} strokeWidth={1.75} /></IconButton>
    </div>
    <div class="command-card">
      {@render commandRow(t('installCLI'), installCommands[cli.id])}
      {#if cli.login}
        {@render commandRow(t('signIn'), cli.login)}
      {:else}
        <p class="helper">{t('antigravitySignIn')}</p>
      {/if}
    </div>
    <span class="sr-only" role="status">{copied ? 'Copied' : ''}</span>
    {#if copyError}<p class="error" role="alert">Could not copy the command.</p>{/if}
  {:else if overview}
    <section class="group" aria-labelledby="setup-clis">
      <div class="section-head">
        <h3 id="setup-clis" class="section-title" tabindex="-1" bind:this={heading}>{t('localCLIs')}</h3>
        <Button variant="ghost" size="sm" disabled={checking} onclick={() => void check(true)}>
          <RefreshCw size={13} strokeWidth={1.75} />{t('refresh')}
        </Button>
      </div>
      <ul class="providers">
        {#each localProviders as provider (provider.id)}
          {@const entry = usageFor(provider.id)}
          {@const installed = assistant.available(provider.id)}
          <li class="provider-row">
            <Button variant="plain" class="provider-open" title={'Set up ' + provider.label}
              onclick={() => void showProvider(provider.id)}>
              <span class="provider-icon"><ProviderIcon provider={provider.id} size={24} /></span>
              <span class="provider-text">
                <span class="provider-name">{provider.label}</span>
                <code dir="ltr">{provider.token}</code>
              </span>
              {#if installed && entry?.plan}<span class="pill">{entry.plan}</span>{/if}
              <span class="provider-usage">{#if installed && entry}{@render meter(entry)}{/if}</span>
            </Button>
            <span class="provider-status">
              {#if assistant.harnesses && !installed}
                <Button size="sm" onclick={() => void showProvider(provider.id)}>{t('installCLI')}</Button>
              {:else}
                {@render statusPill(provider.id)}
              {/if}
            </span>
          </li>
        {/each}
      </ul>
    </section>

    <section class="group" aria-labelledby="setup-defaults">
      <h3 id="setup-defaults" class="section-title">Defaults</h3>
      <div class="rows">
        <label class="setting-row">
          <span class="setting-label">{t('defaultProvider')}</span>
          <Select dir="auto" bind:value={() => assistant.preference.provider, value => assistant.setProvider(value)}>
            <option value="">{t('autoProvider')}{autoProvider ? ' · ' + autoProvider.label : ''}</option>
            {#each providers as provider (provider.id)}
              <option value={provider.id}>{provider.label}</option>
            {/each}
          </Select>
        </label>
        <label class="setting-row">
          <span class="setting-label">{t('defaultModelSetting')}</span>
          <Select dir="ltr" value={model} title={model || undefined} disabled={!modelProvider || !assistant.available(modelProvider)}
            onchange={event => { if (modelProvider) assistant.setModel(modelProvider, event.currentTarget.value) }}>
            <option value="">{t('defaultModel')}</option>
            {#each models as entry (entry.id)}
              <option value={entry.id} title={entry.id}>{entry.label || entry.id}</option>
            {/each}
          </Select>
        </label>
      </div>
    </section>

    <section class="group" aria-labelledby="setup-plugin-providers">
      <h3 id="setup-plugin-providers" class="section-title">Plugin providers</h3>
      {#if pluginProviders.length}
        <ul class="providers">
          {#each pluginProviders as provider (provider.id)}
            <li class="provider-row">
              <span class="provider-open plugin-provider">
                <span class="provider-icon"><ProviderIcon provider={provider.id} size={24} /></span>
                <span class="provider-text">
                  <span class="provider-name" dir="auto">{provider.label}</span>
                  <span class="plugin-status" dir="auto" title={provider.description}>{pluginStatus(provider.id, provider.status)}</span>
                </span>
              </span>
              <span class="provider-status">
                {#if provider.pluginId}
                  <Button size="sm" title={'Open ' + provider.label + ' settings'}
                    onclick={() => plugins.openPluginSettings(provider.pluginId!, provider.settingsTab)}>Set up</Button>
                {/if}
              </span>
            </li>
          {/each}
        </ul>
      {:else}
        <p class="helper">Add a provider plugin to run other AI services.</p>
        <Button size="sm" class="open-plugins" title="Open Plugins Studio" onclick={() => onopenplugins?.()}>Open Plugins</Button>
      {/if}
    </section>
  {/if}

  {#if assistant.detectionError}
    <p class="error" role="alert">{assistant.detectionError}</p>
  {/if}
</div>

<style>
  .setup { display: grid; grid-template-columns: minmax(0, 1fr); gap: 18px; min-inline-size: 0; }
  h3 { margin: 0; }
  h3:focus-visible { outline: none; }
  .group { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; }
  .section-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-block-size: var(--h-compact); }
  .section-title { color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .helper { margin-block: 6px 0; color: var(--muted); font-size: var(--fs-12-5); line-height: 1.5; }
  .field-label { color: var(--muted); font-size: var(--fs-12); font-weight: 500; }

  .setup :global(.open-plugins) { justify-self: start; margin-block-start: 8px; }
  .providers, .rows {
    gap: var(--ui-row-gap);
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    margin: 0;
    padding-inline: 12px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
    list-style: none;
  }
  .plugin-provider { cursor: default; }
  .plugin-provider:hover { background: transparent; }
  .plugin-status { color: var(--muted); font-size: var(--fs-12); }
  .provider-row { display: flex; flex: none; align-items: center; gap: 8px; min-block-size: 56px; }
  .provider-row + .provider-row { border-block-start: 1px solid var(--line); }
  .provider-row :global(.provider-open) {
    display: flex;
    align-items: center;
    white-space: normal;
    overflow-wrap: anywhere;
    flex: 1;
    min-inline-size: 0;
    justify-content: flex-start;
    gap: 12px;
    min-block-size: 48px;
    margin-inline-start: -8px;
    padding: 6px 8px;
    border-radius: var(--r-control);
    background: transparent;
    font-weight: 400;
    text-align: start;
  }
  .provider-row :global(button.provider-open):hover:not(:disabled) { background: var(--hover); }
  .provider-icon {
    display: grid;
    flex: none;
    place-items: center;
    inline-size: 32px;
    block-size: 32px;
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .provider-text { display: grid; overflow-wrap: anywhere; gap: 1px; min-inline-size: 0; }
  .provider-name, .detail-head h3 { color: var(--ink); font-size: var(--fs-14); font-weight: 600; line-height: 1.3; }
  .provider-text code { color: var(--quiet); font-size: var(--fs-12); line-height: 1.3; }
  .provider-usage { margin-inline-start: auto; min-inline-size: 116px; justify-content: flex-end; display: flex; align-items: center; }
  .provider-status { flex: none; display: flex; justify-content: flex-end; min-inline-size: 72px; }

  .meter { display: inline-flex; align-items: center; gap: 8px; }
  .meter-track { position: relative; display: block; inline-size: 56px; block-size: 4px; overflow: hidden; border-radius: var(--r-full); background: var(--surface); }
  .meter-fill { position: absolute; inset-block: 0; inset-inline-start: 0; border-radius: inherit; background: var(--accent-solid); }
  .meter.warn .meter-fill { background: var(--warning); }
  .meter.critical .meter-fill { background: var(--danger); }
  .meter-text { min-inline-size: 48px; color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; text-align: end; white-space: nowrap; }

  .setting-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 17rem);
    align-items: center;
    gap: 16px;
    min-block-size: 48px;
    padding-block: 8px;
  }
  .setting-row + .setting-row { border-block-start: 1px solid var(--line); }
  .setting-label { color: var(--ink); font-size: var(--fs-control); font-weight: 400; }
  .setting-row :global(select) { inline-size: 100%; border-color: var(--line); color: var(--ink); font-size: var(--fs-13); }
  .setting-row :global(select):focus-visible { border-color: var(--field-line); }

  .setup :global(.back) { justify-self: start; margin-block: -2px 6px; margin-inline: -8px 0; padding-inline: 4px 10px; color: var(--muted); }
  .setup :global(.back):hover:not(:disabled) { color: var(--ink); }
  .detail-head { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; min-block-size: 48px; margin-block-end: 8px; }
  .detail-head .provider-text { flex: 1; }
  .command-card { display: grid; gap: 14px; padding: 14px; border-radius: var(--r-card); background: var(--chrome); box-shadow: var(--raise-edge); }
  .command-group { display: grid; gap: 6px; }
  .command-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding-block: 4px; padding-inline: 12px 4px; border-radius: var(--r-control); background: var(--surface); }
  .command-row code { overflow-wrap: anywhere; font-size: var(--fs-12); }
  .command-row :global(.copy) { flex: none; color: var(--muted); }
  @media (max-width: 560px) {
    .setting-row { grid-template-columns: minmax(0, 1fr); gap: 8px; }
    .provider-row :global(.provider-open) { flex-wrap: wrap; gap: 5px 8px; }
    .provider-usage:not(:empty) { margin-inline-start: 40px; justify-content: flex-start; }
    .provider-usage:empty { display: none; }
    .provider-text { flex: 1 1 85px; }
    .provider-status { min-inline-size: 0; }
    .detail-head .provider-text { flex-basis: 100px; }
  }
</style>
