<script lang="ts">
  import { tick, type Snippet } from 'svelte'
  import {
    ChevronLeft, CircleArrowUp, Film, Globe, ImageOff, Image as ImageIcon, Minus, Monitor, Moon, Music, Palette, PenLine, Plus, Puzzle, RefreshCw,
    Smartphone, Sparkles, Sun, Trash2, Upload,
  } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { onSkillsChanged, SkillSource, skillsService, type SkillDetail, type SkillInfo } from '../api/skills'
  import { workspace, type MediaItem } from '../api/workspace'
  import { useModal } from '../components/Modal.svelte'
  import AccentPicker from '../components/AccentPicker.svelte'
  import FontPicker from '../components/FontPicker.svelte'
  import PluginSettingsHost from '../components/PluginSettingsHost.svelte'
  import { encodeMediaPath } from '../media'
  import { hooks } from '../plugins/core.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { BROWSER_PLUGIN, browserFeature } from '../browser/feature.svelte'
  import BrowserSettings from '../browser/BrowserSettings.svelte'
  import { settings } from '../stores/settings.svelte'
  import { studio } from '../stores/workspace.svelte'
  import PhoneSettings from './PhoneSettings.svelte'
  import UpdateSettings from '../updater/UpdateSettings.svelte'
  import { updates } from '../updater/updates.svelte'
  import { t } from '../i18n.svelte'

  const coreSections = [
    { id: 'appearance', label: 'Appearance', icon: Palette },
    { id: 'editor', label: 'Editor', icon: PenLine },
    { id: 'media', label: 'Media', icon: ImageIcon },
    { id: 'skills', label: 'Skills', icon: Sparkles },
    { id: 'phone', label: 'Phone', icon: Smartphone },
    { id: 'updates', label: 'Updates', icon: CircleArrowUp },
  ] as const
  type Section = (typeof coreSections)[number]['id'] | 'browser' | 'plugins'

  let { initialSection, ondone }: { initialSection?: Section; ondone: () => void } = $props()

  // Enabled plugins with settings of their own: declared fields, or pages they draw themselves.
  // Browser has its own top-level section in Settings, so exclude it from the Plugins list here.
  const pluginsWithSettings = $derived(plugins.list.filter(plugin => plugin.enabled && !plugin.error &&
    plugin.id !== BROWSER_PLUGIN &&
    (!!plugin.settingsSchema?.length || plugins.settingsTabs.some(tab => tab.pluginId === plugin.id))))
  // Edzet's own sections always come first; Plugins shows only while a plugin has settings.
  const sections = $derived<readonly { id: Section; label: string; icon: typeof Palette }[]>([
    ...coreSections,
    ...(pluginsWithSettings.length ? [{ id: 'plugins' as const, label: 'Plugins', icon: Puzzle }] : []),
    ...(browserFeature.enabled ? [{ id: 'browser' as const, label: 'Browser', icon: Globe }] : []),
  ])
  let pluginChoice = $state('')
  const settingsPlugin = $derived(pluginsWithSettings.find(plugin => plugin.id === pluginChoice) ?? pluginsWithSettings[0])

  const themes = [
    { id: 'light', icon: Sun },
    { id: 'dark', icon: Moon },
    { id: 'system', icon: Monitor },
  ] as const
  const metrics = [
    { key: 'fontSize', min: 12, max: 48, step: 1 },
    { key: 'lineHeight', min: 1, max: 3, step: 0.05 },
  ] as const
  type Metric = (typeof metrics)[number]['key']

  // Settings asks the shared App modal for the 800x560 two-pane layout.
  const modal = useModal()
  $effect(() => {
    if (!modal) return
    modal.size = 'wide'
    modal.flush = true
    return () => { modal.size = undefined; modal.flush = false }
  })

  const tabsId = $props.id()
  let section = $state<Section>('appearance')
  let shellWidth = $state(800)
  const compact = $derived(shellWidth < 610)
  let pane = $state<HTMLDivElement>()
  let tabButtons: Record<string, HTMLButtonElement> = {}

  async function choose(next: Section, focus = false) {
    if (section !== next) {
      section = next
      await tick()
      pane?.scrollTo({ top: 0 })
    }
    if (focus) tabButtons[next]?.focus()
  }

  // A deep link from Setup or Browser commands opens the requested section.
  $effect(() => {
    if (!initialSection) return
    if (initialSection === 'browser' && !browserFeature.enabled) return
    if (initialSection === 'plugins' && !pluginsWithSettings.length) return
    section = initialSection
  })

  $effect(() => {
    const request = plugins.settingsRequest
    if (!request) return
    if (request.pluginId === BROWSER_PLUGIN && browserFeature.enabled) {
      section = 'browser'
      plugins.settingsRequest = null
      return
    }
    if (!pluginsWithSettings.some(plugin => plugin.id === request.pluginId)) return
    pluginChoice = request.pluginId
    section = 'plugins'
  })

  // Disabling the Browser plugin or the last plugin with settings leaves its section.
  $effect(() => {
    if (section === 'plugins' && !pluginsWithSettings.length) section = 'appearance'
    if (section === 'browser' && !browserFeature.enabled) section = 'appearance'
  })

  function navKey(event: KeyboardEvent) {
    const index = sections.findIndex(item => item.id === section)
    const step = event.key === (compact ? 'ArrowRight' : 'ArrowDown') ? 1 : event.key === (compact ? 'ArrowLeft' : 'ArrowUp') ? -1 : 0
    if (event.key === 'Home' || event.key === 'End') {
      event.preventDefault()
      void choose(sections[event.key === 'Home' ? 0 : sections.length - 1].id, true)
    } else if (step) {
      event.preventDefault()
      void choose(sections[(index + step + sections.length) % sections.length].id, true)
    }
  }

  const busy = $derived(settings.saving)
  void settings.loadSystemFonts(false)

  let mediaItems = $state<MediaItem[]>([])
  let mediaLoading = $state(false)
  let mediaBusy = $state(false)
  let mediaError = $state('')
  let confirmingMedia = $state<string | null>(null)
  let confirmingCleanup = $state(false)
  let brokenThumbs = $state<Record<string, true>>({})
  let mediaRequest = 0
  const orphans = $derived(mediaItems.filter(item => item.orphan))

  type SkillView = 'list' | 'new' | 'detail'
  let skillItems = $state<SkillInfo[]>([])
  let skillsLoading = $state(false)
  let skillsBusy = $state(false)
  let skillsError = $state('')
  let confirmingSkill = $state<string | null>(null)
  let skillView = $state<SkillView>('list')
  let newSkillName = $state('')
  let newSkillDesc = $state('')
  let newSkillBody = $state('')
  let newSkillInput = $state<HTMLInputElement>()
  let activeSkill = $state<SkillDetail | null>(null)
  let activeSkillDraft = $state('')
  let skillsRequest = 0
  const enabledSkills = $derived(skillItems.filter(item => item.enabled).length)
  const activeInfo = $derived(activeSkill ? skillItems.find(item => item.name === activeSkill?.skill.name) ?? activeSkill.skill : null)

  $effect(() => {
    const path = studio.folder?.path
    void path
    void loadMedia()
    void loadSkills()
  })

  $effect(() => {
    const off = onSkillsChanged(() => { void loadSkills() })
    return () => { off() }
  })

  function skillSourceLabel(source: SkillSource) {
    if (source === SkillSource.SourceUser) return 'User'
    if (source === SkillSource.SourceVault) return 'Vault'
    if (source === SkillSource.SourcePlugin) return 'Plugin'
    return 'Built-in'
  }

  function skillSourceTone(source: SkillSource) {
    if (source === SkillSource.SourceUser) return 'accent'
    if (source === SkillSource.SourceVault) return 'success'
    return ''
  }

  async function loadSkills(reload = false) {
    const request = ++skillsRequest
    skillsLoading = true
    skillsError = ''
    try {
      const items = reload ? await skillsService.ReloadSkills() : await skillsService.ListSkills()
      if (request === skillsRequest) {
        skillItems = items ?? []
        if (confirmingSkill && !skillItems.some(item => item.name === confirmingSkill)) confirmingSkill = null
        if (activeSkill && !skillItems.some(item => item.name === activeSkill?.skill.name)) closeSkill()
      }
    } catch (cause) {
      if (request === skillsRequest) skillsError = errorMessage(cause)
    } finally {
      if (request === skillsRequest) skillsLoading = false
    }
  }

  async function toggleSkill(skill: SkillInfo) {
    if (skillsBusy) return
    skillsBusy = true
    skillsError = ''
    try {
      const updated = await skillsService.ToggleSkill(skill.name, !skill.enabled)
      skillItems = skillItems.map(item => item.name === updated.name ? updated : item)
      if (activeSkill?.skill.name === updated.name) {
        activeSkill = { ...activeSkill, skill: updated }
      }
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }

  async function openSkill(name: string) {
    if (skillsBusy) return
    skillsBusy = true
    skillsError = ''
    confirmingSkill = null
    try {
      const detail = await skillsService.GetSkill(name)
      activeSkill = detail
      activeSkillDraft = detail.raw
      skillView = 'detail'
      await tick()
      pane?.scrollTo({ top: 0 })
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }

  function closeSkill() {
    activeSkill = null
    confirmingSkill = null
    skillView = 'list'
  }

  async function openNewSkill() {
    activeSkill = null
    confirmingSkill = null
    skillsError = ''
    skillView = 'new'
    await tick()
    pane?.scrollTo({ top: 0 })
    newSkillInput?.focus()
  }

  async function submitNewSkill(event: SubmitEvent) {
    event.preventDefault()
    if (skillsBusy) return
    const name = newSkillName.trim().toLowerCase()
    const description = newSkillDesc.trim()
    if (!name || !description) return
    skillsBusy = true
    skillsError = ''
    try {
      const created = await skillsService.CreateSkill(name, description, newSkillBody, '')
      newSkillName = ''
      newSkillDesc = ''
      newSkillBody = ''
      activeSkill = created
      activeSkillDraft = created.raw
      skillView = 'detail'
      await loadSkills()
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }

  async function saveActiveSkill(event: SubmitEvent) {
    event.preventDefault()
    if (!activeSkill || !activeSkill.skill.editable || skillsBusy) return
    skillsBusy = true
    skillsError = ''
    try {
      const updated = await skillsService.UpdateSkill(activeSkill.skill.name, '', '', activeSkillDraft)
      activeSkill = updated
      activeSkillDraft = updated.raw
      await loadSkills()
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }

  async function deleteSkill(name: string) {
    if (skillsBusy) return
    skillsBusy = true
    skillsError = ''
    try {
      await skillsService.DeleteSkill(name)
      confirmingSkill = null
      if (activeSkill?.skill.name === name) closeSkill()
      await loadSkills()
    } catch (cause) {
      skillsError = errorMessage(cause)
    } finally {
      skillsBusy = false
    }
  }

  async function loadMedia() {
    const request = ++mediaRequest
    if (!studio.folder) {
      mediaItems = []
      mediaError = ''
      mediaLoading = false
      confirmingMedia = null
      confirmingCleanup = false
      return
    }
    mediaLoading = true
    mediaError = ''
    try {
      const items = await workspace.ListMedia()
      if (request === mediaRequest) {
        mediaItems = items ?? []
        if (confirmingMedia && !mediaItems.some(item => item.path === confirmingMedia)) confirmingMedia = null
        if (!mediaItems.some(item => item.orphan)) confirmingCleanup = false
      }
    } catch (cause) {
      if (request === mediaRequest) mediaError = errorMessage(cause)
    } finally {
      if (request === mediaRequest) mediaLoading = false
    }
  }

  const maxMediaBytes = 16 * 1024 * 1024
  let mediaInput = $state<HTMLInputElement>()

  function base64Of(bytes: Uint8Array) {
    let binary = ''
    for (let index = 0; index < bytes.length; index += 0x8000) {
      binary += String.fromCharCode(...bytes.subarray(index, index + 0x8000))
    }
    return btoa(binary)
  }

  /** Bytes from a media:beforeImport result, or null when it gave none. */
  function bytesOf(value: unknown): Uint8Array | null {
    if (value instanceof Uint8Array) return value
    if (value instanceof ArrayBuffer) return new Uint8Array(value)
    return null
  }

  /**
   * Imports picked files into assets/. Plugins see each file through the
   * media:beforeImport filter first: they may rename or transform it, or skip
   * it by returning false, null or { reject: true }.
   */
  async function importMedia(files: File[]) {
    if (mediaBusy || !files.length) return
    mediaBusy = true
    mediaError = ''
    try {
      for (const file of files) {
        let filename = file.name
        let mimeType = file.type
        let data: Uint8Array = new Uint8Array(await file.arrayBuffer())
        if (hooks.hasFilter('media:beforeImport')) {
          const result: unknown = await hooks.applyFilters('media:beforeImport', { filename, mimeType, data })
          if (result === false || result === null) continue
          if (result && typeof result === 'object') {
            const decision = result as { reject?: unknown; filename?: unknown; mimeType?: unknown; data?: unknown }
            if (decision.reject === true) continue
            if (typeof decision.filename === 'string' && decision.filename.trim()) {
              filename = decision.filename.trim().replace(/[\\/]/g, '-').slice(0, 200)
            }
            if (typeof decision.mimeType === 'string') mimeType = decision.mimeType
            data = bytesOf(decision.data) ?? data
          }
        }
        if (data.byteLength > maxMediaBytes) throw new Error(filename + ' exceeds 16 MiB.')
        const path = await workspace.ImportMediaBytes(filename, base64Of(data))
        if (hooks.hasAction('media:afterImport')) void hooks.doAction('media:afterImport', { filename, path, mimeType })
      }
    } catch (cause) {
      mediaError = errorMessage(cause)
    } finally {
      mediaBusy = false
      if (mediaInput) mediaInput.value = ''
      await loadMedia()
    }
  }

  async function removeMedia(item: MediaItem) {
    if (mediaBusy) return
    mediaBusy = true
    mediaError = ''
    try {
      await workspace.DeleteMedia(item.path, !item.orphan)
      confirmingMedia = null
      await loadMedia()
    } catch (cause) {
      mediaError = errorMessage(cause)
    } finally {
      mediaBusy = false
    }
  }

  /** Deletes only unreferenced files; referenced files are never forced here. */
  async function cleanUpMedia() {
    if (mediaBusy || !orphans.length) return
    mediaBusy = true
    mediaError = ''
    try {
      for (const item of orphans) await workspace.DeleteMedia(item.path, false)
      confirmingCleanup = false
    } catch (cause) {
      mediaError = errorMessage(cause)
    } finally {
      await loadMedia()
      mediaBusy = false
    }
  }

  function formatBytes(size: number) {
    if (size < 1024) return `${size} B`
    if (size < 1024 * 1024) return `${(size / 1024).toFixed(size < 10 * 1024 ? 1 : 0)} KB`
    return `${(size / (1024 * 1024)).toFixed(1)} MB`
  }

  function mediaUsageTitle(item: MediaItem) {
    const ids = item.documentIds ?? []
    if (!ids.length) return 'Not referenced by any document'
    const names = ids.map(id => studio.documents.find(doc => doc.id === id)?.title || t('untitled'))
    return 'Used in: ' + names.join(', ')
  }

  function plural(count: number, word: string) {
    return count + ' ' + word + (count === 1 ? '' : 's')
  }

  function nudge(key: Metric, min: number, max: number, amount: number) {
    if (busy) return
    const value = Math.round((settings.appearance[key] + amount) * 100) / 100
    const next = Math.max(min, Math.min(value, max))
    if (next !== settings.appearance[key]) void settings.save({ [key]: next })
  }

  function changeMetric(input: HTMLInputElement, key: Metric) {
    if (!input.value || !input.validity.valid || settings.saving) {
      input.value = String(settings.appearance[key])
      return
    }
    if (input.valueAsNumber !== settings.appearance[key]) void settings.save({ [key]: input.valueAsNumber })
  }
</script>

{#snippet paneHead(title: string, actions?: Snippet)}
  <div class="pane-head">
    <h3 class="pane-title" id={tabsId + '-title'}>{title}</h3>
    {#if actions}<div class="pane-actions">{@render actions()}</div>{/if}
  </div>
{/snippet}

{#snippet stepperRow(key: Metric, min: number, max: number, step: number)}
  <div class="setting-row">
    <label class="setting-label" for={'setting-' + key}>{t(key)}</label>
    <div class="stepper">
      <button class="ghost icon" type="button" title={t('decrease') + ' · ' + t(key)}
        aria-label={t('decrease') + ' · ' + t(key)} aria-disabled={busy || settings.appearance[key] <= min}
        onclick={() => nudge(key, min, max, -step)}><Minus size={14} /></button>
      <input id={'setting-' + key} type="number" {min} {max} {step} value={settings.appearance[key]}
        readonly={busy} onchange={event => changeMetric(event.currentTarget, key)} />
      <button class="ghost icon" type="button" title={t('increase') + ' · ' + t(key)}
        aria-label={t('increase') + ' · ' + t(key)} aria-disabled={busy || settings.appearance[key] >= max}
        onclick={() => nudge(key, min, max, step)}><Plus size={14} /></button>
    </div>
  </div>
{/snippet}

<div class="settings-shell" bind:clientWidth={shellWidth} class:compact>
  <nav class="settings-nav" aria-label="Settings">
    <div class="nav-list" role="tablist" aria-orientation={compact ? 'horizontal' : 'vertical'} aria-label="Settings sections" tabindex="-1" onkeydown={navKey}>
      {#each sections as item (item.id)}
        <button type="button" role="tab" class="nav-row" title={item.label} aria-label={item.label} id={tabsId + '-tab-' + item.id}
          aria-selected={section === item.id} aria-controls={tabsId + '-panel'} tabindex={section === item.id ? 0 : -1}
          bind:this={tabButtons[item.id]} onclick={() => void choose(item.id)}>
          <item.icon size={15} strokeWidth={1.75} aria-hidden="true" />
          <span class="nav-label">{item.label}</span>
          {#if item.id === 'media' && orphans.length}
            <span class="nav-count" title={plural(orphans.length, 'unused file')}>{orphans.length}</span>
          {/if}
        </button>
      {/each}
    </div>
    <p class="app-version">Edzet {__EDZET_VERSION__}</p>
  </nav>

  <div class="settings-pane" bind:this={pane} role="tabpanel" id={tabsId + '-panel'}
    aria-labelledby={tabsId + '-tab-' + section} tabindex="-1">
    {#if section === 'appearance'}
      <section class="pane-section" aria-labelledby={tabsId + '-title'}>
        {@render paneHead('Appearance')}
        <p class="helper">Theme, accent color and interface font.</p>
        <div class="rows">
          <div class="setting-row">
            <span class="setting-label" id="settings-theme">{t('theme')}</span>
            <div class="segmented" role="group" aria-labelledby="settings-theme">
              {#each themes as theme (theme.id)}
                <button type="button" class="ghost" aria-pressed={settings.appearance.theme === theme.id} aria-disabled={settings.saving}
                  onclick={() => { if (!settings.saving && settings.appearance.theme !== theme.id) void settings.save({ theme: theme.id }) }}>
                  <theme.icon size={14} strokeWidth={1.75} />{t(theme.id)}
                </button>
              {/each}
            </div>
          </div>
          <div class="setting-row">
            <span class="setting-label">Accent color</span>
            <AccentPicker />
          </div>
          <div class="setting-row">
            <span class="setting-label">{t('interfaceFont')}</span>
            <FontPicker label={t('interfaceFont')} value={settings.uiFont === 'system-ui' ? '' : settings.uiFont}
              fonts={settings.systemFonts} filter="all" automaticLabel={t('system')} loading={settings.fontsLoading}
              disabled={busy} onchange={font => void settings.setUIFont(font || 'system-ui')} />
          </div>
        </div>
      </section>
    {:else if section === 'editor'}
      <section class="pane-section" aria-labelledby={tabsId + '-title'}>
        {#snippet fontActions()}
          <button type="button" class="ghost icon" title={t('refreshFonts')} aria-label={t('refreshFonts')}
            aria-disabled={settings.fontsLoading} onclick={() => void settings.loadSystemFonts(true)}>
            <RefreshCw size={13} strokeWidth={1.75} /></button>
        {/snippet}
        {@render paneHead('Editor', fontActions)}
        <p class="helper">Installed system fonts for the writing canvas. English text uses the English font; Thaana uses the Dhivehi font.</p>
        {#if settings.fontsError}<p class="error" role="alert">{settings.fontsError}</p>{/if}
        <div class="rows">
          <div class="setting-row">
            <span class="setting-label">{t('dhivehiFont')}</span>
            <FontPicker label={t('dhivehiFont')} value={settings.appearance.dhivehiFontFamily}
              fonts={settings.systemFonts} filter="thaana" automaticLabel={t('automatic')} loading={settings.fontsLoading}
              disabled={busy} onchange={font => void settings.save({ dhivehiFontFamily: font })} />
          </div>
          <div class="setting-row">
            <span class="setting-label">{t('englishFont')}</span>
            <FontPicker label={t('englishFont')} value={settings.appearance.englishFontFamily}
              fonts={settings.systemFonts} filter="latin" automaticLabel={t('automatic')} loading={settings.fontsLoading}
              disabled={busy} onchange={font => void settings.save({ englishFontFamily: font })} />
          </div>
          {#each metrics as { key, min, max, step } (key)}
            {@render stepperRow(key, min, max, step)}
          {/each}
        </div>
        <h4 class="group-title">Preview</h4>
        <p class="type-sample" dir="auto" aria-label="Font preview">
          <span dir="auto">The quick brown fox</span>
          <span dir="auto" lang="dv">ދިވެހި ބަސް ލިޔުމަށް</span>
        </p>
      </section>
    {:else if section === 'media'}
      <section class="pane-section" aria-labelledby={tabsId + '-title'}>
        {#snippet mediaActions()}
          <input bind:this={mediaInput} type="file" multiple accept="image/*,audio/*,video/*" hidden
            onchange={event => void importMedia(Array.from(event.currentTarget.files ?? []))} />
          <button type="button" class="ghost sm" disabled={!studio.folder || mediaBusy}
            title="Import media files into assets/" onclick={() => mediaInput?.click()}>
            <Upload size={13} strokeWidth={1.75} />Import
          </button>
          <button type="button" class="ghost sm" disabled={!studio.folder || mediaLoading || mediaBusy}
            title="Reload vault media" onclick={() => void loadMedia()}>
            <RefreshCw size={13} strokeWidth={1.75} />{t('refresh')}
          </button>
        {/snippet}
        {@render paneHead('Media', mediaActions)}
        <p class="helper">Images, audio and video in the vault's <code>assets/</code> folder.</p>
        {#if !studio.folder}
          <p class="empty">Open a folder to manage vault media.</p>
        {:else if mediaLoading && !mediaItems.length}
          <p class="empty" role="status">Loading media…</p>
        {:else if !mediaItems.length}
          <p class="empty">No media files in assets/.</p>
        {:else}
          <div class="summary">
            {#if confirmingCleanup}
              <span class="summary-text" role="alert">Delete {plural(orphans.length, 'unused file')}? Referenced files are kept.</span>
              <button type="button" class="sm" disabled={mediaBusy} onclick={() => { confirmingCleanup = false }}>{t('cancel')}</button>
              <button type="button" class="sm danger" disabled={mediaBusy} onclick={() => void cleanUpMedia()}>
                <Trash2 size={13} strokeWidth={1.75} />{t('delete')}
              </button>
            {:else}
              <span class="summary-text">
                {plural(mediaItems.length, 'file')} · {formatBytes(mediaItems.reduce((total, item) => total + item.size, 0))}
                {#if orphans.length}<span class="summary-warning"> · {plural(orphans.length, 'unused file')}</span>{/if}
              </span>
              {#if orphans.length}
                <button type="button" class="sm" disabled={mediaBusy} title="Delete media files no document references"
                  onclick={() => { confirmingCleanup = true; confirmingMedia = null }}>Clean up</button>
              {/if}
            {/if}
          </div>
          <ul class="media-list" aria-label="Vault media">
            {#each mediaItems as item (item.path)}
              {@const refCount = item.documentIds?.length ?? 0}
              <li class="media-row">
                <span class="media-thumb" aria-hidden="true">
                  {#if item.kind === 'image' && !brokenThumbs[item.path]}
                    <img src={'/edzet-media/' + encodeMediaPath(item.path)} alt="" loading="lazy"
                      onerror={() => { brokenThumbs[item.path] = true }} />
                  {:else if item.kind === 'image'}
                    <ImageOff size={16} strokeWidth={1.6} />
                  {:else if item.kind === 'video'}
                    <Film size={16} strokeWidth={1.6} />
                  {:else}
                    <Music size={16} strokeWidth={1.6} />
                  {/if}
                </span>
                <span class="media-info">
                  <span class="media-title">
                    <bdi class="media-name" title={item.path}>{item.name}</bdi>
                    {#if item.orphan}<span class="pill warning" title="No document references this file">Unused</span>{/if}
                  </span>
                  <small class="media-meta" title={mediaUsageTitle(item)}>
                    {formatBytes(item.size)} · {item.kind}{#if !item.orphan} · Used in {plural(refCount, 'doc')}{/if}
                  </small>
                </span>
                {#if confirmingMedia === item.path}
                  <span class="row-confirm">
                    <button type="button" class="sm" disabled={mediaBusy} onclick={() => { confirmingMedia = null }}>{t('cancel')}</button>
                    <button type="button" class="sm danger" disabled={mediaBusy}
                      title={item.orphan ? 'Delete unused file' : `Used by ${refCount} document(s). Delete anyway`}
                      onclick={() => void removeMedia(item)}>{item.orphan ? t('delete') : 'Delete anyway'}</button>
                  </span>
                {:else}
                  <button type="button" class="ghost icon sm row-delete" disabled={mediaBusy}
                    title={item.orphan ? 'Delete media' : `Delete media (${mediaUsageTitle(item)})`}
                    aria-label={t('delete') + ' · ' + item.name}
                    onclick={() => { confirmingMedia = item.path; confirmingCleanup = false }}>
                    <Trash2 size={14} strokeWidth={1.75} />
                  </button>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
        {#if mediaError}<p class="error" role="alert">{mediaError}</p>{/if}
      </section>
    {:else if section === 'plugins'}
      <section class="pane-section" aria-labelledby={tabsId + '-title'}>
        {@render paneHead('Plugins')}
        <p class="helper">Settings of the plugins you have enabled. Turn plugins on or off, and review them, in Plugins.</p>
        {#if settingsPlugin}
          {#if pluginsWithSettings.length > 1}
            <div class="setting-row">
              <label class="setting-label" for={tabsId + '-plugin'}>Plugin</label>
              <select id={tabsId + '-plugin'} value={settingsPlugin.id} onchange={event => { pluginChoice = event.currentTarget.value }}>
                {#each pluginsWithSettings as plugin (plugin.id)}<option value={plugin.id}>{plugin.name}</option>{/each}
              </select>
            </div>
          {:else}
            <h4 class="group-title" dir="auto">{settingsPlugin.name}</h4>
          {/if}
          {#key settingsPlugin.id}
            <div class="plugin-settings-slot"><PluginSettingsHost plugin={settingsPlugin} /></div>
          {/key}
        {/if}
      </section>
    {:else if section === 'browser'}
      <section class="pane-section" aria-labelledby={tabsId + '-title'}>
        {@render paneHead('Browser')}
        <BrowserSettings />
      </section>
    {:else if section === 'phone'}
      <section class="pane-section" aria-labelledby={tabsId + '-title'}>
        {@render paneHead('Phone')}
        <PhoneSettings {ondone} />
      </section>
    {:else if section === 'updates'}
      <section class="pane-section" aria-labelledby={tabsId + '-title'}>
        {@render paneHead('Updates')}
        <UpdateSettings {updates} autoCheck={settings.appearance.autoCheckUpdates} saving={settings.saving}
          ontoggle={value => void settings.save({ autoCheckUpdates: value })} />
      </section>
    {:else}
      <section class="pane-section" aria-labelledby={tabsId + '-title'}>
        {#if skillView === 'list'}
          {#snippet skillActions()}
            <button type="button" class="ghost icon sm" disabled={skillsLoading || skillsBusy}
              title="Reload bundled, user and vault skills" aria-label="Reload skills"
              onclick={() => void loadSkills(true)}><RefreshCw size={13} strokeWidth={1.75} /></button>
            <button type="button" class="sm" disabled={skillsBusy} title="Create a custom SKILL.md skill"
              onclick={() => void openNewSkill()}><Plus size={14} strokeWidth={1.75} />New Skill</button>
          {/snippet}
          {@render paneHead('Skills', skillActions)}
          <p class="helper">
            Agent Skills (SKILL.md) load into AI prompts only while enabled.
            {#if skillItems.length}{enabledSkills} of {skillItems.length} enabled.{/if}
          </p>
          {#if skillsLoading && !skillItems.length}
            <p class="empty" role="status">Loading skills…</p>
          {:else if !skillItems.length}
            <p class="empty">No skills discovered.</p>
          {:else}
            <ul class="skill-list" aria-label="Agent Skills">
              {#each skillItems as skill (skill.name)}
                <li class="skill-row" class:disabled={!skill.enabled}>
                  <button type="button" class="skill-open" disabled={skillsBusy}
                    title={skill.editable ? 'Edit SKILL.md' : 'View SKILL.md'}
                    aria-label={(skill.editable ? 'Edit ' : 'View ') + skill.name}
                    onclick={() => void openSkill(skill.name)}>
                    <span class="skill-title">
                      <span class="skill-name" dir="ltr">{skill.name}</span>
                      <span class={['pill', skillSourceTone(skill.source)]}>{skillSourceLabel(skill.source)}</span>
                      {#if skill.owner}<span class="skill-owner" dir="auto">from {skill.owner}</span>{/if}
                    </span>
                    <span class="skill-desc" dir="auto">{skill.description}</span>
                  </button>
                  <button type="button" class="switch" role="switch" aria-checked={skill.enabled} disabled={skillsBusy}
                    title={skill.enabled ? 'Disable skill' : 'Enable skill'}
                    aria-label={(skill.enabled ? 'Disable ' : 'Enable ') + skill.name}
                    onclick={() => void toggleSkill(skill)}></button>
                </li>
              {/each}
            </ul>
          {/if}
        {:else}
          <button type="button" class="ghost sm back" onclick={closeSkill} disabled={skillsBusy}>
            <ChevronLeft size={15} strokeWidth={1.75} />Skills
          </button>
          {#if skillView === 'new'}
            {@render paneHead('New Skill')}
            <p class="helper">Saved as a user skill in your Edzet app data.</p>
            <form class="skill-form" onsubmit={submitNewSkill}>
              <div class="skill-form-row">
                <label>
                  <span>Skill name</span>
                  <input bind:this={newSkillInput} bind:value={newSkillName} dir="ltr" spellcheck="false" autocomplete="off"
                    class="mono" placeholder="my-writing-skill" pattern="[a-z0-9][a-z0-9_-]*" maxlength="64" required />
                </label>
                <label>
                  <span>Description</span>
                  <input bind:value={newSkillDesc} dir="auto" placeholder="Short summary shown to AI" maxlength="300" required />
                </label>
              </div>
              <label>
                <span>Instructions (Markdown)</span>
                <textarea bind:value={newSkillBody} dir="auto" rows={9} class="mono"
                  placeholder="# Instructions&#10;Write clear guidelines loaded on demand."></textarea>
              </label>
              <div class="form-actions">
                <button type="button" disabled={skillsBusy} onclick={closeSkill}>{t('cancel')}</button>
                <button type="submit" class="primary" disabled={skillsBusy || !newSkillName.trim() || !newSkillDesc.trim()}>Create</button>
              </div>
            </form>
          {:else if activeSkill && activeInfo}
            <div class="detail-head">
              <div class="detail-title">
                <code class="detail-name" dir="ltr">{activeSkill.skill.name}/{activeSkill.skill.filename || 'SKILL.md'}</code>
                <span class={['pill', skillSourceTone(activeInfo.source)]}>{skillSourceLabel(activeInfo.source)}</span>
                {#if activeInfo.owner}<span class="skill-owner" dir="auto">from {activeInfo.owner}</span>{/if}
              </div>
              <button type="button" class="switch" role="switch" aria-checked={activeInfo.enabled} disabled={skillsBusy}
                title={activeInfo.enabled ? 'Disable skill' : 'Enable skill'}
                aria-label={(activeInfo.enabled ? 'Disable ' : 'Enable ') + activeInfo.name}
                onclick={() => void toggleSkill(activeInfo)}></button>
            </div>
            {#if activeInfo.description}<p class="helper" dir="auto">{activeInfo.description}</p>{/if}
            {#if activeSkill.files?.length}
              <p class="detail-meta">{plural(activeSkill.files.length, 'companion file')}</p>
            {/if}
            {#if activeSkill.skill.editable}
              <form class="skill-form" onsubmit={saveActiveSkill}>
                <textarea bind:value={activeSkillDraft} dir="auto" rows={14} class="mono" aria-label="SKILL.md content"></textarea>
                <div class="form-actions">
                  {#if confirmingSkill === activeSkill.skill.name}
                    <span class="footer-start confirm-text" role="alert">Delete this skill?</span>
                    <button type="button" disabled={skillsBusy} onclick={() => { confirmingSkill = null }}>{t('cancel')}</button>
                    <button type="button" class="danger" disabled={skillsBusy}
                      onclick={() => { if (activeSkill) void deleteSkill(activeSkill.skill.name) }}>
                      <Trash2 size={14} strokeWidth={1.75} />{t('delete')}
                    </button>
                  {:else}
                    <button type="button" class="ghost danger footer-start" disabled={skillsBusy} title="Delete user skill"
                      onclick={() => { if (activeSkill) confirmingSkill = activeSkill.skill.name }}>
                      <Trash2 size={14} strokeWidth={1.75} />{t('delete')}
                    </button>
                    <button type="button" disabled={skillsBusy} onclick={closeSkill}>{t('cancel')}</button>
                    <button type="submit" class="primary" disabled={skillsBusy || activeSkillDraft === activeSkill.raw}>{t('save')}</button>
                  {/if}
                </div>
              </form>
            {:else}
              <pre class="skill-preview" dir="auto">{activeSkill.raw}</pre>
              <p class="detail-meta">Built-in and vault skills are read-only.</p>
            {/if}
          {/if}
        {/if}
        {#if skillsError}<p class="error" role="alert">{skillsError}</p>{/if}
      </section>
    {/if}
    {#if settings.error}<p class="error" role="alert">{settings.error}</p>{/if}
  </div>
</div>

<style>
  .settings-shell {
    display: flex;
    flex: 1;
    min-inline-size: 0;
    min-block-size: 0;
  }

  /* Keep the version anchored below the section list. */
  .settings-nav {
    display: flex;
    flex-direction: column;
    flex: none;
    inline-size: 180px;
    padding: 12px 8px 0;
    overflow: auto;
    background: var(--chrome);
    border-inline-end: 1px solid var(--line);
  }
  .nav-list { flex: none; display: grid; gap: 3px; padding-block-end: 12px; }
  .app-version {
    margin-block-start: auto;
    padding: 10px;
    border-block-start: 1px solid var(--line);
    color: var(--muted);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
    user-select: text;
  }
  .nav-row {
    justify-content: flex-start;
    gap: 9px;
    inline-size: 100%;
    position: relative;
    min-block-size: var(--h-control);
    padding: 0 10px;
    border-radius: 7px;
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
  }
  .nav-row :global(svg) { color: var(--muted); }
  .nav-row:hover:not(:disabled) { background: var(--hover); }
  .nav-row[aria-selected="true"], .nav-row[aria-selected="true"]:hover { background: var(--selection); color: var(--accent); }
  .nav-row[aria-selected="true"]::before {
    content: '';
    position: absolute;
    inset-inline-start: 0;
    inline-size: 3px;
    block-size: 16px;
    border-radius: 2px;
    background: var(--accent);
  }
  .nav-row[aria-selected="true"] :global(svg) { color: var(--accent); }
  .nav-row:focus-visible { outline-offset: -2px; }
  .nav-label { flex: 1; text-align: start; }
  .nav-count {
    min-inline-size: 18px;
    padding: 1px 5px;
    border-radius: 999px;
    background: var(--warning-tint);
    color: var(--warning);
    font-size: var(--fs-11);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    line-height: 16px;
  }

  /* Right: scrolling content pane. */
  .settings-pane {
    flex: 1;
    min-inline-size: 0;
    overflow: auto;
    overscroll-behavior: contain;
    padding: 18px 24px 24px;
    container: preferences / inline-size;
  }
  .settings-pane:focus-visible { outline: none; }
  .pane-section { display: grid; grid-template-columns: minmax(0, 1fr); align-content: start; gap: 0; }
  .plugin-settings-slot { padding-block-start: 12px; }
  .pane-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    min-block-size: 32px;
  }
  .pane-title { font-size: var(--fs-17); font-weight: 600; letter-spacing: -.015em; color: var(--ink); }
  .pane-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
  .helper { margin-block: 0 14px; color: var(--muted); font-size: var(--fs-13); line-height: 1.5; }
  .helper code { font-size: 12px; }
  .group-title { margin-block: 16px 8px; color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .empty { padding: 14px 0; color: var(--quiet); font-size: var(--fs-13); }

  .rows, .media-list, .skill-list {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    padding-inline: 14px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
  }
  .setting-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 228px);
    align-items: center;
    gap: 16px;
    min-block-size: 48px;
    padding-block: 10px;
    color: var(--ink);
    font-size: var(--fs-control);
    font-weight: 400;
  }
  .setting-row + .setting-row { border-block-start: 1px solid var(--line); }
  .setting-row > :global(.font-picker) { inline-size: 100%; }
  .setting-label { color: var(--ink); font-size: var(--fs-13); font-weight: 500; }
  .segmented {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--surface);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .segmented button { min-block-size: 28px; padding-inline: 6px; gap: 5px; border-radius: 6px; color: var(--muted); font-size: var(--fs-13); }
  .segmented button[aria-pressed="true"] { background: var(--elevated); color: var(--ink); box-shadow: var(--raise-1); }
  .stepper {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) 32px;
    align-items: center;
    border-radius: var(--r-control);
    background: var(--surface);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .stepper:focus-within { box-shadow: inset 0 0 0 1px var(--field-line); }
  .stepper input[type="number"] {
    inline-size: 100%;
    border: 0;
    border-inline: 1px solid var(--line);
    border-radius: 0;
    background: transparent;
    text-align: center;
    font-variant-numeric: tabular-nums;
    appearance: textfield;
  }
  .stepper input::-webkit-inner-spin-button { appearance: none; }
  .stepper button { inline-size: 32px; min-block-size: 32px; border-radius: var(--r-control); color: var(--muted); }
  .stepper button[aria-disabled="true"] { color: var(--quiet); }
  .type-sample {
    display: grid;
    gap: 4px;
    user-select: text;
    padding: 14px 18px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--paper-shadow);
    font-family: var(--writing-font);
    font-size: min(var(--writing-size), 26px);
    line-height: var(--writing-leading);
    overflow-wrap: anywhere;
  }

  .skill-owner { color: var(--muted); font-size: var(--fs-11); }

  .summary {
    display: flex;
    align-items: center;
    gap: 8px;
    min-block-size: 32px;
    margin-block-end: 6px;
    color: var(--muted);
    font-size: var(--fs-13);
    font-variant-numeric: tabular-nums;
  }
  .summary-text { flex: 1; min-inline-size: 0; }
  .summary-warning { color: var(--warning); }
  .media-list, .skill-list { margin: 0; list-style: none; }
  .media-row, .skill-row { flex: none; }
  .media-row {
    display: flex;
    align-items: center;
    gap: 12px;
    min-block-size: 52px;
    padding-block: 8px;
    min-inline-size: 0;
  }
  .media-row + .media-row, .skill-row + .skill-row { border-block-start: 1px solid var(--line); }
  .media-thumb {
    flex: none;
    inline-size: 36px;
    block-size: 36px;
    display: grid;
    place-items: center;
    overflow: hidden;
    border-radius: 6px;
    background: var(--surface);
    color: var(--quiet);
  }
  .media-thumb img { inline-size: 100%; block-size: 100%; object-fit: cover; display: block; }
  .media-info { flex: 1; min-inline-size: 0; display: grid; gap: 2px; }
  .media-title { display: flex; align-items: center; gap: 8px; min-inline-size: 0; }
  .media-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--fs-control); font-weight: 500; }
  .media-meta { color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .row-confirm { display: flex; align-items: center; gap: 6px; flex: none; }
  .row-delete { color: var(--quiet); }
  .row-delete:hover:not(:disabled) { color: var(--danger); background: var(--danger-tint); }

  .skill-row {
    display: flex;
    align-items: center;
    gap: 16px;
    min-inline-size: 0;
  }
  .skill-open {
    flex: 1;
    min-inline-size: 0;
    display: grid;
    justify-content: stretch;
    justify-items: start;
    gap: 3px;
    margin-inline: -8px 0;
    padding: 10px 8px;
    border-radius: var(--r-control);
    background: transparent;
    white-space: normal;
    text-align: start;
    font-weight: 400;
  }
  .skill-open:hover:not(:disabled) { background: var(--hover); }
  .skill-open:disabled { color: inherit; }
  .skill-row.disabled .skill-open { opacity: .62; }
  .skill-title, .detail-title { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; min-inline-size: 0; }
  .skill-name { font-size: var(--fs-control); font-weight: 600; color: var(--ink); overflow-wrap: anywhere; }
  .skill-desc {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 1.45;
  }

  .back { justify-self: start; margin: -4px 0 8px -8px; padding-inline: 4px 10px; color: var(--muted); }
  .back:hover:not(:disabled) { color: var(--ink); }
  .detail-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; min-block-size: 32px; }
  .detail-name { font-size: 15px; font-weight: 600; color: var(--ink); overflow-wrap: anywhere; }
  .detail-meta { margin-block: 0 10px; color: var(--quiet); font-size: var(--fs-12); }
  .skill-form { display: grid; gap: 12px; }
  .skill-form-row { display: grid; grid-template-columns: minmax(0, 13rem) minmax(0, 1fr); gap: 10px; }
  .mono { font-family: var(--mono-font); font-size: var(--fs-13); }
  .skill-form textarea { inline-size: 100%; line-height: 1.55; }
  .skill-preview {
    margin: 0 0 8px;
    padding: 12px 14px;
    overflow: auto;
    border-radius: var(--r-control);
    background: var(--surface);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: var(--fs-12);
    line-height: 1.55;
  }
  .form-actions { display: flex; align-items: center; justify-content: flex-end; flex-wrap: wrap; gap: 8px; }
  .form-actions .footer-start { margin-inline-end: auto; }
  .confirm-text { color: var(--danger); font-size: var(--fs-13); }

  .compact { flex-direction: column; }
  .compact .settings-nav { inline-size: auto; padding: 6px; border-inline-end: 0; border-block-end: 1px solid var(--line); }
  .compact .nav-list { display: flex; padding: 0; overflow-x: auto; }
  .compact .nav-row { flex: 1 0 auto; inline-size: auto; justify-content: center; padding-inline: 7px; }
  .compact .nav-row:not([aria-selected="true"]) .nav-label { display: none; }
  .compact .nav-label { flex: none; }
  .compact .app-version { display: none; }
  @media (max-width: 375px) {
    .compact .nav-label { display: none; }
  }
  .compact .settings-pane { padding: 12px 16px 20px; }
  @container preferences (max-width: 395px) {
    .setting-row, .skill-form-row { grid-template-columns: minmax(0, 1fr); gap: 6px; }
    .summary, .media-row { flex-wrap: wrap; }
    .row-confirm { margin-inline-start: auto; }
    .media-info, .summary-text { flex-basis: 110px; }
    .segmented button { gap: 3px; padding-inline: 2px; font-size: var(--fs-12); }
  }
  @container preferences (max-width: 270px) {
    .segmented button :global(svg) { display: none; }
  }
</style>
