<script module lang="ts">
  import type { SettingField } from '../api/plugins'

  /** One settings field as a control sees it. */
  export interface SettingControl {
    field: SettingField
    value: unknown
    /** The id the field's label points at. */
    id: string
    /** Saves a value; null goes back to the default. Resolves to false when it could not be saved. */
    save(value: unknown): Promise<boolean>
  }

  /** Whether a secret field has a value in the system's secure storage. */
  export const secretSaved = (value: unknown) =>
    typeof value === 'object' && value !== null && (value as Record<string, unknown>).__secretSet === true
</script>

<script lang="ts">
  import Button from '../ui/Button.svelte'
  import Checkbox from '../ui/Checkbox.svelte'
  import ColorInput from '../ui/ColorInput.svelte'
  import Input from '../ui/Input.svelte'
  import Select from '../ui/Select.svelte'
  import Textarea from '../ui/Textarea.svelte'
  // Plugins hosts manifest fields and pages contributed through api.ui.registerSettingsTab.
  import { untrack, type Snippet } from 'svelte'
  import { Trash2 } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { preserveChatFocusInContainer } from '../ai/chatFocus'
  import type { PluginInfo, SettingsScope } from '../api/plugins'
  import { plugins, settingsLayout, type SettingsTabEntry } from '../plugins/runtime.svelte'
  import { BROWSER_PLUGIN, BROWSER_SETTINGS_KEY, browserFeature } from '../browser/feature.svelte'
  import { RECORDER_PLUGIN, recorderFeature } from '../recorder/feature.svelte'
  import RecorderSidebarPanel from '../recorder/RecorderSidebarPanel.svelte'
  import BrowserSettings from '../browser/BrowserSettings.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { plugin, control, onerror, followRequests = false }: {
    plugin: PluginInfo
    /** Only Settings consumes setup links. The Plugins inspector may still be mounted. */
    followRequests?: boolean
    /** Draws a field in place of the built-in control. It may render `builtin` for the fields it leaves alone. */
    control?: Snippet<[SettingControl, Snippet<[SettingControl]>]>
    /** Receives save and load errors. Without it the host shows them itself. */
    onerror?: (message: string) => void
  } = $props()

  const uid = $props.id()
  let scope = $state<SettingsScope>('global')
  let values = $state.raw<Record<string, unknown>>({})
  let loaded = $state(false)
  let error = $state('')
  let resetArmed = $state(false)
  /** What is typed into each write-only secret field. */
  let secretDraft = $state<Record<string, string>>({})
  let request = 0
  let browserSettings = $state<ReturnType<typeof BrowserSettings>>()

  const schema = $derived(plugin.settingsSchema ?? [])
  const sections = $derived(settingsLayout(schema, values))
  const customTabs = $derived(plugins.settingsTabs.filter(tab => tab.pluginId === plugin.id))
  // Saved values without a schema show as they are, so nothing a plugin stored is hidden.
  const unlisted = $derived(!schema.length && Object.keys(values).length > 0)
  const pages = $derived([
    ...(schema.length || unlisted || !customTabs.length ? [{ id: '', title: 'Settings' }] : []),
    ...customTabs.map(tab => ({ id: tab.key, title: tab.title })),
  ])
  let page = $state('')
  // Setup's deep link names one of this plugin's tabs.
  $effect(() => {
    if (!followRequests) return
    const request = plugins.settingsRequest
    if (!request || request.pluginId !== plugin.id) return
    const tab = request.tab ? customTabs.find(item => item.id === request.tab) : undefined
    untrack(() => {
      page = tab?.key ?? ''
      plugins.settingsRequest = null
    })
  })
  const shown = $derived(pages.some(item => item.id === page) ? page : pages[0].id)
  const activeTab = $derived(customTabs.find(tab => tab.key === shown))
  const hostBrowserSettings = $derived(
    browserFeature.enabled &&
    (activeTab?.key === BROWSER_SETTINGS_KEY ||
      (!activeTab && plugin.id === BROWSER_PLUGIN && !schema.length && !unlisted)),
  )

  function fail(cause: unknown) {
    const text = errorMessage(cause)
    if (onerror) onerror(text)
    else error = text
  }

  async function load(id: string) {
    const turn = ++request
    try {
      const next = await plugins.getSettings(id)
      if (turn === request) values = next
    } catch (cause) {
      if (turn === request) fail(cause)
    } finally {
      if (turn === request) loaded = true
    }
  }

  $effect(() => {
    const id = plugin.id
    // A reload can change the schema's defaults.
    void plugin.revision
    secretDraft = {}
    resetArmed = false
    error = ''
    void load(id)
  })

  async function save(field: SettingField, value: unknown) {
    const id = plugin.id
    error = ''
    onerror?.('')
    try {
      await plugins.updateSettings(id, { [field.key]: value }, scope)
      if (id === plugin.id) await load(id)
      return true
    } catch (cause) {
      fail(cause)
      return false
    }
  }

  async function saveSecret(item: SettingControl) {
    const typed = secretDraft[item.field.key] ?? ''
    if (typed && await item.save(typed)) delete secretDraft[item.field.key]
  }

  export function dismiss() {
    if (browserSettings?.dismiss()) return true
    if (!resetArmed) return false
    resetArmed = false
    return true
  }

  async function reset() {
    if (!resetArmed) { resetArmed = true; return }
    resetArmed = false
    const id = plugin.id
    try {
      await plugins.resetSettings(id, scope)
      secretDraft = {}
      await load(id)
    } catch (cause) {
      fail(cause)
    }
  }

  const controlFor = (field: SettingField): SettingControl =>
    ({ field, value: values[field.key], id: uid + '-' + field.key, save: value => save(field, value) })

  /** Mounts a page the plugin draws. Leaving it, or the plugin stopping, runs its cleanup and empties it. */
  function mountTab(node: HTMLElement, entry: SettingsTabEntry) {
    const abort = new AbortController()
    const destroy = preserveChatFocusInContainer(node, () => plugins.mountSettingsTab(entry, node, fail), abort.signal)
    return {
      destroy() {
        abort.abort()
        destroy()
      },
    }
  }
</script>

{#snippet builtin(item: SettingControl)}
  {@const field = item.field}
  {@const value = item.value}
  {#if field.type === 'boolean'}
    <Checkbox id={item.id} checked={value === true} onchange={event => void item.save(event.currentTarget.checked)} />
  {:else if field.type === 'number'}
    <Input id={item.id} type="number" value={typeof value === 'number' ? value : ''} min={field.min ?? undefined} max={field.max ?? undefined}
      onchange={event => { const n = event.currentTarget.valueAsNumber; void item.save(Number.isFinite(n) ? n : null) }} />
  {:else if field.type === 'select'}
    <Select id={item.id} value={typeof value === 'string' ? value : ''} onchange={event => void item.save(event.currentTarget.value)}>
      {#each field.options ?? [] as option (option.value)}<option value={option.value}>{option.label}</option>{/each}
    </Select>
  {:else if field.type === 'color'}
    <ColorInput id={item.id} value={typeof value === 'string' ? value : '#000000'} onchange={event => void item.save(event.currentTarget.value)} />
  {:else if field.type === 'secret'}
    <!-- Write-only here: a saved secret can be replaced or cleared, and is shown only in Plugins. -->
    {@const saved = secretSaved(value)}
    <div class="secret">
      <Input id={item.id} type="password" dir="ltr" autocomplete="off" autocapitalize="off" spellcheck="false"
        value={secretDraft[field.key] ?? ''} placeholder={saved ? 'Saved. Type to replace it' : field.placeholder || 'Not set'}
        oninput={event => { secretDraft[field.key] = event.currentTarget.value }} onchange={() => void saveSecret(item)} />
      {#if saved}
        <Button variant="ghost" size="sm" title="Delete this secret from secure storage" onclick={() => void item.save(null)}>Clear</Button>
      {/if}
    </div>
    <p class="quiet">{saved ? 'Saved in your system’s secure storage, not in the settings file.'
      : 'Kept in your system’s secure storage, not in the settings file.'}</p>
  {:else if field.type === 'multiline'}
    <Textarea id={item.id} dir="auto" rows={4} value={typeof value === 'string' ? value : ''} placeholder={field.placeholder}
      onchange={event => void item.save(event.currentTarget.value)} />
  {:else}
    <Input id={item.id} type="text" dir="auto" value={typeof value === 'string' ? value : ''} placeholder={field.placeholder}
      onchange={event => void item.save(event.currentTarget.value)} />
  {/if}
{/snippet}

{#snippet fieldRow(field: SettingField)}
  {@const item = controlFor(field)}
  <div class="setting" data-setting={field.key}>
    <label for={item.id} dir="auto">{field.label || field.key}</label>
    {#if control}{@render control(item, builtin)}{:else}{@render builtin(item)}{/if}
    {#if field.description}<p class="quiet" dir="auto">{field.description}</p>{/if}
  </div>
{/snippet}

<div class="plugin-settings" data-plugin-settings={plugin.id}>
  {#if error}<p class="alert" role="alert" dir="auto">{error}</p>{/if}
  {#if pages.length > 1}
    <div class="pages" role="tablist" aria-label={plugin.name + ' settings pages'}>
      {#each pages as item (item.id)}
        <Button variant="ghost" size="sm" role="tab" aria-selected={shown === item.id} onclick={() => { page = item.id }}>
          <span dir="auto">{item.title}</span>
        </Button>
      {/each}
    </div>
  {/if}

  {#if hostBrowserSettings}
    <div class="settings-page" role="region" aria-label={activeTab?.title ?? 'Browser'} data-host-settings={BROWSER_SETTINGS_KEY}>
      <BrowserSettings bind:this={browserSettings} />
    </div>
  {:else if !activeTab && !schema.length && (plugin.id === RECORDER_PLUGIN || plugin.id === BROWSER_PLUGIN)}
    {#if plugin.id === RECORDER_PLUGIN && recorderFeature.enabled}
      <RecorderSidebarPanel preferencesOnly />
    {:else}
      <p class="quiet">Enable {plugin.name} to configure it.</p>
    {/if}
  {:else if activeTab}
    {#key activeTab}
      <div class="settings-page" role="region" aria-label={activeTab.title} dir="auto" use:mountTab={activeTab}></div>
    {/key}
  {:else}
    {#if studio.folder && (schema.length || unlisted)}
      <label class="inline-field">
        <span>Save to</span>
        <Select bind:value={scope}>
          <option value="global">All vaults</option>
          <option value="vault">This vault</option>
        </Select>
      </label>
    {/if}
    {#each sections as section (section.title)}
      <section class="settings-section" aria-label={section.title || 'General'}>
        {#if section.title}<h4 class="section-title" dir="auto">{section.title}</h4>{/if}
        {#each section.groups as group (group.title)}
          {#if group.title}
            <fieldset class="settings-group">
              <legend dir="auto">{group.title}</legend>
              {#each group.fields as field (field.key)}{@render fieldRow(field)}{/each}
            </fieldset>
          {:else}
            {#each group.fields as field (field.key)}{@render fieldRow(field)}{/each}
          {/if}
        {/each}
      </section>
    {/each}
    {#if unlisted}
      <pre class="code" dir="ltr">{JSON.stringify(values, null, 2)}</pre>
    {:else if loaded && !schema.length}
      <p class="quiet">This plugin has no settings.</p>
    {/if}
    {#if schema.length || unlisted}
      <div>
        <Button variant="ghost" size="sm" class={['danger', { confirm: resetArmed }]} title="Clear the plugin's saved settings for this scope"
          onclick={() => void reset()}>
          <Trash2 size={13} strokeWidth={1.75} />{resetArmed ? 'Confirm reset' : 'Reset Data'}
        </Button>
      </div>
    {/if}
  {/if}
</div>

<style>
  .plugin-settings { display: grid; gap: 12px; min-inline-size: 0; }
  .pages { display: flex; flex-wrap: wrap; gap: 4px; }
  .pages :global(button[aria-selected='true']) { background: var(--hover); color: var(--ink); }
  .settings-page { min-inline-size: 0; }
  .settings-section { display: grid; gap: 12px; }
  .section-title { margin: 4px 0 0; padding-block-end: 4px; border-block-end: 1px solid var(--line);
    font-size: var(--fs-13); font-weight: 600; color: var(--ink); }
  .settings-group { display: grid; gap: 12px; margin: 0; padding: 10px 12px 12px; border: 1px solid var(--line);
    border-radius: var(--r-control); min-inline-size: 0; }
  .settings-group legend { padding-inline: 4px; font-size: var(--fs-12); font-weight: 600; color: var(--muted); }
  .setting { display: grid; gap: 4px; font-size: var(--fs-13); min-inline-size: 0; }
  .setting label { color: var(--muted); font-weight: 500; }
  .setting :global(input[type='checkbox']) { justify-self: start; }
  .secret { display: flex; align-items: center; gap: 6px; min-inline-size: 0; }
  .secret :global(input) { flex: 1; min-inline-size: 0; font-family: var(--mono-font); }
  .inline-field { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; font-size: var(--fs-13); color: var(--muted); }
  .inline-field :global(select) { block-size: var(--h-control); }
  .quiet { margin: 0; color: var(--quiet); font-size: var(--fs-13); }
  .alert { margin: 0; color: var(--danger); font-size: var(--fs-13); }
  .code { margin: 0; max-block-size: 320px; overflow: auto; padding: 8px 10px; border-radius: var(--r-control); background: var(--surface);
    font-family: var(--mono-font); font-size: var(--fs-12); line-height: 1.5; white-space: pre-wrap; overflow-wrap: anywhere; }
  .plugin-settings :global(.confirm) { background: var(--danger-tint); }
</style>
