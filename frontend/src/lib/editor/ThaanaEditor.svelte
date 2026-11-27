<script lang="ts">
  import { i18n, t } from '../i18n.svelte'
  import { Bold, Code, Heading1, Heading2, Heading3, Highlighter, Italic, Link, List, ListOrdered, Quote, Sparkles, Strikethrough } from '@lucide/svelte'
  import { onMount, tick } from 'svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { workspace } from '../api/workspace'
  import { mediaKind, mediaMarkdown, readMediaBase64 } from '../media'
  import { writingView } from './viewMode.svelte'
  import { settings } from '../stores/settings.svelte'
  import { toThaana } from './phonetic'
  import { readSelection, type TextSelection } from './selection'
  import { formatSelection, type Format } from './formatting'
  import { providers, type HarnessId } from '../ai/providers'
  import InlineReview, { type InlineCommand, type SelectionAction } from '../ai/InlineReview.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import SlashMenu, { commands, type SlashItem } from './SlashMenu.svelte'
  import SelectionAI from './SelectionAI.svelte'
  import { matchingModels, showInTopLayer, slashAt, type CaretAnchor } from './slash'

  let { documentId, value, oninput, onsetup, label }: {
    documentId: string
    onsetup: () => void
    value: string
    oninput: (value: string) => void
    label?: string
  } = $props()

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
  } | null>(null)
  let promptInput: HTMLInputElement
  let picking = $state<'provider' | 'model' | null>(null)
  let commandError = $state('')
  let inline = $state.raw<{ command: InlineCommand; source: string; caret: TextSelection } | null>(null)
  let inlineBody = $state<string | null>(null)
  let inlineEditable = $state(false)
  let readOnly = $derived(!!inline && !inlineEditable)
  let provider = $derived(providers.find(item => item.id === commandDraft?.harness))
  let defaultProvider = $derived(providers.find(item => item.id === assistant.defaultProvider))
  let models = $derived(provider ? [{ id: '', label: t('defaultModel', 'en') },
    ...(assistant.models[provider.id] ?? [])] : [])
  let commandMatches = $derived(commands.filter(item => ('/' + item.token).startsWith(slash?.text.toLowerCase() ?? '')))
  let items = $derived.by((): SlashItem[] => {
    if (!commandDraft) return slash ? commandMatches.map(item => ({ ...item, token: '/' + item.token, label: t(item.label, 'en') })) : []
    const query = picking ? '' : commandDraft.text.trimStart()
    if (/\s/.test(query)) return []
    if (provider) {
      return commandDraft.model === null
        ? matchingModels(models, query).map(model => ({ token: model.id || 'default', label: model.label }))
        : []
    }
    return providers.filter(item => item.token.startsWith(query.toLowerCase())).map(item => ({
      token: item.token, label: item.label,
      detail: assistant.defaultProvider === item.id ? t('defaultModel', 'en') :
        t(!assistant.harnesses ? 'checking' : assistant.available(item.id) ? 'installed' : 'missing', 'en'),
      disabled: !assistant.available(item.id),
    }))
  })
  let activeItem = $derived(items[active] && !items[active].disabled ? active :
    commandDraft ? -1 : items.findIndex(item => !item.disabled))
  let hint = $derived(provider && commandDraft?.model === null && !assistant.models[provider.id] ? t('checking', 'en') : '')
  let menuAnchor = $derived(commandDraft?.anchor ?? slashAnchor)
  let showSlash = $derived(!!menuAnchor && (!!commandDraft || !!items.length) && !inline && !importingMedia &&
    !composing && writingView.mode !== 'preview')
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)

  $effect(() => {
    const id = provider?.id
    if (id && assistant.available(id)) void assistant.discover(id)
  })
  let bubbleWidth = $state(0)
  let bubbleHeight = $state(0)
  let frame = 0
  let language = $derived(writingView.direction === 'rtl' ? 'dv' : 'en')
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
  let displayed = $derived(composing ? composingValue : inlineBody ?? value)
  let previewText = $derived(slash && (slash.ai || commandMatches.length) &&
    displayed.slice(slash.start, slash.end) === slash.text
    ? displayed.slice(0, slash.start) + displayed.slice(slash.end) : displayed)

  function acceptInput(body: string) {
    if (!inline) oninput(body)
    else if (inlineEditable) {
      if (inline.command.action !== 'insert') {
        const prefix = inline.source.slice(0, inline.caret.start)
        const suffix = inline.source.slice(inline.caret.end)
        if (body.length < prefix.length + suffix.length || !body.startsWith(prefix) || !body.endsWith(suffix)) {
          const previous = inlineBody ?? inline.source
          const caret = Math.max(prefix.length, Math.min(canvas.selectionStart, previous.length - suffix.length))
          canvas.value = previous
          canvas.setSelectionRange(caret, caret)
          return
        }
      }
      inlineBody = body
    }
  }
  let typed: { latin: string; start: number; end: number; value: string } | null = null
  let undo: { before: string; after: string; selection: TextSelection } | null = null
  let performingConversion = false

  function input(event: Event) {
    const { data, inputType, isComposing } = event as InputEvent
    if (composing || isComposing) {
      composingValue = canvas.value
      return
    }
    if (!performingConversion) {
      typed = null
      undo = null
    }
    acceptInput(canvas.value)
    syncSlash(true)
    if (slash?.ai && inputType === 'insertText' && data === ' ') beginCommand(slash)
    queuePosition()
  }

  function beforeInput(event: InputEvent) {
    if (inlineEditable && inline && inline.command.action !== 'insert' && (
      canvas.selectionStart < inline.caret.start ||
      canvas.selectionEnd > canvas.value.length - (inline.source.length - inline.caret.end)
    )) {
      event.preventDefault()
      return
    }
    const character = event.data
    if (readOnly || !settings.preferences.phoneticTyping || composing || event.isComposing
      || event.inputType !== 'insertText' || !character || !/^[a-z]$/i.test(character) || !event.cancelable) {
      typed = null
      return
    }
    const selection = readSelection(canvas)
    const before = canvas.value
    // Slash syntax uses literal CLI identifiers even with phonetic typing enabled.
    if (slashAt(before, selection.start)) {
      typed = null
      return
    }
    const adjacent = typed && typed.value === before && selection.start === selection.end && selection.start === typed.end
    const start = adjacent && typed ? typed.start : selection.start
    const latin = (adjacent && typed ? typed.latin : '') + character
    const converted = toThaana(latin)
    event.preventDefault()
    canvas.setSelectionRange(start, selection.end)
    performingConversion = true
    // WebKit's editing command registers the replacement with native Undo.
    const inserted = document.execCommand('insertText', false, converted)
    performingConversion = false
    if (!inserted) {
      canvas.setRangeText(converted, start, selection.end, 'end')
      undo = { before, after: canvas.value, selection }
    } else {
      undo = null
    }
    typed = { latin, start, end: start + converted.length, value: canvas.value }
    acceptInput(canvas.value)
  }

  async function undoFallback() {
    if (!undo) return
    const { before, selection } = undo
    undo = typed = null
    acceptInput(before)
    await tick()
    canvas.setSelectionRange(selection.start, selection.end, selection.direction)
    queuePosition()
  }

  function keydown(event: KeyboardEvent) {
    if (event.isComposing || composing || readOnly) return
    if (event.key === 'Escape') {
      anchor = null
      if (slash) {
        event.preventDefault()
        dismissed = true
        slash = null
      }
    }
    if (slash && !event.metaKey && !event.ctrlKey && !event.altKey && !event.shiftKey) {
      if (slashKey(event)) return
    }
    if (!(event.metaKey || event.ctrlKey) || event.altKey) return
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
    typed = null
    // End WebKit's typing group before replacing the selection.
    canvas.blur()
    canvas.focus({ preventScroll: true })
    canvas.setSelectionRange(edit.start, edit.end)
    if (edit.text ? document.execCommand('insertText', false, edit.text) : document.execCommand('delete')) {
      // Keep subsequent typing in its own undo step.
      canvas.blur()
      canvas.focus({ preventScroll: true })
    } else {
      canvas.setRangeText(edit.text, edit.start, edit.end, 'end')
      undo = { before, after: canvas.value, selection }
      acceptInput(canvas.value)
    }
    canvas.setSelectionRange(edit.start + edit.from, edit.start + edit.to, selection.direction)
    syncSlash(true)
    queuePosition()
  }

  function syncSlash(edited = false) {
    if (edited) dismissed = false
    const next = !dismissed && !commandDraft && !inline && !composing && document.activeElement === canvas
      && writingView.mode !== 'preview' && !canvas.matches(':disabled')
      && canvas.selectionStart === canvas.selectionEnd ? slashAt(canvas.value, canvas.selectionEnd) : null
    if ((next || slash) && (next?.start !== slash?.start || next?.text !== slash?.text)) {
      slash = next
      active = 0
    }
  }

  function caretAnchor(offset: number) {
    const node = measure.firstChild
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
    if (!block) return
    if (block.token === 'ai') {
      beginCommand(slash)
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
      const column = writingView.direction === 'rtl' ? 'ކޮލަމް' : 'Column'
      const table = `| ${column} 1 | ${column} 2 | ${column} 3 |\n| --- | --- | --- |\n|  |  |  |`
      insertBlock(start, end, table, 2, 2 + column.length + 2)
      return
    }
    // Markdown blocks need their own line when invoked after prose.
    const line = canvas.value.slice(start === 0 ? 0 : canvas.value.lastIndexOf('\n', start - 1) + 1, start)
    const prefix = block.token !== 'highlight' && line.trim() ? '\n' : ''
    const text = prefix + block.text
    const from = 'from' in block ? prefix.length + block.from : text.length
    replaceText({ start, end, text, from, to: 'to' in block ? prefix.length + block.to : from })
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
    return canvas.isConnected && !canvas.matches(':disabled') && !composing && !inline
  }

  async function insertMedia(start: number, end: number, load: () => Promise<string[]>) {
    if (importingMedia || !canImportMedia()) return
    const source = canvas.value
    importingMedia = true
    mediaError = null
    try {
      const paths = await load()
      if (!paths.length || !canvas.isConnected) return
      if (canvas.value !== source || !canImportMedia()) {
        mediaError = 'mediaEditChanged'
        return
      }
      if (writingView.mode === 'preview') {
        writingView.mode = 'edit'
        await tick()
        if (!canImportMedia() || canvas.value !== source) {
          mediaError = 'mediaEditChanged'
          return
        }
      }
      insertBlock(start, end, paths.map(mediaMarkdown).join('\n\n'))
    } catch {
      mediaError = 'mediaImportError'
    } finally {
      importingMedia = false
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
      transfer.dropEffect = canImportMedia() && !importingMedia ? 'copy' : 'none'
    }
  }

  function dropFiles(event: DragEvent) {
    const files = Array.from(event.dataTransfer?.files ?? [])
    if (!files.length) return
    event.preventDefault()
    importFiles(files)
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

  function beginCommand(trigger: NonNullable<typeof slash>) {
    const { start, end } = trigger
    const position = caretAnchor(start) ?? slashAnchor
    if (!position) return
    const before = canvas.value
    commandDraft = { text: '', offset: start, harness: null, model: null,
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
    const alias = /^(\S+)\s+/.exec(input)?.[1]?.toLowerCase()
    const typedProvider = !draft.harness && providers.find(item => item.token === alias && assistant.available(item.id))
    if (typedProvider) {
      draft.harness = typedProvider.id
      input = input.slice(typedProvider.token.length).trimStart()
    }
    if (draft.harness && draft.model === null) {
      const token = /^(\S+)\s+/.exec(input)?.[1]
      const model = token && typedModel(draft.harness, token)
      if (model) {
        draft.model = model.id
        input = input.slice(token.length).trimStart()
      }
    }
    draft.text = input
    if (promptInput.value !== input) promptInput.value = input
  }

  function typedModel(harness: HarnessId, token: string) {
    const choices = [{ id: '' }, ...(assistant.models[harness] ?? [])]
    token = token.toLowerCase()
    return choices.find(item => (item.id || 'default').toLowerCase() === token)
      ?? (/[-_.:/]/.test(token) ? matchingModels(choices, token)[0] : undefined)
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
    if (restoreFocus && canvas.isConnected && !canvas.matches(':disabled')) {
      canvas.focus({ preventScroll: true })
      if (canvas.value === source) canvas.setSelectionRange(offset, offset)
    }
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
    if (canvas.value !== draft.source) {
      commandError = t('inlineSelectionChanged', 'en')
      return
    }
    launching = true
    const { text, source } = draft
    try {
      if (!assistant.defaultProvider) await assistant.detect()
      const alias = /^(\S+)(?:\s|$)/.exec(text)?.[1]?.toLowerCase()
      const typedProvider = !draft.harness && providers.find(item => item.token === alias)
      const harness = draft.harness ?? (typedProvider ? typedProvider.id : assistant.defaultProvider)
      if (!sameTrigger()) return
      if (!harness || !assistant.available(harness)) {
        closeCommand(false)
        onsetup()
        return
      }
      if (draft.harness || typedProvider || assistant.preference.models[harness]) await assistant.discover(harness)
      if (!sameTrigger()) return
      let prompt = (typedProvider ? text.slice(typedProvider.token.length) : text).trim()
      let model = draft.model
      if (model === null && (draft.harness || typedProvider)) {
        const token = /^\S+/.exec(prompt)?.[0]
        const match = token && typedModel(harness, token)
        if (match) {
          model = match.id
          prompt = prompt.slice(token.length).trimStart()
        }
      }
      if (!prompt) {
        draft.harness = harness
        draft.model = model
        draft.text = ''
        return
      }
      const caret: TextSelection = { start: draft.offset, end: draft.offset, text: '', direction: 'none' }
      inline = { command: { action: 'insert', harness, instruction: prompt,
        model: model ?? (draft.harness ? '' : assistant.selectedModel(harness)) }, source, caret }
      closeCommand(true)
    } finally {
      launching = false
    }

    function sameTrigger() {
      return canvas.isConnected && commandDraft === draft && commandDraft?.text === text &&
        writingView.mode !== 'preview' && !canvas.matches(':disabled') && canvas.value === source
    }
  }

  function openSelectionAI() {
    if (inline || launching || composing || importingMedia || writingView.mode === 'preview' || canvas.matches(':disabled')) return
    const caret = readSelection(canvas)
    if (caret.start === caret.end) return
    positionBubble()
    if (anchor) selectionAI = { source: canvas.value, caret }
  }

  function closeSelectionAI(restoreFocus: boolean) {
    if (!selectionAI) return
    const { caret, source } = selectionAI
    selectionAI = null
    if (restoreFocus && canvas.isConnected && !canvas.hidden && !canvas.matches(':disabled')) {
      canvas.focus({ preventScroll: true })
      if (canvas.value === source) canvas.setSelectionRange(caret.start, caret.end, caret.direction)
    }
    queuePosition()
  }

  async function runSelectionAI(action: SelectionAction) {
    const target = selectionAI
    if (!target || launching || inline) return
    const isCurrent = () => selectionAI === target && canvas.isConnected && writingView.mode !== 'preview'
      && !canvas.matches(':disabled') && canvas.value === target.source
    launching = selectionPending = true
    try {
      if (!assistant.defaultProvider) await assistant.detect()
      const harness = assistant.defaultProvider
      if (!isCurrent()) return
      if (!harness) {
        closeSelectionAI(true)
        onsetup()
        return
      }
      if (assistant.preference.models[harness]) await assistant.discover(harness)
      if (!isCurrent()) return
      closeSelectionAI(true)
      inline = { command: { ...action, harness, model: assistant.selectedModel(harness) }, ...target }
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

  function streamInline(body: string, offset?: number) {
    if (!inline) return
    inlineBody = body
    if (canvas.value !== body) canvas.value = body
    if (offset === undefined) {
      const { start, end, direction } = inline.caret
      canvas.setSelectionRange(start, end, direction)
    } else canvas.setSelectionRange(offset, offset)
  }

  async function closeInline(kept: boolean) {
    if (!inline) return
    const caret = kept ? readSelection(canvas) : inline.caret
    inline = null
    inlineBody = null
    inlineEditable = false
    undo = typed = null
    dismissed = true
    await tick()
    if (canvas.isConnected && writingView.mode !== 'preview' && !canvas.matches(':disabled')) {
      canvas.focus({ preventScroll: true })
      canvas.setSelectionRange(caret.start, caret.end, caret.direction)
    }
  }

  function positionBubble() {
    const start = selectionAI?.caret.start ?? canvas?.selectionStart
    const end = selectionAI?.caret.end ?? canvas?.selectionEnd
    const focus = document.activeElement
    if (!canvas || canvas.hidden || writingView.mode === 'preview' || canvas.matches(':disabled') || composing || importingMedia || inline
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
    window.addEventListener('pointerdown', closeFromOutside, true)
    window.addEventListener('scroll', queuePosition, true)
    return () => {
      window.removeEventListener('pointerdown', closeFromOutside, true)
      window.removeEventListener('scroll', queuePosition, true)
      cancelAnimationFrame(frame)
    }
  })

  $effect(() => {
    // Layout and selection geometry can change after a reactive update.
    void [writingView.mode, writingView.direction, displayed, settings.fontStack, settings.appearance.fontSize,
      settings.appearance.lineHeight, viewportWidth, viewportHeight]
    queuePosition()
  })

  async function editPreview(event: MouseEvent) {
    if (writingView.mode !== 'preview' || canvas.matches(':disabled') ||
        (event.target instanceof Element && event.target.closest('a, audio, video'))) return
    writingView.mode = 'edit'
    await tick()
    canvas.focus()
  }
</script>

<svelte:document onselectionchange={queuePosition} onkeydown={selectionEscape} />
<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight} />


{#if inline}
  <InlineReview {documentId} command={inline.command} selection={inline.caret}
    source={inline.source} preview={inlineBody} bind:editable={inlineEditable}
    onstream={streamInline} onclose={closeInline} />
{/if}

<div class="writing-body" class:split={writingView.mode === 'split'} lang={language} dir={writingView.direction}>
  <div class="grow-text writing-input" hidden={writingView.mode === 'preview'}>
    <!-- Keep a text position after the last glyph and on the empty line after Enter. -->
    <div class="text-measure" bind:this={measure} aria-hidden="true">{displayed + '\u200b'}</div>
    <textarea
      bind:this={canvas}
      class="thaana-canvas"
      aria-label={label ?? t('writingCanvas')}
      aria-controls={showSlash && !commandDraft ? menuId : undefined}
      aria-activedescendant={showSlash && !commandDraft && activeItem >= 0 ? menuId + '-' + activeItem : undefined}
      lang={language}
      dir={writingView.direction}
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
      onblur={queuePosition}
      onpointerup={queuePosition}
      oncompositionstart={() => { typed = null; undo = null; composingValue = canvas.value; composing = true; anchor = null }}
      oncompositionend={() => {
        composing = false
        acceptInput(canvas.value)
        syncSlash(true)
        queuePosition()
      }}
    ></textarea>
    {#if anchor && writingView.mode !== 'preview' && !inline}
      <div class="format-bubble" class:selection-ai={selectionAI} dir="ltr"
        lang={selectionAI ? 'en' : i18n.language} role="group" aria-label={selectionAI ? 'Selection AI' : t('formatText')}
        popover="manual" use:showInTopLayer bind:this={bubble} bind:offsetWidth={bubbleWidth} bind:offsetHeight={bubbleHeight}
        style:left={Math.max(8, Math.min(anchor.x - bubbleWidth / 2, viewportWidth - bubbleWidth - 8)) + 'px'}
        style:top={Math.max(8, Math.min(
          anchor.top >= bubbleHeight + 16 ? anchor.top - bubbleHeight - 8 : anchor.bottom + 8,
          viewportHeight - bubbleHeight - 8)) + 'px'}
        onfocusout={queuePosition}>
        {#if selectionAI}
          <SelectionAI pending={selectionPending} onrun={action => void runSelectionAI(action)} />
        {:else}
          {#each tools as tool (tool.id)}
            {@const description = 'shortcut' in tool ? tool.label + ' (' + tool.shortcut + ')' : tool.label}
            <button class="ghost icon" type="button" aria-label={tool.label} title={description}
              onpointerdown={event => event.preventDefault()} onclick={() => formatText(tool.id)}>
              <tool.icon size={15} strokeWidth={1.8} />
            </button>
          {/each}
          <button class="ghost selection-ai-trigger" type="button" title={'Edit selection with AI (' + command + 'J)'}
            aria-keyshortcuts="Meta+J Control+J" onpointerdown={event => event.preventDefault()} onclick={openSelectionAI}>
            <Sparkles size={15} strokeWidth={1.8} /> AI
          </button>
        {/if}
      </div>
    {/if}
  </div>
  {#if writingView.mode !== 'edit'}
    <div class="writing-preview" role="region" aria-label={t('preview')}
      ondblclick={editPreview} ondragover={dragOver} ondrop={dropFiles}>
      <MarkdownContent text={previewText} direction={writingView.direction} vaultMedia />
    </div>
  {/if}
</div>
{#if mediaError}<p class="error" role="alert">{t(mediaError)}</p>{/if}


{#snippet commandBar()}
  <div class="slash-command" role="group" aria-label="AI command" onfocusout={event => {
    if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) closeCommand(false)
  }}>
    <span class="chip ai-chip"><Sparkles size={13} strokeWidth={1.75} /> AI</span>
    {#if provider}
      <button class="chip" type="button" title="Change provider" onmousedown={event => event.preventDefault()}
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
    {:else if defaultProvider && picking !== 'provider'}
      <button class="chip implicit" type="button" title="Choose provider"
        onmousedown={event => event.preventDefault()} onkeydown={closeCommandOnEscape}
        onclick={() => changeChoice('provider')}>
        {defaultProvider.token} · {assistant.selectedModel(defaultProvider.id) || 'Default'}
      </button>
    {/if}
    <input bind:this={promptInput} aria-label="AI prompt" placeholder="Write your prompt…"
      dir="ltr" lang="en" spellcheck="false" autocomplete="off" value={commandDraft?.text ?? ''}
      role="combobox" aria-autocomplete="list" aria-expanded={!!items.length}
      aria-controls={items.length ? menuId : undefined}
      aria-activedescendant={activeItem >= 0 ? menuId + '-' + activeItem : undefined}
      use:focusCommand oninput={event => updateCommand(event.currentTarget.value)} onkeydown={commandKey} />
    <button type="button" class="primary send" aria-label="Send prompt" title="Send prompt"
      onmousedown={event => event.preventDefault()} disabled={!commandDraft?.text.trim()}
      onkeydown={closeCommandOnEscape} onclick={() => void launchAI()}>↵</button>
  </div>
  {#if commandError}<p class="error command-error" role="alert">{commandError}</p>{/if}
{/snippet}

{#if showSlash && menuAnchor}
  <SlashMenu id={menuId} {items} active={activeItem} anchor={menuAnchor} rtl={writingView.direction === 'rtl'}
    {viewportWidth} {viewportHeight} {hint} commandBar={commandDraft ? commandBar : undefined} onpick={pick} />
{/if}

<style>
  .format-bubble {
    position: fixed;
    inset: auto;
    margin: 0;
    gap: 1px;
    inline-size: max-content;
    max-inline-size: calc(100vw - 16px);
    padding: 4px;
    background: var(--glass);
    backdrop-filter: blur(20px) saturate(160%);
    border: 1px solid var(--bezel);
    border-radius: 8px;
    box-shadow: var(--glass-shadow);
  }
  .format-bubble:popover-open { display: flex; flex-wrap: wrap; }
  .format-bubble > button { inline-size: 27px; min-block-size: 27px; }
  .format-bubble > .selection-ai-trigger {
    inline-size: auto;
    gap: 4px;
    margin-inline-start: 4px;
    padding-inline: 7px;
    border-inline-start: 1px solid var(--bezel);
    border-radius: 0 5px 5px 0;
    color: var(--accent);
    font-size: .8125rem;
    font-weight: 600;
  }
  .format-bubble.selection-ai:popover-open {
    flex-flow: column nowrap;
    inline-size: min(24rem, calc(100vw - 16px));
    max-block-size: min(21rem, calc(100vh - 16px));
  }

  .slash-command {
    display: flex;
    align-items: center;
    flex: none;
    gap: 5px;
    padding: 3px;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    flex: none;
    gap: 3px;
    min-block-size: 24px;
    padding: 2px 6px;
    border-radius: 999px;
    background: var(--pill);
    font-size: 11px;
    white-space: nowrap;
  }
  .ai-chip { color: var(--accent); }
  .chip:is(.model-chip, .implicit) {
    display: block;
    max-inline-size: 35%;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .implicit { color: var(--quiet); }
  .slash-command input { flex: 1; min-inline-size: 0; padding-inline: 7px; }
  .slash-command input:focus-visible { outline-offset: -2px; }
  .send { flex: none; inline-size: 28px; min-block-size: 28px; padding: 0; }
  .command-error { margin: 4px 8px; }
</style>
