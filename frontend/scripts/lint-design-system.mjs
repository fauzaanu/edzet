import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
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
  select: 'Use Select',
  dialog: 'Use Modal',
  segments: 'Use SegmentedControl',
  cards: 'Use one surface edge and a flat inner Section or ListRow',
  dot: 'Describe status with text or an icon',
  focus: 'Use a tint, text change or underline for focus',
  scroll: 'Move overflow and the height limit onto a ScrollArea outside the grid',
  label: 'Give the icon button an aria-label or aria-labelledby',
}
const normalize = text => text.trim().replace(/\s+/g, ' ')
const literalColor = /#(?:[\da-f]{3,4}|[\da-f]{6}|[\da-f]{8})\b|\b(?:rgba?|hsla?)\s*\(/i
const physical = /^(?:(?:margin-|padding-|scroll-margin-|scroll-padding-)?(?:left|right)|border-(?:left|right)(?:-.+)?|border-(?:top|bottom)-(?:left|right)-radius)$/
const reset = /^(?:none|inherit|initial|unset|revert|0(?:px)?)$/i
const token = /^var\(--[\w-]+\)$/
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

function valueOf(attr) {
  if (attr.value === true) return 'DYNAMIC'
  return [attr.value].flat().map(part => {
    if (part.type === 'Text') return part.data
    const expr = part.expression
    if (expr?.type === 'Literal') return String(expr.value ?? '')
    if (expr?.type === 'TemplateLiteral') return expr.quasis.map(q => q.value.cooked).join('DYNAMIC')
    return 'DYNAMIC'
  }).join('')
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
      let forced = false
      for (let p = decl.parent; p; p = p.parent) {
        if (p.type === 'rule') context = p.selector + ' ' + context
        if (p.type === 'atrule') {
          context = '@' + p.name + ' ' + p.params + ' ' + context
          if (p.name === 'media' && /forced-colors:\s*active/.test(p.params)) forced = true
        }
      }
      const prop = decl.prop.toLowerCase()
      const value = normalize(decl.value)
      const prev = decl.prev()
      const comment = prev?.type === 'comment' ? prev.text : annotation
      const at = inline ? offset : offset + decl.source.start.offset
      const emit = rule => report(rule, at, context + ' ' + prop + ': ' + value, comment)
      const declarations = groups.get(context) ?? new Map()
      declarations.set(prop, { value, emit })
      groups.set(context, declarations)
      if (isTokens && prop.startsWith('--') && ['.app', ':root'].includes(decl.parent.selector)) return
      if (literalColor.test(value.replace(/url\([^)]*\)/gi, ''))) emit('color')
      if (physical.test(prop) || /^(?:text-align|float|clear)$/.test(prop) && /^(left|right)$/.test(value)) emit('logical')
      if (!reset.test(value) && !token.test(value) && value !== 'DYNAMIC') {
        if (prop === 'font-size' || prop === 'font' && /[\d.](?:px|r?em|pt|%)/.test(value.split('/')[0])) emit('type')
        if (/^border(?:-[a-z]+-[a-z]+)?-radius$/.test(prop)) emit('radius')
        if (prop === 'box-shadow' && !/^var\(--[\w-]+\)(?:,\s*var\(--[\w-]+\))*$/.test(value)) emit('shadow')
        if (prop === 'z-index' && value !== 'auto') emit('layer')
      }
      // A one-sided inset rule is a permitted underline or writing margin.
      const ring = prop === 'box-shadow' && !/^inset (?:0 -?[1-9]|-?[1-9][\d.]*px 0)/.test(value)
        && !/^var\(--(?:sheen|raise-[\w-]+|slip-underline)\)(?:, var\(--raise-1\))?$/.test(value)
      if (!forced && !reset.test(value) && /:focus\b/.test(context.replace(/:not\([^)]*\)/g, ''))
        && (/^(?:outline|outline-style)$/.test(prop) || ring)) emit('focus')
      if (dotSelector(context) && /^(?:background(?:-color)?|fill|color)$/.test(prop) && !/^(?:none|transparent|inherit)$/.test(value)) emit('dot')
      if (/\.[\w-]*card\s+(?:>\s*)?\.[\w-]*card(?![\w-])/i.test(context) && /^(?:border|box-shadow)$/.test(prop) && !reset.test(value)) emit('cards')
    })
    for (const [selector, group] of groups) {
      const get = prop => group.get(prop)?.value.toLowerCase()
      const paint = group.get('background-color') ?? group.get('background')
      if (paint && !dotSelector(selector) && /status|presence|online|offline|indicator/i.test(selector)
        && /^(?:50%|999(?:9)?px|var\(--[\w-]*(?:round|full|circle)\))$/.test(get('border-radius'))
        && !/^(?:none|transparent|inherit)$/.test(paint.value)) paint.emit('dot')
      const overflow = group.get('overflow-y') ?? group.get('overflow')
      if (/^(inline-)?grid$/.test(get('display')) && (get('max-block-size') || get('max-height'))
        && /(?:^|\s)auto$/i.test(overflow?.value)) overflow.emit('scroll')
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
        if (tag === 'select' && file !== 'src/lib/ui/Select.svelte') emit('select')
        if (tag === 'dialog' && file !== 'src/lib/components/Modal.svelte') emit('dialog')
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
          && !node.fragment?.nodes.some(hasText)) emit('label')
        const inline = []
        for (const attr of node.attributes) {
          if (attr.type === 'StyleDirective') inline.push(attr.name + ':' + valueOf(attr))
          if (attr.type === 'Attribute' && attr.name === 'style') {
            const value = valueOf(attr)
            if (value.includes(':')) inline.push(value)
          }
          if (['fill', 'stroke', 'color'].includes(attr.name) && literalColor.test(attrs[attr.name])) emit('color')
        }
        if (inline.length) styles(inline.join(';'), node.start, tag + '.' + classes, annotation)
      }
      for (const child of fragments(node)) visit(child, nested)
      annotation = undefined
    }
  }

  if (file.endsWith('.kt')) {
    // Scan shared native view factories only. Preserve offsets for diagnostics.
    let offset = 0
    let previous
    for (const line of source.split('\n')) {
      const code = line.split('//')[0]
      const annotation = previous?.trim().replace(/^\/\/\s*/, '')
      if (/\btextSize\s*=\s*\d|\bsetTextSize\(\s*(?:[\w.]+,\s*)?\d/.test(code)) report('type', offset, code, annotation)
      if (/\b0x[\da-f]{8}\b|Color\.(?:rgb|argb)\(|Color\.parseColor\(\s*"#/i.test(code)) report('color', offset, code, annotation)
      offset += line.length + 1
      previous = line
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
    ...under(native + '/ui').filter(file => file.endsWith('.kt')),
    ...['StudioUi', 'StudioType', 'ComposerTools'].map(name => native + '/' + name + '.kt'),
  ].sort()
}

function changed(base) {
  const git = args => execFileSync('git', args, { cwd: resolve(root, '..'), encoding: 'utf8' }).split('\0')
  const paths = ['--', 'frontend/src', native.slice(3)]
  const files = [...git(['diff', '--name-only', '-z', '--end-of-options', base, ...paths]),
    ...git(['ls-files', '--others', '--exclude-standard', '-z', ...paths])]
  return new Set(files.map(file => file.startsWith('frontend/') ? file.slice(9) : '../' + file))
}

function main() {
  syncAndroid()
  const { values: { strict, diff, base, prune } } = parseArgs({ options: {
    strict: { type: 'boolean' }, diff: { type: 'boolean' }, base: { type: 'string' }, prune: { type: 'boolean' },
  } })
  if (prune && (diff || strict) || base && !diff) throw new Error('Use --prune alone or --diff [--base REF] [--strict]')
  const selected = diff ? changed(base ?? 'HEAD') : null
  const files = sourceFiles().filter(file => !selected || selected.has(file))
  const findings = files.flatMap(file => lintSource(file, readFileSync(resolve(root, file), 'utf8')))
  const baseline = strict ? {} : JSON.parse(readFileSync(baselinePath, 'utf8'))
  const { added, stale } = compare(findings, baseline)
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

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main()
