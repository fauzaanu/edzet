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

/** Reduces Markdown to the text a reader sees. */
export function readableText(markdown: string): string {
  return markdown
    .replace(/\r\n?/g, '\n')
    .replace(/^ {0,3}(```|~~~)[^\n]*$/gm, '')
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/^ {0,3}(#{1,6}|>+|[-+*]|\d+[.)])[ \t]+/gm, '')
    .replace(/[*_~`=]+/g, '')
}

export function wordsInText(text: string): number {
  return text.match(/[\p{L}\p{N}][\p{L}\p{N}\p{M}'’-]*/gu)?.length ?? 0
}

/** Counts what is in a Markdown body. Thaana marks stay part of their word. */
export function measureDocument(markdown: unknown): DocumentStats {
  const text = readableText(typeof markdown === 'string' ? markdown : '')
  const words = wordsInText(text)
  const sentences = (text.match(/[^.!?؟\n]+(?:[.!?؟]+|$)/gm) ?? []).filter(part => /[\p{L}\p{N}]/u.test(part)).length
  return {
    words,
    characters: [...text.replace(/\n/g, '')].length,
    charactersNoSpaces: [...text.replace(/\s/g, '')].length,
    paragraphs: text.split(/\n\s*\n/).filter(block => block.trim()).length,
    sentences,
    readingMinutes: words ? Math.max(1, Math.ceil(words / WORDS_PER_MINUTE)) : 0,
  }
}
