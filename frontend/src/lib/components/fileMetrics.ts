import { parseBrowserDocument } from '../browser/trail'
import { readableText, wordsInText } from '../editor/stats'
import { countSlides } from '../presentations/count'

const number = new Intl.NumberFormat('en')

function amount(value: number, unit: string) {
  return number.format(value) + ' ' + unit + (value === 1 ? '' : 's')
}

/** Use the body already in the project list, without opening an editor or fetching a file. */
export function fileMetric(kind: string, body: string, livePages?: number) {
  if (kind === 'browser') return amount(livePages ?? parseBrowserDocument(body).nodes.length, 'page')
  if (kind === 'presentation') return amount(countSlides(body), 'slide')
  if (kind === 'spreadsheet') {
    // Each sheet starts with a heading. Cell values escape newlines, so
    // counting headings avoids building a second copy of the entire grid.
    return amount(Math.max(1, body.match(/^## /gm)?.length ?? 0), 'sheet')
  }
  return amount(wordsInText(readableText(body)), 'word')
}

// Sample visible text only. A direction setting alone doesn't identify a language.
export function fileLanguage(body: string, title: string) {
  const sample = readableText(body.slice(0, 4096).replace(/<!--[\s\S]*?(?:-->|$)|https?:\/\/\S+/g, ''))
  return dominantScript(sample) ?? dominantScript(title)
}

function dominantScript(text: string) {
  let thaana = 0, latin = 0, other = 0
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i)
    if (code < 0x80) {
      if ((code >= 0x41 && code <= 0x5a) || (code >= 0x61 && code <= 0x7a)) latin++
      continue
    }
    if (code >= 0x0780 && code <= 0x07bf) {
      if (code <= 0x07a5 || code === 0x07b1) thaana++
      continue
    }
    let ch = text[i]
    if (code >= 0xd800 && code <= 0xdbff && i + 1 < text.length) {
      const lo = text.charCodeAt(i + 1)
      if (lo >= 0xdc00 && lo <= 0xdfff) { ch = text.slice(i, i + 2); i++ }
    }
    if (!/\p{L}/u.test(ch)) continue
    if (/\p{Script=Latin}/u.test(ch)) latin++
    else other++
  }
  if (thaana > other && thaana >= latin) return 'dv'
  if (latin > other && latin > thaana) return 'en'
}
