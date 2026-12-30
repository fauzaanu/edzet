<script lang="ts">
  import { Button } from '../ui'
  import { AlertTriangle, CheckCircle2, CircleX, Info, ShieldCheck } from '@lucide/svelte'
  import { onDestroy, untrack } from 'svelte'
  import Popover from '../components/Popover.svelte'
  import { checkDeck, DeckCheckCache, type CheckReport, type Finding } from './check'
  import { slideTitle, type Deck } from './deck'

  let { deck, revision, globalRevision = 0, slideVersion, onselect, disabled = false }: {
    deck: Deck
    revision?: number
    globalRevision?: number
    slideVersion?: (slideId: string) => number
    onselect: (slideIndex: number) => void
    disabled?: boolean
  } = $props()

  const EMPTY_REPORT: CheckReport = {
    score: 100,
    slideCount: 0,
    metrics: {
      distinctLayouts: 0,
      longestSameLayoutRun: 0,
      mostUsedLayoutShare: 0,
      titleBulletsShare: 0,
      longestNoVisualRun: 0,
      slidesSinceLastVisual: 0,
    },
    findings: [],
  }

  const cache = new DeckCheckCache()
  let open = $state(false)
  let report = $state.raw<CheckReport>(EMPTY_REPORT)
  let timer: ReturnType<typeof setTimeout> | undefined

  function runCheck() {
    clearTimeout(timer)
    timer = undefined
    report = checkDeck(deck, undefined, cache, { globalVersion: globalRevision, slideVersion })
  }

  // Track only the settled revision counter (or deck reference when revision is not provided)
  // so typing/dragging never synchronously traverses the deep deck proxy.
  $effect(() => {
    if (revision !== undefined) {
      void revision
      void globalRevision
    } else {
      void deck
    }
    const isOpen = open
    untrack(() => {
      clearTimeout(timer)
      if (isOpen) {
        timer = setTimeout(runCheck, 150)
      } else {
        timer = setTimeout(runCheck, 400)
      }
    })
  })

  onDestroy(() => {
    clearTimeout(timer)
    cache.clear()
  })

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

  function severityLabel(severity: Finding['severity']) {
    if (severity === 'error') return 'Error'
    if (severity === 'warning') return 'Warning'
    return 'Info'
  }
</script>

{#snippet issue(finding: Finding)}
  <span class="sev sev-{finding.severity}" aria-label={severityLabel(finding.severity)}>
    {#if finding.severity === 'error'}
      <CircleX size={14} strokeWidth={1.75} />
    {:else if finding.severity === 'warning'}
      <AlertTriangle size={14} strokeWidth={1.75} />
    {:else}
      <Info size={14} strokeWidth={1.75} />
    {/if}
  </span>
  <span class="finding-body" data-selectable>
    <span class="finding-msg">{finding.message}</span>
    {#if finding.suggestion}
      <span class="finding-sug">{finding.suggestion}</span>
    {/if}
  </span>
{/snippet}

<Popover
  label="Design check"
  title={`Design check: score ${report.score}/100 (${issueCount} ${issueCount === 1 ? 'finding' : 'findings'})`}
  triggerClass="ghost labelled"
  {disabled}
  width="24rem"
  onopen={() => { open = true; runCheck() }}
  onclose={() => { open = false }}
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
            {@const title = deck.slides[slideIndex] && slideTitle(deck.slides[slideIndex])}
            <div class="group">
              <p class="group-title">
                {slideIndex < 0 ? 'Deck' : `Slide ${slideIndex + 1}`}
                {#if title} · <bdi dir="auto">{title}</bdi>{/if}
              </p>
              <ul class="findings">
                {#each findings as finding, i (`${finding.code}-${i}`)}
                  <li>
                    {#if slideIndex >= 0}
                      <Button variant="plain" class="finding-btn" onclick={() => { onselect(slideIndex); close() }}>
                        {@render issue(finding)}
                      </Button>
                    {:else}
                      <div class="finding-row">
                        {@render issue(finding)}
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
  .tt-label { font-variant-numeric: tabular-nums; }
  .check-popover { display: flex; flex-direction: column; gap: 12px; padding: 7px; max-block-size: min(36rem, 75vh); min-inline-size: 0; font-variant-numeric: tabular-nums; user-select: none; -webkit-user-select: none; }
  .summary { flex: none; display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 8px; }
  .score-block { display: inline-flex; align-items: baseline; gap: 3px; }
  .score { font-size: var(--fs-22); line-height: 1.15; font-weight: 700; color: var(--ink); font-variant-numeric: tabular-nums; }
  .score-max { font-size: var(--fs-12); color: var(--muted); }
  .counts { display: inline-flex; align-items: center; gap: 6px; font-size: var(--fs-12); color: var(--muted); }
  .sep { color: var(--quiet); }
  .metrics { flex: none; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 0; padding: 8px 0; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--surface); }
  .metric { display: flex; flex-direction: column; gap: 2px; align-items: center; }
  .metric + .metric { border-inline-start: 1px solid var(--bezel); }
  .metric-label { font-size: var(--fs-11); color: var(--muted); }
  .metric-val { font-size: var(--fs-13); font-weight: 600; color: var(--ink); font-variant-numeric: tabular-nums; }
  .empty { display: flex; align-items: center; gap: 8px; padding: 12px 8px; color: var(--muted); font-size: var(--fs-13); }
  .groups { flex: 1 1 auto; min-block-size: 0; display: flex; flex-direction: column; gap: 14px; overflow-y: auto; overscroll-behavior: contain; padding-block: 1px 4px; padding-inline: 1px 3px; }
  .group { flex: none; display: flex; flex-direction: column; gap: 6px; }
  .group-title { margin: 0; font-size: var(--fs-13); font-weight: 600; color: var(--ink); overflow-wrap: anywhere; }
  .findings { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 4px; }
  .findings li { flex: none; }
  .findings :global(.finding-btn), .finding-row {
    display: flex; flex: none; align-items: flex-start; justify-content: flex-start; gap: 8px;
    inline-size: 100%; min-inline-size: 0; min-block-size: 0; padding: 8px 9px;
    border-radius: var(--r-control); text-align: start; white-space: normal; font-size: var(--fs-12);
    background: var(--paper); border: 1px solid var(--line); color: var(--ink); box-sizing: border-box;
  }
  .findings :global(.finding-btn) { cursor: pointer; }
  .findings :global(.finding-btn:hover:not(:disabled)), .findings :global(.finding-btn:focus-visible) { border-color: var(--field-line); background: var(--surface); }
  .sev { flex: none; margin-block-start: 1px; display: inline-flex; }
  .sev-error { color: var(--danger); }
  .sev-warning { color: var(--warning); }
  .sev-info { color: var(--muted); }
  .finding-body { display: flex; flex-direction: column; flex: 1 1 auto; gap: 2px; min-inline-size: 0; -webkit-user-select: text; user-select: text; }
  .finding-msg { color: var(--ink); font-size: var(--fs-13); font-weight: 500; line-height: 1.35; white-space: normal; overflow-wrap: anywhere; }
  .finding-sug { color: var(--muted); font-weight: 400; line-height: 1.3; white-space: normal; overflow-wrap: anywhere; }
</style>
