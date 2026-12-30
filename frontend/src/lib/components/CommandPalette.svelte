<script lang="ts">
  import { Button, IconButton, Input } from '../ui'
  import { tick } from 'svelte'
  import { Keyboard, RotateCcw, Search, TriangleAlert } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { chordFromEvent, keybindings } from '../plugins/keybindings'
  import { plugins, type CommandEntry, type SearchResult } from '../plugins/runtime.svelte'
  import { isMac } from './ContextMenu.svelte'
  import Modal from './Modal.svelte'
  import { fuzzyScore } from './PluginModalHost.svelte'

  let {
    open,
    onclose,
    onopenappearance,
    onopenusage,
    onopencontrols,
    onopendictionary,
    onopentemplates,
    onvoicedictate,
    onvoicestop,
    onvoicepicker,
    onnewcanvas,
    oncanvasinsert,
    oncanvasexport,
    oncanvasfit,
    oncanvasobjects,
    onaddtocanvas,
  }: {
    open: boolean
    onclose: () => void
    onopenappearance?: () => void
    onopenusage?: () => void
    onopencontrols?: () => void
    onopendictionary?: () => void
    onopentemplates?: () => void
    onvoicedictate?: () => void
    onvoicestop?: () => void
    onvoicepicker?: () => void
    onnewcanvas?: () => void
    oncanvasinsert?: () => void
    oncanvasexport?: () => void
    oncanvasfit?: () => void
    oncanvasobjects?: () => void
    onaddtocanvas?: () => void
  } = $props()

  /** Edzet's own commands, listed before plugin commands. */
  type CoreCommand = { key: string; name: string; description: string; keywords: string; chord: string; defer?: boolean; run: () => void }
  const core = $derived<CoreCommand[]>([
    ...(onopenappearance ? [{ key: 'core:appearance', name: 'Appearance',
      description: 'Adjust colors, fonts, icons and spacing', keywords: 'theme size width layout settings', chord: '', run: onopenappearance }] : []),
    ...(onopenusage ? [{ key: 'core:usage', name: 'Usage',
      description: 'Toggle the AI provider quota and credit balance panel', keywords: 'usage quota balance credits limits', chord: '', run: onopenusage }] : []),
    ...(onopencontrols ? [{ key: 'core:controls', name: 'Controls',
      description: 'Toggle the workspace panels, devices, and actions hub', keywords: 'controls panels settings phone plugins mcp', chord: '', run: onopencontrols }] : []),
    ...(onopendictionary ? [{ key: 'core:dictionary', name: 'Dhivehi Dictionary',
      description: 'Search Radheef, check Thaana issues, and manage offline packs', keywords: 'dictionary radheef spell', chord: 'Mod+Shift+D', run: onopendictionary }] : []),
    ...(onopentemplates ? [{ key: 'core:templates', name: 'Document Templates',
      description: 'Start a new document from a saved or built-in template', keywords: 'template starter new document', chord: '', run: onopentemplates }] : []),
    ...(onnewcanvas ? [{ key: 'core:canvas-new', name: 'New Canvas',
      description: 'Create a new infinite canvas whiteboard in the open folder', keywords: 'canvas whiteboard board new create', chord: '', run: onnewcanvas }] : []),
    ...(oncanvasinsert ? [{ key: 'core:canvas-insert', name: 'Insert Card…',
      description: 'Insert a document, slide, spreadsheet, chart, web link, or media card', keywords: 'canvas insert card link chart slide web', chord: '', run: oncanvasinsert }] : []),
    ...(oncanvasexport ? [{ key: 'core:canvas-export', name: 'Export Canvas…',
      description: 'Export the active canvas board to JSON Canvas 1.0 (.canvas)', keywords: 'canvas export jsoncanvas', chord: '', run: oncanvasexport }] : []),
    ...(oncanvasfit ? [{ key: 'core:canvas-fit', name: 'Fit All Objects',
      description: 'Zoom and pan the canvas to show every object on the board', keywords: 'canvas zoom fit all frame', chord: '', run: oncanvasfit }] : []),
    ...(oncanvasobjects ? [{ key: 'core:canvas-objects', name: 'Toggle Object List',
      description: 'Show or hide the canvas board objects panel', keywords: 'canvas objects layers list sidebar', chord: '', run: oncanvasobjects }] : []),
    ...(onaddtocanvas ? [{ key: 'core:canvas-add-current', name: 'Add Current File to Canvas',
      description: 'Place the open document, deck, sheet, or browser trail onto a Canvas board', keywords: 'canvas send add link current file', chord: '', run: onaddtocanvas }] : []),
    ...(onvoicedictate ? [{ key: 'core:voice-toggle', name: 'Dictate',
      description: 'Start or stop voice input in Chat', keywords: 'voice dictate microphone speech stt', chord: 'Mod+Shift+M', defer: true, run: onvoicedictate }] : []),
    ...(onvoicestop ? [{ key: 'core:voice-stop', name: 'Stop Dictation',
      description: 'Stop recording and transcribe in Chat', keywords: 'voice stop dictation microphone', chord: '', defer: true, run: onvoicestop }] : []),
    ...(onvoicepicker ? [{ key: 'core:voice-picker', name: 'Choose Voice Input Provider',
      description: 'Choose a voice model or dictation language in Chat', keywords: 'voice provider model language microphone', chord: '', defer: true, run: onvoicepicker }] : []),
  ])
  const coreShown = $derived(open ? core.filter(command => fuzzyScore(command.name + ' ' + command.description + ' ' + command.keywords, query) >= 0) : [])

  let query = $state('')
  let active = $state(0)
  /** The command waiting for a new shortcut, or ''. */
  let capturing = $state('')
  let error = $state('')
  let input = $state<HTMLInputElement>()
  let list = $state<HTMLUListElement>()
  const listId = $props.id()

  const keyLabels: Record<string, string> = isMac
    ? { Mod: '⌘', Shift: '⇧', Alt: '⌥', Ctrl: '⌃' }
    : { Mod: 'Ctrl' }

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
    if (!open) return new Map<string, { chord: string; note: string; overridden: boolean }>()
    void plugins.keybindingRevision
    const conflicts = keybindings.conflicts()
    const conflictsByChord = new Map<string, typeof conflicts[number][]>()
    for (const item of conflicts) {
      let list = conflictsByChord.get(item.chord)
      if (!list) conflictsByChord.set(item.chord, (list = []))
      list.push(item)
    }
    const commandNames = new Map(plugins.commands.map(item => [item.key, item.name]))
    const overridden = new Set(keybindings.list().filter(item => item.overridden).map(item => item.id))
    return new Map(visible.map(command => {
      const chord = keybindings.chordFor(command.key)
      const clash = conflictsByChord.get(chord)?.find(item => item.ids.includes(command.key))
      const others = clash?.ids.filter(id => id !== command.key).map(id => commandNames.get(id) ?? id) ?? []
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

  function runCore(own: CoreCommand) {
    onclose()
    if (own.defer) {
      // Wait for Modal to unmount and restore focus to the opener before capturing targets or opening popovers.
      void tick().then(() => {
        if (typeof requestAnimationFrame === 'function') requestAnimationFrame(() => own.run())
        else own.run()
      })
    } else {
      own.run()
    }
  }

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
      if (own) runCore(own)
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

{#snippet shortcutKeys(chord: string, clash = false)}
  <span class="chord" dir="ltr" class:clash>
    <!-- A final + can itself be the shortcut key. -->
    {#each chord.split(/\+(?=.)/) as part, index (index)}
      <kbd>{keyLabels[part] ?? part}</kbd>
    {/each}
  </span>
{/snippet}

{#if open}
  <Modal title="Commands" onclose={onclose}>
    <div class="palette">
      <label class="search">
        <Search size={16} strokeWidth={1.75} aria-hidden="true" />
        <Input bind:ref={input} bind:value={query} type="search" dir="auto" spellcheck="false" autocomplete="off"
          placeholder="Search commands" aria-label="Search commands" role="combobox" aria-expanded="true" aria-controls={listId}
          aria-activedescendant={active < count ? listId + '-' + active : undefined} onkeydown={key} />
      </label>
      {#if error}<p class="alert" role="alert">{error}</p>{/if}
      {#if count}
        <ul id={listId} role="listbox" aria-label="Commands" bind:this={list}>
          {#each coreShown as own, index (own.key)}
            <li id={listId + '-' + index} role="option" aria-selected={index === active} onpointermove={() => { if (active !== index) active = index }}>
              <Button variant="plain" class="run" tabindex={-1} title={own.description} onclick={() => runCore(own)}>
                <span class="name">{own.name}</span>
                <span class="group">Edzet</span>
              </Button>
              {#if own.chord}<span class="keys">{@render shortcutKeys(own.chord)}</span>{/if}
            </li>
          {/each}
          {#each shown as command, position (command.key)}
            {@const index = coreShown.length + position}
            {@const shortcut = shortcuts.get(command.key)}
            <li id={listId + '-' + index} role="option" aria-selected={index === active} onpointermove={() => { if (active !== index) active = index }}>
              <Button variant="plain" class="run" tabindex={-1} title={command.description || command.name} onclick={() => run(command)}>
                <span class="name" dir="auto">{command.name}</span>
                <span class="group" dir="auto">{groupOf(command)}</span>
              </Button>
              <span class="keys">
                {#if capturing === command.key}
                  <Button variant="ghost" size="sm" class="capture" autofocus title="Press the new shortcut. Backspace clears it, Escape cancels."
                    onkeydown={event => capture(event, command)} onblur={() => { if (capturing === command.key) capturing = '' }}>Press keys</Button>
                {:else}
                  {#if shortcut?.note}
                    <span class="conflict" title={shortcut.note}><TriangleAlert size={12} strokeWidth={2} aria-hidden="true" /><span class="sr">{shortcut.note}</span></span>
                  {/if}
                  {#if shortcut?.chord}{@render shortcutKeys(shortcut.chord, !!shortcut.note)}{/if}
                  <IconButton size="sm" title={'Rebind shortcut for ' + command.name}
                    label={'Rebind shortcut for ' + command.name} onclick={() => { error = ''; capturing = command.key }}>
                    <Keyboard size={13} strokeWidth={1.75} />
                  </IconButton>
                  {#if shortcut?.overridden}
                    <IconButton size="sm" title="Reset to the plugin's shortcut"
                      label={'Reset shortcut for ' + command.name} onclick={() => set(command, null)}>
                      <RotateCcw size={13} strokeWidth={1.75} />
                    </IconButton>
                  {/if}
                {/if}
              </span>
            </li>
          {/each}
          {#each results as result, offset (result.key)}
            {@const index = coreShown.length + shown.length + offset}
            <li id={listId + '-' + index} role="option" aria-selected={index === active} onpointermove={() => { if (active !== index) active = index }}>
              <Button variant="plain" class="run" tabindex={-1} title={result.subtitle || result.title} onclick={() => pick(result)}>
                <span class="name" dir="auto">{result.title}</span>
                {#if result.subtitle}<span class="group detail" dir="auto">{result.subtitle}</span>{/if}
                <span class="group" dir="auto">{result.label}</span>
              </Button>
            </li>
          {/each}
        </ul>
      {:else}
        <p class="none">{core.length || visible.length || plugins.searchProviders.length ? 'No matches' : 'No plugin commands yet'}</p>
      {/if}
    </div>
  </Modal>
{/if}

<style>
  .palette { display: flex; flex-direction: column; gap: 10px; min-inline-size: 0; }
  .search {
    display: flex;
    align-items: center;
    gap: 8px;
    padding-inline: 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--quiet);
    cursor: text;
  }
  .search:hover { border-color: var(--field-line); }
  .search:focus-within { border-color: var(--field-line); background: var(--paper); color: var(--muted); }
  .search :global(svg) { flex: none; }
  .palette .search :global(input) {
    flex: 1;
    min-inline-size: 0;
    min-block-size: var(--h-control);
    padding: 0;
    border: 0;
    outline: none;
    background: transparent;
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    min-block-size: 0;
    max-block-size: min(420px, calc(100vh - 210px));
    overflow-y: auto;
    overflow-x: hidden;
    overscroll-behavior: contain;
  }
  li {
    position: relative;
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
    min-block-size: 36px;
    padding-inline: 4px 8px;
    border-radius: var(--r-control);
  }
  li + li { margin-block-start: var(--ui-row-gap); }
  li[aria-selected="true"] { background: var(--selection); }
  li[aria-selected="true"]::before {
    content: '';
    position: absolute;
    inset-inline-start: 0;
    inset-block-start: 50%;
    translate: 0 -50%;
    inline-size: 3px;
    block-size: 18px;
    border-radius: var(--r-mark);
    background: var(--accent-solid);
  }
  .palette :global(.run) {
    display: inline-flex;
    min-block-size: var(--h-control);
    font-size: var(--fs-control);
    font-weight: 500;
    flex: 1;
    align-items: center;
    justify-content: flex-start;
    gap: 10px;
    min-inline-size: 0;
    padding: 4px 8px;
    border: 0;
    background: transparent;
    text-align: start;
  }
  .palette :global(.run:hover:not(:disabled)) { background: transparent; }
  .name, .group { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name { color: var(--ink); font-size: var(--fs-13); }
  .group { max-inline-size: 42%; color: var(--muted); font-size: var(--fs-12); font-weight: 400; }
  .detail { flex: 1; }
  .keys, .chord { display: flex; flex: none; align-items: center; gap: 4px; }
  .keys :global(.icon) { color: var(--quiet); }
  .keys :global(.icon:hover:not(:disabled)) { color: var(--ink); }
  kbd {
    min-inline-size: 21px;
    padding-inline: 5px;
    border-radius: var(--r-option);
    background: var(--paper);
    box-shadow: var(--raise-1);
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    line-height: 21px;
    text-align: center;
  }
  .clash kbd { color: var(--danger); }
  .conflict { display: inline-flex; color: var(--danger); }
  .palette :global(.capture) { color: var(--accent); }
  .sr { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); }
  .alert { padding: 6px 10px; border-radius: var(--r-control); background: var(--danger-tint); color: var(--danger); font-size: var(--fs-13); }
  .none { margin: 0; padding: 14px; text-align: center; color: var(--quiet); font-size: var(--fs-13); }
</style>
