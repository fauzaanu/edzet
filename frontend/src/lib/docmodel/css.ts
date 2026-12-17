import { builtin, inheritable, schema } from './schema'
import { canonicalLength, formatMilli, formatTwipsPt, lengthCSS, parseBorder, borderCSS, parseLengthText, roundDiv, safeFontFamily } from './values'
import type { Resolved } from './resolve'
import type { Props } from './types'

let order: string[] | null = null

function propertyOrder(): string[] {
  if (!order) order = [...new Set(schema().properties.map((s) => s.name))]
  return order
}

function quoteFont(f: string): string {
  return `"${f}"`
}

/** CSS font-family list: English, then Dhivehi, then a generic family (Dhivehi first when asked). */
export function fontStack(en: string, dv: string, dhivehiFirst = false): string {
  const parts: string[] = []
  const add = (f: string) => {
    if (!f) return
    const safe = safeFontFamily(f)
    if (safe !== null && !parts.includes(quoteFont(safe))) parts.push(quoteFont(safe))
  }
  if (dhivehiFirst) {
    add(dv)
    add(en)
  } else {
    add(en)
    add(dv)
  }
  parts.push('serif')
  return parts.join(', ')
}

function cssLength(v: unknown): string {
  const l = canonicalLength(v)
  return l ? lengthCSS(l) : ''
}

function cssBorder(v: unknown): string {
  const b = parseBorder(v)
  return b ? borderCSS(b) : ''
}

function cssNumber(v: unknown): string {
  return typeof v === 'number' && Number.isFinite(v) ? String(v) : ''
}

const decorationStyles: Record<string, string> = { single: 'solid', double: 'double', dotted: 'dotted', dashed: 'dashed', wave: 'wavy', thick: 'solid' }

/** Turns properties into CSS declarations in schema order (font families excluded). */
export function declarations(p: Props): string[] {
  const out: string[] = []
  const add = (name: string, value: string) => {
    if (value !== '') out.push(name + ':' + value)
  }
  let decorated = false
  for (const key of propertyOrder()) {
    if (!(key in p)) continue
    const v = p[key]
    switch (key) {
      case 'size':
        add('font-size', cssLength(v))
        break
      case 'weight':
        add('font-weight', cssNumber(v))
        break
      case 'bold':
        add('font-weight', v === true ? '700' : '400')
        break
      case 'italic':
        add('font-style', v === true ? 'italic' : 'normal')
        break
      case 'color':
        add('color', String(v))
        break
      case 'bg':
      case 'highlight':
        add('background-color', String(v))
        break
      case 'u':
      case 'strike': {
        if (decorated) break
        decorated = true
        const lines: string[] = []
        let style = ''
        if ('u' in p && p.u !== false) {
          lines.push('underline')
          style = decorationStyles[String(p.u)] ?? ''
        }
        if ('strike' in p && p.strike !== false) {
          lines.push('line-through')
          if (p.strike === 'double' && style === '') style = 'double'
        }
        if (lines.length === 0) add('text-decoration-line', 'none')
        else {
          add('text-decoration-line', lines.join(' '))
          if (style !== '' && style !== 'solid') add('text-decoration-style', style)
          if (p.u === 'thick') add('text-decoration-thickness', '2px')
        }
        break
      }
      case 'uColor':
        add('text-decoration-color', String(v))
        break
      case 'sup':
        if (v === true) {
          add('vertical-align', 'super')
          add('font-size', 'smaller')
        }
        break
      case 'sub':
        if (v === true) {
          add('vertical-align', 'sub')
          add('font-size', 'smaller')
        }
        break
      case 'smallCaps':
        add('font-variant-caps', v === true ? 'small-caps' : 'normal')
        break
      case 'caps':
        add('text-transform', v === true ? 'uppercase' : 'none')
        break
      case 'tracking':
        add('letter-spacing', cssLength(v))
        break
      case 'hidden':
        if (v === true) add('display', 'none')
        break
      case 'align':
        add('text-align', String(v))
        break
      case 'indent':
        add('margin-inline-start', cssLength(v))
        break
      case 'indentEnd':
        add('margin-inline-end', cssLength(v))
        break
      case 'firstLine':
        if (!('hanging' in p)) add('text-indent', cssLength(v))
        break
      case 'hanging': {
        const l = cssLength(v)
        if (l !== '') {
          add('padding-inline-start', l)
          add('text-indent', '-' + l)
        }
        break
      }
      case 'lineHeight':
        add('line-height', cssNumber(v))
        break
      case 'spaceBefore':
        add('margin-block-start', cssLength(v))
        break
      case 'spaceAfter':
        add('margin-block-end', cssLength(v))
        break
      case 'keepNext':
        if (v === true) add('break-after', 'avoid')
        break
      case 'keepTogether':
        if (v === true) add('break-inside', 'avoid')
        break
      case 'pageBreakBefore':
        if (v === true) add('break-before', 'page')
        break
      case 'widows':
        add('widows', cssNumber(v))
        add('orphans', cssNumber(v))
        break
      case 'border':
        add('border', cssBorder(v))
        break
      case 'borderTop':
        add('border-block-start', cssBorder(v))
        break
      case 'borderBottom':
        add('border-block-end', cssBorder(v))
        break
      case 'borderStart':
        add('border-inline-start', cssBorder(v))
        break
      case 'borderEnd':
        add('border-inline-end', cssBorder(v))
        break
      case 'padding':
        add('padding', cssLength(v))
        break
    }
  }
  return out
}

function str(v: unknown): string {
  return typeof v === 'string' ? v : ''
}

export function fontDeclarations(p: Props, full: Props): string[] {
  if (!('enFont' in p) && !('dvFont' in p)) return []
  return ['font-family:' + fontStack(str(full.enFont), str(full.dvFont), false)]
}

export function thaanaDeclarations(p: Props, full: Props): string[] {
  const out: string[] = []
  if ('enFont' in p || 'dvFont' in p) out.push('font-family:' + fontStack(str(full.enFont), str(full.dvFont), true))
  if ('dvSize' in p) {
    const ratio = dvRatio(p.dvSize, full.size)
    if (ratio !== '') out.push('font-size:' + ratio)
  }
  if ('dvLineHeight' in p) out.push('line-height:' + cssNumber(p.dvLineHeight))
  return out
}

function dvRatio(dv: unknown, size: unknown): string {
  const d = canonicalLength(dv)
  if (!d || d.unit !== 'tw') return ''
  const s = canonicalLength(size)
  if (!s || s.unit !== 'tw' || s.v <= 0) return lengthCSS(d)
  return formatMilli(roundDiv(d.v * 1000, s.v)) + 'em'
}

/** Style attribute value for direct formatting. */
export function styleAttr(p: Props | undefined): string {
  const props = p ?? {}
  return [...fontDeclarations(props, props), ...declarations(props)].join(';')
}

/** The ez-layout layer: page variables, document defaults and one rule per named style. */
export function layoutCSS(r: Resolved): string {
  let out = '@layer ez-layout {\n'
  const page = r.doc.layout.page
  const vars = [
    '--ez-page-width:' + formatTwipsPt(page.width) + 'pt',
    '--ez-page-height:' + formatTwipsPt(page.height) + 'pt',
    '--ez-margin-top:' + formatTwipsPt(page.margins.top) + 'pt',
    '--ez-margin-bottom:' + formatTwipsPt(page.margins.bottom) + 'pt',
    '--ez-margin-start:' + formatTwipsPt(page.margins.start) + 'pt',
    '--ez-margin-end:' + formatTwipsPt(page.margins.end) + 'pt',
  ]
  let tab = 720
  const custom = canonicalLength(r.doc.layout.defaults?.tabWidth)
  if (custom && custom.unit === 'tw') tab = custom.v
  else {
    const l = parseLengthText(builtin().defaults.tabWidth ?? '')
    if (l) tab = l.v
  }
  vars.push('--ez-tab-width:' + formatTwipsPt(tab) + 'pt')
  if (page.background) vars.push('--ez-page-background:' + page.background)
  const normal = r.normal
  const inherited: Props = {}
  const block: Props = {}
  const set = inheritable()
  for (const [k, v] of Object.entries(normal)) (set.has(k) ? inherited : block)[k] = v
  const decls = [...vars, ...fontDeclarations(normal, normal), ...declarations(inherited)]
  out += '.ez-doc{' + decls.join(';') + '}\n'
  const blockDecls = declarations(block)
  if (blockDecls.length) out += ':where(.ez-doc) :is(.ez-p,.ez-h,.ez-li){' + blockDecls.join(';') + '}\n'
  const th = thaanaDeclarations(normal, normal)
  if (th.length) out += '.ez-doc .ez-th{' + th.join(';') + '}\n'
  for (const name of r.styleOrder) {
    const s = r.styles[name]
    if (!s || name === 'Normal' || !s.chain || Object.keys(s.chain).length === 0) continue
    const full: Props = { ...normal, ...s.chain }
    let cls = '.ez-style-' + name
    const selector = builtin().styleSelectors[name]
    const styles = r.doc.layout.styles
    if (typeof selector === 'string' && (styles?.[name] || (name === 'TableHeader' && styles?.TableText))) {
      cls = ':is(' + cls + ',' + selector + ':where(:not([class*="ez-style-"])))'
      if (name === 'Code') out += '.ez-code > code{font-family:inherit}\n'
    }
    const d = [...fontDeclarations(s.chain, full), ...declarations(s.chain)]
    if (d.length) out += cls + '{' + d.join(';') + '}\n'
    const t = thaanaDeclarations(s.chain, full)
    if (t.length) out += cls + ' .ez-th{' + t.join(';') + '}\n'
  }
  return out + '}\n'
}
