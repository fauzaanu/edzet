import { Events } from '@wailsio/runtime'
import * as service from '../../../bindings/edzet/internal/desktop/dhivehiservice'
import type {
  CheckOptions,
  CheckResult,
  CheckSummary,
  CustomWord,
  DatasetInfo,
  Entry,
  ExplainWordRequest,
  ExplainWordResult,
  Fix,
  Issue,
  LookupResult,
  PhraseAlternative,
  ReviewSuggestion,
  ReviewTextRequest,
  ReviewTextResult,
  Status,
} from '../../../bindings/edzet/internal/dhivehi/models'

export { IssueKind, Severity } from '../../../bindings/edzet/internal/dhivehi/models'
export type {
  CheckOptions,
  CheckResult,
  CheckSummary,
  CustomWord,
  DatasetInfo,
  Entry,
  ExplainWordRequest,
  ExplainWordResult,
  Fix,
  Issue,
  LookupResult,
  PhraseAlternative,
  ReviewSuggestion,
  ReviewTextRequest,
  ReviewTextResult,
  Status,
}

/** Live download/import progress emitted on `dhivehi:progress`. */
export interface DhivehiProgressEvent {
  packId: 'radheef' | 'wiktionary' | string
  stage: 'started' | 'downloading' | 'importing' | 'completed' | 'failed'
  downloadedBytes: number
  totalBytes: number
  percent: number
  entryCount: number
  error?: string
}

function normalizeCheckResult(result: CheckResult): CheckResult {
  return {
    ...result,
    issues: (result.issues ?? []).map(issue => ({
      ...issue,
      fixes: issue.fixes ?? [],
    })),
  }
}

function normalizeLookupResult(result: LookupResult): LookupResult {
  return {
    ...result,
    entries: result.entries ?? [],
    issues: (result.issues ?? []).map(issue => ({
      ...issue,
      fixes: issue.fixes ?? [],
    })),
    suggestions: result.suggestions ?? [],
  }
}

export async function getStatus(projectId = ''): Promise<Status> {
  return service.GetStatus(projectId)
}

export async function downloadRadheef(): Promise<Status> {
  return service.DownloadRadheef()
}

export async function downloadWiktionary(): Promise<Status> {
  return service.DownloadWiktionary()
}

export async function deleteDataset(id: string): Promise<Status> {
  return service.DeleteDataset(id)
}

export async function pickAndImportPack(): Promise<Status> {
  return service.PickAndImportPack()
}

export async function importPackBytes(filename: string, dataBase64: string): Promise<Status> {
  return service.ImportPackBytes(filename, dataBase64)
}

export async function lookupWord(word: string, projectId = ''): Promise<LookupResult> {
  return normalizeLookupResult(await service.LookupWord(word, projectId))
}

export async function searchDictionary(query: string, projectId = '', limit = 25): Promise<Entry[]> {
  return (await service.SearchDictionary(query, projectId, limit)) ?? []
}

export async function checkText(text: string, projectId: string, opts: CheckOptions): Promise<CheckResult> {
  return normalizeCheckResult(await service.CheckText(text, projectId, opts))
}

export async function listCustomWords(scope: 'personal' | 'vault', projectId = ''): Promise<CustomWord[]> {
  return (await service.ListCustomWords(scope, projectId)) ?? []
}

export async function addCustomWord(
  scope: 'personal' | 'vault',
  projectId: string,
  word: string,
  definition = '',
  note = '',
): Promise<CustomWord> {
  return service.AddCustomWord(scope, projectId, word, definition, note)
}

export async function removeCustomWord(scope: 'personal' | 'vault', projectId: string, word: string): Promise<void> {
  await service.RemoveCustomWord(scope, projectId, word)
}

function normalizeExplainResult(result: ExplainWordResult): ExplainWordResult {
  return {
    ...result,
    alternatives: result.alternatives ?? [],
  }
}

function normalizeReviewResult(result: ReviewTextResult): ReviewTextResult {
  return {
    ...result,
    suggestions: result.suggestions ?? [],
  }
}

/** Pure local read of previously cached AI explanation (zero AI call). */
export async function getCachedWordAI(word: string, sentence = '', model = ''): Promise<ExplainWordResult | null> {
  const res = await service.GetCachedWordAI(word, sentence, model)
  return res ? normalizeExplainResult(res) : null
}

/** Explicit on-demand AI contextual word explanation. */
export async function explainWordAI(req: ExplainWordRequest): Promise<ExplainWordResult> {
  return normalizeExplainResult(await service.ExplainWordAI(req))
}

/** Explicit on-demand AI language review of Dhivehi text. */
export async function reviewTextAI(req: ReviewTextRequest): Promise<ReviewTextResult> {
  return normalizeReviewResult(await service.ReviewTextAI(req))
}

/** Cancels an in-flight Dhivehi AI run (or all active runs if runId is empty). */
export async function cancelAIRun(runId = ''): Promise<void> {
  await service.CancelAIRun(runId)
}

export function onDhivehiProgress(listener: (event: DhivehiProgressEvent) => void): () => void {
  try {
    return Events.On('dhivehi:progress', event => {
      const data = event?.data as DhivehiProgressEvent | undefined
      if (data) listener(data)
    })
  } catch {
    return () => {}
  }
}
