<script lang="ts">
  import {
    AlertTriangle,
    AppWindow,
    Check,
    CheckCircle2,
    Code2,
    Copy,
    FolderOpen,
    LoaderCircle,
    Plug,
    RefreshCw,
    Sparkles,
    Terminal,
  } from '@lucide/svelte'
  import { Clipboard } from '@wailsio/runtime'
  import { onDestroy, onMount } from 'svelte'
  import { checkMCPConnection, getMCPSetup, type MCPCheckResult, type MCPSetupInfo } from '../api/workspace'
  import { errorMessage } from '../api/errors'
  import { useModal } from '../components/Modal.svelte'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import {
    buildClientGuide,
    MCP_CLIENTS,
    normalizePlatform,
    resolveExecutablePath,
    type MCPCatalogMode,
    type MCPClientId,
  } from '../mcp/snippets'

  const modal = useModal()
  $effect(() => {
    if (!modal) return
    modal.size = 'wide'
    return () => {
      modal.size = undefined
    }
  })

  let setup = $state<MCPSetupInfo | null>(null)
  let loadingSetup = $state(true)
  let setupError = $state('')

  let checking = $state(false)
  let checkResult = $state<MCPCheckResult | null>(null)
  let checkError = $state('')

  let catalogMode = $state<MCPCatalogMode>('search')
  let activeClient = $state<MCPClientId>('codex')
  let setupMethod = $state<'prompt' | 'manual'>('prompt')

  let copiedKey = $state('')
  let copyAnnouncement = $state('')
  let copyTimer: ReturnType<typeof setTimeout> | undefined

  const platform = $derived(normalizePlatform(setup?.platform))
  const executablePath = $derived(resolveExecutablePath(setup?.executablePath ?? '', platform))
  const openFolders = $derived(setup?.openFolders ?? [])
  const activeFolder = $derived(setup?.activeFolder ?? null)
  const guide = $derived(buildClientGuide(activeClient, { executablePath, platform, catalogMode }))

  async function loadSetup() {
    loadingSetup = true
    setupError = ''
    try {
      setup = await getMCPSetup()
    } catch (cause) {
      setupError = errorMessage(cause)
    } finally {
      loadingSetup = false
    }
  }

  async function runCheck() {
    if (checking) return
    checking = true
    checkError = ''
    try {
      const result = await checkMCPConnection()
      checkResult = result
      // Refresh setup metadata if active folder or executable changed.
      if (result.activeFolder || result.openFolders) {
        setup = setup
          ? {
              ...setup,
              activeFolder: result.activeFolder ?? setup.activeFolder,
              openFolders: result.openFolders ?? setup.openFolders,
              executablePath: result.executablePath || setup.executablePath,
              packaged: result.packaged,
            }
          : setup
      }
    } catch (cause) {
      checkError = errorMessage(cause)
      checkResult = null
    } finally {
      checking = false
    }
  }

  async function copyText(key: string, text: string, label: string) {
    clearTimeout(copyTimer)
    try {
      await Clipboard.SetText(text)
      copiedKey = key
      copyAnnouncement = `${label} copied`
      copyTimer = setTimeout(() => {
        if (copiedKey === key) copiedKey = ''
      }, 2000)
    } catch {
      copyAnnouncement = `Could not copy ${label}`
    }
  }

  function onTabKeydown(event: KeyboardEvent, index: number) {
    let next = index
    if (event.key === 'ArrowRight') next = (index + 1) % MCP_CLIENTS.length
    else if (event.key === 'ArrowLeft') next = (index - 1 + MCP_CLIENTS.length) % MCP_CLIENTS.length
    else if (event.key === 'Home') next = 0
    else if (event.key === 'End') next = MCP_CLIENTS.length - 1
    else return
    event.preventDefault()
    activeClient = MCP_CLIENTS[next].id
    document.getElementById(`mcp-tab-${activeClient}`)?.focus()
  }

  function modeLabel(mode?: string): string {
    if (mode === 'desktop') return 'Desktop'
    if (mode === 'headless') return 'Headless'
    return mode || 'Desktop'
  }

  onMount(() => {
    void loadSetup()
  })

  onDestroy(() => {
    clearTimeout(copyTimer)
  })
</script>

<div class="mcp-modal">
  <p class="intro">
    Use Edzet from your external AI harness while keeping your conversation, login, and model there.
    External MCP calls work with Edzet open or closed headlessly and never start an Edzet chat turn.
  </p>

  <section class="status-card" aria-label="MCP connection status">
    <div class="status-head">
      <div class="status-summary">
        <span class="status-icon" aria-hidden="true">
          {#if loadingSetup}
            <LoaderCircle size={16} strokeWidth={1.75} class="spin" />
          {:else if activeFolder}
            <FolderOpen size={16} strokeWidth={1.75} />
          {:else}
            <AlertTriangle size={16} strokeWidth={1.75} />
          {/if}
        </span>
        <div class="status-text">
          {#if loadingSetup}
            <span class="status-title">Loading workspace details…</span>
          {:else if activeFolder}
            <span class="status-title">
              Active folder: <bdi dir="auto">{activeFolder.name}</bdi>
              <span class="folder-count">· {openFolders.length} {openFolders.length === 1 ? 'folder' : 'folders'} registered</span>
            </span>
            <span class="status-path" dir="auto" title={activeFolder.path}>{activeFolder.path}</span>
          {:else}
            <span class="status-title">No folder open</span>
            <span class="status-path">Open a folder in Edzet so external MCP clients have an active target.</span>
          {/if}
        </div>
      </div>
      <button type="button" class="secondary sm check-btn" disabled={checking || loadingSetup} onclick={() => void runCheck()}>
        {#if checking}
          <LoaderCircle size={14} strokeWidth={1.75} class="spin" />Checking…
        {:else}
          <RefreshCw size={14} strokeWidth={1.75} />Check connection
        {/if}
      </button>
    </div>

    <div class="exe-row">
      <span class="exe-label"><Terminal size={13} strokeWidth={1.75} aria-hidden="true" />Executable</span>
      <code class="exe-path" title={executablePath}>{executablePath}</code>
      <button type="button" class="ghost sm copy-btn" aria-label="Copy executable path"
        onclick={() => void copyText('exe', executablePath, 'Executable path')}>
        {#if copiedKey === 'exe'}
          <Check size={13} strokeWidth={2} />Copied
        {:else}
          <Copy size={13} strokeWidth={1.75} />Copy
        {/if}
      </button>
    </div>

    {#if setup && !setup.packaged}
      <p class="notice-row">
        <AlertTriangle size={14} strokeWidth={1.75} aria-hidden="true" />
        <span>Development build detected. Packaged installs use the installed Edzet app path automatically.</span>
      </p>
    {/if}

    {#if setup?.issue}
      <p class="notice-row warn" role="status">
        <AlertTriangle size={14} strokeWidth={1.75} aria-hidden="true" />
        <span>{setup.issue}</span>
      </p>
    {/if}

    {#if setupError}
      <p class="notice-row error" role="alert">
        <AlertTriangle size={14} strokeWidth={1.75} aria-hidden="true" />
        <span>{setupError}</span>
      </p>
    {/if}

    {#if checkError}
      <p class="check-result error" role="alert">
        <AlertTriangle size={15} strokeWidth={1.75} aria-hidden="true" />
        <span>{checkError}</span>
      </p>
    {:else if checkResult}
      <div class="check-result" class:ok={checkResult.ok} class:warn={!checkResult.ok} role="status">
        {#if checkResult.ok}
          <CheckCircle2 size={15} strokeWidth={1.75} aria-hidden="true" />
        {:else}
          <AlertTriangle size={15} strokeWidth={1.75} aria-hidden="true" />
        {/if}
        <div class="check-body">
          <div class="check-line">
            <strong>{checkResult.ok ? 'Connected' : 'Action needed'}</strong>
            {#if checkResult.connected}
              <span>· {modeLabel(checkResult.mode)}</span>
              <span>· {checkResult.toolCount} direct / {checkResult.totalTools || checkResult.toolCount} total tools</span>
              {#if checkResult.activeFolder}
                <span>· <bdi dir="auto">{checkResult.activeFolder.name}</bdi></span>
              {/if}
            {/if}
          </div>
          {#if checkResult.message}
            <p class="check-msg">{checkResult.message}</p>
          {/if}
          {#if checkResult.guidance}
            <p class="check-guidance">{checkResult.guidance}</p>
          {/if}
        </div>
      </div>
    {/if}
  </section>

  <div class="mode-bar">
    <div class="mode-info">
      <span class="section-title">Catalog mode</span>
      <span class="mode-hint">
        {catalogMode === 'search'
          ? 'Compact core tools + edzet_search_tools (recommended)'
          : 'All Edzet tools listed directly (--full)'}
      </span>
    </div>
    <div class="segmented" role="group" aria-label="Catalog mode">
      <button type="button" class="seg-btn" aria-pressed={catalogMode === 'search'} onclick={() => { catalogMode = 'search' }}>
        Search mode
      </button>
      <button type="button" class="seg-btn" aria-pressed={catalogMode === 'full'} onclick={() => { catalogMode = 'full' }}>
        Full catalog
      </button>
    </div>
  </div>

  <section class="clients-section" aria-label="Client setup instructions">
    <div class="client-tabs" role="tablist" aria-label="External AI clients">
      {#each MCP_CLIENTS as client, index (client.id)}
        <button
          id={`mcp-tab-${client.id}`}
          type="button"
          role="tab"
          class="client-tab"
          aria-selected={activeClient === client.id}
          aria-controls={`mcp-panel-${client.id}`}
          tabindex={activeClient === client.id ? 0 : -1}
          onclick={() => { activeClient = client.id }}
          onkeydown={event => onTabKeydown(event, index)}
        >
          {#if client.id === 'codex' || client.id === 'claude' || client.id === 'antigravity'}
            <ProviderIcon provider={client.id} size={14} />
          {:else if client.id === 't3code'}
            <AppWindow size={14} strokeWidth={1.75} aria-hidden="true" />
          {:else if client.id === 'opencode'}
            <Code2 size={14} strokeWidth={1.75} aria-hidden="true" />
          {:else if client.id === 'pi'}
            <Terminal size={14} strokeWidth={1.75} aria-hidden="true" />
          {:else}
            <Plug size={14} strokeWidth={1.75} aria-hidden="true" />
          {/if}
          <span>{client.shortLabel}</span>
        </button>
      {/each}
    </div>

    <div
      id={`mcp-panel-${guide.id}`}
      class="client-panel"
      role="tabpanel"
      aria-labelledby={`mcp-tab-${guide.id}`}
    >
      <div class="method-row">
        <span class="method-instruction">
          {setupMethod === 'prompt'
            ? guide.promptInstruction
            : 'Run or paste the configuration snippets below.'}
        </span>
        <div class="segmented" role="group" aria-label="Setup method">
          <button
            type="button"
            class="seg-btn"
            aria-pressed={setupMethod === 'prompt'}
            onclick={() => { setupMethod = 'prompt' }}
          >
            Prompt
          </button>
          <button
            type="button"
            class="seg-btn"
            aria-pressed={setupMethod === 'manual'}
            onclick={() => { setupMethod = 'manual' }}
          >
            Manual
          </button>
        </div>
      </div>

      {#if setupMethod === 'prompt'}
        <div class="prompt-card">
          <div class="prompt-head">
            <span class="prompt-label">
              <Sparkles size={13} strokeWidth={1.75} aria-hidden="true" />
              Setup prompt
            </span>
            <button
              type="button"
              class="primary sm copy-btn"
              aria-label={`Copy ${guide.label} setup prompt`}
              onclick={() => void copyText(`prompt-${guide.id}`, guide.prompt, `${guide.label} setup prompt`)}
            >
              {#if copiedKey === `prompt-${guide.id}`}
                <Check size={13} strokeWidth={2} />Copied
              {:else}
                <Copy size={13} strokeWidth={1.75} />Copy prompt
              {/if}
            </button>
          </div>
          <pre class="prompt-body" dir="ltr">{guide.prompt}</pre>
        </div>
      {:else}
        <ol class="steps">
          {#each guide.steps as step, idx (idx)}
            <li>{step}</li>
          {/each}
        </ol>

        <div class="blocks">
          {#each guide.blocks as block (block.id)}
            <div class="code-card">
              <div class="code-head">
                <span class="code-label">{block.label}</span>
                <button
                  type="button"
                  class="ghost sm copy-btn"
                  aria-label={`Copy ${block.label}`}
                  onclick={() => void copyText(block.id, block.code, block.label)}
                >
                  {#if copiedKey === block.id}
                    <Check size={13} strokeWidth={2} />Copied
                  {:else}
                    <Copy size={13} strokeWidth={1.75} />Copy
                  {/if}
                </button>
              </div>
              <pre class="code-pre"><code>{block.code}</code></pre>
            </div>
          {/each}
        </div>
      {/if}

      {#if guide.note}
        <p class="guide-note">{guide.note}</p>
      {/if}
    </div>
  </section>

  <footer class="notes-card">
    <span class="notes-title">Working with folders & headless mode</span>
    <p class="notes-body">
      Call <code>edzet_get_mcp_context</code> first to inspect the active folder and registered <code>openFolders</code>.
      Pass an explicit <code>projectId</code> to pin calls to a folder across desktop folder switches.
      With Edzet desktop open, calls proxy live to the app; with Edzet closed, stdio runs headlessly against your vaults
      (webview-only plugin tools require desktop open).
    </p>
  </footer>

  <span class="sr-only" role="status" aria-live="polite">{copyAnnouncement}</span>
</div>

<style>
  .mcp-modal {
    display: grid;
    gap: 16px;
    padding-block-start: 4px;
  }

  .intro {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-13);
    line-height: 1.5;
  }

  .status-card {
    display: grid;
    gap: 10px;
    padding: 12px 14px;
    border-radius: var(--r-card);
    background: var(--chrome);
    box-shadow: inset 0 0 0 1px var(--line);
  }

  .status-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }

  .status-summary {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    min-inline-size: 0;
    flex: 1 1 260px;
  }

  .status-icon {
    display: grid;
    place-items: center;
    flex: none;
    inline-size: 28px;
    block-size: 28px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--ink);
  }

  .status-text {
    display: grid;
    gap: 2px;
    min-inline-size: 0;
  }

  .status-title {
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 600;
    line-height: 1.35;
  }

  .folder-count {
    font-weight: 400;
    color: var(--muted);
  }

  .status-path {
    color: var(--muted);
    font-size: var(--fs-12);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .check-btn {
    flex: none;
    gap: 6px;
  }

  .exe-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 6px 4px 10px;
    border-radius: var(--r-control);
    background: var(--surface);
    min-inline-size: 0;
  }

  .exe-label {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex: none;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }

  .exe-path {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-12);
    color: var(--ink);
  }

  .notice-row {
    display: flex;
    align-items: flex-start;
    gap: 7px;
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
  }
  .notice-row :global(svg) { flex: none; margin-block-start: 2px; }
  .notice-row.warn { color: var(--warning); }
  .notice-row.error { color: var(--danger); }

  .check-result {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    margin: 0;
    padding: 8px 10px;
    border-radius: var(--r-control);
    background: var(--surface);
    font-size: var(--fs-12);
    line-height: 1.45;
  }
  .check-result :global(svg) { flex: none; margin-block-start: 2px; }
  .check-result.ok { color: var(--ink); }
  .check-result.ok :global(svg) { color: var(--accent); }
  .check-result.warn :global(svg) { color: var(--warning); }
  .check-result.error { color: var(--danger); }

  .check-body { display: grid; gap: 2px; min-inline-size: 0; }
  .check-line { display: flex; flex-wrap: wrap; gap: 4px; align-items: baseline; }
  .check-msg, .check-guidance { margin: 0; color: var(--muted); }

  .mode-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }

  .mode-info {
    display: grid;
    gap: 2px;
  }

  .section-title {
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 600;
  }

  .mode-hint {
    color: var(--muted);
    font-size: var(--fs-12);
  }

  .segmented {
    display: inline-flex;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--chrome);
    box-shadow: inset 0 0 0 1px var(--line);
  }

  .seg-btn {
    min-block-size: 26px;
    padding: 0 10px;
    border: 0;
    border-radius: calc(var(--r-control) - 2px);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }

  .seg-btn:hover:not(:disabled) { color: var(--ink); }
  .seg-btn[aria-pressed='true'] {
    background: var(--surface);
    color: var(--ink);
    box-shadow: 0 1px 2px rgb(0 0 0 / 8%);
  }

  .clients-section {
    display: grid;
    gap: 12px;
  }

  .client-tabs {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    padding-block-end: 8px;
    border-block-end: 1px solid var(--line);
  }

  .client-tab {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-block-size: 30px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }

  .client-tab:hover:not(:disabled) {
    background: var(--hover);
    color: var(--ink);
  }

  .client-tab[aria-selected='true'] {
    background: var(--selection);
    color: var(--ink);
  }

  .client-panel {
    display: grid;
    gap: 12px;
  }

  .method-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }

  .method-instruction {
    color: var(--ink);
    font-size: var(--fs-13);
    line-height: 1.45;
  }

  .prompt-card {
    display: grid;
    border-radius: var(--r-control);
    background: var(--chrome);
    box-shadow: inset 0 0 0 1px var(--line);
    overflow: hidden;
  }

  .prompt-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 8px 6px 12px;
    border-block-end: 1px solid var(--line);
  }

  .prompt-label {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 600;
  }

  .prompt-body {
    margin: 0;
    padding: 12px;
    color: var(--ink);
    font-family: var(--ui-font);
    font-size: var(--fs-13);
    line-height: 1.55;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .steps {
    margin: 0;
    padding-inline-start: 18px;
    display: grid;
    gap: 4px;
    color: var(--ink);
    font-size: var(--fs-13);
    line-height: 1.45;
  }

  .blocks {
    display: grid;
    gap: 10px;
  }

  .code-card {
    display: grid;
    border-radius: var(--r-control);
    background: var(--chrome);
    box-shadow: inset 0 0 0 1px var(--line);
    overflow: hidden;
  }

  .code-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 4px 6px 4px 12px;
    border-block-end: 1px solid var(--line);
  }

  .code-label {
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }

  .copy-btn {
    flex: none;
    gap: 5px;
  }
  .ghost.copy-btn { color: var(--muted); }
  .ghost.copy-btn:hover:not(:disabled) { color: var(--ink); }

  .code-pre {
    margin: 0;
    padding: 10px 12px;
    overflow-x: auto;
    font-size: var(--fs-12);
    line-height: 1.5;
    color: var(--ink);
    direction: ltr;
    text-align: left;
  }

  .guide-note {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.5;
  }

  .notes-card {
    display: grid;
    gap: 4px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--surface);
    box-shadow: inset 0 0 0 1px var(--line);
  }

  .notes-title {
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 600;
  }

  .notes-body {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.5;
  }

  .notes-body code {
    font-size: 11.5px;
    color: var(--ink);
  }

  .sr-only {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  :global(.spin) {
    animation: mcp-spin 1s linear infinite;
  }
  @keyframes mcp-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    :global(.spin) { animation: none; }
  }
</style>
