<script lang="ts">
  import { Check, Download, Loader, TriangleExclamationPoint } from '@lucide/svelte'
  import Modal from '../components/Modal.svelte'
  import { errorMessage } from '../api/errors'
  import {
    exportJSONCanvasFile,
    inspectJSONCanvasExport,
    type ExportResult,
    type JSONCanvasExportReport,
  } from './api'

  interface Props {
    documentId: string
    title?: string
    onclose: () => void
    onexported?: (result: ExportResult) => void
  }

  let { documentId, title = 'Canvas', onclose, onexported }: Props = $props()

  let loading = $state(true)
  let exporting = $state(false)
  let error = $state('')
  let report = $state<JSONCanvasExportReport | null>(null)
  let exportedResult = $state<ExportResult | null>(null)

  async function loadReport(id: string) {
    loading = true
    error = ''
    report = null
    exportedResult = null
    try {
      const inspected = await inspectJSONCanvasExport(id)
      if (id === documentId) report = inspected
    } catch (cause) {
      if (id === documentId) error = errorMessage(cause)
    } finally {
      if (id === documentId) loading = false
    }
  }

  $effect(() => {
    void loadReport(documentId)
  })

  async function handleExport() {
    if (exporting) return
    exporting = true
    error = ''
    try {
      const result = await exportJSONCanvasFile(documentId, true)
      if (result?.cancelled) {
        exporting = false
        return
      }
      exportedResult = result
      onexported?.(result)
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      exporting = false
    }
  }

  function actionLabel(action: string): string {
    if (action === 'dropped') return 'Dropped'
    if (action === 'downgraded') return 'Simplified'
    if (action === 'rounded') return 'Rounded'
    return action
  }
</script>

<Modal title={`Export "${title}" as JSON Canvas`} onclose={onclose}>
  <div class="export-body" dir="ltr">
    {#if loading}
      <div class="state-box">
        <Loader size={18} strokeWidth={1.75} class="spin" />
        <span>Inspecting board objects for JSON Canvas 1.0 compatibility…</span>
      </div>
    {:else if error && !report}
      <div class="banner danger">
        <TriangleExclamationPoint size={16} strokeWidth={1.75} />
        <span>{error}</span>
      </div>
    {:else if exportedResult}
      <div class="banner success">
        <Check size={16} strokeWidth={1.75} />
        <div class="banner-copy">
          <strong>Exported to JSON Canvas</strong>
          {#if exportedResult.path}
            <p class="export-path" data-selectable>{exportedResult.path}</p>
          {/if}
        </div>
      </div>
    {:else if report}
      {#if !report.lossy}
        <div class="banner success">
          <Check size={16} strokeWidth={1.75} />
          <div class="banner-copy">
            <strong>Clean JSON Canvas 1.0 export</strong>
            <p>All objects on this board translate directly to standard <code>.canvas</code> format without fidelity loss.</p>
          </div>
        </div>
      {:else}
        <div class="banner warning">
          <TriangleExclamationPoint size={16} strokeWidth={1.75} />
          <div class="banner-copy">
            <strong>Some native Edzet Canvas details will change</strong>
            <p>
              JSON Canvas 1.0 does not support every native board feature. Your original <code>.edzet</code> board will not be modified.
            </p>
            <div class="summary-chips">
              {#if report.droppedCount > 0}
                <span class="chip">{report.droppedCount} dropped</span>
              {/if}
              {#if report.roundedCount > 0}
                <span class="chip">{report.roundedCount} rounded</span>
              {/if}
              {#if (report.items?.length ?? 0) > 0}
                <span class="chip">{report.items?.length} total notes</span>
              {/if}
            </div>
          </div>
        </div>

        {#if report.warnings && report.warnings.length > 0}
          <ul class="warning-summary">
            {#each report.warnings as warning}
              <li>{warning}</li>
            {/each}
          </ul>
        {/if}

        {#if report.items && report.items.length > 0}
          <div class="items-section">
            <div class="items-heading">Itemized differences</div>
            <div class="items-scroll">
              <ul class="items-list">
                {#each report.items as item}
                  <li class="item-row">
                    <span class="item-badge" class:dropped={item.action === 'dropped'} class:downgraded={item.action === 'downgraded'}>
                      {actionLabel(item.action)}
                    </span>
                    <span class="item-type">{item.type}</span>
                    <span class="item-reason">{item.reason}</span>
                  </li>
                {/each}
              </ul>
            </div>
          </div>
        {/if}
      {/if}

      {#if error}
        <div class="banner danger">
          <TriangleExclamationPoint size={16} strokeWidth={1.75} />
          <span>{error}</span>
        </div>
      {/if}
    {/if}
  </div>

  {#snippet footer()}
    {#if exportedResult}
      <button type="button" class="primary" onclick={onclose}>Done</button>
    {:else}
      <button type="button" class="secondary" onclick={onclose} disabled={exporting}>Cancel</button>
      <button
        type="button"
        class="primary"
        onclick={handleExport}
        disabled={loading || exporting || !report}
      >
        {#if exporting}
          <Loader size={14} strokeWidth={1.75} class="spin" />
          <span>Exporting…</span>
        {:else}
          <Download size={14} strokeWidth={1.75} />
          <span>Export .canvas</span>
        {/if}
      </button>
    {/if}
  {/snippet}
</Modal>

<style>
  .export-body {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding-block-start: 8px;
  }

  .state-box {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 20px 14px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-13);
  }

  .banner {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 12px 14px;
    border-radius: var(--r-control);
    font-size: var(--fs-13);
    border: 1px solid var(--line);
  }

  .banner.success {
    background: var(--success-tint);
    color: var(--ink);
    border-color: color-mix(in srgb, var(--success) 30%, transparent);
  }

  .banner.success :global(svg) {
    color: var(--success);
    margin-block-start: 2px;
  }

  .banner.warning {
    background: var(--warning-tint);
    color: var(--ink);
    border-color: color-mix(in srgb, var(--warning) 30%, transparent);
  }

  .banner.warning :global(svg) {
    color: var(--warning);
    margin-block-start: 2px;
  }

  .banner.danger {
    background: var(--danger-tint);
    color: var(--ink);
    border-color: color-mix(in srgb, var(--danger) 30%, transparent);
  }

  .banner.danger :global(svg) {
    color: var(--danger);
    margin-block-start: 2px;
  }

  .banner-copy {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-inline-size: 0;
  }

  .banner-copy strong {
    font-weight: 600;
    color: var(--ink);
  }

  .banner-copy p {
    margin: 0;
    color: var(--muted);
    line-height: 1.45;
  }

  .export-path {
    font-family: var(--mono-font);
    font-size: var(--fs-12);
    word-break: break-all;
  }

  .summary-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-block-start: 4px;
  }

  .chip {
    display: inline-flex;
    align-items: center;
    padding: 2px 8px;
    border-radius: var(--r-chip);
    background: var(--elevated);
    border: 1px solid var(--line);
    font-size: var(--fs-11);
    font-weight: 500;
    color: var(--ink);
  }

  .warning-summary {
    margin: 0;
    padding-inline-start: 18px;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--fs-13);
    color: var(--muted);
  }

  .items-section {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .items-heading {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--muted);
  }

  .items-scroll {
    max-block-size: 240px;
    overflow-y: auto;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
  }

  .items-list {
    list-style: none;
    margin: 0;
    padding: 4px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .item-row {
    flex: none;
    display: flex;
    align-items: baseline;
    gap: 8px;
    padding: 7px 10px;
    border-radius: var(--r-chip);
    font-size: var(--fs-12);
  }

  .item-row:nth-child(even) {
    background: color-mix(in srgb, var(--surface) 45%, transparent);
  }

  .item-badge {
    flex: none;
    padding: 1px 6px;
    border-radius: var(--r-chip);
    font-size: var(--fs-11);
    font-weight: 600;
    background: var(--surface);
    color: var(--muted);
  }

  .item-badge.dropped {
    background: var(--danger-tint);
    color: var(--danger);
  }

  .item-badge.downgraded {
    background: var(--warning-tint);
    color: var(--warning);
  }

  .item-type {
    flex: none;
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--quiet);
  }

  .item-reason {
    flex: 1 1 auto;
    min-inline-size: 0;
    color: var(--ink);
    line-height: 1.4;
  }

  :global(.spin) {
    animation: canvas-spin 1s linear infinite;
  }

  @keyframes canvas-spin {
    to { transform: rotate(360deg); }
  }
</style>
