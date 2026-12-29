// Manual inspector requests only. Never send the workbook over the chart bridge.
import * as Service from '../../../bindings/edzet/internal/desktop/spreadsheetservice'
import type { ChartCellDelta, ChartJobInfo, ChartJobRef, ChartJobRequest } from '../../../bindings/edzet/internal/app/models'
import type { Chart, ChartPage, GraphScenePage, HierarchyScenePage, MapScenePage, Workbook } from '../../../bindings/edzet/internal/spreadsheets/models'
import { loadGraphScene, validateGraphScenePage, type GraphScene, type LoadGraphSceneOptions } from './chartGraph'
import { loadHierarchyScene, validateHierarchyScenePage, type HierarchyScene, type LoadHierarchySceneOptions } from './chartHierarchy'
import { loadMapScene, validateMapScenePage, type LoadMapSceneOptions, type MapScene } from './chartMap'

export type { ChartJobInfo, ChartPage, GraphScene, GraphScenePage, HierarchyScene, HierarchyScenePage, MapScene, MapScenePage }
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

export type ChartJobBridge = Pick<typeof Service, 'OpenChartJob' | 'ReadChartPage' | 'ReleaseChartJob'> &
  Partial<Pick<typeof Service, 'ReadChartGraphPage' | 'ReadChartMapPage' | 'ReadChartHierarchyPage'>>
type Bridge = ChartJobBridge
type Opening = ReturnType<Bridge['OpenChartJob']>
type Reading = ReturnType<Bridge['ReadChartPage']>
type GraphReading = ReturnType<typeof Service.ReadChartGraphPage>
type MapReading = ReturnType<typeof Service.ReadChartMapPage>
type HierarchyReading = ReturnType<typeof Service.ReadChartHierarchyPage>

function refOf({ id, version, handle }: ChartJobInfo): ChartJobRef {
  return { id, version, handle }
}

/** One inspector owns one client. Close when its revision, source or spec
 * changes and on teardown. Superseded operations resolve to undefined. */
export class ChartJobClient {
  private opening?: Opening
  private job?: ChartJobInfo
  private reading?: Reading
  private graphReading?: GraphReading
  private mapReading?: MapReading
  private hierarchyReading?: HierarchyReading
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

  /** Reads one byte-bounded graph scene page from the active preview job. */
  async graphPage(offset: number): Promise<GraphScenePage | undefined> {
    const job = this.job
    if (!job?.profile) throw new Error('Open a chart preview first.')
    if (!this.bridge.ReadChartGraphPage) throw new Error('Graph scene paging is unavailable.')
    if (job.expiresAt <= Date.now()) {
      void this.close()
      throw new Error('Chart preview expired. Refresh the inspector.')
    }
    if (!Number.isSafeInteger(offset) || offset < 0) {
      throw new Error('Invalid graph scene offset.')
    }
    if (this.inFlight >= 2) throw new Error('Wait for the current chart page to finish.')
    void this.graphReading?.cancel()
    const sequence = ++this.sequence
    const request = { ...refOf(job), sequence, offset }
    const call = this.graphReading = this.bridge.ReadChartGraphPage(request)
    this.inFlight++
    try {
      const page = await call
      if (this.graphReading !== call) return
      if (job.expiresAt <= Date.now()) throw new Error('Chart preview expired. Refresh the inspector.')
      validateGraphScenePage(page, sequence, offset)
      return page
    } catch (error) {
      if (this.graphReading === call) {
        void this.close()
        throw error
      }
    } finally {
      this.inFlight--
      if (this.graphReading === call) this.graphReading = undefined
    }
  }

  /** Sequentially pages and merges the complete graph scene for the open job. */
  async graphScene(options: Omit<LoadGraphSceneOptions, 'startSequence' | 'checkSequence'> = {}): Promise<GraphScene | undefined> {
    const job = this.job
    if (!job?.profile) throw new Error('Open a chart preview first.')
    return loadGraphScene(
      offset => {
        if (this.job !== job) return Promise.resolve(undefined)
        return this.graphPage(offset)
      },
      { ...options, checkSequence: false },
    )
  }

  /** Reads one byte-bounded map scene page from the active preview job. */
  async mapPage(offset: number): Promise<MapScenePage | undefined> {
    const job = this.job
    if (!job?.profile) throw new Error('Open a chart preview first.')
    if (!this.bridge.ReadChartMapPage) throw new Error('Map scene paging is unavailable.')
    if (job.expiresAt <= Date.now()) {
      void this.close()
      throw new Error('Chart preview expired. Refresh the inspector.')
    }
    if (!Number.isSafeInteger(offset) || offset < 0) {
      throw new Error('Invalid map scene offset.')
    }
    if (this.inFlight >= 2) throw new Error('Wait for the current chart page to finish.')
    void this.mapReading?.cancel()
    const sequence = ++this.sequence
    const request = { ...refOf(job), sequence, offset }
    const call = this.mapReading = this.bridge.ReadChartMapPage(request)
    this.inFlight++
    try {
      const page = await call
      if (this.mapReading !== call) return
      if (job.expiresAt <= Date.now()) throw new Error('Chart preview expired. Refresh the inspector.')
      validateMapScenePage(page, sequence, offset)
      return page
    } catch (error) {
      if (this.mapReading === call) {
        void this.close()
        throw error
      }
    } finally {
      this.inFlight--
      if (this.mapReading === call) this.mapReading = undefined
    }
  }

  /** Sequentially pages and merges the complete map scene for the open job. */
  async mapScene(options: Omit<LoadMapSceneOptions, 'startSequence' | 'checkSequence'> = {}): Promise<MapScene | undefined> {
    const job = this.job
    if (!job?.profile) throw new Error('Open a chart preview first.')
    return loadMapScene(
      offset => {
        if (this.job !== job) return Promise.resolve(undefined)
        return this.mapPage(offset)
      },
      { ...options, checkSequence: false },
    )
  }

  /** Reads one byte-bounded hierarchy scene page from the active preview job. */
  async hierarchyPage(offset: number): Promise<HierarchyScenePage | undefined> {
    const job = this.job
    if (!job?.profile) throw new Error('Open a chart preview first.')
    if (!this.bridge.ReadChartHierarchyPage) throw new Error('Hierarchy scene paging is unavailable.')
    if (job.expiresAt <= Date.now()) {
      void this.close()
      throw new Error('Chart preview expired. Refresh the inspector.')
    }
    if (!Number.isSafeInteger(offset) || offset < 0) {
      throw new Error('Invalid hierarchy scene offset.')
    }
    if (this.inFlight >= 2) throw new Error('Wait for the current chart page to finish.')
    void this.hierarchyReading?.cancel()
    const sequence = ++this.sequence
    const request = { ...refOf(job), sequence, offset }
    const call = this.hierarchyReading = this.bridge.ReadChartHierarchyPage(request)
    this.inFlight++
    try {
      const page = await call
      if (this.hierarchyReading !== call) return
      if (job.expiresAt <= Date.now()) throw new Error('Chart preview expired. Refresh the inspector.')
      validateHierarchyScenePage(page, sequence, offset)
      return page
    } catch (error) {
      if (this.hierarchyReading === call) {
        void this.close()
        throw error
      }
    } finally {
      this.inFlight--
      if (this.hierarchyReading === call) this.hierarchyReading = undefined
    }
  }

  /** Sequentially pages and merges the complete hierarchy scene for the open job. */
  async hierarchyScene(options: Omit<LoadHierarchySceneOptions, 'startSequence' | 'checkSequence'> = {}): Promise<HierarchyScene | undefined> {
    const job = this.job
    if (!job?.profile) throw new Error('Open a chart preview first.')
    return loadHierarchyScene(
      offset => {
        if (this.job !== job) return Promise.resolve(undefined)
        return this.hierarchyPage(offset)
      },
      { ...options, checkSequence: false },
    )
  }

  close(): Promise<void> {
    const job = this.job
    this.job = undefined
    void this.opening?.cancel()
    void this.reading?.cancel()
    void this.graphReading?.cancel()
    void this.mapReading?.cancel()
    void this.hierarchyReading?.cancel()
    this.opening = undefined
    this.reading = undefined
    this.graphReading = undefined
    this.mapReading = undefined
    this.hierarchyReading = undefined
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

export interface LoadSavedMapSceneOptions extends Omit<LoadMapSceneOptions, 'startSequence' | 'checkSequence'> {
  bridge?: ChartJobBridge
}

/**
 * Streams a complete MapScene for a saved local-GeoJSON chart from Go and
 * releases the server-side chart job handle immediately once paging finishes.
 */
export async function loadSavedMapScene(
  input: ChartJobInput,
  options: LoadSavedMapSceneOptions = {},
): Promise<{ info: ChartJobInfo; scene: MapScene } | undefined> {
  const { bridge, signal, onProgress } = options
  const client = new ChartJobClient(bridge)
  const onAbort = () => { void client.close() }
  signal?.addEventListener('abort', onAbort, { once: true })
  try {
    if (signal?.aborted) return undefined
    const info = await client.open(input)
    if (!info || signal?.aborted) return undefined
    if (!info.profile?.map) {
      throw new Error('Map scene preview is unavailable for this chart.')
    }
    const scene = await client.mapScene({ signal, onProgress })
    if (!scene || signal?.aborted) return undefined
    return { info, scene }
  } finally {
    signal?.removeEventListener('abort', onAbort)
    await client.close()
  }
}
