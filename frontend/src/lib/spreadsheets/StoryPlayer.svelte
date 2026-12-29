<script lang="ts">
  import {
    AlertTriangle,
    ChevronLeft,
    ChevronRight,
    Compass,
    FileCode2,
    FileImage,
    Filter,
    Pause,
    Play,
    RotateCcw,
    ShieldCheck,
    Sparkles,
  } from '@lucide/svelte'
  import { onDestroy, onMount, untrack } from 'svelte'
  import {
    canAutoPlay,
    describeMapCamera,
    formatGauge,
    formatScorecard,
    nextStoryStep,
    prevStoryStep,
    storyStepDurationMs,
    storyStepIndex,
    summarizeSelectionChips,
    type DashboardEvaluation,
    type DashboardSpec,
    type ExportDataAudit,
    type StorySpec,
    type StoryStep,
  } from './dashboard'

  let {
    story,
    dashboards = [],
    stepEvaluations = {},
    stepErrors = {},
    stepLoading = false,
    exporting = false,
    exportAudit = null,
    exportFilename = '',
    exportError = '',
    reducedMotionOverride,
    onstepchange,
    onretry,
    onexport,
  }: {
    story: StorySpec
    dashboards?: DashboardSpec[] | null
    stepEvaluations?: Record<string, DashboardEvaluation | null>
    stepErrors?: Record<string, string>
    stepLoading?: boolean
    exporting?: boolean
    exportAudit?: ExportDataAudit | null
    exportFilename?: string
    exportError?: string
    reducedMotionOverride?: boolean
    onstepchange?: (index: number, step: StoryStep) => void
    onretry?: (index: number, step: StoryStep) => void
    onexport?: (format: 'svg' | 'html') => void
  } = $props()

  const steps = $derived(story.steps ?? [])
  let currentIndex = $state(0)
  let playing = $state(false)
  let systemReducedMotion = $state(false)
  let playTimer: ReturnType<typeof setTimeout> | undefined

  const reducedMotion = $derived(reducedMotionOverride ?? systemReducedMotion)
  const safeIndex = $derived(storyStepIndex(currentIndex, steps.length))
  const currentStep = $derived(steps[safeIndex])
  const linkedDashboard = $derived(
    currentStep?.dashboardId
      ? (dashboards ?? []).find(d => d.id === currentStep.dashboardId) ?? null
      : null,
  )
  const currentEval = $derived(currentStep ? (stepEvaluations[currentStep.id] ?? null) : null)
  const currentStepError = $derived(currentStep ? (stepErrors[currentStep.id] ?? '') : '')
  const autoPlayAllowed = $derived(canAutoPlay(reducedMotion, Boolean(currentStep?.reducedMotion)))
  const cameraText = $derived(describeMapCamera(currentStep?.camera))
  const selectionChips = $derived(
    summarizeSelectionChips(currentStep?.selection, linkedDashboard?.controls),
  )

  onMount(() => {
    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
      const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
      systemReducedMotion = mq.matches
      const handler = (e: MediaQueryListEvent) => {
        systemReducedMotion = e.matches
      }
      mq.addEventListener?.('change', handler)
      return () => mq.removeEventListener?.('change', handler)
    }
  })

  onDestroy(() => {
    clearTimeout(playTimer)
  })

  // Clamp index whenever story changes
  let lastStoryId = ''
  $effect(() => {
    if (story.id !== lastStoryId) {
      lastStoryId = story.id
      playing = false
      clearTimeout(playTimer)
      currentIndex = 0
      untrack(() => {
        if (steps[0]) onstepchange?.(0, steps[0])
      })
    }
  })

  // Respect prefers-reduced-motion & step reducedMotion: stop playback timers immediately
  $effect(() => {
    clearTimeout(playTimer)
    if (!playing) return
    if (!autoPlayAllowed || steps.length <= 1) {
      playing = false
      return
    }
    if (safeIndex >= steps.length - 1) {
      playing = false
      return
    }
    const delay = storyStepDurationMs(currentStep)
    playTimer = setTimeout(() => {
      goTo(nextStoryStep(safeIndex, steps.length))
    }, delay)
    return () => clearTimeout(playTimer)
  })

  function goTo(index: number) {
    const next = storyStepIndex(index, steps.length)
    currentIndex = next
    if (steps[next]) onstepchange?.(next, steps[next])
  }

  function stepPrev() {
    playing = false
    goTo(prevStoryStep(safeIndex, steps.length))
  }

  function stepNext() {
    playing = false
    goTo(nextStoryStep(safeIndex, steps.length))
  }

  function togglePlay() {
    if (!autoPlayAllowed || steps.length <= 1) return
    if (playing) {
      playing = false
      return
    }
    if (safeIndex >= steps.length - 1) {
      goTo(0)
    }
    playing = true
  }

  function replay() {
    playing = false
    goTo(0)
    if (autoPlayAllowed && steps.length > 1) {
      playing = true
    }
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.target instanceof HTMLInputElement || event.target instanceof HTMLTextAreaElement || event.target instanceof HTMLSelectElement) {
      return
    }
    if (event.key === 'ArrowLeft') {
      event.preventDefault()
      stepPrev()
    } else if (event.key === 'ArrowRight') {
      event.preventDefault()
      stepNext()
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="story-player" lang="en" dir="ltr" role="region" aria-label={story.title || 'Story player'} onkeydown={handleKeydown}>
  <!-- Playback & Export Toolbar -->
  <header class="story-bar">
    <div class="transport" role="group" aria-label="Story playback controls">
      <button
        type="button"
        class="ghost sm"
        disabled={safeIndex <= 0}
        title="Previous step (Left arrow)"
        onclick={stepPrev}
      >
        <ChevronLeft size={14} strokeWidth={2} aria-hidden="true" />
        Previous
      </button>

      <span class="step-counter" dir="ltr">
        Step {steps.length > 0 ? safeIndex + 1 : 0} of {steps.length}
      </span>

      <button
        type="button"
        class="ghost sm"
        disabled={safeIndex >= steps.length - 1}
        title="Next step (Right arrow)"
        onclick={stepNext}
      >
        Next
        <ChevronRight size={14} strokeWidth={2} aria-hidden="true" />
      </button>

      <button
        type="button"
        class="sm"
        class:primary={playing}
        disabled={!autoPlayAllowed || steps.length <= 1}
        title={autoPlayAllowed ? (playing ? 'Pause playback' : 'Auto-advance steps') : 'Auto-play disabled for reduced motion'}
        onclick={togglePlay}
      >
        {#if playing}
          <Pause size={13} strokeWidth={2} aria-hidden="true" />
          Pause
        {:else}
          <Play size={13} strokeWidth={2} aria-hidden="true" />
          Play
        {/if}
      </button>

      <button
        type="button"
        class="ghost sm"
        disabled={steps.length <= 1 && safeIndex === 0}
        title="Return to first step"
        onclick={replay}
      >
        <RotateCcw size={13} strokeWidth={1.75} aria-hidden="true" />
        Replay
      </button>
    </div>

    {#if onexport}
      <div class="export-actions">
        <button
          type="button"
          class="ghost sm"
          disabled={exporting || steps.length === 0}
          title="Export offline static SVG sequence with stripped hidden columns"
          onclick={() => onexport('svg')}
        >
          <FileImage size={13} strokeWidth={1.75} aria-hidden="true" />
          Export SVG
        </button>
        <button
          type="button"
          class="sm primary"
          disabled={exporting || steps.length === 0}
          title="Export self-contained offline HTML story bundle with zero scripts"
          onclick={() => onexport('html')}
        >
          <FileCode2 size={13} strokeWidth={1.75} aria-hidden="true" />
          Export HTML
        </button>
      </div>
    {/if}
  </header>

  {#if !autoPlayAllowed}
    <div class="reduced-motion-note" role="status">
      <ShieldCheck size={14} strokeWidth={1.75} aria-hidden="true" />
      <span>Reduced motion active — auto-play is paused; use Previous, Next, or arrow keys to step.</span>
    </div>
  {/if}

  {#if exportError}
    <div class="export-error" role="alert">
      <AlertTriangle size={14} strokeWidth={1.75} aria-hidden="true" />
      <span dir="auto">{exportError}</span>
    </div>
  {/if}

  <!-- Main two-column story workspace -->
  <div class="story-layout">
    <!-- Ordered step list -->
    <nav class="step-rail" aria-label="Story steps">
      <ol class="step-list">
        {#each steps as step, i (step.id)}
          <li class="step-item">
            <button
              type="button"
              class="step-btn"
              aria-current={i === safeIndex ? 'step' : undefined}
              onclick={() => { playing = false; goTo(i) }}
            >
              <span class="step-btn-inner">
                <span class="step-num" dir="ltr">{i + 1}</span>
                <span class="step-btn-copy">
                  <span class="step-btn-title" dir="auto"><bdi>{step.title || `Step ${i + 1}`}</bdi></span>
                  <span class="step-btn-meta">
                    {#if step.camera}
                      <span class="mini-chip">
                        <Compass size={11} strokeWidth={1.75} aria-hidden="true" />
                        Camera
                      </span>
                    {/if}
                    {#if step.highlightIds?.length}
                      <span class="mini-chip" dir="ltr">{step.highlightIds.length} {step.highlightIds.length === 1 ? 'highlight' : 'highlights'}</span>
                    {/if}
                  </span>
                </span>
              </span>
            </button>
          </li>
        {/each}
      </ol>
    </nav>

    <!-- Active step stage -->
    <div class="stage-scroll">
      {#if currentStep}
        <article class="stage-card">
          <header class="stage-head">
            <span class="stage-kicker" dir="ltr">STEP {safeIndex + 1} OF {steps.length}</span>
            <h3 dir="auto"><bdi>{currentStep.title || `Step ${safeIndex + 1}`}</bdi></h3>
            {#if currentStep.caption}
              <p class="stage-caption" dir="auto" data-selectable><bdi>{currentStep.caption}</bdi></p>
            {/if}
          </header>

          <!-- Step metadata: Camera, Selection Filters, Highlighted Entities -->
          {#if currentStep.camera || selectionChips.length > 0 || (currentStep.highlightIds?.length ?? 0) > 0}
            <div class="meta-grid">
              {#if currentStep.camera}
                <div class="meta-card">
                  <span class="meta-title">
                    <Compass size={13} strokeWidth={1.75} aria-hidden="true" />
                    Map camera
                  </span>
                  <span class="meta-val" dir="ltr">{cameraText}</span>
                </div>
              {/if}

              {#if selectionChips.length > 0}
                <div class="meta-card">
                  <span class="meta-title">
                    <Filter size={13} strokeWidth={1.75} aria-hidden="true" />
                    Step filters
                  </span>
                  <div class="meta-chips">
                    {#each selectionChips as chip (`${chip.kind}:${chip.id}`)}
                      <span class="meta-pill">
                        <bdi dir="auto">{chip.label}: {chip.value}</bdi>
                      </span>
                    {/each}
                  </div>
                </div>
              {/if}

              {#if currentStep.highlightIds?.length}
                <div class="meta-card">
                  <span class="meta-title">
                    <Sparkles size={13} strokeWidth={1.75} aria-hidden="true" />
                    Highlighted entities
                  </span>
                  <div class="meta-chips">
                    {#each currentStep.highlightIds as hid, i (`${hid}:${i}`)}
                      <span class="highlight-pill" dir="auto"><bdi>{hid}</bdi></span>
                    {/each}
                  </div>
                </div>
              {/if}
            </div>
          {/if}

          <!-- Evaluated dashboard preview for this step -->
          <section class="preview-box" aria-label="Step view preview">
            <div class="preview-head">
              <span>Step snapshot</span>
              {#if currentStep.dashboardId}
                <span class="meta-note" dir="auto">Dashboard: <bdi>{linkedDashboard?.title || currentStep.dashboardId}</bdi></span>
              {:else if currentStep.targetChartIds?.length}
                <span class="meta-note" dir="ltr">Charts: {currentStep.targetChartIds.join(', ')}</span>
              {/if}
            </div>

            {#if stepLoading}
              <p class="preview-status" role="status">Evaluating step snapshot…</p>
            {:else if currentStepError}
              <div class="step-error" role="alert">
                <AlertTriangle size={14} strokeWidth={1.75} aria-hidden="true" />
                <span dir="auto">{currentStepError}</span>
                {#if onretry && currentStep}
                  <button type="button" class="ghost sm" onclick={() => onretry(safeIndex, currentStep)}>Retry</button>
                {/if}
              </div>
            {:else if currentEval?.panels?.length}
              <div class="snapshot-grid">
                {#each currentEval.panels as p (p.panelId)}
                  <div class="snap-tile">
                    <div class="snap-title" dir="auto"><bdi>{p.title || p.panelId}</bdi></div>
                    {#if p.kind === 'scorecard'}
                      {@const sc = formatScorecard(p.scorecard)}
                      <div class="snap-metric" dir="ltr">{sc.valueText}</div>
                      <div class="snap-sub">
                        {#if sc.zeroBaseline}
                          <span class="warn-txt">Zero baseline (% n/a)</span>
                        {:else if sc.percentText}
                          <span dir="ltr">{sc.deltaText} ({sc.percentText})</span>
                        {:else}
                          <span dir="ltr">{p.matchedRows}/{p.totalRows} rows</span>
                        {/if}
                      </div>
                    {:else if p.kind === 'gauge'}
                      {@const g = formatGauge(p.gauge)}
                      <div class="snap-metric" dir="ltr">{g.valueText}</div>
                      <div class="snap-sub">
                        <span class={`snap-status tone-${g.tone}`}>{g.statusLabel}</span>
                        <span dir="ltr">[{g.minText}..{g.maxText}]</span>
                      </div>
                    {:else if p.kind === 'table' && p.table}
                      <div class="snap-sub" dir="ltr">Table · {p.table.totalRows} rows</div>
                      {#if p.table.rows?.length}
                        <ul class="snap-rows">
                          {#each p.table.rows.slice(0, 3) as r (r.sourceRow)}
                            <li dir="ltr">
                              {#each r.cells ?? [] as c, ci (ci)}
                                {#if ci > 0}<span class="snap-sep"> · </span>{/if}<bdi dir={c.kind === 'number' ? 'ltr' : 'auto'}>{c.display}</bdi>
                              {/each}
                            </li>
                          {/each}
                        </ul>
                      {/if}
                    {:else if p.kind === 'chart' && p.chart}
                      <div class="snap-sub" dir="auto"><bdi>{p.chart.summary}</bdi></div>
                    {:else if p.kind === 'analysis' && p.analysis}
                      <div class="snap-sub" dir="ltr">
                        {p.analysis.method} · {p.analysis.total} results
                        {#if p.refitApplied} · Refit applied{/if}
                      </div>
                    {/if}
                  </div>
                {/each}
              </div>
            {:else}
              <p class="preview-status">
                {#if currentStep.altText}
                  <span dir="auto"><bdi>{currentStep.altText}</bdi></span>
                {:else}
                  Static narrative step ready for playback or offline export.
                {/if}
              </p>
            {/if}
          </section>

          <!-- Offline Export DataAudit Disclosure -->
          {#if exportAudit}
            <section class="audit-card" aria-label="Offline export data audit">
              <header class="audit-head">
                <ShieldCheck size={15} strokeWidth={1.75} aria-hidden="true" />
                <h4>Offline Export Data Audit</h4>
                {#if exportFilename}
                  <span class="audit-file" dir="ltr">{exportFilename}</span>
                {/if}
              </header>

              <div class="audit-badges">
                {#if exportAudit.hiddenColsClean}
                  <span class="audit-ok">Hidden columns stripped</span>
                {/if}
                {#if exportAudit.zeroScripts}
                  <span class="audit-ok">Zero scripts</span>
                {/if}
                {#if exportAudit.zeroRemoteUrls}
                  <span class="audit-ok">Zero external fetches</span>
                {/if}
                {#if exportAudit.reducedMotion}
                  <span class="audit-ok">Reduced-motion static</span>
                {/if}
              </div>

              <dl class="audit-list">
                <div>
                  <dt>Included fields</dt>
                  <dd dir="ltr">{exportAudit.includedFields?.length ? exportAudit.includedFields.join(', ') : 'None'}</dd>
                </div>
                <div>
                  <dt>Stripped hidden / unselected</dt>
                  <dd dir="ltr">{exportAudit.strippedFields?.length ? exportAudit.strippedFields.join(', ') : 'None'}</dd>
                </div>
                <div>
                  <dt>Rows audited</dt>
                  <dd dir="ltr">{exportAudit.includedRows} included · {exportAudit.strippedRows} filtered out</dd>
                </div>
              </dl>

              {#if exportAudit.notes?.length}
                <p class="audit-note" dir="auto">{exportAudit.notes[0]}</p>
              {/if}
            </section>
          {/if}
        </article>
      {:else}
        <p class="preview-status">This story has no steps.</p>
      {/if}
    </div>
  </div>
</div>

<style>
  .story-player {
    display: flex;
    flex-direction: column;
    gap: 12px;
    min-block-size: 0;
    min-inline-size: 0;
    flex: 1 1 auto;
    container-type: inline-size;
    container-name: story;
  }

  .story-bar {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 12px;
    border-radius: var(--r-card);
    background: var(--chrome);
    border: 1px solid var(--line);
  }
  .transport,
  .export-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .step-counter {
    padding-inline: 6px;
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
    font-variant-numeric: tabular-nums;
  }

  .reduced-motion-note {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 12px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .export-error {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 12px;
    border-radius: var(--r-control);
    background: var(--warning-tint);
    color: var(--warning);
    font-size: var(--fs-12);
  }
  .step-error {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 10px;
    border-radius: var(--r-control);
    background: var(--warning-tint);
    color: var(--warning);
    font-size: var(--fs-12);
  }
  .step-error span {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow-wrap: anywhere;
  }
  .step-error button {
    flex: none;
    margin-inline-start: auto;
  }

  .story-layout {
    flex: 1 1 auto;
    min-block-size: 0;
    display: grid;
    grid-template-columns: minmax(190px, 240px) minmax(0, 1fr);
    gap: 12px;
  }

  @container story (max-width: 640px) {
    .story-layout {
      grid-template-columns: minmax(0, 1fr);
      grid-template-rows: auto minmax(0, 1fr);
    }
    .step-rail {
      max-block-size: 168px;
    }
  }

  .step-rail {
    min-block-size: 0;
    overflow-y: auto;
    padding: 8px;
    border-radius: var(--r-card);
    background: var(--chrome);
    border: 1px solid var(--line);
  }
  .step-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .step-item {
    flex: none;
  }
  /* Per WebKit CSS rules in docs/UI.md: display: block on card <button> with inner flex <span> wrapper and no overflow: hidden */
  .step-btn {
    display: block;
    inline-size: 100%;
    padding: 8px 10px;
    border-radius: var(--r-control);
    border: 1px solid transparent;
    background: var(--paper);
    text-align: start;
    white-space: normal;
  }
  .step-btn:hover:not(:disabled) {
    background: var(--hover);
  }
  .step-btn[aria-current='step'] {
    background: var(--selection);
    border-color: var(--accent);
    color: var(--accent);
  }
  .step-btn-inner {
    display: flex;
    align-items: flex-start;
    gap: 8px;
  }
  .step-num {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 22px;
    block-size: 22px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-11);
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
  .step-btn[aria-current='step'] .step-num {
    background: var(--accent-solid);
    color: var(--on-accent);
  }
  .step-btn-copy {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-inline-size: 0;
    flex: 1 1 auto;
  }
  .step-btn-title {
    font-size: var(--fs-12);
    font-weight: 600;
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .step-btn-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .mini-chip {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    padding: 1px 5px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
  }

  .stage-scroll {
    min-block-size: 0;
    overflow-y: auto;
  }
  .stage-card {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 16px;
    border-radius: var(--r-card);
    background: var(--paper);
    border: 1px solid var(--line);
    box-shadow: var(--raise-1);
  }
  .stage-head {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .stage-kicker {
    font-size: var(--fs-11);
    font-weight: 700;
    letter-spacing: 0.04em;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .stage-head h3 {
    margin: 0;
    font-size: var(--fs-17);
    font-weight: 700;
    color: var(--ink);
    overflow-wrap: anywhere;
  }
  .stage-caption {
    margin: 4px 0 0;
    font-size: var(--fs-13);
    color: var(--ink);
    line-height: 1.6;
    overflow-wrap: anywhere;
  }

  .meta-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
    gap: 10px;
    align-content: start;
    grid-auto-rows: max-content;
  }
  .meta-card {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px;
    border-radius: var(--r-control);
    background: var(--chrome);
    border: 1px solid var(--line);
    min-inline-size: 0;
  }
  .meta-title {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: var(--fs-11);
    font-weight: 600;
    color: var(--muted);
  }
  .meta-val {
    font-family: var(--mono-font);
    font-size: var(--fs-12);
    color: var(--ink);
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .meta-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }
  .meta-pill {
    padding: 2px 7px;
    border-radius: var(--r-chip);
    background: var(--paper);
    border: 1px solid var(--bezel);
    color: var(--ink);
    font-size: var(--fs-11);
  }
  .highlight-pill {
    padding: 2px 7px;
    border-radius: var(--r-chip);
    background: var(--selection);
    color: var(--accent);
    font-size: var(--fs-11);
    font-weight: 600;
  }

  .preview-box {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 12px;
    border-radius: var(--r-control);
    background: var(--chrome);
    border: 1px solid var(--line);
  }
  .preview-head {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 6px;
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }
  .meta-note {
    font-weight: 400;
    color: var(--muted);
  }
  .preview-status {
    margin: 0;
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .snapshot-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    gap: 8px;
    align-content: start;
    grid-auto-rows: max-content;
  }
  .snap-tile {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 10px;
    border-radius: var(--r-control);
    background: var(--paper);
    border: 1px solid var(--line);
    min-inline-size: 0;
  }
  .snap-title {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }
  .snap-metric {
    font-size: var(--fs-22);
    font-weight: 700;
    font-variant-numeric: tabular-nums;
    color: var(--ink);
  }
  .snap-sub {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    font-size: var(--fs-11);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .snap-status.tone-danger { color: var(--danger); font-weight: 600; }
  .snap-status.tone-warning { color: var(--warning); font-weight: 600; }
  .snap-status.tone-ok { color: var(--success); font-weight: 600; }
  .warn-txt { color: var(--warning); font-weight: 600; }
  .snap-rows {
    margin: 2px 0 0;
    padding-inline-start: 14px;
    font-size: var(--fs-11);
    color: var(--muted);
  }

  .audit-card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 12px;
    border-radius: var(--r-control);
    background: var(--success-tint);
    border: 1px solid color-mix(in srgb, var(--success) 28%, transparent);
  }
  .audit-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    color: var(--success);
  }
  .audit-head h4 {
    margin: 0;
    font-size: var(--fs-13);
    font-weight: 600;
  }
  .audit-file {
    margin-inline-start: auto;
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--ink);
  }
  .audit-badges {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .audit-ok {
    padding: 2px 7px;
    border-radius: var(--r-chip);
    background: var(--paper);
    color: var(--success);
    font-size: var(--fs-11);
    font-weight: 600;
    border: 1px solid color-mix(in srgb, var(--success) 25%, transparent);
  }
  .audit-list {
    margin: 0;
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    gap: 8px;
    font-size: var(--fs-12);
  }
  .audit-list dt {
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 600;
  }
  .audit-list dd {
    margin: 2px 0 0;
    color: var(--ink);
    font-family: var(--mono-font);
    font-size: var(--fs-12);
    overflow-wrap: anywhere;
  }
  .audit-note {
    margin: 0;
    font-size: var(--fs-11);
    color: var(--muted);
  }

  button:focus-visible {
    text-decoration: underline;
  }
</style>
