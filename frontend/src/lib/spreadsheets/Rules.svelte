<script lang="ts">
  import { Trash2 } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import type { SheetController } from './controller.svelte'
  import { CONDITION_OPS } from './format'
  import { parseRange, rangeRef } from './refs'
  import { clampRange, sheetsOf } from './workbook'

  let { ctl, kind, ondone }: { ctl: SheetController; kind: 'validation' | 'conditional'; ondone: () => void } = $props()

  // The dialog starts from the selection when it opened.
  let target = $state(untrack(() => rangeRef(clampRange(ctl.sheet, ctl.range))))
  let type = $state<'list' | 'number' | 'date'>('list')
  let values = $state('')
  let min = $state('')
  let max = $state('')
  let op = $state<'gt' | 'lt' | 'between' | 'eq' | 'contains'>('gt')
  let value = $state('')
  let value2 = $state('')
  let fill = $state('#fde68a')
  let color = $state('#7c2d12')
  let bold = $state(false)
  let problem = $state('')

  const rules = $derived.by(() => {
    void ctl.revision
    return kind === 'validation' ? ctl.sheet.validation ?? [] : ctl.sheet.conditional ?? []
  })

  function add(event: SubmitEvent) {
    event.preventDefault()
    const range = parseRange(target)
    if (!range) {
      problem = 'Enter a range such as B2:B20'
      return
    }
    const ref = rangeRef(range)
    const sheet = ctl.sheetIndex
    if (kind === 'validation') {
      const list = values.split(/[,\n]/).map(item => item.trim()).filter(Boolean)
      if (type === 'list' && !list.length) {
        problem = 'List at least one value'
        return
      }
      ctl.change(wb => {
        const s = sheetsOf(wb)[sheet]
        s.validation = [...(s.validation ?? []).filter(rule => rule.range !== ref),
          type === 'list' ? { range: ref, type, values: list } : { range: ref, type, min: min.trim() || undefined, max: max.trim() || undefined }]
      })
    } else {
      if (!value.trim() || (op === 'between' && !value2.trim())) {
        problem = 'Enter the value to compare with'
        return
      }
      ctl.change(wb => {
        const s = sheetsOf(wb)[sheet]
        s.conditional = [...(s.conditional ?? []), { range: ref, op, value: value.trim(), value2: op === 'between' ? value2.trim() : undefined, style: { fill, color, bold: bold || undefined } }]
      })
    }
    problem = ''
  }

  function remove(index: number) {
    const sheet = ctl.sheetIndex
    ctl.change(wb => {
      const s = sheetsOf(wb)[sheet]
      if (kind === 'validation') s.validation = (s.validation ?? []).filter((_, i) => i !== index)
      else s.conditional = (s.conditional ?? []).filter((_, i) => i !== index)
    })
  }

  const opLabel = (value: string) => CONDITION_OPS.find(item => item.value === value)?.label ?? value
</script>

<div class="rules">
  {#if rules.length}
    <ul class="list" aria-label="Rules on this sheet">
      {#each rules as rule, index (index)}
        <li>
          <span dir="ltr" class="ref">{rule.range}</span>
          {#if 'type' in rule}
            <span dir="auto">{rule.type === 'list' ? 'One of: ' + (rule.values ?? []).join(', ') : `${rule.type === 'date' ? 'Date' : 'Number'}${rule.min ? ' from ' + rule.min : ''}${rule.max ? ' to ' + rule.max : ''}`}</span>
          {:else}
            <span class="swatch" class:bold={rule.style.bold} style:background-color={rule.style.fill} style:color={rule.style.color}>Aa</span>
            <span dir="auto">{opLabel(rule.op)} {rule.value}{rule.op === 'between' ? ' and ' + rule.value2 : ''}</span>
          {/if}
          <button type="button" class="icon ghost" aria-label="Remove rule" title="Remove rule" disabled={ctl.locked} onclick={() => remove(index)}><Trash2 size={14} /></button>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="empty">{kind === 'validation' ? 'No validation on this sheet yet.' : 'No conditional formatting on this sheet yet.'}</p>
  {/if}

  <form onsubmit={add}>
    <label>Range <input dir="ltr" bind:value={target} aria-describedby="rule-problem" /></label>
    {#if kind === 'validation'}
      <label>Allow
        <select bind:value={type}>
          <option value="list">List of values</option>
          <option value="number">Number</option>
          <option value="date">Date</option>
        </select>
      </label>
      {#if type === 'list'}
        <label class="wide">Values, separated by commas <input dir="auto" bind:value={values} placeholder="Yes, No, Maybe" /></label>
      {:else}
        <label>At least <input dir="ltr" bind:value={min} placeholder={type === 'date' ? '2025-01-01' : '0'} /></label>
        <label>At most <input dir="ltr" bind:value={max} placeholder={type === 'date' ? '2025-12-31' : '100'} /></label>
      {/if}
    {:else}
      <label>When the value is
        <select bind:value={op}>
          {#each CONDITION_OPS as item (item.value)}<option value={item.value}>{item.label}</option>{/each}
        </select>
      </label>
      <label class:wide={op !== 'between'}>{op === 'between' ? 'From' : 'Value'} <input dir="auto" bind:value={value} /></label>
      {#if op === 'between'}<label>To <input dir="auto" bind:value={value2} /></label>{/if}
      <div class="appearance wide">
        <label>Fill <input type="color" bind:value={fill} /></label>
        <label>Text <input type="color" bind:value={color} /></label>
        <label class="check"><input type="checkbox" bind:checked={bold} /> Bold</label>
        <span class="swatch" style:background-color={fill} style:color class:bold>Aa</span>
      </div>
    {/if}
    {#if problem}<p id="rule-problem" class="error wide" role="alert">{problem}</p>{/if}
    <div class="actions wide">
      <button type="button" onclick={ondone}>Done</button>
      <button type="submit" class="primary" disabled={ctl.locked}>Add rule</button>
    </div>
  </form>
</div>

<style>
  .rules { display: grid; gap: 14px; font-size: var(--fs-13); font-variant-numeric: tabular-nums; }
  .list { max-block-size: 28vh; overflow: auto; margin: 0; padding: 0; list-style: none; }
  .list, .appearance { background: var(--chrome); border: 1px solid var(--line); border-radius: var(--r-control); }
  .list li { display: flex; flex: none; align-items: center; gap: 10px; padding: 4px 6px 4px 12px; overflow-wrap: anywhere; }
  .list li + li { border-block-start: 1px solid var(--line); }
  .list li > span:nth-last-child(2) { flex: 1; }
  .ref { font: var(--fs-12) var(--mono-font); color: var(--muted); }
  .swatch { flex: none; padding: 4px 10px; border: 1px solid var(--line); border-radius: 5px; }
  .bold { font-weight: 700; }
  .empty { margin: 0; color: var(--muted); }
  form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; align-items: end; }
  label { display: grid; min-inline-size: 0; gap: 5px; font-size: var(--fs-12); color: var(--muted); font-weight: 500; }
  label :is(input:not([type="checkbox"]), select) { inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); font-variant-numeric: tabular-nums; }
  label :is(input:not([type="checkbox"]), select):focus { border-color: var(--focus-ring); }
  .appearance { display: flex; flex-wrap: wrap; align-items: center; gap: 16px; padding: 10px 12px; }
  .appearance label { display: flex; align-items: center; gap: 6px; }
  .appearance input[type="color"] { inline-size: 36px; min-block-size: 26px; padding: 0 2px; border: 1px solid var(--bezel); border-radius: 5px; cursor: pointer; }
  .appearance .swatch { margin-inline-start: auto; padding-inline: 18px; }
  .wide { grid-column: 1 / -1; }
  .error { margin: 0; }
  .actions { grid-column: 1 / -1; display: flex; justify-content: flex-end; gap: 8px; padding-block-start: 14px; border-block-start: 1px solid var(--line); }
</style>
