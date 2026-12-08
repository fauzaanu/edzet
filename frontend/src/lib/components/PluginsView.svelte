<script lang="ts">
  import {
    BookOpen, Blocks, FolderKanban, FolderPlus, Gauge, Languages, PenLine, Icon, ListTree, MessageSquareQuote, Palette, Puzzle, RefreshCw, Search, ShieldAlert, Sparkles, Trash2, Type, Wrench,
    type LucideIconNode,
  } from '@lucide/svelte'
  import { onDestroy, onMount, tick } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { pluginService, SourceKind, type PluginInfo } from '../api/plugins'
  import { t } from '../i18n.svelte'
  import { hooks, hookState } from '../plugins/core.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { layout } from '../stores/layout.svelte'

  type Tab = 'installed' | 'starters' | 'tools'
  let { onclose, onbuild }: { onclose: () => void; onbuild: () => void } = $props()

  // Page-local chrome copy (English-only UI). Shared strings stay in i18n.svelte.ts.
  const copy = {
    tabStarters: 'Starters',
    tabTools: 'Tools',
    installGitHub: 'Install GitHub',
    installHeading: 'Install from GitHub',
    addFolder: 'Add Folder',
    reloadAll: 'Reload all plugins',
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
  let tab = $state<Tab>(plugins.list.some(plugin => !bundled(plugin)) ? 'installed' : 'starters')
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
  const glyphs = { callouts: MessageSquareQuote, 'editorial-theme': Type, 'reading-stats': Gauge, 'toc-generator': ListTree, 'html-design': Palette,
    'dhivehi-thaana': Languages, 'plugin-builder': Blocks, 'workspace-organizer': FolderKanban, 'writing-assistant': PenLine } as const
  const glyphOf = (plugin: PluginInfo) =>
    glyphs[plugin.id as keyof typeof glyphs] ?? (plugin.source === SourceKind.SourceCustom ? Sparkles : Puzzle)

  /** A calm, deterministic tile hue per plugin id, chosen from a curated palette. */
  const hues = [214, 262, 326, 22, 168, 142, 192, 288, 4, 44]
  function hueOf(id: string) {
    let hash = 2166136261
    for (let index = 0; index < id.length; index++) hash = Math.imul(hash ^ id.charCodeAt(index), 16777619)
    return hues[(hash >>> 0) % hues.length]
  }

  const needle = $derived(query.trim().toLowerCase())
  const matches = (...fields: string[]) => !needle || fields.some(field => field.toLowerCase().includes(needle))
  const installed = $derived(plugins.list.filter(plugin => !bundled(plugin)))
  const starters = $derived(plugins.list.filter(bundled))
  const shown = $derived((tab === 'starters' ? starters : installed)
    .filter(plugin => matches(plugin.name, plugin.id, plugin.description, plugin.author)))
  const tools = $derived(plugins.aiTools.filter(tool => matches(tool.name, tool.description, tool.pluginId, pluginName(tool.pluginId))))
  const tabs = $derived([
    { id: 'installed', label: t('pluginTabInstalled'), count: installed.length, hint: t('pluginNoneHint') },
    { id: 'starters', label: copy.tabStarters, count: starters.length, hint: t('pluginStartersHint') },
    { id: 'tools', label: copy.tabTools, count: plugins.aiTools.length, hint: t('pluginToolsHint') },
  ] as const)
  const inviting = $derived(tab === 'installed' && !needle && installed.length <= 2)
  const reloadable = $derived(plugins.list.some(plugin => plugin.enabled))

  onMount(() => {
    void plugins.sync()
    heading.focus({ preventScroll: true })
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
      await plugins.sync()
      busy = ''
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

  async function install(event: SubmitEvent) {
    event.preventDefault()
    if (!repo.trim()) return
    const ok = await run('install', async () => {
      await pluginService.InstallPluginFromGitHub(repo.trim(), ref.trim())
      repo = ref = ''
      tab = 'installed'
    })
    if (ok) closeInstall()
  }

  function popoverKey(event: KeyboardEvent) {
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

  function outside(event: PointerEvent) {
    if (!installOpen || !(event.target instanceof Node)) return
    if (installForm?.contains(event.target) || installTrigger?.contains(event.target)) return
    closeInstall(false)
  }

  function addLocal() {
    void run('local', async () => {
      if (await pluginService.AddLocalPlugin('')) tab = 'installed'
    })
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
      ...chip(own(plugins.panels).map(panel => panel.title || panel.dockId), 'panel', 'panels'),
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

  function keydown(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing) return
    // Escape clears a filled search field first.
    if (event.target instanceof HTMLInputElement && event.target.value) return
    event.preventDefault()
    // The view's DOM is gone before its teardown runs, so return focus to the masthead toggle here.
    const restore = view.contains(document.activeElement)
    onclose()
    if (restore) queueMicrotask(() => document.getElementById('plugins-toggle')?.focus())
  }

  function tabKey(event: KeyboardEvent, index: number) {
    const step = event.key === 'ArrowRight' ? 1 : event.key === 'ArrowLeft' ? -1 : 0
    if (!step) return
    event.preventDefault()
    const next = tabs[(index + step + tabs.length) % tabs.length]
    tab = next.id
    document.getElementById(titleId + '-tab-' + next.id)?.focus()
  }
</script>

<svelte:window onpointerdown={outside} />

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="plugins-view" class:comfortable={layout.comfortable} aria-labelledby={titleId} bind:this={view} onkeydown={keydown}>
  <div class="page">
    <header class="head">
      <div class="heading">
        <h1 id={titleId} tabindex="-1" bind:this={heading}>{t('plugins')}</h1>
        <p>{t('pluginsIntro')}</p>
      </div>
      <div class="actions">
        <button class="primary" type="button" title={t('pluginBuildTitle')} onclick={onbuild}>
          <Sparkles size={15} strokeWidth={1.75} />{t('pluginBuild')}
        </button>
        <div class="anchor">
          <button class="secondary" type="button" bind:this={installTrigger} title={copy.installHeading}
            aria-haspopup="dialog" aria-expanded={installOpen} aria-controls={titleId + '-install'} onclick={openInstall}>
            <span class="glyph" aria-hidden="true"><Icon iconNode={githubMark} size={15} strokeWidth={1.75} /></span>{copy.installGitHub}
          </button>
          {#if installOpen}
            <div id={titleId + '-install'} class="install" role="dialog" tabindex="-1" aria-labelledby={titleId + '-install-title'}
              bind:this={installForm} onkeydown={popoverKey}>
              <form onsubmit={install}>
                <h2 id={titleId + '-install-title'}>{copy.installHeading}</h2>
                <label class="field">
                  <span>{t('pluginRepo')}</span>
                  <input bind:this={repoInput} bind:value={repo} dir="ltr" spellcheck="false" autocomplete="off" autocapitalize="off"
                    maxlength="200" placeholder={t('pluginRepoPlaceholder')} disabled={!!busy} />
                </label>
                <label class="field">
                  <span>{t('pluginRef')}<em>{copy.optional}</em></span>
                  <input bind:value={ref} dir="ltr" spellcheck="false" autocomplete="off" autocapitalize="off" maxlength="200"
                    placeholder={copy.refPlaceholder} disabled={!!busy} />
                </label>
                {#if error && failed === 'install'}<p class="alert" role="alert" dir="auto">{error}</p>{/if}
                <div class="install-foot">
                  <button class="ghost" type="button" onclick={() => closeInstall()}>{copy.cancel}</button>
                  <button class="primary" type="submit" title={t('pluginInstallTitle')} disabled={!!busy || !repo.trim()}>
                    {t(busy === 'install' ? 'pluginInstalling' : 'pluginInstall')}
                  </button>
                </div>
              </form>
            </div>
          {/if}
        </div>
        <button class="secondary" type="button" title={t('pluginAddLocalTitle')} disabled={!!busy} onclick={addLocal}>
          <FolderPlus size={15} strokeWidth={1.75} />{copy.addFolder}
        </button>
        <button class="ghost icon reload" class:spinning={busy === 'reload'} type="button" title={copy.reloadAll} aria-label={copy.reloadAll}
          disabled={!!busy || !reloadable} onclick={() => void run('reload', () => plugins.reloadAll())}>
          <RefreshCw size={16} strokeWidth={1.75} />
        </button>
      </div>
    </header>

    <div class="bar">
      <div class="segments" role="tablist" aria-label={t('pluginTabs')}>
        {#each tabs as item, index (item.id)}
          <button id={titleId + '-tab-' + item.id} type="button" role="tab" aria-selected={tab === item.id}
            aria-controls={titleId + '-panel'} tabindex={tab === item.id ? 0 : -1} title={item.hint}
            onclick={() => { tab = item.id }} onkeydown={event => tabKey(event, index)}>
            {item.label}<span class="count">{item.count}</span>
          </button>
        {/each}
      </div>
      <label class="search">
        <Search size={14} strokeWidth={1.75} aria-hidden="true" />
        <input type="search" bind:value={query} dir="auto" spellcheck="false" autocomplete="off"
          aria-label={t('pluginSearch')} placeholder={t('pluginSearch')} />
      </label>
    </div>

    <p class="trust"><ShieldAlert size={14} strokeWidth={1.75} aria-hidden="true" />{t('pluginTrust')}</p>

    {#if (error && failed !== 'install') || plugins.listError}
      <p class="alert" role="alert" dir="auto">{error && failed !== 'install' ? error : plugins.listError}</p>
    {/if}

    <div id={titleId + '-panel'} class="panel" role="tabpanel" aria-labelledby={titleId + '-tab-' + tab}>
      {#if tab === 'tools'}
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
              <li class="row" aria-busy={busy === plugin.id}>
                <span class="tile" style:--hue={hueOf(plugin.id)} aria-hidden="true">
                  {#if github}<Icon iconNode={githubMark} size={18} strokeWidth={1.75} />{:else}<Glyph size={18} strokeWidth={1.75} />{/if}
                </span>
                <div class="body">
                  <div class="name">
                    <h2><bdi>{plugin.name}</bdi></h2>
                    {#if plugin.version}<span class="version" dir="ltr">{plugin.version}</span>{/if}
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
                    {#if adds.length}
                      <span class="chips" aria-label={t('pluginCapabilities')}>
                        {#each adds as item (item.label)}<span class="pill chip" title={item.title}>{item.label}</span>{/each}
                      </span>
                    {/if}
                  </div>
                  {#if problem}<p class="problem" role="alert" dir="auto">{problem}</p>{/if}
                </div>
                <div class="side">
                  {#if !bundled(plugin)}
                    <div class="row-actions" class:held={confirming === plugin.id}>
                      <button class="ghost sm" type="button" disabled={!!busy} title={t(github ? 'pluginUpdateTitle' : 'pluginReloadTitle')}
                        onclick={() => void run(plugin.id, () => pluginService.UpdatePlugin(plugin.id))}>
                        <RefreshCw size={13} strokeWidth={1.75} />{t(github ? 'pluginUpdate' : 'reload')}
                      </button>
                      <button class="ghost sm danger" class:confirm={confirming === plugin.id} type="button" disabled={!!busy}
                        title={t(plugin.source === SourceKind.SourceLocal ? 'pluginRemoveLocalTitle' : 'pluginRemoveManagedTitle')}
                        onclick={() => remove(plugin)}>
                        <Trash2 size={13} strokeWidth={1.75} />{t(confirming === plugin.id ? 'pluginRemoveConfirm' : 'pluginRemove')}
                      </button>
                    </div>
                  {/if}
                  <button class="switch" type="button" role="switch" aria-checked={plugin.enabled} disabled={!!busy}
                    aria-label={t(plugin.enabled ? 'pluginDisable' : 'pluginEnable') + ' ' + plugin.name}
                    title={t(plugin.enabled ? 'pluginDisable' : 'pluginEnable')}
                    onclick={() => void run(plugin.id, () => pluginService.SetPluginEnabled(plugin.id, !plugin.enabled))}></button>
                </div>
              </li>
            {/each}
          </ul>
        {:else if needle && !plugins.listError}
          <div class="empty">
            <span class="empty-icon" aria-hidden="true"><Search size={18} strokeWidth={1.75} /></span>
            <strong>{t('pluginNoMatch')}</strong>
          </div>
        {:else if tab === 'starters' && !plugins.listError}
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
            <button class="secondary" type="button" title={t('pluginBuildTitle')} onclick={onbuild}>
              <Sparkles size={15} strokeWidth={1.75} />{t('pluginBuild')}
            </button>
          </div>
        {/if}
      {/if}
    </div>
  </div>
</section>

<style>
  /* Full-screen studio on the app frame: no outer card, the page fills the window. */
  .plugins-view {
    position: absolute;
    inset: 0;
    z-index: 2;
    overflow: auto;
    background: var(--frame);
    scrollbar-width: thin;
    scrollbar-color: var(--field-line) transparent;
  }
  .page {
    display: flex;
    flex-direction: column;
    padding: 28px clamp(20px, 3vw, 32px) 40px;
  }
  /* Comfortable view: the same page in a centred column. */
  .comfortable .page { max-inline-size: 1040px; margin-inline: auto; padding-block-start: 40px; }

  /* Header: title block left, one row of 32px controls right. */
  .head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 16px 24px; }
  .heading { display: grid; gap: 4px; min-inline-size: 0; }
  h1 { font-size: var(--fs-22); font-weight: 600; letter-spacing: -.015em; line-height: 1.25; }
  h1:focus-visible { outline: none; }
  .heading p { color: var(--muted); font-size: var(--fs-control); line-height: 1.4; }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .actions > button, .anchor > button { block-size: var(--h-control); min-block-size: var(--h-control); }
  .actions .secondary { background: var(--surface); color: var(--ink); }
  .actions .secondary[aria-expanded="true"] { background: color-mix(in srgb, var(--ink) 9%, var(--surface)); }
  .glyph { display: inline-flex; }
  .reload { color: var(--muted); }
  .reload:hover:not(:disabled) { color: var(--ink); }
  .reload.spinning :global(svg) { animation: spin 900ms linear infinite; }
  @keyframes spin { to { rotate: 360deg; } }

  /* GitHub install: compact elevated popover instead of a permanent input wall. */
  .anchor { position: relative; }
  .install {
    position: absolute;
    z-index: 5;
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
  .field input { block-size: var(--h-control); }
  .install-foot { display: flex; justify-content: flex-end; gap: 6px; padding-block-start: 2px; }

  /* Tab row: one segmented control with live counts, search right-aligned. */
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px 16px;
    margin-block-start: 28px;
  }
  .segments {
    display: inline-flex;
    gap: 2px;
    block-size: var(--h-control);
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .segments button {
    gap: 7px;
    min-block-size: 0;
    block-size: 28px;
    padding: 0 12px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-13);
    font-weight: 500;
  }
  .segments button:hover:not([aria-selected="true"]) { background: transparent; color: var(--ink); }
  .segments button[aria-selected="true"] {
    background: light-dark(var(--elevated), color-mix(in srgb, #fff 8%, var(--elevated)));
    color: var(--ink);
    box-shadow: var(--raise-1);
  }
  .count { color: var(--quiet); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .segments button[aria-selected="true"] .count { color: var(--muted); }

  .search {
    display: flex;
    align-items: center;
    gap: 7px;
    inline-size: 240px;
    max-inline-size: 100%;
    block-size: var(--h-control);
    padding-inline: 10px;
    border: 1px solid transparent;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--quiet);
    transition: border-color 120ms var(--ease), box-shadow 120ms var(--ease);
  }
  .search:hover:not(:focus-within) { border-color: var(--line); }
  .search:focus-within { border-color: var(--accent-solid); box-shadow: var(--ring); }
  .search input {
    flex: 1;
    min-block-size: 0;
    block-size: 100%;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--ink);
  }
  .search input:is(:focus-visible, :hover) { border: 0; box-shadow: none; }

  /* Trust note pinned under the tab row at the same place on every tab. */
  .trust {
    display: flex;
    align-items: flex-start;
    gap: 7px;
    margin-block: 14px 16px;
    color: var(--muted);
    font-size: var(--fs-13);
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

  /* Extension list: crisp rows on one paper surface, hairlines between rows. */
  .list {
    margin: 0;
    padding: 0;
    list-style: none;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
    overflow: hidden;
  }
  .row {
    display: grid;
    grid-template-columns: 36px minmax(0, 1fr) auto;
    align-items: center;
    gap: 14px;
    min-block-size: 64px;
    padding: 14px 16px;
    transition: background-color 120ms var(--ease), opacity 120ms var(--ease);
  }
  .row + .row { border-block-start: 1px solid var(--line); }
  .row:hover { background: color-mix(in srgb, var(--hover) 60%, transparent); }
  .row[aria-busy="true"] { opacity: .6; }
  .tile {
    display: grid;
    place-items: center;
    align-self: start;
    inline-size: 36px;
    block-size: 36px;
    border-radius: 8px;
    background: light-dark(hsl(var(--hue) 75% 50% / 12%), hsl(var(--hue) 70% 60% / 15%));
    color: light-dark(hsl(var(--hue) 60% 38%), hsl(var(--hue) 80% 74%));
  }
  .body { display: grid; gap: 3px; min-inline-size: 0; }
  .name { display: flex; align-items: baseline; gap: 8px; min-inline-size: 0; }
  h2 {
    min-inline-size: 0;
    overflow: hidden;
    color: var(--ink);
    font-size: 14px;
    font-weight: 600;
    line-height: 1.35;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .version { flex: none; color: var(--quiet); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .state { flex: none; font-size: var(--fs-12); font-weight: 500; }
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
  .source { display: inline-flex; align-items: center; gap: 6px; color: var(--quiet); font-size: var(--fs-12); white-space: nowrap; }
  .sep { color: var(--field-line); }
  .chips { display: flex; flex-wrap: wrap; gap: 4px; }
  .chip { cursor: default; }
  .problem { margin-block-start: 4px; color: var(--danger); font-size: var(--fs-12); overflow-wrap: anywhere; }

  .side { display: flex; align-items: center; gap: 12px; }
  .row-actions { display: flex; gap: 2px; opacity: 0; transition: opacity 120ms var(--ease); }
  .row:hover .row-actions, .row-actions:focus-within, .row-actions.held { opacity: 1; }
  .row-actions button { gap: 5px; padding-inline: 8px; color: var(--muted); font-size: var(--fs-12); }
  .row-actions button:hover:not(:disabled) { color: var(--ink); }
  .row-actions button.danger:hover:not(:disabled), .row-actions button.confirm { color: var(--danger); }
  .row-actions button.confirm { background: var(--danger-tint); }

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
    border-radius: 8px;
    background: var(--accent-tint);
    color: var(--accent);
  }
  .invite-body { display: grid; gap: 2px; min-inline-size: 0; }
  .invite strong { font-size: 14px; font-weight: 600; }
  .invite p { color: var(--muted); font-size: var(--fs-13); }
  .invite button { background: var(--surface); color: var(--ink); }

  /* Tools: a real table with hairlines between rows and no outer card. */
  .table-scroll { overflow-x: auto; }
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
    font-size: 11.5px;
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
    border-radius: 8px;
    background: var(--surface);
    color: var(--muted);
  }
  .empty strong { color: var(--ink); font-size: 14px; font-weight: 600; }
  .empty p { max-inline-size: 30rem; color: var(--muted); font-size: var(--fs-13); }

  @media (max-width: 720px) {
    .search { inline-size: 100%; }
    .row-actions { opacity: 1; }
  }
  @media (prefers-reduced-motion: reduce) {
    .row, .row-actions, .search, .install { transition: none; animation: none; }
    .reload.spinning :global(svg) { animation: none; }
  }
</style>
