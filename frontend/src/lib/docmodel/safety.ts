import { builtin } from './schema'
import { validName } from './values'

const schemePattern = /^[A-Za-z][A-Za-z0-9+.-]*:/
const datePattern = /^(\d{4})-(\d{2})-(\d{2})$/
const encoder = new TextEncoder()

export function utf8Length(s: string): number {
  return encoder.encode(s).length
}

/** Escapes text for HTML content and attribute values. */
export function escapeHTML(s: string): string {
  if (!/[&<>"']/.test(s)) return s
  return s.replace(/[&<>"']/g, (c) => (c === '&' ? '&amp;' : c === '<' ? '&lt;' : c === '>' ? '&gt;' : c === '"' ? '&quot;' : '&#39;'))
}

/** Whether a link target may be emitted: http, https, mailto, or an internal #id. */
export function safeHref(href: string): boolean {
  if (href.startsWith('#')) return validName(href.slice(1))
  const lower = href.trim().toLowerCase()
  return lower.startsWith('http://') || lower.startsWith('https://') || lower.startsWith('mailto:')
}

/** Accepts a relative vault path without traversal. */
export function safeImagePath(src: string): boolean {
  if (src === '' || utf8Length(src) > 1024 || src.startsWith('/') || /[\\\x00\n\r]/.test(src) || schemePattern.test(src)) return false
  return !src.split('/').includes('..')
}

/** Formats an ISO date (YYYY-MM-DD) for {date:...} fields. */
export function formatDate(iso: string, format: string): string {
  const m = datePattern.exec(iso)
  if (!m) return ''
  const month = parseInt(m[2]!, 10)
  const day = parseInt(m[3]!, 10)
  if (month < 1 || month > 12) return ''
  const months = builtin().months
  if (format === 'long') return `${day} ${months.en![month - 1]} ${m[1]}`
  if (format === 'dv') return `${day} ${months.dv![month - 1]} ${m[1]}`
  return iso
}
