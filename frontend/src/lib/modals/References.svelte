<script lang="ts">
  import { library, record, type ReferenceNote } from '../api/workspace'
  import { studio } from '../stores/workspace.svelte'
  import LibraryEntries from './LibraryEntries.svelte'

  const fields = [
    { key: 'title', label: 'Title', required: true },
    { key: 'sourceLabel', label: 'Source' },
    { key: 'excerpt', label: 'Excerpt', multiline: true },
  ]
  function save(entry: ReferenceNote | null, projectId: string | null, values: Record<string, string>) {
    const item = { ...(entry ?? record()), projectId, title: values.title ?? '',
      sourceLabel: values.sourceLabel ?? '', excerpt: values.excerpt ?? '' }
    return entry ? library.UpdateReference(item, entry.version) : library.CreateReference(item)
  }
</script>

<LibraryEntries entries={studio.references} {fields} {save} remove={library.DeleteReference}
  read={({ title, sourceLabel, excerpt }) => ({ title, sourceLabel, excerpt })} />
