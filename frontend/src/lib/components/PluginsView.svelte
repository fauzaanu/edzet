<script lang="ts">
  import {
    ArrowLeft, Bot, Download, FolderPlus, GitBranch, HardDrive, Package, Puzzle, RefreshCw, Search, Sparkles, Trash2, Wrench,
  } from '@lucide/svelte'
  import { onDestroy, onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { pluginService, SourceKind, type PluginInfo } from '../api/plugins'
  import { t } from '../i18n.svelte'
  import { hooks, hookState } from '../plugins/core.svelte'
  import { plugins } from '../plugins/runtime.svelte'

  type Tab = 'installed' | 'starters' | 'tools'
  let { onclose, onbuild }: { onclose: () => void; onbuild: () => void } = $props()

  const bundled = (plugin: PluginInfo) => plugin.source === SourceKind.SourceBundled
  let tab = $state<Tab>(plugins.list.some(plugin => !bundled(plugin)) ? 'installed' : 'starters')
  let query = $state('')
  let repo = $state('')
  let ref = $state('')
  /** The action in progress: 'install', 'local', 'reload' or a plugin id. */
  let busy = $state('')
  let error = $state('')
  /** The plugin whose Remove button is waiting for a second click. */
  let confirming = $state('')
  let confirmTimer: ReturnType<typeof setTimeout>
  let view: HTMLElement
  let heading: HTMLHeadingElement
  const titleId = $props.id()

  const sources = {
    [SourceKind.SourceBundled]: { label: 'pluginSourceBundled', icon: Package },
    [SourceKind.SourceCustom]: { label: 'pluginSourceCustom', icon: Bot },
    [SourceKind.SourceGitHub]: { label: 'pluginSourceGitHub', icon: GitBranch },
    [SourceKind.SourceLocal]: { label: 'pluginSourceLocal', icon: HardDrive },
    [SourceKind.$zero]: { label: 'pluginSourceLocal', icon: HardDrive },
  } as const

  const needle = $derived(query.trim().toLowerCase())
  const matches = (...fields: string[]) => !needle || fields.some(field => field.toLowerCase().includes(needle))
  const installed = $derived(plugins.list.filter(plugin => !bundled(plugin)))
  const starters = $derived(plugins.list.filter(bundled))
  const shown = $derived((tab === 'starters' ? starters : installed)
    .filter(plugin => matches(plugin.name, plugin.id, plugin.description, plugin.author)))
  const tools = $derived(plugins.aiTools.filter(tool => matches(tool.name, tool.description, tool.pluginId)))
  const tabs = $derived([
    { id: 'installed', label: t('pluginTabInstalled'), count: installed.length },
    { id: 'starters', label: t('pluginTabStarters'), count: starters.length },
    { id: 'tools', label: t('pluginTabTools'), count: plugins.aiTools.length },
  ] as const)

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
    if (busy) return
    busy = key
    error = ''
    confirming = ''
    try {
      await action()
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      // The registry is the source of truth, including after a failed action.
      await plugins.sync()
      busy = ''
    }
  }

  function install(event: SubmitEvent) {
    event.preventDefault()
    if (!repo.trim()) return
    void run('install', async () => {
      await pluginService.InstallPluginFromGitHub(repo.trim(), ref.trim())
      repo = ref = ''
      tab = 'installed'
    })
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

  /** What a loaded plugin has registered, as short chips. */
  function capabilities(id: string) {
    void hookState.revision
    const own = <T extends { pluginId: string }>(entries: T[]) => entries.filter(entry => entry.pluginId === id)
    const counted = (count: number, one: string, many: string) => count ? [count + ' ' + (count === 1 ? one : many)] : []
    return [
      ...own(plugins.slashCommands).map(command => '/' + command.token),
      ...counted(own(plugins.aiTools).length, 'AI tool', 'AI tools'),
      ...counted(own(plugins.panels).length, 'panel', 'panels'),
      ...counted(own(plugins.mastheadButtons).length, 'button', 'buttons'),
      ...counted(own(plugins.selectionActions).length, 'selection action', 'selection actions'),
      ...counted(own(plugins.exportFormats).length, 'export format', 'export formats'),
      ...counted(hooks.countForPlugin(id), 'hook', 'hooks'),
    ]
  }

  function origin(plugin: PluginInfo) {
    if (plugin.source === SourceKind.SourceGitHub) return plugin.repo + (plugin.ref ? ' @ ' + plugin.ref : '')
    return plugin.source === SourceKind.SourceLocal ? plugin.path : ''
  }

  function parameters(schema: Record<string, unknown>) {
    const properties = schema.properties
    return properties !== null && typeof properties === 'object' ? Object.keys(properties) : []
  }

  const pluginName = (id: string) => plugins.list.find(plugin => plugin.id === id)?.name ?? id

  function keydown(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing) return
    // Escape clears a filled search field first.
    if (event.target instanceof HTMLInputElement && event.target.value) return
    event.preventDefault()
    onclose()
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

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="plugins-view" aria-labelledby={titleId} bind:this={view} onkeydown={keydown}>
  <div class="page">
    <header class="hero">
      <div class="lead">
        <button class="ghost back" type="button" title={t('pluginBackTitle')} onclick={onclose}>
          <ArrowLeft size={15} strokeWidth={1.75} />{t('pluginBack')}
        </button>
        <div class="title">
          <span class="mark" aria-hidden="true"><Puzzle size={20} strokeWidth={1.75} /></span>
          <div>
            <h1 id={titleId} tabindex="-1" bind:this={heading}>{t('plugins')}</h1>
            <p>{t('pluginsIntro')}</p>
          </div>
        </div>
      </div>
      <div class="hero-actions">
        <button class="primary" type="button" title={t('pluginBuildTitle')} onclick={onbuild}>
          <Sparkles size={15} strokeWidth={1.75} />{t('pluginBuild')}
        </button>
        <button type="button" title={t('pluginAddLocalTitle')} disabled={!!busy} onclick={addLocal}>
          <FolderPlus size={15} strokeWidth={1.75} />{t('pluginAddLocal')}
        </button>
        <button class="ghost" type="button" title={t('pluginReloadAllTitle')}
          disabled={!!busy || !plugins.list.some(plugin => plugin.enabled)}
          onclick={() => void run('reload', () => plugins.reloadAll())}>
          <RefreshCw size={15} strokeWidth={1.75} />{t('pluginReloadAll')}
        </button>
      </div>
    </header>

    <form class="install" aria-label={t('pluginInstallLabel')} onsubmit={install}>
      <GitBranch size={15} strokeWidth={1.75} aria-hidden="true" />
      <input class="repo" bind:value={repo} dir="ltr" spellcheck="false" autocomplete="off" autocapitalize="off" maxlength="200"
        aria-label={t('pluginRepo')} placeholder={t('pluginRepoPlaceholder')} disabled={!!busy} />
      <input class="ref" bind:value={ref} dir="ltr" spellcheck="false" autocomplete="off" autocapitalize="off" maxlength="200"
        aria-label={t('pluginRef')} placeholder={t('pluginRefPlaceholder')} disabled={!!busy} />
      <button type="submit" title={t('pluginInstallTitle')} disabled={!!busy || !repo.trim()}>
        <Download size={15} strokeWidth={1.75} />{t(busy === 'install' ? 'pluginInstalling' : 'pluginInstall')}
      </button>
    </form>

    <div class="bar">
      <div class="tabs" role="tablist" aria-label={t('pluginTabs')}>
        {#each tabs as item, index (item.id)}
          <button id={titleId + '-tab-' + item.id} class="ghost" type="button" role="tab" aria-selected={tab === item.id}
            aria-controls={titleId + '-panel'} tabindex={tab === item.id ? 0 : -1}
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

    {#if error || plugins.listError}<p class="alert" role="alert" dir="auto">{error || plugins.listError}</p>{/if}

    <div id={titleId + '-panel'} class="panel" role="tabpanel" aria-labelledby={titleId + '-tab-' + tab}>
      {#if tab === 'tools'}
        <p class="hint">{t('pluginToolsHint')}</p>
        {#if tools.length}
          <ul class="tools">
            {#each tools as tool (tool.key)}
              {@const names = parameters(tool.inputSchema)}
              <li>
                <span class="tool-icon" aria-hidden="true"><Wrench size={15} strokeWidth={1.75} /></span>
                <div class="tool-body">
                  <div class="tool-head">
                    <code dir="ltr">{tool.name}</code>
                    <span class="tool-owner">{t('pluginToolFrom')} <bdi>{pluginName(tool.pluginId)}</bdi></span>
                  </div>
                  <p dir="auto">{tool.description}</p>
                  <div class="chips" dir="ltr">
                    {#each names as name (name)}<span class="chip">{name}</span>{:else}<span class="chip quiet">{t('pluginToolNoArgs')}</span>{/each}
                  </div>
                </div>
              </li>
            {/each}
          </ul>
        {:else}
          <div class="empty">
            <Wrench size={22} strokeWidth={1.5} aria-hidden="true" />
            <strong>{t(needle ? 'pluginNoMatch' : 'pluginToolsNone')}</strong>
            {#if !needle}<p>{t('pluginToolsNoneHint')}</p>{/if}
          </div>
        {/if}
      {:else}
        {#if tab === 'starters'}<p class="hint">{t('pluginStartersHint')}</p>{/if}
        {#if shown.length}
          <ul class="cards">
            {#each shown as plugin (plugin.id)}
              {@const source = sources[plugin.source]}
              {@const state = stateOf(plugin)}
              {@const problem = problemOf(plugin)}
              {@const adds = plugin.enabled && state.tone === 'on' ? capabilities(plugin.id) : []}
              {@const from = origin(plugin)}
              <li class="card" class:enabled={plugin.enabled} aria-busy={busy === plugin.id}>
                <div class="card-head">
                  <span class="tile" aria-hidden="true"><source.icon size={17} strokeWidth={1.75} /></span>
                  <div class="names">
                    <h2><bdi>{plugin.name}</bdi><span class="version" dir="ltr">{plugin.version}</span></h2>
                    <div class="badges">
                      <span class="badge" class:ai={plugin.source === SourceKind.SourceCustom}
                        title={plugin.source === SourceKind.SourceBundled ? t('pluginSourceBundledTitle')
                          : plugin.source === SourceKind.SourceCustom ? t('pluginSourceCustomTitle') : from}>{t(source.label)}</span>
                      <span class="badge state {state.tone}" role="status">{state.label}</span>
                    </div>
                  </div>
                  <button class="switch" type="button" role="switch" aria-checked={plugin.enabled} disabled={!!busy}
                    aria-label={t(plugin.enabled ? 'pluginDisable' : 'pluginEnable') + ' ' + plugin.name}
                    title={t(plugin.enabled ? 'pluginDisable' : 'pluginEnable')}
                    onclick={() => void run(plugin.id, () => pluginService.SetPluginEnabled(plugin.id, !plugin.enabled))}>
                    <span class="knob"></span>
                  </button>
                </div>
                {#if plugin.description}<p class="description" dir="auto">{plugin.description}</p>{/if}
                {#if adds.length}
                  <div class="chips" aria-label={t('pluginCapabilities')}>
                    {#each adds as item (item)}<span class="chip" dir="ltr">{item}</span>{/each}
                  </div>
                {/if}
                {#if problem}<p class="alert" role="alert" dir="auto">{problem}</p>{/if}
                <div class="card-foot">
                  <p class="meta" dir="ltr">
                    {#if plugin.author}<span dir="auto">{t('pluginBy')} {plugin.author}</span>{/if}
                    {#if from}<bdi title={from}>{from}</bdi>{/if}
                    {#if plugin.commit}<code>{plugin.commit.slice(0, 7)}</code>{/if}
                  </p>
                  {#if !bundled(plugin)}
                    {@const github = plugin.source === SourceKind.SourceGitHub}
                    <div class="card-actions">
                      <button class="ghost" type="button" disabled={!!busy} title={t(github ? 'pluginUpdateTitle' : 'pluginReloadTitle')}
                        onclick={() => void run(plugin.id, () => pluginService.UpdatePlugin(plugin.id))}>
                        <RefreshCw size={14} strokeWidth={1.75} />{t(github ? 'pluginUpdate' : 'reload')}
                      </button>
                      <button class="ghost danger" class:confirm={confirming === plugin.id} type="button" disabled={!!busy}
                        title={t(plugin.source === SourceKind.SourceLocal ? 'pluginRemoveLocalTitle' : 'pluginRemoveManagedTitle')}
                        onclick={() => remove(plugin)}>
                        <Trash2 size={14} strokeWidth={1.75} />{t(confirming === plugin.id ? 'pluginRemoveConfirm' : 'pluginRemove')}
                      </button>
                    </div>
                  {/if}
                </div>
              </li>
            {/each}
          </ul>
        {:else if !plugins.listError}
          <div class="empty">
            <Puzzle size={22} strokeWidth={1.5} aria-hidden="true" />
            <strong>{t(needle ? 'pluginNoMatch' : 'pluginNone')}</strong>
            {#if !needle && tab === 'installed'}
              <p>{t('pluginNoneHint')}</p>
              <button class="primary" type="button" title={t('pluginBuildTitle')} onclick={onbuild}>
                <Sparkles size={15} strokeWidth={1.75} />{t('pluginBuild')}
              </button>
            {/if}
          </div>
        {/if}
      {/if}
    </div>

    <p class="note">{t('pluginTrust')}</p>
  </div>
</section>

<style>
  .plugins-view {
    position: absolute;
    z-index: 2;
    inset: 6px;
    overflow: auto;
    border: 1px solid var(--bezel);
    border-radius: 10px;
    background: var(--paper);
    box-shadow: var(--raise-1);
    scrollbar-width: thin;
    scrollbar-color: var(--field-line) transparent;
  }
  .page { display: grid; gap: 18px; max-inline-size: 1120px; margin-inline: auto; padding: 20px clamp(18px, 4vw, 44px) 32px; }

  .hero { display: flex; flex-wrap: wrap; align-items: end; justify-content: space-between; gap: 14px 24px; }
  .lead { display: grid; gap: 12px; min-inline-size: 0; }
  .back { justify-self: start; margin-inline-start: -8px; padding-inline: 8px; color: var(--muted); font-size: .8125rem; }
  .title { display: flex; align-items: center; gap: 12px; }
  .mark {
    display: grid; place-items: center; flex: none; inline-size: 40px; block-size: 40px;
    border-radius: 11px; background: var(--selection); color: var(--accent);
  }
  h1 { font-size: 1.5rem; font-weight: 650; letter-spacing: -.015em; line-height: 1.2; }
  h1:focus-visible { outline: none; }
  .title p { color: var(--muted); font-size: .875rem; }
  .hero-actions { display: flex; flex-wrap: wrap; gap: 6px; }

  .install {
    display: flex; flex-wrap: wrap; align-items: center; gap: 6px; padding: 6px 6px 6px 12px;
    border: 1px solid var(--bezel); border-radius: 10px; background: var(--chrome); color: var(--quiet);
  }
  .install input { background: var(--paper); box-shadow: inset 0 0 0 1px var(--field-line); color: var(--ink); }
  .install .repo { flex: 3 1 14rem; }
  .install .ref { flex: 1 1 9rem; }

  .bar {
    display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 16px;
    border-block-end: 1px solid var(--line);
  }
  .tabs { display: flex; gap: 2px; }
  .tabs button {
    position: relative; min-block-size: 34px; padding-inline: 10px; border-radius: 7px 7px 0 0;
    color: var(--muted); font-size: .875rem;
  }
  .tabs button[aria-selected="true"] { color: var(--ink); font-weight: 600; }
  .tabs button[aria-selected="true"]::after {
    content: ''; position: absolute; inset-inline: 8px; inset-block-end: -1px; block-size: 2px;
    border-radius: 2px; background: var(--accent);
  }
  .count {
    min-inline-size: 18px; padding-inline: 5px; border-radius: 999px; background: var(--pill);
    color: var(--muted); font-size: .6875rem; font-weight: 600; line-height: 18px; font-variant-numeric: tabular-nums;
  }
  .search {
    display: flex; grid-auto-flow: column; align-items: center; gap: 6px; flex: 0 1 15rem; margin-block-end: 6px;
    padding-inline: 9px; border-radius: 7px; background: var(--surface); color: var(--quiet);
  }
  .search:focus-within { box-shadow: 0 0 0 3px var(--selection), 0 0 0 1px var(--focus-ring); }
  .search input { flex: 1; padding-inline: 0; background: transparent; }
  .search input:focus-visible { box-shadow: none; }

  .panel { display: grid; gap: 12px; }
  .hint, .note { color: var(--muted); font-size: .8125rem; }
  .note { padding-block-start: 4px; color: var(--quiet); }
  .alert {
    padding: 8px 11px; border-radius: 8px; overflow-wrap: anywhere; font-size: .8125rem;
    background: color-mix(in srgb, var(--danger) 9%, transparent); color: var(--danger);
  }

  .cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 330px), 1fr)); gap: 12px; margin: 0; padding: 0; list-style: none; }
  .card {
    display: flex; flex-direction: column; gap: 10px; min-inline-size: 0; padding: 14px;
    border: 1px solid var(--bezel); border-radius: 12px; background: var(--elevated); box-shadow: var(--raise-1);
    transition: border-color 120ms ease-out, opacity 120ms ease-out;
  }
  .card.enabled { border-color: color-mix(in srgb, var(--accent) 34%, var(--bezel)); }
  .card[aria-busy="true"] { opacity: .6; }
  .card-head { display: flex; align-items: start; gap: 10px; }
  .tile {
    display: grid; place-items: center; flex: none; inline-size: 34px; block-size: 34px;
    border-radius: 9px; background: var(--surface); color: var(--muted);
  }
  .card.enabled .tile { background: var(--selection); color: var(--accent); }
  .names { flex: 1; display: grid; gap: 5px; min-inline-size: 0; }
  h2 { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 7px; font-size: .9375rem; font-weight: 650; line-height: 1.3; overflow-wrap: anywhere; }
  .version { color: var(--quiet); font-size: .75rem; font-weight: 500; }
  .badges, .chips { display: flex; flex-wrap: wrap; gap: 4px; }
  .badge, .chip {
    display: inline-flex; align-items: center; padding: 1px 7px; border-radius: 999px;
    background: var(--pill); color: var(--muted); font-size: .6875rem; font-weight: 550; line-height: 1.55;
  }
  .badge.ai { background: var(--selection); color: var(--accent); }
  .badge.state { gap: 5px; background: transparent; padding-inline: 2px; }
  .badge.state::before { content: ''; inline-size: 6px; block-size: 6px; border-radius: 50%; background: var(--quiet); }
  .badge.state.on { color: var(--success); }
  .badge.state.on::before { background: var(--success); }
  .badge.state.failed { color: var(--danger); }
  .badge.state.failed::before { background: var(--danger); }
  .chip { border-radius: 6px; font-family: ui-monospace, "SF Mono", Menlo, Consolas, monospace; font-size: .6875rem; font-weight: 500; }
  .chip.quiet { font-family: inherit; color: var(--quiet); }
  .description { color: var(--muted); font-size: .8125rem; line-height: 1.5; overflow-wrap: anywhere; }

  .switch {
    flex: none; justify-content: flex-start; inline-size: 36px; min-block-size: 22px; block-size: 22px; padding: 2px;
    border-radius: 999px; background: var(--field-line); transition: background-color 140ms ease-out;
  }
  .switch:hover:not(:disabled) { background: var(--quiet); }
  .switch[aria-checked="true"], .switch[aria-checked="true"]:hover:not(:disabled) { background: var(--accent-solid); }
  .knob {
    inline-size: 18px; block-size: 18px; border-radius: 50%; background: #fff;
    box-shadow: 0 1px 2px rgb(0 0 0 / 28%); transition: transform 140ms ease-out;
  }
  .switch[aria-checked="true"] .knob { transform: translateX(14px); }

  .card-foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 10px; margin-block-start: auto; }
  .meta { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; min-inline-size: 0; color: var(--quiet); font-size: .75rem; }
  .meta bdi { max-inline-size: 16rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .card-actions { display: flex; gap: 2px; margin-inline: auto -6px; }
  .card-actions button { min-block-size: 26px; padding-inline: 7px; color: var(--muted); font-size: .75rem; }
  .card-actions button.danger:hover:not(:disabled), .card-actions button.confirm { color: var(--danger); }
  .card-actions button.confirm { background: color-mix(in srgb, var(--danger) 10%, transparent); }

  .tools { display: grid; gap: 8px; margin: 0; padding: 0; list-style: none; }
  .tools li {
    display: flex; gap: 12px; padding: 12px 14px; border: 1px solid var(--bezel); border-radius: 12px;
    background: var(--elevated); box-shadow: var(--raise-1);
  }
  .tool-icon {
    display: grid; place-items: center; flex: none; inline-size: 30px; block-size: 30px;
    border-radius: 8px; background: var(--selection); color: var(--accent);
  }
  .tool-body { display: grid; gap: 5px; min-inline-size: 0; }
  .tool-head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 10px; }
  .tool-head code { color: var(--ink); font-size: .875rem; font-weight: 600; }
  .tool-owner { color: var(--quiet); font-size: .75rem; }
  .tool-body p { color: var(--muted); font-size: .8125rem; overflow-wrap: anywhere; }

  .empty {
    display: grid; justify-items: center; gap: 6px; padding: 44px 16px; border: 1px dashed var(--field-line);
    border-radius: 12px; color: var(--quiet); text-align: center;
  }
  .empty strong { color: var(--ink); font-size: .9375rem; font-weight: 600; }
  .empty p { max-inline-size: 30rem; color: var(--muted); font-size: .8125rem; }
  .empty button { margin-block-start: 8px; }

  @media (prefers-reduced-motion: reduce) {
    .card, .switch, .knob { transition: none; }
  }
</style>
