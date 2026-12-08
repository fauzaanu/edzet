// The live writing canvas registers itself here so the plugin API can read
// the selection and edit text without knowing how the canvas is built.

export interface EditorSelection {
  /** Offsets into the document body. */
  start: number
  end: number
  text: string
}

/** One Markdown block of the open document, in document offsets. */
export interface EditorBlock {
  index: number
  /** For example paragraph, heading, list, code, quote or table. */
  type: string
  start: number
  end: number
  text: string
}

export interface EditorBridge {
  documentId: string
  /** The current selection or caret, or the last one if the canvas lost focus. */
  getSelection(): EditorSelection | null
  /** Replaces a range of the document body. Returns false while editing is unavailable. */
  replaceRange(start: number, end: number, text: string): boolean
  /** Every selected range when a selection spans blocks. */
  getSelections?(): EditorSelection[]
  getBlocks?(): EditorBlock[]
  getActiveBlock?(): EditorBlock | null
  scrollToOffset?(offset: number): boolean
  scrollToHeading?(heading: string): boolean
}

let current: EditorBridge | null = null

export const editorBridge = {
  get current() { return current },
  attach(bridge: EditorBridge) {
    current = bridge
    return () => { if (current === bridge) current = null }
  },
}
