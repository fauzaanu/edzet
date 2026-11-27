<script lang="ts">
  import { library, record, type GlossaryEntry } from '../api/workspace'
  import { studio } from '../stores/workspace.svelte'
  import LibraryEntries from './LibraryEntries.svelte'

  const fields = [
    { key: 'term', label: 'ލަފުޒު', required: true },
    { key: 'preferredSpelling', label: 'އިސްކަންދޭ އިމްލާ' },
    { key: 'definition', label: 'މާނަ', multiline: true },
    { key: 'example', label: 'މިސާލު', multiline: true },
  ]
  function save(entry: GlossaryEntry | null, projectId: string | null, values: Record<string, string>) {
    const item = { ...(entry ?? record()), projectId, term: values.term ?? '',
      preferredSpelling: values.preferredSpelling ?? '', definition: values.definition ?? '', example: values.example ?? '' }
    return entry ? library.UpdateGlossaryEntry(item, entry.version) : library.CreateGlossaryEntry(item)
  }
</script>

<LibraryEntries entries={studio.glossary} {fields} {save} remove={library.DeleteGlossaryEntry}
  read={({ term, preferredSpelling, definition, example }) => ({ term, preferredSpelling, definition, example })} />
