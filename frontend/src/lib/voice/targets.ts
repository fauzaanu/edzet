// Target capture and safe text insertion for host Voice Input across
// Chat Composer, Inline Action Slip, Document Editor, and focused Slides/Sheets
// or generic inputs. Pure smart-spacing logic is exported for Node tests.
import { canvasStatus } from '../canvas/canvasStatus.svelte'
import { editorBridge, type EditorSelection } from '../plugins/editorBridge'
import { editor } from '../stores/editor.svelte'
import { workspaceMode } from '../stores/mode.svelte'
import { presence } from '../stores/presence.svelte'
import { studio } from '../stores/workspace.svelte'

export type VoiceTargetKind = 'chat' | 'inline' | 'document' | 'canvas' | 'input' | 'contenteditable' | 'none'

export interface ExplicitVoiceTarget {
  kind?: VoiceTargetKind
  element?: HTMLTextAreaElement | HTMLInputElement | null
  canInsert?: () => boolean
}

export interface VoiceTargetSnapshot {
  kind: VoiceTargetKind
  element?: HTMLTextAreaElement | HTMLInputElement | HTMLElement
  selectionStart?: number
  selectionEnd?: number
  documentId?: string
  documentSelection?: EditorSelection | null
  range?: Range | null
  canInsert?: () => boolean
}

export interface VoiceInsertResult {
  inserted: boolean
  reason?: string
}

const openingChars = new Set(['(', '[', '{', '"', "'", '“', '‘', '/', '-', '—', '«', '‹'])
const closingChars = new Set(['.', ',', ';', ':', '!', '?', ')', ']', '}', '”', '’', '،', '؛', '؟', '»', '›', '…'])

let documentCanvasCovered = false

/** Updated by App.svelte whenever a studio view, plugin tab, or replacing view covers the editor. */
export function setDocumentCanvasCovered(covered: boolean) {
  documentCanvasCovered = covered
}

function isDocumentSurfaceVisible(): boolean {
  if (!editor.draft) return false
  if (
    editor.draft.document.kind === 'presentation' ||
    editor.draft.document.kind === 'spreadsheet' ||
    editor.draft.document.kind === 'canvas' ||
    editor.draft.document.kind === 'browser'
  ) return false
  if (!editorBridge.current || editorBridge.current.documentId !== editor.draft.document.id) return false
  if (editor.pagesView || workspaceMode.pluginTab || documentCanvasCovered) return false
  if (typeof document !== 'undefined' && typeof document.querySelector === 'function') {
    if (document.querySelector('.studio-stage')) return false
    const pane = document.querySelector<HTMLElement>('.writing-pane')
    if (pane && (pane.hidden || pane.inert)) return false
    const sheet = document.querySelector<HTMLElement>('.sheet')
    if (sheet && sheet.hidden) return false
  }
  return true
}

/**
 * Adds natural leading/trailing spaces when inserting a spoken transcript
 * between existing characters. Respects both Latin and Dhivehi/Thaana punctuation.
 */
export function smartSpaceText(beforeChar: string, rawText: string, afterChar: string): string {
  const text = rawText.trim()
  if (!text) return ''
  const first = text[0] ?? ''
  const last = text[text.length - 1] ?? ''
  const needsLeading =
    !!beforeChar &&
    !/\s/.test(beforeChar) &&
    !openingChars.has(beforeChar) &&
    !closingChars.has(first)
  const needsTrailing =
    !!afterChar &&
    !/\s/.test(afterChar) &&
    !closingChars.has(afterChar) &&
    !openingChars.has(last)
  return (needsLeading ? ' ' : '') + text + (needsTrailing ? ' ' : '')
}

function isEditableTextInput(el: Element | null): el is HTMLTextAreaElement | HTMLInputElement {
  if (!el) return false
  if (typeof HTMLTextAreaElement !== 'undefined' && el instanceof HTMLTextAreaElement) return true
  if (typeof HTMLInputElement !== 'undefined' && el instanceof HTMLInputElement) {
    const type = (el.type || 'text').toLowerCase()
    return ['text', 'search', 'url', 'email', 'tel', ''].includes(type)
  }
  return false
}

function isContentEditableEl(el: Element | null): el is HTMLElement {
  if (!el || typeof HTMLElement === 'undefined' || !(el instanceof HTMLElement)) return false
  return el.isContentEditable
}

/**
 * Captures the active insertion surface at the moment dictation starts so
 * clicking host controls or brief focus shifts never lose the target caret.
 */
export function captureVoiceTarget(explicit?: ExplicitVoiceTarget): VoiceTargetSnapshot {
  if (explicit?.element) {
    const el = explicit.element
    const start = el.selectionStart ?? el.value.length
    const end = el.selectionEnd ?? start
    return {
      kind: explicit.kind ?? 'input',
      element: el,
      selectionStart: start,
      selectionEnd: end,
      canInsert: explicit.canInsert,
    }
  }

  const active = typeof document !== 'undefined' ? document.activeElement : null
  if (isEditableTextInput(active) && !active.disabled && !active.readOnly) {
    if (active.closest('#bottom-chat')) {
      const start = active.selectionStart ?? active.value.length
      return { kind: 'chat', element: active, selectionStart: start, selectionEnd: active.selectionEnd ?? start }
    }
    if (active.closest('.inline-slip')) {
      const start = active.selectionStart ?? active.value.length
      return { kind: 'inline', element: active, selectionStart: start, selectionEnd: active.selectionEnd ?? start }
    }
    // Edits inside the writing canvas go through editorBridge so undo, blocks,
    // decorations and AI edit locks stay consistent. TableEditor cells and
    // plugin live block inputs sit outside .writing-input and stay normal inputs.
    if (active.closest('.writing-input') && editor.draft) {
      return {
        kind: 'document',
        documentId: editor.draft.document.id,
        documentSelection: editorBridge.current?.getSelection() ?? null,
      }
    }
    const start = active.selectionStart ?? active.value.length
    return { kind: 'input', element: active, selectionStart: start, selectionEnd: active.selectionEnd ?? start }
  }

  if (isContentEditableEl(active)) {
    if (active.closest('.writing-input') && editor.draft) {
      return { kind: 'document', documentId: editor.draft.document.id, documentSelection: editorBridge.current?.getSelection() ?? null }
    }
    let clonedRange: Range | null = null
    const sel = typeof window !== 'undefined' ? window.getSelection() : null
    if (sel && sel.rangeCount > 0) {
      const r = sel.getRangeAt(0)
      if (active.contains(r.commonAncestorContainer)) clonedRange = r.cloneRange()
    }
    return { kind: 'contenteditable', element: active, range: clonedRange }
  }

  // Default to the open document when triggered from Status bar or Mod+Shift+M,
  // only when the writing bridge is attached and visibly uncovered.
  if (isDocumentSurfaceVisible() && editor.draft) {
    return {
      kind: 'document',
      documentId: editor.draft.document.id,
      documentSelection: editorBridge.current?.getSelection() ?? null,
    }
  }

  // When Canvas mode is active with no focused inline editor, dictate onto a sticky note.
  if (
    editor.draft?.document.kind === 'canvas' &&
    !workspaceMode.pluginTab &&
    !documentCanvasCovered
  ) {
    return {
      kind: 'canvas',
      documentId: editor.draft.document.id,
    }
  }

  return { kind: 'none' }
}

function insertIntoTextControl(
  el: HTMLTextAreaElement | HTMLInputElement,
  target: VoiceTargetSnapshot,
  rawText: string,
): VoiceInsertResult {
  if (!el.isConnected) return { inserted: false, reason: 'The input field was closed.' }
  if (el.disabled || el.readOnly) return { inserted: false, reason: 'The input field is currently locked.' }
  if (target.canInsert && !target.canInsert()) return { inserted: false, reason: 'The target is busy right now.' }

  const value = el.value
  const focused = typeof document !== 'undefined' && document.activeElement === el
  const rawStart = focused && el.selectionStart !== null ? el.selectionStart : (target.selectionStart ?? value.length)
  const rawEnd = focused && el.selectionEnd !== null ? el.selectionEnd : (target.selectionEnd ?? rawStart)
  const start = Math.max(0, Math.min(value.length, rawStart))
  const end = Math.max(start, Math.min(value.length, rawEnd))

  const beforeChar = start > 0 ? value[start - 1] : ''
  const afterChar = end < value.length ? value[end] : ''
  const spaced = smartSpaceText(beforeChar, rawText, afterChar)
  if (!spaced) return { inserted: true }

  const next = value.slice(0, start) + spaced + value.slice(end)
  const nextPos = start + spaced.length
  el.value = next
  try {
    el.setSelectionRange(nextPos, nextPos)
  } catch {
    // Some input types ignore selection ranges.
  }
  target.selectionStart = nextPos
  target.selectionEnd = nextPos
  // Notify Svelte reactive bindings; never auto-submit.
  el.dispatchEvent(new Event('input', { bubbles: true }))
  return { inserted: true }
}

function insertIntoDocument(target: VoiceTargetSnapshot, rawText: string): VoiceInsertResult {
  const draft = editor.draft
  if (!draft) return { inserted: false, reason: 'No document is open.' }
  if (target.documentId && draft.document.id !== target.documentId) {
    return { inserted: false, reason: 'Another document is now open.' }
  }
  const docId = draft.document.id
  if (editor.locked || presence.locking(docId).length > 0) {
    return { inserted: false, reason: 'Document is locked while AI is editing.' }
  }
  if (editor.inlinePaused) return { inserted: false, reason: 'Inline AI review is active.' }
  if (editor.conflict) return { inserted: false, reason: 'Resolve the document conflict first.' }
  if (studio.switching) return { inserted: false, reason: 'Workspace is switching.' }

  const body = (draft.document.body ?? '').replace(/\r\n?/g, '\n')
  const bridge = editorBridge.current && editorBridge.current.documentId === docId ? editorBridge.current : null
  const sel = bridge?.getSelection() ?? target.documentSelection ?? null

  if (bridge && sel) {
    const start = Math.max(0, Math.min(body.length, sel.start))
    const end = Math.max(start, Math.min(body.length, sel.end))
    const beforeChar = start > 0 ? body[start - 1] : ''
    const afterChar = end < body.length ? body[end] : ''
    const spaced = smartSpaceText(beforeChar, rawText, afterChar)
    if (!spaced) return { inserted: true }
    const ok = bridge.replaceRange(start, end, spaced)
    if (!ok) return { inserted: false, reason: 'Document could not accept text right now.' }
    const nextPos = start + spaced.length
    target.documentSelection = { start: nextPos, end: nextPos, text: '' }
    return { inserted: true }
  }

  // Fallback when no block caret is active: append a paragraph cleanly.
  const trimmed = rawText.trim()
  if (!trimmed) return { inserted: true }
  const gap = !body.trim() ? '' : body.endsWith('\n\n') ? '' : body.endsWith('\n') ? '\n' : '\n\n'
  editor.editDocument({ body: body + gap + trimmed })
  const endPos = body.length + gap.length + trimmed.length
  target.documentSelection = { start: endPos, end: endPos, text: '' }
  return { inserted: true }
}

function adjacentCharsAtRange(range: Range): { beforeChar: string; afterChar: string } {
  const container = range.startContainer
  const offset = range.startOffset
  const textNodeType = typeof Node !== 'undefined' ? Node.TEXT_NODE : 3
  if (container.nodeType === textNodeType) {
    const content = container.textContent ?? ''
    return {
      beforeChar: offset > 0 ? content[offset - 1] : '',
      afterChar: offset < content.length ? content[offset] : '',
    }
  }
  const children = container.childNodes
  let beforeChar = ''
  for (let i = offset - 1; i >= 0; i--) {
    const content = children[i]?.textContent ?? ''
    if (content.length) {
      beforeChar = content[content.length - 1]
      break
    }
  }
  let afterChar = ''
  for (let i = offset; i < children.length; i++) {
    const content = children[i]?.textContent ?? ''
    if (content.length) {
      afterChar = content[0]
      break
    }
  }
  return { beforeChar, afterChar }
}

function insertIntoContentEditable(
  el: HTMLElement,
  target: VoiceTargetSnapshot,
  rawText: string,
): VoiceInsertResult {
  if (!el.isConnected || !el.isContentEditable) {
    return { inserted: false, reason: 'The editable element is no longer available.' }
  }
  const text = rawText.trim()
  if (!text) return { inserted: true }

  const sel = typeof window !== 'undefined' ? window.getSelection() : null
  let range: Range | null = null
  if (sel && sel.rangeCount > 0 && el.contains(sel.getRangeAt(0).commonAncestorContainer)) {
    range = sel.getRangeAt(0)
  } else if (target.range && el.contains(target.range.commonAncestorContainer)) {
    range = target.range
  }

  if (range) {
    range.deleteContents()
    const { beforeChar, afterChar } = adjacentCharsAtRange(range)
    const spaced = smartSpaceText(beforeChar, text, afterChar)
    const node = document.createTextNode(spaced)
    range.insertNode(node)
    range.setStartAfter(node)
    range.collapse(true)
    target.range = range.cloneRange()
    if (sel) {
      sel.removeAllRanges()
      sel.addRange(range)
    }
  } else {
    const existing = el.textContent ?? ''
    const spaced = smartSpaceText(existing.slice(-1), text, '')
    el.appendChild(document.createTextNode(spaced))
  }
  el.dispatchEvent(new Event('input', { bubbles: true }))
  return { inserted: true }
}

/**
 * Inserts transcribed text into the captured target surface, respecting AI edit
 * locks, IME composition, conflict state, and disconnected/disabled controls.
 */
export function insertIntoVoiceTarget(
  target: VoiceTargetSnapshot,
  rawText: string,
  options: { isComposing?: boolean } = {},
): VoiceInsertResult {
  if (options.isComposing) {
    return { inserted: false, reason: 'IME composition is active.' }
  }
  if (!rawText.trim()) return { inserted: true }

  if ((target.kind === 'chat' || target.kind === 'inline' || target.kind === 'input') && target.element) {
    return insertIntoTextControl(target.element as HTMLTextAreaElement | HTMLInputElement, target, rawText)
  }
  if (target.kind === 'document') {
    return insertIntoDocument(target, rawText)
  }
  if (target.kind === 'canvas' && target.documentId) {
    const ok = canvasStatus.insertVoiceText(target.documentId, rawText)
    return ok ? { inserted: true } : { inserted: false, reason: 'Canvas board is not editable right now.' }
  }
  if (target.kind === 'contenteditable' && target.element) {
    return insertIntoContentEditable(target.element, target, rawText)
  }
  return { inserted: false, reason: 'No editable text target is open.' }
}
