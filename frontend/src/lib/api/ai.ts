import { Events } from '@wailsio/runtime'
import * as ai from '../../../bindings/dives/internal/desktop/aiservice'
import type { Event } from '../../../bindings/dives/internal/ai/models'

export { ai }
export type { Event as RunEvent, Harness, HarnessUsage, Model, UsageWindow } from '../../../bindings/dives/internal/ai/models'
export type { InlineRequest, InlineSelection, InlineTarget } from '../../../bindings/dives/internal/app/models'

export function onRunEvent(listener: (event: Event) => void) {
  return Events.On('ai:run', event => listener(event.data))
}
