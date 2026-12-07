import { Events } from '@wailsio/runtime'
import * as ai from '../../../bindings/edzet/internal/desktop/aiservice'
import type { Event } from '../../../bindings/edzet/internal/ai/models'

export { ai }
export type { Event as RunEvent, ChatAttachment, ChatMessage, Harness, HarnessUsage, Model, QuotaWindow, Scope } from '../../../bindings/edzet/internal/ai/models'
export type { ChatRequest, InlineRequest, InlineSelection, InlineTarget } from '../../../bindings/edzet/internal/app/models'

export function onRunEvent(listener: (event: Event) => void) {
  return Events.On('ai:run', event => listener(event.data))
}
