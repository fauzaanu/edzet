<script lang="ts">
  import { Button } from '../ui'
  import { t } from '../i18n.svelte'
  import { Bold, ChevronsDownUp, ChevronsUpDown, CircleAlert, ClipboardPaste, Code, Info, Copy, Heading1, Heading2, Heading3, Highlighter, Italic, Link, List, Type, ListOrdered, PenLine, Plus, Puzzle, Quote, Scissors, Strikethrough, TextSelect, TriangleAlert } from '@lucide/svelte'
  import { contextMenu, type MenuEntry } from '../stores/contextMenu.svelte'
  import { onMount, tick, untrack } from 'svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { blockOutline, markdownBlocks, markdownReferences, mayHoldHeading, mergeReferences, renderClassicBlockWithCitations, renderMarkdown, renderRichDocument, renderRichBlock, richContext, richParse, type CitationRenderConfig, type MarkdownBlock, type OutlineHeading } from '../markdown'
  import type { Token, Tokens } from 'marked'
  import { onWorkspaceChanged, workspace } from '../api/workspace'
  import { inspectMailMerge } from '../api/exports'
  import { applyMergeCompletion, detectMergeTrigger, extractDraftMergeFields, onMergeConfigChanged } from './mergeFields'
  import { mediaKind, mediaMarkdown, readMediaBase64 } from '../media'
  import { settings } from '../stores/settings.svelte'
  import { editor as documentEditor, sameLayout, type DocEditMeta, type RestoreCaret } from '../stores/editor.svelte'
  import { readSelection, type TextSelection } from './selection'
  import { detectBlockDirection, countScripts, normalizeDocumentDirection, type DocumentDirection } from './direction'
  import { formatSelection, type Format } from './formatting'
  import InlineSlip, { type SlipBlock, type SlipReview, type SlipTarget } from './InlineSlip.svelte'
  import { blockCommands } from './commands'
  import { isActionsShortcut, locateSelection, slashOpensActions, type ScopeKind } from './inlineActions'
  import { attrObject, blockAttrs, paragraphKeys, setBlockAttrs, setSpanAttrs, spanAt, trimScope, upgradeWithOffsets, type AttrPatch } from './attrEdit'
  import { tabKey } from './tabKey'
  import { parseTable } from './tableModel'
  import { nextFootnote, richCommands, type RichCommand } from './richCommands'
  import BlockView from './BlockView.svelte'
  import TableEditor from './TableEditor.svelte'
  import FormatPopover from './FormatPopover.svelte'
  import PageSheet from './PageSheet.svelte'
  import RichStyle from './RichStyle.svelte'
  import { parseAttrList } from '../docmodel/attrs'
  import { dialectOf, mergePatch, withAutomaticProfile } from '../docmodel/layout'
  import { ensureMathEngine, isMathEngineLoaded, mathEngineVersion, onMathEngineReady } from '../docmodel/math'
  import { detectDirection } from '../docmodel/numbering'
  import { RenderedCanvas, visibleOffsets } from './renderedCanvas'
  import { classicType, typePlaceholder, typingStyle } from './documentType'
  import { showInTopLayer, type CaretAnchor } from './slash'
  import { alignSourceToText, diffEdit, locateInNodes, remapRanges, renderedOffsets, replaceFenceSource, sourceOffset } from './decorations'
  import PluginSuggester from './PluginSuggester.svelte'
  import CitationSuggester, {
    applyCitationCompletion,
    detectCitationTrigger,
    filterCitationReferences,
    type CitationTrigger,
  } from './CitationSuggester.svelte'
  import { getDocumentCitations } from '../api/citations'
  import type { Library, Reference, StyleID } from '../citations'
  import PluginHoverCard, { type HoverCardBadge, type HoverCardData, type HoverCardPhraseAlt } from './PluginHoverCard.svelte'
  import { editorBridge, type EditorBlock, type EditorSelection } from '../plugins/editorBridge'
  import { hooks } from '../plugins/core.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import type { Decoration, SuggesterContext, SuggesterMatch, SuggestionItem } from '../plugins/types'
  import { plugins, type PlacedFold, type PlacedGutterMarker, type SelectionActionEntry, type SuggesterEntry } from '../plugins/runtime.svelte'
  import { presence } from '../stores/presence.svelte'
  import { focusUnlessInChat, isFocusInChat } from '../ai/chatFocus'
  import { blockKey as aiBlockKey, blockOffset } from '../ai/presence'
  import type { ExplainWordResult, ReviewSuggestion } from '../api/dhivehi'
  import { dhivehi, containsThaana, extractSentenceAt, locatePhraseSpan, resolveActiveAITarget } from '../stores/dhivehi.svelte'
  import { hasHoverLookupModifier, isAltKeyEvent, isHoverLookupHotkey, resolveDhivehiHoverMode, shouldDismissHoverOnKeydown } from './hoverLookup'
  import { studio } from '../stores/workspace.svelte'
  import { layout as workspaceLayout } from '../stores/layout.svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'

  let { documentId, documentVersion = 0, title = '', value, layout = null, direction = 'auto', citations, oninput, onsetup, ondesign, onoutline, label, disabled = false, toolsOpen = false }: {
    documentId: string
    documentVersion?: number
    title?: string
    onsetup: () => void
    /** Opens the HTML Design view while its plugin is on. */
    ondesign?: () => void
    value: string
    /** The stored edzet_layout; absent for a classic document. */
    layout?: unknown
    direction?: DocumentDirection
    /** Optional pre-supplied citations config (overrides automatic getDocumentCitations fetch). */
    citations?: CitationRenderConfig | null
    onoutline?: (headings: OutlineHeading[]) => void
    oninput: (value: string, meta?: DocEditMeta) => void
    label?: string
    disabled?: boolean
    toolsOpen?: boolean
  } = $props()

  type BlockRange = { start: number; end: number }
  type ActiveBlock = BlockRange & { padding?: { before: string; after: string } }
  let editing = $state.raw<ActiveBlock | null>(null)
  let editSession = $state(0)
  let movingFocus = false
  let documentText = $state(untrack(() => value))
  let writingBody: HTMLDivElement
  let canvas = $state.raw() as RenderedCanvas
  let bubble = $state<HTMLDivElement>()
  let anchor = $state<CaretAnchor | null>(null)
  // The inline action slip. It opens in the page flow under the block it works on.
  type OpenSlip = SlipTarget & {
    /** Start of the block the slip is anchored under, or null for a new line. */
    block: number | null
    /** Opened while typing, so closing returns to the caret. */
    fromCanvas: boolean
    slash: boolean
  }
  let slip = $state.raw<OpenSlip | null>(null)
  let slipSession = $state(0)
  let slipBusy = $state(false)
  let slipReview = $state.raw<SlipReview | null>(null)
  let slipView = $state<ReturnType<typeof InlineSlip>>()
  // A slash typed again where the slip was just dismissed is an ordinary character.
  let literalSlash: { offset: number; body: string } | null = null
  // An editable field matches :focus-visible even after a mouse click. Follow the last
  // input method so a parked caret never leaves a second pen on the page.
  let keyboardMarks = $state(false)
  // Where the margin mark sits while text is selected.
  let selectionTop = $state<number | null>(null)
  let pageSelection = $state.raw<{ block: number; start: number; end: number; top: number } | null>(null)
  let composing = $state(false)
  let importingMedia = $state(false)
  let mediaError = $state<'mediaImportError' | 'mediaEditChanged' | null>(null)
  let slipBlocks = $derived<SlipBlock[]>([
    ...blockCommands.map(item => ({ token: item.token, label: t(item.label), icon: item.icon })),
    ...richCommands.map(item => ({ token: 'ez:' + item.token, label: item.label, icon: item.icon })),
    ...plugins.slashCommands.map(item => ({ token: item.token, label: item.name, icon: Puzzle })),
  ])
  let reviewParts = $derived.by(() => {
    let index = 0
    return slipReview?.segments.map(segment => 'del' in segment ? { ...segment, index: index++ } : segment) ?? null
  })
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)

  let bubbleWidth = $state(0)
  let bubbleHeight = $state(0)
  let frame = 0
  const apple = /Mac|iPhone|iPad/.test(navigator.platform)
  const command = apple ? '⌘' : 'Ctrl+'
  const shift = apple ? '⇧' : 'Shift+'
  const tools = $derived([
    { id: 'bold', icon: Bold, label: t('bold'), shortcut: command + 'B' },
    { id: 'italic', icon: Italic, label: t('italic'), shortcut: command + 'I' },
    { id: 'highlight', icon: Highlighter, label: t('highlight'), shortcut: command + shift + 'H' },
    { id: 'strike', icon: Strikethrough, label: t('strike'), shortcut: command + shift + 'X' },
    { id: 'code', icon: Code, label: t('inlineCode'), shortcut: command + '`' },
    { id: 'link', icon: Link, label: t('link'), shortcut: command + shift + 'K' },
    { id: 'heading1', icon: Heading1, label: t('heading1') },
    { id: 'heading2', icon: Heading2, label: t('heading2') },
    { id: 'heading3', icon: Heading3, label: t('heading3') },
    { id: 'bullets', icon: List, label: t('bulletList') },
    { id: 'numbers', icon: ListOrdered, label: t('numberedList') },
    { id: 'quote', icon: Quote, label: t('blockquote') },
  ] as const)
  const shortcuts: Record<string, Format> = {
    b: 'bold', i: 'italic', 'shift+h': 'highlight', 'shift+x': 'strike', '`': 'code', 'shift+k': 'link',
  }
  let body = $derived(documentText.includes('\r') ? documentText.replace(/\r\n?/g, '\n') : documentText)
  let prefix = $derived(editing ? body.slice(0, editing.start) : body)
  let suffix = $derived(editing ? body.slice(editing.end) : '')
  // The text of the block being edited, as saved (an IME composition is not in it yet).
  let activeText = $derived(editing ? body.slice(editing.start, editing.end) : '')
  // Reference definitions are read per part. Typing changes only the edited
  // block, so the text before and after it is not parsed again, and the merged
  // map keeps its identity until a definition really changes.
  let prefixReferences = $derived(markdownReferences(prefix))
  let suffixReferences = $derived(markdownReferences(suffix))
  let activeReferences = $derived(markdownReferences(activeText))
  let lastReferences: ReturnType<typeof markdownReferences>
  let references = $derived.by(() =>
    lastReferences = mergeReferences(lastReferences, [prefixReferences, activeReferences, suffixReferences]))
  // Rich documents (dialect 2 or any layout) parse as one tree. The block
  // being edited stands in as a placeholder, so typing never parses the page
  // again: the text around it does not change.
  const HOLE = '\uE000'
  let mathVersion = $state(mathEngineVersion())
  onMount(() => onMathEngineReady(() => { mathVersion = mathEngineVersion() }))
  let lastLayoutSnap: unknown = undefined
  let layoutRevision = 0
  let stableLayout = $derived.by(() => {
    const current = layout ?? null
    const snap = current && typeof current === 'object' ? $state.snapshot(current) : current
    if (layoutRevision > 0 && sameLayout(lastLayoutSnap, snap)) {
      return lastLayoutSnap
    }
    lastLayoutSnap = snap
    layoutRevision++
    return snap
  })
  let baseFonts = $derived({ dhivehiFont: settings.appearance.dhivehiFontFamily, englishFont: settings.appearance.englishFontFamily,
    lineHeight: settings.appearance.lineHeight })
  // Detect the script from the real text, never from the placeholder that
  // replaces the active block. Keep classic Markdown on its original parser.
  const stored = $derived(richContext(stableLayout, normalizeDocumentDirection(direction), untrack(() => title), baseFonts))
  const prefixProfileDir = $derived(detectDirection(prefix))
  const suffixProfileDir = $derived(detectDirection(suffix))
  const automatic = $derived.by<'english' | 'dhivehi'>(() => {
    const dir = direction.toLowerCase()
    if (dir === 'rtl') return 'dhivehi'
    if (dir === 'ltr') return 'english'
    const first = prefixProfileDir || (editing ? detectDirection(activeText) : '') || suffixProfileDir
    return first === 'rtl' ? 'dhivehi' : 'english'
  })
  const typeContext = $derived.by(() => {
    const context = stored ?? richContext({ dialect: 1 }, normalizeDocumentDirection(direction), untrack(() => title), baseFonts)!
    return context.layout.profile ? context : { ...context, layout: withAutomaticProfile(context.layout, automatic) }
  })
  const rich = $derived(stored ? typeContext : null)
  $effect(() => {
    if (rich && !isMathEngineLoaded() && body.includes('$')) void ensureMathEngine()
  })
  $effect(() => {
    const version = mathVersion
    void version
    untrack(() => {
      if (rich && editing && canvas?.isConnected && activeText.includes('$')) {
        const sel = canvas.selectionSnapshot()
        canvas.paint(activeText)
        canvas.setSelectionRange(sel.start, sel.end, sel.direction)
      }
    })
  })
  const typography = $derived(richParse('', typeContext).resolved)
  const placeholder = $derived(typePlaceholder(activeText, HOLE))
  let skeleton = $derived.by(() => {
    if (!rich) return ''
    if (!editing) return body
    const before = prefix + (editing.padding?.before ?? '')
    const after = (editing.padding?.after ?? '') + suffix
    return before + placeholder + after
  })
  let richPage = $derived(rich ? richParse(skeleton, rich) : null)
  let previousBlocks = $derived<MarkdownBlock[]>(richPage
    ? richPage.units.filter(unit => !editing || unit.end <= prefix.length)
    : markdownBlocks(prefix, references))
  // Offsets of the blocks after the edited one are relative to the text after it.
  let nextBlocks = $derived.by<MarkdownBlock[]>(() => {
    if (!richPage) return markdownBlocks(suffix, references)
    if (!editing) return []
    const tail = skeleton.length - suffix.length
    return richPage.units.filter(unit => unit.start >= tail && !unit.raw.includes(HOLE))
      .map(unit => ({ ...unit, start: unit.start - tail, end: unit.end - tail }))
  })
  // Stable block list: trailing blocks keep their exact object identity while typing,
  // avoiding Svelte re-renders of every block after the active one when editing.end shifts.
  const isEditing = $derived(editing !== null)
  const tailOffset = $derived(editing ? editing.end : 0)
  let stableBlocks = $derived<(MarkdownBlock | null)[]>([
    ...previousBlocks,
    ...(isEditing ? [null] : []),
    ...nextBlocks,
  ])
  const blockShift = (index: number) => (isEditing && index > previousBlocks.length ? tailOffset : 0)
  const blockRangeAt = (index: number, block: MarkdownBlock): BlockRange => {
    const shift = blockShift(index)
    return shift ? { start: block.start + shift, end: block.end + shift } : { start: block.start, end: block.end }
  }
  function findBlockByStart(start: number): (MarkdownBlock & BlockRange) | null {
    for (const b of previousBlocks) if (b.start === start) return b
    if (isEditing) {
      const target = start - tailOffset
      for (const b of nextBlocks) if (b.start === target) return { ...b, start: b.start + tailOffset, end: b.end + tailOffset }
    }
    return null
  }
  const blockDirectionCache = new WeakMap<MarkdownBlock, 'rtl' | 'ltr' | null>()
  function cachedBlockDirection(block: MarkdownBlock): 'rtl' | 'ltr' | null {
    let dir = blockDirectionCache.get(block)
    if (dir === undefined) {
      dir = detectBlockDirection(block.raw)
      blockDirectionCache.set(block, dir)
    }
    return dir
  }
  // Where each unit of the rich tree sits in `stableBlocks`.
  let unitSlots = $derived.by(() => {
    if (!richPage) return []
    const prevIndex = new Map<MarkdownBlock, number>()
    for (let i = 0; i < previousBlocks.length; i++) {
      const block = previousBlocks[i]!
      if (!prevIndex.has(block)) prevIndex.set(block, i)
    }
    let next = previousBlocks.length + 1
    return richPage.units.map(unit => {
      if (!editing) return prevIndex.get(unit) ?? -1
      if (unit.raw.includes(HOLE)) return previousBlocks.length
      const before = prevIndex.get(unit)
      return before !== undefined ? before : next++
    })
  })
  let holeBlock = $derived(editing ? richPage?.units.find(unit => unit.raw.includes(HOLE))?.block : undefined)
  let tableEditing = $state(false)
  // Keep an anchored slip inside its block's rich wrapper, even at the end
  // of a column. A new line or missing anchor uses the caret position.
  let slipIndex = $derived.by(() => {
    if (!slip) return -1
    const target = slip.block
    if (target !== null && findBlockByStart(target)) return -1
    const at = slip.caret
    for (let i = 0; i < stableBlocks.length; i++) {
      const item = stableBlocks[i]
      if (item && item.start + blockShift(i) >= at) return i
    }
    return stableBlocks.length
  })
  // The block type drives vertical rhythm on the paper (see .writing-body in app.css).
  let activeKind = $derived(editing ? blockKind(markdownBlocks(activeText)[0]?.token) : 'p')
  let explicitDirection = $derived(normalizeDocumentDirection(direction))
  // Prefix and suffix script counts stay constant while typing in the active block.
  const prefixScripts = $derived(explicitDirection === 'auto' ? countScripts(prefix) : null)
  const suffixScripts = $derived(explicitDirection === 'auto' ? countScripts(suffix) : null)
  const titleScripts = $derived(explicitDirection === 'auto' ? countScripts(title) : null)
  const activeScripts = $derived(explicitDirection === 'auto' && editing ? countScripts(activeText) : { rtl: 0, ltr: 0 })
  let resolvedDocumentDirection = $derived.by<'rtl' | 'ltr'>(() => {
    if (explicitDirection !== 'auto') return explicitDirection
    const rtl = (prefixScripts?.rtl ?? 0) + activeScripts.rtl + (suffixScripts?.rtl ?? 0)
    const ltr = (prefixScripts?.ltr ?? 0) + activeScripts.ltr + (suffixScripts?.ltr ?? 0)
    if (rtl > 0 || ltr > 0) return rtl >= ltr ? 'rtl' : 'ltr'
    if (titleScripts && (titleScripts.rtl > 0 || titleScripts.ltr > 0)) {
      return titleScripts.rtl >= titleScripts.ltr ? 'rtl' : 'ltr'
    }
    return 'ltr'
  })
  let activeBlockDirection = $derived(holeBlock?.attrs?.dir === 'rtl' || holeBlock?.attrs?.dir === 'ltr' ? holeBlock.attrs.dir
    : explicitDirection === 'auto'
      ? (detectBlockDirection(activeText) ?? resolvedDocumentDirection)
      : explicitDirection)
  function mountCanvas(node: HTMLDivElement) {
    const attributes = holeBlock?.attrKind === 'line' ? prefix.slice(holeBlock.attrStart) : ''
    canvas = new RenderedCanvas(node, source => {
      if (!source.trim()) return ''
      if (rich) return renderRichDocument(attributes + source, rich)
      const parts = markdownBlocks(source, references)
      return renderMarkdown(source, activeBlockDirection, true, parts.length === 1 ? parts[0].token : undefined)
    })
    canvas.paint(activeText)
  }

  // The textarea wears the block's resolved type.
  let activeStyle = $derived.by(() => {
    if (!editing) return undefined
    const props = richPage && holeBlock ? richPage.resolved.blocks[holeBlock.ref] : undefined
    return typingStyle(props ?? classicType(typography, activeKind), activeBlockDirection === 'rtl', pageSetup)
  })
  let parsedLayout = $derived(rich?.layout ?? null)
  let pageSetup = $derived(!!parsedLayout?.page.set)
  const bandSlots = (kind: 'headers' | 'footers') => {
    const band = parsedLayout?.[kind]?.default
    if (!band || band.none) return null
    const type = { ...typography.normal, ...typography.styles[kind === 'headers' ? 'Header' : 'Footer']?.chain }
    return { start: band.start?.text, center: band.center?.text, end: band.end?.text, rule: band.rule,
      style: typingStyle(type, resolvedDocumentDirection === 'rtl', true) }
  }

  function blockKind(token?: Token): string {
    if (!token) return 'p'
    return token.type === 'heading' ? 'h' + token.depth : token.type
  }

  // Paragraphs an AI run is reading or writing glow emerald.
  let glow = $derived(presence.glow(documentId))

  // Follow the block without stealing the caret from chat or an active IME.
  $effect(() => {
    const request = presence.blockRequest
    if (!request || (!presence.followEnabled && !request.manual) || request.documentId !== documentId || composing || editing) return
    const offset = blockOffset(body, request)
    if (offset === undefined) return
    const block = previousBlocks.find(block => block.start <= offset && offset < block.end)
    const start = block?.start ?? offset
    untrack(() => unfoldAround(start))
    const frame = requestAnimationFrame(() => {
      blockElement(start)?.scrollIntoView({ block: 'center', inline: 'nearest' })
    })
    return () => cancelAnimationFrame(frame)
  })

  // An AI run or Reading view takes the document: close the open block and any
  // non-busy overlays so hidden listeners/popovers never fire while disabled.
  $effect(() => {
    if (!disabled) return
    untrack(() => {
      if (editing && !composing) endEdit()
      if (slip && !slipBusy) dropSlip()
      if (format) format = null
      closeSuggester()
      closeMergeSuggest()
      closeCiteSuggest()
      dismissHover()
    })
  })

  let handledRestoreSeq = documentEditor.lastRestore?.seq ?? 0
  let lastCanvasCaret: { start: number; end: number } | null = null

  function rememberCanvasCaret() {
    if (editing && canvas?.isConnected) {
      const sel = canvas.selectionSnapshot()
      lastCanvasCaret = { start: sel.start, end: sel.end }
    }
  }

  onMount(() => documentEditor.attachCaretReader(() => {
    if (editing && canvas?.isConnected && !composing) {
      const local = readSelection(canvas)
      return {
        activeBlock: editing.start,
        caretStart: editing.start + local.start,
        caretEnd: editing.start + local.end,
      }
    }
    if (editing) {
      return { activeBlock: editing.start, caretStart: editing.start, caretEnd: editing.start }
    }
    if (lastSelection && lastSelection.body === body) {
      return { activeBlock: lastSelection.start, caretStart: lastSelection.start, caretEnd: lastSelection.end }
    }
    return null
  }))

  async function restoreEditorFocus(restore: RestoreCaret) {
    if (isFocusInChat()) return
    if (slip && !slipBusy) dropSlip()
    closeSuggester()
    closeMergeSuggest()
    closeCiteSuggest()
    dismissHover()
    await tick()
    if (restore.caretStart != null) {
      const start = Math.max(0, Math.min(restore.caretStart, body.length))
      const end = Math.max(start, Math.min(restore.caretEnd ?? start, body.length))
      await editAt(start, end)
    } else if (restore.activeBlock != null) {
      await focusBlock(Math.max(0, Math.min(restore.activeBlock, body.length)))
    } else {
      endEdit()
    }
  }

  $effect(() => {
    const next = value
    const restore = documentEditor.lastRestore
    untrack(() => {
      if (restore && restore.seq !== handledRestoreSeq) {
        handledRestoreSeq = restore.seq
        if (next !== documentText) {
          moveDecorations(documentText, next)
          documentText = next
        }
        void restoreEditorFocus(restore)
        return
      }
      if (next === documentText) return
      presence.reloaded(documentId, documentText, next)
      moveDecorations(documentText, next)
      documentText = next
      endEdit()
      // Offsets from before an outside change no longer point at the same text.
      lastSelection = null
    })
  })

  // The outline comes from the blocks already parsed for the page. Only the
  // edited block is read again as the writer types.
  let previousOutline = $derived(blockOutline(previousBlocks))
  let nextOutline = $derived(blockOutline(nextBlocks))
  let activeOutline = $derived(mayHoldHeading(activeText) ? blockOutline(markdownBlocks(activeText, references)) : [])
  let lastOutlineEmitted: OutlineHeading[] | null = null
  $effect(() => {
    if (!onoutline) return
    const next = !editing
      ? previousOutline
      : [
          ...previousOutline,
          ...activeOutline.map(item => ({ ...item, start: item.start + editing!.start })),
          ...nextOutline.map(item => ({ ...item, start: item.start + editing!.end })),
        ]
    const prev = lastOutlineEmitted
    if (prev && prev.length === next.length && prev.every((h, i) =>
      h.start === next[i]!.start && h.depth === next[i]!.depth && h.label === next[i]!.label)) {
      return
    }
    lastOutlineEmitted = next
    onoutline(next)
  })

  export async function focusBlock(start: number, smooth = false) {
    if (!composing && !importingMedia) endEdit()
    unfoldAround(start)
    await tick()
    const target = blockElement(start)
      ?? (editing && start >= editing.start && start <= editing.end ? canvas.node : undefined)
    focusUnlessInChat(target, { preventScroll: true })
    const calm = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
    target?.scrollIntoView({ block: 'center', inline: 'nearest', behavior: smooth && !calm ? 'smooth' : 'auto' })
  }

  /** The element of the block starting at, or holding, an offset. */
  function blockElement(start: number | undefined) {
    if (start === undefined) return null
    const exact = writingBody?.querySelector<HTMLElement>('[data-block-start="' + start + '"]')
    if (exact || !rich) return exact ?? null
    const holder = allBlocks().find(block => block.start <= start && block.end >= start)
    return holder ? writingBody?.querySelector<HTMLElement>('[data-block-start="' + holder.start + '"]') ?? null : null
  }

  let citationFlash: Animation | undefined
  export async function highlightCitationLine(line: number) {
    if (!Number.isInteger(line) || line < 1 || composing || importingMedia || slip) return false
    let offset = 0
    for (let i = 1; i < line; i++) {
      offset = body.indexOf('\n', offset) + 1
      if (!offset) return false
    }
    const block = allBlocks().find(b => b.start <= offset && offset <= b.end)
    if (!block) return false
    await focusBlock(block.start)
    const target = blockElement(block.start)
    if (!target) return false
    // The next Insert from References belongs here, even after sidebar focus changes.
    const at = block.end
    pageRange = null
    lastSelection = { start: at, end: at, body }
    citationFlash?.cancel()
    const tint = 'color-mix(in srgb, var(--accent) 24%, transparent)'
    const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    citationFlash = target.animate([
      { backgroundColor: tint, offset: 0 },
      { backgroundColor: tint, offset: reduced ? 1 : 0.55 },
      { backgroundColor: 'transparent' },
    ], { duration: 1900, easing: 'ease-out' })
    return true
  }

  export function focusStart() {
    const first = allBlocks()[0]
    if (!first) return startEmptyBlock()
    return focusBlock(first.start)
  }

  function updateDocument(text: string, meta?: DocEditMeta) {
    moveDecorations(documentText, text)
    documentText = text
    oninput(text, meta)
  }

  // Plugin and Dhivehi decorations keep to their words across every edit, until
  // recomputed.
  function moveDecorations(before: string, after: string) {
    if (!plugins.decorations.length && !dhivehiDecorations.length) return
    const normBefore = before.includes('\r') ? before.replace(/\r\n?/g, '\n') : before
    const normAfter = after.includes('\r') ? after.replace(/\r\n?/g, '\n') : after
    const edit = diffEdit(normBefore, normAfter)
    if (plugins.decorations.length) plugins.remapDecorations(documentId, edit)
    if (dhivehiDecorations.length) dhivehiDecorations = remapRanges(dhivehiDecorations, edit)
  }

  /** Writes a new source into the fenced block a plugin draws. */
  function updateFence(block: BlockRange, next: string) {
    const replaced = replaceFenceSource(body.slice(block.start, block.end), next)
    if (replaced !== null) pluginReplace(block.start, block.end, replaced)
  }

  function acceptInput(text: string, meta?: DocEditMeta) {
    if (!editing) return
    const oldStart = editing.start
    const oldEnd = editing.end
    const padding = text ? editing.padding : undefined
    const start = oldStart + (padding?.before.length ?? 0)
    const padAfterLen = padding?.after.length ?? 0
    const next = prefix + (padding?.before ?? '') + text + (padding?.after ?? '') + suffix
    if (text || !editing.padding) editing = { start, end: start + text.length }
    const bodyEdit = !documentText.includes('\r')
      ? { start: oldStart, oldEnd, newEnd: start + text.length + padAfterLen }
      : undefined
    updateDocument(next, bodyEdit ? { ...meta, bodyEdit } : meta)
  }

  function startEmptyBlock(offset = body.length) {
    const left = body.slice(0, offset)
    const right = body.slice(offset)
    const before = left.trim() ? '\n'.repeat(Math.max(0, 2 - (left.match(/\n+$/)?.[0].length ?? 0))) : ''
    const after = right.trim() ? '\n'.repeat(Math.max(0, 2 - (right.match(/^\n+/)?.[0].length ?? 0))) : ''
    return editBlock({ start: offset, end: offset, padding: { before, after } }, 0)
  }

  async function editBlock(block: ActiveBlock, start: number, end = start, direction: TextSelection['direction'] = 'none') {
    if (disabled || composing || importingMedia) return
    if (slip) {
      // A run stays read-only until it is applied or discarded.
      if (slipBusy) return
      dropSlip()
    }
    closeSuggester()
    closeMergeSuggest()
    closeCiteSuggest()
    dismissHover()
    unfoldAround(block.start)
    anchor = null
    if (rich && !block.padding) {
      // The attribute line stays outside the editable range; Format edits it.
      const cut = attributeLength(body.slice(block.start, block.end))
      if (cut) {
        block = { start: block.start + cut, end: block.end }
        start = Math.max(0, start - cut)
        end = Math.max(0, end - cut)
      }
    }
    tableEditing = !!rich && !!parseTable(body.slice(block.start, block.end))
    movingFocus = true
    editing = block
    pendingMark = null
    editSession++
    await tick()
    if (editing === block && canvas?.isConnected) {
      canvas.focus({ preventScroll: true })
      canvas.setSelectionRange(start, end, direction)
      lastCanvasCaret = { start, end }
      revealCaret()
    }
    movingFocus = false
  }

  function attributeLength(text: string) {
    let cut = 0
    for (let end = text.indexOf('\n'); end >= 0; end = text.indexOf('\n', cut)) {
      const line = text.slice(cut, end).trim()
      if (!line.startsWith('{') || !parseAttrList(line)) break
      cut = end + 1
    }
    return cut
  }

  // Formatting, insert and Tab actions that change attributes or the dialect.
  // Each is one step in the document's undo history.
  function commit(next: string, nextLayout: unknown) {
    endEdit()
    moveDecorations(documentText, next)
    documentText = next
    if (documentEditor.draft?.document.id === documentId) {
      documentEditor.applyChange({ body: next, layout: nextLayout as Record<string, unknown> })
    } else oninput(next)
  }

  /** The body and layout as dialect 2, with offsets carried over. */
  function asRich(offsets: number[]) {
    if (dialectOf(layout) === 2) return { body, layout, offsets }
    return { ...upgradeWithOffsets(body, offsets), layout: mergePatch(layout ?? {}, { dialect: 2 }) }
  }

  async function tab(shift: boolean) {
    const read = () => {
      const sel = canvas.selectionSnapshot()
      return tabKey({ text: canvas.value, start: sel.start, end: sel.end, shift, composing })
    }
    let action = read()
    if ((action.kind === 'edit' || action.kind === 'indent') && editing && dialectOf(layout) !== 2) {
      const local = readSelection(canvas)
      const next = asRich([editing.start + local.start, editing.start + local.end])
      commit(next.body, next.layout)
      await tick()
      await editAt(next.offsets[0]!, next.offsets[1]!)
      if (!editing || !canvas?.isConnected) return
      action = read()
    }
    if (action.kind === 'edit') replaceText(action.change)
    else if (action.kind === 'select') canvas.setSelectionRange(action.start, action.end)
    else if (action.kind === 'indent' && editing) {
      const local = readSelection(canvas)
      const from = editing.start + local.start
      const indentVal = String(blockAttrs(body, editing.start).indent ?? '')
      const current = parseFloat(indentVal || '0')
      const unit = indentVal.endsWith('pt') ? current / 72 * 25.4 : current
      const mm = Math.max(0, Math.round((unit + action.step * 12.7) * 10) / 10)
      const edit = setBlockAttrs(body, editing.start, { indent: mm ? mm + 'mm' : null })
      if (edit.body === body) return
      commit(edit.body, layout)
      await tick()
      await editAt(from + edit.delta, from + edit.delta + local.end - local.start)
    }
  }

  async function pageBreak() {
    if (!editing || composing || disabled) return
    const next = asRich([editing.end])
    const at = next.offsets[0]!
    const text = '\n\n:::pagebreak'
    commit(next.body.slice(0, at) + text + next.body.slice(at), next.layout)
    await tick()
    await startEmptyBlock(at + text.length)
  }

  async function insertRich(command: RichCommand, at: number) {
    let text = command.text
    if (command.token === 'figure') {
      if (importingMedia || disabled || composing || slip) return
      const startDocId = documentId
      const startBody = body
      importingMedia = true
      mediaError = null
      let path = ''
      try {
        path = await workspace.PickMedia('image')
      } catch {
        mediaError = 'mediaImportError'
        return
      } finally {
        importingMedia = false
      }
      if (!path) return
      if (documentId !== startDocId || body !== startBody || disabled || composing || slip) {
        mediaError = 'mediaEditChanged'
        return
      }
      text = mediaMarkdown(path) + text
    }
    if (disabled || composing || slip) return
    const next = asRich([at])
    let source = next.body
    let offset = next.offsets[0]!
    let note = ''
    if (command.token === 'footnote') {
      const id = nextFootnote(source)
      text = '[^' + id + ']‸'
      note = '\n\n[^' + id + ']: Note'
    }
    const caret = text.indexOf('‸')
    text = text.replace('‸', '')
    if (!command.inline) {
      const before = source.slice(0, offset)
      const after = source.slice(offset)
      const lead = !before || before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
      const trail = after.startsWith('\n\n') ? '' : after.startsWith('\n') ? '\n' : '\n\n'
      source = before + lead + text + trail + after
      offset += lead.length
    } else source = source.slice(0, offset) + text + source.slice(offset)
    commit(source.replace(/\n+$/, '') + note + (note ? '\n' : ''), next.layout)
    await tick()
    if (caret >= 0) await editAt(offset + caret)
  }

  // The Format popover works on a selection, or else on the whole block.
  type FormatTarget = { mode: 'block' | 'selection'; start: number; end: number;
    anchorRect: { top: number; left: number; bottom: number; right: number; width: number; height: number } | null }
  let format = $state.raw<FormatTarget | null>(null)

  function openFormat(blockStart?: number) {
    if (disabled || slip || composing) return
    const selected = liveSelection() ?? (pageRange && pageRange.body === body ? pageRange : null)
    const at = blockStart ?? selected?.start ?? editing?.start ?? lastSelection?.start
    if (at === undefined) return
    const element = bubble ?? (editing && canvas?.isConnected ? canvas.node : blockElement(at))
    const rect = element?.getBoundingClientRect() ?? null
    const range = selected && selected.end > selected.start && blockStart === undefined ? selected : null
    // A block's own offset, past its attribute line, so edits find it again.
    const start = range ? range.start : editing && blockStart === undefined ? editing.start : at
    format = { mode: range ? 'selection' : 'block', start, end: range ? range.end : start, anchorRect: rect }
    void settings.loadSystemFonts()
    endEdit()
  }

  let formatBlockAttrs = $derived.by(() => {
    if (!format) return {}
    const parsedDoc = !editing && richPage?.doc.dialect === 2 ? richPage.doc : undefined
    return blockAttrs(body, format.start, parsedDoc)
  })
  let formatAttrs = $derived.by(() => {
    if (!format) return {}
    const own = formatBlockAttrs
    if (format.mode === 'block') return own
    const span = spanAt(body, format.start, format.end)
    return { ...Object.fromEntries(Object.entries(own).filter(([key]) => paragraphKeys.has(key))),
      ...(span ? attrObject(body.slice(span.textEnd + 1, span.end)) : {}) }
  })
  let formatStyles = $derived(format
    ? Object.values(typography.styles)
    : [])

  function applyFormat(patch: AttrPatch, layoutPatch?: (attrs: Record<string, unknown>) => Record<string, unknown>) {
    const target = format
    if (!target || disabled) return
    const next = asRich([target.start, target.end])
    const [start, end] = next.offsets as [number, number]
    const parsedDoc = !editing && richPage?.doc.dialect === 2 && next.body === body ? richPage.doc : undefined
    const nextLayout = layoutPatch ? mergePatch(next.layout ?? {}, layoutPatch(blockAttrs(next.body, start, parsedDoc))) : next.layout
    if (target.mode === 'selection') {
      const edit = setSpanAttrs(next.body, start, end, patch)
      commit(edit.body, nextLayout)
      format = { ...target, start: edit.start, end: edit.end }
    } else {
      const edit = setBlockAttrs(next.body, start, patch, parsedDoc)
      commit(edit.body, nextLayout)
      const moved = edit.at <= start ? Math.max(edit.at, start + edit.delta) : start
      format = { ...target, start: moved, end: moved }
    }
  }

  function applyBlockFormat(patch: AttrPatch) {
    const target = format
    if (!target || disabled) return
    const next = asRich([target.start, target.end])
    const [start, end] = next.offsets as [number, number]
    const parsedDoc = !editing && richPage?.doc.dialect === 2 && next.body === body ? richPage.doc : undefined
    const edit = setBlockAttrs(next.body, start, patch, parsedDoc)
    commit(edit.body, next.layout)
    if (target.mode === 'selection') {
      const shift = edit.at <= start ? edit.delta : 0
      const nextStart = Math.max(0, start + shift)
      format = { ...target, start: nextStart, end: Math.max(nextStart, end + shift) }
    } else {
      const moved = edit.at <= start ? Math.max(edit.at, start + edit.delta) : start
      format = { ...target, start: moved, end: moved }
    }
  }

  /** Moves a block's or selection's direct formatting into a named style. */
  function saveStyle(name: string, created: boolean) {
    if (!format) return
    const selection = format.mode === 'selection'
    const own = Object.entries(formatAttrs).filter(([key]) =>
      key !== 'id' && key !== 'style' && (!selection || !paragraphKeys.has(key)))
    const typed = (value: unknown) => typeof value === 'string' && /^\d+(\.\d+)?$/.test(value) ? Number(value) : value
    const props = Object.fromEntries(own.map(([key, value]) => [key, typed(value)]))
    const basedOn = typeof formatAttrs.style === 'string' && formatAttrs.style ? formatAttrs.style : 'Normal'
    const styleDef = created
      ? (selection
          ? { type: 'character', ...(basedOn !== 'Normal' ? { basedOn } : {}), ...props }
          : { basedOn, ...props })
      : props
    applyFormat({ ...Object.fromEntries(own.map(([key]) => [key, null])), style: name },
      () => ({ styles: { [name]: styleDef } }))
  }

  function handleUndoRedoKey(event: KeyboardEvent, fromCanvas: boolean): boolean {
    if (event.defaultPrevented || event.isComposing || composing || event.keyCode === 229 ||
        !(event.metaKey || event.ctrlKey) || event.altKey) return false
    const key = event.key.toLowerCase()
    const isUndo = key === 'z' && !event.shiftKey
    const isRedo = (key === 'z' && event.shiftKey) || (key === 'y' && !event.shiftKey)
    if (!isUndo && !isRedo) return false
    if (!fromCanvas) {
      if (!writingBody?.offsetParent) return false
      const target = event.target instanceof Element ? event.target : null
      if (target?.closest('dialog, [popover], .inline-slip, .bottom-chat')) return false
      const inDocField = target === canvas?.node || !!target?.closest('[data-doc-title], .writing-table')
      const inOtherField = !!target?.closest('input:not([type=checkbox], [type=color]), textarea, [contenteditable]')
      if (inOtherField && !inDocField) return false
    }
    event.preventDefault()
    if (!disabled && !slipBusy) {
      if (isRedo) documentEditor.redo()
      else documentEditor.undo()
    }
    return true
  }

  function documentShortcut(event: KeyboardEvent) {
    if (event.defaultPrevented || event.isComposing || composing || !(event.metaKey || event.ctrlKey) || event.altKey ||
        !writingBody?.offsetParent) return
    const key = event.key.toLowerCase()
    const target = event.target instanceof Element ? event.target : null
    if (key === 'f' && event.shiftKey) {
      if (!target || !(writingBody.contains(target) || target === document.body)) return
      event.preventDefault()
      openFormat(editing ? undefined : Number(target.closest<HTMLElement>('[data-block-start]')?.dataset.blockStart ?? lastSelection?.start))
    } else if (key === 'z' || key === 'y') {
      handleUndoRedoKey(event, false)
    }
  }

  // Plugins read and edit the canvas through this bridge. The last selection
  // is kept so a plugin panel or button that takes focus can still act on it.
  let lastSelection: { start: number; end: number; body: string } | null = null

  function liveSelection(): EditorSelection | null {
    if (!editing || slip || composing || !canvas?.isConnected) return null
    const local = readSelection(canvas)
    return { start: editing.start + local.start, end: editing.start + local.end, text: local.text }
  }

  function pluginSelection(): EditorSelection | null {
    if (slip) return null
    const live = liveSelection()
    if (live) return live
    if (!editing && pageRange && pageRange.body === body) {
      const { start, end } = pageRange
      return { start, end, text: body.slice(start, end) }
    }
    if (!lastSelection || lastSelection.body !== body) return null
    const { start, end } = lastSelection
    return { start, end, text: body.slice(start, end) }
  }

  function pluginReplace(start: number, end: number, text: string) {
    if (disabled || slip || composing || importingMedia || !Number.isInteger(start) || !Number.isInteger(end) ||
        start < 0 || end < start || end > body.length) return false
    if (start === end && !text) return true
    if (editing && canvas?.isConnected && !disabled && start >= editing.start && end <= editing.end) {
      // Inside the block being edited, the change joins the native undo history.
      const offset = editing.start
      replaceText({ start: start - offset, end: end - offset, text, from: text.length, to: text.length })
      return true
    }
    const next = body.slice(0, start) + text + body.slice(end)
    endEdit()
    updateDocument(next)
    lastSelection = { start: start + text.length, end: start + text.length, body: next }
    return true
  }

  // Words selected across rendered blocks, as one document range.
  let pageRange = $state.raw<{ start: number; end: number; body: string } | null>(null)

  function allBlocks() {
    return markdownBlocks(body, references, rich)
  }

  function blockType(token: Token) {
    return token.type === 'blockquote' ? 'quote' : token.type
  }

  function pluginBlocks(): EditorBlock[] {
    return allBlocks().map((block, index) => ({ index, type: blockType(block.token), start: block.start, end: block.end, text: block.raw }))
  }

  function pluginActiveBlock(): EditorBlock | null {
    const at = pluginSelection()?.start ?? editing?.start
    if (at === undefined) return null
    return pluginBlocks().find(block => block.start <= at && block.end >= at) ?? null
  }

  function pluginSelections(): EditorSelection[] {
    const selection = pluginSelection()
    if (!selection) return []
    const parts = pluginBlocks().filter(block => block.start < selection.end && block.end > selection.start)
    if (parts.length < 2) return [selection]
    return parts.map(block => {
      const start = Math.max(block.start, selection.start)
      const end = Math.min(block.end, selection.end)
      return { start, end, text: body.slice(start, end) }
    })
  }

  function scrollToOffset(offset: number) {
    if (!Number.isInteger(offset) || offset < 0 || offset > body.length) return false
    const all = allBlocks()
    const block = all.find(item => item.start <= offset && item.end >= offset) ?? all.find(item => item.start >= offset) ?? all.at(-1)
    if (!block) return false
    void focusBlock(block.start, true)
    return true
  }

  function headingSlug(text: string) {
    return text.trim().toLowerCase().replace(/[^\p{L}\p{M}\p{N}\s-]/gu, '').replace(/\s+/g, '-')
  }

  function scrollToHeading(heading: string) {
    if (typeof heading !== 'string' || !heading.trim()) return false
    const wanted = heading.trim().replace(/^#+\s*/, '')
    const label = wanted.toLowerCase()
    const slug = headingSlug(wanted.replace(/^#/, ''))
    const found = allBlocks().find(block => {
      if (block.token.type !== 'heading') return false
      const text = (block.token as Tokens.Heading).text.replace(/[*_~=`]/g, '').trim()
      return text.toLowerCase() === label || headingSlug(text) === slug
    })
    if (!found) return false
    void focusBlock(found.start, true)
    return true
  }

  function runPluginSelection(action: SelectionActionEntry) {
    const selection = liveSelection()
    if (!selection || selection.start === selection.end || disabled) return
    plugins.runSelectionAction(action, selection)
  }

  function endEdit() {
    const selection = liveSelection()
    if (selection) lastSelection = { start: selection.start, end: selection.end, body }
    closeSuggester()
    closeMergeSuggest()
    closeCiteSuggest()
    anchor = null
    selectionTop = null
    editing = null
    lastCanvasCaret = null
  }

  async function exitBlock() {
    const start = editing?.start
    endEdit()
    await tick()
    const target = blockElement(start)
      ?? writingBody?.querySelector<HTMLElement>('.writing-append')
    target?.focus({ preventScroll: true })
  }

  async function checkBlur() {
    await tick()
    const focus = document.activeElement
    if (!movingFocus && !composing && !importingMedia &&
      focus !== canvas?.node && !bubble?.contains(focus) && !focus?.closest('.context-menu, .document-formats')) endEdit()
    queuePosition()
  }

  function interactive(target: EventTarget | null) {
    return target instanceof Element && !!target.closest('a, audio, video')
  }

  function clickBlock(event: MouseEvent, block: BlockRange) {
    const selection = window.getSelection()
    if (interactive(event.target) || (selection && !selection.isCollapsed && !canvas?.node.contains(selection.anchorNode))) return
    const range = document.caretRangeFromPoint(event.clientX, event.clientY)
    const raw = body.slice(block.start, block.end)
    let at = raw.length
    if (range && event.currentTarget instanceof HTMLElement) {
      const { nodes, text } = renderedText(event.currentTarget)
      const index = nodes.indexOf(range.startContainer as Text)
      if (index >= 0) {
        const pos = nodes.slice(0, index).reduce((total, node) => total + node.length, range.startOffset)
        const cut = rich ? attributeLength(raw) : 0
        const offsets = visibleOffsets(raw.slice(cut), text)
        const left = offsets.get(pos - 1)
        at = cut + (range.startOffset === nodes[index].length && left != null ? left + 1 : offsets.get(pos) ?? raw.length - cut)
      }
    }
    void editBlock(block, at)
  }

  function blockKey(event: KeyboardEvent) {
    if (!editing || event.shiftKey || event.altKey) return false
    const { start, end } = canvas.selectionSnapshot()
    const text = canvas.value
    if (start !== end) return false
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      const up = event.key === 'ArrowUp'
      const neighbor = up ? previousBlocks.at(-1) : nextBlocks[0]
      const current = caretRect(start)
      const edge = caretRect(up ? 0 : text.length)
      if (!neighbor || !current || !edge || Math.abs(current.top - edge.top) > 2) return false
      event.preventDefault()
      const offset = up ? 0 : editing.end
      void editBlock({ start: offset + neighbor.start, end: offset + neighbor.end }, up ? neighbor.raw.length : 0)
      return true
    }
    if (event.key === 'Enter' && !event.repeat) {
      const token = markdownBlocks(text).at(-1)?.token
      const singleLineBlock = token?.type === 'heading' || token?.type === 'hr'
      const paragraphBreak = token?.type === 'paragraph' && canvas.atEnd(start)
        || (token?.type === 'list' || token?.type === 'blockquote') && start === text.length && text.endsWith('\n')
      if (singleLineBlock || paragraphBreak) {
        event.preventDefault()
        void startEmptyBlock(editing.end)
        return true
      }
    }
    if (event.key === 'Backspace' && start === 0) {
      const previous = previousBlocks.at(-1)
      if (!previous) return false
      event.preventDefault()
      // Never swallow an attribute line or a container fence between two rich blocks.
      if (editing.padding || (rich && body.slice(previous.end, editing.start).trim())) void editBlock(previous, previous.raw.length)
      else {
        const start = previous.start
        const end = previous.end + text.length
        updateDocument(body.slice(0, previous.end) + text + suffix)
        void editBlock({ start, end }, previous.raw.length)
      }
      return true
    }
    return false
  }
  // Defer an empty inline mark until its first character, so toggling Bold
  // never inserts an empty Markdown delimiter pair into the document.
  let pendingMark: { at: number; format: Format } | null = null
  function commitCanvasInput() {
    const mark = pendingMark
    pendingMark = null
    const before = canvas.value
    canvas.commitInput()
    if (!mark) return
    const change = diffEdit(before, canvas.value)
    if (!change || change.start !== mark.at || change.oldEnd !== mark.at || change.newEnd <= mark.at) return
    const text = canvas.value.slice(mark.at, change.newEnd)
    const edit = formatSelection(canvas.value, { start: mark.at, end: change.newEnd, text, direction: 'none' }, mark.format)
    canvas.setRangeText(edit.text, edit.start, edit.end)
    canvas.setSelectionRange(edit.start + edit.to, edit.start + edit.to)
  }


  function input(event: Event) {
    const { inputType, isComposing } = event as InputEvent
    if (composing || isComposing) return
    commitCanvasInput()
    literalSlash = null
    const blockStart = editing?.start ?? 0
    const beforeCaret = lastCanvasCaret
    const afterSel = canvas.selectionSnapshot()
    const afterStart = afterSel.start
    const afterEnd = afterSel.end
    const isDiscrete = inputType === 'insertFromPaste' || inputType === 'insertFromDrop'
    const isLineBreak = inputType === 'insertLineBreak' || inputType === 'insertParagraph'
    const key = isDiscrete ? ''
      : inputType?.startsWith('delete') ? `typing:delete:${editSession}`
      : inputType?.startsWith('insert') ? `typing:insert:${editSession}`
      : ''
    acceptInput(canvas.value, {
      key,
      boundary: isLineBreak,
      activeBlock: editing?.start ?? null,
      beforeCaretStart: beforeCaret ? blockStart + beforeCaret.start : blockStart + afterStart,
      beforeCaretEnd: beforeCaret ? blockStart + beforeCaret.end : blockStart + afterEnd,
      caretStart: blockStart + afterStart,
      caretEnd: blockStart + afterEnd,
    })
    lastCanvasCaret = { start: afterStart, end: afterEnd }
    if (inputType === 'insertFromPaste' || inputType === 'insertFromDrop') alignBlockToCaret()
    else if (inputType?.startsWith('insert')) applyInputRule()
    refreshSuggester()
    refreshMergeSuggest()
    refreshCiteSuggest()
    queuePosition()
  }

  // Plugin suggesters: a list under the caret while the writer types after a
  // trigger such as [[ or @. It never opens while an IME is composing or
  // while editing is paused, and it takes only the keys that steer the list.
  type OpenSuggester = {
    entry: SuggesterEntry; match: SuggesterMatch; context: SuggesterContext
    items: SuggestionItem[]; active: number; anchor: CaretAnchor; session: number
  }
  let suggester = $state.raw<OpenSuggester | null>(null)
  let suggesterRequest = 0
  const hintId = 'canvas-hint-' + Math.random().toString(36).slice(2, 8)
  const suggesterId = 'plugin-suggester-' + Math.random().toString(36).slice(2, 8)

  function closeSuggester() {
    suggesterRequest++
    if (suggester) suggester = null
  }

  function refreshSuggester() {
    if (!plugins.suggesters.length) return closeSuggester()
    if (composing || disabled || slip || !editing || !canvas?.isConnected) return closeSuggester()
    const { start: caret, end } = canvas.selectionSnapshot()
    if (caret !== end) return closeSuggester()
    const context: SuggesterContext = { documentId, offset: editing.start + caret, before: canvas.value.slice(0, caret),
      blockStart: editing.start }
    const found = plugins.matchSuggester(context, { isComposing: composing })
    if (!found) return closeSuggester()
    const request = ++suggesterRequest
    const session = editSession
    void plugins.suggestions(found.entry, found.match.query, context).then(async items => {
      // The caret is measured against the text as it shows after this input.
      await tick()
      if (request !== suggesterRequest || composing || session !== editSession || !canvas?.isConnected) return
      const rect = items.length ? caretRect(canvas.selectionEnd) : null
      suggester = rect ? { ...found, context, items, session, anchor: { x: rect.left, top: rect.top, bottom: rect.bottom },
        active: Math.min(suggester?.entry === found.entry ? suggester.active : 0, items.length - 1) } : null
    })
  }

  function pickSuggestion(index: number) {
    const open = suggester
    const item = open?.items[index]
    closeSuggester()
    if (!open || !item || disabled || composing) return
    const { session, match } = open
    plugins.selectSuggestion(open.entry, item, open.context, match, text => {
      // The block being typed must still be the one the list opened in.
      if (disabled || composing || session !== editSession || !editing || !canvas?.isConnected) return false
      const start = match.start - editing.start
      const end = canvas.selectionEnd
      if (start < 0 || start > end) return false
      replaceText({ start, end, text, from: text.length, to: text.length })
      return true
    }, { isComposing: composing })
  }

  /** Steers the open list. True when the key was the list's. */
  function suggesterKey(event: KeyboardEvent) {
    const open = suggester
    if (!open || event.metaKey || event.ctrlKey || event.altKey) return false
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      const step = event.key === 'ArrowDown' ? 1 : -1
      suggester = { ...open, active: (open.active + step + open.items.length) % open.items.length }
    } else if (event.key === 'Enter' || event.key === 'Tab') {
      if (event.shiftKey) return false
      pickSuggestion(open.active)
    } else if (event.key === 'Escape') {
      closeSuggester()
      closeMergeSuggest()
    } else {
      // Moving the caret away leaves the list behind.
      if (['ArrowLeft', 'ArrowRight', 'Home', 'End', 'PageUp', 'PageDown'].includes(event.key)) closeSuggester()
      return false
    }
    event.preventDefault()
    return true
  }

  // Built-in `{{` merge-field autocomplete: suggests fields already used in the
  // draft and columns from the document's bound spreadsheet (fetched lazily once).
  type MergeSuggestItem = { name: string; detail: string; icon: string }
  type OpenMergeSuggest = {
    from: number; query: string; items: MergeSuggestItem[]; active: number; anchor: CaretAnchor; session: number
  }
  let mergeSuggest = $state.raw<OpenMergeSuggest | null>(null)
  let mergeSuggestRequest = 0
  let mergeSuggestDismissed: { from: number; blockStart: number } | null = null
  let boundSheetHeaders = $state.raw<string[] | null>(null)
  let boundSheetDocId = ''
  let boundSheetVersion = -1
  let boundSheetFetchedAt = 0
  let boundSheetSeq = 0
  let boundSheetPendingKey = ''
  const BOUND_SHEET_TTL_MS = 5_000
  const mergeSuggestId = 'merge-suggester-' + Math.random().toString(36).slice(2, 8)
  const effectiveDocVersion = $derived(
    documentVersion || (documentEditor.draft?.document.id === documentId ? documentEditor.draft.document.version : 0),
  )

  function invalidateBoundSheetHeaders() {
    boundSheetSeq++
    boundSheetHeaders = null
    boundSheetVersion = -1
    boundSheetFetchedAt = 0
    boundSheetPendingKey = ''
  }

  $effect(() => {
    const id = documentId
    const ver = effectiveDocVersion
    untrack(() => {
      if (boundSheetDocId !== id) {
        invalidateBoundSheetHeaders()
        boundSheetDocId = id
        mergeSuggestDismissed = null
        closeMergeSuggest()
      } else if (boundSheetVersion !== -1 && boundSheetVersion !== ver) {
        invalidateBoundSheetHeaders()
      }
    })
  })

  let cachedMergeFields: { key: string; fields: ReturnType<typeof extractDraftMergeFields> } | null = null

  function closeMergeSuggest() {
    mergeSuggestRequest++
    cachedMergeFields = null
    if (mergeSuggest) mergeSuggest = null
  }

  function ensureBoundSheetHeaders() {
    if (!documentId) return
    const reqDoc = documentId
    const reqVer = effectiveDocVersion
    const fresh = boundSheetDocId === reqDoc
      && boundSheetVersion === reqVer
      && Date.now() - boundSheetFetchedAt < BOUND_SHEET_TTL_MS
    if (fresh) return
    const key = `${reqDoc}:${reqVer}`
    if (boundSheetPendingKey === key) return
    const seq = ++boundSheetSeq
    boundSheetPendingKey = key
    void inspectMailMerge({ documentId: reqDoc })
      .then(res => {
        if (seq !== boundSheetSeq || documentId !== reqDoc) return
        boundSheetDocId = reqDoc
        boundSheetVersion = reqVer
        boundSheetFetchedAt = Date.now()
        boundSheetHeaders = res?.headers ?? []
        refreshMergeSuggest()
      })
      .catch(() => {
        if (seq !== boundSheetSeq || documentId !== reqDoc) return
        boundSheetDocId = reqDoc
        boundSheetVersion = -1
        boundSheetFetchedAt = Date.now()
        boundSheetHeaders = []
      })
      .finally(() => {
        if (seq === boundSheetSeq) boundSheetPendingKey = ''
      })
  }

  function buildMergeSuggestions(query: string, triggerFrom?: number): MergeSuggestItem[] {
    const q = query.trim().toLowerCase()
    const seen = new Map<string, MergeSuggestItem>()
    for (const header of boundSheetHeaders ?? []) {
      const name = header.trim()
      if (!name) continue
      const key = name.toLowerCase()
      if (!seen.has(key)) seen.set(key, { name, detail: 'Sheet column', icon: 'Sheet' })
    }
    const currentLayout = stableLayout
    const cacheKey = `${documentId}:${editSession}:${triggerFrom ?? -1}:${layoutRevision}:${resolvedDocumentDirection}`
    let draftFields: ReturnType<typeof extractDraftMergeFields>
    if (cachedMergeFields && cachedMergeFields.key === cacheKey) {
      draftFields = cachedMergeFields.fields
    } else {
      const layoutJSON = currentLayout ? JSON.stringify(currentLayout) : null
      draftFields = extractDraftMergeFields(body, layoutJSON, resolvedDocumentDirection)
      cachedMergeFields = { key: cacheKey, fields: draftFields }
    }
    for (const field of draftFields) {
      const name = field.name.trim()
      if (!name) continue
      const key = name.toLowerCase()
      const existing = seen.get(key)
      if (existing) {
        existing.detail = 'Sheet · In document'
      } else {
        seen.set(key, { name, detail: 'In document', icon: 'Braces' })
      }
    }
    const items = [...seen.values()]
    return q ? items.filter(item => item.name.toLowerCase().includes(q)) : items
  }

  function refreshMergeSuggest() {
    if (composing || disabled || slip || !editing || !canvas?.isConnected) {
      return closeMergeSuggest()
    }
    const { start: caret, end } = canvas.selectionSnapshot()
    if (caret !== end) return closeMergeSuggest()
    const trigger = detectMergeTrigger(canvas.value, caret)
    if (!trigger) {
      mergeSuggestDismissed = null
      return closeMergeSuggest()
    }
    if (mergeSuggestDismissed && mergeSuggestDismissed.blockStart === editing.start && mergeSuggestDismissed.from === trigger.from) {
      return closeMergeSuggest()
    }
    mergeSuggestDismissed = null
    ensureBoundSheetHeaders()
    const items = buildMergeSuggestions(trigger.query, trigger.from)
    if (!items.length) return closeMergeSuggest()
    const request = ++mergeSuggestRequest
    const session = editSession
    void tick().then(() => {
      if (request !== mergeSuggestRequest || composing || session !== editSession || !canvas?.isConnected) return
      const rect = caretRect(canvas.selectionEnd)
      mergeSuggest = rect
        ? {
            from: trigger.from,
            query: trigger.query,
            items,
            session,
            anchor: { x: rect.left, top: rect.top, bottom: rect.bottom },
            active: Math.min(mergeSuggest && mergeSuggest.from === trigger.from ? mergeSuggest.active : 0, items.length - 1),
          }
        : null
    })
  }

  function syncMergeSuggestAtCaret() {
    if (!editing || !canvas?.isConnected || composing || disabled || slip) {
      closeMergeSuggest()
      return
    }
    const { start: caret, end } = canvas.selectionSnapshot()
    if (caret !== end || !detectMergeTrigger(canvas.value, caret)) {
      closeMergeSuggest()
      return
    }
    if (mergeSuggest) refreshMergeSuggest()
  }

  function handleCanvasCaretMove() {
    rememberCanvasCaret()
    queuePosition()
    syncMergeSuggestAtCaret()
    syncCiteSuggestAtCaret()
  }

  function pickMergeSuggestion(index: number) {
    const open = mergeSuggest
    const item = open?.items[index]
    closeMergeSuggest()
    if (!open || !item || disabled || composing || open.session !== editSession || !editing || !canvas?.isConnected) {
      return
    }
    const caret = canvas.selectionEnd
    if (canvas.selectionStart !== caret || open.from < 0 || open.from > caret) return
    const liveTrigger = detectMergeTrigger(canvas.value, caret)
    if (!liveTrigger || liveTrigger.from !== open.from) return
    const completed = applyMergeCompletion(canvas.value, liveTrigger.from, caret, item.name)
    const consumeEnd = canvas.value.startsWith('}}', caret) ? caret + 2 : caret
    const inserted = completed.text.slice(liveTrigger.from, completed.caret)
    replaceText({ start: liveTrigger.from, end: consumeEnd, text: inserted, from: inserted.length, to: inserted.length })
  }

  function mergeSuggestKey(event: KeyboardEvent) {
    const open = mergeSuggest
    if (!open || event.metaKey || event.ctrlKey || event.altKey) return false
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      const step = event.key === 'ArrowDown' ? 1 : -1
      mergeSuggest = { ...open, active: (open.active + step + open.items.length) % open.items.length }
    } else if (event.key === 'Enter' || event.key === 'Tab') {
      if (event.shiftKey) return false
      pickMergeSuggestion(open.active)
    } else if (event.key === 'Escape') {
      mergeSuggestDismissed = { from: open.from, blockStart: editing?.start ?? 0 }
      closeMergeSuggest()
    } else {
      if (['ArrowLeft', 'ArrowRight', 'Home', 'End', 'PageUp', 'PageDown'].includes(event.key)) closeMergeSuggest()
      return false
    }
    event.preventDefault()
    return true
  }

  // Built-in `[@` citation autocomplete + live formatted citation/bibliography
  // rendering in Editing mode from the open document's meta.citations library.
  type OpenCiteSuggest = {
    trigger: CitationTrigger
    items: Reference[]
    active: number
    anchor: CaretAnchor
    session: number
  }
  type LoadedDocCitations = {
    documentId: string
    version: number
    library: Library
    style: StyleID
    locale: string
    key: string
  }
  let citeSuggest = $state.raw<OpenCiteSuggest | null>(null)
  let citeSuggestRequest = 0
  let citeSuggestDismissed: { from: number; blockStart: number } | null = null
  let fetchedDocCitations = $state.raw<LoadedDocCitations | null>(null)
  let activeDocCitations = $derived<CitationRenderConfig | null>(citations !== undefined ? citations : fetchedDocCitations)
  let docCitationsCache = $derived<Reference[] | null>(activeDocCitations ? activeDocCitations.library.items : null)
  let hasCitationSyntax = $derived(
    body.includes('[@') || body.includes('[+@') || body.includes('[-@') || body.includes(':::bibliography'),
  )
  let docCitationsDocId = ''
  let docCitationsVersion = -1
  let docCitationsFetchedAt = 0
  let docCitationsSeq = 0
  let docCitationsPendingKey = ''
  const DOC_CITATIONS_TTL_MS = 5_000
  const citeSuggestId = 'cite-suggester-' + Math.random().toString(36).slice(2, 8)

  function invalidateDocCitations(clearData = false) {
    docCitationsSeq++
    if (clearData) fetchedDocCitations = null
    docCitationsVersion = -1
    docCitationsFetchedAt = 0
    docCitationsPendingKey = ''
  }

  $effect(() => {
    const id = documentId
    const ver = effectiveDocVersion
    const hasCites = hasCitationSyntax
    const external = citations !== undefined
    untrack(() => {
      if (external) return
      if (docCitationsDocId !== id) {
        invalidateDocCitations(true)
        docCitationsDocId = id
        citeSuggestDismissed = null
        closeCiteSuggest()
        if (id) ensureDocCitations(true)
      } else if (id && docCitationsVersion !== -1 && docCitationsVersion !== ver) {
        // Keep existing citations visible while refreshing in the background (no raw [@key] flicker).
        invalidateDocCitations(false)
        ensureDocCitations(true)
      } else if (id && hasCites && !fetchedDocCitations) {
        ensureDocCitations(false)
      }
    })
  })

  function closeCiteSuggest() {
    citeSuggestRequest++
    if (citeSuggest) citeSuggest = null
  }

  function ensureDocCitations(force = false) {
    if (!documentId || citations !== undefined) return
    const reqDoc = documentId
    const reqVer = effectiveDocVersion
    const fresh = !force
      && docCitationsDocId === reqDoc
      && docCitationsVersion === reqVer
      && Date.now() - docCitationsFetchedAt < DOC_CITATIONS_TTL_MS
    if (fresh) return
    const key = `${reqDoc}:${reqVer}:${force ? 'f' : 'n'}`
    if (!force && docCitationsPendingKey === `${reqDoc}:${reqVer}:n`) return
    const seq = ++docCitationsSeq
    docCitationsPendingKey = key
    void getDocumentCitations(reqDoc)
      .then(res => {
        if (seq !== docCitationsSeq || documentId !== reqDoc) return
        docCitationsDocId = reqDoc
        docCitationsVersion = reqVer
        docCitationsFetchedAt = Date.now()
        const library: Library = res?.library ?? { version: 1, items: [] }
        const style: StyleID = res?.style ?? 'apa7'
        const locale = res?.locale ?? 'auto'
        const nextKey = JSON.stringify({ style, locale, items: library.items })
        if (!fetchedDocCitations || fetchedDocCitations.documentId !== reqDoc || fetchedDocCitations.key !== nextKey) {
          fetchedDocCitations = {
            documentId: reqDoc,
            version: res?.version || reqVer,
            library,
            style,
            locale,
            key: nextKey,
          }
        }
        refreshCiteSuggest()
      })
      .catch(() => {
        if (seq !== docCitationsSeq || documentId !== reqDoc) return
        docCitationsDocId = reqDoc
        docCitationsVersion = -1
        docCitationsFetchedAt = Date.now()
      })
      .finally(() => {
        if (seq === docCitationsSeq) docCitationsPendingKey = ''
      })
  }

  function refreshCiteSuggest() {
    if (composing || disabled || slip || !editing || !canvas?.isConnected) {
      return closeCiteSuggest()
    }
    const { start: caret, end } = canvas.selectionSnapshot()
    if (caret !== end) return closeCiteSuggest()
    const trigger = detectCitationTrigger(canvas.value, caret)
    if (!trigger) {
      citeSuggestDismissed = null
      return closeCiteSuggest()
    }
    if (citeSuggestDismissed && citeSuggestDismissed.blockStart === editing.start && citeSuggestDismissed.from === trigger.from) {
      return closeCiteSuggest()
    }
    citeSuggestDismissed = null
    ensureDocCitations()
    const refs = docCitationsCache ?? []
    const items = filterCitationReferences(refs, trigger.query)
    if (!items.length) return closeCiteSuggest()
    const request = ++citeSuggestRequest
    const session = editSession
    void tick().then(() => {
      if (request !== citeSuggestRequest || composing || session !== editSession || !canvas?.isConnected) return
      const rect = caretRect(canvas.selectionEnd)
      citeSuggest = rect
        ? {
            trigger,
            items,
            session,
            anchor: { x: rect.left, top: rect.top, bottom: rect.bottom },
            active: Math.min(citeSuggest && citeSuggest.trigger.from === trigger.from ? citeSuggest.active : 0, items.length - 1),
          }
        : null
    })
  }

  function syncCiteSuggestAtCaret() {
    if (!editing || !canvas?.isConnected || composing || disabled || slip) {
      closeCiteSuggest()
      return
    }
    const { start: caret, end } = canvas.selectionSnapshot()
    if (caret !== end || !detectCitationTrigger(canvas.value, caret)) {
      closeCiteSuggest()
      return
    }
    if (citeSuggest) refreshCiteSuggest()
  }

  function pickCiteSuggestion(index: number) {
    const open = citeSuggest
    const item = open?.items[index]
    closeCiteSuggest()
    if (!open || !item || disabled || composing || open.session !== editSession || !editing || !canvas?.isConnected) {
      return
    }
    const caret = canvas.selectionEnd
    if (canvas.selectionStart !== caret || open.trigger.from < 0 || open.trigger.from > caret) return
    const liveTrigger = detectCitationTrigger(canvas.value, caret)
    if (!liveTrigger || liveTrigger.from !== open.trigger.from) return
    const applied = applyCitationCompletion(canvas.value, liveTrigger, caret, item.id)
    replaceText({
      start: applied.start,
      end: applied.end,
      text: applied.insertion,
      from: applied.insertion.length,
      to: applied.insertion.length,
    })
  }

  function citeSuggestKey(event: KeyboardEvent) {
    const open = citeSuggest
    if (!open || event.metaKey || event.ctrlKey || event.altKey) return false
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      const step = event.key === 'ArrowDown' ? 1 : -1
      citeSuggest = { ...open, active: (open.active + step + open.items.length) % open.items.length }
    } else if (event.key === 'Enter' || event.key === 'Tab') {
      if (event.shiftKey) return false
      pickCiteSuggestion(open.active)
    } else if (event.key === 'Escape') {
      citeSuggestDismissed = { from: open.trigger.from, blockStart: editing?.start ?? 0 }
      closeCiteSuggest()
    } else {
      if (['ArrowLeft', 'ArrowRight', 'Home', 'End', 'PageUp', 'PageDown'].includes(event.key)) closeCiteSuggest()
      return false
    }
    event.preventDefault()
    return true
  }

  // Plugin input rules expand the text before the caret as it is typed. They
  // never run while an IME is composing.
  function applyInputRule() {
    if (composing || !plugins.inputRules.length || !canvas?.isConnected) return
    const { selectionStart: caret, selectionEnd: end } = canvas
    if (caret !== end) return
    const before = canvas.value.slice(0, caret)
    const match = plugins.matchInputRule(before)
    if (!match || match.start < 0 || match.start > caret || before.slice(match.start) === match.text) return
    replaceText({ start: match.start, end: caret, text: match.text, from: match.text.length, to: match.text.length })
  }

  function alignBlockToCaret() {
    if (!editing || !canvas || document.activeElement !== canvas?.node) return
    const { start, end, direction } = readSelection(canvas)
    if (start !== end && !canvas.value.includes('\n')) return
    const parts = markdownBlocks(canvas.value, undefined, rich)
    if (!parts.length || parts.length === 1 && parts[0].end === canvas.value.length) return
    const offset = editing.start
    const block = parts.find(item => item.start <= start && item.end >= end)
    if (block) void editBlock({ start: offset + block.start, end: offset + block.end }, start - block.start, end - block.start, direction)
    else if (start === end) void startEmptyBlock(offset + start)
  }

  // A slash opens the actions on an empty line only. Mid-sentence, and while
  // an IME is composing, it is an ordinary character.
  function beforeInput(event: InputEvent) {
    rememberCanvasCaret()
    if (!composing && !event.isComposing && (event.inputType === 'insertParagraph' || event.inputType === 'insertLineBreak')) {
      event.preventDefault()
      insertAtCaret('\n')
      return
    }
    if (event.isComposing || composing || event.inputType !== 'insertText' || event.data !== '/' || !editing) return
    const { selectionStart: start, selectionEnd: end } = canvas
    if (!slashOpensActions(canvas.value, start, end, false)) return
    if (literalSlash && literalSlash.offset === editing.start + start && literalSlash.body === body) {
      literalSlash = null
      return
    }
    event.preventDefault()
    openFromCanvas(true)
  }

  function keydown(event: KeyboardEvent) {
    rememberCanvasCaret()
    if (event.isComposing || composing) return
    if (citeSuggestKey(event)) return
    if (mergeSuggestKey(event)) return
    if (suggesterKey(event)) return
    if (shouldDismissHoverOnKeydown(event)) dismissHover()
    if (handleUndoRedoKey(event, true)) return
    // Plugin keymaps come before Edzet's block keys, never during IME
    // composition or while editing is paused, and never for Edzet's own chords.
    if (plugins.keymaps.length && !disabled && plugins.runKeymaps(event, {
      documentId,
      get selection() { return liveSelection() },
      get block() { return pluginActiveBlock() },
    }, { isComposing: composing })) {
      event.preventDefault()
      return
    }
    if (event.key === 'Escape') {
      event.preventDefault()
      void exitBlock()
      return
    }
    if (event.key === 'Tab' && !(event.metaKey || event.ctrlKey || event.altKey) && !disabled) {
      event.preventDefault()
      void tab(event.shiftKey)
      return
    }
    if (event.key === 'Enter' && (event.metaKey || event.ctrlKey) && !event.shiftKey && !event.altKey) {
      event.preventDefault()
      if (!event.repeat) void pageBreak()
      return
    }
    if (!(event.metaKey || event.ctrlKey || event.altKey)) {
      blockKey(event)
      return
    }
    // The window handler opens the inline actions.
    if (event.altKey || isActionsShortcut(event)) return
    const key = event.key.toLowerCase()
    const format = shortcuts[(event.shiftKey ? 'shift+' : '') + key]
    if (format) {
      event.preventDefault()
      if (!event.repeat) formatText(format)
    }
  }

  // A rendered selection can enter the same block editor used by keyboard shortcuts.
  // Never apply block markers across layout attributes or separate table cells.
  const selectedBlock = $derived(!editing && pageRange?.body === body
    ? previousBlocks.find(block => block.start <= pageRange!.start && block.end >= pageRange!.end)
    : null)
  const canFormat = $derived(!disabled && !composing && !slip && !importingMedia &&
    (editing ? !!canvas && !tableEditing : !!selectedBlock || !body))

  export function formattingControls() { return documentFormatting }

  async function toolbarFormat(choice: Format | 'style') {
    if (!canFormat) return
    if (!editing) {
      if (selectedBlock && pageRange) await editBlock(selectedBlock, pageRange.start - selectedBlock.start, pageRange.end - selectedBlock.start)
      else if (!body) await startEmptyBlock()
    }
    if (!canFormat || !canvas?.isConnected || disabled) return
    if (choice === 'style') openFormat()
    else formatText(choice)
  }

  function formatText(format: Format) {
    if (composing || disabled) return
    const selection = readSelection(canvas)
    if (selection.start === selection.end && ['bold', 'italic', 'strike', 'highlight', 'code', 'link'].includes(format)) {
      pendingMark = pendingMark?.format === format && pendingMark.at === selection.start ? null : { format, at: selection.start }
      return
    }
    replaceText(formatSelection(canvas.value, selection, format))
  }

  function replaceText(edit: ReturnType<typeof formatSelection>) {
    const selection = readSelection(canvas)
    const blockStart = editing?.start ?? 0
    canvas.focus({ preventScroll: true })
    canvas.setRangeText(edit.text, edit.start, edit.end)
    const nextStart = edit.start + edit.from
    const nextEnd = edit.start + edit.to
    acceptInput(canvas.value, {
      key: '',
      activeBlock: editing?.start ?? null,
      beforeCaretStart: blockStart + selection.start,
      beforeCaretEnd: blockStart + selection.end,
      caretStart: blockStart + nextStart,
      caretEnd: blockStart + nextEnd,
    })
    canvas.setSelectionRange(nextStart, nextEnd, selection.direction)
    lastCanvasCaret = { start: nextStart, end: nextEnd }
    queuePosition()
  }

  function caretRect(offset: number) {
    const rect = canvas.range(offset).getBoundingClientRect()
    return rect.height ? rect : null
  }

  function revealCaret() {
    const rect = caretRect(canvas.selectionEnd)
    const pane = canvas.node.closest('.writing-pane')
    if (!rect || !pane) return
    const bounds = pane.getBoundingClientRect()
    const top = bounds.top + 10
    const bottom = bounds.bottom - 12
    if (rect.bottom > bottom) pane.scrollTop += rect.bottom - bottom
    else if (rect.top < top) pane.scrollTop -= top - rect.top
  }

  // Inserts a Markdown block or runs a plugin command at the caret the slip was opened on.
  async function runBlockCommand(token: string) {
    const at = slip?.caret
    if (at === undefined || slipBusy) return
    dropSlip()
    const richCommand = richCommands.find(item => 'ez:' + item.token === token)
    if (richCommand) return insertRich(richCommand, at)
    await editAt(at)
    if (!editing || !canvas?.isConnected || document.activeElement !== canvas?.node) return
    const start = canvas.selectionStart
    const end = canvas.selectionEnd
    const block = blockCommands.find(item => item.token === token)
    if (!block) {
      const command = plugins.slashCommands.find(item => item.token === token)
      if (command) plugins.runSlashCommand(command)
      return
    }
    if ('media' in block) {
      void insertMedia(start, end, async () => {
        const path = await workspace.PickMedia(block.media)
        return path ? [path] : []
      })
      return
    }
    if (block.token === 'table') {
      const column = 'Column'
      const table = `| ${column} 1 | ${column} 2 | ${column} 3 |\n| --- | --- | --- |\n|  |  |  |`
      insertBlock(start, end, table, 2, 2 + column.length + 2)
      alignBlockToCaret()
      return
    }
    // Markdown blocks need their own line when invoked after prose.
    const line = canvas.value.slice(start === 0 ? 0 : canvas.value.lastIndexOf('\n', start - 1) + 1, start)
    const prefix = block.token !== 'highlight' && line.trim() ? '\n\n' : ''
    const text = prefix + block.text
    const from = 'from' in block ? prefix.length + block.from : text.length
    replaceText({ start, end, text, from, to: 'to' in block ? prefix.length + block.to : from })
    if (prefix || block.token === 'divider') alignBlockToCaret()
  }

  function insertBlock(start: number, end: number, block: string, from = block.length, to = from) {
    const before = canvas.value.slice(0, start)
    const after = canvas.value.slice(end)
    const prefix = !before || before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
    const suffix = after.startsWith('\n\n') ? '' : after.startsWith('\n') ? '\n' : '\n\n'
    const text = prefix + block + suffix
    const caret = from === block.length ? text.length : prefix.length + from
    replaceText({ start, end, text, from: caret, to: from === to ? caret : prefix.length + to })
  }

  function canImportMedia() {
    return !!canvas?.isConnected && !disabled && !composing && !slip
  }

  async function insertMedia(start: number, end: number, load: () => Promise<string[]>) {
    if (importingMedia || !canImportMedia()) return
    const source = canvas.value
    importingMedia = true
    mediaError = null
    let inserted = false
    try {
      const paths = await load()
      if (!paths.length || !canvas?.isConnected) return
      if (canvas.value !== source || !canImportMedia()) {
        mediaError = 'mediaEditChanged'
        return
      }
      insertBlock(start, end, paths.map(mediaMarkdown).join('\n\n'))
      inserted = true
    } catch {
      mediaError = 'mediaImportError'
    } finally {
      importingMedia = false
      if (inserted) alignBlockToCaret()
      void checkBlur()
    }
  }

  function importFiles(files: File[]) {
    const { start, end } = readSelection(canvas)
    void insertMedia(start, end, async () => {
      const paths: string[] = []
      for (const original of files) {
        try {
          const file = await beforeMediaImport(original)
          if (!file) continue
          const encoded = await readMediaBase64(file)
          if (!canImportMedia()) break
          const path = await workspace.ImportMediaBytes(file.name, encoded)
          paths.push(path)
          if (hooks.hasAction('media:afterImport')) void hooks.doAction('media:afterImport', { documentId, filename: file.name, path })
        } catch {
          mediaError = 'mediaImportError'
        }
      }
      return paths
    })
  }

  // media:beforeImport may rename, replace or reject a file. A filter returning
  // false or null, or { reject: true }, skips it.
  async function beforeMediaImport(file: File): Promise<File | null> {
    let next: File | null = file
    if (hooks.hasFilter('media:beforeImport')) {
      const result: unknown = await hooks.applyFilters('media:beforeImport',
        { documentId, filename: file.name, size: file.size, type: file.type, file })
      next = mediaDecision(file, result)
    }
    if (next && hooks.hasAction('media:beforeImport')) {
      await hooks.doAction('media:beforeImport', { documentId, filename: next.name, size: next.size, type: next.type })
    }
    return next
  }

  function mediaDecision(file: File, result: unknown): File | null {
    if (result === false || result === null) return null
    if (result instanceof File) return result
    if (!result || typeof result !== 'object') return file
    const decision = result as { reject?: unknown; filename?: unknown; file?: unknown }
    if (decision.reject === true) return null
    const blob = decision.file instanceof Blob ? decision.file : file
    const name = typeof decision.filename === 'string' && decision.filename.trim()
      ? decision.filename.trim().replace(/[\\/]/g, '-').slice(0, 200) : file.name
    if (blob === file && name === file.name) return file
    return new File([blob], name, { type: blob.type || file.type })
  }

  function dragOver(event: DragEvent) {
    const transfer = event.dataTransfer
    if (transfer?.types.includes('Files')) {
      event.preventDefault()
      transfer.dropEffect = !disabled && !slipBusy && !composing && !importingMedia ? 'copy' : 'none'
    }
  }

  async function dropFiles(event: DragEvent, block?: BlockRange, append = false) {
    const transfer = event.dataTransfer
    let files = Array.from(transfer?.files ?? [])
    const filtered = hooks.hasFilter('editor:drop')
    // Dropped text goes to plugins only while one filters drops; otherwise the native drop keeps it.
    let text = filtered ? transfer?.getData('text/plain') ?? '' : ''
    const uriList = filtered ? transfer?.getData('text/uri-list') ?? '' : ''
    if (!files.length && !text) return
    event.preventDefault()
    if (disabled || composing || slipBusy) return
    if (filtered) {
      const result: unknown = await hooks.applyFilters('editor:drop',
        { documentId, files, text, uriList, offset: block?.start ?? null, handled: false })
      if (!result || typeof result !== 'object' || (result as { handled?: unknown }).handled === true) {
        if (hooks.hasAction('editor:drop')) void hooks.doAction('editor:drop', { documentId, handled: true })
        return
      }
      const next = result as { files?: unknown; text?: unknown }
      files = Array.isArray(next.files) ? next.files.filter((file): file is File => file instanceof File) : []
      text = typeof next.text === 'string' ? next.text : ''
    }
    if (hooks.hasAction('editor:drop')) void hooks.doAction('editor:drop', { documentId, files, text, handled: false })
    if (!files.length && !text) return
    if (block) await editBlock(block, block.end - block.start)
    else if (append || !editing) await startEmptyBlock()
    if (!canvas?.isConnected) return
    if (files.length) importFiles(files)
    else insertAtCaret(text)
  }

  function clipboardFiles(clipboard: DataTransfer) {
    return clipboard.files.length ? Array.from(clipboard.files)
      : Array.from(clipboard.items).flatMap(item => item.getAsFile() ?? [])
  }

  function imageFiles(files: File[]) {
    return files.filter(file => file.type.startsWith('image/') || mediaKind(file.name) === 'image').map(file => {
      if (mediaKind(file.name) === 'image') return file
      const extension = file.type.slice('image/'.length).split('+')[0]
      return new File([file], 'image.' + extension, { type: file.type })
    })
  }

  function pasteImage(event: ClipboardEvent) {
    if (!canImportMedia() || !event.clipboardData) return
    const images = imageFiles(clipboardFiles(event.clipboardData))
    if (!images.length) return
    event.preventDefault()
    importFiles(images)
  }

  // editor:paste lets a plugin transform or claim pasted text, HTML or files
  // before the default handling. Without a filter the native paste runs.
  function paste(event: ClipboardEvent) {
    const clipboard = event.clipboardData
    if (composing || !clipboard) return
    if (!hooks.hasFilter('editor:paste')) {
      const files = clipboardFiles(clipboard)
      if (hooks.hasAction('editor:paste')) {
        void hooks.doAction('editor:paste', { documentId, text: clipboard.getData('text/plain'), files, handled: false })
      }
      pasteImage(event)
      if (!event.defaultPrevented) {
        event.preventDefault()
        const text = clipboard.getData('text/plain').replace(/\r\n?/g, '\n')
        if (text) { insertAtCaret(text); alignBlockToCaret() }
      }
      return
    }
    if (!canImportMedia()) return
    event.preventDefault()
    const payload = { documentId, text: clipboard.getData('text/plain'), html: clipboard.getData('text/html'),
      files: clipboardFiles(clipboard), handled: false }
    const selection = readSelection(canvas)
    const source = canvas.value
    void (async () => {
      const result: unknown = await hooks.applyFilters('editor:paste', payload)
      const claimed = !result || (typeof result === 'object' && (result as { handled?: unknown }).handled === true)
      if (hooks.hasAction('editor:paste')) void hooks.doAction('editor:paste', claimed ? { ...payload, handled: true } : result)
      if (claimed || !canvas?.isConnected || canvas.value !== source || !canImportMedia()) return
      const next = typeof result === 'string' ? { text: result, files: [] } : result as { text?: unknown; files?: unknown }
      canvas.focus({ preventScroll: true })
      canvas.setSelectionRange(selection.start, selection.end, selection.direction)
      const images = imageFiles(Array.isArray(next.files) ? next.files.filter((file): file is File => file instanceof File) : [])
      if (images.length) return importFiles(images)
      if (typeof next.text !== 'string' || !next.text) return
      const text = next.text.replace(/\r\n?/g, '\n')
      replaceText({ start: selection.start, end: selection.end, text, from: text.length, to: text.length })
      alignBlockToCaret()
    })()
  }

  function openSlip(next: { kind: ScopeKind; start: number; end: number; caret: number; fromCanvas?: boolean; slash?: boolean },
    initial = '') {
    if (disabled || composing || importingMedia || slipBusy) return
    dropSlip()
    endEdit()
    window.getSelection()?.removeAllRanges()
    const source = body
    const all = markdownBlocks(source, references, rich)
    const inside = next.kind === 'line' ? undefined : all.find(item => item.start <= next.start && item.end >= next.end)
    const block = next.kind === 'line' ? undefined : inside ?? all.find(item => item.end > next.start)
    slip = {
      source, kind: next.kind, caret: next.caret, inBlock: !!inside, initial,
      scope: { start: next.start, end: next.end, text: source.slice(next.start, next.end) },
      block: block?.start ?? null, fromCanvas: !!next.fromCanvas, slash: !!next.slash,
    }
    slipSession++
    pageSelection = null
  }

  function dropSlip() {
    slip = null
    slipReview = null
    slipBusy = false
  }

  /** Opens the actions on the selection, the paragraph being typed, or the empty line at the caret. */
  function openFromCanvas(slash = false) {
    if (!editing || !canvas?.isConnected || disabled) return
    const local = readSelection(canvas)
    const offset = editing.start
    const text = canvas.value
    if (!slash && local.start !== local.end) {
      const scope = trimScope(text, local.start, local.end)
      if (scope.end > scope.start) {
        openSlip({ kind: 'selection', start: offset + scope.start, end: offset + scope.end, caret: offset + scope.end, fromCanvas: true })
        return
      }
    }
    if (slash || slashOpensActions(text, local.end, local.end, false)) {
      const at = offset + local.end
      openSlip({ kind: 'line', start: at, end: at, caret: at, fromCanvas: true, slash })
      return
    }
    const scope = trimScope(text, 0, text.length)
    openSlip({ kind: 'paragraph', start: offset + scope.start, end: offset + scope.end, caret: offset + local.end, fromCanvas: true })
  }

  /** Opens the actions on a rendered block, or on the words selected in it. */
  function openFromBlock(block: BlockRange & { raw: string }) {
    const selected = pageSelection?.block === block.start ? pageSelection : null
    if (selected) {
      openSlip({ kind: 'selection', start: block.start + selected.start, end: block.start + selected.end,
        caret: block.start + selected.end })
      return
    }
    const scope = trimScope(block.raw, 0, block.raw.length)
    if (scope.end === scope.start) openSlip({ kind: 'line', start: block.end, end: block.end, caret: block.end })
    else openSlip({ kind: 'paragraph', start: block.start + scope.start, end: block.start + scope.end, caret: block.end })
  }

  function actionsShortcut(event: KeyboardEvent) {
    if (!isActionsShortcut(event) || event.defaultPrevented || disabled || !writingBody?.offsetParent) return
    const target = event.target
    if (!(target instanceof Element)) return
    const field = target.closest('input, textarea, select, [contenteditable]')
    if (target.closest('dialog, [popover], .context-menu') || (field && field !== canvas?.node) ||
        !(writingBody.contains(target) || target === document.body)) return
    event.preventDefault()
    if (event.repeat || slip) return
    if (target === canvas?.node) return openFromCanvas()
    const start = Number(target.closest<HTMLElement>('.writing-preview[data-block-start]')?.dataset.blockStart
      ?? pageSelection?.block ?? NaN)
    const remembered = lastSelection
    const block = (Number.isFinite(start) ? findBlockByStart(start) : null)
      ?? (editing && canvas?.isConnected ? undefined : previousBlocks.find(item => remembered?.body === body
        && item.start <= remembered.start && item.end >= remembered.start) ?? previousBlocks[0] ?? (nextBlocks[0] ? { ...nextBlocks[0], start: nextBlocks[0].start + tailOffset, end: nextBlocks[0].end + tailOffset } : undefined))
    if (block) openFromBlock(block)
    else if (editing && canvas?.isConnected) openFromCanvas()
    else openSlip({ kind: 'line', start: body.length, end: body.length, caret: body.length })
  }

  async function editAt(start: number, end = start) {
    const block = allBlocks().find(item => item.start <= start && item.end >= end)
    if (block) await editBlock(block, start - block.start, end - block.start)
    else await startEmptyBlock(Math.min(start, body.length))
  }

  async function closeSlip(applied: boolean, refocus: boolean) {
    const closed = slip
    if (!closed) return
    // Clearing the slip unmounts it at once; an accepted apply never leaves a bar behind.
    dropSlip()
    if (applied) documentText = value
    await tick()
    // The slip resumes autosave as it unmounts; this covers a close it did not see.
    if (documentEditor.inlinePaused && !slip) documentEditor.resumeAfterInline()
    if (!refocus || slip) return
    if (applied || !closed.fromCanvas) {
      const block = allBlocks().find(item => item.end >= closed.scope.start)
      if (block) await focusBlock(block.start)
      else await startEmptyBlock()
      return
    }
    if (closed.kind === 'selection') await editAt(closed.scope.start, closed.scope.end)
    else await editAt(closed.caret)
    if (closed.slash && editing) literalSlash = { offset: closed.caret, body }
  }

  // The text changed under a finished review. Open the actions again on the same place.
  function reopenSlip(instruction: string) {
    const closed = slip
    if (!closed) return
    dropSlip()
    const all = allBlocks()
    const block = all.find(item => item.start <= closed.scope.start && item.end > closed.scope.start) ?? all.at(-1)
    if (closed.kind === 'line' || !block) {
      const at = Math.min(closed.caret, body.length)
      openSlip({ kind: 'line', start: at, end: at, caret: at }, instruction)
      return
    }
    const scope = trimScope(block.raw, 0, block.raw.length)
    openSlip({ kind: 'paragraph', start: block.start + scope.start, end: block.start + scope.end, caret: block.end }, instruction)
  }

  /** Inserts text at the caret as one discrete undo step. */
  function insertAtCaret(text: string) {
    if (composing || disabled) return
    const { start, end } = readSelection(canvas)
    replaceText({ start, end, text, from: text.length, to: text.length })
  }

  function canvasMenu(event: MouseEvent) {
    const selection = readSelection(canvas)
    const selected = selection.start !== selection.end
    const editable = !disabled
    const visible = canvas.range(selection.start, selection.end).toString()
    const restore = () => {
      canvas.focus({ preventScroll: true })
      canvas.setSelectionRange(selection.start, selection.end, selection.direction)
    }
    contextMenu.open(event, [
      { label: 'Cut', icon: Scissors, shortcut: command + 'X', disabled: !selected || !editable, run: async () => {
        await navigator.clipboard.writeText(visible)
        restore()
        replaceText({ start: selection.start, end: selection.end, text: '', from: 0, to: 0 })
      } },
      { label: 'Copy', icon: Copy, shortcut: command + 'C', disabled: !selected, run: () => navigator.clipboard.writeText(visible) },
      { label: 'Paste', icon: ClipboardPaste, shortcut: command + 'V', disabled: !editable, run: async () => {
        const text = await navigator.clipboard.readText()
        restore()
        if (text) insertAtCaret(text)
      } },
      { label: 'Select all', icon: TextSelect, shortcut: command + 'A', run: () => { canvas.focus({ preventScroll: true }); canvas.select() } },
      'divider',
      ...(selected && editable ? [
        { label: t('bold'), icon: Bold, shortcut: command + 'B', run: () => { restore(); formatText('bold') } },
        { label: t('italic'), icon: Italic, shortcut: command + 'I', run: () => { restore(); formatText('italic') } },
        { label: t('highlight'), icon: Highlighter, shortcut: command + shift + 'H', run: () => { restore(); formatText('highlight') } },
        'divider',
        { label: 'Actions', icon: PenLine, shortcut: command + 'K', run: () => { restore(); openFromCanvas() } },
      ] satisfies MenuEntry[] : []),
      ...(editable && !selected ? [
        { label: 'Actions', icon: PenLine, shortcut: command + 'K', run: () => { restore(); openFromCanvas() } },
      ] satisfies MenuEntry[] : []),
      ...(editable ? [{ label: t('formatText'), icon: Type, shortcut: command + shift + 'F', run: () => { restore(); openFormat() } }] : []),
      ...pluginMenu(liveSelection(), restore),
    ], () => void checkBlur())
  }

  function previewMenu(event: MouseEvent) {
    if ((event.target instanceof Node && canvas?.node.contains(event.target)) || interactive(event.target)) return
    const text = window.getSelection()?.toString() ?? ''
    trackPageSelection()
    const range = pluginSelection()
    const under = event.target instanceof Element ? event.target.closest<HTMLElement>('.writing-preview[data-block-start]') : null
    contextMenu.open(event, [
      { label: 'Copy', icon: Copy, shortcut: command + 'C', disabled: !text, run: () => navigator.clipboard.writeText(text) },
      { label: 'Select all', icon: TextSelect, shortcut: command + 'A', run: () => {
        const range = document.createRange()
        range.selectNodeContents(writingBody)
        window.getSelection()?.removeAllRanges()
        window.getSelection()?.addRange(range)
      } },
      ...(range && range.start !== range.end && !disabled ? [
        'divider',
        ...plugins.selectionActions.map(action => ({ label: action.label, icon: Puzzle,
          run: () => plugins.runSelectionAction(action, range) })),
      ] satisfies MenuEntry[] : []),
      ...(under && !disabled ? [{ label: t('formatText'), icon: Type, shortcut: command + shift + 'F',
        run: () => openFormat(Number(under.dataset.blockStart)) }] : []),
      ...pluginMenu(range),
    ])
  }

  // Plugin items for the canvas context menu.
  function pluginMenu(selection: EditorSelection | null, restore?: () => void): MenuEntry[] {
    const items = plugins.contextMenuFor('canvas', { selection })
    if (!items.length) return []
    return ['divider', ...items.map(entry => ({ label: entry.label, icon: resolvePluginIcon(entry.icon),
      run: () => { restore?.(); plugins.runContextMenuItem(entry, { selection }) } }))]
  }

  function bubbleEscape(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.isComposing || !bubble?.contains(document.activeElement)) return
    event.preventDefault()
    event.stopPropagation()
    canvas.focus({ preventScroll: true })
    anchor = null
  }

  const bubbleOpen = $derived(!!anchor && (!toolsOpen || plugins.selectionActions.length > 0))
  $effect(() => {
    if (!bubbleOpen || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  function positionBubble() {
    const sel = canvas?.selectionSnapshot()
    const start = sel?.start
    const end = sel?.end
    const focus = document.activeElement
    if (!canvas?.isConnected || disabled || composing || importingMedia || slip
        || (focus !== canvas?.node && !bubble?.contains(focus)) || start === end || start === undefined || end === undefined) {
      anchor = null
      selectionTop = null
      return
    }
    const pane = canvas.node.closest('.writing-pane')?.getBoundingClientRect()
    const range = canvas.range(start, end)
    const all = [...range.getClientRects()].filter(rect => rect.width > 0)
    // The margin mark follows the first selected line.
    const origin = canvas.node.parentElement!.getBoundingClientRect().top
    selectionTop = all[0] ? all[0].top - origin + (all[0].height - 22) / 2 : null
    // Range.getClientRects() already returns viewport-relative coordinates reflecting scroll.
    const rects = all.filter(
      rect => rect.bottom > Math.max(0, pane?.top ?? 0) && rect.top < Math.min(viewportHeight, pane?.bottom ?? viewportHeight),
    )
    const first = rects[0]
    if (!first) {
      anchor = null
      return
    }
    const line = rects.filter(rect => Math.abs(rect.top - first.top) < 2)
    const left = Math.max(pane?.left ?? 0, Math.min(...line.map(rect => rect.left)))
    const right = Math.min(pane?.right ?? viewportWidth, Math.max(...line.map(rect => rect.right)))
    anchor = { x: (left + right) / 2, top: first.top, bottom: first.bottom }
  }

  // The document range of a selection over one or more rendered blocks. The
  // rendered text differs from its Markdown, so an end that cannot be found
  // widens to the edge of its block.
  function readPageRange(range: Range, first: HTMLElement, last: HTMLElement) {
    const from = findBlockByStart(Number(first.dataset.blockStart))
    const to = findBlockByStart(Number(last.dataset.blockStart))
    if (!from || !to) return null
    const head = document.createRange()
    head.setStart(range.startContainer, range.startOffset)
    head.setEnd(first, first.childNodes.length)
    const tail = document.createRange()
    tail.setStart(last, 0)
    tail.setEnd(range.endContainer, range.endOffset)
    const start = from.start + (locateSelection(from.raw, head.toString())?.start ?? 0)
    const end = to.start + (locateSelection(to.raw, tail.toString())?.end ?? to.raw.length)
    return end > start ? { start, end, body } : null
  }

  // Words selected in a rendered block move its margin mark beside them.
  function trackPageSelection() {
    const selection = window.getSelection()
    let next: typeof pageSelection = null
    if (!selection || selection.isCollapsed) pageRange = null
    if (selection && !selection.isCollapsed && selection.rangeCount && !slip && writingBody) {
      const range = selection.getRangeAt(0)
      const owner = (node: Node) => (node instanceof Element ? node : node.parentElement)
        ?.closest<HTMLElement>('.writing-preview[data-block-start]')
      const element = owner(range.startContainer)
      const last = owner(range.endContainer)
      pageRange = element && last && writingBody.contains(element) && writingBody.contains(last)
        ? readPageRange(range, element, last) : null
      if (element && element === last && writingBody.contains(element)) {
        const start = Number(element.dataset.blockStart)
        const block = findBlockByStart(start)
        const found = block ? locateSelection(block.raw, selection.toString()) : null
        const rect = range.getClientRects()[0]
        if (found && rect) {
          next = { block: start, ...found, top: rect.top - element.getBoundingClientRect().top + (rect.height - 22) / 2 }
        }
      }
    }
    if (next?.block !== pageSelection?.block || next?.start !== pageSelection?.start || next?.end !== pageSelection?.end
        || next?.top !== pageSelection?.top) pageSelection = next
  }

  function queuePosition() {
    if (frame) return
    frame = requestAnimationFrame(() => {
      frame = 0
      positionBubble()
      trackPageSelection()
      noteSelection()
    })
  }

  // selection:change, coalesced so a drag fires once it settles.
  let selectionTimer = 0
  let emittedSelection = ''
  function noteSelection() {
    if (!hooks.hasAction('selection:change')) return
    clearTimeout(selectionTimer)
    selectionTimer = window.setTimeout(() => {
      if (composing) return
      const selection = pluginSelection()
      const key = documentId + ':' + (selection ? selection.start + ':' + selection.end : '')
      if (key === emittedSelection) return
      emittedSelection = key
      void hooks.doAction('selection:change', { documentId, mode: 'documents', selection })
    }, 120)
  }

  onMount(() => {
    const observer = new ResizeObserver(queuePosition)
    observer.observe(writingBody)
    const detachBridge = editorBridge.attach({
      get documentId() { return documentId },
      getSelection: pluginSelection,
      replaceRange: pluginReplace,
      getSelections: pluginSelections,
      getBlocks: pluginBlocks,
      getActiveBlock: pluginActiveBlock,
      scrollToOffset,
      scrollToHeading,
    })
    const scrolled = (event: Event) => {
      queuePosition()
      if (!(event.target instanceof Element && event.target.closest('.plugin-hover-card'))) {
        pointerPos = null
        dismissHover()
      }
      closeSuggester()
      closeMergeSuggest()
      closeCiteSuggest()
    }
    const stopMergeConfig = onMergeConfigChanged(changedId => {
      if (changedId === documentId) invalidateBoundSheetHeaders()
    })
    let stopWorkspaceEvents: (() => void) | undefined
    try {
      stopWorkspaceEvents = onWorkspaceChanged(change => {
        const affectsDoc = !change?.documentIds?.length || (!!documentId && change.documentIds.includes(documentId))
        if (!affectsDoc) return
        if (change?.operation === 'set_document_meta' || change?.operation === 'update_document') {
          invalidateBoundSheetHeaders()
          invalidateDocCitations(false)
          ensureDocCitations(true)
        } else if (
          change?.operation === 'add_reference' ||
          change?.operation === 'update_reference' ||
          change?.operation === 'remove_reference' ||
          change?.operation === 'import_references' ||
          change?.operation === 'set_citation_style'
        ) {
          invalidateDocCitations(false)
          ensureDocCitations(true)
        }
      })
    } catch {
      // Ignore in headless/non-Wails test environments.
    }
    window.addEventListener('scroll', scrolled, true)
    return () => {
      window.removeEventListener('scroll', scrolled, true)
      stopMergeConfig()
      stopWorkspaceEvents?.()
      observer.disconnect()
      detachBridge()
      cancelAnimationFrame(frame)
      clearTimeout(selectionTimer)
      clearTimeout(hoverTimer)
      clearTimeout(hoverHotkeyTimer)
      clearTimeout(hoverLeaveTimer)
      cancelHoverAI()
      clearHighlights()
      boundSheetSeq++
      docCitationsSeq++
      dhivehiCheckSeq++
      dhivehi.clearDocumentIssues()
      lastOutlineEmitted = null
      onoutline?.([])
      format = null
      dropSlip()
      closeSuggester()
      closeMergeSuggest()
      closeCiteSuggest()
      dismissHover()
    }
  })

  // Plugin & Dhivehi hover cards: diagnostics, AI review hits, and plugins show
  // on hover, while dictionary definitions require holding/pressing Option/Alt.
  let hover = $state.raw<{ card: HoverCardData; x: number; y: number } | null>(null)
  let hoverTimer = 0
  let hoverHotkeyTimer = 0
  let hoverRequest = 0
  let hoverAt: { x: number; y: number } | null = null
  let pointerPos: { element: HTMLElement; x: number; y: number; link?: string } | null = null
  let hoverInsideCard = false
  let hoverLeaveTimer = 0
  let hoverAIRunId = ''
  const hoverId = 'plugin-hover-' + Math.random().toString(36).slice(2, 8)

  function cancelHoverAI() {
    if (!hoverAIRunId) return
    const id = hoverAIRunId
    hoverAIRunId = ''
    void dhivehi.cancelAIRun(id)
  }

  function dismissHover() {
    clearTimeout(hoverTimer)
    clearTimeout(hoverHotkeyTimer)
    hoverHotkeyTimer = 0
    clearTimeout(hoverLeaveTimer)
    cancelHoverAI()
    hoverInsideCard = false
    hoverRequest++
    hoverAt = null
    if (hover) hover = null
  }

  function scheduleHoverDismiss(delay = 140) {
    if (hover?.card.pinned || hover?.card.busy) return
    clearTimeout(hoverLeaveTimer)
    hoverLeaveTimer = window.setTimeout(() => {
      if (!hoverInsideCard && !hover?.card.pinned && !hover?.card.busy) dismissHover()
    }, delay)
  }

  function formatCategoryLabel(category: string): string {
    switch (category) {
      case 'dhivehi': return 'Dhivehi'
      case 'inflected': return 'Inflected'
      case 'loanword': return 'Loanword'
      case 'proper_noun': return 'Proper noun'
      case 'typo': return 'Typo'
      case 'spelling': return 'Spelling'
      case 'grammar': return 'Grammar'
      case 'phrasing': return 'Phrasing'
      case 'register': return 'Register'
      case 'clarity': return 'Clarity'
      default: return category ? category.charAt(0).toUpperCase() + category.slice(1) : ''
    }
  }

  function formatVerdictBadge(verdict: string): HoverCardBadge | null {
    switch (verdict) {
      case 'keep': return { label: 'Keep as-is', tone: 'success' }
      case 'optional_alternative': return { label: 'Alternative available', tone: 'accent' }
      case 'fix_error': return { label: 'Fix suggested', tone: 'danger' }
      default: return null
    }
  }

  function categoryTone(category: string): HoverCardBadge['tone'] {
    if (category === 'typo' || category === 'spelling') return 'danger'
    if (category === 'loanword' || category === 'phrasing') return 'accent'
    if (category === 'register' || category === 'grammar') return 'warn'
    return 'neutral'
  }

  function applyReviewSuggestion(suggestion: ReviewSuggestion) {
    const span = locatePhraseSpan(body, suggestion.start, suggestion.original, suggestion.end)
    if (span && pluginReplace(span.start, span.end, suggestion.replacement)) {
      dhivehi.dismissSuggestion(suggestion.id)
    }
    dismissHover()
  }

  function applyPhraseReplacement(hintOffset: number, original: string, replacement: string) {
    const span = locatePhraseSpan(body, hintOffset, original)
    if (span) {
      pluginReplace(span.start, span.end, replacement)
    }
    dismissHover()
  }

  /** The text nodes a block shows, without what plugins drew into it. */
  function renderedText(element: HTMLElement) {
    const content = element.querySelector('.markdown-content') ?? element
    const walker = document.createTreeWalker(content, NodeFilter.SHOW_TEXT, {
      acceptNode: node => node.parentElement?.closest('.plugin-block, .plugin-inline-widget')
        ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT,
    })
    const nodes: Text[] = []
    let text = ''
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      nodes.push(node as Text)
      text += (node as Text).data
    }
    return { nodes, text }
  }

  function pointerMoved(event: PointerEvent) {
    keyboardMarks = false
    const { clientX: x, clientY: y } = event
    const target = event.target instanceof Element ? event.target : null
    const element = target?.closest<HTMLElement>('.writing-preview[data-block-start]') ?? null
    const validTarget = Boolean(
      element && !event.buttons && !slip && !composing && !element.closest('.writing-target') &&
      !target?.closest('.margin-mark, .margin-note, .plugin-gutter, .diagnostic, .plugin-block'),
    )
    const link = validTarget ? target?.closest('a')?.getAttribute('href') ?? undefined : undefined
    pointerPos = validTarget && element ? { element, x, y, link } : null

    if (hoverInsideCard || hover?.card.pinned || hover?.card.busy) return
    const lookupRequested = dhivehi.prefs.hoverLookup && hasHoverLookupModifier(event)
    const hasAIReview = dhivehi.reviewDocId === documentId && dhivehi.activeReviewSuggestions.length > 0
    // A small tremor of the hand is still resting.
    if (hoverAt && Math.abs(hoverAt.x - x) < 4 && Math.abs(hoverAt.y - y) < 4) return
    // Keep interactive hover cards open briefly while the pointer glides toward them,
    // unless Option/Alt is held to inspect another word.
    if (!lookupRequested && hover?.card.actions?.length && hoverAt && Math.hypot(x - hoverAt.x, y - hoverAt.y) < 180) {
      clearTimeout(hoverTimer)
      scheduleHoverDismiss(220)
      return
    }
    dismissHover()
    if (!plugins.hoverProviders.length && !lookupRequested && !dhivehiDecorations.length && !hasAIReview) return
    if (!validTarget || !element) return
    hoverAt = { x, y }
    hoverTimer = window.setTimeout(() => void showHover(element, x, y, link, lookupRequested), lookupRequested ? 120 : 300)
  }

  function hoverLookupShortcut(event: KeyboardEvent) {
    if (!isHoverLookupHotkey(event) || event.defaultPrevented || !dhivehi.prefs.hoverLookup) return
    if (composing || slip || !writingBody?.offsetParent) return
    if (hoverInsideCard || hover?.card.pinned || hover?.card.busy) return
    const pos = pointerPos
    if (!pos || !pos.element.isConnected || pos.element.closest('.writing-target')) return
    const target = event.target instanceof Element ? event.target : null
    if (target?.closest('dialog, [popover], .context-menu')) return
    const field = target?.closest('input, textarea, select, [contenteditable]')
    if (field && field !== canvas?.node) return

    clearTimeout(hoverTimer)
    clearTimeout(hoverHotkeyTimer)
    clearTimeout(hoverLeaveTimer)
    hoverAt = { x: pos.x, y: pos.y }

    if (field === canvas?.node) {
      // While editing a block, require a brief hold so Option+Backspace / Option+Arrow never flashes a card.
      hoverHotkeyTimer = window.setTimeout(() => {
        hoverHotkeyTimer = 0
        const current = pointerPos
        if (!current || !current.element.isConnected || current.element.closest('.writing-target')) return
        hoverAt = { x: current.x, y: current.y }
        void showHover(current.element, current.x, current.y, current.link, true)
      }, 180)
      return
    }

    event.preventDefault()
    void showHover(pos.element, pos.x, pos.y, pos.link, true)
  }

  function hoverLookupKeyup(event: KeyboardEvent) {
    if (isAltKeyEvent(event) && hoverHotkeyTimer) {
      clearTimeout(hoverHotkeyTimer)
      hoverHotkeyTimer = 0
    }
  }

  function buildAIExplainedHoverCard(
    word: string,
    offset: number,
    projectId: string,
    aiResult: ExplainWordResult,
    onRecheck: () => void,
    pinned: boolean,
  ): HoverCardData {
    const badges: HoverCardBadge[] = []
    if (aiResult.category) {
      badges.push({ label: formatCategoryLabel(aiResult.category), tone: categoryTone(aiResult.category) })
    }
    if (aiResult.register) {
      badges.push({ label: aiResult.register, tone: 'neutral' })
    }
    const verdict = formatVerdictBadge(aiResult.verdict)
    if (verdict) badges.push(verdict)
    if (aiResult.cached) badges.push({ label: 'Cached', tone: 'neutral' })

    const alternatives: HoverCardPhraseAlt[] = (aiResult.alternatives ?? [])
      .filter(alt => alt.original && alt.replacement && alt.original !== alt.replacement)
      .slice(0, 4)
      .map(alt => ({
        original: alt.original,
        replacement: alt.replacement,
        register: alt.register,
        reason: alt.reason,
        run: () => applyPhraseReplacement(offset, alt.original, alt.replacement),
      }))

    const saveTerm = aiResult.phrase || aiResult.word || word
    const saveDef = [aiResult.meaningDv, aiResult.meaningEn].filter(Boolean).join(' — ')
    const actions: HoverCardData['actions'] = [
      {
        label: projectId ? 'Save to Vault' : '+ Personal',
        kind: 'primary',
        run: async () => {
          await dhivehi.addCustomWord(projectId ? 'vault' : 'personal', projectId, saveTerm, aiResult.meaningDv || aiResult.meaningEn, aiResult.meaningEn)
          dismissHover()
        },
      },
      {
        label: 'Copy',
        kind: 'secondary',
        run: () => {
          const clip = [saveTerm, saveDef, aiResult.note].filter(Boolean).join('\n')
          void navigator.clipboard?.writeText(clip)
          dismissHover()
        },
      },
      {
        label: 'Re-check',
        kind: 'secondary',
        run: () => onRecheck(),
      },
    ]

    return {
      pluginId: '__edzet_dhivehi__',
      title: aiResult.phrase || aiResult.word || word,
      subtitle: aiResult.root ? `← ${aiResult.root}` : undefined,
      badges,
      meaningDv: aiResult.meaningDv || undefined,
      meaningEn: aiResult.meaningEn || undefined,
      note: aiResult.note || undefined,
      example: aiResult.example || undefined,
      alternatives: alternatives.length ? alternatives : undefined,
      text: '',
      html: '',
      pinned,
      actions,
    }
  }

  function buildDhivehiHoverCard(
    word: string,
    offset: number,
    block: { start: number; end: number; raw: string },
    lookup: Awaited<ReturnType<typeof dhivehi.lookupWord>>,
    cachedAI: ExplainWordResult | null,
    sentence: string,
    projectId: string,
    x: number,
    y: number,
    includeDictionary: boolean,
  ): HoverCardData | null {
    // Priority 1: Active AI Review finding covering the hovered offset.
    if (dhivehi.reviewDocId === documentId) {
      const reviewHit = dhivehi.activeReviewSuggestions.find(s => {
        const span = locatePhraseSpan(body, s.start, s.original, s.end)
        return span ? offset >= span.start && offset <= span.end : offset >= s.start && offset <= s.end
      })
      if (reviewHit) {
        return {
          pluginId: '__edzet_dhivehi__',
          title: 'AI Review',
          badges: [
            {
              label: formatCategoryLabel(reviewHit.category) || 'Suggestion',
              tone: reviewHit.severity === 'error' ? 'danger' : 'accent',
            },
          ],
          diff: { original: reviewHit.original, replacement: reviewHit.replacement },
          note: reviewHit.reason,
          text: '',
          html: '',
          actions: [
            {
              label: 'Apply',
              kind: 'primary',
              run: () => applyReviewSuggestion(reviewHit),
            },
            {
              label: 'Dismiss',
              kind: 'secondary',
              run: () => {
                dhivehi.dismissSuggestion(reviewHit.id)
                dismissHover()
              },
            },
          ],
        }
      }
    }

    const overlapping = dhivehiDecorations.filter(item =>
      item.start === item.end ? item.start === offset : offset >= item.start && offset <= item.end,
    )
    const primaryDec = overlapping[0]
    const lookupIssues = lookup?.issues ?? []
    const hasOrthographyIssue =
      overlapping.some(d => d.severity === 'error') ||
      lookupIssues.some(i => i.severity === 'error' && i.kind !== 'unknown_word')
    const hasPunctuationIssue = overlapping.some(d => d.severity === 'info')

    // Determine replacement range in document source for quick fixes.
    let replaceStart = primaryDec?.start ?? -1
    let replaceEnd = primaryDec?.end ?? -1
    if (replaceStart < 0 && word) {
      const localOffset = Math.max(0, offset - block.start)
      const searchFrom = Math.max(0, localOffset - word.length)
      const idx = block.raw.indexOf(word, searchFrom)
      if (idx >= 0 && idx <= localOffset + word.length) {
        replaceStart = block.start + idx
        replaceEnd = replaceStart + word.length
      }
    }

    const applyWordFix = (nextText: string) => {
      if (replaceStart >= 0 && replaceEnd >= replaceStart && replaceEnd <= body.length) {
        if (pluginReplace(replaceStart, replaceEnd, nextText)) {
          dhivehiDecorations = dhivehiDecorations.filter(d => d.end <= replaceStart || d.start >= replaceEnd)
        }
      }
      dismissHover()
    }

    // Explicit on-demand AI explanation handler (NEVER called automatically!).
    const triggerExplainAI = (skipCache = false) => {
      if (!word || !containsThaana(word)) return
      cancelHoverAI()
      const runId = typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
        ? crypto.randomUUID()
        : `hover-${Date.now().toString(36)}`
      hoverAIRunId = runId
      const target = resolveActiveAITarget()
      const prevCard = hover?.card
      hover = {
        x,
        y,
        card: {
          ...(prevCard ?? { pluginId: '__edzet_dhivehi__', title: word, text: '', html: '' }),
          pinned: true,
          busy: true,
          busyLabel: target.label ? `Explaining with ${target.label}…` : 'Explaining with AI…',
          error: undefined,
          onStop: () => {
            cancelHoverAI()
            if (hover) {
              hover = {
                ...hover,
                card: { ...hover.card, busy: false, onStop: undefined },
              }
            }
          },
        },
      }
      void dhivehi.explainWord({
        word,
        sentence,
        documentTitle: title,
        projectId,
        harness: target.harness || undefined,
        model: target.model || undefined,
        effort: target.effort || undefined,
        skipCache,
        runId,
      }).then(res => {
        if (hoverAIRunId !== runId) return
        hoverAIRunId = ''
        hover = {
          x,
          y,
          card: buildAIExplainedHoverCard(word, offset, projectId, res, () => triggerExplainAI(true), true),
        }
      }).catch(err => {
        if (hoverAIRunId !== runId) return
        hoverAIRunId = ''
        const message = err instanceof Error ? err.message : String(err)
        if (hover) {
          hover = {
            ...hover,
            card: {
              ...hover.card,
              busy: false,
              pinned: true,
              onStop: undefined,
              error: message,
              actions: [
                {
                  label: 'Retry',
                  kind: 'primary',
                  run: () => triggerExplainAI(skipCache),
                },
                {
                  label: 'Close',
                  kind: 'secondary',
                  run: () => dismissHover(),
                },
              ],
            },
          }
        }
      })
    }

    // Case 1: Deterministic Thaana orthography error or punctuation lint issue.
    if (hasOrthographyIssue || (hasPunctuationIssue && (!includeDictionary || !lookup?.found))) {
      const statusLabel = hasOrthographyIssue ? 'Thaana issue' : 'Punctuation hint'
      const messages = Array.from(new Set([
        ...overlapping.map(d => d.message).filter((m): m is string => Boolean(m)),
        ...lookupIssues.map(i => i.message).filter((m): m is string => Boolean(m)),
      ])).slice(0, 3)

      const fixCandidates: Array<{ label: string; text: string }> = []
      const seenFix = new Set<string>()
      for (const dec of overlapping) {
        for (const f of dec.fixes ?? []) {
          if (f.label && !seenFix.has(f.text)) {
            seenFix.add(f.text)
            fixCandidates.push({ label: f.label, text: f.text })
          }
        }
      }
      for (const sug of lookup?.suggestions ?? []) {
        if (sug && !seenFix.has(sug)) {
          seenFix.add(sug)
          fixCandidates.push({ label: sug, text: sug })
        }
      }

      const actions: HoverCardData['actions'] = []
      for (const fix of fixCandidates.slice(0, 3)) {
        actions.push({
          label: fix.label,
          kind: 'primary',
          run: () => applyWordFix(fix.text),
        })
      }
      if (word && containsThaana(word)) {
        actions.push({
          label: 'Explain with AI',
          kind: fixCandidates.length ? 'secondary' : 'primary',
          run: () => triggerExplainAI(false),
        })
        actions.push({
          label: '+ Personal',
          kind: 'secondary',
          run: async () => {
            await dhivehi.addCustomWord('personal', projectId, word)
            dismissHover()
          },
        })
        if (projectId) {
          actions.push({
            label: '+ Vault',
            kind: 'secondary',
            run: async () => {
              await dhivehi.addCustomWord('vault', projectId, word)
              dismissHover()
            },
          })
        }
        actions.push({
          label: 'Ignore',
          kind: 'secondary',
          run: () => {
            dhivehi.ignoreWord(word)
            dismissHover()
          },
        })
      }

      return {
        pluginId: '__edzet_dhivehi__',
        title: word || statusLabel,
        badges: [{ label: statusLabel, tone: hasOrthographyIssue ? 'danger' : 'neutral' }],
        note: messages.join('\n') || undefined,
        text: '',
        html: '',
        actions,
      }
    }

    // Case 2: Found in offline Radheef / Vault / Personal dictionary (requires hotkey).
    if (includeDictionary && lookup?.found && lookup.entries?.length) {
      const entries = lookup.entries.slice(0, 3)
      const primary = entries[0]
      const subtitle = lookup.matchedLemma && lookup.matchedLemma !== primary.word
        ? `← ${lookup.matchedLemma}`
        : undefined
      const badges: HoverCardBadge[] = []
      if (primary.pos) badges.push({ label: primary.pos, tone: 'neutral' })
      if (primary.source) badges.push({ label: primary.source, tone: 'neutral' })
      if (cachedAI?.category) badges.push({ label: formatCategoryLabel(cachedAI.category), tone: categoryTone(cachedAI.category) })

      const cachedAlts: HoverCardPhraseAlt[] = (cachedAI?.alternatives ?? [])
        .filter(alt => alt.original && alt.replacement && alt.original !== alt.replacement)
        .slice(0, 3)
        .map(alt => ({
          original: alt.original,
          replacement: alt.replacement,
          register: alt.register,
          reason: alt.reason,
          run: () => applyPhraseReplacement(offset, alt.original, alt.replacement),
        }))

      return {
        pluginId: '__edzet_dhivehi__',
        title: primary.word,
        subtitle,
        badges: badges.length ? badges : undefined,
        meaningDv: entries.map(e => e.defDv).filter(Boolean).join(' · ') || cachedAI?.meaningDv || undefined,
        meaningEn: entries.map(e => e.defEn).filter(Boolean).join(' · ') || cachedAI?.meaningEn || undefined,
        note: cachedAI?.note || undefined,
        alternatives: cachedAlts.length ? cachedAlts : undefined,
        text: '',
        html: '',
        actions: [
          {
            label: cachedAI ? 'Re-check AI' : 'Explain with AI',
            kind: 'primary',
            run: () => triggerExplainAI(Boolean(cachedAI)),
          },
          {
            label: 'Copy',
            kind: 'secondary',
            run: () => {
              const clip = [primary.word, primary.defDv, primary.defEn].filter(Boolean).join('\n')
              void navigator.clipboard?.writeText(clip)
              dismissHover()
            },
          },
          {
            label: 'Open',
            kind: 'secondary',
            run: () => {
              dhivehi.openLookup(primary.word)
              workspaceLayout.open('dictionary')
              dismissHover()
            },
          },
        ],
      }
    }

    // Case 3: Not in Radheef & no orthography error -> only on explicit hotkey or opt-in unknown-word underline.
    if ((includeDictionary || overlapping.length > 0) && word && containsThaana(word)) {
      if (cachedAI) {
        return buildAIExplainedHoverCard(word, offset, projectId, cachedAI, () => triggerExplainAI(true), false)
      }
      const actions: HoverCardData['actions'] = [
        {
          label: 'Explain with AI',
          kind: 'primary',
          run: () => triggerExplainAI(false),
        },
        {
          label: '+ Personal',
          kind: 'secondary',
          run: async () => {
            await dhivehi.addCustomWord('personal', projectId, word)
            dismissHover()
          },
        },
      ]
      if (projectId) {
        actions.push({
          label: '+ Vault',
          kind: 'secondary',
          run: async () => {
            await dhivehi.addCustomWord('vault', projectId, word)
            dismissHover()
          },
        })
      }
      return {
        pluginId: '__edzet_dhivehi__',
        title: word,
        badges: [
          {
            label: lookup?.dictionaryReady === false ? 'Offline Radheef not installed' : 'Not in Radheef',
            tone: 'neutral',
          },
        ],
        note: 'Ask AI for contextual meaning, root, and Dhivehi phrasing.',
        text: '',
        html: '',
        actions,
      }
    }

    return null
  }

  async function showHover(element: HTMLElement, x: number, y: number, linkTarget?: string, dictionaryLookup = false) {
    const block = findBlockByStart(Number(element.dataset.blockStart))
    if (!block || !element.isConnected) return
    let offset = block.start
    let word = ''
    const caret = document.caretRangeFromPoint(x, y)
    const node = caret?.startContainer
    if (node instanceof Text && element.contains(node)) {
      const { nodes, text } = renderedText(element)
      const index = nodes.indexOf(node)
      if (index >= 0) {
        const at = nodes.slice(0, index).reduce((sum, item) => sum + item.data.length, 0) + caret!.startOffset
        offset = block.start + Math.min(sourceOffset(alignSourceToText(block.raw, text), at), block.raw.length)
      }
      const letter = /[\p{L}\p{M}\p{N}_'’-]/u
      let from = caret!.startOffset
      let to = from
      while (from > 0 && letter.test(node.data[from - 1])) from--
      while (to < node.data.length && letter.test(node.data[to])) to++
      word = node.data.slice(from, to)
    }
    const request = ++hoverRequest
    const hasDhivehiDec = dhivehiDecorations.some(item =>
      item.start === item.end ? item.start === offset : offset >= item.start && offset <= item.end,
    )
    const hasReviewHit = dhivehi.reviewDocId === documentId && dhivehi.activeReviewSuggestions.some(s => {
      const span = locatePhraseSpan(body, s.start, s.original, s.end)
      return span ? offset >= span.start && offset <= span.end : offset >= s.start && offset <= s.end
    })
    const hoverMode = resolveDhivehiHoverMode({
      containsThaana: containsThaana(word),
      hoverLookupEnabled: dhivehi.prefs.hoverLookup,
      hotkeyActive: dictionaryLookup,
      hasDhivehiDecoration: hasDhivehiDec,
      hasReviewHit,
    })
    if (hoverMode.shouldInspectDhivehi) {
      const projectId = studio.project?.id ?? ''
      const sentence = extractSentenceAt(body, offset)
      const activeTarget = resolveActiveAITarget()
      // Pure local reads ONLY (zero auto AI calls!).
      const shouldFetchWord = Boolean(word && containsThaana(word) && (hoverMode.includeDictionary || hasDhivehiDec))
      const [lookup, cachedAI] = shouldFetchWord
        ? await Promise.all([
            dhivehi.lookupWord(word, projectId),
            hoverMode.includeDictionary ? dhivehi.getCachedWord(word, sentence, activeTarget.model) : Promise.resolve(null),
          ])
        : [null, null]
      if (request !== hoverRequest || composing || slip) return
      const dhivehiCard = buildDhivehiHoverCard(
        word, offset, block, lookup, cachedAI, sentence, projectId, x, y, hoverMode.includeDictionary,
      )
      if (dhivehiCard) {
        hover = { card: dhivehiCard, x, y }
        return
      }
    }
    if (!plugins.hoverProviders.length) return
    const card = await plugins.provideHover({ documentId, offset, word, linkTarget, coords: { x, y } })
    if (request === hoverRequest && card && !composing && !slip) hover = { card, x, y }
  }

  // Plugin margin marks and folds. They are asked for a moment after the text
  // settles, so a provider never runs on every key.
  let margin = $state.raw<{ markers: PlacedGutterMarker[]; folds: PlacedFold[] }>({ markers: [], folds: [] })
  $effect(() => {
    const providers = plugins.gutterProviders.length + plugins.foldProviders.length
    void [body, plugins.gutterProviders, plugins.foldProviders]
    if (!providers) {
      untrack(() => { if (margin.markers.length || margin.folds.length) margin = { markers: [], folds: [] } })
      return
    }
    const timer = setTimeout(() => {
      const list = pluginBlocks()
      margin = { markers: plugins.gutterMarkers(documentId, list), folds: plugins.foldRanges(documentId, list) }
    }, 150)
    return () => clearTimeout(timer)
  })

  // A fold is remembered by the text of the block it folds under, so it
  // holds while the writer edits elsewhere. Folding hides text on screen only.
  let folded = $state.raw<ReadonlySet<string>>(new Set())
  const foldId = (fold: PlacedFold) => fold.pluginId + '\n' + (findBlockByStart(fold.headStart)?.raw ?? '')
  let closedFolds = $derived(folded.size ? margin.folds.filter(fold => folded.has(foldId(fold))) : [])
  /** Block starts hidden by a closed fold. */
  let foldedBlocks = $derived.by(() => {
    const hidden = new Set<number>()
    if (!closedFolds.length) return hidden
    for (const fold of closedFolds) {
      for (let i = 0; i < stableBlocks.length; i++) {
        const block = stableBlocks[i]
        if (!block) continue
        const shift = blockShift(i)
        const bStart = block.start + shift
        const bEnd = block.end + shift
        if (bStart > fold.headStart && bEnd <= fold.end) hidden.add(bStart)
      }
    }
    return hidden
  })

  function toggleFold(fold: PlacedFold) {
    const id = foldId(fold)
    const next = new Set(folded)
    if (!next.delete(id)) next.add(id)
    folded = next
  }

  /** Opens every fold that hides the block at an offset. */
  function unfoldAround(start: number) {
    if (!folded.size) return
    const covering = closedFolds.filter(fold => start > fold.headStart && start < fold.end)
    if (!covering.length) return
    const next = new Set(folded)
    for (const fold of covering) next.delete(foldId(fold))
    folded = next
  }

  const foldCount = (fold: PlacedFold) => {
    let count = 0
    for (let i = 0; i < stableBlocks.length; i++) {
      const item = stableBlocks[i]
      if (!item) continue
      const shift = blockShift(i)
      if (item.start + shift > fold.headStart && item.end + shift <= fold.end) count++
    }
    return count
  }

  // Plugin decorations on the open document: a subtle underline on the
  // decorated words (CSS highlights, so the rendered HTML is never changed)
  // and a note in the end margin with the messages and quick fixes.
  type Severity = NonNullable<Decoration['severity']>
  type PlacedDecoration = Decoration & { severity: Severity; id: string }
  const severityRank: Record<Severity, number> = { info: 0, warning: 1, error: 2 }
  const severityLabel: Record<Severity, string> = { info: 'Info', warning: 'Warning', error: 'Error' }
  $effect(() => {
    dhivehi.setActiveDocument(documentId)
  })

  let dhivehiDecorations = $state.raw<Decoration[]>([])
  let dhivehiCheckSeq = 0
  $effect(() => {
    const currentBody = body
    const currentDoc = documentId
    const projectId = studio.project?.id ?? ''
    const rev = dhivehi.revision
    const wantCheck = dhivehi.prefs.lintOrthography || dhivehi.prefs.highlightUnknownWords || dhivehi.prefs.checkPunctuation
    void rev
    if (disabled || !currentBody || !wantCheck || !containsThaana(currentBody)) {
      dhivehiDecorations = []
      if (!currentBody || !wantCheck || !containsThaana(currentBody)) dhivehi.clearDocumentIssues()
      return
    }
    if (composing || slip) return
    const timer = setTimeout(() => {
      if (composing || slip) return
      const seq = ++dhivehiCheckSeq
      void dhivehi.checkDocument(currentBody, projectId).then(res => {
        if (seq !== dhivehiCheckSeq || documentId !== currentDoc || body !== currentBody) return
        dhivehiDecorations = (res.issues ?? []).map(issue => ({
          start: issue.start,
          end: issue.end,
          severity: issue.severity === 'error' ? 'error' : issue.severity === 'warning' ? 'warning' : 'info',
          message: issue.message,
          fixes: issue.fixes?.map(f => ({ label: f.label, text: f.text })) ?? [],
        }))
      })
    }, 250)
    return () => clearTimeout(timer)
  })

  let decorations = $derived([
    ...plugins.decorations.filter(entry => entry.documentId === documentId).flatMap(entry =>
      entry.decorations.flatMap((item, index) => {
        if (!item || !Number.isInteger(item.start) || !Number.isInteger(item.end) || item.start < 0 || item.end < item.start) return []
        const severity: Severity = item.severity === 'error' || item.severity === 'warning' ? item.severity : 'info'
        return [{ ...item, severity, id: entry.key + ':' + index }]
      })),
    ...dhivehiDecorations.flatMap((item, index) => {
      if (!item || !Number.isInteger(item.start) || !Number.isInteger(item.end) || item.start < 0 || item.end < item.start) return []
      const severity: Severity = item.severity === 'error' || item.severity === 'warning' ? item.severity : 'info'
      return [{ ...item, severity, id: '__edzet_dhivehi__:' + index }]
    }),
    ...(dhivehi.reviewDocId === documentId
      ? dhivehi.activeReviewSuggestions.flatMap(item => {
          const span = locatePhraseSpan(body, item.start, item.original, item.end)
          if (!span) return []
          const severity: Severity = item.severity === 'error' ? 'error' : 'info'
          return [{
            start: span.start,
            end: span.end,
            severity,
            message: item.reason,
            fixes: [{ label: `${item.original} → ${item.replacement}`, text: item.replacement }],
            id: '__edzet_dhivehi_ai__:' + item.id,
          }]
        })
      : []),
  ])
  let diagnostic = $state<number | null>(null)
  let diagnosticEl = $state<HTMLDivElement>()
  const emptyDecorations: PlacedDecoration[] = []

  $effect(() => {
    if (diagnostic === null || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  function positionDiagnostic() {
    const surface = diagnosticEl
    if (diagnostic === null || !surface) return
    const noteEl = writingBody?.querySelector<HTMLElement>('[data-block-start="' + diagnostic + '"] .margin-note')
    if (!noteEl) {
      diagnostic = null
      return
    }
    const edge = 8
    const gap = 6
    const vw = document.documentElement.clientWidth || window.innerWidth
    const vh = document.documentElement.clientHeight || window.innerHeight
    const rect = noteEl.getBoundingClientRect()
    if (rect.bottom <= 0 || rect.top >= vh || rect.right <= 0 || rect.left >= vw) {
      diagnostic = null
      return
    }
    const content = surface.firstElementChild
    const style = getComputedStyle(surface)
    const padY = (parseFloat(style.paddingTop) || 0) + (parseFloat(style.paddingBottom) || 0)
    const needed = content ? content.getBoundingClientRect().height + padY : surface.scrollHeight
    const width = Math.min(surface.getBoundingClientRect().width || 320, Math.max(0, vw - 2 * edge))
    const rtl = resolvedDocumentDirection === 'rtl'
    const preferredLeft = rtl ? rect.left : rect.right - width
    const left = Math.max(edge, Math.min(preferredLeft, vw - width - edge))
    const below = Math.max(0, vh - edge - Math.max(edge, rect.bottom + gap))
    const above = Math.max(0, Math.min(vh - edge, rect.top - gap) - edge)
    const placeAbove = needed > below && above > below
    const maxH = Math.max(0, placeAbove ? above : below)
    surface.style.left = left + 'px'
    surface.style.maxBlockSize = maxH + 'px'
    if (placeAbove) {
      surface.style.bottom = (vh - Math.min(vh - edge, rect.top - gap)) + 'px'
      surface.style.top = 'auto'
    } else {
      surface.style.top = Math.max(edge, rect.bottom + gap) + 'px'
      surface.style.bottom = 'auto'
    }
  }

  $effect(() => {
    const surface = diagnosticEl
    if (diagnostic === null || !surface) return
    void resolvedDocumentDirection
    positionDiagnostic()
    const observer = new ResizeObserver(positionDiagnostic)
    if (writingBody) observer.observe(writingBody)
    observer.observe(surface)
    const onScroll = (event: Event) => {
      if (event.target instanceof Node && surface.contains(event.target)) return
      positionDiagnostic()
    }
    window.addEventListener('resize', positionDiagnostic)
    window.addEventListener('scroll', onScroll, true)
    return () => {
      observer.disconnect()
      window.removeEventListener('resize', positionDiagnostic)
      window.removeEventListener('scroll', onScroll, true)
    }
  })

  // O(B + D log D) sweep-line index mapping each block slot to its overlapping decorations.
  const decorationsBySlot = $derived.by(() => {
    const bySlot = new Map<number, PlacedDecoration[]>()
    if (!decorations.length) return bySlot
    const sorted = decorations.length > 1
      ? [...decorations].sort((a, b) => a.start - b.start || a.end - b.end)
      : decorations
    let cursor = 0
    const active: PlacedDecoration[] = []
    for (let i = 0; i < stableBlocks.length; i++) {
      const b = stableBlocks[i]
      if (!b) continue
      const shift = blockShift(i)
      const bStart = b.start + shift
      const bEnd = b.end + shift
      let write = 0
      for (let k = 0; k < active.length; k++) {
        const item = active[k]!
        if (item.start === item.end ? item.start >= bStart : item.end > bStart) active[write++] = item
      }
      active.length = write
      while (cursor < sorted.length) {
        const item = sorted[cursor]!
        if (item.start > bEnd) break
        cursor++
        if (item.start === item.end ? item.start >= bStart : item.end > bStart) active.push(item)
      }
      if (!active.length) continue
      let list: PlacedDecoration[] | undefined
      for (let k = 0; k < active.length; k++) {
        const item = active[k]!
        const hit = item.start === item.end
          ? item.start >= bStart && item.start <= bEnd
          : item.start < bEnd && item.end > bStart
        if (hit) (list ??= []).push(item)
      }
      if (list) bySlot.set(i, list)
    }
    return bySlot
  })

  function blockDecorations(slot: number): PlacedDecoration[] {
    return decorationsBySlot.get(slot) ?? emptyDecorations
  }

  function topSeverity(items: PlacedDecoration[]): Severity {
    return items.reduce<Severity>((top, item) => severityRank[item.severity] > severityRank[top] ? item.severity : top, 'info')
  }

  function applyFix(item: PlacedDecoration, fix: { label: string; text: string }) {
    diagnostic = null
    if (typeof fix?.text !== 'string' || item.end > body.length) return
    const { start, end } = item
    // The fixed words lose their note at once; the plugin or Dhivehi linter decides the rest when it checks again.
    if (pluginReplace(start, end, fix.text)) {
      plugins.removeDecorations(documentId, start, start + fix.text.length)
      dhivehiDecorations = dhivehiDecorations.filter(d => d.end <= start || d.start >= end)
      if (item.id.startsWith('__edzet_dhivehi_ai__:')) {
        dhivehi.dismissSuggestion(item.id.slice('__edzet_dhivehi_ai__:'.length))
      }
    }
  }

  function closeDiagnostic(event: Event) {
    if (diagnostic === null) return
    if (event instanceof KeyboardEvent) {
      if (event.key !== 'Escape' || event.isComposing) return
      event.preventDefault()
      const start = diagnostic
      diagnostic = null
      writingBody?.querySelector<HTMLElement>('[data-block-start="' + start + '"] .margin-note')?.focus({ preventScroll: true })
      return
    }
    if (event.target instanceof Element && event.target.closest('.diagnostic, .margin-note')) return
    diagnostic = null
  }

  const highlightNames = ['info', 'warning', 'error'].map(name => 'edzet-' + name)
  function clearHighlights() {
    if (typeof CSS === 'undefined' || !('highlights' in CSS)) return
    for (const name of highlightNames) CSS.highlights.delete(name)
  }

  function renderedRangeFrom(
    nodes: Text[],
    lengths: number[],
    text: string,
    alignment: ReturnType<typeof alignSourceToText>,
    raw: string,
    from: number,
    to: number,
  ) {
    const exact = renderedOffsets(alignment, raw, text, from, to)
    let index = exact?.start ?? -1
    let length = exact ? exact.end - exact.start : 0
    if (!exact) {
      const needle = raw.slice(from, to).replace(/[*_~=`]/g, '').trim()
      if (!needle) return null
      // Prefer the same occurrence as in the source.
      let seen = 0
      for (let at = raw.indexOf(needle); at >= 0 && at < from; at = raw.indexOf(needle, at + 1)) seen++
      index = text.indexOf(needle)
      for (let n = 0; n < seen && index >= 0; n++) {
        const next = text.indexOf(needle, index + 1)
        if (next < 0) break
        index = next
      }
      length = needle.length
    }
    if (index < 0 || !length) return null
    const start = locateInNodes(lengths, index)
    const end = locateInNodes(lengths, index + length, true)
    if (!start || !end) return null
    const range = document.createRange()
    range.setStart(nodes[start.node], start.offset)
    range.setEnd(nodes[end.node], end.offset)
    return range
  }

  function paintHighlights() {
    if (typeof CSS === 'undefined' || !('highlights' in CSS) || typeof Highlight === 'undefined') return
    const groups: Record<Severity, Range[]> = { info: [], warning: [], error: [] }
    for (const [slot, items] of decorationsBySlot) {
      const block = stableBlocks[slot]
      if (!block) continue
      const shift = blockShift(slot)
      const bStart = block.start + shift
      const bEnd = block.end + shift
      const ranged = items.filter(item => item.start !== item.end && item.start >= bStart && item.start <= bEnd)
      if (!ranged.length) continue
      const element = writingBody?.querySelector<HTMLElement>('.writing-preview[data-block-start="' + bStart + '"]')
      if (!element) continue
      const { nodes, text } = renderedText(element)
      const lengths = nodes.map(node => node.data.length)
      const alignment = alignSourceToText(block.raw, text)
      for (const item of ranged) {
        const range = renderedRangeFrom(nodes, lengths, text, alignment, block.raw, item.start - bStart, Math.min(item.end, bEnd) - bStart)
        if (range) groups[item.severity].push(range)
      }
    }
    for (const severity of ['info', 'warning', 'error'] as const) {
      if (groups[severity].length) CSS.highlights.set('edzet-' + severity, new Highlight(...groups[severity]))
      else CSS.highlights.delete('edzet-' + severity)
    }
  }

  let highlightFrame = 0
  $effect(() => {
    void decorationsBySlot
    if (!decorations.length) {
      if (highlightFrame) { cancelAnimationFrame(highlightFrame); highlightFrame = 0 }
      return clearHighlights()
    }
    if (highlightFrame) cancelAnimationFrame(highlightFrame)
    highlightFrame = requestAnimationFrame(() => {
      highlightFrame = 0
      paintHighlights()
    })
    return () => {
      if (highlightFrame) { cancelAnimationFrame(highlightFrame); highlightFrame = 0 }
    }
  })

  $effect(() => {
    // Layout and selection geometry can change after a reactive update.
    void [activeText, activeStyle, resolvedDocumentDirection, activeBlockDirection, settings.fontStack, settings.appearance.fontSize,
      settings.appearance.lineHeight, viewportWidth, viewportHeight]
    queuePosition()
  })

</script>

{#snippet formatButtons()}
  {#each tools as tool (tool.id)}
    {@const description = 'shortcut' in tool ? tool.label + ' (' + tool.shortcut + ')' : tool.label}
    <Button variant="ghost" class="icon" aria-label={tool.label} title={description} disabled={!canFormat}
      onpointerdown={event => event.preventDefault()} onclick={() => void toolbarFormat(tool.id)}>
      <tool.icon size={15} strokeWidth={1.75} />
    </Button>
  {/each}
{/snippet}

{#snippet documentFormatting()}
  <div class="document-formats" role="group" aria-label={t('formatText')} onfocusout={checkBlur}
    title={canFormat || disabled ? undefined : 'Select text or click a paragraph to format it'}>
    {@render formatButtons()}
    <Button variant="ghost" class="icon" title="Text and paragraph styles" aria-label="Text and paragraph styles" disabled={!canFormat}
      onpointerdown={event => event.preventDefault()} onclick={() => void toolbarFormat('style')}><Type size={15} /></Button>
  </div>
{/snippet}

<svelte:document onselectionchange={() => {
  queuePosition()
  if (mergeSuggest && editing && canvas?.isConnected && document.activeElement === canvas?.node) syncMergeSuggestAtCaret()
}} onkeydown={event => {
  keyboardMarks = true
  bubbleEscape(event)
  closeDiagnostic(event)
  if (shouldDismissHoverOnKeydown(event)) dismissHover()
}}
  onpointerdown={event => {
    keyboardMarks = false
    closeDiagnostic(event)
    if (!(event.target instanceof Element && event.target.closest('.plugin-hover-card'))) dismissHover()
  }} />
<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight}
  onkeydown={event => { actionsShortcut(event); documentShortcut(event); hoverLookupShortcut(event) }}
  onkeyup={hoverLookupKeyup} />


{#snippet mark(selected: boolean, top: number | null, line: boolean, open: () => void)}
  <Button variant="plain" class={['margin-mark', { selected }]} tabindex={-1} style={top === null ? undefined : `top: ${top}px`}
    aria-label={selected ? 'Selection actions' : line ? 'New line actions' : 'Paragraph actions'}
    title={(selected ? 'Selection actions' : 'Actions') + ' (' + command + 'K)'} aria-keyshortcuts="Meta+K Control+K"
    disabled={disabled || slipBusy} onpointerdown={event => event.preventDefault()}
    onmousedown={event => event.preventDefault()} onclick={event => { event.stopPropagation(); open() }}>
    {#if line}<Plus size={15} strokeWidth={1.9} />{:else}<PenLine size={14} strokeWidth={1.9} />{/if}
  </Button>
{/snippet}

{#snippet notes(block: BlockRange, items: PlacedDecoration[])}
  {#if items.length}{@render note(block, items)}{/if}
{/snippet}

{#snippet note(block: BlockRange, items: PlacedDecoration[])}
  {@const severity = topSeverity(items)}
  {@const Icon = severity === 'error' ? CircleAlert : severity === 'warning' ? TriangleAlert : Info}
  {@const summary = items.map(item => severityLabel[item.severity] + (item.message ? ': ' + item.message : '')).join('\n')}
  <Button variant="plain" class="margin-note" data-severity={severity} aria-expanded={diagnostic === block.start}
    aria-label={items.length + (items.length === 1 ? ' note' : ' notes') + ', ' + severityLabel[severity]} title={summary}
    onpointerdown={event => event.preventDefault()} onmousedown={event => event.preventDefault()}
    onclick={event => { event.stopPropagation(); diagnostic = diagnostic === block.start ? null : block.start }}
    onkeydown={event => { if (event.key === 'Escape') closeDiagnostic(event); event.stopPropagation() }}>
    <Icon size={13} strokeWidth={2} />
  </Button>
  {#if diagnostic === block.start}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions (Clicks are only stopped from reaching the block; the buttons inside are the controls.) -->
    <div class="diagnostic" role="dialog" tabindex="-1" aria-label="Notes" dir="ltr" lang="en"
      popover="manual" use:showInTopLayer bind:this={diagnosticEl}
      onclick={event => event.stopPropagation()}
      onkeydown={event => { if (event.key === 'Escape') closeDiagnostic(event); event.stopPropagation() }}>
      <div class="diagnostic-list">
        {#each items as item (item.id)}
          <div class="diagnostic-item" data-severity={item.severity}>
            <strong>{severityLabel[item.severity]}</strong>
            {#if item.message}<p dir="auto">{item.message}</p>{/if}
            {#if item.fixes?.length}
              <div class="diagnostic-fixes">
                {#each item.fixes as fix, index (index)}
                  <Button variant="ghost" disabled={disabled || slipBusy}
                    title={'Replace with “' + fix.text + '”'} onclick={() => applyFix(item, fix)}>{fix.label}</Button>
                {/each}
              </div>
            {/if}
          </div>
        {/each}
      </div>
    </div>
  {/if}
{/snippet}

{#snippet gutter(block: BlockRange)}
  {@const fold = margin.folds.find(item => item.headStart === block.start)}
  {@const markers = margin.markers.filter(item => item.blockStart === block.start)}
  {#if fold || markers.length}
    {@const closed = !!fold && folded.has(foldId(fold))}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (Clicks are only stopped from reaching the block; the buttons inside are the controls.) -->
    <span class="plugin-gutter" lang="en" onclick={event => event.stopPropagation()}>
      {#if fold}
        {@const count = foldCount(fold)}
        {@const what = (fold.label || 'section') + ' · ' + count + (count === 1 ? ' block' : ' blocks')}
        <Button variant="plain" class="gutter-item" aria-expanded={!closed} aria-label={(closed ? 'Unfold ' : 'Fold ') + what}
          title={(closed ? 'Unfold ' : 'Fold ') + what} onpointerdown={event => event.preventDefault()}
          onkeydown={event => event.stopPropagation()} onclick={() => toggleFold(fold)}>
          {#if closed}<ChevronsUpDown size={13} strokeWidth={2} />{:else}<ChevronsDownUp size={13} strokeWidth={2} />{/if}
        </Button>
      {/if}
      {#each markers as marker (marker.key)}
        {@const MarkerIcon = marker.icon ? resolvePluginIcon(marker.icon) : null}
        {#if marker.onClick}
          <Button variant="plain" class="gutter-item" title={marker.title || undefined} aria-label={marker.title || marker.text || 'Margin mark'}
            onpointerdown={event => event.preventDefault()} onkeydown={event => event.stopPropagation()} onclick={marker.onClick}>
            {#if MarkerIcon}<MarkerIcon size={13} strokeWidth={2} />{:else}<span dir="auto">{marker.text}</span>{/if}
          </Button>
        {:else}
          <span class="gutter-item" title={marker.title || undefined}>
            {#if MarkerIcon}<MarkerIcon size={13} strokeWidth={2} aria-hidden="true" />{:else}<span dir="auto">{marker.text}</span>{/if}
          </span>
        {/if}
      {/each}
    </span>
    {#if fold && closed}
      {@const count = foldCount(fold)}
      <Button variant="plain" class="fold-note" dir="ltr" lang="en" title="Unfold" onpointerdown={event => event.preventDefault()}
        onkeydown={event => event.stopPropagation()} onclick={event => { event.stopPropagation(); toggleFold(fold) }}>
        {count} {count === 1 ? 'block' : 'blocks'} folded
      </Button>
    {/if}
  {/if}
{/snippet}

{#snippet activeBlock()}
  {#if tableEditing && editing && rich}
    {#key editSession}
      <div class="writing-table" dir={activeBlockDirection} style={activeStyle}>
        <TableEditor context={rich} source={activeText} {disabled} onchange={next => acceptInput(next, { key: '', activeBlock: editing?.start ?? null })} onexit={() => void exitBlock()} />
      </div>
    {/key}
  {:else}
  <div class="writing-preview writing-input" data-block={activeKind} dir={activeBlockDirection}>
    {#key editSession}
    <div use:mountCanvas class="markdown-content thaana-canvas" class:ez-rich={!!rich}
      role="textbox" aria-multiline="true" tabindex="0" contenteditable={disabled ? 'false' : 'plaintext-only'}
      aria-label={label ?? t('writingCanvas')}
      aria-describedby={hintId}
      aria-controls={citeSuggest ? citeSuggestId : mergeSuggest ? mergeSuggestId : suggester ? suggesterId : undefined}
      aria-activedescendant={citeSuggest ? citeSuggestId + '-' + citeSuggest.active : mergeSuggest ? mergeSuggestId + '-' + mergeSuggest.active : suggester ? suggesterId + '-' + suggester.active : undefined}
      dir={activeBlockDirection}
      lang={activeBlockDirection === 'rtl' ? 'dv' : 'en'}
      spellcheck="false"
      onbeforeinput={beforeInput}
      oninput={input}
      ondragover={dragOver}
      ondrop={dropFiles}
      onpaste={paste}
      onkeydown={keydown}
      onselect={handleCanvasCaretMove}
      onscroll={queuePosition}
      onfocus={() => { rememberCanvasCaret(); queuePosition() }}
      onblur={checkBlur}
      onpointerup={handleCanvasCaretMove}
      onclick={handleCanvasCaretMove}
      oncontextmenu={canvasMenu}
      oncompositionstart={() => { rememberCanvasCaret(); composing = true; anchor = null; closeSuggester(); closeMergeSuggest(); closeCiteSuggest() }}
      oncompositionend={() => {
        composing = false
        commitCanvasInput()
        const blockStart = editing?.start ?? 0
        const beforeCaret = lastCanvasCaret
        acceptInput(canvas.value, {
          key: '',
          activeBlock: editing?.start ?? null,
          beforeCaretStart: beforeCaret ? blockStart + beforeCaret.start : blockStart + canvas.selectionStart,
          beforeCaretEnd: beforeCaret ? blockStart + beforeCaret.end : blockStart + canvas.selectionEnd,
          caretStart: blockStart + canvas.selectionStart,
          caretEnd: blockStart + canvas.selectionEnd,
        })
        lastCanvasCaret = { start: canvas.selectionStart, end: canvas.selectionEnd }
        void checkBlur()
      }}
    ></div>
    {/key}
    {@render mark(selectionTop !== null, selectionTop, !activeText.trim(), () => openFromCanvas())}
    {#if citeSuggest}
      <CitationSuggester id={citeSuggestId}
        items={citeSuggest.items}
        query={citeSuggest.trigger.query}
        active={citeSuggest.active}
        anchor={citeSuggest.anchor}
        rtl={activeBlockDirection === 'rtl'}
        onpick={pickCiteSuggestion}
        onactive={index => { if (citeSuggest) citeSuggest = { ...citeSuggest, active: index } }} />
    {:else if mergeSuggest}
      <PluginSuggester id={mergeSuggestId}
        items={mergeSuggest.items.map(item => ({ label: item.name, detail: item.detail, icon: item.icon }))}
        active={mergeSuggest.active} anchor={mergeSuggest.anchor}
        rtl={activeBlockDirection === 'rtl'} onpick={pickMergeSuggestion}
        onactive={index => { if (mergeSuggest) mergeSuggest = { ...mergeSuggest, active: index } }} />
    {:else if suggester}
      <PluginSuggester id={suggesterId} items={suggester.items} active={suggester.active} anchor={suggester.anchor}
        rtl={activeBlockDirection === 'rtl'} onpick={pickSuggestion}
        onactive={index => { if (suggester) suggester = { ...suggester, active: index } }} />
    {/if}
    {#if bubbleOpen && anchor}
      <div class="format-bubble" dir="ltr" role="group" aria-label={t('formatText')}
        popover="manual" use:showInTopLayer bind:this={bubble} bind:offsetWidth={bubbleWidth} bind:offsetHeight={bubbleHeight}
        style:inset-inline-start={Math.max(8, Math.min(anchor.x - bubbleWidth / 2, viewportWidth - bubbleWidth - 8)) + 'px'}
        style:top={Math.max(8, Math.min(
          anchor.top >= bubbleHeight + 16 ? anchor.top - bubbleHeight - 8 : anchor.bottom + 8,
          viewportHeight - bubbleHeight - 8)) + 'px'}
        onfocusout={checkBlur}>
        {#if !toolsOpen}
          {@render formatButtons()}
          <Button variant="ghost" class="plugin-action" title={'Format (' + command + shift + 'F)'}
            onpointerdown={event => event.preventDefault()} onclick={() => openFormat()}>Format</Button>
        {/if}
        {#each plugins.selectionActions as action (action.key)}
          <Button variant="ghost" class="plugin-action" title={action.title || action.label}
            onpointerdown={event => event.preventDefault()} onclick={() => runPluginSelection(action)}>{action.label}</Button>
        {/each}
      </div>
    {/if}
  </div>
  {/if}
{/snippet}

{#snippet slipSurface()}
  {#if slip}
    {#key slipSession}
      <InlineSlip bind:this={slipView} {documentId} target={slip} {body} docDir={resolvedDocumentDirection} blocks={slipBlocks}
        bind:review={slipReview} bind:busy={slipBusy} {onsetup} {ondesign}
        onclose={(applied, refocus) => void closeSlip(applied, refocus)}
        onblock={token => void runBlockCommand(token)} onreopen={reopenSlip} />
    {/key}
  {/if}
{/snippet}

{#snippet content(block: MarkdownBlock, blockDirection: 'rtl' | 'ltr', live: boolean, slot: number)}
  {#if richPage && !block.block}
    <MarkdownContent text={block.raw} layout={layout} direction={blockDirection} vaultMedia />
  {:else}
    {@const renderedHtml = richPage && block.block
      ? (void mathVersion, renderRichBlock(richPage, block.block, title, activeDocCitations))
      : activeDocCitations
        ? renderClassicBlockWithCitations(body, block.raw, block.start + blockShift(slot), blockDirection, true, block.token, activeDocCitations)
        : undefined}
    <MarkdownContent text={block.raw} token={richPage ? undefined : block.token} direction={blockDirection} vaultMedia
      rendered={renderedHtml}
      place={{
        documentId,
        get start() { return block.start + blockShift(slot) },
        get end() { return block.end + blockShift(slot) },
        updateSource: live ? next => updateFence(blockRangeAt(slot, block), next) : undefined,
      }} />
  {/if}
{/snippet}

{#snippet pageBlock(index: number)}
  {@const block = stableBlocks[index]}
  {#if index === slipIndex}{@render slipSurface()}{/if}
  {#if block}
    {@const shift = blockShift(index)}
    {@const blockStart = block.start + shift}
    {@const blockEnd = block.end + shift}
    {@const blockDirection = explicitDirection === 'auto'
      ? (cachedBlockDirection(block) ?? resolvedDocumentDirection)
      : explicitDirection}
    {#if slip && slip.block === blockStart && slip.source === body}
      <!-- The text the open slip works on. Its diff shows here, in the page. -->
      {@const targetMode = glow.blocks.get(aiBlockKey(block.raw)) ?? (slipBusy ? 'read' : undefined)}
      <div class="writing-preview writing-target" class:ai-glow={!!targetMode} data-ai={targetMode}
        data-block-start={blockStart} data-block={blockKind(block.token)}>
        {#if slip.inBlock && (reviewParts || slip.kind === 'selection')}
          <div class="target-text" dir={blockDirection}>{body.slice(blockStart, slip.scope.start)}{#if reviewParts}{#each reviewParts as part}{#if 'del' in part}{@const kept = !!slipReview?.kept[part.index]}<span class="change" class:added={!part.del} role="button" tabindex="0" aria-pressed={kept}
            aria-label={(part.del ? 'Replace “' + part.del + '” with “' + part.ins + '”. ' : 'Add “' + part.ins + '”. ') + (kept ? 'Kept' : 'Reverted') + '. Press to toggle.'}
            onclick={() => slipView?.toggle(part.index)} onkeydown={event => {
              if ((event.key === 'Enter' || event.key === ' ') && !event.isComposing && !event.metaKey && !event.ctrlKey) {
                event.preventDefault()
                slipView?.toggle(part.index)
              }
            }}><del>{part.del}</del><ins>{part.ins}</ins></span>{:else}{part.text}{/if}{/each}{:else}<mark>{slip.scope.text}</mark>{/if}{body.slice(slip.scope.end, blockEnd)}</div>
        {:else}
          {@render content(block, blockDirection, false, index)}
        {/if}
      </div>
    {:else}
      {@const selected = pageSelection?.block === blockStart ? pageSelection : null}
      {@const aiMode = glow.blocks.get(aiBlockKey(block.raw))}
      {@const range = { start: blockStart, end: blockEnd }}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (The group supports Enter and Space to edit while preserving interactive Markdown descendants.) -->
      <div class="writing-preview" class:ai-glow={!!aiMode} class:folded={foldedBlocks.has(blockStart)}
        data-ai={aiMode} aria-busy={aiMode ? 'true' : undefined}
        data-block-start={blockStart} data-block={blockKind(block.token)} role="group" tabindex={disabled || slipBusy ? -1 : 0}
        aria-label={t('editBlock')} onpointerdown={event => {
          if (editing && !interactive(event.target)) event.preventDefault()
        }}
        onclick={event => clickBlock(event, range)} onkeydown={event => {
          if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) {
            event.preventDefault()
            void editBlock(range, block.raw.length)
          }
        }} ondragover={dragOver} ondrop={event => void dropFiles(event, range)}>
        {@render content(block, blockDirection, true, index)}
        {@render mark(!!selected, selected?.top ?? null, false, () => openFromBlock({ ...range, raw: block.raw }))}
        {#if decorations.length}{@render notes(range, blockDecorations(index))}{/if}
        {#if margin.markers.length || margin.folds.length}{@render gutter(range)}{/if}
      </div>
    {/if}
    {#if slip?.block === blockStart}{@render slipSurface()}{/if}
  {:else}
    {@render activeBlock()}
  {/if}
{/snippet}

{#snippet emptyWrapper(offset: number)}
  <Button variant="ghost" size="sm" class="empty-wrapper" disabled={disabled || slipBusy}
    onclick={() => void startEmptyBlock(editing && offset > prefix.length ? offset - skeleton.length + body.length : offset)}>Add text</Button>
{/snippet}

{#snippet richUnit(index: number)}
  {@render pageBlock(unitSlots[index] ?? -1)}
{/snippet}

{#snippet writingPage()}
<!-- svelte-ignore a11y_no_static_element_interactions (The context menu supplements standard keyboard editing.) -->
<div class="writing-body" class:keyboard-marks={keyboardMarks} class:paged={pageSetup} class:ez-rich={!!rich} bind:this={writingBody} dir={resolvedDocumentDirection}
  style:--editor-type-scale={settings.appearance.fontSize / 20}
  lang={resolvedDocumentDirection === 'rtl' ? 'dv' : 'en'} oncontextmenu={previewMenu}
  onpointermove={pointerMoved} onpointerleave={() => { pointerPos = null; scheduleHoverDismiss() }} aria-describedby={hintId}>
  {#if richPage}
    {#each richPage.tree as node, index (index)}
      <BlockView {node} parsed={richPage} unit={richUnit} empty={emptyWrapper} />
    {/each}
    {#if editing && !holeBlock}{@render activeBlock()}{/if}
  {:else}
    {#each stableBlocks as block, index (block ? index : 'active-' + editSession)}
      {@render pageBlock(index)}
    {/each}
  {/if}
  {#if slipIndex === stableBlocks.length}{@render slipSurface()}{/if}
  <Button variant="ghost" class="writing-append" aria-label={t('appendBlock')}
    disabled={disabled || slipBusy} onclick={() => void startEmptyBlock()}
    ondragover={dragOver} ondrop={event => void dropFiles(event, undefined, true)}></Button>
</div>
{/snippet}

<span id={hintId} class="canvas-hint">Press Escape to leave a block; Tab then moves focus.</span>
<RichStyle context={typeContext} editorId={hintId} classic={!rich} />
{#if pageSetup}
  <PageSheet layout={parsedLayout} hasPageSetup direction={resolvedDocumentDirection} {title} headerSlots={bandSlots('headers')}
    footerSlots={bandSlots('footers')} watermark={parsedLayout?.watermark ?? null}
    onOpenSetup={tab => { documentEditor.pageSetup = tab }}>
    {@render writingPage()}
  </PageSheet>
{:else}
  {@render writingPage()}
{/if}

<FormatPopover open={!!format} anchorRect={format?.anchorRect} mode={format?.mode ?? 'block'}
  currentStyle={typeof formatAttrs.style === 'string' ? formatAttrs.style : undefined} currentProps={formatAttrs}
  blockProps={formatBlockAttrs}
  styles={formatStyles} systemFonts={settings.systemFonts} fontsLoading={settings.fontsLoading} disabled={disabled}
  onOpenFonts={() => void settings.loadSystemFonts()}
  onApply={patch => applyFormat(patch)} onApplyBlock={patch => applyBlockFormat(patch)}
  onApplyStyle={name => applyFormat({ style: name })}
  onUpdateStyle={name => saveStyle(name, false)} onCreateStyle={name => saveStyle(name, true)}
  onClose={() => { format = null }} />

{#if hover}
  <PluginHoverCard
    id={hoverId}
    card={hover.card}
    x={hover.x}
    y={hover.y}
    onpointerenter={() => { hoverInsideCard = true; clearTimeout(hoverLeaveTimer) }}
    onpointerleave={() => { hoverInsideCard = false; scheduleHoverDismiss() }}
  />
{/if}

{#if mediaError}<p class="error" role="alert">{t(mediaError)}</p>{/if}

<style>
  .canvas-hint { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .thaana-canvas, .thaana-canvas:focus-visible { outline: none; box-shadow: none; min-block-size: 1lh; }
  .thaana-canvas :global(:is(p, h1, h2, h3, h4, h5, h6, li)) { white-space: pre-wrap; }
  /* The editor size preference scales the text and its measurement together.
     Leave print sizes, margin tools and the paginated preview alone. */
  @media screen {
    .writing-preview :global(.markdown-content), .writing-table :global(.cells) {
      zoom: var(--editor-type-scale, 1);
    }
  }
  .writing-body :global(.empty-wrapper) { font-family: var(--ui-font, inherit); }
  /* Without page setup the document keeps the theme's ink. */
  .writing-body:not(.paged) :global(.ez-rich .ez-doc), .writing-body:not(.paged) :global(.ez-rich [class*='ez-style-']) { color: inherit; }
  .writing-body :global([data-wrapper]) { min-inline-size: 0; }
  /* Paper-coloured wrappers keep dark ink in every theme. */
  .writing-body :global(.ez-callout) {
    /* ui-ignore color -- Callouts render on fixed paper fills even in dark mode. */
    color: #111111;
  }
  .writing-body :global(.ez-pagebreak) {
    display: flex; align-items: center; gap: 8px; color: var(--quiet); font: var(--fs-12) var(--ui-font, sans-serif);
  }
  .writing-body :global(.ez-pagebreak)::before, .writing-body :global(.ez-pagebreak)::after {
    content: ''; flex: 1; border-block-start: 1px dashed currentColor;
  }
  .writing-body :global(.ez-pagebreak)::before { content: ''; }
  .writing-body :global(.ez-pagebreak)::after { content: 'Page break'; flex: none; border: 0; }

  /* Selection toolbar: a sleek 32px pill. */
  .format-bubble {
    position: fixed;
    inset: auto;
    margin: 0;
    gap: 2px;
    inline-size: max-content;
    max-inline-size: calc(100vw - 16px);
    padding: 2px;
    background: var(--elevated);
    border: 0;
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    color: var(--ink);
  }
  .format-bubble:popover-open { display: flex; flex-wrap: wrap; align-items: center; }
  .format-bubble > :global(button) {
    inline-size: 28px;
    min-block-size: 28px;
    padding: 0;
    border-radius: var(--r-control);
    color: var(--muted);
  }
  .format-bubble > :global(button:hover:not(:disabled)) { color: var(--ink); }
  .format-bubble > :global(.plugin-action) { inline-size: auto; padding-inline: 8px; font-size: var(--fs-13); }

  /* Blocks are focusable so the keyboard can reach them. Focus shows as a rule
     in the margin, never as a box drawn around the text. */
  .writing-preview { position: relative; }
  .writing-preview:is(:focus, :focus-visible) { outline: none; }
  .writing-preview:focus-visible { border-radius: 0; background: linear-gradient(var(--accent), var(--accent)) no-repeat left / 2px 100%; }
  .writing-body[dir='rtl'] .writing-preview:focus-visible { background-position: right; }
  .writing-body :global(.writing-append:is(:focus, :focus-visible)) { outline: none; }
  .writing-body :global(.writing-append:focus-visible) { background: linear-gradient(var(--accent), var(--accent)) no-repeat left top / 2px 1.6em; }
  .writing-body[dir='rtl'] :global(.writing-append:focus-visible) { background-position: right top; }

  /* Keep the transparent button in the gutter so moving directly onto it
     reveals the same action as hovering the corresponding text. */
  .writing-body :global(.margin-mark) {
    position: absolute;
    top: calc(2px + var(--mark-gap, 0em) + (var(--mark-line, 1lh) - 22px) / 2);
    inset-inline-start: -20px;
    display: grid;
    place-items: center;
    inline-size: 20px;
    block-size: 22px;
    min-block-size: 0;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    box-shadow: none;
    color: var(--muted);
    font-size: inherit;
    line-height: inherit;
    opacity: 0;
    cursor: pointer;
    transition: opacity 120ms var(--ease), top 120ms var(--ease), background-color 120ms var(--ease), color 120ms var(--ease);
  }
  /* On a narrow desk the canvas inset can be as small as 22px, so the
     mark sits closer to the text and stays clear of the paper's edge. */
  @container desk (max-width: 520px) {
    .writing-body :global(.margin-mark) { inset-inline-start: -18px; inline-size: 18px; }
  }
  .writing-body:not(.keyboard-marks) .writing-preview:hover > :global(.margin-mark:enabled),
  .writing-body.keyboard-marks .writing-preview:focus-within > :global(.margin-mark:enabled) { opacity: 1; }
  .writing-body :global(.margin-mark:hover:not(:disabled)) { background: var(--accent-tint); color: var(--accent); }
  .writing-body :global(.margin-mark.selected), .writing-body :global(.margin-mark.selected:hover:not(:disabled)) {
    background: var(--accent-solid); color: var(--on-accent); box-shadow: var(--raise-1);
  }
  .writing-body :global(.margin-mark:disabled) { pointer-events: none; }
  /* Rendered headings carry their own top margin and line size. */
  .writing-preview[data-block='h1'] { --mark-line: 2.4em; }
  .writing-preview[data-block='h2'] { --mark-gap: 2.32em; --mark-line: 1.885em; }
  .writing-preview[data-block='h3'] { --mark-gap: 1.56em; --mark-line: 1.68em; }
  .writing-preview[data-block='h4'] { --mark-gap: 1.26em; --mark-line: 1.52em; }
  .writing-preview:is([data-block='h1'], [data-block='h2'], [data-block='h3'], [data-block='h4']) + .writing-preview[data-block='h2'] { --mark-gap: .51em; }
  .writing-preview:is([data-block='h1'], [data-block='h2'], [data-block='h3'], [data-block='h4']) + .writing-preview[data-block='h3'] { --mark-gap: .42em; }
  .writing-preview:is([data-block='h1'], [data-block='h2'], [data-block='h3'], [data-block='h4']) + .writing-preview[data-block='h4'] { --mark-gap: .37em; }
  .writing-preview[data-block='h1']:has(:global(h1:dir(rtl))) { --mark-line: 3em; }
  .writing-preview[data-block='h2']:has(:global(h2:dir(rtl))) { --mark-line: 2.175em; }
  .writing-preview[data-block='h3']:has(:global(h3:dir(rtl))) { --mark-line: 1.8em; }
  .writing-preview[data-block='h4']:has(:global(h4:dir(rtl))) { --mark-line: 1.575em; }
  .writing-preview:first-child { --mark-gap: 0em; }

  /* The text an open slip works on, joined to the slip by a rule in the margin. */
  .writing-target { cursor: default; }
  @media screen {
    /* Spacing belongs inside the rail. A margin here would break the join. */
    .writing-target { padding-block-end: 6px; border-radius: 0; background: linear-gradient(var(--accent-solid), var(--accent-solid)) no-repeat left / 2px 100%; }
    .writing-target:dir(rtl) { background-position: right; }
    .writing-target + :global(section.inline-slip) { margin-block-start: 0; }
  }
  .target-text { padding: 2px 8px; white-space: pre-wrap; overflow-wrap: anywhere; text-align: start; }
  .target-text mark {
    padding-block: 2px;
    border-radius: var(--r-link);
    background: var(--accent-tint);
    color: inherit;
    -webkit-box-decoration-break: clone;
    box-decoration-break: clone;
  }
  /* Each change is a toggle: kept, or reverted to the original words. */
  .change { padding-block: 2px; border-radius: var(--r-paper); cursor: pointer; -webkit-box-decoration-break: clone; box-decoration-break: clone; }
  .change:hover { background: var(--hover); }
  .change:is(:focus, :focus-visible) { outline: none; }
  .change:focus-visible { background-image: linear-gradient(var(--accent-solid), var(--accent-solid)); background-repeat: no-repeat; background-position: bottom; background-size: 100% 2px; }
  .change :is(del, ins) {
    padding: 1px 2px;
    border-radius: var(--r-paper);
    -webkit-box-decoration-break: clone;
    box-decoration-break: clone;
  }
  .change del {
    background: var(--danger-tint);
    color: color-mix(in srgb, var(--danger) 82%, var(--ink));
    text-decoration: line-through;
    text-decoration-thickness: 1.5px;
  }
  .change ins {
    background: var(--success-tint);
    color: color-mix(in srgb, var(--success) 82%, var(--ink));
    text-decoration: underline;
    text-decoration-thickness: 1.5px;
    text-underline-offset: 4px;
  }
  .change :is(del, ins):empty { display: none; }
  .change[aria-pressed='false'] del { background: var(--hover); color: inherit; text-decoration: underline dotted; text-underline-offset: 5px; }
  .change[aria-pressed='false'] ins { display: none; }
  .change.added[aria-pressed='false'] ins { display: inline; background: var(--hover); color: var(--muted); text-decoration: line-through; }

  /* AI presence: a rounded emerald glow on the paragraph an AI run works on.
     Reading is a soft halo with a light sweep; writing adds a gradient rim and
     a breathing glow. It sits behind the text and never changes its layout. */
  .ai-glow { isolation: isolate; --z-glow: -1; }
  .ai-glow > :global(.margin-mark) { visibility: hidden; }
  .ai-glow::before, .ai-glow::after {
    content: '';
    position: absolute;
    z-index: var(--z-glow);
    inset: -6px -12px;
    border-radius: var(--r-modal);
    pointer-events: none;
  }
  .ai-glow::before {
    background:
      linear-gradient(105deg, transparent 30%, color-mix(in srgb, var(--ai-green) 22%, transparent) 46%, color-mix(in srgb, var(--ai-green) 26%, transparent) 50%, color-mix(in srgb, var(--ai-green) 22%, transparent) 54%, transparent 70%) 0 0 / 250% 100% no-repeat,
      linear-gradient(135deg, color-mix(in srgb, var(--ai-halo) 9%, transparent), color-mix(in srgb, var(--ai-teal) 6%, transparent));
    box-shadow: var(--ui-ai-shadow);
  }
  .ai-glow[data-ai='write']::before {
    background: linear-gradient(135deg, color-mix(in srgb, var(--ai-halo) 16%, transparent), color-mix(in srgb, var(--ai-teal) 12%, transparent) 50%, color-mix(in srgb, var(--ai-lime) 10%, transparent));
    box-shadow: var(--ui-ai-read-shadow);
  }
  /* Writing draws a gradient rim around the paragraph. */
  .ai-glow[data-ai='write']::after {
    padding: 1.5px;
    background: var(--ai-rim);
    -webkit-mask: linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0);
    -webkit-mask-composite: xor;
    mask: linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0);
    mask-composite: exclude;
  }
  @keyframes ai-sweep { from { background-position: 150% 0, 0 0; } to { background-position: -150% 0, 0 0; } }
  @media (prefers-reduced-motion: no-preference) {
    .ai-glow[data-ai='read']::before { animation: ai-sweep 1.6s linear infinite; }
    .ai-glow[data-ai='write']::before { animation: ai-pulse 1.4s ease-in-out infinite alternate; }
  }
  @media (prefers-reduced-motion: reduce) {
    .writing-body :global(.margin-mark) { transition: none; }
  }
  /* Plugin notes: a quiet icon in the end margin and a subtle underline on the
     decorated words. Severity shows as the icon shape and its label. */
  .writing-body :global(.margin-note) {
    position: absolute;
    top: calc(2px + var(--mark-gap, 0em) + (var(--mark-line, 1lh) - 22px) / 2);
    inset-inline-end: -22px;
    display: grid;
    place-items: center;
    inline-size: 20px;
    block-size: 22px;
    min-block-size: 0;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    box-shadow: none;
    color: var(--muted);
    cursor: pointer;
  }
  /* Match .margin-mark on narrow desks so the note stays clear of the paper's edge. */
  @container desk (max-width: 520px) {
    .writing-body :global(.margin-note) { inset-inline-end: -18px; inline-size: 18px; }
  }
  /* Reuse the 8px block hit area to keep margin tools inside the canvas. */
  @media screen {
    :global(.seamless) .writing-body :global(.margin-mark) { inset-inline-start: -12px; }
    :global(.seamless) .writing-body :global(.margin-note) { inset-inline-end: -12px; }
  }
  .writing-body :global(.margin-note[data-severity='warning']) { color: var(--warning, var(--ink)); }
  .writing-body :global(.margin-note[data-severity='error']) { color: var(--danger); }
  .writing-body :global(.margin-note:hover) { background: var(--hover); }
  .writing-body :global(.margin-note:is(:focus, :focus-visible)) { outline: none; }
  .writing-body :global(.margin-note:focus-visible) { background-color: var(--selection); }
  .ai-glow > :global(.margin-note) { visibility: hidden; }
  .diagnostic {
    position: fixed;
    inset: auto;
    margin: 0;
    display: none;
    inline-size: min(320px, calc(100vw - 16px));
    max-block-size: calc(100vh - 16px);
    overflow-y: auto;
    padding: 10px 12px;
    border: 0;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    color: var(--ink);
    font-family: var(--ui-font, inherit);
    font-size: var(--fs-13);
    line-height: 1.45;
    text-align: start;
  }
  .diagnostic:popover-open { display: block; }
  .diagnostic-list { display: grid; gap: 8px; align-content: start; grid-auto-rows: max-content; }
  .diagnostic-item { display: grid; gap: 4px; }
  .diagnostic-item strong { font-weight: 600; color: var(--muted); }
  .diagnostic-item[data-severity='error'] strong { color: var(--danger); }
  .diagnostic-item p { margin: 0; text-align: start; }
  .diagnostic-fixes { display: flex; flex-wrap: wrap; gap: 4px; }
  .diagnostic-fixes :global(button) { min-block-size: 26px; padding-inline: 8px; font-size: var(--fs-13); }
  :global(::highlight(edzet-info)) { text-decoration: underline dotted; text-decoration-color: var(--muted); text-underline-offset: 4px; }
  :global(::highlight(edzet-warning)) { text-decoration: underline wavy; text-decoration-color: var(--warning); text-underline-offset: 4px; }
  :global(::highlight(edzet-error)) { text-decoration: underline wavy; text-decoration-color: var(--danger); text-underline-offset: 4px; }

  /* Plugin margin marks and fold controls: a quiet row in the start margin,
     outside the margin mark, so the two never share a place. */
  .plugin-gutter {
    position: absolute;
    top: calc(2px + var(--mark-gap, 0em) + (var(--mark-line, 1lh) - 22px) / 2);
    inset-inline-end: calc(100% + 22px);
    display: flex;
    flex-direction: row-reverse;
    align-items: center;
    gap: 2px;
    block-size: 22px;
    font-family: var(--ui-font, inherit);
    font-size: var(--fs-11);
    line-height: 1;
    color: var(--muted);
  }
  .plugin-gutter :global(.gutter-item) {
    display: grid;
    place-items: center;
    min-inline-size: 18px;
    block-size: 20px;
    min-block-size: 0;
    padding: 0 2px;
    border: 0;
    border-radius: var(--r-option);
    background: transparent;
    box-shadow: none;
    color: inherit;
    font: inherit;
    opacity: .55;
  }
  .plugin-gutter :global(button.gutter-item) { cursor: pointer; }
  :is(.writing-preview:hover, .writing-preview:focus-within) > .plugin-gutter :global(.gutter-item), .plugin-gutter :global(.gutter-item[aria-expanded='false']) { opacity: 1; }
  .plugin-gutter :global(button.gutter-item:hover) { background: var(--hover); color: var(--ink); }
  .plugin-gutter :global(button.gutter-item:is(:focus, :focus-visible)) { outline: none; }
  .plugin-gutter :global(button.gutter-item:focus-visible) { background-color: var(--selection); }
  .ai-glow > .plugin-gutter { visibility: hidden; }
  /* On a narrow desk the margin holds one column, so the row drops under the margin mark. */
  @container desk (max-width: 520px) {
    .plugin-gutter { top: calc(26px + var(--mark-gap, 0em)); inset-inline-end: 100%; flex-direction: column; block-size: auto; }
  }
  /* A closed fold hides its blocks and says so under the block it folds under. */
  .writing-preview.folded { display: none; }
  .writing-body :global(.fold-note) {
    display: block;
    min-block-size: 0;
    margin: 2px 0 6px;
    padding: 1px 8px;
    border: 0;
    border-radius: var(--r-chip);
    background: var(--hover);
    box-shadow: none;
    color: var(--muted);
    font-family: var(--ui-font, inherit);
    font-size: var(--fs-12);
    line-height: 1.5;
    cursor: pointer;
  }
  .writing-body :global(.fold-note:hover) { color: var(--ink); }
  .writing-body :global(.fold-note:is(:focus, :focus-visible)) { outline: none; }
  .writing-body :global(.fold-note:focus-visible) { background-color: var(--selection); }
  /* Folds and margin marks are for the screen: paper gets the whole text and none of the controls. */
  @media print {
    .plugin-gutter, .writing-body :global(.fold-note) { display: none; }
    .writing-preview.folded { display: block; }
  }

  /* Live formatted citations and hanging-indent bibliography in Editing mode. */
  .writing-preview :global(.ez-cite) {
    unicode-bidi: isolate;
    border-radius: var(--r-link);
    padding-inline: 1.5px;
    transition: background-color 120ms var(--ease), color 120ms var(--ease);
  }
  .writing-preview :global(.ez-cite:hover) {
    background: var(--accent-tint);
    color: var(--accent);
  }
  .writing-preview :global(.ez-cite-missing) {
    color: var(--danger);
    text-decoration: underline wavy var(--danger);
    text-decoration-thickness: 1px;
    text-underline-offset: 3px;
  }
  .writing-preview :global(.ez-cite-missing:hover) {
    background: var(--danger-tint);
    color: var(--danger);
  }
  .writing-preview :global(.ez-cite-fnref a) {
    color: var(--accent);
    text-decoration: none;
    padding-inline: 1px;
    border-radius: var(--r-mark);
  }
  .writing-preview :global(.ez-cite-fnref a:hover) {
    background: var(--accent-tint);
  }
  .writing-preview :global(.ez-bibliography) {
    margin-block: 1em 0.5em;
  }
  .writing-preview :global(.ez-bib-title) {
    font-weight: 700;
    font-size: calc(var(--fs-normal) * 1.25);
    margin-block: 0 0.5em;
  }
  .writing-preview :global(.ez-bib-entry) {
    padding-inline-start: 0.5in;
    text-indent: -0.5in;
    margin-block: 0 0.55em;
  }
  .writing-preview :global(.ez-bib-empty) {
    color: var(--muted);
    font-style: italic;
    font-size: calc(var(--fs-normal) * .92);
  }

  /* Marks and AI glows belong to the editor and never reach paper. */
  @media print { .writing-body :global(.margin-mark), .ai-glow::before, .ai-glow::after { display: none; } }
  /* Citations print cleanly without editor chrome or empty bibliography placeholders. */
  @media print {
    .writing-preview :global(.ez-cite),
    .writing-preview :global(.ez-cite:hover) { background: transparent; color: inherit; padding-inline: 0; }
    .writing-preview :global(.ez-bibliography-empty) { display: none; }
  }
  /* Plugin notes and their underlines never reach paper either. */
  @media print {
    .writing-body :global(.margin-note), .diagnostic { display: none; }
    :global(::highlight(edzet-info)), :global(::highlight(edzet-warning)), :global(::highlight(edzet-error)) { text-decoration: none; }
  }
</style>
