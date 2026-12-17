// Studio views are full-canvas utility views (Plugins, Benchmark, Appearance). One shows at a time, inside the
// main content area under the top bar, and nothing else is highlighted while it shows.
// A new view is one entry here plus its component in App.svelte.

export const studioViews = {
  appearance: { title: 'Appearance', toggleId: 'appearance-toggle' },
  plugins: { title: 'Plugins', toggleId: 'plugins-toggle' },
  benchmark: { title: 'Benchmark', toggleId: 'benchmark-toggle' },
} as const satisfies Record<string, { title: string; toggleId: string }>

export type StudioViewId = keyof typeof studioViews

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
