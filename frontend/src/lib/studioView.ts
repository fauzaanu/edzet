// Studio views are full-canvas utility views (Plugins, Benchmark, Settings). One shows at a time, inside the
// main content area under the top bar, and nothing else is highlighted while it shows.
// A new view is one entry here plus its component in App.svelte.

export const studioViews = {
  settings: { title: 'Settings', toggleId: 'settings-toggle' },
  plugins: { title: 'Plugins', toggleId: 'plugins-toggle' },
  benchmark: { title: 'Benchmark', toggleId: 'benchmark-toggle' },
} as const satisfies Record<string, { title: string; toggleId: string }>

export type StudioViewId = keyof typeof studioViews
export type SettingsSection = 'appearance' | 'editor' | 'runtimes' | 'skills' | 'schedules' | 'media' | 'phone' | 'updates' | 'plugins' | 'browser'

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
