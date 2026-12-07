import { Events } from '@wailsio/runtime'
import * as ai from '../../../bindings/fusedocs/internal/desktop/aiservice'
import type { Event } from '../../../bindings/fusedocs/internal/ai/models'

export { ai }
export type { Event as RunEvent, ChatAttachment, ChatMessage, Harness, HarnessUsage, Model, QuotaWindow, Scope } from '../../../bindings/fusedocs/internal/ai/models'
export type { ChatRequest, InlineRequest, InlineSelection, InlineTarget } from '../../../bindings/fusedocs/internal/app/models'

export function onRunEvent(listener: (event: Event) => void) {
  return Events.On('ai:run', event => listener(event.data))
}
