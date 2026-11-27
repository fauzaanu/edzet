import type { TextSelection } from './selection'

const markers = {
  bold: '**',
  italic: '*',
  highlight: '==',
  strike: '~~',
  code: '`',
}

const prefixes = {
  heading1: '# ',
  heading2: '## ',
  heading3: '### ',
  bullets: '- ',
  numbers: '1. ',
  quote: '> ',
}

export type Format = keyof typeof markers | keyof typeof prefixes | 'link'

function isBlockFormat(format: Format): format is keyof typeof prefixes {
  return Object.hasOwn(prefixes, format)
}

interface Edit {
  start: number
  end: number
  text: string
  from: number
  to: number
}

export function formatSelection(value: string, { start, end, text }: TextSelection, format: Format): Edit {
  if (isBlockFormat(format)) {
    const prefix = prefixes[format]
    const lineStart = start === 0 ? 0 : value.lastIndexOf('\n', start - 1) + 1
    const nextLine = value.indexOf('\n', end > start && value[end - 1] === '\n' ? end - 1 : end)
    const lineEnd = nextLine === -1 ? value.length : nextLine
    const lines = value.slice(lineStart, lineEnd).split('\n')
    const pattern = format === 'numbers' ? /^\d+[.)] / : format === 'bullets' ? /^[-+*] / : null
    const hasPrefix = (line: string) => pattern?.test(line) ?? line.startsWith(prefix)
    const remove = lines.every(hasPrefix)
    const formatted = lines.map((line, index) => {
      if (remove) return pattern ? line.replace(pattern, '') : line.slice(prefix.length)
      if (format.startsWith('heading')) return prefix + line.replace(/^#{1,6}\s+/, '')
      if (hasPrefix(line)) return line
      return (format === 'numbers' ? (index + 1) + '. ' : prefix) + line
    }).join('\n')
    const from = start === end
      ? Math.max(0, Math.min(formatted.length, start - lineStart + formatted.length - (lineEnd - lineStart)))
      : 0
    return { start: lineStart, end: lineEnd, text: formatted, from, to: start === end ? from : formatted.length }
  }

  if (format === 'link') {
    const link = /^\[([^\]]*)\]\(([^\n)]*)\)$/.exec(text)
    if (link) return { start, end, text: link[1], from: 0, to: link[1].length }
    const destination = /^\]\(([^\n)]*)\)/.exec(value.slice(end))
    if (start > 0 && value[start - 1] === '[' && destination) {
      return { start: start - 1, end: end + destination[0].length, text, from: 0, to: text.length }
    }
    return { start, end, text: '[' + text + '](https://)', from: 1, to: 1 + text.length }
  }

  const marker = markers[format]
  const length = marker.length
  const character = marker[0]
  const exactWrap = (source: string) => source.startsWith(marker) && source.endsWith(marker)
    && source.length >= 2 * length && source[length] !== character && source.at(-length - 1) !== character
  if (exactWrap(text)) {
    const content = text.slice(length, -length)
    return { start, end, text: content, from: 0, to: content.length }
  }
  if (start >= length && value.slice(start - length, start) === marker
      && value.slice(end, end + length) === marker
      && value[start - length - 1] !== character && value[end + length] !== character) {
    return { start: start - length, end: end + length, text, from: 0, to: text.length }
  }

  // Keep edge whitespace outside emphasis delimiters so Markdown recognizes them.
  const trimmed = text.trim()
  const leading = trimmed ? text.length - text.trimStart().length : 0
  const trailing = trimmed ? text.length - text.trimEnd().length : 0
  if (text && !trimmed) return { start, end, text, from: 0, to: text.length }
  return { start: start + leading, end: end - trailing, text: marker + trimmed + marker,
    from: length, to: length + trimmed.length }
}
