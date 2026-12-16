import type { InlineRequest } from '../api/ai'

/** Only the validator's bounded diagnostic goes back to the provider. Never
 * forward draft CSS (which can contain private URLs), plugin or provider errors. */
export function designFeedback(code: string | undefined, message: string) {
  return code === 'validation' && message.startsWith('Design CSS ') && message.length <= 240 ? message : ''
}

export function correctionInstruction(prompt: string, feedback: string) {
  return feedback ? `${prompt}\n\nRegenerate the complete CSS. Edzet rejected the last draft. ${feedback}` : prompt
}

// A correction belongs to one generated draft. Never silently change model,
// version, or prompt, or start another automatic run to repair a repair.
export function canCorrect(request: InlineRequest, corrected: boolean, current: {
  documentId: string; version: number; prompt: string; harness: string; model: string; completed: boolean
}) {
  return current.completed && !corrected && request.target.documentId === current.documentId && request.target.version === current.version &&
    request.instruction === current.prompt && request.harness === current.harness && request.model === current.model
}
