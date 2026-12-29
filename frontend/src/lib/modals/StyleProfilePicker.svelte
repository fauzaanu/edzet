<script lang="ts">
  import { tick } from 'svelte'
  import { Plus, Trash2 } from '@lucide/svelte'
  import { sameLayout } from '../editor/history'
  import { builtinProfile, type StyleProfile } from '../docmodel'
  import { captureProfile, isProfile, readProfiles, storeProfiles } from '../editor/styleProfiles'
  import { hasAnyStyleOverrides, hasStyleOverrides } from '../editor/pageStylePatch'

  type Raw = Record<string, unknown>
  let { value, profile, defaults, styles, onPatchLayout }: {
    value: unknown
    profile: StyleProfile
    defaults: Raw
    styles: Raw
    onPatchLayout: (patch: Raw) => void
  } = $props()

  const builtins = [builtinProfile('english'), builtinProfile('dhivehi')]
  let library = $state.raw(readProfiles())
  let mode = $state<'new' | 'remove' | 'switch' | ''>('')
  let name = $state('')
  let nameField = $state<HTMLInputElement>()
  let error = $state('')
  let pending = $state('')
  const edited = $derived(hasStyleOverrides(defaults) || hasAnyStyleOverrides(styles))
  const saved = $derived(library.find(entry => entry.id === profile.id))
  const embedded = $derived(isProfile(value) && (!saved || !sameLayout(saved, value)))
  const selected = $derived(!value ? '' : embedded ? 'document' : profile.id)
  const duplicate = $derived([...builtins, ...library].some(entry => entry.name.toLowerCase() === name.trim().toLowerCase()))

  function cancel() {
    mode = ''
    error = ''
    name = ''
  }

  function choose(id: string) {
    cancel()
    if (id === 'document' || id === selected) return
    pending = id
    if (edited) mode = 'switch'
    else apply(false)
  }

  function apply(replace: boolean) {
    const choice = library.find(entry => entry.id === pending) ?? pending
    onPatchLayout({ profile: choice || null, ...(replace && { defaults: null, styles: null }) })
    cancel()
  }

  async function create() {
    cancel()
    mode = 'new'
    await tick()
    nameField?.focus()
  }

  function persist(next: StyleProfile[]) {
    try {
      storeProfiles(next)
      library = next
      cancel()
      return true
    } catch {
      error = 'Could not save the profile library on this device.'
      return false
    }
  }

  function save(previous?: StyleProfile) {
    if (!previous && (!name.trim() || duplicate)) return
    const snapshot = captureProfile(previous?.id ?? crypto.randomUUID(), previous?.name ?? name, profile, defaults, styles)
    const next = previous ? library.map(item => item.id === previous.id ? snapshot : item) : [...library, snapshot]
    if (persist(next)) onPatchLayout({ profile: snapshot, defaults: null, styles: null })
  }
</script>

<section class="profiles" aria-label="Document style profile">
  <div class="row">
    <label>Style profile
      <select aria-label="Style profile" value={mode === 'switch' ? pending : selected} onchange={e => choose(e.currentTarget.value)}>
        <option value="">Automatic{!value ? ' · ' + profile.name : ''}</option>
        {#each builtins as item}
          <option value={item.id}>{item.name}</option>
        {/each}
        {#if embedded}<option value="document" dir="auto">{profile.name} (document copy)</option>{/if}
        {#each library as item}
          <option value={item.id} dir="auto">{item.name}</option>
        {/each}
      </select>
    </label>
    {#if !mode}
      <button class="sm" type="button" onclick={create}><Plus size={14} />Save as</button>
      {#if saved && !embedded}
        <button class="sm" type="button" disabled={!edited} onclick={() => save(saved)}>Update profile</button>
        <button class="sm icon ghost" type="button" title="Remove from library" aria-label="Remove from library"
          onclick={() => { mode = 'remove' }}><Trash2 size={14} /></button>
      {/if}
    {/if}
  </div>
  {#if mode === 'new'}
    <form class="row" onsubmit={event => { event.preventDefault(); save() }}>
      <input bind:this={nameField} type="text" placeholder="Profile name" aria-label="Profile name" dir="auto"
        maxlength="64" bind:value={name} aria-invalid={duplicate} />
      <button class="ghost sm" type="button" onclick={cancel}>Cancel</button>
      <button class="primary sm" disabled={!name.trim() || duplicate}>Save profile</button>
    </form>
    <p>{duplicate ? 'Choose a different profile name.' : 'Save the current type and styles for use in other documents on this device.'}</p>
  {:else if mode === 'remove'}
    <p>Remove <bdi>{profile.name}</bdi> from this device? Documents keep their copies.</p>
    <div class="row">
      <button class="ghost sm" type="button" onclick={cancel}>Cancel</button>
      <button class="danger sm" type="button" onclick={() => persist(library.filter(item => item.id !== profile.id))}>Remove profile</button>
    </div>
  {:else if mode === 'switch'}
    <p>Keep this document’s type and style changes? Block formatting stays in place either way.</p>
    <div class="row">
      <button class="ghost sm" type="button" onclick={cancel}>Cancel</button>
      <button class="sm" type="button" onclick={() => apply(true)}>Replace styles</button>
      <button class="primary sm" type="button" onclick={() => apply(false)}>Keep overrides</button>
    </div>
  {:else}
    <p>Edit Type and Styles here. Save a profile to reuse them across documents.</p>
  {/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
</section>

<style>
  .profiles { display: flex; flex-direction: column; gap: 8px; padding: 12px 14px; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); }
  .row, label { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  label { font-weight: 600; color: var(--ink); font-size: var(--fs-13); flex: 1 1 240px; min-inline-size: 0; }
  select, input { flex: 1 1 140px; min-inline-size: 0; max-inline-size: 100%; font-weight: 400; }
  p { color: var(--muted); margin: 0; font-size: var(--fs-12); overflow-wrap: anywhere; }
  .error { color: var(--danger); }
</style>
