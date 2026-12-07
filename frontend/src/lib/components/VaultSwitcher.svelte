<script lang="ts">
  import { ChevronDown, Folder as FolderIcon, FolderOpen, RefreshCw } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { studio } from '../stores/workspace.svelte'
  import Popover from './Popover.svelte'
</script>

<!-- The vault switcher sits in the Files dock header row, in place of its title. -->
<div class="vault">
<Popover label={t('workspaceFolders')} title={studio.folder?.path ?? t('openFolder')}
  triggerClass="ghost vault-switcher" width="16rem" disabled={studio.switching}>
  {#snippet trigger()}
      <bdi class="vault-name">{studio.folder?.name ?? t('folder')}</bdi>
    <ChevronDown class="vault-chevron" size={14} strokeWidth={1.75} aria-hidden="true" />
  {/snippet}
  {#snippet children(close)}
    <div class="ft-menu">
      {#if studio.recentFolders.length}
        <span class="ft-menu-label">{t('recentFolders')}</span>
        {#each studio.recentFolders as path (path)}
          {@const currentVault = path === studio.folder?.path}
          <button class="ft-menu-row" type="button" title={path} aria-current={currentVault ? 'location' : undefined}
            onclick={() => { close(); if (!currentVault) void studio.openFolder(path) }}>
            <FolderIcon size={15} strokeWidth={1.75} /><bdi>{path.split('/').at(-1) || path}</bdi>
          </button>
        {/each}
        <hr />
      {/if}
      <button class="ft-menu-row" type="button" onclick={() => { close(); void studio.openFolder() }}>
        <FolderOpen size={15} strokeWidth={1.75} /><span>{t('openFolder')}</span>
      </button>
      <button class="ft-menu-row" type="button" disabled={studio.switching || !studio.folder}
        onclick={() => { close(); void studio.refreshFolder() }}>
        <RefreshCw size={15} strokeWidth={1.75} /><span>{t('refreshFolder')}</span>
      </button>
    </div>
  {/snippet}
</Popover>
</div>

<style>
  .vault { flex: 1; min-inline-size: 0; display: flex; }
  .vault :global(.vault-switcher) {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 26px;
    justify-content: start;
    gap: 4px;
    padding: 0 6px;
    border-radius: var(--r-control);
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 600;
    letter-spacing: 0;
    text-transform: none;
  }
  .vault :global(.vault-switcher[aria-expanded="true"]) { background: var(--hover); }
  .vault :global(.vault-chevron) { flex: none; color: var(--quiet); }
  .vault :global(.vault-name) { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .vault :global([popover]) {
    padding: 6px;
    background: var(--elevated);
    backdrop-filter: none;
    border: 0;
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    cursor: default;
  }
  .ft-menu { display: grid; gap: 0; }
  .ft-menu hr { margin: 6px 8px; border: 0; border-block-start: 1px solid var(--line); }
  .ft-menu-label { padding: 6px 8px 4px; color: var(--quiet); font-size: var(--fs-12); font-weight: 500; }
  .ft-menu-row {
    display: flex;
    justify-content: start;
    gap: 8px;
    inline-size: 100%;
    min-inline-size: 0;
    min-block-size: var(--h-compact);
    padding: 0 8px;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 400;
  }
  .ft-menu-row :global(svg) { color: var(--muted); }
  .ft-menu-row:is(:hover, :focus-visible):not(:disabled) { outline: none; background: light-dark(rgb(16 24 40 / 6%), rgb(255 255 255 / 8%)); }
  .ft-menu-row[aria-current] { font-weight: 500; }
  .ft-menu-row[aria-current]::after { content: ''; margin-inline-start: auto; inline-size: 6px; block-size: 6px; border-radius: 50%; background: var(--accent-solid); }
  .ft-menu-row bdi { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
