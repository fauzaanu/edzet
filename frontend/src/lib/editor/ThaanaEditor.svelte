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

  let { value, oninput, label }: {
    value: string
    oninput: (value: string) => void
    label?: string
  } = $props()

  let canvas: HTMLTextAreaElement
  let measure: HTMLDivElement
  let bubble = $state<HTMLDivElement>()
  let anchor = $state<{ x: number; top: number; bottom: number } | null>(null)
  let bubbleWidth = $state(0)
  let bubbleHeight = $state(0)
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)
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
    if (event.key === 'Escape') anchor = null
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
    const before = canvas.value
    const edit = formatSelection(before, selection, format)
    if (before.slice(edit.start, edit.end) === edit.text) return
    typed = null
    // End WebKit's typing group before replacing the selection.
    canvas.blur()
    canvas.focus({ preventScroll: true })
    canvas.setSelectionRange(edit.start, edit.end)
    if (document.execCommand('insertText', false, edit.text)) {
      // Keep subsequent typing in its own undo step.
      canvas.blur()
      canvas.focus({ preventScroll: true })
    } else {
      canvas.setRangeText(edit.text, edit.start, edit.end, 'end')
      undo = { before, after: canvas.value, selection }
      oninput(canvas.value)
    }
    canvas.setSelectionRange(edit.start + edit.from, edit.start + edit.to, selection.direction)
    queuePosition()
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
    {#if anchor && writingView.mode !== 'preview'}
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
</style>
