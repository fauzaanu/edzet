import { Events } from '@wailsio/runtime'
import * as service from '../../../bindings/edzet/internal/desktop/benchmarkservice'
import type {
  AddCustomOCRInput, Catalog, CustomOCRItem, DatasetStatus, ModelScorecard, PickedImage, RunConfig, RunDetail, RunStatus, RunSummary, Target, TaskKind,
} from '../../../bindings/edzet/internal/benchmark/models'

export { ArenaVote, RunSize, RunStatus, TaskKind } from '../../../bindings/edzet/internal/benchmark/models'
export type {
  AddCustomOCRInput, ArenaPair, Catalog, CustomOCRItem, DatasetStatus, HarnessInfo, Item, ItemResult, ModelScorecard, RunConfig, RunDetail,
  PickedImage, RunSummary, SizeInfo, Target, TaskInfo, ThaanaMetrics,
} from '../../../bindings/edzet/internal/benchmark/models'

/** Live run progress, sent on `benchmark:progress` (not in the generated bindings). */
export interface ProgressEvent {
  runId: string
  status: RunStatus
  phase: 'started' | 'item_started' | 'item_completed' | 'finished'
  activeTarget?: Target
  activeTargetKey?: string
  activeTask?: TaskKind
  activeItemId?: string
  completed: number
  failed: number
  total: number
  scorecards: ModelScorecard[]
  error?: string
}

function summary(run: RunSummary): RunSummary {
  return { ...run, tasks: run.tasks ?? [], targets: run.targets ?? [], scorecards: run.scorecards ?? [] }
}

function detail(run: RunDetail): RunDetail {
  return { summary: summary(run.summary), items: run.items ?? [], results: run.results ?? [], arena: run.arena ?? [] }
}

export async function getCatalog(): Promise<Catalog> {
  const catalog = await service.GetCatalog()
  return { ...catalog, tasks: catalog.tasks ?? [], sizes: catalog.sizes ?? [], harnesses: catalog.harnesses ?? [], customOcr: catalog.customOcr ?? [] }
}

export async function downloadFenvaru(): Promise<DatasetStatus> {
  return service.DownloadFenvaru()
}

export async function startRun(cfg: RunConfig): Promise<string> {
  return service.StartRun(cfg)
}

export async function resumeRun(runId: string): Promise<void> {
  await service.ResumeRun(runId)
}

export async function cancelRun(runId: string): Promise<void> {
  await service.CancelRun(runId)
}

export async function listRuns(): Promise<RunSummary[]> {
  return ((await service.ListRuns()) ?? []).map(summary)
}

export async function getRun(runId: string): Promise<RunDetail> {
  return detail(await service.GetRun(runId))
}

export async function deleteRun(runId: string): Promise<void> {
  await service.DeleteRun(runId)
}

export async function submitArenaVote(runId: string, pairId: string, winner: string): Promise<RunDetail> {
  return detail(await service.SubmitArenaVote(runId, pairId, winner))
}

export async function listCustomOCR(): Promise<CustomOCRItem[]> {
  return (await service.ListCustomOCR()) ?? []
}

export async function addCustomOCR(input: AddCustomOCRInput): Promise<CustomOCRItem> {
  return service.AddCustomOCR(input)
}

export async function deleteCustomOCR(id: string): Promise<void> {
  await service.DeleteCustomOCR(id)
}

/** Opens the native image picker; every field is empty when cancelled. */
export async function pickOCRImage(): Promise<PickedImage> {
  return service.PickOCRImage()
}

export function onProgress(listener: (event: ProgressEvent) => void): () => void {
  return Events.On('benchmark:progress', event => {
    const data = event.data as ProgressEvent
    listener({ ...data, scorecards: data.scorecards ?? [] })
  })
}
