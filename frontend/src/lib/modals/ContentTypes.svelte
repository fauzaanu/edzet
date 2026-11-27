<script lang="ts">
  import { t } from '../i18n.svelte'
  import { contentTypes, record } from '../api/workspace'
  import Modal from '../components/Modal.svelte'
  import { studio } from '../stores/workspace.svelte'
  import LibraryEntries from './LibraryEntries.svelte'

  let { onclose, initialId }: {
    onclose: () => void
    initialId?: string
  } = $props()

  const fields = $derived([
    { key: 'name', label: t('name'), required: true },
    { key: 'description', label: t('description'), multiline: true },
  ])
</script>

<Modal title={t('contentTypes')} {onclose}>
  <p>{t('typeDescription')}</p>
  <LibraryEntries entries={studio.contentTypes} initial={studio.contentTypes.find(item => item.id === initialId)}
    editableScope {fields}
    read={item => ({ name: item.name, description: item.description })}
    save={(item, projectId, values) => {
      const next = { ...(item ?? record()), projectId, name: values.name.trim(), description: values.description ?? '' }
      return item ? contentTypes.update(next, item.version) : contentTypes.create(next)
    }}
    remove={contentTypes.remove} />
</Modal>
