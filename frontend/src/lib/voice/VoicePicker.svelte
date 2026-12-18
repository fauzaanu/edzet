<script lang="ts">
  import { Check, ChevronDown, ChevronUp, Languages, Search, Settings, X } from '@lucide/svelte'
  import { tick } from 'svelte'
  import Popover from '../components/Popover.svelte'
  import { isMac } from '../components/ContextMenu.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { voice } from './voiceController.svelte'
  import { voicePickerSections } from './voicePicker'
  import VoiceProviderIcon from './VoiceProviderIcon.svelte'

  const uid = $props.id()
  const shortcut = isMac ? '⌘⇧M' : 'Ctrl+Shift+M'
  let popover = $state<ReturnType<typeof Popover>>()
  let search = $state<HTMLInputElement>()
  let list = $state<HTMLDivElement>()
  let query = $state('')
  let filter = $state('')
  let expanded = $state(new Set<string>())
  let highlighted = $state(-1)
  const active = $derived(voice.activeProvider)
  const sections = $derived(voicePickerSections(voice.providers, voice.modelsByProvider, {
    activeKey: active?.key, activeModel: voice.selectedModel(), filter, query, expanded,
  }))
  const rows = $derived(sections.flatMap(section => section.rows))

  export function open() {
    popover?.openPopover()
  }

  function handleOpen() {
    query = filter = ''
    highlighted = -1
    expanded = new Set()
    void voice.refreshAllProviders()
  }

  function resetList() {
    highlighted = -1
    if (list) list.scrollTop = 0
    search?.focus({ preventScroll: true })
  }

  function pick(index: number, close: () => void) {
    const row = rows[index]
    if (!row) return
    voice.dismissError()
    voice.setProvider(row.provider.key)
    voice.setModel(row.provider.key, row.model.id)
    close()
  }

  function keydown(event: KeyboardEvent, close: () => void) {
    // Popover owns Escape. Never let Enter submit the surrounding Chat form.
    if (event.isComposing || event.keyCode === 229) return
    if (!['ArrowDown', 'ArrowUp', 'Enter'].includes(event.key)) return
    event.preventDefault()
    event.stopPropagation()
    if (!rows.length) return
    if (event.key === 'Enter') {
      if (!event.repeat) {
        const selected = rows.findIndex(row => row.selected)
        pick(highlighted >= 0 ? highlighted : query.trim() ? 0 : Math.max(0, selected), close)
      }
      return
    }
    const down = event.key === 'ArrowDown'
    highlighted = highlighted < 0 ? (down ? 0 : rows.length - 1)
      : (highlighted + (down ? 1 : -1) + rows.length) % rows.length
    void tick().then(() => list?.querySelector('.highlighted')?.scrollIntoView({ block: 'nearest' }))
  }
</script>

<Popover bind:this={popover} label="Voice input settings" fitTo=".composer" triggerClass="voice-picker-trigger"
  title={active ? 'Voice input · ' + active.name : 'Choose voice input provider'} onopen={handleOpen}>
  {#snippet trigger()}
    <ChevronDown size={13} strokeWidth={2} aria-hidden="true" />
  {/snippet}
  {#snippet children(close)}
    <div class="vp" lang="en" dir="ltr">
      <div class="search">
        <Search size={14} aria-hidden="true" />
        <input type="text" bind:this={search} bind:value={query} role="combobox" dir="auto"
          aria-label="Search voice models and providers" placeholder="Search voice models…" spellcheck="false"
          aria-expanded="true" aria-controls={uid} aria-autocomplete="list" autocomplete="off"
          aria-activedescendant={rows[highlighted] ? uid + '-' + highlighted : undefined}
          oninput={resetList} onkeydown={event => keydown(event, close)} />
        {#if query}
          <button type="button" class="mini" aria-label="Clear search" onclick={() => { query = ''; resetList() }}><X size={14} /></button>
        {/if}
      </div>
      {#if voice.providers.length > 1}
        <div class="filters" role="group" aria-label="Filter by voice provider">
          <button type="button" aria-pressed={!filter} onclick={() => { filter = ''; resetList() }}>All</button>
          {#each voice.providers as provider (provider.key)}
            <button type="button" aria-pressed={filter === provider.key} title={provider.name}
              onclick={() => { filter = filter === provider.key ? '' : provider.key; resetList() }}>
              <span dir="auto">{provider.name}</span>
            </button>
          {/each}
        </div>
      {/if}
      <div class="vp-scroll" bind:this={list} id={uid} role="listbox" aria-label="Voice models">
        {#each sections as section (section.provider.key)}
          {@const provider = section.provider}
          {@const status = voice.statuses[provider.key]}
          <div class="group" role="group" aria-label={provider.name}>
            <div class="head">
              <VoiceProviderIcon {provider} />
              <strong dir="auto">{provider.name}</strong>
              <span class="status" title={status?.message}>{status && !status.ready ? 'Setup needed' : provider.local ? 'Offline' : 'Cloud'}</span>
              {#if provider.settingsTab}
                <button type="button" class="mini" title={'Configure ' + provider.name} aria-label={'Configure ' + provider.name}
                  onclick={() => { close(); plugins.openPluginSettings(provider.pluginId, provider.settingsTab) }}>
                  <Settings size={14} aria-hidden="true" />
                </button>
              {/if}
            </div>
            {#each section.rows as row (row.model.id)}
              <button type="button" class="model" role="option" aria-selected={row.selected}
                id={uid + '-' + row.index} class:highlighted={highlighted === row.index}
                title={row.model.description || row.model.label} onclick={() => pick(row.index, close)}>
                <span class="label" dir="auto">{row.model.label}</span>
                {#if row.model.sizeLabel}<span class="size">{row.model.sizeLabel}</span>{/if}
                {#if row.model.installed}<span class="badge">Installed</span>{/if}
                <span class="check">{#if row.selected}<Check size={15} strokeWidth={2.3} aria-hidden="true" />{/if}</span>
              </button>
            {/each}
            {#if section.collapsible}
              <button type="button" class="more" aria-expanded={!section.hidden}
                onclick={() => {
                  const next = new Set(expanded)
                  if (section.hidden) next.add(provider.key)
                  else next.delete(provider.key)
                  expanded = next
                  highlighted = -1
                  search?.focus({ preventScroll: true })
                }}>
                {#if section.hidden}<ChevronDown size={13} />Show {section.hidden} more{:else}<ChevronUp size={13} />Show less{/if}
              </button>
            {/if}
          </div>
        {:else}
          <p role="status">No matching voice models</p>
        {/each}
      </div>
      <div class="footer">
        {#if active?.languages.length}
          <label class="language">
            <Languages size={14} aria-hidden="true" />
            <select aria-label="Dictation language" value={voice.selectedLanguage(active)}
              onchange={event => voice.setLanguage(active.key, event.currentTarget.value)}>
              {#if !active.languages.some(lang => lang.code === 'auto')}<option value="auto">Auto-detect</option>{/if}
              {#each active.languages as lang (lang.code)}
                <option value={lang.code}>{lang.label}</option>
              {/each}
            </select>
          </label>
        {/if}
        <span class="hold" title={'Hold ' + shortcut + ' to talk'}>Hold to talk</span>
        <button type="button" class="switch" role="switch" aria-checked={voice.holdToTalk}
          aria-label="Hold to talk" title={'Hold ' + shortcut + ' to talk'} onclick={() => voice.setHoldToTalk(!voice.holdToTalk)}></button>
      </div>
    </div>
  {/snippet}
</Popover>

<style>
  .vp {
    display: flex;
    flex-direction: column;
    max-block-size: min(478px, calc(var(--popover-max-height, 100vh) - 12px));
    color: var(--ink);
    font-size: var(--fs-13);
  }
  .search, .head, .footer, .language, .filters { display: flex; align-items: center; gap: 7px; }
  .search {
    flex: none;
    margin: 5px;
    padding-inline: 9px 4px;
    block-size: 32px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
  }
  .search:focus-within { background: var(--paper); border-color: var(--field-line); box-shadow: var(--sheen); }
  .search input[type="text"] {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    border: 0;
    padding: 0;
    background: transparent;
    font-size: var(--fs-13);
    color: var(--ink);
  }
  .filters { flex: none; gap: 4px; padding: 2px 5px 6px; flex-wrap: wrap; max-block-size: 72px; overflow-y: auto; }
  .vp button:not(.switch) {
    flex: none;
    max-inline-size: 100%;
    min-block-size: 24px;
    padding: 2px 7px;
    background: transparent;
    border-radius: var(--r-chip);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .vp .filters button { border-radius: 999px; background: var(--surface); }
  .vp button:not(.switch):hover { background: var(--hover); color: var(--ink); }
  .vp button[aria-pressed="true"], .vp button.highlighted, .vp button[aria-selected="true"] {
    background: var(--selection);
    color: var(--accent);
  }
  .vp .filters button[aria-pressed="true"] { border-color: color-mix(in srgb, var(--accent) 23%, transparent); }
  .vp-scroll {
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 0 3px 5px;
  }
  .group, .head, .model { flex: none; min-inline-size: 0; }
  .group { display: flex; flex-direction: column; }
  .group + .group { border-block-start: 1px solid var(--line); margin-block-start: 4px; }
  .head { min-block-size: 34px; padding-inline: 6px 1px; }
  .head strong { font-weight: 610; }
  .status { flex: none; margin-inline-start: auto; font-size: var(--fs-11); color: var(--muted); }
  .vp button.mini { inline-size: 24px; padding: 0; }
  .vp button.model {
    min-block-size: 30px;
    justify-content: flex-start;
    padding-inline: 27px 6px;
    font-size: var(--fs-13);
    color: var(--ink);
    font-weight: 450;
  }
  .vp button.model.highlighted { background: var(--hover); }
  .label, .head strong, .filters span, .size { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .label { flex: 1; text-align: start; }
  .check { flex: none; inline-size: 15px; display: inline-flex; color: var(--accent); }
  .size, .badge { color: var(--muted); font-size: var(--fs-11); }
  .badge { flex: none; border-radius: 5px; background: var(--elevated); padding: 2px 5px; }
  .vp button.more { align-self: flex-start; margin-inline-start: 19px; }
  p { margin: 18px 0; text-align: center; color: var(--muted); }
  .footer { flex: none; border-block-start: 1px solid var(--line); padding: 8px 6px 4px; font-size: var(--fs-12); }
  .language { min-inline-size: 0; gap: 5px; color: var(--muted); }
  .language :global(svg) { flex: none; }
  .language select {
    max-inline-size: 10rem;
    min-block-size: 26px;
    text-overflow: ellipsis;
    padding-block: 2px;
    padding-inline-start: 8px;
    border-color: var(--line);
    color: var(--ink);
    border-radius: 999px;
    font-size: var(--fs-12);
  }
  .hold { flex: none; margin-inline-start: auto; color: var(--muted); }
</style>
