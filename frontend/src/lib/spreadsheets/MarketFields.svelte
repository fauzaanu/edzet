<script module lang="ts">
  import type { MarketOptions } from '../../../bindings/edzet/internal/spreadsheets/models'

  const roles = { high: 'High', low: 'Low', close: 'Close price', open: 'Open price', volume: 'Volume' }
  type Role = keyof typeof roles
  const keys = Object.keys(roles) as Role[]

  /** Roles are user choices. Even familiar headings can be in a different order. */
  export function marketDraft(saved?: MarketOptions | null): MarketOptions {
    return saved ? { ...saved } : { high: '', low: '', close: '' }
  }

  export function assignMarketField(draft: MarketOptions, role: Role, field: string): MarketOptions {
    const next = { ...draft, [role]: field }
    if (role === 'volume' && !field) delete next.volume
    if (role === 'open' && !field) {
      delete next.open
      delete next.candles
    }
    return next
  }

  export function marketAssignments(draft: MarketOptions) {
    return keys.flatMap(role => draft[role] ? [draft[role]] : [])
  }
</script>

<script lang="ts">
  import { Button, Checkbox, Select } from '../ui'
  import type { ChartData } from './chart'

  let { data, draft = $bindable() }: { data: ChartData | null; draft: MarketOptions } = $props()
  const fields = $derived(data?.series ?? [])
  const assigned = $derived(marketAssignments(draft))
  const unused = $derived(fields.filter(field => !assigned.includes(field.column)).map(field => field.column))
</script>

<div class="market">
  {#if fields.length >= 3 && fields.length <= 5}
    <p>Assign every value column once. Clear a role to use its column elsewhere.</p>
    {#each keys as role}
      {@const current = draft[role] ?? ''}
      {@const optional = role === 'open' || role === 'volume'}
      <label>{roles[role]}
        <Select aria-label={roles[role]} value={current} onchange={e => draft = assignMarketField(draft, role, e.currentTarget.value)}>
          <option value="">{optional ? 'None' : 'Choose a column…'}</option>
          {#if current && !fields.some(field => field.column === current)}
            <option value={current} disabled>Outside range · {current}</option>
          {/if}
          {#each fields as field}
            <option value={field.column} disabled={current !== field.column && assigned.includes(field.column)}>{field.column} · {field.name}</option>
          {/each}
        </Select>
      </label>
    {/each}
    <label class="candles">
      <Checkbox disabled={!draft.open} checked={!!draft.candles}
        onchange={e => draft = { ...draft, candles: e.currentTarget.checked || undefined }} />
      Candlesticks
    </label>
    {#if unused.length}<p>Unassigned · {unused.join(', ')}</p>{/if}
    {#if !draft.open}<p>Choose an opening price to enable candlesticks.</p>{/if}
    <p>Missing labels or values leave a gap for the whole observation, including volume.</p>
    {#if assigned.length}
      <Button variant="ghost" size="sm" onclick={() => draft = marketDraft()}>Clear assignments</Button>
    {/if}
  {/if}
</div>

<style>
  .market { display: grid; gap: 9px; grid-template-columns: minmax(0, 1fr); min-inline-size: 0; font-size: var(--fs-12); }
  .market:empty { display: none; }
  p { margin: 0; color: var(--muted); line-height: 1.4; }
  label { display: grid; grid-template-columns: 5rem minmax(0, 1fr); gap: 6px; align-items: center; }
  label :global(select) { inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control); border-color: var(--bezel); }
  .candles { display: flex; }
  .market :global(button:focus-visible) { text-decoration: underline; }
</style>
