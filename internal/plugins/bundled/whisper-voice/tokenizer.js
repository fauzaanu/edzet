// Pure-JS GPT-2 byte-level BPE decoder parsed from Whisper's tokenizer.json.
// Reverses OpenAI's bytes_to_unicode() bijection, drops special tokens
// (flagged in added_tokens or matching `<|...|>`), and decodes the resulting
// byte stream as UTF-8.

/** Builds GPT-2's canonical byte -> unicode character bijection (256 entries). */
export function buildBytesToUnicode() {
  const bytes = []
  for (let b = 33; b <= 126; b++) bytes.push(b)
  for (let b = 161; b <= 172; b++) bytes.push(b)
  for (let b = 174; b <= 255; b++) bytes.push(b)
  const chars = bytes.slice()
  let extra = 0
  for (let b = 0; b < 256; b++) {
    if (!bytes.includes(b)) {
      bytes.push(b)
      chars.push(256 + extra)
      extra++
    }
  }
  const map = new Map()
  for (let i = 0; i < bytes.length; i++) {
    map.set(bytes[i], String.fromCharCode(chars[i]))
  }
  return map
}

const BYTES_TO_UNICODE = buildBytesToUnicode()
const UNICODE_TO_BYTE = new Map()
for (const [byte, ch] of BYTES_TO_UNICODE.entries()) {
  UNICODE_TO_BYTE.set(ch, byte)
}

const utf8Decoder = new TextDecoder('utf-8', { fatal: false })
const utf8Encoder = new TextEncoder()
const SPECIAL_TOKEN_RE = /^<\|.*\|>$/

/**
 * Parses Whisper `tokenizer.json` (JSON object, string, ArrayBuffer or Uint8Array)
 * and returns a decoder `{ decode(tokenIds, opts?), isSpecial(id), vocabSize }`.
 */
export function createWhisperTokenizer(source) {
  let json = source
  if (source instanceof ArrayBuffer) {
    json = JSON.parse(utf8Decoder.decode(new Uint8Array(source)))
  } else if (ArrayBuffer.isView(source)) {
    json = JSON.parse(utf8Decoder.decode(new Uint8Array(source.buffer, source.byteOffset, source.byteLength)))
  } else if (typeof source === 'string') {
    json = JSON.parse(source)
  }
  if (!json || typeof json !== 'object' || !json.model?.vocab) {
    throw new Error('Invalid Whisper tokenizer.json (missing model.vocab).')
  }

  const idToPiece = new Map()
  const specialIds = new Set()
  let maxId = 0

  for (const [piece, id] of Object.entries(json.model.vocab)) {
    const numId = Number(id)
    if (!Number.isInteger(numId) || numId < 0) continue
    idToPiece.set(numId, piece)
    if (numId > maxId) maxId = numId
    if (SPECIAL_TOKEN_RE.test(piece)) specialIds.add(numId)
  }

  if (Array.isArray(json.added_tokens)) {
    for (const entry of json.added_tokens) {
      if (!entry || !Number.isInteger(entry.id) || typeof entry.content !== 'string') continue
      idToPiece.set(entry.id, entry.content)
      if (entry.id > maxId) maxId = entry.id
      if (entry.special === true || SPECIAL_TOKEN_RE.test(entry.content)) {
        specialIds.add(entry.id)
      }
    }
  }

  const isSpecial = id => specialIds.has(id)

  function decode(tokenIds, { skipSpecialTokens = true, trim = true } = {}) {
    const bytes = []
    for (const rawId of tokenIds ?? []) {
      const id = Number(rawId)
      if (!Number.isInteger(id)) continue
      if (skipSpecialTokens && isSpecial(id)) continue
      const piece = idToPiece.get(id)
      if (!piece) continue
      for (const ch of piece) {
        const mapped = UNICODE_TO_BYTE.get(ch)
        if (mapped !== undefined) {
          bytes.push(mapped)
        } else {
          for (const b of utf8Encoder.encode(ch)) bytes.push(b)
        }
      }
    }
    const text = utf8Decoder.decode(new Uint8Array(bytes))
    return trim ? text.trim() : text
  }

  return {
    decode,
    isSpecial,
    vocabSize: maxId + 1,
  }
}
