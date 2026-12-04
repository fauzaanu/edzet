<script lang="ts">
  import { t } from '../i18n.svelte'
  import { Bold, ClipboardPaste, Code, Copy, Heading1, Heading2, Heading3, Highlighter, ImagePlus, Italic, Link, List, ListOrdered, Puzzle, Quote, Scissors, Slash, Sparkles, Strikethrough, TextSelect } from '@lucide/svelte'
  import { contextMenu, type MenuEntry } from '../stores/contextMenu.svelte'
  import { onMount, tick, untrack } from 'svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { markdownBlocks, markdownOutline, markdownReferences, type OutlineHeading } from '../markdown'
  import type { Token } from 'marked'
  import { workspace } from '../api/workspace'
  import { mediaKind, mediaMarkdown, readMediaBase64 } from '../media'
  import { settings } from '../stores/settings.svelte'
  import { readSelection, type TextSelection } from './selection'
  import { detectBlockDirection, normalizeDocumentDirection, resolveDocumentDirection, type DocumentDirection } from './direction'
  import { formatSelection, type Format } from './formatting'
  import { imageProviders, providers, type AIChoice, type HarnessId } from '../ai/providers'
  import InlineReview, { type InlineCommand, type SelectionAction } from '../ai/InlineReview.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import SlashMenu, { commands, type SlashItem } from './SlashMenu.svelte'
  import SelectionAI from './SelectionAI.svelte'
  import { firstCommandToken, matchingModels, showInTopLayer, slashAt, type CaretAnchor } from './slash'
  import { editorBridge, type EditorSelection } from '../plugins/editorBridge'
  import { plugins, type SelectionActionEntry } from '../plugins/runtime.svelte'

  let { documentId, title = '', value, direction = 'auto', oninput, onsetup, onoutline, label, disabled = false }: {
    documentId: string
    title?: string
    onsetup: () => void
    value: string
    direction?: DocumentDirection
    onoutline?: (headings: OutlineHeading[]) => void
    oninput: (value: string) => void
    label?: string
    disabled?: boolean
  } = $props()

  type BlockRange = { start: number; end: number }
  type ActiveBlock = BlockRange & { padding?: { before: string; after: string } }
  let editing = $state.raw<ActiveBlock | null>(null)
  let editSession = $state(0)
  let movingFocus = false
  let documentText = $state(untrack(() => value))
  let writingBody: HTMLDivElement
  let canvas: HTMLTextAreaElement
  let measure: HTMLDivElement
  let bubble = $state<HTMLDivElement>()
  let anchor = $state<CaretAnchor | null>(null)
  const menuId = $props.id()
  let selectionAI = $state.raw<{ source: string; caret: TextSelection } | null>(null)
  let selectionPending = $state(false)
  let slash = $state<ReturnType<typeof slashAt>>(null)
  let slashAnchor = $state<CaretAnchor | null>(null)
  let active = $state(0)
  let dismissed = false
  let launching = false
  let composing = $state(false)
  let importingMedia = $state(false)
  let mediaError = $state<'mediaImportError' | 'mediaEditChanged' | null>(null)
  let commandDraft = $state<{
    text: string; offset: number; source: string; anchor: CaretAnchor
    harness: HarnessId | null; model: string | null
    action: 'insert' | 'imagine'
  } | null>(null)
  let promptInput: HTMLInputElement
  let picking = $state<'provider' | 'model' | null>(null)
  let commandError = $state('')
  let inline = $state.raw<{ command: InlineCommand; source: string; caret: TextSelection } | null>(null)
  let inlineBody = $state<string | null>(null)
  let inlineEditable = $state(false)
  let readOnly = $derived(!!inline && !inlineEditable)
  let imagine = $derived(commandDraft?.action === 'imagine')
  let imagePreview = $derived(inline?.command.action === 'imagine' && inlineBody !== null && inlineBody !== inline.source)
  let provider = $derived(providers.find(item => item.id === commandDraft?.harness))
  let defaultProvider = $derived(providers.find(item => item.id === assistant.defaultProvider))
  let defaultImageProvider = $derived(imageProviders.find(item => item.id === assistant.defaultImageProvider))
  let models = $derived(provider ? [{ id: '', label: t('defaultModel') },
    ...(imagine ? assistant.imageModelChoices(provider.id) : assistant.modelChoices(provider.id))] : [])
  let commandMatches = $derived(commands.filter(item => ('/' + item.token).startsWith(slash?.text.toLowerCase() ?? '')))
  // Commands that plugins registered follow the built-in ones.
  let pluginMatches = $derived(plugins.slashCommands.filter(item => ('/' + item.token).startsWith(slash?.text.toLowerCase() ?? '')))
  let items = $derived.by((): SlashItem[] => {
    if (!commandDraft) {
      return slash ? [
        ...commandMatches.map(item => ({ ...item, token: '/' + item.token, label: t(item.label) })),
        ...pluginMatches.map(item => ({ token: '/' + item.token, label: item.name, icon: Puzzle, title: item.description })),
      ] : []
    }
    const query = picking ? '' : commandDraft.text.trimStart()
    if (/\s/.test(query)) return []
    if (provider) {
      return commandDraft.model === null
        ? matchingModels(models, query).map(model => ({ token: model.id || 'default', label: model.label }))
        : []
    }
    const choices = imagine ? imageProviders : providers
    const implicit = imagine ? assistant.defaultImageProvider : assistant.defaultProvider
    return choices.filter(item => item.token.startsWith(query.toLowerCase())).map(item => ({
      token: item.token, label: item.label,
      detail: implicit === item.id ? t('defaultModel') :
        t(!assistant.harnesses ? 'checking' : item.id === 'openrouter'
          ? assistant.available(item.id) ? 'configured' : 'notConfigured'
          : assistant.available(item.id) ? 'installed' : 'missing'),
      disabled: !(imagine ? assistant.imageAvailable(item.id) : assistant.available(item.id)),
    }))
  })
  let activeItem = $derived(items[active] && !items[active].disabled ? active :
    commandDraft ? -1 : items.findIndex(item => !item.disabled))
  let hint = $derived(provider && commandDraft?.model === null && !assistant.models[provider.id] ? t('checking') : '')
  let menuAnchor = $derived(commandDraft?.anchor ?? slashAnchor)
  let showSlash = $derived(!!menuAnchor && (!!commandDraft || !!items.length) && !inline && !importingMedia &&
    !composing)
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)

  $effect(() => {
    const id = provider?.id
    if (id && assistant.available(id)) void assistant.discover(id)
  })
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
    { id: 'link', icon: Link, label: t('link'), shortcut: command + 'K' },
    { id: 'heading1', icon: Heading1, label: t('heading1') },
    { id: 'heading2', icon: Heading2, label: t('heading2') },
    { id: 'heading3', icon: Heading3, label: t('heading3') },
    { id: 'bullets', icon: List, label: t('bulletList') },
    { id: 'numbers', icon: ListOrdered, label: t('numberedList') },
    { id: 'quote', icon: Quote, label: t('blockquote') },
  ] as const)
  const shortcuts: Record<string, Format> = {
    b: 'bold', i: 'italic', 'shift+h': 'highlight', 'shift+x': 'strike', '`': 'code', k: 'link',
  }
  let composingValue = $state('')
  let body = $derived(inlineBody ?? documentText.replace(/\r\n?/g, '\n'))
  let prefix = $derived(editing ? body.slice(0, editing.start) : body)
  let suffix = $derived(editing ? body.slice(editing.end) : '')
  let references = $derived(markdownReferences(body))
  let previousBlocks = $derived(markdownBlocks(prefix, references))
  let nextBlocks = $derived(markdownBlocks(suffix, references))
  let blocks = $derived([
    ...previousBlocks,
    ...(editing ? [null] : []),
    ...nextBlocks.map(block => ({ ...block, start: block.start + editing!.end, end: block.end + editing!.end })),
  ])
  let displayed = $derived(composing ? composingValue : editing ? body.slice(editing.start, editing.end) : '')
  // The block type drives vertical rhythm on the paper (see .writing-body in app.css).
  let activeKind = $derived(editing ? blockKind(markdownBlocks(displayed)[0]?.token) : 'p')
  let explicitDirection = $derived(normalizeDocumentDirection(direction))
  let resolvedDocumentDirection = $derived(resolveDocumentDirection(explicitDirection, body, title))
  let activeBlockDirection = $derived(explicitDirection === 'auto'
    ? (detectBlockDirection(displayed) ?? resolvedDocumentDirection)
    : explicitDirection)

  function blockKind(token?: Token): string {
    if (!token) return 'p'
    return token.type === 'heading' ? 'h' + token.depth : token.type
  }

  $effect(() => {
    const next = value
    untrack(() => {
      if (next === documentText) return
      documentText = next
      if (!inline) endEdit()
      // Offsets from before an outside change no longer point at the same text.
      lastSelection = null
    })
  })

  $effect(() => {
    if (onoutline) onoutline(markdownOutline(body))
  })

  export async function focusBlock(start: number) {
    if (!inline && !composing && !importingMedia) endEdit()
    await tick()
    const target = writingBody?.querySelector<HTMLElement>('[data-block-start="' + start + '"]')
      ?? (editing && start >= editing.start && start <= editing.end ? canvas : undefined)
    target?.focus({ preventScroll: true })
    target?.scrollIntoView({ block: 'center', inline: 'nearest' })
  }

  export function focusStart() {
    const first = markdownBlocks(body, references)[0]
    if (!first) return startEmptyBlock()
    return focusBlock(first.start)
  }

  function updateDocument(text: string) {
    documentText = text
    oninput(text)
  }

  function acceptInput(text: string) {
    if (!editing || readOnly) return
    const padding = text ? editing.padding : undefined
    const start = editing.start + (padding?.before.length ?? 0)
    const next = prefix + (padding?.before ?? '') + text + (padding?.after ?? '') + suffix
    if (inline && inline.command.action !== 'insert') {
      const before = inline.source.slice(0, inline.caret.start)
      const after = inline.source.slice(inline.caret.end)
      if (next.length < before.length + after.length || !next.startsWith(before) || !next.endsWith(after)) {
        const caret = Math.max(before.length - start, Math.min(canvas.selectionStart, displayed.length))
        canvas.value = displayed
        canvas.setSelectionRange(caret, caret)
        return
      }
    }
    if (text || !editing.padding) editing = { start, end: start + text.length }
    if (inline) inlineBody = next
    else updateDocument(next)
  }

  function startEmptyBlock(offset = body.length) {
    const left = body.slice(0, offset)
    const right = body.slice(offset)
    const before = left.trim() ? '\n'.repeat(Math.max(0, 2 - (left.match(/\n+$/)?.[0].length ?? 0))) : ''
    const after = right.trim() ? '\n'.repeat(Math.max(0, 2 - (right.match(/^\n+/)?.[0].length ?? 0))) : ''
    return editBlock({ start: offset, end: offset, padding: { before, after } }, 0)
  }

  async function editBlock(block: ActiveBlock, start: number, end = start, direction: TextSelection['direction'] = 'none') {
    if (disabled || inline || composing || importingMedia) return
    closeCommand(false)
    closeSelectionAI(false)
    anchor = slashAnchor = slash = null
    undo = null
    dismissed = true
    movingFocus = true
    editing = block
    editSession++
    await tick()
    if (editing === block && canvas?.isConnected) {
      canvas.focus({ preventScroll: true })
      canvas.setSelectionRange(start, end, direction)
      revealCaret()
    }
    movingFocus = false
  }

  // Plugins read and edit the canvas through this bridge. The last selection
  // is kept so a plugin panel or button that takes focus can still act on it.
  let lastSelection: { start: number; end: number; body: string } | null = null

  function liveSelection(): EditorSelection | null {
    if (!editing || inline || composing || !canvas?.isConnected) return null
    const local = readSelection(canvas)
    return { start: editing.start + local.start, end: editing.start + local.end, text: local.text }
  }

  function pluginSelection(): EditorSelection | null {
    if (inline) return null
    const live = liveSelection()
    if (live) return live
    if (!lastSelection || lastSelection.body !== body) return null
    const { start, end } = lastSelection
    return { start, end, text: body.slice(start, end) }
  }

  function pluginReplace(start: number, end: number, text: string) {
    if (disabled || inline || composing || importingMedia || !Number.isInteger(start) || !Number.isInteger(end) ||
        start < 0 || end < start || end > body.length) return false
    if (start === end && !text) return true
    if (editing && canvas?.isConnected && !canvas.matches(':disabled') && start >= editing.start && end <= editing.end) {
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

  function runPluginSelection(action: SelectionActionEntry) {
    const selection = liveSelection()
    if (!selection || selection.start === selection.end || readOnly || canvas.matches(':disabled')) return
    plugins.runSelectionAction(action, selection)
  }

  function endEdit() {
    const selection = liveSelection()
    if (selection) lastSelection = { start: selection.start, end: selection.end, body }
    closeSelectionAI(false)
    anchor = slashAnchor = slash = null
    editing = null
    undo = null
  }

  async function exitBlock() {
    const start = editing?.start
    endEdit()
    await tick()
    const target = writingBody?.querySelector<HTMLElement>('[data-block-start="' + start + '"]')
      ?? writingBody?.querySelector<HTMLElement>('.writing-append')
    target?.focus({ preventScroll: true })
  }

  async function checkBlur() {
    await tick()
    const focus = document.activeElement
    if (!movingFocus && !composing && !importingMedia && !inline && !commandDraft &&
      focus !== canvas && !bubble?.contains(focus) && !focus?.closest('.context-menu')) endEdit()
    queuePosition()
  }

  function interactive(target: EventTarget | null) {
    return target instanceof Element && !!target.closest('a, audio, video')
  }

  function clickBlock(event: MouseEvent, block: BlockRange) {
    if (interactive(event.target) || window.getSelection()?.isCollapsed === false) return
    // Use the clicked glyph for plain text, with the end as a fallback for formatted content.
    const range = document.caretRangeFromPoint(event.clientX, event.clientY)
    const raw = body.slice(block.start, block.end)
    const text = range?.startContainer
    const index = text instanceof Text && text.length ? raw.indexOf(text.data) : -1
    void editBlock(block, index >= 0 && range ? index + range.startOffset : raw.length)
  }

  function blockKey(event: KeyboardEvent) {
    if (!editing || inline || event.shiftKey || event.altKey) return false
    const { selectionStart: start, selectionEnd: end, value: text } = canvas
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
      const paragraphBreak = (token?.type === 'paragraph' || token?.type === 'list' || token?.type === 'blockquote')
        && start === text.length && text.endsWith('\n')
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
      if (editing.padding) void editBlock(previous, previous.raw.length)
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
  let undo: { before: string; after: string; selection: TextSelection } | null = null
  let replacing = false

  function input(event: Event) {
    if (replacing) return
    const { data, inputType, isComposing } = event as InputEvent
    if (composing || isComposing) {
      composingValue = canvas.value
      return
    }
    undo = null
    acceptInput(canvas.value)
    syncSlash(true)
    if (slash?.action && inputType === 'insertText' && data === ' ') beginCommand(slash, slash.action)
    if (inputType === 'insertFromPaste' || inputType === 'insertFromDrop') alignBlockToCaret()
    queuePosition()
  }

  function alignBlockToCaret() {
    if (!editing || inline || !canvas || document.activeElement !== canvas) return
    const { start, end, direction } = readSelection(canvas)
    if (start !== end && !canvas.value.includes('\n')) return
    const parts = markdownBlocks(canvas.value)
    if (!parts.length || parts.length === 1 && parts[0].end === canvas.value.length) return
    const offset = editing.start
    const block = parts.find(item => item.start <= start && item.end >= end)
    if (block) void editBlock({ start: offset + block.start, end: offset + block.end }, start - block.start, end - block.start, direction)
    else if (start === end) void startEmptyBlock(offset + start)
  }

  function beforeInput(event: InputEvent) {
    if (inlineEditable && inline && inline.command.action !== 'insert' && (
      (editing?.start ?? 0) + canvas.selectionStart < inline.caret.start ||
      (editing?.start ?? 0) + canvas.selectionEnd > body.length - (inline.source.length - inline.caret.end)
    )) {
      event.preventDefault()
      return
    }
  }

  async function undoFallback() {
    if (!undo) return
    const { before, selection } = undo
    undo = null
    acceptInput(before)
    await tick()
    canvas.setSelectionRange(selection.start, selection.end, selection.direction)
    queuePosition()
  }

  function keydown(event: KeyboardEvent) {
    if (event.isComposing || composing || readOnly) return
    if (event.key === 'Escape' && !inline) {
      event.preventDefault()
      void exitBlock()
      return
    }
    if (!(event.metaKey || event.ctrlKey || event.altKey)) {
      if (slash && !event.shiftKey && slashKey(event)) return
      blockKey(event)
      return
    }
    if (event.altKey) return
    const key = event.key.toLowerCase()
    if (key === 'j' && !event.shiftKey && !inline && canvas.selectionStart !== canvas.selectionEnd) {
      event.preventDefault()
      if (!event.repeat) openSelectionAI()
      return
    }
    if (key === 'z' && !event.shiftKey && undo && canvas.value === undo.after) {
      event.preventDefault()
      void undoFallback()
      return
    }
    const format = shortcuts[(event.shiftKey ? 'shift+' : '') + key]
    if (format) {
      event.preventDefault()
      if (!event.repeat) formatText(format)
    }
  }

  function formatText(format: Format) {
    if (composing || readOnly || canvas.matches(':disabled')) return
    const selection = readSelection(canvas)
    replaceText(formatSelection(canvas.value, selection, format))
  }

  function replaceText(edit: ReturnType<typeof formatSelection>) {
    const selection = readSelection(canvas)
    const before = canvas.value
    undo = null
    canvas.focus({ preventScroll: true })
    canvas.setSelectionRange(edit.start, edit.end)
    replacing = true
    const inserted = edit.text ? document.execCommand('insertText', false, edit.text) : document.execCommand('delete')
    replacing = false
    if (!inserted) {
      canvas.setRangeText(edit.text, edit.start, edit.end, 'end')
      undo = { before, after: canvas.value, selection }
    }
    acceptInput(canvas.value)
    canvas.setSelectionRange(edit.start + edit.from, edit.start + edit.to, selection.direction)
    syncSlash(true)
    queuePosition()
  }

  function syncSlash(edited = false) {
    if (edited) dismissed = false
    const next = !!canvas && !dismissed && !commandDraft && !inline && !composing && document.activeElement === canvas
      && !canvas.matches(':disabled')
      && canvas.selectionStart === canvas.selectionEnd ? slashAt(canvas.value, canvas.selectionEnd) : null
    if ((next || slash) && (next?.start !== slash?.start || next?.text !== slash?.text)) {
      slash = next
      active = 0
    }
  }

  function caretRect(offset: number) {
    const node = measure?.firstChild
    if (!(node instanceof Text) || node.length < offset) return null
    const range = document.createRange()
    range.setStart(node, offset)
    range.collapse(true)
    let rect = range.getBoundingClientRect()
    if (!rect.height) {
      // WebKit can omit a collapsed rectangle between bidi runs. Give the caret a measurable range.
      node.insertData(offset, '\u200b')
      range.setStart(node, offset)
      range.setEnd(node, offset + 1)
      rect = range.getBoundingClientRect()
      node.deleteData(offset, 1)
    }
    return rect.height ? rect : null
  }

  function revealCaret() {
    const rect = caretRect(canvas.selectionEnd)
    const pane = canvas.closest('.writing-pane')
    if (!rect || !pane) return
    const bounds = pane.getBoundingClientRect()
    const dock = pane.querySelector('.inline-pill')?.getBoundingClientRect()
    const top = bounds.top + 10
    const bottom = (dock?.top ?? bounds.bottom) - 12
    if (rect.bottom > bottom) pane.scrollTop += rect.bottom - bottom
    else if (rect.top < top) pane.scrollTop -= top - rect.top
  }

  function caretAnchor(offset: number) {
    const rect = caretRect(offset)
    if (!canvas || !rect) return null
    const top = rect.top - canvas.scrollTop
    const bottom = rect.bottom - canvas.scrollTop
    const pane = canvas.closest('.writing-pane')?.getBoundingClientRect()
    if (!rect.height || bottom < (pane?.top ?? 0) || top > (pane?.bottom ?? viewportHeight)) return null
    return { x: rect.x - canvas.scrollLeft, top, bottom }
  }

  function pick(index: number) {
    const item = items[index]
    if (!item || item.disabled) return
    if (commandDraft) {
      if (provider) {
        commandDraft.model = item.token === 'default' ? '' : item.token
      } else {
        commandDraft.harness = providers.find(itemProvider => itemProvider.token === item.token)?.id ?? null
        commandDraft.model = null
      }
      if (!picking) commandDraft.text = ''
      picking = null
      active = -1
      promptInput.focus()
      return
    }
    if (!slash) return
    const { start, end } = slash
    const block = commandMatches[index]
    if (!block) {
      const command = pluginMatches[index - commandMatches.length]
      if (!command) return
      // Remove the typed token, then let the plugin act at the caret.
      replaceText({ start, end, text: '', from: 0, to: 0 })
      plugins.runSlashCommand(command)
      return
    }
    if (block.token === 'ai' || block.token === 'imagine') {
      beginCommand(slash, block.token === 'imagine' ? 'imagine' : 'insert')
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
    return !!canvas?.isConnected && !canvas.matches(':disabled') && !composing && !inline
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
      for (const file of files) {
        try {
          const encoded = await readMediaBase64(file)
          if (!canImportMedia()) break
          paths.push(await workspace.ImportMediaBytes(file.name, encoded))
        } catch {
          mediaError = 'mediaImportError'
        }
      }
      return paths
    })
  }

  function dragOver(event: DragEvent) {
    const transfer = event.dataTransfer
    if (transfer?.types.includes('Files')) {
      event.preventDefault()
      transfer.dropEffect = !disabled && !inline && !composing && !importingMedia ? 'copy' : 'none'
    }
  }

  async function dropFiles(event: DragEvent, block?: BlockRange, append = false) {
    const files = Array.from(event.dataTransfer?.files ?? [])
    if (!files.length) return
    event.preventDefault()
    if (block) await editBlock(block, block.end - block.start)
    else if (append || !editing) await startEmptyBlock()
    if (canvas) importFiles(files)
  }

  function pasteImage(event: ClipboardEvent) {
    if (!canImportMedia() || !event.clipboardData) return
    const clipboard = event.clipboardData
    const files = clipboard.files.length ? Array.from(clipboard.files)
      : Array.from(clipboard.items).flatMap(item => item.getAsFile() ?? [])
    const images = files.filter(file => file.type.startsWith('image/') || mediaKind(file.name) === 'image')
    if (!images.length) return
    event.preventDefault()
    importFiles(images.map(file => {
      if (mediaKind(file.name) === 'image') return file
      const extension = file.type.slice('image/'.length).split('+')[0]
      return new File([file], 'image.' + extension, { type: file.type })
    }))
  }

  function slashKey(event: KeyboardEvent) {
    const usable = items.map((item, index) => item.disabled ? -1 : index).filter(index => index >= 0)
    if (usable.length && (event.key === 'ArrowUp' || event.key === 'ArrowDown')) {
      event.preventDefault()
      const current = usable.indexOf(activeItem)
      const next = event.key === 'ArrowDown' ? (current + 1) % usable.length
        : current <= 0 ? usable.length - 1 : current - 1
      active = usable[next]
      return true
    }
    const choice = activeItem
    if (choice >= 0 && (event.key === 'Tab' || event.key === 'Enter')) {
      event.preventDefault()
      if (!event.repeat) pick(choice)
      return true
    }
    return false
  }

  function beginCommand(trigger: NonNullable<typeof slash>, action: 'insert' | 'imagine') {
    const { start, end } = trigger
    const position = caretAnchor(start) ?? slashAnchor
    if (!position) return
    const image = action === 'imagine'
    if (image && assistant.harnesses && !assistant.defaultImageProvider) {
      replaceText({ start, end, text: '', from: 0, to: 0 })
      onsetup()
      return
    }
    const before = canvas.value
    commandDraft = { action, text: '', offset: start, harness: null, model: null,
      source: before.slice(0, start) + before.slice(end), anchor: position }
    picking = null
    active = -1
    commandError = ''
    replaceText({ start, end, text: '', from: 0, to: 0 })
  }

  function updateCommand(text: string) {
    if (!commandDraft) return
    const draft = commandDraft
    picking = null
    commandError = ''
    active = -1
    let input = text.trimStart()
    const image = draft.action === 'imagine'
    const alias = firstCommandToken(input, true)?.toLowerCase()
    const typedProvider = !draft.harness && (image ? imageProviders : providers).find(item => item.token === alias &&
      (image ? assistant.imageAvailable(item.id) : assistant.available(item.id)))
    if (typedProvider) {
      draft.harness = typedProvider.id
      input = input.slice(typedProvider.token.length).trimStart()
    }
    if (draft.harness && draft.model === null) {
      const token = firstCommandToken(input, true)
      const model = token && typedModel(draft.harness, token, image)
      if (model) {
        draft.model = model.id
        input = input.slice(token.length).trimStart()
      }
    }
    draft.text = input
    if (promptInput.value !== input) promptInput.value = input
  }

  function typedModel(harness: HarnessId, token: string, image: boolean) {
    const choices = [{ id: '' }, ...(image ? assistant.imageModelChoices(harness) : assistant.modelChoices(harness))]
    const discovered = choices.find(item => (item.id || 'default').toLowerCase() === token.toLowerCase())
    if (discovered) return discovered
    if (harness === 'openrouter') {
      if (!image && /^[a-z\d][a-z\d._-]*\/[a-z\d][a-z\d._:-]*$/i.test(token)) return { id: token }
      return
    }
    // A model can be used before the CLI catalog refreshes.
    const modelName = /^(?:gemini-|gpt-|claude-|o[1-9](?:-|$))[a-z0-9._:/-]*(?:\[1m\])?$/i
    if (modelName.test(token)) return { id: token }
  }

  function changeChoice(choice: 'provider' | 'model') {
    if (!commandDraft) return
    if (choice === 'provider') commandDraft.harness = null
    commandDraft.model = null
    picking = choice
    active = -1
    promptInput.focus()
  }

  function closeCommand(restoreFocus: boolean) {
    if (!commandDraft) return
    const { offset, source } = commandDraft
    commandDraft = null
    if (restoreFocus && canvas?.isConnected && !canvas.matches(':disabled')) {
      canvas.focus({ preventScroll: true })
      if (canvas.value === source) canvas.setSelectionRange(offset, offset)
    }
    void checkBlur()
  }

  function focusCommand(node: HTMLInputElement) {
    void tick().then(() => { if (node.isConnected) node.focus({ preventScroll: true }) })
  }

  function commandKey(event: KeyboardEvent) {
    if (event.isComposing) return
    if (event.key === 'Escape') {
      event.preventDefault()
      closeCommand(true)
      return
    }
    if (event.key === 'Backspace' && commandDraft && !commandDraft.text &&
        (commandDraft.model !== null || commandDraft.harness)) {
      event.preventDefault()
      changeChoice(commandDraft.model !== null ? 'model' : 'provider')
      return
    }
    if (event.metaKey || event.ctrlKey || event.altKey || event.shiftKey || slashKey(event)) return
    if (event.key === 'Enter') {
      event.preventDefault()
      if (!event.repeat) void launchAI()
    }
  }

  function closeCommandOnEscape(event: KeyboardEvent) {
    if (event.key === 'Escape') commandKey(event)
  }

  async function launchAI() {
    const draft = commandDraft
    if (!draft || launching || inline || !draft.text.trim()) return
    if (!editing || canvas?.value !== draft.source) {
      commandError = t('inlineSelectionChanged')
      return
    }
    launching = true
    const { text, source } = draft
    try {
      const image = draft.action === 'imagine'
      if (!assistant.harnesses || (image && !assistant.defaultImageProvider)) await assistant.detect()
      const alias = firstCommandToken(text)?.toLowerCase()
      const typedProvider = !draft.harness && (image ? imageProviders : providers).find(item => item.token === alias)
      const requested = draft.harness ?? (typedProvider ? typedProvider.id : undefined)
      const harness = image
        ? requested && assistant.imageAvailable(requested) ? requested : assistant.defaultImageProvider
        : requested ?? assistant.defaultProvider
      if (!sameTrigger()) return
      if (!harness || !(image ? assistant.imageAvailable(harness) : assistant.available(harness))) {
        closeCommand(false)
        onsetup()
        return
      }
      if (requested && (image ? assistant.imageAvailable(requested) : assistant.available(requested))) {
        await assistant.discover(requested)
      }
      if (!sameTrigger()) return
      let prompt = (typedProvider ? text.slice(typedProvider.token.length) : text).trim()
      let model = draft.model
      if (model === null && requested) {
        const token = firstCommandToken(prompt)
        const match = token && typedModel(requested, token, image)
        if (match) {
          model = match.id
          prompt = prompt.slice(token.length).trimStart()
        }
      }
      if (!prompt) {
        draft.harness = harness
        draft.model = requested === harness ? model : null
        draft.text = ''
        return
      }
      if (!editing) return
      const offset = editing.start + draft.offset
      const caret: TextSelection = { start: offset, end: offset, text: '', direction: 'none' }
      inline = { command: { action: draft.action, harness, instruction: prompt,
        model: (requested === harness ? model : null) ??
          (image ? assistant.selectedImageModel(harness) : assistant.selectedModel(harness)) },
        source: body, caret }
      closeCommand(true)
    } finally {
      launching = false
    }

    function sameTrigger() {
      return !!canvas?.isConnected && commandDraft === draft && commandDraft?.text === text &&
        !canvas.matches(':disabled') && canvas.value === source
    }
  }

  function openSelectionAI() {
    if (inline || launching || composing || importingMedia || canvas.matches(':disabled')) return
    const caret = readSelection(canvas)
    if (caret.start === caret.end) return
    positionBubble()
    if (anchor) selectionAI = { source: canvas.value, caret }
  }

  /** Inserts text at the caret through the native editing path so Undo keeps working. */
  function insertAtCaret(text: string) {
    if (readOnly || composing || canvas.matches(':disabled')) return
    canvas.focus({ preventScroll: true })
    if (!document.execCommand('insertText', false, text)) {
      const { start, end } = readSelection(canvas)
      canvas.setRangeText(text, start, end, 'end')
      acceptInput(canvas.value)
      syncSlash(true)
    }
  }

  function canvasMenu(event: MouseEvent) {
    const selection = readSelection(canvas)
    const selected = selection.start !== selection.end
    const editable = !readOnly && !canvas.matches(':disabled') && !inline
    const restore = () => {
      canvas.focus({ preventScroll: true })
      canvas.setSelectionRange(selection.start, selection.end, selection.direction)
    }
    contextMenu.open(event, [
      { label: 'Cut', icon: Scissors, shortcut: command + 'X', disabled: !selected || !editable, run: async () => {
        await navigator.clipboard.writeText(selection.text)
        restore()
        if (!document.execCommand('delete')) {
          canvas.setRangeText('', selection.start, selection.end, 'end')
          acceptInput(canvas.value)
        }
      } },
      { label: 'Copy', icon: Copy, shortcut: command + 'C', disabled: !selected, run: () => navigator.clipboard.writeText(selection.text) },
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
        { label: 'Ask AI', icon: Sparkles, shortcut: command + 'J', run: async () => { restore(); await tick(); openSelectionAI() } },
      ] satisfies MenuEntry[] : []),
      ...(editable && !selected ? [
        { label: 'Insert command', icon: Slash, shortcut: '/', run: () => { restore(); insertAtCaret('/') } },
      ] satisfies MenuEntry[] : []),
    ], () => void checkBlur())
  }

  function previewMenu(event: MouseEvent) {
    if (event.target === canvas || interactive(event.target)) return
    const text = window.getSelection()?.toString() ?? ''
    contextMenu.open(event, [
      { label: 'Copy', icon: Copy, shortcut: command + 'C', disabled: !text, run: () => navigator.clipboard.writeText(text) },
      { label: 'Select all', icon: TextSelect, shortcut: command + 'A', run: () => {
        const range = document.createRange()
        range.selectNodeContents(writingBody)
        window.getSelection()?.removeAllRanges()
        window.getSelection()?.addRange(range)
      } },
    ])
  }

  function closeSelectionAI(restoreFocus: boolean) {
    if (!selectionAI) return
    const { caret, source } = selectionAI
    selectionAI = null
    if (restoreFocus && canvas?.isConnected && !canvas.hidden && !canvas.matches(':disabled')) {
      canvas.focus({ preventScroll: true })
      if (canvas.value === source) canvas.setSelectionRange(caret.start, caret.end, caret.direction)
    }
    queuePosition()
  }

  async function runSelectionAI(action: SelectionAction, choice?: AIChoice) {
    const target = selectionAI
    if (!target || launching || inline || (action.action === 'translate' && !target.caret.text.trim())) return
    const isCurrent = () => selectionAI === target && !!canvas?.isConnected
      && !canvas.matches(':disabled') && canvas.value === target.source
    launching = selectionPending = true
    try {
      if (!assistant.defaultProvider) await assistant.detect()
      const harness = choice?.harness ?? assistant.defaultProvider
      if (!isCurrent()) return
      if (!harness || !assistant.available(harness)) {
        closeSelectionAI(true)
        onsetup()
        return
      }
      if (assistant.preference.models[harness]) await assistant.discover(harness)
      if (!isCurrent()) return
      closeSelectionAI(true)
      if (!editing) return
      const { caret } = target
      inline = { command: { ...action, harness, model: choice?.model ?? assistant.selectedModel(harness) }, source: body,
        caret: { ...caret, start: editing.start + caret.start, end: editing.start + caret.end } }
    } finally {
      launching = selectionPending = false
    }
  }

  function selectionEscape(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.isComposing || !bubble?.contains(document.activeElement)) return
    event.preventDefault()
    event.stopPropagation()
    if (selectionAI) closeSelectionAI(true)
    else {
      canvas.focus({ preventScroll: true })
      anchor = null
    }
  }

  async function streamInline(next: string, offset: number) {
    if (!inline || !editing) return
    editing = { start: editing.start, end: editing.end + next.length - body.length }
    inlineBody = next
    const local = offset - editing.start
    await tick()
    if (imagePreview || inlineBody !== next || !canvas?.isConnected) return
    canvas.setSelectionRange(local, local)
    revealCaret()
  }

  async function closeInline(kept: boolean) {
    if (!inline || !editing) return
    const imageOffset = inline.command.action === 'imagine' ? inline.caret.start : null
    const local = readSelection(canvas)
    const caret = kept
      ? { ...local, start: editing.start + local.start, end: editing.start + local.end }
      : inline.caret
    documentText = value
    inline = null
    inlineBody = null
    inlineEditable = false
    if (kept && imageOffset !== null) {
      const imageStart = imageOffset + (body.slice(imageOffset).match(/^\s*/)?.[0].length ?? 0)
      await focusBlock(imageStart)
      return
    }
    const block = markdownBlocks(body, references).find(item => item.start <= caret.start && item.end >= caret.end)
    if (block) await editBlock(block, caret.start - block.start, caret.end - block.start, caret.direction)
    else await startEmptyBlock(Math.min(caret.end, body.length))
  }

  function positionBubble() {
    const start = selectionAI?.caret.start ?? canvas?.selectionStart
    const end = selectionAI?.caret.end ?? canvas?.selectionEnd
    const focus = document.activeElement
    if (!canvas || canvas.hidden || canvas.matches(':disabled') || composing || importingMedia || inline
        || (focus !== canvas && !bubble?.contains(focus)) || start === end || (selectionAI && canvas.value !== selectionAI.source)) {
      closeSelectionAI(false)
      anchor = null
      return
    }
    const node = measure.firstChild
    if (!(node instanceof Text) || node.length < end) {
      closeSelectionAI(false)
      anchor = null
      return
    }
    const pane = canvas.closest('.writing-pane')?.getBoundingClientRect()
    const range = document.createRange()
    range.setStart(node, start)
    range.setEnd(node, end)
    const rects = [...range.getClientRects()].map(rect => new DOMRect(
      rect.left - canvas.scrollLeft, rect.top - canvas.scrollTop, rect.width, rect.height,
    )).filter(rect => rect.width > 0 &&
      rect.bottom > Math.max(0, pane?.top ?? 0) && rect.top < Math.min(viewportHeight, pane?.bottom ?? viewportHeight))
    const first = rects[0]
    if (!first) {
      closeSelectionAI(false)
      anchor = null
      return
    }
    const line = rects.filter(rect => Math.abs(rect.top - first.top) < 2)
    const left = Math.max(pane?.left ?? 0, Math.min(...line.map(rect => rect.left)))
    const right = Math.min(pane?.right ?? viewportWidth, Math.max(...line.map(rect => rect.right)))
    anchor = { x: (left + right) / 2, top: first.top, bottom: first.bottom }
  }

  function queuePosition() {
    if (frame) return
    frame = requestAnimationFrame(() => {
      frame = 0
      syncSlash()
      slashAnchor = slash ? caretAnchor(slash.end) : null
      if (commandDraft) {
        const position = caretAnchor(commandDraft.offset)
        if (position) commandDraft.anchor = position
      }
      positionBubble()
    })
  }

  onMount(() => {
    function closeFromOutside(event: PointerEvent) {
      if (selectionAI && (!bubble || !event.composedPath().includes(bubble))) closeSelectionAI(false)
    }
    const observer = new ResizeObserver(queuePosition)
    observer.observe(writingBody)
    const detachBridge = editorBridge.attach({
      get documentId() { return documentId },
      getSelection: pluginSelection,
      replaceRange: pluginReplace,
    })
    window.addEventListener('pointerdown', closeFromOutside, true)
    window.addEventListener('scroll', queuePosition, true)
    return () => {
      window.removeEventListener('pointerdown', closeFromOutside, true)
      window.removeEventListener('scroll', queuePosition, true)
      observer.disconnect()
      detachBridge()
      cancelAnimationFrame(frame)
    }
  })

  $effect(() => {
    // Layout and selection geometry can change after a reactive update.
    void [displayed, resolvedDocumentDirection, activeBlockDirection, settings.fontStack, settings.appearance.fontSize,
      settings.appearance.lineHeight, viewportWidth, viewportHeight]
    queuePosition()
  })

</script>

<svelte:document onselectionchange={queuePosition} onkeydown={selectionEscape} />
<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight} />


{#snippet activeBlock()}
  <div class="grow-text writing-input" data-block={activeKind} dir={activeBlockDirection} hidden={imagePreview}>
    <!-- Keep a text position after the last glyph and on the empty line after Enter. -->
    <div class="text-measure" bind:this={measure} aria-hidden="true">{displayed + '\u200b'}</div>
    <textarea
      bind:this={canvas}
      class="thaana-canvas"
      aria-label={label ?? t('writingCanvas')}
      aria-controls={showSlash && !commandDraft ? menuId : undefined}
      aria-activedescendant={showSlash && !commandDraft && activeItem >= 0 ? menuId + '-' + activeItem : undefined}
      dir={activeBlockDirection}
      lang={activeBlockDirection === 'rtl' ? 'dv' : 'en'}
      spellcheck="false"
      readonly={readOnly}
      value={displayed}
      onbeforeinput={beforeInput}
      oninput={input}
      ondragover={dragOver}
      ondrop={dropFiles}
      onpaste={pasteImage}
      onkeydown={keydown}
      onselect={queuePosition}
      onscroll={queuePosition}
      onfocus={queuePosition}
      onblur={checkBlur}
      onpointerup={queuePosition}
      oncontextmenu={canvasMenu}
      oncompositionstart={() => { undo = null; composingValue = canvas.value; composing = true; anchor = null }}
      oncompositionend={() => {
        composing = false
        acceptInput(canvas.value)
        syncSlash(true)
        void checkBlur()
      }}
    ></textarea>
    {#if anchor && !inline}
      <div class="format-bubble" class:selection-ai={selectionAI} role="group" aria-label={t(selectionAI ? 'selectionAI' : 'formatText')}
        popover="manual" use:showInTopLayer bind:this={bubble} bind:offsetWidth={bubbleWidth} bind:offsetHeight={bubbleHeight}
        style:left={Math.max(8, Math.min(anchor.x - bubbleWidth / 2, viewportWidth - bubbleWidth - 8)) + 'px'}
        style:top={Math.max(8, Math.min(
          anchor.top >= bubbleHeight + 16 ? anchor.top - bubbleHeight - 8 : anchor.bottom + 8,
          viewportHeight - bubbleHeight - 8)) + 'px'}
        onfocusout={checkBlur}>
        {#if selectionAI}
          <SelectionAI pending={selectionPending} onrun={(action, choice) => void runSelectionAI(action, choice)} />
        {:else}
          {#each tools as tool (tool.id)}
            {@const description = 'shortcut' in tool ? tool.label + ' (' + tool.shortcut + ')' : tool.label}
            <button class="ghost icon" type="button" aria-label={tool.label} title={description}
              onpointerdown={event => event.preventDefault()} onclick={() => formatText(tool.id)}>
              <tool.icon size={15} strokeWidth={1.75} />
            </button>
          {/each}
          <button class="ghost selection-ai-trigger" type="button" title={t('editSelectionAI') + ' (' + command + 'J)'}
            aria-keyshortcuts="Meta+J Control+J" onpointerdown={event => event.preventDefault()} onclick={openSelectionAI}>
            <Sparkles size={15} strokeWidth={1.75} /> AI
          </button>
          {#each plugins.selectionActions as action (action.key)}
            <button class="ghost plugin-action" type="button" title={action.title || action.label}
              onpointerdown={event => event.preventDefault()} onclick={() => runPluginSelection(action)}>{action.label}</button>
          {/each}
        {/if}
      </div>
    {/if}
  </div>
  {#if imagePreview}
    <div class="writing-preview">
      <MarkdownContent text={displayed} direction={activeBlockDirection} vaultMedia />
    </div>
  {/if}
{/snippet}

<!-- svelte-ignore a11y_no_static_element_interactions (The context menu supplements standard keyboard editing.) -->
<div class="writing-body" bind:this={writingBody} dir={resolvedDocumentDirection}
  lang={resolvedDocumentDirection === 'rtl' ? 'dv' : 'en'} oncontextmenu={previewMenu}>
  {#each blocks as block, index (block ? index : 'active-' + editSession)}
    {#if block}
      {@const blockDirection = explicitDirection === 'auto'
        ? (detectBlockDirection(block.raw) ?? resolvedDocumentDirection)
        : explicitDirection}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (The group supports Enter and Space to edit while preserving interactive Markdown descendants.) -->
      <div class="writing-preview" data-block-start={block.start} data-block={blockKind(block.token)} role="group" tabindex={disabled || inline ? -1 : 0}
        aria-label={t('editBlock')} onpointerdown={event => {
          if (editing && !interactive(event.target)) event.preventDefault()
        }}
        onclick={event => clickBlock(event, block)} onkeydown={event => {
          if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) {
            event.preventDefault()
            void editBlock(block, block.raw.length)
          }
        }} ondragover={dragOver} ondrop={event => void dropFiles(event, block)}>
        <MarkdownContent text={block.raw} token={block.token} direction={blockDirection} vaultMedia />
      </div>
    {:else}
      {@render activeBlock()}
    {/if}
  {/each}
  <button class="writing-append ghost" type="button" aria-label={t('appendBlock')}
    disabled={disabled || !!inline} onclick={() => void startEmptyBlock()}
    ondragover={dragOver} ondrop={event => void dropFiles(event, undefined, true)}></button>
</div>

{#if inline}
  <InlineReview {documentId} command={inline.command} selection={inline.caret}
    source={inline.source} preview={inlineBody} bind:editable={inlineEditable}
    onstream={streamInline} onclose={closeInline} />
{/if}
{#if mediaError}<p class="error" role="alert">{t(mediaError)}</p>{/if}


{#snippet commandBar()}
  <div class="slash-command"
    role="group" aria-label={imagine ? 'Generate image' : t('aiCommand')} onfocusout={event => {
    if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) closeCommand(false)
  }}>
    {#if imagine}
      <span class="chip ai-chip"><ImagePlus size={13} strokeWidth={1.75} /> Imagine</span>
    {:else}
      <span class="chip ai-chip"><Sparkles size={13} strokeWidth={1.75} /> AI</span>
    {/if}
    {#if provider}
      <button class="chip" type="button" title={t('changeProvider')} onmousedown={event => event.preventDefault()}
        onkeydown={closeCommandOnEscape} onclick={() => changeChoice('provider')}>
        {provider.token}
      </button>
      {#if commandDraft?.model != null}
        <button class="chip model-chip" type="button" title={commandDraft.model || 'Change model'}
          aria-label={'Change model: ' + (commandDraft.model || 'Default')}
          onmousedown={event => event.preventDefault()} onkeydown={closeCommandOnEscape}
          onclick={() => changeChoice('model')}>
          {commandDraft.model || 'Default'}
        </button>
      {/if}
    {:else if imagine && defaultImageProvider && picking !== 'provider'}
      <button class="chip implicit" type="button" title={t('chooseProvider')}
        onmousedown={event => event.preventDefault()} onkeydown={closeCommandOnEscape}
        onclick={() => changeChoice('provider')}>
        {defaultImageProvider.label} · {assistant.selectedImageModel(defaultImageProvider.id) || 'Default'}
      </button>
    {:else if !imagine && defaultProvider && picking !== 'provider'}
      <button class="chip implicit" type="button" title={t('chooseProvider')}
        onmousedown={event => event.preventDefault()} onkeydown={closeCommandOnEscape}
        onclick={() => changeChoice('provider')}>
        {defaultProvider.token} · {assistant.selectedModel(defaultProvider.id) || 'Default'}
      </button>
    {/if}
    <input bind:this={promptInput} aria-label={imagine ? 'Image prompt' : t('aiPrompt')}
      placeholder={imagine ? 'Describe an image' : t('writePrompt')}
      dir={imagine ? 'ltr' : 'auto'} spellcheck="false" autocomplete="off" value={commandDraft?.text ?? ''}
      role="combobox" aria-autocomplete="list" aria-expanded={!!items.length}
      aria-controls={items.length ? menuId : undefined}
      aria-activedescendant={activeItem >= 0 ? menuId + '-' + activeItem : undefined}
      use:focusCommand oninput={event => updateCommand(event.currentTarget.value)} onkeydown={commandKey} />
    <button type="button" class="primary send" aria-label={imagine ? 'Generate image' : t('sendPrompt')}
      title={imagine ? 'Generate image' : t('sendPrompt')}
      onmousedown={event => event.preventDefault()} disabled={!commandDraft?.text.trim()}
      onkeydown={closeCommandOnEscape} onclick={() => void launchAI()}>↵</button>
  </div>
  {#if commandError}<p class="error command-error" role="alert">{commandError}</p>{/if}
{/snippet}

{#if showSlash && menuAnchor}
  <SlashMenu id={menuId} {items} active={activeItem} anchor={menuAnchor}
    {viewportWidth} {viewportHeight} {hint} commandBar={commandDraft ? commandBar : undefined} onpick={pick} />
{/if}

<style>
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
  .format-bubble > button {
    inline-size: 28px;
    min-block-size: 28px;
    padding: 0;
    border-radius: 8px;
    color: var(--muted);
  }
  .format-bubble > button:hover:not(:disabled) { color: var(--ink); }
  .format-bubble > .selection-ai-trigger {
    position: relative;
    inline-size: auto;
    gap: 5px;
    margin-inline-start: 5px;
    padding-inline: 8px 10px;
    color: var(--accent);
    font-size: var(--fs-13);
    font-weight: 600;
  }
  .format-bubble > .selection-ai-trigger:hover:not(:disabled) { color: var(--accent); background: var(--accent-tint); }
  .format-bubble > .selection-ai-trigger::before {
    content: '';
    position: absolute;
    inset-block: 7px;
    inset-inline-start: -4px;
    inline-size: 1px;
    background: var(--line);
  }
  .format-bubble > .plugin-action { inline-size: auto; padding-inline: 8px; font-size: var(--fs-13); }
  .format-bubble.selection-ai:popover-open {
    flex-flow: column nowrap;
    align-items: stretch;
    gap: 0;
    inline-size: min(24rem, calc(100vw - 16px));
    max-block-size: min(22rem, calc(100vh - 16px));
    padding: 6px;
  }

  /* Inline AI command bar inside the slash menu. */
  .slash-command {
    display: flex;
    align-items: center;
    flex: none;
    gap: 6px;
    min-block-size: 40px;
    padding: 4px 4px 4px 6px;
    border-block-end: 1px solid var(--line);
    margin-block-end: 4px;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    flex: none;
    gap: 4px;
    min-block-size: 22px;
    padding: 0 7px;
    border: 0;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
  }
  button.chip:hover:not(:disabled) { background: color-mix(in srgb, var(--ink) 7%, var(--surface)); color: var(--ink); }
  .ai-chip { background: var(--accent-tint); color: var(--accent); }
  .chip:is(.model-chip, .implicit) {
    display: block;
    max-inline-size: 35%;
    overflow: hidden;
    text-overflow: ellipsis;
    line-height: 22px;
  }
  .implicit { color: var(--quiet); }
  .slash-command input { flex: 1; min-inline-size: 0; min-block-size: 28px; padding-inline: 4px; border: 0; background: transparent; font-size: var(--fs-control); }
  .send { flex: none; inline-size: 28px; min-block-size: 28px; padding: 0; border-radius: 8px; }
  .command-error { margin: 4px 8px; font-size: var(--fs-12); }
  .writing-input[hidden] { display: none; }
</style>
