<script lang="ts">
  import { untrack } from 'svelte'
  import { errorMessage } from '../api/errors'
  import type { ChartData, ChartType } from './chart'
  import { loadSavedMapScene, type ChartJobInput } from './chartJobs'
  import type { ChartPlot } from './chartLayers'
  import type { MapScene } from './chartMap'
  import ChartView from './ChartView.svelte'
  import { sheetsOf, type Chart, type Workbook } from './workbook'

  let {
    documentId,
    version,
    sheetName,
    chart,
    data,
    type,
    plot,
    baseline,
    currentWorkbook,
    dirty = false,
    conflict = false,
    active = true,
    dataRevision = 0,
    ondrill,
  }: {
    documentId: string
    version: number
    sheetName: string
    chart: Chart
    data: ChartData
    type: ChartType
    plot: ChartPlot
    baseline?: Workbook
    currentWorkbook: Workbook
    dirty?: boolean
    conflict?: boolean
    active?: boolean
    dataRevision?: number
    ondrill?: (ref: string) => void
  } = $props()

  const needsRemoteMap = $derived(Boolean(data.map?.hasLocalAsset && !data.problem && !plot.problem))
  const chartSignature = $derived(needsRemoteMap ? JSON.stringify(chart) : '')

  let mapScene = $state.raw<MapScene>()
  let mapLoading = $state(false)
  let mapProgress = $state<{ loaded: number; total: number } | null>(null)
  let mapError = $state('')
  let retryNonce = $state(0)

  function hasMatchingSavedChart(saved: Workbook, targetSheet: string, target: Chart): boolean {
    const owner = sheetsOf(saved).find(s => s.name === targetSheet)
    const savedChart = owner?.charts?.find(c => c.id === target.id)
    if (!savedChart) return false
    return JSON.stringify(savedChart) === JSON.stringify(target)
  }

  function sameSheetStructure(saved: Workbook, current: Workbook): boolean {
    const a = sheetsOf(saved)
    const b = sheetsOf(current)
    return a.length === b.length && a.every((s, i) => s.name === b[i]?.name)
  }

  $effect(() => {
    const required = needsRemoteMap
    const isActive = active
    const docId = documentId
    const ver = version
    const sheet = sheetName
    const sig = chartSignature
    const isDirty = dirty
    const isConflict = conflict
    const rev = isDirty ? dataRevision : 0
    void sig
    void rev
    void retryNonce

    if (!required) {
      mapScene = undefined
      mapLoading = false
      mapProgress = null
      mapError = ''
      return
    }
    if (!isActive || !docId || ver < 1) return

    if (isConflict) {
      mapLoading = false
      mapProgress = null
      if (!mapScene) {
        mapError = 'Resolve the spreadsheet conflict to load this local GeoJSON map.'
      }
      return
    }

    const controller = new AbortController()
    untrack(() => {
      const saved = baseline
      const current = currentWorkbook
      let input: ChartJobInput
      if (isDirty) {
        if (!saved || !sameSheetStructure(saved, current)) {
          // Wait for the pending autosave to persist structural sheet edits cleanly.
          mapLoading = true
          mapProgress = null
          mapError = ''
          return
        }
        const chartSnapshot = structuredClone($state.snapshot(chart))
        input = hasMatchingSavedChart(saved, sheet, chartSnapshot)
          ? { id: docId, version: ver, sheet, chartId: chartSnapshot.id, saved, current }
          : { id: docId, version: ver, sheet, spec: chartSnapshot, saved, current }
      } else {
        input = { id: docId, version: ver, sheet, chartId: chart.id }
      }

      mapLoading = true
      mapProgress = null
      mapError = ''

      void (async () => {
        try {
          const result = await loadSavedMapScene(input, {
            signal: controller.signal,
            onProgress: (loaded, total) => {
              if (!controller.signal.aborted) {
                mapProgress = { loaded, total }
              }
            },
          })
          if (controller.signal.aborted || !result) return
          mapScene = result.scene
          mapLoading = false
          mapProgress = null
          mapError = ''
        } catch (cause) {
          if (controller.signal.aborted) return
          mapScene = undefined
          mapLoading = false
          mapProgress = null
          mapError = errorMessage(cause) || 'Local GeoJSON map preview unavailable.'
        }
      })()
    })

    return () => {
      controller.abort()
    }
  })

  function retry() {
    retryNonce++
  }
</script>

<ChartView
  {data}
  {type}
  title={chart.title}
  description={chart.description}
  theme={chart.theme}
  {ondrill}
  {plot}
  primaryTitle={chart.primaryTitle}
  secondaryTitle={chart.secondaryTitle}
  mapScene={needsRemoteMap ? mapScene : undefined}
  mapLoading={needsRemoteMap ? mapLoading : false}
  mapProgress={needsRemoteMap ? mapProgress : null}
  mapError={needsRemoteMap ? mapError : ''}
  onmapretry={needsRemoteMap ? retry : undefined}
/>
