<script lang="ts">
  import { tick } from 'svelte'
  import { Film, Minus, Monitor, Moon, Music, Plus, RefreshCw, Sun, Trash2, Upload } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { workspace, type MediaItem } from '../api/workspace'
  import { fonts, importedFonts, uiFonts, validFontName } from '../editor/fonts.svelte'
  import { encodeMediaPath } from '../media'
  import { settings } from '../stores/settings.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { t, type Message } from '../i18n.svelte'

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

  let adding = $state(false)
  let importing = $state(false)
  let customName = $state('')
  let fontError = $state<Message>()
  let nameInput = $state<HTMLInputElement>()
  let picker: HTMLInputElement
  const busy = $derived(settings.saving || importing)
  const added = $derived([...new Set([...settings.appearance.customFonts, ...importedFonts.names])])
  const editorChoices = $derived([...new Set([...fonts, ...added, settings.appearance.fontFamily])])
  const uiChoices = $derived([...new Set([...uiFonts, ...added, settings.uiFont])])
  const label = (font: string) => font === 'system-ui' ? t('system') : font

  let mediaItems = $state<MediaItem[]>([])
  let mediaLoading = $state(false)
  let mediaBusy = $state(false)
  let mediaError = $state('')
  let confirmingMedia = $state<string | null>(null)
  let mediaRequest = 0

  $effect(() => {
    const path = studio.folder?.path
    void path
    void loadMedia()
  })

  async function loadMedia() {
    const request = ++mediaRequest
    if (!studio.folder) {
      mediaItems = []
      mediaError = ''
      mediaLoading = false
      confirmingMedia = null
      return
    }
    mediaLoading = true
    mediaError = ''
    try {
      const items = await workspace.ListMedia()
      if (request === mediaRequest) {
        mediaItems = items ?? []
        if (confirmingMedia && !mediaItems.some(item => item.path === confirmingMedia)) confirmingMedia = null
      }
    } catch (cause) {
      if (request === mediaRequest) mediaError = errorMessage(cause)
    } finally {
      if (request === mediaRequest) mediaLoading = false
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

  async function showAdd() {
    adding = true
    await tick()
    nameInput?.focus()
  }

  async function addName(event: SubmitEvent) {
    event.preventDefault()
    if (busy) return
    const name = customName.trim()
    if (!validFontName(name)) {
      fontError = 'invalidFontName'
      return
    }
    const existing = editorChoices.find(font => font.toLowerCase() === name.toLowerCase())
    const customFonts = settings.preferences.customFonts
    if (!existing && customFonts.length >= 100) {
      fontError = 'tooManyFonts'
      return
    }
    fontError = undefined
    if (await settings.save(existing ? { fontFamily: existing } : { fontFamily: name, customFonts: [...customFonts, name] })) {
      customName = ''
      adding = false
    }
  }

  async function importFile() {
    const file = picker.files?.[0]
    picker.value = ''
    if (!file || importing) return
    importing = true
    fontError = undefined
    try {
      const fontFamily = await importedFonts.add(file, editorChoices)
      await settings.save({ fontFamily })
    } catch {
      fontError = 'fontImportError'
    } finally {
      importing = false
    }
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

<section class="settings-section" aria-labelledby="settings-appearance">
  <h3 id="settings-appearance">Appearance</h3>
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
  <label class="setting-row">
    <span class="setting-label">Interface font</span>
    <select value={settings.uiFont} aria-disabled={busy}
      onchange={event => {
        const select = event.currentTarget
        if (busy) select.value = settings.uiFont
        else void settings.setUIFont(select.value)
      }}>
      {#each uiChoices as font (font)}<option value={font}>{label(font)}</option>{/each}
    </select>
  </label>
</section>

<section class="settings-section" aria-labelledby="settings-editor">
  <h3 id="settings-editor">Editor</h3>
  <label class="setting-row">
    <span class="setting-label">Editor font</span>
    <select value={settings.appearance.fontFamily} aria-disabled={busy}
      onchange={event => {
        const select = event.currentTarget
        if (busy) select.value = settings.appearance.fontFamily
        else void settings.save({ fontFamily: select.value })
      }}>
      {#each editorChoices as font (font)}<option value={font}>{label(font)}</option>{/each}
    </select>
  </label>
  {#each metrics as { key, min, max, step } (key)}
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
  {/each}
  <p class="type-sample" dir="auto" aria-label="Font preview">
    The quick brown fox · ދިވެހި ބަސް ލިޔުމަށް
  </p>
</section>

<section class="settings-section" aria-labelledby="settings-fonts">
  <div class="section-heading">
    <h3 id="settings-fonts">Custom fonts</h3>
    <div class="font-actions">
      <button type="button" class="ghost" aria-expanded={adding} onclick={() => {
        if (adding) adding = false
        else void showAdd()
      }}><Plus size={14} strokeWidth={1.75} />{t('addFont')}</button>
      <input type="file" hidden accept=".ttf,.otf,.woff2,.woff" bind:this={picker} onchange={() => void importFile()} />
      <button type="button" class="ghost" aria-disabled={busy}
        onclick={() => { if (!busy) picker.click() }}><Upload size={14} strokeWidth={1.75} />{t('importFont')}</button>
    </div>
  </div>
  {#if adding}
    <form class="add-font" onsubmit={addName}>
      <input bind:this={nameInput} dir="auto" aria-label={t('installedFont')} placeholder={t('installedFont')} bind:value={customName} required />
      <button type="submit" class="primary" disabled={!customName.trim() || busy}>{t('add')}</button>
    </form>
  {/if}
  {#if added.length}
    <ul class="font-list">
      {#each added as font (font)}<li style:font-family={'"' + font + '"'}>{font}</li>{/each}
    </ul>
  {:else}
    <p class="setting-hint">Add an installed font by name, or import a TTF, OTF or WOFF2 file.</p>
  {/if}
  {#if fontError}<p class="error" role="alert">{t(fontError)}</p>{/if}
</section>

<section class="settings-section" aria-labelledby="settings-media">
  <div class="section-heading">
    <h3 id="settings-media">Media</h3>
    <button type="button" class="ghost" disabled={!studio.folder || mediaLoading || mediaBusy}
      onclick={() => void loadMedia()}><RefreshCw size={13} strokeWidth={1.75} />{t('refresh')}</button>
  </div>
  {#if !studio.folder}
    <p class="setting-hint">Open a folder to manage vault media.</p>
  {:else if mediaLoading && !mediaItems.length}
    <p class="setting-hint" role="status">Loading media…</p>
  {:else if !mediaItems.length}
    <p class="setting-hint">No media files in assets/.</p>
  {:else}
    <ul class="media-list" aria-label="Vault media">
      {#each mediaItems as item (item.path)}
        {@const refCount = item.documentIds?.length ?? 0}
        <li class="media-row">
          <span class="media-thumb" aria-hidden="true">
            {#if item.kind === 'image'}
              <img src={'/fusedocs-media/' + encodeMediaPath(item.path)} alt="" loading="lazy" />
            {:else if item.kind === 'video'}
              <Film size={15} strokeWidth={1.75} />
            {:else}
              <Music size={15} strokeWidth={1.75} />
            {/if}
          </span>
          <span class="media-info">
            <bdi class="media-name" title={item.path}>{item.name}</bdi>
            <small class="media-meta" title={mediaUsageTitle(item)}>
              {formatBytes(item.size)} · {item.kind} ·
              {#if item.orphan}<span class="media-orphan">Unused</span>{:else}Used ({refCount}){/if}
            </small>
          </span>
          {#if confirmingMedia === item.path}
            <span class="media-confirm">
              <button type="button" class="ghost" disabled={mediaBusy} onclick={() => { confirmingMedia = null }}>{t('cancel')}</button>
              <button type="button" class="danger" disabled={mediaBusy}
                title={item.orphan ? 'Delete unused file' : `Used by ${refCount} document(s). Delete anyway`}
                onclick={() => void removeMedia(item)}>{item.orphan ? t('delete') : 'Delete anyway'}</button>
            </span>
          {:else}
            <button type="button" class="ghost icon" disabled={mediaBusy}
              title={item.orphan ? 'Delete media' : `Delete media (${mediaUsageTitle(item)})`}
              aria-label={t('delete') + ' · ' + item.name}
              onclick={() => { confirmingMedia = item.path }}>
              <Trash2 size={14} strokeWidth={1.75} />
            </button>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
  {#if mediaError}<p class="error" role="alert">{mediaError}</p>{/if}
</section>
{#if settings.error}<p class="error" role="alert">{settings.error}</p>{/if}

<style>
  .setting-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 15rem);
    align-items: center;
    gap: 12px;
    min-block-size: 36px;
  }
  .setting-row > select, .setting-row > .segmented, .setting-row > .stepper { justify-self: stretch; }
  .setting-label { color: var(--ink); }
  .segmented {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 2px;
    padding: 2px;
    border-radius: 8px;
    background: var(--pill);
  }
  .segmented button { min-block-size: 28px; padding-inline: 6px; gap: 5px; border-radius: 6px; font-size: .8125rem; }
  .segmented button[aria-pressed="true"] { background: var(--paper); color: var(--ink); box-shadow: var(--raise-1); }
  .stepper {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) 32px;
    align-items: center;
    border: 1px solid var(--field-line);
    border-radius: 8px;
    background: var(--surface);
  }
  .stepper input {
    inline-size: 100%;
    border: 0 !important;
    background: transparent !important;
    text-align: center;
    font-variant-numeric: tabular-nums;
    appearance: textfield;
  }
  .stepper input::-webkit-inner-spin-button { appearance: none; }
  .stepper button { inline-size: 32px; min-block-size: 30px; border-radius: 7px; }
  .stepper button[aria-disabled="true"] { opacity: .45; }
  .type-sample {
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--chrome);
    font-family: var(--writing-font);
    font-size: min(var(--writing-size), 26px);
    line-height: var(--writing-leading);
    overflow-wrap: anywhere;
  }
  .font-actions, .add-font { display: flex; align-items: center; gap: 4px; }
  .font-actions button { min-block-size: 28px; padding-inline: 8px; color: var(--muted); font-size: .8125rem; }
  .add-font input { flex: 1; }
  .font-list { display: flex; flex-wrap: wrap; gap: 6px; margin: 0; padding: 0; list-style: none; }
  .font-list li { padding: 3px 10px; border: 1px solid var(--line); border-radius: 999px; font-size: .875rem; }
  .setting-hint { color: var(--muted); font-size: .8125rem; }
  .media-list {
    display: grid;
    margin: 0;
    padding: 0;
    list-style: none;
    max-block-size: 240px;
    overflow: auto;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--chrome);
  }
  .media-row {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 7px 10px;
    min-inline-size: 0;
  }
  .media-row + .media-row { border-block-start: 1px solid var(--line); }
  .media-thumb {
    flex: none;
    inline-size: 32px;
    block-size: 32px;
    display: grid;
    place-items: center;
    overflow: hidden;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--surface);
    color: var(--muted);
  }
  .media-thumb img { inline-size: 100%; block-size: 100%; object-fit: cover; display: block; }
  .media-info { flex: 1; min-inline-size: 0; display: grid; gap: 1px; }
  .media-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: .8125rem; font-weight: 500; }
  .media-meta { color: var(--muted); font-size: .75rem; font-variant-numeric: tabular-nums; }
  .media-orphan { color: var(--quiet); }
  .media-confirm { display: flex; align-items: center; gap: 4px; flex: none; }
  .media-confirm button { min-block-size: 26px; padding-inline: 8px; font-size: .75rem; }
  @media (max-width: 520px) { .setting-row { grid-template-columns: minmax(0, 1fr); gap: 6px; } }
</style>
