// Pure state, cycle-detection, formatting, and playback helpers for
// Interactive Dashboards & Story Steps (Edzet issue #144 M4).
import type {
  CrossFilterLink,
  DashboardControl,
  DashboardControlState,
  DashboardEvaluation as GeneratedDashboardEvaluation,
  DashboardPanel,
  DashboardPanelResult as GeneratedDashboardPanelResult,
  DashboardSpec,
  ExportDataAudit,
  GaugeResult,
  GaugeThreshold,
  MapCameraStep,
  NumericRangeSelection,
  PanelBrushSelection,
  PanelSortOverride,
  ScorecardResult,
  SelectionState,
  StorySpec,
  StoryStep,
  TableResult,
  TimelineSelection,
  TypedFilterValue,
} from '../../../bindings/edzet/internal/spreadsheets/models'

export interface DashboardPanelResult extends GeneratedDashboardPanelResult {
  brushField?: string
  brushValues?: TypedFilterValue[] | null
}

export interface DashboardEvaluation extends Omit<GeneratedDashboardEvaluation, 'panels'> {
  panels: DashboardPanelResult[] | null
}

export type {
  CrossFilterLink,
  DashboardControl,
  DashboardControlState,
  DashboardPanel,
  DashboardSpec,
  ExportDataAudit,
  GaugeResult,
  GaugeThreshold,
  MapCameraStep,
  NumericRangeSelection,
  PanelBrushSelection,
  PanelSortOverride,
  ScorecardResult,
  SelectionState,
  StorySpec,
  StoryStep,
  TableResult,
  TimelineSelection,
  TypedFilterValue,
}

export const DASHBOARD_SCHEMA = 1
export const STORY_SCHEMA = 1

// ------------------------------------------------------------------ Typed filters

function finiteNumber(n: number | null | undefined): number | null {
  return typeof n === 'number' && Number.isFinite(n) ? n : null
}

function round15(n: number): number {
  return Number(n.toPrecision(15))
}

export function cloneTypedFilterValue(v: TypedFilterValue): TypedFilterValue {
  const out: TypedFilterValue = { kind: v.kind }
  if (v.kind === 'text') out.text = v.text ?? ''
  else if (v.kind === 'number') out.num = finiteNumber(v.num)
  else if (v.kind === 'bool') out.bool = Boolean(v.bool)
  return out
}

export function typedFilterKey(v: TypedFilterValue): string {
  switch (v.kind) {
    case 'text':
      return `text:${v.text ?? ''}`
    case 'number': {
      const n = finiteNumber(v.num)
      return n === null ? 'number:invalid' : `number:${round15(n)}`
    }
    case 'bool':
      return `bool:${Boolean(v.bool)}`
    case 'empty':
      return 'empty:'
    default:
      return `${v.kind}:${v.text ?? ''}`
  }
}

export function typedFilterEquals(a: TypedFilterValue, b: TypedFilterValue): boolean {
  return typedFilterKey(a) === typedFilterKey(b)
}

export function typedFilterLabel(v: TypedFilterValue): string {
  switch (v.kind) {
    case 'text':
      return v.text ?? ''
    case 'number':
      return formatDashboardNumber(v.num)
    case 'bool':
      return v.bool ? 'TRUE' : 'FALSE'
    case 'empty':
      return '(Blank)'
    default:
      return v.text ?? ''
  }
}

// ------------------------------------------------------------------ Selection state

export function cloneSelection(sel?: SelectionState | null): SelectionState {
  const out: SelectionState = {}
  if (!sel) return out
  if (sel.reset) out.reset = true
  if (sel.slicers && Object.keys(sel.slicers).length > 0) {
    out.slicers = {}
    for (const [k, vals] of Object.entries(sel.slicers)) {
      if (vals === undefined) continue
      out.slicers[k] = (vals ?? []).map(cloneTypedFilterValue)
    }
  }
  if (sel.timelines && Object.keys(sel.timelines).length > 0) {
    out.timelines = {}
    for (const [k, tl] of Object.entries(sel.timelines)) {
      if (!tl) continue
      const copy: TimelineSelection = {}
      if (finiteNumber(tl.startSerial) !== null) copy.startSerial = tl.startSerial
      if (finiteNumber(tl.endSerial) !== null) copy.endSerial = tl.endSerial
      if (tl.startDate) copy.startDate = tl.startDate
      if (tl.endDate) copy.endDate = tl.endDate
      out.timelines[k] = copy
    }
  }
  if (sel.ranges && Object.keys(sel.ranges).length > 0) {
    out.ranges = {}
    for (const [k, r] of Object.entries(sel.ranges)) {
      if (!r) continue
      const copy: NumericRangeSelection = {}
      if (finiteNumber(r.min) !== null) copy.min = r.min
      if (finiteNumber(r.max) !== null) copy.max = r.max
      out.ranges[k] = copy
    }
  }
  if (sel.measures && Object.keys(sel.measures).length > 0) {
    out.measures = {}
    for (const [k, v] of Object.entries(sel.measures)) {
      if (v !== undefined) out.measures[k] = v
    }
  }
  if (sel.brushes && Object.keys(sel.brushes).length > 0) {
    out.brushes = {}
    for (const [k, b] of Object.entries(sel.brushes)) {
      if (!b) continue
      const copy: PanelBrushSelection = {}
      if (b.field) copy.field = b.field
      if (b.values?.length) copy.values = b.values.map(cloneTypedFilterValue)
      if (b.entityIds?.length) copy.entityIds = [...b.entityIds]
      if (b.rowRefs?.length) copy.rowRefs = [...b.rowRefs]
      out.brushes[k] = copy
    }
  }
  if (sel.sort && Object.keys(sel.sort).length > 0) {
    out.sort = {}
    for (const [k, s] of Object.entries(sel.sort)) {
      if (!s) continue
      out.sort[k] = { ...s }
    }
  }
  return out
}

/**
 * Purely overlays session overrides onto saved defaults without mutating either input.
 * Mirrors `resolveEffectiveSelection` in internal/spreadsheets/dashboard.go.
 */
export function mergeSelection(
  defaults?: SelectionState | null,
  session?: SelectionState | null,
): SelectionState {
  const effective = cloneSelection(defaults)
  delete effective.reset
  if (!session || session.reset) {
    return effective
  }

  if (session.slicers) {
    for (const [k, vals] of Object.entries(session.slicers)) {
      if (vals === undefined) continue
      effective.slicers ??= {}
      effective.slicers[k] = (vals ?? []).map(cloneTypedFilterValue)
    }
  }

  if (session.timelines) {
    for (const [k, tl] of Object.entries(session.timelines)) {
      if (!tl) continue
      effective.timelines ??= {}
      const copy: TimelineSelection = {}
      if (finiteNumber(tl.startSerial) !== null) copy.startSerial = tl.startSerial
      if (finiteNumber(tl.endSerial) !== null) copy.endSerial = tl.endSerial
      if (tl.startDate) copy.startDate = tl.startDate
      if (tl.endDate) copy.endDate = tl.endDate
      effective.timelines[k] = copy
    }
  }

  if (session.ranges) {
    for (const [k, r] of Object.entries(session.ranges)) {
      if (!r) continue
      effective.ranges ??= {}
      const copy: NumericRangeSelection = {}
      if (finiteNumber(r.min) !== null) copy.min = r.min
      if (finiteNumber(r.max) !== null) copy.max = r.max
      effective.ranges[k] = copy
    }
  }

  if (session.measures) {
    for (const [k, v] of Object.entries(session.measures)) {
      if (v === undefined) continue
      effective.measures ??= {}
      effective.measures[k] = v
    }
  }

  if (session.brushes) {
    for (const [k, b] of Object.entries(session.brushes)) {
      if (!b) continue
      effective.brushes ??= {}
      const copy: PanelBrushSelection = {}
      if (b.field) copy.field = b.field
      if (b.values?.length) copy.values = b.values.map(cloneTypedFilterValue)
      if (b.entityIds?.length) copy.entityIds = [...b.entityIds]
      if (b.rowRefs?.length) copy.rowRefs = [...b.rowRefs]
      effective.brushes[k] = copy
    }
  }

  if (session.sort) {
    for (const [k, s] of Object.entries(session.sort)) {
      if (!s) continue
      effective.sort ??= {}
      effective.sort[k] = { ...s }
    }
  }

  return effective
}

/**
 * Produces a canonical JSON string for semantic comparison of SelectionState values,
 * treating empty/unset control entries consistently so clearing back to defaults reads clean.
 */
function canonicalSelectionKey(sel?: SelectionState | null): string {
  const slicers: Record<string, string[]> = {}
  for (const k of Object.keys(sel?.slicers ?? {}).sort()) {
    const vals = (sel?.slicers?.[k] ?? []).map(typedFilterKey).sort()
    if (vals.length > 0) slicers[k] = vals
  }

  const timelines: Record<string, { startDate?: string; endDate?: string; startSerial?: number; endSerial?: number }> = {}
  for (const k of Object.keys(sel?.timelines ?? {}).sort()) {
    const tl = sel?.timelines?.[k]
    if (!tl) continue
    const entry: { startDate?: string; endDate?: string; startSerial?: number; endSerial?: number } = {}
    if (tl.startDate?.trim()) entry.startDate = tl.startDate.trim()
    if (tl.endDate?.trim()) entry.endDate = tl.endDate.trim()
    const ss = finiteNumber(tl.startSerial)
    const es = finiteNumber(tl.endSerial)
    if (ss !== null) entry.startSerial = round15(ss)
    if (es !== null) entry.endSerial = round15(es)
    if (Object.keys(entry).length > 0) timelines[k] = entry
  }

  const ranges: Record<string, { min?: number; max?: number }> = {}
  for (const k of Object.keys(sel?.ranges ?? {}).sort()) {
    const r = sel?.ranges?.[k]
    if (!r) continue
    const entry: { min?: number; max?: number } = {}
    const lo = finiteNumber(r.min)
    const hi = finiteNumber(r.max)
    if (lo !== null) entry.min = round15(lo)
    if (hi !== null) entry.max = round15(hi)
    if (Object.keys(entry).length > 0) ranges[k] = entry
  }

  const measures: Record<string, string> = {}
  for (const k of Object.keys(sel?.measures ?? {}).sort()) {
    const m = sel?.measures?.[k]?.trim()
    if (m) measures[k] = m
  }

  const brushes: Record<string, { field: string; values: string[]; entityIds: string[]; rowRefs: number[] }> = {}
  for (const k of Object.keys(sel?.brushes ?? {}).sort()) {
    const b = sel?.brushes?.[k]
    if (!b) continue
    const values = (b.values ?? []).map(typedFilterKey).sort()
    const entityIds = [...(b.entityIds ?? [])].sort()
    const rowRefs = [...(b.rowRefs ?? [])].sort((a, c) => a - c)
    if (values.length > 0 || entityIds.length > 0 || rowRefs.length > 0) {
      brushes[k] = { field: b.field ?? '', values, entityIds, rowRefs }
    }
  }

  const sort: Record<string, { field: string; dir: string; page: number; pageSize: number }> = {}
  for (const k of Object.keys(sel?.sort ?? {}).sort()) {
    const s = sel?.sort?.[k]
    if (!s) continue
    const field = s.field ?? ''
    const dir = s.dir ?? ''
    const page = s.page ?? 0
    const pageSize = s.pageSize ?? 0
    if (field || dir || page > 0 || pageSize > 0) {
      sort[k] = { field, dir, page, pageSize }
    }
  }

  return JSON.stringify({ slicers, timelines, ranges, measures, brushes, sort })
}

/**
 * Returns true iff the active selection semantically differs from the saved defaults.
 */
export function isSelectionModified(
  defaults?: SelectionState | null,
  active?: SelectionState | null,
): boolean {
  if (!active || active.reset) return false
  return canonicalSelectionKey(defaults) !== canonicalSelectionKey(active)
}

/**
 * Returns true iff promoting the active selection (after stripping session-private controls)
 * actually changes the saved dashboard defaults.
 */
export function canSaveSelectionAsDefaults(
  defaults?: SelectionState | null,
  active?: SelectionState | null,
  privateControlIds?: Iterable<string>,
): boolean {
  if (!active || active.reset) return false
  return isSelectionModified(
    defaults,
    sanitizeSelectionForDefaults(active, privateControlIds),
  )
}

/**
 * Returns a clean SelectionState suitable for persisting as DashboardSpec.Defaults
 * (strips `reset`, empty entries, and private controls when requested).
 */
export function sanitizeSelectionForDefaults(
  selection?: SelectionState | null,
  privateControlIds?: Iterable<string>,
): SelectionState {
  const privateSet = new Set(privateControlIds ?? [])
  const out: SelectionState = {}

  if (selection?.slicers) {
    const slicers: Record<string, TypedFilterValue[]> = {}
    for (const [k, vals] of Object.entries(selection.slicers)) {
      if (privateSet.has(k) || !vals?.length) continue
      slicers[k] = vals.map(cloneTypedFilterValue)
    }
    if (Object.keys(slicers).length > 0) out.slicers = slicers
  }

  if (selection?.timelines) {
    const timelines: Record<string, TimelineSelection> = {}
    for (const [k, tl] of Object.entries(selection.timelines)) {
      if (privateSet.has(k) || !tl) continue
      const copy: TimelineSelection = {}
      if (tl.startDate?.trim()) copy.startDate = tl.startDate.trim()
      if (tl.endDate?.trim()) copy.endDate = tl.endDate.trim()
      if (finiteNumber(tl.startSerial) !== null) copy.startSerial = tl.startSerial
      if (finiteNumber(tl.endSerial) !== null) copy.endSerial = tl.endSerial
      if (Object.keys(copy).length > 0) timelines[k] = copy
    }
    if (Object.keys(timelines).length > 0) out.timelines = timelines
  }

  if (selection?.ranges) {
    const ranges: Record<string, NumericRangeSelection> = {}
    for (const [k, r] of Object.entries(selection.ranges)) {
      if (privateSet.has(k) || !r) continue
      const copy: NumericRangeSelection = {}
      if (finiteNumber(r.min) !== null) copy.min = r.min
      if (finiteNumber(r.max) !== null) copy.max = r.max
      if (Object.keys(copy).length > 0) ranges[k] = copy
    }
    if (Object.keys(ranges).length > 0) out.ranges = ranges
  }

  if (selection?.measures) {
    const measures: Record<string, string> = {}
    for (const [k, m] of Object.entries(selection.measures)) {
      if (privateSet.has(k) || !m?.trim()) continue
      measures[k] = m.trim()
    }
    if (Object.keys(measures).length > 0) out.measures = measures
  }

  if (selection?.brushes) {
    const brushes: Record<string, PanelBrushSelection> = {}
    for (const [k, b] of Object.entries(selection.brushes)) {
      if (!b || (!b.values?.length && !b.entityIds?.length && !b.rowRefs?.length)) continue
      brushes[k] = {
        field: b.field,
        values: b.values?.map(cloneTypedFilterValue),
        entityIds: b.entityIds ? [...b.entityIds] : undefined,
        rowRefs: b.rowRefs ? [...b.rowRefs] : undefined,
      }
    }
    if (Object.keys(brushes).length > 0) out.brushes = brushes
  }

  if (selection?.sort) {
    const sort: Record<string, PanelSortOverride> = {}
    for (const [k, s] of Object.entries(selection.sort)) {
      if (!s || (!s.field && !s.dir && !s.page && !s.pageSize)) continue
      sort[k] = { ...s }
    }
    if (Object.keys(sort).length > 0) out.sort = sort
  }

  return out
}

export function toggleSlicerValue(
  selection: SelectionState | null | undefined,
  controlId: string,
  value: TypedFilterValue,
  multiSelect = true,
): SelectionState {
  const next = cloneSelection(selection)
  delete next.reset
  next.slicers ??= {}
  const current = next.slicers[controlId] ?? []
  const key = typedFilterKey(value)
  const exists = current.some(item => typedFilterKey(item) === key)

  if (multiSelect) {
    next.slicers[controlId] = exists
      ? current.filter(item => typedFilterKey(item) !== key)
      : [...current, cloneTypedFilterValue(value)]
  } else {
    next.slicers[controlId] = exists ? [] : [cloneTypedFilterValue(value)]
  }

  return next
}

export function clearSlicerControl(
  selection: SelectionState | null | undefined,
  controlId: string,
): SelectionState {
  const next = cloneSelection(selection)
  delete next.reset
  next.slicers ??= {}
  next.slicers[controlId] = []
  return next
}

export function setTimelineRange(
  selection: SelectionState | null | undefined,
  controlId: string,
  startDate?: string | null,
  endDate?: string | null,
): SelectionState {
  const next = cloneSelection(selection)
  delete next.reset
  next.timelines ??= {}
  const entry: TimelineSelection = {}
  const s = startDate?.trim() ?? ''
  const e = endDate?.trim() ?? ''
  if (s) entry.startDate = s
  if (e) entry.endDate = e
  next.timelines[controlId] = entry
  return next
}

export function setNumericRange(
  selection: SelectionState | null | undefined,
  controlId: string,
  min?: number | null,
  max?: number | null,
): SelectionState {
  const next = cloneSelection(selection)
  delete next.reset
  next.ranges ??= {}
  const entry: NumericRangeSelection = {}
  const lo = finiteNumber(min)
  const hi = finiteNumber(max)
  if (lo !== null) entry.min = lo
  if (hi !== null) entry.max = hi
  next.ranges[controlId] = entry
  return next
}

export function setMeasureOverride(
  selection: SelectionState | null | undefined,
  controlId: string,
  field: string,
): SelectionState {
  const next = cloneSelection(selection)
  delete next.reset
  next.measures ??= {}
  next.measures[controlId] = field.trim()
  return next
}

export function setPanelSort(
  selection: SelectionState | null | undefined,
  panelId: string,
  override: PanelSortOverride | null,
): SelectionState {
  const next = cloneSelection(selection)
  delete next.reset
  next.sort ??= {}
  if (override) {
    next.sort[panelId] = { ...override }
  } else {
    next.sort[panelId] = {}
  }
  return next
}

export function toggleBrushKey(
  selection: SelectionState | null | undefined,
  panelId: string,
  field: string,
  value?: TypedFilterValue | null,
  entityId?: string,
): SelectionState {
  const next = cloneSelection(selection)
  delete next.reset
  next.brushes ??= {}
  const existing = next.brushes[panelId]

  if (value) {
    const key = typedFilterKey(value)
    const curVals = existing?.field === field ? (existing.values ?? []) : []
    const exists = curVals.some(v => typedFilterKey(v) === key)
    const updatedVals = exists
      ? curVals.filter(v => typedFilterKey(v) !== key)
      : [...curVals, cloneTypedFilterValue(value)]
    const updatedEntities = entityId
      ? exists
        ? (existing?.entityIds ?? []).filter(id => id !== entityId)
        : [...new Set([...(existing?.entityIds ?? []), entityId])]
      : existing?.entityIds

    if (updatedVals.length === 0 && (!updatedEntities || updatedEntities.length === 0)) {
      next.brushes[panelId] = { field, values: [], entityIds: [] }
    } else {
      next.brushes[panelId] = {
        field,
        values: updatedVals,
        ...(updatedEntities?.length ? { entityIds: updatedEntities } : {}),
      }
    }
    return next
  }

  if (entityId) {
    const curEntities = existing?.entityIds ?? []
    const exists = curEntities.includes(entityId)
    const updatedEntities = exists
      ? curEntities.filter(id => id !== entityId)
      : [...curEntities, entityId]
    next.brushes[panelId] = {
      field,
      entityIds: updatedEntities,
    }
    return next
  }

  next.brushes[panelId] = { field, values: [], entityIds: [] }
  return next
}

/**
 * Resets session selection back to saved defaults (when defaults are provided),
 * or returns `{ reset: true }` to instruct Go `EvaluateDashboard` to restore defaults.
 */
export function resetSelection(defaults?: SelectionState | null): SelectionState {
  if (defaults !== undefined) {
    const clean = cloneSelection(defaults)
    delete clean.reset
    return clean
  }
  return { reset: true }
}

// ------------------------------------------------------------------ Cross-filter cycle detection

export interface CrossFilterCycleResult {
  hasCycle: boolean
  cyclePath: string[]
  message: string
}

interface DirectedEdge {
  edgeId: number
  from: string
  to: string
}

function findDirectedPathExcludingEdge(
  adj: Map<string, DirectedEdge[]>,
  start: string,
  goal: string,
  excludedEdgeId: number,
): string[] | null {
  const parent = new Map<string, string>([[start, '']])
  const queue: string[] = [start]
  let head = 0

  while (head < queue.length) {
    const cur = queue[head++]
    const outgoing = adj.get(cur)
    if (!outgoing) continue
    for (const edge of outgoing) {
      if (edge.edgeId === excludedEdgeId) continue
      if (edge.to === goal) {
        const rev: string[] = [goal, cur]
        let p = parent.get(cur) ?? ''
        while (p !== '') {
          rev.push(p)
          p = parent.get(p) ?? ''
        }
        rev.reverse()
        return rev
      }
      if (!parent.has(edge.to)) {
        parent.set(edge.to, cur)
        queue.push(edge.to)
      }
    }
  }
  return null
}

/**
 * Mirrors `validateCrossFilterLinks` in internal/spreadsheets/dashboard.go:
 * Detects self-loops, opposing/duplicate pairs, and any directed cycle across
 * oneWay and bidirectional cross-filter links, returning the exact cycle path.
 */
export function detectCrossFilterCycle(links?: CrossFilterLink[] | null): CrossFilterCycleResult {
  if (!links?.length) {
    return { hasCycle: false, cyclePath: [], message: '' }
  }

  const adj = new Map<string, DirectedEdge[]>()
  const edges: DirectedEdge[] = []
  let edgeCounter = 0

  const addEdge = (edge: DirectedEdge) => {
    let list = adj.get(edge.from)
    if (!list) {
      list = []
      adj.set(edge.from, list)
    }
    list.push(edge)
    edges.push(edge)
  }

  for (const link of links) {
    const dir = link.direction || 'oneWay'
    const targets = link.targetPanelIds ?? []
    for (const target of targets) {
      if (target === link.sourcePanelId) {
        const cyclePath = [link.sourcePanelId, target]
        return {
          hasCycle: true,
          cyclePath,
          message: `Cross-filter feedback loop detected: ${cyclePath.join(' -> ')} (self-loop in link "${link.id}")`,
        }
      }
      edgeCounter++
      addEdge({ edgeId: edgeCounter, from: link.sourcePanelId, to: target })
      if (dir === 'bidirectional') {
        addEdge({ edgeId: edgeCounter, from: target, to: link.sourcePanelId })
      }
    }
  }

  for (const edge of edges) {
    const path = findDirectedPathExcludingEdge(adj, edge.to, edge.from, edge.edgeId)
    if (path && path.length > 0) {
      const cyclePath = [edge.from, ...path]
      return {
        hasCycle: true,
        cyclePath,
        message: `Cross-filter feedback loop detected: ${cyclePath.join(' -> ')}`,
      }
    }
  }

  return { hasCycle: false, cyclePath: [], message: '' }
}

// ------------------------------------------------------------------ Story playback helpers

export function storyStepIndex(index: number, total: number): number {
  if (!Number.isFinite(total) || total <= 0) return 0
  if (!Number.isFinite(index)) return 0
  return Math.max(0, Math.min(Math.floor(total) - 1, Math.floor(index)))
}

export function nextStoryStep(index: number, total: number): number {
  if (!Number.isFinite(total) || total <= 0) return 0
  return storyStepIndex(storyStepIndex(index, total) + 1, total)
}

export function prevStoryStep(index: number, total: number): number {
  if (!Number.isFinite(total) || total <= 0) return 0
  return storyStepIndex(storyStepIndex(index, total) - 1, total)
}

/**
 * Disables automatic playback timers whenever the user prefers reduced motion
 * or the active story step specifies `reducedMotion: true`.
 */
export function canAutoPlay(reducedMotion: boolean, stepReducedMotion = false): boolean {
  return !reducedMotion && !stepReducedMotion
}

export function storyStepDurationMs(step?: StoryStep | null, fallbackMs = 4000): number {
  const raw = step?.durationMs
  if (typeof raw === 'number' && Number.isFinite(raw) && raw > 0) {
    return Math.min(600_000, Math.max(500, Math.round(raw)))
  }
  return fallbackMs
}

export function describeMapCamera(camera?: MapCameraStep | null): string {
  if (!camera) return ''
  const lon = formatDashboardNumber(camera.centerLon, 4)
  const lat = formatDashboardNumber(camera.centerLat, 4)
  const zoom = formatDashboardNumber(camera.zoom, 2)
  const proj = camera.projection?.trim()
  return proj
    ? `${proj} · ${lat}, ${lon} · z${zoom}`
    : `${lat}, ${lon} · z${zoom}`
}

export interface SelectionChip {
  kind: 'slicer' | 'timeline' | 'range' | 'measure' | 'brush'
  id: string
  label: string
  value: string
}

export function summarizeSelectionChips(
  selection?: SelectionState | null,
  controls?: DashboardControl[] | null,
): SelectionChip[] {
  if (!selection) return []
  const labelFor = (id: string) => {
    const found = controls?.find(c => c.id === id)
    return found?.label || found?.field || id
  }
  const chips: SelectionChip[] = []

  for (const [id, vals] of Object.entries(selection.slicers ?? {})) {
    if (!vals?.length) continue
    chips.push({
      kind: 'slicer',
      id,
      label: labelFor(id),
      value: vals.map(typedFilterLabel).join(', '),
    })
  }
  for (const [id, tl] of Object.entries(selection.timelines ?? {})) {
    if (!tl) continue
    const start = tl.startDate || (finiteNumber(tl.startSerial) !== null ? String(tl.startSerial) : '')
    const end = tl.endDate || (finiteNumber(tl.endSerial) !== null ? String(tl.endSerial) : '')
    if (!start && !end) continue
    chips.push({
      kind: 'timeline',
      id,
      label: labelFor(id),
      value: `${start || '…'} – ${end || '…'}`,
    })
  }
  for (const [id, r] of Object.entries(selection.ranges ?? {})) {
    if (!r) continue
    const lo = finiteNumber(r.min)
    const hi = finiteNumber(r.max)
    if (lo === null && hi === null) continue
    chips.push({
      kind: 'range',
      id,
      label: labelFor(id),
      value: `${lo !== null ? formatDashboardNumber(lo) : '…'} – ${hi !== null ? formatDashboardNumber(hi) : '…'}`,
    })
  }
  for (const [id, field] of Object.entries(selection.measures ?? {})) {
    if (!field?.trim()) continue
    chips.push({
      kind: 'measure',
      id,
      label: labelFor(id),
      value: field.trim(),
    })
  }
  for (const [panelId, brush] of Object.entries(selection.brushes ?? {})) {
    if (!brush) continue
    const parts: string[] = []
    if (brush.values?.length) parts.push(brush.values.map(typedFilterLabel).join(', '))
    if (brush.entityIds?.length) parts.push(brush.entityIds.join(', '))
    if (brush.rowRefs?.length) parts.push(`Rows ${brush.rowRefs.join(', ')}`)
    if (!parts.length) continue
    chips.push({
      kind: 'brush',
      id: panelId,
      label: brush.field || panelId,
      value: parts.join(' · '),
    })
  }
  return chips
}

// ------------------------------------------------------------------ Gauge & Scorecard formatting

export function formatDashboardNumber(value: number | null | undefined, maxDecimals = 2): string {
  const n = finiteNumber(value)
  if (n === null) return '—'
  if (Math.abs(n) >= 1_000_000) {
    return new Intl.NumberFormat('en-US', {
      notation: 'compact',
      maximumFractionDigits: Math.min(2, maxDecimals),
    }).format(n)
  }
  return new Intl.NumberFormat('en-US', {
    maximumFractionDigits: maxDecimals,
  }).format(n)
}

export interface FormattedScorecard {
  status: 'ok' | 'missing'
  valueText: string
  baselineText: string | null
  deltaText: string | null
  percentText: string | null
  zeroBaseline: boolean
  warningBadge: string | null
  warningMessage: string | null
  direction: 'up' | 'down' | 'flat' | 'none'
}

export function formatScorecard(sc: ScorecardResult | null | undefined): FormattedScorecard {
  const val = finiteNumber(sc?.value)
  if (!sc || sc.status === 'missing' || val === null) {
    return {
      status: 'missing',
      valueText: 'Missing',
      baselineText: null,
      deltaText: null,
      percentText: null,
      zeroBaseline: false,
      warningBadge: 'Missing',
      warningMessage: 'No numeric observations match the current selection.',
      direction: 'none',
    }
  }

  const baseline = finiteNumber(sc.baseline)
  const delta = finiteNumber(sc.delta)
  const zeroBaseline = Boolean(sc.zeroBaseline || (baseline !== null && baseline === 0))
  const pct = zeroBaseline ? null : finiteNumber(sc.percentDelta)

  let deltaText: string | null = null
  let direction: 'up' | 'down' | 'flat' | 'none' = 'none'
  if (delta !== null) {
    const sign = delta > 0 ? '+' : ''
    deltaText = `${sign}${formatDashboardNumber(delta)}`
    direction = delta > 0 ? 'up' : delta < 0 ? 'down' : 'flat'
  }

  let percentText: string | null = null
  if (pct !== null) {
    const sign = pct > 0 ? '+' : ''
    percentText = `${sign}${formatDashboardNumber(pct, 1)}%`
  }

  return {
    status: 'ok',
    valueText: formatDashboardNumber(val),
    baselineText: baseline !== null ? formatDashboardNumber(baseline) : null,
    deltaText,
    percentText,
    zeroBaseline,
    warningBadge: zeroBaseline ? 'Zero baseline' : null,
    warningMessage: zeroBaseline ? 'Baseline is 0; percentage change is undefined.' : null,
    direction,
  }
}

export interface FormattedGaugeThreshold {
  label: string
  value: number
  ratio: number
  color: string
}

export interface FormattedGauge {
  status: 'ok' | 'over_limit' | 'under_limit' | 'missing'
  statusLabel: string
  tone: 'ok' | 'warning' | 'danger' | 'muted'
  valueText: string
  minText: string
  maxText: string
  targetText: string | null
  clampedRatio: number | null
  targetRatio: number | null
  needleAngleDeg: number | null
  warningMessage: string | null
  thresholds: FormattedGaugeThreshold[]
}

export function formatGauge(
  gauge: GaugeResult | null | undefined,
  thresholds?: GaugeThreshold[] | null,
): FormattedGauge {
  const lo = finiteNumber(gauge?.min) ?? 0
  const hi = finiteNumber(gauge?.max) ?? 100
  const span = hi > lo ? hi - lo : 1

  const mappedThresholds: FormattedGaugeThreshold[] = (thresholds ?? [])
    .filter(th => finiteNumber(th.value) !== null)
    .map(th => ({
      label: th.label || formatDashboardNumber(th.value),
      value: th.value,
      ratio: Math.max(0, Math.min(1, (th.value - lo) / span)),
      color: th.color || '',
    }))
    .sort((a, b) => a.value - b.value)

  const target = finiteNumber(gauge?.target)
  const targetRatio = target !== null ? Math.max(0, Math.min(1, (target - lo) / span)) : null

  const val = finiteNumber(gauge?.value)
  if (!gauge || gauge.status === 'missing' || val === null) {
    return {
      status: 'missing',
      statusLabel: 'Missing',
      tone: 'muted',
      valueText: 'Missing',
      minText: formatDashboardNumber(lo),
      maxText: formatDashboardNumber(hi),
      targetText: target !== null ? formatDashboardNumber(target) : null,
      clampedRatio: null,
      targetRatio,
      needleAngleDeg: null,
      warningMessage: 'No numeric observations; gauge value is missing.',
      thresholds: mappedThresholds,
    }
  }

  const rawNorm = finiteNumber(gauge.normalized) ?? (val - lo) / span
  const clamped = finiteNumber(gauge.clampedRatio) ?? Math.max(0, Math.min(1, rawNorm))

  let status: 'ok' | 'over_limit' | 'under_limit' = 'ok'
  if (gauge.status === 'over_limit' || val > hi) status = 'over_limit'
  else if (gauge.status === 'under_limit' || val < lo) status = 'under_limit'

  const statusLabel =
    status === 'over_limit'
      ? 'Over limit'
      : status === 'under_limit'
        ? 'Under limit'
        : gauge.thresholdBand || 'In range'

  const tone: 'ok' | 'warning' | 'danger' =
    status === 'over_limit' ? 'danger' : status === 'under_limit' ? 'warning' : 'ok'

  const warningMessage =
    status === 'over_limit'
      ? `Value ${formatDashboardNumber(val)} exceeds limit ${formatDashboardNumber(hi)} (needle capped).`
      : status === 'under_limit'
        ? `Value ${formatDashboardNumber(val)} is below minimum ${formatDashboardNumber(lo)} (needle capped).`
        : null

  return {
    status,
    statusLabel,
    tone,
    valueText: formatDashboardNumber(val),
    minText: formatDashboardNumber(lo),
    maxText: formatDashboardNumber(hi),
    targetText: target !== null ? formatDashboardNumber(target) : null,
    clampedRatio: clamped,
    targetRatio,
    // Semicircle dial sweeps -90deg (left, ratio=0) to +90deg (right, ratio=1)
    needleAngleDeg: -90 + clamped * 180,
    warningMessage,
    thresholds: mappedThresholds,
  }
}

export function parseAnalysisGroupFilterValue(part?: string | null): TypedFilterValue | null {
  if (!part) return null
  if (part === 'empty:') return { kind: 'empty' }
  if (part.startsWith('text:')) return { kind: 'text', text: part.slice(5) }
  if (part.startsWith('number:')) {
    const num = Number(part.slice(7))
    return Number.isFinite(num) ? { kind: 'number', num } : null
  }
  if (part.startsWith('boolean:') || part.startsWith('bool:')) {
    const raw = part.slice(part.indexOf(':') + 1).trim().toUpperCase()
    if (raw === 'TRUE') return { kind: 'bool', bool: true }
    if (raw === 'FALSE') return { kind: 'bool', bool: false }
    return null
  }
  if (part.startsWith('error:')) return null
  return { kind: 'text', text: part }
}

export function formatAnalysisGroup(group?: string[] | null, fallback = ''): string {
  if (!group?.length) return fallback
  return group
    .map(part => {
      if (part === 'empty:') return '(Blank)'
      if (part.startsWith('text:')) return part.slice(5)
      if (part.startsWith('number:')) return part.slice(7)
      if (part.startsWith('boolean:')) return part.slice(8).toUpperCase()
      if (part.startsWith('bool:')) return part.slice(5).toUpperCase()
      if (part.startsWith('error:')) return part.slice(6)
      return part
    })
    .join(' / ')
}

export function polarPoint(cx: number, cy: number, r: number, ratio: number): { x: number; y: number } {
  // ratio 0 => left (PI), ratio 1 => right (0)
  const clamped = Math.max(0, Math.min(1, ratio))
  const angle = Math.PI * (1 - clamped)
  return {
    x: cx + r * Math.cos(angle),
    y: cy - r * Math.sin(angle),
  }
}

export function describeGaugeArc(cx: number, cy: number, r: number, startRatio: number, endRatio: number): string {
  const s = Math.max(0, Math.min(1, startRatio))
  const e = Math.max(0, Math.min(1, endRatio))
  if (e <= s) return ''
  const start = polarPoint(cx, cy, r, s)
  const end = polarPoint(cx, cy, r, e)
  return `M ${start.x.toFixed(2)} ${start.y.toFixed(2)} A ${r} ${r} 0 0 1 ${end.x.toFixed(2)} ${end.y.toFixed(2)}`
}
