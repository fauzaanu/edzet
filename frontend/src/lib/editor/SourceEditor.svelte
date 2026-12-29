<script lang="ts">
  import { onMount } from 'svelte'
  import { editor } from '../stores/editor.svelte'
  import { isFocusInChat } from '../ai/chatFocus'

  let { value, disabled }: { value: string; disabled: boolean } = $props()
  let field: HTMLTextAreaElement
  let before: { beforeCaretStart: number; beforeCaretEnd: number } | undefined
  let restored = editor.lastRestore?.seq

  onMount(() => editor.attachCaretReader(() => field
    ? { caretStart: field.selectionStart, caretEnd: field.selectionEnd }
    : null))

  $effect(() => {
    const target = editor.lastRestore
    if (!target || restored === target.seq) return
    restored = target.seq
    if (isFocusInChat()) return
    const start = target.caretStart ?? 0
    field.focus()
    field.setSelectionRange(start, target.caretEnd ?? start)
  })

  function keydown(event: KeyboardEvent) {
    if (event.isComposing || event.altKey || !(event.ctrlKey || event.metaKey)) return
    const key = event.key.toLowerCase()
    if (key !== 'z' && key !== 'y') return
    event.preventDefault()
    if (event.shiftKey || key === 'y') editor.redo()
    else editor.undo()
  }
</script>

<textarea class="source" aria-label="Markdown source" dir="auto" spellcheck="false" bind:this={field} {value} {disabled}
  onkeydown={keydown}
  onbeforeinput={() => { before = { beforeCaretStart: field.selectionStart, beforeCaretEnd: field.selectionEnd } }}
  oninput={event => editor.editDocument({ body: field.value }, {
    ...before, caretStart: field.selectionStart, caretEnd: field.selectionEnd,
    key: event instanceof InputEvent && event.inputType === 'insertText' ? 'source:typing' : '',
  })}></textarea>

<style>
  .source, .source:focus-visible {
    flex: 1; inline-size: 100%; min-block-size: 55vh; field-sizing: content; resize: none;
    border: none; outline: none; box-shadow: none; background: transparent; padding: 0;
    font: 14px/1.7 ui-monospace, monospace; unicode-bidi: plaintext; tab-size: 4;
  }
</style>
