// Edzet rich document model (edzet_layout.dialect 2): TypeScript mirror of
// internal/docmodel. Parse, resolve the style cascade, and render HTML/CSS
// identically to Go; see internal/docmodel/testdata for the shared goldens.
export * from './types'
export { schema, builtin, presets, preset, builtinStyles, builtinProfile, type StyleProfile, type ProfileID } from './schema'
export { documentCSS, temmlVersion } from './assets'
export { parseAttrList, formatAttrList, attrListEnd } from './attrs'
export {
  parseLength,
  canonicalLength,
  lengthCSS,
  lengthString,
  parseColor,
  parseBorder,
  parseTabs,
  safeFontFamily,
  validName,
  formatTwipsPt,
  type Length,
  type Border,
  type TabStop,
} from './values'
export {
  LayoutKey,
  defaultLayout,
  withAutomaticProfile,
  parseLayout,
  parseLayoutJSON,
  dialectOf,
  validateLayout,
  mergePatch,
  patchLayout,
  LayoutProblems,
  type Layout,
  type Page,
  type Margins,
  type Style,
  type Band,
  type Slot,
  type Watermark,
  type Numbering,
  type Notes,
  type Note,
  type CitationConfig,
} from './layout'
export { parse, profileFor, plainText, blockRef, blockSegments, type Document, type ParseOptions } from './parse'
export { formatNumber, detectDirection, isStrongRTL, isThaana, eachInlines } from './numbering'
export { resolve, blockProps, runProps, type Resolved, type ResolvedStyle, type ResolveBase, type FontCoverage } from './resolve'
export { layoutCSS, styleAttr, fontStack, declarations } from './css'
export { renderHTML, renderContentsBlock, thaanaRuns, thaanaWrap, eachBlock, type HTMLOptions } from './html'
export { renderMath, ensureMathEngine, isMathEngineLoaded, mathEngineVersion, onMathEngineReady } from './math'
export { escapeHTML, safeHref, safeImagePath, formatDate } from './safety'
export { canonicalJSON, canonicalAST } from './canonical'
export { plainMarkdown, plainMarkdownWithMerge, plainMarkdownWithOptions, type PlainMarkdownOptions } from './markdown'
export { collectCitations, resolveDocumentCitations, bibliographyCitationStyle, bibliographyHeading, documentCitationOptions, type DocumentCitations } from './citations'
export { upgrade, renderedText, type Change } from './upgrade'
export {
  validMergeFieldName,
  formatMergeToken,
  formatMergeValue,
  extractMergeFields,
  applyMergeValues,
  resolveMergeText,
  type MergeFieldInfo,
} from './merge'
