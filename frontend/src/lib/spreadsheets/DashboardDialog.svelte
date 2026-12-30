<script lang="ts">
  import { Button, Select } from '../ui'
  import { BookOpen, LayoutDashboard } from '@lucide/svelte'
  import { onDestroy, tick, untrack } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { exportCustom } from '../api/exports'
  import {
    ApplyDashboardChanges,
    EvaluateDashboard,
    ExportStory,
    PreviewDashboard,
  } from '../../../bindings/edzet/internal/desktop/spreadsheetservice'
  import {
    canSaveSelectionAsDefaults,
    isSelectionModified,
    mergeSelection,
    resetSelection,
    sanitizeSelectionForDefaults,
    storyStepIndex,
    type DashboardEvaluation,
    type DashboardSpec,
    type ExportDataAudit,
    type SelectionState,
    type StorySpec,
    type StoryStep,
  } from './dashboard'
  import DashboardView from './DashboardView.svelte'
  import StoryPlayer from './StoryPlayer.svelte'
  import type { SheetController } from './controller.svelte'
  import { parseRange } from './refs'

  let {
    ctl,
    documentId,
    version,
    save,
    saveError,
    conflict,
    onexported,
    ondone,
  }: {
    ctl: SheetController
    documentId: string
    version: number
    save: () => Promise<boolean>
    saveError: string
    conflict: boolean
    onexported?: (file: { path: string; filename: string }) => void
    ondone: () => void
  } = $props()

  const sheet = $derived(ctl.sheet)
  const sheetDashboards = $derived.by(() => {
    void ctl.revision
    return (sheet?.dashboards ?? []) as DashboardSpec[]
  })
  const sheetStories = $derived.by(() => {
    void ctl.revision
    return (sheet?.stories ?? []) as StorySpec[]
  })

  // Local overrides when defaults are saved while waiting for reload sync
  let localDefaultOverrides = $state.raw<Record<string, { version: number; selection: SelectionState }>>({})

  const dashboards = $derived(
    sheetDashboards.map(d => {
      const override = localDefaultOverrides[d.id]
      return override && version < override.version ? { ...d, defaults: override.selection } : d
    }),
  )
  const stories = $derived(sheetStories)

  let activeTab = $state<'dashboards' | 'stories'>('dashboards')
  let selectedDashboardId = $state('')
  let selectedStoryId = $state('')

  // Session filter state per dashboard ID (never mutates cells, formulas, or saved defaults)
  let sessionByDashboard = $state.raw<Record<string, SelectionState>>({})
  let evaluation = $state.raw<DashboardEvaluation | null>(null)
  let evalBusy = $state(false)
  let evalError = $state('')
  let savingDefaults = $state(false)
  let saveNotice = $state('')

  // Story evaluation & export state
  let storyStepEvals = $state.raw<Record<string, DashboardEvaluation | null>>({})
  let storyStepErrors = $state.raw<Record<string, string>>({})
  let currentStoryStep = $state.raw<{ index: number; step: StoryStep } | null>(null)
  let storyStepLoading = $state(false)
  let exporting = $state(false)
  let exportAudit = $state.raw<ExportDataAudit | null>(null)
  let exportFilename = $state('')
  let exportError = $state('')

  // Request cancellation tokens & active Wails cancellable promises
  let destroyed = false
  let evalSeq = 0
  let evalOp: { cancel?: () => unknown } | undefined
  let saveDefaultsSeq = 0
  let storyEvalSeq = 0
  let storyEvalOp: { cancel?: () => unknown } | undefined
  let exportSeq = 0
  let exportOp: { cancel?: () => unknown } | undefined

  function cancelEval() {
    evalSeq++
    void evalOp?.cancel?.()
    evalOp = undefined
    evalBusy = false
  }

  function cancelStoryEval() {
    storyEvalSeq++
    void storyEvalOp?.cancel?.()
    storyEvalOp = undefined
    storyStepLoading = false
  }

  function cancelExport() {
    exportSeq++
    void exportOp?.cancel?.()
    exportOp = undefined
    exporting = false
  }

  onDestroy(() => {
    destroyed = true
    saveDefaultsSeq++
    cancelEval()
    cancelStoryEval()
    cancelExport()
  })

  // Clear synced local overrides once sheetDashboards / version catches up,
  // and invalidate & reload cached story step evaluations on workbook version changes.
  let lastSyncedVersion = untrack(() => version)
  $effect(() => {
    const currentVersion = version
    void sheetDashboards
    void sheetStories
    untrack(() => {
      if (currentVersion !== lastSyncedVersion) {
        lastSyncedVersion = currentVersion
        cancelStoryEval()
        storyStepEvals = {}
        storyStepErrors = {}
        if (activeTab === 'stories' && activeStory?.steps?.length) {
          const idx = storyStepIndex(currentStoryStep?.index ?? 0, activeStory.steps.length)
          const step = activeStory.steps[idx]
          if (step) {
            void handleStoryStepChange(idx, step, { force: true })
          }
        }
      }
      const entries = Object.entries(localDefaultOverrides)
      if (entries.length > 0) {
        const remaining = entries.filter(([, ov]) => currentVersion < ov.version)
        if (remaining.length !== entries.length) {
          localDefaultOverrides = Object.fromEntries(remaining)
        }
      }
    })
  })

  // Keep selected IDs valid whenever available dashboards/stories change
  $effect(() => {
    if (dashboards.length > 0 && !dashboards.some(d => d.id === selectedDashboardId)) {
      selectedDashboardId = dashboards[0].id
    } else if (dashboards.length === 0) {
      selectedDashboardId = ''
    }
  })

  $effect(() => {
    if (stories.length > 0 && !stories.some(s => s.id === selectedStoryId)) {
      selectedStoryId = stories[0].id
    } else if (stories.length === 0) {
      selectedStoryId = ''
    }
  })

  // Default to Stories tab if the sheet only has stories
  let initializedTab = false
  $effect(() => {
    if (!initializedTab && dashboards.length === 0 && stories.length > 0) {
      activeTab = 'stories'
    }
    initializedTab = true
  })

  const activeDashboard = $derived(dashboards.find(d => d.id === selectedDashboardId) ?? null)
  const activeStory = $derived(stories.find(s => s.id === selectedStoryId) ?? null)
  const activeSession = $derived(
    activeDashboard ? sessionByDashboard[activeDashboard.id] : undefined,
  )
  const effectiveSelection = $derived(
    activeDashboard ? mergeSelection(activeDashboard.defaults, activeSession) : {},
  )
  const privateControlIds = $derived(
    (activeDashboard?.controls ?? []).filter(c => c.private).map(c => c.id),
  )
  const modified = $derived(
    activeDashboard ? isSelectionModified(activeDashboard.defaults, effectiveSelection) : false,
  )
  const canSaveDefaults = $derived(
    activeDashboard
      ? canSaveSelectionAsDefaults(activeDashboard.defaults, effectiveSelection, privateControlIds)
      : false,
  )

  async function runEvaluate(dash: DashboardSpec, selection: SelectionState) {
    cancelEval()
    const ticket = ++evalSeq
    evalBusy = true
    evalError = ''
    try {
      if (!await save()) {
        throw new Error(saveError || 'Save pending sheet edits before evaluating dashboard.')
      }
      await tick()
      if (ticket !== evalSeq) return

      const op = EvaluateDashboard({
        id: documentId,
        sheet: sheet.name,
        dashboardId: dash.id,
        selection: $state.snapshot(selection),
      })
      evalOp = op
      const res = await op
      if (ticket !== evalSeq) return
      evaluation = res.evaluation ?? null
    } catch (cause) {
      if (ticket === evalSeq) {
        evalError = errorMessage(cause)
      }
    } finally {
      if (ticket === evalSeq) {
        evalBusy = false
        evalOp = undefined
      }
    }
  }

  // Evaluate active dashboard on initial open, dashboard switch, or session selection change
  let lastEvaluatedDashboardId = ''
  $effect(() => {
    if (activeTab !== 'dashboards') return
    const dash = activeDashboard
    if (!dash) {
      lastEvaluatedDashboardId = ''
      cancelEval()
      evaluation = null
      return
    }
    const sel = activeSession ?? resetSelection()
    untrack(() => {
      if (dash.id !== lastEvaluatedDashboardId) {
        lastEvaluatedDashboardId = dash.id
        evaluation = null
        evalError = ''
      }
      void runEvaluate(dash, sel)
    })
  })

  function handleSelectionChange(next: SelectionState) {
    if (!activeDashboard) return
    saveNotice = ''
    sessionByDashboard = {
      ...sessionByDashboard,
      [activeDashboard.id]: next,
    }
  }

  function handleResetDefaults() {
    if (!activeDashboard) return
    saveNotice = ''
    sessionByDashboard = {
      ...sessionByDashboard,
      [activeDashboard.id]: resetSelection(),
    }
  }

  async function handleSaveDefaults() {
    if (!activeDashboard || !canSaveDefaults || conflict || ctl.locked || savingDefaults) return
    const targetDash = activeDashboard
    const ticket = ++saveDefaultsSeq
    savingDefaults = true
    evalError = ''
    saveNotice = ''
    try {
      if (!await save()) {
        throw new Error(saveError || 'Save pending sheet edits before saving defaults.')
      }
      await tick()
      if (destroyed || ticket !== saveDefaultsSeq) return
      const privateIds = (targetDash.controls ?? [])
        .filter(c => c.private)
        .map(c => c.id)
      const nextDefaults = sanitizeSelectionForDefaults(effectiveSelection, privateIds)

      const changes = [{
        op: 'patch',
        dashboardId: targetDash.id,
        defaults: nextDefaults,
      }]
      const plan = await PreviewDashboard({
        id: documentId,
        sheet: sheet.name,
        version,
        dashboards: changes,
      })
      if (destroyed || ticket !== saveDefaultsSeq) return
      const idempotencyKey = `dash-defaults-${targetDash.id}-${crypto.randomUUID()}`
      const applied = await ApplyDashboardChanges({
        id: documentId,
        sheet: sheet.name,
        version: plan.version,
        dashboards: changes,
        previewHash: plan.previewHash,
        idempotencyKey,
      })
      if (destroyed || ticket !== saveDefaultsSeq) return
      localDefaultOverrides = {
        ...localDefaultOverrides,
        [targetDash.id]: { version: applied.version, selection: nextDefaults },
      }
      sessionByDashboard = {
        ...sessionByDashboard,
        [targetDash.id]: resetSelection(),
      }
      cancelStoryEval()
      storyStepEvals = {}
      storyStepErrors = {}
      saveNotice = 'Saved current filters as dashboard defaults.'
    } catch (cause) {
      if (!destroyed && ticket === saveDefaultsSeq) {
        evalError = errorMessage(cause)
      }
    } finally {
      if (!destroyed && ticket === saveDefaultsSeq) {
        savingDefaults = false
      }
    }
  }

  async function handleStoryStepChange(index: number, step: StoryStep, options?: { force?: boolean }) {
    currentStoryStep = { index, step }
    if (!step.dashboardId) {
      cancelStoryEval()
      return
    }
    if (!options?.force && storyStepEvals[step.id]) return
    cancelStoryEval()
    const ticket = ++storyEvalSeq
    storyStepLoading = true
    if (storyStepErrors[step.id]) {
      const nextErrors = { ...storyStepErrors }
      delete nextErrors[step.id]
      storyStepErrors = nextErrors
    }
    try {
      if (!await save()) {
        throw new Error(saveError || 'Save pending sheet edits before evaluating step snapshot.')
      }
      await tick()
      if (ticket !== storyEvalSeq) return
      const op = EvaluateDashboard({
        id: documentId,
        sheet: sheet.name,
        dashboardId: step.dashboardId,
        selection: $state.snapshot(step.selection ?? {}),
      })
      storyEvalOp = op
      const res = await op
      if (ticket !== storyEvalSeq) return
      storyStepEvals = {
        ...storyStepEvals,
        [step.id]: res.evaluation ?? null,
      }
    } catch (cause) {
      if (ticket === storyEvalSeq) {
        storyStepErrors = {
          ...storyStepErrors,
          [step.id]: errorMessage(cause),
        }
      }
    } finally {
      if (ticket === storyEvalSeq) {
        storyStepLoading = false
        storyEvalOp = undefined
      }
    }
  }

  async function handleStoryExport(format: 'svg' | 'html') {
    if (!activeStory || exporting) return
    cancelExport()
    const ticket = ++exportSeq
    exporting = true
    exportError = ''
    try {
      if (!await save()) {
        throw new Error(saveError || 'Save pending sheet edits before exporting story.')
      }
      await tick()
      if (ticket !== exportSeq) return

      const op = ExportStory({
        id: documentId,
        sheet: sheet.name,
        storyId: activeStory.id,
        format,
      })
      exportOp = op
      const res = await op
      if (ticket !== exportSeq) return

      exportAudit = res.dataAudit
      exportFilename = res.file.filename

      if (res.file?.dataBase64) {
        const saved = await exportCustom(res.file.filename, res.file.dataBase64)
        if (!saved.cancelled && saved.path) {
          onexported?.({ path: saved.path, filename: saved.filename })
        }
      }
    } catch (cause) {
      if (ticket === exportSeq) {
        exportError = errorMessage(cause)
      }
    } finally {
      if (ticket === exportSeq) {
        exporting = false
        exportOp = undefined
      }
    }
  }

  function handleDrill(ref: string, sourceSheet?: string) {
    const range = parseRange(ref)
    if (!range) return
    let targetIndex = ctl.sheetIndex
    if (sourceSheet) {
      const idx = ctl.sheets.findIndex(s => s.name.toLowerCase() === sourceSheet.toLowerCase())
      if (idx >= 0) targetIndex = idx
    }
    if (targetIndex === ctl.sheetIndex && ctl.hiddenRows.has(range.start.row)) {
      ctl.toggleFilter()
    }
    ctl.showSheet(targetIndex, range)
    ondone()
  }

  function switchTab(next: 'dashboards' | 'stories') {
    if (activeTab === next) return
    activeTab = next
    saveNotice = ''
    exportError = ''
  }
</script>

<div class="dashboard-dialog" lang="en" dir="ltr">
  <!-- Top switcher: Dashboards vs Stories + saved spec picker -->
  <div class="dialog-top">
    <div class="tab-strip" role="tablist" aria-label="Workspace mode">
      <Button variant="ghost" class="tab-btn"
        role="tab"
        aria-selected={activeTab === 'dashboards'}
        onclick={() => switchTab('dashboards')}
      >
        <LayoutDashboard size={14} strokeWidth={1.75} aria-hidden="true" />
        Dashboards
        <span class="tab-count" dir="ltr">{dashboards.length}</span>
      </Button>
      <Button variant="ghost" class="tab-btn"
        role="tab"
        aria-selected={activeTab === 'stories'}
        onclick={() => switchTab('stories')}
      >
        <BookOpen size={14} strokeWidth={1.75} aria-hidden="true" />
        Stories
        <span class="tab-count" dir="ltr">{stories.length}</span>
      </Button>
    </div>

    {#if activeTab === 'dashboards' && dashboards.length > 0}
      <label class="spec-picker">
        <span>Dashboard</span>
        <Select
          aria-label="Select dashboard"
          value={selectedDashboardId}
          onchange={e => {
            selectedDashboardId = e.currentTarget.value
            evaluation = null
            evalError = ''
            saveNotice = ''
          }}
        >
          {#each dashboards as d (d.id)}
            <option value={d.id}>{d.title || d.id}</option>
          {/each}
        </Select>
      </label>
    {:else if activeTab === 'stories' && stories.length > 0}
      <label class="spec-picker">
        <span>Story</span>
        <Select
          aria-label="Select story"
          value={selectedStoryId}
          onchange={e => {
            selectedStoryId = e.currentTarget.value
            exportAudit = null
            exportFilename = ''
            exportError = ''
          }}
        >
          {#each stories as s (s.id)}
            <option value={s.id}>{s.title || s.id}</option>
          {/each}
        </Select>
      </label>
    {/if}
  </div>

  {#if saveNotice}
    <div class="save-notice" role="status">{saveNotice}</div>
  {/if}

  <!-- Active workspace body -->
  <div class="dialog-body" role="tabpanel">
    {#if activeTab === 'dashboards'}
      {#if activeDashboard}
        <DashboardView
          spec={activeDashboard}
          {evaluation}
          selection={effectiveSelection}
          {modified}
          {canSaveDefaults}
          busy={evalBusy || savingDefaults}
          readonly={conflict || ctl.locked}
          error={evalError}
          onselect={handleSelectionChange}
          onreset={handleResetDefaults}
          onsavedefaults={handleSaveDefaults}
          ondrill={handleDrill}
        />
      {:else}
        <div class="empty-state">
          <h3>No dashboards on <bdi dir="auto">{sheet.name}</bdi></h3>
          <p>
            Saved dashboards combine slicers, date timelines, scorecards, gauges, sortable tables,
            and cross-filtered charts without modifying sheet cells or formulas.
          </p>
        </div>
      {/if}
    {:else if activeStory}
      <StoryPlayer
        story={activeStory}
        {dashboards}
        stepEvaluations={storyStepEvals}
        stepErrors={storyStepErrors}
        stepLoading={storyStepLoading}
        {exporting}
        {exportAudit}
        {exportFilename}
        {exportError}
        onstepchange={(index, step) => void handleStoryStepChange(index, step)}
        onretry={(index, step) => void handleStoryStepChange(index, step, { force: true })}
        onexport={handleStoryExport}
      />
    {:else}
      <div class="empty-state">
        <h3>No stories on <bdi dir="auto">{sheet.name}</bdi></h3>
        <p>
          Narrative stories step through ordered views, filter states, map cameras, and highlighted
          entities, with deterministic offline SVG and HTML export.
        </p>
      </div>
    {/if}
  </div>
</div>

<div class="toolbar">
  <Button variant="ghost" onclick={ondone}>Close</Button>
</div>

<style>
  .dashboard-dialog {
    display: flex;
    flex-direction: column;
    gap: 12px;
    min-block-size: 0;
    block-size: 100%;
    padding-block-end: 12px;
  }

  .dialog-top {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    border-block-end: 1px solid var(--line);
    padding-block-end: 8px;
  }

  .tab-strip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }

  .dashboard-dialog :global(.tab-btn) {
    position: relative;
    min-block-size: var(--h-compact);
    padding: 4px 10px;
    border-radius: var(--r-chip);
    color: var(--muted);
    font-size: var(--fs-13);
    font-weight: 500;
  }
  .dashboard-dialog :global(.tab-btn[aria-selected='true']) {
    color: var(--ink);
    font-weight: 600;
  }
  .dashboard-dialog :global(.tab-btn[aria-selected='true'])::after {
    content: '';
    position: absolute;
    inset-inline: 8px;
    inset-block-end: -9px;
    block-size: 2px;
    background: var(--accent-solid);
    border-radius: calc(var(--r-mark) / 2);
  }
  .tab-count {
    padding: 0 5px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
  }

  .spec-picker {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: var(--fs-12);
    color: var(--muted);
    min-inline-size: 0;
  }
  .spec-picker :global(select) {
    min-block-size: var(--h-compact);
    max-inline-size: 260px;
    border-color: var(--bezel);
    background-color: var(--paper);
    font-size: var(--fs-12);
  }

  .save-notice {
    flex: none;
    padding: 7px 12px;
    border-radius: var(--r-control);
    background: var(--success-tint);
    color: var(--success);
    font-size: var(--fs-12);
    font-weight: 500;
  }

  .dialog-body {
    flex: 1 1 auto;
    min-block-size: 0;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
  }

  .empty-state {
    padding: 32px 20px;
    border-radius: var(--r-card);
    background: var(--chrome);
    border: 1px solid var(--line);
    text-align: center;
  }
  .empty-state h3 {
    margin: 0 0 6px;
    font-size: var(--fs-15);
    color: var(--ink);
  }
  .empty-state p {
    margin: 0 auto;
    max-inline-size: 440px;
    font-size: var(--fs-13);
    color: var(--muted);
    line-height: 1.5;
  }

  .dashboard-dialog :global(button:focus-visible), .toolbar :global(button:focus-visible) {
    text-decoration: underline;
  }
</style>
