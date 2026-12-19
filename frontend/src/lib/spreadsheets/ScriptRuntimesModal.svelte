<script lang="ts">
  import { Download, LoaderCircle, RefreshCw, ShieldCheck, Trash2, X } from '@lucide/svelte'
  import { onMount, tick } from 'svelte'
  import type { RuntimeStatus, ScriptRuntimeStatus } from '../../../bindings/edzet/internal/spreadsheets/models'
  import { errorMessage } from '../api/errors'
  import Modal from '../components/Modal.svelte'
  import {
    getScriptRuntimeStatus,
    installScriptLibrary,
    installScriptRuntime,
    removeScriptLibrary,
    removeScriptRuntime,
  } from './api'
  import type { ScriptLanguage } from './formula'

  let {
    onclose,
    initialRuntime,
    initialStatus = null,
    onstatuschange,
  }: {
    onclose: () => void
    initialRuntime?: ScriptLanguage
    initialStatus?: ScriptRuntimeStatus | null
    onstatuschange?: (status: ScriptRuntimeStatus) => void
  } = $props()

  let status = $state<ScriptRuntimeStatus | null>(null)
  let loading = $state(false)
  let busyKey = $state('')
  let error = $state('')
  let lastAction = $state<(() => Promise<void>) | null>(null)
  let highlighted = $state<string>('')
  let runtimesContainer = $state<HTMLDivElement>()

  const runtimes = $derived<RuntimeStatus[]>(status?.runtimes ?? [])

  function formulaBadges(id: string): string[] {
    if (id === 'go') return ['=GO']
    if (id === 'python') return ['=PYTHON', '=PY']
    if (id === 'r') return ['=R']
    return []
  }

  function displayName(rt: RuntimeStatus): string {
    if (rt.id === 'go') return 'Go'
    if (rt.id === 'python') return 'Python'
    if (rt.id === 'r') return 'R'
    return rt.name
  }

  function isolationNote(rt: RuntimeStatus): string {
    if (rt.id === 'go') return 'Zero download, offline-ready sandboxed Go-subset interpreter built into Edzet.'
    if (rt.id === 'python') return 'Managed by Edzet — isolated from system Python.'
    if (rt.id === 'r') return 'Managed by Edzet — isolated from system R.'
    return rt.description
  }

  function statusLabel(rt: RuntimeStatus): { text: string; tone: 'success' | 'warning' | 'muted' } {
    if (rt.builtin) return { text: 'Built-in · Sandboxed', tone: 'success' }
    if (rt.installed && rt.ready) return { text: 'Installed', tone: 'success' }
    if (rt.installed) return { text: 'Incomplete', tone: 'warning' }
    return { text: 'Not installed', tone: 'muted' }
  }

  async function refresh() {
    if (loading || busyKey) return
    loading = true
    error = ''
    lastAction = refresh
    try {
      const next = await getScriptRuntimeStatus()
      status = next
      onstatuschange?.(next)
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      loading = false
    }
  }

  async function runAction(key: string, action: () => Promise<ScriptRuntimeStatus>) {
    if (busyKey) return
    busyKey = key
    error = ''
    lastAction = () => runAction(key, action)
    try {
      const next = await action()
      status = next
      onstatuschange?.(next)
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busyKey = ''
    }
  }

  function installRuntime(runtimeID: string) {
    void runAction(`rt-install:${runtimeID}`, () => installScriptRuntime(runtimeID))
  }

  function removeRuntime(runtimeID: string) {
    void runAction(`rt-remove:${runtimeID}`, () => removeScriptRuntime(runtimeID))
  }

  function installLibrary(runtimeID: string, libraryID: string) {
    void runAction(`lib-install:${runtimeID}:${libraryID}`, () => installScriptLibrary(runtimeID, libraryID))
  }

  function removeLibrary(runtimeID: string, libraryID: string) {
    void runAction(`lib-remove:${runtimeID}:${libraryID}`, () => removeScriptLibrary(runtimeID, libraryID))
  }

  async function focusInitialRuntime() {
    if (!initialRuntime) return
    await tick()
    const el = runtimesContainer?.querySelector<HTMLElement>(`[data-runtime-id="${CSS.escape(initialRuntime)}"]`)
    if (el) {
      el.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
      highlighted = initialRuntime
    }
  }

  onMount(() => {
    if (initialStatus) {
      status = initialStatus
      void focusInitialRuntime()
    }
    void refresh().then(() => focusInitialRuntime())
  })
</script>

<Modal title="Sheets script runtimes" size="wide" {onclose}>
  {#snippet actions()}
    <button
      type="button"
      class="ghost icon sm"
      title="Refresh runtime status"
      aria-label="Refresh runtime status"
      disabled={loading || !!busyKey}
      onclick={() => void refresh()}
    >
      <RefreshCw size={14} strokeWidth={1.75} class={loading ? 'spin' : ''} />
    </button>
  {/snippet}

  <div class="runtimes-body">
    <div class="security-note" role="note">
      <span class="note-icon" aria-hidden="true">
        <ShieldCheck size={15} strokeWidth={1.75} />
      </span>
      <p>Edzet manages isolated runtimes in app storage and only allows installing these curated data libraries.</p>
    </div>

    {#if error}
      <div class="error-box" role="alert">
        <p>{error}</p>
        <div class="error-actions">
          {#if lastAction}
            <button type="button" class="sm" disabled={loading || !!busyKey} onclick={() => void lastAction?.()}>Retry</button>
          {/if}
          <button type="button" class="ghost icon sm" aria-label="Dismiss error" title="Dismiss" onclick={() => { error = '' }}>
            <X size={13} strokeWidth={1.75} />
          </button>
        </div>
      </div>
    {/if}

    {#if loading && !runtimes.length}
      <div class="loading-row" role="status">
        <LoaderCircle size={15} strokeWidth={1.75} class="spin" />
        <span>Checking script runtimes…</span>
      </div>
    {:else}
      <div class="runtime-cards" bind:this={runtimesContainer}>
        {#each runtimes as rt (rt.id)}
          {@const badge = statusLabel(rt)}
          {@const libs = rt.libraries ?? []}
          {@const installedCount = libs.filter(lib => lib.installed || lib.builtin).length}
          <section
            class="runtime-card"
            class:highlighted={highlighted === rt.id}
            data-runtime-id={rt.id}
            aria-label={displayName(rt) + ' script runtime'}
          >
            <header class="card-head">
              <div class="card-identity">
                <div class="card-title-row">
                  <h3>{displayName(rt)}</h3>
                  <span class="formula-chips">
                    {#each formulaBadges(rt.id) as fn (fn)}
                      <code class="formula-chip">{fn}</code>
                    {/each}
                  </span>
                  <span class="version-label" dir="ltr">v{rt.version}</span>
                  <span class={'status-badge ' + badge.tone}>{badge.text}</span>
                </div>
                <p class="card-subtitle">{isolationNote(rt)}</p>
              </div>
              {#if !rt.builtin}
                <div class="card-action">
                  {#if rt.installed}
                    <button
                      type="button"
                      class="danger sm"
                      disabled={!!busyKey}
                      onclick={() => removeRuntime(rt.id)}
                    >
                      {#if busyKey === `rt-remove:${rt.id}`}
                        <LoaderCircle size={13} strokeWidth={1.75} class="spin" />
                        <span>Removing…</span>
                      {:else}
                        <Trash2 size={13} strokeWidth={1.75} />
                        <span>Remove</span>
                      {/if}
                    </button>
                  {:else}
                    <button
                      type="button"
                      class="primary sm"
                      disabled={!!busyKey}
                      onclick={() => installRuntime(rt.id)}
                    >
                      {#if busyKey === `rt-install:${rt.id}`}
                        <LoaderCircle size={13} strokeWidth={1.75} class="spin" />
                        <span>Installing…</span>
                      {:else}
                        <Download size={13} strokeWidth={1.75} />
                        <span>Install</span>
                      {/if}
                    </button>
                  {/if}
                </div>
              {/if}
            </header>

            {#if rt.error}
              <p class="runtime-problem" role="alert">{rt.error}</p>
            {/if}

            {#if rt.builtin}
              <div class="builtin-section">
                <div class="section-meta">
                  <span class="section-label">Built-in safe packages</span>
                  <span class="section-count">{libs.length} included</span>
                </div>
                <div class="builtin-pills" role="list" aria-label="Go built-in safe packages">
                  {#each libs as lib (lib.id)}
                    <span class="builtin-pill" role="listitem" title={lib.description}>
                      <code>{lib.name}</code>
                    </span>
                  {/each}
                </div>
              </div>
            {:else}
              <div class="library-section">
                <div class="section-meta">
                  <span class="section-label">Allowlisted data libraries</span>
                  <span class="section-count">{installedCount} of {libs.length} installed</span>
                </div>
                <ul class="library-list" aria-label={displayName(rt) + ' allowlisted data libraries'}>
                  {#each libs as lib (lib.id)}
                    {@const installingLib = busyKey === `lib-install:${rt.id}:${lib.id}`}
                    {@const removingLib = busyKey === `lib-remove:${rt.id}:${lib.id}`}
                    <li class="library-row" data-library-id={lib.id}>
                      <div class="library-info">
                        <div class="library-title">
                          <strong>{lib.name}</strong>
                          <span class="lib-version" dir="ltr">{lib.version}</span>
                          {#if lib.installed}
                            <span class="lib-installed">Installed</span>
                          {/if}
                        </div>
                        <p class="library-desc">{lib.description}</p>
                      </div>
                      <div class="library-action">
                        {#if lib.installed}
                          <button
                            type="button"
                            class="ghost sm"
                            disabled={!!busyKey}
                            onclick={() => removeLibrary(rt.id, lib.id)}
                          >
                            {#if removingLib}
                              <LoaderCircle size={12} strokeWidth={1.75} class="spin" />
                              <span>Removing…</span>
                            {:else}
                              <span>Remove</span>
                            {/if}
                          </button>
                        {:else}
                          <button
                            type="button"
                            class="sm"
                            disabled={!rt.installed || !rt.ready || !!busyKey}
                            title={!rt.installed || !rt.ready
                              ? `Install the managed ${displayName(rt)} runtime first`
                              : `Install ${lib.name} ${lib.version}`}
                            onclick={() => installLibrary(rt.id, lib.id)}
                          >
                            {#if installingLib}
                              <LoaderCircle size={12} strokeWidth={1.75} class="spin" />
                              <span>Installing…</span>
                            {:else}
                              <span>Install</span>
                            {/if}
                          </button>
                        {/if}
                      </div>
                    </li>
                  {/each}
                </ul>
              </div>
            {/if}
          </section>
        {/each}
      </div>
    {/if}
  </div>
</Modal>

<style>
  .runtimes-body {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding-block-start: 4px;
  }
  .security-note {
    flex: none;
    display: flex;
    align-items: center;
    gap: 9px;
    padding: 9px 12px;
    border-radius: var(--r-control);
    background: var(--surface);
    border: 1px solid var(--line);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .note-icon {
    flex: none;
    display: inline-flex;
    color: var(--accent);
  }
  .security-note p {
    margin: 0;
    line-height: 1.4;
  }
  .error-box {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 9px 12px;
    border-radius: var(--r-control);
    background: var(--danger-tint);
    border: 1px solid color-mix(in srgb, var(--danger) 24%, transparent);
    color: var(--danger);
    font-size: var(--fs-12);
  }
  .error-box p {
    margin: 0;
    flex: 1;
    min-inline-size: 0;
    overflow-wrap: anywhere;
  }
  .error-actions {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .loading-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 20px 4px;
    color: var(--muted);
    font-size: var(--fs-13);
  }
  .runtime-cards {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .runtime-card {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 14px 16px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
    transition: box-shadow 180ms var(--ease);
  }
  .runtime-card.highlighted {
    box-shadow: 0 0 0 1.5px var(--accent-solid), var(--raise-1);
  }
  .card-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }
  .card-identity {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-inline-size: 0;
    flex: 1 1 320px;
  }
  .card-title-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px 8px;
  }
  .card-title-row h3 {
    margin: 0;
    font-size: var(--fs-15);
    font-weight: 600;
    color: var(--ink);
  }
  .formula-chips {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .formula-chip {
    padding: 1px 6px;
    border-radius: var(--r-chip);
    background: var(--surface);
    border: 1px solid var(--line);
    color: var(--ink);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    font-weight: 600;
  }
  .version-label {
    color: var(--quiet);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
  }
  .status-badge {
    display: inline-flex;
    align-items: center;
    padding: 1px 8px;
    border-radius: var(--r-chip);
    font-size: var(--fs-11);
    font-weight: 600;
    line-height: 1.5;
  }
  .status-badge.success {
    background: var(--success-tint);
    color: var(--success);
  }
  .status-badge.warning {
    background: var(--warning-tint);
    color: var(--warning);
  }
  .status-badge.muted {
    background: var(--surface);
    color: var(--muted);
  }
  .card-subtitle {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .card-action {
    flex: none;
    display: inline-flex;
    align-items: center;
  }
  .runtime-problem {
    margin: 0;
    padding: 7px 10px;
    border-radius: var(--r-control);
    background: var(--warning-tint);
    color: var(--warning);
    font-size: var(--fs-12);
  }
  .section-meta {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    margin-block-end: 8px;
  }
  .section-label {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--muted);
  }
  .section-count {
    font-size: var(--fs-11);
    color: var(--quiet);
    font-variant-numeric: tabular-nums;
  }
  .builtin-section, .library-section {
    padding-block-start: 10px;
    border-block-start: 1px solid var(--line);
  }
  .builtin-pills {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .builtin-pill {
    flex: none;
    display: inline-flex;
    align-items: center;
    padding: 3px 9px;
    border-radius: var(--r-chip);
    background: var(--chrome);
    border: 1px solid var(--line);
  }
  .builtin-pill code {
    font-family: var(--mono-font);
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }
  .library-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    align-content: start;
    grid-auto-rows: max-content;
    gap: 8px;
  }
  .library-row {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 8px 10px;
    border-radius: var(--r-control);
    background: var(--chrome);
    border: 1px solid var(--line);
    min-inline-size: 0;
  }
  .library-info {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-inline-size: 0;
    flex: 1;
  }
  .library-title {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 5px;
    font-size: var(--fs-13);
  }
  .library-title strong {
    font-weight: 600;
    color: var(--ink);
  }
  .lib-version {
    color: var(--quiet);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
  }
  .lib-installed {
    padding: 0 6px;
    border-radius: var(--r-chip);
    background: var(--success-tint);
    color: var(--success);
    font-size: var(--fs-11);
    font-weight: 600;
    line-height: 1.5;
  }
  .library-desc {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-11);
    line-height: 1.35;
  }
  .library-action {
    flex: none;
  }
  @media (max-width: 640px) {
    .library-list {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  :global(.spin) {
    animation: runtime-spin 900ms linear infinite;
  }
  @keyframes runtime-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    :global(.spin) { animation: none; }
  }
</style>
