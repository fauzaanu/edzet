<script lang="ts">
  import Button from '../ui/Button.svelte'
  import { Check, ChevronRight, CircleX, LoaderCircle } from '@lucide/svelte'
  import type { CallActivity } from './toolActivity'

  let { call }: { call: CallActivity } = $props()

  const StatusIcon = $derived(call.status === 'Failed' ? CircleX : call.status === 'Running' ? LoaderCircle : Check)
  const id = $props.id()
  let open = $state(false)

  // Arguments arrive redacted. Mask secret-looking keys again so nothing
  // sensitive can surface even if an upstream redaction missed a field.
  const secretKey = /token|secret|password|passwd|api[-_]?key|authorization|bearer|cookie|credential/i

  type Row = { key: string; value: string }

  function redact(value: unknown): unknown {
    if (Array.isArray(value)) return value.map(redact)
    if (value && typeof value === 'object') {
      return Object.fromEntries(Object.entries(value).map(([key, item]) =>
        [key, secretKey.test(key) && item !== '' && item !== null ? '[redacted]' : redact(item)]))
    }
    return value
  }

  const hasArgs = $derived.by(() => {
    const source = call.arguments?.trim()
    if (!source) return false
    if (source[0] === '{' && source[source.length - 1] === '}' && source.slice(1, -1).trim() === '') return false
    return true
  })

  // Parse and redact tool arguments lazily only on request.
  const rows = $derived.by((): Row[] => {
    if (!open || !hasArgs) return []
    const source = call.arguments?.trim()
    if (!source) return []
    try {
      const parsed = redact(JSON.parse(source))
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        return Object.entries(parsed).map(([key, value]) => ({
          key, value: typeof value === 'string' ? value : JSON.stringify(value, null, 1).replace(/\n\s*/g, ' '),
        }))
      }
      return [{ key: 'value', value: JSON.stringify(parsed) }]
    } catch {
      return [{ key: 'input', value: '[unavailable]' }]
    }
  })
</script>

<div class="call">
  <code dir="ltr">{call.toolName}</code>
  <span class="status" class:failed={call.status === 'Failed'} title={call.status} aria-label={call.status} role="img">
    <StatusIcon size={13} aria-hidden="true" />
  </span>
  {#if hasArgs}
    <Button aria-expanded={open} aria-controls={id} onclick={() => open = !open}>
      <ChevronRight size={12} aria-hidden="true" />Redacted arguments
    </Button>
    <div class="arguments" {id} hidden={!open}>
      {#if open}
        <dl dir="ltr">
          {#each rows as row}
            <div><dt data-selectable>{row.key}</dt><dd dir="auto">{row.value}</dd></div>
          {/each}
        </dl>
      {/if}
    </div>
  {/if}
</div>

<style>
  .call {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 2px 6px;
    margin-block: 4px;
    padding: 8px 10px;
    background: var(--surface);
    border-radius: var(--r-control);
    font-size: var(--fs-12);
  }
  code { min-inline-size: 0; font: var(--fs-11-5)/1.5 var(--mono-font); overflow-wrap: anywhere; }
  .status { font-size: var(--fs-11); margin-inline-start: auto; color: var(--muted); }
  .failed { color: var(--danger); }
  .call :global(button) { flex: 1 0 100%; justify-content: start; min-block-size: 24px; padding: 2px 0; color: var(--muted); font-size: var(--fs-11-5); background: transparent; }
  .call :global(button[aria-expanded=true]) :global(svg) { transform: rotate(90deg); }
  .arguments { flex: 1 0 100%; min-inline-size: 0; max-block-size: 12rem; overflow: auto; }
  dl { margin: 0; font: var(--fs-11-5)/1.55 var(--mono-font); overflow-wrap: anywhere; }
  dl div { display: grid; grid-template-columns: minmax(0, 30%) minmax(0, 1fr); gap: 8px; }
  dt { color: var(--muted); }
  dd { margin: 0; white-space: pre-wrap; text-align: start; }
</style>
