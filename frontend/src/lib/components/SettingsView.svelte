<script lang="ts">
  import { Button, IconButton, Select } from '../ui'
  import { onMount, tick, untrack } from 'svelte'
  import { isFocusInChat } from '../ai/chatFocus'
  import {
    Bot, CalendarClock, CircleArrowUp, Globe, Image as ImageIcon, Palette, PenLine, Puzzle, RefreshCw, Smartphone, Sparkles, Terminal, X,
  } from '@lucide/svelte'
  import type { ScriptRuntimeStatus } from '../../../bindings/edzet/internal/spreadsheets/models'
  import { BROWSER_PLUGIN, browserFeature } from '../browser/feature.svelte'
  import BrowserSettings from '../browser/BrowserSettings.svelte'
  import { t } from '../i18n.svelte'
  import PhoneSettings from '../modals/PhoneSettings.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import ScriptRuntimesPanel from '../spreadsheets/ScriptRuntimesPanel.svelte'
  import { settings } from '../stores/settings.svelte'
  import { handleSettingsEscape, settingsNavTarget, studioViewToggleId, type SettingsSection } from '../studioView'
  import UpdateSettings from '../updater/UpdateSettings.svelte'
  import { updates } from '../updater/updates.svelte'
  import AgentSettingsPanel from './AgentSettingsPanel.svelte'
  import AppearanceBasics from './AppearanceBasics.svelte'
  import AppearanceSection from './AppearanceSection.svelte'
  import MediaSettingsPanel from './MediaSettingsPanel.svelte'
  import PluginSettingsHost from './PluginSettingsHost.svelte'
  import SchedulesSettingsPanel from './SchedulesSettingsPanel.svelte'
  import SettingsHeading from './SettingsHeading.svelte'
  import SkillsSettingsPanel from './SkillsSettingsPanel.svelte'

  let { section = $bindable<SettingsSection>('appearance'), onclose, onOpenChatThread, onruntimeschange }: {
    section?: SettingsSection
    onOpenChatThread?: (projectId: string, threadId: string) => void | Promise<void>
    onclose: () => void
    onruntimeschange?: (status: ScriptRuntimeStatus) => void
  } = $props()

  const coreSections = [
    { id: 'appearance', label: 'Appearance', icon: Palette },
    { id: 'editor', label: 'Editor', icon: PenLine },
    { id: 'runtimes', label: 'Runtimes', icon: Terminal },
    { id: 'agents', label: 'Agents & Chat', icon: Bot },
    { id: 'skills', label: 'Skills', icon: Sparkles },
    { id: 'schedules', label: 'Schedules', icon: CalendarClock },
    { id: 'media', label: 'Media', icon: ImageIcon },
    { id: 'phone', label: 'Phone', icon: Smartphone },
    { id: 'updates', label: 'Updates', icon: CircleArrowUp },
  ] as const

  const pluginsWithSettings = $derived(plugins.list.filter(plugin => plugin.enabled && !plugin.error &&
    plugin.id !== BROWSER_PLUGIN &&
    (!!plugin.settingsSchema?.length || plugins.settingsTabs.some(tab => tab.pluginId === plugin.id))))
  const sections = $derived<readonly { id: SettingsSection; label: string; icon: typeof Palette }[]>([
    ...coreSections,
    ...(pluginsWithSettings.length ? [{ id: 'plugins' as const, label: 'Plugins', icon: Puzzle }] : []),
    ...(browserFeature.enabled ? [{ id: 'browser' as const, label: 'Browser', icon: Globe }] : []),
  ])
  let pluginChoice = $state('')
  const settingsPlugin = $derived(pluginsWithSettings.find(plugin => plugin.id === pluginChoice) ?? pluginsWithSettings[0])

  const uid = $props.id()
  let width = $state(800)
  const compact = $derived(width < 680)
  const useSelect = $derived(width < 440)
  let view: HTMLElement
  let heading: HTMLHeadingElement
  let pane: HTMLDivElement
  const tabs: Partial<Record<SettingsSection, HTMLButtonElement>> = {}
  let appearancePanel = $state<ReturnType<typeof AppearanceSection>>()
  let skillsPanel: ReturnType<typeof SkillsSettingsPanel>
  let schedulesPanel = $state<ReturnType<typeof SchedulesSettingsPanel>>()
  const activeCount = $derived(schedulesPanel?.activeCount() ?? 0)
  let mediaPanel = $state<ReturnType<typeof MediaSettingsPanel>>()
  let confirmationPanel = $state<{ dismiss(): boolean }>()
  const unused = $derived(mediaPanel?.unusedCount() ?? 0)

  onMount(() => {
    if (!isFocusInChat() && !document.activeElement?.closest('input, textarea, select, [contenteditable]')) heading.focus({ preventScroll: true })
  })

  // Select the plugin before mounting its host. Consuming the tab request must
  // leave the picker on that plugin, including when Settings was already open.
  $effect.pre(() => {
    const request = plugins.settingsRequest
    if (request && pluginsWithSettings.some(plugin => plugin.id === request.pluginId)) {
      pluginChoice = request.pluginId
    }
  })

  $effect(() => {
    if (!sections.some(item => item.id === section)) section = 'appearance'
  })

  function scrollTop() {
    if (pane) pane.scrollTop = 0
  }

  $effect(() => {
    if (section === 'appearance' || section === 'editor') untrack(() => void settings.loadSystemFonts())
    scrollTop()
    if (compact && !useSelect) tabs[section]?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  })

  // Wait for the conditionally mounted section before the agent captures the workspace.
  export async function revealAppearance(control: string) {
    section = 'appearance'
    await tick()
    await appearancePanel?.reveal(control)
  }

  export async function revealSchedules(id?: string): Promise<void> {
    section = 'schedules'
    await tick()
    await schedulesPanel?.reveal(id)
  }

  export async function revealSkills(name?: string) {
    section = 'skills'
    await tick()
    await skillsPanel.reveal(name)
  }

  function navKey(event: KeyboardEvent) {
    if (event.isComposing || event.defaultPrevented) return
    const next = settingsNavTarget(sections, section, event.key, compact)
    if (!next) return
    event.preventDefault()
    section = next
    tabs[next]?.focus()
  }

  function close() {
    onclose()
    queueMicrotask(() => document.getElementById(studioViewToggleId('settings'))?.focus())
  }

  function keydown(event: KeyboardEvent) {
    // A replaced confirm button can leave focus on body. Chat, sidebars and dialogs own their own Escape.
    if (event.target instanceof Element && (event.target.closest('dialog') ||
      (event.target !== document.body && !view.contains(event.target)))) return
    const panel = section === 'appearance' ? appearancePanel
      : section === 'schedules' ? schedulesPanel
      : section === 'skills' ? skillsPanel : section === 'media' ? mediaPanel : confirmationPanel
    handleSettingsEscape(event, panel, close)
  }
</script>

<svelte:window onkeydown={keydown} />

<section class="settings-view" lang="en" dir="ltr" aria-labelledby={uid} bind:this={view} bind:clientWidth={width}>
  <header>
    <h1 id={uid} tabindex="-1" bind:this={heading}>Settings</h1>
    {#if compact && !useSelect}
      <span class="compact-title">{sections.find(item => item.id === section)?.label}</span>
    {/if}
    <IconButton label="Close Settings" onclick={close}><X size={17} /></IconButton>
  </header>
  <div class="body" class:compact>
    <nav aria-label="Settings">
      {#if useSelect}
        <Select aria-label="Settings section" bind:value={section}>
          {#each sections as item (item.id)}<option value={item.id}>{item.label}</option>{/each}
        </Select>
      {:else}
        <div class="nav-list" role="tablist" aria-orientation={compact ? 'horizontal' : 'vertical'}
          aria-label="Settings sections" tabindex="-1" onkeydown={navKey}>
          {#each sections as item (item.id)}
            <Button class="nav-row" role="tab" title={item.label} aria-label={item.label} id={uid + '-tab-' + item.id}
              aria-selected={section === item.id} aria-controls={uid + '-panel'} tabindex={section === item.id ? 0 : -1}
              bind:ref={tabs[item.id]} onclick={() => { section = item.id }}>
              <item.icon size={16} strokeWidth={1.75} aria-hidden="true" />
              <span class="nav-label">{item.label}</span>
              {#if item.id === 'schedules' && activeCount}
                <span class="pill" title={activeCount + (activeCount === 1 ? ' active schedule' : ' active schedules')}>{activeCount}</span>
              {/if}
              {#if item.id === 'media' && unused}
                <span class="pill warning" title={unused + (unused === 1 ? ' unused file' : ' unused files')}>{unused}</span>
              {/if}
            </Button>
          {/each}
        </div>
      {/if}
      <p class="app-version" data-selectable>Edzet {__EDZET_VERSION__}</p>
    </nav>

    <div class="settings-pane" bind:this={pane} role={useSelect ? 'region' : 'tabpanel'} id={uid + '-panel'}
      aria-label={useSelect ? sections.find(item => item.id === section)?.label : undefined}
      aria-labelledby={useSelect ? undefined : uid + '-tab-' + section} tabindex="-1">
      <div class="inner" class:skills={section === 'skills'}>
        {#if section === 'appearance'}
          <SettingsHeading title="Appearance" />
          <AppearanceSection bind:this={appearancePanel} onscrolltop={scrollTop} />
        {:else if section === 'editor'}
          <SettingsHeading title="Editor">
            <IconButton label={t('refreshFonts')}
              disabled={settings.fontsLoading} onclick={() => void settings.loadSystemFonts(true)}>
              <RefreshCw size={15} strokeWidth={1.75} />
            </IconButton>
          </SettingsHeading>
          <p class="helper">Choose the fonts, size and line height for the writing canvas.</p>
          {#if settings.fontsError}<p class="error" role="alert">{settings.fontsError}</p>{/if}
          <AppearanceBasics writing />
          <h3>Preview</h3>
          <p class="type-sample" dir="auto" aria-label="Font preview" data-selectable>
            <span dir="auto">The quick brown fox</span>
            <span dir="auto" lang="dv">ދިވެހި ބަސް ލިޔުމަށް</span>
          </p>
        {:else if section === 'runtimes'}
          <SettingsHeading title="Runtimes" />
          <ScriptRuntimesPanel bind:this={confirmationPanel} onstatuschange={onruntimeschange} />
        {:else if section === 'agents'}
          <AgentSettingsPanel />
        {:else if section === 'phone'}
          <SettingsHeading title="Phone" />
          <PhoneSettings bind:this={confirmationPanel} ondone={close} />
        {:else if section === 'updates'}
          <SettingsHeading title="Updates" />
          <UpdateSettings {updates} autoCheck={settings.appearance.autoCheckUpdates} saving={settings.saving}
            ontoggle={value => void settings.save({ autoCheckUpdates: value })} />
        {:else if section === 'plugins' && settingsPlugin}
          <SettingsHeading title="Plugins" />
          {#if pluginsWithSettings.length > 1}
            <label class="plugin-choice">Plugin
              <Select value={settingsPlugin.id} onchange={event => { pluginChoice = event.currentTarget.value }}>
                {#each pluginsWithSettings as plugin (plugin.id)}<option value={plugin.id} dir="auto">{plugin.name}</option>{/each}
              </Select>
            </label>
          {:else}
            <h3 dir="auto">{settingsPlugin.name}</h3>
          {/if}
          <div class="plugin-card">
            {#key settingsPlugin.id}
              <PluginSettingsHost bind:this={confirmationPanel} followRequests plugin={settingsPlugin} />
            {/key}
          </div>
        {:else if section === 'browser' && browserFeature.enabled}
          <SettingsHeading title="Browser" />
          <BrowserSettings bind:this={confirmationPanel} />
        {/if}
        <SkillsSettingsPanel bind:this={skillsPanel} active={section === 'skills'} onscrolltop={scrollTop} />
        <SchedulesSettingsPanel bind:this={schedulesPanel} active={section === 'schedules'} {onOpenChatThread} />
        <MediaSettingsPanel bind:this={mediaPanel} active={section === 'media'} />
        {#if settings.error}<p class="error" role="alert">{settings.error}</p>{/if}
      </div>
    </div>
  </div>
</section>

<style>
  .settings-view {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-block-size: 0;
    min-inline-size: 0;
    background: var(--chrome);
    color: var(--ink);
  }
  header {
    display: flex;
    flex: none;
    justify-content: space-between;
    align-items: center;
    gap: 8px;
    block-size: var(--h-workspace-header);
    padding-inline: 18px 10px;
    border-block-end: 1px solid var(--line);
  }
  h1 { font-size: var(--fs-17); font-weight: 600; letter-spacing: -.015em; line-height: 1.25; outline: none; }
  .compact-title { flex: 1; min-inline-size: 0; color: var(--muted); font-size: var(--fs-13); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .body { display: flex; flex: 1; min-block-size: 0; min-inline-size: 0; }
  nav {
    display: flex;
    flex-direction: column;
    flex: none;
    inline-size: 190px;
    min-block-size: 0;
    padding: 12px 8px 0;
    overflow-y: auto;
    overflow-x: hidden;
    border-inline-end: 1px solid var(--line);
  }
  .nav-list { display: flex; flex: none; flex-direction: column; gap: var(--ui-row-gap); padding-block-end: 12px; }
  .nav-list :global(.nav-row) {
    justify-content: flex-start;
    flex: none;
    gap: 9px;
    min-inline-size: 0;
    min-block-size: 36px;
    padding-inline: 10px;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
  }
  .nav-label { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; text-align: start; }
  .nav-list :global(.nav-row) :global(svg) { color: var(--muted); }
  .nav-list :global(.nav-row:hover:not(:disabled)) { background: var(--hover); }
  .nav-list :global(.nav-row[aria-selected="true"]), .nav-list :global(.nav-row[aria-selected="true"]:hover) { background: var(--selection); color: var(--accent); }
  .nav-list :global(.nav-row[aria-selected="true"]) :global(svg) { color: var(--accent); }
  :global(.nav-row:focus-visible) .nav-label { text-decoration: underline; text-underline-offset: 3px; }
  .app-version {
    margin-block-start: auto;
    padding: 12px 10px;
    border-block-start: 1px solid var(--line);
    color: var(--muted);
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
  }
  .settings-pane {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 0;
    overflow-y: auto;
    overflow-x: hidden;
    overscroll-behavior: contain;
    scrollbar-gutter: stable both-edges;
    padding-inline: 24px;
    background: var(--frame);
  }
  .inner { min-inline-size: 0; padding-block: 18px 40px; max-inline-size: 880px; margin-inline: auto; container: preferences / inline-size; }
  .inner.skills { max-inline-size: 1200px; }
  h3 { margin-block: 20px 8px; font-size: var(--fs-14); font-weight: 600; }
  .helper { margin-block: 0 14px; color: var(--muted); font-size: var(--fs-13); line-height: 1.5; }
  .type-sample {
    display: grid;
    gap: 4px;
    padding: 14px 18px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
    font-family: var(--writing-font);
    font-size: var(--writing-size);
    line-height: var(--writing-leading);
    overflow-wrap: anywhere;
  }
  .plugin-card {
    min-inline-size: 0;
    padding: 16px;
    background: var(--paper);
    border-radius: var(--r-card);
    box-shadow: var(--raise-1);
  }
  .plugin-choice {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px 16px;
    margin-block-end: 14px;
    font-size: var(--fs-13);
  }
  .plugin-choice :global(select) { max-inline-size: 100%; min-inline-size: 0; background-color: var(--paper); }
  .compact { flex-direction: column; }
  .compact nav { inline-size: auto; min-inline-size: 0; padding: 6px; overflow: hidden; border-inline-end: 0; border-block-end: 1px solid var(--line); }
  .compact .nav-list { flex-direction: row; gap: 2px; min-inline-size: 0; padding: 0; overflow-x: auto; overscroll-behavior-inline: contain; scrollbar-width: none; }
  .compact :global(.nav-row) { position: relative; flex: 1 0 30px; justify-content: center; padding-inline: 6px; }
  .compact .nav-label { display: none; }
  .compact .pill { position: absolute; inset-block-start: 0; inset-inline-end: 0; padding-inline: 3px; font-size: var(--fs-10); }
  .compact .app-version { display: none; }
  .compact .settings-pane { padding-inline: 16px; }
  .compact .inner { padding-block: 12px 32px; }
</style>
