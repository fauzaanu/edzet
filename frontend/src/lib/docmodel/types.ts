// Edzet rich document model (edzet_layout.dialect 2), TypeScript mirror of
// internal/docmodel. The canonical AST (see canonical.ts) is identical in Go
// and TypeScript; offsets here are UTF-16 code units, in Go UTF-8 bytes.

export type BlockKind =
  | 'paragraph' | 'heading' | 'list' | 'listItem' | 'quote' | 'code' | 'math' | 'rule' | 'table' | 'row' | 'cell'
  | 'image' | 'section' | 'columns' | 'callout' | 'box' | 'grid' | 'keep' | 'pageBreak' | 'columnBreak' | 'toc'
  | 'listOf' | 'index' | 'bibliography' | 'unknown'

export type InlineKind =
  | 'text' | 'span' | 'emph' | 'strong' | 'strike' | 'highlight' | 'code' | 'link' | 'image' | 'math' | 'tab'
  | 'break' | 'field' | 'blank' | 'check' | 'select' | 'footnoteRef' | 'citation'

export type PropValue = string | number | boolean
export type Props = Record<string, PropValue>

export interface AttrItem {
  key: string
  value: string
  quoted: boolean
}

export interface Inline {
  kind: InlineKind
  text?: string
  style?: string
  attrs?: Props
  href?: string
  field?: string
  arg?: string
  children?: Inline[]
}

export interface Table {
  widths?: string[]
  headerRows: number
  columns: number
  caption?: Inline[]
  form?: 'gfm' | 'pipe' | 'blocks'
}

export interface Cell {
  colSpan?: number
  rowSpan?: number
  covered?: boolean
  header?: boolean
}

export interface List {
  ordered?: boolean
  start?: number
  formats?: string[]
  markers?: string[]
  bullets?: string[]
  loose?: boolean
  continue?: boolean
  format?: string
}

export interface Image {
  src: string
  alt?: string
  title?: string
  caption?: Inline[]
}

export interface Block {
  kind: BlockKind
  ref: string
  lines: [number, number]
  id?: string
  style?: string
  attrs?: Props
  level?: number
  number?: string
  dir: string
  inlines?: Inline[]
  children?: Block[]
  table?: Table
  list?: List
  image?: Image
  cell?: Cell
  literal?: string
  name?: string
  task?: string
  /** Source offsets in UTF-16 code units (not part of the canonical AST). */
  start: number
  end: number
  contentStart: number
  contentEnd: number
  /** Where the block's attributes live: 'line', 'fence', 'heading', 'indented' or ''. */
  attrKind: string
  attrStart: number
  attrEnd: number
  rawAttrs?: AttrItem[]
}

export interface Footnote {
  id: string
  label?: string
  endnote?: boolean
  blocks?: Block[]
  line: number
}

export interface Anchor {
  kind: string
  label?: string
  ref: string
}

export interface Warning {
  code: string
  line?: number
  message: string
}

export const Warn = {
  UnknownAttribute: 'unknown_attribute',
  BadValue: 'bad_value',
  UnknownContainer: 'unknown_container',
  UnclosedContainer: 'unclosed_container',
  BadMerge: 'bad_merge',
  MissingAnchor: 'missing_anchor',
  MissingNote: 'missing_note',
  MissingFont: 'missing_font',
  MissingMedia: 'missing_media',
  StyleCycle: 'style_cycle',
  DocxFallback: 'docx_fallback',
  DepthLimit: 'depth_limit',
  StrayClose: 'stray_close',
  OrphanAttributes: 'orphan_attributes',
  DuplicateID: 'duplicate_id',
  DuplicateNote: 'duplicate_note',
  UnsafeLink: 'unsafe_link',
  UnsafeImage: 'unsafe_image',
  MathError: 'math_error',
  UnknownStyle: 'unknown_style',
  TooManyAttributes: 'too_many_attributes',
  TableLimit: 'table_limit',
  UnknownLayoutKey: 'unknown_layout_key',
  Misplaced: 'misplaced_container',
  UnresolvedMerge: 'unresolved_merge_field',
} as const

export function warningText(w: Warning): string {
  return w.line ? `line ${w.line}: ${w.message}` : w.message
}
