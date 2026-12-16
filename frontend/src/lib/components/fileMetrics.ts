import { parseBrowserDocument } from '../browser/trail'
import { readableText, wordsInText } from '../editor/stats'
import { countSlides } from '../presentations/deck'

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
