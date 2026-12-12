<script lang="ts">
  import { AlertTriangle, CheckCircle2, CircleX, Info, ShieldCheck } from '@lucide/svelte'
  import Popover from '../components/Popover.svelte'
  import { checkDeck, type Finding } from './check'
  import { slideTitle, type Deck } from './deck'

  let { deck, onselect, disabled = false }: {
    deck: Deck
    onselect: (slideIndex: number) => void
    disabled?: boolean
  } = $props()

  const report = $derived(checkDeck(deck))
  const issueCount = $derived(report.findings.length)
  const errorCount = $derived(report.findings.filter(f => f.severity === 'error').length)
  const warningCount = $derived(report.findings.filter(f => f.severity === 'warning').length)
  const infoCount = $derived(report.findings.filter(f => f.severity === 'info').length)

  const grouped = $derived.by(() => {
    const groups = new Map<number, Finding[]>()
    for (const f of report.findings) {
      const key = f.slideIndex
      const list = groups.get(key)
      if (list) list.push(f)
      else groups.set(key, [f])
    }
    return [...groups.entries()].sort((a, b) => a[0] - b[0])
  })

  function groupLabel(slideIndex: number) {
    if (slideIndex < 0) return 'Deck'
    const slide = deck.slides[slideIndex]
    const title = slide ? slideTitle(slide) : ''
    return title ? `Slide ${slideIndex + 1} · ${title}` : `Slide ${slideIndex + 1}`
  }

  function severityLabel(severity: Finding['severity']) {
    if (severity === 'error') return 'Error'
    if (severity === 'warning') return 'Warning'
    return 'Info'
  }
</script>

<Popover
  label="Design check"
  title={`Design check: score ${report.score}/100 (${issueCount} ${issueCount === 1 ? 'finding' : 'findings'})`}
  triggerClass="ghost labelled"
  {disabled}
  width="24rem"
>
  {#snippet trigger()}
    <ShieldCheck size={15} strokeWidth={1.75} />
    <span class="tt-label">{issueCount > 0 ? `Check (${issueCount})` : 'Check'}</span>
  {/snippet}
  {#snippet children(close)}
    <div class="check-popover" dir="ltr">
      <div class="summary">
        <div class="score-block">
          <span class="score">{report.score}</span>
          <span class="score-max">/ 100</span>
        </div>
        <div class="counts">
          <span class="count-text">{errorCount} {errorCount === 1 ? 'error' : 'errors'}</span>
          <span class="sep" aria-hidden="true">·</span>
          <span class="count-text">{warningCount} {warningCount === 1 ? 'warning' : 'warnings'}</span>
          {#if infoCount > 0}
            <span class="sep" aria-hidden="true">·</span>
            <span class="count-text">{infoCount} {infoCount === 1 ? 'tip' : 'tips'}</span>
          {/if}
        </div>
      </div>

      <div class="metrics">
        <div class="metric">
          <span class="metric-label">Layouts</span>
          <span class="metric-val">{report.metrics.distinctLayouts}</span>
        </div>
        <div class="metric">
          <span class="metric-label">Max repeat</span>
          <span class="metric-val">{report.metrics.longestSameLayoutRun}</span>
        </div>
        <div class="metric">
          <span class="metric-label">No-visual run</span>
          <span class="metric-val">{report.metrics.longestNoVisualRun}</span>
        </div>
      </div>

      {#if grouped.length === 0}
        <div class="empty">
          <CheckCircle2 size={18} strokeWidth={1.75} />
          <span>No design issues found.</span>
        </div>
      {:else}
        <div class="groups">
          {#each grouped as [slideIndex, findings] (slideIndex)}
            <div class="group">
              <p class="group-title" dir="auto">{groupLabel(slideIndex)}</p>
              <ul class="findings">
                {#each findings as finding, i (`${finding.code}-${i}`)}
                  <li>
                    {#if slideIndex >= 0}
                      <button type="button" class="finding-btn" onclick={() => { onselect(slideIndex); close() }}>
                        <span class="sev sev-{finding.severity}" aria-label={severityLabel(finding.severity)}>
                          {#if finding.severity === 'error'}
                            <CircleX size={14} strokeWidth={1.75} />
                          {:else if finding.severity === 'warning'}
                            <AlertTriangle size={14} strokeWidth={1.75} />
                          {:else}
                            <Info size={14} strokeWidth={1.75} />
                          {/if}
                        </span>
                        <span class="finding-body">
                          <span class="finding-msg">{finding.message}</span>
                          {#if finding.suggestion}
                            <span class="finding-sug">{finding.suggestion}</span>
                          {/if}
                        </span>
                      </button>
                    {:else}
                      <div class="finding-row">
                        <span class="sev sev-{finding.severity}" aria-label={severityLabel(finding.severity)}>
                          {#if finding.severity === 'error'}
                            <CircleX size={14} strokeWidth={1.75} />
                          {:else if finding.severity === 'warning'}
                            <AlertTriangle size={14} strokeWidth={1.75} />
                          {:else}
                            <Info size={14} strokeWidth={1.75} />
                          {/if}
                        </span>
                        <span class="finding-body">
                          <span class="finding-msg">{finding.message}</span>
                          {#if finding.suggestion}
                            <span class="finding-sug">{finding.suggestion}</span>
                          {/if}
                        </span>
                      </div>
                    {/if}
                  </li>
                {/each}
              </ul>
            </div>
          {/each}
        </div>
      {/if}
    </div>
  {/snippet}
</Popover>

<style>
  .check-popover { display: flex; flex-direction: column; gap: 10px; padding: 6px; max-block-size: 28rem; min-inline-size: 0; overflow: hidden; user-select: none; -webkit-user-select: none; }
  .summary { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
  .score-block { display: inline-flex; align-items: baseline; gap: 3px; }
  .score { font-size: 20px; font-weight: 700; color: var(--ink); font-variant-numeric: tabular-nums; }
  .score-max { font-size: var(--fs-12); color: var(--muted); }
  .counts { display: inline-flex; align-items: center; gap: 6px; font-size: var(--fs-12); color: var(--muted); }
  .sep { color: var(--quiet); }
  .metrics { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; padding: 6px 8px; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--surface); }
  .metric { display: flex; flex-direction: column; gap: 2px; }
  .metric-label { font-size: 11px; color: var(--muted); }
  .metric-val { font-size: var(--fs-13); font-weight: 600; color: var(--ink); font-variant-numeric: tabular-nums; }
  .empty { display: flex; align-items: center; gap: 8px; padding: 12px 8px; color: var(--muted); font-size: var(--fs-13); }
  .groups { flex: 1 1 auto; min-block-size: 0; display: flex; flex-direction: column; gap: 10px; overflow-y: auto; overflow-x: hidden; padding-inline-end: 2px; padding-block-end: 6px; }
  .group { display: flex; flex-direction: column; gap: 4px; }
  .group-title { margin: 0; font-size: var(--fs-12); font-weight: 600; color: var(--muted); }
  .findings { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 4px; }
  .findings li { flex: none; }
  .finding-btn, .finding-row {
    display: flex; flex: none; align-items: flex-start; justify-content: flex-start; gap: 8px;
    inline-size: 100%; min-inline-size: 0; min-block-size: 0; padding: 6px 8px;
    border-radius: var(--r-control); text-align: start; white-space: normal; font-size: var(--fs-12);
    background: transparent; border: 0; color: var(--ink); box-sizing: border-box;
  }
  .finding-btn { cursor: pointer; }
  .finding-btn:hover, .finding-btn:focus-visible { background: var(--hover); outline: none; }
  .sev { flex: none; margin-block-start: 1px; display: inline-flex; }
  .sev-error { color: var(--danger); }
  .sev-warning { color: var(--accent); }
  .sev-info { color: var(--muted); }
  .finding-body { display: flex; flex-direction: column; flex: 1 1 auto; gap: 2px; min-inline-size: 0; }
  .finding-msg { color: var(--ink); font-weight: 500; line-height: 1.35; white-space: normal; overflow-wrap: anywhere; }
  .finding-sug { color: var(--muted); font-weight: 400; line-height: 1.3; white-space: normal; overflow-wrap: anywhere; }
</style>
