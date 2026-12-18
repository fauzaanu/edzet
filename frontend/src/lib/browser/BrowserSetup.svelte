<script lang="ts">
  import { Compass, Download, Globe, RefreshCw, ShieldCheck, TriangleAlert, X } from '@lucide/svelte'
  import { DEFAULT_ENGINE_DOWNLOAD_BYTES, formatBrowserBytes } from '../api/browser'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let { store = browserStore, compact = false }: {
    store?: BrowserStore
    compact?: boolean
  } = $props()

  const downloadBytes = $derived(store.status.downloadSizeBytes || DEFAULT_ENGINE_DOWNLOAD_BYTES)
  const downloadSizeLabel = $derived(formatBrowserBytes(downloadBytes))
  const busy = $derived(store.installing || store.engineBusy)
  const canUseWebKitNow = $derived(store.webkitAvailable)
  const progress = $derived(store.progress ?? store.status.progress ?? null)
  const percent = $derived(Math.min(100, Math.max(0, Math.round(progress?.percent ?? 0))))

  const stageLabel = $derived.by(() => {
    const stage = progress?.stage || store.status.state
    if (stage === 'verifying') return 'Verifying SHA-256 checksum…'
    if (stage === 'extracting') return 'Extracting browser engine…'
    if (stage === 'updating') return 'Updating browser engine…'
    return 'Downloading browser engine…'
  })

  const progressDetail = $derived.by(() => {
    if (!progress) return ''
    if (progress.totalBytes > 0) {
      return `${formatBrowserBytes(progress.downloadedBytes)} / ${formatBrowserBytes(progress.totalBytes)} · ${percent}%`
    }
    return progress.message || `${percent}%`
  })
</script>

<section class="browser-setup" class:compact aria-label="Browser Engine Setup">
  <div class="setup-card">
    <div class="setup-header">
      <span class="setup-icon" aria-hidden="true">
        <Globe size={20} strokeWidth={1.75} />
      </span>
      <div class="setup-titles">
        <h2>Embedded Browser</h2>
        <p class="subtitle">
          Browse live pages inside Edzet in a full tab or side pane beside your documents, with isolated profiles and optional AI assistance.
        </p>
      </div>
    </div>

    {#if store.status.systemManaged}
      <div class="error-box" role="alert">
        <TriangleAlert size={15} strokeWidth={1.75} />
        <p dir="auto">{store.error || store.status.error || 'Install or repair Microsoft Edge WebView2 Runtime in Windows, then check again.'}</p>
      </div>
      <div class="actions">
        <button type="button" class="primary lg" onclick={() => void store.refreshStatus()}>
          <RefreshCw size={15} strokeWidth={1.75} />Check again
        </button>
      </div>
    {:else}
      <ul class="setup-facts">
        <li>
          <Download size={14} strokeWidth={1.75} />
          <span>One-time Chromium download of about <strong>{downloadSizeLabel}</strong>. Stored locally in Edzet app data.</span>
        </li>
        <li>
          <ShieldCheck size={14} strokeWidth={1.75} />
          <span>Every archive is verified against its pinned <strong>SHA-256</strong> checksum before extraction.</span>
        </li>
        {#if canUseWebKitNow}
          <li>
            <Compass size={14} strokeWidth={1.75} />
            <span>Or start right away with macOS <strong>WebKit</strong> — built in with zero download.</span>
          </li>
        {/if}
      </ul>

      {#if busy}
        <div class="progress-block" role="status" aria-live="polite">
          <div class="progress-head">
            <span class="stage">{stageLabel}</span>
            <span class="metrics">{progressDetail}</span>
          </div>
          <progress class="progress-bar" max="100" value={percent}></progress>
          <div class="actions">
            <button type="button" class="sm" onclick={() => void store.cancelInstall()}>
              <X size={14} strokeWidth={1.75} />Cancel
            </button>
          </div>
        </div>
      {:else}
        {#if store.error || store.status.state === 'error'}
          <div class="error-box" role="alert">
            <TriangleAlert size={15} strokeWidth={1.75} />
            <p dir="auto">{store.error || store.status.error || 'Could not download the browser engine.'}</p>
          </div>
        {/if}

        <div class="actions">
          {#if canUseWebKitNow}
            <button type="button" class="lg" onclick={() => void store.useWebKitNow()}>
              <Compass size={15} strokeWidth={1.75} />Use WebKit now
            </button>
          {/if}
          {#if store.error || store.status.state === 'error'}
            <button type="button" class="primary lg" onclick={() => void store.installEngine()}>
              <RefreshCw size={15} strokeWidth={1.75} />Retry Download
            </button>
          {:else}
            <button type="button" class="primary lg" onclick={() => void store.installEngine()}>
              <Download size={15} strokeWidth={1.75} />{canUseWebKitNow ? 'Download Chromium' : 'Download Browser Engine'}
            </button>
          {/if}
        </div>
      {/if}
    {/if}
  </div>
</section>

<style>
  .browser-setup {
    flex: 1 1 auto;
    min-block-size: 0;
    min-inline-size: 0;
    display: grid;
    place-items: center;
    overflow: auto;
    padding: 24px;
    background: var(--frame);
  }
  .browser-setup.compact {
    padding: 14px;
    align-content: start;
  }

  .setup-card {
    inline-size: min(460px, 100%);
    display: grid;
    gap: 16px;
    padding: 22px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--paper-shadow);
  }
  .compact .setup-card {
    padding: 16px;
    gap: 14px;
  }

  .setup-header {
    display: flex;
    align-items: flex-start;
    gap: 12px;
  }
  .setup-icon {
    flex: none;
    inline-size: 38px;
    block-size: 38px;
    display: grid;
    place-items: center;
    border-radius: 10px;
    background: var(--accent-tint);
    color: var(--accent);
  }
  .setup-titles {
    min-inline-size: 0;
    display: grid;
    gap: 4px;
  }
  .setup-titles h2 {
    margin: 0;
    font-size: var(--fs-17);
    font-weight: 600;
    letter-spacing: -0.01em;
    color: var(--ink);
  }
  .subtitle {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-13);
    line-height: 1.5;
  }

  .setup-facts {
    list-style: none;
    margin: 0;
    padding: 12px;
    display: grid;
    gap: 10px;
    border-radius: var(--r-control);
    background: var(--chrome);
    border: 1px solid var(--line);
  }
  .setup-facts li {
    flex: none;
    display: flex;
    align-items: flex-start;
    gap: 8px;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
  }
  .setup-facts li :global(svg) {
    flex: none;
    margin-block-start: 2px;
    color: var(--accent);
  }
  .setup-facts strong {
    color: var(--ink);
    font-weight: 600;
  }

  .progress-block {
    display: grid;
    gap: 8px;
  }
  .progress-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
  }
  .stage {
    font-size: var(--fs-13);
    font-weight: 500;
    color: var(--ink);
  }
  .metrics {
    font-size: var(--fs-12);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .progress-bar {
    inline-size: 100%;
    block-size: 8px;
    accent-color: var(--accent-solid);
  }

  .error-box {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--danger-tint);
    color: var(--danger);
    font-size: var(--fs-13);
    line-height: 1.45;
  }
  .error-box :global(svg) {
    flex: none;
    margin-block-start: 2px;
  }
  .error-box p {
    margin: 0;
    min-inline-size: 0;
    overflow-wrap: anywhere;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
  }
</style>
