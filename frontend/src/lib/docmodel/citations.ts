import {
  formatDocument,
  normalizeStyle,
  parseCitations,
  validStyle,
  type CiteGroup,
  type FormatOptions,
  type FormatResult,
  type Library,
  type StyleID,
} from '../citations'
import type { Document } from './parse'
import { eachInlines } from './numbering'
import { noteIDs } from './resolve'
import type { Block, Inline } from './types'

export interface DocumentCitations {
  groups: CiteGroup[]
  indices: Map<Inline, number>
  result: FormatResult
  options: FormatOptions
  hasBib: boolean
}

function walkBlocks(blocks: Block[] | undefined, fn: (b: Block) => void) {
  for (const b of blocks ?? []) {
    fn(b)
    walkBlocks(b.children, fn)
  }
}

/** Gathers all citation inline nodes in document order. */
export function collectCitations(doc: Document): { groups: CiteGroup[]; indices: Map<Inline, number> } {
  const groups: CiteGroup[] = []
  const indices = new Map<Inline, number>()
  const walk = (nodes: Inline[]) => {
    for (const n of nodes) {
      if (n.kind === 'citation' && n.text) {
        const parsed = parseCitations(n.text)
        if (parsed.length === 1) {
          indices.set(n, groups.length)
          groups.push(parsed[0]!)
        }
      }
      if (n.children) walk(n.children)
    }
  }
  eachInlines(doc.blocks, walk)
  for (const id of noteIDs(doc)) eachInlines(doc.footnotes![id]!.blocks, walk)
  return { groups, indices }
}

/** Returns a valid citation StyleID overridden on a bibliography block, or ''. */
export function bibliographyCitationStyle(b: Block | null | undefined): StyleID | '' {
  if (!b) return ''
  if (b.style && validStyle(b.style)) return b.style
  const s = b.attrs?.style
  if (typeof s === 'string' && validStyle(s)) return s
  return ''
}

/** Resolves FormatOptions for a document from edzet_layout.citations and explicit :::bibliography blocks. */
export function documentCitationOptions(doc: Document): FormatOptions {
  let style: StyleID | '' = ''
  const locale = doc.layout.citations?.locale ?? ''
  if (doc.layout.citations?.style && validStyle(doc.layout.citations.style)) {
    style = doc.layout.citations.style
  }
  if (!style) {
    walkBlocks(doc.blocks, (b) => {
      if (!style && b.kind === 'bibliography') style = bibliographyCitationStyle(b)
    })
  }
  return {
    style: normalizeStyle(style || 'apa7'),
    locale,
  }
}

/** Resolves all citations in doc against lib. Returns null if lib is absent or no citations exist. */
export function resolveDocumentCitations(doc: Document | null | undefined, lib: Library | null | undefined): DocumentCitations | null {
  if (!doc || !lib) return null
  const { groups, indices } = collectCitations(doc)
  if (!groups.length) return null
  const options = documentCitationOptions(doc)
  const result = formatDocument(lib, groups, options)
  let hasBib = false
  walkBlocks(doc.blocks, (b) => {
    if (b.kind === 'bibliography') hasBib = true
  })
  return { groups, indices, result, options, hasBib }
}

/** Chooses the heading for a bibliography block or auto-appended bibliography. */
export function bibliographyHeading(doc: Document | null | undefined, b: Block | null | undefined, res: FormatResult): string {
  const blockTitle = b?.attrs?.title
  if (typeof blockTitle === 'string' && blockTitle !== '') return blockTitle
  const layoutTitle = doc?.layout.citations?.bibliographyTitle
  if (layoutTitle) return layoutTitle
  return res.heading
}
