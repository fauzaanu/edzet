import { Register } from '../api/workspace'

/** Dhivehi register names stay in Thaana; the English name is the UI label. */
export type RegisterName = { dv: string; en: string }

export const registerNames: Partial<Record<Register, RegisterName>> = {
  [Register.RegisterHighest]: { dv: 'އެންމެ މާތް', en: 'Highly formal' },
  [Register.RegisterFormal]: { dv: 'މާތް', en: 'Formal' },
  [Register.RegisterOrdinary]: { dv: 'އާދައިގެ', en: 'Ordinary' },
  [Register.RegisterLiterary]: { dv: 'އަދަބީ', en: 'Literary' },
}

/** English label with the Dhivehi register name, for pickers and tooltips. */
export function registerLabel(name: RegisterName): string {
  return name.en + ' · ' + name.dv
}
