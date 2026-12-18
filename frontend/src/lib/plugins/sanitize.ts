// An allowlist HTML sanitizer for markup that plugins produce. It tokenizes
// and writes the markup out again, so nothing it did not understand survives.
// Pure TypeScript: the same code runs in the webview and in Node tests.

const allowed = new Set(('a abbr address article aside audio b bdi bdo blockquote br caption cite code col colgroup data dd del ' +
  'details dfn div dl dt em figcaption figure footer h1 h2 h3 h4 h5 h6 header hr i img input ins kbd label li main mark ' +
  'meter nav ol p picture pre progress q rp rt ruby s samp section small source span strong style sub summary sup table ' +
  'tbody td tfoot th thead time tr track u ul var video wbr button ' +
  // Static SVG for diagrams and charts. No foreignObject, animation or scripting.
  'svg g path rect circle ellipse line polyline polygon text tspan defs lineargradient radialgradient stop clippath ' +
  'mask pattern marker title desc symbol use ' +
  // Presentation MathML. No maction, mglyph or annotation-xml, which can carry other markup.
  'math semantics annotation mrow mi mn mo ms msup msub msubsup mfrac msqrt mroot mtext mspace mtable mtr mtd mover ' +
  'munder munderover mpadded mphantom mstyle menclose merror mmultiscripts mprescripts none nav').split(' '))

/** Removed together with everything inside them. */
const dropped = new Set(['script', 'iframe', 'object', 'noscript', 'noembed', 'noframes', 'template', 'textarea', 'xmp',
  'plaintext', 'frameset', 'applet', 'annotation-xml', 'maction', 'mglyph', 'foreignobject', 'select'])
/** Their content is not markup, so it ends only at the matching close tag. */
const rawText = new Set(['script', 'style', 'iframe', 'noscript', 'noembed', 'noframes', 'textarea', 'xmp', 'plaintext', 'title'])
const voids = new Set(['br', 'col', 'hr', 'img', 'input', 'source', 'track', 'wbr'])

const attributes = new Set(('abbr align alt aria-hidden checked cite class colspan controls datetime dir disabled download ' +
  'headers height high href id lang loading loop low max min muted open optimum playsinline poster preload rel reversed ' +
  'role rowspan scope span src start style target title translate type value width kind label srclang for ' +
  'viewbox preserveaspectratio d x y x1 x2 y1 y2 cx cy r rx ry dx dy points fill fill-opacity fill-rule stroke ' +
  'stroke-width stroke-linecap stroke-linejoin stroke-dasharray stroke-opacity opacity transform offset stop-color ' +
  'stop-opacity gradientunits gradienttransform text-anchor dominant-baseline font-size font-family font-weight xmlns ' +
  'clip-path clip-rule mask marker-end marker-start marker-mid markerwidth markerheight refx refy orient patternunits ' +
  'vector-effect ' +
  'display displaystyle scriptlevel mathvariant mathsize mathcolor mathbackground stretchy fence separator lspace rspace ' +
  'accent accentunder columnalign rowalign columnspacing rowspacing columnlines rowlines linethickness depth voffset ' +
  'minsize maxsize movablelimits largeop symmetric notation encoding columnspan').split(' '))
const urlAttributes = new Set(['href', 'src', 'poster', 'cite'])

const named: Record<string, string> = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'", colon: ':', tab: '\t', newline: '\n',
  sol: '/', bsol: '\\', lpar: '(', rpar: ')', commat: '@', period: '.', num: '#', quest: '?', excl: '!', semi: ';' }

function decode(value: string) {
  return value.replace(/&(#x[0-9a-f]+|#\d+|[a-z][a-z0-9]*);?/gi, (match, body: string) => {
    if (body[0] !== '#') return named[body.toLowerCase()] ?? match
    const code = body[1] === 'x' || body[1] === 'X' ? parseInt(body.slice(2), 16) : parseInt(body.slice(1), 10)
    return code >= 0 && code <= 0x10ffff ? String.fromCodePoint(code) : ''
  })
}

function safeURL(raw: string, attribute: string, tag: string) {
  // Browsers ignore control characters and whitespace inside a scheme.
  const url = decode(raw).replace(/[\u0000- \u007f-\u009f\u200b-\u200f\u2028\u2029\ufeff]/g, '').toLowerCase()
  if (tag === 'use') return url.startsWith('#')
  const scheme = /^([^/?#]*?):/.exec(url)
  // An entity left in the scheme position could still decode to a colon.
  if (!scheme) return !/^[^/?#]*&[a-z]+;/.test(url)
  if (['http', 'https', 'mailto', 'tel'].includes(scheme[1])) return true
  if (attribute !== 'src' && attribute !== 'poster') return false
  return scheme[1] === 'blob' || /^data:(image|audio|video|font)\//.test(url)
}

/** Resolves CSS escapes and comments before looking for what must not run. */
function unsafeCSS(css: string) {
  const plain = css.replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/\\([0-9a-f]{1,6})\s?/gi, (_m, hex) => String.fromCodePoint(Math.min(parseInt(hex, 16), 0x10ffff)))
    .replace(/\\(.)/g, '$1').toLowerCase()
  return /expression\s*\(|@import|javascript:|vbscript:|-moz-binding|behavior\s*:|data:text\/html/.test(plain)
}

/**
 * CSS that is safe to put in a style element: no markup, @import, script
 * URLs, expression() or behavior. Empty when it cannot be made safe.
 */
export function cleanStylesheet(css: string) {
  const stripped = css.replace(/</g, '')
  if (!unsafeCSS(stripped)) return stripped
  const withoutImports = stripped.replace(/@import[^;{}]*;?/gi, '').replace(/expression\s*\(/gi, 'blocked(')
  return unsafeCSS(withoutImports) ? '' : withoutImports
}

/** Whether CSS names Edzet's own chrome, which no plugin stylesheet may restyle or hide. */
export function targetsCoreChrome(css: string) {
  return css.replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/\\([0-9a-f]{1,6})\s?/gi, (_m, hex) => String.fromCodePoint(Math.min(parseInt(hex, 16), 0x10ffff)))
    .replace(/\\(.)/g, '$1').toLowerCase().includes('data-edzet-core-chrome')
}

/** A selector that can stand inside `@scope (...)`: one line with no braces, rule separators or at-rules. */
export function validScope(selector: unknown): selector is string {
  return typeof selector === 'string' && !!selector.trim() && selector.length <= 200 && !/[{}<>;@\\\n\r]|\/\*/.test(selector) &&
    balanced(selector, '(', ')') && balanced(selector, '[', ']')
}

function balanced(text: string, open: string, close: string) {
  let depth = 0
  for (const char of text) {
    if (char === open) depth++
    else if (char === close && --depth < 0) return false
  }
  return depth === 0
}

/**
 * Cleaned CSS wrapped so that it applies only inside `selector`. Empty when
 * the selector is not valid or the CSS could close the wrapper early.
 */
export function scopeStylesheet(css: string, selector: string) {
  const safe = cleanStylesheet(css)
  if (!safe.trim() || !validScope(selector)) return ''
  // Braces inside strings and comments are not counted, so a rule cannot hide one that ends the scope.
  const bare = safe.replace(/\/\*[\s\S]*?\*\//g, '').replace(/"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'/g, '')
  if (/["']/.test(bare) || bare.includes('/*') || !balanced(bare, '{', '}')) return ''
  return '@scope (' + selector.trim() + ') {\n' + safe + '\n}'
}

/**
 * An inline style without the declarations that could load or run anything:
 * url() other than a same-document reference, expression(), behavior and escapes.
 */
function safeStyle(value: string) {
  const plain = decode(value)
  const bad = /url\s*\(\s*(?!['"]?#)|expression\s*\(|behavior|\\|\/\*|@import|javascript:|vbscript:|-moz-binding/i
  if (!bad.test(plain)) return unsafeCSS(plain) ? '' : value
  const kept = plain.split(/;(?=(?:[^"']|"[^"]*"|'[^']*')*$)/).filter(part => part.trim() && !bad.test(part) && !unsafeCSS(part))
  return kept.join(';').replace(/&/g, '&amp;')
}

const escapeText = (text: string) => {
  if (!text.includes('<') && !text.includes('>')) return text
  return text.replace(/</g, '&lt;').replace(/>/g, '&gt;')
}
const escapeAttribute = (text: string) => {
  if (!text.includes('"') && !text.includes('<') && !text.includes('>')) return text
  return text.replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

const attributePattern = /([^\s/>"'=][^\s/>=]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+)))?/g

function isSpace(code: number): boolean {
  if (code === 32) return true
  if (code > 32 && code < 160) return false
  return (code >= 9 && code <= 13) || code === 160 || code === 0xfeff
    || (code >= 0x2000 && code <= 0x200a) || code === 0x2028 || code === 0x2029
    || code === 0x1680 || code === 0x202f || code === 0x205f || code === 0x3000
}

interface ScannedTag {
  closing: boolean
  name: string
  attrStart: number
  attrEnd: number
  end: number
  selfClosing: boolean
}

/**
 * Linear O(N) HTML tag scanner starting at `input[open] === '<'`.
 * Zero backtracking and zero tail slicing; respects quoted attribute values.
 */
function scanTag(input: string, open: number): ScannedTag | null {
  const len = input.length
  let i = open + 1
  if (i >= len) return null
  const closing = input.charCodeAt(i) === 47
  if (closing) i++
  if (i >= len) return null
  const first = input.charCodeAt(i)
  if (!((first >= 65 && first <= 90) || (first >= 97 && first <= 122))) return null
  const nameStart = i
  i++
  while (i < len) {
    const ch = input.charCodeAt(i)
    if (ch === 62 || ch === 47 || isSpace(ch)) break
    i++
  }
  const name = input.slice(nameStart, i)
  const attrStart = i
  let attrEnd = i

  while (i < len) {
    const ch = input.charCodeAt(i)
    if (ch === 62) {
      return { closing, name, attrStart, attrEnd, end: i + 1, selfClosing: i > open + 1 && input.charCodeAt(i - 1) === 47 }
    }
    if (!isSpace(ch) && ch !== 47) return null
    while (i < len) {
      const sep = input.charCodeAt(i)
      if (!isSpace(sep) && sep !== 47) break
      i++
    }
    if (i >= len) return null
    const next = input.charCodeAt(i)
    if (next === 62) {
      return { closing, name, attrStart, attrEnd, end: i + 1, selfClosing: i > open + 1 && input.charCodeAt(i - 1) === 47 }
    }
    if (next === 34 || next === 39) return null
    if (next !== 61) {
      while (i < len) {
        const c = input.charCodeAt(i)
        if (c === 62 || c === 47 || c === 61 || isSpace(c)) break
        i++
      }
      attrEnd = i
    }
    let eqPos = i
    while (eqPos < len && isSpace(input.charCodeAt(eqPos))) eqPos++
    if (eqPos < len && input.charCodeAt(eqPos) === 61) {
      i = eqPos + 1
      while (i < len && isSpace(input.charCodeAt(i))) i++
      if (i >= len) return null
      const q = input.charCodeAt(i)
      if (q === 34 || q === 39) {
        const closeQuote = input.indexOf(q === 34 ? '"' : "'", i + 1)
        if (closeQuote < 0) return null
        i = closeQuote + 1
        attrEnd = i
      } else {
        const valStart = i
        while (i < len) {
          const c = input.charCodeAt(i)
          if (c === 62 || isSpace(c)) break
          i++
        }
        if (i === valStart) return null
        attrEnd = i
      }
    }
  }
  return null
}

function cleanAttributes(tag: string, source: string) {
  let output = ''
  const seen = new Set<string>()
  let type = ''
  for (const match of source.matchAll(attributePattern)) {
    const name = match[1].toLowerCase()
    let value: string | undefined = match[2] ?? match[3] ?? match[4]
    if (seen.has(name) || !/^[a-z][a-z0-9_:.-]*$/.test(name)) continue
    seen.add(name)
    if (!attributes.has(name) && !/^(data|aria)-[a-z0-9_.-]+$/.test(name)) continue
    if (value !== undefined) {
      if (urlAttributes.has(name) && !safeURL(value, name, tag)) continue
      if (name === 'style') {
        value = safeStyle(value)
        if (!value) continue
      }
      // SVG presentation attributes accept url(); only same-document references are kept.
      if (name !== 'style' && !urlAttributes.has(name) && /url\s*\(\s*(?!['"]?#)/i.test(decode(value))) continue
    }
    if (name === 'type') type = (value ?? '').toLowerCase()
    output += ' ' + match[1] + (value === undefined ? '' : '="' + escapeAttribute(value) + '"')
  }
  return { output, type }
}

export function sanitizePluginHTML(raw: string): string {
  if (typeof raw !== 'string' || !raw) return ''
  const input = raw.includes('\u0000') ? raw.replace(/\u0000/g, '') : raw
  let lower: string | null = null
  let output = ''
  let index = 0
  /** Open elements that are being dropped with their content. */
  let skipping: { tag: string; depth: number } | null = null
  const emit = (text: string) => { if (!skipping) output += text }

  while (index < input.length) {
    const open = input.indexOf('<', index)
    if (open < 0) { emit(escapeText(input.slice(index))); break }
    if (open > index) emit(escapeText(input.slice(index, open)))
    if (input.startsWith('<!--', open)) {
      const end = input.indexOf('-->', open + 4)
      index = end < 0 ? input.length : end + 3
      continue
    }
    if (input[open + 1] === '!' || input[open + 1] === '?') {
      const end = input.indexOf('>', open)
      index = end < 0 ? input.length : end + 1
      continue
    }
    const match = scanTag(input, open)
    if (!match) { emit('&lt;'); index = open + 1; continue }
    const { closing, name, selfClosing } = match
    const tag = name.toLowerCase()
    index = match.end

    if (skipping) {
      if (tag === skipping.tag) {
        if (closing) { if (--skipping.depth === 0) skipping = null }
        else skipping.depth++
      }
      continue
    }
    if (rawText.has(tag) && !closing) {
      lower ??= input.toLowerCase()
      let end = lower.indexOf('</' + tag, index)
      if (end < 0) end = input.length
      const content = input.slice(index, end)
      const close = input.indexOf('>', end)
      index = close < 0 ? input.length : close + 1
      if (tag === 'style') output += '<style>' + cleanStylesheet(content) + '</style>'
      else if (tag === 'title') output += '<title>' + escapeText(content) + '</title>'
      continue
    }
    if (dropped.has(tag)) {
      if (!closing && !selfClosing) skipping = { tag, depth: 1 }
      continue
    }
    if (!allowed.has(tag)) continue
    if (closing) { if (!voids.has(tag)) output += '</' + name + '>'; continue }
    const attrSource = match.attrEnd > match.attrStart ? input.slice(match.attrStart, match.attrEnd) : ''
    const { output: attrs, type } = attrSource ? cleanAttributes(tag, attrSource) : { output: '', type: '' }
    // Only inert task-list checkboxes survive among form controls.
    if (tag === 'input') {
      if (type !== 'checkbox') continue
      output += '<input' + attrs + (/\sdisabled(\s|=|$)/i.test(attrs) ? '' : ' disabled') + '>'
      continue
    }
    output += '<' + name + attrs + (tag === 'button' && !type ? ' type="button"' : '') +
      (selfClosing && !voids.has(tag) ? '></' + name + '>' : '>')
  }
  return output
}

const headMetaAttributes = new Set(['name', 'property', 'content', 'charset'])
const headLinkAttributes = new Set(['rel', 'href', 'hreflang', 'type', 'title', 'sizes'])
/** Link relations that load no script, stylesheet or module. */
const headLinkRels = new Set(['canonical', 'icon', 'alternate', 'author', 'license'])
/** Meta names that act on the page instead of describing it. */
const headMetaBlocked = new Set(['viewport', 'referrer', 'content-security-policy'])
const maxHeadLength = 16 * 1024
const maxHeadTags = 64

/** http, https and mailto only. An exported file has no site to resolve a relative link against. */
function headURL(raw: string) {
  const url = decode(raw).replace(/[\u0000- \u007f-\u009f\u200b-\u200f\u2028\u2029\ufeff]/g, '').toLowerCase()
  return /^(https?:\/\/|mailto:)/.test(url)
}

/**
 * The head tags a plugin may add to an exported page through the html:head
 * filter: a strict allowlist of inert <meta> and <link> tags, written out
 * again one per line. Scripts, styles, frames, <base>, event handlers,
 * http-equiv (which could replace the page's Content-Security-Policy or
 * redirect) and links that load code or styles are dropped, as is anything
 * nested inside another element. Go applies the same rules again when it
 * writes the file (internal/export/sanitize.go).
 */
export function sanitizeHeadHTML(raw: unknown): string {
  if (typeof raw !== 'string' || !raw.trim() || raw.length > maxHeadLength) return ''
  const input = raw.includes('\u0000') ? raw.replace(/\u0000/g, '') : raw
  let lower: string | null = null
  const kept: string[] = []
  let index = 0
  /** How many unclosed elements the scan is inside; only top-level tags are kept. */
  let depth = 0
  while (index < input.length && kept.length < maxHeadTags) {
    const open = input.indexOf('<', index)
    if (open < 0) break
    if (input.startsWith('<!--', open)) {
      const end = input.indexOf('-->', open + 4)
      index = end < 0 ? input.length : end + 3
      continue
    }
    const match = scanTag(input, open)
    if (!match) { index = open + 1; continue }
    const tag = match.name.toLowerCase()
    index = match.end
    if (match.closing) { if (depth > 0 && !voids.has(tag) && tag !== 'meta' && tag !== 'link') depth--; continue }
    if (rawText.has(tag)) {
      lower ??= input.toLowerCase()
      const end = lower.indexOf('</' + tag, index)
      const close = end < 0 ? -1 : input.indexOf('>', end)
      index = close < 0 ? input.length : close + 1
      continue
    }
    if (tag !== 'meta' && tag !== 'link') {
      if (!voids.has(tag) && !match.selfClosing) depth++
      continue
    }
    if (depth > 0) continue
    const allowedNames = tag === 'meta' ? headMetaAttributes : headLinkAttributes
    const values = new Map<string, string>()
    let oversized = false
    const attrSource = match.attrEnd > match.attrStart ? input.slice(match.attrStart, match.attrEnd) : ''
    for (const attribute of attrSource.matchAll(attributePattern)) {
      const name = attribute[1].toLowerCase()
      if (values.has(name) || !allowedNames.has(name)) continue
      const value = attribute[2] ?? attribute[3] ?? attribute[4] ?? ''
      if (value.length > 2048) { oversized = true; continue }
      values.set(name, value)
    }
    if (oversized) continue
    if (tag === 'meta') {
      if (values.has('charset')) {
        // The page is always UTF-8.
        if (values.size !== 1 || values.get('charset')!.trim().toLowerCase() !== 'utf-8') continue
      } else if (!values.has('content') || (!values.has('name') && !values.has('property')) ||
          headMetaBlocked.has(decode(values.get('name') ?? '').trim().toLowerCase())) continue
    } else {
      const rels = decode(values.get('rel') ?? '').toLowerCase().split(/\s+/).filter(Boolean)
      if (!rels.length || rels.some(rel => !headLinkRels.has(rel)) || !headURL(values.get('href') ?? '')) continue
    }
    kept.push('<' + tag + [...values].map(([name, value]) => ' ' + name + '="' + escapeAttribute(value) + '"').join('') + '>')
  }
  return kept.join('\n')
}
