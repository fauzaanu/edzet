<script lang="ts" generics="T extends { id: string; version: number; projectId: string | null }">
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { studio } from '../stores/workspace.svelte'

  let { entries, fields, read, save, remove, initial, editableScope = false }: {
    entries: T[]
    initial?: T
    editableScope?: boolean
    fields: readonly { key: string; label: string; multiline?: boolean; required?: boolean }[]
    read: (entry: T) => Record<string, string>
    save: (entry: T | null, projectId: string | null, values: Record<string, string>) => Promise<T>
    remove: (id: string, version: number) => Promise<void>
  } = $props()

  const starting = () => ({ entry: initial ?? null, values: initial ? read(initial) : {}, scope: initial?.projectId ?? '' })
  const defaults = starting()
  let entry = $state<T | null>(defaults.entry)
  let values = $state<Record<string, string>>(defaults.values)
  let scope = $state(defaults.scope)
  let busy = $state(false)
  let error = $state('')
  let deleting = $state(false)

  function select(item: T | null) {
    entry = item
    values = item ? read(item) : {}
    scope = item?.projectId ?? ''
    deleting = false
    error = ''
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    busy = true
    error = ''
    try {
      select(await save(entry, scope || null, values))
      await studio.refresh()
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  async function deleteEntry() {
    if (!entry) return
    busy = true
    try {
      await remove(entry.id, entry.version)
      select(null)
      await studio.refresh()
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

<div class="library-layout">
  <nav aria-label={t('list')} class="library-list">
    <button disabled={busy} onclick={() => select(null)} title={t('createEntry')}>{t('newEntry')}</button>
    {#each entries as item (item.id)}
      <button disabled={busy} aria-pressed={entry?.id === item.id} onclick={() => select(item)}>
        <bdi>{read(item)[fields[0].key]}</bdi>
        <small>{item.projectId ? t('workspaceScope') : t('shared')}</small>
      </button>
    {/each}
  </nav>
  <form class="form" onsubmit={submit}>
    <label>{t('scope')}
      <select bind:value={scope} disabled={busy || (!!entry && !editableScope)}>
        <option value="">{t('shared')}</option>
        {#if studio.project}<option value={studio.project.id}>{t('workspacePrefix')} {studio.project.name}</option>{/if}
      </select>
    </label>
    {#each fields as field (field.key)}
      <label>{field.label}
        {#if field.multiline}
          <textarea rows="4" lang="dv" dir="auto" bind:value={values[field.key]} required={field.required} disabled={busy}></textarea>
        {:else}
          <input lang="dv" dir="auto" bind:value={values[field.key]} required={field.required} disabled={busy} />
        {/if}
      </label>
    {/each}
    <div class="toolbar">
      <button class="primary" disabled={busy}>{t('save')}</button>
      {#if entry && !deleting}
        <button type="button" class="danger" disabled={busy} onclick={() => { deleting = true }}>{t('delete')}</button>
      {/if}
    </div>
    {#if entry && deleting}
      <div class="toolbar">
        <span>{t('confirmDeleteEntry')}</span>
        <button type="button" disabled={busy} onclick={() => { deleting = false }}>{t('cancel')}</button>
        <button type="button" class="danger" disabled={busy} onclick={() => void deleteEntry()}>{t('delete')}</button>
      </div>
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
  </form>
</div>
