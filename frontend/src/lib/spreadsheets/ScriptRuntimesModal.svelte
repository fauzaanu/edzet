<script lang="ts">
  import type { ComponentProps } from 'svelte'
  import Modal from '../components/Modal.svelte'
  import ScriptRuntimesPanel from './ScriptRuntimesPanel.svelte'

  let { onclose, ...panel }: ComponentProps<typeof ScriptRuntimesPanel> & { onclose: () => void } = $props()
</script>

<Modal title="Sheets script runtimes" size="wide" {onclose}>
  <ScriptRuntimesPanel {...panel} />
</Modal>
