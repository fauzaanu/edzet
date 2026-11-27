<script lang="ts">
  import { contentTypes, record } from '../api/workspace'
  import Modal from '../components/Modal.svelte'
  import { studio } from '../stores/workspace.svelte'
  import LibraryEntries from './LibraryEntries.svelte'

  let { onclose, initialId }: {
    onclose: () => void
    initialId?: string
  } = $props()

  const fields = [
    { key: 'name', label: 'ނަން', required: true },
    { key: 'description', label: 'ތަފްޞީލު', multiline: true },
  ]
</script>

<Modal title="ލިޔުމުގެ ބާވަތްތައް" {onclose}>
  <p>މި ބާވަތުގެ ލިޔުން ކޮން ކަމަކާ ބެހޭކަމާއި ލިޔަންވީ ގޮތް ތަފްޞީލުގައި ލިޔޭ.</p>
  <LibraryEntries entries={studio.contentTypes} initial={studio.contentTypes.find(item => item.id === initialId)}
    editableScope {fields}
    read={item => ({ name: item.name, description: item.description })}
    save={(item, projectId, values) => {
      const next = { ...(item ?? record()), projectId, name: values.name.trim(), description: values.description ?? '' }
      return item ? contentTypes.update(next, item.version) : contentTypes.create(next)
    }}
    remove={contentTypes.remove} />
</Modal>
