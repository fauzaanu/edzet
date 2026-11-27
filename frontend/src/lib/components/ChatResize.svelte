<script lang="ts">
  let { width, min, max, onresize, oncommit }: {
    width: number
    min: number
    max: number
    onresize: (width: number) => void
    oncommit: () => void
  } = $props()

  let drag = $state<{ pointer: number; x: number; width: number } | null>(null)

  function start(event: PointerEvent) {
    if (event.button !== 0 || drag) return
    const handle = event.currentTarget as HTMLElement
    handle.setPointerCapture(event.pointerId)
    drag = { pointer: event.pointerId, x: event.clientX, width }
  }

  function move(event: PointerEvent) {
    if (drag?.pointer === event.pointerId) onresize(drag.width + event.clientX - drag.x)
  }

  function finish(event: PointerEvent) {
    if (drag?.pointer !== event.pointerId) return
    drag = null
    oncommit()
  }

  function adjust(event: KeyboardEvent) {
    const step = event.shiftKey ? 40 : 16
    switch (event.key) {
      case 'ArrowLeft': onresize(width - step); break
      case 'ArrowRight': onresize(width + step); break
      case 'Home': onresize(min); break
      case 'End': onresize(max); break
      default: return
    }
    event.preventDefault()
    oncommit()
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (A movable separator is focusable and keyboard operable.) -->
<div class="chat-resize" class:dragging={drag !== null} role="separator" tabindex="0"
  aria-label="ޗެޓް ސައިޑްބާގެ ފުޅާމިން" aria-controls="workspace-chat" aria-orientation="vertical"
  aria-valuemin={min} aria-valuemax={max} aria-valuenow={width} aria-valuetext={width + ' ޕިކްސެލް'}
  title="ޗެޓް ސައިޑްބާގެ ފުޅާމިން ބަދަލުކުރޭ"
  onpointerdown={start} onpointermove={move} onlostpointercapture={finish} onkeydown={adjust}></div>
