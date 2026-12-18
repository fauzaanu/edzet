// The open item registers itself here so the plugin API can read and edit it
// without knowing how its canvas is built. There is one bridge per mode:
// the writing canvas (Docs), the deck (Slides) and the workbook (Sheets).

import type {
  PluginDeckDesign, PluginDeckDesignCatalog, PluginDeckDesignPatch,
  PluginSheet, PluginSlide, SheetSelection, SlideInput, SlidePatch, StudioMode, WorkbookSummary,
} from './types'

export type {
  PluginDeckDesign, PluginDeckDesignCatalog, PluginDeckDesignPatch,
  PluginSheet, PluginSlide, SheetSelection, SlideInput, SlidePatch, StudioMode, WorkbookSummary,
}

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

export interface SlidesBridge {
  documentId: string
  getActiveSlide(): PluginSlide | null
  getSlides(): PluginSlide[]
  /** Returns the new slide, or null while the deck cannot be edited. */
  insertSlide(slide: SlideInput, position?: number): PluginSlide | null
  updateSlide(slide: number | string, patch: SlidePatch): boolean
  getDesign?(): PluginDeckDesign | null | Promise<PluginDeckDesign | null>
  setDesign?(patch: PluginDeckDesignPatch): void | Promise<void>
  listDesigns?(search?: string): PluginDeckDesignCatalog | Promise<PluginDeckDesignCatalog>
}

export interface SheetsBridge {
  documentId: string
  getWorkbookSummary(): WorkbookSummary
  getActiveSheet(): PluginSheet | null
  getSelectionRange(): SheetSelection | null
  readRange(range: string, options?: { sheet?: number | string; values?: 'display' | 'raw' }): string[][]
  /** Returns false while the workbook cannot be edited or the range is not valid. */
  setCellValues(start: string, rows: (string | number | boolean | null)[][], options?: { sheet?: number | string }): boolean
}

interface Bridges { documents: EditorBridge; presentations: SlidesBridge; spreadsheets: SheetsBridge }
type BridgeMode = keyof Bridges

const attached: { [Mode in BridgeMode]: Bridges[Mode] | null } = { documents: null, presentations: null, spreadsheets: null }

function attach<Mode extends BridgeMode>(mode: Mode, bridge: Bridges[Mode]) {
  attached[mode] = bridge
  return () => { if (attached[mode] === bridge) attached[mode] = null }
}

export const editorBridge = {
  /** The writing canvas of the open document, or null. */
  get current() { return attached.documents },
  /** The open deck, or null. */
  get slides() { return attached.presentations },
  /** The open workbook, or null. */
  get sheets() { return attached.spreadsheets },
  /** The modes that have an item open with a bridge attached. */
  get modes(): StudioMode[] {
    return (Object.keys(attached) as BridgeMode[]).filter(mode => attached[mode] !== null)
  },
  /** Attaches the writing canvas. The returned function detaches it. */
  attach(bridge: EditorBridge) { return attach('documents', bridge) },
  attachSlides(bridge: SlidesBridge) { return attach('presentations', bridge) },
  attachSheets(bridge: SheetsBridge) { return attach('spreadsheets', bridge) },
}
