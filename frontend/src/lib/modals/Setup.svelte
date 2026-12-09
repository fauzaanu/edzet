<script lang="ts">
  import { Check, ChevronLeft, Copy, KeyRound, RefreshCw } from '@lucide/svelte'
  import { Clipboard } from '@wailsio/runtime'
  import { onMount, tick } from 'svelte'
  import { t } from '../i18n.svelte'
  import { localProviders, providers, type HarnessId } from '../ai/providers'
  import { plugins } from '../plugins/runtime.svelte'
  import { ai, type HarnessUsage } from '../api/ai'
  import { bindingQuota, clampPercent, periodName, quotaSummary, untilReset } from '../ai/quota'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { assistant } from '../stores/assistant.svelte'

  let { focusHarness }: { focusHarness?: string } = $props()

  const installCommands = {
    antigravity: 'curl -fsSL https://antigravity.google/cli/install.sh | bash',
    codex: 'curl -fsSL https://chatgpt.com/codex/install.sh | sh',
    claude: 'curl -fsSL https://claude.ai/install.sh | bash',
  }

  let selected = $derived(focusHarness)
  let cli = $derived(localProviders.find(provider => provider.id === selected))
  let overview = $derived(!cli && selected !== 'openrouter')
  let heading = $state<HTMLHeadingElement>()
  let copied = $state('')
  let copyError = $state(false)
  let checking = $state(false)
  let key = $state('')
  let configured = $state<boolean | null>(null)
  let savingKey = $state(false)
  let keyError = $state('')
  let replacing = $state(false)
  let confirmingRemove = $state(false)
  let keyInput = $state<HTMLInputElement>()
  let usage = $state<HarnessUsage[]>([])
  let now = $state(Date.now())

  let modelProvider = $derived(assistant.preference.provider || assistant.defaultProvider)
  let models = $derived(modelProvider ? assistant.modelChoices(modelProvider) : [])
  let model = $derived(modelProvider ? assistant.selectedModel(modelProvider) : '')
  let autoProvider = $derived(providers.find(provider => provider.id === assistant.defaultProvider))
  let showKeyForm = $derived(configured !== true || replacing)

  $effect(() => {
    if (overview && modelProvider && assistant.available(modelProvider)) void assistant.discover(modelProvider)
  })

  async function loadKeyStatus() {
    try {
      configured = await ai.HasOpenRouterKey()
    } catch {
      configured = null
      keyError = t('openRouterKeyError')
    }
  }

  async function loadUsage() {
    try {
      usage = await ai.GetUsage() ?? []
      now = Date.now()
    } catch {
      usage = []
    }
  }

  async function check(refreshModels = false) {
    if (checking || savingKey) return
    checking = true
    keyError = ''
    try {
      await Promise.all([loadKeyStatus(), assistant.detect(), loadUsage()])
      if (refreshModels && overview && modelProvider && assistant.available(modelProvider)) {
        await assistant.discover(modelProvider, true)
      }
    } finally {
      checking = false
    }
  }

  async function saveKey(clear = false) {
    if (checking || savingKey || (!clear && !key.trim())) return
    savingKey = true
    keyError = ''
    try {
      await ai.SetOpenRouterKey(clear ? '' : key)
      key = ''
      replacing = false
      confirmingRemove = false
      await Promise.all([loadKeyStatus(), assistant.detect()])
    } catch {
      keyError = t('openRouterKeyError')
    } finally {
      savingKey = false
    }
  }

  async function startReplace() {
    replacing = true
    confirmingRemove = false
    key = ''
    await tick()
    keyInput?.focus()
  }

  function cancelReplace() {
    replacing = false
    key = ''
    keyError = ''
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
      <button type="button" class="ghost icon sm copy" aria-label={'Copy ' + label} title={'Copy ' + label}
        onclick={() => void copyCommand(command)}>
        {#if copied === command}<Check size={14} />{:else}<Copy size={14} />{/if}
      </button>
    </div>
  </div>
{/snippet}

{#snippet keyStatus()}
  <span role="status">
    {#if configured === true}<span class="pill success"><Check size={12} strokeWidth={2.25} aria-hidden="true" />{t('configured')}</span>
    {:else if configured === false}<span class="pill">{t('notConfigured')}</span>
    {:else}<span class="pill">{t(checking ? 'checking' : 'unknown')}</span>{/if}
  </span>
{/snippet}

{#snippet keyPanel()}
  {#if showKeyForm}
    <form class="key-form" onsubmit={event => { event.preventDefault(); void saveKey() }}>
      <label class="key-field">{replacing ? 'New API key' : t('apiKey')}
        <input bind:this={keyInput} type="password" dir="ltr" autocomplete="new-password" spellcheck="false"
          maxlength="4096" placeholder="sk-or-…" bind:value={key} disabled={savingKey} />
      </label>
      <div class="key-actions">
        {#if replacing}<button type="button" disabled={savingKey} onclick={cancelReplace}>{t('cancel')}</button>{/if}
        <button type="submit" class="primary" disabled={checking || savingKey || !key.trim()}>{t('save')}</button>
      </div>
    </form>
    <p class="helper">Stored by Edzet on this Mac. The key is never shown again.</p>
  {:else}
    <div class="key-row">
      <KeyRound size={15} strokeWidth={1.75} aria-hidden="true" />
      <span class="key-mask" aria-label="API key configured"><span aria-hidden="true">•••• ••••</span> configured</span>
      {#if confirmingRemove}
        <span class="remove-prompt">Remove key?</span>
        <button type="button" class="sm" disabled={savingKey} onclick={() => { confirmingRemove = false }}>{t('cancel')}</button>
        <button type="button" class="sm danger" disabled={savingKey || checking} onclick={() => void saveKey(true)}>Remove</button>
      {:else}
        <button type="button" class="sm" disabled={savingKey || checking} onclick={() => void startReplace()}>Replace</button>
        <button type="button" class="sm ghost danger" disabled={savingKey || checking}
          onclick={() => { confirmingRemove = true }}>Remove</button>
      {/if}
    </div>
  {/if}
  {#if keyError}<p class="error" role="alert">{keyError}</p>{/if}
{/snippet}

<div class="setup">
  {#if !overview}
    <button type="button" class="ghost sm back" onclick={() => void showProvider()}>
      <ChevronLeft size={15} strokeWidth={1.75} />All providers
    </button>
  {/if}

  {#if cli}
    <div class="detail-head">
      <span class="provider-icon"><ProviderIcon provider={cli.id} size={24} /></span>
      <span class="provider-text">
        <h3 tabindex="-1" bind:this={heading}>{cli.label}</h3>
        <code dir="ltr">{cli.token}</code>
      </span>
      <span role="status">{@render statusPill(cli.id)}</span>
      <button type="button" class="ghost icon sm" disabled={checking || savingKey} aria-label={t('refresh')} title={t('refresh')}
        onclick={() => void check(true)}><RefreshCw size={14} strokeWidth={1.75} /></button>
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
        <button type="button" class="ghost sm" disabled={checking || savingKey} onclick={() => void check(true)}>
          <RefreshCw size={13} strokeWidth={1.75} />{t('refresh')}
        </button>
      </div>
      <ul class="providers">
        {#each localProviders as provider (provider.id)}
          {@const entry = usageFor(provider.id)}
          {@const installed = assistant.available(provider.id)}
          <li class="provider-row">
            <button type="button" class="provider-open" title={'Set up ' + provider.label}
              onclick={() => void showProvider(provider.id)}>
              <span class="provider-icon"><ProviderIcon provider={provider.id} size={24} /></span>
              <span class="provider-text">
                <span class="provider-name">{provider.label}</span>
                <code dir="ltr">{provider.token}</code>
              </span>
              {#if installed && entry?.plan}<span class="pill">{entry.plan}</span>{/if}
              <span class="provider-usage">{#if installed && entry}{@render meter(entry)}{/if}</span>
            </button>
            <span class="provider-status">
              {#if assistant.harnesses && !installed}
                <button type="button" class="sm" onclick={() => void showProvider(provider.id)}>{t('installCLI')}</button>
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
          <select dir="auto" bind:value={() => assistant.preference.provider, value => assistant.setProvider(value)}>
            <option value="">{t('autoProvider')}{autoProvider ? ' · ' + autoProvider.label : ''}</option>
            {#each providers as provider (provider.id)}
              <option value={provider.id}>{provider.label}</option>
            {/each}
          </select>
        </label>
        <label class="setting-row">
          <span class="setting-label">{t('defaultModelSetting')}</span>
          <select dir="ltr" value={model} title={model || undefined} disabled={!modelProvider || !assistant.available(modelProvider)}
            onchange={event => { if (modelProvider) assistant.setModel(modelProvider, event.currentTarget.value) }}>
            <option value="">{t('defaultModel')}</option>
            {#each models as entry (entry.id)}
              <option value={entry.id} title={entry.id}>{entry.label || entry.id}</option>
            {/each}
          </select>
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
                  <button type="button" class="sm" title={'Open ' + provider.label + ' settings'}
                    onclick={() => plugins.openPluginSettings(provider.pluginId!, provider.settingsTab)}>Set up</button>
                {/if}
              </span>
            </li>
          {/each}
        </ul>
      {:else}
        <p class="helper">Add a provider plugin in Plugins to run other AI services.</p>
      {/if}
    </section>

    <section class="group" aria-labelledby="setup-openrouter">
      <div class="section-head">
        <h3 id="setup-openrouter" class="section-title with-icon">
          <ProviderIcon provider="openrouter" size={16} />OpenRouter
        </h3>
        {@render keyStatus()}
      </div>
      {@render keyPanel()}
    </section>
  {:else}
    <div class="detail-head">
      <span class="provider-icon"><ProviderIcon provider="openrouter" size={24} /></span>
      <span class="provider-text">
        <h3 tabindex="-1" bind:this={heading}>OpenRouter</h3>
        <code dir="ltr">API key</code>
      </span>
      {@render keyStatus()}
    </div>
    {@render keyPanel()}
  {/if}

  {#if (cli || overview) && assistant.detectionError}
    <p class="error" role="alert">{assistant.detectionError}</p>
  {/if}
</div>

<style>
  .setup { display: grid; gap: 4px; }
  h3 { margin: 0; }
  h3:focus-visible { outline: none; }
  .group { display: grid; }
  .group + .group { margin-block-start: 12px; }
  .section-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-block-size: 32px; margin-block: 12px 4px; }
  .section-title { color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .group > .section-title { margin-block: 16px 8px; }
  .with-icon { display: inline-flex; align-items: center; gap: 8px; }
  .helper { margin-block: 6px 0; color: var(--muted); font-size: 12.5px; line-height: 1.5; }
  .field-label { color: var(--muted); font-size: var(--fs-12); font-weight: 500; }

  .providers { display: grid; margin: 0; padding: 0; list-style: none; }
  .plugin-provider { cursor: default; }
  .plugin-provider:hover { background: transparent; }
  .plugin-status { color: var(--muted); font-size: var(--fs-12); }
  .provider-row { display: flex; align-items: center; gap: 12px; min-block-size: 56px; }
  .provider-row + .provider-row { border-block-start: 1px solid var(--line); }
  .provider-open {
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
  .provider-open:hover:not(:disabled) { background: var(--hover); }
  .provider-icon {
    display: grid;
    flex: none;
    place-items: center;
    inline-size: 32px;
    block-size: 32px;
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .provider-text { display: grid; gap: 1px; min-inline-size: 0; }
  .provider-name, .detail-head h3 { color: var(--ink); font-size: 14px; font-weight: 600; line-height: 1.3; }
  .provider-text code { color: var(--quiet); font-size: var(--fs-12); line-height: 1.3; }
  .provider-usage { margin-inline-start: auto; display: flex; align-items: center; }
  .provider-status { flex: none; display: flex; justify-content: flex-end; min-inline-size: 72px; }

  .meter { display: inline-flex; align-items: center; gap: 8px; }
  .meter-track { position: relative; display: block; inline-size: 56px; block-size: 4px; overflow: hidden; border-radius: 999px; background: var(--surface); }
  .meter-fill { position: absolute; inset-block: 0; inset-inline-start: 0; border-radius: inherit; background: var(--accent-solid); }
  .meter.warn .meter-fill { background: var(--warning); }
  .meter.critical .meter-fill { background: var(--danger); }
  .meter-text { min-inline-size: 30px; color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; text-align: end; white-space: nowrap; }

  .rows { display: grid; }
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
  .setting-row select { inline-size: 100%; }

  .key-row {
    display: flex;
    align-items: center;
    gap: 8px;
    min-block-size: 44px;
    padding: 6px 6px 6px 12px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
  }
  .key-mask { flex: 1; min-inline-size: 0; color: var(--ink); font-size: var(--fs-control); }
  .key-mask span { margin-inline-end: 4px; color: var(--muted); letter-spacing: .08em; }
  .remove-prompt { color: var(--danger); font-size: var(--fs-13); }
  .key-form { display: flex; align-items: end; flex-wrap: wrap; gap: 8px; }
  .key-field { flex: 1 1 14rem; }
  .key-field input { inline-size: 100%; }
  .key-actions { display: flex; gap: 8px; }

  .back { justify-self: start; margin: -2px 0 6px -8px; padding-inline: 4px 10px; color: var(--muted); }
  .back:hover:not(:disabled) { color: var(--ink); }
  .detail-head { display: flex; align-items: center; gap: 12px; min-block-size: 48px; margin-block-end: 8px; }
  .detail-head .provider-text { flex: 1; }
  .command-card { display: grid; gap: 14px; padding: 14px; border-radius: var(--r-card); background: var(--chrome); box-shadow: inset 0 0 0 1px var(--line); }
  .command-group { display: grid; gap: 6px; }
  .command-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 4px 4px 4px 12px; border-radius: var(--r-control); background: var(--surface); }
  .command-row code { overflow-wrap: anywhere; font-size: var(--fs-12); }
  .copy { flex: none; color: var(--muted); }
  @media (max-width: 560px) {
    .setting-row { grid-template-columns: minmax(0, 1fr); gap: 8px; }
    .provider-usage { display: none; }
  }
</style>
