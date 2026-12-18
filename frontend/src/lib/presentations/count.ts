// Lightweight standalone slide counter with zero dependencies on deck.ts,
// render.ts, or layout.ts so callers like fileMetrics.ts avoid pulling in
// the presentations bundle.

const deckPrefix = '<!-- edzet:deck '
const notesOpen = '<!-- notes'

function trimRightSpace(line: string): string {
  let end = line.length
  while (end > 0 && (line[end - 1] === ' ' || line[end - 1] === '\t')) end--
  return line.slice(0, end)
}

/** Counts slides without deserializing masters, media or elements. */
export function countSlides(body: string): number {
  let pos = 0
  const len = body.length
  if (body.startsWith(deckPrefix)) {
    const nl = body.indexOf('\n')
    if (nl < 0) return 0
    pos = nl + 1
  }
  let count = 0
  let hasContent = false
  let inNotes = false
  while (pos <= len) {
    let end = body.indexOf('\n', pos)
    if (end < 0) end = len
    let lineEnd = end
    if (lineEnd > pos && body[lineEnd - 1] === '\r') lineEnd--
    const line = body.slice(pos, lineEnd)
    const trimmed = trimRightSpace(line)
    if (inNotes) {
      inNotes = trimmed !== '-->'
      if (!hasContent && trimmed.length > 0) hasContent = true
    } else if (line.startsWith(notesOpen)) {
      inNotes = !trimmed.endsWith('-->')
      hasContent = true
    } else if (trimmed === '---') {
      if (hasContent) count++
      hasContent = false
      pos = end + 1
      continue
    } else if (!hasContent && trimmed.trim().length > 0) {
      hasContent = true
    }
    if (end === len) break
    pos = end + 1
  }
  if (hasContent) count++
  return count
}
