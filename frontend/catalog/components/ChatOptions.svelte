<script lang="ts">
  import ChatOptionsModal from '$lib/components/ChatOptionsModal.svelte'
  import { Button, EmptyState, Modal } from '$lib/ui'
  import type { SkillSelection } from '$lib/ai/skillsManager'
  import { skills, skillsManager, studio } from '../hosts.svelte'
  import type { Props } from '../props'

  let { values = $bindable(), label, onclose }: { values: Props; label: string; onclose?: () => void } = $props()
  let selection = $state<SkillSelection>(skills.slice(0, 2))
  let expanded = $state(true)
  $effect(() => {
    skillsManager.available = values.empty ? [] : skills.map((name, i) => ({
      name, source: ['Bundled', 'Vault', 'User'][i % 3], description: i === 0 ? label : '',
    }))
    return () => { studio.open = false }
  })
</script>

{#if expanded}
  <ChatOptionsModal disabled={values.disabled} mode={values.auto ? 'auto' : 'manual'} {selection}
    showSubagents subagentsEnabled={values.agents} onskillschange={next => selection = next}
    onskillmodechange={next => values.auto = next === 'auto'}
    onsubagentschange={next => values.agents = next} onclose={() => { expanded = false; onclose?.() }} />
{:else}
  <Button onclick={() => expanded = true}>Open chat options</Button>
{/if}
{#if studio.open}
  <Modal title="Catalog skills" onclose={() => studio.open = false}>
    <EmptyState message="This standalone preview uses sample skills. Open Edzet to manage installed skills." />
  </Modal>
{/if}
