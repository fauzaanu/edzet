<script lang="ts">
  import { Download, FolderPlus, GitBranch, HardDrive, RefreshCw, Trash2 } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { pluginService, SourceKind, type PluginInfo } from '../api/plugins'
  import { t } from '../i18n.svelte'
  import { plugins } from '../plugins/runtime.svelte'

  let repo = $state('')
  let ref = $state('')
  /** The action in progress: 'install', 'local', 'reload' or a plugin id. */
  let busy = $state('')
  let error = $state('')

  onMount(() => { void plugins.sync() })

  async function run(key: string, action: () => Promise<unknown>) {
    if (busy) return
    busy = key
    error = ''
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
    })
  }

  function statusLabel(plugin: PluginInfo) {
    if (!plugin.enabled) return t('pluginDisabled')
    const state = plugins.status[plugin.id]?.state
    return state === 'failed' || plugin.error ? t('pluginFailed') : state === 'loading' ? t('pluginLoading') : t('pluginEnabled')
  }
</script>

<div class="plugins">
  <form class="install" onsubmit={install}>
    <input bind:value={repo} dir="ltr" spellcheck="false" autocomplete="off" autocapitalize="off" maxlength="200"
      aria-label={t('pluginRepo')} placeholder={t('pluginRepoPlaceholder')} disabled={!!busy} />
    <input class="ref" bind:value={ref} dir="ltr" spellcheck="false" autocomplete="off" autocapitalize="off" maxlength="200"
      aria-label={t('pluginRef')} placeholder={t('pluginRefPlaceholder')} disabled={!!busy} />
    <button class="primary" type="submit" title={t('pluginInstallTitle')} disabled={!!busy || !repo.trim()}>
      <Download size={15} />{t(busy === 'install' ? 'pluginInstalling' : 'pluginInstall')}
    </button>
  </form>
  <div class="toolbar">
    <button type="button" title={t('pluginAddLocalTitle')} disabled={!!busy}
      onclick={() => void run('local', () => pluginService.AddLocalPlugin(''))}>
      <FolderPlus size={15} />{t('pluginAddLocal')}
    </button>
    <button class="ghost" type="button" title={t('pluginReloadAllTitle')} disabled={!!busy || !plugins.list.length}
      onclick={() => void run('reload', () => plugins.reloadAll())}>
      <RefreshCw size={15} />{t('pluginReloadAll')}
    </button>
  </div>
  {#if error || plugins.listError}<p class="error" role="alert" dir="auto">{error || plugins.listError}</p>{/if}

  {#if plugins.list.length}
    <ul>
      {#each plugins.list as plugin (plugin.id)}
        {@const local = plugin.source === SourceKind.SourceLocal}
        {@const status = plugins.status[plugin.id]}
        {@const problem = plugin.error || (plugin.enabled ? status?.error : '')}
        <li aria-busy={busy === plugin.id}>
          <div class="summary">
            <div class="heading">
              <strong dir="auto">{plugin.name}</strong>
              <span class="version" dir="ltr">{plugin.version}</span>
              <span class="badge" title={local ? plugin.path : plugin.repo + (plugin.ref ? ' @ ' + plugin.ref : '')}>
                {#if local}<HardDrive size={12} />{t('pluginSourceLocal')}{:else}<GitBranch size={12} />{t('pluginSourceGitHub')}{/if}
              </span>
              <span class="state" class:on={plugin.enabled && !problem} class:failed={!!problem && plugin.enabled}
                role="status">{statusLabel(plugin)}</span>
            </div>
            {#if plugin.description}<p dir="auto">{plugin.description}</p>{/if}
            <p class="meta" dir="ltr">
              {#if plugin.author}<span dir="auto">{t('pluginBy')} {plugin.author}</span>{/if}
              <bdi title={local ? plugin.path : undefined}>{local ? plugin.path : plugin.repo + (plugin.ref ? ' @ ' + plugin.ref : '')}</bdi>
              {#if plugin.commit}<code>{plugin.commit.slice(0, 7)}</code>{/if}
            </p>
            {#if problem}<p class="error" role="alert" dir="auto">{problem}</p>{/if}
          </div>
          <div class="actions">
            <button type="button" role="switch" aria-checked={plugin.enabled} disabled={!!busy}
              aria-label={t(plugin.enabled ? 'pluginDisable' : 'pluginEnable') + ' · ' + plugin.name}
              onclick={() => void run(plugin.id, () => pluginService.SetPluginEnabled(plugin.id, !plugin.enabled))}>
              {t(plugin.enabled ? 'pluginDisable' : 'pluginEnable')}
            </button>
            <button class="ghost" type="button" disabled={!!busy}
              title={t(local ? 'pluginReloadTitle' : 'pluginUpdateTitle')}
              onclick={() => void run(plugin.id, () => pluginService.UpdatePlugin(plugin.id))}>
              <RefreshCw size={14} />{t(local ? 'reload' : 'pluginUpdate')}
            </button>
            <button class="ghost danger" type="button" disabled={!!busy}
              title={t(local ? 'pluginRemoveLocalTitle' : 'pluginRemoveGitHubTitle')}
              onclick={() => void run(plugin.id, () => pluginService.RemovePlugin(plugin.id))}>
              <Trash2 size={14} />{t('pluginRemove')}
            </button>
          </div>
        </li>
      {/each}
    </ul>
  {:else if !plugins.listError}
    <p class="empty">{t('pluginNone')}</p>
  {/if}
  <p class="note">{t('pluginTrust')}</p>
</div>

<style>
  .plugins { display: grid; gap: 10px; }
  .install { display: flex; flex-wrap: wrap; gap: 6px; }
  .install input { flex: 2 1 13rem; }
  .install input.ref { flex: 1 1 8rem; }
  .toolbar { gap: 6px; }
  ul { margin: 0; padding: 0; list-style: none; border: 1px solid var(--bezel); border-radius: 10px; background: var(--glass); box-shadow: var(--sheen); }
  li { display: flex; flex-wrap: wrap; align-items: start; justify-content: space-between; gap: 8px 12px; padding: 10px 12px; }
  li + li { border-block-start: 1px solid var(--bezel); }
  li[aria-busy="true"] { opacity: .6; }
  .summary { flex: 1 1 14rem; display: grid; gap: 3px; min-inline-size: 0; }
  .heading { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .heading strong { font-weight: 650; overflow-wrap: anywhere; }
  .version, .meta, .note, .empty { color: var(--muted); font-size: .8125rem; }
  .badge, .state {
    display: inline-flex; align-items: center; gap: 4px; padding: 1px 7px;
    border-radius: 999px; background: var(--pill); color: var(--muted); font-size: .75rem;
  }
  .state.on { color: var(--accent); }
  .state.failed { color: var(--danger); }
  .summary p { overflow-wrap: anywhere; font-size: .875rem; }
  .meta { display: flex; flex-wrap: wrap; gap: 4px 8px; }
  .meta bdi { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: var(--ui-font); }
  .actions { display: flex; flex-wrap: wrap; gap: 4px; }
  .actions button { min-block-size: 28px; padding-inline: 8px; font-size: .8125rem; }
  .actions button[aria-checked="true"] { color: var(--muted); }
</style>
