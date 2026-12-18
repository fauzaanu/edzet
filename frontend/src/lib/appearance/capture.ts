import { loadDocumentFontCSS } from '../documentFonts'

// Render the workspace only. Never request desktop recording permission,
// fetch remote resources, or include credential fields and embedded pages.
export function includeInCapture(node: Node) {
  if (!(node instanceof Element)) return true
  if (node.matches('iframe, object, embed, video, audio, source, input[type=password], input[type=url], [data-private], [hidden], script, .viewport-backdrop, .address-input, .quick-url-input')) return false
  if (node instanceof HTMLImageElement) return !node.srcset && /^(data:|blob:)/.test(node.src)
  if (node.localName === 'use' || node.localName === 'image') {
    const href = node.getAttribute('href') ?? node.getAttribute('xlink:href') ?? ''
    return href.startsWith('#')
  }
  return true
}

export async function captureWorkspace() {
  const root = document.querySelector<HTMLElement>('.app')
  if (!root) throw Error('Workspace unavailable')
  const [{ domToPng }, cssText] = await Promise.all([
    import('modern-screenshot'),
    loadDocumentFontCSS(),
  ])
  const data = await domToPng(root, {
    width: innerWidth,
    height: innerHeight,
    scale: Math.min(1, 2560 / Math.max(innerWidth, innerHeight)),
    timeout: 2500,
    features: { restoreScrollPosition: true },
    font: { cssText },
    filter: includeInCapture,
    // HTML serialization reads selected attributes and textarea content,
    // whereas the live form state is held in value properties.
    onCloneEachNode(node) {
      if (node instanceof HTMLSelectElement) {
        const value = node.getAttribute('value')
        for (const option of Array.from(node.options)) option.toggleAttribute('selected', option.value === value)
        // The SVG renderer stretches layered gradient chevrons to the full field.
        node.style.setProperty('background-image', 'none', 'important')
        node.style.appearance = 'auto'
      } else if (node instanceof HTMLTextAreaElement) {
        node.textContent = node.getAttribute('value') ?? ''
      }
    },
    fetchFn: async url => url.startsWith('data:') || url.startsWith('blob:') ? false
      : 'data:image/gif;base64,R0lGODlhAQABAAD/ACwAAAAAAQABAAACADs=',
  })
  if (!data.startsWith('data:image/png;base64,') || data.length > 11_184_832) throw Error('Image unavailable')
  return data
}
