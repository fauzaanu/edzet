import { Events } from '@wailsio/runtime'
import * as ai from '../../../bindings/edzet/internal/desktop/aiservice'
import type { Event } from '../../../bindings/edzet/internal/ai/models'

export { ai }
export type { Event as RunEvent, ChatAttachment, ChatMessage, Harness, HarnessUsage, Model, QuotaWindow, Scope } from '../../../bindings/edzet/internal/ai/models'
export type { ChatRequest, InlineRequest, InlineSelection, InlineTarget } from '../../../bindings/edzet/internal/app/models'

/** The InlineRequest fields a plugin inline action fills in. */
export type CustomInlineFields = Pick<import('../../../bindings/edzet/internal/app/models').InlineRequest,
  'action' | 'customPrompt' | 'customSystemHint' | 'actionLabel'>

export function onRunEvent(listener: (event: Event) => void) {
  return Events.On('ai:run', event => listener(event.data))
}
