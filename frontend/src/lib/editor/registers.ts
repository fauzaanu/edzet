import { Register, type StyleProfile } from '../api/workspace'

/** Writing tones. The stored register values stay stable for saved profiles. */
export const registers = [
  { id: Register.RegisterHighest, label: 'Formal', tone: 'a formal, ceremonial tone' },
  { id: Register.RegisterFormal, label: 'Professional', tone: 'a polite, professional tone' },
  { id: Register.RegisterOrdinary, label: 'Casual', tone: 'an everyday, conversational tone' },
  { id: Register.RegisterLiterary, label: 'Editorial', tone: 'a polished, editorial tone' },
] as const

export type Tone = (typeof registers)[number]

export function tone(register: Register): Tone | undefined {
  return registers.find(item => item.id === register)
}

/** A shared profile without instructions only repeats its tone's own button. */
export function addsInstructions(profile: StyleProfile) {
  return profile.projectId !== null || !!profile.instructions.trim()
}
