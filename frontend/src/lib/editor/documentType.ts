import { layoutCSS, styleAttr } from '../docmodel/css'
import type { Resolved } from '../docmodel/resolve'
import type { Props } from '../docmodel/types'

// Leave the source range in the textarea, but carry the heading level and
// trailing attributes through the placeholder used to resolve its type.
export function typePlaceholder(text: string, hole: string) {
  const heading = /^ {0,3}(#{1,6})(?:[ \t]|$)/.exec(text)
  if (!heading) return hole
  const attrs = /[ \t]+(\{[^{}\n]+\})[ \t]*(?:#+[ \t]*)?$/.exec(text)?.[1]
  return heading[1] + ' ' + hole + (attrs ? ' ' + attrs : '')
}

const typed = new Set(['dvFont', 'enFont', 'size', 'weight', 'bold', 'italic', 'color', 'align',
  'lineHeight', 'indent', 'indentEnd', 'firstLine', 'hanging', 'tracking', 'smallCaps', 'caps'])

/** Keep text measurement and the editable source on exactly the same font. */
export function typingStyle(props: Props, rtl: boolean, paged: boolean) {
  const type = Object.fromEntries(Object.entries(props).filter(([key]) => typed.has(key)))
  if (rtl && props.dvSize) type.size = props.dvSize
  if (rtl && props.dvLineHeight) type.lineHeight = props.dvLineHeight
  usePageInk(type, paged)
  return withFallback(styleAttr(type))
}

// Only the default print ink follows the writing surface. Explicit colours stay intact.
function usePageInk(type: Props, paged: boolean) {
  if (type.color !== '#111111') return
  if (paged) type.color = 'var(--page-ink, #111111)'
  else delete type.color
}

export function withFallback(css: string) {
  return css.replace(/, serif(?=;|}|$)/g, ', "Noto Sans Thaana", serif')
}

export function classicType(resolved: Resolved, kind: string) {
  const name = /^h[1-6]$/.test(kind) ? 'Heading' + kind[1] : ''
  return name ? { ...resolved.normal, ...resolved.styles[name]?.chain } : resolved.normal
}

/** Scope to a single mounted canvas. App Markdown rules are unlayered, so
 * named styles must also be unlayered here. Direct inline formatting wins. */
export function editorTypeCSS(resolved: Resolved, hintId: string, classic: boolean) {
  const root = '.writing-body[aria-describedby="' + hintId + '"]'
  const block = root + ' .writing-preview .markdown-content'
  if (!classic) {
    const normal = { ...resolved.normal }
    usePageInk(normal, !!resolved.doc.layout.page.set)
    const css = layoutCSS({ ...resolved, normal }).replace('@layer ez-layout {', block + ' {')
    const cell = root + ' .writing-table .cells tr'
    return withFallback(css + cell + ' td{' + styleAttr(resolved.styles.TableText?.chain) + '}\n'
      + cell + ':first-child td{' + styleAttr(resolved.styles.TableHeader?.chain) + '}\n')
  }
  // Classic files still use Marked for parsing, plugin fences and source offsets.
  let css = block + '{' + typingStyle(resolved.normal, false, false) + '}\n'
  for (let level = 1; level <= 6; level++) {
    const tag = 'h' + level
    css += block + ' ' + tag + '{' + typingStyle(classicType(resolved, tag), false, false) + '}\n'
  }
  return css
}
