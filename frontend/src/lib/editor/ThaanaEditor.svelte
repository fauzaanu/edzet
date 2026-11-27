<script lang="ts">
  import { tick } from 'svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { writingView } from './viewMode.svelte'
  import { settings } from '../stores/settings.svelte'
  import { toThaana } from './phonetic'
  import { readSelection, type TextSelection } from './selection'

  let { value, oninput, label = 'ލިޔުމުގެ ސަފުޙާ' }: {
    value: string
    oninput: (value: string) => void
    label?: string
  } = $props()

  let canvas: HTMLTextAreaElement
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

  async function undoFallback(event: KeyboardEvent) {
    if (!(event.metaKey || event.ctrlKey) || event.shiftKey || event.key.toLowerCase() !== 'z'
      || !undo || canvas.value !== undo.after) return
    event.preventDefault()
    const { before, selection } = undo
    undo = typed = null
    oninput(before)
    await tick()
    canvas.setSelectionRange(selection.start, selection.end, selection.direction)
  }

  async function editPreview(event: MouseEvent) {
    if (writingView.mode !== 'preview' || canvas.matches(':disabled') ||
        (event.target instanceof Element && event.target.closest('a'))) return
    writingView.mode = 'edit'
    await tick()
    canvas.focus()
  }
</script>

<div class="writing-body" class:split={writingView.mode === 'split'} lang="dv" dir="rtl">
  <div class="grow-text writing-input" hidden={writingView.mode === 'preview'}>
    <div class="text-measure" aria-hidden="true">{displayed}</div>
    <textarea
      bind:this={canvas}
      class="thaana-canvas"
      aria-label={label}
      lang="dv"
      dir="rtl"
      spellcheck="false"
      value={displayed}
      onbeforeinput={beforeInput}
      oninput={input}
      onkeydown={undoFallback}
      oncompositionstart={() => { typed = null; undo = null; composingValue = canvas.value; composing = true }}
      oncompositionend={() => { composing = false; oninput(canvas.value) }}
    ></textarea>
  </div>
  {#if writingView.mode !== 'edit'}
    <div class="writing-preview" role="region" aria-label="ލިޔުން ދައްކާ ގޮތް"
      ondblclick={editPreview}>
      <MarkdownContent text={displayed} direction="rtl" />
    </div>
  {/if}
</div>
