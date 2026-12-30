import { validStyle } from '../citations'
import { findSpec, sortStrings, Validation } from './attrs'
import { applyProfile, parseStyles, type Layout, type Style } from './layout'
import type { Document } from './parse'
import { builtin, inheritable, schema } from './schema'
import { safeFontFamily } from './values'
import { Warn, type Block, type Inline, type Props, type Warning } from './types'

/** Which scripts an installed family covers. */
export interface FontCoverage {
  thaana: boolean
  latin: boolean
}

/** What sits below the document in the cascade: app settings and installed fonts. */
export interface ResolveBase {
  dhivehiFont?: string
  englishFont?: string
  lineHeight?: number
  fonts?: Record<string, FontCoverage>
}

export interface ResolvedStyle {
  name: string
  type: string
  basedOn?: string
  next?: string
  own?: Props
  chain?: Props
  builtin?: boolean
}

export interface Resolved {
  doc: Document
  normal: Props
  styles: Record<string, ResolvedStyle>
  styleOrder: string[]
  /** Effective paragraph and run properties per block ref. */
  blocks: Record<string, Props>
  warnings: Warning[]
  base: ResolveBase
}

let builtinDefs: Record<string, Style> | null = null

function builtinStyleDefs(): Record<string, Style> {
  if (!builtinDefs) {
    const v = new Validation()
    builtinDefs = parseStyles(v, structuredClone(builtin().styles)) ?? {}
    if (v.warnings.length) throw new Error('docmodel assets: invalid built-in styles: ' + v.warnings[0]!.message)
  }
  return builtinDefs
}

function nonEmpty(p: Props): Props | undefined {
  return Object.keys(p).length ? p : undefined
}

export function pickInheritable(p: Props | undefined): Props {
  const set = inheritable()
  const out: Props = {}
  for (const [k, v] of Object.entries(p ?? {})) if (set.has(k)) out[k] = v
  return out
}

function splitFontProps(p: Props | undefined, fonts: Record<string, FontCoverage> | undefined): Props {
  const props = p ?? {}
  const f = props.font
  if (typeof f !== 'string') return { ...props }
  const out: Props = { ...props }
  delete out.font
  let dv = true
  let en = true
  const lower = f.toLowerCase()
  for (const [family, cov] of Object.entries(fonts ?? {})) {
    if (family.toLowerCase() === lower) {
      if (cov.thaana && !cov.latin) en = false
      else if (cov.latin && !cov.thaana) dv = false
      break
    }
  }
  if (!('dvFont' in props) && dv) out.dvFont = f
  if (!('enFont' in props) && en) out.enFont = f
  return out
}

class Resolver {
  layout: Layout
  base: ResolveBase
  defs: Record<string, Style> = {}
  builtin = new Set<string>()
  styles: Record<string, ResolvedStyle> = {}
  order: string[] = []
  normal: Props = {}
  warnings: Warning[] = []

  constructor(layout: Layout, base: ResolveBase) {
    this.layout = layout.automaticProfile ? applyProfile(layout, layout.profile, undefined, base) : layout
    this.base = base
  }

  warn(code: string, message: string) {
    this.warnings.push({ code, message })
  }

  splitFont(p: Props | undefined): Props {
    return splitFontProps(p, this.base.fonts)
  }

  buildStyles() {
    for (const [name, style] of Object.entries(builtinStyleDefs())) {
      this.defs[name] = { ...style, props: { ...(style.props ?? {}) } }
      this.builtin.add(name)
    }
    const layoutStyles = this.layout.styles ?? {}
    const names = sortStrings(Object.keys(layoutStyles))
    for (const name of names) {
      const style = layoutStyles[name]!
      const existing = this.defs[name]
      if (existing) {
        const merged: Style = { ...existing, props: { ...(existing.props ?? {}), ...(style.props ?? {}) } }
        if (style.type) merged.type = style.type
        if (style.basedOn) merged.basedOn = style.basedOn
        if (style.next) merged.next = style.next
        this.defs[name] = merged
      } else {
        const copied: Style = { ...style, props: { ...(style.props ?? {}) } }
        if (!copied.basedOn && !copied.type) copied.basedOn = 'Normal'
        this.defs[name] = copied
      }
    }
    const normal: Props = { ...this.splitFont(builtinStyleDefs().Normal?.props) }
    const dv = safeFontFamily(this.base.dhivehiFont ?? '')
    if (dv) normal.dvFont = dv
    const en = safeFontFamily(this.base.englishFont ?? '')
    if (en) normal.enFont = en
    const lh = this.base.lineHeight ?? 0
    if (lh >= 0.5 && lh <= 5) normal.lineHeight = Math.floor(lh * 1000 + 0.5) / 1000
    for (const [k, v] of Object.entries(this.splitFont(this.layout.defaults))) {
      if (k === 'tabWidth' || k === 'digits') continue
      normal[k] = v
    }
    if (layoutStyles.Normal) Object.assign(normal, this.splitFont(layoutStyles.Normal.props))
    this.normal = normal
    this.order = [...builtin().styleOrder]
    for (const name of names) if (!this.builtin.has(name)) this.order.push(name)
    for (const name of this.order) this.flatten(name)
  }

  flatten(name: string): ResolvedStyle | null {
    if (this.styles[name]) return this.styles[name]!
    const def = this.defs[name]
    if (!def) return null
    const result: ResolvedStyle = { name, type: def.type || 'paragraph' }
    if (def.basedOn) result.basedOn = def.basedOn
    if (def.next) result.next = def.next
    if (this.builtin.has(name)) result.builtin = true
    const own = this.splitFont(def.props)
    const chain: Props = {}
    if (name !== 'Normal') {
      const seen = new Set([name])
      const parents: Style[] = []
      let parent = def.basedOn ?? ''
      const maxDepth = schema().limits.styleDepth
      for (let depth = 0; parent !== '' && parent !== 'Normal'; depth++) {
        if (seen.has(parent)) {
          this.warn(Warn.StyleCycle, `style ${name} has a basedOn cycle through ${parent}`)
          break
        }
        if (depth >= maxDepth) {
          this.warn(Warn.StyleCycle, `style ${name} inherits more than ${maxDepth} levels deep`)
          break
        }
        const pd = this.defs[parent]
        if (!pd) {
          this.warn(Warn.UnknownStyle, `style ${name} is based on unknown style ${parent}`)
          break
        }
        seen.add(parent)
        parents.push(pd)
        parent = pd.basedOn ?? ''
      }
      for (let k = parents.length - 1; k >= 0; k--) Object.assign(chain, this.splitFont(parents[k]!.props))
      Object.assign(chain, own)
    }
    const c = nonEmpty(chain)
    if (c) result.chain = c
    const o = nonEmpty(own)
    if (o) result.own = o
    this.styles[name] = result
    return result
  }
}

/** basedOn cycle and depth warnings of a layout's styles. */
export function styleCycleWarnings(layout: Layout): Warning[] {
  const r = new Resolver(layout, {})
  r.buildStyles()
  return r.warnings
}

export function isContainer(kind: string): boolean {
  return ['section', 'columns', 'callout', 'box', 'grid', 'keep', 'table', 'row', 'cell', 'quote', 'list', 'listItem', 'unknown'].includes(kind)
}

export function defaultStyle(b: Block): string {
  switch (b.kind) {
    case 'heading':
      return b.level && b.level >= 1 && b.level <= 6 ? `Heading${b.level}` : ''
    case 'code':
      return 'Code'
    case 'quote':
      return 'Quote'
    case 'listItem':
      return 'ListParagraph'
    case 'cell':
      return b.cell?.header ? 'TableHeader' : 'TableText'
  }
  return ''
}

/** Footnote ids in definition order. */
export function noteIDs(d: Document): string[] {
  return Object.keys(d.footnotes ?? {})
}

/** Applies the style cascade to a parsed document. */
export function resolve(d: Document, base: ResolveBase = {}): Resolved {
  const r = new Resolver(d.layout, base)
  r.buildStyles()
  const res: Resolved = { doc: d, normal: r.normal, styles: r.styles, styleOrder: r.order, blocks: {}, warnings: [], base }
  const walk = (blocks: Block[] | undefined, inherited: Props, table: Props | null) => {
    for (const b of blocks ?? []) {
      const props: Props = { ...r.normal }
      const name = b.style || defaultStyle(b)
      let styleProps: Props | undefined
      if (name) {
        const s = r.styles[name]
        if (s) styleProps = s.chain
        else if (b.kind === 'bibliography' && validStyle(name)) styleProps = r.styles.Bibliography?.chain
        else if (b.style) r.warn(Warn.UnknownStyle, `style ${b.style} is not defined (line ${b.lines[0]})`)
      }
      Object.assign(props, styleProps ?? {}, inherited)
      if (b.kind === 'cell' && table) Object.assign(props, pickInheritable(table))
      const own = r.splitFont(b.attrs)
      Object.assign(props, own)
      if (b.ref) res.blocks[b.ref] = props
      const next: Props = { ...inherited }
      if (isContainer(b.kind)) Object.assign(next, pickInheritable(styleProps))
      Object.assign(next, pickInheritable(own))
      let childTable = table
      if (b.kind === 'table') childTable = { ...(styleProps ?? {}), ...own }
      walk(b.children, next, childTable)
    }
  }
  walk(d.blocks, {}, null)
  for (const id of noteIDs(d)) walk(d.footnotes![id]!.blocks, {}, null)
  res.warnings = r.warnings
  return res
}

/** Effective properties of a block. */
export function blockProps(r: Resolved, b: Block): Props {
  return r.blocks[b.ref] ?? r.normal
}

/** Effective run properties of an inline, given its ancestor path (including itself). */
export function runProps(r: Resolved, b: Block, path: Inline[]): Props {
  const out: Props = {}
  for (const [k, v] of Object.entries(blockProps(r, b))) if (findSpec('span', k)) out[k] = v
  const fonts = r.base.fonts
  for (const node of path) {
    if (node.kind === 'emph') out.italic = true
    else if (node.kind === 'strong') out.bold = true
    else if (node.kind === 'strike') out.strike = 'single'
    else if (node.kind === 'span') {
      if (node.style) {
        const s = r.styles[node.style]
        for (const [k, v] of Object.entries(s?.chain ?? {})) if (findSpec('span', k)) out[k] = v
      }
      Object.assign(out, splitFontProps(node.attrs, fonts))
    }
  }
  return out
}
