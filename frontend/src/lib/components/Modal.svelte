<script lang="ts">
  import { t } from '../i18n.svelte'
  import { X } from '@lucide/svelte'
  import { onMount, type Snippet } from 'svelte'

  let { title, onclose, children }: {
    title: string; onclose: () => void; children: Snippet
  } = $props()
  let dialog: HTMLDialogElement
  const heading = $props.id()

  onMount(() => {
    const opener = document.activeElement
    dialog.showModal()
    return () => {
      dialog.close()
      if (opener instanceof HTMLElement && opener.isConnected) opener.focus()
      else document.querySelector<HTMLElement>('.masthead button')?.focus()
    }
  })

  function trap(event: KeyboardEvent) {
    if (event.key !== 'Tab') return
    const stops = [...dialog.querySelectorAll<HTMLElement>('button, input, select, textarea, a[href], [tabindex]')]
      .filter(item => item.tabIndex >= 0 && !item.matches(':disabled') && item.getClientRects().length)
    const first = stops[0]
    const last = stops.at(-1)
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault()
      last?.focus()
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault()
      first?.focus()
    }
  }

  function backdrop(event: MouseEvent) {
    const rect = dialog.getBoundingClientRect()
    if (event.target === dialog && (event.clientX < rect.left || event.clientX > rect.right
      || event.clientY < rect.top || event.clientY > rect.bottom)) onclose()
  }
</script>

<dialog bind:this={dialog} aria-labelledby={heading} oncancel={event => { event.preventDefault(); onclose() }}
  onclick={backdrop} onkeydown={trap}>
  <header class="dialog-heading">
    <h2 id={heading}>{title}</h2>
    <button class="icon ghost" onclick={onclose} aria-label={t('close')}
      title={t('close')}><X size={16} strokeWidth={1.75} /></button>
  </header>
  <div class="dialog-content">
    {@render children()}
  </div>
</dialog>
