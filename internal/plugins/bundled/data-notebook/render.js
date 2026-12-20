import { pythonHelp } from './notebook.js'

export function el(tag, className = '', text) {
  const node = document.createElement(tag)
  if (className) node.className = className
  if (text != null) node.textContent = String(text)
  return node
}

const namespace = 'http://www.w3.org/2000/svg'
const icons = {
  play: 'M6 4 19 12 6 20Z',
  up: 'M12 20V4m-7 7 7-7 7 7',
  down: 'M12 4v16m-7-7 7 7 7-7',
  copy: 'M9 9h11v12H9zM5 15H3V3h11v2',
  delete: 'M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7',
  schema: 'M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0',
  close: 'M6 6l12 12M6 18 18 6',
  import: 'M12 15V3M6 9l6-6 6 6M4 15v5h16v-5',
  refresh: 'M20 10a8 8 0 1 0-2 8M20 4v6h-6',
  plus: 'M12 5v14M5 12h14',
}

export function button(label, handler, icon, iconOnly = false) {
  const b = el('button', iconOnly ? 'nb-icon' : '')
  b.type = 'button'
  b.title = label
  b.setAttribute('aria-label', label)
  if (icon) {
    const svg = document.createElementNS(namespace, 'svg')
    svg.setAttribute('viewBox', '0 0 24 24')
    svg.setAttribute('aria-hidden', 'true')
    const path = document.createElementNS(namespace, 'path')
    path.setAttribute('d', icons[icon])
    svg.append(path)
    b.append(svg)
  }
  if (!iconOnly) b.append(el('span', '', label))
  b.onclick = handler
  return b
}

// A small, text-only Markdown dialect. Embedded HTML, URLs and images are
// literal text. Each paragraph gets independent direction for mixed scripts.
export function markdown(source) {
  const view = el('div', 'nb-markdown')
  view.dir = 'auto'
  view.dataset.selectable = ''
  let list, code
  for (const line of source.split(/\r?\n/)) {
    if (line.startsWith('```')) {
      list = null
      if (code) code = null
      else {
        code = el('pre')
        code.dir = 'ltr'
        view.append(code)
      }
      continue
    }
    if (code) { code.append(line + '\n'); continue }
    const [, prefix, rest] = /^(?:(#{1,6}|[-*]|>|\d+\.)\s+)?(.*)$/s.exec(line)
    const type = prefix?.endsWith('.') ? 'ol' : prefix === '-' || prefix === '*' ? 'ul' : ''
    if (!type) list = null
    else if (list?.localName !== type) {
      list = el(type)
      list.dir = 'auto'
      view.append(list)
    }
    if (!rest) continue
    const block = el(type ? 'li' : prefix === '>' ? 'blockquote' : prefix ? 'h' + prefix.length : 'p')
    block.dir = 'auto'
    for (const part of rest.split(/(\*\*[^*]+\*\*|`[^`]+`|\*[^*]+\*)/g)) {
      if (part.startsWith('**') && part.endsWith('**')) block.append(el('strong', '', part.slice(2, -2)))
      else if (part.length > 2 && part[0] === part.at(-1) && ['*', '`'].includes(part[0])) {
        block.append(el(part[0] === '*' ? 'em' : 'code', '', part.slice(1, -1)))
      } else block.append(part)
    }
    const parent = list || view
    parent.append(block)
  }
  return view
}

// Rebuild only simple chart primitives from inert XML. No imported nodes,
// styles, URLs, events, custom namespaces or animation attributes survive.
function chart(source) {
  if (typeof source !== 'string' || source.length > 128000 || /<!|<\?/.test(source)) return null
  const root = new DOMParser().parseFromString(source, 'image/svg+xml').documentElement
  const box = root.getAttribute('viewBox')?.trim().split(/[ ,]+/).map(Number)
  if (root.localName !== 'svg' || box?.length !== 4 || !box.every(Number.isFinite) ||
      box[2] <= 0 || box[3] <= 0 || root.children.length > 500) return null
  const svg = document.createElementNS(namespace, 'svg')
  svg.setAttribute('viewBox', box.join(' '))
  svg.setAttribute('role', 'img')
  svg.setAttribute('aria-label', 'Data chart')
  for (const input of root.children) {
    const tag = input.localName
    if (!['rect', 'text', 'line', 'circle'].includes(tag)) continue
    const node = document.createElementNS(namespace, tag)
    for (const name of ['x', 'y', 'width', 'height', 'rx', 'x1', 'y1', 'x2', 'y2', 'cx', 'cy', 'r']) {
      const v = input.getAttribute(name)
      if (v && Number.isFinite(Number(v))) node.setAttribute(name, String(Number(v)))
    }
    if (tag === 'text') {
      node.textContent = input.textContent
      const anchor = input.getAttribute('text-anchor')
      if (['middle', 'end'].includes(anchor)) node.setAttribute('text-anchor', anchor)
    }
    svg.append(node)
  }
  return svg.children.length ? svg : null
}

const numbers = new Intl.NumberFormat('en', { maximumFractionDigits: 4 })
const tableNumbers = new Intl.NumberFormat('en', { maximumSignificantDigits: 17 })
const display = v => typeof v === 'number' ? numbers.format(v) : v ?? '—'
const compare = new Intl.Collator(undefined, { numeric: true })

function dataTable({ rows, columns, truncated }) {
  const container = el('div', 'nb-table')
  const bar = el('div', 'nb-pager')
  const count = el('span')
  const scroll = el('div', 'nb-scroll')
  const table = el('table')
  const head = el('thead')
  const header = el('tr')
  const body = el('tbody')
  head.append(header)
  table.append(head, body)
  scroll.append(table)
  container.append(bar, scroll)
  const data = [...rows]
  const size = 50
  let offset = 0, sorted = -1, direction = 1
  const value = (row, i) => Array.isArray(row) ? row[i] : row?.[columns[i]]
  const numeric = columns.map((_, i) => {
    const sample = value(rows.find(row => value(row, i) != null && value(row, i) !== '—'), i)
    return typeof sample === 'number' || typeof sample === 'string' && /^[+-]?\d+(?:\.\d+)?%$/.test(sample)
  })
  const previous = button('Previous', () => { offset -= size; paint() })
  const next = button('Next', () => { offset += size; paint() })
  bar.append(count)
  if (rows.length > size) bar.append(previous, next)
  function paint() {
    count.textContent = (rows.length > size ? (offset + 1) + '–' + Math.min(offset + size, rows.length) + ' of ' : '') +
      rows.length + (truncated ? '+' : '') + (rows.length === 1 ? ' row' : ' rows')
    previous.disabled = offset === 0
    next.disabled = offset + size >= rows.length
    body.replaceChildren()
    for (const row of data.slice(offset, offset + size)) {
      const tr = el('tr')
      columns.forEach((_, i) => {
        const v = value(row, i)
        const formatted = typeof v === 'number' ? tableNumbers.format(v) : v
        const td = el('td', numeric[i] ? 'nb-number' : '', formatted ?? '—')
        td.dir = 'auto'
        tr.append(td)
      })
      body.append(tr)
    }
    scroll.scrollTop = 0
  }
  columns.forEach((name, i) => {
    const th = el('th', numeric[i] ? 'nb-number' : '')
    th.scope = 'col'
    const sort = button(String(name), () => {
      direction = sorted === i ? -direction : 1
      sorted = i
      for (const cell of header.children) cell.setAttribute('aria-sort', 'none')
      th.setAttribute('aria-sort', direction === 1 ? 'ascending' : 'descending')
      data.sort((a, b) => {
        const x = value(a, i), y = value(b, i)
        if (numeric[i]) {
          const left = Number.parseFloat(x), right = Number.parseFloat(y)
          if (Number.isNaN(left) || Number.isNaN(right)) return Number.isNaN(left) - Number.isNaN(right)
          return direction * (left - right)
        }
        return direction * compare.compare(x ?? '', y ?? '')
      })
      offset = 0
      paint()
    })
    sort.dir = 'auto'
    th.append(sort)
    header.append(th)
  })
  body.dataset.selectable = ''
  paint()
  return container
}

export function renderOutput(node, output) {
  node.replaceChildren()
  if (!output || output.kind === 'markdown') return
  if (output.error) {
    const setup = output.error === pythonHelp
    const alert = el('div', setup ? 'nb-setup' : 'nb-error')
    alert.setAttribute('role', 'status')
    alert.append(el('strong', '', setup ? 'Python not installed' : 'Could not run cell'), el('div', '', output.error))
    node.append(alert)
  }
  if (Array.isArray(output.kpis)) {
    const strip = el('div', 'nb-kpis')
    for (const metric of output.kpis) {
      if (!metric) continue
      const card = el('div')
      card.append(el('span', '', metric.label), el('strong', '', display(metric.value)))
      if (metric.note != null) card.append(el('small', '', display(metric.note)))
      strip.append(card)
    }
    node.append(strip)
  }
  if (output.svg) {
    const figure = el('div', 'nb-chart')
    figure.append(chart(output.svg) || el('span', '', 'Unsupported chart format.'))
    node.append(figure)
  }
  for (const text of [output.text, output.stdout]) {
    if (text) node.append(el('pre', '', text))
  }
  if (Array.isArray(output.table?.columns) && Array.isArray(output.table?.rows)) {
    node.append(dataTable(output.table))
  }
  if (output.json !== undefined) {
    const pre = el('pre', '', JSON.stringify(output.json, null, 2))
    if (node.children.length) {
      const details = el('details')
      details.append(el('summary', '', 'View JSON'), pre)
      node.append(details)
    } else node.append(pre)
  }
  node.dataset.selectable = ''
}
