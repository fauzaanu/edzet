<script lang="ts">
  import mark from '../../../../build/icons/edzet.svg?inline'
  import { syncWinChrome } from '../core/winChrome'
  import { settings } from '../stores/settings.svelte'

  let { title }: { title?: string } = $props()
  let bar: HTMLElement
  const theme = $derived(settings.appearance.theme)

  $effect(() => {
    // A newly detached window must not reset the app-wide nativeTheme to
    // the initial light default while its saved preferences are loading.
    if (!settings.loaded) return
    const source = theme
    const sync = () => syncWinChrome(source, getComputedStyle(bar))
    sync()
    if (source !== 'system') return
    const scheme = matchMedia('(prefers-color-scheme: dark)')
    scheme.addEventListener('change', sync)
    return () => scheme.removeEventListener('change', sync)
  })
</script>

<header class="win-titlebar" bind:this={bar}>
  <div class="caption">
    <img src={mark} width="20" height="20" alt="" draggable="false" />
    <span>Edzet</span>
    {#if title}
      <span class="seam" aria-hidden="true"></span>
      <bdi dir="auto">{title}</bdi>
    {/if}
  </div>
</header>

<style>
  .win-titlebar {
    block-size: var(--win-titlebar-h);
    min-inline-size: 0;
    background: var(--chrome);
    color: var(--ink);
    border-block-end: 1px solid var(--line);
    user-select: none;
  }
  .caption {
    display: flex;
    align-items: center;
    gap: 6px;
    block-size: 100%;
    inline-size: max(0px, min(calc(100% - 142px), env(titlebar-area-width, 100%)));
    padding-inline-start: 10px;
    overflow: hidden;
    white-space: nowrap;
    font-size: var(--fs-12);
    font-weight: 600;
  }
  img { flex: none; }
  .seam {
    flex: none;
    inline-size: 1px;
    block-size: 12px;
    margin-inline: 4px;
    background: var(--bezel);
  }
  bdi {
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--muted);
    font-weight: 400;
  }
</style>
