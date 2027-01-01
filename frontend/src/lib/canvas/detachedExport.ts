// Detached windows have their own editor store. Exchange only the active board
// identity and selection. The detached panel reads the saved scene via GetCanvas.
export const EXPORT_CHANNEL = 'edzet:canvas-export'

export interface ExportBoard {
  id: string
  version: number
  ready: boolean
  selection: string[]
  theme: 'light' | 'dark'
}

export type ExportMessage =
  | { type: 'query' }
  | { type: 'state'; board: ExportBoard | null }
  | { type: 'flush'; id: string; request: string }
  | { type: 'saved'; request: string; board: ExportBoard | null }
