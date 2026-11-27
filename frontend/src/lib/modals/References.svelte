<script lang="ts">
  import { t } from '../i18n.svelte'
  import { library, record, type ReferenceNote } from '../api/workspace'
  import { studio } from '../stores/workspace.svelte'
  import LibraryEntries from './LibraryEntries.svelte'

  const fields = $derived([
    { key: 'title', label: t('title'), required: true },
    { key: 'sourceLabel', label: t('source') },
    { key: 'excerpt', label: t('excerpt'), multiline: true },
  ])
  function save(entry: ReferenceNote | null, projectId: string | null, values: Record<string, string>) {
    const item = { ...(entry ?? record()), projectId, title: values.title ?? '',
      sourceLabel: values.sourceLabel ?? '', excerpt: values.excerpt ?? '' }
    return entry ? library.UpdateReference(item, entry.version) : library.CreateReference(item)
  }
</script>

<LibraryEntries entries={studio.references} {fields} {save} remove={library.DeleteReference}
  read={({ title, sourceLabel, excerpt }) => ({ title, sourceLabel, excerpt })} />
