// Markdown to sentences for Read Aloud. Every sentence keeps its place in the
// Markdown source (UTF-16 offsets, as the editor counts), so the sentence
// being read can be highlighted on the page. Pure: no page, no plugin API.

const THAANA = /[ހ-޿]/
const READABLE = /[\p{Script=Latin}\p{Nd}]/u
/** Letters and marks of other scripts, and emoji: Kokoro v1.0 cannot say them. */
const UNSPEAKABLE = /(?:(?!\p{Script=Latin})[\p{L}\p{M}]|\p{Extended_Pictographic}|[​-‏‪-‮⁦-⁩️])+/gu
const ENTITIES = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'", nbsp: ' ', '#39': "'", ndash: '–', mdash: '—', hellip: '…' }
const ABBREVIATIONS = new Set(['mr', 'mrs', 'ms', 'dr', 'prof', 'sr', 'jr', 'st', 'vs', 'etc', 'e.g', 'i.e', 'no', 'fig', 'inc', 'ltd', 'co', 'approx'])
/** Longest stretch handed to the model at once. Longer sentences are cut at a clause or a space. */
export const MAX_SENTENCE = 280

export const hasThaana = text => THAANA.test(text)
/** Whether there is anything Kokoro can read: a Latin letter or a digit. */
export const isReadable = text => READABLE.test(text)
/** The text as it is spoken: other scripts and emoji left out, spaces tidied. */
export const spokenText = text => text.replace(UNSPEAKABLE, ' ').replace(/\s+/g, ' ').replace(/ ([,.;:!?])/g, '$1').trim()

const wordChar = char => !!char && /[\p{L}\p{N}]/u.test(char)

/**
 * Markdown with its syntax taken out. `text[i]` came from `map[i]` in the
 * source, and a "\n" in the text ends a block (a paragraph, heading, list
 * item or table cell). Only source inside [from, to) is kept, which is how a
 * selection is read.
 */
export function plainText(source, { from = 0, to = source.length } = {}) {
  const out = []
  const map = []
  const emit = (char, at) => {
    if (at < from || at >= to) return
    // One space is enough, and none at the start of a block.
    if (char === ' ' && (!out.length || out[out.length - 1] === ' ' || out[out.length - 1] === '\n')) return
    out.push(char)
    map.push(at)
  }
  const breakBlock = at => {
    while (out.length && out[out.length - 1] === ' ') { out.pop(); map.pop() }
    if (out.length && out[out.length - 1] !== '\n') { out.push('\n'); map.push(at) }
  }

  /** The inline content of source[start, end). */
  const inline = (start, end) => {
    let i = start
    while (i < end) {
      const char = source[i]
      const rest = () => source.slice(i, end)
      if (char === '\\' && i + 1 < end && /[!-/:-@[-`{-~]/.test(source[i + 1])) {
        emit(source[i + 1], i + 1)
        i += 2
      } else if (char === '`') {
        // Inline code: the ticks go, the words stay.
        const ticks = /^`+/.exec(rest())[0].length
        const close = source.indexOf('`'.repeat(ticks), i + ticks)
        if (close === -1 || close >= end) { i += ticks; continue }
        for (let j = i + ticks; j < close; j++) emit(source[j] === '_' ? ' ' : source[j], j)
        i = close + ticks
      } else if (char === '<') {
        const tag = /^<!--[\s\S]*?-->|^<(?:https?:\/\/|mailto:)[^>\s]*>|^<\/?[A-Za-z][^>]*>/.exec(rest())
        if (tag) i += tag[0].length
        else { emit(char, i); i++ }
      } else if (char === '!' && source[i + 1] === '[') {
        const link = bracket(i + 1, end)
        if (link) { inline(link.textStart, link.textEnd); i = link.after } else i++
      } else if (char === '[') {
        const wiki = /^\[\[([^\]|\n]+?)(?:\|([^\]\n]+))?\]\]/.exec(rest())
        const footnote = /^\[\^[^\]\s]+\]/.exec(rest())
        const link = bracket(i, end)
        if (wiki) {
          const alias = wiki[2] ?? wiki[1].split('#')[0]
          const at = i + wiki[0].indexOf(alias, 2)
          for (let j = 0; j < alias.length; j++) emit(alias[j], at + j)
          i += wiki[0].length
        } else if (footnote) i += footnote[0].length
        else if (link) { inline(link.textStart, link.textEnd); i = link.after }
        else { emit(char, i); i++ }
      } else if (char === 'h' && /^https?:\/\/\S/.test(rest()) && !wordChar(source[i - 1])) {
        // A bare address is skipped; the punctuation that ends the sentence after it stays.
        i += /^https?:\/\/\S+/.exec(rest())[0].replace(/[.,;:!?)\]'"]+$/, '').length
      } else if (char === '&') {
        const entity = /^&(#39|[a-z]+);/.exec(rest())
        if (entity && ENTITIES[entity[1]]) { emit(ENTITIES[entity[1]], i); i += entity[0].length } else { emit(char, i); i++ }
      } else if (char === '*' || (char === '~' && source[i + 1] === '~') || (char === '=' && source[i + 1] === '=')) {
        i += char === '*' ? 1 : 2
      } else if (char === '~' && source[i - 1] === '~') {
        i++
      } else if (char === '_') {
        // Emphasis at a word edge goes; inside a word it reads as a space.
        if (wordChar(source[i - 1]) && wordChar(source[i + 1])) emit(' ', i)
        i++
      } else if (char === '\t' || char === ' ') {
        emit(' ', i)
        i++
      } else {
        emit(char, i)
        i++
      }
    }
  }

  /** A `[text](target)` or `[text][ref]` starting at the bracket, or null. */
  const bracket = (open, end) => {
    let depth = 0
    let close = -1
    for (let j = open; j < end; j++) {
      if (source[j] === '\\') { j++; continue }
      if (source[j] === '[') depth++
      else if (source[j] === ']' && --depth === 0) { close = j; break }
    }
    if (close === -1) return null
    const target = /^\((?:[^()\n]|\([^()\n]*\))*\)|^\[[^\]\n]*\]/.exec(source.slice(close + 1, end))
    if (!target) return null
    return { textStart: open + 1, textEnd: close, after: close + 1 + target[0].length }
  }

  let position = 0
  let fence = null
  let comment = false
  let inList = false
  let previousBlank = true
  let indentedCode = false
  const lines = source.split('\n')
  // YAML front matter, only at the very top.
  let first = 0
  if (/^---\s*$/.test(lines[0])) {
    const close = lines.findIndex((line, index) => index > 0 && /^(?:---|\.\.\.)\s*$/.test(line))
    if (close > 0) {
      for (let k = 0; k <= close; k++) position += lines[k].length + 1
      first = close + 1
    }
  }
  for (let index = first; index < lines.length; index++) {
    const line = lines[index]
    const lineStart = position
    const lineEnd = lineStart + line.length
    position = lineEnd + 1

    if (fence) {
      if (new RegExp('^ {0,3}' + fence.char + '{' + fence.length + ',}\\s*$').test(line)) fence = null
      continue
    }
    if (comment) {
      const close = line.indexOf('-->')
      if (close === -1) continue
      comment = false
      inline(lineStart + close + 3, lineEnd)
      continue
    }
    const opening = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line)
    if (opening && !(opening[1][0] === '`' && opening[2].includes('`'))) {
      fence = { char: opening[1][0], length: opening[1].length }
      breakBlock(lineStart)
      previousBlank = true
      continue
    }
    if (!line.trim()) {
      breakBlock(lineStart)
      previousBlank = true
      indentedCode = false
      continue
    }
    // Indented code: four spaces after a blank line, outside a list.
    if (/^(?: {4}|\t)/.test(line) && !inList && (previousBlank || indentedCode)) {
      indentedCode = true
      continue
    }
    indentedCode = false
    // Rules, setext underlines, table rules and link definitions say nothing.
    if (/^ {0,3}(?:([-*_])(?: *\1){2,}|=+|-+) *$/.test(line) || /^\s*\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?\s*$/.test(line) ||
        /^ {0,3}\[[^\]]+\]:\s/.test(line)) {
      breakBlock(lineStart)
      previousBlank = true
      continue
    }
    let start = lineStart
    let ownBlock = false
    const skip = pattern => {
      const match = pattern.exec(source.slice(start, lineEnd))
      if (match) start += match[0].length
      return !!match
    }
    skip(/^\s+/)
    while (skip(/^>\s?/)) skip(/^\[![A-Za-z]+\][+-]?\s*/)
    const listItem = skip(/^(?:[-*+]|\d{1,9}[.)])\s+/)
    if (listItem) { skip(/^\[[ xX]\]\s+/); ownBlock = true }
    inList = listItem || (inList && !previousBlank) || (inList && /^\s/.test(line))
    let end = lineEnd
    if (skip(/^#{1,6}(?:\s+|$)/)) {
      ownBlock = true
      end -= /(?:\s+#+)?\s*$/.exec(source.slice(start, lineEnd))[0].length
    }
    const table = source[start] === '|'
    if (ownBlock || table) breakBlock(start)
    else if (!previousBlank) emit(' ', lineStart - 1 >= from ? lineStart - 1 : lineStart)
    previousBlank = false

    const opened = source.indexOf('<!--', start)
    if (opened !== -1 && opened < end && source.indexOf('-->', opened) >= end) {
      // A comment that runs on to later lines.
      inline(start, opened)
      comment = true
      continue
    }
    if (table) {
      let cell = start
      for (let j = start; j <= end; j++) {
        if (j === end || (source[j] === '|' && source[j - 1] !== '\\')) {
          inline(cell, j)
          breakBlock(j)
          cell = j + 1
        }
      }
    } else {
      inline(start, end)
    }
    if (ownBlock && !listItem) breakBlock(end)
  }
  return { text: out.join(''), map }
}

/** Where sentences end inside one block of plain text: indexes just past each end. */
function sentenceEnds(text) {
  const ends = []
  for (const match of text.matchAll(/[.!?…]+["'”’)\]]*(?=\s|$)/g)) {
    const end = match.index + match[0].length
    if (match[0][0] === '.' && match[0].length === 1) {
      const word = /[\p{L}.]+$/u.exec(text.slice(0, match.index))?.[0] ?? ''
      const next = /^\s+(\S)/.exec(text.slice(end))?.[1] ?? ''
      // "Dr. Ali", "J. K. Rowling", "e.g. this" and "etc. and so on" go on.
      if (ABBREVIATIONS.has(word.toLowerCase()) || /^\p{Lu}$/u.test(word) || /^\p{Ll}$/u.test(next)) continue
    }
    ends.push(end)
  }
  if (ends[ends.length - 1] !== text.length) ends.push(text.length)
  return ends
}

/** Cuts [start, end) of text into pieces of at most MAX_SENTENCE, at a clause or a space when there is one. */
function pieces(text, start, end) {
  const result = []
  while (end - start > MAX_SENTENCE) {
    const window = text.slice(start, start + MAX_SENTENCE)
    const clause = Math.max(window.lastIndexOf(', '), window.lastIndexOf('; '), window.lastIndexOf(': '), window.lastIndexOf(' — '), window.lastIndexOf(' – '))
    const space = window.lastIndexOf(' ')
    const cut = clause > MAX_SENTENCE / 3 ? clause + 1 : space > MAX_SENTENCE / 3 ? space : MAX_SENTENCE
    result.push([start, start + cut])
    start += cut
  }
  result.push([start, end])
  return result
}

/**
 * The sentences of a Markdown document, in reading order.
 * @param {string} markdown
 * @param {{ from?: number, to?: number }} [range] Read only this part of the source.
 * @returns {{ sentences: { text: string, start: number, end: number }[], skipped: number, thaana: boolean }}
 *   `start` and `end` are offsets in the Markdown; `skipped` counts sentences with nothing Kokoro can read.
 */
export function prepare(markdown, range) {
  const source = String(markdown ?? '')
  const { text, map } = plainText(source, range)
  const sentences = []
  let skipped = 0
  let blockStart = 0
  for (const block of text.split('\n')) {
    let from = 0
    for (const sentenceEnd of sentenceEnds(block)) {
      for (let [start, end] of pieces(block, from, sentenceEnd)) {
        while (start < end && /\s/.test(block[start])) start++
        while (end > start && /\s/.test(block[end - 1])) end--
        if (end <= start) continue
        const raw = block.slice(start, end)
        if (!isReadable(raw)) { if (/[\p{L}\p{N}]/u.test(raw)) skipped++; continue }
        const spoken = spokenText(raw)
        if (!isReadable(spoken)) { skipped++; continue }
        sentences.push({ text: spoken, start: map[blockStart + start], end: map[blockStart + end - 1] + 1 })
      }
      from = sentenceEnd
    }
    blockStart += block.length + 1
  }
  return { sentences, skipped, thaana: hasThaana(text) }
}

/**
 * Moves sentence offsets across one edit of the document (`before` became
 * `after`). A sentence the edit touched loses its place (start and end -1)
 * and is read without a highlight.
 */
export function shiftSentences(sentences, before, after) {
  if (before === after) return sentences
  const limit = Math.min(before.length, after.length)
  let start = 0
  while (start < limit && before.charCodeAt(start) === after.charCodeAt(start)) start++
  let oldEnd = before.length
  let newEnd = after.length
  while (oldEnd > start && newEnd > start && before.charCodeAt(oldEnd - 1) === after.charCodeAt(newEnd - 1)) { oldEnd--; newEnd-- }
  const delta = newEnd - oldEnd
  return sentences.map(sentence => {
    if (sentence.start < 0 || sentence.end <= start) return sentence
    if (sentence.start >= oldEnd) return { ...sentence, start: sentence.start + delta, end: sentence.end + delta }
    return { ...sentence, start: -1, end: -1 }
  })
}
