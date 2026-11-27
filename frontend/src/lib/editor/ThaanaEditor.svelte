<script lang="ts">
  import { i18n, t } from '../i18n.svelte'
  import { Bold, Code, Heading1, Heading2, Heading3, Highlighter, Italic, Link, List, ListOrdered, Quote, Strikethrough } from '@lucide/svelte'
  import { onMount, tick } from 'svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { writingView } from './viewMode.svelte'
  import { settings } from '../stores/settings.svelte'
  import { toThaana } from './phonetic'
  import { readSelection, type TextSelection } from './selection'
  import { formatSelection, type Format } from './formatting'
  import { providers } from '../ai/providers'
  import InlineReview from '../ai/InlineReview.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import SlashMenu, { commands, type SlashItem } from './SlashMenu.svelte'
  import { matchingModels, parseAI, popoverPosition, showInTopLayer, slashAt, type CaretAnchor, type SlashRequest } from './slash'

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
  let slash = $state<ReturnType<typeof slashAt>>(null)
  let slashAnchor = $state<CaretAnchor | null>(null)
  let active = $state(0)
  let dismissed = false
  let launching = false
  let composing = $state(false)
  let commandDraft = $state<{ text: string; offset: number; source: string; anchor: CaretAnchor } | null>(null)
  let commandError = $state('')
  let inline = $state<{ request: SlashRequest; offset: number; source: string; anchor: CaretAnchor } | null>(null)
  let parsed = $derived(commandDraft ? parseAI(commandDraft.text) : null)
  let models = $derived(parsed?.provider ? [{ id: '', label: t('defaultModel', 'en') },
    ...(assistant.models[parsed.provider.id] ?? [])] : [])
  let filteredModels = $derived(parsed ? matchingModels(models, parsed.token) : [])
  let commandMatches = $derived(commands.filter(item => ('/' + item.token).startsWith(slash?.text.toLowerCase() ?? '')))
  let items = $derived.by((): SlashItem[] => {
    if (!parsed) return slash ? commandMatches.map(item => ({ ...item, token: '/' + item.token, label: t(item.label, 'en') })) : []
    if (parsed.input.length > parsed.token.length) return []
    if (parsed.provider) return filteredModels.map(model => ({ token: model.id || 'default', label: model.label }))
    return providers.filter(item => item.token.startsWith(parsed.token.toLowerCase())).map(item => ({
      token: item.token, label: item.label,
      detail: assistant.defaultProvider === item.id ? t('defaultModel', 'en') :
        t(!assistant.harnesses ? 'checking' : assistant.available(item.id) ? 'installed' : 'missing', 'en'),
      disabled: !assistant.available(item.id),
    }))
  })
  let activeItem = $derived(items[active] && !items[active].disabled ? active : items.findIndex(item => !item.disabled))
  let hint = $derived(parsed?.provider && assistant.available(parsed.provider.id) &&
    !assistant.models[parsed.provider.id] ? t('checking', 'en') :
    parsed && !parsed.provider && !parsed.token ? t('slashDefaultHint', 'en') : '')
  let menuAnchor = $derived(commandDraft?.anchor ?? slashAnchor)
  let showSlash = $derived(!!menuAnchor && (!!commandDraft || !!items.length) && !inline &&
    !composing && writingView.mode !== 'preview')
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)
  let cardSize = $state<readonly ResizeObserverSize[]>()
  let cardPosition = $derived(inline && popoverPosition(inline.anchor, writingView.direction === 'rtl',
    cardSize?.[0]?.inlineSize ?? 0, cardSize?.[0]?.blockSize ?? 0, viewportWidth, viewportHeight))

  $effect(() => {
    const id = parsed?.provider?.id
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
  let displayed = $derived(composing ? composingValue : value)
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
    oninput(canvas.value)
    syncSlash(true)
    if (slash?.ai && inputType === 'insertText' && data === ' ') beginCommand(slash)
    queuePosition()
  }

  function beforeInput(event: InputEvent) {
    const character = event.data
    if (!settings.preferences.phoneticTyping || composing || event.isComposing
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
    oninput(canvas.value)
  }

  async function undoFallback() {
    if (!undo) return
    const { before, selection } = undo
    undo = typed = null
    oninput(before)
    await tick()
    canvas.setSelectionRange(selection.start, selection.end, selection.direction)
    queuePosition()
  }

  function keydown(event: KeyboardEvent) {
    if (event.isComposing || composing) return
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
    if (composing || canvas.matches(':disabled')) return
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
      oninput(canvas.value)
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
    if (commandDraft && parsed) {
      updateCommand((parsed.provider ? parsed.provider.token + ' ' : '') + item.token + ' ')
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
    // Markdown blocks need their own line when invoked after prose.
    const line = canvas.value.slice(start === 0 ? 0 : canvas.value.lastIndexOf('\n', start - 1) + 1, start)
    const prefix = block.token !== 'highlight' && line.trim() ? '\n' : ''
    const text = prefix + block.text
    const from = 'from' in block ? prefix.length + block.from : text.length
    replaceText({ start, end, text, from, to: 'to' in block ? prefix.length + block.to : from })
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
    commandDraft = { text: '', offset: start,
      source: before.slice(0, start) + before.slice(end), anchor: position }
    commandError = ''
    replaceText({ start, end, text: '', from: 0, to: 0 })
  }

  function updateCommand(text: string) {
    if (!commandDraft) return
    commandDraft.text = text
    commandError = ''
    active = 0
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
    void tick().then(() => {
      if (node.isConnected) {
        node.focus({ preventScroll: true })
        node.setSelectionRange(node.value.length, node.value.length)
      }
    })
  }

  function commandKey(event: KeyboardEvent) {
    if (event.isComposing) return
    if (event.key === 'Escape') {
      event.preventDefault()
      closeCommand(true)
      return
    }
    if (event.metaKey || event.ctrlKey || event.altKey || event.shiftKey || slashKey(event)) return
    if (event.key === 'Enter') {
      event.preventDefault()
      if (!event.repeat) void launchAI()
    }
  }

  async function launchAI() {
    const draft = commandDraft
    if (!draft || launching || inline || !draft.text.trim()) return
    if (canvas.value !== draft.source) {
      commandError = t('inlineSelectionChanged', 'en')
      return
    }
    launching = true
    const text = draft.text
    const source = draft.source
    try {
      if (!assistant.defaultProvider) await assistant.detect()
      if (!sameTrigger()) return
      const input = parseAI(text)
      const harness = input.provider?.id ?? assistant.defaultProvider
      if (!harness || !assistant.available(harness)) {
        closeCommand(false)
        onsetup()
        return
      }
      if ((input.provider && input.input) ||
          (!input.provider && assistant.preference.models[harness])) await assistant.discover(harness)
      if (!sameTrigger()) return
      // A plain prompt word can resemble a model. Single-word aliases remain selectable in the menu.
      const token = input.token.toLowerCase()
      const modelChoices = [{ id: '' }, ...(assistant.models[harness] ?? [])]
      const match = input.provider && token
        ? modelChoices.find(item => (item.id || 'default').toLowerCase() === token)
          ?? (input.input.length === token.length || /[-_.:/]/.test(token)
            ? matchingModels(modelChoices, token)[0] : undefined)
        : undefined
      if (input.provider && match && input.input.length === input.token.length) {
        updateCommand(input.provider.token + ' ' + (match.id || 'default') + ' ')
        return
      }
      const prompt = (match ? input.input.slice(input.token.length) : input.input).trim()
      if (!prompt) return
      const model = match?.id ?? (input.provider ? '' : assistant.selectedModel(harness))
      inline = { request: { harness, model, prompt }, offset: draft.offset, source: draft.source, anchor: draft.anchor }
      closeCommand(false)
    } finally {
      launching = false
    }

    function sameTrigger() {
      return canvas.isConnected && commandDraft === draft && commandDraft?.text === text &&
        writingView.mode !== 'preview' && !canvas.matches(':disabled') && canvas.value === source
    }
  }

  async function closeInline(inserted = 0) {
    const offset = inline?.offset ?? 0
    inline = null
    await tick()
    if (canvas.isConnected && writingView.mode !== 'preview' && !canvas.matches(':disabled')) {
      canvas.focus({ preventScroll: true })
      canvas.setSelectionRange(offset + inserted, offset + inserted)
    }
  }

  function positionBubble() {
    const focus = document.activeElement
    if (!canvas || canvas.hidden || writingView.mode === 'preview' || canvas.matches(':disabled') || composing
        || (focus !== canvas && !bubble?.contains(focus)) || canvas.selectionStart === canvas.selectionEnd) {
      anchor = null
      return
    }
    const node = measure.firstChild
    if (!(node instanceof Text) || node.length < canvas.selectionEnd) {
      anchor = null
      return
    }
    const pane = canvas.closest('.writing-pane')?.getBoundingClientRect()
    const range = document.createRange()
    range.setStart(node, canvas.selectionStart)
    range.setEnd(node, canvas.selectionEnd)
    const rects = [...range.getClientRects()].filter(rect => rect.width > 0 &&
      rect.bottom > Math.max(0, pane?.top ?? 0) && rect.top < Math.min(viewportHeight, pane?.bottom ?? viewportHeight))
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
      if (inline && writingView.mode !== 'preview') {
        const position = caretAnchor(inline.offset)
        if (position) inline.anchor = position
      }
      positionBubble()
    })
  }

  onMount(() => {
    window.addEventListener('scroll', queuePosition, true)
    return () => {
      window.removeEventListener('scroll', queuePosition, true)
      cancelAnimationFrame(frame)
    }
  })

  $effect(() => {
    // Layout and selection geometry can change after a reactive update.
    void [writingView.mode, writingView.direction, displayed, settings.fontStack, viewportWidth, viewportHeight]
    queuePosition()
  })

  async function editPreview(event: MouseEvent) {
    if (writingView.mode !== 'preview' || canvas.matches(':disabled') ||
        (event.target instanceof Element && event.target.closest('a'))) return
    writingView.mode = 'edit'
    await tick()
    canvas.focus()
  }
</script>

<svelte:document onselectionchange={queuePosition} />
<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight} />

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
      value={displayed}
      onbeforeinput={beforeInput}
      oninput={input}
      onkeydown={keydown}
      onselect={queuePosition}
      onscroll={queuePosition}
      onfocus={queuePosition}
      onblur={queuePosition}
      onpointerup={queuePosition}
      oncompositionstart={() => { typed = null; undo = null; composingValue = canvas.value; composing = true; anchor = null }}
      oncompositionend={() => {
        composing = false
        oninput(canvas.value)
        syncSlash(true)
        queuePosition()
      }}
    ></textarea>
    {#if anchor && writingView.mode !== 'preview' && !inline}
      <div class="format-bubble" dir="ltr" lang={i18n.language} role="group" aria-label={t('formatText')}
        bind:this={bubble} bind:offsetWidth={bubbleWidth} bind:offsetHeight={bubbleHeight}
        style:left={Math.max(8, Math.min(anchor.x - bubbleWidth / 2, viewportWidth - bubbleWidth - 8)) + 'px'}
        style:top={Math.max(8, Math.min(
          anchor.top >= bubbleHeight + 16 ? anchor.top - bubbleHeight - 8 : anchor.bottom + 8,
          viewportHeight - bubbleHeight - 8)) + 'px'}
        onfocusout={queuePosition}>
        {#each tools as tool (tool.id)}
          {@const description = 'shortcut' in tool ? tool.label + ' (' + tool.shortcut + ')' : tool.label}
          <button class="ghost icon" type="button" aria-label={tool.label} title={description}
            onpointerdown={event => event.preventDefault()} onclick={() => formatText(tool.id)}
            onkeydown={event => {
              if (event.key !== 'Escape') return
              canvas.focus({ preventScroll: true })
              anchor = null
            }}><tool.icon size={15} strokeWidth={1.8} /></button>
        {/each}
      </div>
    {/if}
  </div>
  {#if writingView.mode !== 'edit'}
    <div class="writing-preview" role="region" aria-label={t('preview')}
      ondblclick={editPreview}>
      <MarkdownContent text={displayed} direction={writingView.direction} />
    </div>
  {/if}
</div>


{#snippet commandBar()}
  <div class="slash-command">
    <code>/ai</code>
    <input aria-label="AI prompt" placeholder="[provider] [model] Prompt"
      dir="ltr" lang="en" spellcheck="false" autocomplete="off" value={commandDraft?.text ?? ''}
      role="combobox" aria-autocomplete="list" aria-expanded={!!items.length}
      aria-controls={items.length ? menuId : undefined}
      aria-activedescendant={activeItem >= 0 ? menuId + '-' + activeItem : undefined}
      use:focusCommand oninput={event => updateCommand(event.currentTarget.value)} onkeydown={commandKey}
      onblur={() => closeCommand(false)} />
  </div>
  {#if commandError}<p class="error command-error" role="alert">{commandError}</p>{/if}
{/snippet}

{#if showSlash && menuAnchor}
  <SlashMenu id={menuId} {items} active={activeItem} anchor={menuAnchor} rtl={writingView.direction === 'rtl'}
    {viewportWidth} {viewportHeight} {hint} commandBar={commandDraft ? commandBar : undefined} onpick={pick} />
{/if}

{#if inline && cardPosition}
  <div class="inline-ai-card" dir="ltr" lang="en" popover="manual" use:showInTopLayer
    bind:borderBoxSize={cardSize} style:left={cardPosition.left + 'px'} style:top={cardPosition.top + 'px'}>
    <InlineReview {documentId} sectionId="" selection={{ start: inline.offset, end: inline.offset, text: '' }}
      initialAction="draft" slashRequest={inline.request} slashSource={inline.source} onclose={closeInline} />
  </div>
{/if}

<style>
  .format-bubble {
    position: fixed;
    z-index: 3;
    display: flex;
    flex-wrap: wrap;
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
  .format-bubble button { inline-size: 27px; min-block-size: 27px; }
  .format-bubble button:nth-child(7) { margin-inline-start: 4px; }

  .slash-command {
    display: flex;
    align-items: center;
    flex: none;
    gap: 7px;
    padding-inline-start: 8px;
  }
  .slash-command code { color: var(--accent); }
  .slash-command input { flex: 1; background: transparent; }
  .slash-command input:focus-visible { outline-offset: -2px; }
  .command-error { margin: 4px 8px; }

  .inline-ai-card {
    inline-size: min(32rem, calc(100vw - 16px));
    max-block-size: calc(100vh - 16px);
    overflow: auto;
    overscroll-behavior: contain;
    padding: 14px;
  }
</style>
