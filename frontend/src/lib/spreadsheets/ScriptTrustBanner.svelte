<script lang="ts">
  import { AlertTriangle, Download, LoaderCircle, Play, ShieldAlert, ShieldCheck, Terminal, X } from '@lucide/svelte'
  import type { ScriptCellDiagnostic } from '../../../bindings/edzet/internal/app/models'
  import type { ScriptLanguage } from './formula'

  let {
    languages,
    trusted,
    evaluating = false,
    busy = false,
    missingRuntimes = [],
    error = '',
    diagnosticsCount = 0,
    diagnostics = [],
    onenable,
    ondisable,
    onrun,
    onruntimes,
    onjump,
    ondismisserror,
  }: {
    languages: ScriptLanguage[]
    trusted: boolean
    evaluating?: boolean
    busy?: boolean
    missingRuntimes?: ('python' | 'r')[]
    error?: string
    diagnosticsCount?: number
    diagnostics?: ScriptCellDiagnostic[]
    onenable: () => void
    ondisable: () => void
    onrun: () => void
    onruntimes: (focus?: ScriptLanguage) => void
    onjump?: (sheet: string, cell: string) => void
    ondismisserror?: () => void
  } = $props()

  let showDiagnostics = $state(false)
  const errorDiagnostics = $derived((diagnostics ?? []).filter(d => !!d.error))
  const errorCount = $derived(errorDiagnostics.length || diagnosticsCount)

  $effect(() => {
    if (!trusted || errorDiagnostics.length === 0) {
      showDiagnostics = false
    }
  })

  function formulaTag(lang: string): string {
    const lower = lang.toLowerCase()
    if (lower === 'go') return '=GO'
    if (lower === 'python' || lower === 'py') return '=PYTHON'
    return '=R'
  }

  function diagLocation(d: ScriptCellDiagnostic): string {
    return d.sheet ? `${d.sheet}!${d.cell}` : d.cell
  }

  function runtimeName(lang: 'python' | 'r'): string {
    return lang === 'python' ? 'Python' : 'R'
  }
</script>

{#if !trusted}
  <div class="script-banner untrusted" role="region" aria-label="Script formula trust">
    <div class="banner-lead">
      <span class="banner-icon warning" aria-hidden="true">
        <ShieldAlert size={16} strokeWidth={1.75} />
      </span>
      <div class="banner-copy">
        <div class="banner-headline">
          <strong>Untrusted script formulas</strong>
          <span class="lang-list" aria-label="Script languages used">
            {#each languages as lang (lang)}
              <code class="lang-tag">{formulaTag(lang)}</code>
            {/each}
          </span>
        </div>
        <p>Scripts never auto-run on untrusted workbooks. Cached values, if any, are shown read-only.</p>
      </div>
    </div>
    <div class="banner-actions">
      <button type="button" class="sm" disabled={busy} onclick={() => onruntimes()}>
        <Terminal size={13} strokeWidth={1.75} />
        <span>Runtimes…</span>
      </button>
      <button type="button" class="primary sm" disabled={busy || evaluating} onclick={onenable}>
        {#if busy || evaluating}
          <LoaderCircle size={13} strokeWidth={1.75} class="spin" />
          <span>Enabling…</span>
        {:else}
          <span>Enable scripts</span>
        {/if}
      </button>
    </div>
  </div>
{:else}
  <div class="script-banner trusted" role="region" aria-label="Script formulas enabled">
    <div class="trusted-lead">
      <span class="banner-icon ok" aria-hidden="true">
        <ShieldCheck size={14} strokeWidth={1.75} />
      </span>
      <span class="trusted-label">Scripts enabled</span>
      <span class="lang-list" aria-label="Script languages used">
        {#each languages as lang (lang)}
          <code class="lang-tag">{formulaTag(lang)}</code>
        {/each}
      </span>
      {#if evaluating}
        <span class="status-note" role="status" aria-live="polite">
          <LoaderCircle size={12} strokeWidth={1.75} class="spin" />
          <span>Running…</span>
        </span>
      {:else if errorDiagnostics.length > 0}
        <button
          type="button"
          class="diag-toggle"
          aria-expanded={showDiagnostics}
          title={showDiagnostics ? 'Hide script formula errors' : 'Inspect per-cell script formula errors'}
          onclick={() => { showDiagnostics = !showDiagnostics }}
        >
          <AlertTriangle size={12} strokeWidth={1.75} aria-hidden="true" />
          <span>{errorCount} script {errorCount === 1 ? 'error' : 'errors'} · {showDiagnostics ? 'Hide' : 'Details'}</span>
        </button>
      {:else if errorCount > 0}
        <span class="status-note warn" role="status">
          {errorCount} script {errorCount === 1 ? 'error' : 'errors'}
        </span>
      {/if}
      {#each missingRuntimes as rt (rt)}
        <button
          type="button"
          class="runtime-pill"
          title={'Install Edzet-managed ' + runtimeName(rt) + ' runtime'}
          onclick={() => onruntimes(rt)}
        >
          <Download size={12} strokeWidth={1.75} />
          <span>Install {runtimeName(rt)} runtime</span>
        </button>
      {/each}
    </div>
    <div class="banner-actions">
      <button type="button" class="ghost sm" disabled={evaluating || busy} title="Re-run all script formulas in this workbook" onclick={onrun}>
        <Play size={12} strokeWidth={1.75} />
        <span>Run scripts</span>
      </button>
      <button type="button" class="ghost sm" title="Manage isolated script runtimes and data libraries" onclick={() => onruntimes()}>
        <Terminal size={12} strokeWidth={1.75} />
        <span>Runtimes</span>
      </button>
      <button type="button" class="ghost sm" disabled={busy || evaluating} title="Revoke local script trust for this workbook" onclick={ondisable}>
        <span>Disable trust</span>
      </button>
    </div>
  </div>

  {#if showDiagnostics && errorDiagnostics.length > 0}
    <div class="script-diagnostics" role="region" aria-label="Script formula error details">
      <ul class="diag-list">
        {#each errorDiagnostics as diag, i (`${diag.sheet}!${diag.cell}:${i}`)}
          <li class="diag-item">
            <div class="diag-row">
              {#if onjump && diag.cell}
                <button
                  type="button"
                  class="ghost diag-jump"
                  title={'Jump to ' + diagLocation(diag)}
                  onclick={() => onjump(diag.sheet, diag.cell)}
                >
                  <bdi dir="ltr">{diagLocation(diag)}</bdi>
                </button>
              {:else}
                <code class="diag-ref" dir="ltr">{diagLocation(diag)}</code>
              {/if}
              <code class="lang-tag">{formulaTag(diag.lang)}</code>
              <span class="diag-message" dir="auto" data-selectable>{diag.error}</span>
            </div>
            {#if diag.stdout}
              <pre class="diag-stdout" dir="ltr" data-selectable>{diag.stdout}</pre>
            {/if}
          </li>
        {/each}
      </ul>
    </div>
  {/if}
{/if}

{#if error}
  <div class="script-error" role="alert">
    <span>{error}</span>
    {#if ondismisserror}
      <button type="button" class="icon ghost sm" aria-label="Dismiss script error" title="Dismiss" onclick={ondismisserror}>
        <X size={13} strokeWidth={1.75} />
      </button>
    {/if}
  </div>

  {#if showDiagnostics && errorDiagnostics.length > 0}
    <div class="script-diagnostics" role="region" aria-label="Script formula error details">
      <ul class="diag-list">
        {#each errorDiagnostics as diag, i (`${diag.sheet}!${diag.cell}:${i}`)}
          <li class="diag-item">
            <div class="diag-row">
              {#if onjump && diag.cell}
                <button
                  type="button"
                  class="ghost diag-jump"
                  title={'Jump to ' + diagLocation(diag)}
                  onclick={() => onjump(diag.sheet, diag.cell)}
                >
                  <bdi dir="ltr">{diagLocation(diag)}</bdi>
                </button>
              {:else}
                <code class="diag-ref" dir="ltr">{diagLocation(diag)}</code>
              {/if}
              <code class="lang-tag">{formulaTag(diag.lang)}</code>
              <span class="diag-message" dir="auto" data-selectable>{diag.error}</span>
            </div>
            {#if diag.stdout}
              <pre class="diag-stdout" dir="ltr" data-selectable>{diag.stdout}</pre>
            {/if}
          </li>
        {/each}
      </ul>
    </div>
  {/if}
{/if}

<style>
  .script-banner {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px 14px;
    border-block-end: 1px solid var(--line);
    color: var(--ink);
  }
  .script-banner.untrusted {
    padding: 9px 14px;
    background: color-mix(in srgb, var(--warning-tint) 65%, var(--paper));
    border-inline-start: 3px solid var(--warning);
  }
  .script-banner.trusted {
    min-block-size: 34px;
    padding: 3px 12px;
    background: var(--chrome);
  }
  .banner-lead {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    min-inline-size: 0;
    flex: 1 1 320px;
  }
  .trusted-lead {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px 8px;
    min-inline-size: 0;
    flex: 1 1 260px;
  }
  .banner-icon {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .banner-icon.warning {
    color: var(--warning);
    margin-block-start: 2px;
  }
  .banner-icon.ok {
    color: var(--success);
  }
  .banner-copy {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-inline-size: 0;
  }
  .banner-headline {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px 8px;
    font-size: var(--fs-13);
    line-height: 1.35;
  }
  .banner-headline strong {
    font-weight: 600;
    color: var(--ink);
  }
  .banner-copy p {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .trusted-label {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }
  .lang-list {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 4px;
  }
  .lang-tag {
    display: inline-flex;
    align-items: center;
    padding: 1px 6px;
    border-radius: var(--r-chip);
    border: 1px solid var(--bezel);
    background: var(--paper);
    color: var(--ink);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    font-weight: 600;
    line-height: 1.4;
  }
  .status-note {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .status-note.warn {
    color: var(--warning);
    font-weight: 500;
  }
  .diag-toggle {
    min-block-size: 24px;
    padding: 1px 8px;
    gap: 5px;
    border-radius: var(--r-chip);
    border: 1px solid color-mix(in srgb, var(--warning) 30%, transparent);
    background: var(--warning-tint);
    color: var(--warning);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .diag-toggle:hover:not(:disabled) {
    background: color-mix(in srgb, var(--warning-tint) 85%, var(--warning) 15%);
  }
  .diag-toggle:focus-visible {
    text-decoration: underline;
  }
  .script-diagnostics {
    flex: none;
    border-block-end: 1px solid var(--line);
    background: color-mix(in srgb, var(--warning-tint) 35%, var(--paper));
    padding: 6px 12px;
  }
  .diag-list {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-block-size: 160px;
    overflow-y: auto;
  }
  .diag-item {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 5px 8px;
    border-radius: var(--r-control);
    background: var(--paper);
    border: 1px solid var(--line);
    font-size: var(--fs-12);
  }
  .diag-row {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 6px 8px;
    min-inline-size: 0;
  }
  .diag-jump {
    flex: none;
    min-block-size: 22px;
    padding: 0 6px;
    border-radius: var(--r-chip);
    color: var(--accent);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    font-weight: 600;
  }
  .diag-jump:hover,
  .diag-jump:focus-visible {
    background: var(--selection);
    text-decoration: underline;
  }
  .diag-ref {
    flex: none;
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    font-weight: 600;
    color: var(--ink);
  }
  .diag-message {
    flex: 1 1 200px;
    min-inline-size: 0;
    color: var(--danger);
    overflow-wrap: anywhere;
    line-height: 1.4;
  }
  .diag-stdout {
    margin: 0;
    padding: 4px 6px;
    border-radius: var(--r-chip);
    background: var(--chrome);
    color: var(--muted);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-block-size: 80px;
    overflow-y: auto;
  }
  .runtime-pill {
    min-block-size: 24px;
    padding: 1px 8px;
    gap: 5px;
    border-radius: var(--r-chip);
    border: 1px solid color-mix(in srgb, var(--warning) 28%, transparent);
    background: var(--warning-tint);
    color: var(--warning);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .runtime-pill:hover:not(:disabled) {
    background: color-mix(in srgb, var(--warning-tint) 85%, var(--warning) 15%);
  }
  .banner-actions {
    flex: none;
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }
  .script-banner.trusted .banner-actions button {
    min-block-size: 26px;
    padding: 2px 8px;
    font-size: var(--fs-12);
  }
  .script-error {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 14px;
    background: var(--danger-tint);
    border-block-end: 1px solid var(--line);
    color: var(--danger);
    font-size: var(--fs-12);
  }
  .script-error span {
    flex: 1;
    min-inline-size: 0;
    overflow-wrap: anywhere;
  }
  .script-banner :global(.spin) {
    animation: script-spin 900ms linear infinite;
  }
  @keyframes script-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .script-banner :global(.spin) { animation: none; }
  }
  @media print {
    .script-banner, .script-diagnostics, .script-error { display: none; }
  }
</style>
