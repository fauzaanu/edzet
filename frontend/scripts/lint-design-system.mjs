import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import colorNames from 'color-name'
import postcss from 'postcss'
import { parse } from 'svelte/compiler'
import { syncAndroid } from './sync-android-ui.mjs'

const root = fileURLToPath(new URL('../', import.meta.url))
const native = '../android/app/src/main/java/com/edzet/remote'
const baselinePath = resolve(root, 'scripts/design-system-baseline.json')
const messages = {
  color: 'Use a semantic color',
  type: 'Use a type scale token',
  radius: 'Use a radius token',
  shadow: 'Use an elevation token',
  layer: 'Use a named stacking layer',
  logical: 'Use a logical inline property',
  select: 'Raw HTML <select> is banned; use custom $lib/ui/Select.svelte',
  'accent-border': 'Decorative directional accent borders (>= 2px) are banned; use uniform neutral surfaces, badges, or 1px structural seams',
  control: 'Use a shared control from src/lib/ui',
  'android-control': 'Use a StudioUi or ui/ factory',
  segments: 'Use SegmentedControl',
  cards: 'Use one surface edge and a flat inner Section or ListRow',
  dot: 'Describe status with text or an icon',
  focus: 'Use a tint, text change or underline for focus',
  scroll: 'Move overflow and the height limit onto a ScrollArea outside the grid',
  label: 'Give the icon button an aria-label or aria-labelledby',
}
const normalize = text => text.trim().replace(/\s+/g, ' ')

const literalColor = /#(?:[\da-f]{3,4}|[\da-f]{6}|[\da-f]{8})\b|(?<![\w-])(?:rgba?|hsla?|oklch|oklab|hwb|lab|lch|color)\s*\(/i
const colorProperty = /^(?:color|.*-color|background(?:-image)?|border(?:-.+)?|outline|fill|stroke|(?:box|text)-shadow|text-decoration|column-rule|--.+)$/
function hasColor(prop, value) {
  if (/^(?:content|(?:-webkit-)?mask(?:-.+)?)$/.test(prop)) return false
  const css = value.replace(/url\([^)]*\)|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'/gi, '')
  if (literalColor.test(css)) return true
  return colorProperty.test(prop) && css.toLowerCase().match(/[\w-]+/g)?.some(word => Object.hasOwn(colorNames, word))
}

const physical = /^(?:(?:margin-|padding-|scroll-margin-|scroll-padding-)?(?:left|right)|border-(?:left|right)(?:-.+)?|border-(?:top|bottom)-(?:left|right)-radius)$/
const directionalBorder = /^border-(?:left|right|top|bottom|inline-start|inline-end|block-start|block-end)(?:-width)?$/
const proseBlockquote = /(?:^|[\s>+~:(])blockquote(?=$|[\s>+~:,).])/i
function hasThickDirectionalBorder(prop, value, context) {
  if (!directionalBorder.test(prop)) return false
  if (proseBlockquote.test(context)) return false
  const match = value.match(/(?:^|\s)(\d+(?:\.\d+)?)(px|r?em|pt)\b/i)
  if (!match) return false
  const size = Number(match[1])
  const unit = match[2].toLowerCase()
  if (!Number.isFinite(size)) return false
  if (unit === 'px') return size >= 2
  if (unit === 'pt') return size >= 1.5
  if (unit === 'rem' || unit === 'em') return size >= 0.125
  return false
}
const reset = /^(?:none|inherit|initial|unset|revert(?:-layer)?|0(?:px)?)$/i
const roles = {
  type: /^(?:fs-[\w-]+|font-size-[\w-]+|ui-heading|writing-size)$/,
  radius: /^(?:r-[\w-]+|radius-[\w-]+|ui-radius|ui-popup-radius)$/,
  shadow: /^(?:raise-[\w-]+|sheen|ui-[\w-]+-shadow|paper-shadow|glass-shadow|shadow|slip-underline)$/,
  layer: /^(?:ui-popup-layer|z-[\w-]+)$/,
}

function usesTokens(rule, value) {
  const parts = rule === 'shadow' ? postcss.list.comma(value)
    : rule === 'radius' ? postcss.list.space(value) : [value]
  return parts.every(part => {
    if (rule === 'radius' && /^(0(?:px)?|\/)$/.test(part)) return true
    const tokens = part.replace(/var\(--([\w-]+)\)/g, (match, name) => roles[rule].test(name) ? 'TOKEN' : match)
    if (tokens === 'TOKEN') return true
    // Permit arithmetic offsets, but require a role token and validate every var().
    return (rule === 'type' || rule === 'radius') && tokens.includes('TOKEN')
      && /^calc\((?:TOKEN|[\d\s()+*/.-]|px|r?em|%)+\)$/.test(tokens)
  })
}

const statusDot = /(?:status|online|offline|state|health|presence|success|error|warning|indicator)[-_]?dot\b/i
const plainDot = /(?:^|[\s>+~,])\.?dot(?=$|[\s.:,])/i
const dotSelector = selector => statusDot.test(selector) || plainDot.test(selector)
const card = /(?:^|[\s_-])card(?:$|\s)/i

function ignored(comment, rule) {
  return new RegExp('^ui-ignore ' + rule + ' -- \\S.+').test(comment?.trim() ?? '')
}

function attributes(node) {
  return Object.fromEntries(node.attributes.filter(a => a.type === 'Attribute')
    .map(a => [a.name, valueOf(a)]))
}

function concatenate(left, right) {
  return [...new Set(left.flatMap(a => right.map(b => a + b)))]
}

// Only inspect values that can contribute to the rendered attribute. In a
// Svelte class object the keys are the class names and the values are guards.
function extractStrings(expr, style) {
  const extract = node => extractStrings(node, style)
  switch (expr?.type) {
    case 'Literal': return [String(expr.value ?? '')]
    case 'TemplateLiteral':
      return expr.expressions.reduce((values, child, i) => {
        const suffix = expr.quasis[i + 1].value.cooked
        return concatenate(values, extract(child)).map(v => v + suffix)
      }, [expr.quasis[0].value.cooked])
    case 'ArrayExpression': return expr.elements.flatMap(extract)
    case 'ObjectExpression': return expr.properties.flatMap(prop => {
      if (prop.type === 'SpreadElement') return extract(prop.argument)
      const key = prop.computed ? extract(prop.key) : [prop.key.name ?? prop.key.value]
      return style ? key.flatMap(k => extract(prop.value).map(v => k + ':' + v)) : key
    })
    case 'ConditionalExpression': return [...extract(expr.consequent), ...extract(expr.alternate)]
    case 'LogicalExpression': return [...(expr.operator === '&&' ? [] : extract(expr.left)), ...extract(expr.right)]
    case 'BinaryExpression': {
      const left = extract(expr.left)
      const right = extract(expr.right)
      if (expr.operator === '+') return concatenate(left, right)
      return [...left, ...right]
    }
    default: return ['DYNAMIC']
  }
}

function valueOf(attr) {
  if (attr.value === true) return 'DYNAMIC'
  return [attr.value].flat().map(part => part.type === 'Text'
    ? part.data : extractStrings(part.expression, false).join(' ')).join('')
}

// Keep alternative declarations separate. Joining interpolated branches as
// text would turn two valid token values into one invalid CSS declaration.
function inlineValues(attr) {
  if (attr.value === true) return ['DYNAMIC']
  return [attr.value].flat().reduce((values, part) => concatenate(values,
    part.type === 'Text' ? [part.data] : extractStrings(part.expression, attr.name === 'style')), [''])
}

// Walk template fragments only. Scripts, event handlers and JS expressions are not markup.
function fragments(node) {
  return Object.values(node).filter(v => v?.type === 'Fragment')
}

function hasText(node) {
  if (node.type === 'Text') return /[\p{L}\p{N}]/u.test(node.data)
  if (node.type === 'ExpressionTag' && node.expression.type === 'Literal') return !!String(node.expression.value ?? '').trim()
  if (node.type === 'ExpressionTag' || node.type === 'RenderTag') return true
  if (node.name === 'svg' || node.type === 'Comment') return false
  if (node.attributes) {
    const attrs = attributes(node)
    if (attrs['aria-hidden'] === 'true') return false
    if (attrs.alt?.trim() || attrs['aria-label']?.trim()) return true
  }
  return fragments(node).some(fragment => fragment.nodes?.some(hasText))
}

// Kotlin supports nested comments and triple-quoted strings. Mask comments
// without consuming strings (Color.parseColor needs its literal argument).
function stripComments(source, maskStrings = false) {
  let depth = 0
  let quote = ''
  let result = ''
  for (let i = 0; i < source.length;) {
    if (quote) {
      if (source.startsWith(quote, i)) {
        result += maskStrings ? ' '.repeat(quote.length) : quote
        i += quote.length
        quote = ''
      } else if (quote.length === 1 && source[i] === '\\') {
        result += maskStrings ? '  ' : source.slice(i, i + 2)
        i += 2
      } else {
        result += maskStrings && source[i] !== '\n' ? ' ' : source[i]
        i++
      }
    } else if (source.startsWith('/*', i) || depth && source.startsWith('*/', i)) {
      depth += source[i] === '/' ? 1 : -1
      result += '  '
      i += 2
    } else if (depth) {
      result += source[i++] === '\n' ? '\n' : ' '
    } else if (source.startsWith('//', i)) {
      const end = source.indexOf('\n', i)
      const next = end < 0 ? source.length : end
      result += ' '.repeat(next - i)
      i = next
    } else if (source[i] === '"' || source[i] === "'") {
      quote = source.startsWith('"""', i) ? '"""' : source[i]
      result += maskStrings ? ' '.repeat(quote.length) : quote
      i += quote.length
    } else result += source[i++]
  }
  return result
}

export function lintSource(file, source) {
  const findings = []
  const isTokens = file === 'src/app.css'
  function report(rule, offset, detail, comment) {
    if (ignored(comment, rule)) return
    const evidence = normalize(detail)
    const key = rule + ':' + createHash('sha256').update(evidence).digest('hex').slice(0, 20)
    const line = source.slice(0, offset).split('\n').length
    findings.push({ file, line, rule, key, evidence })
  }

  function styles(css, offset, inline, annotation) {
    const sheet = postcss.parse(css, { from: file })
    const groups = new Map()
    sheet.walkDecls(decl => {
      let context = inline ?? ''
      let selectors = [context]
      let forced = false
      for (let p = decl.parent; p; p = p.parent) {
        if (p.type === 'rule') {
          context = p.selector + ' ' + context
          selectors = p.selectors.flatMap(selector => selectors.map(child => selector + ' ' + child))
        }
        if (p.type === 'atrule') {
          context = '@' + p.name + ' ' + p.params + ' ' + context
          selectors = selectors.map(selector => '@' + p.name + ' ' + p.params + ' ' + selector)
          if (p.name === 'media' && postcss.list.comma(p.params).every(query =>
            !/\bnot\b/i.test(query) && /\(forced-colors:\s*active\)/i.test(query))) forced = true
        }
      }
      const prop = decl.prop.toLowerCase()
      const value = normalize(decl.value)
      const prev = decl.prev()
      const comment = prev?.type === 'comment' ? prev.text : annotation
      const at = inline ? offset : offset + decl.source.start.offset
      const emit = rule => report(rule, at, context + ' ' + prop + ': ' + value, comment)
      for (const selector of selectors) {
        const declarations = groups.get(selector) ?? new Map()
        declarations.set(prop, { value, emit })
        groups.set(selector, declarations)
      }
      if (isTokens && prop.startsWith('--') && ['.app', ':root'].includes(decl.parent.selector)) return
      if (hasColor(prop, value)) emit('color')
      const sides = /^(margin|padding)$/.test(prop) ? postcss.list.space(value) : []
      if (physical.test(prop) || sides.length === 4 && sides[1] !== sides[3]
        || /^(?:text-align|float|clear)$/.test(prop) && /^(left|right)$/.test(value)) emit('logical')
      if (hasThickDirectionalBorder(prop, value, context)) emit('accent-border')
      if (!reset.test(value) && value !== 'DYNAMIC') {
        if (prop === 'font-size' && !usesTokens('type', value)
          || prop === 'font' && /[\d.](?:px|r?em|pt|%)/.test(value.split('/')[0])) emit('type')
        if (/^border(?:-[a-z]+-[a-z]+)?-radius$/.test(prop) && !usesTokens('radius', value)) emit('radius')
        if (prop === 'box-shadow' && !usesTokens('shadow', value)) emit('shadow')
        if (prop === 'z-index' && value !== 'auto' && !usesTokens('layer', value)) emit('layer')
      }
      // A one-sided inset rule is a permitted underline or writing margin.
      const ring = prop === 'box-shadow' && !/^inset (?:0 -?[1-9]|-?[1-9][\d.]*px 0)/.test(value)
        && !/^var\(--(?:sheen|raise-[\w-]+|slip-underline)\)(?:, var\(--raise-1\))?$/.test(value)
      if (!forced && !reset.test(value) && /:focus\b/.test(context.replace(/:not\([^)]*\)/g, ''))
        && (/^(?:outline|outline-style|outline-width)$/.test(prop) || ring)) emit('focus')
      if (dotSelector(context) && /^(?:background(?:-color)?|fill|color)$/.test(prop) && !/^(?:none|transparent|inherit)$/.test(value)) emit('dot')
      if (/\.[\w-]*card\s+(?:>\s*)?\.[\w-]*card(?![\w-])/i.test(context) && /^(?:border|box-shadow)$/.test(prop) && !reset.test(value)) emit('cards')
    })
    for (const [selector, group] of groups) {
      const get = prop => group.get(prop)?.value.toLowerCase()
      const paint = group.get('background-color') ?? group.get('background')
      if (paint && !dotSelector(selector) && /status|presence|online|offline|indicator/i.test(selector)
        && /^(?:50%|999(?:9)?px|var\(--[\w-]*(?:round|full|circle)\))$/.test(get('border-radius'))
        && !/^(?:none|transparent|inherit)$/.test(paint.value)) paint.emit('dot')
      const overflow = group.get('overflow-block') ?? group.get('overflow-y') ?? group.get('overflow')
      if (/^(inline-)?grid$/.test(get('display')) && (get('max-block-size') || get('max-height'))
        && /(?:^|\s)(auto|scroll)$/i.test(overflow?.value)) overflow.emit('scroll')
    }
  }

  function visit(fragment, inCard = false) {
    let annotation
    for (const node of fragment.nodes) {
      if (node.type === 'Comment') { annotation = node.data; continue }
      if (node.type === 'Text' && !node.data.trim()) continue
      let nested = inCard
      if (node.attributes) {
        const attrs = attributes(node)
        const classes = [attrs.class, ...node.attributes.filter(a => a.type === 'ClassDirective').map(a => a.name)].filter(Boolean).join(' ')
        const tag = node.name
        const opening = source.slice(node.start, node.attributes.at(-1)?.end ?? node.start + tag.length + 1)
        const emit = rule => report(rule, node.start, opening, annotation)
        if (tag === 'select') emit('select')
        if (file.startsWith('src/') && (
          !file.startsWith('src/lib/ui/') && ['button', 'input', 'textarea'].includes(tag)
          || tag === 'dialog' && file !== 'src/lib/components/Modal.svelte'
        )) emit('control')
        if (/(?:^|[\s_-])(?:segmented(?:-control)?|segments|seg-control)(?:$|[\s_-])/i.test(classes)
          || attrs.role === 'radiogroup' && /role=["']radio["']/.test(source.slice(node.start, node.end))) emit('segments')
        if (card.test(classes) || tag === 'Card') {
          if (inCard) emit('cards')
          nested = true
        }
        const emptyDot = plainDot.test(classes) && !node.fragment?.nodes.some(n => n.type !== 'Text' || n.data.trim())
        if (emptyDot || statusDot.test(classes) || /^(?:StatusDot|PresenceDot)$/.test(tag)
          || node.fragment?.nodes.some(n => n.type === 'Text' && /[🟢🔴🟡🟠🔵🟣]/u.test(n.data))) emit('dot')
        if ((['button', 'Button', 'IconButton', 'ListRow'].includes(tag) || attrs.role === 'button') && !attrs['aria-label']?.trim()
          && !attrs['aria-labelledby']?.trim() && !(tag === 'IconButton' && attrs.label?.trim())
          && !node.attributes.some(attr => attr.type === 'SpreadAttribute') && !node.fragment?.nodes.some(hasText)) emit('label')
        const inline = []
        for (const attr of node.attributes) {
          if (attr.type === 'StyleDirective') inline.push(...inlineValues(attr).map(value => attr.name + ':' + value))
          if (attr.type === 'Attribute' && attr.name === 'style') {
            inline.push(...inlineValues(attr).filter(value => value.includes(':')))
          }
          if (['fill', 'stroke', 'color'].includes(attr.name) && hasColor(attr.name, attrs[attr.name] ?? '')) emit('color')
        }
        if (inline.length) styles(inline.join(';'), node.start, tag + '.' + classes, annotation)
      }
      for (const child of fragments(node)) visit(child, nested)
      annotation = undefined
    }
  }

  if (file.endsWith('.kt')) {
    const path = file.startsWith(native + '/') ? file.slice(native.length + 1) : file
    if (!path.startsWith('ui/') && !['StudioUi.kt', 'EdzetUi.kt', 'Palette.kt', 'StudioType.kt'].includes(path)) {
      const widgets = /\b(?:Button|ImageButton|EditText|Switch|SwitchCompat|CheckBox|RadioButton|Spinner|AlertDialog(?:\s*\.\s*Builder)?|MaterialAlertDialogBuilder)\s*\(/g
      const masked = stripComments(source, true)
      for (const match of masked.matchAll(widgets)) {
        const start = source.lastIndexOf('\n', match.index) + 1
        const previous = source.slice(source.lastIndexOf('\n', start - 2) + 1, start).trim()
        const end = source.indexOf('\n', match.index + match[0].length)
        report('android-control', match.index, source.slice(start, end < 0 ? undefined : end),
          previous.startsWith('//') ? previous.slice(2) : undefined)
      }
    }
    // Keep diagnostic offsets and single-line suppression comments from the original.
    let offset = 0
    let previous
    for (const code of stripComments(source).split('\n')) {
      const annotation = previous?.trim().replace(/^\/\/\s*/, '')
      if (/\btextSize\s*=\s*\d|\bsetTextSize\(\s*(?:[\w.]+,\s*)?\d/.test(code)) report('type', offset, code, annotation)
      if (/\b0x[\da-f_]{8,}u?l?\b|Color\.(?:rgb|argb)\(|Color\.parseColor\(\s*"#/i.test(code)) report('color', offset, code, annotation)
      previous = source.slice(offset, offset + code.length)
      offset += code.length + 1
    }
  } else if (file.endsWith('.svelte')) {
    const ast = parse(source, { modern: true, filename: file })
    if (ast.css) styles(ast.css.content.styles, ast.css.content.start)
    visit(ast.fragment)
  } else styles(source, 0)
  return findings
}

// A multiset per path. Moving a line preserves its identity. Changing a value,
// selector or tag, or adding a second copy, needs a fresh review.
export function compare(findings, baseline) {
  const remaining = new Map()
  for (const [file, keys] of Object.entries(baseline)) {
    for (const key of keys) {
      const id = file + '/' + key
      remaining.set(id, (remaining.get(id) ?? 0) + 1)
    }
  }
  const added = findings.filter(({ file, key }) => {
    const id = file + '/' + key
    if (!remaining.get(id)) return true
    remaining.set(id, remaining.get(id) - 1)
    return false
  })
  return { added, stale: [...remaining.values()].reduce((a, b) => a + b, 0) }
}

export function sourceFiles() {
  const under = dir => readdirSync(resolve(root, dir), { recursive: true })
    .map(name => dir + '/' + name.split(sep).join('/'))
  return [...under('src').filter(file => /\.(css|svelte)$/.test(file)),
    ...under(native).filter(file => file.endsWith('.kt')
      && file !== native + '/EdzetUi.kt' && file !== native + '/Palette.kt'),
  ].sort()
}

function changed(base) {
  const git = args => execFileSync('git', args, { cwd: resolve(root, '..'), encoding: 'utf8' }).split('\0')
  const paths = ['--', 'frontend/src', native.slice(3)]
  const files = [...git(['diff', '--name-only', '-z', '--end-of-options', base, ...paths]),
    ...git(['ls-files', '--others', '--exclude-standard', '-z', ...paths])]
  return new Set(files.map(file => file.startsWith('frontend/') ? file.slice(9) : '../' + file))
}

async function main() {
  const { values: { strict, diff, base, prune }, positionals } = parseArgs({ allowPositionals: true, options: {
    strict: { type: 'boolean' }, diff: { type: 'boolean' }, base: { type: 'string' }, prune: { type: 'boolean' },
  } })
  if (prune && (diff || strict || positionals.length) || base && !diff || diff && positionals.length) {
    throw new Error('Use --prune alone, --diff [--base REF] [--strict], or [--strict] [paths...]')
  }
  // Explicit paths isolate parallel migrations from unrelated token or baseline changes.
  // Resolve to canonical source names so exclusions and fingerprints cannot be bypassed.
  let files = sourceFiles()
  if (positionals.length) {
    const sources = new Map(files.map(file => [resolve(root, file), file]))
    files = [...new Set(positionals.map(path => {
      const file = sources.get(resolve(path)) ?? sources.get(resolve(root, path))
      if (!file) throw new Error('Unknown UI source: ' + path)
      return file
    }))]
  } else {
    syncAndroid(false)
    // Standalone Android/UI lint fixtures have no Elyx project.
    if (existsSync(resolve(root, '../elyx.json'))) {
      const { syncElyx } = await import('./sync-elyx-ui.mjs')
      syncElyx(false)
    }
    if (diff) {
      const selected = changed(base ?? 'HEAD')
      files = files.filter(file => selected.has(file))
    }
  }
  const findings = files.flatMap(file => lintSource(file, readFileSync(resolve(root, file), 'utf8')))
  const baseline = strict ? {} : JSON.parse(readFileSync(baselinePath, 'utf8'))
  const scoped = positionals.length ? Object.fromEntries(files.map(file => [file, baseline[file] ?? []])) : baseline
  const { added, stale } = compare(findings, scoped)
  for (const { file, line, rule, evidence } of added) {
    console.error(`${file}:${line} [${rule}] ${messages[rule]} · ${evidence.slice(0, 140)}`)
  }
  if (added.length) process.exitCode = 1
  else if (prune) {
    const next = {}
    for (const { file, key } of findings) (next[file] ??= []).push(key)
    for (const keys of Object.values(next)) keys.sort()
    writeFileSync(baselinePath, JSON.stringify(next, null, 2) + '\n')
  } else if (!diff && stale) {
    console.error(`Remove ${stale} resolved UI findings with npm run lint:ui -- --prune`)
    process.exitCode = 1
  }
  console.log(`UI lint · ${files.length} files · ${added.length} new · ${findings.length - added.length} legacy`)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await main()
