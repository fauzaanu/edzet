/**
 * The open spreadsheet's save state. The grid saves its own workbook, so it
 * reports here and the top bar shows it beside the file name, as it does for
 * documents and presentations.
 */
class SheetStatus {
  documentId = $state<string | null>(null)
  dirty = $state(false)
  saving = $state(false)
  error = $state('')
  conflict = $state(false)
  /** Saves again after a failed save. */
  retry: (() => void) | null = null

  report(documentId: string, state: { dirty: boolean; saving: boolean; error: string; conflict: boolean }, retry: () => void) {
    this.documentId = documentId
    this.dirty = state.dirty
    this.saving = state.saving
    this.error = state.error
    this.conflict = state.conflict
    this.retry = retry
  }

  clear(documentId: string) {
    if (this.documentId !== documentId) return
    this.documentId = null
    this.dirty = this.saving = this.conflict = false
    this.error = ''
    this.retry = null
  }
}

export const sheetStatus = new SheetStatus()
