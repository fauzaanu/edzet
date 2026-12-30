<script lang="ts">
  import { IconButton, Popover, Section, SegmentedControl, Select, Slider, Button } from '$lib/ui'
  import { Menu, SlidersHorizontal } from '@lucide/svelte'
  import { accents, choices, modes, sliders, type Route } from '../catalog'

  let { route = $bindable(), browse }: { route: Route; browse: () => void } = $props()
</script>

{#snippet preferences()}
  <SegmentedControl label="Theme" options={choices(['light', 'dark'])} value={route.theme}
    onchange={value => route.theme = value === 'dark' ? 'dark' : 'light'} />
  <SegmentedControl label="Direction and copy" options={[{ id: 'ltr', label: 'LTR (EN)' }, { id: 'rtl', label: 'RTL (DV)' }]}
    value={route.rtl ? 'rtl' : 'ltr'} onchange={value => route.rtl = value === 'rtl'} />
  <div class="accent"><i></i><Select label="Accent" options={accents} bind:value={route.accent} /></div>
{/snippet}

<header>
  <div class="browse"><IconButton label="Browse components" onclick={browse}><Menu size={18} /></IconButton></div>
  <SegmentedControl label="View" options={choices(modes)} value={route.view} onchange={value => route.view = value} />
  <div class="wide">{@render preferences()}</div>
  <Popover label="Appearance" align="end" triggerClass="icon ghost" width="21rem">
    {#snippet trigger()}<SlidersHorizontal size={17} />{/snippet}
    {#snippet children()}
      <div class="settings">
        <Section title="Appearance">
          {#snippet actions()}
            <Button size="xs" variant="ghost" onclick={() => {
              for (const token of sliders) route.appearance[token.id] = token.defaultValue
            }}>Reset sliders</Button>
          {/snippet}
          <div class="compact">{@render preferences()}</div>
          {#each sliders as token}
            <div>
              <div class="metric">{token.label}<output>{route.appearance[token.id]}{token.unit}</output></div>
              <Slider label={token.label} min={token.min} max={token.max} step={token.step} bind:value={route.appearance[token.id]} />
            </div>
          {/each}
        </Section>
      </div>
    {/snippet}
  </Popover>
</header>

<style>
  header, .wide, .compact, .metric, .accent {
    display: flex; align-items: center; gap: var(--ui-spacing);
  }
  header {
    block-size: var(--h-workspace-header); justify-content: space-between;
    border-block-end: 1px solid var(--line); padding-inline: var(--ui-spacing);
    background: var(--chrome);
  }
  header, .settings {
    --fs-13: calc(var(--font-size-ui) - .5px);
    --fs-control: var(--font-size-ui);
    --ui-choice-height: 24px;
    --h-control: 32px;
  }
  .wide { display: none; margin-inline-start: auto; }
  .compact { flex-wrap: wrap; padding-block-end: var(--ui-spacing); border-block-end: 1px solid var(--line); }
  .accent { position: relative; }
  .accent :global(select) { padding-inline-start: 30px; }
  i {
    position: absolute; inset-inline-start: 10px; background: var(--accent-solid);
    inline-size: 12px; block-size: 12px; border-radius: var(--r-link); pointer-events: none;
  }
  .settings { padding: var(--ui-spacing); }
  .metric { justify-content: space-between; font-size: var(--fs-13); color: var(--muted); }
  output { color: var(--ink); font-variant-numeric: tabular-nums; }
  .settings :global(.ui-slider) { inline-size: 100%; }
  @media (min-width: 900px) {
    .browse { display: none; }
  }
  @container workspace (min-width: 790px) {
    .wide { display: flex; }
    .compact { display: none; }
  }
  @container workspace (max-width: 359px) {
    header { gap: var(--space-tight); padding-inline: var(--space-tight); }
    header > :global(.ui-choices button) { padding-inline: var(--space-tight); }
  }
</style>
