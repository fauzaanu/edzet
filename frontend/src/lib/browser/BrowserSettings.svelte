<script lang="ts">
  import {
    Bot,
    Check,
    Compass,
    Download,
    Eraser,
    HardDrive,
    MapPin,
    RefreshCw,
    Shield,
    ShieldCheck,
    Trash2,
    TriangleAlert,
    X,
  } from '@lucide/svelte'
  import {
    DEFAULT_ENGINE_DOWNLOAD_BYTES,
    formatBrowserBytes,
    type BrowserAgentSwitchPolicy,
    type BrowserAppearance,
    type BrowserEngineID,
    type BrowserSearchEngine,
    type BrowserViewportPreset,
  } from '../api/browser'
  import Modal from '../components/Modal.svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let { store = browserStore }: { store?: BrowserStore } = $props()

  let uninstallModalOpen = $state(false)
  let deleteSessionOnUninstall = $state(false)
  let confirmingClear = $state(false)
  let clearingData = $state(false)
  let clearNotice = $state('')

  const status = $derived(store.status)
  const settings = $derived(store.settings)
  const adBlock = $derived(store.adBlockStatus)
  const allowlist = $derived(settings.adBlockAllowlist ?? [])
  const multiEngine = $derived(store.engines.length > 1)
  const webkitEngine = $derived(store.engines.find(e => e.id === 'webkit') ?? null)
  const defaultEngineValue = $derived(
    settings.defaultEngine || store.defaultEngine || store.engines[0]?.id || 'chromium',
  )
  const switchPolicy = $derived<BrowserAgentSwitchPolicy>(
    settings.agentEngineSwitchPolicy || store.agentEngineSwitchPolicy || 'automatic',
  )
  const siteEngineEntries = $derived(
    Object.entries(store.siteEnginePreferences ?? settings.siteEnginePreferences ?? {})
      .sort(([a], [b]) => a.localeCompare(b)),
  )
  const busy = $derived(store.installing || store.engineBusy)
  const progress = $derived(store.progress ?? status.progress ?? null)
  const percent = $derived(Math.min(100, Math.max(0, Math.round(progress?.percent ?? 0))))
  const downloadSizeLabel = $derived(formatBrowserBytes(status.downloadSizeBytes || DEFAULT_ENGINE_DOWNLOAD_BYTES))

  const engineStatusLabel = $derived.by(() => {
    if (status.state === 'downloading') return 'Downloading…'
    if (status.state === 'verifying') return 'Verifying SHA-256…'
    if (status.state === 'extracting') return 'Extracting…'
    if (status.state === 'updating') return 'Updating…'
    if (status.state === 'error') return 'Attention needed'
    return store.chromiumInstalled ? 'Installed' : 'Not installed'
  })

  const switchPolicyHelp = $derived.by(() => {
    if (switchPolicy === 'ask') {
      return 'Asks for your confirmation before AI switches a tab\'s browser engine.'
    }
    if (switchPolicy === 'manual') {
      return 'Only you can switch browser engines; AI switching and suggestions are off.'
    }
    return 'Suggests switching on media or compatibility errors and allows AI to switch tabs when needed.'
  })

  const zoomOptions = [0.5, 0.75, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2]

  function openUninstallModal() {
    deleteSessionOnUninstall = false
    uninstallModalOpen = true
  }

  function closeUninstallModal() {
    uninstallModalOpen = false
  }

  async function confirmUninstall() {
    const deleteSessionData = deleteSessionOnUninstall
    closeUninstallModal()
    await store.uninstallEngine({ deleteSessionData })
  }

  export function dismiss() {
    if (!confirmingClear) return false
    confirmingClear = false
    return true
  }

  async function confirmClearBrowsingData() {
    if (clearingData) return
    clearingData = true
    clearNotice = ''
    try {
      const ok = await store.clearBrowsingData()
      confirmingClear = false
      if (ok) clearNotice = 'Cookies, cache, and site storage cleared.'
    } finally {
      clearingData = false
    }
  }
</script>

<div class="browser-settings" data-browser-settings>
  <section class="settings-section" aria-labelledby="browser-engine-heading">
    <h3 id="browser-engine-heading">Browser Engine</h3>
    <p class="helper">
      {#if status.systemManaged}
        Edzet uses Microsoft Edge WebView2 Runtime. Windows manages installation and updates.
      {:else if multiEngine}
        Choose the default browser engine for new tabs. Chromium downloads on demand with SHA-256 verification; WebKit is built into macOS.
      {:else}
        Edzet downloads the embedded Chromium engine on demand into app data and checks its SHA-256 digest before use.
      {/if}
    </p>

    {#if multiEngine}
      <div class="form-grid">
        <label class="field-row">
          <span>Default browser engine</span>
          <select
            aria-label="Default browser engine"
            value={defaultEngineValue}
            onchange={event => void store.updateSettings({ defaultEngine: event.currentTarget.value as BrowserEngineID })}
          >
            {#each store.engines as engine (engine.id)}
              <option value={engine.id}>{engine.displayName}</option>
            {/each}
          </select>
        </label>
      </div>
    {/if}

    <dl class="facts">
      <div>
        <dt>{multiEngine ? 'Chromium status' : 'Status'}</dt>
        <dd>{engineStatusLabel}</dd>
      </div>
      <div>
        <dt>{multiEngine ? 'Chromium version' : 'Engine version'}</dt>
        <dd>{store.chromiumInstalled && status.version ? status.version : status.systemManaged ? 'Unavailable' : `Not installed (~${downloadSizeLabel})`}</dd>
      </div>
      {#if !status.systemManaged}
        <div>
          <dt>Engine disk usage</dt>
          <dd>{formatBrowserBytes(status.diskUsage?.engineBytes ?? 0)}</dd>
        </div>
      {/if}
      <div>
        <dt>Session data disk usage</dt>
        <dd>{formatBrowserBytes(status.diskUsage?.profilesBytes ?? 0)}</dd>
      </div>
    </dl>

    {#if store.installing}
      <div class="progress-block" role="status" aria-live="polite">
        <div class="progress-row">
          <span>{progress?.message || engineStatusLabel}</span>
          <span class="tabular">
            {#if progress && progress.totalBytes > 0}
              {formatBrowserBytes(progress.downloadedBytes)} / {formatBrowserBytes(progress.totalBytes)} · {percent}%
            {:else}
              {percent}%
            {/if}
          </span>
        </div>
        <progress max="100" value={percent}></progress>
      </div>
    {/if}

    {#if store.verifyMessage}
      <p class="status-note" role="status">
        <ShieldCheck size={14} strokeWidth={1.75} />
        <span>{store.verifyMessage}</span>
      </p>
    {/if}

    {#if store.error}
      <p class="error-note" role="alert">
        <TriangleAlert size={14} strokeWidth={1.75} />
        <span dir="auto">{store.error}</span>
      </p>
    {/if}

    <div class="actions">
      {#if status.systemManaged}
        <button type="button" class="sm" onclick={() => void store.refreshStatus()}>
          <RefreshCw size={14} strokeWidth={1.75} />{store.chromiumInstalled ? 'Check version' : 'Check again'}
        </button>
      {:else if store.installing}
        <button type="button" class="sm" onclick={() => void store.cancelInstall()}>
          <X size={14} strokeWidth={1.75} />Cancel
        </button>
      {:else if !store.chromiumInstalled}
        <button type="button" class="primary sm" disabled={busy} onclick={() => void store.installEngine()}>
          <Download size={14} strokeWidth={1.75} />{multiEngine ? 'Download Chromium' : 'Download Engine'}
        </button>
      {:else}
        <button type="button" class="sm" disabled={busy} onclick={() => void store.verifyEngine()}>
          <ShieldCheck size={14} strokeWidth={1.75} />Verify Integrity
        </button>
        {#if store.updateAvailable}
          <button type="button" class="primary sm" disabled={busy} onclick={() => void store.updateEngine()}>
            <RefreshCw size={14} strokeWidth={1.75} />Update Engine
          </button>
        {/if}
        <button type="button" class="sm danger" disabled={busy} onclick={openUninstallModal}>
          <Trash2 size={14} strokeWidth={1.75} />Uninstall Engine
        </button>
      {/if}
    </div>

    {#if multiEngine && webkitEngine}
      <div class="engine-info-card" data-webkit-info>
        <span class="session-icon" aria-hidden="true">
          <Compass size={15} strokeWidth={1.75} />
        </span>
        <div class="session-text">
          <span class="session-title">{webkitEngine.displayName}</span>
          <span class="session-detail">Built into macOS · Separate cookies &amp; storage</span>
        </div>
      </div>
    {/if}
  </section>

  {#if multiEngine}
    <section class="settings-section" aria-labelledby="browser-switching-heading" data-browser-switching-section>
      <h3 id="browser-switching-heading">Engine Switching &amp; Site Choices</h3>

      <div class="form-grid">
        <label class="field-row">
          <span>Agent engine switching</span>
          <select
            aria-label="Agent engine switching"
            value={switchPolicy}
            onchange={event => void store.updateSettings({ agentEngineSwitchPolicy: event.currentTarget.value as BrowserAgentSwitchPolicy })}
          >
            <option value="automatic">Automatic</option>
            <option value="ask">Ask first</option>
            <option value="manual">Manual only</option>
          </select>
        </label>
        <p class="helper tight">{switchPolicyHelp}</p>
      </div>

      <div class="allowlist-block">
        <div class="allowlist-header">
          <div class="allowlist-heading">Remembered site choices</div>
          {#if siteEngineEntries.length > 0}
            <button
              type="button"
              class="ghost sm clear-all-btn"
              onclick={() => void store.clearSiteEnginePreferences()}
            >Clear all</button>
          {/if}
        </div>
        {#if siteEngineEntries.length === 0}
          <p class="helper">No remembered site choices yet. Check Remember for site when switching engines to save a preference.</p>
        {:else}
          <ul class="allowlist" role="list" aria-label="Remembered site engine choices">
            {#each siteEngineEntries as [host, eng] (host)}
              <li class="allowlist-row">
                <span class="allowlist-host" dir="ltr">{host}</span>
                <div class="site-choice-tail">
                  <span class="site-engine-tag">{store.engineDisplayName(eng)}</span>
                  <button
                    type="button"
                    class="ghost sm"
                    title={`Remove remembered engine for ${host}`}
                    onclick={() => void store.setSiteEnginePreference(host, '')}
                  >
                    <X size={13} strokeWidth={1.9} />
                    <span>Remove</span>
                  </button>
                </div>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    </section>
  {/if}

  <section class="settings-section" aria-labelledby="browser-session-heading">
    <h3 id="browser-session-heading">Session &amp; Storage</h3>
    <p class="helper">
      {#if multiEngine}
        Chromium and WebKit keep separate cookies, logins, and site storage. Clearing data wipes both engines. Research trails and annotations live in your vault files.
      {:else}
        Edzet keeps one local persistent browser session for cookies, logins, and site storage. Research trails and annotations live in your vault files.
      {/if}
    </p>

    <div class="session-card">
      <div class="session-meta">
        <span class="session-icon" aria-hidden="true">
          <HardDrive size={15} strokeWidth={1.75} />
        </span>
        <div class="session-text">
          <span class="session-title">Local browser session</span>
          <span class="session-detail">
            {formatBrowserBytes(status.diskUsage?.profilesBytes ?? 0)} stored on disk
          </span>
        </div>
      </div>

      {#if confirmingClear}
        <div class="inline-confirm" role="group" aria-label="Confirm clear browsing data">
          <span class="confirm-copy">Clear cookies, cache, and site storage?</span>
          <div class="confirm-buttons">
            <button
              type="button"
              class="sm"
              disabled={clearingData}
              onclick={() => { confirmingClear = false }}
            >Cancel</button>
            <button
              type="button"
              class="sm danger solid"
              disabled={clearingData}
              onclick={() => void confirmClearBrowsingData()}
            >
              <Eraser size={13} strokeWidth={1.85} />
              <span>{clearingData ? 'Clearing…' : 'Clear data'}</span>
            </button>
          </div>
        </div>
      {:else}
        <button
          type="button"
          class="sm"
          disabled={clearingData}
          onclick={() => {
            clearNotice = ''
            confirmingClear = true
          }}
        >
          <Eraser size={13} strokeWidth={1.75} />
          <span>Clear browsing data</span>
        </button>
      {/if}
    </div>

    {#if clearNotice}
      <p class="status-note" role="status">
        <Check size={14} strokeWidth={2} />
        <span>{clearNotice}</span>
      </p>
    {/if}
  </section>

  <section class="settings-section" aria-labelledby="browser-adblock-heading">
    <h3 id="browser-adblock-heading">Ad Blocker</h3>
    <div class="toggle-row">
      <div class="toggle-copy">
        <span id="browser-adblock-toggle-label" class="toggle-title">
          <Shield size={15} strokeWidth={1.75} />Block ads and trackers
        </span>
        <p class="helper tight">
          Blocks ad networks, trackers, and cosmetic ad containers using Edzet's built-in filter list
          {#if adBlock.ruleCount > 0}
            ({adBlock.ruleCount.toLocaleString()} active rules)
          {/if}.
        </p>
      </div>
      <button
        type="button"
        class="switch"
        role="switch"
        aria-checked={settings.adBlockEnabled}
        aria-labelledby="browser-adblock-toggle-label"
        onclick={() => void store.setAdBlockEnabled(!settings.adBlockEnabled)}
      ></button>
    </div>

    <div class="allowlist-block">
      <div class="allowlist-heading">Paused sites</div>
      {#if allowlist.length === 0}
        <p class="helper">No sites are paused. Pause ad blocking on any site from the toolbar shield menu.</p>
      {:else}
        <ul class="allowlist" role="list" aria-label="Paused ad blocker sites">
          {#each allowlist as host (host)}
            <li class="allowlist-row">
              <span class="allowlist-host" dir="ltr">{host}</span>
              <button
                type="button"
                class="ghost sm"
                title={`Resume ad blocking on ${host}`}
                onclick={() => void store.toggleAdBlockSite(host)}
              >
                <X size={13} strokeWidth={1.9} />
                <span>Resume</span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </section>

  <section class="settings-section" aria-labelledby="browser-annotations-heading">
    <h3 id="browser-annotations-heading">Annotations</h3>
    <div class="toggle-row">
      <div class="toggle-copy">
        <span id="browser-pins-toggle-label" class="toggle-title">
          <MapPin size={15} strokeWidth={1.75} />Show pins on pages by default
        </span>
        <p class="helper tight">
          Display anchored note pins and quote highlights directly on visited pages. You can still toggle quiet view per session from the toolbar.
        </p>
      </div>
      <button
        type="button"
        class="switch"
        role="switch"
        aria-checked={!settings.hideAnnotationPins}
        aria-labelledby="browser-pins-toggle-label"
        onclick={() => void store.toggleHidePins()}
      ></button>
    </div>
  </section>

  <section class="settings-section" aria-labelledby="browser-defaults-heading">
    <h3 id="browser-defaults-heading">Defaults</h3>
    <div class="form-grid">
      <label class="field-row">
        <span>Search engine</span>
        <select
          value={settings.searchEngine}
          onchange={event => void store.updateSettings({ searchEngine: event.currentTarget.value as BrowserSearchEngine })}
        >
          <option value="duckduckgo">DuckDuckGo</option>
          <option value="google">Google</option>
          <option value="bing">Bing</option>
          <option value="kagi">Kagi</option>
          <option value="custom">Custom</option>
        </select>
      </label>

      {#if settings.searchEngine === 'custom'}
        <label class="field-row">
          <span>Custom search URL</span>
          <input
            type="url"
            dir="ltr"
            placeholder="https://example.com/search?q=&#123;query&#125;"
            value={settings.customSearchUrl ?? ''}
            onchange={event => void store.updateSettings({ customSearchUrl: event.currentTarget.value.trim() })}
          />
        </label>
      {/if}

      <label class="field-row">
        <span>Default zoom</span>
        <select
          value={String(settings.defaultZoom || 1)}
          onchange={event => void store.updateSettings({ defaultZoom: Number(event.currentTarget.value) })}
        >
          {#each zoomOptions as factor (factor)}
            <option value={String(factor)}>{Math.round(factor * 100)}%</option>
          {/each}
        </select>
      </label>

      <label class="field-row">
        <span>Default appearance</span>
        <select
          value={settings.defaultAppearance}
          onchange={event => void store.updateSettings({ defaultAppearance: event.currentTarget.value as BrowserAppearance })}
        >
          <option value="system">System</option>
          <option value="light">Light</option>
          <option value="dark">Dark</option>
        </select>
      </label>

      <label class="field-row">
        <span>Default viewport</span>
        <select
          value={settings.defaultViewportPreset}
          onchange={event => void store.updateSettings({ defaultViewportPreset: event.currentTarget.value as BrowserViewportPreset })}
        >
          <option value="desktop">Desktop</option>
          <option value="tablet">Tablet</option>
          <option value="mobile">Mobile</option>
          <option value="responsive">Responsive</option>
        </select>
      </label>
    </div>
  </section>

  <section class="settings-section" aria-labelledby="browser-ai-heading">
    <h3 id="browser-ai-heading">AI Access</h3>
    <div class="toggle-row">
      <div class="toggle-copy">
        <span id="browser-ai-toggle-label" class="toggle-title">
          <Bot size={15} strokeWidth={1.75} />Allow AI browser access
        </span>
        <p class="helper tight">
          Let AI runs inspect and navigate tabs in the embedded browser when you ask them to research or verify web pages.
        </p>
      </div>
      <button
        type="button"
        class="switch"
        role="switch"
        aria-checked={settings.aiAccessEnabled}
        aria-labelledby="browser-ai-toggle-label"
        onclick={() => void store.updateSettings({ aiAccessEnabled: !settings.aiAccessEnabled })}
      ></button>
    </div>

    <div class="security-note">
      <p>
        <strong>Shared browsing:</strong> You and AI share the browser seamlessly with no tab locking. Turn off <strong>Allow AI browser access</strong> above anytime to disable all AI browser actions.
      </p>
      <p>
        <strong>URL security rules:</strong> Navigation allows <code>http://</code> and <code>https://</code> pages (including local dev servers). Local files (<code>file://</code>), internal browser schemes (<code>chrome://</code>, <code>devtools://</code>, <code>wails://</code>), and Edzet's internal MCP loopback server are blocked.
      </p>
    </div>
  </section>
</div>

{#if uninstallModalOpen}
  <Modal title="Uninstall Browser Engine?" onclose={closeUninstallModal}>
    <div class="uninstall-body">
      <p>
        This removes the downloaded Chromium engine ({formatBrowserBytes(status.diskUsage?.engineBytes ?? 0)}) from Edzet app data and closes open browser tabs. You can download it again anytime.
      </p>
      <label class="checkbox-row">
        <input type="checkbox" bind:checked={deleteSessionOnUninstall} />
        <span>
          Also delete saved browsing data ({formatBrowserBytes(status.diskUsage?.profilesBytes ?? 0)})
        </span>
      </label>
    </div>
    {#snippet footer()}
      <button type="button" class="sm" onclick={closeUninstallModal}>Cancel</button>
      <button type="button" class="sm danger solid" onclick={() => void confirmUninstall()}>
        Uninstall Engine
      </button>
    {/snippet}
  </Modal>
{/if}

<style>
  .browser-settings {
    display: grid;
    gap: 22px;
    min-inline-size: 0;
  }

  .settings-section {
    display: grid;
    gap: 10px;
    min-inline-size: 0;
  }
  .settings-section + .settings-section {
    padding-block-start: 16px;
    border-block-start: 1px solid var(--line);
  }
  .settings-section h3 {
    margin: 0;
    font-size: var(--fs-15);
    font-weight: 600;
    color: var(--ink);
  }

  .helper {
    margin: 0;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 1.5;
  }
  .helper.tight {
    margin-block-start: 2px;
  }

  .facts {
    display: grid;
    margin: 0;
  }
  .facts > div {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    min-block-size: 36px;
  }
  .facts > div + div {
    border-block-start: 1px solid var(--line);
  }
  dt {
    font-size: var(--fs-13);
    color: var(--ink);
  }
  dd {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-13);
    font-variant-numeric: tabular-nums;
    user-select: text;
  }

  .progress-block {
    display: grid;
    gap: 6px;
  }
  .progress-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .tabular {
    font-variant-numeric: tabular-nums;
  }
  .progress-block progress {
    inline-size: 100%;
    block-size: 8px;
    accent-color: var(--accent-solid);
  }

  .status-note,
  .error-note {
    margin: 0;
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 8px 10px;
    border-radius: var(--r-control);
    font-size: var(--fs-13);
    line-height: 1.45;
  }
  .status-note {
    background: var(--success-tint);
    color: var(--success);
  }
  .error-note {
    background: var(--danger-tint);
    color: var(--danger);
  }
  .status-note :global(svg),
  .error-note :global(svg) {
    flex: none;
    margin-block-start: 2px;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
  }

  .session-card {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
  }
  .session-meta {
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .session-icon {
    flex: none;
    inline-size: 30px;
    block-size: 30px;
    display: grid;
    place-items: center;
    border-radius: 7px;
    background: var(--surface);
    color: var(--muted);
  }
  .session-text {
    min-inline-size: 0;
    display: grid;
    gap: 1px;
  }
  .session-title {
    font-size: var(--fs-13);
    font-weight: 500;
    color: var(--ink);
  }
  .session-detail {
    font-size: var(--fs-12);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }

  .inline-confirm {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
  }
  .confirm-copy {
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .confirm-buttons {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .allowlist-block {
    display: grid;
    gap: 6px;
    padding-block-start: 4px;
  }
  .allowlist-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .allowlist-heading {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }
  .clear-all-btn {
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .clear-all-btn:hover:not(:disabled) {
    color: var(--ink);
  }
  .engine-info-card {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 9px 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
  }
  .site-choice-tail {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .site-engine-tag {
    flex: none;
    padding: 2px 7px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  .allowlist {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
  }
  .allowlist-row {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 7px 10px;
  }
  .allowlist-row + .allowlist-row {
    border-block-start: 1px solid var(--line);
  }
  .allowlist-host {
    min-inline-size: 0;
    font-size: var(--fs-13);
    color: var(--ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .form-grid {
    display: grid;
    gap: 10px;
  }
  .field-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    font-size: var(--fs-13);
  }
  .field-row > span {
    color: var(--ink);
  }
  .field-row select,
  .field-row input {
    inline-size: min(240px, 55%);
  }

  .toggle-row {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 16px;
  }
  .toggle-copy {
    min-inline-size: 0;
  }
  .toggle-title {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: var(--fs-control);
    font-weight: 500;
    color: var(--ink);
  }

  .security-note {
    display: grid;
    gap: 8px;
    padding: 12px;
    border-radius: var(--r-control);
    background: var(--chrome);
    border: 1px solid var(--line);
    font-size: var(--fs-12);
    line-height: 1.5;
    color: var(--muted);
  }
  .security-note p {
    margin: 0;
  }
  .security-note strong {
    color: var(--ink);
    font-weight: 600;
  }
  .security-note code {
    font-family: var(--mono-font);
    font-size: 11.5px;
    padding: 1px 4px;
    border-radius: 4px;
    background: var(--surface);
    color: var(--ink);
  }

  .uninstall-body {
    display: grid;
    gap: 14px;
    padding-block-start: 6px;
    font-size: var(--fs-13);
    line-height: 1.5;
    color: var(--muted);
  }
  .uninstall-body p {
    margin: 0;
  }
  .checkbox-row {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--ink);
    font-size: var(--fs-13);
  }
</style>
