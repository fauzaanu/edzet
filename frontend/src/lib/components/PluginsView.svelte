<script lang="ts">
  import { Button, IconButton, Input, SegmentedControl, Select, Switch, Textarea } from '../ui'
  import {
    ArrowLeft, Settings, BookOpen, Eye, EyeOff, FolderPlus, Globe, Icon, PenLine, Pin, Play, Puzzle, RefreshCw, Search, ShieldAlert, ShieldCheck, Sparkles, Trash2, Wrench, X,
    type LucideIconNode,
  } from '@lucide/svelte'
  import { onDestroy, onMount, tick, untrack, type Snippet } from 'svelte'
  import { focusUnlessInChat } from '../ai/chatFocus'
  import { errorMessage } from '../api/errors'
  import {
    inspectPlugin, pinPluginRef, pluginService, previewPluginUpdate, readPluginFile, revealPluginSecret, setVaultPluginEnabled, SourceKind,
    writePluginFile,
    type PluginDetail, type PluginInfo, type SettingField, type UpdatePreview,
  } from '../api/plugins'
  import { t } from '../i18n.svelte'
  import { hooks, hookState } from '../plugins/core.svelte'
  import { DATABASE_RUNTIME_TRUST } from '../plugins/permissions'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins, type ToolTestResult } from '../plugins/runtime.svelte'
  import { BROWSER_PLUGIN } from '../browser/feature.svelte'
  import { RECORDER_PLUGIN } from '../recorder/feature.svelte'
  import { layout } from '../stores/layout.svelte'
  import { studio } from '../stores/workspace.svelte'
  import Modal from './Modal.svelte'
  import PluginSettingsHost, { secretSaved, type SettingControl } from './PluginSettingsHost.svelte'
  import PluginTrustModal, { type TrustAction } from './PluginTrustModal.svelte'

  type Tab = 'all' | 'installed' | 'starters' | 'tools'
  let { onclose, onbuild }: { onclose: () => void; onbuild: () => void } = $props()

  // Page-local chrome copy (English-only UI). Shared strings stay in i18n.svelte.ts.
  const copy = {
    tabStarters: 'Bundled',
    tabTools: 'Tools',
    installGitHub: 'Install GitHub',
    installHeading: 'Install from GitHub',
    addFolder: 'Add Folder',
    reloadAll: 'Reload every plugin in Edzet and the webview',
    cancel: 'Cancel',
    optional: 'Optional',
    refPlaceholder: 'main',
    inviteTitle: 'Build a custom plugin',
    inviteHint: 'Describe what you need. Chat writes, installs and loads it live.',
    colTool: 'Tool',
    colPlugin: 'Plugin',
    colInputs: 'Inputs',
    colDescription: 'Description',
    stylesheet: 'Stylesheet',
    stylesheetTitle: 'Adds reading and publication styles',
  }

  const bundled = (plugin: PluginInfo) => plugin.source === SourceKind.SourceBundled
  let tab = $state<Tab>('all')
  let query = $state('')
  let repo = $state('')
  let ref = $state('')
  /** The action in progress: 'install', 'local', 'reload' or a plugin id. */
  let busy = $state('')
  let error = $state('')
  /** The action that produced `error`, so install failures stay inside the GitHub popover. */
  let failed = $state('')
  /** The plugin whose Remove button is waiting for a second click. */
  let confirming = $state('')
  let confirmTimer: ReturnType<typeof setTimeout>
  let installOpen = $state(false)
  let view: HTMLElement
  let heading: HTMLHeadingElement
  let installTrigger = $state<HTMLButtonElement>()
  let installForm = $state<HTMLDivElement>()
  let repoInput = $state<HTMLInputElement>()
  const titleId = $props.id()

  const sourceLabels = {
    [SourceKind.SourceBundled]: 'pluginSourceBundled',
    [SourceKind.SourceCustom]: 'pluginSourceCustom',
    [SourceKind.SourceGitHub]: 'pluginSourceGitHub',
    [SourceKind.SourceLocal]: 'pluginSourceLocal',
    [SourceKind.$zero]: 'pluginSourceLocal',
  } as const

  // Lucide 1.x ships no brand marks, so the GitHub glyph is drawn in Lucide's stroke style.
  const githubMark: LucideIconNode[] = [
    ['path', { d: 'M15 22v-4a4.8 4.8 0 0 0-1-3.5c3 0 6-2 6-5.5.08-1.25-.27-2.48-1-3.5.28-1.15.28-2.35 0-3.5 0 0-1 0-3 1.5-2.64-.5-5.36-.5-8 0C6 2 5 2 5 2c-.3 1.15-.3 2.35 0 3.5A5.403 5.403 0 0 0 4 9c0 3.5 3 5.5 6 5.5-.39.49-.68 1.05-.85 1.65-.17.6-.22 1.23-.15 1.85v4' }],
    ['path', { d: 'M9 18c-4.51 2-5-2-7-2' }],
  ]
  const glyphOf = (plugin: PluginInfo) => resolvePluginIcon(plugin.icon, plugin.source === SourceKind.SourceCustom ? 'Sparkles' : 'Puzzle')

  /** Permissions that reach beyond reading: shown first and marked. */
  const sensitive: Record<string, string> = {
    ...DATABASE_RUNTIME_TRUST,
    network: 'Can reach the internet',
    'workspace:write': 'Can create, change and delete documents',
    'editor:write': 'Can change the open document',
    'voice:provider': 'Can receive microphone audio while you dictate with it',
  }
  const permissionsOf = (plugin: PluginInfo) => [...(plugin.permissions ?? [])]
    .sort((a, b) => Number(b in sensitive) - Number(a in sensitive) || a.localeCompare(b))

  /** Keep each plugin’s tile color stable across theme changes. */
  const tileColors = ['var(--accent)', 'var(--muted)', 'var(--warning)', 'var(--success)', 'var(--ai-teal)']
  function tileColor(id: string) {
    let hash = 2166136261
    for (let index = 0; index < id.length; index++) hash = Math.imul(hash ^ id.charCodeAt(index), 16777619)
    return tileColors[(hash >>> 0) % tileColors.length]
  }

  const needle = $derived(query.trim().toLowerCase())
  const matches = (...fields: string[]) => !needle || fields.some(field => field.toLowerCase().includes(needle))
  const installed = $derived(plugins.list.filter(plugin => !bundled(plugin)))
  const starters = $derived(plugins.list.filter(bundled))
  const shown = $derived((tab === 'all' ? plugins.list : tab === 'starters' ? starters : installed)
    .filter(plugin => matches(plugin.name, plugin.id, plugin.description, plugin.author)))
  const tools = $derived(plugins.aiTools.filter(tool => matches(tool.name, tool.description, tool.pluginId, pluginName(tool.pluginId))))
  const tabs = $derived([
    { id: 'all', label: 'All ' + plugins.list.length, title: 'All plugins' },
    { id: 'installed', label: t('pluginTabInstalled') + ' ' + installed.length, title: t('pluginNoneHint') },
    { id: 'starters', label: copy.tabStarters + ' ' + starters.length, title: t('pluginStartersHint') },
    { id: 'tools', label: copy.tabTools + ' ' + plugins.aiTools.length, title: t('pluginToolsHint') },
  ] as const)
  const inviting = $derived(tab === 'installed' && !needle && installed.length <= 2)
  const reloadable = $derived(plugins.list.some(plugin => plugin.enabled) || !!studio.folder)

  onMount(() => {
    void plugins.sync()
    focusUnlessInChat(heading, { preventScroll: true })
    return () => {
      // Hand focus back to the masthead if it would otherwise be lost with this view.
      if (view.contains(document.activeElement)) queueMicrotask(() => document.getElementById('plugins-toggle')?.focus())
    }
  })
  onDestroy(() => clearTimeout(confirmTimer))

  async function run(key: string, action: () => Promise<unknown>) {
    if (busy) return false
    busy = key
    error = failed = ''
    confirming = ''
    let ok = true
    try {
      await action()
    } catch (cause) {
      ok = false
      error = errorMessage(cause)
      failed = key
    } finally {
      // The registry is the source of truth, including after a failed action.
      try {
        await plugins.sync()
      } finally {
        busy = ''
      }
    }
    return ok
  }

  async function openInstall() {
    if (installOpen) return closeInstall()
    installOpen = true
    if (failed === 'install') error = failed = ''
    await tick()
    repoInput?.focus()
  }

  function closeInstall(restoreFocus = true) {
    installOpen = false
    if (failed === 'install') error = failed = ''
    if (restoreFocus) installTrigger?.focus()
  }

  // ---- Consent before third-party code is installed, added or enabled ----

  interface TrustRequest {
    action: TrustAction
    name?: string
    source?: string
    permissions?: string[]
    /** Shown as "Review its files" when the plugin is already on disk. */
    review?: () => void
    proceed: () => void
    /** Puts back a control that already shows the choice the user backed out of. */
    cancel?: () => void
  }
  let trust = $state<TrustRequest | null>(null)
  const trustedKey = 'edzet:trusted-plugins'

  /** A plugin the user already agreed to, with the same permissions as then. */
  const trustMark = (plugin: PluginInfo) => plugin.id + '|' + [...(plugin.permissions ?? [])].sort().join(',')

  function trustedMarks(): string[] {
    try {
      const saved: unknown = JSON.parse(localStorage.getItem(trustedKey) ?? '[]')
      return Array.isArray(saved) ? saved.filter(item => typeof item === 'string') : []
    } catch {
      return []
    }
  }

  function rememberTrust(plugin: PluginInfo) {
    try {
      const marks = trustedMarks().filter(mark => !mark.startsWith(plugin.id + '|'))
      localStorage.setItem(trustedKey, JSON.stringify([...marks, trustMark(plugin)].slice(-200)))
    } catch { /* The warning shows again next time. */ }
  }

  /**
   * Enabling a third-party plugin asks first, unless the user already agreed
   * to this plugin with these permissions. A plugin awaiting review always asks.
   */
  function enableWithConsent(plugin: PluginInfo, enable: () => void, review?: () => void) {
    if (bundled(plugin) || (!plugin.pendingReview && trustedMarks().includes(trustMark(plugin)))) return enable()
    trust = { action: 'enable', name: plugin.name, source: origin(plugin) || plugin.id, permissions: permissionsOf(plugin), review,
      proceed: () => { rememberTrust(plugin); enable() } }
  }

  function confirmTrust() {
    const request = trust
    trust = null
    request?.proceed()
  }

  function cancelTrust() {
    const request = trust
    trust = null
    request?.cancel?.()
  }

  function install(event: SubmitEvent) {
    event.preventDefault()
    const from = repo.trim()
    if (!from) return
    const at = ref.trim()
    trust = { action: 'install', source: at ? from + ' @ ' + at : from, proceed: () => void (async () => {
      const ok = await run('install', async () => {
        await pluginService.InstallPluginFromGitHub(from, at)
        repo = ref = ''
        tab = 'installed'
      })
      if (ok) closeInstall()
    })() }
  }

  function popoverKey(event: KeyboardEvent) {
    if (trust) return
    if (event.key === 'Escape' && !event.isComposing) {
      // Escape closes only the popover, never the whole view.
      event.preventDefault()
      event.stopPropagation()
      closeInstall()
      return
    }
    if (event.key !== 'Tab' || !installForm) return
    // Keep keyboard focus inside the popover while it is open.
    const focusable = [...installForm.querySelectorAll<HTMLElement>('input, button')].filter(node => !(node as HTMLButtonElement).disabled)
    if (!focusable.length) return
    const first = focusable[0]
    const last = focusable[focusable.length - 1]
    if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus() }
    else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
  }

  $effect(() => {
    if (!installOpen) return
    const outside = (event: PointerEvent) => {
      if (trust) return
      const path = event.composedPath()
      if ((installForm && path.includes(installForm)) || (installTrigger && path.includes(installTrigger))) return
      closeInstall(false)
    }
    document.addEventListener('pointerdown', outside, true)
    return () => {
      document.removeEventListener('pointerdown', outside, true)
    }
  })

  function addLocal() {
    trust = { action: 'add', proceed: () => void run('local', async () => {
      if (await pluginService.AddLocalPlugin('')) tab = 'installed'
    }) }
  }

  function remove(plugin: PluginInfo) {
    if (confirming !== plugin.id) {
      // Removing deletes an AI-built or GitHub plugin's files, so ask twice.
      confirming = plugin.id
      clearTimeout(confirmTimer)
      confirmTimer = setTimeout(() => { confirming = '' }, 4000)
      return
    }
    void run(plugin.id, () => pluginService.RemovePlugin(plugin.id))
  }

  function problemOf(plugin: PluginInfo) {
    return plugin.error || (plugin.enabled ? plugins.status[plugin.id]?.error ?? '' : '')
  }

  function stateOf(plugin: PluginInfo): { label: string; tone: 'off' | 'on' | 'failed' | 'loading' } {
    if (!plugin.enabled) return { label: t('pluginDisabled'), tone: 'off' }
    const state = plugins.status[plugin.id]?.state
    if (state === 'failed' || plugin.error) return { label: t('pluginFailed'), tone: 'failed' }
    return state === 'loading' ? { label: t('pluginLoading'), tone: 'loading' } : { label: t('pluginEnabled'), tone: 'on' }
  }

  /** What a plugin adds, as human-readable chips. Names of the entries go in the chip tooltip. */
  function capabilities(plugin: PluginInfo, loaded: boolean) {
    void hookState.revision
    const id = plugin.id
    const own = <T extends { pluginId: string }>(entries: T[]) => entries.filter(entry => entry.pluginId === id)
    const chip = (names: string[], one: string, many: string) =>
      names.length ? [{ label: names.length + ' ' + (names.length === 1 ? one : many), title: names.join(', ') }] : []
    const runtime = loaded ? [
      ...chip(own(plugins.slashCommands).map(command => '/' + command.token), 'command', 'commands'),
      ...chip(own(plugins.aiTools).map(tool => tool.name), 'AI tool', 'AI tools'),
      ...chip(own(plugins.voiceProviders).map(provider => provider.name), 'voice provider', 'voice providers'),
      ...chip(own(plugins.panels).map(panel => panel.title || panel.dockId), 'panel', 'panels'),
      ...chip(own(plugins.activityIndicators).map(item => item.label || item.id), 'activity indicator', 'activity indicators'),
      ...chip(own(plugins.mastheadButtons).map(button => button.label), 'button', 'buttons'),
      ...chip(own(plugins.selectionActions).map(action => action.label), 'selection action', 'selection actions'),
      ...chip(own(plugins.exportFormats).map(format => format.label), 'export format', 'export formats'),
      ...chip(Array.from({ length: hooks.countForPlugin(id) }, () => ''), 'hook', 'hooks').map(item => ({ ...item, title: 'Editor and export hooks' })),
    ] : []
    const styles = plugin.styles?.length ? [{ label: copy.stylesheet, title: copy.stylesheetTitle }] : []
    return [...runtime, ...styles]
  }

  function origin(plugin: PluginInfo) {
    if (plugin.source === SourceKind.SourceGitHub) {
      return plugin.repo + (plugin.ref ? ' @ ' + plugin.ref : '') + (plugin.commit ? ' · ' + plugin.commit.slice(0, 7) : '')
    }
    if (plugin.source === SourceKind.SourceLocal) return plugin.path
    return plugin.source === SourceKind.SourceBundled ? t('pluginSourceBundledTitle')
      : plugin.source === SourceKind.SourceCustom ? t('pluginSourceCustomTitle') : ''
  }

  function parameters(schema: Record<string, unknown> | null) {
    const properties = schema?.properties
    const required = Array.isArray(schema?.required) ? schema.required as unknown[] : []
    if (properties === null || typeof properties !== 'object') return []
    return Object.entries(properties as Record<string, { type?: unknown; description?: unknown }>).map(([name, spec]) => ({
      name,
      required: required.includes(name),
      title: [typeof spec?.type === 'string' ? spec.type : '', typeof spec?.description === 'string' ? spec.description : '']
        .filter(Boolean).join(' · ') || name,
    }))
  }

  function pluginName(id: string) {
    return plugins.list.find(plugin => plugin.id === id)?.name ?? id
  }

  // ---- Themes, reload and review ----

  const themePacks = $derived(plugins.list.filter(plugin => plugin.kind === 'theme'))
  const enabledThemes = $derived(plugins.themes())

  function fullReload() {
    void run('reload', () => plugins.fullReload())
  }

  function toggle(plugin: PluginInfo) {
    // Plugins awaiting review open the inspector so permissions and files are seen first.
    if (!plugin.enabled && plugin.pendingReview) return openInspector(plugin, 'files')
    if (plugin.enabled) return void run(plugin.id, () => pluginService.SetPluginEnabled(plugin.id, false))
    enableWithConsent(plugin, () => void run(plugin.id, () => pluginService.SetPluginEnabled(plugin.id, true)),
      () => { trust = null; void openInspector(plugin, 'files') })
  }

  // ---- Inspector ----

  type InspectTab = 'overview' | 'settings' | 'files' | 'logs'
  let inspectingId = $state('')
  let inspectTab = $state<InspectTab>('overview')
  let inspectError = $state('')
  let detail = $state<PluginDetail | null>(null)
  let filePath = $state('')
  let fileText = $state('')
  let fileOriginal = $state('')
  let fileLoading = $state(false)
  /** Whether the plugin has saved settings, which earn it a Settings tab even without a schema. */
  let storedSettings = $state(false)
  let pinDraft = $state('')
  const inspecting = $derived(plugins.list.find(plugin => plugin.id === inspectingId) ?? null)
  const inventory = $derived.by(() => {
    void hookState.revision
    return inspecting ? plugins.inspect(inspecting.id) : null
  })
  const editable = $derived(!!detail?.editable && !!inspecting &&
    (inspecting.source === SourceKind.SourceCustom || inspecting.source === SourceKind.SourceLocal) && !inspecting.vaultScope)
  let settingsHost = $state<ReturnType<typeof PluginSettingsHost>>()
  let backButton = $state<HTMLButtonElement>()
  let returnFocus: HTMLElement | null
  function hasSettings(plugin: PluginInfo) {
    return plugin.settingsSchema?.length || plugins.settingsTabs.some(tab => tab.pluginId === plugin.id)
      || plugin.id === BROWSER_PLUGIN || plugin.id === RECORDER_PLUGIN
  }

  // The host consumes the request once the requested plugin and custom tab are mounted.
  $effect(() => {
    const request = plugins.settingsRequest
    if (!request) return
    const plugin = plugins.list.find(item => item.id === request.pluginId)
    if (plugin) untrack(() => {
      if (inspectingId !== plugin.id || inspectTab !== 'settings') void openInspector(plugin, 'settings')
    })
  })

  const inspectTabs = $derived([
    { id: 'overview', label: 'Overview' },
    ...(storedSettings || inspectTab === 'settings' || (inspecting && hasSettings(inspecting))
      ? [{ id: 'settings', label: 'Settings' }] : []),
    { id: 'files', label: 'Files' },
    { id: 'logs', label: inspecting && plugins.logs[inspecting.id]?.length ? 'Logs ' + plugins.logs[inspecting.id].length : 'Logs' },
  ] as { id: InspectTab; label: string }[])

  function selectInspectorTab(next: InspectTab) {
    inspectTab = next
    if (next === 'files' && !filePath && detail?.files?.length) {
      void openFile((detail.files.find(file => file.path === 'edzet-plugin.json') ?? detail.files[0]).path)
    }
  }

  async function openInspector(plugin: PluginInfo, tab: InspectTab = 'overview') {
    if (document.activeElement instanceof HTMLElement && document.activeElement.closest('.row')) returnFocus = document.activeElement
    if (installOpen) closeInstall(false)
    inspectingId = plugin.id
    inspectTab = tab
    inspectError = ''
    detail = null
    fileLoading = false
    filePath = fileText = fileOriginal = ''
    storedSettings = false
    forgetSecrets()
    pinDraft = plugin.pinnedRef ?? ''
    void tick().then(() => {
      if (backButton) backButton.closest('.plugin-detail')?.scrollTo(0, 0)
      focusUnlessInChat(backButton, { preventScroll: true })
    })
    if (!hasSettings(plugin)) void loadSettings()
    try {
      const result = await inspectPlugin(plugin.id)
      if (inspectingId !== plugin.id) return
      detail = result
      const first = detail.files?.find(file => file.path === 'edzet-plugin.json') ?? detail.files?.[0]
      if (first && inspectTab === 'files') await openFile(first.path)
    } catch (cause) {
      if (inspectingId === plugin.id) inspectError = errorMessage(cause)
    }
  }

  function closeInspector() {
    inspectingId = ''
    const target = returnFocus
    returnFocus = null
    void tick().then(() => (target?.isConnected ? target : heading).focus({ preventScroll: true }))
    detail = null
    forgetSecrets()
  }

  async function openFile(path: string) {
    const id = inspectingId
    if (!id) return
    filePath = path
    fileLoading = true
    inspectError = ''
    try {
      const text = await readPluginFile(id, path)
      if (id === inspectingId && path === filePath) fileText = fileOriginal = text
    } catch (cause) {
      if (id !== inspectingId || path !== filePath) return
      fileText = fileOriginal = ''
      inspectError = errorMessage(cause)
    } finally {
      if (id === inspectingId && path === filePath) fileLoading = false
    }
  }

  async function saveFile() {
    const id = inspectingId
    if (!id || !filePath) return
    const ok = await run(id, async () => {
      await writePluginFile(id, filePath, fileText)
      await plugins.fullReload(id)
    })
    if (ok) fileOriginal = fileText
  }

  function confirmEnable() {
    const plugin = inspecting
    if (!plugin) return
    const id = plugin.id
    enableWithConsent(plugin, () => void (async () => {
      if (await run(id, () => pluginService.SetPluginEnabled(id, true)) && inspectingId === id) inspectTab = 'overview'
    })())
  }

  // ---- Secret settings: kept in the system's secure storage, never shown unless asked ----

  /** What is typed or revealed in each secret field, by setting key. */
  let secretText = $state<Record<string, string>>({})
  /** The value a reveal fetched, so hiding it again does not save it. */
  let secretRevealed = $state<Record<string, string>>({})
  let secretVisible = $state<Record<string, boolean>>({})
  function forgetSecrets() {
    secretText = {}
    secretRevealed = {}
    secretVisible = {}
  }

  async function toggleSecret(field: SettingField, saved: boolean) {
    const id = inspectingId
    const key = field.key
    if (secretVisible[key]) {
      if (secretText[key] === secretRevealed[key]) secretText[key] = ''
      delete secretRevealed[key]
      secretVisible[key] = false
      return
    }
    if (saved && !secretText[key]) {
      try {
        const value = await revealPluginSecret(id, key)
        if (id !== inspectingId) return
        secretText[key] = secretRevealed[key] = value
      } catch (cause) {
        inspectError = errorMessage(cause)
        return
      }
    }
    secretVisible[key] = true
  }

  async function saveSecret(item: SettingControl) {
    const key = item.field.key
    const value = secretText[key] ?? ''
    if (!value || value === secretRevealed[key]) return
    if (await item.save(value)) forgetSecret(key)
  }

  function forgetSecret(key: string) {
    delete secretText[key]
    delete secretRevealed[key]
    secretVisible[key] = false
  }

  async function clearSecret(item: SettingControl) {
    if (await item.save(null)) forgetSecret(item.field.key)
  }

  async function loadSettings() {
    const id = inspectingId
    if (!id) return
    try {
      const values = await plugins.getSettings(id)
      if (id === inspectingId) storedSettings = Object.keys(values).length > 0
    } catch (cause) {
      if (id === inspectingId) inspectError = errorMessage(cause)
    }
  }

  function vaultChoice(plugin: PluginInfo) {
    return plugin.vaultOverride === true ? 'on' : plugin.vaultOverride === false ? 'off' : 'inherit'
  }

  function setVaultChoice(plugin: PluginInfo, choice: string, select?: HTMLSelectElement) {
    const apply = () => void run(plugin.id, () => setVaultPluginEnabled(plugin.id, choice === 'inherit' ? null : choice === 'on'))
    if (choice !== 'on') return apply()
    // Turning it on for this vault is enabling it, so it asks like the switch does.
    enableWithConsent(plugin, apply)
    if (trust && select) trust.cancel = () => { select.value = vaultChoice(plugin) }
  }

  function pin(plugin: PluginInfo, ref: string) {
    void run(plugin.id, () => pinPluginRef(plugin.id, ref.trim()))
  }

  function inventoryRows() {
    const info = inventory
    if (!info) return []
    const names = <T,>(items: T[], name: (item: T) => string) => items.map(name)
    return [
      { label: 'Hooks', items: info.hooks.map(hook => hook.name + ' (' + hook.kind + ')') },
      { label: 'Commands', items: names(info.commands, item => item.name) },
      { label: 'Slash commands', items: names(info.slashCommands, item => '/' + item.token) },
      { label: 'Panels', items: names(info.panels, item => item.title || item.dockId) },
      { label: 'Document views', items: names(info.documentViews, item => item.label) },
      { label: 'Status items', items: names(info.statusItems, item => item.key.split(':').at(-1) ?? item.key) },
      { label: 'Activity indicators', items: names(info.activityIndicators, item => item.label || item.id) },
      { label: 'Inline actions', items: names(info.inlineActions, item => item.label) },
      { label: 'Menu items', items: names(info.contextMenuItems, item => item.label) },
      { label: 'Block renderers', items: names(info.blockRenderers, item => item.language) },
      { label: 'Importers', items: names(info.importers, item => item.label) },
      { label: 'Publishers', items: names(info.publishers, item => item.label) },
      { label: 'AI tools', items: names(info.tools, item => item.name) },
      { label: 'Voice providers', items: names(info.voiceProviders, item => item.name + (item.local ? ' (Offline)' : '')) },
      { label: 'Masthead buttons', items: names(info.mastheadButtons, item => item.label) },
      { label: 'Export formats', items: names(info.exportFormats, item => item.label) },
    ].filter(row => row.items.length)
  }

  const formatTime = (time: number) => new Date(time).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })

  // ---- Safe GitHub update ----

  let preview = $state<{ plugin: PluginInfo; data: UpdatePreview } | null>(null)

  function update(plugin: PluginInfo) {
    if (plugin.source !== SourceKind.SourceGitHub) {
      void run(plugin.id, () => pluginService.UpdatePlugin(plugin.id))
      return
    }
    void run(plugin.id, async () => { preview = { plugin, data: await previewPluginUpdate(plugin.id) } })
  }

  async function applyUpdate() {
    const target = preview
    if (!target) return
    if (await run(target.plugin.id, () => pluginService.UpdatePlugin(target.plugin.id))) preview = null
  }

  const short = (commit: string) => (commit || '').slice(0, 7)

  // ---- Tool and command runner ----

  let runnerTarget = $state('')
  let runnerInput = $state('{}')
  let runnerResult = $state<ToolTestResult | null>(null)
  let runnerBusy = $state(false)
  const runnerTool = $derived(plugins.aiTools.find(tool => 'tool:' + tool.key === runnerTarget) ?? null)
  const runnerCommand = $derived(plugins.commands.find(command => 'cmd:' + command.key === runnerTarget) ?? null)

  function skeleton(schema: Record<string, unknown> | null | undefined): unknown {
    if (!schema || typeof schema !== 'object') return {}
    if ('default' in schema) return schema.default
    if (Array.isArray(schema.enum) && schema.enum.length) return schema.enum[0]
    switch (schema.type) {
      case 'string': return ''
      case 'number': case 'integer': return 0
      case 'boolean': return false
      case 'array': return []
      case 'object': default: {
        const properties = schema.properties
        if (!properties || typeof properties !== 'object') return {}
        return Object.fromEntries(Object.entries(properties as Record<string, Record<string, unknown>>)
          .map(([name, spec]) => [name, skeleton(spec)]))
      }
    }
  }

  function chooseRunner(value: string) {
    runnerTarget = value
    runnerResult = null
    const tool = plugins.aiTools.find(item => 'tool:' + item.key === value)
    runnerInput = tool ? JSON.stringify(skeleton(tool.inputSchema as Record<string, unknown> | null) ?? {}, null, 2) : '{}'
  }

  async function runTarget() {
    if (runnerBusy) return
    runnerResult = null
    if (runnerCommand) {
      const started = performance.now()
      const ok = plugins.runCommand(runnerCommand.key)
      runnerResult = { ok, output: ok ? 'Command ran. Check the plugin log for any errors.' : '', error: ok ? '' : 'This command is not available.',
        durationMs: Math.round(performance.now() - started) }
      return
    }
    if (!runnerTool) return
    let args: unknown
    try {
      args = JSON.parse(runnerInput || '{}')
      if (!args || typeof args !== 'object' || Array.isArray(args)) throw new Error('Input must be a JSON object.')
    } catch (cause) {
      runnerResult = { ok: false, output: '', error: 'Invalid JSON: ' + errorMessage(cause), durationMs: 0 }
      return
    }
    runnerBusy = true
    try {
      runnerResult = await plugins.testTool(runnerTool.pluginId, runnerTool.name, args as Record<string, unknown>)
    } finally {
      runnerBusy = false
    }
  }

  function keydown(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing) return
    if (inspecting) {
      event.preventDefault()
      if (!settingsHost?.dismiss()) closeInspector()
      return
    }
    // Escape clears a filled search field first.
    if (event.target instanceof HTMLInputElement && event.target.type === 'search' && event.target.value) return
    event.preventDefault()
    leave()
  }

  function leave() {
    // The view's DOM is gone before its teardown runs, so return focus to the masthead toggle here.
    const restore = view.contains(document.activeElement)
    onclose()
    if (restore) queueMicrotask(() => document.getElementById('plugins-toggle')?.focus())
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="plugins-view" class:comfortable={layout.comfortable} aria-labelledby={titleId} bind:this={view} onkeydown={keydown}>
  <header class="studio-header">
    <h1 id={titleId} tabindex="-1" bind:this={heading}>{t('plugins')}</h1>
    <IconButton label="Close Plugins" onclick={leave}><X size={16} /></IconButton>
  </header>
  <div class="plugin-layout" class:inspecting={!!inspecting}>
    {@render pluginList()}
    {#if inspecting}{@render pluginInspector(inspecting)}{/if}
  </div>
</section>

{#snippet pluginList()}
  <div class="page">
    <div class="head">
      <p>Manage plugins and tools.</p>
      <div class="actions">
        <Button variant="primary" title={t('pluginBuildTitle')} aria-label={t('pluginBuild')} onclick={onbuild}>
          <Sparkles size={15} strokeWidth={1.75} /><span class="build-label">{t('pluginBuild')}</span>
        </Button>
        <div class="anchor">
          <Button bind:ref={installTrigger} title={copy.installHeading} aria-label={copy.installGitHub}
            aria-haspopup="dialog" aria-expanded={installOpen} aria-controls={titleId + '-install'} onclick={openInstall}>
            <span class="glyph" aria-hidden="true"><Icon iconNode={githubMark} size={15} strokeWidth={1.75} /></span><span class="action-label">{copy.installGitHub}</span>
          </Button>
          {#if installOpen}
            <div id={titleId + '-install'} class="install" role="dialog" tabindex="-1" aria-labelledby={titleId + '-install-title'}
              bind:this={installForm} onkeydown={popoverKey}>
              <form onsubmit={install}>
                <h2 id={titleId + '-install-title'}>{copy.installHeading}</h2>
                <label class="field">
                  <span>{t('pluginRepo')}</span>
                  <Input bind:ref={repoInput} bind:value={repo} dir="ltr" spellcheck="false" autocomplete="off" autocapitalize="off"
                    maxlength={200} placeholder={t('pluginRepoPlaceholder')} disabled={!!busy} />
                </label>
                <label class="field">
                  <span>{t('pluginRef')}<em>{copy.optional}</em></span>
                  <Input bind:value={ref} dir="ltr" spellcheck="false" autocomplete="off" autocapitalize="off" maxlength={200}
                    placeholder={copy.refPlaceholder} disabled={!!busy} />
                </label>
                {#if error && failed === 'install'}<p class="alert" role="alert" dir="auto">{error}</p>{/if}
                <div class="install-foot">
                  <Button variant="ghost" onclick={() => closeInstall()}>{copy.cancel}</Button>
                  <Button variant="primary" type="submit" title={t('pluginInstallTitle')} disabled={!!busy || !repo.trim()}>
                    {t(busy === 'install' ? 'pluginInstalling' : 'pluginInstall')}
                  </Button>
                </div>
              </form>
            </div>
          {/if}
        </div>
        <Button title={t('pluginAddLocalTitle')} aria-label={copy.addFolder} disabled={!!busy} onclick={addLocal}>
          <FolderPlus size={15} strokeWidth={1.75} /><span class="action-label">{copy.addFolder}</span>
        </Button>
        {#if themePacks.length}
          <label class="theme-pick" title="Theme pack that styles Edzet">
            <span>Theme</span>
            <Select aria-label="Theme" value={plugins.activeThemeId ?? ''} disabled={!enabledThemes.length}
              onchange={event => plugins.setActiveTheme(event.currentTarget.value || null)}>
              <option value="">None</option>
              {#each enabledThemes as theme (theme.id)}<option value={theme.id}>{theme.theme?.label || theme.name}</option>{/each}
            </Select>
          </label>
        {/if}
        <IconButton class={['reload', { spinning: busy === 'reload' }]} label={copy.reloadAll}
          disabled={!!busy || !reloadable} onclick={fullReload}>
          <RefreshCw size={16} strokeWidth={1.75} />
        </IconButton>
      </div>
    </div>

    <div class="bar">
      <SegmentedControl label={t('pluginTabs')} options={tabs} value={tab} onchange={next => { tab = next }} />
      <label class="search">
        <Search size={14} strokeWidth={1.75} aria-hidden="true" />
        <Input type="search" bind:value={query} dir="auto" spellcheck="false" autocomplete="off"
          aria-label={t('pluginSearch')} placeholder={t('pluginSearch')} />
      </label>
    </div>

    <p class="trust"><ShieldAlert size={14} strokeWidth={1.75} aria-hidden="true" />Plugins run code and can access your documents. Enable only plugins you trust, including AI-built ones.</p>

    {#if (error && !(installOpen && failed === 'install')) || plugins.listError}
      <p class="alert" role="alert" dir="auto">{error && !(installOpen && failed === 'install') ? error : plugins.listError}</p>
    {/if}

    <div id={titleId + '-panel'} class="panel" role="region" aria-label={tabs.find(item => item.id === tab)?.label}>
      {#if tab === 'tools'}
        <div class="runner">
          <div class="runner-row">
            <Select aria-label="Tool or command to run" value={runnerTarget} onchange={event => chooseRunner(event.currentTarget.value)}>
              <option value="">Choose a tool or command</option>
              {#if plugins.aiTools.length}
                <optgroup label="AI tools">
                  {#each plugins.aiTools as tool (tool.key)}<option value={'tool:' + tool.key}>{tool.name} · {pluginName(tool.pluginId)}</option>{/each}
                </optgroup>
              {/if}
              {#if plugins.commands.length}
                <optgroup label="Commands">
                  {#each plugins.commands as command (command.key)}<option value={'cmd:' + command.key}>{command.name} · {pluginName(command.pluginId)}</option>{/each}
                </optgroup>
              {/if}
            </Select>
            <Button variant="primary" disabled={!runnerTool && !runnerCommand || runnerBusy} onclick={() => void runTarget()}
              title={runnerCommand ? 'Run this command now' : 'Run this tool with the input below'}>
              <Play size={14} strokeWidth={1.75} />{runnerCommand ? 'Run Command' : 'Run Tool'}
            </Button>
          </div>
          {#if runnerTool}
            <Textarea class="code" bind:value={runnerInput} dir="ltr" spellcheck="false" rows={6} aria-label="Input as JSON" />
          {/if}
          {#if runnerResult}
            <div class="result" role="status">
              <p class="result-head">{runnerResult.ok ? 'Done' : 'Failed'}<span>{runnerResult.durationMs} ms</span></p>
              {#if runnerResult.ok}<pre class="code" dir="ltr">{runnerResult.output}</pre>
              {:else}<p class="problem" dir="auto">{runnerResult.error}</p>{/if}
            </div>
          {/if}
        </div>
        {#if tools.length}
          <div class="table-scroll">
            <table class="tools">
              <colgroup><col class="c-tool" /><col class="c-plugin" /><col class="c-inputs" /><col /></colgroup>
              <thead>
                <tr><th scope="col">{copy.colTool}</th><th scope="col">{copy.colPlugin}</th><th scope="col">{copy.colInputs}</th><th scope="col">{copy.colDescription}</th></tr>
              </thead>
              <tbody>
                {#each tools as tool (tool.key)}
                  {@const inputs = parameters(tool.inputSchema)}
                  <tr>
                    <td><code dir="ltr" title={tool.name}>{tool.name}</code></td>
                    <td class="owner"><bdi title={pluginName(tool.pluginId)}>{pluginName(tool.pluginId)}</bdi></td>
                    <td>
                      <span class="inputs" dir="ltr">
                        {#each inputs as input (input.name)}
                          <span class="param" class:optional={!input.required} title={input.title}>{input.name}</span>
                        {:else}<span class="none">{t('pluginToolNoArgs')}</span>{/each}
                      </span>
                    </td>
                    <td class="description" dir="auto" title={tool.description}>{tool.description}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {:else}
          <div class="empty">
            <span class="empty-icon" aria-hidden="true">{#if needle}<Search size={18} strokeWidth={1.75} />{:else}<Wrench size={18} strokeWidth={1.75} />{/if}</span>
            <strong>{t(needle ? 'pluginNoMatch' : 'pluginToolsNone')}</strong>
            {#if !needle}<p>{t('pluginToolsNoneHint')}</p>{/if}
          </div>
        {/if}
      {:else}
        {#if shown.length}
          <ul class="list">
            {#each shown as plugin (plugin.id)}
              {@const state = stateOf(plugin)}
              {@const problem = problemOf(plugin)}
              {@const adds = capabilities(plugin, plugin.enabled && state.tone === 'on')}
              {@const from = origin(plugin)}
              {@const github = plugin.source === SourceKind.SourceGitHub}
              {@const Glyph = glyphOf(plugin)}
              <li class="row" class:current={inspectingId === plugin.id} aria-busy={busy === plugin.id}>
                <span class="tile" style:--tile-color={tileColor(plugin.id)} aria-hidden="true">
                  {#if github && !plugin.icon}<Icon iconNode={githubMark} size={18} strokeWidth={1.75} />{:else}<Glyph size={18} strokeWidth={1.75} />{/if}
                </span>
                <div class="body">
                  <div class="name">
                    <h2><bdi>{plugin.name}</bdi></h2>
                    {#if plugin.version}<span class="version" dir="ltr">{plugin.version}</span>{/if}
                    {#if plugin.pendingReview}<span class="state review">Needs review</span>{/if}
                    {#if plugin.vaultScope}<span class="state">This vault</span>{/if}
                    {#if plugin.pinnedRef}<span class="state" title="Updates stay on this ref"><Pin size={11} strokeWidth={2} aria-hidden="true" />{plugin.pinnedRef}</span>{/if}
                    {#if state.tone !== 'on' && state.tone !== 'off'}
                      <span class="state {state.tone}" role="status">{state.label}</span>
                    {/if}
                  </div>
                  {#if plugin.description}<p class="description" dir="auto" title={plugin.description}>{plugin.description}</p>{/if}
                  <div class="meta">
                    <span class="source" title={from}>
                      {#if plugin.author}<bdi>{plugin.author}</bdi><span class="sep" aria-hidden="true">·</span>{/if}{t(sourceLabels[plugin.source])}
                    </span>
                    {#if plugin.skills?.length}
                      <span class="skills-note" title={'Skills: ' + plugin.skills.join(', ')}>
                        <BookOpen size={12} strokeWidth={2} aria-hidden="true" />
                        {plugin.skills.length === 1 ? 'Skill: ' + plugin.skills[0] : plugin.skills.length + ' skills'}
                      </span>
                    {/if}
                    {#if plugin.permissions?.length}
                      <span class="chips" aria-label="Permissions">
                        {#each permissionsOf(plugin) as permission (permission)}
                          <span class="pill chip perm" class:sensitive={permission in sensitive} title={sensitive[permission] ?? 'Permission: ' + permission}>
                            {#if permission === 'network'}<Globe size={11} strokeWidth={2} aria-hidden="true" />{:else if permission in sensitive}<PenLine size={11} strokeWidth={2} aria-hidden="true" />{/if}{permission}
                          </span>
                        {/each}
                      </span>
                    {/if}
                    {#if adds.length}
                      <span class="chips" aria-label={t('pluginCapabilities')}>
                        {#each adds as item (item.label)}<span class="pill chip" title={item.title}>{item.label}</span>{/each}
                      </span>
                    {/if}
                  </div>
                  {#if problem}<p class="problem" role="alert" dir="auto">{problem}</p>{/if}
                </div>
                <div class="side">
                  {#if plugin.pendingReview && !plugin.enabled}
                    <Button size="sm" disabled={!!busy} title="Read its permissions and files, then enable it"
                      onclick={() => void openInspector(plugin, 'files')}>
                      <ShieldCheck size={13} strokeWidth={1.75} />Review & Enable
                    </Button>
                  {/if}
                  <div class="row-actions">
                    {#if hasSettings(plugin)}
                      <Button variant="ghost" size="sm" aria-label={plugin.name + ' settings'}
                        onclick={() => void openInspector(plugin, 'settings')}>
                        <Settings size={13} strokeWidth={1.75} />Settings
                      </Button>
                    {/if}
                    <Button variant="ghost" size="sm" title="Inspect status, settings, files and logs" onclick={() => void openInspector(plugin)}>
                      <Eye size={13} strokeWidth={1.75} />Inspect
                    </Button>
                  {#if !bundled(plugin)}
                      <Button variant="ghost" size="sm" disabled={!!busy} title={t(github ? 'pluginUpdateTitle' : 'pluginReloadTitle')}
                        onclick={() => update(plugin)}>
                        <RefreshCw size={13} strokeWidth={1.75} />{t(github ? 'pluginUpdate' : 'reload')}
                      </Button>
                      <Button variant="ghost" size="sm" class={['danger', { confirm: confirming === plugin.id }]} disabled={!!busy}
                        title={t(plugin.source === SourceKind.SourceLocal ? 'pluginRemoveLocalTitle' : 'pluginRemoveManagedTitle')}
                        onclick={() => remove(plugin)}>
                        <Trash2 size={13} strokeWidth={1.75} />{t(confirming === plugin.id ? 'pluginRemoveConfirm' : 'pluginRemove')}
                      </Button>
                  {/if}
                  </div>
                  <Switch bind:checked={() => plugin.enabled, () => void toggle(plugin)} disabled={!!busy}
                    label={t(plugin.enabled ? 'pluginDisable' : 'pluginEnable') + ' ' + plugin.name}
                    title={t(plugin.enabled ? 'pluginDisable' : 'pluginEnable')} />
                </div>
              </li>
            {/each}
          </ul>
        {:else if needle && !plugins.listError}
          <div class="empty">
            <span class="empty-icon" aria-hidden="true"><Search size={18} strokeWidth={1.75} /></span>
            <strong>{t('pluginNoMatch')}</strong>
          </div>
        {:else if (tab === 'starters' || tab === 'all') && !plugins.listError}
          <div class="empty">
            <span class="empty-icon" aria-hidden="true"><Puzzle size={18} strokeWidth={1.75} /></span>
            <strong>{t('pluginNone')}</strong>
          </div>
        {/if}
        {#if inviting && !plugins.listError}
          <div class="invite">
            <span class="invite-tile" aria-hidden="true"><Sparkles size={18} strokeWidth={1.75} /></span>
            <div class="invite-body">
              <strong>{installed.length ? copy.inviteTitle : t('pluginNone')}</strong>
              <p>{installed.length ? copy.inviteHint : t('pluginNoneHint')}</p>
            </div>
            <Button title={t('pluginBuildTitle')} onclick={onbuild}>
              <Sparkles size={15} strokeWidth={1.75} />{t('pluginBuild')}
            </Button>
          </div>
        {/if}
      {/if}
    </div>
  </div>
{/snippet}

{#snippet pluginInspector(plugin: PluginInfo)}
  <section class="plugin-detail" aria-label={plugin.name}>
    <Button variant="ghost" size="sm" bind:ref={backButton} onclick={closeInspector}>
      <ArrowLeft size={14} />Back to Plugins
    </Button>
    <h2 dir="auto">{plugin.name}</h2>
    <div class="inspector">
      <SegmentedControl label="Inspector sections" options={inspectTabs} value={inspectTab} onchange={selectInspectorTab} />
      {#if inspectError}<p class="alert" role="alert" dir="auto">{inspectError}</p>{/if}
      {#if error && failed === plugin.id}<p class="alert" role="alert" dir="auto">{error}</p>{/if}

      {#if inspectTab === 'overview'}
        <dl class="facts">
          <dt>Status</dt><dd>{plugin.pendingReview ? 'Needs review' : stateOf(plugin).label}{problemOf(plugin) ? ' · ' + problemOf(plugin) : ''}</dd>
          <dt>Version</dt><dd dir="ltr">{plugin.version || '—'}</dd>
          <dt>API</dt><dd dir="ltr">v{plugin.apiVersion || 1}{plugin.minEdzetVersion ? ' · needs Edzet ' + plugin.minEdzetVersion : ''}</dd>
          <dt>Source</dt><dd dir="ltr">{origin(plugin) || t(sourceLabels[plugin.source])}</dd>
          {#if inventory?.activationMs != null}<dt>Startup</dt><dd>{Math.round(inventory.activationMs)} ms</dd>{/if}
          <dt>Needs</dt><dd dir="ltr">{plugin.dependencies?.length ? plugin.dependencies.join(', ') : 'Nothing else'}</dd>
          <dt>Permissions</dt>
          <dd>
            {#if plugin.permissions?.length}
              <ul class="perm-list">
                {#each permissionsOf(plugin) as permission (permission)}
                  <li class:sensitive={permission in sensitive}><code dir="ltr">{permission}</code>{#if sensitive[permission]}<span>{sensitive[permission]}</span>{/if}</li>
                {/each}
              </ul>
            {:else}None declared{/if}
          </dd>
        </dl>
        {#if plugin.warnings?.length}
          <div class="warnings" role="note">
            <strong>Manifest warnings</strong>
            <ul>{#each plugin.warnings as warning (warning)}<li dir="auto">{warning}</li>{/each}</ul>
          </div>
        {/if}
        {#if studio.folder && plugin.enabled !== undefined}
          <label class="inline-field" title="Turn this plugin on or off for the open vault only">
            <span>In this vault</span>
            <Select value={vaultChoice(plugin)} disabled={!!busy} onchange={event => setVaultChoice(plugin, event.currentTarget.value, event.currentTarget)}>
              <option value="inherit">Follow global</option>
              <option value="on">On</option>
              <option value="off">Off</option>
            </Select>
          </label>
        {/if}
        {#if plugin.source === SourceKind.SourceGitHub}
          <form class="inline-field" onsubmit={event => { event.preventDefault(); pin(plugin, pinDraft) }}>
            <span>Pinned ref</span>
            <Input bind:value={pinDraft} dir="ltr" spellcheck="false" autocomplete="off" placeholder="Not pinned" maxlength={200} aria-label="Ref, tag or commit to pin" />
            <Button size="sm" type="submit" disabled={!!busy} title="Keep updates on this ref, tag or commit">Pin ref</Button>
            {#if plugin.pinnedRef}<Button variant="ghost" size="sm" disabled={!!busy} onclick={() => { pinDraft = ''; pin(plugin, '') }}>Unpin</Button>{/if}
          </form>
        {/if}
        <h3 class="sub">Registered now</h3>
        {#if inventoryRows().length}
          <dl class="facts">
            {#each inventoryRows() as row (row.label)}<dt>{row.label}</dt><dd dir="auto">{row.items.join(', ')}</dd>{/each}
          </dl>
        {:else}
          <p class="quiet">{plugin.enabled ? 'Nothing registered yet.' : 'Enable the plugin to see what it adds.'}</p>
        {/if}

      {:else if inspectTab === 'settings'}
        <!-- The host lays out sections, groups and conditions; a saved secret can be shown only here, in Plugins. -->
        {#snippet settingControl(item: SettingControl, builtin: Snippet<[SettingControl]>)}
          {@const field = item.field}
          {#if field.type === 'secret'}
            {@const saved = secretSaved(item.value)}
            {@const shown = !!secretVisible[field.key]}
            <div class="secret">
              <Input id={item.id} data-private type={shown ? 'text' : 'password'} dir="ltr" autocomplete="off" autocapitalize="off"
                spellcheck="false" value={secretText[field.key] ?? ''}
                placeholder={saved ? 'Saved. Type to replace it' : field.placeholder || 'Not set'}
                oninput={event => { secretText[field.key] = event.currentTarget.value }}
                onchange={() => void saveSecret(item)} />
              <Button variant="ghost" size="sm" aria-pressed={shown} title={shown ? 'Hide the value' : 'Show the value'}
                aria-label={(shown ? 'Hide ' : 'Show ') + (field.label || field.key)}
                disabled={!saved && !secretText[field.key]} onclick={() => void toggleSecret(field, saved)}>
                {#if shown}<EyeOff size={14} strokeWidth={1.75} />{:else}<Eye size={14} strokeWidth={1.75} />{/if}
              </Button>
              {#if saved}
                <Button variant="ghost" size="sm" title="Delete this secret from secure storage" onclick={() => void clearSecret(item)}>Clear</Button>
              {/if}
            </div>
            <p class="quiet">{saved ? 'Saved in your system’s secure storage, not in the settings file.'
              : 'Kept in your system’s secure storage, not in the settings file.'}</p>
          {:else}
            {@render builtin(item)}
          {/if}
        {/snippet}
        {#key plugin.id}
          <PluginSettingsHost {plugin} control={settingControl} bind:this={settingsHost} followRequests onerror={message => { inspectError = message }} />
        {/key}

      {:else if inspectTab === 'files'}
        <div class="files">
          <ul class="file-list ui-row-stack" aria-label="Plugin files">
            {#each detail?.files ?? [] as file (file.path)}
              <li><Button variant="ghost" size="sm" aria-current={file.path === filePath} dir="ltr" title={file.size + ' bytes'}
                onclick={() => void openFile(file.path)}>{file.path}</Button></li>
            {:else}<li class="quiet">{detail ? 'No files' : 'Loading'}</li>{/each}
          </ul>
          <div class="file-body">
            {#if fileLoading}<p class="quiet">Loading</p>
            {:else if filePath && editable}
              <Textarea class="code editor" bind:value={fileText} dir="ltr" spellcheck="false" aria-label={'Edit ' + filePath} />
            {:else if filePath}
              <pre class="code viewer" dir="ltr">{fileText}</pre>
            {:else}<p class="quiet">Choose a file to read it.</p>{/if}
          </div>
        </div>

      {:else}
        {#if plugins.logs[plugin.id]?.length}
          <ol class="log">
            {#each [...plugins.logs[plugin.id]].reverse() as entry, index (index)}
              <li class={entry.level}>
                <time>{formatTime(entry.time)}</time><span class="level">{entry.level}</span><span class="src" dir="auto">{entry.source}</span>
                <span class="msg" dir="auto">{entry.message}</span>
              </li>
            {/each}
          </ol>
        {:else}<p class="quiet">No log entries yet.</p>{/if}
      {/if}
    </div>
    <div class="detail-actions">
      {#if inspectTab === 'files' && editable && filePath}
        <Button variant="primary" disabled={!!busy || fileText === fileOriginal} title="Save this file and reload the plugin"
          onclick={() => void saveFile()}>Save & Reload</Button>
      {/if}
      {#if plugin.pendingReview && !plugin.enabled}
        <Button variant="primary" disabled={!!busy} title="I have reviewed this plugin; enable it" onclick={() => void confirmEnable()}>
          <ShieldCheck size={14} strokeWidth={1.75} />Enable
        </Button>
      {/if}
    </div>
  </section>
{/snippet}

{#if trust}
  <PluginTrustModal action={trust.action} name={trust.name} source={trust.source} permissions={trust.permissions}
    busy={!!busy} onreview={trust.review} onconfirm={confirmTrust} oncancel={cancelTrust} />
{/if}

{#if preview}
  {@const data = preview.data}
  <Modal title={'Update ' + preview.plugin.name} onclose={() => { preview = null }}>
    <div class="update">
      <p dir="ltr" class="refs">
        <code>{data.currentRef || '—'} {short(data.currentCommit)}</code> → <code>{data.targetRef || '—'} {short(data.targetCommit)}</code>
      </p>
      {#if !data.hasUpdates}
        <p class="quiet">Already up to date.</p>
      {:else}
        {#if data.commits?.length}
          <h3 class="sub">Commits</h3>
          <ul class="commits">
            {#each data.commits as commit (commit.hash)}
              <li><code dir="ltr">{short(commit.hash)}</code><span dir="auto">{commit.subject}</span>{#if commit.author}<span class="quiet">{commit.author}</span>{/if}</li>
            {/each}
          </ul>
        {/if}
        {#if data.changedFiles?.length}
          <h3 class="sub">Changed files</h3>
          <ul class="changed" dir="ltr">{#each data.changedFiles as file (file)}<li><code>{file}</code></li>{/each}</ul>
        {/if}
      {/if}
      {#if error && failed === preview.plugin.id}<p class="alert" role="alert" dir="auto">{error}</p>{/if}
    </div>
    {#snippet footer()}
      <Button variant="ghost" onclick={() => { preview = null }}>Cancel</Button>
      <Button variant="primary" disabled={!!busy || !data.hasUpdates} onclick={() => void applyUpdate()}>Apply Update</Button>
    {/snippet}
  </Modal>
{/if}

<style>
  /* A studio view on the app frame: no outer card, the page fills the main content area and scrolls inside it. */
  .plugins-view {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    container-type: inline-size;
    container-name: studio;
    display: flex;
    flex-direction: column;
    background: var(--frame);
    scrollbar-width: thin;
    scrollbar-color: var(--field-line) transparent;
  }
  .plugin-layout {
    display: grid;
    flex: 1;
    min-block-size: 0;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(0, 1fr);
  }
  .plugin-detail {
    overflow: auto;
    min-inline-size: 0;
    padding: 16px clamp(12px, 2cqi, 24px) 32px;
    background: var(--paper);
    container: detail / inline-size;
  }
  .plugin-detail h2 { margin-block: 14px 8px; font-size: var(--fs-17); overflow-wrap: anywhere; }
  .detail-actions { display: flex; gap: 8px; flex-wrap: wrap; margin-block-start: 12px; }
  @container studio (width < 1040px) {
    .inspecting .page { display: none; }
  }
  @container studio (width >= 1040px) {
    .plugin-layout.inspecting { grid-template-columns: minmax(0, 1.3fr) minmax(430px, 1fr); }
    .plugin-detail { border-inline-start: 1px solid var(--line); }
  }
  .page {
    inline-size: 100%;
    min-inline-size: 0;
    overflow: auto;
    container: plugins / inline-size;
    display: flex;
    flex-direction: column;
    padding-block: 16px 32px;
    padding-inline: clamp(12px, 3cqi, 28px);
  }
  /* Comfortable view: the same page in a centred column. */
  .comfortable .page { max-inline-size: 1040px; margin-inline: auto; padding-block-start: 22px; }

  /* Header: title block left, one row of 32px controls right. */
  .head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px 12px; }
  .head p { color: var(--muted); font-size: var(--fs-12); line-height: 1.4; }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; min-inline-size: 0; }
  .actions > :global(button), .anchor > :global(button) { block-size: var(--h-control); min-block-size: var(--h-control); }
  .actions > :global(button:not(.icon)), .anchor > :global(button) { padding-inline: 9px; font-size: var(--fs-13); }
  .actions :global(.secondary), .theme-pick :global(select) { background-color: var(--paper); color: var(--ink); box-shadow: var(--raise-1); }
  .theme-pick :global(select:disabled) { color: var(--muted); }
  .actions :global(.secondary[aria-expanded="true"]) { background: color-mix(in srgb, var(--ink) 9%, var(--surface)); }
  .glyph { display: inline-flex; }
  .actions :global(.reload) { color: var(--muted); }
  .actions :global(.reload:hover:not(:disabled)) { color: var(--ink); }
  .actions :global(.reload.spinning svg) { animation: spin 900ms linear infinite; }
  @keyframes spin { to { rotate: 360deg; } }

  /* GitHub install: compact elevated popover instead of a permanent input wall. */
  .anchor { position: relative; }
  .install {
    position: absolute;
    z-index: var(--z-rail);
    inset-block-start: calc(100% + 6px);
    inset-inline-end: 0;
    display: grid;
    gap: 12px;
    inline-size: 320px;
    padding: 14px;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    animation: rise 140ms var(--ease);
  }
  @keyframes rise { from { opacity: 0; translate: 0 -4px; } }
  .install form { display: grid; gap: 12px; }
  .install h2 { font-size: var(--fs-13); font-weight: 600; }
  .field { display: grid; gap: 5px; }
  .field span { display: flex; justify-content: space-between; color: var(--muted); font-size: var(--fs-12); font-weight: 500; }
  .field em { color: var(--quiet); font-style: normal; font-weight: 400; }
  .field :global(input) { block-size: var(--h-control); border-color: var(--line); }
  .field :global(input:focus-visible) { border-color: var(--field-line); background: var(--paper); }
  .install-foot { display: flex; justify-content: flex-end; gap: 6px; padding-block-start: 2px; }

  /* Tab row: one segmented control with live counts, search right-aligned. */
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 6px 12px;
    margin-block-start: 12px;
  }
  .bar :global(.ui-choices) {
    --ui-choice-bg: var(--pill);
    --ui-choice-height: var(--h-compact);
    flex-wrap: nowrap;
    gap: 2px;
    font-variant-numeric: tabular-nums;
    box-shadow: var(--ui-switch-shadow);
  }
  .bar :global(.ui-choices > button) { padding-inline: 12px; white-space: nowrap; }

  .search {
    display: flex;
    align-items: center;
    gap: 7px;
    flex: 1 1 150px;
    min-inline-size: 0;
    max-inline-size: 280px;
    block-size: var(--h-control);
    padding-inline: 10px;
    border: 1px solid var(--bezel);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--quiet);
    transition: border-color 120ms var(--ease), box-shadow 120ms var(--ease);
  }
  .search:hover, .search:focus-within { border-color: var(--field-line); color: var(--muted); }
  .search:focus-within { box-shadow: var(--sheen), var(--raise-1); }
  .search :global(input[type="search"]) {
    font-size: var(--fs-13);
    flex: 1;
    min-block-size: 0;
    block-size: 100%;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--ink);
  }
  .search :global(input:is(:focus-visible, :hover)) { border: 0; box-shadow: none; }

  /* Trust note pinned under the tab row at the same place on every tab. */
  .trust {
    display: flex;
    align-items: flex-start;
    gap: 7px;
    margin-block: 8px 10px;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
  }
  .trust :global(svg) { flex: none; margin-block-start: 2px; color: var(--quiet); }

  .alert {
    margin-block-end: 12px;
    padding: 8px 11px;
    border-radius: var(--r-control);
    overflow-wrap: anywhere;
    font-size: var(--fs-13);
    background: var(--danger-tint);
    color: var(--danger);
  }
  .install .alert { margin: 0; }

  .panel { display: grid; gap: 12px; }

  /* Keep the controls on the title line. Descriptions and permissions use the full remaining width. */
  .list {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .row {
    display: grid;
    flex: none;
    grid-template-columns: 34px minmax(0, 1fr) auto;
    align-items: center;
    border: 1px solid var(--line);
    gap: 3px 12px;
    padding: 10px 14px 12px;
    border-radius: var(--r-card);
    background: var(--paper);
    transition: box-shadow 120ms var(--ease), opacity 120ms var(--ease);
  }
  .row.current { border-color: var(--field-line); background: color-mix(in srgb, var(--accent-solid) 5%, var(--paper)); }
  .row:hover, .row:focus-within { box-shadow: var(--raise-1); }
  .body { display: contents; }
  .body > * { grid-column: 2 / -1; }
  .body > .name { grid-column: 2; }
  .side { grid-column: 3; grid-row: 1; }
  .row[aria-busy="true"] { opacity: .6; }
  .tile {
    display: grid;
    place-items: center;
    align-self: start;
    grid-row: 1 / span 2;
    margin-block-start: 2px;
    inline-size: 34px;
    block-size: 34px;
    border-radius: var(--r-control);
    box-shadow: var(--ui-pill-shadow);
    background: color-mix(in srgb, var(--tile-color) 13%, transparent);
    color: var(--tile-color);
  }
  .name { display: flex; flex-wrap: wrap; align-items: baseline; gap: 3px 8px; min-inline-size: 0; }
  h2 {
    min-inline-size: 0;
    overflow: hidden;
    color: var(--ink);
    font-size: var(--fs-14);
    font-weight: 600;
    line-height: 1.35;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .version { overflow-wrap: anywhere; color: var(--muted); font-size: var(--fs-11); font-variant-numeric: tabular-nums; }
  .state { overflow-wrap: anywhere; font-size: var(--fs-12); font-weight: 500; }
  .state.failed { color: var(--danger); }
  .state.loading { color: var(--quiet); }
  .description {
    color: var(--muted);
    font-size: var(--fs-13);
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .skills-note { display: inline-flex; align-items: center; gap: 4px; color: var(--quiet); font-size: var(--fs-11); }
  .meta { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; margin-block-start: 3px; min-inline-size: 0; }
  .source { display: inline-flex; align-items: center; gap: 6px; color: var(--muted); font-size: var(--fs-12); overflow-wrap: anywhere; }
  .sep { color: var(--field-line); }
  .chips { display: flex; flex-wrap: wrap; gap: 4px; }
  .chip { cursor: default; padding-inline: 6px; border-radius: var(--r-option); }
  .problem { margin-block-start: 4px; color: var(--danger); font-size: var(--fs-12); overflow-wrap: anywhere; }

  .side, .row-actions { display: flex; align-items: center; flex-wrap: wrap; }
  .side { gap: 8px; }
  .row-actions { gap: var(--ui-row-gap) 2px; }
  .row-actions :global(button) { gap: 5px; padding-inline: 8px; color: var(--muted); font-size: var(--fs-12); }
  .row-actions :global(button:hover:not(:disabled)) { color: var(--ink); }
  .row-actions :global(button.danger:hover:not(:disabled)), .row-actions :global(button.confirm) { color: var(--danger); }
  .row-actions :global(button.confirm) { background: var(--danger-tint); }

  /* Invitation row: keeps a sparse Installed tab from looking empty. */
  .invite {
    display: grid;
    grid-template-columns: 36px minmax(0, 1fr) auto;
    align-items: center;
    gap: 14px;
    min-block-size: 64px;
    padding: 14px 16px;
    border: 1px dashed var(--field-line);
    border-radius: var(--r-card);
  }
  .invite-tile {
    display: grid;
    place-items: center;
    inline-size: 36px;
    block-size: 36px;
    border-radius: var(--r-control);
    background: var(--accent-tint);
    color: var(--accent);
  }
  .invite-body { display: grid; gap: 2px; min-inline-size: 0; }
  .invite strong { font-size: var(--fs-14); font-weight: 600; }
  .invite p { color: var(--muted); font-size: var(--fs-13); }
  .invite :global(button) { background: var(--surface); color: var(--ink); }

  /* Tools: a real table with hairlines between rows and no outer card. */
  .table-scroll { overflow-x: auto; max-inline-size: 100%; min-inline-size: 0; }
  .tools { inline-size: 100%; min-inline-size: 640px; border-collapse: collapse; table-layout: fixed; }
  .c-tool { inline-size: 190px; }
  .c-plugin { inline-size: 170px; }
  .c-inputs { inline-size: 180px; }
  .tools th {
    block-size: 32px;
    padding: 0 12px;
    border-block-end: 1px solid var(--line);
    color: var(--quiet);
    font-size: var(--fs-12);
    font-weight: 500;
    text-align: start;
  }
  .tools td {
    block-size: 40px;
    padding: 6px 12px;
    border-block-end: 1px solid var(--line);
    overflow: hidden;
    color: var(--muted);
    font-size: var(--fs-13);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tools td.description { overflow: visible; white-space: normal; line-height: 1.45; }
  .tools :is(th, td):first-child { padding-inline-start: 4px; }
  .tools tbody tr:hover td { background: color-mix(in srgb, var(--hover) 60%, transparent); }
  .tools code { color: var(--ink); font-family: var(--mono-font); font-size: var(--fs-13); font-weight: 500; }
  .owner bdi { color: var(--ink); }
  .inputs { display: flex; gap: 4px; overflow: hidden; }
  .param {
    display: inline-flex;
    align-items: center;
    flex: none;
    block-size: 20px;
    padding-inline: 6px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--ink);
    font-family: var(--mono-font);
    font-size: var(--fs-11-5);
  }
  .param.optional { color: var(--muted); }
  .none { color: var(--quiet); font-size: var(--fs-12); }

  .empty {
    display: grid;
    justify-items: center;
    gap: 6px;
    padding: 40px 16px;
    color: var(--quiet);
    text-align: center;
  }
  .empty-icon {
    display: grid;
    place-items: center;
    inline-size: 36px;
    block-size: 36px;
    margin-block-end: 4px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
  }
  .empty strong { color: var(--ink); font-size: var(--fs-14); font-weight: 600; }
  .empty p { max-inline-size: 30rem; color: var(--muted); font-size: var(--fs-13); }

  .theme-pick { margin-inline-start: 4px; display: inline-flex; align-items: center; gap: 6px; color: var(--muted); font-size: var(--fs-12); }
  .theme-pick :global(select) { block-size: var(--h-control); max-inline-size: 10rem; font-size: var(--fs-13); }
  .state { display: inline-flex; align-items: center; gap: 3px; color: var(--quiet); }
  .state.review { color: var(--ink); }
  .perm { display: inline-flex; align-items: center; gap: 3px; font-family: var(--mono-font); font-size: var(--fs-11); color: var(--muted); }
  .perm.sensitive { color: var(--ink); font-weight: 600; }
  .side :global(.secondary) { gap: 5px; background: var(--surface); color: var(--ink); }

  .runner { display: grid; gap: 8px; padding: 12px; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); }
  .runner-row { display: flex; flex-wrap: wrap; gap: 8px; }
  .runner-row :global(select) { flex: 1 1 240px; min-inline-size: 0; block-size: var(--h-control); }
  .code, .runner :global(textarea.code), .file-body :global(textarea.code) { margin: 0; font-family: var(--mono-font); font-size: var(--fs-12); line-height: 1.5; white-space: pre-wrap; overflow-wrap: anywhere; }
  pre.code { max-block-size: 320px; overflow: auto; padding: 8px 10px; border-radius: var(--r-control); background: var(--surface); }
  .result { display: grid; gap: 6px; }
  .result-head { display: flex; gap: 10px; font-size: var(--fs-13); font-weight: 600; }
  .result-head span { color: var(--quiet); font-weight: 400; }

  .inspector { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; padding-block-start: 4px; }
  .inspector :global(.ui-choices) { justify-self: start; --ui-choice-bg: var(--pill); }
  .facts { display: grid; grid-template-columns: 120px minmax(0, 1fr); gap: 6px 14px; margin: 0; font-size: var(--fs-13); }
  .facts dt { color: var(--quiet); }
  .facts dd { margin: 0; color: var(--ink); overflow-wrap: anywhere; }
  .perm-list { display: grid; gap: 6px; margin: 0; padding: 0; list-style: none; }
  .perm-list li { display: grid; grid-template-columns: 122px minmax(0, 1fr); gap: 8px; color: var(--muted); }
  .perm-list li.sensitive code { font-weight: 600; }
  .perm-list code { color: var(--ink); font-family: var(--mono-font); font-size: var(--fs-12); }
  .warnings { padding: 8px 11px; border-radius: var(--r-control); background: var(--surface); font-size: var(--fs-13); }
  .warnings ul { margin: 4px 0 0; padding-inline-start: 18px; color: var(--muted); }
  .secret { display: flex; align-items: center; gap: 6px; min-inline-size: 0; }
  .secret :global(input) { flex: 1; min-inline-size: 0; font-family: var(--mono-font); }
  .inline-field { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; font-size: var(--fs-13); color: var(--muted); }
  .inline-field :global(:is(select, input)) { block-size: var(--h-control); }
  .sub { font-size: var(--fs-13); font-weight: 600; color: var(--ink); }
  .quiet { color: var(--quiet); font-size: var(--fs-13); }
  .files { display: grid; grid-template-columns: 200px minmax(0, 1fr); gap: 12px; min-block-size: 280px; }
  .file-list { margin: 0; padding: 0; list-style: none; overflow: auto; max-block-size: 380px; }
  .file-list :global(button) { inline-size: 100%; justify-content: flex-start; font-family: var(--mono-font); font-size: var(--fs-12); color: var(--muted); }
  .file-list :global(button[aria-current="true"]) { background: var(--hover); color: var(--ink); }
  .file-body { min-inline-size: 0; }
  .viewer { max-block-size: 380px; }
  .file-body :global(.editor) { inline-size: 100%; min-block-size: 360px; resize: vertical; }
  .log { display: flex; flex-direction: column; gap: 2px; margin: 0; padding: 0; list-style: none; font-size: var(--fs-12); max-block-size: 400px; overflow: auto; }
  .log li { flex: none; display: grid; grid-template-columns: auto 44px minmax(60px, auto) minmax(0, 1fr); gap: 8px; padding: 3px 4px; border-block-end: 1px solid var(--line); }
  .log time { color: var(--quiet); font-variant-numeric: tabular-nums; }
  .log .level { font-weight: 600; color: var(--muted); }
  .log .error .level, .log .error .msg { color: var(--danger); }
  .log .src { color: var(--quiet); overflow-wrap: anywhere; }
  .log .msg { overflow-wrap: anywhere; color: var(--ink); }
  .update { display: grid; gap: 10px; font-size: var(--fs-13); }
  .refs code, .commits code, .changed code { font-family: var(--mono-font); font-size: var(--fs-12); }
  .commits, .changed { display: flex; flex-direction: column; gap: 4px; margin: 0; padding: 0; list-style: none; max-block-size: 200px; overflow: auto; }
  .commits li, .changed li, .file-list li { flex: none; }
  .commits li { display: flex; gap: 8px; }
  @container detail (max-width: 640px) {
    .perm-list li { grid-template-columns: 1fr; gap: 1px; }
    .files { grid-template-columns: 1fr; }
    .facts { grid-template-columns: 1fr; }
  }

  /* Base these breakpoints on the studio between the two sidebars. */
  @container plugins (max-width: 780px) {
    .actions > :global(button:not(.icon)), .anchor > :global(button) { gap: 5px; padding-inline: 7px; font-size: var(--fs-12); }
    .theme-pick :global(select) { max-inline-size: 90px; }
    .row:has(:global(.danger), .side :global(.secondary)) .side { grid-column: 1 / -1; grid-row: auto; justify-content: space-between; }
    .row:has(:global(.danger), .side :global(.secondary)) .name { grid-column-end: -1; }
  }
  @container plugins (max-width: 675px) {
    .head { position: relative; }
    .anchor { position: static; }
    .install { inset-inline: 0; margin-inline: auto; inline-size: min(320px, 100%); }
    .actions { inline-size: 100%; }
    .theme-pick { margin-inline-start: auto; }
    .bar :global(.ui-choices > button) { padding-inline: 8px; }
    .search { flex-basis: 135px; }
  }
  @container plugins (max-width: 520px) {
    .action-label { display: none; }
    .actions :global(.secondary) { inline-size: var(--h-control); }
  }
  @container plugins (max-width: 390px) {
    .build-label { display: none; }
    .actions { gap: 4px; }
    .actions > :global(.primary:not(.icon)), .actions :global(.secondary), .actions :global(.reload) { inline-size: var(--h-compact); padding: 0; }
  }
  @container plugins (max-width: 405px) {
    .search { flex-basis: 100%; max-inline-size: none; }
    .bar :global(.ui-choices) { inline-size: 100%; overflow-x: auto; }
    .bar :global(.ui-choices > button) { flex: 1; padding-inline: 6px; }
  }
  @container plugins (max-width: 460px) {
    .row, .invite { grid-template-columns: 34px minmax(0, 1fr); gap: 6px 10px; padding: 10px; }
    .row .side { grid-column: 1 / -1; grid-row: auto; justify-content: space-between; }
    .body > :not(.name) { grid-column: 1 / -1; }
    .tile { grid-row: 1; margin: 0; }
    .invite :global(button) { grid-column: 1 / -1; }
  }
  @media (prefers-reduced-motion: reduce) {
    .row, .search, .install { transition: none; animation: none; }
    .actions :global(.reload.spinning svg) { animation: none; }
  }
</style>
