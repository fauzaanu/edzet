<script lang="ts">
  import { Keyboard, RotateCcw, TriangleAlert } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { chordFromEvent, keybindings } from '../plugins/keybindings'
  import { plugins, type CommandEntry, type SearchResult } from '../plugins/runtime.svelte'
  import Modal from './Modal.svelte'
  import { fuzzyScore } from './PluginModalHost.svelte'

  let { open, onclose, onopenbenchmark, onopendictionary }: {
    open: boolean
    onclose: () => void
    onopenbenchmark?: () => void
    onopendictionary?: () => void
  } = $props()

  /** Edzet's own commands, listed before plugin commands. */
  type CoreCommand = { key: string; name: string; description: string; chord: string; run: () => void }
  const core = $derived<CoreCommand[]>([
    ...(onopenbenchmark ? [{ key: 'core:benchmark', name: 'Dhivehi Benchmark',
      description: 'Compare AI models on Dhivehi tasks (dv-bench)', chord: 'Mod+Shift+B', run: onopenbenchmark }] : []),
    ...(onopendictionary ? [{ key: 'core:dictionary', name: 'Dhivehi Dictionary',
      description: 'Search Radheef, check Thaana issues, and manage offline packs', chord: 'Mod+Shift+D', run: onopendictionary }] : []),
  ])
  const coreShown = $derived(open ? core.filter(command => fuzzyScore(command.name + ' ' + command.description + ' benchmark dictionary radheef', query) >= 0) : [])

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

  /** Matches from plugin search providers for the typed text, listed after the commands. */
  let results = $state.raw<SearchResult[]>([])
  const count = $derived(coreShown.length + shown.length + results.length)

  $effect(() => {
    const text = query.trim()
    results = []
    if (!open || !text || !plugins.searchProviders.length) return
    // The abort reaches the providers when the text changes or the palette closes.
    const controller = new AbortController()
    const timer = setTimeout(() => {
      void plugins.searchWithProviders(text, { limit: 8, signal: controller.signal })
        .then(found => { if (!controller.signal.aborted) results = found })
    }, 150)
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  })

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

  function pick(result: SearchResult) {
    onclose()
    plugins.pickSearchResult(result)
  }

  function key(event: KeyboardEvent) {
    if (event.isComposing) return
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!count) return
      active = (Math.min(active, count - 1) + (event.key === 'ArrowDown' ? 1 : -1) + count) % count
      queueMicrotask(() => list?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' }))
    } else if (event.key === 'Enter') {
      event.preventDefault()
      const own = coreShown[active]
      const command = shown[active - coreShown.length]
      const result = results[active - coreShown.length - shown.length]
      if (own) { onclose(); own.run() }
      else if (command) run(command)
      else if (result) pick(result)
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
        aria-activedescendant={active < count ? listId + '-' + active : undefined} onkeydown={key} />
      {#if error}<p class="alert" role="alert">{error}</p>{/if}
      {#if count}
        <ul id={listId} role="listbox" aria-label="Commands" bind:this={list}>
          {#each coreShown as own, index (own.key)}
            <li id={listId + '-' + index} role="option" aria-selected={index === active} onpointermove={() => { active = index }}>
              <button class="run" type="button" tabindex="-1" title={own.description} onclick={() => { onclose(); own.run() }}>
                <span class="name">{own.name}</span>
                <span class="group">Edzet</span>
              </button>
              <span class="keys"><kbd dir="ltr">{own.chord}</kbd></span>
            </li>
          {/each}
          {#each shown as command, position (command.key)}
            {@const index = coreShown.length + position}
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
          {#each results as result, offset (result.key)}
            {@const index = coreShown.length + shown.length + offset}
            <li id={listId + '-' + index} role="option" aria-selected={index === active} onpointermove={() => { active = index }}>
              <button class="run" type="button" tabindex="-1" title={result.subtitle || result.title} onclick={() => pick(result)}>
                <span class="name" dir="auto">{result.title}</span>
                {#if result.subtitle}<span class="group detail" dir="auto">{result.subtitle}</span>{/if}
                <span class="group" dir="auto">{result.label}</span>
              </button>
            </li>
          {/each}
        </ul>
      {:else}
        <p class="none">{visible.length || plugins.searchProviders.length ? 'No matches' : 'No plugin commands yet'}</p>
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
  .detail { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; }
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
