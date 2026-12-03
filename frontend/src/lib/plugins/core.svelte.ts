// The app-wide hook registry. Stores and components fire core hooks through
// it, and the plugin runtime registers plugin callbacks on it. It imports no
// store, so any store can use it without an import cycle.
import { Hooks, type HookFailure } from './hooks'

class HookState {
  /** Changes whenever a callback is added or removed, so renders that depend on filters rerun. */
  revision = $state(0)
}

export const hookState = new HookState()

let sink: (failure: HookFailure) => void = failure => {
  console.error('[plugin ' + failure.owner + '] ' + failure.kind + ' ' + failure.hook + ' failed', failure.error)
}

export const hooks = new Hooks({
  onError: failure => sink(failure),
  onChange: () => { hookState.revision++ },
})

/** The plugin runtime takes over error reporting so failures show per plugin. */
export function setHookFailureSink(listener: (failure: HookFailure) => void) {
  sink = listener
}

/** The plain document shape that hooks and the plugin API hand to plugins. */
export interface PluginDocument {
  id: string
  projectId: string
  folderId: string | null
  kind: string
  title: string
  body: string
  version: number
  createdAt: string
  updatedAt: string
}

export function pluginDocument(document: {
  id: string; projectId: string; folderId: string | null; kind: string; title: string; body: string
  version: number; createdAt: string; updatedAt: string
}): PluginDocument {
  const { id, projectId, folderId, kind, title, body, version, createdAt, updatedAt } = document
  return { id, projectId, folderId, kind, title, body, version, createdAt, updatedAt }
}

/**
 * Runs the html:css filter over publication CSS. Resolves to null when no
 * plugin changed it, so callers keep using the saved design.
 */
export async function filterPublicationCSS(css: string, context: {
  documentId: string; purpose: 'preview' | 'export'; format?: string
}): Promise<string | null> {
  if (!hooks.hasFilter('html:css')) return null
  const filtered = await hooks.applyFilters('html:css', css, context)
  return typeof filtered === 'string' && filtered !== css ? filtered : null
}
