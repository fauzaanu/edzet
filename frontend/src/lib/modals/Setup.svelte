<script lang="ts">
  import { t } from '../i18n.svelte'
  import { onMount } from 'svelte'
  import { providers, type HarnessId } from '../ai/providers'
  import { errorMessage } from '../api/errors'
  import { workspace } from '../api/workspace'
  import { assistant } from '../stores/assistant.svelte'
  import { Browser } from '@wailsio/runtime'

  let ready = $state<boolean | null>(null)
  let error = $state('')
  let checking = $state(false)

  let modelProvider = $derived(assistant.preference.provider || assistant.defaultProvider)
  let models = $derived(modelProvider ? assistant.models[modelProvider] ?? [] : [])
  let model = $derived(modelProvider ? assistant.selectedModel(modelProvider) : '')

  $effect(() => { if (modelProvider && assistant.available(modelProvider)) void assistant.discover(modelProvider) })

  async function check(refreshModels = false) {
    checking = true
    error = ''
    try {
      const [result] = await Promise.all([workspace.GetWorkspace(), assistant.detect()])
      ready = result.ready
      if (refreshModels && modelProvider && assistant.available(modelProvider)) {
        await assistant.discover(modelProvider, true)
      }
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      checking = false
    }
  }

  onMount(() => { void check() })
</script>

<div class="setup">
  <section>
    <h3>{t('workspace')}</h3>
    <p role="status">{checking ? t('checking') : ready ? t('ready') : t('unavailable')}</p>
    {#if error}<p role="alert">{error}</p>{/if}
  </section>
  <div class="defaults">
    <label>{t('defaultProvider')}
      <select dir="auto" value={assistant.preference.provider}
        onchange={event => assistant.setProvider(event.currentTarget.value as HarnessId | '')}>
        <option value="">{t('autoProvider')}</option>
        {#each providers as provider (provider.id)}
          <option value={provider.id}>{provider.label} ({provider.token})</option>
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
    {#if !assistant.preference.provider && modelProvider}
      <p>{t('activeProvider')} <bdi>{providers.find(provider => provider.id === modelProvider)?.label}</bdi></p>
    {/if}
  </div>
  <section>
    <h3>{t('localCLIs')}</h3>
    <ul>
      {#each providers as provider (provider.id)}
        <li>
          <bdi>{provider.label} <code>{provider.token}</code></bdi>
          <span>{t(!assistant.harnesses ? 'unknown' : assistant.available(provider.id) ? 'installed' : 'missing')}</span>
          <a href={provider.install} aria-label={t('installCLI') + ' ' + provider.label} onclick={event => {
            event.preventDefault()
            void Browser.OpenURL(provider.install).catch(cause => { error = errorMessage(cause) })
          }}>{t('installCLI')}</a>
          <span>{t('signIn')} <code dir="ltr">{provider.login}</code></span>
        </li>
      {/each}
    </ul>
    {#if assistant.detectionError}<p role="alert">{assistant.detectionError}</p>{/if}
    <p>{t('cliSignIn')}</p>
  </section>
  <section>
    <h3>{t('externalMCP')}</h3>
    <p>{t('mcpSetup')}</p>
    <pre dir="ltr"><code>dives mcp</code></pre>
  </section>
  <div><button disabled={checking} onclick={() => void check(true)}>{t('refresh')}</button></div>
</div>

<style>
  .setup { display: grid; gap: 12px; }
  h3 { margin: 0 0 6px; font-size: 1rem; }
  .defaults { display: grid; gap: 8px; }
  select { inline-size: 100%; }
  ul { display: grid; gap: 6px; margin: 0 0 8px; padding: 0; list-style: none; }
  li { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: baseline; }
  li span { color: var(--muted); }
  pre { background: var(--chrome); border: 1px solid var(--line); padding: 8px; }
</style>
