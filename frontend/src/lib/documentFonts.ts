import faruma from '../../../internal/fonts/assets/Faruma.ttf'
import waheed from '../../../internal/fonts/assets/MVWaheed.otf'
import serif from '../../../internal/fonts/assets/SourceSerif4.woff2'
import italic from '../../../internal/fonts/assets/SourceSerif4-Italic.woff2'

function fontUrl(asset: string): string {
  try {
    return globalThis.location?.href ? new URL(asset, globalThis.location.href).href : asset
  } catch {
    return asset
  }
}

// URL-backed font declarations (main document faces live in app.css for native
// browser caching without embedding 226 kB of base64 into the entry JS chunk).
export const documentFontCSS = `
@font-face{font-family:"Faruma";src:url("${fontUrl(faruma)}");unicode-range:U+0780-07BF}
@font-face{font-family:"MV Waheed";src:url("${fontUrl(waheed)}");unicode-range:U+0780-07BF}
@font-face{font-family:"Source Serif 4";src:url("${fontUrl(serif)}");font-weight:200 900}
@font-face{font-family:"Source Serif 4";src:url("${fontUrl(italic)}");font-weight:200 900;font-style:italic}
`

let inlinePromise: Promise<string> | undefined

/** Lazily loads base64-inlined font CSS for modern-screenshot and isolated iframes. */
export function loadDocumentFontCSS(): Promise<string> {
  inlinePromise ??= import('./documentFontsInline').then(
    module => module.inlineDocumentFontCSS,
    cause => {
      inlinePromise = undefined
      throw cause
    },
  )
  return inlinePromise
}

export const getInlineDocumentFontCSS = loadDocumentFontCSS
