<script lang="ts">
  import { Check, Copy, RefreshCw, X } from '@lucide/svelte'
  import { Clipboard } from '@wailsio/runtime'
  import { onMount, tick } from 'svelte'
  import { t, i18n } from '../i18n.svelte'
  import { localProviders, providers, type HarnessId } from '../ai/providers'
  import { ai } from '../api/ai'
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
  let heading: HTMLHeadingElement
  let copied = $state('')
  let copyError = $state(false)
  let checking = $state(false)
  let key = $state('')
  let configured = $state<boolean | null>(null)
  let savingKey = $state(false)
  let keyError = $state('')

  let modelProvider = $derived(assistant.preference.provider || assistant.defaultProvider)
  let models = $derived(modelProvider ? assistant.modelChoices(modelProvider) : [])
  let model = $derived(modelProvider ? assistant.selectedModel(modelProvider) : '')
  let autoProvider = $derived(providers.find(provider => provider.id === assistant.defaultProvider))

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

  async function check(refreshModels = false) {
    if (checking || savingKey) return
    checking = true
    keyError = ''
    try {
      await Promise.all([loadKeyStatus(), assistant.detect()])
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
      await Promise.all([loadKeyStatus(), assistant.detect()])
    } catch {
      keyError = t('openRouterKeyError')
    } finally {
      savingKey = false
    }
  }

  async function showProvider(provider?: HarnessId) {
    selected = provider
    copied = ''
    copyError = false
    await tick()
    heading.focus()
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

  onMount(() => { void check() })
</script>

{#snippet cliStatus(id: HarnessId)}
  {@const installed = assistant.available(id)}
  <span class="status" class:available={installed}>
    {#if !assistant.harnesses}
      {t(checking ? 'checking' : 'unknown')}
    {:else if installed}
      <Check size={14} aria-hidden="true" />{t('installed')}
    {:else}
      <X size={14} aria-hidden="true" />{i18n.language === 'en' ? 'Not installed' : t('missing')}
    {/if}
  </span>
{/snippet}

{#snippet commandRow(label: string, command: string)}
  <div class="command-group">
    <span class="field-label">{label}</span>
    <div class="command-row">
      <code dir="ltr">{command}</code>
      <button type="button" class="ghost copy" aria-label={'Copy ' + label} title={'Copy ' + label}
        onclick={() => void copyCommand(command)}>
        {#if copied === command}<Check size={15} />{:else}<Copy size={15} />{/if}
      </button>
    </div>
  </div>
{/snippet}

{#snippet keyForm()}
  <form class="key-form" onsubmit={event => { event.preventDefault(); void saveKey() }}>
    <label>{t('apiKey')}
      <input type="password" dir="ltr" autocomplete="new-password" spellcheck="false"
        maxlength="4096" bind:value={key} disabled={savingKey} />
    </label>
    <button type="submit" disabled={checking || savingKey || !key.trim()}>{t('save')}</button>
    <button type="button" class="ghost" disabled={checking || savingKey || !configured}
      onclick={() => void saveKey(true)}>{t('clearKey')}</button>
  </form>
  {#if keyError}<p role="alert">{keyError}</p>{/if}
{/snippet}

{#snippet keyStatus()}
  <span class="status" class:available={configured} role="status">
    {#if configured === true}<Check size={14} aria-hidden="true" />
    {:else if configured === false}<X size={14} aria-hidden="true" />{/if}
    {t(configured === null ? checking ? 'checking' : 'unknown' : configured ? 'configured' : 'notConfigured')}
  </span>
{/snippet}

{#snippet refresh()}
  <button type="button" class="ghost" disabled={checking || savingKey} onclick={() => void check(true)}>
    <RefreshCw size={14} />{t('refresh')}
  </button>
{/snippet}

<div class="setup">
  <div class="section-head">
    <h3 tabindex="-1" bind:this={heading}>{cli?.label ?? (overview ? t('localCLIs') : 'OpenRouter')}</h3>
    {#if cli}<span role="status">{@render cliStatus(cli.id)}</span>
    {:else if overview}{@render refresh()}
    {:else}{@render keyStatus()}{/if}
  </div>

  {#if cli}
    <div class="command-card">
      {@render commandRow(t('installCLI'), installCommands[cli.id])}
      {#if cli.login}
        {@render commandRow(t('signIn'), cli.login)}
      {:else}
        <p>{t('antigravitySignIn')}</p>
      {/if}
    </div>
    <span class="sr-only" role="status">{copied ? 'Copied' : ''}</span>
    {#if copyError}<p role="alert">Could not copy the command.</p>{/if}
  {:else if overview}
    <ul>
      {#each localProviders as provider (provider.id)}
        <li>
          <button type="button" class="ghost provider" onclick={() => void showProvider(provider.id)}>
            <bdi>{provider.label} <code>{provider.token}</code></bdi>
            {@render cliStatus(provider.id)}
          </button>
        </li>
      {/each}
    </ul>
    <div class="defaults">
      <label>{t('defaultProvider')}
        <select dir="auto" bind:value={() => assistant.preference.provider, value => assistant.setProvider(value)}>
          <option value="">{t('autoProvider')}{autoProvider ? ' · ' + autoProvider.label : ''}</option>
          {#each providers as provider (provider.id)}
            <option value={provider.id}>{provider.label}</option>
          {/each}
        </select>
      </label>
      <label>{t('defaultModelSetting')}
        <select dir="ltr" value={model} disabled={!modelProvider || !assistant.available(modelProvider)}
          onchange={event => { if (modelProvider) assistant.setModel(modelProvider, event.currentTarget.value) }}>
          <option value="">{t('defaultModel')}</option>
          {#each models as entry (entry.id)}
            <option value={entry.id}>{entry.id}</option>
          {/each}
        </select>
      </label>
    </div>
    <section class="key-section">
      <div class="section-head"><h3>OpenRouter</h3>{@render keyStatus()}</div>
      {@render keyForm()}
    </section>
  {:else}
    {@render keyForm()}
  {/if}

  {#if (cli || overview) && assistant.detectionError}
    <p role="alert">{assistant.detectionError}</p>
  {/if}

  {#if !overview}
    <div class="section-head">
      <button type="button" class="ghost all-providers" onclick={() => void showProvider()}>All providers</button>
      {#if cli}{@render refresh()}{/if}
    </div>
  {/if}
</div>

<style>
  .setup, .command-group, .key-section { display: grid; gap: 8px; }
  .setup { gap: 12px; }
  .section-head, .command-row, button.provider {
    display: flex; align-items: center; justify-content: space-between; gap: 8px;
  }
  h3, p { margin: 0; }
  h3 { font-size: 1rem; }
  .status {
    display: inline-flex; align-items: center; gap: 4px; padding: 2px 7px;
    border-radius: 6px; background: var(--chrome); color: var(--muted); font-size: .85rem;
  }
  .status.available { color: var(--accent); }
  .command-card, ul { border: 1px solid var(--line); border-radius: 8px; }
  .command-card { display: grid; gap: 12px; padding: 12px; }
  .field-label, .provider code { color: var(--muted); }
  .command-row { padding: 4px 6px 4px 10px; background: var(--chrome); border-radius: 6px; }
  .command-row code { overflow-wrap: anywhere; }
  .copy { flex: 0 0 auto; }
  .all-providers { color: var(--accent); text-decoration: underline; }
  ul { margin: 0; padding: 0; list-style: none; }
  li + li { border-block-start: 1px solid var(--line); }
  button.provider { inline-size: 100%; text-align: start; }
  .defaults { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); gap: 8px; }
  .defaults label, select { min-inline-size: 0; }
  .key-section { border-block-start: 1px solid var(--line); padding-block-start: 10px; }
  .key-form { display: flex; flex-wrap: wrap; align-items: end; gap: 6px; }
  .key-form label { flex: 1 1 12rem; }
  .key-form input, select { inline-size: 100%; }
</style>
