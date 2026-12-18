// Incremental block splitting and cache-safe rendering for streaming Markdown.
// Keeps completed paragraphs, headings, tables and fenced blocks stable so
// streaming replies only re-parse the trailing active block and never evict
// stable document blocks from the global renderMarkdown LRU cache.
import { markdownBlocks, renderMarkdownWithPlugins, type MarkdownDirection } from '../markdown'

export interface StreamingMarkdownSplit {
  /** Completed top-level blocks that will not change as more tokens arrive. */
  settled: string[]
  /** The trailing active block still receiving tokens. */
  active: string
}

const FENCE_OPEN = /^ {0,3}(`{3,}|~{3,})/
const LIST_ITEM = /^ {0,3}(?:[*+-]|\d{1,9}[.)])(?:[ \t]+|$)/
const LINK_DEF = /^ {0,3}\[[^\]]+\]:/

function isFenceClose(line: string, char: string, count: number): boolean {
  let i = 0
  while (i < line.length && i < 3 && line[i] === ' ') i++
  let run = 0
  while (i < line.length && line[i] === char) {
    run++
    i++
  }
  if (run < count) return false
  while (i < line.length) {
    if (line[i] !== ' ' && line[i] !== '\t' && line[i] !== '\r') return false
    i++
  }
  return true
}

/**
 * Splits a streaming Markdown string into completed top-level blocks and a
 * single trailing active block in O(N) time without breaking open code fences,
 * loose lists, indented continuations, or multi-paragraph blockquotes.
 */
export function splitStreamingMarkdown(text: string): StreamingMarkdownSplit {
  if (!text) return { settled: [], active: '' }
  const lines = text.split('\n')
  const settled: string[] = []
  let blockStart = 0
  let inFence = false
  let fenceChar = ''
  let fenceCount = 0
  let blockHasList = false
  let blockHasLinkDef = false

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (inFence) {
      if (isFenceClose(line, fenceChar, fenceCount)) {
        inFence = false
        fenceChar = ''
        fenceCount = 0
      }
      continue
    }

    const fenceMatch = FENCE_OPEN.exec(line)
    if (fenceMatch) {
      // Backtick fences cannot contain backticks in their info string.
      const marker = fenceMatch[1]
      const rest = line.slice(fenceMatch[0].length)
      if (marker[0] !== '`' || !rest.includes('`')) {
        inFence = true
        fenceChar = marker[0]
        fenceCount = marker.length
        continue
      }
    }

    if (LIST_ITEM.test(line)) blockHasList = true
    if (LINK_DEF.test(line)) blockHasLinkDef = true

    // Blank line outside a code fence is a candidate block boundary.
    if (line.trim() === '') {
      let next = i + 1
      while (next < lines.length && lines[next].trim() === '') next++
      if (next >= lines.length) {
        // Trailing blank lines stay attached to the active block.
        break
      }
      const nextLine = lines[next]
      const indented = nextLine.startsWith('  ') || nextLine.startsWith('\t')
      const quoteCont = nextLine.trimStart().startsWith('>')
      const listCont = blockHasList && LIST_ITEM.test(nextLine)
      // Keep reference link definitions attached to the rest of the document.
      if (!indented && !quoteCont && !listCont && !blockHasLinkDef) {
        const chunk = lines.slice(blockStart, i).join('\n').trim()
        if (chunk) settled.push(chunk)
        blockStart = next
        blockHasList = false
        i = next - 1
      }
    }
  }

  const active = lines.slice(blockStart).join('\n')
  return { settled, active }
}

/**
 * Renders one Markdown block through the standard plugin-aware renderer while
 * passing parsed `Token` objects so `renderMarkdown` uses its GC-collected
 * `WeakMap` instead of polluting the global `rendered` LRU cache.
 */
export function renderStreamingBlock(
  source: string,
  direction: MarkdownDirection,
  vaultMedia = false,
): string {
  if (!source.trim()) return ''
  const blocks = markdownBlocks(source)
  if (!blocks.length) return ''
  if (blocks.length === 1) {
    return renderMarkdownWithPlugins(blocks[0].raw, direction, vaultMedia, blocks[0].token)
  }
  let html = ''
  for (const block of blocks) {
    html += renderMarkdownWithPlugins(block.raw, direction, vaultMedia, block.token)
  }
  return html
}
