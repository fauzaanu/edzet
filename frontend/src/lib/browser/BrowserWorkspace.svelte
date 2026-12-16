<script lang="ts">
  import { ArrowRight, Globe, Plus } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'
  import BrowserAdBlockBar from './BrowserAdBlockBar.svelte'
  import BrowserAnnotationsPopover from './BrowserAnnotationsPopover.svelte'
  import BrowserFindBar from './BrowserFindBar.svelte'
  import BrowserSetup from './BrowserSetup.svelte'
  import BrowserToolbar from './BrowserToolbar.svelte'
  import BrowserTrailPopover from './BrowserTrailPopover.svelte'
  import BrowserViewBar from './BrowserViewBar.svelte'
  import BrowserViewport from './BrowserViewport.svelte'

  let {
    store = browserStore,
    onswitchtosidepane,
    oncreatefile,
  }: {
    store?: BrowserStore
    onswitchtosidepane?: () => void
    oncreatefile?: (initialUrl?: string) => void | Promise<void>
  } = $props()

  let toolbar = $state<{ focusAddressBar?: () => void }>()
  let quickUrl = $state('')
  let creating = $state(false)

  onMount(() => {
    store.setSurfaceMode('workspace')
    return () => {
      if (store.surfaceMode === 'workspace') {
        store.setSurfaceMode(store.sidePaneOpen ? 'side-pane' : 'hidden')
      }
    }
  })

  async function createBrowserWorkspace(initialUrl?: string) {
    if (creating) return
    creating = true
    try {
      const cleanUrl = initialUrl?.trim() || undefined
      if (oncreatefile) {
        await oncreatefile(cleanUrl)
      } else {
        await store.createBrowserFile({
          title: 'Untitled browser',
          ...(cleanUrl ? { initialUrl: cleanUrl } : {}),
        })
      }
      quickUrl = ''
    } finally {
      creating = false
    }
  }

  function handleQuickOpen(event: SubmitEvent) {
    event.preventDefault()
    void createBrowserWorkspace(quickUrl)
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || store.overlaySuppressed) return
    store.handleKeydown(event, {
      focusAddressBar: () => toolbar?.focusAddressBar?.(),
    })
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section
  class="browser-workspace"
  aria-label="Browser workspace"
  data-browser-surface="workspace"
  onkeydown={handleKeydown}
>
  {#if !store.installed}
    <BrowserSetup {store} />
  {:else if !store.activeFile}
    <div class="browser-empty" data-browser-empty>
      <span class="empty-icon" aria-hidden="true">
        <Globe size={24} strokeWidth={1.5} />
      </span>
      <p class="empty-note">No browser workspace in this folder yet.</p>
      <button
        type="button"
        class="primary lg empty-cta"
        disabled={creating || store.fileLoading}
        onclick={() => void createBrowserWorkspace()}
      >
        <Plus size={16} strokeWidth={1.9} aria-hidden="true" />
        <span>New browser</span>
      </button>

      <form class="quick-url-form" onsubmit={handleQuickOpen}>
        <input
          type="text"
          dir="auto"
          class="quick-url-input"
          placeholder="Or enter a URL to start researching…"
          aria-label="Start a new browser file at URL"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          bind:value={quickUrl}
        />
        <button
          type="submit"
          class="sm icon quick-url-submit"
          disabled={creating || !quickUrl.trim()}
          aria-label="Open URL in new browser file"
          title="Open URL in new browser file"
        >
          <ArrowRight size={14} strokeWidth={1.85} />
        </button>
      </form>

      {#if store.error}
        <p class="error empty-error" role="alert" dir="auto">{store.error}</p>
      {/if}
    </div>
  {:else}
    <BrowserToolbar
      bind:this={toolbar}
      {store}
      surface="workspace"
      onswitchsurface={onswitchtosidepane}
    />
    {#if store.activeToolbarBar === 'adblock'}
      <BrowserAdBlockBar {store} />
    {:else if store.activeToolbarBar === 'view'}
      <BrowserViewBar {store} />
    {/if}
    {#if store.findOpen}
      <BrowserFindBar {store} />
    {/if}
    <div class="browser-stage">
      {#if store.workspaceTrailOpen}
        <aside class="docked-panel docked-left" aria-label="Browser trails">
          <BrowserTrailPopover {store} docked onclose={() => store.closeTrailPanel('workspace')} />
        </aside>
      {/if}
      <BrowserViewport {store} />
      {#if store.commentsPanelOpen}
        <aside class="docked-panel docked-right" aria-label="Page notes">
          <BrowserAnnotationsPopover {store} docked onclose={() => store.closeCommentsPanel()} />
        </aside>
      {/if}
    </div>
  {/if}
</section>

<style>
  .browser-workspace {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    overflow: hidden;
  }

  .browser-stage {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: row;
    overflow: hidden;
  }

  .docked-panel {
    flex: none;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    overflow: hidden;
  }

  .docked-left {
    inline-size: 300px;
    background: var(--chrome);
    border-inline-end: 1px solid var(--line);
  }

  .docked-right {
    inline-size: 320px;
    border-inline-start: 1px solid var(--line);
  }

  .browser-empty {
    flex: 1 1 auto;
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 14px;
    padding: 24px;
    text-align: center;
    background: var(--frame);
  }

  .empty-icon {
    display: grid;
    place-items: center;
    inline-size: 48px;
    block-size: 48px;
    border-radius: var(--r-card);
    background: var(--chrome);
    color: var(--muted);
    box-shadow: var(--raise-1);
  }

  .empty-note {
    margin: 0;
    color: var(--ink);
    font-size: var(--fs-15);
    font-weight: 500;
  }

  .empty-cta {
    gap: 6px;
    font-size: var(--fs-13);
    font-weight: 600;
  }

  .quick-url-form {
    display: flex;
    align-items: center;
    gap: 6px;
    inline-size: min(340px, 100%);
    margin-block-start: 4px;
    padding: 3px 4px 3px 10px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--paper);
    box-shadow: var(--raise-1);
  }
  .quick-url-form:focus-within {
    border-color: var(--focus-ring);
  }

  .quick-url-input {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 28px;
    padding: 0;
    border: 0;
    background: transparent;
    font-size: var(--fs-13);
    color: var(--ink);
  }
  .quick-url-input:focus-visible,
  .quick-url-input:hover {
    border-color: transparent;
    outline: none;
    box-shadow: none;
  }

  .quick-url-submit {
    flex: none;
  }

  .empty-error {
    margin: 0;
    max-inline-size: 28rem;
    font-size: var(--fs-13);
    overflow-wrap: anywhere;
  }

  @media print {
    .browser-workspace {
      display: none;
    }
  }
</style>
