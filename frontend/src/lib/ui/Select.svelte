<script lang="ts">
  import { winTitleBarHeight } from '../core/winChrome'
  import { Check } from '@lucide/svelte'
  import type { Snippet } from 'svelte'
  import type { HTMLButtonAttributes, HTMLSelectAttributes } from 'svelte/elements'
  import { useOverlay } from './overlay.svelte'
  import type { Choice } from './types'

  type Item = {
    value: string | number
    label: string
    disabled: boolean
    title: string
    group: HTMLOptGroupElement | null
  }

  const uid = $props.id()
  let { ref = $bindable(), label, options, groups, children, value = $bindable(),
    class: classes, id = uid, size, disabled, ...attrs }:
    Omit<HTMLSelectAttributes, 'value' | 'multiple' | 'children' | 'size'> & {
      ref?: HTMLButtonElement; label?: string; value?: string | number
      size?: 'sm' | 'md' | number
      options?: readonly Choice[]
      groups?: readonly { label: string; options: readonly Choice[] }[]
      children?: Snippet
    } = $props()

  let items = $state.raw<Item[]>([])
  let open = $state(false)
  let active = $state(-1)
  let menu = $state<HTMLDivElement>()
  let prefix = ''
  let lastKey = 0
  const selected = $derived(items.findIndex(item => String(item.value) === String(value)))
  const sections = $derived.by(() => {
    const result: { group: HTMLOptGroupElement | null; start: number; entries: Item[] }[] = []
    items.forEach((item, index) => {
      if (item.group !== result.at(-1)?.group) result.push({ group: item.group, start: index, entries: [] })
      result.at(-1)!.entries.push(item)
    })
    return result
  })
  const sizingLabels = $derived(items.map(item => item.label).join('\n'))
  const listId = uid + '-list'
  useOverlay(() => open)

  // Keep the caller's option snippets live, including keyed lists and translated labels.
  function observeOptions(slot: HTMLElement) {
    function read() {
      items = Array.from(slot.querySelectorAll('option'), option => {
        const group = option.closest('optgroup')
        // Svelte stores the original typed binding alongside the DOM string.
        const raw = (option as HTMLOptionElement & { __value?: unknown }).__value
        return {
          value: typeof raw === 'number' ? raw : option.value,
          label: option.label,
          title: option.title,
          disabled: option.disabled || !!group?.disabled,
          group,
        }
      })
      if (value === undefined && items.length) value = items.find(item => !item.disabled)?.value
      if (!items.length) open = false
      if (open && (!items[active] || items[active].disabled)) active = initialIndex()
    }
    read()
    const observer = new MutationObserver(read)
    observer.observe(slot, { childList: true, subtree: true, characterData: true, attributes: true })
    return { destroy: () => observer.disconnect() }
  }

  function initialIndex() {
    return selected >= 0 && !items[selected].disabled ? selected : items.findIndex(item => !item.disabled)
  }

  function show() {
    if (disabled || !items.length) return
    ref?.focus({ preventScroll: true })
    active = initialIndex()
    open = true
  }

  function close() {
    open = false
    prefix = ''
  }

  function choose(index: number) {
    const item = items[index]
    if (!item || item.disabled || disabled || !ref) return
    close()
    ref.focus({ preventScroll: true })
    if (index === selected) return
    value = item.value
    ref.dispatchEvent(new Event('input', { bubbles: true }))
    ref.dispatchEvent(new Event('change', { bubbles: true }))
  }

  function keydown(event: KeyboardEvent) {
    if (event.isComposing || event.metaKey || event.ctrlKey || event.altKey || event.defaultPrevented) return
    const key = event.key
    if (key === 'Tab') return close()
    if (key === 'Escape' && !open) return
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End', 'Enter', 'Escape'].includes(key) && key.length !== 1) return
    event.preventDefault()
    event.stopPropagation()
    if (key === 'Escape') return close()
    if (key === 'Enter' || key === ' ') return open ? choose(active) : show()
    if (!open) show()
    if (!open) return
    if (key.length === 1) {
      const letter = key.toLocaleLowerCase()
      prefix = event.timeStamp - lastKey < 650 && prefix !== letter ? prefix + letter : letter
      lastKey = event.timeStamp
      for (let offset = prefix.length === 1 ? 1 : 0; offset <= items.length; offset++) {
        const index = (active + offset) % items.length
        if (!items[index]?.disabled && items[index]?.label.toLocaleLowerCase().startsWith(prefix)) {
          active = index
          break
        }
      }
      return
    }
    prefix = ''
    const step = key === 'Home' || key === 'ArrowDown' ? 1 : -1
    const start = key === 'Home' ? 0 : key === 'End' ? items.length - 1 : active + step
    for (let i = start; items[i]; i += step) {
      if (!items[i].disabled) {
        active = i
        break
      }
    }
  }

  // Several change handlers reset the field immediately or after a confirmation.
  // Dispatch on the trigger itself so capture, bubbling and both event targets work.
  function trigger(button: HTMLButtonElement) {
    Object.defineProperty(button, 'value', {
      configurable: true,
      get: () => String(items[selected]?.value ?? ''),
      set: (next: string) => { value = items.find(item => String(item.value) === String(next))?.value ?? next },
    })
    button.addEventListener('keydown', keydown)
    return { destroy: () => button.removeEventListener('keydown', keydown) }
  }

  $effect(() => {
    if (!open || !menu || !ref) return
    if (disabled) return close()
    const panel = menu
    const button = ref
    panel.showPopover()

    function position() {
      const rect = button.getBoundingClientRect()
      const edge = 8
      const style = getComputedStyle(button)
      const gap = parseFloat(style.getPropertyValue('--ui-select-gap')) || 6
      const { clientHeight, clientWidth } = document.documentElement
      const below = clientHeight - rect.bottom - gap - edge
      const above = rect.top - gap - edge - winTitleBarHeight
      panel.style.setProperty('--trigger-width', rect.width + 'px')
      const up = below < panel.scrollHeight + 2 && above > below
      panel.style.maxHeight = Math.max(0, up ? above : below) + 'px'
      const { width, height } = panel.getBoundingClientRect()
      const left = style.direction === 'rtl' ? rect.right - width : rect.left
      panel.style.left = Math.max(edge, Math.min(left, clientWidth - edge - width)) + 'px'
      panel.style.top = (up ? rect.top - gap - height : rect.bottom + gap) + 'px'
    }
    position()
    const observer = new ResizeObserver(position)
    observer.observe(button)
    observer.observe(panel)
    function outside(event: Event) {
      const target = event.target as Node
      if (!panel.contains(target) && !button.contains(target)) close()
    }
    const listeners = new AbortController()
    const { signal } = listeners
    document.addEventListener('pointerdown', outside, { capture: true, signal })
    document.addEventListener('focusin', outside, { capture: true, signal })
    document.addEventListener('scroll', outside, { capture: true, signal })
    window.addEventListener('resize', position, { signal })
    window.addEventListener('blur', close, { signal })
    return () => {
      observer.disconnect()
      listeners.abort()
    }
  })

  $effect(() => {
    if (open && menu && active >= 0) {
      const row = document.getElementById(listId + '-' + active)
      row?.scrollIntoView({ block: 'nearest' })
    }
  })
</script>

{#snippet choices(entries: readonly Choice[])}
  {#each entries as option (option.id)}
    <option value={option.id} title={option.title} disabled={option.disabled}>{option.label}</option>
  {/each}
{/snippet}

<span hidden inert aria-hidden="true" class="ui-select-slot" use:observeOptions>
  {#if options}{@render choices(options)}{/if}
  {#each groups ?? [] as group}
    <optgroup label={group.label}>{@render choices(group.options)}</optgroup>
  {/each}
  {#if !options}{@render children?.()}{/if}
</span>
<button bind:this={ref} use:trigger aria-label={attrs['aria-labelledby'] ? undefined : label}
  {...attrs as unknown as HTMLButtonAttributes} {id} {disabled} class={['ui-select', size === 'sm' && 'sm', classes]}
  type="button" role="combobox" aria-haspopup="listbox" aria-expanded={open}
  aria-controls={open ? listId : undefined} aria-activedescendant={open && active >= 0 ? listId + '-' + active : undefined}
  onclick={() => open ? close() : show()}>
  <span class="ui-select-width" aria-hidden="true" data-labels={sizingLabels}></span>
  <span class="ui-select-value" dir="auto">{items[selected]?.label ?? ''}</span>
</button>

{#if open}
  <div bind:this={menu} id={listId} role="listbox" tabindex="-1" aria-labelledby={id} popover="manual"
    class="ui-select-menu" data-browser-cutout="8" dir={attrs.dir} onpointerdown={event => event.preventDefault()}>
    {#each sections as section}
      <div class="ui-select-section" role={section.group ? 'group' : 'presentation'} aria-label={section.group?.label}>
        {#if section.group}
          <div class="ui-select-group" aria-hidden="true" dir="auto">{section.group.label}</div>
        {/if}
        {#each section.entries as item, offset}
          {@const index = section.start + offset}
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_interactive_supports_focus (focus and keyboard navigation stay on the combobox) -->
          <div role="option" id={listId + '-' + index} aria-selected={index === selected} aria-disabled={item.disabled}
            title={item.title || undefined} data-highlighted={index === active || undefined}
            onpointermove={() => { if (!item.disabled) active = index }}
            onclick={event => { event.preventDefault(); choose(index) }}>
            <span dir="auto">{item.label}</span>
            {#if index === selected}<Check size={15} strokeWidth={2.25} aria-hidden="true" />{/if}
          </div>
        {/each}
      </div>
    {/each}
  </div>
{/if}
