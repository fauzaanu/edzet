<script lang="ts">
  import { Keyboard, RotateCcw, TriangleAlert } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { chordFromEvent, keybindings } from '../plugins/keybindings'
  import { plugins, type CommandEntry } from '../plugins/runtime.svelte'
  import Modal from './Modal.svelte'
  import { fuzzyScore } from './PluginModalHost.svelte'

  let { open, onclose }: { open: boolean; onclose: () => void } = $props()

  let query = $state('')
  let active = $state(0)
  /** The command waiting for a new shortcut, or ''. */
  let capturing = $state('')
  let error = $state('')
  let input = $state<HTMLInputElement>()
  let list = $state<HTMLUListElement>()
  const listId = $props.id()

  const pluginName = (id: string) => plugins.list.find(plugin => plugin.id === id)?.name ?? id
  const groupOf = (command: CommandEntry) => command.category || pluginName(command.pluginId)

  const visible = $derived(open ? plugins.commands.filter(command => plugins.isVisible(command)) : [])
  const shown = $derived(visible
    .map((command, index) => ({ command, index,
      score: fuzzyScore([command.name, command.description, groupOf(command)].join(' '), query) }))
    .filter(entry => entry.score >= 0)
    .sort((a, b) => a.score - b.score || a.index - b.index)
    .map(entry => entry.command))

  // Reading the revision keeps shortcuts and conflicts current after any rebind.
  const shortcuts = $derived.by(() => {
    void plugins.keybindingRevision
    const conflicts = keybindings.conflicts()
    const overridden = new Set(keybindings.list().filter(item => item.overridden).map(item => item.id))
    return new Map(visible.map(command => {
      const chord = keybindings.chordFor(command.key)
      const clash = conflicts.find(item => item.chord === chord && item.ids.includes(command.key))
      const others = clash?.ids.filter(id => id !== command.key).map(id => plugins.commands.find(item => item.key === id)?.name ?? id) ?? []
      const note = clash ? (clash.reserved ? 'Edzet already uses ' + chord : 'Also bound to ' + others.join(', ')) : ''
      return [command.key, { chord, note, overridden: overridden.has(command.key) }]
    }))
  })

  $effect(() => {
    if (!open) return
    query = ''
    capturing = error = ''
    queueMicrotask(() => input?.focus())
  })
  $effect(() => { void query; active = 0 })

  function run(command: CommandEntry) {
    onclose()
    plugins.runCommand(command.key)
  }

  function key(event: KeyboardEvent) {
    if (event.isComposing) return
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!shown.length) return
      active = (active + (event.key === 'ArrowDown' ? 1 : -1) + shown.length) % shown.length
      queueMicrotask(() => list?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' }))
    } else if (event.key === 'Enter') {
      event.preventDefault()
      const command = shown[active]
      if (command) run(command)
    }
  }

  function capture(event: KeyboardEvent, command: CommandEntry) {
    if (capturing !== command.key || event.isComposing) return
    event.preventDefault()
    event.stopPropagation()
    if (event.key === 'Escape') { capturing = ''; return }
    if (event.key === 'Backspace' || event.key === 'Delete') return set(command, '')
    const chord = chordFromEvent(event)
    if (chord) set(command, chord)
  }

  function set(command: CommandEntry, chord: string | null) {
    error = ''
    try {
      keybindings.setOverride(command.key, chord)
      capturing = ''
    } catch (cause) {
      error = errorMessage(cause)
    }
  }
</script>

{#if open}
  <Modal title="Commands" onclose={onclose}>
    <div class="palette">
      <input bind:this={input} bind:value={query} type="search" dir="auto" spellcheck="false" autocomplete="off"
        placeholder="Search commands" aria-label="Search commands" role="combobox" aria-expanded="true" aria-controls={listId}
        aria-activedescendant={shown[active] ? listId + '-' + active : undefined} onkeydown={key} />
      {#if error}<p class="alert" role="alert">{error}</p>{/if}
      {#if shown.length}
        <ul id={listId} role="listbox" aria-label="Commands" bind:this={list}>
          {#each shown as command, index (command.key)}
            {@const shortcut = shortcuts.get(command.key)}
            <li id={listId + '-' + index} role="option" aria-selected={index === active} onpointermove={() => { active = index }}>
              <button class="run" type="button" tabindex="-1" title={command.description || command.name} onclick={() => run(command)}>
                <span class="name" dir="auto">{command.name}</span>
                <span class="group" dir="auto">{groupOf(command)}</span>
              </button>
              <span class="keys">
                {#if capturing === command.key}
                  <!-- svelte-ignore a11y_autofocus -->
                  <button class="ghost sm capture" type="button" autofocus title="Press the new shortcut. Backspace clears it, Escape cancels."
                    onkeydown={event => capture(event, command)} onblur={() => { if (capturing === command.key) capturing = '' }}>Press keys</button>
                {:else}
                  {#if shortcut?.note}
                    <span class="conflict" title={shortcut.note}><TriangleAlert size={12} strokeWidth={2} aria-hidden="true" /><span class="sr">{shortcut.note}</span></span>
                  {/if}
                  {#if shortcut?.chord}<kbd dir="ltr" class:clash={!!shortcut.note}>{shortcut.chord}</kbd>{/if}
                  <button class="ghost icon sm" type="button" title={'Rebind shortcut for ' + command.name}
                    aria-label={'Rebind shortcut for ' + command.name} onclick={() => { error = ''; capturing = command.key }}>
                    <Keyboard size={13} strokeWidth={1.75} />
                  </button>
                  {#if shortcut?.overridden}
                    <button class="ghost icon sm" type="button" title="Reset to the plugin's shortcut"
                      aria-label={'Reset shortcut for ' + command.name} onclick={() => set(command, null)}>
                      <RotateCcw size={13} strokeWidth={1.75} />
                    </button>
                  {/if}
                {/if}
              </span>
            </li>
          {/each}
        </ul>
      {:else}
        <p class="none">{visible.length ? 'No matching commands' : 'No plugin commands yet'}</p>
      {/if}
    </div>
  </Modal>
{/if}

<style>
  .palette { display: grid; gap: 8px; }
  .palette input { block-size: var(--h-control); }
  ul { margin: 0; padding: 0; list-style: none; max-block-size: 420px; overflow: auto; }
  li { display: flex; align-items: center; gap: 6px; min-block-size: 34px; padding-inline: 4px 2px; border-radius: var(--r-control); }
  li[aria-selected="true"] { background: var(--hover); }
  .run {
    flex: 1;
    display: flex;
    align-items: baseline;
    justify-content: flex-start;
    gap: 10px;
    min-inline-size: 0;
    padding: 4px 6px;
    border: 0;
    background: transparent;
    text-align: start;
  }
  .run:hover:not(:disabled) { background: transparent; }
  .name { color: var(--ink); font-size: var(--fs-13); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .group { color: var(--quiet); font-size: var(--fs-12); white-space: nowrap; }
  .keys { display: flex; flex: none; align-items: center; gap: 4px; }
  .keys .icon { color: var(--quiet); }
  .keys .icon:hover:not(:disabled) { color: var(--ink); }
  kbd {
    padding: 1px 6px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-family: var(--mono-font);
    font-size: 11.5px;
  }
  kbd.clash { color: var(--danger); }
  .conflict { display: inline-flex; color: var(--danger); }
  .capture { color: var(--accent); }
  .sr { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); }
  .alert { padding: 6px 10px; border-radius: var(--r-control); background: var(--danger-tint); color: var(--danger); font-size: var(--fs-13); }
  .none { padding: 8px; color: var(--quiet); font-size: var(--fs-13); }
</style>
