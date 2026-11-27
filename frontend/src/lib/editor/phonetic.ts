// Dhivehi Latin consonants and vowel signs. A standalone vowel uses alifu.
const consonants: Record<string, string> = {
  h: 'ހ', sh: 'ށ', n: 'ނ', r: 'ރ', b: 'ބ', lh: 'ޅ', k: 'ކ', a: 'އ', v: 'ވ',
  m: 'މ', f: 'ފ', dh: 'ދ', th: 'ތ', l: 'ލ', g: 'ގ', gn: 'ޏ', s: 'ސ', d: 'ޑ',
  z: 'ޒ', t: 'ޓ', y: 'ޔ', p: 'ޕ', j: 'ޖ', ch: 'ޗ', kh: 'ޚ', q: 'ޤ', w: 'ވ',
}
const vowels: Record<string, string> = {
  a: 'ަ', aa: 'ާ', i: 'ި', ee: 'ީ', u: 'ު', oo: 'ޫ', e: 'ެ', ey: 'ޭ', o: 'ޮ', oa: 'ޯ',
}

export function toThaana(latin: string): string {
  return latin.toLowerCase().replace(/sh|lh|dh|th|gn|ch|kh|aa|ee|oo|ey|oa|[a-z]/g, (token, index: number, source: string) => {
    if (!(token in vowels)) return consonants[token] ?? token
    // Convert one vowel sign per preceding consonant, otherwise supply a carrier.
    const previous = source.slice(0, index).match(/(?:aa|ee|oo|ey|oa|[a-z])$/)?.[0]
    return (previous && previous in consonants && !(previous in vowels) ? '' : 'އ') + vowels[token]
  })
}
