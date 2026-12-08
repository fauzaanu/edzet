<script lang="ts">
  import { tick } from 'svelte'
  import { Check, ChevronsUpDown } from '@lucide/svelte'
  import type { SystemFont } from '../api/workspace'

  interface Props {
    label: string
    /** Saved family name; `""` means Automatic. */
    value: string
    fonts: SystemFont[]
    filter: 'thaana' | 'latin' | 'all'
    automaticLabel: string
    loading?: boolean
    disabled?: boolean
    onchange: (value: string) => void
  }

  let { label, value, fonts, filter, automaticLabel, loading = false, disabled = false, onchange }: Props = $props()

  const id = $props.id()
  let open = $state(false)
  let query = $state('')
  let showAll = $state(false)
  let active = $state(0)
  let trigger = $state<HTMLButtonElement>()
  let search = $state<HTMLInputElement>()
  let list = $state<HTMLUListElement>()
  let root = $state<HTMLDivElement>()

  interface Choice { value: string; name: string; note?: string }

  const families = $derived([...new Set(fonts.map(font => font.family))])
  const installed = $derived(new Set(families.map(name => name.toLowerCase())))
  const missing = $derived(value !== '' && !loading && fonts.length > 0 && !installed.has(value.toLowerCase()))

  const choices = $derived.by(() => {
    const needle = query.trim().toLowerCase()
    // Searching always covers every installed font, so unusual Dhivehi fonts stay reachable.
    const pool = needle || showAll || filter === 'all' ? fonts
      : fonts.filter(font => filter === 'thaana' ? font.thaana : font.latin)
    const names = [...new Set(pool.map(font => font.family))]
      .filter(name => !needle || name.toLowerCase().includes(needle))
      .sort((a, b) => a.localeCompare(b))
    const items: Choice[] = []
    if (!needle || automaticLabel.toLowerCase().includes(needle)) items.push({ value: '', name: automaticLabel })
    if (missing && !names.includes(value) && (!needle || value.toLowerCase().includes(needle))) {
      items.push({ value, name: value, note: '(not installed)' })
    }
    for (const name of names) items.push({ value: name, name })
    return items
  })

  const current = $derived(value === '' ? automaticLabel : value)

  async function show() {
    if (disabled) return
    open = true
    query = ''
    await tick()
    active = Math.max(0, choices.findIndex(choice => choice.value === value))
    search?.focus()
    scrollActive()
  }

  function close(focus = true) {
    open = false
    if (focus) trigger?.focus()
  }

  function pick(choice: Choice) {
    close()
    if (choice.value !== value) onchange(choice.value)
  }

  function scrollActive() {
    void tick().then(() => list?.querySelector('[data-active="true"]')?.scrollIntoView({ block: 'nearest' }))
  }

  function key(event: KeyboardEvent) {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!choices.length) return
      active = (active + (event.key === 'ArrowDown' ? 1 : -1) + choices.length) % choices.length
      scrollActive()
    } else if (event.key === 'Enter') {
      event.preventDefault()
      const choice = choices[active]
      if (choice) pick(choice)
    } else if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      close()
    } else if (event.key === 'Tab') {
      close(false)
    }
  }

  function outside(event: PointerEvent) {
    if (open && root && !root.contains(event.target as Node)) close(false)
  }

  const family = (name: string) => name ? '"' + name + '", system-ui, sans-serif' : undefined
</script>

<svelte:window onpointerdown={outside} />

<div class="font-picker" bind:this={root}>
  <button type="button" class="trigger" bind:this={trigger} id={id + '-trigger'}
    aria-haspopup="listbox" aria-expanded={open} aria-label={label + ': ' + current + (missing ? ' (not installed)' : '')}
    aria-disabled={disabled} title={label}
    onclick={() => open ? close() : void show()}>
    <span class="value" dir="auto" style:font-family={family(value)}>{current}</span>
    {#if missing}<span class="note">(not installed)</span>{/if}
    <ChevronsUpDown size={13} strokeWidth={1.75} aria-hidden="true" />
  </button>
  {#if open}
    <div class="sheet">
      <input bind:this={search} bind:value={query} type="text" role="combobox" dir="auto"
        placeholder={'Search fonts'} aria-label={'Search ' + label}
        aria-expanded="true" aria-controls={id + '-list'} aria-autocomplete="list"
        aria-activedescendant={choices[active] ? id + '-opt-' + active : undefined}
        oninput={() => { active = 0 }} onkeydown={key} />
      <ul class="options" role="listbox" id={id + '-list'} aria-label={label} bind:this={list}>
        {#each choices as choice, index (choice.value + '\u0000' + (choice.note ?? ''))}
          <!-- Keyboard selection runs through the combobox input (aria-activedescendant). -->
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <li role="option" id={id + '-opt-' + index} aria-selected={choice.value === value}
            data-active={index === active} class:active={index === active}
            onpointermove={() => { active = index }}
            onpointerdown={event => event.preventDefault()}
            onclick={() => pick(choice)}>
            <span class="name" dir="auto" style:font-family={family(choice.value)}>{choice.name}</span>
            {#if choice.note}<span class="note">{choice.note}</span>{/if}
            {#if choice.value === value}<Check size={13} strokeWidth={2} aria-hidden="true" />{/if}
          </li>
        {:else}
          <li class="empty" role="presentation">{loading ? 'Loading fonts…' : 'No matching fonts'}</li>
        {/each}
      </ul>
      {#if filter === 'thaana'}
        <label class="toggle">
          <input type="checkbox" bind:checked={showAll} onchange={() => { active = 0; search?.focus() }} />
          Show all system fonts
        </label>
      {/if}
    </div>
  {/if}
</div>

<style>
  .font-picker { position: relative; min-inline-size: 0; inline-size: min(100%, 240px); }
  .trigger {
    display: flex; align-items: center; gap: 6px; inline-size: 100%; justify-content: space-between;
    padding: 5px 8px; border: 1px solid var(--line); border-radius: 8px; background: var(--paper); color: var(--ink);
    font-size: var(--fs-13); text-align: start;
  }
  .trigger[aria-disabled='true'] { opacity: .6; cursor: default; }
  .value { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .note { color: var(--muted); font-size: var(--fs-11); white-space: nowrap; }
  .sheet {
    position: absolute; inset-inline-end: 0; inset-block-start: calc(100% + 4px); z-index: 30;
    inline-size: max(100%, 260px); display: grid; gap: 6px; padding: 6px;
    border: 1px solid var(--line); border-radius: 10px; background: var(--elevated); box-shadow: var(--raise-popover);
  }
  .sheet input[type='text'] { inline-size: 100%; }
  .options { list-style: none; margin: 0; padding: 0; max-block-size: 240px; overflow-y: auto; }
  .options li {
    display: flex; align-items: center; gap: 8px; padding: 6px 8px; border-radius: 6px; cursor: pointer;
    color: var(--ink); font-size: 14px;
  }
  .options li.active { background: var(--hover); }
  .options li[aria-selected='true'] { color: var(--accent); }
  .options .name { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .options .empty { color: var(--muted); cursor: default; font-size: var(--fs-13); }
  .toggle { display: flex; align-items: center; gap: 6px; padding: 2px 4px; color: var(--muted); font-size: var(--fs-11); }
</style>
