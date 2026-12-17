import faruma from '../../../internal/fonts/assets/Faruma.ttf?inline'
import waheed from '../../../internal/fonts/assets/MVWaheed.otf?inline'
import serif from '../../../internal/fonts/assets/SourceSerif4.woff2?inline'
import italic from '../../../internal/fonts/assets/SourceSerif4-Italic.woff2?inline'

// Isolated preview frames need their own font declarations. Restrict Thaana
// faces to their script so Latin text keeps its own family in mixed runs.
export const documentFontCSS = `
@font-face{font-family:"Faruma";src:url("${faruma}");unicode-range:U+0780-07BF}
@font-face{font-family:"MV Waheed";src:url("${waheed}");unicode-range:U+0780-07BF}
@font-face{font-family:"Source Serif 4";src:url("${serif}");font-weight:200 900}
@font-face{font-family:"Source Serif 4";src:url("${italic}");font-weight:200 900;font-style:italic}
`
