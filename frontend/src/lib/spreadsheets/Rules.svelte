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
            <span class="swatch" style:background={rule.style.fill} style:color={rule.style.color}>Aa</span>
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
      <label>{op === 'between' ? 'From' : 'Value'} <input dir="auto" bind:value={value} /></label>
      {#if op === 'between'}<label>To <input dir="auto" bind:value={value2} /></label>{/if}
      <label>Fill <input type="color" bind:value={fill} /></label>
      <label>Text <input type="color" bind:value={color} /></label>
      <label class="check"><input type="checkbox" bind:checked={bold} /> Bold</label>
    {/if}
    {#if problem}<p id="rule-problem" class="error wide" role="alert">{problem}</p>{/if}
    <div class="actions wide">
      <button type="button" onclick={ondone}>Done</button>
      <button type="submit" class="primary" disabled={ctl.locked}>Add rule</button>
    </div>
  </form>
</div>

<style>
  .rules { display: grid; gap: 16px; }
  .list { display: grid; gap: 4px; margin: 0; padding: 0; list-style: none; }
  .list li { display: flex; align-items: center; gap: 10px; font-size: var(--fs-13); }
  .list li > span:nth-last-child(2) { flex: 1; }
  .ref { font-family: var(--mono-font); font-size: var(--fs-12); color: var(--muted); }
  .swatch { padding: 0 6px; border-radius: 4px; font-weight: 600; }
  .empty { margin: 0; color: var(--muted); }
  form { display: grid; grid-template-columns: repeat(auto-fill, minmax(9rem, 1fr)); gap: 10px; align-items: end; }
  label { display: grid; gap: 4px; font-size: var(--fs-12); color: var(--muted); }
  label.check { display: flex; align-items: center; gap: 6px; }
  .wide { grid-column: 1 / -1; }
  .actions { display: flex; justify-content: flex-end; gap: 8px; }
</style>
