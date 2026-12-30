// Studio views are full-canvas utility views (Plugins, Benchmark, Settings). One shows at a time, inside the
// main content area under the top bar, and nothing else is highlighted while it shows.
// A new view is one entry here plus its component in App.svelte.

export const studioViews = {
  settings: { title: 'Settings', toggleId: 'settings-toggle' },
  plugins: { title: 'Plugins', toggleId: 'plugins-toggle' },
  benchmark: { title: 'Benchmark', toggleId: 'benchmark-toggle' },
} as const satisfies Record<string, { title: string; toggleId: string }>

export type StudioViewId = keyof typeof studioViews
export type SettingsSection = 'appearance' | 'editor' | 'runtimes' | 'agents' | 'skills' | 'schedules' | 'media' | 'phone' | 'updates' | 'plugins' | 'browser'

/** Roving focus follows the orientation and only visits available sections. */
export function settingsNavTarget(
  sections: readonly { id: SettingsSection }[], current: SettingsSection, key: string, horizontal: boolean,
): SettingsSection | undefined {
  if (key === 'Home') return sections[0]?.id
  if (key === 'End') return sections.at(-1)?.id
  const step = key === (horizontal ? 'ArrowRight' : 'ArrowDown') ? 1 : key === (horizontal ? 'ArrowLeft' : 'ArrowUp') ? -1 : 0
  if (!step) return
  const index = sections.findIndex(item => item.id === current)
  return sections[(index + step + sections.length) % sections.length]?.id
}

/** Dismiss a search or inline confirmation before closing Settings. */
export function handleSettingsEscape(event: KeyboardEvent, panel: { dismiss(): boolean } | undefined, close: () => void) {
  if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  if (!panel?.dismiss()) close()
}

/** Opens a view in place of any other, or closes it when it is the one showing. */
export function toggleStudioView(current: StudioViewId | null, id: StudioViewId): StudioViewId | null {
  return current === id ? null : id
}

/** The title the top bar shows in place of the file name. */
export function studioViewTitle(view: StudioViewId | null): string {
  return view ? studioViews[view].title : ''
}

/** The control that opened a view, which takes focus back when the view closes. */
export function studioViewToggleId(view: StudioViewId): string {
  return studioViews[view].toggleId
}

/** A mode tab is selected only while no studio view shows. */
export function modeSelected(inactive: boolean, current: string, mode: string): boolean {
  return !inactive && current === mode
}

/** A Files row is the current item only while no studio view shows. */
export function itemCurrent(viewActive: boolean, openId: string | undefined, id: string): boolean {
  return !viewActive && openId === id
}

/** Picking a mode tab leaves a studio view, even for the mode already underneath it; the mode itself changes only when it differs. */
export function modeChange(current: string, mode: string): { view: null; switchMode: boolean } {
  return { view: null, switchMode: mode !== current }
}

/** Opening another item leaves a studio view; the same item coming back after a reload does not. */
export function leavesStudioView(lastOpenId: string | undefined, openId: string | undefined): boolean {
  return !!openId && openId !== lastOpenId
}

// The shell owns the mounted view. Tool calls await the lazy chunk and any
// scrolling before they report a change or capture the workspace.
interface AppearanceNavigation {
  open(control?: string): Promise<void>
  close(): Promise<void>
}

let navigation: AppearanceNavigation | undefined

export function connectAppearance(actions: AppearanceNavigation) {
  navigation = actions
  return () => { if (navigation === actions) navigation = undefined }
}

export async function openAppearance(control?: string) {
  if (!navigation) throw new Error('The workspace is not ready.')
  await navigation.open(control)
}

export async function closeAppearance() {
  await navigation?.close()
}

// A named destination opens the writer. Chat opens Discover without a name.
type SkillsNavigation = (name?: string) => Promise<void>
let skillsNavigation: SkillsNavigation | undefined

export function connectSkills(open: SkillsNavigation) {
  skillsNavigation = open
  return () => { if (skillsNavigation === open) skillsNavigation = undefined }
}

export async function openSkills(name?: string) {
  if (!skillsNavigation) throw new Error('The workspace is not ready.')
  await skillsNavigation(name)
}

type SchedulesNavigation = (id?: string) => void | Promise<void>
let schedulesNavigation: SchedulesNavigation | undefined

export function connectSchedules(open: SchedulesNavigation): () => void {
  schedulesNavigation = open
  return () => { if (schedulesNavigation === open) schedulesNavigation = undefined }
}

export async function openSchedules(id?: string): Promise<void> {
  if (!schedulesNavigation) throw new Error('The workspace is not ready.')
  await schedulesNavigation(id)
}

export interface AgentSettingsValues {
  aiMaxToolCallsMain: number
  aiMaxToolCallsSubagent: number
  aiMaxToolRounds: number
  aiMaxConcurrentSubagents: number
  aiMaxSubagentsPerChat: number
  aiSubagentDefaultWaitMs: number
  aiSubagentMaxWaitMs: number
  aiChatHistoryWindow: number
  aiMaxScheduledChain: number
  aiRunIdleTimeoutMinutes: number
  aiToolTimeoutSeconds: number
  aiAllowSkillDiscovery: boolean
}

export type AgentNumericSettingKey = Exclude<keyof AgentSettingsValues, 'aiAllowSkillDiscovery'>

export interface AgentNumericFieldSpec {
  key: AgentNumericSettingKey
  group: 'tools' | 'subagents' | 'chat'
  label: string
  description: string
  min: number
  max: number
  defaultValue: number
  unit: string
  /** Scale factor between UI display units and stored setting values (e.g. 1000 for seconds -> ms). */
  scale?: number
  unlimitedZero?: boolean
}

export const AGENT_SETTINGS_DEFAULTS: Readonly<AgentSettingsValues> = Object.freeze({
  aiMaxToolCallsMain: 0,
  aiMaxToolCallsSubagent: 0,
  aiMaxToolRounds: 128,
  aiMaxConcurrentSubagents: 3,
  aiMaxSubagentsPerChat: 20,
  aiSubagentDefaultWaitMs: 30000,
  aiSubagentMaxWaitMs: 45000,
  aiChatHistoryWindow: 50,
  aiMaxScheduledChain: 10,
  aiRunIdleTimeoutMinutes: 10,
  aiToolTimeoutSeconds: 50,
  aiAllowSkillDiscovery: true,
})

export const AGENT_NUMERIC_FIELDS: readonly AgentNumericFieldSpec[] = Object.freeze([
  {
    key: 'aiMaxToolCallsMain',
    group: 'tools',
    label: 'Main agent max tool calls per run',
    description: '0 = unlimited. Caps Edzet MCP tool calls per main chat turn (0–1000).',
    min: 0,
    max: 1000,
    defaultValue: 0,
    unit: 'calls',
    unlimitedZero: true,
  },
  {
    key: 'aiMaxToolCallsSubagent',
    group: 'tools',
    label: 'Sub-agent max tool calls per run',
    description: '0 = unlimited. Caps Edzet MCP tool calls per sub-agent run (0–1000).',
    min: 0,
    max: 1000,
    defaultValue: 0,
    unit: 'calls',
    unlimitedZero: true,
  },
  {
    key: 'aiMaxToolRounds',
    group: 'tools',
    label: 'API provider max tool rounds',
    description: 'Tool-calling rounds per request for API providers such as OpenRouter (1–500, default 128).',
    min: 1,
    max: 500,
    defaultValue: 128,
    unit: 'rounds',
  },
  {
    key: 'aiMaxConcurrentSubagents',
    group: 'subagents',
    label: 'Max parallel sub-agents per chat',
    description: 'How many sub-agents one chat can run at the same time (1–12, default 3).',
    min: 1,
    max: 12,
    defaultValue: 3,
    unit: 'agents',
  },
  {
    key: 'aiMaxSubagentsPerChat',
    group: 'subagents',
    label: 'Max total sub-agents per chat',
    description: 'Total sub-agents a single chat thread may start (1–200, default 20).',
    min: 1,
    max: 200,
    defaultValue: 20,
    unit: 'agents',
  },
  {
    key: 'aiSubagentDefaultWaitMs',
    group: 'subagents',
    label: 'Default wait timeout',
    description: 'Default wait time when a parent chat waits on a sub-agent (5–300s, default 30s).',
    min: 5,
    max: 300,
    defaultValue: 30,
    unit: 'sec',
    scale: 1000,
  },
  {
    key: 'aiSubagentMaxWaitMs',
    group: 'subagents',
    label: 'Max wait timeout',
    description: 'Maximum wait time for wait-mode sub-agents, always at least default wait (5–600s, default 45s).',
    min: 5,
    max: 600,
    defaultValue: 45,
    unit: 'sec',
    scale: 1000,
  },
  {
    key: 'aiChatHistoryWindow',
    group: 'chat',
    label: 'Chat history window',
    description: 'Number of recent stored messages sent per turn (5–500, default 50).',
    min: 5,
    max: 500,
    defaultValue: 50,
    unit: 'msgs',
  },
  {
    key: 'aiMaxScheduledChain',
    group: 'chat',
    label: 'Max consecutive scheduled follow-ups',
    description: 'Autonomous scheduled turns allowed between user messages (1–100, default 10).',
    min: 1,
    max: 100,
    defaultValue: 10,
    unit: 'runs',
  },
  {
    key: 'aiRunIdleTimeoutMinutes',
    group: 'chat',
    label: 'Run inactivity timeout',
    description: 'Stops a run if the provider sends no output for this long (1–120m, default 10m).',
    min: 1,
    max: 120,
    defaultValue: 10,
    unit: 'min',
  },
  {
    key: 'aiToolTimeoutSeconds',
    group: 'chat',
    label: 'Tool call timeout',
    description: 'Maximum duration for a single Edzet MCP tool call (10–600s, default 50s).',
    min: 10,
    max: 600,
    defaultValue: 50,
    unit: 'sec',
  },
])

export function displayAgentValue(spec: AgentNumericFieldSpec, stored: number): number {
  const scale = spec.scale ?? 1
  if (!Number.isFinite(stored)) return spec.defaultValue
  return Math.round(stored / scale)
}

export function clampAgentDisplayValue(spec: AgentNumericFieldSpec, raw: number): { value: number; clamped: boolean; valid: boolean } {
  if (!Number.isFinite(raw)) return { value: spec.defaultValue, clamped: false, valid: false }
  const rounded = Math.round(raw)
  if (rounded < spec.min) return { value: spec.min, clamped: true, valid: true }
  if (rounded > spec.max) return { value: spec.max, clamped: true, valid: true }
  return { value: rounded, clamped: rounded !== raw, valid: true }
}

/** Builds a save patch for one numeric field, preserving aiSubagentMaxWaitMs >= aiSubagentDefaultWaitMs. */
export function buildAgentNumericPatch(
  spec: AgentNumericFieldSpec,
  displayValue: number,
  current: Pick<AgentSettingsValues, 'aiSubagentDefaultWaitMs' | 'aiSubagentMaxWaitMs'>,
): { patch: Partial<AgentSettingsValues>; note: string } {
  const { value, clamped, valid } = clampAgentDisplayValue(spec, displayValue)
  if (!valid) return { patch: {}, note: `Enter a whole number between ${spec.min} and ${spec.max}.` }
  const stored = value * (spec.scale ?? 1)
  const patch: Partial<AgentSettingsValues> = { [spec.key]: stored }
  let note = clamped ? `Adjusted to ${value} ${spec.unit} (allowed ${spec.min}–${spec.max}).` : ''

  if (spec.key === 'aiSubagentDefaultWaitMs' && stored > current.aiSubagentMaxWaitMs) {
    patch.aiSubagentMaxWaitMs = stored
    note = `Max wait raised to ${value} sec to match default wait.`
  } else if (spec.key === 'aiSubagentMaxWaitMs' && stored < current.aiSubagentDefaultWaitMs) {
    const minSec = Math.round(current.aiSubagentDefaultWaitMs / 1000)
    patch.aiSubagentMaxWaitMs = current.aiSubagentDefaultWaitMs
    note = `Max wait cannot be below default wait (${minSec} sec).`
  }
  return { patch, note }
}

export function countModifiedAgentSettings(values: AgentSettingsValues): number {
  let count = 0
  for (const key of Object.keys(AGENT_SETTINGS_DEFAULTS) as (keyof AgentSettingsValues)[]) {
    if (values[key] !== AGENT_SETTINGS_DEFAULTS[key]) count++
  }
  return count
}

export function agentSettingsResetPatch(values: AgentSettingsValues): Partial<AgentSettingsValues> {
  const patch: Partial<AgentSettingsValues> = {}
  for (const key of Object.keys(AGENT_SETTINGS_DEFAULTS) as (keyof AgentSettingsValues)[]) {
    if (values[key] !== AGENT_SETTINGS_DEFAULTS[key]) {
      ;(patch as Record<string, unknown>)[key] = AGENT_SETTINGS_DEFAULTS[key]
    }
  }
  return patch
}
