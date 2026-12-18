// Document statistics shared by the status strip and the bundled Reading Stats
// plugin (internal/plugins/bundled/reading-stats/index.js). Both count the text
// a reader sees, so every surface shows the same number. tests/stats.test.mjs
// keeps the two implementations in lockstep.

export const WORDS_PER_MINUTE = 200

export type DocumentStats = {
  words: number
  characters: number
  charactersNoSpaces: number
  paragraphs: number
  sentences: number
  readingMinutes: number
}

export type StatusStats = {
  words: number
  characters: number
  readingMinutes: number
}

const wordStartNonAscii = /[\p{L}\p{N}]/u
const wordContNonAscii = /[\p{L}\p{N}\p{M}]/u

function isSpaceCode(c: number): boolean {
  if (c <= 0x20) return c === 0x20 || (c >= 0x09 && c <= 0x0d)
  if (c < 0x00a0) return false
  return c === 0x00a0 || c === 0x1680 || (c >= 0x2000 && c <= 0x200a)
    || c === 0x2028 || c === 0x2029 || c === 0x202f || c === 0x205f
    || c === 0x3000 || c === 0xfeff
}

function scanText(text: string): { words: number; characters: number; charactersNoSpaces: number } {
  let words = 0
  let characters = 0
  let charactersNoSpaces = 0
  let inWord = false
  const len = text.length
  for (let i = 0; i < len; i++) {
    let cp = text.charCodeAt(i)
    if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < len) {
      const lo = text.charCodeAt(i + 1)
      if (lo >= 0xdc00 && lo <= 0xdfff) {
        cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00)
        i++
      }
    }
    if (cp !== 0x0a) characters++
    if (!isSpaceCode(cp)) charactersNoSpaces++

    if (cp < 0x80) {
      const alnum = (cp >= 0x30 && cp <= 0x39) || (cp >= 0x41 && cp <= 0x5a) || (cp >= 0x61 && cp <= 0x7a)
      if (!inWord) {
        if (alnum) { words++; inWord = true }
      } else if (!alnum && cp !== 0x27 && cp !== 0x2d) {
        inWord = false
      }
    } else if (cp >= 0x0780 && cp <= 0x07bf) {
      if (!inWord) {
        if (cp <= 0x07a5 || cp === 0x07b1) { words++; inWord = true }
      } else if (cp > 0x07b1) {
        inWord = false
      }
    } else if (cp === 0x2019) {
      // Right single quotation mark continues a word but does not start one.
    } else {
      const ch = String.fromCodePoint(cp)
      if (!inWord) {
        if (wordStartNonAscii.test(ch)) { words++; inWord = true }
      } else if (!wordContNonAscii.test(ch)) {
        inWord = false
      }
    }
  }
  return { words, characters, charactersNoSpaces }
}

/** Reduces Markdown to the text a reader sees. */
export function readableText(markdown: string): string {
  let text = markdown
  if (text.includes('\r')) text = text.replace(/\r\n?/g, '\n')
  if (text.includes('```') || text.includes('~~~')) text = text.replace(/^ {0,3}(```|~~~)[^\n]*$/gm, '')
  if (text.includes('](')) {
    text = text.replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
  }
  text = text.replace(/^ {0,3}(#{1,6}|>+|[-+*]|\d+[.)])[ \t]+/gm, '')
  if (/[*_~`=]/.test(text)) text = text.replace(/[*_~`=]+/g, '')
  return text
}

export function wordsInText(text: string): number {
  return scanText(text).words
}

/** Fast status-bar metrics (words, characters, readingMinutes) in a single zero-spread pass. */
export function measureStatus(markdown: unknown): StatusStats {
  const raw = typeof markdown === 'string' ? markdown : ''
  if (!raw) return { words: 0, characters: 0, readingMinutes: 0 }
  const { words, characters } = scanText(readableText(raw))
  return {
    words,
    characters,
    readingMinutes: words ? Math.max(1, Math.ceil(words / WORDS_PER_MINUTE)) : 0,
  }
}

/** Counts what is in a Markdown body. Thaana marks stay part of their word. */
export function measureDocument(markdown: unknown): DocumentStats {
  const raw = typeof markdown === 'string' ? markdown : ''
  if (!raw) {
    return { words: 0, characters: 0, charactersNoSpaces: 0, paragraphs: 0, sentences: 0, readingMinutes: 0 }
  }
  const text = readableText(raw)
  const { words, characters, charactersNoSpaces } = scanText(text)
  const sentences = (text.match(/[^.!?؟\n]+(?:[.!?؟]+|$)/gm) ?? []).filter(part => /[\p{L}\p{N}]/u.test(part)).length
  return {
    words,
    characters,
    charactersNoSpaces,
    paragraphs: text.split(/\n\s*\n/).filter(block => block.trim()).length,
    sentences,
    readingMinutes: words ? Math.max(1, Math.ceil(words / WORDS_PER_MINUTE)) : 0,
  }
}
