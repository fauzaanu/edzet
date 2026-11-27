import type { Message } from '../i18n.svelte'
import { Register } from '../api/workspace'

export const registerLabels: Partial<Record<Register, Message>> = {
  [Register.RegisterHighest]: 'highestRegister',
  [Register.RegisterFormal]: 'formalRegister',
  [Register.RegisterOrdinary]: 'ordinaryRegister',
  [Register.RegisterLiterary]: 'literaryRegister',
}
