import { Call } from '@wailsio/runtime'
import { ai, type Harness, type HarnessUsage, type Model } from '../api/ai'

type RefreshBindings = {
  RefreshHarnesses?: () => Promise<Harness[] | null>
  RefreshModels?: (harness: string) => Promise<Model[] | null>
  RefreshUsage?: () => Promise<HarnessUsage[] | null>
}

function isMissingMethodError(cause: unknown): boolean {
  if (cause instanceof ReferenceError) return true
  const text = cause instanceof Error ? cause.message : String(cause ?? '')
  return /unknown method|not found|not registered|not implemented/i.test(text)
}

async function callRefresh<T>(
  bound: ((...args: never[]) => Promise<T>) | undefined,
  methodName: string,
  args: unknown[],
  fallback: () => Promise<T>,
): Promise<T> {
  if (typeof bound === 'function') {
    return (bound as (...params: unknown[]) => Promise<T>)(...args)
  }
  if (typeof Call?.ByName === 'function') {
    try {
      return await Call.ByName(methodName, ...args) as T
    } catch (cause) {
      if (!isMissingMethodError(cause)) throw cause
    }
  }
  return fallback()
}

/** Forces Go to clear cached CLI login probes and re-check available harnesses. */
export async function refreshHarnesses(): Promise<Harness[]> {
  const bindings = ai as unknown as RefreshBindings
  return (await callRefresh(
    bindings.RefreshHarnesses,
    'edzet/internal/desktop.AIService.RefreshHarnesses',
    [],
    () => ai.ListHarnesses(),
  )) ?? []
}

/** Forces Go to bypass its model TTL cache and fetch live models for a harness. */
export async function refreshModels(harness: string): Promise<Model[]> {
  const bindings = ai as unknown as RefreshBindings
  return (await callRefresh(
    bindings.RefreshModels,
    'edzet/internal/desktop.AIService.RefreshModels',
    [harness],
    () => ai.ListModels(harness),
  )) ?? []
}

/** Forces Go to bypass its usage TTL cache and probe fresh quota/balances. */
export async function refreshUsage(): Promise<HarnessUsage[]> {
  const bindings = ai as unknown as RefreshBindings
  return (await callRefresh(
    bindings.RefreshUsage,
    'edzet/internal/desktop.AIService.RefreshUsage',
    [],
    () => ai.GetUsage(),
  )) ?? []
}
