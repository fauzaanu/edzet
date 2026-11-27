import { Register } from '../api/workspace'

export const registerLabels: Partial<Record<Register, string>> = {
  [Register.RegisterHighest]: 'އެންމެ މާތް',
  [Register.RegisterFormal]: 'މާތް',
  [Register.RegisterOrdinary]: 'އާދައިގެ',
  [Register.RegisterLiterary]: 'އަދަބީ',
}
