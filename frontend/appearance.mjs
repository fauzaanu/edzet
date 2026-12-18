// Derive the catalog and the CSS fallbacks from the same source. Keep the
// component's original declaration (including responsive rules) until edited.
import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, dirname, join, relative, sep } from 'node:path'
import { parse } from 'svelte/compiler'
import postcss from 'postcss'

const words = text => text.replace(/([a-z])([A-Z])/g, '$1 $2').replace(/[^a-zA-Z0-9]+/g, ' ').trim()
const slug = text => words(text).toLowerCase().replaceAll(' ', '-')
const title = text => words(text).replace(/^./, c => c.toUpperCase())
const areas = { ai: 'Chat', editor: 'Documents', components: 'Workspace', modals: 'Dialogs', spreadsheets: 'Sheets', presentations: 'Slides' }
// Elements without a dedicated CSS dimension can still be scaled as a
// unit. Only mark interface elements, leaving the document model alone.
const nonVisual = new Set(['script', 'style', 'title', 'meta', 'link', 'option', 'source', 'template', 'br', 'wbr', 'svelte:head'])
const geometry = /^(?:(?:min-|max-)?(?:width|height|block-size|inline-size)|(?:row-|column-)?gap|padding(?:-.+)?|margin(?:-.+)?|border-radius|flex-basis|letter-spacing|line-height|font(?:-size|-weight)?|--(?:fs|r|h)-.+)$/

export function instrument(source, file, tokens) {
  const css = file === 'app.css'
  const component = css ? 'Interface' : basename(file, '.svelte')
  const folder = dirname(file).split('/').at(-1)
  const group = css ? 'Interface' : (areas[folder] || (folder === '.' ? 'Workspace' : title(folder))) + ' · ' + title(component)
  const controls = []
  const counts = new Map()
  function control(target, property, defaultValue, unit) {
    const base = slug([component, target, property].join(' ')).slice(0, 148)
    const count = (counts.get(base) || 0) + 1
    counts.set(base, count)
    const id = count === 1 ? base : base + '-' + count
    const label = (title(target) || 'General') + ' · ' + title(property) + (count === 1 ? '' : ' ' + count)
    if (property === 'scale') {
      controls.push({ id, group, label, defaultValue, unit, min: 60, max: 200, step: 5 })
      return id
    }
    const font = property === 'font-size' || property.startsWith('--fs-')
    const relative = unit === 'em' || unit === 'rem' || property === 'line-height' && !unit
    const step = property === 'font-weight' ? 50 : relative ? 0.005 : font ? 0.5 : Number.isInteger(defaultValue) ? 1 : 0.1
    const min = property === 'font-weight' ? 100 : property === 'letter-spacing' ? -0.1 : font || property === 'icon-size' ? (relative ? 0.5 : 6) : 0
    const max = property === 'font-weight' ? 900 : relative ? 3 : font ? 48 : Math.max(32, Math.ceil(defaultValue * 2))
    controls.push({ id, group, label, defaultValue, unit, min: Math.min(min, defaultValue), max: Math.max(max, defaultValue), step })
    return id
  }

  const tree = css ? null : parse(source, { modern: true, filename: file })
  const edits = []
  const content = css ? { start: 0, end: source.length } : tree.css?.content
  if (content) {
    const root = postcss.parse(source.slice(content.start, content.end), { from: file })
    root.walkDecls(decl => {
      const { prop, parent } = decl
      if (parent.type !== 'rule' || !geometry.test(prop) || decl.value.includes('--appearance-')) return
      if (parent.selector.includes('.right-rail') && prop === 'inline-size') return
      const target = parent.selector.replace(/:global/g, '').replace(/\s+/g, ' ')
      const fields = postcss.list.space(decl.value)
      const axes = fields.length === 4 ? ['top', 'right', 'bottom', 'left']
        : fields.length === 3 ? ['top', 'horizontal', 'bottom'] : ['vertical', 'horizontal']
      // Only replace complete dimensions or known design tokens. Functions
      // like calc(), grid tracks and percentages retain their layout semantics.
      decl.value = decl.value.replace(/var\([^)]*\)|[\w-]+\([^)]*\)|(?:^|(?<=[\s/]))-?[\d.]+(?:px|rem|em)?(?=$|[\s/])/g, (raw, offset, value) => {
        const token = /^var\((--[\w-]+)/.exec(raw)?.[1]
        const dimension = /^(-?[\d.]+)(px|rem|em)?$/.exec(tokens.get(token) ?? raw)
        if (!dimension || !Number.isFinite(+dimension[1])) return raw
        const unit = dimension[2] || ''
        const property = prop === 'font' ? (value[offset - 1] === '/' ? 'line-height' : 'font-size') : prop
        if (!unit && !['font-weight', 'line-height'].includes(property)) return raw
        if (+dimension[1] < 0 && prop !== 'letter-spacing') return raw
        const axis = /^(padding|margin|gap)$/.test(prop) && fields.length > 1
          ? ' ' + axes[postcss.list.space(value.slice(0, offset)).length] : ''
        const id = control(target, property + (axis || ''), +dimension[1], unit)
        return 'var(--appearance-' + id + ', ' + raw + ')'
      })
    })
    edits.push([content.start, content.end, root.toString()])
  }

  // Keep numeric props numeric for icons which also perform size arithmetic.
  let usesIcons = false
  function walk(node, context = '', svg = false) {
    if (!node || typeof node !== 'object') return
    if (node.attributes) {
      const attr = name => {
        const value = node.attributes.find(a => a.name === name)?.value
        return Array.isArray(value) ? value[0] : value
      }
      const text = node.fragment?.nodes.find(n => n.type === 'Text' && n.data.trim())?.data.trim()
      const name = attr('aria-label')?.data || attr('title')?.data || attr('id')?.data || attr('class')?.data
      context = name || context
      if (node.type === 'RegularElement' && !svg && !nonVisual.has(node.name)) {
        const target = [context, node.name, text?.slice(0, 36)].filter(Boolean).join(' ')
        const id = control(target, 'scale', 100, '%')
        const at = node.start + node.name.length + 1
        edits.push([at, at, ' data-edzet-scale="' + id + '"'])
        svg = node.name === 'svg'
      }
      const size = attr('size')?.expression
      if (node.type === 'Component' && size && (typeof size.value === 'number' ||
          size.type === 'ConditionalExpression' && typeof size.alternate.value === 'number')) {
        usesIcons = true
        const id = control(context + ' ' + node.name, 'icon-size', size.value ?? size.alternate.value, 'px')
        edits.push([size.start, size.end, "__edzetSize('" + id + "', " + source.slice(size.start, size.end) + ")"])
      }
    }
    for (const [key, child] of Object.entries(node)) {
      if (!['attributes', 'expression', 'metadata', 'loc'].includes(key)) walk(child, context, svg)
    }
  }
  if (tree) {
    walk(tree.fragment)
    if (usesIcons) {
      const start = tree.instance?.content.start ?? 0
      const statement = "import { iconSize as __edzetSize } from '/src/lib/appearance/index.svelte.ts';\n"
      edits.push([start, start, tree.instance ? statement : '<script>' + statement + '</script>'])
    }
  }
  for (const [start, end, replacement] of edits.sort((a,b) => b[0] - a[0])) {
    source = source.slice(0, start) + replacement + source.slice(end)
  }
  return { code: source, controls }
}

export function appearancePlugin(src) {
  const catalogPath = join(src, 'lib/appearance/generated.ts')
  const files = new Map()
  let tokens = new Map()
  const skipped = /\/(AudienceView|SlideCanvas|SlideView|BlockView|RichStyle)\.svelte$/

  function readTokens() {
    const css = readFileSync(join(src, 'app.css'), 'utf8')
    return new Map([...css.matchAll(/(--[\w-]+): ([\d.]+px);/g)].map(m => [m[1], m[2]]))
  }

  function sameTokens(a, b) {
    if (a.size !== b.size) return false
    for (const [k, v] of a) if (b.get(k) !== v) return false
    return true
  }

  function scanFile(file) {
    if (file !== 'app.css' && !file.endsWith('.svelte')) return false
    if (skipped.test(file)) return false
    const full = join(src, file)
    if (!existsSync(full)) return files.delete(file)
    files.set(file, instrument(readFileSync(full, 'utf8'), file, tokens))
    return true
  }

  function scan() {
    files.clear()
    tokens = readTokens()
    for (const path of readdirSync(src, { recursive: true }).sort()) {
      scanFile(path.split(sep).join('/'))
    }
  }
  return {
    name: 'edzet-appearance', enforce: 'pre',
    buildStart: scan,
    load(id) {
      if (id.split(sep).join('/') !== catalogPath.split(sep).join('/')) return
      const controls = [...files.values()].flatMap(f => f.controls)
      if (new Set(controls.map(c => c.id)).size !== controls.length) throw Error('Duplicate appearance control')
      return 'export default ' + JSON.stringify(controls)
    },
    transform(_, id) {
      const file = files.get(relative(src, id).split(sep).join('/'))
      if (file) return { code: file.code, map: null }
    },
    handleHotUpdate({ file, server, modules }) {
      if (!file.startsWith(src) || !/\.(svelte|css)$/.test(file)) return
      const rel = relative(src, file).split(sep).join('/')
      if (rel === 'app.css') {
        const nextTokens = readTokens()
        if (!sameTokens(tokens, nextTokens)) scan()
        else scanFile(rel)
      } else if (!scanFile(rel)) {
        return
      }
      const catalog = server.moduleGraph.getModuleById(catalogPath)
      if (catalog) return [...modules, catalog]
    },
  }
}
