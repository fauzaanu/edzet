<script lang="ts">
  import { Button, IconButton, Select } from '../ui'
  import { Gauge, Plus, RotateCcw, Square, Trash2, X } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { focusUnlessInChat } from '../ai/chatFocus'
  import {
    cancelRun, deleteRun, getCatalog, getRun, listRuns, onProgress, resumeRun, startRun, submitArenaVote,
    type Catalog, type ModelScorecard, type ProgressEvent, type RunConfig, type RunDetail, type RunSummary, type Target,
  } from '../api/benchmark'
  import { errorMessage } from '../api/errors'
  import type { HarnessId } from '../ai/providers'
  import { SUITE_NAMES, TASK_NAMES, formatElapsed, hasUnvoted, runSuites, runSuitesLabel, suiteTasks, targetDisplay, type BenchmarkSuite } from '../benchmark/helpers'
  import { t } from '../i18n.svelte'
  import { studioViewToggleId } from '../studioView'
  import Arena from './benchmark/Arena.svelte'
  import Inspect from './benchmark/Inspect.svelte'
  import Leaderboard from './benchmark/Leaderboard.svelte'
  import SetupPanel from './benchmark/SetupPanel.svelte'
  import ProviderIcon from './ProviderIcon.svelte'

  let { onclose }: { onclose: () => void } = $props()

  let catalog = $state<Catalog>()
  let catalogLoading = $state(true)
  let runs = $state<RunSummary[]>([])
  let detail = $state<RunDetail>()
  let view = $state<'setup' | 'results'>('results')
  let tab = $state<'leaderboard' | 'arena' | 'inspect'>('leaderboard')
  let inspectTarget = $state('')
  let error = $state('')
  let busy = $state(false)
  let confirmDelete = $state(false)
  let live = $state<ProgressEvent>()
  /** The item each provider is answering, by harness (up to four run at once). */
  let active = $state<Record<string, { target: Target; task: string }>>({})
  let now = $state(Date.now())
  let heading = $state<HTMLHeadingElement>()
  let root = $state<HTMLElement>()
  const toggleId = studioViewToggleId('benchmark')
  const titleId = $props.id()

  const summary = $derived(detail?.summary)
  const running = $derived(summary?.status === 'running')
  const scorecards = $derived<ModelScorecard[]>(running && live && live.runId === summary?.id ? live.scorecards : summary?.scorecards ?? [])
  const arena = $derived(detail?.arena ?? [])
  const blind = $derived(hasUnvoted(arena))
  const done = $derived(live?.runId === summary?.id ? live!.completed : (summary?.completed ?? 0) + (summary?.failed ?? 0))
  const failed = $derived(live?.runId === summary?.id ? live!.failed : summary?.failed ?? 0)
  const total = $derived(live?.runId === summary?.id ? live!.total : summary?.total ?? 0)

  async function refreshRuns() { runs = await listRuns() }

  async function loadCatalog() {
    catalogLoading = true
    error = ''
    try {
      catalog = await getCatalog()
      await refreshRuns()
      const first = catalog.activeRunId || runs[0]?.id
      if (first) await open(first)
      else view = 'setup'
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      catalogLoading = false
    }
  }

  async function open(id: string) {
    error = ''
    confirmDelete = false
    try {
      detail = await getRun(id)
      const fresh = detail.summary
      const idx = runs.findIndex(run => run.id === fresh.id)
      if (idx >= 0) runs = runs.map((run, i) => (i === idx ? fresh : run))
      view = 'results'
      if (fresh.status !== 'running') { active = {}; live = undefined }
    } catch (cause) { error = errorMessage(cause) }
  }

  onMount(() => {
    focusUnlessInChat(heading)
    const stop = onProgress(event => {
      if (event.phase === 'finished') {
        if (event.runId === summary?.id) {
          live = event
          active = {}
          void open(event.runId).then(() => refreshRuns().catch(() => undefined))
        } else {
          void refreshRuns().catch(() => undefined)
        }
        return
      }
      if (event.runId !== summary?.id) {
        if (event.phase === 'started') void refreshRuns().catch(() => undefined)
        return
      }
      live = event
      if (event.activeTarget && event.phase === 'item_started') {
        active[event.activeTarget.harness] = { target: event.activeTarget, task: event.activeTask ?? '' }
      }
      // A provider that finished its item leaves the banner until it starts the next one.
      if (event.activeTarget && event.phase === 'item_completed') delete active[event.activeTarget.harness]
    })
    const tick = setInterval(() => { if (running) now = Date.now() }, 1000)
    void loadCatalog()
    return () => {
      stop()
      clearInterval(tick)
      // Hand focus back to the Files sidebar's Benchmark button if it would otherwise be lost with this view.
      if (root?.contains(document.activeElement)) queueMicrotask(() => document.getElementById(toggleId)?.focus())
    }
  })

  /** Closes the view; focus inside it returns to the button that opened it. */
  function leave() {
    const restore = !!root?.contains(document.activeElement)
    onclose()
    if (restore) queueMicrotask(() => document.getElementById(toggleId)?.focus())
  }

  function keydown(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing) return
    // Escape stays with a field being typed in, and with an open select.
    const target = event.target
    if ((target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) && target.value) return
    if (target instanceof HTMLSelectElement) return
    event.preventDefault()
    leave()
  }

  async function start(cfg: RunConfig) {
    busy = true
    error = ''
    try {
      live = undefined
      active = {}
      const id = await startRun(cfg)
      await open(id)
      await refreshRuns()
      tab = 'leaderboard'
    } catch (cause) { error = errorMessage(cause) } finally { busy = false }
  }

  async function act(action: () => Promise<unknown>) {
    busy = true
    error = ''
    try { await action() } catch (cause) { error = errorMessage(cause) } finally { busy = false }
  }

  const resume = () => act(async () => { await resumeRun(summary!.id); live = undefined; await open(summary!.id); await refreshRuns() })
  const stopRun = () => act(() => cancelRun(summary!.id))
  const remove = () => act(async () => {
    await deleteRun(summary!.id)
    detail = undefined
    await refreshRuns()
    if (runs[0]) await open(runs[0].id)
    else view = 'setup'
  })
  const vote = (pairId: string, winner: string) => act(async () => { detail = await submitArenaVote(summary!.id, pairId, winner) })

  function inspect(key: string) { inspectTarget = key; tab = 'inspect' }

  const date = (iso: string) => { try { return new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) } catch { return iso } }
  const statusLabel: Record<string, string> = { running: 'Running', completed: 'Completed', cancelled: 'Stopped', failed: 'Failed' }
  const elapsed = $derived(summary ? formatElapsed(now - new Date(summary.createdAt).getTime()) : '')
  const canResume = $derived(!!summary && !running && (summary.resumable || summary.status === 'cancelled'))
  const suites = $derived(view === 'results' && summary ? runSuitesLabel(summary.tasks) : '')
  const taskName = TASK_NAMES
  const suiteList = $derived(runSuites(summary?.tasks))
  let pickedSuite = $state<BenchmarkSuite>()
  const suite = $derived<BenchmarkSuite>(pickedSuite && suiteList.includes(pickedSuite) ? pickedSuite : suiteList[0] ?? 'fenvaru')
  $effect(() => { if (suite !== 'writing' && tab === 'arena') tab = 'leaderboard' })
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="bench" aria-labelledby={titleId} bind:this={root} onkeydown={keydown}>
  <header class="head">
    <div class="heading">
      <h1 id={titleId} tabindex="-1" bind:this={heading}><Gauge size={18} strokeWidth={1.75} aria-hidden="true" />{t('benchmarkTitle')}</h1>
      <p>{suites || 'Run Dhivehi benchmarks across your models'}</p>
    </div>
    <div class="actions">
      {#if runs.length}
        <Select aria-label="Saved runs" value={view === 'results' ? summary?.id ?? '' : ''}
          onchange={event => { if (event.currentTarget.value) void open(event.currentTarget.value) }}>
          {#if view === 'setup'}<option value="">New run</option>{/if}
          {#each runs as run (run.id)}
            <option value={run.id}>{run.name} · {statusLabel[run.status] ?? run.status} · {date(run.createdAt)}</option>
          {/each}
        </Select>
      {/if}
      <Button variant="primary" title="Set up a new benchmark run" disabled={view === 'setup' || !catalog}
        onclick={() => { view = 'setup'; error = '' }}><Plus size={15} strokeWidth={1.75} />New Run</Button>
      <IconButton label="Close" title="Close Benchmark" onclick={leave}><X size={16} /></IconButton>
    </div>
  </header>

  {#if error}<p class="alert error" role="alert">{error}</p>{/if}

  {#if !catalog}
    {#if catalogLoading}
      <p class="muted">Loading</p>
    {:else}
      <div class="retry-row">
        <Button size="sm" onclick={() => void loadCatalog()}>
          <RotateCcw size={14} strokeWidth={1.75} />Retry
        </Button>
      </div>
    {/if}
  {:else if view === 'setup'}
    <SetupPanel bind:catalog busy={busy || runs.some(run => run.status === 'running')} onstart={start} />
  {:else if summary}
    <div class="run-head">
      <h2 dir="auto">{summary.name}</h2>
      <span class="muted">{statusLabel[summary.status] ?? summary.status} · {summary.size} · {date(summary.createdAt)}</span>
      {#if summary.error}<span class="error small" title={summary.error}>{summary.error}</span>{/if}
      <div class="run-actions">
        {#if canResume}<Button variant="ghost" size="sm" disabled={busy} title="Run unanswered and failed items again" onclick={resume}><RotateCcw size={14} strokeWidth={1.75} />Resume</Button>{/if}
        {#if !running}
          {#if confirmDelete}
            <span class="muted small">Delete this run?</span>
            <Button variant="danger solid" size="sm" disabled={busy} onclick={remove}>Delete</Button>
            <Button variant="ghost" size="sm" onclick={() => { confirmDelete = false }}>Keep</Button>
          {:else}
            <Button variant="danger" size="sm" class="ghost" title="Delete this run" onclick={() => { confirmDelete = true }}><Trash2 size={14} strokeWidth={1.75} />Delete</Button>
          {/if}
        {/if}
      </div>
    </div>

    {#if running}
      <div class="progress" role="status" aria-live="polite">
        <div class="progress-line">
          <strong>{done} / {total}</strong>
          {#if failed}<span class="error small">{failed} failed</span>{/if}
          <span class="muted small">{elapsed}</span>
          <Button variant="ghost" size="sm" disabled={busy} title="Stop this run; it can be resumed" onclick={stopRun}><Square size={13} strokeWidth={2} />Stop</Button>
        </div>
        <progress max={total || 1} value={done} aria-label="Run progress"></progress>
        {#if Object.keys(active).length}
          <ul class="active">
            {#each Object.entries(active) as [harness, entry] (harness)}
              <li><ProviderIcon provider={harness as HarnessId} size={14} />{targetDisplay(entry.target).name}{#if targetDisplay(entry.target).level}<span class="muted">{targetDisplay(entry.target).level}</span>{/if}<span class="muted">{taskName[entry.task] ?? entry.task}</span></li>
            {/each}
          </ul>
        {/if}
      </div>
    {/if}

    {#if suiteList.length > 1}
      <div class="suites" role="tablist" aria-label="Benchmark">
        {#each suiteList as option (option)}
          <Button variant="plain" role="tab" aria-selected={suite === option} title={'Show ' + SUITE_NAMES[option] + ' results only'}
            onclick={() => { pickedSuite = option }}>{SUITE_NAMES[option]}</Button>
        {/each}
      </div>
    {/if}

    <div class="tabs" role="tablist" aria-label="Results">
      <Button variant="ghost" size="sm" role="tab" aria-selected={tab === 'leaderboard'} onclick={() => { tab = 'leaderboard' }}>Leaderboard</Button>
      {#if suite === 'writing'}
        <Button variant="ghost" size="sm" role="tab" aria-selected={tab === 'arena'} onclick={() => { tab = 'arena' }}>Blind Arena{#if arena.length}<span class="muted small">{arena.filter(p => p.revealed).length}/{arena.length}</span>{/if}</Button>
      {/if}
      <Button variant="ghost" size="sm" role="tab" aria-selected={tab === 'inspect'} onclick={() => { tab = 'inspect' }}>Inspect</Button>
    </div>

    <div role="tabpanel">
      {#if tab === 'leaderboard'}
        {#key suite}<Leaderboard {scorecards} {suite} hideArena={blind} oninspect={inspect} />{/key}
      {:else if tab === 'arena' && suite === 'writing'}
        {#key summary.id}<Arena pairs={arena} {busy} onvote={vote} />{/key}
      {:else}
        <Inspect items={detail?.items ?? []} results={detail?.results ?? []} targets={summary.targets ?? []} {blind} allowed={suiteTasks(suite)} bind:target={inspectTarget} />
      {/if}
    </div>
  {/if}
</section>

<style>
  .bench { container: bench / inline-size; flex: 1; min-inline-size: 0; min-block-size: 0; block-size: 100%; overflow: auto; display: flex; flex-direction: column; gap: 16px; padding: 24px clamp(16px, 4vw, 40px) 40px; }
  .head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px 24px; }
  .heading { display: grid; gap: 2px; min-inline-size: 0; }
  h1 { display: flex; align-items: center; gap: 8px; font-size: var(--fs-22); font-weight: 600; letter-spacing: -.015em; line-height: 1.25; }
  h1:focus-visible { outline: none; }
  .heading p { color: var(--quiet); font-size: var(--fs-12); font-family: var(--mono-font); }
  .actions { min-inline-size: 0; max-inline-size: 100%; display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .actions :global(select) { block-size: var(--h-control); max-inline-size: min(340px, 60vw, 100%); font-size: var(--fs-13); }
  .actions > :global(button) { block-size: var(--h-control); }
  .muted { color: var(--muted); font-size: var(--fs-13); }
  .small { font-size: var(--fs-12); }
  .alert { padding: 8px 12px; border-radius: var(--r-control); background: var(--danger-tint); font-size: var(--fs-13); }
  .retry-row { display: flex; align-items: center; gap: 8px; }
  .run-head { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 12px; }
  .run-head h2 { font-size: var(--fs-17); font-weight: 600; }
  .run-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-inline-start: auto; }
  .progress { display: grid; gap: 8px; padding: 12px 14px; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); }
  .progress-line { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; font-variant-numeric: tabular-nums; }
  .progress-line :global(button) { margin-inline-start: auto; }
  progress { inline-size: 100%; block-size: 6px; appearance: none; border: 0; border-radius: var(--r-full); overflow: hidden; background: var(--pill); }
  progress::-webkit-progress-bar { background: var(--pill); }
  progress::-webkit-progress-value { background: var(--accent-solid); transition: inline-size .3s var(--ease); }
  .active { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 6px; }
  .active li { display: inline-flex; align-items: center; gap: 6px; padding: 2px 8px; border-radius: var(--r-chip); background: var(--surface); font-size: var(--fs-12); }
  .active .muted { font-size: var(--fs-11); }
  .suites { display: inline-flex; align-self: flex-start; gap: 2px; padding: 3px; border-radius: var(--r-full); background: var(--pill); }
  .suites :global(button) { min-block-size: 0; padding: 4px 12px; border: 0; border-radius: var(--r-full); background: none; color: var(--muted); font-size: var(--fs-12); font-weight: 500; }
  .suites :global(button[aria-selected="true"]) { background: var(--paper); color: var(--ink); box-shadow: var(--raise-1); }
  .tabs { display: flex; flex-wrap: wrap; gap: 2px; border-block-end: 1px solid var(--line); padding-block-end: 6px; }
  .tabs :global(button) { gap: 6px; }
  .tabs :global(button[aria-selected="true"]) { background: var(--selection); color: var(--accent); }
</style>
