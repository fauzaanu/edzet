<script lang="ts">
  import { Button, IconButton, type Choice } from '../ui'
  import { Folder as FolderIcon, FolderOpen, FolderPlus, PanelLeftClose, PanelRightClose } from '@lucide/svelte'
  import { tick } from 'svelte'
  import { t } from '../i18n.svelte'
  import { layout } from '../stores/layout.svelte'
  import { studio } from '../stores/workspace.svelte'
  import PanelLayoutMenu from './PanelLayoutMenu.svelte'
  import Popover from './Popover.svelte'

  let { layoutOptions, onlayoutaction }: {
    layoutOptions?: readonly Choice<string>[]
    onlayoutaction?: (action: string) => void
  } = $props()

  /** Recent folders that are not already cards, offered in the Add folder flow. */
  const recent = $derived(studio.recentFolders.filter(path => !studio.cards.some(card => card.path === path)))
  const nameOf = (path: string) => path.split('/').at(-1) || path

  /** Collapses the sidebar and hands focus to the reopen button in the top bar. */
  async function collapse() {
    layout.show('files', false)
    await tick()
    document.getElementById('files-toggle')?.focus({ preventScroll: true })
  }
</script>

<!-- The Files dock header: the title, Add folder for the cards below, and the sidebar's own collapse button. -->
<div class="cards-heading">
  <span class="cards-title">Projects</span>
  {#if layoutOptions?.length && onlayoutaction}
    <PanelLayoutMenu label="Projects panel layout" options={layoutOptions} onselect={onlayoutaction} class="projects-layout-trigger" />
  {/if}
  <Popover label={t('addFolder')} title={t('addFolder')} triggerClass="ghost icon add-folder-trigger" width="16rem" disabled={studio.switching}>
    {#snippet trigger()}<FolderPlus size={15} strokeWidth={1.75} aria-hidden="true" />{/snippet}
    {#snippet children(close)}
      <div class="ft-menu">
        <Button variant="plain" class="ft-menu-row" onclick={() => { close(); void studio.openFolder() }}>
          <FolderOpen size={15} strokeWidth={1.75} /><span>{t('chooseFolder')}</span>
        </Button>
        {#if recent.length}
          <hr />
          <span class="ft-menu-label">{t('recentFolders')}</span>
          {#each recent as path (path)}
            <Button variant="plain" class="ft-menu-row" title={path} onclick={() => { close(); void studio.openFolder(path) }}>
              <FolderIcon size={15} strokeWidth={1.75} /><bdi dir="auto">{nameOf(path)}</bdi>
            </Button>
          {/each}
        {/if}
      </div>
    {/snippet}
  </Popover>
  <IconButton class="collapse-files" id="files-collapse" label="Hide files" title="Hide files (⌘\ / Ctrl+\)"
    aria-expanded="true" onclick={() => void collapse()}>
    {#if layout.isRight('files')}
      <PanelRightClose size={15} strokeWidth={1.75} aria-hidden="true" />
    {:else}
      <PanelLeftClose size={15} strokeWidth={1.75} aria-hidden="true" />
    {/if}
  </IconButton>
</div>

<style>
  .cards-heading { flex: 1; min-inline-size: 0; display: flex; align-items: center; gap: 2px; }
  .cards-title { flex: 1; min-inline-size: 0; padding-inline: 6px; color: var(--ink); font-size: var(--fs-14); font-weight: 600; letter-spacing: -.01em; }
  .cards-heading :global(.projects-layout-trigger),
  .cards-heading :global(.add-folder-trigger), .cards-heading :global(.collapse-files) {
    inline-size: var(--h-compact);
    min-block-size: var(--h-compact);
    padding: 0;
    border-radius: var(--r-chip);
    color: var(--muted);
  }
  .cards-heading :global(.projects-layout-trigger:hover),
  .cards-heading :global(.add-folder-trigger:is(:hover, [aria-expanded="true"]):enabled),
  .cards-heading :global(.collapse-files:hover) { background: var(--hover); color: var(--ink); }
  .cards-heading :global([popover]) {
    padding: 6px;
    background: var(--elevated);
    backdrop-filter: none;
    border: 0;
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    cursor: default;
  }
  .ft-menu { display: grid; gap: var(--ui-row-gap); }
  .ft-menu hr { margin: 6px 8px; border: 0; border-block-start: 1px solid var(--line); }
  .ft-menu-label { padding: 6px 8px 4px; color: var(--quiet); font-size: var(--fs-12); font-weight: 500; }
  .ft-menu :global(.ft-menu-row) {
    display: flex;
    align-items: center;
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
  .ft-menu :global(.ft-menu-row svg) { color: var(--muted); }
  .ft-menu :global(.ft-menu-row:is(:hover, :focus-visible):not(:disabled)) { outline: none; background: var(--hover); }
  .ft-menu :global(.ft-menu-row bdi) { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
