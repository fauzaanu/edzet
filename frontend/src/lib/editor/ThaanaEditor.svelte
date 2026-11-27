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
  import { matchingModels, parseAI, popoverPosition, slashAt, type CaretAnchor, type SlashRequest } from './slash'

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
  let inline = $state<{ request: SlashRequest; offset: number; source: string; anchor: CaretAnchor } | null>(null)
  let parsed = $derived(slash?.ai ? parseAI(slash.text) : null)
  let models = $derived(parsed?.provider ? [{ id: '', label: t('defaultModel') },
    ...(assistant.models[parsed.provider.id] ?? [])] : [])
  let filteredModels = $derived(parsed ? matchingModels(models, parsed.token) : [])
  let commandMatches = $derived(commands.filter(item => ('/' + item.token).startsWith(slash?.text.toLowerCase() ?? '')))
  let items = $derived.by((): SlashItem[] => {
    if (!slash || inline) return []
    if (!parsed) return commandMatches.map(item => ({ ...item, token: '/' + item.token, label: t(item.label) }))
    if (parsed.input.length > parsed.token.length) return []
    if (parsed.provider) return filteredModels.map(model => ({ token: model.id || 'default', label: model.label }))
    return providers.filter(item => item.token.startsWith(parsed.token.toLowerCase())).map(item => ({
      token: item.token, label: item.label,
      detail: assistant.defaultProvider === item.id ? t('defaultModel') :
        t(!assistant.harnesses ? 'checking' : assistant.available(item.id) ? 'installed' : 'missing'),
      disabled: !assistant.available(item.id),
    }))
  })
  let activeItem = $derived(items[active] && !items[active].disabled ? active : items.findIndex(item => !item.disabled))
  let hint = $derived(parsed?.provider && assistant.available(parsed.provider.id) &&
    !assistant.models[parsed.provider.id] ? t('checking') :
    parsed && !parsed.provider && !parsed.token ? t('slashDefaultHint') : '')
  let showSlash = $derived(!!slashAnchor && !!(items.length || hint) && !inline)
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)
  let cardWidth = $state(0)
  let cardPosition = $derived(inline && popoverPosition(inline.anchor, writingView.direction === 'rtl',
    cardWidth, 400, viewportWidth, viewportHeight))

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
  let composing = $state(false)
  let composingValue = $state('')
  let displayed = $derived(composing ? composingValue : value)
  let typed: { latin: string; start: number; end: number; value: string } | null = null
  let undo: { before: string; after: string; selection: TextSelection } | null = null
  let performingConversion = false

  function input(event: Event) {
    if (composing || (event as InputEvent).isComposing) {
      composingValue = canvas.value
      return
    }
    if (!performingConversion) {
      typed = null
      undo = null
    }
    oninput(canvas.value)
    syncSlash(true)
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
    if (!event.metaKey && !event.ctrlKey && !event.altKey && !event.shiftKey) {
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
    const next = !dismissed && !inline && !composing && document.activeElement === canvas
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
    const rect = range.getBoundingClientRect()
    const pane = canvas.closest('.writing-pane')?.getBoundingClientRect()
    if (!rect.height || rect.bottom < (pane?.top ?? 0) || rect.top > (pane?.bottom ?? viewportHeight)) return null
    return { x: rect.x, top: rect.top, bottom: rect.bottom }
  }

  function pick(index: number) {
    if (!slash || items[index]?.disabled) return
    const { start, end } = slash
    if (!parsed) {
      const block = commandMatches[index]
      if (!block) return
      if (block.token === 'ai' && assistant.harnesses && !assistant.defaultProvider) {
        dismissed = true
        slash = null
        onsetup()
        return
      }
      // Markdown blocks need their own line when invoked after prose.
      const line = canvas.value.slice(start === 0 ? 0 : canvas.value.lastIndexOf('\n', start - 1) + 1, start)
      const prefix = block.token !== 'ai' && block.token !== 'highlight' && line.trim() ? '\n' : ''
      const text = prefix + block.text
      const from = 'from' in block ? prefix.length + block.from : text.length
      replaceText({ start, end, text, from, to: 'to' in block ? prefix.length + block.to : from })
      return
    }
    const token = items[index]?.token
    if (!token) return
    const text = '/ai ' + (parsed.provider ? parsed.provider.token + ' ' : '') + token + ' '
    replaceText({ start, end, text, from: text.length, to: text.length })
  }

  function slashKey(event: KeyboardEvent) {
    if (!slash) return false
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
    if (event.key === 'Enter' && (parsed || slash.text.toLowerCase() === '/ai')) {
      event.preventDefault()
      if (!event.repeat) void launchAI(slash)
      return true
    }
    return false
  }

  async function launchAI(trigger: NonNullable<typeof slash>) {
    if (launching || inline) return
    launching = true
    const before = canvas.value
    try {
      if (!assistant.defaultProvider) await assistant.detect()
      if (!sameTrigger()) return
      const input = parseAI(trigger.text)
      const harness = input.provider?.id ?? assistant.defaultProvider
      if (!harness || !assistant.available(harness)) {
        dismissed = true
        slash = null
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
        const text = '/ai ' + input.provider.token + ' ' + (match.id || 'default') + ' '
        replaceText({ start: trigger.start, end: trigger.end, text, from: text.length, to: text.length })
        return
      }
      const prompt = (match ? input.input.slice(input.token.length) : input.input).trim()
      if (!prompt) return
      const position = caretAnchor(trigger.end) ?? slashAnchor
      if (!position) return
      const offset = trigger.start
      const model = match?.id ?? (input.provider ? '' : assistant.selectedModel(harness))
      replaceText({ start: offset, end: trigger.end, text: '', from: 0, to: 0 })
      inline = { request: { harness, model, prompt }, offset, source: canvas.value, anchor: position }
      slash = null
    } finally {
      launching = false
    }

    function sameTrigger() {
      return canvas.isConnected && document.activeElement === canvas && !canvas.matches(':disabled') &&
        !dismissed && !composing && canvas.value === before &&
        canvas.selectionStart === trigger.end && canvas.selectionEnd === trigger.end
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
    <div class="text-measure" bind:this={measure} aria-hidden="true">{displayed}</div>
    <textarea
      bind:this={canvas}
      class="thaana-canvas"
      aria-label={label ?? t('writingCanvas')}
      aria-controls={showSlash ? menuId : undefined}
      aria-activedescendant={showSlash && activeItem >= 0 ? menuId + '-' + activeItem : undefined}
      lang={language}
      dir={writingView.direction}
      spellcheck="false"
      value={displayed}
      onbeforeinput={beforeInput}
      oninput={input}
      onkeydown={keydown}
      onselect={queuePosition}
      onfocus={queuePosition}
      onblur={queuePosition}
      onpointerup={queuePosition}
      oncompositionstart={() => { typed = null; undo = null; composingValue = canvas.value; composing = true; anchor = null }}
      oncompositionend={() => { composing = false; oninput(canvas.value); queuePosition() }}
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


{#if showSlash && slashAnchor}
  <SlashMenu id={menuId} {items} active={activeItem} anchor={slashAnchor} rtl={writingView.direction === 'rtl'}
    {viewportWidth} {viewportHeight} {hint} onpick={pick} />
{/if}

{#if inline && cardPosition}
  <div class="inline-ai-card" bind:offsetWidth={cardWidth}
    style:left={cardPosition.left + 'px'}
    style:top={cardPosition.top} style:bottom={cardPosition.bottom}
    style:max-height={cardPosition.maxHeight + 'px'}>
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

  .inline-ai-card {
    position: fixed;
    z-index: 5;
    inline-size: min(32rem, calc(100vw - 16px));
    overflow: auto;
    overscroll-behavior: contain;
    padding: 14px;
  }
</style>
