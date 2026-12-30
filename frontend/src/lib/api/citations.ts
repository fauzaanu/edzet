import { Call } from '../core/runtime'
import type { Library, Reference, StyleID } from '../citations'

export type CitationLocale = 'auto' | 'en' | 'dv'
export type ReferenceFormat = 'auto' | 'bibtex' | 'ris' | 'csl-json'
export type ExportReferenceFormat = 'bibtex' | 'ris' | 'csl-json'

export interface FormattedReferencePreview {
  id: string
  text: string
  html: string
  dir: 'ltr' | 'rtl' | string
  number?: number
}

export interface DocumentCitations {
  documentId: string
  version: number
  library: Library
  style: StyleID
  locale: CitationLocale | string
  citeCounts: Record<string, number>
  previews: Record<string, FormattedReferencePreview>
}

export interface AddReferenceResult {
  reference: Reference
  duplicate?: boolean
  existingId?: string
  citations: DocumentCitations
}

export interface ImportReferencesResult {
  format: string
  added: string[]
  skipped: string[]
  warnings?: string[]
  citations: DocumentCitations
}

export type AuditSeverity = 'error' | 'warning' | 'info'

export interface AuditFinding {
  severity: AuditSeverity
  code: string
  blockRef?: string
  line?: number
  citeKey?: string
  excerpt?: string
  field?: string
  message: string
  suggestedFix?: string
  advisory?: boolean
}

export interface AuditSummary {
  errors: number
  warnings: number
  info: number
  totalCitations: number
  uniqueCited: number
  librarySize: number
  byCode: Record<string, number>
}

export interface AuditReport {
  style: StyleID
  findings: AuditFinding[]
  summary: AuditSummary
}

export type OverlapScope = 'vault_docs' | 'browser_trails' | 'vault_pdfs'
export type OverlapStatus = 'VERBATIM_UNCITED' | 'UNQUOTED_CITED' | 'QUOTED_VERIFIED'

export interface PhraseOverlapRequest {
  documentId: string
  scopes?: OverlapScope[]
  shingleSize?: number
  minWords?: number
  winnowWindow?: number
}

export interface OverlapMatch {
  status: OverlapStatus
  severity: 'high' | 'medium' | 'pass' | string
  blockRef: string
  line: number
  startOffset: number
  endOffset: number
  matchedText: string
  wordCount: number
  sourceId: string
  sourceKind: 'vault_doc' | 'browser_trail' | 'vault_pdf' | string
  sourceTitle: string
  sourceUrl?: string
  sourceCiteKey?: string
  quoted: boolean
  cited: boolean
  citeKeys?: string[]
}

export interface OverlapReport {
  matches: OverlapMatch[]
  highCount: number
  mediumCount: number
  verifiedCount: number
  sourcesScanned: number
  blocksScanned: number
  scopeDisclaimer: string
}

export interface ExactPhraseQuery {
  query: string
  phrase: string
  blockRef: string
  line: number
  wordCount: number
  score: number
}

export const OVERLAP_SCOPE_DISCLAIMER =
  'Checks local vault docs, Browser Trails & imported assets — not an external plagiarism database'

const SERVICE = 'CitationsService'

export async function getDocumentCitations(docId: string): Promise<DocumentCitations> {
  const res = await Call.ByName<DocumentCitations>(SERVICE, 'GetDocumentCitations', docId)
  return normalizeDocumentCitations(res)
}

export async function addReference(docId: string, version: number, ref: Reference): Promise<AddReferenceResult> {
  const res = await Call.ByName<AddReferenceResult>(SERVICE, 'AddReference', docId, version, ref)
  return {
    ...res,
    citations: normalizeDocumentCitations(res.citations),
  }
}

export async function updateReference(
  docId: string,
  version: number,
  key: string,
  ref: Reference,
): Promise<DocumentCitations> {
  const res = await Call.ByName<DocumentCitations>(SERVICE, 'UpdateReference', docId, version, key, ref)
  return normalizeDocumentCitations(res)
}

export async function removeReference(
  docId: string,
  version: number,
  key: string,
  force = false,
): Promise<DocumentCitations> {
  const res = await Call.ByName<DocumentCitations>(SERVICE, 'RemoveReference', docId, version, key, force)
  return normalizeDocumentCitations(res)
}

export async function importReferences(
  docId: string,
  version: number,
  format: ReferenceFormat,
  raw: string,
): Promise<ImportReferencesResult> {
  const res = await Call.ByName<ImportReferencesResult>(SERVICE, 'ImportReferences', docId, version, format, raw)
  return {
    ...res,
    added: res.added ?? [],
    skipped: res.skipped ?? [],
    warnings: res.warnings ?? [],
    citations: normalizeDocumentCitations(res.citations),
  }
}

export async function exportReferences(docId: string, format: ExportReferenceFormat): Promise<string> {
  return (await Call.ByName<string>(SERVICE, 'ExportReferences', docId, format)) ?? ''
}

export async function setCitationStyle(
  docId: string,
  version: number,
  style: StyleID,
  locale: CitationLocale | string = 'auto',
  insertBibliography = false,
): Promise<DocumentCitations> {
  const res = await Call.ByName<DocumentCitations>(
    SERVICE,
    'SetCitationStyle',
    docId,
    version,
    style,
    locale,
    insertBibliography,
  )
  return normalizeDocumentCitations(res)
}

export async function auditDocumentCitations(docId: string): Promise<AuditReport> {
  const res = await Call.ByName<AuditReport>(SERVICE, 'AuditDocumentCitations', docId)
  return {
    ...res,
    findings: res.findings ?? [],
    summary: {
      errors: res.summary?.errors ?? 0,
      warnings: res.summary?.warnings ?? 0,
      info: res.summary?.info ?? 0,
      totalCitations: res.summary?.totalCitations ?? 0,
      uniqueCited: res.summary?.uniqueCited ?? 0,
      librarySize: res.summary?.librarySize ?? 0,
      byCode: res.summary?.byCode ?? {},
    },
  }
}

export async function checkDocumentPhraseOverlap(req: PhraseOverlapRequest): Promise<OverlapReport> {
  const res = await Call.ByName<OverlapReport>(SERVICE, 'CheckDocumentPhraseOverlap', req)
  return {
    ...res,
    matches: res.matches ?? [],
    scopeDisclaimer: res.scopeDisclaimer || OVERLAP_SCOPE_DISCLAIMER,
  }
}

export async function extractDocumentExactPhrases(docId: string, maxQueries = 8): Promise<ExactPhraseQuery[]> {
  return (await Call.ByName<ExactPhraseQuery[]>(SERVICE, 'ExtractDocumentExactPhrases', docId, maxQueries)) ?? []
}

function normalizeDocumentCitations(res: DocumentCitations | null | undefined): DocumentCitations {
  return {
    documentId: res?.documentId ?? '',
    version: res?.version ?? 0,
    library: {
      version: res?.library?.version ?? 1,
      items: res?.library?.items ?? [],
    },
    style: res?.style ?? 'apa7',
    locale: res?.locale ?? 'auto',
    citeCounts: res?.citeCounts ?? {},
    previews: res?.previews ?? {},
  }
}
