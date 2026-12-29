<script lang="ts">
  import { BookmarkPlus, Image as ImageIcon, LayoutTemplate, Palette, PaintBucket, Search, SlidersHorizontal } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import {
    listDeckDesigns, listMedia, pickMedia, saveUserDeckDesign,
    type DeckDesignRegistry, type DeckThemeEntry,
  } from '../api/presentations'
  import Modal from '../components/Modal.svelte'
  import Popover from '../components/Popover.svelte'
  import { encodeMediaPath } from '../media'
  import {
    LAYOUTS, LAYOUT_LABELS, effectiveBackground, resolveTheme,
    type Background, type Deck, type LayoutDef, type Slide, type Theme,
  } from './deck'
  import type { DeckEditor } from './editor.svelte'
  import { builtInLayouts } from './layout'

  let {
    editor,
    disabled = false,
    onreport,
    onopentheme,
    onlayout,
  }: {
    editor: DeckEditor
    disabled?: boolean
    onreport: (message: string, failed?: boolean) => void
    onopentheme: () => void
    onlayout: (layoutId: string, layoutDef?: LayoutDef) => void
  } = $props()

  const deck = $derived(editor.deck)
  const slide = $derived(editor.slide)
  const resolved = $derived(resolveTheme(deck.settings.theme))

  // ---------- catalog ----------

  let catalog = $state<DeckDesignRegistry>({ themes: [], layouts: [], starters: [] })
  let themeSearch = $state('')

  async function refreshCatalog() {
    catalog = await listDeckDesigns('')
  }

  onMount(() => { void refreshCatalog() })

  const filteredThemes = $derived.by(() => {
    const q = themeSearch.trim().toLowerCase()
    if (!q) return catalog.themes
    return catalog.themes.filter(t =>
      t.name.toLowerCase().includes(q)
      || t.sourceLabel.toLowerCase().includes(q)
      || (t.description ?? '').toLowerCase().includes(q),
    )
  })

  function sourceWord(source: string): string {
    switch (source) {
      case 'core': return 'Core'
      case 'plugin': return 'Plugin'
      case 'user': return 'Saved'
      case 'vault': return 'Vault'
      default: return source || 'Core'
    }
  }

  function themePreview(theme: Theme) {
    const rt = resolveTheme(theme)
    return {
      surface: rt.roles.surface,
      onSurface: rt.roles.onSurface,
      muted: rt.roles.muted,
      primary: rt.roles.primary,
      secondary: rt.roles.secondary,
      emphasis: rt.roles.emphasis,
    }
  }

  function applyThemeEntry(entry: DeckThemeEntry, close: () => void) {
    editor.applyTheme(entry.theme)
    onreport(`Applied theme ${entry.name}.`)
    close()
  }

  // ---------- save theme modal ----------

  let saveOpen = $state(false)
  let saveName = $state('')
  let saveBusy = $state(false)

  function openSaveTheme() {
    saveName = deck.settings.theme.name ? `${deck.settings.theme.name} Copy` : 'My Theme'
    saveOpen = true
  }

  async function submitSaveTheme(event: SubmitEvent) {
    event.preventDefault()
    const name = saveName.trim()
    if (!name || saveBusy) return
    saveBusy = true
    try {
      const stem = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'custom-theme'
      const pack = {
        ...JSON.parse(JSON.stringify(deck.settings.theme)),
        name,
      }
      await saveUserDeckDesign('themes', stem, JSON.stringify(pack, null, 2))
      await refreshCatalog()
      saveOpen = false
      onreport(`Saved theme "${name}".`)
    } catch (cause) {
      onreport(errorMessage(cause), true)
    } finally {
      saveBusy = false
    }
  }

  // ---------- variants ----------

  const variantOptions = $derived.by(() => {
    const base = [
      { id: 'default', label: 'Light' },
      { id: 'dark', label: 'Dark' },
      { id: 'accent', label: 'Accent' },
    ]
    const known = new Set(['default', 'light', 'dark', 'accent'])
    const extraKeys = Object.keys(deck.settings.theme.variants ?? {}).filter(k => !known.has(k))
    return [
      ...base,
      ...extraKeys.map(k => ({ id: k, label: k.charAt(0).toUpperCase() + k.slice(1) })),
    ]
  })

  const activeVariant = $derived.by(() => {
    if (!slide) return 'default'
    if (slide.variant) return slide.variant
    if (slide.section) {
      const sec = deck.settings.sections?.find(s => s.id === slide.section)
      if (sec?.variant) return sec.variant
    }
    return 'default'
  })

  // ---------- slide background ----------

  const roleChoices = ['surface', 'surfaceAlt', 'primary', 'secondary', 'emphasis'] as const
  const activeBg = $derived<Background | undefined>(effectiveBackground(slide?.background))
  const bgMode = $derived<'theme' | 'solid' | 'gradient' | 'image'>(
    !activeBg ? 'theme'
      : activeBg.type === 'gradient' ? 'gradient'
        : activeBg.type === 'image' ? 'image'
          : 'solid',
  )

  let bgMedia = $state<{ path: string; name: string }[]>([])
  let bgMediaLoading = $state(false)

  async function loadBgMedia() {
    bgMediaLoading = true
    try {
      bgMedia = (await listMedia('image')).map(m => ({ path: m.path, name: m.name }))
    } catch (cause) {
      onreport(errorMessage(cause), true)
    } finally {
      bgMediaLoading = false
    }
  }

  function setBgMode(mode: 'theme' | 'solid' | 'gradient' | 'image') {
    if (mode === 'theme') {
      editor.setSlideBackground(undefined)
      return
    }
    if (mode === 'solid') {
      editor.setSlideBackground({ type: 'solid', color: activeBg?.color || resolved.roles.surface })
      return
    }
    if (mode === 'gradient') {
      editor.setSlideBackground({
        type: 'gradient',
        angle: activeBg?.angle ?? 135,
        stops: activeBg?.stops?.length && activeBg.stops.length >= 2
          ? activeBg.stops
          : [resolved.roles.surface, resolved.roles.surfaceAlt],
      })
      return
    }
    editor.setSlideBackground({
      type: 'image',
      src: activeBg?.src ?? '',
      fit: activeBg?.fit ?? 'cover',
      focus: activeBg?.focus ?? 'center',
      scrim: activeBg?.scrim ?? { color: '#000000', opacity: 0.35 },
    })
    void loadBgMedia()
  }

  function updateBg(patch: Partial<Background>) {
    const base: Background = activeBg ? { ...activeBg } : { type: 'solid', color: resolved.roles.surface }
    editor.setSlideBackground({ ...base, ...patch })
  }

  function updateStop(index: number, value: string) {
    const stops = [...(activeBg?.stops ?? [resolved.roles.surface, resolved.roles.surfaceAlt])]
    stops[index] = value
    updateBg({ type: 'gradient', stops })
  }

  function toggleThirdStop() {
    const stops = [...(activeBg?.stops ?? [resolved.roles.surface, resolved.roles.surfaceAlt])]
    if (stops.length >= 3) stops.splice(2, 1)
    else stops.push(resolved.roles.primary)
    updateBg({ type: 'gradient', stops })
  }

  async function pickBgImage() {
    try {
      const src = await pickMedia('image')
      if (src) updateBg({ type: 'image', src })
    } catch (cause) {
      onreport(errorMessage(cause), true)
    }
  }

  // ---------- layout gallery ----------

  interface LayoutOption {
    id: string
    name: string
    description: string
    group: 'Classic' | 'Declarative' | 'Custom'
    def?: LayoutDef
  }

  const layoutOptions = $derived.by((): LayoutOption[] => {
    const list: LayoutOption[] = []
    const seen = new Set<string>()
    for (const id of LAYOUTS) {
      seen.add(id)
      list.push({
        id,
        name: deck.settings.masters[id]?.name || LAYOUT_LABELS[id] || id,
        description: `Classic ${LAYOUT_LABELS[id] || id} master`,
        group: 'Classic',
      })
    }
    for (const def of builtInLayouts()) {
      seen.add(def.id)
      list.push({
        id: def.id,
        name: def.name,
        description: def.description || def.name,
        group: 'Declarative',
      })
    }
    const customSources: Record<string, LayoutDef> = { ...(deck.settings.layouts ?? {}) }
    for (const entry of catalog.layouts) {
      if (!seen.has(entry.id) && !(entry.id in customSources)) {
        customSources[entry.id] = entry.layout
      }
    }
    for (const [id, def] of Object.entries(customSources)) {
      if (seen.has(id)) continue
      seen.add(id)
      list.push({
        id,
        name: def.name || id,
        description: def.description || def.name || id,
        group: 'Custom',
        def,
      })
    }
    return list
  })
</script>

<div class="design-controls" dir="ltr">
  <Popover label="Themes" title="Browse and apply deck themes" triggerClass="ghost labelled" {disabled} width="25rem">
    {#snippet trigger()}<Palette size={15} strokeWidth={1.75} /><span class="tt-label">Themes</span>{/snippet}
    {#snippet children(close)}
      <div class="gallery-pop">
        <div class="gallery-head">
          <div class="search-box">
            <Search size={13} strokeWidth={1.75} />
            <input type="search" placeholder="Filter themes" aria-label="Filter themes" dir="auto" bind:value={themeSearch} />
          </div>
          <button type="button" class="secondary sm" title="Save current theme as a reusable pack" onclick={() => { close(); openSaveTheme() }}>
            <BookmarkPlus size={14} strokeWidth={1.75} />Save theme
          </button>
        </div>
        <div class="theme-scroll">
          <div class="theme-grid">
            {#each filteredThemes as entry (entry.id)}
              {@const p = themePreview(entry.theme)}
              {@const active = deck.settings.theme.name === entry.name}
              <button type="button" class="theme-card" aria-pressed={active} title={entry.description || entry.name}
                onclick={() => applyThemeEntry(entry, close)}>
                <span class="theme-card-inner">
                  <span class="thumb" style:background={p.surface} style:color={p.onSurface}>
                    <span class="thumb-bar" style:background={p.primary}></span>
                    <span class="thumb-lines" aria-hidden="true">
                      <span class="thumb-line heading" style:background={p.onSurface}></span>
                      <span class="thumb-line body" style:background={p.muted}></span>
                    </span>
                    <span class="thumb-swatches" aria-hidden="true">
                      <span style:background={p.surface}></span>
                      <span style:background={p.primary}></span>
                      <span style:background={p.emphasis}></span>
                      <span style:background={p.secondary}></span>
                    </span>
                  </span>
                  <span class="card-meta">
                    <span class="card-name" dir="auto">{entry.name}</span>
                    <span class="card-source">{sourceWord(entry.source)}</span>
                  </span>
                </span>
              </button>
            {:else}
              <p class="no-themes" role="status">No matching themes</p>
            {/each}
          </div>
        </div>
      </div>
    {/snippet}
  </Popover>

  <button type="button" class="ghost labelled" aria-label="Customize" title="Edit theme colours, fonts, slide size and default transition" {disabled} onclick={onopentheme}>
    <SlidersHorizontal size={15} strokeWidth={1.75} /><span class="tt-label">Customize</span>
  </button>

  {#if slide && !editor.master}
    <span class="tt-sep" aria-hidden="true"></span>

    <div class="variant-seg" role="radiogroup" aria-label="Slide variant">
      {#each variantOptions as opt (opt.id)}
        <button type="button" class="ghost" role="radio" aria-checked={activeVariant === opt.id}
          title={`Apply ${opt.label} variant to this slide`} {disabled}
          onclick={() => editor.setSlideVariant(opt.id === 'default' ? undefined : opt.id)}>
          <bdi dir="auto">{opt.label}</bdi>
        </button>
      {/each}
    </div>

    <Popover label="Background" title="Slide background: solid, gradient or image" triggerClass="ghost labelled" {disabled} width="19rem"
      onopen={() => { if (bgMode === 'image') void loadBgMedia() }}>
      {#snippet trigger()}<PaintBucket size={15} strokeWidth={1.75} /><span class="tt-label">Background</span>{/snippet}
      {#snippet children()}
        <div class="bg-pop">
          <h3>Slide background</h3>
          <div class="bg-modes" role="radiogroup" aria-label="Background type">
            {#each [['theme', 'Theme'], ['solid', 'Solid'], ['gradient', 'Gradient'], ['image', 'Image']] as const as [id, label] (id)}
              <button type="button" class="ghost" role="radio" aria-checked={bgMode === id} onclick={() => setBgMode(id)}>{label}</button>
            {/each}
          </div>

          {#if bgMode === 'solid'}
            <div class="role-row">
              {#each roleChoices as role (role)}
                <button type="button" class="role-chip" class:active={activeBg?.color === role}
                  onclick={() => updateBg({ type: 'solid', color: role })}>
                  <span class="chip-swatch" style:background={resolved.roles[role]}></span>{role}
                </button>
              {/each}
            </div>
            <label class="field-row">
              <span>Custom hex</span>
              <input type="color" value={activeBg?.color?.startsWith('#') ? activeBg.color : resolved.roles.surface}
                onchange={e => updateBg({ type: 'solid', color: e.currentTarget.value })} />
            </label>
          {:else if bgMode === 'gradient'}
            <label class="field-row">
              <span>Angle ({activeBg?.angle ?? 135}°)</span>
              <input type="range" min="0" max="360" step="15" value={activeBg?.angle ?? 135}
                oninput={e => updateBg({ type: 'gradient', angle: Number(e.currentTarget.value) })} />
            </label>
            <div class="stops">
              {#each (activeBg?.stops ?? [resolved.roles.surface, resolved.roles.surfaceAlt]) as stop, i (i)}
                <label class="field-row">
                  <span>Stop {i + 1}</span>
                  <input type="color" value={stop.startsWith('#') ? stop : resolved.roles.surface}
                    onchange={e => updateStop(i, e.currentTarget.value)} />
                </label>
              {/each}
            </div>
            <button type="button" class="ghost sm" onclick={toggleThirdStop}>
              {(activeBg?.stops?.length ?? 2) >= 3 ? 'Remove third stop' : 'Add third stop'}
            </button>
          {:else if bgMode === 'image'}
            <div class="row-actions">
              <button type="button" class="secondary sm" onclick={() => void pickBgImage()}>
                <ImageIcon size={13} strokeWidth={1.75} />Choose image
              </button>
              <button type="button" class="ghost sm" onclick={() => void loadBgMedia()}>Vault images</button>
            </div>
            {#if bgMediaLoading}<p class="muted">Loading</p>{/if}
            {#if bgMedia.length > 0}
              <div class="media-list">
                {#each bgMedia as item (item.path)}
                  <button type="button" class="ghost sm wide" title={item.path}
                    onclick={() => updateBg({ type: 'image', src: encodeMediaPath(item.path) })}>
                    <bdi dir="auto">{item.name}</bdi>
                  </button>
                {/each}
              </div>
            {/if}
            <label class="field-row">
              <span>Fit</span>
              <select value={activeBg?.fit ?? 'cover'} onchange={e => updateBg({ type: 'image', fit: e.currentTarget.value })}>
                <option value="cover">Cover</option>
                <option value="contain">Contain</option>
              </select>
            </label>
            <label class="field-row">
              <span>Focus</span>
              <select value={activeBg?.focus ?? 'center'} onchange={e => updateBg({ type: 'image', focus: e.currentTarget.value })}>
                <option value="center">Center</option>
                <option value="top">Top</option>
                <option value="bottom">Bottom</option>
                <option value="left">Left</option>
                <option value="right">Right</option>
              </select>
            </label>
            <label class="field-row">
              <span>Scrim colour</span>
              <input type="color" value={activeBg?.scrim?.color ?? '#000000'}
                onchange={e => updateBg({ type: 'image', scrim: { color: e.currentTarget.value, opacity: activeBg?.scrim?.opacity ?? 0.35 } })} />
            </label>
            <label class="field-row">
              <span>Scrim ({Math.round((activeBg?.scrim?.opacity ?? 0.35) * 100)}%)</span>
              <input type="range" min="0" max="0.85" step="0.05" value={activeBg?.scrim?.opacity ?? 0.35}
                oninput={e => updateBg({ type: 'image', scrim: { color: activeBg?.scrim?.color ?? '#000000', opacity: Number(e.currentTarget.value) } })} />
            </label>
          {/if}
        </div>
      {/snippet}
    </Popover>

    <Popover label="Layout" title="Switch slide layout" triggerClass="ghost labelled" {disabled} width="26.5rem">
      {#snippet trigger()}<LayoutTemplate size={15} strokeWidth={1.75} /><span class="tt-label">Layout</span>{/snippet}
      {#snippet children(close)}
        <div class="layout-pop">
          <div class="layout-scroll">
            <div class="layout-grid">
              {#each layoutOptions as opt, i (opt.id)}
                {#if opt.group !== layoutOptions[i - 1]?.group}
                  <h3>{opt.group === 'Declarative' ? 'Archetypes' : opt.group}</h3>
                {/if}
                <button type="button" class="layout-card" aria-pressed={slide.layout === opt.id} title={opt.description}
                  onclick={() => { onlayout(opt.id, opt.def); close() }}>
                  <span class="layout-card-inner">
                    <span class="layout-mini" style:background={resolved.roles.surface} style:border-color={resolved.roles.muted}>
                      <svg width="100%" height="100%" viewBox="0 0 80 45" aria-hidden="true">
                    {#if opt.id === 'cover' || opt.id === 'title'}
                      <rect x="28" y="12" width="24" height="3" rx="1.5" fill={resolved.roles.primary} />
                      <rect x="16" y="19" width="48" height="4.5" rx="1.5" fill={resolved.roles.onSurface} opacity="0.85" />
                      <rect x="24" y="27" width="32" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.7" />
                    {:else if opt.id === 'title-content'}
                      <rect x="8" y="7" width="32" height="3.5" rx="1" fill={resolved.roles.primary} />
                      <rect x="8" y="15" width="64" height="2.5" rx="1" fill={resolved.roles.onSurface} opacity="0.75" />
                      <rect x="8" y="21" width="58" height="2.5" rx="1" fill={resolved.roles.onSurface} opacity="0.6" />
                      <rect x="8" y="27" width="62" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.6" />
                      <rect x="8" y="33" width="44" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.45" />
                    {:else if opt.id === 'two-column'}
                      <rect x="8" y="7" width="30" height="3.5" rx="1" fill={resolved.roles.primary} />
                      <rect x="8" y="15" width="29" height="22" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.muted} stroke-width="0.6" opacity="0.85" />
                      <rect x="43" y="15" width="29" height="22" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.muted} stroke-width="0.6" opacity="0.85" />
                    {:else if opt.id === 'section'}
                      <rect x="0" y="0" width="80" height="45" fill={resolved.roles.primary} opacity="0.16" />
                      <rect x="0" y="0" width="8" height="45" fill={resolved.roles.primary} />
                      <rect x="15" y="18" width="42" height="4.5" rx="1.5" fill={resolved.roles.onSurface} opacity="0.85" />
                      <rect x="15" y="26" width="26" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.7" />
                    {:else if opt.id === 'blank'}
                      <rect x="6" y="6" width="68" height="33" rx="2" fill="none" stroke={resolved.roles.muted} stroke-width="0.8" stroke-dasharray="2.5 2" opacity="0.55" />
                    {:else if opt.id === 'agenda'}
                      <rect x="8" y="7" width="28" height="3.5" rx="1" fill={resolved.roles.primary} />
                      <circle cx="11" cy="17" r="2" fill={resolved.roles.primary} />
                      <rect x="17" y="15.8" width="48" height="2.4" rx="1" fill={resolved.roles.onSurface} opacity="0.75" />
                      <circle cx="11" cy="25" r="2" fill={resolved.roles.primary} />
                      <rect x="17" y="23.8" width="42" height="2.4" rx="1" fill={resolved.roles.onSurface} opacity="0.65" />
                      <circle cx="11" cy="33" r="2" fill={resolved.roles.primary} />
                      <rect x="17" y="31.8" width="36" height="2.4" rx="1" fill={resolved.roles.muted} opacity="0.65" />
                    {:else if opt.id === 'statement'}
                      <rect x="12" y="15" width="56" height="5" rx="1.5" fill={resolved.roles.onSurface} opacity="0.85" />
                      <rect x="20" y="23" width="40" height="4" rx="1.5" fill={resolved.roles.primary} opacity="0.85" />
                      <rect x="30" y="31" width="20" height="2" rx="1" fill={resolved.roles.muted} opacity="0.6" />
                    {:else if opt.id === 'stat'}
                      <rect x="7" y="12" width="20" height="22" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.muted} stroke-width="0.5" />
                      <rect x="11" y="17" width="12" height="5" rx="1" fill={resolved.roles.primary} />
                      <rect x="11" y="26" width="12" height="2" rx="1" fill={resolved.roles.muted} />
                      <rect x="30" y="12" width="20" height="22" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.muted} stroke-width="0.5" />
                      <rect x="34" y="17" width="12" height="5" rx="1" fill={resolved.roles.primary} />
                      <rect x="34" y="26" width="12" height="2" rx="1" fill={resolved.roles.muted} />
                      <rect x="53" y="12" width="20" height="22" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.muted} stroke-width="0.5" />
                      <rect x="57" y="17" width="12" height="5" rx="1" fill={resolved.roles.primary} />
                      <rect x="57" y="26" width="12" height="2" rx="1" fill={resolved.roles.muted} />
                    {:else if opt.id === 'quote'}
                      <rect x="10" y="10" width="6" height="6" rx="1.5" fill={resolved.roles.primary} opacity="0.85" />
                      <rect x="10" y="19" width="58" height="3" rx="1" fill={resolved.roles.onSurface} opacity="0.8" />
                      <rect x="10" y="25" width="48" height="3" rx="1" fill={resolved.roles.onSurface} opacity="0.65" />
                      <rect x="10" y="33" width="22" height="2" rx="1" fill={resolved.roles.muted} opacity="0.7" />
                    {:else if opt.id === 'image-start'}
                      <rect x="6" y="7" width="32" height="31" rx="2" fill={resolved.roles.primary} opacity="0.22" stroke={resolved.roles.primary} stroke-width="0.6" />
                      <rect x="43" y="11" width="28" height="3.5" rx="1" fill={resolved.roles.primary} />
                      <rect x="43" y="18" width="30" height="2.5" rx="1" fill={resolved.roles.onSurface} opacity="0.7" />
                      <rect x="43" y="24" width="25" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.65" />
                      <rect x="43" y="30" width="20" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.5" />
                    {:else if opt.id === 'image-end'}
                      <rect x="7" y="11" width="28" height="3.5" rx="1" fill={resolved.roles.primary} />
                      <rect x="7" y="18" width="30" height="2.5" rx="1" fill={resolved.roles.onSurface} opacity="0.7" />
                      <rect x="7" y="24" width="25" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.65" />
                      <rect x="7" y="30" width="20" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.5" />
                      <rect x="42" y="7" width="32" height="31" rx="2" fill={resolved.roles.primary} opacity="0.22" stroke={resolved.roles.primary} stroke-width="0.6" />
                    {:else if opt.id === 'image-full'}
                      <rect x="0" y="0" width="80" height="45" fill={resolved.roles.primary} opacity="0.22" />
                      <rect x="0" y="31" width="80" height="14" fill={resolved.roles.onSurface} opacity="0.55" />
                      <rect x="8" y="35.5" width="38" height="3" rx="1" fill={resolved.roles.surface} />
                    {:else if opt.id === 'cards'}
                      <rect x="7" y="7" width="28" height="3" rx="1" fill={resolved.roles.primary} />
                      <rect x="7" y="14" width="20" height="24" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.muted} stroke-width="0.5" />
                      <circle cx="13" cy="20" r="2.2" fill={resolved.roles.primary} />
                      <rect x="10" y="26" width="14" height="2" rx="1" fill={resolved.roles.onSurface} opacity="0.7" />
                      <rect x="10" y="31" width="10" height="2" rx="1" fill={resolved.roles.muted} opacity="0.6" />
                      <rect x="30" y="14" width="20" height="24" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.muted} stroke-width="0.5" />
                      <circle cx="36" cy="20" r="2.2" fill={resolved.roles.primary} />
                      <rect x="33" y="26" width="14" height="2" rx="1" fill={resolved.roles.onSurface} opacity="0.7" />
                      <rect x="33" y="31" width="10" height="2" rx="1" fill={resolved.roles.muted} opacity="0.6" />
                      <rect x="53" y="14" width="20" height="24" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.muted} stroke-width="0.5" />
                      <circle cx="59" cy="20" r="2.2" fill={resolved.roles.primary} />
                      <rect x="56" y="26" width="14" height="2" rx="1" fill={resolved.roles.onSurface} opacity="0.7" />
                      <rect x="56" y="31" width="10" height="2" rx="1" fill={resolved.roles.muted} opacity="0.6" />
                    {:else if opt.id === 'comparison'}
                      <rect x="8" y="7" width="28" height="3" rx="1" fill={resolved.roles.primary} />
                      <rect x="8" y="14" width="30" height="24" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.primary} stroke-width="0.7" />
                      <rect x="42" y="14" width="30" height="24" rx="2" fill={resolved.roles.surfaceAlt} stroke={resolved.roles.secondary} stroke-width="0.7" />
                    {:else if opt.id === 'timeline'}
                      <rect x="8" y="7" width="28" height="3" rx="1" fill={resolved.roles.primary} />
                      <line x1="14" y1="24" x2="66" y2="24" stroke={resolved.roles.muted} stroke-width="1.2" />
                      <circle cx="16" cy="24" r="3.2" fill={resolved.roles.primary} />
                      <circle cx="40" cy="24" r="3.2" fill={resolved.roles.primary} />
                      <circle cx="64" cy="24" r="3.2" fill={resolved.roles.primary} />
                      <rect x="10" y="31" width="12" height="2" rx="1" fill={resolved.roles.onSurface} opacity="0.65" />
                      <rect x="34" y="31" width="12" height="2" rx="1" fill={resolved.roles.onSurface} opacity="0.65" />
                      <rect x="58" y="31" width="12" height="2" rx="1" fill={resolved.roles.onSurface} opacity="0.65" />
                    {:else if opt.id === 'chart-focus'}
                      <rect x="8" y="7" width="28" height="3" rx="1" fill={resolved.roles.primary} />
                      <rect x="12" y="25" width="9" height="12" rx="1" fill={resolved.roles.primary} opacity="0.55" />
                      <rect x="26" y="18" width="9" height="19" rx="1" fill={resolved.roles.primary} opacity="0.8" />
                      <rect x="40" y="22" width="9" height="15" rx="1" fill={resolved.roles.secondary} opacity="0.75" />
                      <rect x="54" y="14" width="9" height="23" rx="1" fill={resolved.roles.primary} />
                    {:else if opt.id === 'table'}
                      <rect x="8" y="7" width="28" height="3" rx="1" fill={resolved.roles.primary} />
                      <rect x="8" y="14" width="64" height="6" rx="1" fill={resolved.roles.primary} opacity="0.28" />
                      <rect x="8" y="22" width="64" height="5" rx="1" fill={resolved.roles.surfaceAlt} />
                      <rect x="8" y="29" width="64" height="5" rx="1" fill={resolved.roles.surfaceAlt} />
                      <line x1="30" y1="14" x2="30" y2="34" stroke={resolved.roles.muted} stroke-width="0.6" opacity="0.55" />
                      <line x1="52" y1="14" x2="52" y2="34" stroke={resolved.roles.muted} stroke-width="0.6" opacity="0.55" />
                    {:else if opt.id === 'closing'}
                      <rect x="24" y="14" width="32" height="17" rx="3" fill={resolved.roles.primary} opacity="0.16" stroke={resolved.roles.primary} stroke-width="0.8" />
                      <rect x="30" y="20" width="20" height="3.5" rx="1" fill={resolved.roles.primary} />
                      <rect x="33" y="26" width="14" height="2" rx="1" fill={resolved.roles.muted} />
                    {:else}
                      <rect x="8" y="8" width="28" height="3.5" rx="1" fill={resolved.roles.primary} />
                      <rect x="8" y="16" width="64" height="2.5" rx="1" fill={resolved.roles.onSurface} opacity="0.7" />
                      <rect x="8" y="22" width="52" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.6" />
                      <rect x="8" y="28" width="38" height="2.5" rx="1" fill={resolved.roles.muted} opacity="0.45" />
                    {/if}
                      </svg>
                    </span>
                    <span class="layout-name" dir="auto">{opt.name}</span>
                  </span>
                </button>
              {/each}
            </div>
          </div>
        </div>
      {/snippet}
    </Popover>
  {/if}
</div>

{#if saveOpen}
  <Modal title="Save theme" onclose={() => { saveOpen = false }} footer={saveFooter}>
    <form id="save-theme-form" class="save-form" onsubmit={submitSaveTheme}>
      <label>
        Theme name
        <input type="text" dir="auto" required maxlength="80" placeholder="e.g. Coral Editorial" bind:value={saveName} />
      </label>
      <p class="muted">Saves the current deck's colours, typography and motif to your reusable theme gallery.</p>
    </form>
  </Modal>
{/if}

{#snippet saveFooter()}
  <button type="button" onclick={() => { saveOpen = false }}>Cancel</button>
  <button type="submit" form="save-theme-form" class="primary" disabled={saveBusy || !saveName.trim()}>Save theme</button>
{/snippet}

<style>
  .design-controls { display: inline-flex; align-items: center; gap: 2px; }
  .design-controls :global(button.ghost.labelled:hover) { background: var(--pill); color: var(--ink); }
  .design-controls :global(button.ghost.labelled[aria-expanded='true']) { background: var(--selection); color: var(--accent); }
  .variant-seg, .bg-modes {
    display: inline-flex; padding: 2px; gap: 2px;
    border-radius: var(--r-control); background: var(--pill);
  }
  .design-controls :is(.variant-seg, .bg-modes) button.ghost[role="radio"] {
    min-block-size: 24px; padding: 0 6px; border-radius: var(--r-chip); font-size: var(--fs-12); color: var(--muted);
  }
  .design-controls :is(.variant-seg, .bg-modes) button.ghost[aria-checked="true"] {
    background: var(--paper); color: var(--ink); box-shadow: var(--raise-1);
  }
  .bg-modes button { flex: 1; }
  .gallery-pop, .bg-pop, .layout-pop { display: flex; flex-direction: column; gap: 10px; padding: 6px; min-inline-size: 0; }
  h3 { margin: 0; color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .gallery-head { display: flex; align-items: center; gap: 8px; padding-block-end: 10px; border-block-end: 1px solid var(--line); }
  .no-themes { grid-column: 1 / -1; text-align: center; color: var(--muted); font-size: var(--fs-13); }
  .search-box {
    flex: 1; min-inline-size: 0; display: flex; align-items: center; gap: 6px; padding: 0 8px;
    border: 1px solid var(--line); border-radius: var(--r-control); background: var(--surface); color: var(--muted);
  }
  .search-box:focus-within { border-color: var(--field-line); background: var(--paper); }
  .gallery-head .search-box input[type="search"] { flex: 1; min-block-size: 26px; min-inline-size: 0; border: 0; background: transparent; padding: 5px 0; font-size: var(--fs-13); }
  .search-box input:focus, .search-box input:focus-visible { outline: none; box-shadow: none; border-color: transparent; }

  .theme-scroll, .layout-scroll { max-block-size: min(30rem, 60vh); overflow-y: auto; overscroll-behavior: contain; }
  .theme-grid, .layout-grid {
    display: grid; grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px; align-content: start; grid-auto-rows: max-content; padding: 2px;
  }
  .layout-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .layout-grid h3 { grid-column: 1 / -1; }
  .layout-grid h3:not(:first-child) { margin-block-start: 4px; padding-block-start: 10px; border-block-start: 1px solid var(--line); }
  .theme-card, .layout-card {
    display: block; inline-size: 100%; min-inline-size: 0; min-block-size: 0; block-size: auto;
    padding: 6px; border: 1px solid var(--line); border-radius: var(--r-control);
    background: var(--paper); text-align: start; white-space: normal; cursor: pointer;
  }
  :is(.theme-card, .layout-card):hover:not(:disabled) { border-color: var(--field-line); background: var(--surface); }
  :is(.theme-card, .layout-card)[aria-pressed="true"] { background: var(--selection); color: var(--accent); }
  .theme-card-inner, .layout-card-inner { display: flex; flex-direction: column; gap: 6px; inline-size: 100%; }
  .thumb {
    inline-size: 100%; block-size: 86px; flex: none;
    display: flex; flex-direction: column; justify-content: space-between; gap: 6px;
    padding: 8px; border-radius: 4px; box-shadow: var(--raise-1);
  }
  .thumb-bar { display: block; inline-size: 40%; block-size: 4px; border-radius: 2px; }
  .thumb-lines { display: flex; flex-direction: column; gap: 4px; }
  .thumb-line { display: block; border-radius: 2px; }
  .thumb-line.heading { inline-size: 72%; block-size: 4px; opacity: 0.8; }
  .thumb-line.body { inline-size: 52%; block-size: 3px; opacity: 0.55; }
  .thumb-swatches { display: flex; gap: 4px; }
  .thumb-swatches span { inline-size: 12px; block-size: 12px; border-radius: 3px; border: 1px solid rgba(128, 128, 128, 0.25); }
  .card-meta { display: flex; align-items: center; justify-content: space-between; gap: 6px; inline-size: 100%; min-inline-size: 0; flex: none; line-height: 1.3; font-size: var(--fs-12); }
  .card-name, .layout-name { color: var(--ink); font-size: var(--fs-12); font-weight: 500; line-height: 1.4; overflow-wrap: anywhere; }
  .card-source { color: var(--muted); flex: none; font-size: var(--fs-11); background: var(--surface); border-radius: 4px; padding: 1px 4px; }

  .role-row { display: flex; flex-wrap: wrap; gap: 4px; }
  .role-chip {
    display: inline-flex; align-items: center; justify-content: flex-start; gap: 5px;
    min-block-size: 26px; padding: 3px 8px; font-size: var(--fs-12);
    border: 1px solid var(--line); border-radius: var(--r-control); background: var(--paper); color: var(--ink); cursor: pointer;
  }
  .role-chip.active { border-color: color-mix(in srgb, var(--ink) 40%, transparent); background: var(--surface); }
  .chip-swatch { inline-size: 10px; block-size: 10px; border-radius: 2px; border: 1px solid rgba(128, 128, 128, 0.3); }
  .field-row { font-variant-numeric: tabular-nums; display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: var(--fs-12); color: var(--muted); }
  .field-row input[type="range"] { accent-color: var(--accent-solid); }
  .field-row input[type="color"] {
    inline-size: 44px; block-size: 24px; padding: 3px;
    border: 1px solid var(--bezel); border-radius: var(--r-chip); background: var(--paper); cursor: pointer;
  }
  .field-row input::-webkit-color-swatch-wrapper { padding: 0; }
  .field-row input::-webkit-color-swatch { border: 1px solid var(--line); border-radius: 3px; }
  .stops { display: flex; flex-direction: column; gap: 6px; }
  .row-actions { display: flex; gap: 6px; }
  .media-list { display: flex; flex-direction: column; gap: 2px; max-block-size: 8rem; overflow-y: auto; }
  .wide { flex: none; white-space: normal; overflow-wrap: anywhere; inline-size: 100%; justify-content: flex-start; text-align: start; }

  .layout-mini {
    display: block; inline-size: 100%; block-size: 62px; flex: none;
    border-radius: 3px; box-shadow: var(--raise-1); overflow: hidden;
  }
  .layout-mini svg { display: block; inline-size: 100%; block-size: 100%; }

  .save-form { display: flex; flex-direction: column; gap: 10px; }
  .save-form label { display: flex; flex-direction: column; gap: 4px; font-size: var(--fs-13); color: var(--muted); }
  .muted { margin: 0; color: var(--muted); font-size: var(--fs-12); }
</style>
