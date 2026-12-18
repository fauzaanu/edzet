// Manual inspector requests only. Never send the workbook over the chart bridge.
import * as Service from '../../../bindings/edzet/internal/desktop/spreadsheetservice'
import type { ChartCellDelta, ChartJobInfo, ChartJobRef, ChartJobRequest } from '../../../bindings/edzet/internal/app/models'
import type { Chart, ChartPage, Workbook } from '../../../bindings/edzet/internal/spreadsheets/models'

export type { ChartJobInfo, ChartPage }
export type ChartJobInput = {
  id: string
  version: number
  sheet: string
} & ({ spec: Chart; chartId?: never } | { chartId: string; spec?: never })
  & ({ saved: Workbook; current: Workbook } | { saved?: never; current?: never })

// Mirror Go's encoding/json HTML and line separator escaping. Count each edit
// separately so a large paste never produces a workbook-sized JSON string.
const encoder = new TextEncoder()
function encodedBytes(value: unknown) {
  return encoder.encode(JSON.stringify(value).replace(/[<>&\u2028\u2029]/g, '000000')).length
}

export function chartJobRequest(input: ChartJobInput): ChartJobRequest {
  const { id, version, sheet, spec, chartId, saved, current } = input
  if (!id || !sheet || !Number.isSafeInteger(version) || version < 1 || !!spec === !!chartId) {
    throw new Error('Select a saved spreadsheet and one chart to inspect.')
  }
  const request: ChartJobRequest = { id, version, sheet, spec, chartId }
  let budget = 224 * 1024 - encodedBytes(request)
  if (budget < 0) throw new Error('Reduce the chart specification before inspecting data.')
  if (!saved && !current) return request
  if (!saved?.sheets || !current?.sheets || saved.sheets.length !== current.sheets.length) {
    throw new Error('Save sheet changes before inspecting chart data.')
  }
  const deltas: ChartCellDelta[] = []
  for (const [index, source] of saved.sheets.entries()) {
    const target = current.sheets[index]
    if (!source || !target || source.name !== target.name) {
      throw new Error('Save sheet changes before inspecting chart data.')
    }
    const name = target.name
    const before = source.cells ?? {}
    const after = target.cells ?? {}
    function add(ref: string, raw: string) {
      const delta = { sheet: name, ref, raw }
      budget -= encodedBytes(delta) + (deltas.length ? 1 : ',"deltas":[]'.length)
      if (budget < 0 || deltas.length >= 1024) throw new Error('Save large edits before inspecting chart data.')
      deltas.push(delta)
    }
    for (const ref in after) {
      if ((after[ref] ?? '') !== (before[ref] ?? '')) add(ref, after[ref] ?? '')
    }
    for (const ref in before) {
      if (before[ref] && !(ref in after)) add(ref, '')
    }
  }
  if (deltas.length) request.deltas = deltas
  return request
}

type Bridge = Pick<typeof Service, 'OpenChartJob' | 'ReadChartPage' | 'ReleaseChartJob'>
type Opening = ReturnType<Bridge['OpenChartJob']>
type Reading = ReturnType<Bridge['ReadChartPage']>

function refOf({ id, version, handle }: ChartJobInfo): ChartJobRef {
  return { id, version, handle }
}

/** One inspector owns one client. Close when its revision, source or spec
 * changes and on teardown. Superseded operations resolve to undefined. */
export class ChartJobClient {
  private opening?: Opening
  private job?: ChartJobInfo
  private reading?: Reading
  private sequence = 0
  private inFlight = 0

  constructor(private bridge: Bridge = Service) {}

  async open(input: ChartJobInput): Promise<ChartJobInfo | undefined> {
    void this.close()
    const request = chartJobRequest(input)
    const call = this.opening = this.bridge.OpenChartJob(request)
    try {
      const info = await call
      if (this.opening !== call) {
        void this.release(info)
        return
      }
      if (!info.profile || !info.handle || info.id !== request.id || info.version !== request.version ||
          info.sheet !== request.sheet || info.expiresAt <= Date.now()) {
        void this.release(info)
        throw new Error('Chart preview is stale. Refresh the inspector.')
      }
      this.job = info
      return info
    } catch (error) {
      if (this.opening === call) throw error
    } finally {
      if (this.opening === call) this.opening = undefined
    }
  }

  /** Follow nextOffset, as long labels or wide sources may shorten a page. */
  async page(offset: number, limit = 50): Promise<ChartPage | undefined> {
    const job = this.job
    if (!job?.profile) throw new Error('Open a chart preview first.')
    if (job.expiresAt <= Date.now()) {
      void this.close()
      throw new Error('Chart preview expired. Refresh the inspector.')
    }
    const rows = job.profile.rows
    if (!Number.isSafeInteger(offset) || offset < 0 || offset > rows || !Number.isSafeInteger(limit) || limit < 1) {
      throw new Error('Invalid chart page bounds.')
    }
    if (this.inFlight >= 2) throw new Error('Wait for the current chart page to finish.')
    void this.reading?.cancel()
    const sequence = ++this.sequence
    const request = { ...refOf(job), sequence, offset, limit: Math.min(limit, 2048) }
    const call = this.reading = this.bridge.ReadChartPage(request)
    this.inFlight++
    try {
      const page = await call
      if (this.reading !== call) return
      if (job.expiresAt <= Date.now()) throw new Error('Chart preview expired. Refresh the inspector.')
      const count = page.labels?.length ?? 0
      const next = offset + count
      if (page.sequence !== sequence || page.offset !== offset || !page.labels || !page.columns?.length ||
          count > request.limit || next > rows || (offset < rows && !count) ||
          (next < rows ? page.nextOffset !== next : page.nextOffset != null) ||
          (page.elapsed && page.elapsed.length !== count) ||
          page.columns.some(c => c.values?.length !== count || c.gaps?.length !== count ||
            [c.x, c.size, c.base, c.end].some(v => v && v.length !== count))) {
        throw new Error('Invalid chart page. Refresh the inspector.')
      }
      return page
    } catch (error) {
      if (this.reading === call) {
        void this.close()
        throw error
      }
    } finally {
      this.inFlight--
      if (this.reading === call) this.reading = undefined
    }
  }

  close(): Promise<void> {
    const job = this.job
    this.job = undefined
    void this.opening?.cancel()
    void this.reading?.cancel()
    this.opening = undefined
    this.reading = undefined
    return job ? this.release(job) : Promise.resolve()
  }

  private async release(info: ChartJobInfo) {
    try {
      await this.bridge.ReleaseChartJob(refOf(info))
    } catch {
      // A closed window or expired job can lose the acknowledgement. The
      // desktop pool also expires every handle on a fixed two-minute timer.
    }
  }
}
