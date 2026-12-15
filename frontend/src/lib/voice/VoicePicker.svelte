<script lang="ts">
  // Voice input provider, model and language selector popover.
  // Follows WebKit/WKWebView CSS rules: dedicated scroll wrapper (never grid +
  // max-block-size + overflow-y), flex: none list rows, zero coloured dots.
  import { Check, ChevronDown, Settings } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import Popover from '../components/Popover.svelte'
  import { isMac } from '../components/ContextMenu.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins } from '../plugins/runtime.svelte'
  import type { RegisteredVoiceProvider } from '../plugins/voiceBridge'
  import { voice } from './voiceController.svelte'

  const uid = $props.id()
  let popoverRef = $state<ReturnType<typeof Popover>>()
  let seenOpenReq = untrack(() => voice.pickerOpenRequest)
  let modelFilter = $state('')

  const activeProvider = $derived(voice.activeProvider)
  const activeModels = $derived(activeProvider ? (voice.modelsByProvider[activeProvider.key] ?? []) : [])
  const currentModel = $derived(voice.selectedModel(activeProvider))
  const currentLanguage = $derived(voice.selectedLanguage(activeProvider))
  const showModelFilter = $derived(activeModels.length > 12)
  const filteredModels = $derived.by(() => {
    const q = showModelFilter ? modelFilter.trim().toLowerCase() : ''
    const matches = q
      ? activeModels.filter(
          m =>
            m.label.toLowerCase().includes(q) ||
            m.id.toLowerCase().includes(q) ||
            (m.sizeLabel ?? '').toLowerCase().includes(q) ||
            (m.description ?? '').toLowerCase().includes(q),
        )
      : activeModels
    if (!currentModel || matches.some(m => m.id === currentModel)) return matches
    return [activeModels.find(m => m.id === currentModel) ?? { id: currentModel, label: currentModel }, ...matches]
  })
  const shortcutHint = isMac ? '⌘⇧M' : 'Ctrl+Shift+M'

  $effect(() => {
    const req = voice.pickerOpenRequest
    if (req !== seenOpenReq) {
      seenOpenReq = req
      untrack(() => popoverRef?.openPopover())
    }
  })

  function handleOpen() {
    modelFilter = ''
    void voice.refreshAllProviders()
  }

  function handleClose() {
    modelFilter = ''
  }

  function pickProvider(provider: RegisteredVoiceProvider) {
    modelFilter = ''
    voice.setProvider(provider.key)
    void voice.refreshProviderInfo(provider)
  }

  function openSettings(provider: RegisteredVoiceProvider, close: () => void) {
    close()
    plugins.openPluginSettings(provider.pluginId, provider.settingsTab)
  }
</script>

<Popover
  bind:this={popoverRef}
  label="Voice input settings"
  title={activeProvider ? 'Voice provider: ' + activeProvider.name : 'Choose voice input provider'}
  triggerClass="voice-picker-trigger"
  width="21rem"
  onopen={handleOpen}
  onclose={handleClose}
>
  {#snippet trigger()}
    <ChevronDown size={11} strokeWidth={2} aria-hidden="true" />
  {/snippet}
  {#snippet children(close)}
    <div class="vp" lang="en" dir="ltr">
      <header class="vp-head">
        <span class="vp-title">Voice Input</span>
        <kbd class="vp-kbd">{shortcutHint}</kbd>
      </header>

      <div class="vp-scroll">
        <div class="vp-section">
          <div class="vp-label">Provider</div>
          <ul class="vp-list" role="listbox" aria-label="Voice input providers">
            {#each voice.providers as provider (provider.key)}
              {@const selected = activeProvider?.key === provider.key}
              {@const status = voice.statuses[provider.key]}
              {@const Icon = resolvePluginIcon(provider.icon, 'Mic')}
              <li class="vp-row" role="option" aria-selected={selected}>
                <button
                  type="button"
                  class="vp-item"
                  aria-pressed={selected}
                  onclick={() => pickProvider(provider)}
                >
                  <span class="vp-icon" aria-hidden="true">
                    {#if provider.iconSvg}
                      <span class="vp-svg">{@html provider.iconSvg}</span>
                    {:else}
                      <Icon size={14} strokeWidth={1.85} />
                    {/if}
                  </span>
                  <span class="vp-meta">
                    <span class="vp-name-row">
                      <span class="vp-name" dir="auto">{provider.name}</span>
                      <span class="vp-tag">{provider.local ? 'Offline' : 'Cloud'}</span>
                    </span>
                    <span class="vp-status" dir="auto">
                      {#if status}
                        {status.ready ? (status.message || 'Ready') : (status.message || 'Setup needed')}
                      {:else if provider.description}
                        {provider.description}
                      {:else}
                        Checking…
                      {/if}
                    </span>
                  </span>
                  {#if selected}
                    <span class="vp-check" aria-hidden="true"><Check size={13} strokeWidth={2.2} /></span>
                  {/if}
                </button>
                {#if provider.settingsTab}
                  <button
                    type="button"
                    class="ghost sm icon vp-config"
                    title={'Configure ' + provider.name}
                    aria-label={'Configure ' + provider.name}
                    onclick={() => openSettings(provider, close)}
                  >
                    <Settings size={13} strokeWidth={1.8} aria-hidden="true" />
                  </button>
                {/if}
              </li>
            {/each}
          </ul>
        </div>

        {#if activeProvider && activeModels.length > 0}
          <div class="vp-section">
            <div class="vp-field">
              <label class="vp-label" for={uid + '-model'}>Model</label>
              {#if showModelFilter}
                <input
                  type="search"
                  class="vp-model-filter"
                  placeholder="Filter models…"
                  aria-label="Filter voice models"
                  dir="ltr"
                  spellcheck="false"
                  bind:value={modelFilter}
                />
              {/if}
              <select
                id={uid + '-model'}
                aria-label="Voice model"
                value={currentModel}
                onchange={e => voice.setModel(activeProvider.key, e.currentTarget.value)}
              >
                {#each filteredModels as model (model.id)}
                  <option value={model.id}>
                    {model.label}{model.sizeLabel ? ' · ' + model.sizeLabel : ''}{model.installed === true ? ' (Installed)' : ''}
                  </option>
                {/each}
              </select>
            </div>
          </div>
        {/if}

        {#if activeProvider && activeProvider.languages.length > 0}
          <div class="vp-section">
            <label class="vp-field">
              <span class="vp-label">Language</span>
              <select
                aria-label="Dictation language"
                value={currentLanguage}
                onchange={e => voice.setLanguage(activeProvider.key, e.currentTarget.value)}
              >
                {#if !activeProvider.languages.some(l => l.code === 'auto')}
                  <option value="auto">Auto-detect</option>
                {/if}
                {#each activeProvider.languages as lang (lang.code)}
                  <option value={lang.code}>{lang.label}</option>
                {/each}
              </select>
            </label>
          </div>
        {/if}

        <div class="vp-section vp-foot">
          <div class="vp-toggle-row">
            <span class="vp-toggle-label" id="vp-htt-label">Hold shortcut to talk</span>
            <button
              type="button"
              class="switch"
              role="switch"
              aria-labelledby="vp-htt-label"
              aria-checked={voice.holdToTalk}
              onclick={() => voice.setHoldToTalk(!voice.holdToTalk)}
            ></button>
          </div>
        </div>
      </div>
    </div>
  {/snippet}
</Popover>

<style>
  :global(.studio-status button.voice-picker-trigger) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    min-block-size: 22px;
    block-size: 22px;
    inline-size: 20px;
    padding: 0;
    border: 0;
    border-radius: 0 var(--r-chip) var(--r-chip) 0;
    background: transparent;
    color: var(--muted);
    cursor: pointer;
  }
  :global(.studio-status button.voice-picker-trigger:hover) {
    background: var(--hover);
    color: var(--ink);
  }
  :global(.studio-status button.voice-picker-trigger[aria-expanded='true']) {
    background: var(--selection);
    color: var(--accent);
  }

  .vp {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 4px;
    color: var(--ink);
    font-size: var(--fs-13);
  }
  .vp-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 2px 6px 6px;
    border-block-end: 1px solid var(--line);
  }
  .vp-title {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }
  .vp-kbd {
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--surface);
    color: var(--muted);
    box-shadow: inset 0 0 0 1px var(--line);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  /* Dedicated non-grid scroll container for WebKit/WKWebView safety. */
  .vp-scroll {
    display: flex;
    flex-direction: column;
    gap: 10px;
    max-block-size: 360px;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 2px 2px 4px;
  }
  .vp-section {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .vp-label {
    padding-inline: 4px;
    font-size: var(--fs-11);
    font-weight: 600;
    color: var(--muted);
    letter-spacing: 0.02em;
    text-transform: uppercase;
  }
  .vp-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .vp-row {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
    min-inline-size: 0;
  }
  .vp-item {
    flex: 1 1 0;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 8px;
    min-block-size: 36px;
    padding: 5px 8px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    text-align: start;
    white-space: normal;
  }
  .vp-item:hover:not(:disabled) {
    background: var(--hover);
  }
  .vp-item[aria-pressed='true'] {
    background: var(--selection);
    color: var(--ink);
  }
  .vp-icon {
    flex: none;
    display: inline-grid;
    place-items: center;
    inline-size: 18px;
    block-size: 18px;
    color: var(--muted);
  }
  .vp-item[aria-pressed='true'] .vp-icon {
    color: var(--accent);
  }
  .vp-svg {
    display: inline-grid;
    place-items: center;
    inline-size: 15px;
    block-size: 15px;
  }
  .vp-svg :global(svg) {
    inline-size: 100%;
    block-size: 100%;
  }
  .vp-meta {
    flex: 1 1 0;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .vp-name-row {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
  }
  .vp-name {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-13);
    font-weight: 550;
    color: var(--ink);
  }
  .vp-tag {
    flex: none;
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--surface);
    color: var(--muted);
    font-size: 10.5px;
    font-weight: 550;
    line-height: 1.3;
  }
  .vp-status {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-11);
    color: var(--muted);
  }
  .vp-check {
    flex: none;
    display: inline-flex;
    color: var(--accent);
  }
  .vp-config {
    flex: none;
    color: var(--muted);
  }
  .vp-config:hover:not(:disabled) {
    color: var(--ink);
  }
  .vp-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding-inline: 2px;
  }
  .vp-model-filter {
    inline-size: 100%;
    min-inline-size: 0;
    min-block-size: 26px;
    block-size: 26px;
    padding-block: 0;
    padding-inline: 8px;
    font-size: var(--fs-12);
    border-color: var(--line);
  }
  .vp-field select {
    inline-size: 100%;
    min-inline-size: 0;
    min-block-size: 28px;
    block-size: 28px;
    padding-block: 0;
    padding-inline: 8px 28px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-12);
    border-color: var(--line);
  }
  .vp-foot {
    padding: 6px 4px 2px;
    border-block-start: 1px solid var(--line);
  }
  .vp-toggle-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .vp-toggle-label {
    font-size: var(--fs-12);
    color: var(--muted);
  }
</style>
