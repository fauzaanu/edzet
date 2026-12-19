/**
 * Pure rich-text Markdown auto-formatting and safe HTML rendering engine for
 * Edzet Canvas sticky notes (`note`) and text blocks (`text`).
 *
 * Non-destructive: stored `obj.text` is never mutated by auto-formatting.
 * Zero Svelte or DOM dependencies (Node-testable).
 */

import { renderMarkdown, type MarkdownDirection } from '../markdown'
import { localMarkdownMedia } from '../media'

export interface RenderCanvasRichOptions {
  kind: 'note' | 'text'
  dir?: MarkdownDirection
  mediaVersion?: number
}

export interface LodTextSummary {
  title: string
  body: string
  hasImage: boolean
}

const FENCE_OPEN_RE = /^ {0,3}(`{3,}|~{3,})/
const UNICODE_BULLET_RE = /^([ \t]*)[•◦▪→][ \t]+/
const MARKDOWN_BLOCK_PREFIX_RE =
  /^(?:#{1,6}(?:[ \t]|$)|[-*+][ \t]|>[ \t]?|```|~~~|!\[|\d+\.[ \t]|\||(?:---+|===+|\*\*\*+|___+)[ \t]*$|\[)/
const BARE_URL_RE = /^(?:https?:\/\/|mailto:)/i
const SENTENCE_END_RE = /[.!?؟۔]$/
const KEY_VALUE_RE =
  /^([ \t]*(?:[-*+][ \t]+)?)([A-Za-z\u0780-\u07BF][A-Za-z0-9\u0780-\u07BF /-]{0,24}):([ \t]+\S.*)$/
const URL_SCHEME_KEY_RE = /^(?:https?|mailto|ftp|file|data|tel|ws|wss)$/i
const TASK_LINE_RE = /^([ \t]*(?:>[ \t]*)*(?:[-*+]|\d+\.)[ \t]+\[)([ xX])(\](?:[ \t]|$))/

function matchFenceClose(line: string, char: string, len: number): boolean {
  let i = 0
  while (i < line.length && i < 3 && line[i] === ' ') i++
  let run = 0
  while (i + run < line.length && line[i + run] === char) run++
  if (run < len) return false
  for (let j = i + run; j < line.length; j++) {
    if (line[j] !== ' ' && line[j] !== '\t') return false
  }
  return true
}

function isKeyValueLine(line: string): boolean {
  const m = KEY_VALUE_RE.exec(line)
  if (!m) return false
  const key = m[2].trim()
  if (!key || URL_SCHEME_KEY_RE.test(key)) return false
  if (m[3].trimStart().startsWith('//')) return false
  return true
}

function isAllCapsTitle(text: string): boolean {
  return !/[a-z]/.test(text) && /[A-Z]{2,}/.test(text)
}

/**
 * Non-destructive auto-formatting preprocessor for canvas notes and text blocks.
 * Never mutates stored text; skips fenced code blocks; elevates unformatted
 * plain text while letting explicit Markdown syntax work untouched.
 */
export function preprocessCanvasMarkdown(rawText: string, _kind: 'note' | 'text'): string {
  if (!rawText) return ''
  const normalized = rawText.replace(/\r\n?/g, '\n')
  const lines = normalized.split('\n')

  // First pass: normalize unicode bullets outside fenced code blocks and track fence membership.
  const inFence = new Array<boolean>(lines.length).fill(false)
  let fenceChar = ''
  let fenceLen = 0

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (fenceChar) {
      inFence[i] = true
      if (matchFenceClose(line, fenceChar, fenceLen)) {
        fenceChar = ''
        fenceLen = 0
      }
      continue
    }
    const open = FENCE_OPEN_RE.exec(line)
    if (open) {
      inFence[i] = true
      fenceChar = open[1][0]
      fenceLen = open[1].length
      continue
    }
    if (UNICODE_BULLET_RE.test(line)) {
      lines[i] = line.replace(UNICODE_BULLET_RE, '$1- ')
    }
  }

  // Second pass: Implicit Title Line elevation for line 0 when unformatted multi-line.
  let elevatedTitle = false
  if (lines.length >= 2 && !inFence[0]) {
    const first = lines[0].trim()
    if (
      first.length > 0 &&
      first.length <= 72 &&
      !MARKDOWN_BLOCK_PREFIX_RE.test(first) &&
      !BARE_URL_RE.test(first)
    ) {
      let nonEmptyAfter = 0
      let firstBodyLine = ''
      for (let i = 1; i < lines.length; i++) {
        const trimmed = lines[i].trim()
        if (trimmed) {
          if (!firstBodyLine) firstBodyLine = trimmed
          nonEmptyAfter++
        }
      }
      const followedByBlank = lines[1].trim() === ''
      const hasBody = nonEmptyAfter >= 1 && (followedByBlank || nonEmptyAfter >= 2)
      const looksLikeMetadataList = !followedByBlank && isKeyValueLine(lines[0]) && isKeyValueLine(firstBodyLine)
      const looksLikeTitle = isAllCapsTitle(first) || !SENTENCE_END_RE.test(first)

      if (hasBody && looksLikeTitle && !looksLikeMetadataList) {
        lines[0] = `### ${first}`
        elevatedTitle = true
      }
    }
  }

  // Third pass: compact `Key: Value` emphasis outside fenced code blocks.
  for (let i = 0; i < lines.length; i++) {
    if (inFence[i]) continue
    if (i === 0 && elevatedTitle) continue
    const line = lines[i]
    const trimmed = line.trimStart()
    if (
      !trimmed ||
      trimmed.startsWith('#') ||
      trimmed.startsWith('>') ||
      trimmed.startsWith('|') ||
      trimmed.startsWith('![') ||
      trimmed.startsWith('[') ||
      trimmed.startsWith('**') ||
      trimmed.startsWith('__') ||
      trimmed.startsWith('`')
    ) {
      continue
    }
    const m = KEY_VALUE_RE.exec(line)
    if (!m) continue
    const prefix = m[1]
    const key = m[2].trimEnd()
    const rest = m[3]
    if (!key || URL_SCHEME_KEY_RE.test(key)) continue
    if (rest.trimStart().startsWith('//')) continue
    // Avoid transforming markdown bold/italic or inline code inside keys
    if (/[*_`[\]]/.test(key)) continue
    lines[i] = `${prefix}**${key}:**${rest}`
  }

  return lines.join('\n')
}

const SKIP_PILL_TAGS = new Set(['code', 'pre', 'a', 'script', 'style', 'textarea'])
const LINE_START_TAGS = new Set([
  'p',
  'li',
  'blockquote',
  'br',
  'div',
  'td',
  'th',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
])

// Standalone or leading bracket pill on already-escaped HTML text segments.
// Excludes wikilinks `[[...]]`, footnote refs `[^...]`, empty `[]`, task boxes `[ ]`/`[x]`,
// and link/ref syntax `[text](...)` or `[text][...]`.
const LEADING_PILL_RE = /^([ \t]*)(\[(?!\[)(?!\^)(?!\s*\])(?![ xX]\])([^\[\]\n<>]{1,42})\])(?![(\[])/

function decorateMetadataPills(html: string): string {
  const tokenRe = /(<\/?([a-zA-Z][a-zA-Z0-9-]*)\b[^>]*\/?>)|([^<]+)/g
  let out = ''
  let skipDepth = 0
  let atLineStart = true
  let m: RegExpExecArray | null

  while ((m = tokenRe.exec(html)) !== null) {
    const tag = m[1]
    const tagName = m[2]?.toLowerCase()
    const text = m[3]

    if (tag) {
      const isClose = tag.startsWith('</')
      const isSelfClosing = tag.endsWith('/>') || tagName === 'br' || tagName === 'img' || tagName === 'hr' || tagName === 'input'
      if (tagName && SKIP_PILL_TAGS.has(tagName)) {
        if (isClose) {
          skipDepth = Math.max(0, skipDepth - 1)
        } else if (!isSelfClosing) {
          skipDepth++
        }
      }
      if (tagName && LINE_START_TAGS.has(tagName)) {
        atLineStart = !isClose || tagName === 'br'
      } else if (tagName === 'input') {
        // After a task checkbox input, allow a leading pill on that task line.
        atLineStart = true
      } else if (!isClose && tagName && (tagName === 'strong' || tagName === 'em' || tagName === 'code')) {
        atLineStart = false
      }
      out += tag
      continue
    }

    if (text !== undefined) {
      if (skipDepth > 0 || !text.includes('[')) {
        if (text.trim().length > 0) atLineStart = false
        out += text
        continue
      }

      // Process line by line within a text node
      const subLines = text.split('\n')
      for (let i = 0; i < subLines.length; i++) {
        if (i > 0) {
          out += '\n'
          atLineStart = true
        }
        let seg = subLines[i]
        if (!atLineStart) {
          out += seg
          continue
        }

        // Consume consecutive leading pills like `[Priority: High] [Q4]`
        let consumedAny = false
        while (seg.length > 0) {
          const pillMatch = LEADING_PILL_RE.exec(seg)
          if (!pillMatch) break
          const leadingSpace = pillMatch[1]
          const inner = pillMatch[3].trim()
          // Skip purely numeric citations like `[1]` or `[42]`
          if (!inner || /^\d+$/.test(inner)) break
          out += `${leadingSpace}<span class="canvas-meta-pill">${inner}</span>`
          seg = seg.slice(pillMatch[0].length)
          consumedAny = true
        }
        if (seg.trim().length > 0) {
          atLineStart = false
        } else if (!consumedAny && seg.length === 0) {
          // Remain atLineStart
        }
        out += seg
      }
    }
  }

  return out
}

function appendMediaVersion(html: string, mediaVersion: number): string {
  if (!mediaVersion || mediaVersion <= 0) return html
  return html.replace(
    /(\bsrc="\/edzet-media\/[^"?#]+)(?:\?([^"]*))?(")/g,
    (_whole, base: string, query: string | undefined, close: string) => {
      if (query) {
        return `${base}?${query}&amp;v=${mediaVersion}${close}`
      }
      return `${base}?v=${mediaVersion}${close}`
    },
  )
}

function decorateTaskCheckboxes(html: string): string {
  let taskIndex = 0
  return html.replace(/<input\b([^>]*\btype="checkbox"[^>]*)>/gi, (_whole, attrs: string) => {
    const cleaned = attrs.replace(/\s*\bdisabled(?:="[^"]*")?/gi, '')
    return `<input class="canvas-task-checkbox" data-task-index="${taskIndex++}"${cleaned}>`
  })
}

const EXPAND_ICON_SVG =
  '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/></svg>'

function decorateMediaFigures(html: string): string {
  return html.replace(
    /<figure class="markdown-media"><img src="([^"]+)" alt="([^"]*)"([^>]*)><\/figure>/g,
    (_whole, src: string, alt: string, rest: string) =>
      `<figure class="markdown-media"><img src="${src}" alt="${alt}"${rest} draggable="false"><button type="button" class="canvas-img-expand" data-expand-src="${src}" data-expand-alt="${alt}" aria-label="View full size image" title="View full size">${EXPAND_ICON_SVG}</button></figure>`,
  )
}

/**
 * Renders safe, auto-formatted rich HTML for a canvas sticky note or text block.
 * Reuses Edzet's core `renderMarkdown(..., dir, true)` so raw HTML is escaped,
 * links are restricted to `http(s)/mailto`, images resolve strictly through
 * vault-only `/edzet-media/`, and per-block BiDi direction (`dir="auto"`) works.
 */
export function renderCanvasRichHtml(rawText: string, opts: RenderCanvasRichOptions): string {
  if (!rawText) return ''
  const preprocessed = preprocessCanvasMarkdown(rawText, opts.kind)
  let html = renderMarkdown(preprocessed, opts.dir ?? 'auto', true)
  if (opts.mediaVersion && opts.mediaVersion > 0) {
    html = appendMediaVersion(html, opts.mediaVersion)
  }
  html = decorateTaskCheckboxes(html)
  html = decorateMetadataPills(html)
  html = decorateMediaFigures(html)
  return html
}

/**
 * Toggles the `taskIndex`-th GFM task checkbox (`- [ ]` <-> `- [x]`) in raw
 * Markdown text, strictly ignoring fenced code blocks.
 */
export function toggleMarkdownTask(rawText: string, taskIndex: number): string {
  if (!rawText || !Number.isInteger(taskIndex) || taskIndex < 0) return rawText
  const crlf = rawText.includes('\r\n')
  const lines = rawText.replace(/\r\n?/g, '\n').split('\n')

  let fenceChar = ''
  let fenceLen = 0
  let seen = 0

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (fenceChar) {
      if (matchFenceClose(line, fenceChar, fenceLen)) {
        fenceChar = ''
        fenceLen = 0
      }
      continue
    }
    const open = FENCE_OPEN_RE.exec(line)
    if (open) {
      fenceChar = open[1][0]
      fenceLen = open[1].length
      continue
    }
    const m = TASK_LINE_RE.exec(line)
    if (!m) continue
    if (seen === taskIndex) {
      const nextMark = m[2] === ' ' ? 'x' : ' '
      lines[i] = line.replace(TASK_LINE_RE, `$1${nextMark}$3`)
      return lines.join(crlf ? '\r\n' : '\n')
    }
    seen++
  }

  return rawText
}

const MARKDOWN_IMAGE_RE = /!\[[^\]]*\]\(\s*(?:<([^>\n]+)>|([^\s)\n]+))(?:\s+(?:"[^"\n]*"|'[^'\n]*'))?\s*\)/g

/**
 * Extracts unique safe vault-relative `assets/...` paths referenced via
 * Markdown image syntax `![alt](assets/...)`, skipping fenced code blocks.
 */
export function extractMarkdownAssetPaths(rawText: string): string[] {
  if (!rawText || !rawText.includes('![')) return []
  const lines = rawText.replace(/\r\n?/g, '\n').split('\n')
  const seen = new Set<string>()
  const out: string[] = []

  let fenceChar = ''
  let fenceLen = 0

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (fenceChar) {
      if (matchFenceClose(line, fenceChar, fenceLen)) {
        fenceChar = ''
        fenceLen = 0
      }
      continue
    }
    const open = FENCE_OPEN_RE.exec(line)
    if (open) {
      fenceChar = open[1][0]
      fenceLen = open[1].length
      continue
    }
    if (!line.includes('![')) continue

    MARKDOWN_IMAGE_RE.lastIndex = 0
    let m: RegExpExecArray | null
    while ((m = MARKDOWN_IMAGE_RE.exec(line)) !== null) {
      const rawTarget = (m[1] ?? m[2] ?? '').trim()
      if (!rawTarget) continue
      const media = localMarkdownMedia(rawTarget)
      if (!media || media.kind !== 'image') continue
      let decoded: string
      try {
        decoded = decodeURIComponent(rawTarget)
      } catch {
        continue
      }
      while (decoded.startsWith('./')) decoded = decoded.slice(2)
      if (!decoded.startsWith('assets/')) continue
      if (!seen.has(decoded)) {
        seen.add(decoded)
        out.push(decoded)
      }
    }
  }

  return out
}

export function hasMarkdownImage(rawText: string): boolean {
  return extractMarkdownAssetPaths(rawText).length > 0
}

/**
 * Produces crisp stripped title + body summary and image presence flag for
 * zoomed-out distant LOD Canvas2D rendering (`zoom < 0.35`).
 */
export function stripMarkdownForLod(rawText: string): LodTextSummary {
  if (!rawText) return { title: '', body: '', hasImage: false }
  const hasImage = hasMarkdownImage(rawText)
  const lines = rawText.replace(/\r\n?/g, '\n').split('\n')
  const cleanedLines: string[] = []
  let fenceChar = ''
  let fenceLen = 0

  for (const rawLine of lines) {
    if (fenceChar) {
      if (matchFenceClose(rawLine, fenceChar, fenceLen)) {
        fenceChar = ''
        fenceLen = 0
        continue
      }
      const trimmed = rawLine.trim()
      if (trimmed) cleanedLines.push(trimmed)
      continue
    }
    const open = FENCE_OPEN_RE.exec(rawLine)
    if (open) {
      fenceChar = open[1][0]
      fenceLen = open[1].length
      continue
    }
    let line = rawLine
      .replace(MARKDOWN_IMAGE_RE, '')
      .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
      .replace(/^\s*(?:#{1,6}\s+|>\s*|[-*+]\s+\[[ xX]\]\s+|[-*+•◦▪→]\s+|\d+\.\s+)/, '')
      .replace(/`([^`]+)`/g, '$1')
      .replace(/(\*\*|__|~~|==|\*|_)/g, '')
      .replace(/\s+/g, ' ')
      .trim()
    if (line && !/^[-*_]{3,}$/.test(line)) {
      cleanedLines.push(line)
    }
  }

  if (cleanedLines.length === 0) {
    return { title: '', body: '', hasImage }
  }
  const first = cleanedLines[0]
  if (cleanedLines.length === 1) {
    if (first.length <= 64) {
      return { title: first, body: '', hasImage }
    }
    return { title: '', body: first.slice(0, 220), hasImage }
  }
  return {
    title: first.slice(0, 80),
    body: cleanedLines.slice(1).join(' · ').slice(0, 240),
    hasImage,
  }
}
