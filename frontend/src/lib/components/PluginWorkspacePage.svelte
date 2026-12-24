<script lang="ts">
  // A plugin's workspace tab or page: one full-bleed container the plugin
  // fills with its own HTML, CSS, canvas or SVG. It needs no open document.
  // Leaving the tab, or disabling, reloading or removing the plugin, runs the
  // plugin's cleanup and empties the container.
  import { errorMessage } from '../api/errors'
  import { focusUnlessInChat, preserveChatFocusInContainer } from '../ai/chatFocus'
  import { plugins, type WorkspaceTabEntry } from '../plugins/runtime.svelte'

  let { tab }: { tab: WorkspaceTabEntry } = $props()
  let error = $state('')

  function mount(node: HTMLElement, entry: WorkspaceTabEntry) {
    error = ''
    const abort = new AbortController()
    const unmount = preserveChatFocusInContainer(
      node,
      () => plugins.mountWorkspacePage(entry, node, cause => { error = errorMessage(cause) }),
      abort.signal,
    )
    void Promise.resolve().then(() => focusUnlessInChat(node, { preventScroll: true }))
    return {
      destroy() {
        abort.abort()
        unmount()
      },
    }
  }
</script>

<section class="plugin-workspace-page" aria-label={tab.title} data-plugin-page={tab.key}>
  {#if error}<p class="page-error" role="alert" dir="auto">{error}</p>{/if}
  {#key tab}
    <div class="page-host" tabindex="-1" role="region" aria-label={tab.label} dir="auto" use:mount={tab}></div>
  {/key}
</section>

<style>
  .plugin-workspace-page { flex: 1; min-inline-size: 0; min-block-size: 0; display: flex; flex-direction: column;
    background: var(--paper); }
  .page-host { flex: 1; min-inline-size: 0; min-block-size: 0; overflow: auto; outline: none; }
  .page-error { margin: 0; padding: 8px 14px; border-block-end: 1px solid var(--line); color: var(--danger); font-size: var(--fs-13); }
  @media print { .plugin-workspace-page { display: none; } }
</style>
