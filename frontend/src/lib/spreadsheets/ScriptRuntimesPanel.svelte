<script lang="ts">
  import { Download, LoaderCircle, RefreshCw, ShieldCheck, Trash2, X } from '@lucide/svelte'
  import { onMount, tick } from 'svelte'
  import type { LibraryStatus, RuntimeStatus, ScriptRuntimeStatus } from '../../../bindings/edzet/internal/spreadsheets/models'
  import { errorMessage } from '../api/errors'
  import {
    getScriptRuntimeStatus,
    installCustomScriptLibrary,
    installScriptLibrary,
    installScriptRuntime,
    removeScriptLibrary,
    removeScriptRuntime,
  } from './api'
  import { validateCustomLibrarySpec } from './customLibrary'
  import type { ScriptLanguage } from './formula'

  let {
    initialRuntime,
    initialStatus = null,
    onstatuschange,
  }: {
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

  let drafts = $state<Record<string, string>>({})
  let invalid = $state<Record<string, string>>({})
  let review = $state<{ runtimeID: string; spec: string; failure: string }>()
  let reviewBox = $state<HTMLDivElement>()
  const busy = $derived(loading || !!busyKey)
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

  function updateStatus(next: ScriptRuntimeStatus) {
    status = next
    if (review && !next.runtimes?.some(rt => rt.id === review?.runtimeID && rt.ready)) review = undefined
    onstatuschange?.(next)
  }

  function focusInput(runtimeID: string) {
    void tick().then(() => {
      const card = runtimesContainer?.querySelector<HTMLElement>(`[data-runtime-id="${CSS.escape(runtimeID)}"]`)
      card?.querySelector('input')?.focus()
      card?.querySelector('.custom-error')?.scrollIntoView({ block: 'nearest' })
    })
  }

  // Single-line inputs silently join pasted lines before the input event.
  function checkPaste(event: ClipboardEvent, runtimeID: string) {
    if (/[\r\n]/.test(event.clipboardData?.getData('text/plain') ?? '')) {
      event.preventDefault()
      invalid[runtimeID] = 'Paste one package on a single line.'
      focusInput(runtimeID)
    }
  }

  async function reviewLibrary(event: SubmitEvent, runtimeID: string) {
    event.preventDefault()
    if (busy) return
    const result = validateCustomLibrarySpec(runtimeID, drafts[runtimeID] ?? '')
    if (result.spec === undefined) {
      invalid[runtimeID] = result.error
      focusInput(runtimeID)
      return
    }
    invalid[runtimeID] = ''
    review = { runtimeID, spec: result.spec, failure: '' }
    await tick()
    reviewBox?.focus({ preventScroll: true })
    reviewBox?.scrollIntoView({ block: 'nearest' })
  }

  export function dismiss() {
    if (!review || busy) return false
    focusInput(review.runtimeID)
    review = undefined
    return true
  }

  async function approveLibrary() {
    if (!review || busy) return
    const request = review
    const { runtimeID, spec } = request
    busyKey = `custom:${runtimeID}`
    error = ''
    request.failure = ''
    try {
      updateStatus(await installCustomScriptLibrary(runtimeID, spec, true))
      drafts[runtimeID] = ''
      review = undefined
      focusInput(runtimeID)
    } catch (cause) {
      request.failure = errorMessage(cause)
      await tick()
      reviewBox?.scrollIntoView({ block: 'nearest' })
    } finally {
      busyKey = ''
    }
  }

  async function refresh() {
    if (loading || busyKey) return
    loading = true
    error = ''
    lastAction = refresh
    try {
      updateStatus(await getScriptRuntimeStatus())
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      loading = false
    }
  }

  async function runAction(key: string, action: () => Promise<ScriptRuntimeStatus>) {
    if (busy) return
    busyKey = key
    error = ''
    lastAction = () => runAction(key, action)
    try {
      updateStatus(await action())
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

<svelte:window onkeydown={event => {
  if (event.key === 'Escape' && !event.isComposing && !event.defaultPrevented &&
    event.target instanceof Node && reviewBox?.contains(event.target) && dismiss()) event.preventDefault()
}} />

{#snippet libraryRows(rt: RuntimeStatus, items: LibraryStatus[], label: string)}
  <ul class="library-list" aria-label={displayName(rt) + ' ' + label}>
    {#each items as lib (lib.id)}
      {@const installingLib = busyKey === `lib-install:${rt.id}:${lib.id}`}
      {@const removingLib = busyKey === `lib-remove:${rt.id}:${lib.id}`}
      <li class="library-row" data-library-id={lib.id}>
        <div class="library-info">
          <div class="library-title">
            <strong>{lib.name}</strong>
            {#if lib.custom}
              <span class="approved-badge">User-approved</span>
            {:else}
              <span class="lib-version" dir="ltr">{lib.version}</span>
              {#if lib.installed}<span class="lib-installed">Installed</span>{/if}
            {/if}
          </div>
          <p class="library-desc">
            {#if lib.custom}
              {lib.source === 'pypi' ? 'PyPI' : 'CRAN'}
              {#if lib.packageSpec && lib.packageSpec !== lib.name}
                · <code dir="ltr" data-selectable>{lib.packageSpec}</code>
              {/if}
            {:else}
              {lib.description}
            {/if}
          </p>
        </div>
        <div class="library-action">
          {#if lib.installed}
            <button
              type="button"
              class="ghost sm"
              disabled={busy}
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
              disabled={!rt.installed || !rt.ready || busy}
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
{/snippet}

<div class="runtimes-body">
  <div class="security-note" role="note">
    <span class="note-icon" aria-hidden="true">
      <ShieldCheck size={15} strokeWidth={1.75} />
    </span>
    <p>Edzet manages isolated runtimes in app storage. Install curated data libraries in one click, or explicitly approve additional PyPI and CRAN packages.</p>
    <button type="button" class="ghost icon sm" title="Refresh runtime status" aria-label="Refresh runtime status"
      disabled={busy} onclick={() => void refresh()}>
      <RefreshCw size={14} strokeWidth={1.75} class={loading ? 'spin' : ''} />
    </button>
  </div>

  {#if error}
    <div class="error-box" role="alert">
      <p>{error}</p>
      <div class="error-actions">
        {#if lastAction}
          <button type="button" class="sm" disabled={busy} onclick={() => void lastAction?.()}>Retry</button>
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
        {@const curated = libs.filter(lib => !lib.custom)}
        {@const custom = libs.filter(lib => lib.custom)}
        {@const python = rt.id === 'python'}
        {@const installing = busyKey === `custom:${rt.id}`}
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
                    disabled={busy}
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
                    disabled={busy}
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
                <span class="section-label">Curated data libraries</span>
                <span class="section-count">{curated.filter(lib => lib.installed).length} of {curated.length} installed</span>
              </div>
              {@render libraryRows(rt, curated, 'curated data libraries')}
            </div>
            <div class="library-section">
              <div class="section-meta">
                <span class="section-label">Custom libraries</span>
                <span class="section-count">{custom.length} installed</span>
              </div>
              {#if custom.length}
                {@render libraryRows(rt, custom, 'custom libraries')}
              {/if}
              {#if !rt.installed || !rt.ready}
                <p class="custom-hint">Install {displayName(rt)} first to add custom libraries</p>
              {:else if review?.runtimeID === rt.id}
                <div class="approval" role="group" tabindex="-1" aria-label="Review custom library" bind:this={reviewBox}
                  aria-busy={installing}>
                  <dl data-selectable>
                    <dt>Package</dt><dd><code dir="ltr">{review.spec}</code></dd>
                    <dt>Registry</dt><dd>{python ? 'PyPI (Python)' : 'CRAN (R)'}</dd>
                    <dt>Target</dt><dd>{python ? 'Isolated Edzet Python virtual environment' : 'Isolated Edzet R library'}</dd>
                  </dl>
                  <p>Third-party packages are downloaded from {python ? 'PyPI' : 'CRAN'} and execute code inside Edzet's managed runtime. Only approve packages you trust.</p>
                  {#if review.failure}
                    <p class="custom-error" role="alert" data-selectable>{review.failure}</p>
                  {/if}
                  <div class="approval-actions">
                    <button type="button" class="ghost sm" disabled={busy} onclick={dismiss}>Cancel</button>
                    <button type="button" class="primary sm" disabled={busy} onclick={approveLibrary}>
                      {#if installing}
                        <LoaderCircle size={13} strokeWidth={1.75} class="spin" />
                        <span role="status">Installing…</span>
                      {:else if review.failure}
                        Retry
                      {:else}
                        Approve &amp; Install
                      {/if}
                    </button>
                  </div>
                </div>
              {:else}
                <form class="custom-form" onsubmit={event => reviewLibrary(event, rt.id)}>
                  <label>
                    Add custom library
                    <input type="text" dir="ltr" spellcheck="false" autocomplete="off" autocapitalize="off"
                      placeholder={python ? 'e.g. matplotlib or requests==2.32.3' : 'e.g. ggplot2 or forecast'}
                      bind:value={drafts[rt.id]} disabled={busy} aria-invalid={!!invalid[rt.id]}
                      onpaste={event => checkPaste(event, rt.id)} oninput={() => { invalid[rt.id] = '' }} />
                  </label>
                  <button class="sm" type="submit" disabled={busy}>Review &amp; Approve</button>
                </form>
                {#if invalid[rt.id]}<p class="custom-error" role="alert">{invalid[rt.id]}</p>{/if}
              {/if}
            </div>
          {/if}
        </section>
      {/each}
    </div>
  {/if}
</div>

<style>
  .runtimes-body {
    display: flex;
    flex-direction: column;
    gap: 14px;
    container: runtimes / inline-size;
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
    flex: 1;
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
  }
  .runtime-card.highlighted {
    background: var(--selection);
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
    color: var(--muted);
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
    overflow-wrap: anywhere;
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
  .approved-badge, .lib-installed {
    padding: 0 6px;
    border-radius: var(--r-chip);
    background: var(--success-tint);
    color: var(--success);
    font-size: var(--fs-11);
    font-weight: 600;
    line-height: 1.5;
  }
  .approved-badge {
    background: var(--pill);
    color: var(--muted);
  }
  .custom-hint, .custom-error, .approval p {
    margin: 0;
    font-size: var(--fs-12);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .custom-form, .approval-actions {
    display: flex;
    align-items: flex-end;
    gap: 8px;
    flex-wrap: wrap;
  }
  .custom-form label {
    display: flex;
    flex: 1 1 270px;
    flex-direction: column;
    gap: 5px;
    min-inline-size: 0;
    font-size: var(--fs-12);
    color: var(--ink);
  }
  .custom-form input {
    padding-block: 3px;
    min-block-size: var(--h-compact);
    font-size: var(--fs-13);
  }
  .custom-form input::placeholder { color: var(--muted); }
  .library-list + :is(.custom-form, .approval) { margin-block-start: 12px; }
  .approval {
    padding: 12px;
    background: var(--surface);
    border-radius: var(--r-control);
    scroll-margin-block: 16px;
    font-size: var(--fs-13);
  }
  .approval dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: 4px 16px;
    margin: 0 0 8px;
    align-content: start;
    grid-auto-rows: max-content;
  }
  .approval dt { color: var(--muted); }
  .approval dd { margin: 0; overflow-wrap: anywhere; color: var(--ink); }
  .approval code { font-family: var(--mono-font); font-weight: 600; }
  .approval-actions { justify-content: flex-end; margin-block-start: 10px; }
  .custom-error, .approval .custom-error {
    margin-block-start: 6px;
    scroll-margin-block: 16px;
    color: color-mix(in srgb, var(--danger) 85%, var(--ink));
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
  @container runtimes (max-width: 640px) {
    .library-list {
      grid-template-columns: minmax(0, 1fr);
      gap: 6px;
    }
    .library-row { padding-block: 6px; }
  }
  .runtimes-body :global(.spin) {
    animation: runtime-spin 900ms linear infinite;
  }
  @keyframes runtime-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .runtimes-body :global(.spin) { animation: none; }
  }
</style>
